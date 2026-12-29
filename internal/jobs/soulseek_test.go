package jobs

import (
	"bytes"
	"context"
	"encoding/binary"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dhowden/tag"
	"github.com/jigsmiths/dredge/internal/library"
	"github.com/jigsmiths/dredge/internal/monochrome"
	"github.com/jigsmiths/dredge/internal/slskd"
	"github.com/jigsmiths/dredge/internal/track"
)

// flacOfLength is a FLAC whose STREAMINFO declares ms milliseconds at 44.1kHz.
func flacOfLength(ms int) []byte {
	info := make([]byte, 34)
	samples := uint64(ms) * 44100 / 1000
	binary.BigEndian.PutUint64(info[10:18], uint64(44100)<<44|uint64(1)<<41|uint64(15)<<36|samples)
	b := append([]byte("fLaC"), 0x80, 0, 0, 34)
	b = append(b, info...)
	return append(b, "AUDIO"...)
}

// mp3OfLength is MPEG-1 Layer III frames, 417 bytes of 26.12ms each, adding up to about ms.
func mp3OfLength(ms int) []byte {
	frame := make([]byte, 417)
	copy(frame, []byte{0xFF, 0xFB, 0x90, 0x00})
	return bytes.Repeat(frame, ms*44100/1000/1152)
}

// fakeSoulseek "downloads" a FLAC, or an MP3 when mp3 is set, of length ms into its own folder, as slskd does.
type fakeSoulseek struct {
	t    *testing.T
	ms   int
	mp3  bool
	err  error
	mu   sync.Mutex
	asks []track.Track
	dirs []string

	lossyOK []bool
}

func (f *fakeSoulseek) Fetch(_ context.Context, t track.Track, lossyOK bool, progress func(done, total int64)) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asks = append(f.asks, t)
	f.lossyOK = append(f.lossyOK, lossyOK)
	if f.err != nil {
		return "", f.err
	}
	if f.mp3 && !lossyOK {
		return "", slskd.NoFile{Tally: slskd.Tally{Users: 1, Files: 1, MP3: 1}}
	}
	dir := filepath.Join(f.t.TempDir(), "dredge", "batch")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		f.t.Fatal(err)
	}
	f.dirs = append(f.dirs, dir)
	path, body := filepath.Join(dir, "01 - ashe - stop the wedding.flac"), flacOfLength(f.ms)
	if f.mp3 {
		path, body = filepath.Join(dir, "01 - ashe - stop the wedding.mp3"), mp3OfLength(f.ms)
	}
	if err := os.WriteFile(path, body, 0o644); err != nil {
		f.t.Fatal(err)
	}
	progress(100, 100)
	return path, nil
}

func (f *fakeSoulseek) fetched() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.asks)
}

var stopTheWedding = track.Track{Title: "Stop The Wedding!", Artists: []string{"Ashe"}, Album: "Stop The Wedding!", DurationMS: 198000, ISRC: "USAT22604492"}

