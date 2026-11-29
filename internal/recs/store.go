// Package recs gives each configured Navidrome user the playlists
// ListenBrainz recommends them: it remembers the users, copies each playlist's
// tracks into a Navidrome playlist as they arrive, and later lets go of the
// files nobody kept.
package recs

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"
)

var (
	ErrInvalid  = errors.New("invalid")
	ErrNotFound = errors.New("not found")
	ErrOff      = errors.New("recommendations are not set up")
)

type User struct {
	ID               int64    `json:"id"`
	NavidromeUser    string   `json:"navidrome_user"`
	ListenBrainzUser string   `json:"listenbrainz_user"`
	Follow           []string `json:"follow"`

	sealed []byte
}

type Settings struct {
	GraceDays     int    `json:"grace_days"`
	DryRun        bool   `json:"dry_run"`
	CheckInterval string `json:"check_interval"`
}

var defaults = Settings{GraceDays: 14, DryRun: true, CheckInterval: "6h"}

type Current struct {
	UserID       int64      `json:"user_id"`
	Patch        string     `json:"type"`
	Playlist     string     `json:"playlist"`
	Name         string     `json:"name"`
	NavidromeID  string     `json:"navidrome_id,omitempty"`
	SyncedTracks int        `json:"synced"`
	Total        int        `json:"total"`
	FoundAt      time.Time  `json:"found_at"`
	SyncedAt     *time.Time `json:"synced_at,omitempty"`
}

type store struct{ db *sql.DB }

func (s store) users(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, navidrome_user, navidrome_password, listenbrainz_user, follow FROM rec_users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []User{}
	for rows.Next() {
		var u User
		var follow string
		if err := rows.Scan(&u.ID, &u.NavidromeUser, &u.sealed, &u.ListenBrainzUser, &follow); err != nil {
			return nil, err
		}
		u.Follow = strings.Split(follow, "\n")
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s store) user(ctx context.Context, id int64) (User, error) {
	var u User
	var follow string
	err := s.db.QueryRowContext(ctx, `SELECT id, navidrome_user, navidrome_password, listenbrainz_user, follow FROM rec_users WHERE id = ?`, id).
		Scan(&u.ID, &u.NavidromeUser, &u.sealed, &u.ListenBrainzUser, &follow)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	u.Follow = strings.Split(follow, "\n")
	return u, err
}

func (s store) saveUser(ctx context.Context, u User) (int64, error) {
	follow := strings.Join(u.Follow, "\n")
	if u.ID != 0 {
		_, err := s.db.ExecContext(ctx, `UPDATE rec_users SET navidrome_user = ?, navidrome_password = ?, listenbrainz_user = ?, follow = ? WHERE id = ?`,
			u.NavidromeUser, u.sealed, u.ListenBrainzUser, follow, u.ID)
		return u.ID, err
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO rec_users (navidrome_user, navidrome_password, listenbrainz_user, follow, created_at) VALUES (?, ?, ?, ?, ?)`,
		u.NavidromeUser, u.sealed, u.ListenBrainzUser, follow, time.Now().Unix())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s store) deleteUser(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `DELETE FROM rec_users WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM rec_playlists WHERE user_id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s store) settings(ctx context.Context) (Settings, error) {
	out := defaults
	rows, err := s.db.QueryContext(ctx, `SELECT key, value FROM rec_settings`)
	if err != nil {
		return out, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return out, err
		}
		switch k {
		case "grace_days":
			if n, err := strconv.Atoi(v); err == nil {
				out.GraceDays = n
			}
		case "dry_run":
			out.DryRun = v != "false"
		case "check_interval":
			out.CheckInterval = v
		}
	}
	return out, rows.Err()
}

func (s store) saveSettings(ctx context.Context, in Settings) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for k, v := range map[string]string{
		"grace_days": strconv.Itoa(in.GraceDays), "dry_run": strconv.FormatBool(in.DryRun), "check_interval": in.CheckInterval,
	} {
		if _, err := tx.ExecContext(ctx, `INSERT INTO rec_settings (key, value) VALUES (?, ?)
			ON CONFLICT (key) DO UPDATE SET value = excluded.value`, k, v); err != nil {
			return err
		}
	}
	return tx.Commit()
}

const currentCols = `user_id, patch, playlist, name, navidrome_id, synced, total, found_at, synced_at`

func (s store) currents(ctx context.Context) ([]Current, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+currentCols+` FROM rec_playlists ORDER BY user_id, patch`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Current{}
	for rows.Next() {
		var c Current
		var found int64
		var synced sql.NullInt64
		if err := rows.Scan(&c.UserID, &c.Patch, &c.Playlist, &c.Name, &c.NavidromeID, &c.SyncedTracks, &c.Total, &found, &synced); err != nil {
			return nil, err
		}
		c.FoundAt = time.Unix(found, 0)
		if synced.Valid {
			t := time.Unix(synced.Int64, 0)
			c.SyncedAt = &t
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s store) setCurrent(ctx context.Context, userID int64, patch, playlist, name string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO rec_playlists (user_id, patch, playlist, name, found_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (user_id, patch) DO UPDATE SET playlist = excluded.playlist, name = excluded.name,
			found_at = excluded.found_at, synced = 0, total = 0, synced_at = NULL`,
		userID, patch, playlist, name, time.Now().Unix())
	return err
}

// forgetPlaylists keeps each row's Navidrome playlist for the next one found.
func (s store) forgetPlaylists(ctx context.Context, userID int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE rec_playlists SET playlist = '', name = '', synced = 0, total = 0, synced_at = NULL
		WHERE user_id = ?`, userID)
	return err
}

func (s store) forgetNavidromePlaylists(ctx context.Context, userID int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE rec_playlists SET navidrome_id = '', synced = 0, synced_at = NULL WHERE user_id = ?`, userID)
	return err
}

func (s store) setSynced(ctx context.Context, c Current) error {
	_, err := s.db.ExecContext(ctx, `UPDATE rec_playlists SET navidrome_id = ?, synced = ?, total = ?, synced_at = ?
		WHERE user_id = ? AND patch = ?`, c.NavidromeID, c.SyncedTracks, c.Total, time.Now().Unix(), c.UserID, c.Patch)
	return err
}
