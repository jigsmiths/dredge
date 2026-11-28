package scenario

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jigsmiths/dredge/internal/spotify"
	"github.com/jigsmiths/dredge/internal/track"
)

var (
	barracuda = song("Heart", "Barracuda")
	uprising  = song("Muse", "Uprising")
	jolene    = song("Dolly Parton", "Jolene")
	heroes    = song("David Bowie", "Heroes")
	wedding   = song("Ashe", "Stop The Wedding")
)

const weekly = "weekly-exploration"

func trash(t track.Track) string { return ".dredge-trash/" + path(t) }

// 1
func TestANewUserGetsTheirWeeklyPlaylistInNavidrome(t *testing.T) {
	w := newWorld(t)
	w.cat.stock(barracuda, uprising, jolene)
	w.lb.publish("alice-lb", weekly, day(0), barracuda, uprising, jolene)

	w.addUser("alice")
	if st := w.status(); !st.On || len(st.Users) != 1 || len(st.Users[0].Playlists) != 0 {
		t.Fatalf("status after adding the user = %+v", st)
	}

	w.check()
	if got, want := w.files(), []string{path(jolene), path(barracuda), path(uprising)}; !slices.Equal(got, want) {
		t.Fatalf("files = %v, want %v", got, want)
	}
	if err := w.recs.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ls := w.nd.listsOf("alice"); len(ls) != 0 {
		t.Fatalf("a playlist exists before Navidrome has scanned: %+v", ls)
	}

	w.sync()
	p := w.onlyList("alice")
	if p.Name != "Weekly Exploration (alice)" || !p.Public || p.Owner != "alice" {
		t.Errorf("playlist = %+v", p)
	}
	w.wantList("alice", barracuda, uprising, jolene)

	st := w.status()
	if pl := st.Users[0].Playlists; len(pl) != 1 || pl[0].Synced != 3 || pl[0].Total != 3 || pl[0].Patch != weekly {
		t.Errorf("status playlists = %+v", pl)
	}
	if st.Provisional != 3 || st.Kept != 0 || st.CheckedAt == nil {
		t.Errorf("status = %+v, want three files on trial", st)
	}
}

// 2
func TestBadDetailsAreRefusedAndNothingIsStored(t *testing.T) {
	w := newWorld(t)
	for name, body := range map[string]string{
		"wrong Navidrome password":   `{"navidrome_user":"alice","navidrome_password":"guess","listenbrainz_user":"alice-lb"}`,
		"unknown Navidrome user":     `{"navidrome_user":"carol","navidrome_password":"carol-pw","listenbrainz_user":"alice-lb"}`,
		"unknown ListenBrainz user":  `{"navidrome_user":"alice","navidrome_password":"alice-pw","listenbrainz_user":"alcie-lb"}`,
		"a type that does not exist": `{"navidrome_user":"alice","navidrome_password":"alice-pw","listenbrainz_user":"alice-lb","follow":["monthly"]}`,
	} {
		if code, raw := w.call("POST", "/api/recs/users", body); code != http.StatusBadRequest {
			t.Errorf("%s: %d %s, want 400", name, code, raw)
		}
	}
	if _, raw := w.call("GET", "/api/recs/settings", ""); !strings.Contains(raw, `"users":[]`) {
		t.Errorf("settings = %s, want no users", raw)
	}

	open := newWorldWithKey(t, "")
	code, raw := open.call("POST", "/api/recs/users", `{"navidrome_user":"alice","navidrome_password":"alice-pw","listenbrainz_user":"alice-lb"}`)
	if code != http.StatusConflict || !strings.Contains(raw, "DREDGE_API_KEY") {
		t.Errorf("saving with no API key set: %d %s, want 409 naming the key", code, raw)
	}
	var n int
	for _, x := range []*world{w, open} {
		if err := x.conn.QueryRow(`SELECT COUNT(*) FROM rec_users`).Scan(&n); err != nil || n != 0 {
			t.Errorf("stored users = %d, %v", n, err)
		}
	}
}

