package listenbrainz

import (
	"context"
	"errors"
	"net/url"
)

type Recording struct {
	MBID    string
	Release string
}

// FindRecording returns the recording ListenBrainz maps the names to, or a zero
// Recording. It needs a Token. The mapping is fuzzy, so check the match.
func (c *Client) FindRecording(ctx context.Context, artist, title string) (Recording, error) {
	var doc struct {
		MBID    string `json:"recording_mbid"`
		Release string `json:"release_name"`
	}
	q := url.Values{"artist_name": {artist}, "recording_name": {title}}
	err := c.get(ctx, "/1/metadata/lookup/?"+q.Encode(), &doc)
	if errors.Is(err, errNotFound) {
		return Recording{}, nil
	}
	return Recording(doc), err
}
