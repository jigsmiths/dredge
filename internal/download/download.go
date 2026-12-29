// Package download fetches the tracks that resolve marked as needed, tags
// them and files them in the library.
package download

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jigsmiths/dredge/internal/flacmeta"
	"github.com/jigsmiths/dredge/internal/library"
	"github.com/jigsmiths/dredge/internal/match"
	"github.com/jigsmiths/dredge/internal/monochrome"
	"github.com/jigsmiths/dredge/internal/pool"
	"github.com/jigsmiths/dredge/internal/resolve"
	"github.com/jigsmiths/dredge/internal/track"
)

type Source interface {
	Find(ctx context.Context, isrc, artist, title string) (monochrome.Track, error)
	Download(ctx context.Context, t monochrome.Track, w io.Writer) (int64, error)
	Artwork(ctx context.Context, t monochrome.Track) ([]byte, error)
}

type Recorder interface {
	Add(ctx context.Context, e library.Entry) error
}

type Outcome int

const (
	Downloaded Outcome = iota
	Exists             // a file is already at the destination; left alone
	NotStocked         // the catalogue does not have the recording
	Skipped            // nothing to download for this item
	LossyOnly          // the catalogue only serves it as AAC
	SessionRequired
	Failed
)

func (o Outcome) String() string {
	switch o {
	case Downloaded:
		return "downloaded"
	case Exists:
		return "exists"
	case NotStocked:
		return "not_stocked"
	case Skipped:
		return "skipped"
	case LossyOnly:
		return "lossy_only"
	case SessionRequired:
		return "session_required"
	}
	return "failed"
}

type Result struct {
	Item    resolve.Item
	Outcome Outcome
	Path    string
	Bytes   int64
	Err     error
}

const DefaultAttempts = 3

type Options struct {
	Layout   library.Layout
	Kind     library.Kind
	Workers  int
	Attempts int                       // tries per track; 3 if zero
	Backoff  func(n int) time.Duration // wait before retry n; 3s times n if nil
	RateWait func(rateLimits int, retryAfter time.Duration) time.Duration
	Progress func(Result)                             // called once per item, one at a time
	Started  func(resolve.Item)                       // called when a Need item begins, one at a time with Progress
	Bytes    func(it resolve.Item, done, total int64) // bytes received so far; total is -1 if unknown. Called from several goroutines
	Event    func(Event)                              // one line per step of a Need item, one at a time
}

type Event struct {
	Item    resolve.Item
	Msg     string
	Problem bool
}

func (o Options) attempts() int {
	if o.Attempts < 1 {
		return DefaultAttempts
	}
	return o.Attempts
}

func (o Options) backoff(n int) time.Duration {
	if o.Backoff != nil {
		return o.Backoff(n)
	}
	return time.Duration(n) * 3 * time.Second
}

const (
	maxRateWaits = 5
	maxRateWait  = 5 * time.Minute
)

func (o Options) rateWait(rateLimits int, retryAfter time.Duration) time.Duration {
	if o.RateWait != nil {
		return o.RateWait(rateLimits, retryAfter)
	}
	d := maxRateWait
	if rateLimits < 5 {
		d = 30 * time.Second << (rateLimits - 1)
	}
	return min(max(d, retryAfter), maxRateWait)
}

const (
	maxGatewayRetries      = 5
	gatewayBackoffMultiple = 3
)

func (o Options) gatewayWait(n int) time.Duration { return gatewayBackoffMultiple * o.backoff(n) }

type sharedCooldown struct {
	mu    sync.Mutex
	until time.Time
}

func (c *sharedCooldown) extend(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if t := time.Now().Add(d); t.After(c.until) {
		c.until = t
	}
}

func (c *sharedCooldown) wait(ctx context.Context) error {
	for {
		c.mu.Lock()
		left := time.Until(c.until)
		c.mu.Unlock()
		if left <= 0 {
			return ctx.Err()
		}
		if err := wait(ctx, left); err != nil {
			return err
		}
	}
}

type Gate struct {
	cool sharedCooldown
}

