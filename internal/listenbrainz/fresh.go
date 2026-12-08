package listenbrainz

import "context"

type Release struct {
	MBID          string
	Name          string
	ArtistMBIDs   []string
	PrimaryType   string
	SecondaryType string
}

// FreshReleases returns everything that came out in the last two weeks, for
// all of ListenBrainz: the feed it makes per user stays empty for some users.
func (c *Client) FreshReleases(ctx context.Context) ([]Release, error) {
	var doc struct {
		Payload struct {
			Releases []struct {
				MBID          string   `json:"release_mbid"`
				Name          string   `json:"release_name"`
				ArtistMBIDs   []string `json:"artist_mbids"`
				PrimaryType   string   `json:"release_group_primary_type"`
				SecondaryType string   `json:"release_group_secondary_type"`
			} `json:"releases"`
		} `json:"payload"`
	}
	if err := c.get(ctx, "/1/explore/fresh-releases/?days=14&past=true&future=false", &doc); err != nil {
		return nil, err
	}
	out := make([]Release, 0, len(doc.Payload.Releases))
	for _, r := range doc.Payload.Releases {
		out = append(out, Release(r))
	}
	return out, nil
}
