package listenbrainz

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestLivePlaylist(t *testing.T) {
	if os.Getenv("DREDGE_LIVE") == "" {
		t.Skip("set DREDGE_LIVE=1 to talk to ListenBrainz")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	// a yearly playlist, which does not expire as the weekly ones do
	got, err := New("", nil).Playlist(ctx, "a6a9d3c7-23d4-40aa-8049-c6f39cddc9b3")
	if err != nil {
		t.Fatal(err)
	}
	if got.Patch != "top-discoveries-of-2022" || len(got.Tracks) == 0 {
		t.Fatalf("playlist = %q, patch %q, %d tracks", got.Name, got.Patch, len(got.Tracks))
	}
	if tr := got.Tracks[0]; tr.Title == "" || len(tr.Artists) == 0 || tr.SourceID == "" {
		t.Errorf("first track = %+v", tr)
	}
}
