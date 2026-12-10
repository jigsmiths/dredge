package jobs

import (
	"context"
	"testing"
	"time"
)

func (r *rig) waitSearched(q string) {
	r.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for r.search.askedFor(q) == 0 {
		if time.Now().After(deadline) {
			r.t.Fatalf("%q was never searched", q)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestAQueuedJobRunsWhileAWantedCheckIsStillLookingUp(t *testing.T) {
	r := newRig(t)
	gate := make(chan struct{})
	r.search.hold = map[string]chan struct{}{"Muse uprising": gate}
	defer close(gate)
	if err := r.m.AddWanted(context.Background(), tr("Uprising", "Muse"), "no match"); err != nil {
		t.Fatal(err)
	}
	r.start()
	r.m.CheckWanted()
	r.waitSearched("Muse uprising")

	r.waitFor(r.submit(plID2).ID, Done, Partial)
}

func TestCheckingAgainWhileACheckRunsDoesNotStartAnother(t *testing.T) {
	r := newRig(t)
	gate := make(chan struct{})
	r.search.hold = map[string]chan struct{}{"Band alpha": gate}
	if err := r.m.AddWanted(context.Background(), tr("alpha", "Band"), "no match"); err != nil {
		t.Fatal(err)
	}
	r.start()
	r.m.CheckWanted()
	r.waitSearched("Band alpha")

	r.m.CheckWanted()
	r.m.CheckWanted()
	time.Sleep(200 * time.Millisecond)
	close(gate)
	r.waitWanted("checked", func(ws map[string]Wanted) bool { return ws["alpha"].CheckedAt != nil })
	time.Sleep(200 * time.Millisecond)

	if n := r.search.askedFor("Band alpha"); n != 1 {
		t.Errorf("the track was searched %d times, want one check", n)
	}
}
