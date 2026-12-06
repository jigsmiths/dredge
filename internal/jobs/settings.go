package jobs

import (
	"context"
	"errors"
	"strconv"
	"time"
)

type WantSettings struct {
	Scheduled     bool   `json:"scheduled"`
	CheckInterval string `json:"check_interval"`
}

var ErrBadWantInterval = errors.New("check_interval must be a duration of at least 5m, such as 6h")

const (
	minWantInterval     = 5 * time.Minute
	defaultWantInterval = 24 * time.Hour
	wantIntervalKey     = "want_interval"
	wantScheduledKey    = "want_scheduled"
)

func (m *Manager) WantSettings(ctx context.Context) (WantSettings, error) {
	every, scheduled, err := m.wantSchedule(ctx)
	return WantSettings{Scheduled: scheduled, CheckInterval: every.String()}, err
}

func (m *Manager) SaveWantSettings(ctx context.Context, in WantSettings) error {
	every, err := time.ParseDuration(in.CheckInterval)
	if err != nil || every < minWantInterval {
		return ErrBadWantInterval
	}
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for k, v := range map[string]string{wantIntervalKey: every.String(), wantScheduledKey: strconv.FormatBool(in.Scheduled)} {
		if _, err := tx.ExecContext(ctx, `INSERT INTO job_settings (key, value) VALUES (?, ?)
			ON CONFLICT (key) DO UPDATE SET value = excluded.value`, k, v); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (m *Manager) wantSchedule(ctx context.Context) (every time.Duration, scheduled bool, err error) {
	every, scheduled = m.deps.WantEvery, m.deps.WantEvery > 0
	if !scheduled {
		every = defaultWantInterval
	}
	rows, err := m.db.QueryContext(ctx, `SELECT key, value FROM job_settings WHERE key IN (?, ?)`, wantIntervalKey, wantScheduledKey)
	if err != nil {
		return 0, false, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return 0, false, err
		}
		switch k {
		case wantIntervalKey:
			if d, err := time.ParseDuration(v); err == nil {
				every = d
			}
		case wantScheduledKey:
			scheduled = v == "true"
		}
	}
	return every, scheduled, rows.Err()
}
