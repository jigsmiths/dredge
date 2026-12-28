package main

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jigsmiths/dredge/internal/track"
)

type fakeLinks map[string][]string

func (f fakeLinks) DeezerArtists(_ context.Context, mbid string) ([]string, error) {
	return f[mbid], nil
}

type fakeTops map[string][]track.Track

func (f fakeTops) TopTracks(_ context.Context, id string) ([]track.Track, error) { return f[id], nil }

func TestArtistTopTracksUsesTheFirstLinkedDeezerArtistWithTracks(t *testing.T) {
	a := deezerTops{
		links: fakeLinks{"air": {"5102926", "369"}},
		tops:  fakeTops{"369": {{Title: "Sexy Boy", Artists: []string{"Air"}}}},
	}
	got, err := a.ArtistTopTracks(context.Background(), "air")
	if err != nil || !reflect.DeepEqual(got, []track.Track{{Title: "Sexy Boy", Artists: []string{"Air"}}}) {
		t.Errorf("got %+v, %v", got, err)
	}
	if got, err := a.ArtistTopTracks(context.Background(), "unlinked"); err != nil || len(got) != 0 {
		t.Errorf("an artist without a Deezer link: %+v, %v", got, err)
	}
}

type fakeReleases map[string][]track.Track

func (f fakeReleases) ReleaseTracks(_ context.Context, mbid string) ([]track.Track, error) {
	return f[mbid], nil
}

type fakeRanks struct {
	byISRC map[string]map[string]int
	asked  []string
}

func (f *fakeRanks) AlbumRanks(_ context.Context, isrc string) (map[string]int, error) {
	f.asked = append(f.asked, isrc)
	return f.byISRC[isrc], nil
}

func trackTitles(ts []track.Track) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.Title
	}
	return out
}

func TestReleaseTracksPutsTheMostPlayedOnDeezerFirst(t *testing.T) {
	ranks := &fakeRanks{byISRC: map[string]map[string]int{"B": {"B": 10, "C": 900, "D": 40}}}
	a := catalogue{
		releases: fakeReleases{
			"album":   {{Title: "Intro"}, {Title: "Opener", ISRC: "B"}, {Title: "Hit", ISRC: "C"}, {Title: "Deep Cut", ISRC: "D"}},
			"single":  {{Title: "Only", ISRC: "S"}},
			"unknown": {{Title: "One", ISRC: "X"}, {Title: "Two", ISRC: "Y"}},
		},
		ranks: ranks,
	}
	got, err := a.ReleaseTracks(context.Background(), "album")
	if want := []string{"Hit", "Deep Cut", "Opener", "Intro"}; err != nil || !reflect.DeepEqual(trackTitles(got), want) {
		t.Errorf("album = %q, %v; want %q", trackTitles(got), err, want)
	}
	if got, err := a.ReleaseTracks(context.Background(), "unknown"); err != nil || !reflect.DeepEqual(trackTitles(got), []string{"One", "Two"}) {
		t.Errorf("an album Deezer lacks keeps its order: %q, %v", trackTitles(got), err)
	}
	ranks.asked = nil
	if got, err := a.ReleaseTracks(context.Background(), "single"); err != nil || len(got) != 1 || len(ranks.asked) != 0 {
		t.Errorf("a single needs no ranking: %q, %v, asked %q", trackTitles(got), err, ranks.asked)
	}
}

type brokenRanks struct{}

func (brokenRanks) AlbumRanks(ctx context.Context, _ string) (map[string]int, error) {
	return nil, errors.Join(errors.New("deezer: HTTP 403"), ctx.Err())
}

func TestReleaseTracksKeepsTheirOrderWhenRankingFails(t *testing.T) {
	a := catalogue{
		releases: fakeReleases{"album": {{Title: "Opener", ISRC: "B"}, {Title: "Hit", ISRC: "C"}}},
		ranks:    brokenRanks{},
	}
	got, err := a.ReleaseTracks(context.Background(), "album")
	if err != nil || !reflect.DeepEqual(trackTitles(got), []string{"Opener", "Hit"}) {
		t.Errorf("got %q, %v", trackTitles(got), err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := a.ReleaseTracks(ctx, "album"); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want the cancellation", err)
	}
}
