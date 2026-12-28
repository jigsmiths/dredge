package listenbrainz

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFindRecording(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/1/metadata/lookup/" || r.Header.Get("Authorization") != "Token secret" {
			t.Errorf("asked %s with Authorization %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		if q := r.URL.Query(); q.Get("artist_name") != "Rick Astley" || q.Get("recording_name") != "Never Gonna Give You Up" {
			_, _ = w.Write([]byte(`{}`))
			return
		}
		_, _ = w.Write([]byte(`{
			"artist_credit_name": "Rick Astley",
			"artist_mbids": ["db92a151-1ac2-438b-bc43-b82e149ddd50"],
			"recording_mbid": "8f3471b5-7e6a-48da-86a9-c1c07a0f47ae",
			"recording_name": "Never Gonna Give You Up",
			"release_mbid": "18550a84-4ede-451c-a91a-dd9b3af9f71d",
			"release_name": "Red Hot"
		}`))
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL, srv.Client())
	c.Token = "secret"

	got, err := c.FindRecording(context.Background(), "Rick Astley", "Never Gonna Give You Up")
	if want := (Recording{MBID: "8f3471b5-7e6a-48da-86a9-c1c07a0f47ae", Release: "Red Hot"}); err != nil || got != want {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}
	if got, err := c.FindRecording(context.Background(), "Nobody", "Nothing & More"); err != nil || got != (Recording{}) {
		t.Errorf("a song ListenBrainz does not know: %+v, %v", got, err)
	}
}
