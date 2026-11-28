package recs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"time"

	"github.com/jigsmiths/dredge/internal/listenbrainz"
)

const checkedAt = "checked_at"

func (s store) meta(ctx context.Context, key string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM rec_settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (s store) setMeta(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO rec_settings (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// Checked is when ListenBrainz was last asked for new playlists; zero if never.
func (s *Service) Checked(ctx context.Context) time.Time {
	v, _ := s.st.meta(ctx, checkedAt)
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

// CheckNow has the next round ask ListenBrainz whatever the interval says.
func (s *Service) CheckNow() {
	s.mu.Lock()
	s.force = true
	s.mu.Unlock()
	s.Kick()
}

func (s *Service) pollDue(ctx context.Context, now time.Time) bool {
	s.mu.Lock()
	force := s.force
	s.mu.Unlock()
	if force {
		return true
	}
	every := 6 * time.Hour
	if set, err := s.st.settings(ctx); err == nil {
		if d, err := time.ParseDuration(set.CheckInterval); err == nil {
			every = d
		}
	}
	last := s.Checked(ctx)
	return last.IsZero() || now.Sub(last) >= every
}

// Poll asks ListenBrainz for each user's newest playlist of every type they
// follow. A new one becomes the user's current playlist and is queued as a
// recommendation job.
func (s *Service) Poll(ctx context.Context) error {
	users, err := s.st.users(ctx)
	if err != nil {
		return err
	}
	currents, err := s.st.currents(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, u := range users {
		lists, err := s.opt.ListenBrainz.CreatedFor(ctx, u.ListenBrainzUser)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", u.ListenBrainzUser, err))
			continue
		}
		for _, patch := range u.Follow {
			newest, ok := newestOf(lists, patch)
			if !ok {
				continue
			}
			link := listenbrainz.URL(newest.ID)
			isCurrent := slices.ContainsFunc(currents, func(c Current) bool {
				return c.UserID == u.ID && c.Patch == patch && c.Playlist == link
			})
			if isCurrent {
				// a job that failed, or ran as someone's own, left the playlist without tracks
				if ms, err := s.opt.Jobs.Members(ctx, link); err != nil || len(ms) > 0 {
					continue
				}
			}
			if _, _, err := s.opt.Jobs.SubmitRecommendation(ctx, link); err != nil {
				errs = append(errs, fmt.Errorf("%s, %s: %w", u.ListenBrainzUser, patch, err))
				continue
			}
			if isCurrent {
				continue
			}
			if err := s.st.setCurrent(ctx, u.ID, patch, link, newest.Name); err != nil {
				errs = append(errs, err)
				continue
			}
			slog.Info("new recommendation playlist", "user", u.NavidromeUser, "type", patch, "name", newest.Name)
		}
	}
	s.mu.Lock()
	s.force = false
	s.mu.Unlock()
	if err := s.st.setMeta(ctx, checkedAt, strconv.FormatInt(time.Now().Unix(), 10)); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func newestOf(lists []listenbrainz.Summary, patch string) (listenbrainz.Summary, bool) {
	var best listenbrainz.Summary
	found := false
	for _, l := range lists {
		if l.Patch == patch && (!found || l.Date.After(best.Date)) {
			best, found = l, true
		}
	}
	return best, found
}
