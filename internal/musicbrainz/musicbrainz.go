// Package musicbrainz reads artist links from the MusicBrainz web service. It
// needs no account.
package musicbrainz

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jigsmiths/dredge/internal/httpretry"
)

const (
	defaultAPI  = "https://musicbrainz.org"
	userAgent   = "dredge/1 ( https://github.com/jigsmiths/dredge )"
	maxBody     = 4 << 20
	maxAttempts = 3
	// MusicBrainz allows one request a second per client
	interval = time.Second
)

var deezerArtistRe = regexp.MustCompile(`^https?://(?:www\.)?deezer\.com/(?:[a-z]{2}/)?artist/(\d+)/?$`)

type Client struct {
	api   string
	http  *http.Client
	sleep func(context.Context, time.Duration) error
	now   func() time.Time

	mu   sync.Mutex
	next time.Time
}

// New takes the API address, empty for the real one, and an optional client.
func New(api string, hc *http.Client) *Client {
	if api == "" {
		api = defaultAPI
	}
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	return &Client{api: strings.TrimRight(api, "/"), http: hc, sleep: sleep, now: time.Now}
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

// DeezerArtists returns the Deezer artist ids MusicBrainz links to the
// artist. An artist MusicBrainz does not know has none.
func (c *Client) DeezerArtists(ctx context.Context, artistMBID string) ([]string, error) {
	var doc struct {
		Relations []struct {
			Ended bool `json:"ended"`
			URL   struct {
				Resource string `json:"resource"`
			} `json:"url"`
		} `json:"relations"`
	}
	found, err := c.get(ctx, "/ws/2/artist/"+url.PathEscape(artistMBID)+"?inc=url-rels&fmt=json", &doc)
	if err != nil || !found {
		return nil, err
	}
	var ids []string
	for _, r := range doc.Relations {
		if m := deezerArtistRe.FindStringSubmatch(r.URL.Resource); m != nil && !r.Ended {
			ids = append(ids, m[1])
		}
	}
	return ids, nil
}

func (c *Client) get(ctx context.Context, path string, out any) (found bool, err error) {
	var last error
	wait := time.Second
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if attempt > 1 {
			if err := c.sleep(ctx, wait); err != nil {
				return false, err
			}
		}
		if err := c.pace(ctx); err != nil {
			return false, err
		}
		status, resp, err := c.try(ctx, path, out)
		switch {
		case err != nil && ctx.Err() != nil:
			return false, err
		case err != nil:
			last = err
		case status == http.StatusOK:
			return true, nil
		case status == http.StatusNotFound:
			return false, nil
		case httpretry.Transient(status):
			wait = httpretry.Wait(resp, wait)
			last = fmt.Errorf("musicbrainz: HTTP %d", status)
		default:
			return false, fmt.Errorf("musicbrainz: HTTP %d", status)
		}
	}
	return false, last
}

func (c *Client) pace(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if wait := c.next.Sub(c.now()); wait > 0 {
		if err := c.sleep(ctx, wait); err != nil {
			return err
		}
	}
	c.next = c.now().Add(interval)
	return nil
}

func (c *Client) try(ctx context.Context, path string, out any) (int, *http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.api+path, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("musicbrainz: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, resp, nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(out); err != nil {
		return 0, nil, fmt.Errorf("musicbrainz: reading the reply: %w", err)
	}
	return resp.StatusCode, resp, nil
}
