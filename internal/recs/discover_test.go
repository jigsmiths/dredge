package recs

import (
	"context"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jigsmiths/dredge/internal/jobs"
	"github.com/jigsmiths/dredge/internal/listenbrainz"
	"github.com/jigsmiths/dredge/internal/track"
)

var saturday = time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)

func listen(daysAgo int, mbid, name string) listenbrainz.Listen {
	l := listenbrainz.Listen{At: saturday.AddDate(0, 0, -daysAgo), Title: "A song", Artists: []string{name}}
	if mbid != "" {
		l.ArtistMBIDs = []string{mbid}
	}
	return l
}

func song(artist, title string, seconds int) track.Track {
	return track.Track{Title: title, Artists: []string{artist}, DurationMS: seconds * 1000, SourceID: "deezer:" + artist + "-" + title}
}

func songs(artist string, titles ...string) []track.Track {
	out := make([]track.Track, len(titles))
	for i, t := range titles {
		out[i] = song(artist, t, 200)
	}
	return out
}

func similar(names ...string) []listenbrainz.SimilarArtist {
	out := make([]listenbrainz.SimilarArtist, len(names))
	for i, n := range names {
		out[i] = listenbrainz.SimilarArtist{MBID: "mbid-" + n, Name: n, Score: 1000 - i}
	}
	return out
}

func titles(ts []track.Track) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.Artists[0] + " - " + t.Title
	}
	return out
}

func (r *rig) discoveryUser(name string) User {
	r.t.Helper()
	u, err := r.s.SaveUser(context.Background(), UserInput{NavidromeUser: name, Password: name + "pass", ListenBrainzUser: name + "-lb", Follow: []string{DiscoveryType}})
	if err != nil {
		r.t.Fatal(err)
	}
	return u
}

func (r *rig) discover(u User, now time.Time) []track.Track {
	r.t.Helper()
	picks, err := r.s.discover(context.Background(), u, now)
	if err != nil {
		r.t.Fatal(err)
	}
	got := make([]track.Track, len(picks))
	for i, p := range picks {
		got[i] = p.Track
	}
	return got
}

func (r *rig) tasteWithOneChoicePerArtist(user string) {
	r.lb.listens = map[string][]listenbrainz.Listen{user: {
		listen(1, "mbid-Seed", "Seed"), listen(2, "mbid-Seed", "Seed"), listen(3, "mbid-Other", "Other"),
		listen(60, "mbid-Heard", "Heard"),
		listen(70, "", "By Name Only"),
		listen(200, "mbid-Forgotten", "Forgotten"),
	}}
	r.lb.similar = map[string][]listenbrainz.SimilarArtist{
		"mbid-Seed":  similar("Heard", "New", "Forgotten", "Also New"),
		"mbid-Other": similar("New", "by name only", "Third"),
	}
	r.cat.top = map[string][]track.Track{
		"mbid-New":       {song("New", "One", 190), song("New", "One (Remastered)", 201), song("New", "Two (Live)", 180)},
		"mbid-Forgotten": {song("Forgotten", "Hit (Live)", 200), song("Forgotten", "Back", 0), song("Forgotten", "Again", 240)},
		"mbid-Third":     {song("Third", "Only", 210)},
		"mbid-Also New":  songs("Also New", "Hit", "Song A", "Song B", "Song C", "Song D", "Song E"),
	}
	r.lib.own(song("Also New", "Hit", 200), song("Also New", "Song A", 200), song("Also New", "Song B", 200), song("Also New", "Song D", 200), song("Also New", "Song E", 200))
}

func TestDiscoverTakesOneTrackOfEachArtistTheListenerHasNotHeardLately(t *testing.T) {
	r := newRig(t)
	u := r.discoveryUser("alice")
	r.tasteWithOneChoicePerArtist("alice-lb")
	got := r.discover(u, saturday)
	want := []string{"New - One", "Forgotten - Again", "Third - Only", "Also New - Song C"}
	if !reflect.DeepEqual(titles(got), want) {
		t.Errorf("tracks = %q\nwant %q", titles(got), want)
	}
	if last := r.lb.since[len(r.lb.since)-1]; !last.Equal(saturday.AddDate(0, 0, -90)) {
		t.Errorf("asked for listens since %v, want 90 days back", r.lb.since)
	}
}

