package musicbrainz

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
)

const air = "cb67438a-7f50-4f2b-a6f1-2bb2729fd538"

func fake(t *testing.T, busy int32) (*Client, *[]time.Duration) {
	t.Helper()
	body, err := os.ReadFile("testdata/artist.json")
	if err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ws/2/artist/"+air, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("inc") != "url-rels" || r.URL.Query().Get("fmt") != "json" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
		if !strings.HasPrefix(r.UserAgent(), "dredge/") {
			t.Errorf("user agent = %q; MusicBrainz asks every client to name itself", r.UserAgent())
		}
		if hits.Add(1) <= busy {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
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
	var slept []time.Duration
	c.sleep = func(_ context.Context, d time.Duration) error {
		slept = append(slept, d)
		return nil
	}
	return c, &slept
}

func TestDeezerArtistsSkipsEndedLinksAndOtherSites(t *testing.T) {
	c, _ := fake(t, 0)
	got, err := c.DeezerArtists(context.Background(), air)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"369", "5102926"}; !reflect.DeepEqual(got, want) {
		t.Errorf("deezer artists = %q, want %q", got, want)
	}
}

func TestDeezerArtistsOfAnUnknownArtist(t *testing.T) {
	c, _ := fake(t, 0)
	got, err := c.DeezerArtists(context.Background(), "00000000-0000-0000-0000-000000000000")
	if err != nil || len(got) != 0 {
		t.Errorf("got %q, %v; want nothing and no error", got, err)
	}
}

func TestRetriesWhenMusicBrainzIsBusy(t *testing.T) {
	c, _ := fake(t, 2)
	got, err := c.DeezerArtists(context.Background(), air)
	if err != nil || len(got) != 2 {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestKeepsToOneRequestASecond(t *testing.T) {
	c, slept := fake(t, 0)
	start := time.Unix(1000, 0)
	now := start
	c.now = func() time.Time { return now }
	for range 2 {
		if _, err := c.DeezerArtists(context.Background(), air); err != nil {
			t.Fatal(err)
		}
		now = now.Add(300 * time.Millisecond)
	}
	if !reflect.DeepEqual(*slept, []time.Duration{700 * time.Millisecond}) {
		t.Errorf("slept %v, want the rest of the second before the second request", *slept)
	}
}
