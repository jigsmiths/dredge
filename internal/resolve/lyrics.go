package resolve

import (
	"context"
	"errors"
	"strings"

	"github.com/jigsmiths/dredge/internal/genius"
	"github.com/jigsmiths/dredge/internal/match"
	"github.com/jigsmiths/dredge/internal/track"
)

const (
	lyricSongs     = 3
	perSongResults = 15
)

type LyricFinder interface {
	Find(ctx context.Context, snippet string, limit int) ([]genius.Song, error)
}

var ErrLyricsOff = errors.New("lyrics search is not configured: set DREDGE_GENIUS_TOKEN")

type LyricsOff struct{}

func (LyricsOff) Find(context.Context, string, int) ([]genius.Song, error) { return nil, ErrLyricsOff }

type LyricHit struct {
	match.Candidate
	Via string
}

func ByLyrics(ctx context.Context, f LyricFinder, s Searcher, snippet string) ([]LyricHit, error) {
	songs, err := f.Find(ctx, snippet, lyricSongs)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []LyricHit
	for _, song := range songs {
		cands, err := s.Search(ctx, song.Artist+" "+song.Title, perSongResults)
		if err != nil {
			return nil, err
		}
		want := track.NormTitle(song.Title)
		for _, c := range cands {
			if !seen[c.ISRC] && strings.Contains(track.NormTitle(c.Title), want) {
				seen[c.ISRC] = true
				out = append(out, LyricHit{c, song.Artist + " - " + song.Title})
			}
		}
	}
	return out, nil
}