// 3
func TestTwoUsersWhoseListsShareATrackShareOneFile(t *testing.T) {
	w := newWorld(t)
	w.cat.stock(barracuda, uprising, jolene)
	w.lb.publish("alice-lb", weekly, day(0), barracuda, uprising)
	w.lb.publish("bob-lb", weekly, day(0), uprising, jolene)
	w.addUser("alice")
	w.addUser("bob")
	w.check()
	w.sync()

	if got := w.files(); len(got) != 3 {
		t.Errorf("files = %v, want three, the shared one once", got)
	}
	ps := w.provisional()
	if len(ps) != 3 || ps[path(uprising)].KeptAt != nil {
		t.Errorf("provisional = %+v, want one row per file and the shared one not kept", ps)
	}
	w.wantList("alice", barracuda, uprising)
	w.wantList("bob", uprising, jolene)
	if a, b := w.onlyList("alice"), w.onlyList("bob"); a.ID == b.ID || a.Name != "Weekly Exploration (alice)" || b.Name != "Weekly Exploration (bob)" {
		t.Errorf("playlists = %+v and %+v", a, b)
	}

	// alice moves on; the shared track stays for bob
	w.settings(false)
	w.lb.publish("alice-lb", weekly, day(7), jolene)
	w.check()
	w.sync()
	w.mustExpire(day(7))
	w.mustExpire(day(40))
	if w.exists(path(barracuda)) {
		t.Error("the track only alice's old list had is still there")
	}
	if !w.exists(path(uprising)) || !w.exists(path(jolene)) {
		t.Error("a track bob's current list has was removed")
	}
}

// 4
func TestATrackTheLibraryAlreadyHadIsNeverOnTrial(t *testing.T) {
	w := newWorld(t)
	w.cat.stock(barracuda, uprising)
	w.spot.lists[spotifyList] = &spotify.Collection{Kind: spotify.KindPlaylist, Name: "Mine", Tracks: []track.Track{barracuda}}
	if _, _, err := w.jobs.Submit(context.Background(), "https://open.spotify.com/playlist/"+spotifyList); err != nil {
		t.Fatal(err)
	}
	w.settle()

	w.lb.publish("alice-lb", weekly, day(0), barracuda, uprising)
	w.addUser("alice")
	w.settings(false)
	w.check()
	w.sync()
	w.wantList("alice", barracuda, uprising)
	if ps := w.provisional(); len(ps) != 1 || ps[path(uprising)].Path == "" {
		t.Fatalf("provisional = %+v, want only the track fetched for the recommendation", ps)
	}

	w.lb.publish("alice-lb", weekly, day(7), jolene)
	w.check()
	for _, d := range []int{7, 21, 60, 400} {
		w.mustExpire(day(d))
	}
	if !w.exists(path(barracuda)) {
		t.Error("a track the library had before any recommendation was removed")
	}
	if w.exists(path(uprising)) {
		t.Error("the track on trial is still there after a year")
	}
}

// 5
func TestATrackThatArrivesDaysLaterStillJoinsThePlaylist(t *testing.T) {
	w := newWorld(t)
	w.cat.stock(barracuda)
	w.cat.know(uprising) // listed, not downloadable yet
	link := w.lb.publish("alice-lb", weekly, day(0), barracuda, uprising, wedding)
	w.addUser("alice")
	w.check()
	w.sync()
	w.wantList("alice", barracuda)
	if got := w.wanted(); !slices.Equal(got, []string{"Stop The Wedding", "Uprising"}) {
		t.Fatalf("wanted = %v", got)
	}
	if st := w.status(); st.Users[0].Playlists[0].Synced != 1 || st.Users[0].Playlists[0].Total != 3 {
		t.Errorf("status = %+v, want 1 of 3", st.Users[0].Playlists)
	}

	// days later the catalogue gets one, and someone on Soulseek shares the other
	w.cat.stock(uprising)
	w.slsk.mu.Lock()
	w.slsk.shared["Stop The Wedding"] = true
	w.slsk.mu.Unlock()
	w.lookForWanted(func() bool { return len(w.wanted()) == 0 })

	ps := w.provisional()
	if len(ps) != 3 || ps[path(uprising)].Size == 0 || ps[path(wedding)].Size == 0 {
		t.Errorf("provisional = %+v, want the two late arrivals on trial too", ps)
	}
	w.sync()
	w.wantList("alice", barracuda, uprising, wedding)
	ms, _ := w.jobs.Members(context.Background(), link)
	if len(ms) != 3 || ms[1].Path != path(uprising) || ms[2].Path != path(wedding) {
		t.Errorf("members = %+v", ms)
	}
}

