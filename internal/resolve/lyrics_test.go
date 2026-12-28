package resolve

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jigsmiths/dredge/internal/genius"
	"github.com/jigsmiths/dredge/internal/match"
)

type fakeFinder struct {
	songs []genius.Song
	err   error
}

func (f fakeFinder) Find(context.Context, string, int) ([]genius.Song, error) { return f.songs, f.err }

type querySearcher map[string][]match.Candidate

func (q querySearcher) Search(_ context.Context, query string, _ int) ([]match.Candidate, error) {
	return q[query], nil
}

func TestByLyricsSearchesEachSongAndDropsRepeats(t *testing.T) {
	f := fakeFinder{songs: []genius.Song{{Title: "Song A", Artist: "X"}, {Title: "Song B", Artist: "Y"}}}
	s := querySearcher{
		"X Song A": {{ISRC: "A1", Title: "Song A"}, {ISRC: "A1", Title: "Song A"}, {ISRC: "A2", Title: "Song A (Live)"}},
		"Y Song B": {{ISRC: "A2", Title: "Song A (Live)"}, {ISRC: "Z1", Title: "Unrelated"}, {ISRC: "B1", Title: "Song B - 2011 Remaster"}},
	}
	res, err := ByLyrics(context.Background(), f, s, "some words")
	if err != nil {
		t.Fatal(err)
	}
	var got [][2]string
	for _, h := range res.Hits {
		got = append(got, [2]string{h.ISRC, h.Via})
	}
	want := [][2]string{{"A1", "X - Song A"}, {"A2", "X - Song A"}, {"B1", "Y - Song B"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("hits = %v, want %v", got, want)
	}
}

func TestByLyricsReportsSongsTheCatalogueLacks(t *testing.T) {
	f := fakeFinder{songs: []genius.Song{{Title: "Song A", Artist: "X"}, {Title: "Nicole Kidman", Artist: "ADÉLA"}, {Title: "Song A", Artist: "Z"}}}
	s := querySearcher{
		"X Song A":            {{ISRC: "A1", Title: "Song A"}},
		"ADÉLA Nicole Kidman": {{ISRC: "Q1", Title: "Clear Repeating Cycles"}},
		"Z Song A":            {{ISRC: "A1", Title: "Song A"}},
	}
	res, err := ByLyrics(context.Background(), f, s, "every single night")
	if err != nil {
		t.Fatal(err)
	}
	if want := []genius.Song{{Title: "Nicole Kidman", Artist: "ADÉLA"}}; !reflect.DeepEqual(res.NotInCatalogue, want) {
		t.Errorf("not in catalogue = %+v, want %+v", res.NotInCatalogue, want)
	}
	if len(res.Hits) != 1 || res.Hits[0].ISRC != "A1" {
		t.Errorf("hits = %+v, want only A1", res.Hits)
	}
}

func TestByLyricsWithLyricsOffSaysWhatToSet(t *testing.T) {
	_, err := ByLyrics(context.Background(), LyricsOff{}, querySearcher{}, "x")
	if !errors.Is(err, ErrLyricsOff) {
		t.Errorf("err = %v, want ErrLyricsOff", err)
	}
}

func TestByLyricsPassesOnFinderError(t *testing.T) {
	boom := errors.New("boom")
	if _, err := ByLyrics(context.Background(), fakeFinder{err: boom}, querySearcher{}, "x"); !errors.Is(err, boom) {
		t.Errorf("err = %v, want boom", err)
	}
}