func soulseekRig(t *testing.T, s *fakeSoulseek) *rig {
	r := newRig(t)
	s.t = t
	r.m.deps.Soulseek = s
	if err := r.m.AddWanted(context.Background(), stopTheWedding, "added by name"); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *rig) onlyJob() Job {
	r.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		js, err := r.m.List(context.Background(), "")
		if err != nil || len(js) > 1 {
			r.t.Fatalf("jobs = %+v err=%v, want one", js, err)
		}
		if len(js) == 1 {
			return r.waitFor(js[0].ID, Done, Partial, Failed)
		}
		if time.Now().After(deadline) {
			r.t.Fatal("no job was queued")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestAWantedTrackMissingFromTheCatalogueIsFetchedFromSoulseek(t *testing.T) {
	s := &fakeSoulseek{ms: 198400}
	r := soulseekRig(t, s)
	r.start()
	r.m.CheckWanted()

	j := r.onlyJob()
	if j.Status != Done || j.Counts[TrackDone] != 1 || j.URL[:len(soulseekPrefix)] != soulseekPrefix {
		t.Fatalf("job = %+v, want a done Soulseek job", j)
	}
	r.waitWanted("emptied", func(ws map[string]Wanted) bool { return len(ws) == 0 })

	tags := fileTags(t, filepath.Join(r.root, "Singles/Ashe/Stop The Wedding!.flac"))
	if tags.Title != "Stop The Wedding!" || tags.ISRC != "USAT22604492" || tags.Album != "Stop The Wedding!" || tags.AlbumArtist != "Ashe" {
		t.Errorf("tags = %+v, want the wanted entry's", tags)
	}
	if _, err := os.Stat(s.dirs[0]); !os.IsNotExist(err) {
		t.Errorf("slskd's folder was left behind: %v", err)
	}
	if p, ok, _ := r.m.deps.Library.ByISRC(context.Background(), "USAT22604492"); !ok {
		t.Errorf("not indexed: %q", p)
	}
}

type shutdownOnAdd struct {
	Library
	shutdown context.CancelFunc
}

func (l shutdownOnAdd) Add(ctx context.Context, e library.Entry) error {
	l.shutdown()
	return l.Library.Add(ctx, e)
}

func TestAShutdownWhileIndexingASoulseekFileStillRecordsItAsProvisional(t *testing.T) {
	r := newRig(t)
	r.m.deps.Soulseek = &fakeSoulseek{t: t, ms: 198400}
	if err := r.m.Store.addWanted(context.Background(), stopTheWedding, "not stocked", Recommendation, CatalogueMissing); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r.m.deps.Library = shutdownOnAdd{r.m.deps.Library, cancel}
	r.m.CheckWanted()
	if err := r.m.Run(ctx); err != nil {
		t.Fatal(err)
	}

	const path = "Singles/Ashe/Stop The Wedding!.flac"
	if p, ok := r.provisional()[path]; !ok || p.KeptAt != nil {
		t.Errorf("provisional = %+v, want %s, not kept", r.provisional(), path)
	}
}

func TestASoulseekJobShutDownAfterItsTrackIsDoneFinishesOnTheNextStart(t *testing.T) {
	s := &fakeSoulseek{ms: 198400}
	r := soulseekRig(t, s)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	lib := r.m.deps.Library
	r.m.deps.Library = shutdownOnAdd{lib, cancel}
	r.m.CheckWanted()
	if err := r.m.Run(ctx); err != nil {
		t.Fatal(err)
	}

	r.m.deps.Library = lib
	r.start()
	if j := r.onlyJob(); j.Status != Done || j.Error != "" || j.Counts[TrackDone] != 1 {
		t.Errorf("job = %+v, want it done", j)
	}
	if s.fetched() != 1 {
		t.Errorf("Soulseek was asked %d times, want once", s.fetched())
	}
}

func TestAWantedTrackSoulseekOnlyHasAsAnMP3IsFiledAsAnMP3(t *testing.T) {
	s := &fakeSoulseek{ms: 198400, mp3: true}
	r := soulseekRig(t, s)
	r.start()
	r.m.CheckWanted()

	j := r.onlyJob()
	if j.Status != Done || j.Counts[TrackDone] != 1 {
		t.Fatalf("job = %+v, want a done Soulseek job", j)
	}
	ws := r.waitWanted("holding the MP3", func(ws map[string]Wanted) bool {
		for _, w := range ws {
			return w.LossyPath != ""
		}
		return false
	})
	for _, w := range ws {
		if w.LossyPath != "Singles/Ashe/Stop The Wedding!.mp3" || !strings.Contains(w.Reason, "looking for a FLAC") {
			t.Errorf("wanted = %+v, want it kept for a FLAC with the MP3's path", w)
		}
	}

	dst := filepath.Join(r.root, "Singles/Ashe/Stop The Wedding!.mp3")
	f, err := os.Open(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	m, err := tag.ReadFrom(f)
	if err != nil {
		t.Fatal(err)
	}
	if m.Title() != "Stop The Wedding!" || m.Album() != "Stop The Wedding!" || m.AlbumArtist() != "Ashe" || m.Raw()["TSRC"] != "USAT22604492" {
		t.Errorf("tags = %q %q %q %v, want the wanted entry's", m.Title(), m.Album(), m.AlbumArtist(), m.Raw()["TSRC"])
	}
	if ts := r.tracks(j.ID); !strings.Contains(ts["Stop The Wedding!"].Reason, "MP3") {
		t.Errorf("reason = %q, want it to say the file is an MP3", ts["Stop The Wedding!"].Reason)
	}
	if p, ok, _ := r.m.deps.Library.ByISRC(context.Background(), "USAT22604492"); !ok || !strings.HasSuffix(p, ".mp3") {
		t.Errorf("indexed as %q %v, want the MP3", p, ok)
	}
}

func TestAnMP3OfTheWrongLengthIsNotFiled(t *testing.T) {
	r := soulseekRig(t, &fakeSoulseek{ms: 240000, mp3: true})
	r.start()
	r.m.CheckWanted()

	if j := r.onlyJob(); j.Status != Partial || j.Counts[TrackFailed] != 1 {
		t.Fatalf("job = %+v, want a failed track", j)
	}
	if _, err := os.Stat(filepath.Join(r.root, "Singles/Ashe/Stop The Wedding!.mp3")); !os.IsNotExist(err) {
		t.Errorf("a file was filed anyway: %v", err)
	}
}

func TestATrackTheCatalogueOnlyHasAsAACIsLookedForOnSoulseek(t *testing.T) {
	r := newRig(t)
	r.m.deps.Soulseek = &fakeSoulseek{t: t, ms: 200000}
	if err := r.m.Store.addWanted(context.Background(), tr("Barracuda", "Heart"), "lossy only", Requested, CatalogueLossy); err != nil {
		t.Fatal(err)
	}
	r.start()
	r.m.CheckWanted()

	if j := r.onlyJob(); j.Status != Done || !strings.HasPrefix(j.URL, soulseekPrefix) {
		t.Fatalf("job = %+v, want a done Soulseek job and no catalogue job", j)
	}
	r.waitWanted("emptied", func(ws map[string]Wanted) bool { return len(ws) == 0 })
}

func TestATrackTheCatalogueWillNotServeWithoutASessionGoesStraightToSoulseek(t *testing.T) {
	r := newRig(t)
	s := &fakeSoulseek{t: t, ms: 200000}
	r.m.deps.Soulseek = s
	r.src.failFor = map[string]error{"ISRC1": monochrome.ErrSessionRequired}
	r.start()
	j := r.submit(plID2)
	r.waitFor(j.ID, Done, Partial)

	r.waitWanted("emptied", func(ws map[string]Wanted) bool { return len(ws) == 0 })
	if s.fetched() != 1 {
		t.Errorf("Soulseek was asked %d times, want once without a wanted check", s.fetched())
	}
	if ts := r.tracks(j.ID); ts["Barracuda"].Status != TrackFailed {
		t.Errorf("Barracuda = %+v, want it shown as failed on the catalogue job", ts["Barracuda"])
	}
}

func TestATrackWithNoCatalogueMatchGoesStraightToSoulseek(t *testing.T) {
	r := newRig(t)
	s := &fakeSoulseek{t: t, ms: 200000}
	r.m.deps.Soulseek = s
	r.start()
	j := r.submit(plID)
	r.waitFor(j.ID, Done, Partial)

	r.waitWanted("lost Unknown", func(ws map[string]Wanted) bool { _, ok := ws["Unknown"]; return !ok })
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.asks) != 1 || s.asks[0].Title != "Unknown" {
		t.Errorf("Soulseek was asked for %+v, want Unknown once without a wanted check", s.asks)
	}
}

func TestAWantedTrackStaysWhenSoulseekHasNoFileThatFits(t *testing.T) {
	r := soulseekRig(t, &fakeSoulseek{err: slskd.ErrNoFile})
	r.start()
	r.m.CheckWanted()

	if j := r.onlyJob(); j.Status != Partial || j.Counts[TrackNoMatch] != 1 {
		t.Errorf("job = %+v, want partial with the track not matched", j)
	}
	ws := r.waitWanted("checked", func(ws map[string]Wanted) bool {
		return ws["Stop The Wedding!"].Reason == "no FLAC on Soulseek fits"
	})
	if len(ws) != 1 {
		t.Errorf("wanted = %+v, want the track kept", ws)
	}
}

func TestAFileOfTheWrongLengthIsNotFiled(t *testing.T) {
	s := &fakeSoulseek{ms: 240000}
	r := soulseekRig(t, s)
	r.start()
	r.m.CheckWanted()

	if j := r.onlyJob(); j.Status != Partial || j.Counts[TrackFailed] != 1 {
		t.Errorf("job = %+v, want the track failed", j)
	}
	if _, err := os.Stat(filepath.Join(r.root, "Singles/Ashe")); !os.IsNotExist(err) {
		t.Errorf("something was filed: %v", err)
	}
	if _, err := os.Stat(s.dirs[0]); !os.IsNotExist(err) {
		t.Errorf("slskd's folder was left behind: %v", err)
	}
	r.waitWanted("checked", func(ws map[string]Wanted) bool { return ws["Stop The Wedding!"].CheckedAt != nil })
}

func TestFilingNeverReplacesWhatTheCheckDidNotSee(t *testing.T) {
	r := newRig(t)
	dst := filepath.Join(r.root, "Singles/Ashe/Stop The Wedding!.flac")
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(r.root, "elsewhere.flac"), dst); err != nil {
		t.Skip("no symlinks here:", err)
	}
	src := filepath.Join(t.TempDir(), "from soulseek.flac")
	if err := os.WriteFile(src, flacOfLength(198000), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.m.file(context.Background(), stopTheWedding, src); err == nil {
		t.Error("want an error: something is at the path")
	}
	if fi, err := os.Lstat(dst); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("what was at the path was replaced: %v, %v", fi, err)
	}
	if left, _ := os.ReadDir(filepath.Dir(dst)); len(left) != 1 {
		t.Errorf("folder holds %d entries, want only what was there", len(left))
	}
}

func TestOnlyAWantedTrackWithALengthGoesToSoulseek(t *testing.T) {
	s := &fakeSoulseek{t: t, ms: 198000}
	r := newRig(t)
	r.m.deps.Soulseek = s
	if err := r.m.Want(context.Background(), "stop the wedding", []string{"ashe"}); err != nil {
		t.Fatal(err)
	}
	r.start()
	r.m.CheckWanted()
	r.waitWanted("checked", func(ws map[string]Wanted) bool { return ws["stop the wedding"].CheckedAt != nil })
	if js, _ := r.m.List(context.Background(), ""); len(js) != 0 || s.fetched() != 0 {
		t.Errorf("jobs = %+v, fetched %d, want nothing without a length", js, s.fetched())
	}
}

type logBuf struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *logBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func captureLogs(t *testing.T) *logBuf {
	t.Helper()
	buf := &logBuf{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return buf
}

func TestEverySoulseekOutcomeIsLogged(t *testing.T) {
	cases := []struct {
		name string
		s    *fakeSoulseek
		want []string
	}{
		{"filed", &fakeSoulseek{ms: 198000}, []string{
			`level=INFO msg="soulseek track finished"`, `outcome=done`, `path="Singles/Ashe/Stop The Wedding!.flac"`, `bytes=`,
		}},
		{"nothing fits", &fakeSoulseek{err: slskd.ErrNoFile}, []string{
			`level=WARN msg="soulseek track finished"`, `outcome=no_match`, `reason="no FLAC on Soulseek fits"`,
		}},
		{"nothing fits and why", &fakeSoulseek{err: slskd.NoFile{Tally: slskd.Tally{Users: 3, Files: 4}}}, []string{
			`level=WARN msg="soulseek track finished"`, `outcome=no_match`, `reason="no FLAC on Soulseek fits: 4 files from 3 users, none FLAC"`,
		}},
		{"wrong length", &fakeSoulseek{ms: 240000}, []string{
			`level=WARN msg="soulseek track finished"`, `outcome=failed`, `err="the file is 4m0s long, wanted 3m18s"`,
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			logs := captureLogs(t)
			r := soulseekRig(t, c.s)
			r.start()
			r.m.CheckWanted()
			r.onlyJob()
			got := logs.String()
			for _, w := range append([]string{`msg="soulseek job queued"`, `msg="soulseek job started"`, `title="Stop The Wedding!"`, `artist=Ashe`}, c.want...) {
				if !strings.Contains(got, w) {
					t.Errorf("logs lack %s:\n%s", w, got)
				}
			}
		})
	}
}
