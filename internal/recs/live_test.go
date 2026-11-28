package recs

import (
	"context"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/jigsmiths/dredge/internal/navidrome"
)

// TestLiveSync copies a playlist to a real Navidrome, twice. It needs a test
// server: DREDGE_TEST_NAVIDROME_URL, _USER and _PASSWORD, and in _PATHS the
// comma-separated library paths of files that server has indexed.
func TestLiveSync(t *testing.T) {
	url, user, password := os.Getenv("DREDGE_TEST_NAVIDROME_URL"), os.Getenv("DREDGE_TEST_NAVIDROME_USER"), os.Getenv("DREDGE_TEST_NAVIDROME_PASSWORD")
	paths := strings.Split(os.Getenv("DREDGE_TEST_NAVIDROME_PATHS"), ",")
	if os.Getenv("DREDGE_LIVE") == "" || url == "" || len(paths) < 2 {
		t.Skip("set DREDGE_LIVE=1 and the DREDGE_TEST_NAVIDROME_ variables to run against a test Navidrome")
	}
	ctx := context.Background()
	r := newRig(t)
	nd := navidrome.New(url, nil)
	o := r.s.opt
	o.Login = func(ctx context.Context, user, password string) (Session, error) {
		return nd.Login(ctx, user, password)
	}
	r.s = New(o)
	r.lb.lists["live-lb"] = nil

	if _, err := r.s.SaveUser(ctx, UserInput{NavidromeUser: user, Password: password + "-wrong", ListenBrainzUser: "live-lb"}); err == nil {
		t.Fatal("a wrong password was accepted")
	}
	u, err := r.s.SaveUser(ctx, UserInput{NavidromeUser: user, Password: password, ListenBrainzUser: "live-lb"})
	if err != nil {
		t.Fatal(err)
	}

	r.current(u, weekly, paths[0], "Singles/Not/Indexed.flac")
	r.sync()
	cs, _ := r.s.Currents(ctx)
	if len(cs) != 1 || cs[0].NavidromeID == "" || cs[0].Synced != 1 {
		t.Fatalf("after the first sync: %+v", cs)
	}
	sess, err := nd.Login(ctx, user, password)
	if err != nil {
		t.Fatal(err)
	}
	first, err := sess.Playlist(ctx, cs[0].NavidromeID)
	if err != nil || !first.Public || first.Name != "Weekly Exploration ("+user+")" || len(first.SongIDs) != 1 {
		t.Fatalf("playlist = %+v, %v", first, err)
	}

	r.current(u, other, paths[1], paths[0])
	r.sync()
	second, err := sess.Playlist(ctx, cs[0].NavidromeID)
	if err != nil || len(second.SongIDs) != 2 || second.SongIDs[1] != first.SongIDs[0] {
		t.Fatalf("after next week: %+v, %v", second, err)
	}
	if cs2, _ := r.s.Currents(ctx); cs2[0].NavidromeID != cs[0].NavidromeID {
		t.Errorf("a second Navidrome playlist was made: %+v", cs2)
	}

	stars, err := sess.Starred(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("playlist %q has %d songs; the user has %d starred", second.Name, len(second.SongIDs), len(stars))
	if !reflect.DeepEqual(first.Owner, user) {
		t.Errorf("owner = %q", first.Owner)
	}
}
