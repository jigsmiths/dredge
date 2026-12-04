package jobs

import (
	"context"
	"testing"
	"time"
)

func TestJobsRunSideBySideUpToTheLimit(t *testing.T) {
	r := newRig(t)
	r.m.deps.Jobs = 2
	r.src.stall = make(chan struct{})
	r.src.started = make(chan string, 8)
	r.start()
	a, b := r.submit(plID), r.submit(plID2)
	r.waitFor(a.ID, Running)
	r.waitFor(b.ID, Running)

	if err := r.m.Stop(context.Background(), a.ID); err != nil {
		t.Fatal(err)
	}
	r.waitFor(a.ID, Cancelled)
	if j, _ := r.m.Get(context.Background(), b.ID); j.Status != Running {
		t.Errorf("stopping one job left the other %s", j.Status)
	}
	ts, _ := r.m.Tracks(context.Background(), b.ID)
	r.m.Live(b.ID, ts)
	if ts[0].Status != TrackDownloading || ts[0].BytesDone != 10 {
		t.Errorf("the other job's live track = %+v", ts[0])
	}
	close(r.src.stall)
	r.waitFor(b.ID, Done)
}

func TestRunRefusesToStartWithNoJobSlots(t *testing.T) {
	r := newRig(t)
	r.m.deps.Jobs = 0
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := r.m.Run(ctx); err == nil {
		t.Error("Run started with no job slots")
	}
}

func TestOneSlotRunsOneJobAtATime(t *testing.T) {
	r := newRig(t)
	r.src.stall = make(chan struct{})
	r.src.started = make(chan string, 8)
	r.start()
	a, b := r.submit(plID), r.submit(plID2)
	r.waitFor(a.ID, Running)
	if j, _ := r.m.Get(context.Background(), b.ID); j.Status != Queued {
		t.Errorf("the second job is %s while the first runs", j.Status)
	}
	close(r.src.stall)
	r.waitFor(b.ID, Done)
}
