package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jigsmiths/dredge/internal/download"
	"github.com/jigsmiths/dredge/internal/library"
	"github.com/jigsmiths/dredge/internal/monochrome"
	"github.com/jigsmiths/dredge/internal/resolve"
	"github.com/jigsmiths/dredge/internal/source"
	"github.com/jigsmiths/dredge/internal/spotify"
	"github.com/jigsmiths/dredge/internal/track"
)

// ErrInvalid is a link that cannot be queued.
var ErrInvalid = errors.New("invalid link")

type Fetcher interface {
	Fetch(ctx context.Context, ref spotify.Ref) (*spotify.Collection, error)
}

type Library interface {
	resolve.Library
	download.Recorder
	Scan(ctx context.Context, l library.Layout) (library.ScanStats, error)
}

type Deps struct {
	Spotify      Fetcher
	ListenBrainz source.ListenBrainzFetcher
	Mixes        source.MixFetcher

	Search   resolve.Searcher
	Source   download.Source
	Library  Library
	Details  resolve.Detailer // optional: albums for tracks picked from search
	Lookup   Lookup           // optional: fills in a song wanted by name
	Soulseek Soulseek         // optional: where wanted tracks the catalogue lacks are looked for next
	Session  SessionHolder
	Layout   library.Layout
	Workers  int
	Jobs     int
	Attempts int
	Backoff  func(n int) time.Duration
	Poll     time.Duration // how often to look for queued jobs; 5s if zero

	// how many Soulseek jobs may wait at once, the wanted check holding the rest
	// back; 10 if below one
	SoulseekQueue int

	// how long a wanted track waits between looks; zero looks only when asked
	WantEvery time.Duration
}

// Lookup finds a song in another catalogue, to learn its length and ISRC.
type Lookup interface {
	Lookup(ctx context.Context, t track.Track) (track.Track, bool, error)
}

// Manager owns the queue.
type Manager struct {
	*Store
	deps    Deps
	events  eventLog
	gate    download.Gate
	scanMu  sync.Mutex
	wake    chan struct{}
	recheck chan struct{}
	now     func() time.Time

	recheckTrack   chan int64
	checkingTracks sync.Map // wanted ids being checked on their own

	mu      sync.Mutex
	running map[int64]*running

	checkMu        sync.Mutex
	checking       bool
	checkingForced bool
	forceAgain     bool

	feedMu   sync.Mutex
	feed     []Wanted
	feedWake chan struct{}
}

func (m *Manager) queueSoulseekLater(ws []Wanted) {
	m.feedMu.Lock()
	m.feed = append(m.feed, ws...)
	m.feedMu.Unlock()
	select {
	case m.feedWake <- struct{}{}:
	default:
	}
}

func (m *Manager) runSoulseekFeed(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.feedWake:
		}
		for ctx.Err() == nil {
			w, ok := m.nextForSoulseek()
			if !ok {
				break
			}
			m.queueSoulseek(ctx, w)
		}
	}
}

func (m *Manager) nextForSoulseek() (Wanted, bool) {
	m.feedMu.Lock()
	defer m.feedMu.Unlock()
	if len(m.feed) == 0 {
		return Wanted{}, false
	}
	w := m.feed[0]
	m.feed = m.feed[1:]
	return w, true
}

func (m *Manager) moveToFrontForSoulseek(id int64) {
	m.feedMu.Lock()
	defer m.feedMu.Unlock()
	var first, rest []Wanted
	for _, w := range m.feed {
		if w.ID == id {
			first = []Wanted{w}
		} else {
			rest = append(rest, w)
		}
	}
	m.feed = append(first, rest...)
}

// startCheck runs a wanted check beside the job loop, one at a time. A forced
// request that arrives during a check that was not forced runs once more after.
func (m *Manager) startCheck(ctx context.Context, force bool, wg *sync.WaitGroup) {
	m.checkMu.Lock()
	if m.checking {
		m.forceAgain = m.forceAgain || (force && !m.checkingForced)
		m.checkMu.Unlock()
		return
	}
	m.checking, m.checkingForced = true, force
	m.checkMu.Unlock()

	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			m.checkWanted(ctx, force)
			m.checkMu.Lock()
			again := m.forceAgain && ctx.Err() == nil
			m.forceAgain, m.checking = false, again
			force, m.checkingForced = true, again
			m.checkMu.Unlock()
			if !again {
				return
			}
		}
	}()
}

