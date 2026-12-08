package recs

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jigsmiths/dredge/internal/jobs"
	"github.com/jigsmiths/dredge/internal/listenbrainz"
)

func (r *rig) poll() {
	r.t.Helper()
	if err := r.s.Poll(context.Background()); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) queued() []jobs.Job {
	r.t.Helper()
	js, err := r.jobs.List(context.Background(), "")
	if err != nil {
		r.t.Fatal(err)
	}
	return js
}

func (r *rig) likes(user string, artists ...string) {
	seed := "Seed of " + user
	r.lb.mu.Lock()
	if r.lb.listens == nil {
		r.lb.listens, r.lb.similar = map[string][]listenbrainz.Listen{}, map[string][]listenbrainz.SimilarArtist{}
	}
	r.lb.listens[user] = []listenbrainz.Listen{listen(1, "mbid-"+seed, seed)}
	r.lb.similar["mbid-"+seed] = similar(artists...)
	r.lb.mu.Unlock()
	for _, a := range artists {
		r.cat.top["mbid-"+a] = songs(a, "Hit")
	}
	r.s.now = func() time.Time { return saturday }
}

func TestPollMovesOnToNextWeekAndKeepsTheNavidromePlaylist(t *testing.T) {
	r := newRig(t)
	r.user("alice")
	r.likes("alice-lb", "Air")
	r.poll()
	first, _ := r.s.Currents(context.Background())
	r.members(first[0].Playlist, barracuda)
	r.nd.index(barracuda)
	r.sync()
	before, _ := r.s.Currents(context.Background())

	r.likes("alice-lb", "Air", "Moby")
	r.s.now = func() time.Time { return saturday.AddDate(0, 0, 7) }
	r.poll()
	cs, _ := r.s.Currents(context.Background())
	if len(cs) != 1 || cs[0].Playlist == first[0].Playlist || cs[0].NavidromeID != before[0].NavidromeID || cs[0].NavidromeID == "" {
		t.Errorf("current = %+v, want the new week on the same Navidrome playlist %q", cs, before[0].NavidromeID)
	}
	if js := r.queued(); len(js) != 2 || js[0].URL != cs[0].Playlist {
		t.Errorf("jobs = %+v", js)
	}
}

func TestPollQueuesAgainWhenAPlaylistNeverGotItsTracks(t *testing.T) {
	r := newRig(t)
	r.user("alice")
	r.likes("alice-lb", "Air")
	r.poll()
	j := r.queued()[0]
	if err := r.jobs.SetStatus(context.Background(), j.ID, jobs.Failed, "listenbrainz was down"); err != nil {
		t.Fatal(err)
	}
	r.poll()
	if js := r.queued(); len(js) != 2 || js[0].Status != jobs.Queued {
		t.Errorf("jobs = %+v, want it queued again", js)
	}
}

func (r *rig) finished(u User, status jobs.Status) jobs.Job {
	r.t.Helper()
	j := r.queued()[0]
	r.current(u, j.URL, barracuda)
	if err := r.jobs.SetStatus(context.Background(), j.ID, status, ""); err != nil {
		r.t.Fatal(err)
	}
	return j
}

func TestPollRunsAPlaylistAgainWhileSomeOfItsTracksFailed(t *testing.T) {
	r := newRig(t)
	u := r.user("alice")
	r.likes("alice-lb", "Air")
	r.poll()
	j := r.finished(u, jobs.Partial)

	r.poll()
	if js := r.queued(); len(js) != 1 || js[0].Status != jobs.Partial {
		t.Fatalf("jobs = %+v, want it left alone for a day after it finished", js)
	}
	if _, err := r.conn.Exec(`UPDATE jobs SET finished_at = finished_at - 86400 WHERE id = ?`, j.ID); err != nil {
		t.Fatal(err)
	}
	r.poll()
	if js := r.queued(); len(js) != 1 || js[0].ID != j.ID || js[0].Status != jobs.Queued {
		t.Errorf("jobs = %+v, want the same job queued again", js)
	}
}

func TestPollLeavesAPlaylistThatFinishedAlone(t *testing.T) {
	r := newRig(t)
	u := r.user("alice")
	r.likes("alice-lb", "Air")
	r.poll()
	r.finished(u, jobs.Done)

	r.poll()
	if js := r.queued(); len(js) != 1 || js[0].Status != jobs.Done {
		t.Errorf("jobs = %+v, want it left done", js)
	}
}

func TestPollCarriesOnWhenOneListenerFails(t *testing.T) {
	r := newRig(t)
	r.user("alice")
	r.user("bob")
	r.likes("bob-lb", "Air")
	r.lb.mu.Lock()
	delete(r.lb.users, "alice-lb")
	r.lb.mu.Unlock()
	if err := r.s.Poll(context.Background()); !errors.Is(err, listenbrainz.ErrNoUser) {
		t.Errorf("err = %v, want alice's failure reported", err)
	}
	if js := r.queued(); len(js) != 1 {
		t.Errorf("jobs = %+v, want bob's playlist queued", js)
	}
}

func TestAFailedLookAtListenBrainzIsTriedAgainSooner(t *testing.T) {
	r := newRig(t)
	r.user("alice")
	ctx := context.Background()
	r.lb.mu.Lock()
	r.lb.err = errors.New("listenbrainz is down")
	r.lb.mu.Unlock()
	if err := r.s.Poll(ctx); err == nil {
		t.Fatal("the failure was not reported")
	}
	if r.s.pollDue(ctx, time.Now().Add(20*time.Minute)) {
		t.Error("due again after 20 minutes")
	}
	if !r.s.pollDue(ctx, time.Now().Add(31*time.Minute)) {
		t.Error("not due half an hour after a failed look")
	}
	r.lb.mu.Lock()
	r.lb.err = nil
	r.lb.mu.Unlock()
	r.poll()
	if r.s.pollDue(ctx, time.Now().Add(31*time.Minute)) {
		t.Error("still on the short wait after a look that worked")
	}
}

func TestSavingAUserLooksAtListenBrainzStraightAway(t *testing.T) {
	r := newRig(t)
	r.user("alice")
	r.poll()
	if r.s.pollDue(context.Background(), time.Now()) {
		t.Fatal("due again right after a look")
	}
	r.user("bob")
	if !r.s.pollDue(context.Background(), time.Now()) {
		t.Error("a second user waits for the next scheduled look")
	}
}

func TestACheckAskedForDuringALookIsNotLost(t *testing.T) {
	r := newRig(t)
	r.user("alice")
	r.lb.looking = func() { r.s.CheckNow() }
	r.poll()
	if !r.s.pollDue(context.Background(), time.Now()) {
		t.Error("a check asked for while looking was dropped")
	}
}

func TestRunPollsOnTheStoredIntervalAndWhenAsked(t *testing.T) {
	r := newRig(t)
	r.user("alice")
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	if r.s.pollDue(context.Background(), now) != true {
		t.Error("a first look is always due")
	}
	r.poll()
	if r.s.pollDue(context.Background(), time.Now().Add(time.Hour)) {
		t.Error("due again after an hour, with a 6h interval")
	}
	if !r.s.pollDue(context.Background(), time.Now().Add(7*time.Hour)) {
		t.Error("not due after 7 hours")
	}
	r.s.CheckNow()
	if !r.s.pollDue(context.Background(), time.Now()) {
		t.Error("not due after being asked to check now")
	}
}
