package genius

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jigsmiths/dredge/internal/httpretry"
)

const (
	defaultAPI     = "https://api.genius.com"
	maxAttempts    = 3
	maxPage        = 2 << 20
	requestTimeout = 15 * time.Second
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
			} `json:"result"`
		} `json:"hits"`
	} `json:"response"`
}

func (c *Client) Find(ctx context.Context, snippet string, limit int) ([]Song, error) {
	u := c.api + "/search?" + url.Values{"q": {snippet}}.Encode()
	var lastErr error
	var wait time.Duration
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if attempt > 1 {
			if err := c.sleep(ctx, wait); err != nil {
				return nil, err
			}
		}
		wait = time.Duration(attempt) * 200 * time.Millisecond
		p, resp, err := c.get(ctx, u)
		switch {
		case err != nil && ctx.Err() != nil:
			return nil, err
		case err != nil:
			lastErr = err
		case resp.StatusCode == http.StatusOK:
			return songs(p, limit), nil
		case httpretry.Transient(resp.StatusCode):
			wait = httpretry.Wait(resp, wait)
			lastErr = fmt.Errorf("genius: HTTP %d", resp.StatusCode)
		default:
			return nil, fmt.Errorf("genius: HTTP %d", resp.StatusCode)
		}
	}
	return nil, lastErr
}

func songs(p page, limit int) []Song {
	out := []Song{}
	for _, h := range p.Response.Hits {
		if len(out) == limit {
			break
		}
		if h.Type != "song" || h.Result.Title == "" {
			continue
		}
		out = append(out, Song{Title: h.Result.Title, Artist: h.Result.PrimaryArtist.Name})
	}
	return out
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
