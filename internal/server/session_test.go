package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestThePlaybackSessionCanBeSavedReadAndCleared(t *testing.T) {
	h := newServer(t, "")
	session := fmt.Sprintf("%d.8Xoz-sj21K9B.hbQj", time.Now().Add(time.Hour).Unix())

	if code, m, _ := call(t, h, "GET", "/api/monochrome/session", ""); code != http.StatusOK || m["state"] != "none" {
		t.Errorf("before = %d %v, want none", code, m)
	}
	for _, body := range []string{`nope`, `{"session":"not a session"}`} {
		if code, m, _ := call(t, h, "PUT", "/api/monochrome/session", body); code != http.StatusBadRequest || m["error"] == nil {
			t.Errorf("save %s = %d %v, want 400", body, code, m)
		}
	}
	code, m, raw := call(t, h, "PUT", "/api/monochrome/session", `{"session":"`+session+`"}`)
	if code != http.StatusOK || m["state"] != "valid" || m["expires"] == nil {
		t.Errorf("save = %d %s, want valid with an expiry", code, raw)
	}
	code, m, raw = call(t, h, "GET", "/api/monochrome/session", "")
	if code != http.StatusOK || m["state"] != "valid" {
		t.Errorf("after = %d %s, want valid", code, raw)
	}
	if strings.Contains(raw, "8Xoz") {
		t.Errorf("the session itself was sent back: %s", raw)
	}
	if code, _, _ := call(t, h, "DELETE", "/api/monochrome/session", ""); code != http.StatusNoContent {
		t.Errorf("clear = %d, want 204", code)
	}
	if _, m, _ := call(t, h, "GET", "/api/monochrome/session", ""); m["state"] != "none" {
		t.Errorf("after clearing = %v, want none", m)
	}
}

func TestThePlaybackSessionNeedsTheAPIKey(t *testing.T) {
	h := newServer(t, "k")
	for _, method := range []string{"GET", "PUT", "DELETE"} {
		if code, _, _ := call(t, h, method, "/api/monochrome/session", `{}`); code != http.StatusUnauthorized {
			t.Errorf("%s without a key = %d, want 401", method, code)
		}
	}
}