// Run downloads the Need items with at most Workers at once and returns a
// result per item, in order. One item failing never affects the others.
func Run(ctx context.Context, items []resolve.Item, src Source, rec Recorder, opt Options) []Result {
	return new(Gate).Run(ctx, items, src, rec, opt)
}

// Run is the package Run for runs that may overlap with others on g.
func (g *Gate) Run(ctx context.Context, items []resolve.Item, src Source, rec Recorder, opt Options) []Result {
	var progress sync.Mutex
	report := func(r Result) {
		if opt.Progress != nil {
			progress.Lock()
			defer progress.Unlock()
			opt.Progress(r)
		}
	}
	res := pool.Map(ctx, opt.Workers, items, func(ctx context.Context, it resolve.Item) (Result, error) {
		note := func(msg string, problem bool) {
			if opt.Event != nil && it.Status == resolve.Need {
				progress.Lock()
				defer progress.Unlock()
				opt.Event(Event{Item: it, Msg: msg, Problem: problem})
			}
		}
		if it.Status == resolve.Need {
			slog.Info("track started", "title", it.Track.Title, "artist", firstArtist(it.Track))
			if opt.Started != nil {
				progress.Lock()
				opt.Started(it)
				progress.Unlock()
			}
			note("started", false)
		}
		began := time.Now()
		r := one(ctx, it, src, rec, opt, &g.cool, note)
		took := time.Since(began)
		logResult(r, took)
		if msg, problem := outcomeMsg(r, took); msg != "" {
			note(msg, problem)
		}
		report(r)
		return r, nil
	})
	out := make([]Result, len(items))
	for i, r := range res {
		out[i] = r.Value
		if r.Err != nil { // never started: the context ended first
			out[i] = Result{Item: items[i], Outcome: Failed, Err: r.Err}
			logResult(out[i], 0)
			report(out[i])
		}
	}
	return out
}

func outcomeMsg(r Result, took time.Duration) (msg string, problem bool) {
	switch {
	case r.Err != nil:
		return "failed: " + r.Err.Error(), true
	case r.Outcome == Downloaded:
		return fmt.Sprintf("downloaded, %.1f MB in %s", float64(r.Bytes)/1e6, took.Round(100*time.Millisecond)), false
	case r.Outcome == Exists:
		return "already in the library", false
	case r.Outcome == NotStocked:
		return "not stocked by the catalogue", true
	case r.Outcome == LossyOnly:
		return "the catalogue only has it as AAC", true
	case r.Outcome == SessionRequired:
		return "the catalogue needs a playback session to download", true
	}
	return "", false
}

func firstArtist(t track.Track) string {
	if len(t.Artists) == 0 {
		return ""
	}
	return t.Artists[0]
}

// logResult writes one line for a track's outcome, at Warn when it needs a look.
func logResult(r Result, took time.Duration) {
	t := r.Item.Track
	args := []any{"title", t.Title, "artist", firstArtist(t), "outcome", r.Outcome.String()}
	level := slog.LevelInfo
	switch {
	case r.Outcome == Skipped:
		args = append(args, "status", r.Item.Status.String())
		if r.Item.Reason != "" {
			args = append(args, "reason", r.Item.Reason)
		}
	case r.Outcome == Failed || r.Err != nil:
		level = slog.LevelWarn
		args = append(args, "err", r.Err)
	case r.Outcome == LossyOnly, r.Outcome == SessionRequired:
		level = slog.LevelWarn
	case r.Outcome == Downloaded:
		args = append(args, "bytes", r.Bytes, "took", took.Round(time.Millisecond))
	}
	slog.Log(context.Background(), level, "track finished", args...)
}

