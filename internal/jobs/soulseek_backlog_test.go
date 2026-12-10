package jobs

import (
	"context"
	"testing"
	"time"
)

const testSoulseekQueue = 10

func wantedForSoulseek(id int64) Wanted {
	return Wanted{ID: id, Title: stopTheWedding.Title, Artists: stopTheWedding.Artists, DurationMS: stopTheWedding.DurationMS}
}

func TestNoMoreSoulseekJobsAreQueuedWhileTheQueueIsFull(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	r.m.deps.Soulseek = &fakeSoulseek{t: t}
	for i := range testSoulseekQueue {
		r.m.queueSoulseek(ctx, wantedForSoulseek(int64(i+1)))
	}
	queued := func() []Job {
		js, err := r.m.List(ctx, string(Queued))
		if err != nil {
			t.Fatal(err)
		}
		return js
	}
	if n := len(queued()); n != testSoulseekQueue {
		t.Fatalf("queued = %d, want %d", n, testSoulseekQueue)
	}

	next := make(chan struct{})
	go func() {
		r.m.queueSoulseek(ctx, wantedForSoulseek(99))
		close(next)
	}()
	select {
	case <-next:
		t.Fatal("an extra job was queued while the queue was full")
	case <-time.After(300 * time.Millisecond):
	}

	if err := r.m.SetStatus(ctx, queued()[0].ID, Done, ""); err != nil {
		t.Fatal(err)
	}
	select {
	case <-next:
	case <-time.After(5 * time.Second):
		t.Fatal("the job was never queued after a place freed up")
	}
	if n := len(queued()); n != testSoulseekQueue {
		t.Errorf("queued = %d, want %d", n, testSoulseekQueue)
	}
}

func TestATrackAlreadyQueuedForSoulseekDoesNotWaitForAPlace(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	r.m.deps.Soulseek = &fakeSoulseek{t: t}
	for i := range testSoulseekQueue {
		r.m.queueSoulseek(ctx, wantedForSoulseek(int64(i+1)))
	}
	done := make(chan struct{})
	go func() {
		r.m.queueSoulseek(ctx, wantedForSoulseek(1))
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(300 * time.Millisecond):
		t.Fatal("waited for a place although the track already had a job")
	}
}

func TestAManagerGivenNoQueueSizeStillQueuesSoulseekJobs(t *testing.T) {
	ctx := context.Background()
	m := NewManager(newRig(t).m.Store, Deps{Soulseek: &fakeSoulseek{t: t}})
	done := make(chan struct{})
	go func() {
		m.queueSoulseek(ctx, wantedForSoulseek(1))
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(300 * time.Millisecond):
		t.Fatal("waited for a place in a queue that has no size")
	}
}

func TestWaitingForAPlaceInTheSoulseekQueueStopsWhenTheCheckIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	r := newRig(t)
	r.m.deps.Soulseek = &fakeSoulseek{t: t}
	for i := range testSoulseekQueue {
		r.m.queueSoulseek(ctx, wantedForSoulseek(int64(i+1)))
	}
	done := make(chan struct{})
	go func() {
		r.m.queueSoulseek(ctx, wantedForSoulseek(99))
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting after the check was cancelled")
	}
}
