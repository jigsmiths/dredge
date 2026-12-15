package jobs

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/jigsmiths/dredge/internal/track"
)

var ErrWantedNotFound = errors.New("wanted track not found")

// Wanted is a track the catalogue did not have as FLAC, kept to be looked for again.
type Wanted struct {
	ID         int64            `json:"id"`
	Title      string           `json:"title"`
	Artists    []string         `json:"artists"`
	Album      string           `json:"album,omitempty"`
	DurationMS int              `json:"duration_ms,omitempty"`
	ISRC       string           `json:"isrc,omitempty"`
	SourceID   string           `json:"source_id,omitempty"`
	Reason     string           `json:"reason,omitempty"`
	Origin     Origin           `json:"origin,omitempty"`
	Catalogue  CatalogueHolding `json:"catalogue"`
	LossyPath  string           `json:"lossy_path,omitempty"`
	AddedAt    time.Time        `json:"added_at"`
	CheckedAt  *time.Time       `json:"checked_at,omitempty"`

	key string
}

func (w Wanted) Track() track.Track {
	return track.Track{Title: w.Title, Artists: w.Artists, Album: w.Album, DurationMS: w.DurationMS, ISRC: w.ISRC, SourceID: w.SourceID}
}

func wantedKey(t track.Track) string {
	if t.SourceID != "" {
		return t.SourceID
	}
	if t.ISRC != "" {
		return "isrc:" + t.ISRC
	}
	return strings.ToLower(t.Title + "\n" + strings.Join(t.Artists, "\n"))
}

type trackPositions map[int]bool

func (m *Manager) wantedWithinTheCheckInterval(ctx context.Context, tracks []track.Track) (trackPositions, error) {
	every, scheduled, err := m.wantSchedule(ctx)
	if err != nil || !scheduled {
		return nil, err
	}
	all, err := m.ListWanted(ctx)
	if err != nil {
		return nil, err
	}
	lately := map[string]bool{}
	for _, w := range all {
		last := w.AddedAt
		if w.CheckedAt != nil {
			last = *w.CheckedAt
		}
		if time.Since(last) < every {
			lately[w.key] = true
		}
	}
	out := trackPositions{}
	for i, t := range tracks {
		if lately[wantedKey(withoutMatchedISRC(t))] {
			out[i] = true
		}
	}
	return out, nil
}

// AddWanted keeps t to look for again. Adding it twice only updates the reason.
func (s *Store) AddWanted(ctx context.Context, t track.Track, reason string) error {
	return s.addWanted(ctx, t, reason, Requested, CatalogueMissing)
}

type CatalogueHolding string

const (
	CatalogueMissing      CatalogueHolding = "missing"
	CatalogueLossy        CatalogueHolding = "lossy"
	CatalogueNeedsSession CatalogueHolding = "needs_session"
)

func withoutMatchedISRC(t track.Track) track.Track {
	t.ISRC = ""
	return t
}

func (s *Store) addWanted(ctx context.Context, t track.Track, reason string, origin Origin, catalogue CatalogueHolding) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	key := wantedKey(t)
	var current Origin
	switch err := tx.QueryRowContext(ctx, `SELECT origin FROM wanted WHERE key = ?`, key).Scan(&current); {
	case errors.Is(err, sql.ErrNoRows):
		_, err = tx.ExecContext(ctx, `INSERT INTO wanted (key, title, artists, album, duration_ms, isrc, source_id, reason, origin, catalogue, added_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			key, t.Title, strings.Join(t.Artists, "\n"), t.Album, t.DurationMS, t.ISRC, t.SourceID, reason, origin, catalogue, unix(time.Now()))
		if err != nil {
			return err
		}
	case err != nil:
		return err
	default:
		if _, err := tx.ExecContext(ctx, `UPDATE wanted SET reason = ?, origin = ?, catalogue = ? WHERE key = ?`,
			reason, requestedWins(current, origin), catalogue, key); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListWanted returns the wanted tracks, newest first.
func (s *Store) ListWanted(ctx context.Context) ([]Wanted, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, key, title, artists, album, duration_ms, isrc, source_id, reason, origin, catalogue, lossy_path, added_at, checked_at
		FROM wanted ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Wanted{}
	for rows.Next() {
		var w Wanted
		var artists string
		var added int64
		var checked sql.NullInt64
		if err := rows.Scan(&w.ID, &w.key, &w.Title, &artists, &w.Album, &w.DurationMS, &w.ISRC, &w.SourceID, &w.Reason, &w.Origin, &w.Catalogue, &w.LossyPath, &added, &checked); err != nil {
			return nil, err
		}
		w.Artists = []string{}
		if artists != "" {
			w.Artists = strings.Split(artists, "\n")
		}
		w.AddedAt, w.CheckedAt = time.Unix(added, 0), ptr(checked)
		out = append(out, w)
	}
	return out, rows.Err()
}

func (s *Store) DeleteWanted(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM wanted WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrWantedNotFound
	}
	return nil
}

const noRecommendationJobInFlight = `NOT EXISTS
	(SELECT 1 FROM jobs WHERE origin = 'recommendation' AND status IN ('queued','resolving','running'))`

func (s *Store) ForgetWantedRecommendations(ctx context.Context, currentPlaylists []string) (int, error) {
	args := make([]any, len(currentPlaylists))
	for i, p := range currentPlaylists {
		args[i] = p
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM wanted WHERE origin = 'recommendation'
		AND `+noRecommendationJobInFlight+`
		AND key NOT IN (SELECT key FROM playlist_tracks WHERE path = ''
			AND playlist_url IN (`+strings.TrimSuffix(strings.Repeat("?,", len(currentPlaylists)), ",")+`))`, args...)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// CheckedWanted records a look that did not find the track.
func (s *Store) CheckedWanted(ctx context.Context, id int64, reason string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE wanted SET checked_at = ?, reason = ? WHERE id = ?`, unix(time.Now()), reason, id)
	return err
}

func (s *Store) SetCatalogue(ctx context.Context, id int64, c CatalogueHolding) error {
	_, err := s.db.ExecContext(ctx, `UPDATE wanted SET catalogue = ? WHERE id = ?`, c, id)
	return err
}

func (s *Store) HoldLossy(ctx context.Context, id int64, path, reason string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE wanted SET lossy_path = ?, checked_at = ?, reason = ? WHERE id = ?`, path, unix(time.Now()), reason, id)
	return err
}

func (s *Store) holdingMP3(ctx context.Context, key string) (Wanted, bool, error) {
	ws, err := s.ListWanted(ctx)
	if err != nil {
		return Wanted{}, false, err
	}
	for _, w := range ws {
		if w.key == key && w.LossyPath != "" {
			return w, true, nil
		}
	}
	return Wanted{}, false, nil
}

// GetWanted returns one wanted track. The list stays short, so it is read whole.
func (s *Store) GetWanted(ctx context.Context, id int64) (Wanted, error) {
	ws, err := s.ListWanted(ctx)
	if err != nil {
		return Wanted{}, err
	}
	for _, w := range ws {
		if w.ID == id {
			return w, nil
		}
	}
	return Wanted{}, ErrWantedNotFound
}
