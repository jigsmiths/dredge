package main

import (
	"context"
	"log/slog"
	"slices"

	"github.com/jigsmiths/dredge/internal/track"
)

type artistTops interface {
	ArtistTopTracks(ctx context.Context, artistMBID string) ([]track.Track, error)
}

type releaseTracks interface {
	ReleaseTracks(ctx context.Context, releaseMBID string) ([]track.Track, error)
}

type albumRanks interface {
	AlbumRanks(ctx context.Context, isrc string) (map[string]int, error)
}

type catalogue struct {
	artistTops
	releases releaseTracks
	ranks    albumRanks
}

func (c catalogue) ReleaseTracks(ctx context.Context, releaseMBID string) ([]track.Track, error) {
	ts, err := c.releases.ReleaseTracks(ctx, releaseMBID)
	if err != nil || len(ts) < 2 {
		return ts, err
	}
	i := slices.IndexFunc(ts, func(t track.Track) bool { return t.ISRC != "" })
	if i < 0 {
		return ts, nil
	}
	ranks, err := c.ranks.AlbumRanks(ctx, ts[i].ISRC)
	if err != nil {
		if ctx.Err() != nil {
			return nil, err
		}
		slog.Warn("cannot rank a release's tracks, so keeping their order", "release", releaseMBID, "err", err)
		return ts, nil
	}
	slices.SortStableFunc(ts, func(x, y track.Track) int { return ranks[y.ISRC] - ranks[x.ISRC] })
	return ts, nil
}

type deezerLinks interface {
	DeezerArtists(ctx context.Context, artistMBID string) ([]string, error)
}

type topTracks interface {
	TopTracks(ctx context.Context, deezerArtistID string) ([]track.Track, error)
}

type deezerTops struct {
	links deezerLinks
	tops  topTracks
}

func (d deezerTops) ArtistTopTracks(ctx context.Context, artistMBID string) ([]track.Track, error) {
	ids, err := d.links.DeezerArtists(ctx, artistMBID)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		ts, err := d.tops.TopTracks(ctx, id)
		if err != nil {
			return nil, err
		}
		if len(ts) > 0 {
			return ts, nil
		}
	}
	return nil, nil
}
