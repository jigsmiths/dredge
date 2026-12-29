package jobs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jigsmiths/dredge/internal/match"
	"github.com/jigsmiths/dredge/internal/track"
)

const (
	lbLink2   = "https://listenbrainz.org/playlist/a6a9d3c7-23d4-40aa-8049-c6f39cddc9b3"
	barracuda = "Singles/Heart/Barracuda.flac"
	uprising  = "Singles/Muse/Uprising.flac"
)

func (r *rig) recommend(link string) Job {
	r.t.Helper()
	j, _, err := r.m.SubmitRecommendation(context.Background(), link)
	if err != nil {
		r.t.Fatal(err)
	}
	return r.waitFor(j.ID, Done, Partial, Failed)
}

func (r *rig) provisional() map[string]Provisional {
	r.t.Helper()
	ps, err := r.m.ListProvisional(context.Background())
	if err != nil {
		r.t.Fatal(err)
	}
	out := map[string]Provisional{}
	for _, p := range ps {
		out[p.Path] = p
	}
	return out
}

func (r *rig) members(playlist string) map[string]Member {
	r.t.Helper()
	ms, err := r.m.Members(context.Background(), playlist)
	if err != nil {
		r.t.Fatal(err)
	}
	out := map[string]Member{}
	for _, m := range ms {
		out[m.Title] = m
	}
	return out
}

const uprisingISRC = "GBAHT0900320"

func uprisingRig(t *testing.T) *rig {
	r := newRig(t)
	r.search.results["Muse uprising"] = []match.Candidate{cand(uprisingISRC, "Uprising", "Muse")}
	return r
}

func (r *rig) stockUprising() {
	r.src.mu.Lock()
	r.src.stocked[uprisingISRC] = true
	r.src.mu.Unlock()
}

