// Package listenbrainz reads public ListenBrainz playlists, such as the weekly
// recommendations. They need no token.
package listenbrainz

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/jigsmiths/dredge/internal/httpretry"
	"github.com/jigsmiths/dredge/internal/track"
)

const (
	defaultAPI  = "https://api.listenbrainz.org"
	webHost     = "listenbrainz.org"
	userAgent   = "dredge"
	maxBody     = 16 << 20
	maxAttempts = 3

	playlistExt     = "https://musicbrainz.org/doc/jspf#playlist"
	trackExt        = "https://musicbrainz.org/doc/jspf#track"
	recordingPrefix = "https://musicbrainz.org/recording/"
)

var mbidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// IsLink reports whether s points at ListenBrainz, valid or not.
func IsLink(s string) bool {
	u, err := url.Parse(strings.TrimSpace(s))
	return err == nil && u.Host == webHost
}

// URL is the page of a playlist.
func URL(id string) string { return "https://" + webHost + "/playlist/" + id }

// ParseURL takes a listenbrainz.org playlist link and returns the playlist's MBID.
func ParseURL(s string) (string, error) {
	s = strings.TrimSpace(s)
	u, err := url.Parse(s)
	if err != nil || u.Host != webHost {
		return "", fmt.Errorf("listenbrainz: not a ListenBrainz link: %q", s)
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) != 2 || parts[0] != "playlist" {
		return "", fmt.Errorf("listenbrainz: only playlist links are supported: %q", s)
	}
	id := strings.ToLower(parts[1])
	if !mbidRe.MatchString(id) {
		return "", fmt.Errorf("listenbrainz: invalid playlist id %q", parts[1])
	}
	return id, nil
}

// Playlist is a playlist and its tracks. Skipped counts entries with no title
// or no artist. Tracks carry no ISRC, and a DurationMS of 0 when ListenBrainz
// does not know the length.
type Playlist struct {
	ID      string
	Name    string
	Patch   string // what generated it, such as weekly-exploration; empty for a user's own
	Tracks  []track.Track
	Skipped int
}

type Client struct {
	api   string
	http  *http.Client
	sleep func(context.Context, time.Duration) error
}

// New takes the API base URL and the HTTP client; an empty or nil value uses
// the real one.
func New(api string, hc *http.Client) *Client {
	if api == "" {
		api = defaultAPI
	}
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	return &Client{api: strings.TrimRight(api, "/"), http: hc, sleep: sleep}
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// identifiers is one URL or a list of them: JSPF allows both.
type identifiers []string

func (i *identifiers) UnmarshalJSON(b []byte) error {
	var one string
	if json.Unmarshal(b, &one) == nil {
		*i = identifiers{one}
		return nil
	}
	return json.Unmarshal(b, (*[]string)(i))
}

type jspf struct {
	Playlist struct {
		Title     string `json:"title"`
		Extension map[string]struct {
			AdditionalMetadata struct {
				AlgorithmMetadata struct {
					SourcePatch string `json:"source_patch"`
				} `json:"algorithm_metadata"`
			} `json:"additional_metadata"`
		} `json:"extension"`
		Track []struct {
			Title      string      `json:"title"`
			Creator    string      `json:"creator"`
			Album      string      `json:"album"`
			Duration   int         `json:"duration"`
			Identifier identifiers `json:"identifier"`
			Extension  map[string]struct {
				AdditionalMetadata struct {
					Artists []struct {
						Name string `json:"artist_credit_name"`
					} `json:"artists"`
				} `json:"additional_metadata"`
			} `json:"extension"`
		} `json:"track"`
	} `json:"playlist"`
}

// Playlist fetches a public playlist by MBID.
func (c *Client) Playlist(ctx context.Context, id string) (*Playlist, error) {
	var doc jspf
	if err := c.get(ctx, "/1/playlist/"+url.PathEscape(id), &doc); err != nil {
		return nil, err
	}
	p := doc.Playlist
	out := &Playlist{ID: id, Name: p.Title, Patch: p.Extension[playlistExt].AdditionalMetadata.AlgorithmMetadata.SourcePatch}
	for _, t := range p.Track {
		// the creator joins every artist into one credit; the extension lists them apart
		var artists []string
		for _, a := range t.Extension[trackExt].AdditionalMetadata.Artists {
			if a.Name != "" {
				artists = append(artists, a.Name)
			}
		}
		if len(artists) == 0 && t.Creator != "" {
			artists = []string{t.Creator}
		}
		if t.Title == "" || len(artists) == 0 {
			out.Skipped++
			continue
		}
		tr := track.Track{Title: t.Title, Artists: artists, Album: t.Album, DurationMS: t.Duration}
		for _, ident := range t.Identifier {
			if mbid, ok := strings.CutPrefix(ident, recordingPrefix); ok {
				tr.SourceID = mbid
				break
			}
		}
		out.Tracks = append(out.Tracks, tr)
	}
	return out, nil
}

func (c *Client) get(ctx context.Context, path string, out any) error {
	var last error
	for attempt := 1; ; attempt++ {
		retry, wait, err := c.try(ctx, path, out)
		if err == nil {
			return nil
		}
		last = err
		if !retry || attempt == maxAttempts || ctx.Err() != nil {
			return last
		}
		if err := c.sleep(ctx, wait); err != nil {
			return last
		}
	}
}

func (c *Client) try(ctx context.Context, path string, out any) (retry bool, wait time.Duration, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.api+path, nil)
	if err != nil {
		return false, 0, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return true, time.Second, fmt.Errorf("listenbrainz: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return false, 0, fmt.Errorf("listenbrainz: playlist not found; a private playlist cannot be read")
	case httpretry.Transient(resp.StatusCode):
		return true, httpretry.Wait(resp, time.Second), fmt.Errorf("listenbrainz: status %d", resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return false, 0, fmt.Errorf("listenbrainz: status %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(out); err != nil {
		return false, 0, fmt.Errorf("listenbrainz: reading the playlist: %w", err)
	}
	return false, 0, nil
}
