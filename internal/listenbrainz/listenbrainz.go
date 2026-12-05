package listenbrainz

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jigsmiths/dredge/internal/httpretry"
	"github.com/jigsmiths/dredge/internal/track"
)

const (
	defaultAPI   = "https://api.listenbrainz.org"
	defaultLabs  = "https://labs.api.listenbrainz.org"
	webHost      = "listenbrainz.org"
	userAgent    = "dredge"
	maxBody      = 16 << 20
	maxAttempts  = 3
	maxRateReset = time.Minute

	playlistExt     = "https://musicbrainz.org/doc/jspf#playlist"
	trackExt        = "https://musicbrainz.org/doc/jspf#track"
	recordingPrefix = "https://musicbrainz.org/recording/"
)

var mbidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func IsLink(s string) bool {
	u, err := url.Parse(strings.TrimSpace(s))
	return err == nil && u.Host == webHost
}

func URL(id string) string { return "https://" + webHost + "/playlist/" + id }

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

// Playlist tracks carry no ISRC, and a DurationMS of 0 when ListenBrainz does
// not know the length.
type Playlist struct {
	ID      string
	Name    string
	Patch   string
	Tracks  []track.Track
	Skipped int
}

type Client struct {
	api   string
	labs  string
	http  *http.Client
	sleep func(context.Context, time.Duration) error
}

// New takes the API address, empty for the real one. A test server given here
// also answers the labs API.
func New(api string, hc *http.Client) *Client {
	labs := defaultLabs
	if api == "" {
		api = defaultAPI
	} else {
		labs = api
	}
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	return &Client{api: strings.TrimRight(api, "/"), labs: strings.TrimRight(labs, "/"), http: hc, sleep: sleep}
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

var (
	ErrNoUser   = errors.New("listenbrainz: no such user")
	errNotFound = errors.New("listenbrainz: not found")
)

type Summary struct {
	ID    string
	Name  string
	Patch string
	Date  time.Time
}

func (c *Client) CreatedFor(ctx context.Context, user string) ([]Summary, error) {
	var doc struct {
		Playlists []struct {
			Playlist struct {
				Identifier string    `json:"identifier"`
				Title      string    `json:"title"`
				Date       time.Time `json:"date"`
				Extension  map[string]struct {
					AdditionalMetadata struct {
						AlgorithmMetadata struct {
							SourcePatch string `json:"source_patch"`
						} `json:"algorithm_metadata"`
					} `json:"additional_metadata"`
				} `json:"extension"`
			} `json:"playlist"`
		} `json:"playlists"`
	}
	err := c.get(ctx, "/1/user/"+url.PathEscape(user)+"/playlists/createdfor?count=25", &doc)
	if errors.Is(err, errNotFound) {
		return nil, ErrNoUser
	}
	if err != nil {
		return nil, err
	}
	var out []Summary
	for _, p := range doc.Playlists {
		id, err := ParseURL(p.Playlist.Identifier)
		if err != nil {
			continue
		}
		out = append(out, Summary{
			ID: id, Name: p.Playlist.Title, Date: p.Playlist.Date,
			Patch: p.Playlist.Extension[playlistExt].AdditionalMetadata.AlgorithmMetadata.SourcePatch,
		})
	}
	return out, nil
}

func (c *Client) Playlist(ctx context.Context, id string) (*Playlist, error) {
	var doc jspf
	err := c.get(ctx, "/1/playlist/"+url.PathEscape(id), &doc)
	if errors.Is(err, errNotFound) {
		return nil, errors.New("listenbrainz: playlist not found; a private playlist cannot be read")
	}
	if err != nil {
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
	return c.do(ctx, http.MethodGet, c.api+path, nil, out)
}

func (c *Client) do(ctx context.Context, method, u string, body []byte, out any) error {
	var last error
	for attempt := 1; ; attempt++ {
		retry, wait, err := c.try(ctx, method, u, body, out)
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

func (c *Client) try(ctx context.Context, method, u string, body []byte, out any) (retry bool, wait time.Duration, err error) {
	req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(body))
	if err != nil {
		return false, 0, err
	}
	req.Header.Set("User-Agent", userAgent)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return true, time.Second, fmt.Errorf("listenbrainz: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return false, 0, errNotFound
	case resp.StatusCode == http.StatusTooManyRequests:
		return true, max(resetIn(resp), httpretry.Wait(resp, time.Second)), fmt.Errorf("listenbrainz: status %d", resp.StatusCode)
	case httpretry.Transient(resp.StatusCode):
		return true, httpretry.Wait(resp, time.Second), fmt.Errorf("listenbrainz: status %d", resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return false, 0, fmt.Errorf("listenbrainz: status %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(out); err != nil {
		return false, 0, fmt.Errorf("listenbrainz: reading the reply: %w", err)
	}
	if resp.Header.Get("X-RateLimit-Remaining") == "0" {
		if err := c.sleep(ctx, resetIn(resp)); err != nil {
			return false, 0, err
		}
	}
	return false, 0, nil
}

// resetIn is how long until ListenBrainz's rate limit window opens again.
func resetIn(resp *http.Response) time.Duration {
	n, err := strconv.Atoi(resp.Header.Get("X-RateLimit-Reset-In"))
	if err != nil || n < 0 {
		return 0
	}
	return min(time.Duration(n)*time.Second, maxRateReset)
}
