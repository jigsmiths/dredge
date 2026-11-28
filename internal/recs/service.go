package recs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jigsmiths/dredge/internal/jobs"
	"github.com/jigsmiths/dredge/internal/library"
	"github.com/jigsmiths/dredge/internal/listenbrainz"
	"github.com/jigsmiths/dredge/internal/navidrome"
)

// Session is Navidrome as one of its users.
type Session interface {
	SongByPath(ctx context.Context, path string) (navidrome.Song, bool, error)
	Starred(ctx context.Context) ([]navidrome.Song, error)
	Playlist(ctx context.Context, id string) (navidrome.Playlist, error)
	CreatePlaylist(ctx context.Context, name string, songIDs []string) (string, error)
	SetPlaylistSongs(ctx context.Context, id string, songIDs []string) error
	UpdatePlaylist(ctx context.Context, id, name string, public bool) error
}

type ListenBrainz interface {
	CreatedFor(ctx context.Context, user string) ([]listenbrainz.Summary, error)
}

type Options struct {
	DB           *sql.DB
	Jobs         *jobs.Manager
	Login        func(ctx context.Context, user, password string) (Session, error) // nil without a Navidrome address
	ListenBrainz ListenBrainz
	Secret       string // encrypts the stored passwords
	Open         bool   // the API has no key, so users must not be stored
	Layout       library.Layout
	SyncEvery    time.Duration // 5 minutes if zero
}

// Types are the ListenBrainz playlists a user can follow.
var Types = []string{"weekly-exploration", "weekly-jams", "daily-jams"}

type Service struct {
	opt Options
	st  store

	mu    sync.Mutex
	songs map[string]string // library path to Navidrome song id
	force bool              // ask ListenBrainz on the next round, whatever the interval
	// files the last expiry left alone because Navidrome did not know them
	unindexed int
	kick      chan struct{}
}

func New(opt Options) *Service {
	return &Service{opt: opt, st: store{opt.DB}, songs: map[string]string{}, kick: make(chan struct{}, 1)}
}

// Ready says what the server still needs before users can be saved; empty when nothing.
func (s *Service) Ready() string {
	switch {
	case s.opt.Login == nil:
		return "set DREDGE_NAVIDROME_URL to the address of Navidrome"
	case s.opt.Secret == "":
		return "set DREDGE_SECRET_KEY, which encrypts the stored passwords"
	case s.opt.Open:
		return "set DREDGE_API_KEY first: without it anyone who can reach dredge could change these users"
	}
	return ""
}

func (s *Service) Users(ctx context.Context) ([]User, error)       { return s.st.users(ctx) }
func (s *Service) Settings(ctx context.Context) (Settings, error)  { return s.st.settings(ctx) }
func (s *Service) Currents(ctx context.Context) ([]Current, error) { return s.st.currents(ctx) }
func (s *Service) DeleteUser(ctx context.Context, id int64) error  { return s.st.deleteUser(ctx, id) }

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, args...)...)
}

func (s *Service) SaveSettings(ctx context.Context, in Settings) error {
	d, err := time.ParseDuration(in.CheckInterval)
	switch {
	case in.GraceDays < 1:
		return invalid("grace_days must be at least 1")
	case err != nil:
		return invalid("check_interval must be a duration such as 6h")
	case d < 5*time.Minute:
		return invalid("check_interval must be at least 5m")
	}
	in.CheckInterval = d.String()
	return s.st.saveSettings(ctx, in)
}

// UserInput is a user as typed. An empty password keeps the stored one.
type UserInput struct {
	ID               int64    `json:"-"`
	NavidromeUser    string   `json:"navidrome_user"`
	Password         string   `json:"navidrome_password"`
	ListenBrainzUser string   `json:"listenbrainz_user"`
	Follow           []string `json:"follow"`
}

// SaveUser stores a user once Navidrome accepts the login and ListenBrainz
// knows the listener.
func (s *Service) SaveUser(ctx context.Context, in UserInput) (User, error) {
	if why := s.Ready(); why != "" {
		return User{}, fmt.Errorf("%w: %s", ErrOff, why)
	}
	u := User{ID: in.ID, NavidromeUser: strings.TrimSpace(in.NavidromeUser), ListenBrainzUser: strings.TrimSpace(in.ListenBrainzUser), Follow: in.Follow}
	if len(u.Follow) == 0 {
		u.Follow = []string{Types[0]}
	}
	for _, f := range u.Follow {
		if !slices.Contains(Types, f) {
			return User{}, invalid("%q is not a playlist type; use %s", f, strings.Join(Types, ", "))
		}
	}
	if u.NavidromeUser == "" || u.ListenBrainzUser == "" {
		return User{}, invalid("a Navidrome user and a ListenBrainz user are needed")
	}
	password := in.Password
	if u.ID != 0 {
		old, err := s.st.user(ctx, u.ID)
		if err != nil {
			return User{}, err
		}
		if password == "" {
			if password, err = open(s.opt.Secret, old.sealed); err != nil {
				return User{}, invalid("%v; type the password again", err)
			}
		}
	}
	if password == "" {
		return User{}, invalid("a Navidrome password is needed")
	}
	if _, err := s.opt.Login(ctx, u.NavidromeUser, password); errors.Is(err, navidrome.ErrLogin) {
		return User{}, invalid("Navidrome did not accept that username and password")
	} else if err != nil {
		return User{}, invalid("Navidrome could not be reached: %v", err)
	}
	if _, err := s.opt.ListenBrainz.CreatedFor(ctx, u.ListenBrainzUser); errors.Is(err, listenbrainz.ErrNoUser) {
		return User{}, invalid("ListenBrainz has no user %q", u.ListenBrainzUser)
	} else if err != nil {
		return User{}, invalid("ListenBrainz could not be reached: %v", err)
	}
	var err error
	if u.sealed, err = seal(s.opt.Secret, password); err != nil {
		return User{}, err
	}
	if u.ID, err = s.st.saveUser(ctx, u); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return User{}, invalid("%s is already set up", u.NavidromeUser)
		}
		return User{}, err
	}
	s.Kick()
	return u, nil
}

