package navidrome

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"sync"
	"testing"
)

const (
	barracuda = "7INMXX7rLkeAyOytCLR3FM"
	uprising  = "7nOkdSBP2myaLjTSqy55LC"
	listID    = "5xLVtoHR71oSCifAcO3Y9W"
)

type fake struct {
	t     *testing.T
	mu    sync.Mutex
	forms map[string][]map[string][]string
	songs []string
	reply map[string]string
}

func (f *fake) file(w http.ResponseWriter, status int, name string) {
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		f.t.Error(err)
	}
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.URL.Path == "/auth/login":
		var in struct{ Username, Password string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		if in.Username != "alice" || in.Password != "right" {
			f.file(w, http.StatusUnauthorized, "login_bad.json")
			return
		}
		f.file(w, http.StatusOK, "login.json")
	case r.URL.Path == "/api/song":
		if r.Header.Get("x-nd-authorization") != "Bearer TOKEN" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		f.songs = append(f.songs, r.URL.RawQuery)
		if r.URL.Query().Get("starred") == "true" {
			f.file(w, http.StatusOK, "starred.json")
			return
		}
		f.file(w, http.StatusOK, "songs.json")
	case len(r.URL.Path) > 6 && r.URL.Path[:6] == "/rest/":
		ep := r.URL.Path[6:]
		if err := r.ParseForm(); err != nil || r.Method != http.MethodPost {
			f.t.Errorf("%s: want a POST form, got %s %v", ep, r.Method, err)
		}
		if r.PostForm.Get("u") != "alice" || r.PostForm.Get("t") != "SUBTOKEN" || r.PostForm.Get("s") != "SALT" || r.PostForm.Get("f") != "json" {
			f.file(w, http.StatusOK, "ping_bad.json")
			return
		}
		f.forms[ep] = append(f.forms[ep], r.PostForm)
		name := map[string]string{
			"ping": "ping.json", "createPlaylist": "create.json", "updatePlaylist": "ping.json",
			"getPlaylist": "playlist.json", "startScan": "startscan_nonadmin.json", "deletePlaylist": "ping.json",
		}[ep]
		if n, ok := f.reply[ep]; ok {
			name = n
		}
		f.file(w, http.StatusOK, name)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func login(t *testing.T) (*Session, *fake) {
	t.Helper()
	f := &fake{t: t, forms: map[string][]map[string][]string{}, reply: map[string]string{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	s, err := New(srv.URL+"/", srv.Client()).Login(context.Background(), "alice", "right")
	if err != nil {
		t.Fatal(err)
	}
	return s, f
}

func TestLoginRefusesAWrongPassword(t *testing.T) {
	f := &fake{t: t}
	srv := httptest.NewServer(f)
	defer srv.Close()
	if _, err := New(srv.URL, srv.Client()).Login(context.Background(), "alice", "wrong"); !errors.Is(err, ErrLogin) {
		t.Errorf("err = %v, want ErrLogin", err)
	}
}

func TestSongByPathFindsTheFileByItsRealPath(t *testing.T) {
	s, f := login(t)
	got, ok, err := s.SongByPath(context.Background(), "Singles/Muse/Uprising.flac")
	if err != nil || !ok || got.ID != uprising || got.Title != "Uprising" {
		t.Errorf("song = %+v ok=%v err=%v", got, ok, err)
	}
	if len(f.songs) != 1 || f.songs[0] != "_end=200&_order=ASC&_sort=id&_start=0&path=Singles%2FMuse%2FUprising.flac" {
		t.Errorf("queries = %v", f.songs)
	}
	if _, ok, err := s.SongByPath(context.Background(), "Singles/Muse/Other.flac"); ok || err != nil {
		t.Errorf("a file Navidrome has not indexed: ok=%v err=%v", ok, err)
	}
}

func TestStarredListsWhatTheUserStarred(t *testing.T) {
	s, _ := login(t)
	got, err := s.Starred(context.Background())
	if err != nil || len(got) != 1 || got[0].Path != "Singles/Muse/Uprising.flac" || !got[0].Starred {
		t.Errorf("starred = %+v, %v", got, err)
	}
}

func TestPlaylistReadsItsSongs(t *testing.T) {
	s, f := login(t)
	got, err := s.Playlist(context.Background(), listID)
	want := Playlist{ID: listID, Name: "Weekly Exploration (alice)", Owner: "alice", Public: true, SongIDs: []string{uprising, barracuda}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("playlist = %+v, %v; want %+v", got, err, want)
	}
	f.mu.Lock()
	f.reply["getPlaylist"] = "playlist_missing.json"
	f.mu.Unlock()
	if _, err := s.Playlist(context.Background(), "gone"); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestCreatePlaylistReturnsItsID(t *testing.T) {
	s, f := login(t)
	id, err := s.CreatePlaylist(context.Background(), "Weekly Exploration (alice)", []string{barracuda})
	if err != nil || id != listID {
		t.Fatalf("id = %q, %v", id, err)
	}
	form := f.forms["createPlaylist"][0]
	if form["name"][0] != "Weekly Exploration (alice)" || !reflect.DeepEqual(form["songId"], []string{barracuda}) || form["playlistId"] != nil {
		t.Errorf("form = %v", form)
	}
}

func TestSetPlaylistSongsReplacesThemInOrder(t *testing.T) {
	s, f := login(t)
	if err := s.SetPlaylistSongs(context.Background(), listID, []string{uprising, barracuda}); err != nil {
		t.Fatal(err)
	}
	form := f.forms["createPlaylist"][0]
	if form["playlistId"][0] != listID || !reflect.DeepEqual(form["songId"], []string{uprising, barracuda}) {
		t.Errorf("form = %v", form)
	}
	if err := s.SetPlaylistSongs(context.Background(), listID, nil); err == nil {
		t.Error("want an error for an empty list")
	}
}

func TestUpdatePlaylistSetsNameAndVisibility(t *testing.T) {
	s, f := login(t)
	if err := s.UpdatePlaylist(context.Background(), listID, "Weekly Jams (alice)", true); err != nil {
		t.Fatal(err)
	}
	form := f.forms["updatePlaylist"][0]
	if form["playlistId"][0] != listID || form["name"][0] != "Weekly Jams (alice)" || form["public"][0] != "true" {
		t.Errorf("form = %v", form)
	}
}

func TestDeletePlaylistNamesThePlaylist(t *testing.T) {
	s, f := login(t)
	if err := s.DeletePlaylist(context.Background(), listID); err != nil {
		t.Fatal(err)
	}
	if form := f.forms["deletePlaylist"][0]; form["id"][0] != listID {
		t.Errorf("form = %v", form)
	}
}

func TestASubsonicFailureIsAnError(t *testing.T) {
	s, f := login(t)
	f.mu.Lock()
	f.reply["updatePlaylist"] = "startscan_nonadmin.json"
	f.mu.Unlock()
	err := s.UpdatePlaylist(context.Background(), listID, "x", true)
	if err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want Navidrome's message", err)
	}
}
