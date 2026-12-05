package source

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/jigsmiths/dredge/internal/listenbrainz"
	"github.com/jigsmiths/dredge/internal/spotify"
	"github.com/jigsmiths/dredge/internal/track"
)

const (
	spotifyID = "37i9dQZF1DWXRqgorJj26U"
	mbid      = "8c0f982c-099b-449f-8f50-bee0291b1041"
)

func TestParse(t *testing.T) {
	for _, c := range []struct {
		in      string
		want    Ref
		wantURL string
	}{
		{"https://open.spotify.com/intl-de/playlist/" + spotifyID + "?si=x", Ref{Spotify, Playlist, spotifyID}, "https://open.spotify.com/playlist/" + spotifyID},
		{"spotify:album:" + spotifyID, Ref{Spotify, Album, spotifyID}, "https://open.spotify.com/album/" + spotifyID},
		{" https://listenbrainz.org/playlist/" + strings.ToUpper(mbid) + "/ ", Ref{ListenBrainz, Playlist, mbid}, "https://listenbrainz.org/playlist/" + mbid},
		{"dredge:mix/12", Ref{Mix, Playlist, "12"}, "dredge:mix/12"},
	} {
		got, err := Parse(c.in)
		if err != nil || got != c.want || got.Canonical() != c.wantURL {
			t.Errorf("Parse(%q) = %+v (%s), %v; want %+v (%s)", c.in, got, got.Canonical(), err, c.want, c.wantURL)
		}
	}
	for _, in := range []string{"", "https://example.com/x", "https://listenbrainz.org/user/listener", "https://open.spotify.com/artist/" + spotifyID, "dredge:mix/", "dredge:mix/x1", "dredge:mix/-1"} {
		if got, err := Parse(in); err == nil {
			t.Errorf("Parse(%q) = %+v, want an error", in, got)
		}
	}
}

type fakeSpotify struct{}

func (fakeSpotify) Fetch(_ context.Context, ref spotify.Ref) (*spotify.Collection, error) {
	return &spotify.Collection{Kind: ref.Kind, Name: "from spotify " + ref.ID}, nil
}

type fakeListenBrainz struct{}

func (fakeListenBrainz) Playlist(_ context.Context, id string) (*listenbrainz.Playlist, error) {
	return &listenbrainz.Playlist{ID: id, Name: "Weekly", Patch: "weekly-jams", Skipped: 1, Tracks: []track.Track{{Title: "T"}}}, nil
}

type fakeMixes struct{}

func (fakeMixes) Mix(_ context.Context, id string) (string, []track.Track, error) {
	return "Weekly Discovery " + id, []track.Track{{Title: "M"}}, nil
}

func TestFetch(t *testing.T) {
	f := Fetchers{Spotify: fakeSpotify{}, ListenBrainz: fakeListenBrainz{}, Mixes: fakeMixes{}}
	if got, err := f.Fetch(context.Background(), Ref{Mix, Playlist, "12"}); err != nil ||
		!reflect.DeepEqual(got, &Collection{Kind: Playlist, Name: "Weekly Discovery 12", Tracks: []track.Track{{Title: "M"}}}) {
		t.Errorf("mix: %+v, %v", got, err)
	}
	got, err := f.Fetch(context.Background(), Ref{Spotify, Album, spotifyID})
	if err != nil || got.Kind != Album || got.Name != "from spotify "+spotifyID {
		t.Errorf("spotify: %+v, %v", got, err)
	}
	got, err = f.Fetch(context.Background(), Ref{ListenBrainz, Playlist, mbid})
	want := &Collection{Kind: Playlist, Name: "Weekly", Skipped: 1, Tracks: []track.Track{{Title: "T"}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("listenbrainz: %+v, %v", got, err)
	}
}

func TestFetchWithoutAClient(t *testing.T) {
	for _, ref := range []Ref{{Spotify, Playlist, spotifyID}, {ListenBrainz, Playlist, mbid}, {Mix, Playlist, "12"}} {
		if _, err := (Fetchers{}).Fetch(context.Background(), ref); err == nil {
			t.Errorf("%s: want an error when no client is set", ref.Service)
		}
	}
}
