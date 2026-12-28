package server

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jigsmiths/dredge/internal/db"
	"github.com/jigsmiths/dredge/internal/genius"
	"github.com/jigsmiths/dredge/internal/jobs"
	"github.com/jigsmiths/dredge/internal/library"
	"github.com/jigsmiths/dredge/internal/match"
)

type fakeSearch struct{}

func (fakeSearch) Search(_ context.Context, q string, _ int) ([]match.Candidate, error) {
	switch q {
	case "barracuda":
		return []match.Candidate{
			{ISRC: "USSM10009075", Title: "Barracuda", Artists: []string{"Heart"}, DurationMS: 261933},
			{ISRC: "USSM10009075", Title: "Barracuda", Artists: []string{"Heart"}, DurationMS: 261933}, // another release
			{ISRC: "USXX10000001", Title: "Barracuda (Live)", Artists: []string{"Heart"}, DurationMS: 300000},
		}, nil
	case "boom":
		return nil, errors.New("monochrome down")
	}
	return nil, nil
}

type fakeLyrics struct{}

func (fakeLyrics) Find(_ context.Context, snippet string, _ int) ([]genius.Song, error) {
	if snippet == "boom" {
		return nil, errors.New("genius down")
	}
	return []genius.Song{{Title: "barracuda", Artist: "Heart"}, {Title: "Nicole Kidman", Artist: "ADÉLA"}}, nil
}

func TestSearchByLyricsNamesTheSongItFoundAndTheOnesItLacks(t *testing.T) {
	h := New(Options{Jobs: newManager(t), Search: lyricSearch{}, Lyrics: fakeLyrics{}})
	code, j, raw := call(t, h, "GET", "/api/search?q=running+in+the+night&by=lyrics", "")
	if code != http.StatusOK || strings.Count(raw, `"USSM10009075"`) != 1 || !strings.Contains(raw, `"lyric_match":"Heart - barracuda"`) {
		t.Errorf("search: %d %s", code, raw)
	}
	if hits, _ := j["hits"].([]any); len(hits) != 2 {
		t.Errorf("hits = %v", j["hits"])
	}
	if !strings.Contains(raw, `"not_in_catalogue":[{"title":"Nicole Kidman","artist":"ADÉLA","status":"new"}]`) {
		t.Errorf("song not in the catalogue is not listed: %s", raw)
	}
	if code, _, _ := call(t, h, "GET", "/api/search?q=boom&by=lyrics", ""); code != http.StatusBadGateway {
		t.Errorf("genius failure = %d, want 502", code)
	}
}

func TestSearchSaysWhatDredgeAlreadyDoesWithEachHit(t *testing.T) {
	h := newServer(t, "")
	if code, _, raw := call(t, h, "POST", "/api/jobs", `{"isrc":"USSM10009075","title":"Barracuda","artists":["Heart"]}`); code != http.StatusAccepted {
		t.Fatalf("submit: %d %s", code, raw)
	}
	_, _, raw := call(t, h, "GET", "/api/search?q=barracuda", "")
	if !strings.Contains(raw, `"isrc":"USSM10009075","title":"Barracuda","artists":["Heart"],"duration_ms":261933,"status":"queued","job_id":1`) ||
		!strings.Contains(raw, `"isrc":"USXX10000001","title":"Barracuda (Live)","artists":["Heart"],"duration_ms":300000,"status":"new"}`) {
		t.Errorf("search: %s", raw)
	}
}

func TestSearchByLyricsSaysASongIsAlreadyWanted(t *testing.T) {
	h := New(Options{Jobs: newManager(t), Search: lyricSearch{}, Lyrics: fakeLyrics{}})
	if code, _, raw := call(t, h, "POST", "/api/wanted", `{"title":"Nicole Kidman","artists":["ADÉLA"]}`); code != http.StatusCreated {
		t.Fatalf("want: %d %s", code, raw)
	}
	_, _, raw := call(t, h, "GET", "/api/search?q=every+single+night&by=lyrics", "")
	if !strings.Contains(raw, `{"title":"Nicole Kidman","artist":"ADÉLA","status":"wanted"}`) || !strings.Contains(raw, `"status":"new"`) {
		t.Errorf("search: %s", raw)
	}
}

