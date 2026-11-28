// Package scenario tells the recommendations feature as its users live it,
// with the real settings API, poller, job manager, playlist sync, expiry and
// database, a temp music folder, and stand-ins for the outside services that
// keep state from one step to the next.
package scenario

import (
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jigsmiths/dredge/internal/db"
	"github.com/jigsmiths/dredge/internal/jobs"
	"github.com/jigsmiths/dredge/internal/library"
	"github.com/jigsmiths/dredge/internal/listenbrainz"
	"github.com/jigsmiths/dredge/internal/match"
	"github.com/jigsmiths/dredge/internal/monochrome"
	"github.com/jigsmiths/dredge/internal/navidrome"
	"github.com/jigsmiths/dredge/internal/recs"
	"github.com/jigsmiths/dredge/internal/server"
	"github.com/jigsmiths/dredge/internal/slskd"
	"github.com/jigsmiths/dredge/internal/spotify"
	"github.com/jigsmiths/dredge/internal/track"
)

const apiKey = "k"

var start = time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)

func day(n int) time.Time { return start.Add(time.Duration(n) * 24 * time.Hour) }

// song is a track as ListenBrainz or Spotify lists it.
func song(artist, title string) track.Track {
	return track.Track{Title: title, Artists: []string{artist}, Album: title, DurationMS: 200000, SourceID: "mbid-" + strings.ToLower(artist+"-"+title)}
}

func path(t track.Track) string { return "Singles/" + t.Artists[0] + "/" + t.Title + ".flac" }

// ---- Navidrome ----

// navidromeFake is a Navidrome that only learns of a file when scan is called,
// as the real one only does on its own schedule.
type navidromeFake struct {
	mu        sync.Mutex
	root      string
	prefix    string // put before every path, as when it sees the library under another folder
	down      bool
	passwords map[string]string
	songs     map[string]string // path as Navidrome names it, to song id
	ids       int
	stars     map[string][]string // song ids, by user
	lists     map[string]*navidrome.Playlist
	order     []string // playlist ids, oldest first
}

func (f *navidromeFake) scan() {
	f.mu.Lock()
	defer f.mu.Unlock()
	seen := map[string]bool{}
	_ = filepath.WalkDir(f.root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != f.root && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(p, ".flac") {
			rel, _ := filepath.Rel(f.root, p)
			name := f.prefix + filepath.ToSlash(rel)
			seen[name] = true
			if _, ok := f.songs[name]; !ok {
				f.ids++
				f.songs[name] = fmt.Sprintf("song-%d", f.ids)
			}
		}
		return nil
	})
	for name := range f.songs {
		if !seen[name] {
			delete(f.songs, name)
		}
	}
}

func (f *navidromeFake) star(user, path string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, ok := f.songs[f.prefix+path]
	if !ok {
		panic("starring a file Navidrome has not scanned: " + path)
	}
	f.stars[user] = append(f.stars[user], id)
}

func (f *navidromeFake) login(_ context.Context, user, password string) (recs.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return nil, errors.New("navidrome: connection refused")
	}
	if p, ok := f.passwords[user]; !ok || p != password {
		return nil, navidrome.ErrLogin
	}
	return &navidromeSession{f, user}, nil
}

// listsOf are the user's playlists as Navidrome would show them: name and the paths of its songs.
func (f *navidromeFake) listsOf(user string) []navidrome.Playlist {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []navidrome.Playlist
	for _, id := range f.order {
		if p := f.lists[id]; p.Owner == user {
			out = append(out, *p)
		}
	}
	return out
}

func (f *navidromeFake) pathsOf(p navidrome.Playlist) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	byID := map[string]string{}
	for name, id := range f.songs {
		byID[id] = name
	}
	out := []string{}
	for _, id := range p.SongIDs {
		out = append(out, byID[id])
	}
	return out
}

type navidromeSession struct {
	f    *navidromeFake
	user string
}

func (s *navidromeSession) SongByPath(_ context.Context, path string) (navidrome.Song, bool, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	if s.f.down {
		return navidrome.Song{}, false, errors.New("navidrome: connection refused")
	}
	id, ok := s.f.songs[path]
	return navidrome.Song{ID: id, Path: path}, ok, nil
}

func (s *navidromeSession) Starred(context.Context) ([]navidrome.Song, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	if s.f.down {
		return nil, errors.New("navidrome: connection refused")
	}
	var out []navidrome.Song
	for name, id := range s.f.songs {
		if slices.Contains(s.f.stars[s.user], id) {
			out = append(out, navidrome.Song{ID: id, Path: name, Starred: true})
		}
	}
	return out, nil
}

