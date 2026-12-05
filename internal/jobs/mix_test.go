package jobs

import (
	"context"
	"errors"
	"testing"

	"github.com/jigsmiths/dredge/internal/track"
)

const mixLink = "dredge:mix/7"

type fakeMixes struct{}

func (fakeMixes) Mix(_ context.Context, id string) (string, []track.Track, error) {
	if id != "7" {
		return "", nil, errors.New("no such mix")
	}
	return "Weekly Discovery for alice", []track.Track{
		{Title: "Barracuda", Artists: []string{"Heart"}, DurationMS: 200000, SourceID: "deezer:1"},
		{Title: "Uprising", Artists: []string{"Muse"}, DurationMS: 200000, SourceID: "deezer:2"},
	}, nil
}

func TestAMixRecommendationDownloadsAndListsItsTracks(t *testing.T) {
	r := newRig(t)
	r.start()
	queued, _, err := r.m.SubmitRecommendation(context.Background(), mixLink)
	if err != nil {
		t.Fatal(err)
	}
	j := r.waitFor(queued.ID, Done, Failed, Partial)
	if j.Name != "Weekly Discovery for alice" || j.Kind != "playlist" || j.Origin != Recommendation {
		t.Fatalf("job = %+v", j)
	}
	if ts := r.tracks(j.ID); ts["Barracuda"].Status != TrackDone || ts["Uprising"].Status != TrackNotStocked {
		t.Errorf("tracks = %+v", ts)
	}
	ms, err := r.m.Members(context.Background(), mixLink)
	if err != nil || len(ms) != 2 || ms[0].Path != "Singles/Heart/Barracuda.flac" || ms[1].Path != "" {
		t.Errorf("members = %+v, %v", ms, err)
	}
	if w := r.wanted()["Uprising"]; w.Origin != Recommendation || w.SourceID != "deezer:2" {
		t.Errorf("wanted Uprising = %+v, want it kept for the mix", w)
	}
}
