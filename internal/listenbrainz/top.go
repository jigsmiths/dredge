package listenbrainz

import (
	"context"
	"errors"
	"net/url"

	"github.com/jigsmiths/dredge/internal/track"
)

const topLimit = 25

// ArtistTopTracks returns the artist's most played tracks, most played first.
// It needs a Token. The tracks carry no ISRC.
func (c *Client) ArtistTopTracks(ctx context.Context, artistMBID string) ([]track.Track, error) {
	var doc []struct {
		MBID       string `json:"recording_mbid"`
		Name       string `json:"recording_name"`
		Release    string `json:"release_name"`
		Length     int    `json:"length"`
		ArtistName string `json:"artist_name"`
		Artists    []struct {
			Name string `json:"artist_credit_name"`
		} `json:"artists"`
	}
	err := c.get(ctx, "/1/popularity/top-recordings-for-artist/"+url.PathEscape(artistMBID), &doc)
	if errors.Is(err, errNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	doc = doc[:min(len(doc), topLimit)]
	out := make([]track.Track, 0, len(doc))
	for _, r := range doc {
		var artists []string
		for _, a := range r.Artists {
			if a.Name != "" {
				artists = append(artists, a.Name)
			}
		}
		if len(artists) == 0 && r.ArtistName != "" {
			artists = []string{r.ArtistName}
		}
		out = append(out, track.Track{Title: r.Name, Artists: artists, Album: r.Release, DurationMS: r.Length, SourceID: r.MBID})
	}
	return out, nil
}
