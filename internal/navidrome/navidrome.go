// Package navidrome talks to a Navidrome server as one of its users: the
// Subsonic API for playlists, and Navidrome's own API for songs, because only
// that one reports where a file really is.
package navidrome

import (
	"bytes"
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

	"golang.org/x/text/unicode/norm"
)

var (
	ErrLogin    = errors.New("navidrome: wrong username or password")
	ErrNotFound = errors.New("navidrome: not found")
)

const (
	pageSize = 200
	maxBody  = 32 << 20

	subsonicNotFound = 70
)

type Client struct {
	base string
	http *http.Client
}

func New(base string, hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	return &Client{base: strings.TrimRight(base, "/"), http: hc}
}

// Session is one logged-in user.
type Session struct {
	c                       *Client
	user, token, salt, hash string
}

func (c *Client) do(req *http.Request, out any) (int, error) {
	req.Header.Set("User-Agent", "dredge")
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, fmt.Errorf("navidrome: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return resp.StatusCode, fmt.Errorf("navidrome: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, fmt.Errorf("navidrome: %s returned %d", req.URL.Path, resp.StatusCode)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return resp.StatusCode, fmt.Errorf("navidrome: reading %s: %w", req.URL.Path, err)
	}
	return resp.StatusCode, nil
}

// Login checks the password and returns a session for the user.
func (c *Client) Login(ctx context.Context, user, password string) (*Session, error) {
	in, err := json.Marshal(map[string]string{"username": user, "password": password})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/auth/login", bytes.NewReader(in))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	var out struct {
		Token         string `json:"token"`
		SubsonicSalt  string `json:"subsonicSalt"`
		SubsonicToken string `json:"subsonicToken"`
	}
	if status, err := c.do(req, &out); status == http.StatusUnauthorized {
		return nil, ErrLogin
	} else if err != nil {
		return nil, err
	}
	if out.Token == "" || out.SubsonicToken == "" {
		return nil, errors.New("navidrome: the login gave no token")
	}
	return &Session{c: c, user: user, token: out.Token, salt: out.SubsonicSalt, hash: out.SubsonicToken}, nil
}

type Song struct {
	ID      string
	Title   string
	Path    string // relative to Navidrome's library folder
	Starred bool
}

func (s *Session) songs(ctx context.Context, filter url.Values) ([]Song, error) {
	var all []Song
	for start := 0; ; start += pageSize {
		q := url.Values{"_start": {strconv.Itoa(start)}, "_end": {strconv.Itoa(start + pageSize)}}
		for k, v := range filter {
			q[k] = v
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.c.base+"/api/song?"+q.Encode(), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("x-nd-authorization", "Bearer "+s.token)
		var page []struct {
			ID      string `json:"id"`
			Title   string `json:"title"`
			Path    string `json:"path"`
			Starred bool   `json:"starred"`
		}
		if _, err := s.c.do(req, &page); err != nil {
			return nil, err
		}
		for _, p := range page {
			all = append(all, Song(p))
		}
		if len(page) < pageSize {
			return all, nil
		}
	}
}

// SongByPath is the song Navidrome has indexed for the file at path, which is
// relative to the library root. ok is false until Navidrome has scanned it.
func (s *Session) SongByPath(ctx context.Context, path string) (Song, bool, error) {
	want := norm.NFC.String(path)
	// the filter matches by prefix
	found, err := s.songs(ctx, url.Values{"path": {path}})
	if err != nil {
		return Song{}, false, err
	}
	for _, g := range found {
		if norm.NFC.String(g.Path) == want {
			return g, true, nil
		}
	}
	return Song{}, false, nil
}

func (s *Session) Starred(ctx context.Context) ([]Song, error) {
	return s.songs(ctx, url.Values{"starred": {"true"}})
}

type Playlist struct {
	ID      string
	Name    string
	Owner   string
	Public  bool
	SongIDs []string
}

type subsonicPlaylist struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Owner  string `json:"owner"`
	Public bool   `json:"public"`
	Entry  []struct {
		ID string `json:"id"`
	} `json:"entry"`
}

type subsonicReply struct {
	Status string `json:"status"`
	Error  struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
	Playlist subsonicPlaylist `json:"playlist"`
}

// call posts a Subsonic request as a form, which keeps the credentials and a
// long list of songs out of the URL.
func (s *Session) call(ctx context.Context, endpoint string, params url.Values) (subsonicReply, error) {
	form := url.Values{"u": {s.user}, "t": {s.hash}, "s": {s.salt}, "v": {"1.16.1"}, "c": {"dredge"}, "f": {"json"}}
	for k, v := range params {
		form[k] = v
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.c.base+"/rest/"+endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return subsonicReply{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var out struct {
		Reply subsonicReply `json:"subsonic-response"`
	}
	if _, err := s.c.do(req, &out); err != nil {
		return subsonicReply{}, err
	}
	if r := out.Reply; r.Status != "ok" {
		if r.Error.Code == subsonicNotFound {
			return subsonicReply{}, fmt.Errorf("%w: %s", ErrNotFound, r.Error.Message)
		}
		return subsonicReply{}, fmt.Errorf("navidrome: %s: %s", endpoint, r.Error.Message)
	}
	return out.Reply, nil
}

func (s *Session) Playlist(ctx context.Context, id string) (Playlist, error) {
	r, err := s.call(ctx, "getPlaylist", url.Values{"id": {id}})
	if err != nil {
		return Playlist{}, err
	}
	p := Playlist{ID: r.Playlist.ID, Name: r.Playlist.Name, Owner: r.Playlist.Owner, Public: r.Playlist.Public}
	for _, e := range r.Playlist.Entry {
		p.SongIDs = append(p.SongIDs, e.ID)
	}
	return p, nil
}

// CreatePlaylist makes a private playlist owned by the user and returns its id.
func (s *Session) CreatePlaylist(ctx context.Context, name string, songIDs []string) (string, error) {
	r, err := s.call(ctx, "createPlaylist", url.Values{"name": {name}, "songId": songIDs})
	if err != nil {
		return "", err
	}
	if r.Playlist.ID == "" {
		return "", errors.New("navidrome: the new playlist has no id")
	}
	return r.Playlist.ID, nil
}

// SetPlaylistSongs replaces what the playlist holds. Navidrome ignores a
// replacement with no songs, so that is refused.
func (s *Session) SetPlaylistSongs(ctx context.Context, id string, songIDs []string) error {
	if len(songIDs) == 0 {
		return errors.New("navidrome: a playlist cannot be set to no songs")
	}
	_, err := s.call(ctx, "createPlaylist", url.Values{"playlistId": {id}, "songId": songIDs})
	return err
}

func (s *Session) UpdatePlaylist(ctx context.Context, id, name string, public bool) error {
	_, err := s.call(ctx, "updatePlaylist", url.Values{"playlistId": {id}, "name": {name}, "public": {strconv.FormatBool(public)}})
	return err
}
