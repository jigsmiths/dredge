package jobs

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jigsmiths/dredge/internal/monochrome"
)

const (
	singleMP3  = "Singles/Ashe/Stop The Wedding!.mp3"
	singleFLAC = "Singles/Ashe/Stop The Wedding!.flac"
)

func (r *rig) waitForJobs(n int) []Job {
	r.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		js, err := r.m.List(context.Background(), "")
		if err != nil {
			r.t.Fatal(err)
		}
		settled := len(js) == n
		for _, j := range js {
			settled = settled && j.Status != Queued && j.Status != Resolving && j.Status != Running
		}
		if settled {
			return js
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("jobs = %+v, want %d settled", js, n)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func keptForAFLAC(ws map[string]Wanted) bool {
	for _, w := range ws {
		return w.LossyPath != ""
	}
	return false
}

func TestAFLACThatTurnsUpReplacesTheMP3(t *testing.T) {
	s := &fakeSoulseek{ms: 198400, mp3: true}
	r := soulseekRig(t, s)
	r.start()
	r.m.CheckWanted()
	r.waitForJobs(1)
	r.waitWanted("holding the MP3", keptForAFLAC)

	s.mu.Lock()
	s.mp3 = false
	s.mu.Unlock()
	r.m.CheckWanted()
	r.waitForJobs(2)
	r.waitWanted("emptied", func(ws map[string]Wanted) bool { return len(ws) == 0 })

	if _, err := os.Stat(filepath.Join(r.root, singleFLAC)); err != nil {
		t.Errorf("the FLAC was not filed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(r.root, singleMP3)); !os.IsNotExist(err) {
		t.Errorf("the MP3 is still in the library: %v", err)
	}
	if _, err := os.Stat(filepath.Join(r.root, ".dredge-trash", singleMP3)); err != nil {
		t.Errorf("the MP3 is not in the trash: %v", err)
	}
	if p, ok, _ := r.m.deps.Library.ByISRC(context.Background(), "USAT22604492"); !ok || filepath.Ext(p) != ".flac" {
		t.Errorf("indexed as %q %v, want the FLAC", p, ok)
	}
}

func mp3Held(t *testing.T) (*rig, *fakeSoulseek) {
	s := &fakeSoulseek{ms: 198400, mp3: true}
	r := soulseekRig(t, s)
	r.m.deps.Session = &fakeSessionHolder{}
	r.start()
	r.m.CheckWanted()
	r.waitForJobs(1)
	r.waitWanted("holding the MP3", keptForAFLAC)
	r.src.mu.Lock()
	r.src.stocked[stopTheWedding.ISRC] = true
	r.src.mu.Unlock()
	r.search.stock("Ashe stop the wedding", cand(stopTheWedding.ISRC, stopTheWedding.Title, "Ashe"))
	return r, s
}

func TestAnMP3IsReplacedFromTheCatalogueWhileTheSessionIsValid(t *testing.T) {
	r, s := mp3Held(t)

	if err := r.m.SaveSession(context.Background(), sessionFor(time.Hour)); err != nil {
		t.Fatal(err)
	}
	r.waitWanted("emptied", func(ws map[string]Wanted) bool { return len(ws) == 0 })
	r.waitForJobs(2)

	if _, err := os.Stat(filepath.Join(r.root, singleFLAC)); err != nil {
		t.Errorf("the FLAC was not filed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(r.root, ".dredge-trash", singleMP3)); err != nil {
		t.Errorf("the MP3 is not in the trash: %v", err)
	}
	if p, ok, _ := r.m.deps.Library.ByISRC(context.Background(), stopTheWedding.ISRC); !ok || filepath.Ext(p) != ".flac" {
		t.Errorf("indexed as %q %v, want the FLAC", p, ok)
	}
	if s.fetched() != 1 {
		t.Errorf("Soulseek was asked %d times, want only for the MP3", s.fetched())
	}
}

func TestAnMP3TheCatalogueOnlyHasAsAACIsNotTriedThereAgain(t *testing.T) {
	r, _ := mp3Held(t)
	r.src.mu.Lock()
	r.src.failFor = map[string]error{stopTheWedding.ISRC: monochrome.ErrLossyOnly}
	r.src.mu.Unlock()

	if err := r.m.SaveSession(context.Background(), sessionFor(time.Hour)); err != nil {
		t.Fatal(err)
	}
	r.waitForJobs(2)
	r.waitWanted("marked lossy", func(ws map[string]Wanted) bool {
		w, ok := ws[stopTheWedding.Title]
		return ok && w.Catalogue == CatalogueLossy && w.LossyPath != ""
	})
}

func TestAnMP3StaysWithSoulseekWithoutASession(t *testing.T) {
	r, s := mp3Held(t)

	r.m.CheckWanted()
	r.waitForJobs(2)

	if s.fetched() != 2 {
		t.Errorf("Soulseek was asked %d times, want it asked for a FLAC again", s.fetched())
	}
	if ws := r.wanted(); !keptForAFLAC(ws) {
		t.Errorf("wanted = %+v, want it kept for a FLAC", ws)
	}
}

func TestLookingForAFLACDoesNotTakeAnotherMP3(t *testing.T) {
	s := &fakeSoulseek{ms: 198400, mp3: true}
	r := soulseekRig(t, s)
	r.start()
	r.m.CheckWanted()
	r.waitForJobs(1)
	r.waitWanted("holding the MP3", keptForAFLAC)

	r.m.CheckWanted()
	r.waitForJobs(2)

	s.mu.Lock()
	asked := append([]bool(nil), s.lossyOK...)
	s.mu.Unlock()
	if len(asked) != 2 || !asked[0] || asked[1] {
		t.Errorf("lossy allowed on each search = %v, want the first to take an MP3 and the second to want a FLAC", asked)
	}
	if ws := r.wanted(); !keptForAFLAC(ws) {
		t.Errorf("wanted = %+v, want it kept for a FLAC", ws)
	}
	if _, err := os.Stat(filepath.Join(r.root, singleMP3)); err != nil {
		t.Errorf("the MP3 was disturbed: %v", err)
	}
}

func TestAReplacedFileKeepsItsPlaylistsAndProvenance(t *testing.T) {
	const radar = "dredge:mix/1"
	ctx := context.Background()
	s := newRig(t).m.Store
	if _, _, err := s.Create(ctx, radar, Recommendation, &Seed{Kind: "playlist", Name: "Radar", Tracks: []Track{{Pos: 0, Title: "Song", Status: TrackNoMatch}}}); err != nil {
		t.Fatal(err)
	}
	if err := s.ReplaceMembersKeepingPaths(ctx, radar, []Member{{Pos: 0, Title: "Song", key: "song", Path: singleMP3}}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddProvisional(ctx, singleMP3, 100); err != nil {
		t.Fatal(err)
	}
	if err := s.Keep(ctx, singleMP3); err != nil {
		t.Fatal(err)
	}

	playlists, err := s.ReplacePath(ctx, singleMP3, singleFLAC)
	if err != nil {
		t.Fatal(err)
	}
	if len(playlists) != 1 || playlists[0] != radar {
		t.Errorf("playlists = %v, want the one that held the MP3", playlists)
	}
	ms, _ := s.Members(ctx, radar)
	if len(ms) != 1 || ms[0].Path != singleFLAC {
		t.Errorf("members = %+v, want the FLAC", ms)
	}
	ps, _ := s.ListProvisional(ctx)
	if len(ps) != 1 || ps[0].Path != singleFLAC || ps[0].KeptAt == nil {
		t.Errorf("provisional = %+v, want the FLAC, still kept", ps)
	}
}
