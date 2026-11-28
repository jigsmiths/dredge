package main

import (
	"context"
	"testing"

	"github.com/jigsmiths/dredge/internal/flacmeta"
	"github.com/jigsmiths/dredge/internal/jobs"
)

const uprising = "Singles/Muse/Uprising.flac"

// provisionalUprising is a rig whose library holds Uprising only because a
// recommendation listed it.
func provisionalUprising(t *testing.T) (*rig, *jobs.Store) {
	r := newRig(t)
	r.have(uprising, flacmeta.Tags{Title: "Uprising", Artists: []string{"Muse"}})
	st := jobs.NewStore(r.conn)
	if err := st.AddProvisional(context.Background(), uprising, 1); err != nil {
		t.Fatal(err)
	}
	return r, st
}

func kept(t *testing.T, st *jobs.Store) bool {
	t.Helper()
	ps, err := st.ListProvisional(context.Background())
	if err != nil || len(ps) != 1 {
		t.Fatalf("provisional = %+v, %v", ps, err)
	}
	return ps[0].KeptAt != nil
}

func TestGetKeepsAProvisionalFileItFinds(t *testing.T) {
	r, st := provisionalUprising(t)
	if err := r.run("get", link("playlist", playlistID)); err != nil {
		t.Fatalf("get: %v\n%s", err, r.errw.String())
	}
	if !kept(t, st) {
		t.Errorf("Uprising is still provisional after someone asked for a playlist with it:\n%s", r.out.String())
	}
}

func TestResolveLeavesAProvisionalFileAsItIs(t *testing.T) {
	r, st := provisionalUprising(t)
	if err := r.run("resolve", link("playlist", playlistID)); err != nil {
		t.Fatal(err)
	}
	if kept(t, st) {
		t.Error("resolve only lists; it must not keep a provisional file")
	}
}
