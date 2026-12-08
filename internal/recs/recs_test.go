package recs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/text/unicode/norm"

	"github.com/jigsmiths/dredge/internal/db"
	"github.com/jigsmiths/dredge/internal/jobs"
	"github.com/jigsmiths/dredge/internal/library"
	"github.com/jigsmiths/dredge/internal/listenbrainz"
	"github.com/jigsmiths/dredge/internal/navidrome"
	"github.com/jigsmiths/dredge/internal/track"
)

const (
	weekly    = "https://listenbrainz.org/playlist/8c0f982c-099b-449f-8f50-bee0291b1041"
	barracuda = "Singles/Heart/Barracuda.flac"
	uprising  = "Singles/Muse/Uprising.flac"
)

type fakeNavidrome struct {
	mu        sync.Mutex
	passwords map[string]string
	indexed   map[string]string
	starred   map[string][]string
	lists     map[string]*navidrome.Playlist
	lookups   int
	writes    int
	made      int
}

func newNavidrome() *fakeNavidrome {
	return &fakeNavidrome{
		passwords: map[string]string{"alice": "alicepass", "bob": "bobpass"},
		indexed:   map[string]string{}, starred: map[string][]string{}, lists: map[string]*navidrome.Playlist{},
	}
}

func (f *fakeNavidrome) index(paths ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range paths {
		f.indexed[p] = "song-" + p
	}
}

func (f *fakeNavidrome) login(_ context.Context, user, password string) (Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p, ok := f.passwords[user]; !ok || p != password {
		return nil, navidrome.ErrLogin
	}
	return &fakeSession{f, user}, nil
}

type fakeSession struct {
	f    *fakeNavidrome
	user string
}

func (s *fakeSession) SongByPath(_ context.Context, path string) (navidrome.Song, bool, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	s.f.lookups++
	for p, id := range s.f.indexed {
		if norm.NFC.String(p) == norm.NFC.String(path) {
			return navidrome.Song{ID: id, Path: p}, true, nil
		}
	}
	return navidrome.Song{}, false, nil
}

func (s *fakeSession) Starred(context.Context) ([]navidrome.Song, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	var out []navidrome.Song
	for _, p := range s.f.starred[s.user] {
		out = append(out, navidrome.Song{ID: s.f.indexed[p], Path: p, Starred: true})
	}
	return out, nil
}

func (s *fakeSession) Playlist(_ context.Context, id string) (navidrome.Playlist, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	p, ok := s.f.lists[id]
	if !ok {
		return navidrome.Playlist{}, navidrome.ErrNotFound
	}
	return *p, nil
}

func (s *fakeSession) CreatePlaylist(_ context.Context, name string, ids []string) (string, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	s.f.writes++
	s.f.made++
	id := fmt.Sprintf("list-%d", s.f.made)
	s.f.lists[id] = &navidrome.Playlist{ID: id, Name: name, Owner: s.user, SongIDs: ids}
	return id, nil
}

func (s *fakeSession) DeletePlaylist(_ context.Context, id string) error {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	p, ok := s.f.lists[id]
	if !ok {
		return navidrome.ErrNotFound
	}
	if p.Owner != s.user {
		return errors.New("not yours")
	}
	delete(s.f.lists, id)
	return nil
}

func (f *fakeNavidrome) listCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.lists)
}

func (s *fakeSession) SetPlaylistSongs(_ context.Context, id string, ids []string) error {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	s.f.writes++
	if s.f.lists[id].Owner != s.user {
		return errors.New("not yours")
	}
	s.f.lists[id].SongIDs = ids
	return nil
}

func (s *fakeSession) UpdatePlaylist(_ context.Context, id, name string, public bool) error {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	s.f.writes++
	s.f.lists[id].Name, s.f.lists[id].Public = name, public
	return nil
}

type fakeListenBrainz struct {
	mu      sync.Mutex
	users   map[string]bool
	err     error
	listens map[string][]listenbrainz.Listen
	similar map[string][]listenbrainz.SimilarArtist
	since   []time.Time

	similarAsked []string
	looking      func()

	fresh      []listenbrainz.Release
	freshAsked int
}