func TestDiscoverSeedsOnlyFromTheLastThirtyDays(t *testing.T) {
	r := newRig(t)
	u := r.discoveryUser("alice")
	r.tasteWithOneChoicePerArtist("alice-lb")
	r.lb.similar["mbid-Heard"] = similar("Never Asked")
	r.cat.top["mbid-Never Asked"] = songs("Never Asked", "X", "Y")
	if got := titles(r.discover(u, saturday)); slices.Contains(got, "Never Asked - Y") {
		t.Errorf("an artist heard 60 days ago seeded the mix: %q", got)
	}
}

func TestDiscoverStopsAtFiftyArtists(t *testing.T) {
	r := newRig(t)
	u := r.discoveryUser("alice")
	var names []string
	for i := range 70 {
		n := fmt.Sprintf("Artist %02d", i)
		names = append(names, n)
		r.cat.top["mbid-"+n] = songs(n, "A", "B", "C")
	}
	r.lb.listens = map[string][]listenbrainz.Listen{"alice-lb": {listen(1, "mbid-Seed", "Seed")}}
	r.lb.similar = map[string][]listenbrainz.SimilarArtist{"mbid-Seed": similar(names...)}
	if got := r.discover(u, saturday); len(got) != 50 || len(r.cat.asked) != 50 {
		t.Errorf("%d tracks from %d artists, want 50 from 50", len(got), len(r.cat.asked))
	}
}

func TestDiscoverIsTheSameAllWeek(t *testing.T) {
	r := newRig(t)
	u := r.discoveryUser("alice")
	var names []string
	for i := range 20 {
		n := fmt.Sprintf("Artist %02d", i)
		names = append(names, n)
		r.cat.top["mbid-"+n] = songs(n, "A", "B", "C", "D", "E")
	}
	r.lb.listens = map[string][]listenbrainz.Listen{"alice-lb": {listen(1, "mbid-Seed", "Seed")}}
	r.lb.similar = map[string][]listenbrainz.SimilarArtist{"mbid-Seed": similar(names...)}
	monday, sunday := r.discover(u, saturday.AddDate(0, 0, -5)), r.discover(u, saturday.AddDate(0, 0, 1))
	if !reflect.DeepEqual(titles(monday), titles(sunday)) {
		t.Errorf("monday %q\nsunday %q", titles(monday), titles(sunday))
	}
}

func TestDiscoverWithoutListensFindsNothing(t *testing.T) {
	r := newRig(t)
	u := r.discoveryUser("alice")
	if got := r.discover(u, saturday); len(got) != 0 {
		t.Errorf("got %q", titles(got))
	}
}

func TestPickFromLeansToTheBestKnownOfTheTopFive(t *testing.T) {
	top := songs("A", "Hit", "Two", "Three", "Four", "Five", "Six")
	seen := map[string]int{}
	for seed := range uint64(400) {
		t2, ok := pickFrom(top, func(track.Track) bool { return false }, rand.New(rand.NewPCG(seed, seed)))
		if !ok {
			t.Fatal("nothing picked")
		}
		seen[t2.Title]++
	}
	if seen["Six"] > 0 {
		t.Errorf("picked %v; want only the five best known", seen)
	}
	if seen["Hit"] <= seen["Two"] || seen["Two"] <= seen["Three"] || seen["Three"] <= seen["Four"] || seen["Four"] <= seen["Five"] || seen["Five"] == 0 {
		t.Errorf("picked %v; want each next one less often", seen)
	}
}

