package genius

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jigsmiths/dredge/internal/httpretry"
)

const (
	defaultAPI     = "https://api.genius.com"
	maxAttempts    = 3
	maxPage        = 2 << 20
	requestTimeout = 15 * time.Second

	// Genius ranks title matches first, so a song found by a common line can sit deep in the results.
	searchPages = 2
	perPage     = 20
)

type Song struct {
	Title  string
	Artist string
}

type Client struct {
	api   string
	token string
	http  *http.Client
	sleep func(context.Context, time.Duration) error
}

func New(api, token string, hc *http.Client) *Client {
	if api == "" {
		api = defaultAPI
	}
	if hc == nil {
		hc = &http.Client{}
	}
	return &Client{api: strings.TrimRight(api, "/"), token: token, http: hc, sleep: sleep}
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

type page struct {
	Response struct {
		Hits []struct {
			Type   string `json:"type"`
			Result struct {
				Title         string `json:"title"`
				PrimaryArtist struct {
					Name string `json:"name"`
				} `json:"primary_artist"`
				Stats struct {
					Pageviews int `json:"pageviews"`
				} `json:"stats"`
			} `json:"result"`
		} `json:"hits"`
	} `json:"response"`
}

type viewed struct {
	Song
	views int
}

func (c *Client) Find(ctx context.Context, snippet string, limit int) ([]Song, error) {
	seen := map[Song]bool{}
	var all []viewed
	for n := 1; n <= searchPages; n++ {
		p, err := c.fetch(ctx, snippet, n)
		if err != nil {
			return nil, err
		}
		for _, h := range p.Response.Hits {
			s := Song{Title: h.Result.Title, Artist: h.Result.PrimaryArtist.Name}
			if h.Type != "song" || s.Title == "" || seen[s] {
				continue
			}
			seen[s] = true
			all = append(all, viewed{s, h.Result.Stats.Pageviews})
		}
	}
	slices.SortStableFunc(all, func(a, b viewed) int { return b.views - a.views })
	out := []Song{}
	for _, v := range all[:min(limit, len(all))] {
		out = append(out, v.Song)
	}
	return out, nil
}

func (c *Client) fetch(ctx context.Context, snippet string, n int) (page, error) {
	u := c.api + "/search?" + url.Values{"q": {snippet}, "per_page": {strconv.Itoa(perPage)}, "page": {strconv.Itoa(n)}}.Encode()
	var lastErr error
	var wait time.Duration
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if attempt > 1 {
			if err := c.sleep(ctx, wait); err != nil {
				return page{}, err
			}
		}
		wait = time.Duration(attempt) * 200 * time.Millisecond
		p, resp, err := c.get(ctx, u)
		switch {
		case err != nil && ctx.Err() != nil:
			return page{}, err
		case err != nil:
			lastErr = err
		case resp.StatusCode == http.StatusOK:
			return p, nil
		case httpretry.Transient(resp.StatusCode):
			wait = httpretry.Wait(resp, wait)
			lastErr = fmt.Errorf("genius: HTTP %d", resp.StatusCode)
		default:
			return page{}, fmt.Errorf("genius: HTTP %d", resp.StatusCode)
		}
	}
	return page{}, lastErr
}

func (c *Client) get(ctx context.Context, u string) (page, *http.Response, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return page{}, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := c.http.Do(req)
	if err != nil {
		return page{}, nil, fmt.Errorf("genius: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	var p page
	if resp.StatusCode == http.StatusOK {
		if err := json.NewDecoder(io.LimitReader(resp.Body, maxPage)).Decode(&p); err != nil {
			return page{}, nil, fmt.Errorf("genius: invalid response: %w", err)
		}
	}
	return p, resp, nil
}
