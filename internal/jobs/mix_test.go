package jobs

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jigsmiths/dredge/internal/track"
)

const mixLink = "dredge:mix/7"

type fakeMixes struct{}

func (fakeMixes) Mix(_ context.Context, id string) (string, []track.Track, error) {
	if id == "8" {
		return "Weekly Discovery for bob", []track.Track{
			{Title: "Uprising", Artists: []string{"Muse"}, DurationMS: 200000, SourceID: "deezer:2"},
			{Title: "Unknown", Artists: []string{"Nobody"}, DurationMS: 200000, SourceID: "deezer:3"},
		}, nil
	}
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

const mixLink2 = "dredge:mix/8"

func (r *rig) runMix(link string, submit func(context.Context, string) (Job, bool, error)) Job {
	r.t.Helper()
	queued, _, err := submit(context.Background(), link)
	if err != nil {
		r.t.Fatal(err)
	}
	return r.waitFor(queued.ID, Done, Failed, Partial)
}

func TestARecommendationDoesNotSearchAgainForATrackLookedForLately(t *testing.T) {
	r := newRig(t)
	r.m.deps.WantEvery = time.Hour
	r.start()
	r.runMix(mixLink, r.m.SubmitRecommendation)
	if n := r.search.askedFor("Muse uprising"); n != 1 {
		t.Fatalf("the first mix searched %d times for Uprising, want once", n)
	}

	j := r.runMix(mixLink2, r.m.SubmitRecommendation)
	if n := r.search.askedFor("Muse uprising"); n != 1 {
		t.Errorf("searched %d times for Uprising, want only the first mix's search", n)
	}
	if n := r.search.askedFor("Nobody unknown"); n != 1 {
		t.Errorf("searched %d times for a track nobody wanted yet, want once", n)
	}
	if got := r.tracks(j.ID)["Uprising"]; got.Status != TrackNoMatch || got.Reason != "already wanted" {
		t.Errorf("Uprising in the second mix = %+v, want it left as already wanted", got)
	}
	if w := r.wanted()["Uprising"]; w.Reason != "not stocked" {
		t.Errorf("wanted Uprising has reason %q, want the reason it was first wanted for", w.Reason)
	}
	ms, err := r.m.Members(context.Background(), mixLink2)
	if err != nil || len(ms) != 2 || ms[0].Title != "Uprising" || ms[0].Path != "" {
		t.Errorf("members = %+v, %v, want Uprising listed to be filled in later", ms, err)
	}
}

func TestARequestedLinkSearchesForATrackThatIsAlreadyWanted(t *testing.T) {
	r := newRig(t)
	r.m.deps.WantEvery = time.Hour
	r.start()
	r.runMix(mixLink, r.m.SubmitRecommendation)
	r.runMix(mixLink2, r.m.Submit)
	if n := r.search.askedFor("Muse uprising"); n != 2 {
		t.Errorf("searched %d times for Uprising, want the requested link to search too", n)
	}
}

func TestARecommendationSearchesAgainWhenWantedTracksAreNotLookedForOnASchedule(t *testing.T) {
	r := newRig(t)
	r.start()
	r.runMix(mixLink, r.m.SubmitRecommendation)
	r.runMix(mixLink2, r.m.SubmitRecommendation)
	if n := r.search.askedFor("Muse uprising"); n != 2 {
		t.Errorf("searched %d times for Uprising, want a search by each mix", n)
	}
}