// 6
func TestNextWeekReplacesTheSameNavidromePlaylist(t *testing.T) {
	w := newWorld(t)
	w.cat.stock(barracuda, uprising, jolene, heroes)
	w.lb.publish("alice-lb", weekly, day(0), barracuda, uprising)
	w.addUser("alice")
	w.check()
	w.sync()
	first := w.onlyList("alice")

	w.nd.mu.Lock()
	w.nd.lists[first.ID].Name = "Alice's finds"
	w.nd.mu.Unlock()

	w.lb.publish("alice-lb", weekly, day(7), jolene, heroes, uprising)
	w.check()
	w.sync()
	p := w.onlyList("alice")
	if p.ID != first.ID || p.Name != "Alice's finds" || !p.Public {
		t.Errorf("playlist = %+v, want the same one, still under the name alice gave it", p)
	}
	w.wantList("alice", jolene, heroes, uprising)

	// nothing new on later looks: no second playlist, no change
	w.check()
	w.sync()
	w.wantList("alice", jolene, heroes, uprising)
}

// 7
func TestTheLifeOfAFileNobodyKept(t *testing.T) {
	w := newWorld(t)
	w.cat.stock(barracuda, uprising)
	w.lb.publish("alice-lb", weekly, day(0), barracuda)
	w.addUser("alice")
	w.check()
	w.sync()

	// listed
	w.mustExpire(day(1))
	w.mustExpire(day(6))
	if !w.exists(path(barracuda)) || len(w.status().Due) != 0 {
		t.Fatal("a file in the current playlist is due or gone")
	}

	// unlisted: next week's playlist does not have it
	w.lb.publish("alice-lb", weekly, day(7), uprising)
	w.check()
	w.sync()
	w.mustExpire(day(7))
	st := w.status()
	if len(st.Due) != 1 || st.Due[0].Path != path(barracuda) || !st.Due[0].ExpiresAt.Equal(day(21)) {
		t.Fatalf("due = %+v, want Barracuda on day 21", st.Due)
	}

	// the grace period is not over
	w.mustExpire(day(20))
	if !w.exists(path(barracuda)) {
		t.Fatal("removed during the grace period")
	}

	// over, but the dry run is still on: only logged
	w.mustExpire(day(21))
	w.mustExpire(day(30))
	if !w.exists(path(barracuda)) || w.exists(trash(barracuda)) || !w.status().DryRun {
		t.Fatal("a dry run moved the file")
	}

	// dry run off: to the trash, out of the library and out of Navidrome
	w.settings(false)
	w.mustExpire(day(30))
	if w.exists(path(barracuda)) || !w.exists(trash(barracuda)) {
		t.Fatal("not moved to the trash")
	}
	w.sync()
	w.wantList("alice", uprising)
	if st := w.status(); st.Trash != 1 || st.Provisional != 1 || len(st.Due) != 0 {
		t.Errorf("status = %+v, want one in the trash and Uprising still on trial", st)
	}

	// a week later it is gone for good
	w.mustExpire(day(36))
	if !w.exists(trash(barracuda)) {
		t.Fatal("deleted from the trash before a week")
	}
	w.mustExpire(day(37))
	if w.exists(trash(barracuda)) || w.status().Trash != 0 {
		t.Error("still in the trash after a week")
	}
	if !w.exists(path(uprising)) {
		t.Error("the current playlist's track is gone")
	}
}

// 8
func TestAStarByEitherUserKeepsAFileForGood(t *testing.T) {
	w := newWorld(t)
	w.cat.stock(barracuda, uprising, jolene, heroes)
	w.lb.publish("alice-lb", weekly, day(0), barracuda, uprising, jolene)
	w.lb.publish("bob-lb", weekly, day(0), heroes)
	w.addUser("alice")
	w.addUser("bob")
	w.settings(false)
	w.check()
	w.sync()

	// bob stars a track that only alice's playlist has: the playlist is public
	w.nd.star("bob", path(barracuda))

	w.lb.publish("alice-lb", weekly, day(7), heroes)
	w.check()
	w.sync()
	w.mustExpire(day(7))

	// alice stars one in the middle of its grace period
	w.mustExpire(day(12))
	w.nd.star("alice", path(uprising))

	for _, d := range []int{21, 22, 60, 400} {
		w.mustExpire(day(d))
	}
	if !w.exists(path(barracuda)) {
		t.Error("the track bob starred was removed")
	}
	if !w.exists(path(uprising)) {
		t.Error("the track alice starred during the grace period was removed")
	}
	if w.exists(path(jolene)) {
		t.Error("the track nobody starred is still there")
	}
	if st := w.status(); st.Kept != 2 {
		t.Errorf("kept = %d, want 2", st.Kept)
	}

	// taking the star away later does not put the file back on trial
	w.nd.mu.Lock()
	w.nd.stars = map[string][]string{}
	w.nd.mu.Unlock()
	w.mustExpire(day(500))
	if !w.exists(path(barracuda)) || !w.exists(path(uprising)) {
		t.Error("a file that was kept once was removed after the star went")
	}
}

