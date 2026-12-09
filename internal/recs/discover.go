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

const DiscoveryType = "weekly-discovery"

const (
	seedDays         = 30
	heardDays        = 90
	recentArtistDays = 28
	seedArtists      = 10
	mixSize          = 50
	choicesPerArtist = 5
	// MusicBrainz answers once a second, so this bounds a mix to a few minutes
	maxArtistLookups = 150
)

type Catalogue interface {
	ArtistTopTracks(ctx context.Context, artistMBID string) ([]track.Track, error)
	// ReleaseTracks returns a release's tracks, best known first.
	ReleaseTracks(ctx context.Context, releaseMBID string) ([]track.Track, error)
}

type Library interface {
	ByMeta(ctx context.Context, title string, artists []string) (string, bool, error)
}

type pick struct {
	track.Track
	artistMBID string
}

type heard struct {
	mbids, names map[string]bool
}

func (h heard) has(a listenbrainz.SimilarArtist) bool {
	return h.mbids[a.MBID] || h.names[track.NormArtist(a.Name)]
}

func songKey(title string, artists []string) string {
	if len(artists) == 0 {
		return track.NormTitle(title)
	}
	return track.NormTitle(title) + "\n" + track.NormArtist(artists[0])
}

func (s *Service) discover(ctx context.Context, u User, now time.Time) ([]pick, error) {
	listens, err := s.opt.ListenBrainz.Listens(ctx, u.ListenBrainzUser, now.AddDate(0, 0, -heardDays))
	if err != nil {
		return nil, err
	}
	seeds, played := mostPlayed(listens, now.AddDate(0, 0, -seedDays))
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
	return s.pickTracks(ctx, interleave(lists, played, recentArtists), suggested, weekRand(u.ListenBrainzUser, now))
}

func mostPlayed(listens []listenbrainz.Listen, seedSince time.Time) ([]string, heard) {
	h := heard{mbids: map[string]bool{}, names: map[string]bool{}}
	plays := map[string]int{}
	for _, l := range listens {
		for _, n := range l.Artists {
			h.names[track.NormArtist(n)] = true
		}
		for _, id := range l.ArtistMBIDs {
			h.mbids[id] = true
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
	return seeds[:min(len(seeds), seedArtists)], h
}

// interleave takes each list's next artist in turn, so no one seed fills the
// mix, and puts the recently suggested artists after all the others.
func interleave(lists [][]listenbrainz.SimilarArtist, played heard, recentArtists map[string]bool) []string {
	var fresh, recent []string
	taken := map[string]bool{}
	for rank := 0; ; rank++ {
		more := false
		for _, l := range lists {
			if rank >= len(l) {
				continue
			}
			more = true
			a := l[rank]
			if taken[a.MBID] || played.has(a) {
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
			return append(fresh, recent...)
		}
	}
}

func (s *Service) pickTracks(ctx context.Context, artists []string, suggested map[string]bool, rng *rand.Rand) ([]pick, error) {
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
	for i, id := range artists {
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

func pickFrom(top []track.Track, known func(track.Track) bool, rng *rand.Rand) (track.Track, bool) {
	var choices []track.Track
	titles := map[string]bool{}
	for _, t := range top {
		if len(choices) == choicesPerArtist {
			break
		}
		if t.Title == "" || len(t.Artists) == 0 || t.DurationMS <= 0 || titles[track.NormTitle(t.Title)] ||
			track.IsOtherVersion(t.Title) || known(t) {
			continue
		}
		titles[track.NormTitle(t.Title)] = true
		choices = append(choices, t)
	}
	if len(choices) == 0 {
		return track.Track{}, false
	}
	return choices[rankWeighted(len(choices), rng)], true
}

// rankWeighted draws an index below n, giving index i a weight of n-i.
func rankWeighted(n int, rng *rand.Rand) int {
	draw := rng.IntN(n * (n + 1) / 2)
	for i := range n {
		if draw -= n - i; draw < 0 {
			return i
		}
	}
	return n - 1
}

func weekOf(now time.Time) time.Time {
	now = now.UTC()
	return now.AddDate(0, 0, -((int(now.Weekday()) + 6) % 7))
}

func inTheSameWeek(a, b time.Time) bool {
	return weekOf(a).Format(time.DateOnly) == weekOf(b).Format(time.DateOnly)
}

func weekRand(lbUser string, now time.Time) *rand.Rand {
	h := fnv.New64a()
	_, _ = h.Write([]byte(lbUser + "\n" + weekOf(now).Format(time.DateOnly)))
	seed := h.Sum64()
	return rand.New(rand.NewPCG(seed, ^seed))
}

func mixName(title, lbUser string, now time.Time) string {
	return title + " for " + lbUser + ", week of " + weekOf(now).Format("2006-01-02 Mon")
}

type mixChoice struct {
	link, name string
}

func (s *Service) latestMix(ctx context.Context, u User, patch string, cur Current, now time.Time, rebuild bool) (mixChoice, bool, error) {
	if cur.Playlist != "" && !rebuild {
		made, ok, err := s.st.mixMadeAt(ctx, cur.Playlist)
		if err != nil {
			return mixChoice{}, false, err
		}
		if ok && inTheSameWeek(made, now) {
			return mixChoice{cur.Playlist, cur.Name}, true, nil
		}
	}
	build, title := s.discover, "Weekly Discovery"
	if patch == RadarType {
		build, title = s.radar, "Release Radar"
	}
	picks, err := build(ctx, u, now)
	if err != nil || len(picks) == 0 {
		return mixChoice{}, false, err
	}
	name := mixName(title, u.ListenBrainzUser, now)
	if rebuild {
		name += ", rebuilt " + now.UTC().Format("Mon 15:04")
	}
	id, err := s.st.saveMix(ctx, u.ID, name, now, picks)
	if err != nil {
		return mixChoice{}, false, err
	}
	return mixChoice{mixLink(id), name}, true, nil
}
