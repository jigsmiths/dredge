package server

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jigsmiths/dredge/internal/db"
	"github.com/jigsmiths/dredge/internal/jobs"
	"github.com/jigsmiths/dredge/internal/track"
)

func TestListCheckAndRemoveWantedTracks(t *testing.T) {
	conn, err := db.Connect(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	m := jobs.NewManager(jobs.NewStore(conn), jobs.Deps{})
	h := New(Options{Jobs: m, Search: fakeSearch{}})

	if _, _, raw := call(t, h, "GET", "/api/wanted", ""); strings.TrimSpace(raw) != "[]" {
		t.Errorf("empty list = %s, want []", raw)
	}
	if err := m.AddWanted(context.Background(), track.Track{Title: "Stop the Wedding", Artists: []string{"Ashe"}, SourceID: "abc"}, "no match"); err != nil {
		t.Fatal(err)
	}
	code, _, raw := call(t, h, "GET", "/api/wanted", "")
	if code != http.StatusOK || !strings.Contains(raw, `"title":"Stop the Wedding"`) || !strings.Contains(raw, `"artists":["Ashe"]`) {
		t.Errorf("list: %d %s", code, raw)
	}
	if code, _, _ := call(t, h, "POST", "/api/wanted", `{"title":"Pushing Daisies","artists":["Ashe"]}`); code != http.StatusCreated {
		t.Errorf("want by name = %d, want 201", code)
	}
	for _, body := range []string{`nope`, `{"title":"x"}`, `{"artists":["Ashe"]}`} {
		if code, m, _ := call(t, h, "POST", "/api/wanted", body); code != http.StatusBadRequest || m["error"] == nil {
			t.Errorf("want %s = %d %v, want 400", body, code, m)
		}
	}
	if _, _, raw := call(t, h, "GET", "/api/wanted", ""); !strings.Contains(raw, `"title":"Pushing Daisies"`) {
		t.Errorf("list after want = %s", raw)
	}
	if code, _, _ := call(t, h, "POST", "/api/wanted/check", ""); code != http.StatusAccepted {
		t.Errorf("check = %d, want 202", code)
	}
	if code, _, _ := call(t, h, "POST", "/api/wanted/1/check", ""); code != http.StatusAccepted {
		t.Errorf("check one = %d, want 202", code)
	}
	for _, p := range []string{"/api/wanted/99/check", "/api/wanted/abc/check"} {
		if code, _, _ := call(t, h, "POST", p, ""); code != http.StatusNotFound {
			t.Errorf("POST %s = %d, want 404", p, code)
		}
	}
	if code, _, _ := call(t, h, "DELETE", "/api/wanted/1", ""); code != http.StatusNoContent {
		t.Errorf("delete = %d, want 204", code)
	}
	for _, p := range []string{"/api/wanted/1", "/api/wanted/abc"} {
		if code, _, _ := call(t, h, "DELETE", p, ""); code != http.StatusNotFound {
			t.Errorf("DELETE %s = %d, want 404", p, code)
		}
	}
}

func TestWantSettingsCanBeChanged(t *testing.T) {
	conn, err := db.Connect(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	h := New(Options{Jobs: jobs.NewManager(jobs.NewStore(conn), jobs.Deps{WantEvery: 24 * time.Hour}), Search: fakeSearch{}})

	if code, m, _ := call(t, h, "GET", "/api/wanted/settings", ""); code != http.StatusOK || m["scheduled"] != true || m["check_interval"] != "24h0m0s" {
		t.Errorf("get = %d %v, want scheduled every 24h0m0s", code, m)
	}
	code, m, _ := call(t, h, "PUT", "/api/wanted/settings", `{"scheduled":false,"check_interval":"6h"}`)
	if code != http.StatusOK || m["scheduled"] != false || m["check_interval"] != "6h0m0s" {
		t.Errorf("put = %d %v, want off and 6h0m0s", code, m)
	}
	for _, body := range []string{`nope`, `{"scheduled":true,"check_interval":"1m"}`} {
		if code, m, _ := call(t, h, "PUT", "/api/wanted/settings", body); code != http.StatusBadRequest || m["error"] == nil {
			t.Errorf("put %s = %d %v, want 400", body, code, m)
		}
	}
}
