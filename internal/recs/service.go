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

type Session interface {
	SongByPath(ctx context.Context, path string) (navidrome.Song, bool, error)
	Starred(ctx context.Context) ([]navidrome.Song, error)
	Playlist(ctx context.Context, id string) (navidrome.Playlist, error)
	CreatePlaylist(ctx context.Context, name string, songIDs []string) (string, error)
	SetPlaylistSongs(ctx context.Context, id string, songIDs []string) error
	UpdatePlaylist(ctx context.Context, id, name string, public bool) error
	DeletePlaylist(ctx context.Context, id string) error
}

type ListenBrainz interface {
	Listens(ctx context.Context, user string, since time.Time) ([]listenbrainz.Listen, error)
	SimilarArtists(ctx context.Context, artistMBID string) ([]listenbrainz.SimilarArtist, error)
	FreshReleases(ctx context.Context) ([]listenbrainz.Release, error)
}

type Options struct {
	DB           *sql.DB
	Jobs         *jobs.Manager
	Login        func(ctx context.Context, user, password string) (Session, error)
	ListenBrainz ListenBrainz
	Catalogue    Catalogue
	Library      Library
	Secret       string
	NoAPIKey     bool
	Layout       library.Layout
	SyncEvery    time.Duration
}

var FollowableTypes = []string{DiscoveryType, RadarType}

type Service struct {
	opt Options
	st  store
	now func() time.Time

	mu           sync.Mutex
	songIDByPath map[string]string
	fresh        []listenbrainz.Release
	freshLoaded  bool
	force        bool
	rebuildAsked map[mixOwner]bool
	retryAt      time.Time
	unindexed    int
	kick         chan struct{}
}

type mixOwner struct {
	userID int64
	patch  string
}

func New(opt Options) *Service {
	return &Service{
		opt: opt, st: store{opt.DB}, now: time.Now, songIDByPath: map[string]string{},
		rebuildAsked: map[mixOwner]bool{}, kick: make(chan struct{}, 1),
	}
}

func (s *Service) Ready() string {
	switch {
	case s.opt.Login == nil:
		return "set DREDGE_NAVIDROME_URL to the address of Navidrome"
	case s.opt.Secret == "":
		return "set DREDGE_SECRET_KEY, which encrypts the stored passwords"
	case s.opt.NoAPIKey:
		return "set DREDGE_API_KEY first: without it anyone who can reach dredge could change these users"
	}
	return ""
}

func (s *Service) Users(ctx context.Context) ([]User, error)       { return s.st.users(ctx) }
func (s *Service) Settings(ctx context.Context) (Settings, error)  { return s.st.settings(ctx) }
func (s *Service) Currents(ctx context.Context) ([]Current, error) { return s.st.currents(ctx) }

func (s *Service) DeleteUser(ctx context.Context, id int64) error {
	if u, err := s.st.user(ctx, id); err == nil {
		s.tryDeletingPlaylistsOf(ctx, u)
	}
	return s.st.deleteUser(ctx, id)
}

func (s *Service) tryDeletingPlaylistsOf(ctx context.Context, owner User) {
	currents, err := s.st.currents(ctx)
	if err != nil {
		slog.Warn("playlists left in Navidrome", "user", owner.NavidromeUser, "err", err)
		return
	}
	var made []Current
	for _, c := range currents {
		if c.UserID == owner.ID && c.NavidromeID != "" {
			made = append(made, c)
		}
	}
	if len(made) == 0 {
		return
	}
	sess, err := s.session(ctx, owner)
	if err == nil {
		err = s.deletePlaylists(ctx, sess, made)
	}
	if err != nil {
		slog.Warn("playlists left in Navidrome", "user", owner.NavidromeUser, "err", err)
	}
}

