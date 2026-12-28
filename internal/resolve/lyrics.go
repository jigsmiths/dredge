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

type LyricResult struct {
	Hits    []LyricHit
	Missing []genius.Song // fit the lyrics but are not in the catalogue
}

func ByLyrics(ctx context.Context, f LyricFinder, s Searcher, snippet string) (LyricResult, error) {
	songs, err := f.Find(ctx, snippet, lyricSongs)
	if err != nil {
		return LyricResult{}, err
	}
	seen := map[string]bool{}
	var res LyricResult
	for _, song := range songs {
		cands, err := s.Search(ctx, song.Artist+" "+song.Title, perSongResults)
		if err != nil {
			return LyricResult{}, err
		}
		want := track.NormTitle(song.Title)
		found := false
		for _, c := range cands {
			if !strings.Contains(track.NormTitle(c.Title), want) {
				continue
			}
			found = true
			if !seen[c.ISRC] {
				seen[c.ISRC] = true
				res.Hits = append(res.Hits, LyricHit{c, song.Artist + " - " + song.Title})
			}
		}
		if !found {
			res.Missing = append(res.Missing, song)
		}
	}
	return res, nil
}
