package recs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jigsmiths/dredge/internal/source"
	"github.com/jigsmiths/dredge/internal/track"
)

// Mixes reads back the playlists dredge put together, for the job queue.
type Mixes struct{ DB *sql.DB }

func mixLink(id int64) string {
	return source.Ref{Service: source.Mix, Kind: source.Playlist, ID: strconv.FormatInt(id, 10)}.Canonical()
}

func (m Mixes) Mix(ctx context.Context, id string) (string, []track.Track, error) {
	var name string
	err := m.DB.QueryRowContext(ctx, `SELECT name FROM rec_mixes WHERE id = ?`, id).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, fmt.Errorf("mix %s: %w", id, ErrNotFound)
	}
	if err != nil {
		return "", nil, err
	}
	rows, err := m.DB.QueryContext(ctx, `SELECT title, artists, album, duration_ms, isrc, source_id
		FROM rec_mix_tracks WHERE mix_id = ? ORDER BY pos`, id)
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = rows.Close() }()
	var tracks []track.Track
	for rows.Next() {
		var t track.Track
		var artists string
		if err := rows.Scan(&t.Title, &artists, &t.Album, &t.DurationMS, &t.ISRC, &t.SourceID); err != nil {
			return "", nil, err
		}
		t.Artists = strings.Split(artists, "\n")
		tracks = append(tracks, t)
	}
	return name, tracks, rows.Err()
}

func (s store) saveMix(ctx context.Context, userID int64, name string, at time.Time, picks []pick) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `INSERT INTO rec_mixes (user_id, name, created_at) VALUES (?, ?, ?)`, userID, name, at.Unix())
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	for i, p := range picks {
		if _, err := tx.ExecContext(ctx, `INSERT INTO rec_mix_tracks (mix_id, pos, title, artists, album, duration_ms, isrc, source_id, artist_mbid)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, i, p.Title, strings.Join(p.Artists, "\n"), p.Album, p.DurationMS, p.ISRC, p.SourceID, p.artistMBID); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit()
}

// suggested returns every song dredge put in the user's mixes, and the
// artists it put in those made since the given time.
func (s store) suggested(ctx context.Context, userID int64, since time.Time) (songs, artists map[string]bool, err error) {
	rows, err := s.db.QueryContext(ctx, `SELECT t.title, t.artists, t.artist_mbid, m.created_at
		FROM rec_mix_tracks t JOIN rec_mixes m ON m.id = t.mix_id WHERE m.user_id = ?`, userID)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()
	songs, artists = map[string]bool{}, map[string]bool{}
	for rows.Next() {
		var title, names, mbid string
		var at int64
		if err := rows.Scan(&title, &names, &mbid, &at); err != nil {
			return nil, nil, err
		}
		songs[songKey(title, strings.Split(names, "\n"))] = true
		if at >= since.Unix() {
			artists[mbid] = true
		}
	}
	return songs, artists, rows.Err()
}

// mixMadeAt is when the mix behind a link was put together, and false for a
// link that is not one of dredge's mixes.
func (s store) mixMadeAt(ctx context.Context, link string) (time.Time, bool, error) {
	ref, err := source.Parse(link)
	if err != nil || ref.Service != source.Mix {
		return time.Time{}, false, nil
	}
	var at int64
	err = s.db.QueryRowContext(ctx, `SELECT created_at FROM rec_mixes WHERE id = ?`, ref.ID).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	return time.Unix(at, 0), true, nil
}
