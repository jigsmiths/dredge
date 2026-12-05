package recs

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jigsmiths/dredge/internal/jobs"
	"github.com/jigsmiths/dredge/internal/listenbrainz"
)

const (
	week1  = "8c0f982c-099b-449f-8f50-bee0291b1041"
	week1b = "63a24c62-adb4-47a8-ae8d-5ea0a2e48de9"
)

func day(n int) time.Time { return time.Date(2026, 11, n, 14, 0, 0, 0, time.UTC) }

func summary(id, patch string, date time.Time) listenbrainz.Summary {
	return listenbrainz.Summary{ID: id, Name: patch + " for a listener", Patch: patch, Date: date}
}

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

func (r *rig) offer(user string, ss ...listenbrainz.Summary) {
	r.lb.mu.Lock()
	r.lb.lists[user] = ss
	r.lb.mu.Unlock()
}

func TestPollQueuesTheNewestFollowedPlaylistAsARecommendation(t *testing.T) {
	r := newRig(t)
	u := r.user("alice")
	r.offer("alice-lb",
		summary("4ff4424b-557f-4cfc-be9e-9d5ecac87cf6", "daily-jams", day(27)),
		summary(week1, "weekly-exploration", day(22)),
		summary(week1b, "weekly-exploration", day(21)),
		summary("961961af-11f1-41d4-82f2-4f35a60834ea", "weekly-jams", day(22)),
	)
	r.poll()

	js := r.queued()
	if len(js) != 1 || js[0].URL != listenbrainz.URL(week1) || js[0].Origin != jobs.Recommendation {
		t.Fatalf("jobs = %+v, want one recommendation job for the newest weekly exploration", js)
	}
	cs, _ := r.s.Currents(context.Background())
	if len(cs) != 1 || cs[0].UserID != u.ID || cs[0].Patch != "weekly-exploration" || cs[0].Playlist != listenbrainz.URL(week1) {
		t.Errorf("current = %+v", cs)
	}

	r.poll()
	if js := r.queued(); len(js) != 1 {
		t.Errorf("a second look queued again: %+v", js)
	}
}

func TestPollMovesOnToNextWeekAndKeepsTheNavidromePlaylist(t *testing.T) {
	r := newRig(t)
	u := r.user("alice")
	r.current(u, listenbrainz.URL(week1b), barracuda)
	r.nd.index(barracuda)
	r.sync()
	before, _ := r.s.Currents(context.Background())

	r.offer("alice-lb", summary(week1, "weekly-exploration", day(22)), summary(week1b, "weekly-exploration", day(15)))
	r.poll()
	cs, _ := r.s.Currents(context.Background())
	if len(cs) != 1 || cs[0].Playlist != listenbrainz.URL(week1) || cs[0].NavidromeID != before[0].NavidromeID || cs[0].NavidromeID == "" {
		t.Errorf("current = %+v, want the new week on the same Navidrome playlist %q", cs, before[0].NavidromeID)
	}
	if js := r.queued(); len(js) != 1 || js[0].URL != listenbrainz.URL(week1) {
		t.Errorf("jobs = %+v", js)
	}
}

func TestPollFollowsEachTypeTheUserChose(t *testing.T) {
	r := newRig(t)
	u := r.user("alice")
	if _, err := r.s.SaveUser(context.Background(), UserInput{ID: u.ID, NavidromeUser: "alice", ListenBrainzUser: "alice-lb", Follow: []string{"weekly-jams", "daily-jams"}}); err != nil {
		t.Fatal(err)
	}
	r.offer("alice-lb",
		summary("4ff4424b-557f-4cfc-be9e-9d5ecac87cf6", "daily-jams", day(27)),
		summary(week1, "weekly-exploration", day(22)),
		summary("961961af-11f1-41d4-82f2-4f35a60834ea", "weekly-jams", day(22)),
	)
	r.poll()
	if js := r.queued(); len(js) != 2 {
		t.Errorf("jobs = %+v, want the daily and the weekly jams", js)
	}
}

func TestPollQueuesAgainWhenAPlaylistNeverGotItsTracks(t *testing.T) {
	r := newRig(t)
	r.user("alice")
	r.offer("alice-lb", summary(week1, "weekly-exploration", day(22)))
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
	r.offer("alice-lb", summary(week1, "weekly-exploration", day(22)))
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
	r.offer("alice-lb", summary(week1, "weekly-exploration", day(22)))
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
	r.lb.mu.Lock()
	delete(r.lb.lists, "alice-lb")
	r.lb.lists["bob-lb"] = []listenbrainz.Summary{summary(week1, "weekly-exploration", day(22))}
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
