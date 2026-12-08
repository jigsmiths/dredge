package listenbrainz

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jigsmiths/dredge/internal/track"
)

const playlistID = "8c0f982c-099b-449f-8f50-bee0291b1041"

func TestParseURL(t *testing.T) {
	for _, c := range []struct {
		in, want string
		bad      bool
	}{
		{"https://listenbrainz.org/playlist/" + playlistID, playlistID, false},
		{"https://listenbrainz.org/playlist/" + playlistID + "/", playlistID, false},
		{"  https://listenbrainz.org/playlist/" + strings.ToUpper(playlistID) + "?x=1  ", playlistID, false},
		{"http://listenbrainz.org/playlist/" + playlistID, playlistID, false},
		{"https://listenbrainz.org/playlist/not-an-mbid", "", true},
		{"https://listenbrainz.org/playlist/", "", true},
		{"https://listenbrainz.org/user/listener/", "", true},
		{"https://listenbrainz.org/playlist/" + playlistID + "/export", "", true},
		{"https://example.com/playlist/" + playlistID, "", true},
	} {
		got, err := ParseURL(c.in)
		if (err != nil) != c.bad || got != c.want {
			t.Errorf("ParseURL(%q) = %q, %v; want %q, bad=%v", c.in, got, err, c.want, c.bad)
		}
	}
}

func fake(t *testing.T, fail int32, failWith int) (*Client, *atomic.Int32) {
	t.Helper()
	body, err := os.ReadFile("testdata/playlist.json")
	if err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("GET /1/playlist/"+playlistID, func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) <= fail {
			w.WriteHeader(failWith)
			return
		}
		_, _ = w.Write(body)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"code":404,"error":"Cannot find playlist: x"}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c := New(srv.URL, srv.Client())
	c.sleep = func(context.Context, time.Duration) error { return nil }
	return c, &hits
}

func TestRequestsNameTheClientAndWhereToFindIt(t *testing.T) {
	var agent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		agent = r.Header.Get("User-Agent")
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	if _, err := New(srv.URL, srv.Client()).Playlist(context.Background(), playlistID); err != nil {
		t.Fatal(err)
	}
	if want := "dredge/1 ( https://github.com/jigsmiths/dredge )"; agent != want {
		t.Errorf("User-Agent = %q, want %q", agent, want)
	}
}

func TestPlaylist(t *testing.T) {
	c, _ := fake(t, 0, 0)
	got, err := c.Playlist(context.Background(), playlistID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Weekly Exploration for listener, week of 2026-11-02 Mon" || got.Patch != "weekly-exploration" || got.Skipped != 0 {
		t.Errorf("playlist = %q, patch %q, %d skipped", got.Name, got.Patch, got.Skipped)
	}
	want := []track.Track{
		{Title: "Found God in a Tomato", Artists: []string{"Psychedelic Porn Crumpets"}, Album: "High Visceral {Part One}", DurationMS: 534213, SourceID: "72ddb823-c216-4433-9f9f-0a1de91fa4b0"},
		{Title: "Where the Goth Girls At?", Artists: []string{"Queens of the Stone Age"}, Album: "Perfecth", DurationMS: 208000, SourceID: "79c95a9d-a835-4c0f-bc44-5537706b70a8"},
		{Title: "Texas Sun", Artists: []string{"Khruangbin", "Leon Bridges", "Austin Jenkins"}, Album: "Texas Sun", DurationMS: 252812, SourceID: "07dfe5d3-0b50-4a60-b4ec-5e648eecdf5c"},
		{Title: "Outside Voice", Artists: []string{"Surprise Chef"}, Album: "Frogs in a Pond", SourceID: "54b667a5-2141-4a03-8480-1fc47c08a5c7"},
	}
	if !reflect.DeepEqual(got.Tracks, want) {
		t.Errorf("tracks =\n%+v\nwant\n%+v", got.Tracks, want)
	}
}

func TestPlaylistRetriesWhenRateLimited(t *testing.T) {
	c, hits := fake(t, 2, http.StatusTooManyRequests)
	got, err := c.Playlist(context.Background(), playlistID)
	if err != nil || len(got.Tracks) != 4 || hits.Load() != 3 {
		t.Errorf("got %v, %v after %d requests; want the playlist on the third", got, err, hits.Load())
	}
}

func TestPlaylistGivesUp(t *testing.T) {
	c, hits := fake(t, 99, http.StatusServiceUnavailable)
	if _, err := c.Playlist(context.Background(), playlistID); err == nil || hits.Load() != maxAttempts {
		t.Errorf("err = %v after %d requests, want an error after %d", err, hits.Load(), maxAttempts)
	}
}

func TestUnknownPlaylist(t *testing.T) {
	c, _ := fake(t, 0, 0)
	_, err := c.Playlist(context.Background(), "00000000-0000-0000-0000-000000000000")
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("err = %v, want not found", err)
	}
}

func playlistOf(t *testing.T, tracks string) *Playlist {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"playlist":{"title":"Mine","track":[` + tracks + `]}}`))
	}))
	t.Cleanup(srv.Close)
	got, err := New(srv.URL, srv.Client()).Playlist(context.Background(), playlistID)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestTracksWithoutTitleOrArtistAreSkipped(t *testing.T) {
	got := playlistOf(t, `{"title":"","creator":"Someone"}, {"title":"No Artist"}`)
	if got.Skipped != 2 || len(got.Tracks) != 0 {
		t.Errorf("got %+v", got)
	}
}

func TestJoinedCreditAndBareIdentifierAreAccepted(t *testing.T) {
	got := playlistOf(t, `{"title":"Joined","creator":"A & B","identifier":"https://musicbrainz.org/recording/54b667a5-2141-4a03-8480-1fc47c08a5c7"}`)
	want := []track.Track{{Title: "Joined", Artists: []string{"A & B"}, SourceID: "54b667a5-2141-4a03-8480-1fc47c08a5c7"}}
	if got.Skipped != 0 || got.Patch != "" || !reflect.DeepEqual(got.Tracks, want) {
		t.Errorf("got %+v", got)
	}
}
