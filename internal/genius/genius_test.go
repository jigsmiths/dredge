package genius

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"
	"time"
)

func TestFindReturnsSongsInOrder(t *testing.T) {
	body, err := os.ReadFile("testdata/search.json")
	if err != nil {
		t.Fatal(err)
	}
	var gotQuery, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery, gotAuth = r.URL.Query().Get("q"), r.Header.Get("Authorization")
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	songs, err := New(srv.URL, "tok", srv.Client()).Find(context.Background(), "is this the real life", 2)
	if err != nil {
		t.Fatal(err)
	}
	want := []Song{{Title: "Bohemian Rhapsody", Artist: "Queen"}, {Title: "Bohemian Rhapsody (Live)", Artist: "Queen"}}
	if !reflect.DeepEqual(songs, want) {
		t.Errorf("songs = %+v, want %+v", songs, want)
	}
	if gotQuery != "is this the real life" || gotAuth != "Bearer tok" {
		t.Errorf("q = %q, auth = %q", gotQuery, gotAuth)
	}
}

func TestFindReportsBadStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	if _, err := New(srv.URL, "bad", srv.Client()).Find(context.Background(), "x", 3); err == nil {
		t.Fatal("want an error for HTTP 401")
	}
}

func TestFindRetriesTransientStatus(t *testing.T) {
	body, _ := os.ReadFile("testdata/search.json")
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	c := New(srv.URL, "tok", srv.Client())
	c.sleep = func(context.Context, time.Duration) error { return nil }
	songs, err := c.Find(context.Background(), "x", 1)
	if err != nil || len(songs) != 1 {
		t.Fatalf("songs = %+v, err = %v", songs, err)
	}
}
