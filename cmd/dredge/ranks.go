package main

import (
	"context"
	"errors"
	"sync"
	"time"
)

const ranksRest = 10 * time.Minute

// restingRanks gives no ranks for a while after a timeout, so that a playlist
// of many releases does not wait for each one.
type restingRanks struct {
	albumRanks
	mu    sync.Mutex
	until time.Time
}

func (r *restingRanks) AlbumRanks(ctx context.Context, isrc string) (map[string]int, error) {
	r.mu.Lock()
	resting := time.Now().Before(r.until)
	r.mu.Unlock()
	if resting {
		return nil, nil
	}
	ranks, err := r.albumRanks.AlbumRanks(ctx, isrc)
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		r.mu.Lock()
		r.until = time.Now().Add(ranksRest)
		r.mu.Unlock()
	}
	return ranks, err
}
