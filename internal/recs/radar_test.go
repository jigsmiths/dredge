package recs

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/jigsmiths/dredge/internal/jobs"
	"github.com/jigsmiths/dredge/internal/listenbrainz"
	"github.com/jigsmiths/dredge/internal/track"
)

type newRelease struct {
	listenbrainz.Release
	plays int
}

func release(artist, name string, plays int) newRelease {
	return newRelease{listenbrainz.Release{
		MBID: "rel-" + artist + "-" + name, Name: name, ArtistMBIDs: []string{"mbid-" + artist}, PrimaryType: "Album",
	}, plays}
}

func (r *rig) radarUser(name string) User {
	r.t.Helper()
	u, err := r.s.SaveUser(context.Background(), UserInput{NavidromeUser: name, Password: name + "pass", ListenBrainzUser: name + "-lb", Follow: []string{RadarType}})
	if err != nil {
		r.t.Fatal(err)
	}
	return u
}

func (r *rig) radar(u User) []track.Track {
	r.t.Helper()
	picks, err := r.s.radar(context.Background(), u, saturday)
	if err != nil {
		r.t.Fatal(err)
	}
	got := make([]track.Track, len(picks))
	for i, p := range picks {
		got[i] = p.Track
	}
	return got
}

func (r *rig) cameOutByAPlayedArtist(user string, rel newRelease, tracks ...track.Track) {
	if r.lb.listens == nil {
		r.lb.listens = map[string][]listenbrainz.Listen{}
	}
	for range rel.plays {
		r.lb.listens[user] = append(r.lb.listens[user], listenbrainz.Listen{At: saturday.AddDate(0, 0, -1), ArtistMBIDs: rel.ArtistMBIDs})
	}
	r.cameOut(rel, tracks...)
}

func (r *rig) cameOut(rel newRelease, tracks ...track.Track) {
	r.lb.fresh = append(r.lb.fresh, rel.Release)
	r.cat.releases[rel.MBID] = tracks
}

func TestRadarAddsReleasesBySimilarArtistsAfterThoseByPlayedOnes(t *testing.T) {
	r := newRig(t)
	u := r.radarUser("alice")
	r.cameOut(release("Far", "Distant", 0), songs("Far", "F1")...)
	r.cameOut(release("Kin", "Family", 0), songs("Kin", "K1")...)
	r.cameOut(release("Near", "Close", 0), songs("Near", "N1")...)
	r.cameOut(release("Near", "Closer", 0), songs("Near", "N2")...)
	r.cameOut(release("Stranger", "Theirs", 0), songs("Stranger", "S1")...)
	r.cameOutByAPlayedArtist("alice-lb", release("Quiet", "Small", 3), songs("Quiet", "Q1")...)
	r.cameOutByAPlayedArtist("alice-lb", release("Loud", "Big", 9), songs("Loud", "L1")...)
	r.lb.similar = map[string][]listenbrainz.SimilarArtist{
		"mbid-Loud":  similar("Near", "Quiet", "Far"),
		"mbid-Quiet": similar("Kin", "Near"),
	}

	want := []string{"Loud - L1", "Quiet - Q1", "Near - N1", "Kin - K1", "Far - F1"}
	if got := titles(r.radar(u)); !reflect.DeepEqual(got, want) {
		t.Errorf("tracks = %q\nwant %q", got, want)
	}
}

func TestRadarLooksForArtistsSimilarToTheTwentyFiveMostPlayed(t *testing.T) {
	r := newRig(t)
	u := r.radarUser("alice")
	var want []string
	for i := range 30 {
		n := fmt.Sprintf("Artist %02d", i)
		r.cameOutByAPlayedArtist("alice-lb", release(n, "New", 100-i), songs(n, "A")...)
		if i < 25 {
			want = append(want, "mbid-"+n)
		}
	}
	r.radar(u)
	if !reflect.DeepEqual(r.lb.similarAsked, want) {
		t.Errorf("asked for artists similar to %q\nwant %q", r.lb.similarAsked, want)
	}
}

func TestRadarKeepsOnlyReleasesByArtistsPlayedInTheLastNinetyDays(t *testing.T) {
	r := newRig(t)
	u := r.radarUser("alice")
	r.cameOutByAPlayedArtist("alice-lb", release("Known", "Mine", 3), songs("Known", "K1")...)
	r.cameOutByAPlayedArtist("bob-lb", release("Stranger", "Theirs", 500), songs("Stranger", "S1")...)
	r.cameOutByAPlayedArtist("alice-lb", release("Faded", "Late", 0), songs("Faded", "F1")...)
	r.lb.listens["alice-lb"] = append(r.lb.listens["alice-lb"], listen(91, "mbid-Faded", "Faded"))

	if got, want := titles(r.radar(u)), []string{"Known - K1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("tracks = %q\nwant %q", got, want)
	}
	if n := len(r.lb.since); n == 0 || !r.lb.since[n-1].Equal(saturday.AddDate(0, 0, -90)) {
		t.Errorf("asked for listens since %v, want 90 days back", r.lb.since)
	}
}

