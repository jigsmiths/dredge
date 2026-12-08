package recs

import (
	"context"
	"slices"
	"time"

	"github.com/jigsmiths/dredge/internal/listenbrainz"
	"github.com/jigsmiths/dredge/internal/track"
)

const RadarType = "release-radar"

const (
	radarPerArtist = 2
	// MusicBrainz answers once a second, so this bounds a radar to about a minute
	maxReleaseLookups = 60
)

// radarWants leaves out compilations, live sets, remixes and the like, which
// ListenBrainz marks with a secondary type or only in the name.
func radarWants(r listenbrainz.Release) bool {
	switch r.PrimaryType {
	case "Album", "EP", "Single":
		return r.SecondaryType == "" && len(r.ArtistMBIDs) > 0 && !track.IsOtherVersion(r.Name)
	}
	return false
}

type playedRelease struct {
	listenbrainz.Release
	artist string
	plays  int
}

func (s *Service) freshReleasesOfThisCheck(ctx context.Context) ([]listenbrainz.Release, error) {
	s.mu.Lock()
	fresh, loaded := s.fresh, s.freshLoaded
	s.mu.Unlock()
	if loaded {
		return fresh, nil
	}
	fresh, err := s.opt.ListenBrainz.FreshReleases(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.fresh, s.freshLoaded = fresh, true
	s.mu.Unlock()
	return fresh, nil
}

func (s *Service) playedReleases(ctx context.Context, u User, now time.Time) ([]playedRelease, error) {
	listens, err := s.opt.ListenBrainz.Listens(ctx, u.ListenBrainzUser, now.AddDate(0, 0, -heardDays))
	if err != nil {
		return nil, err
	}
	plays := map[string]int{}
	for _, l := range listens {
		for _, id := range l.ArtistMBIDs {
			plays[id]++
		}
	}
	if len(plays) == 0 {
		return nil, nil
	}
	all, err := s.freshReleasesOfThisCheck(ctx)
	if err != nil {
		return nil, err
	}
	var out []playedRelease
	for _, r := range all {
		if !radarWants(r) {
			continue
		}
		p := playedRelease{Release: r}
		for _, id := range r.ArtistMBIDs {
			if plays[id] > p.plays {
				p.artist, p.plays = id, plays[id]
			}
		}
		if p.plays > 0 {
			out = append(out, p)
		}
	}
	slices.SortStableFunc(out, func(a, b playedRelease) int { return b.plays - a.plays })
	return out, nil
}

func (s *Service) radar(ctx context.Context, u User, now time.Time) ([]pick, error) {
	fresh, err := s.playedReleases(ctx, u, now)
	if err != nil {
		return nil, err
	}
	suggested, _, err := s.st.suggested(ctx, u.ID, now)
	if err != nil {
		return nil, err
	}
	var out []pick
	perArtist := map[string]int{}
	lookups := 0
	for _, r := range fresh {
		if len(out) == mixSize || lookups == maxReleaseLookups {
			break
		}
		artist := r.artist
		if perArtist[artist] == radarPerArtist {
			continue
		}
		lookups++
		tracks, err := s.opt.Catalogue.ReleaseTracks(ctx, r.MBID)
		if err != nil {
			return nil, err
		}
		t, ok, err := s.firstNew(ctx, tracks, suggested)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		suggested[songKey(t.Title, t.Artists)] = true
		perArtist[artist]++
		out = append(out, pick{t, artist})
	}
	return out, nil
}

func (s *Service) firstNew(ctx context.Context, tracks []track.Track, suggested map[string]bool) (track.Track, bool, error) {
	for _, t := range tracks {
		if t.Title == "" || len(t.Artists) == 0 || t.DurationMS <= 0 || track.IsOtherVersion(t.Title) || suggested[songKey(t.Title, t.Artists)] {
			continue
		}
		if s.opt.Library != nil {
			_, owned, err := s.opt.Library.ByMeta(ctx, t.Title, t.Artists)
			if err != nil {
				return track.Track{}, false, err
			}
			if owned {
				continue
			}
		}
		return t, true, nil
	}
	return track.Track{}, false, nil
}