func one(ctx context.Context, it resolve.Item, src Source, rec Recorder, opt Options, cool *sharedCooldown, note func(string, bool)) Result {
	if it.Status != resolve.Need {
		return Result{Item: it, Outcome: Skipped, Path: it.Path}
	}
	fail := func(format string, args ...any) Result {
		return Result{Item: it, Outcome: Failed, Err: fmt.Errorf(format, args...)}
	}

	dst := opt.Layout.Path(opt.Kind, it.Track)
	if library.Exists(dst) {
		return taken(it, dst)
	}
	var mono monochrome.Track
	if it.Found != nil {
		mono = *it.Found
	} else {
		var err error
		mono, err = src.Find(ctx, it.Track.ISRC, firstArtist(it.Track), it.Track.Title)
		if errors.Is(err, monochrome.ErrNotStocked) {
			return Result{Item: it, Outcome: NotStocked}
		}
		if err != nil {
			return fail("find: %w", err)
		}
	}
	cover, err := src.Artwork(ctx, mono) // a missing cover is not worth failing for
	if err != nil && ctx.Err() == nil {
		slog.Warn("no cover art", "title", it.Track.Title, "err", err)
	}

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fail("%w", err)
	}
	fctx := monochrome.WithDrops(ctx, func(at, total int64, _ error) {
		note(fmt.Sprintf("connection dropped at %.1f MB of %.1f MB, resuming", float64(at)/1e6, float64(total)/1e6), false)
	})
	if opt.Bytes != nil {
		fctx = monochrome.WithProgress(fctx, func(done, total int64) { opt.Bytes(it, done, total) })
	}
	wantMS := it.Track.DurationMS
	if wantMS == 0 {
		wantMS = mono.DurationMS
	}
	tmp, err := fetch(fctx, src, mono, filepath.Dir(dst), tagsFor(it, cover), wantMS, opt, cool, note)
	if errors.Is(err, monochrome.ErrLossyOnly) {
		return Result{Item: it, Outcome: LossyOnly}
	}
	if errors.Is(err, monochrome.ErrSessionRequired) {
		return Result{Item: it, Outcome: SessionRequired}
	}
	if err != nil {
		return fail("download: %w", err)
	}
	placed := false
	defer func() {
		if !placed {
			_ = os.Remove(tmp)
		}
	}()

	err = library.MoveWithoutReplacing(tmp, dst)
	if errors.Is(err, fs.ErrExist) {
		return taken(it, dst)
	}
	if err != nil {
		return fail("%w", err)
	}
	placed = true

	var size int64
	if fi, err := os.Stat(dst); err == nil {
		size = fi.Size()
	}
	r := Result{Item: it, Outcome: Downloaded, Path: dst, Bytes: size}
	entry := library.Entry{
		Path: dst, ISRC: it.Track.ISRC, Title: it.Track.Title,
		Artists: append(append([]string{}, it.Track.Artists...), it.Track.AlbumArtist),
	}
	if err := rec.Add(context.WithoutCancel(ctx), entry); err != nil {
		r.Outcome, r.Err = Failed, fmt.Errorf("downloaded to %s but not indexed: %w", dst, err)
	}
	return r
}

// fetch downloads into a temp file in dir and returns its path. A transient
// failure, such as the stream errors a long download can hit, is retried from
// the start with a growing wait; a cancelled run is not.
func fetch(ctx context.Context, src Source, mono monochrome.Track, dir string, tags flacmeta.Tags, wantMS int, opt Options, cool *sharedCooldown, note func(string, bool)) (string, error) {
	var err error
	limited, gateways := 0, 0
	for n := 1; n <= opt.attempts(); {
		if serr := cool.wait(ctx); serr != nil {
			return "", serr
		}
		var name string
		if name, err = fetchOnce(ctx, src, mono, dir, tags, wantMS); err == nil {
			return name, nil
		}
		if ctx.Err() != nil || errors.Is(err, monochrome.ErrLossyOnly) || errors.Is(err, monochrome.ErrSessionRequired) || errors.Is(err, errWrongLength) {
			break
		}
		var rl *monochrome.RateLimited
		if errors.As(err, &rl) && limited < maxRateWaits {
			limited++
			d := opt.rateWait(limited, rl.RetryAfter)
			cool.extend(d)
			slog.Warn("rate limited, downloads pause", "track", mono.ID, "for", d)
			note(fmt.Sprintf("rate limited, waiting %s", d), true)
			continue
		}
		var down *monochrome.Unavailable
		if errors.As(err, &down) && gateways < maxGatewayRetries {
			gateways++
			d := opt.gatewayWait(gateways)
			slog.Warn("catalogue unavailable, retrying", "track", mono.ID, "status", down.Status, "in", d)
			note(fmt.Sprintf("catalogue unavailable (HTTP %d), retrying in %s", down.Status, d), true)
			if serr := wait(ctx, d); serr != nil {
				return "", serr
			}
			continue
		}
		slog.Warn("download attempt failed", "track", mono.ID, "attempt", n, "err", err)
		note(fmt.Sprintf("attempt %d of %d failed: %v", n, opt.attempts(), err), true)
		if n++; n <= opt.attempts() {
			if serr := wait(ctx, opt.backoff(n-1)); serr != nil {
				return "", serr
			}
		}
	}
	return "", err
}

