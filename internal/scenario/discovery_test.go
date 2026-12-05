package scenario

import (
	"net/http"
	"slices"
	"testing"
	"time"
)

func TestAUserGetsAWeeklyDiscoveryWhenListenBrainzMakesNoPlaylists(t *testing.T) {
	w := newWorld(t)
	air, moby, daft := song("Air", "Sexy Boy"), song("Moby", "Porcelain"), song("Daft Punk", "Digital Love")
	w.cat.stockAsTopTracks(song("Air", "La femme d'argent"), air, song("Moby", "Natural Blues"), moby, song("Daft Punk", "One More Time"), daft)
	w.lb.plays("alice-lb", time.Now().Add(-48*time.Hour), "Royksopp", "Royksopp", "Daft Punk")
	w.lb.alike("Royksopp", "Air", "Daft Punk", "Moby")

	body := `{"navidrome_user":"alice","navidrome_password":"alice-pw","listenbrainz_user":"alice-lb","follow":["weekly-discovery"]}`
	if code, raw := w.call("POST", "/api/recs/users", body); code != http.StatusCreated {
		t.Fatalf("adding alice: %d %s", code, raw)
	}
	w.check()
	if got, want := w.files(), []string{path(air), path(moby)}; !slices.Equal(got, want) {
		t.Fatalf("files = %v, want %v: Daft Punk was played lately, so it is no discovery", got, want)
	}

	w.sync()
	p := w.onlyList("alice")
	if p.Name != "Weekly Discovery (alice)" || !p.Public || p.Owner != "alice" {
		t.Errorf("playlist = %+v", p)
	}
	w.wantList("alice", air, moby)

	st := w.status()
	if pl := st.Users[0].Playlists; len(pl) != 1 || pl[0].Patch != "weekly-discovery" || pl[0].SyncedTracks != 2 {
		t.Errorf("status playlists = %+v", pl)
	}
	if st.Provisional != 2 {
		t.Errorf("status = %+v, want both files on trial like any recommendation", st)
	}

	w.check()
	if js, _ := w.jobs.List(t.Context(), ""); len(js) != 1 {
		t.Errorf("a second check the same week queued again: %+v", js)
	}
}
