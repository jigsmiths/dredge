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
	Path       string     `json:"path"` // relative to the library root
	Size       int64      `json:"size"` // of the file as dredge wrote it
	AddedAt    time.Time  `json:"added_at"`
	KeptAt     *time.Time `json:"kept_at,omitempty"`
	UnlistedAt *time.Time `json:"unlisted_at,omitempty"` // since when no current playlist has it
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

// AddProvisional records a file dredge has just written for a recommendation.
// The size is how the file is recognised as still the same one later.
func (s *Store) AddProvisional(ctx context.Context, path string, size int64) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO provisional (path, size, added_at) VALUES (?, ?, ?)
		ON CONFLICT (path) DO UPDATE SET size = excluded.size, added_at = excluded.added_at, kept_at = NULL, unlisted_at = NULL`,
		path, size, unix(time.Now()))
	return err
}

// SetUnlisted records since when no current playlist has the file; nil when one has it again.
func (s *Store) SetUnlisted(ctx context.Context, path string, since *time.Time) error {
	var v any
	if since != nil {
		v = unix(*since)
	}
	_, err := s.db.ExecContext(ctx, `UPDATE provisional SET unlisted_at = ? WHERE path = ?`, v, path)
	return err
}

// DropProvisional forgets a file, which is then never dredge's to remove.
func (s *Store) DropProvisional(ctx context.Context, path string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM provisional WHERE path = ?`, path)
	return err
}

// Keep marks a provisional file as one to keep. Any other path is left alone.
func (s *Store) Keep(ctx context.Context, path string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE provisional SET kept_at = ? WHERE path = ? AND kept_at IS NULL`, unix(time.Now()), path)
	return err
}

func (s *Store) ListProvisional(ctx context.Context) ([]Provisional, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT path, size, added_at, kept_at, unlisted_at FROM provisional ORDER BY path`)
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
