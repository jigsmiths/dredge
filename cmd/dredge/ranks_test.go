package main

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"
)

type failingRanks struct {
	err   error
	asked int
}

func (f *failingRanks) AlbumRanks(context.Context, string) (map[string]int, error) {
	f.asked++
	return nil, f.err
}

func TestRanksRestAfterATimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		slow := &failingRanks{err: fmt.Errorf("deezer: %w", context.DeadlineExceeded)}
		r := &restingRanks{albumRanks: slow}
		if _, err := r.AlbumRanks(t.Context(), "A"); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v, want the timeout", err)
		}
		if ranks, err := r.AlbumRanks(t.Context(), "B"); err != nil || len(ranks) != 0 || slow.asked != 1 {
			t.Errorf("while resting: %v, %v, asked %d times", ranks, err, slow.asked)
		}
		time.Sleep(ranksRest)
		if _, err := r.AlbumRanks(t.Context(), "C"); err == nil || slow.asked != 2 {
			t.Errorf("after the rest: %v, asked %d times", err, slow.asked)
		}
	})
}

func TestRanksKeepAskingAfterOtherErrors(t *testing.T) {
	quick := &failingRanks{err: errors.New("deezer: HTTP 403")}
	r := &restingRanks{albumRanks: quick}
	for range 2 {
		if _, err := r.AlbumRanks(t.Context(), "A"); err == nil {
			t.Error("the error was dropped")
		}
	}
	if quick.asked != 2 {
		t.Errorf("asked %d times, want 2", quick.asked)
	}
}

func TestRanksDoNotRestWhenTheCallerRanOutOfTime(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 0)
	defer cancel()
	slow := &failingRanks{err: context.DeadlineExceeded}
	r := &restingRanks{albumRanks: slow}
	_, _ = r.AlbumRanks(ctx, "A")
	_, _ = r.AlbumRanks(t.Context(), "B")
	if slow.asked != 2 {
		t.Errorf("asked %d times, want 2", slow.asked)
	}
}
