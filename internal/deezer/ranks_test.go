package deezer

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"
	"time"
)

func ranksServer(t *testing.T) *Client {
	t.Helper()
	mux := http.NewServeMux()
	serve := func(pattern, file string) {
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(body) })
	}
	serve("GET /track/isrc:GBCPB2602217", "testdata/track_isrc.json")
	serve("GET /album/1148664031/tracks", "testdata/album_tracks.json")
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"error":{"type":"DataException","message":"no data","code":800}}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c := New(srv.URL, srv.Client())
	c.sleep = func(context.Context, time.Duration) error { return nil }
	return c
}

func TestAlbumRanksOfTheAlbumHoldingAnISRC(t *testing.T) {
	got, err := ranksServer(t).AlbumRanks(context.Background(), "GBCPB2602217")
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]int{"GBCPB2602217": 321702, "GBCPB2602218": 402118}; !reflect.DeepEqual(got, want) {
		t.Errorf("ranks = %v, want %v", got, want)
	}
}

func TestAlbumRanksReportsATimeout(t *testing.T) {
	c := ranksServer(t)
	c.timeout = time.Nanosecond
	if _, err := c.AlbumRanks(context.Background(), "GBCPB2602217"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want context.DeadlineExceeded", err)
	}
}

func TestAlbumRanksOfAnISRCDeezerDoesNotHave(t *testing.T) {
	got, err := ranksServer(t).AlbumRanks(context.Background(), "ZZZZZ0000000")
	if err != nil || len(got) != 0 {
		t.Errorf("got %v, %v; want nothing and no error", got, err)
	}
}