func (s *navidromeSession) Playlist(_ context.Context, id string) (navidrome.Playlist, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	p, ok := s.f.lists[id]
	if !ok {
		return navidrome.Playlist{}, navidrome.ErrNotFound
	}
	return *p, nil
}

func (s *navidromeSession) CreatePlaylist(_ context.Context, name string, ids []string) (string, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	id := fmt.Sprintf("list-%d", len(s.f.order)+1)
	s.f.lists[id] = &navidrome.Playlist{ID: id, Name: name, Owner: s.user, SongIDs: slices.Clone(ids)}
	s.f.order = append(s.f.order, id)
	return id, nil
}

func (s *navidromeSession) SetPlaylistSongs(_ context.Context, id string, ids []string) error {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	p, ok := s.f.lists[id]
	if !ok || p.Owner != s.user {
		return errors.New("navidrome: not authorized")
	}
	if len(ids) > 0 { // the real one ignores an empty replacement
		p.SongIDs = slices.Clone(ids)
	}
	return nil
}

func (s *navidromeSession) UpdatePlaylist(_ context.Context, id, name string, public bool) error {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	p, ok := s.f.lists[id]
	if !ok || p.Owner != s.user {
		return errors.New("navidrome: not authorized")
	}
	p.Name, p.Public = name, public
	return nil
}

// ---- ListenBrainz ----

type listenBrainzFake struct {
	mu        sync.Mutex
	listeners map[string][]listenbrainz.Summary
	playlists map[string]*listenbrainz.Playlist
	n         int
}

// publish gives a listener a new playlist of a type and returns its link.
func (f *listenBrainzFake) publish(listener, patch string, at time.Time, tracks ...track.Track) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n++
	id := fmt.Sprintf("00000000-0000-4000-8000-%012d", f.n)
	name := patch + " for " + listener + ", " + at.Format(time.DateOnly)
	f.playlists[id] = &listenbrainz.Playlist{ID: id, Name: name, Patch: patch, Tracks: tracks}
	f.listeners[listener] = append([]listenbrainz.Summary{{ID: id, Name: name, Patch: patch, Date: at}}, f.listeners[listener]...)
	return listenbrainz.URL(id)
}

func (f *listenBrainzFake) CreatedFor(_ context.Context, user string) ([]listenbrainz.Summary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	l, ok := f.listeners[user]
	if !ok {
		return nil, listenbrainz.ErrNoUser
	}
	return slices.Clone(l), nil
}

func (f *listenBrainzFake) Playlist(_ context.Context, id string) (*listenbrainz.Playlist, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.playlists[id]
	if !ok {
		return nil, errors.New("listenbrainz: playlist not found")
	}
	return p, nil
}

// ---- the catalogue (Monochrome) ----

type catalogue struct {
	mu      sync.Mutex
	known   []match.Candidate
	stocked map[string]bool
	n       int
	hold    chan struct{} // downloads wait here while set
	waiting chan string   // told the ISRC of each download that is held
}

// know lists a recording in search results; stock also makes it downloadable.
func (c *catalogue) know(t track.Track) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, k := range c.known {
		if k.Title == t.Title && k.Artists[0] == t.Artists[0] {
			return k.ISRC
		}
	}
	c.n++
	isrc := fmt.Sprintf("USDRG26%05d", c.n)
	c.known = append(c.known, match.Candidate{ISRC: isrc, Title: t.Title, Artists: t.Artists, DurationMS: t.DurationMS})
	return isrc
}

func (c *catalogue) stock(ts ...track.Track) {
	for _, t := range ts {
		isrc := c.know(t)
		c.mu.Lock()
		c.stocked[isrc] = true
		c.mu.Unlock()
	}
}

func (c *catalogue) Search(_ context.Context, q string, _ int) ([]match.Candidate, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []match.Candidate
	for _, k := range c.known {
		if strings.Contains(strings.ToLower(q), strings.ToLower(k.Title)) {
			out = append(out, k)
		}
	}
	return out, nil
}

func (c *catalogue) Find(_ context.Context, isrc, _, title string) (monochrome.Track, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.stocked[isrc] {
		return monochrome.Track{}, monochrome.ErrNotStocked
	}
	return monochrome.Track{ID: isrc, ISRC: isrc, Title: title}, nil
}

func flac(ms int) []byte {
	info := make([]byte, 34)
	samples := uint64(ms) * 44100 / 1000
	binary.BigEndian.PutUint64(info[10:18], uint64(44100)<<44|uint64(1)<<41|uint64(15)<<36|samples)
	b := append([]byte("fLaC"), 0x80, 0, 0, 34)
	b = append(b, info...)
	return append(b, "AUDIO"...)
}

