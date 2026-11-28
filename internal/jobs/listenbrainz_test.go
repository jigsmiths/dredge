package jobs

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jigsmiths/dredge/internal/listenbrainz"
	"github.com/jigsmiths/dredge/internal/track"
)

const (
	lbID   = "8c0f982c-099b-449f-8f50-bee0291b1041"
	lbLink = "https://listenbrainz.org/playlist/" + lbID
)

type fakeListenBrainz struct {
	mu     sync.Mutex
	seen   []string
	tracks []track.Track // instead of the usual three
}

func (f *fakeListenBrainz) Playlist(_ context.Context, id string) (*listenbrainz.Playlist, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seen = append(f.seen, id)
	if f.tracks != nil {
		return &listenbrainz.Playlist{ID: id, Name: "Weekly Exploration", Tracks: f.tracks}, nil
	}
	return &listenbrainz.Playlist{ID: id, Name: "Weekly Exploration", Patch: "weekly-exploration", Tracks: []track.Track{
		tr("Barracuda", "Heart"), tr("Uprising", "Muse"),
		{Title: "Unknown", Artists: []string{"Nobody"}, SourceID: "54b667a5-2141-4a03-8480-1fc47c08a5c7"},
	}}, nil
}

func TestSubmitNormalisesAListenBrainzLink(t *testing.T) {
	r := newRig(t)
	a, created, err := r.m.Submit(context.Background(), " https://listenbrainz.org/playlist/"+strings.ToUpper(lbID)+"/?x=1")
	if err != nil || !created || a.URL != lbLink {
		t.Fatalf("a = %+v created=%v err=%v", a, created, err)
	}
	b, created, err := r.m.Submit(context.Background(), lbLink)
	if err != nil || created || b.ID != a.ID {
		t.Errorf("b = %+v created=%v err=%v, want the first job", b, created, err)
	}
}

func TestAListenBrainzPlaylistJobDownloadsAndWantsTheRest(t *testing.T) {
	r := newRig(t)
	r.start()
	queued, _, err := r.m.Submit(context.Background(), lbLink)
	if err != nil {
		t.Fatal(err)
	}
	j := r.waitFor(queued.ID, Done, Failed, Partial)
	if j.Status != Done || j.Name != "Weekly Exploration" || j.Kind != "playlist" {
		t.Fatalf("job = %+v", j)
	}
	if len(r.lb.seen) != 1 || r.lb.seen[0] != lbID || len(r.spot.seen) != 0 {
		t.Errorf("listenbrainz saw %v, spotify %v", r.lb.seen, r.spot.seen)
	}
	ts := r.tracks(j.ID)
	if ts["Barracuda"].Status != TrackDone || ts["Barracuda"].Path != "Singles/Heart/Barracuda.flac" {
		t.Errorf("Barracuda = %+v", ts["Barracuda"])
	}
	if ts["Uprising"].Status != TrackNotStocked || ts["Unknown"].Status != TrackNoMatch {
		t.Errorf("Uprising = %+v, Unknown = %+v", ts["Uprising"], ts["Unknown"])
	}

	ws := r.wanted()
	if len(ws) != 2 || ws["Uprising"].Reason != "not stocked" {
		t.Fatalf("wanted = %+v, want Unknown and Uprising", ws)
	}
	if w := ws["Unknown"]; w.DurationMS != 0 || w.SourceID != "54b667a5-2141-4a03-8480-1fc47c08a5c7" {
		t.Errorf("Unknown = %+v", w)
	}

	if lists, _ := filepath.Glob(filepath.Join(r.root, "Singles", "*.m3u")); len(lists) > 0 {
		t.Errorf("wrote %v; a ListenBrainz playlist gets no M3U", lists)
	}
}

func TestAListenBrainzLinkThatIsNotAPlaylistIsInvalid(t *testing.T) {
	r := newRig(t)
	_, _, err := r.m.Submit(context.Background(), "https://listenbrainz.org/user/listener/")
	if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "only playlist links") {
		t.Errorf("err = %v", err)
	}
}
