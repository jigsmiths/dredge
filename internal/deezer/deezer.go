// Package deezer looks up a song's details (length, ISRC, album) in Deezer's
// public catalogue. It needs no account and downloads nothing.
package deezer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jigsmiths/dredge/internal/httpretry"
	"github.com/jigsmiths/dredge/internal/match"
	"github.com/jigsmiths/dredge/internal/track"
)

const (
	defaultAPI     = "https://api.deezer.com"
	maxAttempts    = 3
	maxPage        = 4 << 20
	requestTimeout = 15 * time.Second
	searchLimit    = 25
	topLimit       = 10
	albumLimit     = 100
	codeNoData     = 800
)

var errNoData = errors.New("deezer: no data")

type Client struct {
	api     string
	http    *http.Client
	sleep   func(context.Context, time.Duration) error
	timeout time.Duration
}

// New takes the API address, empty for the real one, and an optional client.
func New(api string, hc *http.Client) *Client {
	if api == "" {
		api = defaultAPI
	}
	if hc == nil {
		hc = &http.Client{}
	}
	return &Client{api: strings.TrimRight(api, "/"), http: hc, sleep: sleep, timeout: requestTimeout}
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

type result struct {
	ID           int64  `json:"id"`
	Title        string `json:"title"`
	ISRC         string `json:"isrc"`
	Duration     int    `json:"duration"` // seconds
	Readable     bool   `json:"readable"`
	Contributors []struct {
		Name string `json:"name"`
	} `json:"contributors"`
	Artist struct {
		Name string `json:"name"`
	} `json:"artist"`
	Album struct {
		ID    int64  `json:"id"`
		Title string `json:"title"`
	} `json:"album"`
	Rank int `json:"rank"`
}

// page is a list in Data, or one result when the address names a single track.
type page struct {
	result
	Data  []result `json:"data"`
	Error *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
		Code    int    `json:"code"`
	} `json:"error"`
}

// Lookup finds the one recording of t in the catalogue and returns t with
// Deezer's title, artist, album, length and ISRC. ok is false when there is
// no such recording or several fit equally well.
func (c *Client) Lookup(ctx context.Context, t track.Track) (track.Track, bool, error) {
	if len(t.Artists) == 0 {
		return t, false, nil
	}
	rs, err := c.search(ctx, t.Artists[0]+" "+track.NormTitle(t.Title))
	if err != nil {
		return t, false, err
	}
	cands := make([]match.Candidate, 0, len(rs))
	albums := map[string]string{}
	for _, r := range rs {
		isrc := strings.ToUpper(strings.TrimSpace(r.ISRC))
		if isrc == "" {
			continue
		}
		cands = append(cands, match.Candidate{ISRC: isrc, Title: r.Title, Artists: []string{r.Artist.Name}, DurationMS: r.Duration * 1000})
		albums[isrc] = r.Album.Title
	}
	m := match.Pick(t, cands)
	if m.Outcome != match.Matched {
		return t, false, nil
	}
	b := m.Best
	t.Title, t.Artists, t.Album, t.DurationMS, t.ISRC = b.Title, b.Artists, albums[b.ISRC], b.DurationMS, b.ISRC
	return t, true, nil
}

func (c *Client) search(ctx context.Context, q string) ([]result, error) {
	return c.list(ctx, fmt.Sprintf("%s/search?q=%s&limit=%d", c.api, url.QueryEscape(q), searchLimit))
}

// TopTracks returns the artist's most played tracks, most played first. An
// artist Deezer does not have has none.
func (c *Client) TopTracks(ctx context.Context, artistID string) ([]track.Track, error) {
	rs, err := c.list(ctx, fmt.Sprintf("%s/artist/%s/top?limit=%d", c.api, url.PathEscape(artistID), topLimit))
	if errors.Is(err, errNoData) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]track.Track, 0, len(rs))
	for _, r := range rs {
		if !r.Readable {
			continue
		}
		var artists []string
		for _, a := range r.Contributors {
			artists = append(artists, a.Name)
		}
		if len(artists) == 0 {
			artists = []string{r.Artist.Name}
		}
		out = append(out, track.Track{
			Title: r.Title, Artists: artists, Album: r.Album.Title, DurationMS: r.Duration * 1000,
			ISRC: strings.ToUpper(strings.TrimSpace(r.ISRC)), SourceID: "deezer:" + strconv.FormatInt(r.ID, 10),
		})
	}
	return out, nil
}

func (c *Client) list(ctx context.Context, u string) ([]result, error) {
	p, err := c.fetch(ctx, u)
	return p.Data, err
}

func (c *Client) fetch(ctx context.Context, u string) (page, error) {
	var lastErr error
	var wait time.Duration
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if attempt > 1 {
			if err := c.sleep(ctx, wait); err != nil {
				return page{}, err
			}
		}
		wait = time.Duration(attempt) * 200 * time.Millisecond
		p, status, resp, err := c.get(ctx, u)
		switch {
		case err != nil && ctx.Err() != nil:
			return page{}, err
		case err != nil:
			lastErr = err
		case status == http.StatusOK && p.Error == nil:
			return p, nil
		case status == http.StatusOK && p.Error.Code == 4: // quota exceeded: Deezer allows 50 requests per 5s
			lastErr = fmt.Errorf("deezer: %s", p.Error.Message)
		case status == http.StatusOK && p.Error.Code == codeNoData:
			return page{}, errNoData
		case status == http.StatusOK:
			return page{}, fmt.Errorf("deezer: %s", p.Error.Message)
		case httpretry.Transient(status):
			wait = httpretry.Wait(resp, wait)
			lastErr = fmt.Errorf("deezer: HTTP %d", status)
		default:
			return page{}, fmt.Errorf("deezer: HTTP %d", status)
		}
	}
	return page{}, lastErr
}

// AlbumRanks returns Deezer's play rank, by ISRC, of every track on the album
// that holds the given ISRC. It is empty when Deezer has no such track.
func (c *Client) AlbumRanks(ctx context.Context, isrc string) (map[string]int, error) {
	p, err := c.fetch(ctx, c.api+"/track/isrc:"+url.PathEscape(isrc))
	if errors.Is(err, errNoData) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rs, err := c.list(ctx, fmt.Sprintf("%s/album/%d/tracks?limit=%d", c.api, p.Album.ID, albumLimit))
	if errors.Is(err, errNoData) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	ranks := make(map[string]int, len(rs))
	for _, r := range rs {
		if id := strings.ToUpper(strings.TrimSpace(r.ISRC)); id != "" {
			ranks[id] = r.Rank
		}
	}
	return ranks, nil
}

func (c *Client) get(ctx context.Context, u string) (page, int, *http.Response, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return page{}, 0, nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return page{}, 0, nil, fmt.Errorf("deezer: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	var p page
	if resp.StatusCode == http.StatusOK {
		b, err := io.ReadAll(io.LimitReader(resp.Body, maxPage))
		if err != nil {
			return page{}, 0, nil, fmt.Errorf("deezer: %w", err)
		}
		if err := json.Unmarshal(b, &p); err != nil {
			return page{}, 0, nil, fmt.Errorf("deezer: reading search results: %w", err)
		}
	}
	return p, resp.StatusCode, resp, nil
}
