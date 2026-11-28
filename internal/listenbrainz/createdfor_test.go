package listenbrainz

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func createdForServer(t *testing.T) *Client {
	t.Helper()
	body, err := os.ReadFile("testdata/createdfor.json")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /1/user/listener/playlists/createdfor", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"code":404,"error":"Cannot find user: nobody"}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return New(srv.URL, srv.Client())
}

func TestCreatedForListsPlaylistsNewestFirst(t *testing.T) {
	got, err := createdForServer(t).CreatedFor(context.Background(), "listener")
	if err != nil || len(got) != 6 {
		t.Fatalf("got %d, %v", len(got), err)
	}
	if g := got[0]; g.ID != "4ff4424b-557f-4cfc-be9e-9d5ecac87cf6" || g.Patch != "daily-jams" || g.Name != "Daily Jams for listener, 2026-11-28 Sat" || g.Date.IsZero() {
		t.Errorf("first = %+v", g)
	}
	if g := got[1]; g.ID != playlistID || g.Patch != "weekly-exploration" || !g.Date.Before(got[0].Date) {
		t.Errorf("second = %+v", g)
	}
}

func TestCreatedForAnUnknownUser(t *testing.T) {
	if _, err := createdForServer(t).CreatedFor(context.Background(), "nobody"); !errors.Is(err, ErrNoUser) {
		t.Errorf("err = %v, want ErrNoUser", err)
	}
}
