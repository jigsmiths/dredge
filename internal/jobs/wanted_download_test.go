package jobs

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jigsmiths/dredge/internal/monochrome"
)

func inCatalogue(r *rig) {
	r.search.stock("Ashe stop the wedding", cand(stopTheWedding.ISRC, stopTheWedding.Title, "Ashe"))
	r.src.stocked[stopTheWedding.ISRC] = true
}

func TestAWantedTrackStaysWantedWhenItsDownloadFails(t *testing.T) {
	for _, tc := range []struct {
		name      string
		err       error
		reason    string
		catalogue CatalogueHolding
	}{
		{"network error", errors.New("connection reset"), "connection reset", CatalogueMissing},
		{"AAC only", monochrome.ErrLossyOnly, "lossy only", CatalogueLossy},
		{"no session", monochrome.ErrSessionRequired, sessionRequiredReason, CatalogueNeedsSession},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			r.want(stopTheWedding)
			before := r.wanted()[stopTheWedding.Title]
			inCatalogue(r)
			r.src.failFor = map[string]error{stopTheWedding.ISRC: tc.err}
			r.start()

			r.checkOne(stopTheWedding.Title)
			r.waitForJobs(1)

			w, ok := r.wanted()[stopTheWedding.Title]
			if !ok {
				t.Fatal("the track is no longer wanted")
			}
			if w.ID != before.ID || w.DurationMS != before.DurationMS || w.ISRC != before.ISRC {
				t.Errorf("wanted = %+v, want the entry it had, %+v", w, before)
			}
			if w.Catalogue != tc.catalogue || !strings.Contains(w.Reason, tc.reason) {
				t.Errorf("catalogue = %q, reason = %q, want %q and %q", w.Catalogue, w.Reason, tc.catalogue, tc.reason)
			}
		})
	}
}

func TestAWantedTrackTheCatalogueNeedsASessionForGoesToSoulseek(t *testing.T) {
	s := &fakeSoulseek{ms: 198400}
	r := soulseekRig(t, s)
	inCatalogue(r)
	r.src.failFor = map[string]error{stopTheWedding.ISRC: monochrome.ErrSessionRequired}
	r.start()

	r.checkOne(stopTheWedding.Title)

	r.waitWanted("emptied", func(ws map[string]Wanted) bool { return len(ws) == 0 })
	if s.fetched() != 1 {
		t.Errorf("Soulseek was asked %d times, want once", s.fetched())
	}
}

func TestAWantedTrackLeavesTheListOnceItIsDownloaded(t *testing.T) {
	r := newRig(t)
	r.want(stopTheWedding)
	inCatalogue(r)
	r.src.stall, r.src.started = make(chan struct{}), make(chan string, 1)
	r.start()

	r.checkOne(stopTheWedding.Title)
	<-r.src.started
	if w, ok := r.wanted()[stopTheWedding.Title]; !ok || w.CheckedAt == nil {
		t.Errorf("wanted = %+v, want it kept and marked checked while it downloads", r.wanted())
	}

	close(r.src.stall)
	r.waitWanted("emptied", func(ws map[string]Wanted) bool { return len(ws) == 0 })
}

func TestAWantedTrackStaysWantedWhenItsDownloadIsStopped(t *testing.T) {
	r := newRig(t)
	r.want(stopTheWedding)
	inCatalogue(r)
	r.src.stall, r.src.started = make(chan struct{}), make(chan string, 1)
	r.start()
	r.checkOne(stopTheWedding.Title)
	<-r.src.started

	js, err := r.m.List(context.Background(), string(Running))
	if err != nil || len(js) != 1 {
		t.Fatalf("running jobs = %+v err=%v, want one", js, err)
	}
	if err := r.m.Stop(context.Background(), js[0].ID); err != nil {
		t.Fatal(err)
	}
	r.waitForJobs(1)

	if _, ok := r.wanted()[stopTheWedding.Title]; !ok {
		t.Error("the track is no longer wanted")
	}
}

func TestAWantedTrackSaysWhyItsDownloadCouldNotBeQueued(t *testing.T) {
	r := newRig(t)
	unknown := tr("Unknown", "Nobody")
	r.want(unknown)
	r.search.stock("Nobody unknown", cand("BADISRC", "Unknown", "Nobody"))

	r.m.checkWantedTrack(context.Background(), r.wanted()["Unknown"].ID)

	w, ok := r.wanted()["Unknown"]
	if !ok || !strings.Contains(w.Reason, `"BADISRC" is not an ISRC`) {
		t.Errorf("wanted = %+v, want it kept with the reason", r.wanted())
	}
}

func TestATrackBeingDownloadedIsNotLookedForAgainOnTheNextTick(t *testing.T) {
	r := newRig(t)
	r.m.deps.WantEvery = time.Hour
	r.want(stopTheWedding)
	inCatalogue(r)
	r.src.stall, r.src.started = make(chan struct{}), make(chan string, 1)
	defer close(r.src.stall)
	r.start()
	r.checkOne(stopTheWedding.Title)
	<-r.src.started
	n := r.search.askedFor("Ashe stop the wedding")

	time.Sleep(10 * r.m.deps.Poll)

	if again := r.search.askedFor("Ashe stop the wedding"); again != n {
		t.Errorf("searched %d more times while it downloads", again-n)
	}
}
