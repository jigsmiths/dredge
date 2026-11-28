package jobs

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

// Origin is why a job or a wanted track exists. Empty means someone asked for it.
type Origin string

// Recommendation marks what was fetched only because a recommendation playlist listed it.
const Recommendation Origin = "recommendation"

// Provisional is a file downloaded for a recommendation. It is kept once a job
// someone asked for finds it in the library.
type Provisional struct {
	Path    string     `json:"path"` // relative to the library root
	AddedAt time.Time  `json:"added_at"`
	KeptAt  *time.Time `json:"kept_at,omitempty"`
}

// Member is a track of a recommendation playlist. Path is empty until the
// library has the track.
type Member struct {
	Pos     int      `json:"pos"`
	Title   string   `json:"title"`
	Artists []string `json:"artists"`
	Path    string   `json:"path,omitempty"`

	key string
}

func (s *Store) AddProvisional(ctx context.Context, path string) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO provisional (path, added_at) VALUES (?, ?)`, path, unix(time.Now()))
	return err
}

// Keep marks a provisional file as one to keep. Any other path is left alone.
func (s *Store) Keep(ctx context.Context, path string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE provisional SET kept_at = ? WHERE path = ? AND kept_at IS NULL`, unix(time.Now()), path)
	return err
}

func (s *Store) ListProvisional(ctx context.Context) ([]Provisional, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT path, added_at, kept_at FROM provisional ORDER BY path`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Provisional{}
	for rows.Next() {
		var p Provisional
		var added int64
		var kept sql.NullInt64
		if err := rows.Scan(&p.Path, &added, &kept); err != nil {
			return nil, err
		}
		p.AddedAt, p.KeptAt = time.Unix(added, 0), ptr(kept)
		out = append(out, p)
	}
	return out, rows.Err()
}

// SetMembers replaces the tracks of a playlist. A track that lost its path in
// this run keeps the one it had.
func (s *Store) SetMembers(ctx context.Context, playlist string, members []Member) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx, `SELECT key, path FROM playlist_tracks WHERE playlist = ? AND path <> ''`, playlist)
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
	if _, err := tx.ExecContext(ctx, `DELETE FROM playlist_tracks WHERE playlist = ?`, playlist); err != nil {
		return err
	}
	for _, m := range members {
		if m.Path == "" {
			m.Path = had[m.key]
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO playlist_tracks (playlist, pos, key, title, artists, path) VALUES (?, ?, ?, ?, ?, ?)`,
			playlist, m.Pos, m.key, m.Title, strings.Join(m.Artists, "\n"), m.Path); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// FillMembers gives path to every playlist's track that was waiting under key.
func (s *Store) FillMembers(ctx context.Context, key, path string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE playlist_tracks SET path = ? WHERE key = ? AND path = ''`, path, key)
	return err
}

func (s *Store) Members(ctx context.Context, playlist string) ([]Member, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT pos, key, title, artists, path FROM playlist_tracks WHERE playlist = ? ORDER BY pos`, playlist)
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