type running struct {
	stop      context.CancelFunc
	byUser    bool
	liveByPos map[int]progress
}

type progress struct{ done, total int64 }

// Live adds the bytes received so far to the downloading tracks of the job.
func (m *Manager) Live(id int64, ts []Track) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.running[id]
	if !ok {
		return
	}
	for i := range ts {
		if p, ok := r.liveByPos[ts[i].Pos]; ok && ts[i].Status == TrackDownloading {
			ts[i].BytesDone, ts[i].BytesTotal = p.done, max(p.total, 0)
		}
	}
}

func (m *Manager) setLive(id int64, pos int, p progress) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r, ok := m.running[id]; ok {
		r.liveByPos[pos] = p
	}
}

func (m *Manager) scan(ctx context.Context) error {
	m.scanMu.Lock()
	defer m.scanMu.Unlock()
	_, err := m.deps.Library.Scan(ctx, m.deps.Layout)
	return err
}

func NewManager(s *Store, d Deps) *Manager {
	if d.SoulseekQueue < 1 {
		d.SoulseekQueue = defaultSoulseekQueue
	}
	return &Manager{
		Store: s, deps: d, running: map[int64]*running{},
		wake: make(chan struct{}, 1), recheck: make(chan struct{}, 1), feedWake: make(chan struct{}, 1), now: time.Now,
		recheckTrack: make(chan int64, 16),
	}
}

// Want adds a track by name, for one search did not find. Without a length to
// match on, several versions in the catalogue later leave it ambiguous.
func (m *Manager) Want(ctx context.Context, title string, artists []string) error {
	title = strings.TrimSpace(title)
	var names []string
	for _, a := range artists {
		if a = strings.TrimSpace(a); a != "" {
			names = append(names, a)
		}
	}
	if title == "" || len(names) == 0 {
		return fmt.Errorf("%w: a title and an artist are needed", ErrInvalid)
	}
	t := track.Track{Title: title, Artists: names}
	if m.deps.Lookup != nil {
		if found, ok, err := m.deps.Lookup.Lookup(ctx, t); err != nil {
			slog.Warn("looking up a wanted track", "title", title, "err", err)
		} else if ok {
			t = found
		}
	}
	return m.AddWanted(ctx, t, "added by name")
}

// CheckWanted has Run look for every wanted track again.
func (m *Manager) CheckWanted() {
	select {
	case m.recheck <- struct{}{}:
	default:
	}
}

