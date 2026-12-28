package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/jigsmiths/dredge/internal/genius"
	"github.com/jigsmiths/dredge/internal/match"
	"github.com/jigsmiths/dredge/internal/resolve"
	"github.com/jigsmiths/dredge/internal/source"
	"github.com/jigsmiths/dredge/internal/track"
)

const searchLimit = 15

// searchCommand lists the downloadable recordings for a query. With --get N it
// downloads result N, so the choice is always the user's.
func searchCommand(ctx context.Context, e *env, args []string) error {
	o, err := parseFlags("search", e, args)
	if err != nil {
		return err
	}
	q := strings.TrimSpace(strings.Join(o.args, " "))
	if q == "" {
		return usageError{"expected something to search for"}
	}
	d, err := e.open(&o.cfg)
	if err != nil {
		return err
	}
	defer d.close()

	res, err := find(ctx, d, q, o.lyrics)
	if err != nil {
		return err
	}
	hits := res.Hits
	if len(hits) == 0 {
		say(e.out, "no downloadable matches\n")
		sayNotInCatalogue(e, res.NotInCatalogue)
		return nil
	}
	for i, h := range hits {
		c := h.Candidate
		say(e.out, "%2d  %s - %s  (%s)  [%s]", i+1, strings.Join(c.Artists, ", "), c.Title, clock(c.DurationMS), c.ISRC)
		if h.Via != "" {
			say(e.out, "  via %q", h.Via)
		}
		say(e.out, "\n")
	}
	sayNotInCatalogue(e, res.NotInCatalogue)
	if o.pick == 0 {
		say(e.out, "download one with the same words and --get N\n")
		return nil
	}
	if o.pick < 1 || o.pick > len(hits) {
		return usageError{fmt.Sprintf("--get %d is not in the list of %d", o.pick, len(hits))}
	}

	if err := requireMusicDir(o.cfg.MusicDir); err != nil {
		return err
	}
	if !o.noScan {
		if err := scanLibrary(ctx, e, d, o); err != nil {
			return err
		}
	}
	c := hits[o.pick-1].Candidate
	t := track.Track{Title: c.Title, Artists: c.Artists, ISRC: c.ISRC, DurationMS: c.DurationMS}
	t, err = resolve.Enrich(ctx, t, d.details)
	if err != nil {
		say(e.err, "no album details (%v); tagging from the search result alone\n", err)
	}
	it, err := resolve.Direct(ctx, t, d.index)
	if err != nil {
		return err
	}
	s := &session{
		d: d, o: o, layout: o.layout(), items: []resolve.Item{it},
		col: &source.Collection{Kind: source.Track, Name: c.Title, Tracks: []track.Track{t}},
	}
	s.list(e)
	return s.get(ctx, e)
}

func find(ctx context.Context, d *deps, q string, byLyrics bool) (resolve.LyricResult, error) {
	if byLyrics {
		return resolve.ByLyrics(ctx, d.lyrics, d.search, q)
	}
	cands, err := d.search.Search(ctx, q, searchLimit)
	if err != nil {
		return resolve.LyricResult{}, err
	}
	var res resolve.LyricResult
	for _, c := range match.Distinct(cands) {
		res.Hits = append(res.Hits, resolve.LyricHit{Candidate: c})
	}
	return res, nil
}

func sayNotInCatalogue(e *env, songs []genius.Song) {
	for _, s := range songs {
		say(e.out, "not in the catalogue: %s - %s (want it from the web page)\n", s.Artist, s.Title)
	}
}

func clock(ms int) string { return fmt.Sprintf("%d:%02d", ms/60000, ms/1000%60) }
