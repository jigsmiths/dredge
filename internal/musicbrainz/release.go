package musicbrainz

import (
	"context"
	"net/url"
	"strings"

	"github.com/jigsmiths/dredge/internal/track"
)

// ReleaseTracks returns the release's tracks in order. A track MusicBrainz has
// no length or ISRC for comes back without one.
func (c *Client) ReleaseTracks(ctx context.Context, releaseMBID string) ([]track.Track, error) {
	var doc struct {
		Title string `json:"title"`
		Media []struct {
			Tracks []struct {
				Title        string `json:"title"`
				Length       int    `json:"length"`
				ArtistCredit []struct {
					Name string `json:"name"`
				} `json:"artist-credit"`
				Recording struct {
					ISRCs []string `json:"isrcs"`
				} `json:"recording"`
			} `json:"tracks"`
		} `json:"media"`
	}
	found, err := c.get(ctx, "/ws/2/release/"+url.PathEscape(releaseMBID)+"?inc=recordings+isrcs+artist-credits&fmt=json", &doc)
	if err != nil || !found {
		return nil, err
	}
	var out []track.Track
	for _, m := range doc.Media {
		for _, t := range m.Tracks {
			tr := track.Track{Title: t.Title, Album: doc.Title, DurationMS: t.Length}
			for _, a := range t.ArtistCredit {
				tr.Artists = append(tr.Artists, a.Name)
			}
			if len(t.Recording.ISRCs) > 0 {
				tr.ISRC = strings.ToUpper(strings.TrimSpace(t.Recording.ISRCs[0]))
			}
			out = append(out, tr)
		}
	}
	return out, nil
}
