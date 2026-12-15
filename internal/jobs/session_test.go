package jobs

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jigsmiths/dredge/internal/match"
	"github.com/jigsmiths/dredge/internal/monochrome"
)

type fakeSessionHolder struct {
	mu      sync.Mutex
	session string
	held    bool
}

func (h *fakeSessionHolder) SetSession(s string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.session, h.held = s, true
}

func (h *fakeSessionHolder) ClearSession() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.session, h.held = "", false
}

func (h *fakeSessionHolder) last() (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.session, h.held
}

func sessionFor(d time.Duration) string {
	return fmt.Sprintf("%d.8Xoz-sj21K9B.hbQj", time.Now().Add(d).Unix())
}

func sessionRig(t *testing.T) (*rig, *fakeSessionHolder) {
	r := newRig(t)
	h := &fakeSessionHolder{}
	r.m.deps.Session = h
	return r, h
}

func TestASavedSessionIsHandedToTheCatalogue(t *testing.T) {
	r, h := sessionRig(t)
	s := sessionFor(time.Hour)
	if err := r.m.SaveSession(context.Background(), " "+s[:8]+" \n"+s[8:]); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.last(); got != s {
		t.Errorf("catalogue got %q, want %q with the whitespace a phone adds removed", got, s)
	}
	st, err := r.m.SessionStatus(context.Background())
	if err != nil || st.State != SessionValid {
		t.Fatalf("status = %+v, %v; want valid", st, err)
	}
	want, _ := monochrome.SessionExpiry(s)
	if !st.Expires.Equal(want) {
		t.Errorf("expires = %v, want %v", st.Expires, want)
	}
}

func TestWithNoSessionTheStatusSaysSo(t *testing.T) {
	r, _ := sessionRig(t)
	st, err := r.m.SessionStatus(context.Background())
	if err != nil || st.State != SessionNone || !st.Expires.IsZero() {
		t.Errorf("status = %+v, %v; want none", st, err)
	}
}

func TestAMalformedOrLapsedSessionIsRefused(t *testing.T) {
	r, h := sessionRig(t)
	for _, s := range []string{"", "not a session", sessionFor(-time.Minute)} {
		if err := r.m.SaveSession(context.Background(), s); !errors.Is(err, ErrInvalid) {
			t.Errorf("SaveSession(%q) = %v, want ErrInvalid", s, err)
		}
	}
	if _, set := h.last(); set {
		t.Error("a refused session reached the catalogue")
	}
}

func TestALapsedSessionShowsAsExpired(t *testing.T) {
	r, _ := sessionRig(t)
	if err := r.m.SaveSession(context.Background(), sessionFor(time.Hour)); err != nil {
		t.Fatal(err)
	}
	r.m.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	if st, _ := r.m.SessionStatus(context.Background()); st.State != SessionExpired {
		t.Errorf("state = %q, want expired", st.State)
	}
}

func TestClearingTheSessionTakesItFromTheCatalogue(t *testing.T) {
	r, h := sessionRig(t)
	ctx := context.Background()
	if err := r.m.SaveSession(ctx, sessionFor(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := r.m.ClearSession(ctx); err != nil {
		t.Fatal(err)
	}
	if got, held := h.last(); held {
		t.Errorf("catalogue still has %q", got)
	}
	if st, _ := r.m.SessionStatus(ctx); st.State != SessionNone {
		t.Errorf("state = %q, want none", st.State)
	}
}

func TestASessionTheCatalogueRefusesIsMarkedRejected(t *testing.T) {
	r, _ := sessionRig(t)
	if err := r.m.SaveSession(context.Background(), sessionFor(time.Hour)); err != nil {
		t.Fatal(err)
	}
	r.src.failFor = map[string]error{"ISRC1": monochrome.ErrSessionRequired}
	r.start()
	r.waitFor(r.submit(plID2).ID, Done, Partial, Failed)
	if st, _ := r.m.SessionStatus(context.Background()); st.State != SessionRejected {
		t.Errorf("state = %q, want rejected", st.State)
	}
}

func TestTheStoredSessionIsLoadedOnStart(t *testing.T) {
	r, _ := sessionRig(t)
	s := sessionFor(time.Hour)
	if err := r.m.SaveSession(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	fresh := &fakeSessionHolder{}
	r.m.deps.Session = fresh
	r.start()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if got, _ := fresh.last(); got == s {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the stored session was not handed to the catalogue on start")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestANewSessionSendsParkedTracksBackToTheCatalogue(t *testing.T) {
	r, _ := sessionRig(t)
	const isrc = "USTEST000001"
	r.search.results["Heart barracuda"] = []match.Candidate{cand(isrc, "Barracuda", "Heart")}
	r.src.stocked[isrc] = true
	r.src.failFor = map[string]error{isrc: monochrome.ErrSessionRequired}
	r.start()
	r.waitFor(r.submit(plID2).ID, Done, Partial, Failed)
	r.waitWanted("parked Barracuda", func(ws map[string]Wanted) bool { _, ok := ws["Barracuda"]; return ok })

	r.src.mu.Lock()
	r.src.failFor = nil
	r.src.mu.Unlock()
	if err := r.m.SaveSession(context.Background(), sessionFor(time.Hour)); err != nil {
		t.Fatal(err)
	}
	r.waitWanted("emptied", func(ws map[string]Wanted) bool { return len(ws) == 0 })
}

func TestAParkedTrackGoesBackToTheCatalogueAfterItsReasonChanged(t *testing.T) {
	r, _ := sessionRig(t)
	const isrc = "USTEST000001"
	r.search.results["Heart barracuda"] = []match.Candidate{cand(isrc, "Barracuda", "Heart")}
	r.src.stocked[isrc] = true
	r.src.failFor = map[string]error{isrc: monochrome.ErrSessionRequired}
	r.start()
	r.waitFor(r.submit(plID2).ID, Done, Partial, Failed)
	r.waitWanted("parked Barracuda", func(ws map[string]Wanted) bool { _, ok := ws["Barracuda"]; return ok })
	if err := r.m.CheckedWanted(context.Background(), r.wanted()["Barracuda"].ID, "search: monochrome: search: HTTP 404"); err != nil {
		t.Fatal(err)
	}

	r.src.mu.Lock()
	r.src.failFor = nil
	r.src.mu.Unlock()
	if err := r.m.SaveSession(context.Background(), sessionFor(time.Hour)); err != nil {
		t.Fatal(err)
	}
	r.waitWanted("emptied", func(ws map[string]Wanted) bool { return len(ws) == 0 })
}