// 9
func TestAskingForATrackOnTrialKeepsIt(t *testing.T) {
	w := newWorld(t)
	w.cat.stock(barracuda, uprising, jolene)
	w.lb.publish("alice-lb", weekly, day(0), barracuda, uprising, jolene)
	w.addUser("alice")
	w.settings(false)
	w.check()
	w.sync()

	// a Spotify playlist of someone's own has one of them
	w.spot.lists[spotifyList] = &spotify.Collection{Kind: spotify.KindPlaylist, Name: "Mine", Tracks: []track.Track{barracuda}}
	if _, _, err := w.jobs.Submit(context.Background(), "https://open.spotify.com/playlist/"+spotifyList); err != nil {
		t.Fatal(err)
	}
	// and another is picked from search
	if _, _, err := w.jobs.SubmitTrack(context.Background(), w.cat.know(uprising), uprising.Title, uprising.Artists); err != nil {
		t.Fatal(err)
	}
	w.settle()
	if got := w.files(); len(got) != 3 {
		t.Fatalf("files = %v, want no second copies", got)
	}

	w.lb.publish("alice-lb", weekly, day(7), heroes)
	w.check()
	for _, d := range []int{7, 21, 60} {
		w.mustExpire(day(d))
	}
	if !w.exists(path(barracuda)) || !w.exists(path(uprising)) {
		t.Error("a track someone asked for was removed")
	}
	if w.exists(path(jolene)) {
		t.Error("the track nobody asked for is still there")
	}
}

// 10
func TestNothingIsRemovedWhenDredgeCannotBeSure(t *testing.T) {
	// unlisted is a world where Barracuda left alice's playlist long ago and
	// would be removed on the next look.
	unlisted := func(t *testing.T) *world {
		w := newWorld(t)
		w.cat.stock(barracuda, uprising, jolene)
		w.lb.publish("alice-lb", weekly, day(0), barracuda)
		w.lb.publish("bob-lb", weekly, day(0), jolene)
		w.addUser("alice")
		w.addUser("bob")
		w.settings(false)
		w.check()
		w.sync()
		w.lb.publish("alice-lb", weekly, day(7), uprising)
		w.check()
		w.sync()
		w.mustExpire(day(7))
		return w
	}
	untouched := func(t *testing.T, w *world) {
		t.Helper()
		if !w.exists(path(barracuda)) || w.exists(trash(barracuda)) {
			t.Error("Barracuda was moved")
		}
	}

	t.Run("Navidrome is unreachable", func(t *testing.T) {
		w := unlisted(t)
		w.nd.mu.Lock()
		w.nd.down = true
		w.nd.mu.Unlock()
		if err := w.recs.Expire(context.Background(), day(60)); err == nil {
			t.Error("want an error")
		}
		untouched(t, w)
	})

	t.Run("one user's password no longer works", func(t *testing.T) {
		w := unlisted(t)
		w.nd.mu.Lock()
		w.nd.passwords["bob"] = "changed"
		w.nd.mu.Unlock()
		if err := w.expire(day(60)); err == nil {
			t.Error("want an error: bob's stars cannot be read")
		}
		untouched(t, w)
	})

	t.Run("Navidrome sees the library under another folder", func(t *testing.T) {
		w := newWorld(t)
		w.nd.prefix = "music/"
		w.cat.stock(barracuda, uprising)
		w.lb.publish("alice-lb", weekly, day(0), barracuda)
		w.addUser("alice")
		w.settings(false)
		w.check()
		w.sync()
		w.nd.star("alice", path(barracuda)) // a star dredge cannot match to its own path
		w.lb.publish("alice-lb", weekly, day(7), uprising)
		w.check()
		w.mustExpire(day(7))
		w.mustExpire(day(60))
		untouched(t, w)
		if _, ok := w.provisional()[path(barracuda)]; !ok {
			t.Error("dropped from the provisional table")
		}
		if st := w.status(); st.Unindexed != 1 {
			t.Errorf("unindexed = %d, want the mismatch to show in the status", st.Unindexed)
		}
		if ls := w.nd.listsOf("alice"); len(ls) != 0 {
			t.Errorf("playlists = %+v, want none: no path matched", ls)
		}
	})

	t.Run("another tool moved the file", func(t *testing.T) {
		w := unlisted(t)
		moved := filepath.Join(w.root, "Heart", "Little Queen", "01 Barracuda.flac")
		if err := os.MkdirAll(filepath.Dir(moved), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(w.root, path(barracuda)), moved); err != nil {
			t.Fatal(err)
		}
		w.mustExpire(day(60))
		w.mustExpire(day(90))
		if _, err := os.Stat(moved); err != nil {
			t.Error("the moved file is gone")
		}
		if _, ok := w.provisional()[path(barracuda)]; ok {
			t.Error("still on trial under its old path")
		}
	})

	t.Run("another tool replaced the file", func(t *testing.T) {
		w := unlisted(t)
		if err := os.WriteFile(filepath.Join(w.root, path(barracuda)), append(flac(200000), "retagged elsewhere"...), 0o644); err != nil {
			t.Fatal(err)
		}
		w.mustExpire(day(60))
		w.mustExpire(day(90))
		untouched(t, w)
	})

	t.Run("dredge restarts in the middle of a job", func(t *testing.T) {
		w := newWorld(t)
		w.cat.stock(barracuda, uprising)
		hold, waiting := make(chan struct{}), make(chan string, 4)
		w.cat.mu.Lock()
		w.cat.hold, w.cat.waiting = hold, waiting
		w.cat.mu.Unlock()
		w.lb.publish("alice-lb", weekly, day(0), barracuda, uprising)
		w.addUser("alice")
		w.settings(false)
		if err := w.recs.Poll(context.Background()); err != nil {
			t.Fatal(err)
		}
		<-waiting // a download is under way
		w.restart()
		w.cat.mu.Lock()
		w.cat.hold = nil
		w.cat.mu.Unlock()
		close(hold)
		w.settle()

		if got := w.files(); len(got) != 2 {
			t.Fatalf("files = %v, want both tracks and no leftovers", got)
		}
		if ps := w.provisional(); len(ps) != 2 {
			t.Errorf("provisional = %+v, want both files on trial after the rerun", ps)
		}
		w.sync()
		w.wantList("alice", barracuda, uprising)
		w.mustExpire(day(1))
		w.mustExpire(day(60))
		if len(w.files()) != 2 {
			t.Error("a file of the current playlist was removed after the restart")
		}
	})
}

