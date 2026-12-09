package server

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/jigsmiths/dredge/internal/recs"
)

func (a *api) recsRoutes(r chi.Router) {
	r.Get("/", a.recsStatus)
	r.Post("/check", a.recsCheck)
	r.Get("/settings", a.recsSettings)
	r.Put("/settings", a.saveRecsSettings)
	r.Post("/users", a.saveRecsUser)
	r.Put("/users/{id}", a.saveRecsUser)
	r.Delete("/users/{id}", a.deleteRecsUser)
	r.Post("/users/{id}/rebuild/{type}", a.rebuildRecsMix)
}

func recsFail(w http.ResponseWriter, err error) {
	msg := err.Error()
	var refusal *recs.Refusal
	if errors.As(err, &refusal) {
		msg = refusal.MessageToShow
	}
	switch {
	case errors.Is(err, recs.ErrInvalid):
		writeError(w, http.StatusBadRequest, msg)
	case errors.Is(err, recs.ErrOff):
		writeError(w, http.StatusConflict, msg)
	case errors.Is(err, recs.ErrNotFound):
		writeError(w, http.StatusNotFound, "no such user")
	default:
		slog.Error("api", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

func (a *api) recsStatus(w http.ResponseWriter, r *http.Request) {
	st, err := a.Recs.Status(r.Context())
	if err != nil {
		recsFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (a *api) recsCheck(w http.ResponseWriter, _ *http.Request) {
	a.Recs.CheckNow()
	w.WriteHeader(http.StatusAccepted)
}

func (a *api) rebuildRecsMix(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		recsFail(w, recs.ErrNotFound)
		return
	}
	if err := a.Recs.AskForRebuild(r.Context(), id, chi.URLParam(r, "type")); err != nil {
		recsFail(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (a *api) recsSettings(w http.ResponseWriter, r *http.Request) {
	set, err := a.Recs.Settings(r.Context())
	if err != nil {
		recsFail(w, err)
		return
	}
	users, err := a.Recs.Users(r.Context())
	if err != nil {
		recsFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ready": a.Recs.Ready(), "types": recs.FollowableTypes, "settings": set, "users": users,
	})
}

func (a *api) saveRecsSettings(w http.ResponseWriter, r *http.Request) {
	var in recs.Settings
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, `expected {"grace_days", "dry_run", "check_interval"}`)
		return
	}
	if err := a.Recs.SaveSettings(r.Context(), in); err != nil {
		recsFail(w, err)
		return
	}
	set, err := a.Recs.Settings(r.Context())
	if err != nil {
		recsFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, set)
}

func (a *api) saveRecsUser(w http.ResponseWriter, r *http.Request) {
	var in recs.UserInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, `expected {"navidrome_user", "navidrome_password", "listenbrainz_user", "follow"}`)
		return
	}
	status := http.StatusCreated
	if raw := chi.URLParam(r, "id"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id < 1 {
			recsFail(w, recs.ErrNotFound)
			return
		}
		in.ID, status = id, http.StatusOK
	}
	u, err := a.Recs.SaveUser(r.Context(), in)
	if err != nil {
		recsFail(w, err)
		return
	}
	writeJSON(w, status, u)
}

func (a *api) deleteRecsUser(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		recsFail(w, recs.ErrNotFound)
		return
	}
	if err := a.Recs.DeleteUser(r.Context(), id); err != nil {
		recsFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
