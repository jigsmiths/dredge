package main

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jigsmiths/dredge/internal/listenbrainz"
	"github.com/jigsmiths/dredge/internal/musicbrainz"
	"github.com/jigsmiths/dredge/internal/track"
)

type noFallback struct{ t *testing.T }

func (f noFallback) Lookup(_ context.Context, t track.Track) (track.Track, bool, error) {
	f.t.Errorf("%q fell back to Deezer", t.Title)
	return t, false, nil
}

func TestLiveListenBrainzToken(t *testing.T) {
	token := os.Getenv("DREDGE_LISTENBRAINZ_TOKEN")
	if os.Getenv("DREDGE_LIVE") == "" || token == "" {
		t.Skip("set DREDGE_LIVE=1 and DREDGE_LISTENBRAINZ_TOKEN to talk to ListenBrainz and MusicBrainz")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	lb := listenbrainz.New("", nil)
	lb.Token = token

	top, err := lb.ArtistTopTracks(ctx, "a74b1b7f-71a5-4011-9441-d0b5e4122711")
	if err != nil || len(top) == 0 || top[0].DurationMS == 0 {
		t.Errorf("Radiohead's top tracks = %+v, %v", top, err)
	}
	l := songLookup{finder: lb, recordings: musicbrainz.New("", nil), fallback: noFallback{t}}
	for _, want := range []track.Track{
		{Title: "karma police", Artists: []string{"radiohead"}},
		{Title: "sexy boy", Artists: []string{"air"}},
		{Title: "bohemian rhapsody", Artists: []string{"queen"}},
	} {
		got, ok, err := l.Lookup(ctx, want)
		t.Logf("%s: %+v, %v, %v", want.Title, got, ok, err)
	}
}
