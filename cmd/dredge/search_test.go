package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jigsmiths/dredge/internal/genius"
	"github.com/jigsmiths/dredge/internal/jobs"
	"github.com/jigsmiths/dredge/internal/match"
)

func withHits(r *rig) {
	r.search.results["barracuda"] = []match.Candidate{
		cand("USSM10009075", "Barracuda", "Heart", 261933),
		cand("USSM10009075", "Barracuda", "Heart", 261933), // the same recording on another release
		cand("USXX10000001", "Barracuda (Live)", "Heart", 300000),
	}
}

func TestSearchListsNumberedRecordingsAndDownloadsNothing(t *testing.T) {
	r := newRig(t)
	withHits(r)
	if err := r.run("search", "barracuda"); err != nil {
		t.Fatal(err)
	}
	out := r.out.String()
	for _, want := range []string{"1  Heart - Barracuda", "4:21", "USSM10009075", "2  Heart - Barracuda (Live)", "--get N"} {
		if !strings.Contains(out, want) {
			t.Errorf("output is missing %q:\n%s", want, out)
		}
	}
	if strings.Count(out, "USSM10009075") != 1 {
		t.Errorf("the same recording is listed twice:\n%s", out)
	}
	if r.exists("Singles/Heart/Barracuda.flac") {
		t.Error("search downloaded something")
	}
}

func TestSearchJoinsSeveralWordsIntoOneQuery(t *testing.T) {
	r := newRig(t)
	r.search.results["heart barracuda"] = []match.Candidate{cand("USSM10009075", "Barracuda", "Heart", 261933)}
	if err := r.run("search", "heart", "barracuda"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.out.String(), "Heart - Barracuda") {
		t.Errorf("output:\n%s", r.out.String())
	}
}

func TestSearchWithNoHitsSaysSo(t *testing.T) {
	r := newRig(t)
	if err := r.run("search", "zzz"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.out.String(), "no downloadable matches") {
		t.Errorf("output:\n%s", r.out.String())
	}
}

func TestSearchTagsWhatDredgeAlreadyHasOrWants(t *testing.T) {
	r := newRig(t)
	withHits(r)
	if err := r.run("search", "barracuda", "--get", "1"); err != nil {
		t.Fatalf("%v\n%s", err, r.out.String())
	}
	m := jobs.NewManager(jobs.NewStore(r.conn), jobs.Deps{})
	if err := m.Want(context.Background(), "Barracuda (Live)", []string{"Heart"}); err != nil {
		t.Fatal(err)
	}
	if err := r.run("search", "barracuda"); err != nil {
		t.Fatal(err)
	}
	out := r.out.String()
	if !strings.Contains(out, "Heart - Barracuda  (4:21)  [USSM10009075]  [have]") || !strings.Contains(out, "[USXX10000001]  [wanted]") {
		t.Errorf("output:\n%s", out)
	}
}

func TestSearchNamesTheJobThatHoldsAHit(t *testing.T) {
	r := newRig(t)
	withHits(r)
	m := jobs.NewManager(jobs.NewStore(r.conn), jobs.Deps{})
	j, _, err := m.SubmitTrack(context.Background(), "USSM10009075", "Barracuda", []string{"Heart"})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.run("search", "barracuda"); err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("[USSM10009075]  [queued, job %d]", j.ID); !strings.Contains(r.out.String(), want) {
		t.Errorf("output is missing %q:\n%s", want, r.out.String())
	}
}

func TestSearchGetDownloadsThePickedResult(t *testing.T) {
	r := newRig(t)
	withHits(r)
	if err := r.run("search", "barracuda", "--get", "1"); err != nil {
		t.Fatalf("%v\n%s", err, r.out.String())
	}
	if !r.exists("Singles/Heart/Barracuda.flac") {
		t.Errorf("not downloaded:\n%s", r.out.String())
	}
	if err := r.run("search", "barracuda", "--get", "1"); err != nil || !strings.Contains(r.out.String(), "have") {
		t.Errorf("second run should find it in the library: %v\n%s", err, r.out.String())
	}
}

func TestSearchGetRejectsANumberOutsideTheList(t *testing.T) {
	r := newRig(t)
	withHits(r)
	err := r.run("search", "barracuda", "--get", "9")
	var ue usageError
	if !errors.As(err, &ue) {
		t.Errorf("err = %v, want a usage error", err)
	}
}

type fakeLyrics []genius.Song

func (f fakeLyrics) Find(context.Context, string, int) ([]genius.Song, error) { return f, nil }

func TestSearchByLyricsNamesTheSongsTheCatalogueLacks(t *testing.T) {
	r := newRig(t)
	r.lyrics = fakeLyrics{{Title: "barracuda", Artist: "Heart"}, {Title: "Nicole Kidman", Artist: "ADÉLA"}}
	if err := r.run("search", "--lyrics", "every single night"); err != nil {
		t.Fatal(err)
	}
	out := r.out.String()
	if !strings.Contains(out, "1  Heart - Barracuda") || !strings.Contains(out, "not in the catalogue: ADÉLA - Nicole Kidman") {
		t.Errorf("output:\n%s", out)
	}

	r.lyrics = fakeLyrics{{Title: "Nicole Kidman", Artist: "ADÉLA"}}
	if err := r.run("search", "--lyrics", "every single night"); err != nil {
		t.Fatal(err)
	}
	if out := r.out.String(); !strings.Contains(out, "no downloadable matches") || !strings.Contains(out, "not in the catalogue: ADÉLA - Nicole Kidman") {
		t.Errorf("only missing songs:\n%s", out)
	}

	if err := jobs.NewManager(jobs.NewStore(r.conn), jobs.Deps{}).Want(context.Background(), "Nicole Kidman", []string{"ADÉLA"}); err != nil {
		t.Fatal(err)
	}
	if err := r.run("search", "--lyrics", "every single night"); err != nil {
		t.Fatal(err)
	}
	if out := r.out.String(); !strings.Contains(out, "not in the catalogue: ADÉLA - Nicole Kidman  [wanted]") {
		t.Errorf("a wanted song is not tagged:\n%s", out)
	}
}

func TestSearchByLyricsListsTheSongsAndDownloadsThePick(t *testing.T) {
	r := newRig(t)
	r.lyrics = fakeLyrics{{Title: "barracuda", Artist: "Heart"}}
	if err := r.run("search", "--lyrics", "you", "lying", "so", "low"); err != nil {
		t.Fatal(err)
	}
	if out := r.out.String(); !strings.Contains(out, "1  Heart - Barracuda") || !strings.Contains(out, `via "Heart - barracuda"`) {
		t.Errorf("output:\n%s", out)
	}
	if err := r.run("search", "--lyrics", "you lying so low", "--get", "1"); err != nil {
		t.Fatalf("%v\n%s", err, r.out.String())
	}
	if !r.exists("Singles/Heart/Barracuda.flac") {
		t.Errorf("not downloaded:\n%s", r.out.String())
	}
}

func TestSearchByLyricsNeedsAToken(t *testing.T) {
	r := newRig(t)
	err := r.run("search", "--lyrics", "x")
	if err == nil || !strings.Contains(err.Error(), "DREDGE_GENIUS_TOKEN") {
		t.Errorf("err = %v, want it to name DREDGE_GENIUS_TOKEN", err)
	}
}

func TestSearchNeedsAQuery(t *testing.T) {
	r := newRig(t)
	var ue usageError
	if err := r.run("search"); !errors.As(err, &ue) {
		t.Errorf("err = %v, want a usage error", err)
	}
}
