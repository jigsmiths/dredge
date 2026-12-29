package musicbrainz

import (
	"context"
	"net/url"
	"strings"
)

type Recording struct {
	Title      string
	Artists    []string
	DurationMS int
	ISRC       string // the first, when it has several
	Note       string // what sets it apart from its namesakes, such as "live, 1998"
}

// Recording returns a zero Recording when MusicBrainz has none with that id.
func (c *Client) Recording(ctx context.Context, mbid string) (Recording, error) {
	var doc struct {
		Title          string   `json:"title"`
		Length         int      `json:"length"`
		Disambiguation string   `json:"disambiguation"`
		ISRCs          []string `json:"isrcs"`
		ArtistCredit   []struct {
			Name string `json:"name"`
		} `json:"artist-credit"`
	}
	found, err := c.get(ctx, "/ws/2/recording/"+url.PathEscape(mbid)+"?inc=isrcs+artist-credits&fmt=json", &doc)
	if err != nil || !found {
		return Recording{}, err
	}
	r := Recording{Title: doc.Title, DurationMS: doc.Length, Note: doc.Disambiguation}
	for _, a := range doc.ArtistCredit {
		r.Artists = append(r.Artists, a.Name)
	}
	if len(doc.ISRCs) > 0 {
		r.ISRC = strings.ToUpper(strings.TrimSpace(doc.ISRCs[0]))
	}
	return r, nil
}