func (f *fakeListenBrainz) FreshReleases(context.Context) ([]listenbrainz.Release, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.freshAsked++
	if f.err != nil {
		return nil, f.err
	}
	return slices.Clone(f.fresh), nil
}

func (f *fakeListenBrainz) Listens(_ context.Context, user string, since time.Time) ([]listenbrainz.Listen, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.since = append(f.since, since)
	if f.looking != nil {
		f.looking()
	}
	if f.err != nil {
		return nil, f.err
	}
	if !f.users[user] {
		return nil, listenbrainz.ErrNoUser
	}
	var out []listenbrainz.Listen
	for _, l := range f.listens[user] {
		if !l.At.Before(since) {
			out = append(out, l)
		}
	}
	return out, nil
}

func (f *fakeListenBrainz) SimilarArtists(_ context.Context, mbid string) ([]listenbrainz.SimilarArtist, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.similarAsked = append(f.similarAsked, mbid)
	return f.similar[mbid], nil
}

type fakeLibrary struct {
	mu    sync.Mutex
	owned map[string]bool
}

func (f *fakeLibrary) own(ts ...track.Track) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, t := range ts {
		f.owned[t.Artists[0]+" - "+t.Title] = true
	}
}

func (f *fakeLibrary) ByMeta(_ context.Context, title string, artists []string) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := artists[0] + " - " + title
	if f.owned[key] {
		return "Singles/" + key + ".flac", true, nil
	}
	return "", false, nil
}

type fakeCatalogue struct {
	mu    sync.Mutex
	top   map[string][]track.Track
	asked []string

	releases      map[string][]track.Track
	releasesAsked []string
}

func (f *fakeCatalogue) ReleaseTracks(_ context.Context, mbid string) ([]track.Track, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.releasesAsked = append(f.releasesAsked, mbid)
	return f.releases[mbid], nil
}

func (f *fakeCatalogue) ArtistTopTracks(_ context.Context, mbid string) ([]track.Track, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, mbid)
	return f.top[mbid], nil
}

type rig struct {
	t    *testing.T
	conn *sql.DB
	root string
	nd   *fakeNavidrome
	lb   *fakeListenBrainz
	cat  *fakeCatalogue
	lib  *fakeLibrary
	jobs *jobs.Manager
	s    *Service
}

func newRig(t *testing.T) *rig {
	t.Helper()
	conn, err := db.Connect(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	r := &rig{t: t, conn: conn, root: t.TempDir(), nd: newNavidrome()}
	r.lb = &fakeListenBrainz{users: map[string]bool{"alice-lb": true, "bob-lb": true}}
	r.cat = &fakeCatalogue{top: map[string][]track.Track{}, releases: map[string][]track.Track{}}
	r.lib = &fakeLibrary{owned: map[string]bool{}}
	r.jobs = jobs.NewManager(jobs.NewStore(conn), jobs.Deps{})
	r.s = New(Options{
		DB: conn, Jobs: r.jobs, Login: r.nd.login, ListenBrainz: r.lb, Catalogue: r.cat, Library: r.lib, Secret: "s3cret",
		Layout: library.Layout{Root: r.root, SinglesDir: "Singles"},
	})
	return r
}

func (r *rig) user(name string) User {
	r.t.Helper()
	u, err := r.s.SaveUser(context.Background(), UserInput{NavidromeUser: name, Password: name + "pass", ListenBrainzUser: name + "-lb"})
	if err != nil {
		r.t.Fatal(err)
	}
	return u
}

func (r *rig) members(link string, paths ...string) {
	r.t.Helper()
	ms := make([]jobs.Member, len(paths))
	for i, p := range paths {
		ms[i] = jobs.Member{Pos: i, Title: fmt.Sprintf("Track %d", i), Artists: []string{"Artist"}, Path: p}
	}
	if err := r.jobs.ReplaceMembersKeepingPaths(context.Background(), link, ms); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) current(u User, link string, paths ...string) {
	r.t.Helper()
	r.members(link, paths...)
	if err := r.s.st.setCurrent(context.Background(), u.ID, DiscoveryType, link, "Weekly Discovery for "+u.ListenBrainzUser); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) sync() {
	r.t.Helper()
	if err := r.s.Sync(context.Background()); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) onlyList() navidrome.Playlist {
	r.t.Helper()
	r.nd.mu.Lock()
	defer r.nd.mu.Unlock()
	if len(r.nd.lists) != 1 {
		r.t.Fatalf("lists = %+v, want one", r.nd.lists)
	}
	for _, p := range r.nd.lists {
		return *p
	}
	return navidrome.Playlist{}
}

func ids(paths ...string) []string {
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = "song-" + p
	}
	return out
}