func (s *Service) deletePlaylists(ctx context.Context, sess Session, made []Current) error {
	var errs []error
	for _, c := range made {
		if err := sess.DeletePlaylist(ctx, c.NavidromeID); err != nil && !errors.Is(err, navidrome.ErrNotFound) {
			errs = append(errs, fmt.Errorf("%s: %w", c.Patch, err))
			continue
		}
		slog.Info("recommendation playlist deleted in Navidrome", "type", c.Patch)
		if err := s.st.forgetNavidromePlaylist(ctx, c.UserID, c.Patch); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

type Refusal struct {
	Kind          error
	MessageToShow string
}

func (r *Refusal) Error() string { return r.Kind.Error() + ": " + r.MessageToShow }
func (r *Refusal) Unwrap() error { return r.Kind }

func invalid(format string, args ...any) error {
	return &Refusal{ErrInvalid, fmt.Sprintf(format, args...)}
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

type UserInput struct {
	ID               int64    `json:"-"`
	NavidromeUser    string   `json:"navidrome_user"`
	Password         string   `json:"navidrome_password"`
	ListenBrainzUser string   `json:"listenbrainz_user"`
	Follow           []string `json:"follow"`
}

func (s *Service) SaveUser(ctx context.Context, in UserInput) (User, error) {
	if why := s.Ready(); why != "" {
		return User{}, &Refusal{ErrOff, why}
	}
	u := User{ID: in.ID, NavidromeUser: strings.TrimSpace(in.NavidromeUser), ListenBrainzUser: strings.TrimSpace(in.ListenBrainzUser), Follow: in.Follow}
	if len(u.Follow) == 0 {
		u.Follow = []string{FollowableTypes[0]}
	}
	for _, f := range u.Follow {
		if !slices.Contains(FollowableTypes, f) {
			return User{}, invalid("%q is not a playlist type; use %s", f, strings.Join(FollowableTypes, ", "))
		}
	}
	if u.NavidromeUser == "" || u.ListenBrainzUser == "" {
		return User{}, invalid("a Navidrome user and a ListenBrainz user are needed")
	}
	password := in.Password
	listenerChanged, ownerChanged := false, false
	var old User
	if u.ID != 0 {
		var err error
		if old, err = s.st.user(ctx, u.ID); err != nil {
			return User{}, err
		}
		listenerChanged, ownerChanged = old.ListenBrainzUser != u.ListenBrainzUser, old.NavidromeUser != u.NavidromeUser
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
	if _, err := s.opt.ListenBrainz.Listens(ctx, u.ListenBrainzUser, s.now()); errors.Is(err, listenbrainz.ErrNoUser) {
		return User{}, invalid("ListenBrainz has no user %q", u.ListenBrainzUser)
	} else if err != nil {
		return User{}, invalid("ListenBrainz could not be reached: %v", err)
	}
	others, err := s.st.users(ctx)
	if err != nil {
		return User{}, err
	}
	if slices.ContainsFunc(others, func(o User) bool { return o.ID != u.ID && o.NavidromeUser == u.NavidromeUser }) {
		return User{}, invalid("%s is already set up", u.NavidromeUser)
	}
	if u.sealed, err = seal(s.opt.Secret, password); err != nil {
		return User{}, err
	}
	if u.ID, err = s.st.saveUser(ctx, u); err != nil {
		return User{}, err
	}
	if listenerChanged {
		if err := s.st.forgetListenBrainzPlaylists(ctx, u.ID); err != nil {
			return User{}, err
		}
	}
	if ownerChanged {
		s.tryDeletingPlaylistsOf(ctx, old)
		if err := s.st.forgetNavidromePlaylists(ctx, u.ID); err != nil {
			return User{}, err
		}
	}
	s.CheckNow()
	return u, nil
}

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

func stillFollowed(users []User, currents []Current) []Current {
	out := []Current{}
	for _, c := range currents {
		if c.Playlist == "" {
			continue
		}
		if slices.ContainsFunc(users, func(u User) bool { return u.ID == c.UserID && slices.Contains(u.Follow, c.Patch) }) {
			out = append(out, c)
		}
	}
	return out
}

func (s *Service) followedCurrents(ctx context.Context, users []User) ([]Current, error) {
	currents, err := s.st.currents(ctx)
	if err != nil {
		return nil, err
	}
	return stillFollowed(users, currents), nil
}

func (s *Service) Sync(ctx context.Context) error {
	users, err := s.st.users(ctx)
	if err != nil {
		return err
	}
	all, err := s.st.currents(ctx)
	if err != nil {
		return err
	}
	currents := stillFollowed(users, all)
	var errs []error
	for _, u := range users {
		var mine, unfollowed []Current
		for _, c := range currents {
			if c.UserID == u.ID {
				mine = append(mine, c)
			}
		}
		for _, c := range all {
			if c.UserID == u.ID && c.NavidromeID != "" && !slices.Contains(u.Follow, c.Patch) {
				unfollowed = append(unfollowed, c)
			}
		}
		if len(mine)+len(unfollowed) == 0 {
			continue
		}
		sess, err := s.session(ctx, u)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", u.NavidromeUser, err))
			continue
		}
		if err := s.deletePlaylists(ctx, sess, unfollowed); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", u.NavidromeUser, err))
		}
		for _, c := range mine {
			if err := s.syncOne(ctx, sess, u, c); err != nil {
				errs = append(errs, fmt.Errorf("%s, %s: %w", u.NavidromeUser, c.Patch, err))
			}
		}
	}
	return errors.Join(errs...)
}

func (s *Service) songID(ctx context.Context, sess Session, path string) (string, bool, error) {
	s.mu.Lock()
	id, ok := s.songIDByPath[path]
	s.mu.Unlock()
	if ok {
		return id, true, nil
	}
	song, ok, err := sess.SongByPath(ctx, path)
	if err != nil || !ok {
		return "", false, err
	}
	s.mu.Lock()
	s.songIDByPath[path] = song.ID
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
	storedID := c.NavidromeID
	if len(ids) == 0 {
		return nil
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
	if c.NavidromeID == storedID && c.SyncedTracks == len(ids) && c.SyncedAt != nil {
		return nil
	}
	c.SyncedTracks = len(ids)
	return s.st.setSynced(ctx, c)
}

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

func (s *Service) ForgetUnwanted(ctx context.Context) error {
	users, err := s.st.users(ctx)
	if err != nil {
		return err
	}
	currents, err := s.followedCurrents(ctx, users)
	if err != nil {
		return err
	}
	links := make([]string, len(currents))
	for i, c := range currents {
		links[i] = c.Playlist
	}
	n, err := s.opt.Jobs.ForgetWantedRecommendations(ctx, links)
	if n > 0 {
		slog.Info("wanted tracks no current recommendation playlist waits for are forgotten", "tracks", n)
	}
	return err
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
	if err := s.ForgetUnwanted(ctx); err != nil && ctx.Err() == nil {
		slog.Warn("forgetting wanted tracks of replaced recommendation playlists", "err", err)
	}
	if due && ctx.Err() == nil {
		if err := s.Expire(ctx, time.Now()); err != nil && ctx.Err() == nil {
			slog.Warn("expiring recommendations", "err", err)
		}
	}
}
