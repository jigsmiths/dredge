package jobs

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jigsmiths/dredge/internal/match"
	"github.com/jigsmiths/dredge/internal/track"
)

func (r *rig) want(ts ...track.Track) {
	r.t.Helper()
	for _, t := range ts {
		if err := r.m.AddWanted(context.Background(), t, "no match"); err != nil {
			r.t.Fatal(err)
		}
	}
}

func (r *rig) checkOne(title string) {
	r.t.Helper()
	if err := r.m.CheckWantedTrack(context.Background(), r.wanted()[title].ID); err != nil {
		r.t.Fatal(err)
	}
}

func TestCheckingOneWantedTrackLeavesTheOthersAlone(t *testing.T) {
	r := newRig(t)
	r.want(tr("alpha", "Band"), tr("beta", "Band"))
	r.start()

	r.checkOne("alpha")

	ws := r.waitWanted("alpha checked", func(ws map[string]Wanted) bool { return ws["alpha"].CheckedAt != nil })
	if ws["beta"].CheckedAt != nil || r.search.askedFor("Band beta") != 0 {
		t.Errorf("beta was looked for too: %+v", ws["beta"])
	}
}

func TestCheckingOneWantedTrackQueuesItOnceTheCatalogueHasIt(t *testing.T) {
	r := newRig(t)
	const isrc = "USAAA2600001"
	r.search.results["Nobody unknown"] = []match.Candidate{cand(isrc, "Unknown", "Nobody")}
	r.src.stocked[isrc] = true
	r.want(tr("Unknown", "Nobody"))
	r.start()

	r.checkOne("Unknown")

	r.waitWanted("emptied", func(ws map[string]Wanted) bool { return len(ws) == 0 })
	js, err := r.m.List(context.Background(), "")
	if err != nil || len(js) != 1 || js[0].URL != pickedPrefix+isrc {
		t.Errorf("jobs = %+v err=%v, want one picked job for %s", js, err, isrc)
	}
}

func TestCheckingOneWantedTrackDoesNotWaitForACheckOfThemAll(t *testing.T) {
	r := newRig(t)
	r.m.deps.Workers = 1
	gate := make(chan struct{})
	r.search.hold = map[string]chan struct{}{"Band beta": gate}
	defer close(gate)
	r.want(tr("alpha", "Band"), tr("beta", "Band"))
	r.start()
	r.m.CheckWanted()
	r.waitSearched("Band beta")

	r.checkOne("alpha")

	r.waitWanted("alpha checked", func(ws map[string]Wanted) bool { return ws["alpha"].CheckedAt != nil })
}

func TestAskingTwiceForOneWantedTrackChecksItOnce(t *testing.T) {
	r := newRig(t)
	gate := make(chan struct{})
	r.search.hold = map[string]chan struct{}{"Band alpha": gate}
	r.want(tr("alpha", "Band"))
	r.start()
	r.checkOne("alpha")
	r.waitSearched("Band alpha")

	r.checkOne("alpha")
	time.Sleep(200 * time.Millisecond)
	close(gate)
	r.waitWanted("checked", func(ws map[string]Wanted) bool { return ws["alpha"].CheckedAt != nil })
	time.Sleep(200 * time.Millisecond)

	if n := r.search.askedFor("Band alpha"); n != 1 {
		t.Errorf("the track was searched %d times, want one check", n)
	}
}

func TestCheckingATrackThatIsNotWantedIsAnError(t *testing.T) {
	r := newRig(t)
	if err := r.m.CheckWantedTrack(context.Background(), 99); !errors.Is(err, ErrWantedNotFound) {
		t.Errorf("err = %v, want ErrWantedNotFound", err)
	}
}

func TestATrackCheckedOnItsOwnGoesToSoulseekBeforeTheOnesWaiting(t *testing.T) {
	r := newRig(t)
	r.want(tr("alpha", "Band"), tr("beta", "Band"), tr("gamma", "Band"))
	ws := r.wanted()
	r.m.queueSoulseekLater([]Wanted{ws["alpha"], ws["beta"], ws["gamma"]})

	r.m.checkWantedTrack(context.Background(), ws["gamma"].ID)

	var order []string
	for w, ok := r.m.nextForSoulseek(); ok; w, ok = r.m.nextForSoulseek() {
		order = append(order, w.Title)
	}
	if !slices.Equal(order, []string{"gamma", "alpha", "beta"}) {
		t.Errorf("order = %v, want gamma once and first", order)
	}
}
