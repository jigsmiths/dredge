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

func (s *Service) radar(ctx context.Context, u User, now time.Time) ([]pick, error) {
	fresh, err := s.opt.ListenBrainz.FreshReleases(ctx, u.ListenBrainzUser)
	if err != nil {
		return nil, err
	}
	fresh = slices.DeleteFunc(fresh, func(r listenbrainz.Release) bool { return !radarWants(r) })
	slices.SortStableFunc(fresh, func(a, b listenbrainz.Release) int { return b.Confidence - a.Confidence })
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
		artist := r.ArtistMBIDs[0]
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
