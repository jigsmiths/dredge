package listenbrainz

import (
	"context"
	"errors"
	"net/url"
)

// Release is one release ListenBrainz expects the user to care about. A higher
// Confidence means the user plays its artists more.
type Release struct {
	MBID          string
	Name          string
	ArtistMBIDs   []string
	PrimaryType   string
	SecondaryType string
	Confidence    int
}

// FreshReleases returns what came out in the last two weeks by artists the
// user listens to.
func (c *Client) FreshReleases(ctx context.Context, user string) ([]Release, error) {
	var doc struct {
		Payload struct {
			Releases []struct {
				MBID          string   `json:"release_mbid"`
				Name          string   `json:"release_name"`
				ArtistMBIDs   []string `json:"artist_mbids"`
				PrimaryType   string   `json:"release_group_primary_type"`
				SecondaryType string   `json:"release_group_secondary_type"`
				Confidence    int      `json:"confidence"`
			} `json:"releases"`
		} `json:"payload"`
	}
	err := c.get(ctx, "/1/user/"+url.PathEscape(user)+"/fresh_releases?past=true&future=false", &doc)
	if errors.Is(err, errNotFound) {
		return nil, ErrNoUser
	}
	if err != nil {
		return nil, err
	}
	out := make([]Release, 0, len(doc.Payload.Releases))
	for _, r := range doc.Payload.Releases {
		out = append(out, Release(r))
	}
	return out, nil
}
