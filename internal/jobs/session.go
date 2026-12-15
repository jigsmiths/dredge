package jobs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode"

	"github.com/jigsmiths/dredge/internal/monochrome"
)

type SessionHolder interface {
	SetSession(s string)
	ClearSession()
}

type SessionState string

const (
	SessionNone     SessionState = "none"
	SessionValid    SessionState = "valid"
	SessionExpired  SessionState = "expired"
	SessionRejected SessionState = "rejected"
)

type SessionStatus struct {
	State   SessionState `json:"state"`
	Expires time.Time    `json:"expires,omitzero"`
}

const (
	sessionKey         = "monochrome_session"
	sessionRejectedKey = "monochrome_session_rejected"
)

func (m *Manager) SaveSession(ctx context.Context, s string) error {
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
	expires, err := monochrome.SessionExpiry(s)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if !m.now().Before(expires) {
		return fmt.Errorf("%w: the session lapsed at %s", ErrInvalid, expires.UTC().Format(time.RFC3339))
	}
	if err := m.putSetting(ctx, sessionKey, s); err != nil {
		return err
	}
	if err := m.deleteSettings(ctx, sessionRejectedKey, catalogueGatedKey); err != nil {
		return err
	}
	m.handSession(s)
	m.CheckWanted()
	return nil
}

func (m *Manager) ClearSession(ctx context.Context) error {
	if err := m.deleteSettings(ctx, sessionKey, sessionRejectedKey); err != nil {
		return err
	}
	if m.deps.Session != nil {
		m.deps.Session.ClearSession()
	}
	return nil
}

func (m *Manager) SessionStatus(ctx context.Context) (SessionStatus, error) {
	s, ok, err := m.setting(ctx, sessionKey)
	if err != nil || !ok {
		return SessionStatus{State: SessionNone}, err
	}
	expires, err := monochrome.SessionExpiry(s)
	if err != nil {
		return SessionStatus{State: SessionNone}, nil
	}
	st := SessionStatus{State: SessionValid, Expires: expires}
	switch _, rejected, err := m.setting(ctx, sessionRejectedKey); {
	case err != nil:
		return st, err
	case rejected:
		st.State = SessionRejected
	case !m.now().Before(expires):
		st.State = SessionExpired
	}
	return st, nil
}

func (m *Manager) sessionUsable(ctx context.Context) bool {
	st, err := m.SessionStatus(ctx)
	return err == nil && st.State == SessionValid
}

func (m *Manager) rejectSession(ctx context.Context) {
	if _, ok, err := m.setting(ctx, sessionKey); err != nil || !ok {
		return
	}
	if err := m.putSetting(ctx, sessionRejectedKey, m.now().UTC().Format(time.RFC3339)); err != nil {
		slog.Error("recording a refused playback session", "err", err)
	}
}

func (m *Manager) loadSession(ctx context.Context) {
	s, ok, err := m.setting(ctx, sessionKey)
	if err != nil {
		slog.Error("reading the playback session", "err", err)
		return
	}
	if ok {
		m.handSession(s)
	}
}

func (m *Manager) handSession(s string) {
	if m.deps.Session != nil {
		m.deps.Session.SetSession(s)
	}
}

func (m *Manager) setting(ctx context.Context, key string) (string, bool, error) {
	var v string
	err := m.db.QueryRowContext(ctx, `SELECT value FROM job_settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return v, err == nil, err
}

func (m *Manager) putSetting(ctx context.Context, key, value string) error {
	_, err := m.db.ExecContext(ctx, `INSERT INTO job_settings (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

func (m *Manager) deleteSettings(ctx context.Context, keys ...string) error {
	for _, k := range keys {
		if _, err := m.db.ExecContext(ctx, `DELETE FROM job_settings WHERE key = ?`, k); err != nil {
			return err
		}
	}
	return nil
}
