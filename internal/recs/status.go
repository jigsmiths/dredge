package recs

import (
	"context"
	"time"
)

type UserStatus struct {
	User
	Playlists []Current `json:"playlists"`
}

type Status struct {
	Ready     string       `json:"ready"`
	On        bool         `json:"on"`
	CheckedAt *time.Time   `json:"checked_at,omitempty"`
	DryRun    bool         `json:"dry_run"`
	GraceDays int          `json:"grace_days"`
	Users     []UserStatus `json:"users"`

	Provisional int   `json:"provisional"`
	Kept        int   `json:"kept"`
	Trash       int   `json:"trash"`
	Due         []Due `json:"due"`

	Unindexed int `json:"unindexed"`
}

const maxDue = 50

func (s *Service) Status(ctx context.Context) (Status, error) {
	set, err := s.st.settings(ctx)
	if err != nil {
		return Status{}, err
	}
	users, err := s.st.users(ctx)
	if err != nil {
		return Status{}, err
	}
	currents, err := s.followedCurrents(ctx, users)
	if err != nil {
		return Status{}, err
	}
	out := Status{Ready: s.Ready(), DryRun: set.DryRun, GraceDays: set.GraceDays, Users: []UserStatus{}}
	out.On = out.Ready == "" && len(users) > 0
	s.mu.Lock()
	out.Unindexed = s.unindexed
	s.mu.Unlock()
	if t := s.Checked(ctx); !t.IsZero() {
		out.CheckedAt = &t
	}
	for _, u := range users {
		us := UserStatus{User: u, Playlists: []Current{}}
		for _, c := range currents {
			if c.UserID == u.ID {
				us.Playlists = append(us.Playlists, c)
			}
		}
		out.Users = append(out.Users, us)
	}

	rows, err := s.opt.Jobs.ListProvisional(ctx)
	if err != nil {
		return Status{}, err
	}
	for _, p := range rows {
		if p.KeptAt != nil {
			out.Kept++
		} else {
			out.Provisional++
		}
	}
	if err := s.st.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM rec_trash`).Scan(&out.Trash); err != nil {
		return Status{}, err
	}
	if out.Due, err = s.Due(ctx); err != nil {
		return Status{}, err
	}
	if len(out.Due) > maxDue {
		out.Due = out.Due[:maxDue]
	}
	return out, nil
}
