package listenbrainz

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"
)

func TestFreshReleases(t *testing.T) {
	body, err := os.ReadFile("testdata/fresh_releases.json")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /1/explore/fresh-releases/", func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.Query(); q.Get("days") != "30" || q.Get("past") != "true" || q.Get("future") != "false" {
			t.Errorf("query = %s; want the last 30 days and nothing that is not out yet", r.URL.RawQuery)
		}
		_, _ = w.Write(body)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	got, err := New(srv.URL, srv.Client()).FreshReleases(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d releases", len(got))
	}
	want := Release{
		MBID: "c7e246d1-1dd2-4113-a8f7-05608d32d873", Name: "Before We Drown (Chris Avantgarde extended remix)",
		ArtistMBIDs: []string{"8538e728-ca0b-4321-b7e5-cff6565dd4c0"}, PrimaryType: "Single", SecondaryType: "Remix",
	}
	if !reflect.DeepEqual(got[1], want) {
		t.Errorf("second = %+v\nwant %+v", got[1], want)
	}
	if got[0].SecondaryType != "" {
		t.Errorf("a release with no secondary type has %q", got[0].SecondaryType)
	}
}
