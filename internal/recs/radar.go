package recs

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/jigsmiths/dredge/internal/listenbrainz"
	"github.com/jigsmiths/dredge/internal/track"
)

const RadarType = "release-radar"

const (
	radarPerPlayedArtist  = 2
	radarPerSimilarArtist = 1
	radarSeedArtists      = 25
	// MusicBrainz answers once a second, so this bounds a radar to a minute or two
	maxReleaseLookups = 80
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

type radarRelease struct {
	listenbrainz.Release
	artist      string
	artistLimit int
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

func (s *Service) radarReleases(ctx context.Context, u User, now time.Time) ([]radarRelease, error) {
	listens, err := s.opt.ListenBrainz.Listens(ctx, u.ListenBrainzUser, now.AddDate(0, 0, -heardDays))
	if err != nil {
		return nil, err
	}
	plays := map[string]int{}
	played := heard{mbids: map[string]bool{}, names: map[string]bool{}}
	for _, l := range listens {
		for _, n := range l.Artists {
			played.names[track.NormArtist(n)] = true
		}
		for _, id := range l.ArtistMBIDs {
			played.mbids[id] = true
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
	byPlayed, others := releasesByPlayedArtistsMostPlayedFirst(all, plays)
	bySimilar, err := s.releasesBySimilarArtists(ctx, others, plays, played)
	return append(byPlayed, bySimilar...), err
}

func releasesByPlayedArtistsMostPlayedFirst(all []listenbrainz.Release, plays map[string]int) (byPlayed []radarRelease, others []listenbrainz.Release) {
	releasePlays := map[string]int{}
	for _, r := range all {
		if !radarWants(r) {
			continue
		}
		p := radarRelease{Release: r, artistLimit: radarPerPlayedArtist}
		for _, id := range r.ArtistMBIDs {
			if plays[id] > releasePlays[r.MBID] {
				p.artist, releasePlays[r.MBID] = id, plays[id]
			}
		}
		if p.artist == "" {
			others = append(others, r)
			continue
		}
		byPlayed = append(byPlayed, p)
	}
	slices.SortStableFunc(byPlayed, func(a, b radarRelease) int { return releasePlays[b.MBID] - releasePlays[a.MBID] })
	return byPlayed, others
}

func (s *Service) releasesBySimilarArtists(ctx context.Context, others []listenbrainz.Release, plays map[string]int, played heard) ([]radarRelease, error) {
	byArtist := map[string][]listenbrainz.Release{}
	for _, r := range others {
		for _, id := range r.ArtistMBIDs {
			byArtist[id] = append(byArtist[id], r)
		}
	}
	seeds := make([]string, 0, len(plays))
	for id := range plays {
		seeds = append(seeds, id)
	}
	slices.SortFunc(seeds, func(a, b string) int { return cmp.Or(plays[b]-plays[a], cmp.Compare(a, b)) })
	seeds = seeds[:min(len(seeds), radarSeedArtists)]
	lists := make([][]listenbrainz.SimilarArtist, len(seeds))
	for i, id := range seeds {
		var err error
		if lists[i], err = s.opt.ListenBrainz.SimilarArtists(ctx, id); err != nil {
			return nil, err
		}
	}
	var out []radarRelease
	listed := map[string]bool{}
	for _, artist := range interleave(lists, played, nil) {
		for _, r := range byArtist[artist] {
			if !listed[r.MBID] {
				listed[r.MBID] = true
				out = append(out, radarRelease{Release: r, artist: artist, artistLimit: radarPerSimilarArtist})
			}
		}
	}
	return out, nil
}

func (s *Service) radar(ctx context.Context, u User, now time.Time) ([]pick, error) {
	fresh, err := s.radarReleases(ctx, u, now)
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
		if perArtist[artist] == r.artistLimit {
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