// errWrongLength is not retried: another try fetches the same file.
var errWrongLength = errors.New("the file is not the recording that was matched")

func fetchOnce(ctx context.Context, src Source, mono monochrome.Track, dir string, tags flacmeta.Tags, wantMS int) (name string, err error) {
	tmp, err := os.CreateTemp(dir, library.PartPattern)
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if err = stream(ctx, src, mono, tmp, tags); err != nil {
		return "", err
	}
	if err = tmp.Sync(); err != nil {
		return "", err
	}
	if err = tmp.Chmod(0o644); err != nil {
		return "", err
	}
	if err = tmp.Close(); err != nil {
		return "", err
	}
	if err = checkLength(tmp.Name(), wantMS); err != nil {
		return "", err
	}
	return tmp.Name(), nil
}

// checkLength fails a file whose length is outside the match tolerance of wantMS.
func checkLength(path string, wantMS int) error {
	if wantMS <= 0 {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	gotMS, err := flacmeta.DurationMS(f)
	if err != nil {
		return err
	}
	if gotMS == 0 || abs(gotMS-wantMS) <= match.DurationToleranceMS {
		return nil
	}
	return fmt.Errorf("%w: it is %s long, wanted %s", errWrongLength,
		(time.Duration(gotMS) * time.Millisecond).Round(time.Second),
		(time.Duration(wantMS) * time.Millisecond).Round(time.Second))
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func wait(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// taken is the result for a file already at dst: Exists, unless the file is
// tagged as another recording that happens to share the name.
func taken(it resolve.Item, dst string) Result {
	if other := otherISRC(dst, it.Track.ISRC); other != "" {
		return Result{Item: it, Outcome: Failed, Err: fmt.Errorf("a different recording (%s) is already at %s", other, dst)}
	}
	return Result{Item: it, Outcome: Exists, Path: dst}
}

// otherISRC is the ISRC the file at path is tagged with when it differs from
// isrc, and empty when it matches or cannot be told.
func otherISRC(path, isrc string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	t, err := flacmeta.Read(f)
	if err != nil || t.ISRC == "" || isrc == "" || strings.EqualFold(t.ISRC, isrc) {
		return ""
	}
	return t.ISRC
}

func tagsFor(it resolve.Item, cover []byte) flacmeta.Tags {
	t := it.Track
	albumArtist := t.AlbumArtist
	if albumArtist == "" && len(t.Artists) > 0 {
		albumArtist = t.Artists[0]
	}
	return flacmeta.Tags{
		Title: t.Title, Artists: t.Artists, Album: t.Album, AlbumArtist: albumArtist,
		TrackNo: t.TrackNo, DiscNo: t.DiscNo, Date: t.Date, ISRC: t.ISRC, Cover: cover,
	}
}

// stream pipes the download through the tagger into w, so the audio is
// written once and never held in memory.
func stream(ctx context.Context, src Source, mono monochrome.Track, w io.Writer, tags flacmeta.Tags) error {
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		_, err := src.Download(ctx, mono, pw)
		_ = pw.CloseWithError(err)
		done <- err
	}()
	rerr := flacmeta.Rewrite(pr, w, tags)
	_ = pr.CloseWithError(rerr) // frees the downloader if the tagger stopped first
	if derr := <-done; derr != nil {
		return derr
	}
	return rerr
}
