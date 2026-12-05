package main

import (
	"context"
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
	a := artistTracks{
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