// CheckWantedTrack has Run look for one wanted track again, beside any check of
// them all.
func (m *Manager) CheckWantedTrack(ctx context.Context, id int64) error {
	if _, err := m.GetWanted(ctx, id); err != nil {
		return err
	}
	select {
	case m.recheckTrack <- id:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Submit queues a link. created is false when the link is already queued or
// running and that job is returned instead.
func (m *Manager) Submit(ctx context.Context, link string) (Job, bool, error) {
	ref, err := source.Parse(link)
	if err != nil {
		return Job{}, false, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return m.queue(ctx, ref, Requested)
}

func (m *Manager) SubmitRecommendation(ctx context.Context, link string) (Job, bool, error) {
	ref, err := source.Parse(link)
	if err != nil {
		return Job{}, false, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if ref.Kind != source.Playlist {
		return Job{}, false, fmt.Errorf("%w: only a playlist can be a recommendation", ErrInvalid)
	}
	return m.queue(ctx, ref, Recommendation)
}

// RetryFailedTracks leaves a job alone that finished less than rest ago.
func (m *Manager) RetryFailedTracks(ctx context.Context, link string, rest time.Duration) (retried bool, err error) {
	ref, err := source.Parse(link)
	if err != nil {
		return false, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	j, err := m.latest(ctx, ref.Canonical())
	if errors.Is(err, ErrNotFound) || err == nil && j.Status != Partial {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if j.FinishedAt != nil && time.Since(*j.FinishedAt) < rest {
		return false, nil
	}
	return true, m.Retry(ctx, j.ID)
}

func (m *Manager) queue(ctx context.Context, ref source.Ref, origin Origin) (Job, bool, error) {
	j, created, err := m.Create(ctx, ref.Canonical(), origin, nil)
	if created {
		m.poke()
	}
	return j, created, err
}

var isrcRe = regexp.MustCompile(`^[A-Z0-9]{12}$`)

const pickedPrefix = "isrc:"

// SubmitTrack queues one recording the user picked from search results.
func (m *Manager) SubmitTrack(ctx context.Context, isrc, title string, artists []string) (Job, bool, error) {
	return m.submitTrack(ctx, isrc, title, artists, Requested, "")
}

func (m *Manager) submitTrack(ctx context.Context, isrc, title string, artists []string, origin Origin, wantedKey string) (Job, bool, error) {
	isrc, title = strings.ToUpper(strings.TrimSpace(isrc)), strings.TrimSpace(title)
	var names []string
	for _, a := range artists {
		if a = strings.TrimSpace(a); a != "" {
			names = append(names, a)
		}
	}
	switch {
	case !isrcRe.MatchString(isrc):
		return Job{}, false, fmt.Errorf("%w: %q is not an ISRC", ErrInvalid, isrc)
	case title == "" || len(names) == 0:
		return Job{}, false, fmt.Errorf("%w: a title and an artist are needed", ErrInvalid)
	}
	j, created, err := m.Create(ctx, pickedPrefix+isrc, origin, &Seed{
		Kind: "track", Name: names[0] + " - " + title, WantedKey: wantedKey,
		Tracks: []Track{{Title: title, Artists: names, ISRC: isrc, Status: TrackPending}},
	})
	if created {
		m.poke()
	}
	return j, created, err
}

func (m *Manager) Retry(ctx context.Context, id int64) error {
	if err := m.Requeue(ctx, id); err != nil {
		return err
	}
	m.poke()
	return nil
}

// Stop cancels a queued job or interrupts the one running.
func (m *Manager) Stop(ctx context.Context, id int64) error {
	if m.stopRunning(id) {
		return nil
	}
	return m.Cancel(ctx, id)
}

func (m *Manager) stopRunning(id int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.running[id]
	if ok {
		r.byUser = true
		r.stop()
	}
	return ok
}

func (m *Manager) poke() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// Run works through the queue until ctx ends, and returns once the jobs it
// started have stopped. A job interrupted by shutdown stays running in the
// database and is queued again by the next Run.
func (m *Manager) Run(ctx context.Context) error {
	if m.deps.Jobs < 1 {
		return fmt.Errorf("jobs: Deps.Jobs is %d, need at least 1", m.deps.Jobs)
	}
	if err := m.Recover(ctx); err != nil {
		return err
	}
	m.loadSession(ctx)
	poll := m.deps.Poll
	if poll <= 0 {
		poll = 5 * time.Second
	}
	tick := time.NewTicker(poll)
	defer tick.Stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	m.startCheck(ctx, false, &wg)
	wg.Add(1)
	go func() {
		defer wg.Done()
		m.runSoulseekFeed(ctx)
	}()
	slots := make(chan struct{}, m.deps.Jobs)
	freeSlotAndWake := func() {
		<-slots
		m.poke()
	}
	for {
	claim:
		for ctx.Err() == nil {
			select {
			case slots <- struct{}{}:
			default:
				break claim
			}
			j, err := m.Claim(ctx)
			if err != nil || j == nil {
				<-slots
				if err != nil {
					slog.Error("claiming a job", "err", err)
				}
				break
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer freeSlotAndWake()
				m.work(ctx, *j)
			}()
		}
		select {
		case <-ctx.Done():
			return nil
		case <-m.wake:
		case <-tick.C:
			m.startCheck(ctx, false, &wg)
		case <-m.recheck:
			m.startCheck(ctx, true, &wg)
		case id := <-m.recheckTrack:
			wg.Add(1)
			go func() {
				defer wg.Done()
				m.checkWantedTrack(ctx, id)
			}()
		}
	}
}

func (m *Manager) checkWantedTrack(ctx context.Context, id int64) {
	if _, busy := m.checkingTracks.LoadOrStore(id, true); busy {
		return
	}
	defer m.checkingTracks.Delete(id)
	w, err := m.GetWanted(ctx, id)
	if errors.Is(err, ErrWantedNotFound) {
		return
	}
	if err != nil {
		slog.Error("reading a wanted track", "id", id, "err", err)
		return
	}
	m.lookForWanted(ctx, []Wanted{w})
	m.moveToFrontForSoulseek(id)
}

// checkWanted looks for the wanted tracks that are due, or all with force.
func (m *Manager) checkWanted(ctx context.Context, force bool) {
	every, scheduled, err := m.wantSchedule(ctx)
	if err != nil {
		slog.Error("reading the wanted schedule", "err", err)
		return
	}
	if !scheduled && !force {
		return
	}
	all, err := m.ListWanted(ctx)
	if err != nil {
		slog.Error("listing wanted tracks", "err", err)
		return
	}
	var due []Wanted
	for _, w := range all {
		last := w.AddedAt
		if w.CheckedAt != nil {
			last = *w.CheckedAt
		}
		if force || time.Since(last) >= every {
			due = append(due, w)
		}
	}
	if len(due) > 0 {
		m.lookForWanted(ctx, due)
	}
}

// lookForWanted queues a track now in the catalogue as a picked track and drops
// it from the list, as it does one the library has gained. One still missing is
// looked for on Soulseek, when that is set up.
func (m *Manager) lookForWanted(ctx context.Context, due []Wanted) {
	d := m.deps
	if err := m.scan(ctx); err != nil {
		slog.Error("scanning the library for wanted tracks", "err", err)
		return
	}
	search := d.Search
	if m.catalogueGated(ctx) {
		search = noSearch{}
	}
	var holding, rest []Wanted
	for _, w := range due {
		if w.LossyPath != "" {
			holding = append(holding, w)
		} else {
			rest = append(rest, w)
		}
	}
	found := 0
	look := func(ws []Wanted, lib resolve.Library) {
		tracks := make([]track.Track, len(ws))
		for i, w := range ws {
			tracks[i] = w.Track()
		}
		resolve.Resolve(ctx, tracks, lib, search, d.Workers, func(it resolve.Item) {
			if ctx.Err() != nil {
				return
			}
			if m.settleWanted(ctx, ws[it.Pos], it) {
				found++
			}
		})
	}
	look(rest, d.Library)
	look(holding, losslessOnly{d.Library})
	if ctx.Err() != nil {
		return
	}
	slog.Info("wanted tracks checked", "checked", len(due), "queued", found)
}

// settleWanted acts on one wanted track as soon as it is looked up, so a check
// that is interrupted keeps what it had done. It reports whether the track was
// queued from the catalogue.
func (m *Manager) settleWanted(ctx context.Context, w Wanted, it resolve.Item) (queued bool) {
	if w.LossyPath != "" {
		if it.Status == resolve.Need && w.Catalogue != CatalogueLossy && m.sessionUsable(ctx) {
			_, _, err := m.submitTrack(ctx, it.Track.ISRC, it.Track.Title, it.Track.Artists, w.Origin, w.key)
			if err == nil {
				return true
			}
			slog.Error("queueing a FLAC for an MP3", "title", w.Title, "err", err)
		}
		m.queueSoulseekLater([]Wanted{w})
		if err := m.CheckedWanted(ctx, w.ID, w.Reason); err != nil {
			slog.Error("updating a wanted track", "title", w.Title, "err", err)
		}
		return false
	}
	var err error
	switch it.Status {
	case resolve.Need:
		if w.Catalogue == CatalogueLossy || (w.Catalogue == CatalogueNeedsSession && !m.sessionUsable(ctx)) {
			m.queueSoulseekLater([]Wanted{w})
			err = m.CheckedWanted(ctx, w.ID, w.Reason)
			break
		}
		err = m.markThenQueue(ctx, w, it.Track)
		queued = err == nil
	case resolve.Have:
		m.placed(ctx, w.key, m.deps.Layout.Rel(it.Path), w.Origin, false)
		fallthrough
	case resolve.Duplicate:
		err = m.DeleteWanted(ctx, w.ID)
	case resolve.NoMatch, resolve.Ambiguous:
		m.queueSoulseekLater([]Wanted{w})
		fallthrough
	default:
		err = m.CheckedWanted(ctx, w.ID, it.Reason)
	}
	if err != nil {
		slog.Error("updating a wanted track", "title", w.Title, "err", err)
	}
	return queued
}

func (m *Manager) markThenQueue(ctx context.Context, w Wanted, found track.Track) error {
	if err := m.CheckedWanted(ctx, w.ID, "found, downloading"); err != nil {
		return err
	}
	_, _, err := m.submitTrack(ctx, found.ISRC, found.Title, found.Artists, w.Origin, w.key)
	if err != nil {
		err = fmt.Errorf("queueing the download: %w", err)
		return errors.Join(err, m.CheckedWanted(ctx, w.ID, err.Error()))
	}
	return nil
}

func (m *Manager) work(root context.Context, j Job) {
	ctx, cancel := context.WithCancel(root)
	run := &running{stop: cancel, liveByPos: map[int]progress{}}
	m.mu.Lock()
	m.running[j.ID] = run
	m.mu.Unlock()
	defer func() {
		cancel()
		m.mu.Lock()
		delete(m.running, j.ID)
		m.mu.Unlock()
	}()

	m.noteJob(j.ID, "started", false)
	err := m.process(ctx, j)

	m.mu.Lock()
	byUser := run.byUser
	m.mu.Unlock()
	// Record the outcome even when the run was cancelled.
	bg, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	switch {
	case root.Err() != nil && !byUser:
		return // shutting down; the job is queued again on the next start
	case byUser && err != nil: // a stop that came after the job finished leaves it done
		m.noteJob(j.ID, "finished: cancelled", false)
		err = m.SetStatus(bg, j.ID, Cancelled, "")
	case err != nil:
		slog.Warn("job failed", "id", j.ID, "url", j.URL, "err", err)
		m.noteJob(j.ID, "finished: failed: "+err.Error(), true)
		err = m.SetStatus(bg, j.ID, Failed, err.Error())
	default:
		status := m.finishedStatus(bg, j.ID)
		m.noteJob(j.ID, "finished: "+string(status), status == Partial)
		err = m.SetStatus(bg, j.ID, status, "")
	}
	if err != nil {
		slog.Error("recording a job's outcome", "id", j.ID, "err", err)
	}
}

func (m *Manager) finishedStatus(ctx context.Context, id int64) Status {
	j, err := m.Get(ctx, id)
	if err != nil {
		slog.Error("counting failed tracks", "id", id, "err", err)
		return Done
	}
	if j.Counts[TrackFailed] > 0 {
		return Partial
	}
	if strings.HasPrefix(j.URL, soulseekPrefix) && j.Counts[TrackDone]+j.Counts[TrackHave] == 0 {
		return Partial
	}
	return Done
}

func (m *Manager) process(ctx context.Context, j Job) error {
	if strings.HasPrefix(j.URL, soulseekPrefix) {
		return m.soulseek(ctx, j)
	}
	d, st := m.deps, m.Store
	began := time.Now()
	if err := m.scan(ctx); err != nil {
		return fmt.Errorf("scanning the library: %w", err)
	}
	m.noteJob(j.ID, fmt.Sprintf("scanned the library in %s", time.Since(began).Round(time.Millisecond)), false)

	var (
		items []resolve.Item
		kind  = library.Single
		m3uID string
		name  string

		wantMissing   bool
		alreadyWanted trackPositions

		wanted    Wanted
		isWanted  bool
		upgrading bool
	)
	if _, picked := strings.CutPrefix(j.URL, pickedPrefix); picked {
		rows, err := st.Tracks(ctx, j.ID)
		if err != nil {
			return err
		}
		if len(rows) != 1 {
			return errors.New("a picked track job has lost its track")
		}
		t, err := resolve.Enrich(ctx, track.Track{Title: rows[0].Title, Artists: rows[0].Artists, ISRC: rows[0].ISRC}, d.Details)
		if err != nil && ctx.Err() == nil && !errors.Is(err, monochrome.ErrNotStocked) {
			slog.Warn("no album details", "isrc", rows[0].ISRC, "err", err)
		}
		var lib resolve.Library = d.Library
		if j.wantedKey != "" {
			if wanted, isWanted, err = m.wantedByKey(ctx, j.wantedKey); err != nil {
				return err
			}
			if upgrading = isWanted && wanted.LossyPath != ""; upgrading {
				lib = losslessOnly{d.Library}
			}
		}
		it, err := resolve.Direct(ctx, t, lib)
		if err != nil {
			return err
		}
		items = []resolve.Item{it}
	} else {
		ref, err := source.Parse(j.URL)
		if err != nil {
			return err
		}
		col, err := source.Fetchers{Spotify: d.Spotify, ListenBrainz: d.ListenBrainz, Mixes: d.Mixes}.Fetch(ctx, ref)
		if err != nil {
			return err
		}
		if err := st.SetCollection(ctx, j.ID, string(col.Kind), col.Name); err != nil {
			return err
		}
		m.noteJob(j.ID, fmt.Sprintf("fetched %q, %d tracks, looking each up", col.Name, len(col.Tracks)), false)
		began = time.Now()
		if err := st.ReplaceTracks(ctx, j.ID, nil); err != nil {
			return err
		}
		if j.Origin == Recommendation {
			if alreadyWanted, err = m.wantedWithinTheCheckInterval(ctx, col.Tracks); err != nil {
				return err
			}
		}
		put := func(it resolve.Item) {
			if err := st.PutTrack(context.WithoutCancel(ctx), j.ID, m.row(it)); err != nil {
				slog.Error("recording a track", "job", j.ID, "pos", it.Pos, "err", err)
			}
		}
		items = make([]resolve.Item, len(col.Tracks))
		var search []track.Track
		var searchPos []int
		for i, t := range col.Tracks {
			if alreadyWanted[i] {
				items[i] = resolve.Item{Pos: i, Track: t, Status: resolve.NoMatch, Reason: "already wanted"}
				put(items[i])
				continue
			}
			search, searchPos = append(search, t), append(searchPos, i)
		}
		found := resolve.Resolve(ctx, search, d.Library, d.Search, d.Workers, func(it resolve.Item) {
			it.Pos = searchPos[it.Pos]
			put(it)
		})
		for _, it := range found {
			it.Pos = searchPos[it.Pos]
			items[it.Pos] = it
		}
		wantMissing = true
		kind = library.KindFor(col.Kind == source.Album)
		if ref.WantsM3U() {
			m3uID, name = ref.ID, col.Name
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	rows := make([]Track, len(items))
	need := 0
	for i, it := range items {
		rows[i] = m.row(it)
		if it.Status == resolve.Need {
			need++
		}
	}
	m.noteJob(j.ID, fmt.Sprintf("looked up %d tracks in %s, %d to download", len(items), time.Since(began).Round(time.Millisecond), need), false)
	if err := st.ReplaceTracks(ctx, j.ID, rows); err != nil {
		return err
	}
	if err := st.SetStatus(ctx, j.ID, Running, ""); err != nil {
		return err
	}

	set := func(pos int, status TrackStatus, path string, bytes int64, reason string) {
		if path != "" {
			path = d.Layout.Rel(path)
		}
		if err := st.SetTrack(context.WithoutCancel(ctx), j.ID, pos, status, path, bytes, reason); err != nil {
			slog.Error("recording a track", "job", j.ID, "pos", pos, "err", err)
		}
	}
	results := m.gate.Run(ctx, items, d.Source, d.Library, download.Options{
		Layout: d.Layout, Kind: kind, Workers: d.Workers, Attempts: d.Attempts, Backoff: d.Backoff,
		Started: func(it resolve.Item) { set(it.Pos, TrackDownloading, "", 0, "") },
		Event:   func(e download.Event) { m.noteTrack(j.ID, e.Item.Track.Title, e.Msg, e.Problem) },
		Bytes: func(it resolve.Item, done, total int64) {
			m.setLive(j.ID, it.Pos, progress{done, total})
		},
		Progress: func(r download.Result) {
			if r.Item.Status != resolve.Need {
				return
			}
			status, reason := trackStatus(r, ctx.Err() != nil)
			set(r.Item.Pos, status, r.Path, r.Bytes, reason)
		},
	})
	j.Origin = latestOrigin(j.Origin, func() (Origin, error) {
		now, err := st.Get(context.WithoutCancel(ctx), j.ID)
		return now.Origin, err
	})
	if wantMissing {
		m.addWanted(ctx, items, results, j.Origin, alreadyWanted)
	}
	m.record(ctx, j, items, results, wantMissing)
	switch {
	case upgrading:
		m.replacedMP3(ctx, wanted, results)
	case isWanted:
		m.settleDownload(ctx, wanted, items[0], results[0])
	}

	if m3uID != "" {
		if paths := download.Placed(items, results); len(paths) > 0 {
			if err := library.WriteM3U(d.Layout.PlaylistPath(name, m3uID), paths); err != nil {
				return fmt.Errorf("writing playlist: %w", err)
			}
		}
	}
	return ctx.Err()
}

const sessionRequiredReason = "Monochrome needs a playback session"

func (m *Manager) settleDownload(ctx context.Context, w Wanted, it resolve.Item, r download.Result) {
	stopped := ctx.Err() != nil
	ctx = context.WithoutCancel(ctx)
	if it.Status == resolve.Have || r.Outcome == download.Downloaded || r.Outcome == download.Exists {
		if err := m.DeleteWanted(ctx, w.ID); err != nil && !errors.Is(err, ErrWantedNotFound) {
			slog.Error("removing a wanted track", "title", w.Title, "err", err)
		}
		return
	}
	reason, catalogue := "the download failed", w.Catalogue
	switch {
	case stopped:
		reason = "the download was stopped"
	case r.Outcome == download.NotStocked:
		reason, catalogue = "not stocked", CatalogueMissing
	case r.Outcome == download.LossyOnly:
		reason, catalogue = "lossy only", CatalogueLossy
	case r.Outcome == download.SessionRequired:
		reason, catalogue = sessionRequiredReason, CatalogueNeedsSession
		m.gateCatalogue(ctx)
		m.rejectSession(ctx)
	case r.Err != nil:
		reason = r.Err.Error()
	}
	if err := errors.Join(m.SetCatalogue(ctx, w.ID, catalogue), m.CheckedWanted(ctx, w.ID, reason)); err != nil {
		slog.Error("updating a wanted track", "title", w.Title, "err", err)
	}
	if catalogue == CatalogueNeedsSession && !stopped {
		w.Catalogue = catalogue
		m.queueSoulseekLater([]Wanted{w})
	}
}

func (m *Manager) addWanted(ctx context.Context, items []resolve.Item, results []download.Result, origin Origin, already trackPositions) {
	ctx = context.WithoutCancel(ctx)
	toSoulseek := map[string]bool{}
	for i, it := range items {
		reason, catalogue := "", CatalogueMissing
		switch {
		case already[i]:
			continue
		case it.Status == resolve.NoMatch:
			reason = it.Reason
		case results[i].Outcome == download.NotStocked:
			reason = "not stocked"
		case results[i].Outcome == download.LossyOnly:
			reason, catalogue = "lossy only", CatalogueLossy
		case results[i].Outcome == download.SessionRequired:
			reason, catalogue = sessionRequiredReason, CatalogueNeedsSession
		default:
			continue
		}
		t := withoutMatchedISRC(it.Track)
		if err := m.Store.addWanted(ctx, t, reason, origin, catalogue); err != nil {
			slog.Error("recording a wanted track", "title", t.Title, "err", err)
			continue
		}
		switch {
		case results[i].Outcome == download.SessionRequired:
			toSoulseek[wantedKey(t)] = true
			m.gateCatalogue(ctx)
			m.rejectSession(ctx)
		case it.Status == resolve.NoMatch:
			toSoulseek[wantedKey(t)] = true
		}
	}
	if len(toSoulseek) == 0 {
		return
	}
	ws, err := m.ListWanted(ctx)
	if err != nil {
		slog.Error("listing wanted tracks for Soulseek", "err", err)
		return
	}
	var feed []Wanted
	for _, w := range ws {
		if toSoulseek[w.key] {
			feed = append(feed, w)
		}
	}
	m.queueSoulseekLater(feed)
}

func (m *Manager) record(ctx context.Context, j Job, items []resolve.Item, results []download.Result, fromLink bool) {
	ctx = context.WithoutCancel(ctx)
	var members []Member
	for i, it := range items {
		path, fresh := "", false
		switch r := results[i]; {
		case r.Path != "" && r.Outcome == download.Downloaded:
			path, fresh = r.Path, true
		case r.Path != "" && r.Outcome == download.Exists:
			path = r.Path
		case it.Status == resolve.Have:
			path = it.Path
		}
		if path != "" {
			path = m.deps.Layout.Rel(path)
		}
		key := j.wantedKey
		if fromLink {
			key = wantedKey(withoutMatchedISRC(it.Track))
			members = append(members, Member{Pos: it.Pos, Title: it.Track.Title, Artists: it.Track.Artists, Path: path, key: key})
		}
		if path != "" {
			m.placed(ctx, key, path, j.Origin, fresh)
		}
	}
	if fromLink && (j.Origin == Recommendation || writesM3U(j.URL)) {
		if err := m.ReplaceMembersKeepingPaths(ctx, j.URL, members); err != nil {
			slog.Error("recording a playlist's tracks", "job", j.ID, "err", err)
		}
	}
}

func (m *Manager) placed(ctx context.Context, key, path string, origin Origin, fresh bool) {
	ctx = context.WithoutCancel(ctx)
	var err error
	switch {
	case origin == Recommendation && fresh:
		var fi os.FileInfo
		if fi, err = os.Stat(filepath.Join(m.deps.Layout.Root, filepath.FromSlash(path))); err == nil {
			err = m.AddProvisional(ctx, path, fi.Size())
		}
	case origin == Requested:
		err = m.Keep(ctx, path)
	}
	var filled []string
	if err == nil && key != "" {
		filled, err = m.FillMembers(ctx, key, path)
	}
	if err != nil {
		slog.Error("recording a placed track", "path", path, "err", err)
	}
	for _, playlist := range filled {
		if !writesM3U(playlist) {
			continue
		}
		if err := m.rewriteM3U(ctx, playlist); err != nil {
			slog.Error("adding a found track to a playlist", "playlist", playlist, "err", err)
		}
	}
}

func writesM3U(link string) bool {
	ref, err := source.Parse(link)
	return err == nil && ref.WantsM3U()
}

func (m *Manager) rewriteM3U(ctx context.Context, playlist string) error {
	ref, err := source.Parse(playlist)
	if err != nil {
		return err
	}
	j, err := m.latest(ctx, playlist)
	if err != nil {
		return err
	}
	members, err := m.Members(ctx, playlist)
	if err != nil {
		return err
	}
	var paths []string
	for _, mb := range members {
		if mb.Path != "" {
			paths = append(paths, filepath.Join(m.deps.Layout.Root, filepath.FromSlash(mb.Path)))
		}
	}
	return library.WriteM3U(m.deps.Layout.PlaylistPath(j.Name, ref.ID), paths)
}

// trackStatus is how a download result shows on its track row. A failure that
// came from the run being cancelled leaves the track pending.
func trackStatus(r download.Result, cancelled bool) (status TrackStatus, reason string) {
	switch {
	case r.Outcome == download.Downloaded, r.Outcome == download.Exists:
		return TrackDone, ""
	case r.Outcome == download.NotStocked:
		return TrackNotStocked, ""
	case r.Outcome == download.LossyOnly:
		return TrackLossyOnly, ""
	case r.Outcome == download.SessionRequired:
		return TrackFailed, sessionRequiredReason
	case r.Err != nil && cancelled:
		return TrackPending, ""
	case r.Err != nil:
		return TrackFailed, r.Err.Error()
	}
	return TrackFailed, ""
}

func (m *Manager) row(it resolve.Item) Track {
	t := Track{
		Pos: it.Pos, Title: it.Track.Title, Artists: it.Track.Artists, Album: it.Track.Album,
		ISRC: it.Track.ISRC, Reason: it.Reason,
	}
	switch it.Status {
	case resolve.Need:
		t.Status = TrackPending
	case resolve.Have:
		t.Status, t.Path = TrackHave, m.deps.Layout.Rel(it.Path)
	case resolve.NoMatch:
		t.Status = TrackNoMatch
	case resolve.Ambiguous:
		t.Status = TrackAmbiguous
	case resolve.Duplicate:
		t.Status = TrackDuplicate
	default:
		t.Status = TrackFailed
	}
	return t
}
