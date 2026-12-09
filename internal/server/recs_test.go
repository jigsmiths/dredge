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
	"github.com/jigsmiths/dredge/internal/listenbrainz"
	"github.com/jigsmiths/dredge/internal/navidrome"
	"github.com/jigsmiths/dredge/internal/recs"
)

type oneListener struct{}

func (oneListener) Listens(_ context.Context, user string, _ time.Time) ([]listenbrainz.Listen, error) {
	if user != "alice-lb" {
		return nil, listenbrainz.ErrNoUser
	}
	return nil, nil
}

func (oneListener) SimilarArtists(context.Context, string) ([]listenbrainz.SimilarArtist, error) {
	return nil, nil
}

func (oneListener) FreshReleases(context.Context) ([]listenbrainz.Release, error) {
	return nil, nil
}

func recsServer(t *testing.T, key string) http.Handler {
	t.Helper()
	conn, err := db.Connect(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	m := jobs.NewManager(jobs.NewStore(conn), jobs.Deps{})
	r := recs.New(recs.Options{
		DB: conn, Jobs: m, ListenBrainz: oneListener{}, Secret: "s3cret", NoAPIKey: key == "",
		Login: func(_ context.Context, _, password string) (recs.Session, error) {
			if password != "right" {
				return nil, navidrome.ErrLogin
			}
			return nil, nil
		},
	})
	return New(Options{Jobs: m, Recs: r, APIKey: key, Search: fakeSearch{}})
}

const alice = `{"navidrome_user":"alice","navidrome_password":"right","listenbrainz_user":"alice-lb"}`

func TestRecsSettingsStartWithDefaultsAndNoUsers(t *testing.T) {
	h := recsServer(t, "k")
	code, m, raw := call(t, h, "GET", "/api/recs/settings", "", "X-Api-Key", "k")
	if code != http.StatusOK || m["ready"] != "" || !strings.Contains(raw, `"users":[]`) ||
		!strings.Contains(raw, `"grace_days":14`) || !strings.Contains(raw, `"dry_run":true`) || !strings.Contains(raw, `"types":["weekly-discovery","release-radar"]`) {
		t.Errorf("settings: %d %s", code, raw)
	}
}

func TestRecsUsersAreValidatedSavedAndNeverShowAPassword(t *testing.T) {
	h := recsServer(t, "k")
	key := []string{"X-Api-Key", "k"}
	for name, body := range map[string]string{
		"not json":       `nope`,
		"wrong password": `{"navidrome_user":"alice","navidrome_password":"wrong","listenbrainz_user":"alice-lb"}`,
		"no listener":    `{"navidrome_user":"alice","navidrome_password":"right","listenbrainz_user":"ghost"}`,
	} {
		if code, m, _ := call(t, h, "POST", "/api/recs/users", body, key...); code != http.StatusBadRequest || m["error"] == nil {
			t.Errorf("%s: %d %v, want 400", name, code, m)
		}
	}
	code, m, raw := call(t, h, "POST", "/api/recs/users", alice, key...)
	if code != http.StatusCreated || m["navidrome_user"] != "alice" || m["id"] != float64(1) || strings.Contains(raw, "right") || strings.Contains(raw, "password") {
		t.Fatalf("create: %d %s", code, raw)
	}
	if code, _, _ := call(t, h, "POST", "/api/recs/users", alice, key...); code != http.StatusBadRequest {
		t.Errorf("the same user twice = %d, want 400", code)
	}
	code, m, _ = call(t, h, "PUT", "/api/recs/users/1", `{"navidrome_user":"alice","listenbrainz_user":"alice-lb","follow":["weekly-discovery"]}`, key...)
	if code != http.StatusOK || len(m["follow"].([]any)) != 1 {
		t.Errorf("update without a password: %d %v", code, m)
	}
	if _, _, raw := call(t, h, "GET", "/api/recs/settings", "", key...); !strings.Contains(raw, `"navidrome_user":"alice"`) || strings.Contains(raw, "password") {
		t.Errorf("settings = %s", raw)
	}
	if code, _, _ := call(t, h, "PUT", "/api/recs/users/9", alice, key...); code != http.StatusNotFound {
		t.Errorf("update of an unknown user = %d, want 404", code)
	}
	if code, _, _ := call(t, h, "DELETE", "/api/recs/users/1", "", key...); code != http.StatusNoContent {
		t.Errorf("delete = %d", code)
	}
	if code, _, _ := call(t, h, "DELETE", "/api/recs/users/1", "", key...); code != http.StatusNotFound {
		t.Errorf("second delete = %d, want 404", code)
	}
}

func TestRecsUsersAreRefusedWithoutAnAPIKey(t *testing.T) {
	h := recsServer(t, "")
	code, m, _ := call(t, h, "POST", "/api/recs/users", alice)
	if code != http.StatusConflict || !strings.Contains(m["error"].(string), "DREDGE_API_KEY") {
		t.Errorf("create on an open server: %d %v", code, m)
	}
	if _, m, _ := call(t, h, "GET", "/api/recs/settings", ""); !strings.Contains(m["ready"].(string), "DREDGE_API_KEY") {
		t.Errorf("ready = %v", m["ready"])
	}
}

func TestRecsSettingsCanBeChanged(t *testing.T) {
	h := recsServer(t, "k")
	key := []string{"X-Api-Key", "k"}
	code, m, _ := call(t, h, "PUT", "/api/recs/settings", `{"grace_days":21,"dry_run":false,"check_interval":"12h"}`, key...)
	if code != http.StatusOK || m["grace_days"] != float64(21) || m["dry_run"] != false || m["check_interval"] != "12h0m0s" {
		t.Errorf("save: %d %v", code, m)
	}
	if code, _, _ := call(t, h, "PUT", "/api/recs/settings", `{"grace_days":0,"check_interval":"12h"}`, key...); code != http.StatusBadRequest {
		t.Errorf("bad settings = %d, want 400", code)
	}
}

func TestRecsStatusAndCheckNow(t *testing.T) {
	h := recsServer(t, "k")
	key := []string{"X-Api-Key", "k"}
	code, m, raw := call(t, h, "GET", "/api/recs", "", key...)
	if code != http.StatusOK || m["on"] != false || m["dry_run"] != true || !strings.Contains(raw, `"users":[]`) || !strings.Contains(raw, `"due":[]`) {
		t.Errorf("status: %d %s", code, raw)
	}
	call(t, h, "POST", "/api/recs/users", alice, key...)
	if _, m, raw := call(t, h, "GET", "/api/recs", "", key...); m["on"] != true || !strings.Contains(raw, `"playlists":[]`) || strings.Contains(raw, "password") {
		t.Errorf("status with a user: %s", raw)
	}
	if code, _, _ := call(t, h, "POST", "/api/recs/check", "", key...); code != http.StatusAccepted {
		t.Errorf("check = %d, want 202", code)
	}
	if code, _, _ := call(t, h, "GET", "/api/recs", ""); code != http.StatusUnauthorized {
		t.Errorf("status without the key = %d, want 401", code)
	}
}

func TestRebuildIsAcceptedOnlyForATypeTheUserFollows(t *testing.T) {
	h := recsServer(t, "k")
	key := []string{"X-Api-Key", "k"}
	call(t, h, "POST", "/api/recs/users", `{"navidrome_user":"alice","navidrome_password":"right","listenbrainz_user":"alice-lb","follow":["release-radar"]}`, key...)
	for path, want := range map[string]int{
		"/api/recs/users/1/rebuild/release-radar":    http.StatusAccepted,
		"/api/recs/users/1/rebuild/weekly-discovery": http.StatusNotFound,
		"/api/recs/users/2/rebuild/release-radar":    http.StatusNotFound,
		"/api/recs/users/x/rebuild/release-radar":    http.StatusNotFound,
	} {
		if code, _, raw := call(t, h, "POST", path, "", key...); code != want {
			t.Errorf("%s = %d %s, want %d", path, code, raw, want)
		}
	}
}

func TestWithoutRecsTheRoutesAreNotThere(t *testing.T) {
	h := newServer(t, "")
	if code, _, _ := call(t, h, "GET", "/api/recs/settings", ""); code != http.StatusNotFound {
		t.Errorf("settings = %d, want 404", code)
	}
}
