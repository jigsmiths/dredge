package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/jigsmiths/dredge/internal/jobs"
	"github.com/jigsmiths/dredge/internal/library"
	"github.com/jigsmiths/dredge/internal/match"
	"github.com/jigsmiths/dredge/internal/recs"
	"github.com/jigsmiths/dredge/internal/resolve"
)

type Options struct {
	Jobs   *jobs.Manager
	Recs   *recs.Service
	Search resolve.Searcher
	Lyrics resolve.LyricFinder
	Scan   func(context.Context) (library.ScanStats, error)
	APIKey string // when set, /api needs it in X-Api-Key

	Version string // shown by /health and the page
}

type api struct{ Options }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Warn("writing a response", "err", err)
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// fail maps a jobs error to a response.
func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, jobs.ErrNotFound):
		writeError(w, http.StatusNotFound, "job not found")
	case errors.Is(err, jobs.ErrWantedNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, jobs.ErrConflict):
		writeError(w, http.StatusConflict, "the job is not in a state that allows that")
	case errors.Is(err, jobs.ErrInvalid), errors.Is(err, jobs.ErrBadWantInterval):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		slog.Error("api", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

// requireKey lets a request through only with the API key, when one is set.
func (a *api) requireKey(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.APIKey != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Api-Key")), []byte(a.APIKey)) != 1 {
			writeError(w, http.StatusUnauthorized, "missing or wrong X-Api-Key")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *api) routes(r chi.Router) {
	r.Use(a.requireKey)
	r.Post("/jobs", a.submit)
	r.Get("/jobs", a.list)
	r.Route("/jobs/{id}", func(r chi.Router) {
		r.Get("/", a.get)
		r.Delete("/", a.remove)
		r.Post("/retry", a.retry)
		r.Post("/cancel", a.cancel)
	})
	r.Get("/wanted", a.wanted)
	r.Post("/wanted", a.want)
	r.Post("/wanted/check", a.checkWanted)
	r.Get("/wanted/settings", a.wantSettings)
	r.Put("/wanted/settings", a.saveWantSettings)
	r.Post("/wanted/{id}/check", a.checkWantedTrack)
	r.Delete("/wanted/{id}", a.unwant)
	r.Get("/monochrome/session", a.session)
	r.Put("/monochrome/session", a.saveSession)
	r.Delete("/monochrome/session", a.clearSession)
	r.Get("/search", a.search)
	r.Post("/scan", a.scan)
	if a.Recs != nil {
		r.Route("/recs", a.recsRoutes)
	}
}

func (a *api) wanted(w http.ResponseWriter, r *http.Request) {
	ws, err := a.Jobs.ListWanted(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ws)
}

func (a *api) want(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title   string   `json:"title"`
		Artists []string `json:"artists"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, `expected {"title", "artists"}`)
		return
	}
	if err := a.Jobs.Want(r.Context(), body.Title, body.Artists); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (a *api) wantSettings(w http.ResponseWriter, r *http.Request) {
	set, err := a.Jobs.WantSettings(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, set)
}

func (a *api) saveWantSettings(w http.ResponseWriter, r *http.Request) {
	var in jobs.WantSettings
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, `expected {"check_interval"}`)
		return
	}
	if err := a.Jobs.SaveWantSettings(r.Context(), in); err != nil {
		fail(w, err)
		return
	}
	a.wantSettings(w, r)
}

func (a *api) session(w http.ResponseWriter, r *http.Request) {
	st, err := a.Jobs.SessionStatus(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (a *api) saveSession(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Session string `json:"session"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, `expected {"session"}`)
		return
	}
	if err := a.Jobs.SaveSession(r.Context(), in.Session); err != nil {
		fail(w, err)
		return
	}
	a.session(w, r)
}

func (a *api) clearSession(w http.ResponseWriter, r *http.Request) {
	if err := a.Jobs.ClearSession(r.Context()); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) checkWanted(w http.ResponseWriter, _ *http.Request) {
	a.Jobs.CheckWanted()
	w.WriteHeader(http.StatusAccepted)
}

func (a *api) checkWantedTrack(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err == nil {
		err = a.Jobs.CheckWantedTrack(r.Context(), id)
	} else {
		err = jobs.ErrWantedNotFound
	}
	if err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (a *api) unwant(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err == nil {
		err = a.Jobs.DeleteWanted(r.Context(), id)
	} else {
		err = jobs.ErrWantedNotFound
	}
	if err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func jobID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "job not found")
		return 0, false
	}
	return id, true
}

