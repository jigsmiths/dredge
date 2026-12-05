package recs

import (
	"cmp"
	"context"
	"hash/fnv"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/jigsmiths/dredge/internal/listenbrainz"
	"github.com/jigsmiths/dredge/internal/track"
)

// DiscoveryType is the playlist dredge puts together itself each week, from
// artists like the ones a user plays.
const DiscoveryType = "weekly-discovery"

const (
	seedDays         = 30
	heardDays        = 90
	recentArtistDays = 28
	seedArtists      = 10
	mixSize          = 50
	// a pick comes from an artist's second to fifth best known tracks
	pickPool = 4
	mixEvery = 7 * 24 * time.Hour
	// MusicBrainz answers once a second, so this bounds a mix to a few minutes
	maxArtistLookups = 150
)

// Catalogue finds an artist's best known tracks, best known first, with their
// lengths.
type Catalogue interface {
	ArtistTopTracks(ctx context.Context, artistMBID string) ([]track.Track, error)
}

// Library finds a file the library already has.
type Library interface {
	ByMeta(ctx context.Context, title string, artists []string) (string, bool, error)
}

type pick struct {
	track.Track
	artistMBID string
}

func songKey(title string, artists []string) string {
	if len(artists) == 0 {
		return track.NormTitle(title)
	}
	return track.NormTitle(title) + "\n" + track.NormArtist(artists[0])
}

// discover picks one track each from artists similar to the ones the user
// played in the last 30 days, leaving out every artist they played in the
// last 90 and every track dredge suggested before or the library has.
func (s *Service) discover(ctx context.Context, u User, now time.Time) ([]pick, error) {
	listens, err := s.opt.ListenBrainz.Listens(ctx, u.ListenBrainzUser, now.AddDate(0, 0, -heardDays))
	if err != nil {
		return nil, err
	}
	heardMBIDs, heardNames := map[string]bool{}, map[string]bool{}
	plays := map[string]int{}
	seedSince := now.AddDate(0, 0, -seedDays)
	for _, l := range listens {
		for _, n := range l.Artists {
			heardNames[track.NormArtist(n)] = true
		}
		for _, id := range l.ArtistMBIDs {
			heardMBIDs[id] = true
			if !l.At.Before(seedSince) {
				plays[id]++
			}
		}
	}
	seeds := make([]string, 0, len(plays))
	for id := range plays {
		seeds = append(seeds, id)
	}
	slices.SortFunc(seeds, func(a, b string) int { return cmp.Or(plays[b]-plays[a], cmp.Compare(a, b)) })
	seeds = seeds[:min(len(seeds), seedArtists)]

	lists := make([][]listenbrainz.SimilarArtist, len(seeds))
	for i, id := range seeds {
		if lists[i], err = s.opt.ListenBrainz.SimilarArtists(ctx, id); err != nil {
			return nil, err
		}
	}
	suggested, recentArtists, err := s.st.suggested(ctx, u.ID, now.AddDate(0, 0, -recentArtistDays))
	if err != nil {
		return nil, err
	}
	// take each seed's next most similar artist in turn, so no one seed fills
	// the mix, and artists suggested lately only after all the others
	var fresh, recent []string
	taken := map[string]bool{}
	for i := 0; ; i++ {
		more := false
		for _, l := range lists {
			if i >= len(l) {
				continue
			}
			more = true
			a := l[i]
			if taken[a.MBID] || heardMBIDs[a.MBID] || heardNames[track.NormArtist(a.Name)] {
				continue
			}
			taken[a.MBID] = true
			if recentArtists[a.MBID] {
				recent = append(recent, a.MBID)
			} else {
				fresh = append(fresh, a.MBID)
			}
		}
		if !more {
			break
		}
	}

	rng := weekRand(u.ListenBrainzUser, now)
	var out []pick
	var ownedErr error
	known := func(t track.Track) bool {
		if suggested[songKey(t.Title, t.Artists)] {
			return true
		}
		if s.opt.Library == nil {
			return false
		}
		_, ok, err := s.opt.Library.ByMeta(ctx, t.Title, t.Artists)
		if err != nil && ownedErr == nil {
			ownedErr = err
		}
		return ok || err != nil
	}
	for i, id := range append(fresh, recent...) {
		if len(out) == mixSize || i == maxArtistLookups {
			break
		}
		top, err := s.opt.Catalogue.ArtistTopTracks(ctx, id)
		if err != nil {
			return nil, err
		}
		t, ok := pickFrom(top, known, rng)
		if ownedErr != nil {
			return nil, ownedErr
		}
		if ok {
			suggested[songKey(t.Title, t.Artists)] = true
			out = append(out, pick{t, id})
		}
	}
	return out, nil
}

// pickFrom draws one of the artist's second to fifth best known tracks,
// leaning to the better known, from the ones that are the song as first
// released and not yet known to the listener.
func pickFrom(top []track.Track, known func(track.Track) bool, rng *rand.Rand) (track.Track, bool) {
	if len(top) == 0 {
		return track.Track{}, false
	}
	hit := track.NormTitle(top[0].Title)
	var pool []track.Track
	for _, t := range top[1:] {
		if len(pool) == pickPool {
			break
		}
		if t.Title == "" || len(t.Artists) == 0 || t.DurationMS <= 0 || track.NormTitle(t.Title) == hit ||
			track.IsOtherVersion(t.Title) || known(t) {
			continue
		}
		pool = append(pool, t)
	}
	if len(pool) == 0 {
		return track.Track{}, false
	}
	// weights n, n-1, ... 1
	n := rng.IntN(len(pool) * (len(pool) + 1) / 2)
	for i, t := range pool {
		if n -= len(pool) - i; n < 0 {
			return t, true
		}
	}
	return pool[len(pool)-1], true
}

func weekOf(now time.Time) time.Time {
	return now.AddDate(0, 0, -((int(now.Weekday()) + 6) % 7))
}

// weekRand draws the same for a listener all week, and differently for
// another listener or week.
func weekRand(lbUser string, now time.Time) *rand.Rand {
	h := fnv.New64a()
	_, _ = h.Write([]byte(lbUser + "\n" + weekOf(now).Format(time.DateOnly)))
	seed := h.Sum64()
	return rand.New(rand.NewPCG(seed, ^seed))
}

func mixName(lbUser string, now time.Time) string {
	return "Weekly Discovery for " + lbUser + ", week of " + weekOf(now).Format("2006-01-02 Mon")
}

// latestMix returns the user's mix of this week, putting a new one together
// when the current one is a week old. link is empty when there was nothing to
// put in one.
func (s *Service) latestMix(ctx context.Context, u User, cur Current, now time.Time) (link, name string, err error) {
	if cur.Playlist != "" {
		made, ok, err := s.st.mixMadeAt(ctx, cur.Playlist)
		if err != nil {
			return "", "", err
		}
		if ok && now.Sub(made) < mixEvery {
			return cur.Playlist, cur.Name, nil
		}
	}
	picks, err := s.discover(ctx, u, now)
	if err != nil || len(picks) == 0 {
		return "", "", err
	}
	name = mixName(u.ListenBrainzUser, now)
	id, err := s.st.saveMix(ctx, u.ID, name, now, picks)
	if err != nil {
		return "", "", err
	}
	return mixLink(id), name, nil
}