func TestPollAsksForTheFreshReleasesOnceForAllUsers(t *testing.T) {
	r := newRig(t)
	r.radarUser("alice")
	r.radarUser("bob")
	r.cameOutByAPlayedArtist("alice-lb", release("Loud", "Big", 9), songs("Loud", "Hit")...)
	r.cameOutByAPlayedArtist("bob-lb", release("Calm", "Only", 5), songs("Calm", "D")...)
	r.s.now = func() time.Time { return saturday }

	r.poll()
	if js := r.queued(); len(js) != 2 {
		t.Fatalf("jobs = %+v, want a radar for each user", js)
	}
	if r.lb.freshAsked != 1 {
		t.Errorf("asked for the fresh releases %d times, want once", r.lb.freshAsked)
	}
	r.poll()
	if r.lb.freshAsked != 1 {
		t.Errorf("a check that builds no radar asked for the fresh releases: %d times", r.lb.freshAsked)
	}
}

func TestRadarTakesTheBestKnownNewTrackOfEachReleaseMostPlayedArtistFirst(t *testing.T) {
	r := newRig(t)
	u := r.radarUser("alice")
	r.cameOutByAPlayedArtist("alice-lb", release("Quiet", "Small", 100), songs("Quiet", "Q1", "Q2")...)
	r.cameOutByAPlayedArtist("alice-lb", release("Loud", "Big", 900),
		song("Loud", "Intro (Live)", 200), song("Loud", "No Length", 0), song("Loud", "Owned", 200), song("Loud", "Pick Me", 200), song("Loud", "Later", 200))
	r.lib.own(song("Loud", "Owned", 200))

	remix := release("Remixer", "Rework", 2000)
	remix.SecondaryType = "Remix"
	r.cameOutByAPlayedArtist("alice-lb", remix, songs("Remixer", "R1")...)
	other := release("Odd", "Broadcast", 1900)
	other.PrimaryType = "Other"
	r.cameOutByAPlayedArtist("alice-lb", other, songs("Odd", "O1")...)
	r.cameOutByAPlayedArtist("alice-lb", release("Stage", "Old Song (Live)", 1800), songs("Stage", "Old Song")...)
	nobody := release("Nobody", "Untitled", 1700)
	nobody.ArtistMBIDs = nil
	r.cameOutByAPlayedArtist("alice-lb", nobody, songs("Nobody", "N1")...)

	if got, want := titles(r.radar(u)), []string{"Loud - Pick Me", "Quiet - Q1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("tracks = %q\nwant %q", got, want)
	}
	if want := []string{"rel-Loud-Big", "rel-Quiet-Small"}; !reflect.DeepEqual(r.cat.releasesAsked, want) {
		t.Errorf("looked up %q, want only %q", r.cat.releasesAsked, want)
	}
}

func TestRadarTakesAtMostTwoReleasesOfOneArtist(t *testing.T) {
	r := newRig(t)
	u := r.radarUser("alice")
	r.cameOutByAPlayedArtist("alice-lb", release("Busy", "First", 300), songs("Busy", "A")...)
	r.cameOutByAPlayedArtist("alice-lb", release("Busy", "Second", 300), songs("Busy", "B")...)
	r.cameOutByAPlayedArtist("alice-lb", release("Busy", "Third", 300), songs("Busy", "C")...)
	r.cameOutByAPlayedArtist("alice-lb", release("Calm", "Only", 50), songs("Calm", "D")...)
	if got, want := titles(r.radar(u)), []string{"Busy - A", "Busy - B", "Calm - D"}; !reflect.DeepEqual(got, want) {
		t.Errorf("tracks = %q\nwant %q", got, want)
	}
}

func TestRadarStopsAtFiftyTracks(t *testing.T) {
	r := newRig(t)
	u := r.radarUser("alice")
	for i := range 70 {
		n := fmt.Sprintf("Artist %02d", i)
		r.cameOutByAPlayedArtist("alice-lb", release(n, "New", 100), songs(n, "A")...)
	}
	if got := r.radar(u); len(got) != 50 || len(r.cat.releasesAsked) != 50 {
		t.Errorf("%d tracks from %d releases, want 50 from 50", len(got), len(r.cat.releasesAsked))
	}
}

func TestRadarLooksUpAtMostEightyReleases(t *testing.T) {
	r := newRig(t)
	u := r.radarUser("alice")
	for i := range 90 {
		r.cameOutByAPlayedArtist("alice-lb", release(fmt.Sprintf("Artist %02d", i), "Unlisted", 100))
	}
	if got := r.radar(u); len(got) != 0 || len(r.cat.releasesAsked) != 80 {
		t.Errorf("%d tracks from %d lookups, want none from 80", len(got), len(r.cat.releasesAsked))
	}
}

