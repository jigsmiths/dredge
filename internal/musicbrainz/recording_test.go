package musicbrainz

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestRecording(t *testing.T) {
	const karmaPolice = "9e2ad5bc-c6f9-40d2-a36f-3122ee2072a3"
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ws/2/recording/"+karmaPolice, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("inc") != "isrcs artist-credits" || r.URL.Query().Get("fmt") != "json" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"id":"` + karmaPolice + `","title":"Karma Police","length":262133,"disambiguation":"a note",
			"isrcs":["GBAYE9701368","GBAYE9701424"],"artist-credit":[{"name":"Radiohead","joinphrase":""}]}`))
	})
	mux.HandleFunc("GET /ws/2/recording/bare", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"title":"Demo","length":null,"disambiguation":"","isrcs":[],"artist-credit":[{"name":"Air"}]}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	for id, want := range map[string]Recording{
		karmaPolice: {Title: "Karma Police", Artists: []string{"Radiohead"}, DurationMS: 262133, ISRC: "GBAYE9701368", Note: "a note"},
		"bare":      {Title: "Demo", Artists: []string{"Air"}},
		"unknown":   {},
	} {
		got, err := New(srv.URL, srv.Client()).Recording(context.Background(), id)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v, %v; want %+v", id, got, err, want)
		}
	}
}