func (a *api) submit(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URL     string   `json:"url"`
		ISRC    string   `json:"isrc"`
		Title   string   `json:"title"`
		Artists []string `json:"artists"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil || (body.URL == "") == (body.ISRC == "") {
		writeError(w, http.StatusBadRequest, `expected {"url": "<spotify or listenbrainz link>"} or {"isrc", "title", "artists"}`)
		return
	}
	var j jobs.Job
	var created bool
	var err error
	if body.URL != "" {
		j, created, err = a.Jobs.Submit(r.Context(), body.URL)
	} else {
		j, created, err = a.Jobs.SubmitTrack(r.Context(), body.ISRC, body.Title, body.Artists)
	}
	if err != nil {
		fail(w, err)
		return
	}
	status := http.StatusOK // already queued or running
	if created {
		status = http.StatusAccepted
	}
	writeJSON(w, status, j)
}

const searchLimit = 15

type hit struct {
	ISRC       string   `json:"isrc"`
	Title      string   `json:"title"`
	Artists    []string `json:"artists"`
	DurationMS int      `json:"duration_ms"`
	LyricMatch string   `json:"lyric_match,omitempty"`
	jobs.SearchStatus
}

type song struct {
	Title  string `json:"title"`
	Artist string `json:"artist"`
	jobs.SearchStatus
}

type lyricHits struct {
	Hits           []hit  `json:"hits"`
	NotInCatalogue []song `json:"not_in_catalogue"`
}

// search lists the downloadable recordings for a free-text query, one per ISRC.
func (a *api) search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeError(w, http.StatusBadRequest, "q is required")
		return
	}
	out := []hit{}
	switch r.URL.Query().Get("by") {
	case "", "title":
		cands, err := a.Search.Search(r.Context(), q, searchLimit)
		if err != nil {
			slog.Error("search", "err", err)
			writeError(w, http.StatusBadGateway, "the catalogue could not be searched")
			return
		}
		for _, c := range match.Distinct(cands) {
			out = append(out, hit{ISRC: c.ISRC, Title: c.Title, Artists: c.Artists, DurationMS: c.DurationMS})
		}
		if err := a.withStatuses(r.Context(), out, nil); err != nil {
			fail(w, err)
			return
		}
	case "lyrics":
		res, err := resolve.ByLyrics(r.Context(), a.Lyrics, a.Search, q)
		if errors.Is(err, resolve.ErrLyricsOff) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err != nil {
			slog.Error("lyrics search", "err", err)
			writeError(w, http.StatusBadGateway, "the lyrics could not be searched")
			return
		}
		for _, h := range res.Hits {
			out = append(out, hit{ISRC: h.ISRC, Title: h.Title, Artists: h.Artists, DurationMS: h.DurationMS, LyricMatch: h.Via})
		}
		lacking := []song{}
		for _, s := range res.NotInCatalogue {
			lacking = append(lacking, song{Title: s.Title, Artist: s.Artist})
		}
		if err := a.withStatuses(r.Context(), out, lacking); err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, lyricHits{out, lacking})
		return
	default:
		writeError(w, http.StatusBadRequest, "by must be title or lyrics")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *api) withStatuses(ctx context.Context, hits []hit, songs []song) error {
	var ask []jobs.SearchHit
	for _, h := range hits {
		ask = append(ask, jobs.SearchHit{ISRC: h.ISRC, Title: h.Title, Artists: h.Artists})
	}
	sts, err := a.Jobs.Statuses(ctx, ask)
	if err != nil {
		return err
	}
	for i := range hits {
		hits[i].SearchStatus = sts[i]
	}
	ask = nil
	for _, s := range songs {
		ask = append(ask, jobs.SearchHit{Title: s.Title, Artists: []string{s.Artist}})
	}
	if sts, err = a.Jobs.Statuses(ctx, ask); err != nil {
		return err
	}
	for i := range songs {
		songs[i].SearchStatus = sts[i]
	}
	return nil
}

func (a *api) list(w http.ResponseWriter, r *http.Request) {
	js, err := a.Jobs.List(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		fail(w, err)
		return
	}
	type listed struct {
		jobs.Job
		Activity jobs.Activity `json:"activity"`
	}
	out := make([]listed, len(js))
	for i, j := range js {
		out[i] = listed{j, jobs.Activity{Downloading: []jobs.Track{}, Recent: []jobs.Event{}}}
		if j.Status == jobs.Resolving || j.Status == jobs.Running {
			out[i].Activity = a.Jobs.Activity(r.Context(), j.ID)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *api) get(w http.ResponseWriter, r *http.Request) {
	id, ok := jobID(w, r)
	if !ok {
		return
	}
	since := 0
	if s := r.URL.Query().Get("since"); s != "" {
		var err error
		if since, err = strconv.Atoi(s); err != nil {
			writeError(w, http.StatusBadRequest, "since must be a number")
			return
		}
	}
	j, err := a.Jobs.Get(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	ts, err := a.Jobs.Tracks(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	a.Jobs.Live(id, ts)
	events := a.Jobs.Events(id, since)
	if events == nil {
		events = []jobs.Event{}
	}
	writeJSON(w, http.StatusOK, struct {
		jobs.Job
		Tracks []jobs.Track `json:"tracks"`
		Events []jobs.Event `json:"events"`
	}{j, ts, events})
}

func (a *api) retry(w http.ResponseWriter, r *http.Request) {
	a.act(w, r, a.Jobs.Retry, http.StatusAccepted)
}

func (a *api) cancel(w http.ResponseWriter, r *http.Request) {
	a.act(w, r, a.Jobs.Stop, http.StatusAccepted)
}

func (a *api) remove(w http.ResponseWriter, r *http.Request) {
	id, ok := jobID(w, r)
	if !ok {
		return
	}
	if err := a.Jobs.Delete(r.Context(), id); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) act(w http.ResponseWriter, r *http.Request, f func(context.Context, int64) error, status int) {
	id, ok := jobID(w, r)
	if !ok {
		return
	}
	if err := f(r.Context(), id); err != nil {
		fail(w, err)
		return
	}
	j, err := a.Jobs.Get(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, status, j)
}

func (a *api) scan(w http.ResponseWriter, r *http.Request) {
	st, err := a.Scan(r.Context())
	if err != nil {
		slog.Error("scan", "err", err)
		writeError(w, http.StatusInternalServerError, "scan failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{
		"files": st.Files, "indexed": st.Indexed, "unchanged": st.Unchanged,
		"removed": st.Removed, "unreadable": st.Unreadable,
	})
}
