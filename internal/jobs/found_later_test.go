package jobs

import (
	"context"
	"testing"
)

func TestAJobCountsTheTracksItMissedThatArrivedLater(t *testing.T) {
	const radar = "dredge:mix/1"
	ctx := context.Background()
	r := newRig(t)
	s := r.m.Store
	j, _, err := s.Create(ctx, radar, Recommendation, &Seed{Kind: "playlist", Name: "Radar", Tracks: []Track{
		{Pos: 0, Title: "Had", Status: TrackHave, Path: "Singles/A/Had.flac"},
		{Pos: 1, Title: "Came", Status: TrackNoMatch},
		{Pos: 2, Title: "Never", Status: TrackNoMatch},
		{Pos: 3, Title: "Came Too", Status: TrackNotStocked},
	}})
	if err != nil {
		t.Fatal(err)
	}
	single, _, err := s.Create(ctx, "https://open.spotify.com/track/1", Requested, &Seed{Kind: "track", Name: "Single", Tracks: []Track{
		{Pos: 0, Title: "Alone", Status: TrackNoMatch},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ReplaceMembersKeepingPaths(ctx, radar, []Member{
		{Pos: 0, Title: "Had", Path: "Singles/A/Had.flac", key: "had"},
		{Pos: 1, Title: "Came", key: "came"},
		{Pos: 2, Title: "Never", key: "never"},
		{Pos: 3, Title: "Came Too", key: "came too"},
	}); err != nil {
		t.Fatal(err)
	}
	foundLater := func() map[int64]int {
		t.Helper()
		out := map[int64]int{}
		list, err := s.List(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range list {
			got, err := s.Get(ctx, l.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.FoundLater != l.FoundLater {
				t.Errorf("job %d: Get says %d found later, List says %d", l.ID, got.FoundLater, l.FoundLater)
			}
			out[l.ID] = l.FoundLater
		}
		return out
	}
	if got := foundLater(); got[j.ID] != 0 || got[single.ID] != 0 {
		t.Fatalf("found later = %v before anything arrived, want none", got)
	}

	for key, path := range map[string]string{"came": "Singles/A/Came.flac", "came too": "Singles/A/Came Too.flac"} {
		if _, err := s.FillMembers(ctx, key, path); err != nil {
			t.Fatal(err)
		}
	}
	if got := foundLater(); got[j.ID] != 2 || got[single.ID] != 0 {
		t.Errorf("found later = %v, want 2 for the playlist job and none for the single", got)
	}

	tracks, err := s.Tracks(ctx, j.ID)
	if err != nil {
		t.Fatal(err)
	}
	later := map[string]bool{}
	for _, tr := range tracks {
		later[tr.Title] = tr.FoundLater
	}
	want := map[string]bool{"Had": false, "Came": true, "Never": false, "Came Too": true}
	for title, w := range want {
		if later[title] != w {
			t.Errorf("track %q found later = %v, want %v", title, later[title], w)
		}
	}
}
