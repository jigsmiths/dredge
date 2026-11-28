package recs

import (
	"context"
	"testing"
)

func TestStatusShowsUsersPlaylistsAndWhatExpiresNext(t *testing.T) {
	r := expiring(t)
	r.provisional(uprising)
	r.provisional("Singles/Heart/Alone.flac")
	if err := r.jobs.Keep(context.Background(), "Singles/Heart/Alone.flac"); err != nil {
		t.Fatal(err)
	}
	r.nd.index(uprising)
	r.sync()
	r.expire(t0)

	st, err := r.s.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.Ready != "" || !st.On || st.DryRun || st.GraceDays != 14 || st.CheckedAt != nil {
		t.Errorf("status = %+v", st)
	}
	if len(st.Users) != 1 || st.Users[0].NavidromeUser != "alice" || len(st.Users[0].Playlists) != 1 {
		t.Fatalf("users = %+v", st.Users)
	}
	if p := st.Users[0].Playlists[0]; p.Patch != "weekly-exploration" || p.SyncedTracks != 1 || p.Total != 1 || p.NavidromeID == "" {
		t.Errorf("playlist = %+v", p)
	}
	if st.Provisional != 2 || st.Kept != 1 || st.Trash != 0 {
		t.Errorf("provisional=%d kept=%d trash=%d, want 2, 1, 0", st.Provisional, st.Kept, st.Trash)
	}
	if len(st.Due) != 1 || st.Due[0].Path != barracuda || !st.Due[0].ExpiresAt.Equal(days(14)) {
		t.Errorf("due = %+v, want Barracuda in 14 days", st.Due)
	}

	r.expire(days(14))
	if st, _ := r.s.Status(context.Background()); st.Trash != 1 || st.Provisional != 1 || len(st.Due) != 0 {
		t.Errorf("after expiry: %+v", st)
	}
}

func TestStatusIsOffWithoutUsers(t *testing.T) {
	r := newRig(t)
	st, err := r.s.Status(context.Background())
	if err != nil || st.On || len(st.Users) != 0 || st.Due == nil {
		t.Errorf("status = %+v, %v", st, err)
	}
	r.poll()
	if st, _ := r.s.Status(context.Background()); st.CheckedAt == nil {
		t.Error("checked_at is not set after a look")
	}
}
