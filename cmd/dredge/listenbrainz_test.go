package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jigsmiths/dredge/internal/flacmeta"
	"github.com/jigsmiths/dredge/internal/listenbrainz"
	"github.com/jigsmiths/dredge/internal/track"
)

const (
	lbID   = "8c0f982c-099b-449f-8f50-bee0291b1041"
	lbLink = "https://listenbrainz.org/playlist/" + lbID
)

type fakeListenBrainz struct {
	playlists map[string]*listenbrainz.Playlist
}

func (f *fakeListenBrainz) Playlist(_ context.Context, id string) (*listenbrainz.Playlist, error) {
	if p, ok := f.playlists[id]; ok {
		return p, nil
	}
	return nil, errors.New("listenbrainz: playlist not found")
}

func weekly() *fakeListenBrainz {
	return &fakeListenBrainz{playlists: map[string]*listenbrainz.Playlist{
		lbID: {ID: lbID, Name: "Weekly Exploration", Patch: "weekly-exploration", Tracks: []track.Track{
			tr("Barracuda", "Heart", 261495), tr("Uprising", "Muse", 304840), tr("Unknown", "Nobody", 1000),
		}},
	}}
}

func TestResolveListsAListenBrainzPlaylist(t *testing.T) {
	r := newRig(t)
	r.have("Singles/Muse/Uprising.flac", flacmeta.Tags{Title: "Uprising", Artists: []string{"Muse"}})
	if err := r.run("resolve", lbLink); err != nil {
		t.Fatal(err)
	}
	out := r.out.String()
	for _, want := range []string{
		"Weekly Exploration (playlist, 3 tracks)",
		"Heart - Barracuda", "USSM10009075", "Singles/Muse/Uprising.flac", "Nobody - Unknown",
		"1 need", "1 have", "1 no match",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output is missing %q:\n%s", want, out)
		}
	}
}

func TestGetOfAListenBrainzPlaylistWritesNoM3U(t *testing.T) {
	r := newRig(t)
	if err := r.run("get", lbLink); err != nil {
		t.Fatalf("get: %v\n%s", err, r.errw.String())
	}
	if !r.exists("Singles/Heart/Barracuda.flac") {
		t.Fatal("the needed track was not downloaded")
	}
	if lists, _ := filepath.Glob(filepath.Join(r.root, "Singles", "*.m3u")); len(lists) > 0 {
		t.Errorf("wrote %v; a ListenBrainz playlist gets no M3U", lists)
	}
}

func TestAListenBrainzLinkThatIsNotAPlaylistIsRefused(t *testing.T) {
	r := newRig(t)
	err := r.run("resolve", "https://listenbrainz.org/user/listener/")
	if err == nil || !strings.Contains(err.Error(), "only playlist links") {
		t.Errorf("err = %v", err)
	}
}
