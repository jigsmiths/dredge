package musicbrainz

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

const closeToTheGiants = "1ba9bbdd-392b-491e-86fe-53e897329746"

func releaseServer(t *testing.T) *Client {
	t.Helper()
	body, err := os.ReadFile("testdata/release.json")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ws/2/release/"+closeToTheGiants, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("inc") != "recordings isrcs artist-credits" || r.URL.Query().Get("fmt") != "json" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
		_, _ = w.Write(body)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"Not Found"}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c := New(srv.URL, srv.Client())
	c.sleep = func(context.Context, time.Duration) error { return nil }
	return c
}

func TestReleaseTracks(t *testing.T) {
	got, err := releaseServer(t).ReleaseTracks(context.Background(), closeToTheGiants)
	if err != nil {
		t.Fatal(err)
	}
	want := []track.Track{
		{Title: "Love Among the Sailors", Artists: []string{"French 79", "Laurie Anderson"}, Album: "Close to the Giants", DurationMS: 282504, ISRC: "FRR642601389"},
		{Title: "Waypoints", Artists: []string{"French 79"}, Album: "Close to the Giants", DurationMS: 253347, ISRC: "FRR642601390"},
		{Title: "Atlas", Artists: []string{"French 79"}, Album: "Close to the Giants"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tracks = %+v\nwant %+v", got, want)
	}
}

func TestReleaseTracksOfAnUnknownRelease(t *testing.T) {
	got, err := releaseServer(t).ReleaseTracks(context.Background(), "00000000-0000-0000-0000-000000000000")
	if err != nil || len(got) != 0 {
		t.Errorf("got %+v, %v; want nothing and no error", got, err)
	}
}
