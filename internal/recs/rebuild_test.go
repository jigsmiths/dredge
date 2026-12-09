package recs

import (
	"context"
	"errors"
	"testing"
	"time"
)

func (r *rig) rebuild(u User, patch string) {
	r.t.Helper()
	if err := r.s.AskForRebuild(context.Background(), u.ID, patch); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) currentMix(u User, patch string) string {
	r.t.Helper()
	cs, err := r.s.Currents(context.Background())
	if err != nil {
		r.t.Fatal(err)
	}
	for _, c := range cs {
		if c.UserID == u.ID && c.Patch == patch {
			return c.Playlist
		}
	}
	return ""
}

func TestRebuildReplacesOnlyTheAskedUsersMixInTheSameWeek(t *testing.T) {
	r := newRig(t)
	alice, bob := r.radarUser("alice"), r.radarUser("bob")
	r.s.now = func() time.Time { return saturday }
	r.cameOutByAPlayedArtist("alice-lb", release("Loud", "First", 5), songs("Loud", "A")...)
	r.cameOutByAPlayedArtist("bob-lb", release("Calm", "First", 5), songs("Calm", "A")...)
	r.poll()
	aliceBefore, bobBefore := r.currentMix(alice, RadarType), r.currentMix(bob, RadarType)

	r.cameOut(release("Loud", "Second", 0), songs("Loud", "B")...)
	r.cameOut(release("Calm", "Second", 0), songs("Calm", "B")...)
	r.poll()
	if got := r.currentMix(alice, RadarType); got != aliceBefore {
		t.Fatalf("a check in the same week replaced the mix: %q, was %q", got, aliceBefore)
	}

	r.rebuild(alice, RadarType)
	r.poll()
	rebuilt := r.currentMix(alice, RadarType)
	if rebuilt == aliceBefore {
		t.Errorf("alice's mix is still %q after a rebuild", rebuilt)
	}
	if got := r.currentMix(bob, RadarType); got != bobBefore {
		t.Errorf("bob's mix = %q, want %q: nobody asked to rebuild it", got, bobBefore)
	}

	r.cameOut(release("Loud", "Third", 0), songs("Loud", "C")...)
	r.poll()
	if got := r.currentMix(alice, RadarType); got != rebuilt {
		t.Errorf("one rebuild replaced the mix twice: %q, was %q", got, rebuilt)
	}
}

func TestARebuiltMixSaysSoInItsName(t *testing.T) {
	r := newRig(t)
	u := r.radarUser("alice")
	r.s.now = func() time.Time { return saturday }
	r.cameOutByAPlayedArtist("alice-lb", release("Loud", "First", 5), songs("Loud", "A")...)
	r.poll()
	r.cameOut(release("Loud", "Second", 0), songs("Loud", "B")...)
	r.rebuild(u, RadarType)
	r.poll()

	cs, err := r.s.Currents(context.Background())
	if want := "Release Radar for alice-lb, week of 2026-11-30 Mon, rebuilt Sat 12:00"; err != nil || len(cs) != 1 || cs[0].Name != want {
		t.Errorf("current = %+v, %v; want the name %q", cs, err, want)
	}
}

func TestARebuildAskedWhileThatMixIsBeingBuiltIsNotLost(t *testing.T) {
	r := newRig(t)
	u := r.radarUser("alice")
	now := saturday
	r.s.now = func() time.Time { return now }
	r.cameOutByAPlayedArtist("alice-lb", release("Loud", "First", 5), songs("Loud", "A")...)
	r.poll()

	now = saturday.AddDate(0, 0, 2)
	r.cameOut(release("Loud", "Second", 0), songs("Loud", "B")...)
	asked := false
	r.lb.looking = func() {
		if !asked {
			asked = true
			r.rebuild(u, RadarType)
		}
	}
	r.poll()
	mondays := r.currentMix(u, RadarType)

	r.cameOut(release("Loud", "Third", 0), songs("Loud", "C")...)
	r.poll()
	if got := r.currentMix(u, RadarType); got == mondays {
		t.Errorf("mix is still %q: the rebuild asked for during Monday's build was dropped", got)
	}
}

func TestRebuildLeavesTheUsersOtherTypeAlone(t *testing.T) {
	r := newRig(t)
	u, err := r.s.SaveUser(context.Background(), UserInput{
		NavidromeUser: "alice", Password: "alicepass", ListenBrainzUser: "alice-lb", Follow: []string{DiscoveryType, RadarType},
	})
	if err != nil {
		t.Fatal(err)
	}
	r.likes("alice-lb", "Air", "Moby")
	r.cameOutByAPlayedArtist("alice-lb", release("Loud", "First", 5), songs("Loud", "A")...)
	r.poll()
	discovery, radar := r.currentMix(u, DiscoveryType), r.currentMix(u, RadarType)
	if discovery == "" || radar == "" {
		t.Fatalf("discovery %q, radar %q: want a mix of each", discovery, radar)
	}

	r.cameOut(release("Loud", "Second", 0), songs("Loud", "B")...)
	r.rebuild(u, RadarType)
	r.poll()
	if got := r.currentMix(u, RadarType); got == radar {
		t.Errorf("the radar is still %q after a rebuild", got)
	}
	if got := r.currentMix(u, DiscoveryType); got != discovery {
		t.Errorf("the discovery = %q, want %q: only the radar was rebuilt", got, discovery)
	}
}

func TestRebuildWithNothingNewKeepsTheMix(t *testing.T) {
	r := newRig(t)
	u := r.radarUser("alice")
	r.s.now = func() time.Time { return saturday }
	r.cameOutByAPlayedArtist("alice-lb", release("Loud", "First", 5), songs("Loud", "A")...)
	r.poll()
	before := r.currentMix(u, RadarType)

	r.rebuild(u, RadarType)
	r.poll()
	if got := r.currentMix(u, RadarType); got != before {
		t.Errorf("mix = %q, want %q kept: there was nothing new to put in another", got, before)
	}
}

func TestRebuildRefusesAUserOrTypeThatIsNotFollowed(t *testing.T) {
	r := newRig(t)
	u := r.radarUser("alice")
	for name, err := range map[string]error{
		"an unknown user":     r.s.AskForRebuild(context.Background(), u.ID+1, RadarType),
		"a type not followed": r.s.AskForRebuild(context.Background(), u.ID, DiscoveryType),
	} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: err = %v, want ErrNotFound", name, err)
		}
	}
}