func TestSearchFailsWhenItCannotReadTheJobs(t *testing.T) {
	conn, err := db.Connect(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	m := jobs.NewManager(jobs.NewStore(conn), jobs.Deps{Library: library.NewIndex(conn)})
	_ = conn.Close()
	h := New(Options{Jobs: m, Search: lyricSearch{}, Lyrics: fakeLyrics{}})
	for _, q := range []string{"barracuda", "every+single+night&by=lyrics"} {
		if code, _, raw := call(t, h, "GET", "/api/search?q="+q, ""); code != http.StatusInternalServerError {
			t.Errorf("%s: %d %s", q, code, raw)
		}
	}
}

func TestSearchByLyricsNeedsAToken(t *testing.T) {
	h := newServer(t, "")
	if code, _, raw := call(t, h, "GET", "/api/search?q=x&by=lyrics", ""); code != http.StatusBadRequest || !strings.Contains(raw, "not configured") {
		t.Errorf("no token = %d %s", code, raw)
	}
}

func TestSearchRejectsAnUnknownKind(t *testing.T) {
	h := newServer(t, "")
	if code, _, _ := call(t, h, "GET", "/api/search?q=x&by=mood", ""); code != http.StatusBadRequest {
		t.Errorf("by=mood = %d, want 400", code)
	}
}

type lyricSearch struct{}

func (lyricSearch) Search(ctx context.Context, q string, n int) ([]match.Candidate, error) {
	return fakeSearch{}.Search(ctx, strings.TrimPrefix(q, "Heart "), n)
}

func TestSearchListsEachRecordingOnce(t *testing.T) {
	h := newServer(t, "")
	code, _, raw := call(t, h, "GET", "/api/search?q=barracuda", "")
	if code != http.StatusOK || strings.Count(raw, `"USSM10009075"`) != 1 || !strings.Contains(raw, `"Barracuda (Live)"`) ||
		!strings.Contains(raw, `"duration_ms":261933`) {
		t.Errorf("search: %d %s", code, raw)
	}
}

func TestSearchWithNoHitsIsAnEmptyList(t *testing.T) {
	h := newServer(t, "")
	if code, _, raw := call(t, h, "GET", "/api/search?q=zzz", ""); code != http.StatusOK || strings.TrimSpace(raw) != "[]" {
		t.Errorf("search: %d %q", code, raw)
	}
}

func TestSearchNeedsAQueryAndReportsUpstreamTrouble(t *testing.T) {
	h := newServer(t, "")
	if code, _, _ := call(t, h, "GET", "/api/search?q=%20", ""); code != http.StatusBadRequest {
		t.Errorf("blank query = %d, want 400", code)
	}
	if code, _, _ := call(t, h, "GET", "/api/search?q=boom", ""); code != http.StatusBadGateway {
		t.Errorf("upstream failure = %d, want 502", code)
	}
}

func TestSearchNeedsTheAPIKeyToo(t *testing.T) {
	h := newServer(t, "s3cret")
	if code, _, _ := call(t, h, "GET", "/api/search?q=barracuda", ""); code != http.StatusUnauthorized {
		t.Errorf("no key = %d", code)
	}
}

func TestSubmitAPickedTrack(t *testing.T) {
	h := newServer(t, "")
	body := `{"isrc":"ussm10009075","title":"Barracuda","artists":["Heart"]}`
	code, j, _ := call(t, h, "POST", "/api/jobs", body)
	if code != http.StatusAccepted || j["name"] != "Heart - Barracuda" || j["kind"] != "track" || j["total"] != float64(1) {
		t.Fatalf("submit: %d %v", code, j)
	}
	if code, again, _ := call(t, h, "POST", "/api/jobs", body); code != http.StatusOK || again["id"] != j["id"] {
		t.Errorf("resubmit: %d %v", code, again)
	}
	_, got, _ := call(t, h, "GET", "/api/jobs/1", "")
	if ts, _ := got["tracks"].([]any); len(ts) != 1 {
		t.Errorf("tracks = %v", got["tracks"])
	}
}

func TestSubmitAPickedTrackRejectsBadInput(t *testing.T) {
	h := newServer(t, "")
	for name, body := range map[string]string{
		"bad isrc":  `{"isrc":"x","title":"T","artists":["A"]}`,
		"no artist": `{"isrc":"USSM10009075","title":"T"}`,
		"both":      `{"url":"` + plink + `","isrc":"USSM10009075","title":"T","artists":["A"]}`,
	} {
		if code, _, _ := call(t, h, "POST", "/api/jobs", body); code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", name, code)
		}
	}
}
