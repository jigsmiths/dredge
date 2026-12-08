package recs

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/text/unicode/norm"

	"github.com/jigsmiths/dredge/internal/jobs"
)

const other = "https://listenbrainz.org/playlist/a6a9d3c7-23d4-40aa-8049-c6f39cddc9b3"

var t0 = time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)

func days(n int) time.Time { return t0.Add(time.Duration(n) * 24 * time.Hour) }

func (r *rig) file(rel, content string) {
	r.t.Helper()
	p := filepath.Join(r.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) provisional(rel string) {
	r.t.Helper()
	r.file(rel, "audio of "+rel)
	if err := r.jobs.AddProvisional(context.Background(), rel, int64(len("audio of "+rel))); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) exists(rel string) bool {
	_, err := os.Stat(filepath.Join(r.root, filepath.FromSlash(rel)))
	return err == nil
}

func (r *rig) rows() map[string]jobs.Provisional {
	r.t.Helper()
	ps, err := r.jobs.ListProvisional(context.Background())
	if err != nil {
		r.t.Fatal(err)
	}
	out := map[string]jobs.Provisional{}
	for _, p := range ps {
		out[p.Path] = p
	}
	return out
}

func (r *rig) expire(now time.Time) {
	r.t.Helper()
	if err := r.s.Expire(context.Background(), now); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) live() {
	r.t.Helper()
	if err := r.s.SaveSettings(context.Background(), Settings{GraceDays: 14, DryRun: false, CheckInterval: "6h"}); err != nil {
		r.t.Fatal(err)
	}
}

func expiring(t *testing.T) *rig {
	r := newRig(t)
	r.live()
	r.provisional(barracuda)
	r.nd.index(barracuda)
	r.current(r.user("alice"), weekly, uprising)
	return r
}

func TestNothingIsTrashedWhenNavidromeKnowsTheLibraryByOtherPaths(t *testing.T) {
	r := newRig(t)
	r.live()
	r.provisional(barracuda)
	r.current(r.user("alice"), weekly, uprising)
	r.nd.index("music/" + barracuda)
	r.nd.mu.Lock()
	r.nd.starred["alice"] = []string{"music/" + barracuda}
	r.nd.mu.Unlock()
	r.expire(t0)
	r.expire(days(30))
	if !r.exists(barracuda) || r.exists(".dredge-trash/"+barracuda) {
		t.Error("a file Navidrome does not know by dredge's path was moved")
	}
	if _, ok := r.rows()[barracuda]; !ok {
		t.Error("the file was dropped from the provisional table")
	}
	st, err := r.s.Status(context.Background())
	if err != nil || st.Unindexed != 1 {
		t.Errorf("status unindexed = %d, %v; want the mismatch to show", st.Unindexed, err)
	}
}

func TestAFileNavidromeHasNotIndexedIsNotTrashedInADryRunEither(t *testing.T) {
	r := newRig(t)
	r.provisional(barracuda)
	r.current(r.user("alice"), weekly, uprising)
	r.expire(t0)
	r.expire(days(30))
	if st, _ := r.s.Status(context.Background()); st.Unindexed != 1 || !r.exists(barracuda) {
		t.Errorf("unindexed = %d, exists = %v", st.Unindexed, r.exists(barracuda))
	}
}

func TestAFileInACurrentPlaylistStays(t *testing.T) {
	r := newRig(t)
	r.live()
	r.provisional(barracuda)
	r.current(r.user("alice"), weekly, barracuda)
	r.expire(t0)
	r.expire(days(60))
	if !r.exists(barracuda) || r.rows()[barracuda].UnlistedAt != nil {
		t.Errorf("exists=%v row=%+v, want it left alone", r.exists(barracuda), r.rows()[barracuda])
	}
}

func TestAFileExpiresOnlyAfterTheGracePeriod(t *testing.T) {
	r := expiring(t)
	r.file("Singles/Heart/Alone.flac", "someone's own file")
	r.expire(t0)
	if u := r.rows()[barracuda].UnlistedAt; u == nil || !u.Equal(t0) {
		t.Fatalf("row = %+v, want it noted as unlisted since the first look", r.rows()[barracuda])
	}
	r.expire(days(13))
	if !r.exists(barracuda) {
		t.Fatal("removed before the grace period ended")
	}
	r.expire(days(14))
	if r.exists(barracuda) {
		t.Error("still in the library after the grace period")
	}
	if !r.exists(".dredge-trash/" + barracuda) {
		t.Error("not in the trash folder: it must be moved, not deleted")
	}
	if _, ok := r.rows()[barracuda]; ok {
		t.Error("still listed as provisional")
	}
	if !r.exists("Singles/Heart/Alone.flac") {
		t.Error("a file next to it that dredge never fetched is gone")
	}
}

func TestAnExpiredTrackTakesItsEmptyFoldersWithIt(t *testing.T) {
	r := newRig(t)
	r.live()
	const track = "Singles/Heart/Little Queen/Barracuda.flac"
	r.provisional(track)
	r.nd.index(track)
	r.current(r.user("alice"), weekly, uprising)
	r.expire(t0)
	r.expire(days(14))
	if r.exists("Singles/Heart") {
		t.Error("the empty artist folder is still there")
	}
	if !r.exists("Singles") {
		t.Error("the singles folder itself was removed")
	}
	r.expire(days(21))
	if r.exists(".dredge-trash") {
		t.Error("the emptied trash left folders behind")
	}
}

func TestADryRunMovesNothing(t *testing.T) {
	r := expiring(t)
	if err := r.s.SaveSettings(context.Background(), Settings{GraceDays: 14, DryRun: true, CheckInterval: "6h"}); err != nil {
		t.Fatal(err)
	}
	r.expire(t0)
	r.expire(days(30))
	if !r.exists(barracuda) || r.exists(".dredge-trash/"+barracuda) {
		t.Error("a dry run moved the file")
	}
	if _, ok := r.rows()[barracuda]; !ok {
		t.Error("a dry run forgot the file")
	}
	due, err := r.s.Due(context.Background())
	if err != nil || len(due) != 1 || due[0].Path != barracuda || !due[0].ExpiresAt.Equal(days(14)) {
		t.Errorf("due = %+v, %v", due, err)
	}
}

func TestAStarByAnyUserKeepsTheFile(t *testing.T) {
	r := expiring(t)
	r.user("bob")
	r.nd.index(barracuda)
	r.nd.mu.Lock()
	r.nd.starred["bob"] = []string{barracuda}
	r.nd.mu.Unlock()
	r.expire(t0)
	r.expire(days(30))
	if !r.exists(barracuda) || r.rows()[barracuda].KeptAt == nil {
		t.Errorf("exists=%v row=%+v, want it kept", r.exists(barracuda), r.rows()[barracuda])
	}
}

func TestAStarIsSeenWhenNavidromeSpellsTheAccentAnotherWay(t *testing.T) {
	const halo = "Singles/Beyoncé/Halo.flac"
	asNavidromeHasIt := norm.NFD.String(halo)
	r := newRig(t)
	r.live()
	r.provisional(halo)
	r.current(r.user("alice"), weekly, uprising)
	r.nd.index(asNavidromeHasIt)
	r.nd.mu.Lock()
	r.nd.starred["alice"] = []string{asNavidromeHasIt}
	r.nd.mu.Unlock()
	r.expire(t0)
	r.expire(days(30))
	if !r.exists(halo) || r.rows()[halo].KeptAt == nil {
		t.Errorf("exists=%v row=%+v, want it kept", r.exists(halo), r.rows()[halo])
	}
}

func unfollowed(t *testing.T, change UserInput) *rig {
	r := newRig(t)
	r.live()
	r.provisional(barracuda)
	r.nd.index(barracuda, uprising)
	u := r.user("alice")
	r.current(u, weekly, barracuda)
	r.sync()
	change.ID, change.NavidromeUser = u.ID, "alice"
	if _, err := r.s.SaveUser(context.Background(), change); err != nil {
		t.Fatal(err)
	}
	stillListed := []jobs.Member{
		{Pos: 0, Title: "Barracuda", Artists: []string{"Heart"}, Path: barracuda},
		{Pos: 1, Title: "Uprising", Artists: []string{"Muse"}, Path: uprising},
	}
	if err := r.jobs.ReplaceMembersKeepingPaths(context.Background(), weekly, stillListed); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *rig) leftToExpire(what string) {
	r.t.Helper()
	r.sync()
	if p := r.onlyList(); len(p.SongIDs) != 1 || p.SongIDs[0] != "song-"+barracuda {
		r.t.Errorf("%s: the Navidrome playlist changed to %v", what, p.SongIDs)
	}
	r.expire(t0)
	r.expire(days(14))
	if r.exists(barracuda) {
		r.t.Errorf("%s: its track never expired", what)
	}
	if st, err := r.s.Status(context.Background()); err != nil || len(st.Users) != 1 || len(st.Users[0].Playlists) != 0 {
		r.t.Errorf("%s: status = %+v, %v; want no playlist shown", what, st.Users, err)
	}
}

func TestAnUnfollowedPlaylistIsLeftAloneAndItsTracksExpire(t *testing.T) {
	r := unfollowed(t, UserInput{ListenBrainzUser: "alice-lb"})
	if _, err := r.conn.Exec(`DELETE FROM rec_followed_types`); err != nil {
		t.Fatal(err)
	}
	r.leftToExpire("unfollowed")
}

func TestAnotherListenBrainzUserDropsTheOldUsersPlaylists(t *testing.T) {
	r := unfollowed(t, UserInput{ListenBrainzUser: "bob-lb"})
	r.leftToExpire("other ListenBrainz user")
	cs, err := r.s.Currents(context.Background())
	if err != nil || len(cs) != 1 || cs[0].NavidromeID == "" {
		t.Errorf("rows = %+v, %v; want the Navidrome playlist remembered for the next one", cs, err)
	}
}

func TestAKeptFileNeverExpires(t *testing.T) {
	r := expiring(t)
	if err := r.jobs.Keep(context.Background(), barracuda); err != nil {
		t.Fatal(err)
	}
	r.expire(t0)
	r.expire(days(30))
	if !r.exists(barracuda) {
		t.Error("a kept file was removed")
	}
}

func TestComingBackIntoAPlaylistStartsTheClockAgain(t *testing.T) {
	r := expiring(t)
	u, _ := r.s.Users(context.Background())
	r.expire(t0)
	r.current(u[0], other, barracuda)
	r.expire(days(10))
	if r.rows()[barracuda].UnlistedAt != nil {
		t.Fatal("still counted as unlisted while a current playlist has it")
	}
	r.current(u[0], weekly, uprising)
	r.expire(days(20))
	r.expire(days(30))
	if !r.exists(barracuda) {
		t.Error("removed 10 days after leaving its second playlist")
	}
	r.expire(days(34))
	if r.exists(barracuda) {
		t.Error("still there 14 days after leaving its second playlist")
	}
}

func TestNothingExpiresWhenAUsersStarsCannotBeRead(t *testing.T) {
	r := expiring(t)
	r.expire(t0)
	r.nd.mu.Lock()
	r.nd.passwords["alice"] = "changed"
	r.nd.mu.Unlock()
	if err := r.s.Expire(context.Background(), days(30)); err == nil {
		t.Error("want an error")
	}
	if !r.exists(barracuda) {
		t.Error("removed without knowing whether it was starred")
	}
}

func TestNothingExpiresWithoutUsers(t *testing.T) {
	r := newRig(t)
	r.live()
	r.provisional(barracuda)
	r.expire(t0)
	r.expire(days(30))
	if !r.exists(barracuda) {
		t.Error("removed with no users set up")
	}
}

func TestAFileSomeoneReplacedIsNoLongerDredges(t *testing.T) {
	r := expiring(t)
	r.expire(t0)
	r.file(barracuda, "a different file that someone put here themselves")
	r.expire(days(30))
	if !r.exists(barracuda) || r.exists(".dredge-trash/"+barracuda) {
		t.Error("a file that is not the one dredge wrote was moved")
	}
	if _, ok := r.rows()[barracuda]; ok {
		t.Error("still listed as provisional")
	}
}

func TestAMovedFileDropsOutOfTheTable(t *testing.T) {
	r := expiring(t)
	if err := os.Rename(filepath.Join(r.root, barracuda), filepath.Join(r.root, "Barracuda.flac")); err != nil {
		t.Fatal(err)
	}
	r.expire(t0)
	r.expire(days(30))
	if _, ok := r.rows()[barracuda]; ok || !r.exists("Barracuda.flac") {
		t.Errorf("rows = %+v, moved file exists = %v", r.rows(), r.exists("Barracuda.flac"))
	}
}

func TestTheTrashIsEmptiedAfterAWeek(t *testing.T) {
	r := expiring(t)
	r.file(".dredge-trash/Singles/Mine.flac", "put here by hand")
	r.expire(t0)
	r.expire(days(14))
	r.expire(days(20))
	if !r.exists(".dredge-trash/" + barracuda) {
		t.Fatal("purged before a week in the trash")
	}
	r.expire(days(21))
	if r.exists(".dredge-trash/" + barracuda) {
		t.Error("still in the trash after a week")
	}
	if !r.exists(".dredge-trash/Singles/Mine.flac") {
		t.Error("a file dredge did not put in the trash was deleted")
	}
}

func TestAStarredFileNavidromeListsButDredgeNeverFetchedIsIgnored(t *testing.T) {
	r := expiring(t)
	r.nd.mu.Lock()
	r.nd.indexed["Singles/Heart/Alone.flac"] = "song-alone"
	r.nd.starred["alice"] = []string{"Singles/Heart/Alone.flac"}
	r.nd.mu.Unlock()
	r.expire(t0)
	if len(r.rows()) != 1 {
		t.Errorf("rows = %+v, want only the file dredge fetched", r.rows())
	}
}

func TestAFileOfUnknownSizeIsNeverTrashed(t *testing.T) {
	r := newRig(t)
	r.live()
	r.file(barracuda, "audio")
	if err := r.jobs.AddProvisional(context.Background(), barracuda, 0); err != nil {
		t.Fatal(err)
	}
	r.nd.index(barracuda)
	r.current(r.user("alice"), weekly, uprising)
	r.expire(t0)
	r.expire(days(30))
	if !r.exists(barracuda) || r.exists(".dredge-trash/"+barracuda) {
		t.Error("a file whose size dredge never recorded was moved")
	}
}

func TestTrashingNeverReplacesAFileAlreadyInTheTrash(t *testing.T) {
	r := expiring(t)
	r.file(".dredge-trash/"+barracuda, "an earlier copy")
	r.expire(t0)
	r.expire(days(14))
	got, err := os.ReadFile(filepath.Join(r.root, ".dredge-trash", filepath.FromSlash(barracuda)))
	if err != nil || string(got) != "an earlier copy" {
		t.Errorf("earlier trash copy = %q, %v", got, err)
	}
	if r.exists(barracuda) {
		t.Error("the file was not moved beside the earlier copy")
	}
	matches, _ := filepath.Glob(filepath.Join(r.root, ".dredge-trash", filepath.Dir(filepath.FromSlash(barracuda)), "*"))
	if len(matches) != 2 {
		t.Errorf("trash holds %v, want the earlier copy and the new one", matches)
	}
}

func TestMoveWithoutReplacingRefusesAnExistingDestination(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
	for p, c := range map[string]string{src: "new", dst: "old"} {
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := moveWithoutReplacing(src, dst); err == nil {
		t.Fatal("want an error when the destination exists")
	}
	if got, _ := os.ReadFile(dst); string(got) != "old" {
		t.Errorf("destination = %q, want it untouched", got)
	}
	if _, err := os.Stat(src); err != nil {
		t.Errorf("source is gone: %v", err)
	}
}

func TestATrashRowWhoseFileNeverArrivedIsForgotten(t *testing.T) {
	r := expiring(t)
	if err := r.s.st.trash(context.Background(), ".dredge-trash/Singles/Lost.flac", "Singles/Lost.flac", t0); err != nil {
		t.Fatal(err)
	}
	r.expire(days(8))
	old, err := r.s.st.trashedBefore(context.Background(), days(30))
	if err != nil || len(old) != 0 {
		t.Errorf("trash rows = %v, %v; want none", old, err)
	}
}
