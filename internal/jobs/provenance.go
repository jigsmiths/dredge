package jobs

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"
)

type Origin string

const (
	Requested      Origin = ""
	Recommendation Origin = "recommendation"
)

func requestedWins(current, incoming Origin) Origin {
	if incoming == Requested {
		return Requested
	}
	return current
}

func latestOrigin(known Origin, reread func() (Origin, error)) Origin {
	if now, err := reread(); err == nil {
		return now
	}
	return known
}

type Provisional struct {
	Path       string     `json:"path"`
	Size       int64      `json:"size"`
	AddedAt    time.Time  `json:"added_at"`
	KeptAt     *time.Time `json:"kept_at,omitempty"`
	UnlistedAt *time.Time `json:"in_no_playlist_since,omitempty"`
}

type Member struct {
	Pos     int      `json:"pos"`
	Title   string   `json:"title"`
	Artists []string `json:"artists"`
	Path    string   `json:"path,omitempty"`

	key string
}

func (p Provisional) SizeKnown() bool { return p.Size > 0 }

func (s *Store) AddProvisional(ctx context.Context, path string, size int64) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO provisional (path, size, added_at) VALUES (?, ?, ?)
		ON CONFLICT (path) DO UPDATE SET size = excluded.size, added_at = excluded.added_at, kept_at = NULL, in_no_playlist_since = NULL`,
		path, size, unix(time.Now()))
	return err
}

func (s *Store) SetUnlisted(ctx context.Context, path string, since *time.Time) error {
	var v any
	if since != nil {
		v = unix(*since)
	}
	_, err := s.db.ExecContext(ctx, `UPDATE provisional SET in_no_playlist_since = ? WHERE path = ?`, v, path)
	return err
}

func (s *Store) DropProvisional(ctx context.Context, path string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM provisional WHERE path = ?`, path)
	return err
}

func (s *Store) Keep(ctx context.Context, path string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE provisional SET kept_at = ? WHERE path = ? AND kept_at IS NULL`, unix(time.Now()), path)
	return err
}

func (s *Store) ReplacePath(ctx context.Context, from, to string) (playlists []string, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx, `UPDATE playlist_tracks SET path = ? WHERE path = ? RETURNING playlist_url`, to, from)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if !slices.Contains(playlists, p) {
			playlists = append(playlists, p)
		}
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE OR REPLACE provisional SET path = ? WHERE path = ?`, to, from); err != nil {
		return nil, err
	}
	return playlists, tx.Commit()
}

func (s *Store) ListProvisional(ctx context.Context) ([]Provisional, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT path, size, added_at, kept_at, in_no_playlist_since FROM provisional ORDER BY path`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Provisional{}
	for rows.Next() {
		var p Provisional
		var added int64
		var kept, unlisted sql.NullInt64
		if err := rows.Scan(&p.Path, &p.Size, &added, &kept, &unlisted); err != nil {
			return nil, err
		}
		p.AddedAt, p.KeptAt, p.UnlistedAt = time.Unix(added, 0), ptr(kept), ptr(unlisted)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) ReplaceMembersKeepingPaths(ctx context.Context, playlist string, members []Member) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx, `SELECT key, path FROM playlist_tracks WHERE playlist_url = ? AND path <> ''`, playlist)
	if err != nil {
		return err
	}
	had := map[string]string{}
	for rows.Next() {
		var key, path string
		if err := rows.Scan(&key, &path); err != nil {
			_ = rows.Close()
			return err
		}
		had[key] = path
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM playlist_tracks WHERE playlist_url = ?`, playlist); err != nil {
		return err
	}
	for _, m := range members {
		if m.Path == "" {
			m.Path = had[m.key]
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO playlist_tracks (playlist_url, pos, key, title, artists, path) VALUES (?, ?, ?, ?, ?, ?)`,
			playlist, m.Pos, m.key, m.Title, strings.Join(m.Artists, "\n"), m.Path); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) FillMembers(ctx context.Context, key, path string) (playlists []string, err error) {
	rows, err := s.db.QueryContext(ctx, `UPDATE playlist_tracks SET path = ? WHERE key = ? AND path = '' RETURNING playlist_url`, path, key)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		if !slices.Contains(playlists, p) {
			playlists = append(playlists, p)
		}
	}
	return playlists, rows.Err()
}

func (s *Store) Members(ctx context.Context, playlist string) ([]Member, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT pos, key, title, artists, path FROM playlist_tracks WHERE playlist_url = ? ORDER BY pos`, playlist)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Member{}
	for rows.Next() {
		var m Member
		var artists string
		if err := rows.Scan(&m.Pos, &m.key, &m.Title, &artists, &m.Path); err != nil {
			return nil, err
		}
		m.Artists = []string{}
		if artists != "" {
			m.Artists = strings.Split(artists, "\n")
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
