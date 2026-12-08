package main

import (
	"context"
	"slices"

	"github.com/jigsmiths/dredge/internal/track"
)

type deezerLinks interface {
	DeezerArtists(ctx context.Context, artistMBID string) ([]string, error)
}

type topTracks interface {
	TopTracks(ctx context.Context, deezerArtistID string) ([]track.Track, error)
}

type releaseTracks interface {
	ReleaseTracks(ctx context.Context, releaseMBID string) ([]track.Track, error)
}

type albumRanks interface {
	AlbumRanks(ctx context.Context, isrc string) (map[string]int, error)
}

type artistTracks struct {
	links    deezerLinks
	tops     topTracks
	releases releaseTracks
	ranks    albumRanks
}

// ReleaseTracks returns the release's tracks, the most played on Deezer first.
func (a artistTracks) ReleaseTracks(ctx context.Context, releaseMBID string) ([]track.Track, error) {
	ts, err := a.releases.ReleaseTracks(ctx, releaseMBID)
	if err != nil || len(ts) < 2 {
		return ts, err
	}
	i := slices.IndexFunc(ts, func(t track.Track) bool { return t.ISRC != "" })
	if i < 0 {
		return ts, nil
	}
	ranks, err := a.ranks.AlbumRanks(ctx, ts[i].ISRC)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(ts, func(x, y track.Track) int { return ranks[y.ISRC] - ranks[x.ISRC] })
	return ts, nil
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