// 11
func TestRemovingAUser(t *testing.T) {
	w := newWorld(t)
	w.cat.stock(barracuda, uprising, jolene)
	w.lb.publish("alice-lb", weekly, day(0), barracuda, uprising)
	w.lb.publish("bob-lb", weekly, day(0), uprising, jolene)
	w.addUser("alice")
	w.addUser("bob")
	w.settings(false)
	w.check()
	w.sync()
	alices := w.onlyList("alice")

	if code, raw := w.call("DELETE", "/api/recs/users/1", ""); code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", code, raw)
	}
	if st := w.status(); len(st.Users) != 1 || st.Users[0].NavidromeUser != "bob" {
		t.Fatalf("users = %+v", st.Users)
	}

	// her Navidrome playlist is hers: dredge leaves it, and stops updating it
	w.lb.publish("alice-lb", weekly, day(7), jolene)
	w.check()
	w.sync()
	if p := w.onlyList("alice"); p.ID != alices.ID || !slices.Equal(p.SongIDs, alices.SongIDs) {
		t.Errorf("alice's playlist = %+v, want it as it was", p)
	}

	// her tracks are treated like any that left a playlist: gone after the
	// grace period unless someone else's playlist has them
	w.mustExpire(day(7))
	w.mustExpire(day(20))
	if !w.exists(path(barracuda)) {
		t.Fatal("removed before the grace period ended")
	}
	w.mustExpire(day(21))
	if w.exists(path(barracuda)) {
		t.Error("the track only the removed user's playlist had is still there")
	}
	if !w.exists(path(uprising)) || !w.exists(path(jolene)) {
		t.Error("a track bob's playlist has was removed")
	}

	// with the last user gone, nothing is ever removed
	if code, _ := w.call("DELETE", "/api/recs/users/2", ""); code != http.StatusNoContent {
		t.Fatal("deleting bob")
	}
	w.mustExpire(day(30))
	w.mustExpire(day(400))
	if !w.exists(path(uprising)) || !w.exists(path(jolene)) {
		t.Error("files were removed with no users left")
	}
	if st := w.status(); st.On {
		t.Error("status says on with no users")
	}
}
