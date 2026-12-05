package main

import (
	"context"

	"github.com/jigsmiths/dredge/internal/track"
)

type deezerLinks interface {
	DeezerArtists(ctx context.Context, artistMBID string) ([]string, error)
}

type topTracks interface {
	TopTracks(ctx context.Context, deezerArtistID string) ([]track.Track, error)
}

// artistTracks finds a MusicBrainz artist's top tracks on Deezer, through the
// Deezer page MusicBrainz links the artist to, so that no artist is guessed by
// name.
type artistTracks struct {
	links deezerLinks
	tops  topTracks
}

func (a artistTracks) ArtistTopTracks(ctx context.Context, artistMBID string) ([]track.Track, error) {
	ids, err := a.links.DeezerArtists(ctx, artistMBID)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		ts, err := a.tops.TopTracks(ctx, id)
		if err != nil {
			return nil, err
		}
		if len(ts) > 0 {
			return ts, nil
		}
	}
	return nil, nil
}
