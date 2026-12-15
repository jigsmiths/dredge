package jobs

import (
	"context"
	"reflect"
	"sort"
	"testing"

	"github.com/jigsmiths/dredge/internal/track"
)

func wantedTitles(t *testing.T, s *Store) []string {
	t.Helper()
	ws, err := s.ListWanted(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, w := range ws {
		out = append(out, w.Title)
	}
	sort.Strings(out)
	return out
}

func waitingFor(tracks ...track.Track) []Member {
	ms := make([]Member, len(tracks))
	for i, tr := range tracks {
		ms[i] = Member{Pos: i, Title: tr.Title, Artists: tr.Artists, key: wantedKey(tr)}
	}
	return ms
}

func TestWantedRecommendationsNoCurrentPlaylistWaitsForAreForgotten(t *testing.T) {
	const replaced, current, someoneElses = "dredge:mix/1", "dredge:mix/2", "dredge:mix/3"
	ctx := context.Background()
	s := newRig(t).m.Store
	song := func(title string) track.Track { return track.Track{Title: title, Artists: []string{"Artist"}} }
	for title, origins := range map[string][]Origin{
		"Only The Replaced Mix":  {Recommendation},
		"The Current Mix":        {Recommendation},
		"Shared":                 {Recommendation},
		"Asked By Hand":          {Requested},
		"Recommended Then Asked": {Recommendation, Requested},
	} {
		for _, o := range origins {
			if err := s.addWanted(ctx, song(title), "no match", o, CatalogueMissing); err != nil {
				t.Fatal(err)
			}
		}
	}
	for link, tracks := range map[string][]track.Track{
		replaced:     {song("Only The Replaced Mix"), song("Shared"), song("Recommended Then Asked")},
		current:      {song("The Current Mix")},
		someoneElses: {song("Shared")},
	} {
		if err := s.ReplaceMembersKeepingPaths(ctx, link, waitingFor(tracks...)); err != nil {
			t.Fatal(err)
		}
	}

	n, err := s.ForgetWantedRecommendations(ctx, []string{current, someoneElses})
	if err != nil || n != 1 {
		t.Fatalf("forgot %d, %v; want 1", n, err)
	}
	want := []string{"Asked By Hand", "Recommended Then Asked", "Shared", "The Current Mix"}
	if got := wantedTitles(t, s); !reflect.DeepEqual(got, want) {
		t.Errorf("wanted = %q, want %q", got, want)
	}
}

func TestNothingIsForgottenWhileARecommendationJobHasNotRecordedItsTracks(t *testing.T) {
	const current = "dredge:mix/2"
	ctx := context.Background()
	s := newRig(t).m.Store
	arriving := track.Track{Title: "Of The Running Job", Artists: []string{"Artist"}}
	if err := s.addWanted(ctx, arriving, "no match", Recommendation, CatalogueMissing); err != nil {
		t.Fatal(err)
	}
	j, _, err := s.Create(ctx, current, Recommendation, nil)
	if err != nil {
		t.Fatal(err)
	}

	for _, st := range []Status{Queued, Resolving, Running} {
		if err := s.SetStatus(ctx, j.ID, st, ""); err != nil {
			t.Fatal(err)
		}
		if n, err := s.ForgetWantedRecommendations(ctx, []string{current}); err != nil || n != 0 {
			t.Errorf("forgot %d, %v while the job was %s; want none", n, err, st)
		}
	}

	if err := s.SetStatus(ctx, j.ID, Done, ""); err != nil {
		t.Fatal(err)
	}
	if n, err := s.ForgetWantedRecommendations(ctx, []string{current}); err != nil || n != 1 {
		t.Errorf("forgot %d, %v after the job; want the track no playlist waits for", n, err)
	}
}

func TestWithNoCurrentPlaylistEveryWantedRecommendationIsForgotten(t *testing.T) {
	ctx := context.Background()
	s := newRig(t).m.Store
	for title, o := range map[string]Origin{"Recommended": Recommendation, "Asked": Requested} {
		if err := s.addWanted(ctx, track.Track{Title: title, Artists: []string{"Artist"}}, "no match", o, CatalogueMissing); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := s.ForgetWantedRecommendations(ctx, nil); err != nil || n != 1 {
		t.Fatalf("forgot %d, %v; want 1", n, err)
	}
	if got := wantedTitles(t, s); !reflect.DeepEqual(got, []string{"Asked"}) {
		t.Errorf("wanted = %q, want only the one asked for", got)
	}
}
