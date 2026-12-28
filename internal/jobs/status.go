package jobs

import (
	"context"
	"slices"
	"strings"

	"github.com/jigsmiths/dredge/internal/track"
)

type SearchState string

const (
	StateNew         SearchState = "new"
	StateHave        SearchState = "have"
	StateDownloaded  SearchState = "downloaded"
	StateDownloading SearchState = "downloading"
	StateQueued      SearchState = "queued"
	StateWanted      SearchState = "wanted"
)

type SearchHit struct {
	ISRC    string
	Title   string
	Artists []string
}

type SearchStatus struct {
	State SearchState `json:"status"`
	JobID int64       `json:"job_id,omitempty"`
}

type jobTrack struct {
	job       int64
	jobStatus Status
	status    TrackStatus
}

func (m *Manager) Statuses(ctx context.Context, ls []SearchHit) ([]SearchStatus, error) {
	byISRC, err := m.jobTracks(ctx, ls)
	if err != nil {
		return nil, err
	}
	wanted, err := m.ListWanted(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]SearchStatus, len(ls))
	for i, l := range ls {
		if out[i], err = m.status(ctx, l, byISRC[strings.ToUpper(l.ISRC)], wanted); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (m *Manager) status(ctx context.Context, l SearchHit, jts []jobTrack, wanted []Wanted) (SearchStatus, error) {
	have, err := m.inLibrary(ctx, l)
	if err != nil {
		return SearchStatus{}, err
	}
	if have {
		for _, jt := range jts {
			if jt.status == TrackDone || jt.status == TrackHave {
				return SearchStatus{State: StateDownloaded, JobID: jt.job}, nil
			}
		}
		return SearchStatus{State: StateHave}, nil
	}
	for _, jt := range jts {
		if !slices.Contains([]Status{Queued, Resolving, Running}, jt.jobStatus) {
			continue
		}
		switch jt.status {
		case TrackDownloading:
			return SearchStatus{State: StateDownloading, JobID: jt.job}, nil
		case TrackPending:
			return SearchStatus{State: StateQueued, JobID: jt.job}, nil
		}
	}
	if slices.ContainsFunc(wanted, func(w Wanted) bool { return sameSong(l, w) }) {
		return SearchStatus{State: StateWanted}, nil
	}
	return SearchStatus{State: StateNew}, nil
}

func (m *Manager) inLibrary(ctx context.Context, l SearchHit) (bool, error) {
	if l.ISRC != "" {
		if _, ok, err := m.deps.Library.ByISRC(ctx, l.ISRC); err != nil || ok {
			return ok, err
		}
	}
	_, ok, err := m.deps.Library.ByMeta(ctx, l.Title, l.Artists)
	return ok, err
}

func sameSong(l SearchHit, w Wanted) bool {
	if l.ISRC != "" && strings.EqualFold(l.ISRC, w.ISRC) {
		return true
	}
	if track.NormTitle(l.Title) != track.NormTitle(w.Title) {
		return false
	}
	theirs := track.NormArtists(w.Artists)
	return slices.ContainsFunc(track.NormArtists(l.Artists), func(a string) bool { return slices.Contains(theirs, a) })
}

func (m *Manager) jobTracks(ctx context.Context, ls []SearchHit) (map[string][]jobTrack, error) {
	var isrcs []any
	for _, l := range ls {
		if l.ISRC != "" {
			isrcs = append(isrcs, strings.ToUpper(l.ISRC))
		}
	}
	out := map[string][]jobTrack{}
	if len(isrcs) == 0 {
		return out, nil
	}
	rows, err := m.db.QueryContext(ctx, `SELECT t.isrc, t.job_id, j.status, t.status FROM job_tracks t
		JOIN jobs j ON j.id = t.job_id
		WHERE t.isrc IN (?`+strings.Repeat(", ?", len(isrcs)-1)+`)
		ORDER BY t.job_id DESC`, isrcs...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var isrc string
		var jt jobTrack
		if err := rows.Scan(&isrc, &jt.job, &jt.jobStatus, &jt.status); err != nil {
			return nil, err
		}
		out[isrc] = append(out[isrc], jt)
	}
	return out, rows.Err()
}