// Kick has Run do its rounds now instead of at the next tick.
func (s *Service) Kick() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

func (s *Service) session(ctx context.Context, u User) (Session, error) {
	if s.opt.Login == nil {
		return nil, ErrOff
	}
	password, err := open(s.opt.Secret, u.sealed)
	if err != nil {
		return nil, err
	}
	return s.opt.Login(ctx, u.NavidromeUser, password)
}

func playlistName(patch, user string) string {
	words := strings.Split(patch, "-")
	for i, w := range words {
		if w != "" {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ") + " (" + user + ")"
}

// Sync copies every user's current playlists to Navidrome, as far as Navidrome
// has indexed their tracks. It is safe to run again and again: late arrivals
// are added on a later run.
func (s *Service) Sync(ctx context.Context) error {
	users, err := s.st.users(ctx)
	if err != nil {
		return err
	}
	currents, err := s.st.currents(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, u := range users {
		var mine []Current
		for _, c := range currents {
			if c.UserID == u.ID {
				mine = append(mine, c)
			}
		}
		if len(mine) == 0 {
			continue
		}
		sess, err := s.session(ctx, u)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", u.NavidromeUser, err))
			continue
		}
		for _, c := range mine {
			if err := s.syncOne(ctx, sess, u, c); err != nil {
				errs = append(errs, fmt.Errorf("%s, %s: %w", u.NavidromeUser, c.Patch, err))
			}
		}
	}
	return errors.Join(errs...)
}

// songID is Navidrome's id for a library file, once it has scanned it.
func (s *Service) songID(ctx context.Context, sess Session, path string) (string, bool, error) {
	s.mu.Lock()
	id, ok := s.songs[path]
	s.mu.Unlock()
	if ok {
		return id, true, nil
	}
	song, ok, err := sess.SongByPath(ctx, path)
	if err != nil || !ok {
		return "", false, err
	}
	s.mu.Lock()
	s.songs[path] = song.ID
	s.mu.Unlock()
	return song.ID, true, nil
}

func (s *Service) syncOne(ctx context.Context, sess Session, u User, c Current) error {
	members, err := s.opt.Jobs.Members(ctx, c.Playlist)
	if err != nil {
		return err
	}
	var ids []string
	for _, m := range members {
		if m.Path == "" {
			continue
		}
		id, ok, err := s.songID(ctx, sess, m.Path)
		if err != nil {
			return err
		}
		if ok && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	c.Total = len(members)
	if len(ids) == 0 {
		return nil // Navidrome cannot empty a playlist this way, so the last one stays until a track arrives
	}

	if c.NavidromeID != "" {
		have, err := sess.Playlist(ctx, c.NavidromeID)
		switch {
		case errors.Is(err, navidrome.ErrNotFound):
			c.NavidromeID = ""
		case err != nil:
			return err
		default:
			if !slices.Equal(have.SongIDs, ids) {
				if err := sess.SetPlaylistSongs(ctx, c.NavidromeID, ids); err != nil {
					return err
				}
				slog.Info("recommendation playlist updated", "user", u.NavidromeUser, "type", c.Patch, "tracks", len(ids), "of", c.Total)
			}
			if !have.Public {
				if err := sess.UpdatePlaylist(ctx, c.NavidromeID, have.Name, true); err != nil {
					return err
				}
			}
		}
	}
	if c.NavidromeID == "" {
		name := playlistName(c.Patch, u.NavidromeUser)
		if c.NavidromeID, err = sess.CreatePlaylist(ctx, name, ids); err != nil {
			return err
		}
		if err := sess.UpdatePlaylist(ctx, c.NavidromeID, name, true); err != nil {
			return err
		}
		slog.Info("recommendation playlist created", "user", u.NavidromeUser, "name", name, "tracks", len(ids), "of", c.Total)
	}
	if c.Synced == len(ids) && c.SyncedAt != nil {
		return nil
	}
	c.Synced = len(ids)
	return s.st.setSynced(ctx, c)
}

// Run does the rounds until ctx ends.
func (s *Service) Run(ctx context.Context) {
	every := s.opt.SyncEvery
	if every <= 0 {
		every = 5 * time.Minute
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		s.round(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-s.kick:
		}
	}
}

func (s *Service) round(ctx context.Context) {
	if s.Ready() != "" {
		return
	}
	due := s.pollDue(ctx, time.Now())
	if due {
		if err := s.Poll(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("looking for new recommendation playlists", "err", err)
		}
	}
	if err := s.Sync(ctx); err != nil && ctx.Err() == nil {
		slog.Warn("syncing recommendation playlists", "err", err)
	}
	if due && ctx.Err() == nil {
		if err := s.Expire(ctx, time.Now()); err != nil && ctx.Err() == nil {
			slog.Warn("expiring recommendations", "err", err)
		}
	}
}