func TestAPasswordIsStoredEncryptedAndNeverReturned(t *testing.T) {
	r := newRig(t)
	u := r.user("alice")
	if u.ID == 0 || u.NavidromeUser != "alice" || !reflect.DeepEqual(u.Follow, []string{DiscoveryType}) {
		t.Errorf("user = %+v", u)
	}
	var stored []byte
	if err := r.conn.QueryRow(`SELECT sealed_navidrome_password FROM rec_users`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stored), "alicepass") {
		t.Error("the password is stored as typed")
	}
	if got, err := open("s3cret", stored); err != nil || got != "alicepass" {
		t.Errorf("open = %q, %v", got, err)
	}
	if _, err := open("another key", stored); err == nil {
		t.Error("another key opened the password")
	}
	us, err := r.s.Users(context.Background())
	if err != nil || len(us) != 1 {
		t.Fatalf("users = %+v, %v", us, err)
	}
}

func TestSavingAUserChecksBothAccountsFirst(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	for name, in := range map[string]UserInput{
		"wrong password":       {NavidromeUser: "alice", Password: "nope", ListenBrainzUser: "alice-lb"},
		"unknown listenbrainz": {NavidromeUser: "alice", Password: "alicepass", ListenBrainzUser: "nobody"},
		"no password":          {NavidromeUser: "alice", ListenBrainzUser: "alice-lb"},
		"no user":              {Password: "alicepass", ListenBrainzUser: "alice-lb"},
		"unknown type":         {NavidromeUser: "alice", Password: "alicepass", ListenBrainzUser: "alice-lb", Follow: []string{"monthly"}},
		"a ListenBrainz type":  {NavidromeUser: "alice", Password: "alicepass", ListenBrainzUser: "alice-lb", Follow: []string{"weekly-exploration"}},
	} {
		if _, err := r.s.SaveUser(ctx, in); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
	if us, _ := r.s.Users(ctx); len(us) != 0 {
		t.Errorf("users = %+v, want none saved", us)
	}
}

func TestAUserCanBeChangedWithoutTypingThePasswordAgain(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	u := r.user("alice")
	got, err := r.s.SaveUser(ctx, UserInput{ID: u.ID, NavidromeUser: "alice", ListenBrainzUser: "bob-lb"})
	if err != nil || got.ListenBrainzUser != "bob-lb" || len(got.Follow) != 1 {
		t.Fatalf("user = %+v, %v", got, err)
	}
	if _, err := r.s.SaveUser(ctx, UserInput{ID: 99, NavidromeUser: "alice", Password: "alicepass", ListenBrainzUser: "alice-lb"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
	if err := r.s.DeleteUser(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.s.DeleteUser(ctx, u.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second delete = %v, want ErrNotFound", err)
	}
}

func TestUsersCannotBeSavedOnAServerThatIsNotSetUp(t *testing.T) {
	in := UserInput{NavidromeUser: "alice", Password: "alicepass", ListenBrainzUser: "alice-lb"}
	for name, change := range map[string]func(*Options){
		"no api key":   func(o *Options) { o.NoAPIKey = true },
		"no navidrome": func(o *Options) { o.Login = nil },
		"no secret":    func(o *Options) { o.Secret = "" },
	} {
		r := newRig(t)
		o := r.s.opt
		change(&o)
		s := New(o)
		if _, err := s.SaveUser(context.Background(), in); !errors.Is(err, ErrOff) {
			t.Errorf("%s: err = %v, want ErrOff", name, err)
		}
		if s.Ready() == "" {
			t.Errorf("%s: Ready() is empty, want what is missing", name)
		}
	}
	if r := newRig(t); r.s.Ready() != "" {
		t.Errorf("Ready() = %q for a server that is set up", r.s.Ready())
	}
}

func TestSettingsHaveSafeDefaultsAndAreChecked(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	got, err := r.s.Settings(ctx)
	if err != nil || got != (Settings{GraceDays: 14, DryRun: true, CheckInterval: "6h"}) {
		t.Fatalf("defaults = %+v, %v", got, err)
	}
	if err := r.s.SaveSettings(ctx, Settings{GraceDays: 30, DryRun: false, CheckInterval: "90m"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.s.Settings(ctx); got != (Settings{GraceDays: 30, DryRun: false, CheckInterval: "1h30m0s"}) {
		t.Errorf("saved = %+v", got)
	}
	for _, bad := range []Settings{{GraceDays: 0, CheckInterval: "6h"}, {GraceDays: 14, CheckInterval: "soon"}, {GraceDays: 14, CheckInterval: "10s"}} {
		if err := r.s.SaveSettings(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("SaveSettings(%+v) = %v, want ErrInvalid", bad, err)
		}
	}
}

func TestSyncMakesAPublicPlaylistOfWhatNavidromeHasIndexed(t *testing.T) {
	r := newRig(t)
	u := r.user("alice")
	r.current(u, weekly, barracuda, uprising, "")
	r.nd.index(barracuda)
	r.sync()

	p := r.onlyList()
	if p.Name != "Weekly Discovery (alice)" || p.Owner != "alice" || !p.Public || !reflect.DeepEqual(p.SongIDs, ids(barracuda)) {
		t.Fatalf("playlist = %+v", p)
	}
	cs, _ := r.s.Currents(context.Background())
	if len(cs) != 1 || cs[0].NavidromeID != p.ID || cs[0].SyncedTracks != 1 || cs[0].Total != 3 || cs[0].SyncedAt == nil {
		t.Errorf("current = %+v", cs)
	}

	r.nd.index(uprising)
	r.sync()
	if p := r.onlyList(); !reflect.DeepEqual(p.SongIDs, ids(barracuda, uprising)) {
		t.Errorf("after the scan: %+v", p)
	}
}

func TestSyncWithNothingNewWritesNothing(t *testing.T) {
	r := newRig(t)
	r.current(r.user("alice"), weekly, barracuda, uprising)
	r.nd.index(barracuda, uprising)
	r.sync()
	writes, lookups := r.nd.writes, r.nd.lookups
	r.sync()
	if r.nd.writes != writes {
		t.Errorf("a second sync wrote %d times", r.nd.writes-writes)
	}
	if r.nd.lookups != lookups {
		t.Errorf("a second sync looked up %d songs it already knew", r.nd.lookups-lookups)
	}
}

func TestASongNavidromeGaveANewIDIsFoundAgainAfterTheNextLook(t *testing.T) {
	r := newRig(t)
	r.current(r.user("alice"), weekly, barracuda)
	r.nd.index(barracuda)
	r.sync()
	r.nd.mu.Lock()
	r.nd.indexed[barracuda] = "song-after-a-rescan"
	r.nd.mu.Unlock()
	r.poll()
	r.sync()
	if got := r.onlyList().SongIDs; !reflect.DeepEqual(got, []string{"song-after-a-rescan"}) {
		t.Errorf("songs = %v, want the id Navidrome uses now", got)
	}
}

func TestSyncWaitsUntilNavidromeHasATrack(t *testing.T) {
	r := newRig(t)
	r.current(r.user("alice"), weekly, barracuda)
	r.sync()
	if len(r.nd.lists) != 0 {
		t.Errorf("lists = %+v, want none before anything is indexed", r.nd.lists)
	}
}

func TestNextWeekReplacesTheSamePlaylistEvenAfterARename(t *testing.T) {
	r := newRig(t)
	u := r.user("alice")
	r.current(u, weekly, barracuda)
	r.nd.index(barracuda, uprising)
	r.sync()
	first := r.onlyList()
	r.nd.mu.Lock()
	r.nd.lists[first.ID].Name = "My finds"
	r.nd.mu.Unlock()

	r.current(u, "https://listenbrainz.org/playlist/a6a9d3c7-23d4-40aa-8049-c6f39cddc9b3", uprising)
	r.sync()
	if p := r.onlyList(); p.ID != first.ID || p.Name != "My finds" || !reflect.DeepEqual(p.SongIDs, ids(uprising)) {
		t.Errorf("playlist = %+v, want the same one with the new tracks and the user's name", p)
	}
}

func TestADeletedNavidromePlaylistIsMadeAgain(t *testing.T) {
	r := newRig(t)
	r.current(r.user("alice"), weekly, barracuda)
	r.nd.index(barracuda)
	r.sync()
	r.nd.mu.Lock()
	r.nd.lists = map[string]*navidrome.Playlist{}
	r.nd.mu.Unlock()
	r.sync()
	r.sync()
	if p := r.onlyList(); !p.Public || !reflect.DeepEqual(p.SongIDs, ids(barracuda)) {
		t.Errorf("playlist = %+v", p)
	}
}

func TestAnotherNavidromeUserGetsPlaylistsOfTheirOwn(t *testing.T) {
	r := newRig(t)
	u := r.user("alice")
	r.nd.index(barracuda)
	r.current(u, weekly, barracuda)
	r.sync()
	if _, err := r.s.SaveUser(context.Background(), UserInput{ID: u.ID, NavidromeUser: "bob", Password: "bobpass", ListenBrainzUser: "alice-lb"}); err != nil {
		t.Fatal(err)
	}
	r.sync()
	r.sync()
	r.nd.mu.Lock()
	defer r.nd.mu.Unlock()
	owners := map[string][]string{}
	for _, p := range r.nd.lists {
		owners[p.Owner] = p.SongIDs
	}
	if len(r.nd.lists) != 1 || !reflect.DeepEqual(owners["bob"], ids(barracuda)) {
		t.Errorf("playlists by owner = %v, want alice's deleted and one made for bob", owners)
	}
}

func TestRemovingAUserDeletesTheirNavidromePlaylists(t *testing.T) {
	r := newRig(t)
	alice := r.user("alice")
	r.current(alice, weekly, barracuda)
	r.current(r.user("bob"), "https://listenbrainz.org/playlist/a6a9d3c7-23d4-40aa-8049-c6f39cddc9b3", uprising)
	r.nd.index(barracuda, uprising)
	r.sync()
	if err := r.s.DeleteUser(context.Background(), alice.ID); err != nil {
		t.Fatal(err)
	}
	if p := r.onlyList(); p.Owner != "bob" {
		t.Errorf("the playlist left is %+v, want only bob's", p)
	}
}

func TestAUserIsRemovedEvenWhenTheirPlaylistsCannotBeDeleted(t *testing.T) {
	r := newRig(t)
	alice := r.user("alice")
	r.current(alice, weekly, barracuda)
	r.nd.index(barracuda)
	r.sync()
	r.nd.mu.Lock()
	r.nd.passwords["alice"] = "changed since"
	r.nd.mu.Unlock()
	if err := r.s.DeleteUser(context.Background(), alice.ID); err != nil {
		t.Fatalf("err = %v, want the user removed all the same", err)
	}
	if us, _ := r.s.Users(context.Background()); len(us) != 0 {
		t.Errorf("users = %+v, want none", us)
	}
}

func TestEachUserGetsTheirOwnPlaylist(t *testing.T) {
	r := newRig(t)
	r.current(r.user("alice"), weekly, barracuda)
	r.current(r.user("bob"), "https://listenbrainz.org/playlist/a6a9d3c7-23d4-40aa-8049-c6f39cddc9b3", uprising)
	r.nd.index(barracuda, uprising)
	r.sync()
	got := map[string]string{}
	for _, p := range r.nd.lists {
		got[p.Owner] = p.Name + " " + strings.Join(p.SongIDs, ",")
	}
	want := map[string]string{
		"alice": "Weekly Discovery (alice) song-" + barracuda,
		"bob":   "Weekly Discovery (bob) song-" + uprising,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("lists = %v, want %v", got, want)
	}
}
