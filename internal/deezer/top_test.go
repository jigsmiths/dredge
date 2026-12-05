package deezer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/jigsmiths/dredge/internal/track"
)

func topServer(t *testing.T) *Client {
	t.Helper()
	body, err := os.ReadFile("testdata/artist_369_top.json")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /artist/369/top", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("limit") != "10" {
			t.Errorf("limit = %q", r.URL.Query().Get("limit"))
		}
		_, _ = w.Write(body)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"error":{"type":"DataException","message":"no data","code":800}}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c := New(srv.URL, srv.Client())
	c.sleep = func(context.Context, time.Duration) error { return nil }
	return c
}

func TestTopTracks(t *testing.T) {
	got, err := topServer(t).TopTracks(context.Background(), "369")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("got %d tracks", len(got))
	}
	want := track.Track{Title: "Sexy Boy", Artists: []string{"Air"}, Album: "Moon Safari", DurationMS: 298000, SourceID: "deezer:3148104"}
	if !reflect.DeepEqual(got[0], want) {
		t.Errorf("first = %+v, want %+v", got[0], want)
	}
}

func TestTopTracksOfAnArtistDeezerDoesNotHave(t *testing.T) {
	got, err := topServer(t).TopTracks(context.Background(), "1")
	if err != nil || len(got) != 0 {
		t.Errorf("got %+v, %v; want nothing and no error", got, err)
	}
}
