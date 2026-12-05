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

const (
	checkedAt         = "checked_at"
	retryAfterFailure = 30 * time.Minute
	rerunFailedEvery  = 24 * time.Hour
)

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

func (s *Service) Checked(ctx context.Context) time.Time {
	v, _ := s.st.meta(ctx, checkedAt)
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

func (s *Service) CheckNow() {
	s.mu.Lock()
	s.force = true
	s.mu.Unlock()
	s.Kick()
}

func (s *Service) pollDue(ctx context.Context, now time.Time) bool {
	s.mu.Lock()
	force, retryAt := s.force, s.retryAt
	s.mu.Unlock()
	if force || !retryAt.IsZero() && !now.Before(retryAt) {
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

func (s *Service) Poll(ctx context.Context) error {
	s.mu.Lock()
	s.force = false
	s.mu.Unlock()
	users, err := s.st.users(ctx)
	if err != nil {
		return err
	}
	currents, err := s.st.currents(ctx)
	if err != nil {
		return err
	}
	var errs []error
	var retryAt time.Time
	for _, u := range users {
		var lists []listenbrainz.Summary
		if slices.ContainsFunc(u.Follow, func(p string) bool { return p != DiscoveryType }) {
			if lists, err = s.opt.ListenBrainz.CreatedFor(ctx, u.ListenBrainzUser); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", u.ListenBrainzUser, err))
				retryAt = time.Now().Add(retryAfterFailure)
				continue
			}
		}
		for _, patch := range u.Follow {
			var cur Current
			if i := slices.IndexFunc(currents, func(c Current) bool { return c.UserID == u.ID && c.Patch == patch }); i >= 0 {
				cur = currents[i]
			}
			var link, name string
			if patch == DiscoveryType {
				mix, found, err := s.latestMix(ctx, u, cur, s.now())
				if err != nil {
					errs = append(errs, fmt.Errorf("%s, %s: %w", u.ListenBrainzUser, patch, err))
					retryAt = time.Now().Add(retryAfterFailure)
					continue
				}
				if !found {
					slog.Info("nothing to discover: no listens with known artists lately", "user", u.NavidromeUser)
					continue
				}
				link, name = mix.link, mix.name
			} else {
				newest, ok := newestOf(lists, patch)
				if !ok {
					continue
				}
				link, name = listenbrainz.URL(newest.ID), newest.Name
			}
			isCurrent := cur.Playlist == link
			if isCurrent && !s.neverGotItsTracks(ctx, link) {
				if retried, err := s.opt.Jobs.RetryFailedTracks(ctx, link, rerunFailedEvery); err != nil {
					errs = append(errs, fmt.Errorf("%s, %s: %w", u.ListenBrainzUser, patch, err))
				} else if retried {
					slog.Info("recommendation playlist runs again for the tracks that failed", "user", u.NavidromeUser, "type", patch)
				}
				continue
			}
			if _, _, err := s.opt.Jobs.SubmitRecommendation(ctx, link); err != nil {
				errs = append(errs, fmt.Errorf("%s, %s: %w", u.ListenBrainzUser, patch, err))
				continue
			}
			if isCurrent {
				continue
			}
			if err := s.st.setCurrent(ctx, u.ID, patch, link, name); err != nil {
				errs = append(errs, err)
				continue
			}
			slog.Info("new recommendation playlist", "user", u.NavidromeUser, "type", patch, "name", name)
		}
	}
	s.mu.Lock()
	s.retryAt = retryAt
	s.songIDByPath = map[string]string{}
	s.mu.Unlock()
	if err := s.st.setMeta(ctx, checkedAt, strconv.FormatInt(time.Now().Unix(), 10)); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (s *Service) neverGotItsTracks(ctx context.Context, playlist string) bool {
	members, err := s.opt.Jobs.Members(ctx, playlist)
	return err == nil && len(members) == 0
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
