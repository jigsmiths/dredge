package listenbrainz

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const (
	listensPerPage = 1000
	maxListenPages = 20

	// the algorithm listenbrainz.org itself uses for similar artists
	similarAlgorithm = "session_based_days_7500_session_300_contribution_5_threshold_10_limit_100_filter_True_skip_30"
)

// Listen is one scrobble. ArtistMBIDs is empty when ListenBrainz could not
// map the listen to MusicBrainz.
type Listen struct {
	At          time.Time
	Title       string
	ArtistMBIDs []string
	Artists     []string
}

// Listens returns the user's listens since the given time, newest first.
func (c *Client) Listens(ctx context.Context, user string, since time.Time) ([]Listen, error) {
	var out []Listen
	maxTS := int64(0)
	for range maxListenPages {
		q := url.Values{"count": {strconv.Itoa(listensPerPage)}}
		if maxTS > 0 {
			q.Set("max_ts", strconv.FormatInt(maxTS, 10))
		}
		var doc struct {
			Payload struct {
				Listens []struct {
					ListenedAt    int64 `json:"listened_at"`
					TrackMetadata struct {
						ArtistName  string `json:"artist_name"`
						TrackName   string `json:"track_name"`
						MBIDMapping struct {
							RecordingName string   `json:"recording_name"`
							ArtistMBIDs   []string `json:"artist_mbids"`
							Artists       []struct {
								Name string `json:"artist_credit_name"`
							} `json:"artists"`
						} `json:"mbid_mapping"`
						AdditionalInfo struct {
							ArtistNames []string `json:"artist_names"`
						} `json:"additional_info"`
					} `json:"track_metadata"`
				} `json:"listens"`
			} `json:"payload"`
		}
		err := c.get(ctx, "/1/user/"+url.PathEscape(user)+"/listens?"+q.Encode(), &doc)
		if errors.Is(err, errNotFound) {
			return nil, ErrNoUser
		}
		if err != nil {
			return nil, err
		}
		page := doc.Payload.Listens
		for _, l := range page {
			if l.ListenedAt < since.Unix() {
				return out, nil
			}
			m := l.TrackMetadata
			var names []string
			for _, a := range m.MBIDMapping.Artists {
				names = append(names, a.Name)
			}
			if len(names) == 0 {
				names = m.AdditionalInfo.ArtistNames
			}
			if len(names) == 0 && m.ArtistName != "" {
				names = []string{m.ArtistName}
			}
			title := m.MBIDMapping.RecordingName
			if title == "" {
				title = m.TrackName
			}
			out = append(out, Listen{At: time.Unix(l.ListenedAt, 0), Title: title, ArtistMBIDs: m.MBIDMapping.ArtistMBIDs, Artists: names})
		}
		if len(page) == 0 {
			return out, nil
		}
		maxTS = page[len(page)-1].ListenedAt
	}
	return out, nil
}

type SimilarArtist struct {
	MBID  string
	Name  string
	Score int
}

type similarAsk struct {
	ArtistMBIDs []string `json:"artist_mbids"`
	Algorithm   string   `json:"algorithm"`
}

// SimilarArtists returns the artists people play alongside the given one,
// most similar first.
func (c *Client) SimilarArtists(ctx context.Context, artistMBID string) ([]SimilarArtist, error) {
	body, err := json.Marshal([]similarAsk{{ArtistMBIDs: []string{artistMBID}, Algorithm: similarAlgorithm}})
	if err != nil {
		return nil, err
	}
	var doc []struct {
		MBID  string `json:"artist_mbid"`
		Name  string `json:"name"`
		Score int    `json:"score"`
	}
	if err := c.do(ctx, http.MethodPost, c.labs+"/similar-artists/json", body, &doc); err != nil {
		if errors.Is(err, errNotFound) {
			return nil, nil
		}
		return nil, err
	}
	out := make([]SimilarArtist, 0, len(doc))
	for _, a := range doc {
		if a.MBID != "" {
			out = append(out, SimilarArtist{MBID: a.MBID, Name: a.Name, Score: a.Score})
		}
	}
	return out, nil
}