func TestPollBuildsAReleaseRadarAndReplacesItOnlyWhenSomethingNewIsOut(t *testing.T) {
	r := newRig(t)
	u := r.radarUser("alice")
	r.cameOutByAPlayedArtist("alice-lb", release("Loud", "Big", 900), songs("Loud", "Hit", "Other")...)
	now := saturday
	r.s.now = func() time.Time { return now }

	r.poll()
	js := r.queued()
	if len(js) != 1 || js[0].URL != "dredge:mix/1" || js[0].Origin != jobs.Recommendation {
		t.Fatalf("jobs = %+v, want one recommendation job for the radar", js)
	}
	cs, _ := r.s.Currents(context.Background())
	if len(cs) != 1 || cs[0].UserID != u.ID || cs[0].Patch != RadarType || cs[0].Playlist != "dredge:mix/1" ||
		cs[0].Name != "Release Radar for alice-lb, week of 2026-11-30 Mon" {
		t.Errorf("current = %+v", cs)
	}
	if _, tracks, err := (Mixes{r.conn}).Mix(context.Background(), "1"); err != nil || !reflect.DeepEqual(titles(tracks), []string{"Loud - Hit"}) {
		t.Errorf("mix 1 = %q, %v", titles(tracks), err)
	}

	r.lb.fresh = []listenbrainz.Release{release("Loud", "Big (Reissue)", 0).Release}
	r.cat.releases["rel-Loud-Big (Reissue)"] = songs("Loud", "Hit")
	now = saturday.AddDate(0, 0, 7)
	r.poll()
	cs, _ = r.s.Currents(context.Background())
	if js := r.queued(); len(js) != 1 || cs[0].Playlist != "dredge:mix/1" {
		t.Errorf("a week with nothing new replaced the radar: jobs %+v, current %+v", js, cs)
	}

	r.cameOutByAPlayedArtist("alice-lb", release("Calm", "Only", 50), songs("Calm", "D")...)
	r.poll()
	cs, _ = r.s.Currents(context.Background())
	if js := r.queued(); len(js) != 2 || cs[0].Playlist != "dredge:mix/2" || cs[0].Name != "Release Radar for alice-lb, week of 2026-12-07 Mon" {
		t.Errorf("after a new release: jobs %+v, current %+v", js, cs)
	}
}

func TestUnfollowingTheRadarExpiresItsUnstarredTracksAndLeavesTheDiscoveryAlone(t *testing.T) {
	const (
		starred    = "Singles/Loud/Starred.flac"
		unstarred  = "Singles/Loud/Unstarred.flac"
		discovered = "Singles/New/One.flac"
	)
	ctx := context.Background()
	r := newRig(t)
	r.live()
	for _, f := range []string{starred, unstarred, discovered} {
		r.provisional(f)
	}
	r.nd.index(starred, unstarred, discovered)
	both := UserInput{NavidromeUser: "alice", Password: "alicepass", ListenBrainzUser: "alice-lb", Follow: []string{DiscoveryType, RadarType}}
	u, err := r.s.SaveUser(ctx, both)
	if err != nil {
		t.Fatal(err)
	}
	r.current(u, "dredge:mix/1", discovered)
	r.members("dredge:mix/2", starred, unstarred)
	if err := r.s.st.setCurrent(ctx, u.ID, RadarType, "dredge:mix/2", "Release Radar for alice-lb"); err != nil {
		t.Fatal(err)
	}
	r.sync()
	if n := r.nd.listCount(); n != 2 {
		t.Fatalf("Navidrome has %d playlists, want one for each type", n)
	}
	r.nd.mu.Lock()
	r.nd.starred["alice"] = []string{starred}
	r.nd.mu.Unlock()

	if _, err := r.s.SaveUser(ctx, UserInput{ID: u.ID, NavidromeUser: "alice", ListenBrainzUser: "alice-lb", Follow: []string{DiscoveryType}}); err != nil {
		t.Fatal(err)
	}
	r.sync()
	if p := r.onlyList(); p.Name != "Weekly Discovery (alice)" {
		t.Errorf("the playlist left in Navidrome is %q, want only the discovery", p.Name)
	}
	r.expire(t0)
	r.expire(days(14))
	if r.exists(unstarred) {
		t.Error("the unstarred radar track never expired")
	}
	if !r.exists(starred) || r.rows()[starred].KeptAt == nil {
		t.Errorf("the starred radar track: exists=%v row=%+v, want it kept", r.exists(starred), r.rows()[starred])
	}
	if !r.exists(discovered) {
		t.Error("a track of the discovery, which is still followed, expired")
	}
}

func TestPlaylistNameOfReleaseRadar(t *testing.T) {
	if got := playlistName(RadarType, "alice"); got != "Release Radar (alice)" {
		t.Errorf("name = %q", got)
	}
}
