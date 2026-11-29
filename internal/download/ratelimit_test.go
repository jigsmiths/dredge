package download

import (
	"context"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jigsmiths/dredge/internal/monochrome"
	"github.com/jigsmiths/dredge/internal/resolve"
)

func noRateWait(int, time.Duration) time.Duration { return 0 }

func TestARateLimitIsWaitedOutWithoutUsingUpTheAttempts(t *testing.T) {
	opt, root := setup(t)
	var hints []time.Duration
	opt.RateWait = func(_ int, hinted time.Duration) time.Duration { hints = append(hints, hinted); return 0 }
	var calls atomic.Int32
	src := &fakeSource{stocked: map[string]bool{"I": true}, body: func(w io.Writer) error {
		if calls.Add(1) <= 5 {
			return &monochrome.RateLimited{RetryAfter: 7 * time.Second}
		}
		_, err := w.Write(flacFile())
		return err
	}}
	res := Run(context.Background(), []resolve.Item{need("I", "Barracuda", "Heart")}, src, &fakeRecorder{}, opt)
	if res[0].Outcome != Downloaded || res[0].Err != nil {
		t.Fatalf("result = %+v, want it downloaded once the limit lifted", res[0])
	}
	if len(hints) != 5 || hints[0] != 7*time.Second {
		t.Errorf("waits were given hints %v, want the server's 7s five times", hints)
	}
	if len(files(t, root)) != 1 {
		t.Errorf("files = %v", files(t, root))
	}
}

func TestARateLimitThatNeverLiftsFailsTheTrack(t *testing.T) {
	opt, _ := setup(t)
	opt.RateWait = noRateWait
	var calls atomic.Int32
	src := &fakeSource{stocked: map[string]bool{"I": true}, body: func(io.Writer) error {
		calls.Add(1)
		return &monochrome.RateLimited{}
	}}
	res := Run(context.Background(), []resolve.Item{need("I", "Barracuda", "Heart")}, src, &fakeRecorder{}, opt)
	if res[0].Outcome != Failed {
		t.Fatalf("outcome = %v, want failed", res[0].Outcome)
	}
	if got, want := int(calls.Load()), maxRateWaits+DefaultAttempts; got != want {
		t.Errorf("made %d attempts, want %d", got, want)
	}
}

func TestOneRateLimitedTrackHoldsTheOthersBack(t *testing.T) {
	opt, _ := setup(t)
	opt.Workers = 1
	const pause = 150 * time.Millisecond
	opt.RateWait = func(int, time.Duration) time.Duration { return pause }
	var mu sync.Mutex
	var limitedAt, nextAt time.Time
	src := &fakeSource{stocked: map[string]bool{"a": true, "b": true}}
	src.body = func(w io.Writer) error {
		mu.Lock()
		defer mu.Unlock()
		if limitedAt.IsZero() {
			limitedAt = time.Now()
			return &monochrome.RateLimited{}
		}
		if nextAt.IsZero() {
			nextAt = time.Now()
		}
		_, err := w.Write(flacFile())
		return err
	}
	res := Run(context.Background(), []resolve.Item{need("a", "A", "X"), need("b", "B", "Y")}, src, &fakeRecorder{}, opt)
	for _, r := range res {
		if r.Outcome != Downloaded {
			t.Fatalf("result = %+v", r)
		}
	}
	if gap := nextAt.Sub(limitedAt); gap < pause {
		t.Errorf("the next download began %v after the limit, want at least %v", gap, pause)
	}
}

func TestRateWaitGrowsHonoursTheServerAndIsCapped(t *testing.T) {
	var o Options
	for _, c := range []struct {
		n      int
		hinted time.Duration
		want   time.Duration
	}{
		{1, 0, 30 * time.Second},
		{2, 0, time.Minute},
		{1, 90 * time.Second, 90 * time.Second},
		{9, 0, maxRateWait},
		{1, time.Hour, maxRateWait},
	} {
		if got := o.rateWait(c.n, c.hinted); got != c.want {
			t.Errorf("rateWait(%d, %v) = %v, want %v", c.n, c.hinted, got, c.want)
		}
	}
}

func TestACancelledRunDoesNotSitOutARateLimit(t *testing.T) {
	opt, _ := setup(t)
	opt.RateWait = func(int, time.Duration) time.Duration { return time.Minute }
	ctx, cancel := context.WithCancel(context.Background())
	src := &fakeSource{stocked: map[string]bool{"I": true}, body: func(io.Writer) error {
		cancel()
		return &monochrome.RateLimited{}
	}}
	done := make(chan struct{})
	go func() {
		Run(ctx, []resolve.Item{need("I", "Barracuda", "Heart")}, src, &fakeRecorder{}, opt)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the run kept waiting after it was cancelled")
	}
}
