package listenbrainz

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"
)

func freshServer(t *testing.T) *Client {
	t.Helper()
	body, err := os.ReadFile("testdata/fresh_releases.json")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /1/user/listener/fresh_releases", func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.Query(); q.Get("past") != "true" || q.Get("future") != "false" {
			t.Errorf("query = %s; want only releases that are already out", r.URL.RawQuery)
		}
		_, _ = w.Write(body)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"code":404,"error":"User nobody not found"}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return New(srv.URL, srv.Client())
}

func TestFreshReleases(t *testing.T) {
	got, err := freshServer(t).FreshReleases(context.Background(), "listener")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d releases", len(got))
	}
	want := Release{
		MBID: "c7e246d1-1dd2-4113-a8f7-05608d32d873", Name: "Before We Drown (Chris Avantgarde extended remix)",
		ArtistMBIDs: []string{"8538e728-ca0b-4321-b7e5-cff6565dd4c0"}, PrimaryType: "Single", SecondaryType: "Remix", Confidence: 2165,
	}
	if !reflect.DeepEqual(got[1], want) {
		t.Errorf("second = %+v\nwant %+v", got[1], want)
	}
	if got[0].SecondaryType != "" {
		t.Errorf("a release with no secondary type has %q", got[0].SecondaryType)
	}
}

func TestFreshReleasesOfAnUnknownUser(t *testing.T) {
	if _, err := freshServer(t).FreshReleases(context.Background(), "nobody"); !errors.Is(err, ErrNoUser) {
		t.Errorf("err = %v, want ErrNoUser", err)
	}
}
