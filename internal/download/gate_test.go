package download

import (
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/jigsmiths/dredge/internal/monochrome"
	"github.com/jigsmiths/dredge/internal/resolve"
)

func TestARateLimitInOneRunHoldsBackAnotherOnTheSameGate(t *testing.T) {
	opt, _ := setup(t)
	const pause = 300 * time.Millisecond
	opt.RateWait = func(int, time.Duration) time.Duration { return pause }
	var mu sync.Mutex
	var limitedAt, otherAt time.Time
	limited := make(chan struct{})
	first := &fakeSource{stocked: map[string]bool{"a": true}, body: func(w io.Writer) error {
		mu.Lock()
		defer mu.Unlock()
		if limitedAt.IsZero() {
			limitedAt = time.Now()
			close(limited)
			return &monochrome.RateLimited{}
		}
		_, err := w.Write(flacFile())
		return err
	}}
	second := &fakeSource{stocked: map[string]bool{"b": true}, body: func(w io.Writer) error {
		mu.Lock()
		otherAt = time.Now()
		mu.Unlock()
		_, err := w.Write(flacFile())
		return err
	}}
	var g Gate
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		g.Run(context.Background(), []resolve.Item{need("a", "A", "X")}, first, &fakeRecorder{}, opt)
	}()
	go func() {
		defer wg.Done()
		<-limited
		for !cooling(&g) {
			time.Sleep(time.Millisecond)
		}
		g.Run(context.Background(), []resolve.Item{need("b", "B", "Y")}, second, &fakeRecorder{}, opt)
	}()
	wg.Wait()
	if gap := otherAt.Sub(limitedAt); gap < pause-50*time.Millisecond {
		t.Errorf("the other run downloaded %v after the limit, want it to wait about %v", gap, pause)
	}
}

func cooling(g *Gate) bool {
	g.cool.mu.Lock()
	defer g.cool.mu.Unlock()
	return !g.cool.until.IsZero()
}

func TestTwoRunsOnTheSameGateNeverBothPlaceOneFile(t *testing.T) {
	opt, root := setup(t)
	var g Gate
	results := make(chan Result, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			src := &fakeSource{stocked: map[string]bool{"I": true}, hold: 20 * time.Millisecond}
			results <- g.Run(context.Background(), []resolve.Item{need("I", "Barracuda", "Heart")}, src, &fakeRecorder{}, opt)[0]
		}()
	}
	wg.Wait()
	close(results)
	downloaded := 0
	for r := range results {
		if r.Outcome == Downloaded {
			downloaded++
		} else if r.Outcome != Exists {
			t.Errorf("result = %+v", r)
		}
	}
	if downloaded != 1 || len(files(t, root)) != 1 {
		t.Errorf("downloaded %d times, files %v", downloaded, files(t, root))
	}
}
