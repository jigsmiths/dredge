package jobs

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jigsmiths/dredge/internal/match"
	"github.com/jigsmiths/dredge/internal/monochrome"
	"github.com/jigsmiths/dredge/internal/track"
)

func (r *rig) wanted() map[string]Wanted {
	r.t.Helper()
	ws, err := r.m.ListWanted(context.Background())
	if err != nil {
		r.t.Fatal(err)
	}
	out := map[string]Wanted{}
	for _, w := range ws {
		out[w.Title] = w
	}
	return out
}

func (r *rig) waitWanted(what string, ok func(map[string]Wanted) bool) map[string]Wanted {
	r.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		ws := r.wanted()
		if ok(ws) {
			return ws
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("wanted list never %s: %+v", what, ws)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestASpotifyJobKeepsTheTracksItCouldNotGet(t *testing.T) {
	r := newRig(t)
	r.start()
	r.waitFor(r.submit(plID).ID, Done, Partial)

	ws := r.wanted()
	if len(ws) != 2 {
		t.Fatalf("wanted = %+v, want Unknown and Uprising", ws)
	}
	if w := ws["Unknown"]; w.DurationMS != 200000 || len(w.Artists) != 1 || w.Artists[0] != "Nobody" {
		t.Errorf("Unknown = %+v, want its Spotify length and artist", w)
	}
	if w := ws["Uprising"]; w.Reason != "not stocked" {
		t.Errorf("Uprising reason = %q, want not stocked", w.Reason)
	}

	// running the link again does not list them twice
	j, err := r.m.List(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.m.Retry(context.Background(), j[0].ID); err != nil {
		t.Fatal(err)
	}
	r.waitFor(j[0].ID, Done, Partial)
	if ws := r.wanted(); len(ws) != 2 {
		t.Errorf("after a rerun wanted = %+v, want the same two", ws)
	}
}

func TestAJobKeepsATrackTheCatalogueOnlyHasAsAAC(t *testing.T) {
	r := newRig(t)
	r.src.failFor = map[string]error{"ISRC1": monochrome.ErrLossyOnly}
	r.start()
	r.waitFor(r.submit(plID2).ID, Done, Partial)

	if w, ok := r.wanted()["Barracuda"]; !ok || w.Catalogue != CatalogueLossy {
		t.Errorf("wanted = %+v, want Barracuda kept as lossy in the catalogue", r.wanted())
	}
}

func TestCheckingQueuesAWantedTrackTheCatalogueNowHas(t *testing.T) {
	r := newRig(t)
	const isrc = "USAAA2600001"
	r.search.results["Nobody unknown"] = []match.Candidate{cand(isrc, "Unknown", "Nobody")}
	r.src.stocked[isrc] = true
	if err := r.m.AddWanted(context.Background(), tr("Unknown", "Nobody"), "no match"); err != nil {
		t.Fatal(err)
	}
	r.start()
	r.m.CheckWanted()

	r.waitWanted("emptied", func(ws map[string]Wanted) bool { return len(ws) == 0 })
	js, err := r.m.List(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(js) != 1 || js[0].URL != pickedPrefix+isrc {
		t.Fatalf("jobs = %+v, want one picked job for %s", js, isrc)
	}
	if j := r.waitFor(js[0].ID, Done, Partial, Failed); j.Status != Done || j.Counts[TrackDone] != 1 {
		t.Errorf("job = %+v, want the track downloaded", j)
	}
}

func TestCheckingForgetsAWantedTrackTheLibraryNowHas(t *testing.T) {
	r := newRig(t)
	r.start()
	r.waitFor(r.submit(plID2).ID, Done)
	if err := r.m.AddWanted(context.Background(), tr("Barracuda", "Heart"), "no match"); err != nil {
		t.Fatal(err)
	}
	r.m.CheckWanted()
	r.waitWanted("emptied", func(ws map[string]Wanted) bool { return len(ws) == 0 })
	if js, _ := r.m.List(context.Background(), ""); len(js) != 1 {
		t.Errorf("jobs = %+v, want no new job for a track already had", js)
	}
}

func TestCheckingKeepsAWantedTrackStillMissing(t *testing.T) {
	r := newRig(t)
	if err := r.m.AddWanted(context.Background(), tr("Unknown", "Nobody"), "no match"); err != nil {
		t.Fatal(err)
	}
	r.start()
	r.m.CheckWanted()
	ws := r.waitWanted("checked", func(ws map[string]Wanted) bool { return ws["Unknown"].CheckedAt != nil })
	if len(ws) != 1 {
		t.Errorf("wanted = %+v, want Unknown kept", ws)
	}
}

func TestATrackWantedByNameIsQueuedOnceFound(t *testing.T) {
	r := newRig(t)
	const isrc = "USAAA2600002"
	r.search.results["Ashe stop the wedding"] = []match.Candidate{cand(isrc, "Stop the Wedding", "Ashe")}
	r.src.stocked[isrc] = true
	for _, bad := range [][2]string{{"", "Ashe"}, {"Stop the Wedding", " "}} {
		if err := r.m.Want(context.Background(), bad[0], []string{bad[1]}); !errors.Is(err, ErrInvalid) {
			t.Errorf("Want(%q, %q) = %v, want ErrInvalid", bad[0], bad[1], err)
		}
	}
	if err := r.m.Want(context.Background(), " Stop the Wedding ", []string{"Ashe", ""}); err != nil {
		t.Fatal(err)
	}
	if err := r.m.Want(context.Background(), "stop the wedding", []string{"ashe"}); err != nil {
		t.Fatal(err)
	}
	if ws := r.wanted(); len(ws) != 1 || ws["Stop the Wedding"].Reason != "added by name" {
		t.Fatalf("wanted = %+v, want one entry for Stop the Wedding", ws)
	}

	r.start()
	r.m.CheckWanted()
	r.waitWanted("emptied", func(ws map[string]Wanted) bool { return len(ws) == 0 })
	js, err := r.m.List(context.Background(), "")
	if err != nil || len(js) != 1 || js[0].URL != pickedPrefix+isrc {
		t.Fatalf("jobs = %+v err=%v, want one picked job for %s", js, err, isrc)
	}
}

func TestOnlyDueWantedTracksAreLookedForOnASchedule(t *testing.T) {
	r := newRig(t)
	r.m.deps.WantEvery = time.Hour
	if err := r.m.AddWanted(context.Background(), tr("Unknown", "Nobody"), "no match"); err != nil {
		t.Fatal(err)
	}
	r.m.checkWanted(context.Background(), false)
	if w := r.wanted()["Unknown"]; w.CheckedAt != nil {
		t.Errorf("a track added just now was looked for: %+v", w)
	}
}

func TestASavedWantIntervalAppliesWithoutARestart(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if err := r.m.AddWanted(ctx, tr("Unknown", "Nobody"), "no match"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.m.db.ExecContext(ctx, `UPDATE wanted SET added_at = ?`, time.Now().Add(-2*time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	r.start()
	if err := r.m.SaveWantSettings(ctx, WantSettings{Scheduled: true, CheckInterval: "1h"}); err != nil {
		t.Fatal(err)
	}
	r.waitWanted("looked for", func(ws map[string]Wanted) bool { return ws["Unknown"].CheckedAt != nil })
}

func TestWantSettingsDefaultToTheEnvironmentUntilSaved(t *testing.T) {
	ctx := context.Background()
	for env, want := range map[time.Duration]WantSettings{
		6 * time.Hour: {Scheduled: true, CheckInterval: "6h0m0s"},
		0:             {Scheduled: false, CheckInterval: "24h0m0s"},
	} {
		r := newRig(t)
		r.m.deps.WantEvery = env
		if s, err := r.m.WantSettings(ctx); err != nil || s != want {
			t.Errorf("with DREDGE_WANT_INTERVAL=%v settings = %+v err=%v, want %+v", env, s, err, want)
		}
	}

	r := newRig(t)
	for _, bad := range []string{"soon", "0", "1m", "-1h"} {
		if err := r.m.SaveWantSettings(ctx, WantSettings{Scheduled: true, CheckInterval: bad}); !errors.Is(err, ErrBadWantInterval) {
			t.Errorf("saving %q = %v, want ErrBadWantInterval", bad, err)
		}
	}
	for _, in := range []WantSettings{{Scheduled: true, CheckInterval: "6h0m0s"}, {Scheduled: false, CheckInterval: "1h0m0s"}} {
		if err := r.m.SaveWantSettings(ctx, in); err != nil {
			t.Fatal(err)
		}
		if s, err := r.m.WantSettings(ctx); err != nil || s != in {
			t.Errorf("after saving %+v = %+v err=%v", in, s, err)
		}
	}
}

func TestWantedTracksAreNotLookedForWhenTheScheduleIsOff(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if err := r.m.AddWanted(ctx, tr("Unknown", "Nobody"), "no match"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.m.db.ExecContext(ctx, `UPDATE wanted SET added_at = ?`, time.Now().Add(-2*time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	if err := r.m.SaveWantSettings(ctx, WantSettings{Scheduled: false, CheckInterval: "1h"}); err != nil {
		t.Fatal(err)
	}
	r.m.checkWanted(ctx, false)
	if w := r.wanted()["Unknown"]; w.CheckedAt != nil {
		t.Errorf("looked for with the schedule off: %+v", w)
	}
}

type fakeLookup struct {
	found track.Track
	ok    bool
	err   error
}

func (f fakeLookup) Lookup(_ context.Context, t track.Track) (track.Track, bool, error) {
	if !f.ok {
		return t, false, f.err
	}
	return f.found, true, nil
}

func TestATrackWantedByNameIsLookedUpAndItsRecordingQueued(t *testing.T) {
	r := newRig(t)
	const isrc = "USAAA2600009"
	r.m.deps.Lookup = fakeLookup{ok: true, found: track.Track{
		Title: "Stop The Wedding!", Artists: []string{"Ashe"}, Album: "Stop The Wedding!", DurationMS: 198000, ISRC: isrc,
	}}
	// two releases of about the same length; without the ISRC the lower one would be picked
	r.search.results["Ashe stop the wedding"] = []match.Candidate{
		cand("USAAA2600001", "Stop the Wedding", "Ashe"), cand(isrc, "Stop the Wedding", "Ashe"),
	}
	r.src.stocked[isrc] = true
	if err := r.m.Want(context.Background(), "stop the wedding", []string{"ashe"}); err != nil {
		t.Fatal(err)
	}
	w := r.wanted()["Stop The Wedding!"]
	if w.ISRC != isrc || w.DurationMS != 198000 || w.Album != "Stop The Wedding!" {
		t.Fatalf("wanted = %+v, want the looked-up details", r.wanted())
	}

	r.start()
	r.m.CheckWanted()
	r.waitWanted("emptied", func(ws map[string]Wanted) bool { return len(ws) == 0 })
	js, err := r.m.List(context.Background(), "")
	if err != nil || len(js) != 1 || js[0].URL != pickedPrefix+isrc {
		t.Fatalf("jobs = %+v err=%v, want one picked job for %s", js, err, isrc)
	}
}

func TestATrackWantedByNameIsKeptAsTypedWhenTheLookupFails(t *testing.T) {
	for _, l := range []fakeLookup{{}, {err: errors.New("deezer: HTTP 503")}} {
		r := newRig(t)
		r.m.deps.Lookup = l
		if err := r.m.Want(context.Background(), "stop the wedding", []string{"ashe"}); err != nil {
			t.Fatal(err)
		}
		if w, ok := r.wanted()["stop the wedding"]; !ok || w.ISRC != "" || w.DurationMS != 0 {
			t.Errorf("lookup %+v: wanted = %+v, want it as typed", l, r.wanted())
		}
	}
}