func TestPollBuildsAWeeklyDiscoveryAndKeepsItUntilMonday(t *testing.T) {
	r := newRig(t)
	u := r.discoveryUser("alice")
	r.tasteWithOneChoicePerArtist("alice-lb")
	now := saturday
	r.s.now = func() time.Time { return now }

	r.poll()
	js := r.queued()
	if len(js) != 1 || js[0].URL != "dredge:mix/1" || js[0].Origin != jobs.Recommendation {
		t.Fatalf("jobs = %+v, want one recommendation job for the new mix", js)
	}
	cs, _ := r.s.Currents(context.Background())
	if len(cs) != 1 || cs[0].UserID != u.ID || cs[0].Patch != DiscoveryType || cs[0].Playlist != "dredge:mix/1" ||
		cs[0].Name != "Weekly Discovery for alice-lb, week of 2026-11-30 Mon" {
		t.Errorf("current = %+v", cs)
	}
	name, tracks, err := (Mixes{r.conn}).Mix(context.Background(), "1")
	if err != nil || name != cs[0].Name || !reflect.DeepEqual(tracks[0], song("New", "One", 190)) || len(tracks) != 4 {
		t.Errorf("mix 1 = %q, %+v, %v", name, tracks, err)
	}

	r.cat.top["mbid-New"] = append(r.cat.top["mbid-New"], song("New", "Four", 200))
	now = time.Date(2026, 12, 7, 1, 0, 0, 0, time.FixedZone("two hours east of UTC", 2*60*60))
	r.poll()
	if js := r.queued(); len(js) != 1 {
		t.Errorf("a mix was replaced while it was still Sunday in UTC: %+v", js)
	}

	now = time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	r.poll()
	cs, _ = r.s.Currents(context.Background())
	if js := r.queued(); len(js) != 2 || cs[0].Playlist != "dredge:mix/2" || cs[0].Name != "Weekly Discovery for alice-lb, week of 2026-12-07 Mon" {
		t.Errorf("on Monday, two days after the mix was made: jobs %+v, current %+v", js, cs)
	}
}

func TestNextWeekBringsTracksNotSuggestedBeforeAndNewArtistsFirst(t *testing.T) {
	r := newRig(t)
	r.discoveryUser("alice")
	r.lb.listens = map[string][]listenbrainz.Listen{"alice-lb": {listen(1, "mbid-Seed", "Seed")}}
	r.lb.similar = map[string][]listenbrainz.SimilarArtist{"mbid-Seed": similar("X", "Y")}
	r.cat.top = map[string][]track.Track{
		"mbid-X": songs("X", "Hit", "A", "B", "C", "D", "E", "F", "G"),
		"mbid-Y": songs("Y", "Hit", "A", "B", "C", "D", "E", "F", "G"),
		"mbid-Z": songs("Z", "Hit", "A"),
	}
	now := saturday
	r.s.now = func() time.Time { return now }
	r.poll()
	_, first, _ := (Mixes{r.conn}).Mix(context.Background(), "1")

	r.lb.similar["mbid-Seed"] = similar("X", "Y", "Z")
	now = saturday.AddDate(0, 0, 7)
	r.poll()
	_, second, err := (Mixes{r.conn}).Mix(context.Background(), "2")
	if err != nil || len(second) != 3 {
		t.Fatalf("second mix = %q, %v", titles(second), err)
	}
	if second[0].Artists[0] != "Z" {
		t.Errorf("second mix = %q, want the artist not suggested last week first", titles(second))
	}
	for _, s := range titles(second) {
		if slices.Contains(titles(first), s) {
			t.Errorf("%q was suggested again: first %q, second %q", s, titles(first), titles(second))
		}
	}
}

func TestPollWithoutListensMakesNoMix(t *testing.T) {
	r := newRig(t)
	r.discoveryUser("alice")
	r.s.now = func() time.Time { return saturday }
	r.poll()
	if js := r.queued(); len(js) != 0 {
		t.Errorf("jobs = %+v", js)
	}
	if cs, _ := r.s.Currents(context.Background()); len(cs) != 0 {
		t.Errorf("currents = %+v", cs)
	}
}

func TestAMixOfAnotherIDIsNotFound(t *testing.T) {
	r := newRig(t)
	if _, _, err := (Mixes{r.conn}).Mix(context.Background(), "9"); err == nil {
		t.Error("want an error for a mix that does not exist")
	}
}

func TestPlaylistNameOfWeeklyDiscovery(t *testing.T) {
	if got := playlistName(DiscoveryType, "alice"); got != "Weekly Discovery (alice)" {
		t.Errorf("name = %q", got)
	}
}
