package listenbrainz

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
	"time"
)

const (
	royksopp = "1c70a3fc-fa3c-4be1-8b55-c3192db8a884"
	sundfor  = "f3f9e76a-0685-4a9a-97d1-6fa2b50f9fba"
)

type discoverServer struct {
	mu        sync.Mutex
	maxTS     []string
	remaining string
	slept     []time.Duration
	asked     []similarAsk
}

func newDiscoverServer(t *testing.T) (*Client, *discoverServer) {
	t.Helper()
	listens, err := os.ReadFile("testdata/listens.json")
	if err != nil {
		t.Fatal(err)
	}
	similar, err := os.ReadFile("testdata/similar.json")
	if err != nil {
		t.Fatal(err)
	}
	d := &discoverServer{remaining: "29"}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /1/user/listener/listens", func(w http.ResponseWriter, r *http.Request) {
		d.mu.Lock()
		d.maxTS = append(d.maxTS, r.URL.Query().Get("max_ts"))
		w.Header().Set("X-RateLimit-Remaining", d.remaining)
		w.Header().Set("X-RateLimit-Reset-In", "3")
		d.mu.Unlock()
		if r.URL.Query().Get("count") != "1000" {
			t.Errorf("count = %q", r.URL.Query().Get("count"))
		}
		if r.URL.Query().Get("max_ts") != "" {
			_, _ = w.Write([]byte(`{"payload":{"count":0,"listens":[]}}`))
			return
		}
		_, _ = w.Write(listens)
	})
	mux.HandleFunc("POST /similar-artists/json", func(w http.ResponseWriter, r *http.Request) {
		var ask []similarAsk
		if err := json.NewDecoder(r.Body).Decode(&ask); err != nil {
			t.Error(err)
		}
		d.mu.Lock()
		d.asked = append(d.asked, ask...)
		d.mu.Unlock()
		_, _ = w.Write(similar)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"code":404,"error":"Cannot find user: nobody"}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c := New(srv.URL, srv.Client())
	c.labs = srv.URL
	c.sleep = func(_ context.Context, d2 time.Duration) error {
		d.mu.Lock()
		d.slept = append(d.slept, d2)
		d.mu.Unlock()
		return nil
	}
	return c, d
}

func TestListensPagesBackUntilSince(t *testing.T) {
	c, d := newDiscoverServer(t)
	got, err := c.Listens(context.Background(), "listener", time.Unix(1770000000, 0))
	if err != nil {
		t.Fatal(err)
	}
	want := []Listen{
		{At: time.Unix(1771413706, 0), Title: "Tell Him", ArtistMBIDs: []string{royksopp, sundfor}, Artists: []string{"Röyksopp", "Susanne Sundfør"}},
		{At: time.Unix(1771413380, 0), Title: "Remembering the Departed", ArtistMBIDs: []string{royksopp}, Artists: []string{"Röyksopp"}},
		{At: time.Unix(1770131423, 0), Title: "Ready to Go (US mix)", Artists: []string{"Republica"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("listens =\n%+v\nwant\n%+v", got, want)
	}
	if !reflect.DeepEqual(d.maxTS, []string{"", "1770131423"}) {
		t.Errorf("pages asked with max_ts %q", d.maxTS)
	}
}

func TestListensStopsAtSince(t *testing.T) {
	c, d := newDiscoverServer(t)
	got, err := c.Listens(context.Background(), "listener", time.Unix(1771000000, 0))
	if err != nil || len(got) != 2 {
		t.Fatalf("got %d listens, %v; want the two after since", len(got), err)
	}
	if len(d.maxTS) != 1 {
		t.Errorf("asked %d pages, want one: the first already reached since", len(d.maxTS))
	}
}

func TestListensOfAnUnknownUser(t *testing.T) {
	c, _ := newDiscoverServer(t)
	if _, err := c.Listens(context.Background(), "nobody", time.Unix(0, 0)); !errors.Is(err, ErrNoUser) {
		t.Errorf("err = %v, want ErrNoUser", err)
	}
}

func TestWaitsOutTheRateLimitWhenNoRequestsRemain(t *testing.T) {
	c, d := newDiscoverServer(t)
	d.remaining = "0"
	if _, err := c.Listens(context.Background(), "listener", time.Unix(1771000000, 0)); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(d.slept, []time.Duration{3 * time.Second}) {
		t.Errorf("slept %v, want the 3s ListenBrainz said the window resets in", d.slept)
	}
}

func TestSimilarArtists(t *testing.T) {
	c, d := newDiscoverServer(t)
	got, err := c.SimilarArtists(context.Background(), royksopp)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 || got[0] != (SimilarArtist{MBID: "cb67438a-7f50-4f2b-a6f1-2bb2729fd538", Name: "Air", Score: 4772}) {
		t.Errorf("similar = %+v", got)
	}
	if len(d.asked) != 1 || !reflect.DeepEqual(d.asked[0].ArtistMBIDs, []string{royksopp}) || d.asked[0].Algorithm != similarAlgorithm {
		t.Errorf("asked %+v", d.asked)
	}
}