func (c *catalogue) Download(ctx context.Context, t monochrome.Track, w io.Writer) (int64, error) {
	c.mu.Lock()
	hold, waiting := c.hold, c.waiting
	c.mu.Unlock()
	if hold != nil {
		select {
		case waiting <- t.ISRC:
		default:
		}
		select {
		case <-hold:
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
	b := flac(200000)
	_, err := w.Write(b)
	return int64(len(b)), err
}

func (c *catalogue) Artwork(context.Context, monochrome.Track) ([]byte, error) { return nil, nil }

// ---- Soulseek ----

type soulseekFake struct {
	t      *testing.T
	mu     sync.Mutex
	shared map[string]bool // titles some user shares
}

func (f *soulseekFake) Fetch(_ context.Context, t track.Track, progress func(done, total int64)) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.shared[t.Title] {
		return "", slskd.ErrNoFile
	}
	dir := filepath.Join(f.t.TempDir(), "dredge", "batch")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	p := filepath.Join(dir, "01 - "+t.Title+".flac")
	if err := os.WriteFile(p, flac(t.DurationMS), 0o644); err != nil {
		return "", err
	}
	progress(1, 1)
	return p, nil
}

// ---- Spotify ----

type spotifyFake struct {
	mu    sync.Mutex
	lists map[string]*spotify.Collection
}

func (f *spotifyFake) Fetch(_ context.Context, ref spotify.Ref) (*spotify.Collection, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.lists[ref.ID]
	if !ok {
		return nil, errors.New("spotify: not found")
	}
	return c, nil
}

const spotifyList = "37i9dQZF1DWXRqgorJj26U"

// ---- the world ----

type world struct {
	t    *testing.T
	root string
	conn *sql.DB
	key  string

	nd   *navidromeFake
	lb   *listenBrainzFake
	cat  *catalogue
	slsk *soulseekFake
	spot *spotifyFake

	jobs *jobs.Manager
	recs *recs.Service
	api  http.Handler
	stop func()
}

func newWorld(t *testing.T) *world { return newWorldWithKey(t, apiKey) }

func newWorldWithKey(t *testing.T, key string) *world {
	t.Helper()
	conn, err := db.Connect(filepath.Join(t.TempDir(), "dredge.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	root := t.TempDir()
	w := &world{t: t, root: root, conn: conn, key: key}
	w.nd = &navidromeFake{
		root: root, passwords: map[string]string{"alice": "alice-pw", "bob": "bob-pw"},
		songs: map[string]string{}, stars: map[string][]string{}, lists: map[string]*navidrome.Playlist{},
	}
	w.lb = &listenBrainzFake{listeners: map[string][]listenbrainz.Summary{"alice-lb": nil, "bob-lb": nil}, playlists: map[string]*listenbrainz.Playlist{}}
	w.cat = &catalogue{stocked: map[string]bool{}}
	w.slsk = &soulseekFake{t: t, shared: map[string]bool{}}
	w.spot = &spotifyFake{lists: map[string]*spotify.Collection{}}
	w.boot()
	t.Cleanup(func() { w.stop() })
	return w
}

// boot starts dredge on the database and music folder, as a process start does.
func (w *world) boot() {
	layout := library.Layout{Root: w.root, SinglesDir: "Singles"}
	w.jobs = jobs.NewManager(jobs.NewStore(w.conn), jobs.Deps{
		Spotify: w.spot, ListenBrainz: w.lb, Search: w.cat, Source: w.cat, Soulseek: w.slsk,
		Library: library.NewIndex(w.conn), Layout: layout,
		Workers: 2, Attempts: 1, Poll: 10 * time.Millisecond,
	})
	w.recs = recs.New(recs.Options{
		DB: w.conn, Jobs: w.jobs, Login: w.nd.login, ListenBrainz: w.lb, Secret: "scenario-secret", Open: w.key == "", Layout: layout,
	})
	w.api = server.New(server.Options{Jobs: w.jobs, Recs: w.recs, APIKey: w.key, Search: w.cat})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = w.jobs.Run(ctx); close(done) }()
	w.stop = func() { cancel(); <-done }
}

// restart stops dredge where it is and starts it again.
func (w *world) restart() {
	w.stop()
	w.boot()
}

func (w *world) call(method, path, body string) (int, string) {
	w.t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rd)
	if w.key != "" {
		req.Header.Set("X-Api-Key", w.key)
	}
	rec := httptest.NewRecorder()
	w.api.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// addUser sets a user up on the settings page, following the weekly exploration.
func (w *world) addUser(name string) {
	w.t.Helper()
	body := fmt.Sprintf(`{"navidrome_user":%q,"navidrome_password":%q,"listenbrainz_user":%q}`, name, name+"-pw", name+"-lb")
	if code, raw := w.call("POST", "/api/recs/users", body); code != http.StatusCreated {
		w.t.Fatalf("adding %s: %d %s", name, code, raw)
	}
}

func (w *world) settings(dryRun bool) {
	w.t.Helper()
	body := fmt.Sprintf(`{"grace_days":14,"dry_run":%v,"check_interval":"6h"}`, dryRun)
	if code, raw := w.call("PUT", "/api/recs/settings", body); code != http.StatusOK {
		w.t.Fatalf("settings: %d %s", code, raw)
	}
}

func (w *world) status() recs.Status {
	w.t.Helper()
	code, raw := w.call("GET", "/api/recs", "")
	var st recs.Status
	if err := json.Unmarshal([]byte(raw), &st); code != http.StatusOK || err != nil {
		w.t.Fatalf("status: %d %s %v", code, raw, err)
	}
	return st
}

// settle waits until the job queue is empty.
func (w *world) settle() {
	w.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		js, err := w.jobs.List(context.Background(), "")
		if err != nil {
			w.t.Fatal(err)
		}
		busy := false
		for _, j := range js {
			if j.Status == jobs.Queued || j.Status == jobs.Resolving || j.Status == jobs.Running {
				busy = true
			}
		}
		if !busy {
			return
		}
		if time.Now().After(deadline) {
			w.t.Fatalf("jobs never finished: %+v", js)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// check is one look at ListenBrainz with everything that follows from it:
// new playlists are fetched and their tracks downloaded.
func (w *world) check() {
	w.t.Helper()
	if err := w.recs.Poll(context.Background()); err != nil {
		w.t.Fatalf("poll: %v", err)
	}
	w.settle()
}

// sync is Navidrome's scan followed by dredge's next round.
func (w *world) sync() {
	w.t.Helper()
	w.nd.scan()
	if err := w.recs.Sync(context.Background()); err != nil {
		w.t.Fatalf("sync: %v", err)
	}
}

func (w *world) expire(now time.Time) error {
	w.t.Helper()
	w.nd.scan()
	return w.recs.Expire(context.Background(), now)
}

func (w *world) mustExpire(now time.Time) {
	w.t.Helper()
	if err := w.expire(now); err != nil {
		w.t.Fatalf("expire: %v", err)
	}
}

// lookForWanted has the wanted list checked, and waits for what that queues.
func (w *world) lookForWanted(until func() bool) {
	w.t.Helper()
	w.jobs.CheckWanted()
	deadline := time.Now().Add(10 * time.Second)
	for !until() {
		if time.Now().After(deadline) {
			ws, _ := w.jobs.ListWanted(context.Background())
			w.t.Fatalf("the wanted list never got there: %+v", ws)
		}
		time.Sleep(5 * time.Millisecond)
	}
	w.settle()
}

func (w *world) wanted() []string {
	w.t.Helper()
	ws, err := w.jobs.ListWanted(context.Background())
	if err != nil {
		w.t.Fatal(err)
	}
	out := []string{}
	for _, x := range ws {
		out = append(out, x.Title)
	}
	slices.Sort(out)
	return out
}

func (w *world) exists(rel string) bool {
	_, err := os.Stat(filepath.Join(w.root, filepath.FromSlash(rel)))
	return err == nil
}

// files are the audio files in the library, without the trash.
func (w *world) files() []string {
	w.t.Helper()
	out := []string{}
	_ = filepath.WalkDir(w.root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && p != w.root && strings.HasPrefix(d.Name(), ".") {
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.HasSuffix(p, ".flac") {
			rel, _ := filepath.Rel(w.root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	slices.Sort(out)
	return out
}

func (w *world) provisional() map[string]jobs.Provisional {
	w.t.Helper()
	ps, err := w.jobs.ListProvisional(context.Background())
	if err != nil {
		w.t.Fatal(err)
	}
	out := map[string]jobs.Provisional{}
	for _, p := range ps {
		out[p.Path] = p
	}
	return out
}

// onlyList is the user's one Navidrome playlist.
func (w *world) onlyList(user string) navidrome.Playlist {
	w.t.Helper()
	ls := w.nd.listsOf(user)
	if len(ls) != 1 {
		w.t.Fatalf("%s has %d playlists in Navidrome, want one: %+v", user, len(ls), ls)
	}
	return ls[0]
}

func paths(ts ...track.Track) []string {
	out := []string{}
	for _, t := range ts {
		out = append(out, path(t))
	}
	return out
}

func (w *world) wantList(user string, ts ...track.Track) {
	w.t.Helper()
	if got, want := w.nd.pathsOf(w.onlyList(user)), paths(ts...); !slices.Equal(got, want) {
		w.t.Errorf("%s's playlist has %v, want %v", user, got, want)
	}
}
