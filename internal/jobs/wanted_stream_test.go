package jobs

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jigsmiths/dredge/internal/match"
	"github.com/jigsmiths/dredge/internal/monochrome"
)

// cancelOn finds nothing and cancels once a third distinct title is searched.
type cancelOn struct {
	cancel context.CancelFunc
	mu     sync.Mutex
	titles map[string]bool
}

func (c *cancelOn) Search(ctx context.Context, q string, _ int) ([]match.Candidate, error) {
	words := strings.Fields(q)
	c.mu.Lock()
	c.titles[words[len(words)-1]] = true
	third := len(c.titles) == 3
	c.mu.Unlock()
	if third {
		c.cancel()
		return nil, ctx.Err()
	}
	return nil, nil
}

func TestAnInterruptedWantedCheckKeepsTheTracksItHadChecked(t *testing.T) {
	r := newRig(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.m.deps.Search = &cancelOn{cancel: cancel, titles: map[string]bool{}}
	r.m.deps.Workers = 1
	for _, title := range []string{"alpha", "beta", "gamma"} {
		if err := r.m.AddWanted(context.Background(), tr(title, "Band"), "no match"); err != nil {
			t.Fatal(err)
		}
	}

	r.m.checkWanted(ctx, true)

	checked := 0
	for _, w := range r.wanted() {
		if w.CheckedAt != nil {
			checked++
		}
	}
	if checked != 2 {
		t.Errorf("%d tracks marked checked, want the 2 looked at before the interruption", checked)
	}
}

func TestACatalogueThatNeedsASessionIsNotSearchedForWantedTracks(t *testing.T) {
	r := newRig(t)
	s := &fakeSoulseek{t: t, ms: 200000}
	r.m.deps.Soulseek = s
	r.src.failFor = map[string]error{"ISRC1": monochrome.ErrSessionRequired}
	r.start()
	r.waitFor(r.submit(plID2).ID, Done, Partial)

	if err := r.m.AddWanted(context.Background(), tr("Uprising", "Muse"), "no match"); err != nil {
		t.Fatal(err)
	}
	r.m.checkWanted(context.Background(), true)

	if n := r.search.askedFor("Muse uprising"); n != 0 {
		t.Errorf("the catalogue was searched %d times for a track it cannot serve", n)
	}
	deadline := time.Now().Add(5 * time.Second)
	for s.fetched() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if s.fetched() != 2 {
		t.Errorf("Soulseek was asked %d times, want 2", s.fetched())
	}
	if !NewManager(r.m.Store, r.m.deps).catalogueGated(context.Background()) {
		t.Error("a restarted manager forgot the catalogue needs a session")
	}
}