func (r *rig) waitMember(playlist, title, path string) {
	r.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for r.members(playlist)[title].Path != path {
		if time.Now().After(deadline) {
			r.t.Fatalf("%s = %+v, want it at %s", title, r.members(playlist)[title], path)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestARecommendationJobRecordsWhatItPlacedAndItsMembers(t *testing.T) {
	r := newRig(t)
	r.start()
	j := r.recommend(lbLink)
	if j.Status != Done || j.Origin != Recommendation {
		t.Fatalf("job = %+v", j)
	}

	ps := r.provisional()
	if p, ok := ps[barracuda]; len(ps) != 1 || !ok || p.KeptAt != nil {
		t.Errorf("provisional = %+v, want only %s, not kept", ps, barracuda)
	}
	ms := r.members(lbLink)
	if len(ms) != 3 || ms["Barracuda"].Path != barracuda || ms["Uprising"].Path != "" || ms["Unknown"].Path != "" {
		t.Errorf("members = %+v", ms)
	}
	ws := r.wanted()
	if len(ws) != 2 || ws["Uprising"].Origin != Recommendation || ws["Unknown"].Origin != Recommendation {
		t.Errorf("wanted = %+v, want both for a recommendation", ws)
	}
}

func TestANormalPlaylistJobRecordsItsTracksButNothingProvisional(t *testing.T) {
	r := newRig(t)
	r.start()
	j := r.waitFor(r.submit(plID).ID, Done)
	if j.Origin != "" || len(r.provisional()) != 0 || len(r.members(link(plID))) != 3 {
		t.Errorf("job = %+v, provisional = %+v, members = %+v", j, r.provisional(), r.members(link(plID)))
	}
	if w := r.wanted()["Uprising"]; w.Origin != "" {
		t.Errorf("Uprising = %+v, want no origin", w)
	}
}

func TestAFileTheLibraryAlreadyHadIsAMemberButNotProvisional(t *testing.T) {
	r := newRig(t)
	r.start()
	r.waitFor(r.submit(plID2).ID, Done)
	r.recommend(lbLink)
	if ps := r.provisional(); len(ps) != 0 {
		t.Errorf("provisional = %+v, want none", ps)
	}
	if m := r.members(lbLink)["Barracuda"]; m.Path != barracuda {
		t.Errorf("Barracuda = %+v", m)
	}
}

func TestANormalJobThatFindsAProvisionalFileKeepsIt(t *testing.T) {
	r := newRig(t)
	r.start()
	r.recommend(lbLink)
	r.waitFor(r.submit(plID2).ID, Done)
	if p := r.provisional()[barracuda]; p.KeptAt == nil {
		t.Errorf("provisional = %+v, want it kept", p)
	}
}

func TestAPickedTrackThatFindsAProvisionalFileKeepsIt(t *testing.T) {
	r := newRig(t)
	r.start()
	r.recommend(lbLink)
	j, _, err := r.m.SubmitTrack(context.Background(), "USAAA2600009", "Barracuda", []string{"Heart"})
	if err != nil {
		t.Fatal(err)
	}
	r.waitFor(j.ID, Done)
	if ts := r.tracks(j.ID); ts["Barracuda"].Status != TrackHave {
		t.Fatalf("Barracuda = %+v, want have", ts["Barracuda"])
	}
	if p := r.provisional()[barracuda]; p.KeptAt == nil {
		t.Errorf("provisional = %+v, want it kept", p)
	}
}

func TestAnotherRecommendationDoesNotKeepAProvisionalFile(t *testing.T) {
	r := newRig(t)
	r.start()
	r.recommend(lbLink)
	r.recommend(lbLink2)
	if p, ok := r.provisional()[barracuda]; !ok || p.KeptAt != nil {
		t.Errorf("provisional = %+v, want it still not kept", r.provisional())
	}
	if a, b := r.members(lbLink)["Barracuda"], r.members(lbLink2)["Barracuda"]; a.Path != barracuda || b.Path != barracuda {
		t.Errorf("members = %+v and %+v, want it in both", a, b)
	}
}

func TestAWantedRecommendationTrackFetchedLaterIsProvisionalAndJoinsItsPlaylist(t *testing.T) {
	r := uprisingRig(t)
	r.start()
	r.recommend(lbLink)
	r.stockUprising()
	r.m.CheckWanted()

	r.waitMember(lbLink, "Uprising", uprising)
	js, err := r.m.List(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if j := r.waitFor(js[0].ID, Done); j.URL != pickedPrefix+uprisingISRC || j.Origin != Recommendation {
		t.Errorf("job = %+v, want a picked job for a recommendation", j)
	}
	if p, ok := r.provisional()[uprising]; !ok || p.KeptAt != nil {
		t.Errorf("provisional = %+v, want %s, not kept", r.provisional(), uprising)
	}
}

func TestATrackANormalJobAlsoWantsIsNotProvisionalButStillJoinsThePlaylist(t *testing.T) {
	r := uprisingRig(t)
	r.start()
	r.recommend(lbLink)
	r.waitFor(r.submit(plID).ID, Done)
	if w := r.wanted()["Uprising"]; w.Origin != "" {
		t.Fatalf("Uprising = %+v, want no origin once a normal job wants it", w)
	}
	r.recommend(lbLink2)
	if w := r.wanted()["Uprising"]; w.Origin != "" {
		t.Fatalf("Uprising = %+v, want it to stay without an origin", w)
	}
	r.stockUprising()
	r.m.CheckWanted()

	r.waitMember(lbLink, "Uprising", uprising)
	r.waitMember(lbLink2, "Uprising", uprising)
	if _, ok := r.provisional()[uprising]; ok {
		t.Errorf("provisional = %+v, want no %s", r.provisional(), uprising)
	}
}

func TestAWantedSpotifyPlaylistTrackFetchedLaterJoinsItsM3U(t *testing.T) {
	r := uprisingRig(t)
	r.start()
	r.waitFor(r.submit(plID).ID, Done)
	m3u := filepath.Join(r.root, "Singles", "Roadtrip (Spotify "+plID+").m3u")
	const before = "#EXTM3U\nHeart/Barracuda.flac\n"
	if b, err := os.ReadFile(m3u); err != nil || string(b) != before {
		t.Fatalf("m3u = %q, %v; want only Barracuda", b, err)
	}
	r.stockUprising()
	r.m.CheckWanted()

	const after = "#EXTM3U\nHeart/Barracuda.flac\nMuse/Uprising.flac\n"
	deadline := time.Now().Add(5 * time.Second)
	for {
		b, _ := os.ReadFile(m3u)
		if string(b) == after {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("m3u = %q, want Uprising after Barracuda", b)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, ok := r.provisional()[uprising]; ok {
		t.Errorf("provisional = %+v, want no %s for a playlist you asked for", r.provisional(), uprising)
	}
}

func TestAWantedRecommendationTrackTheLibraryGainsJoinsItsPlaylist(t *testing.T) {
	r := uprisingRig(t)
	r.start()
	r.recommend(lbLink)
	r.stockUprising()
	j, _, err := r.m.SubmitTrack(context.Background(), uprisingISRC, "Uprising", []string{"Muse"})
	if err != nil {
		t.Fatal(err)
	}
	r.waitFor(j.ID, Done)
	r.m.CheckWanted()
	r.waitMember(lbLink, "Uprising", uprising)
	if _, ok := r.provisional()[uprising]; ok {
		t.Errorf("provisional = %+v, want no %s", r.provisional(), uprising)
	}
}

func TestARecommendationTrackFromSoulseekIsProvisionalAndJoinsItsPlaylist(t *testing.T) {
	s := &fakeSoulseek{ms: 198400}
	r := newRig(t)
	s.t = t
	r.m.deps.Soulseek = s
	lb := stopTheWedding
	lb.ISRC, lb.SourceID = "", "0e7d9b4c-6a0f-4d0c-9a4f-0b1f6f6a3c11"
	r.lb.tracks = []track.Track{lb}
	r.start()
	r.recommend(lbLink)
	r.m.CheckWanted()

	const path = "Singles/Ashe/Stop The Wedding!.flac"
	r.waitMember(lbLink, "Stop The Wedding!", path)
	r.waitWanted("emptied", func(ws map[string]Wanted) bool { return len(ws) == 0 })
	r.waitForJobs(2)
	if p, ok := r.provisional()[path]; !ok || p.KeptAt != nil {
		t.Errorf("provisional = %+v, want %s, not kept", r.provisional(), path)
	}
}

func TestDeletingARecommendationJobKeepsItsMembers(t *testing.T) {
	r := newRig(t)
	r.start()
	j := r.recommend(lbLink)
	if err := r.m.Delete(context.Background(), j.ID); err != nil {
		t.Fatal(err)
	}
	if ms := r.members(lbLink); len(ms) != 3 || ms["Barracuda"].Path != barracuda {
		t.Errorf("members = %+v, want them to outlive the job", ms)
	}
	if len(r.provisional()) != 1 {
		t.Errorf("provisional = %+v", r.provisional())
	}
}

func TestRunningARecommendationAgainKeepsOneSetOfMembers(t *testing.T) {
	r := newRig(t)
	r.start()
	j := r.recommend(lbLink)
	if err := r.m.Retry(context.Background(), j.ID); err != nil {
		t.Fatal(err)
	}
	r.waitFor(j.ID, Done)
	if ms := r.members(lbLink); len(ms) != 3 || ms["Barracuda"].Path != barracuda {
		t.Errorf("members = %+v", ms)
	}
	if p, ok := r.provisional()[barracuda]; len(r.provisional()) != 1 || !ok || p.KeptAt != nil {
		t.Errorf("provisional = %+v, want %s still not kept", r.provisional(), barracuda)
	}
}

func TestSubmittingAQueuedRecommendationAsANormalLinkMakesItNormal(t *testing.T) {
	r := newRig(t)
	a, created, err := r.m.SubmitRecommendation(context.Background(), lbLink)
	if err != nil || !created || a.Origin != Recommendation {
		t.Fatalf("a = %+v created=%v err=%v", a, created, err)
	}
	b, created, err := r.m.Submit(context.Background(), lbLink)
	if err != nil || created || b.ID != a.ID || b.Origin != "" {
		t.Errorf("b = %+v created=%v err=%v, want the first job without an origin", b, created, err)
	}
	c, created, err := r.m.SubmitRecommendation(context.Background(), lbLink)
	if err != nil || created || c.ID != a.ID || c.Origin != "" {
		t.Errorf("c = %+v created=%v err=%v, want it to stay normal", c, created, err)
	}
}

func TestAProvisionalFileCanBeMarkedUnlistedAndDropped(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if err := r.m.AddProvisional(ctx, barracuda, 0); err != nil {
		t.Fatal(err)
	}
	if r.provisional()[barracuda].SizeKnown() {
		t.Error("a file recorded with size 0 reports its size as known")
	}

	since := time.Unix(1700000000, 0)
	if err := r.m.SetUnlisted(ctx, barracuda, &since); err != nil {
		t.Fatal(err)
	}
	if got := r.provisional()[barracuda].UnlistedAt; got == nil || !got.Equal(since) {
		t.Errorf("unlisted since = %v, want %v", got, since)
	}
	if err := r.m.SetUnlisted(ctx, barracuda, nil); err != nil {
		t.Fatal(err)
	}
	if got := r.provisional()[barracuda].UnlistedAt; got != nil {
		t.Errorf("unlisted since = %v after clearing it", got)
	}

	if err := r.m.DropProvisional(ctx, barracuda); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.provisional()[barracuda]; ok {
		t.Error("the dropped file is still provisional")
	}
}

func TestOnlyAPlaylistCanBeARecommendation(t *testing.T) {
	r := newRig(t)
	for _, bad := range []string{"https://open.spotify.com/album/" + plID, "https://example.com/x"} {
		if _, _, err := r.m.SubmitRecommendation(context.Background(), bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("SubmitRecommendation(%q) = %v, want ErrInvalid", bad, err)
		}
	}
}
