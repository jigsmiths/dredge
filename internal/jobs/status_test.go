package jobs

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jigsmiths/dredge/internal/library"
	"github.com/jigsmiths/dredge/internal/track"
)

type shelf struct {
	*library.Index
	isrcs  map[string]bool
	titles map[string]bool
	err    error
}

func (s shelf) ByISRC(_ context.Context, isrc string) (string, bool, error) {
	return "x.flac", s.isrcs[isrc], s.err
}

func (s shelf) ByMeta(_ context.Context, title string, _ []string) (string, bool, error) {
	return "x.flac", s.titles[title], nil
}

func withShelf(r *rig, s shelf) *Manager {
	d := r.m.deps
	s.Index = library.NewIndex(r.m.db)
	d.Library = s
	return NewManager(r.m.Store, d)
}

func picked(t *testing.T, m *Manager, isrc, title string) Job {
	t.Helper()
	j, _, err := m.SubmitTrack(context.Background(), isrc, title, []string{"Heart"})
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func TestStatusesTellEachStateApart(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	m := withShelf(r, shelf{
		isrcs:  map[string]bool{"USAAA0000001": true, "USAAA0000002": true},
		titles: map[string]bool{"Old Favourite": true},
	})

	done := picked(t, m, "USAAA0000002", "Downloaded")
	if err := m.SetTrack(ctx, done.ID, 0, TrackDone, "Heart/Downloaded.flac", 1, ""); err != nil {
		t.Fatal(err)
	}
	if err := m.SetStatus(ctx, done.ID, Done, ""); err != nil {
		t.Fatal(err)
	}
	queued := picked(t, m, "USAAA0000003", "Queued")
	running := picked(t, m, "USAAA0000004", "Running")
	if err := m.SetStatus(ctx, running.ID, Running, ""); err != nil {
		t.Fatal(err)
	}
	if err := m.SetTrack(ctx, running.ID, 0, TrackDownloading, "", 0, ""); err != nil {
		t.Fatal(err)
	}
	if err := m.Want(ctx, "Nicole Kidman", []string{"ADÉLA"}); err != nil {
		t.Fatal(err)
	}

	got, err := m.Statuses(ctx, []SearchHit{
		{ISRC: "USAAA0000001", Title: "In The Library", Artists: []string{"Heart"}},
		{ISRC: "USAAA0000002", Title: "Downloaded", Artists: []string{"Heart"}},
		{ISRC: "USAAA0000003", Title: "Queued", Artists: []string{"Heart"}},
		{ISRC: "USAAA0000004", Title: "Running", Artists: []string{"Heart"}},
		{Title: "nicole kidman", Artists: []string{"Adela"}},
		{Title: "Old Favourite", Artists: []string{"Heart"}},
		{ISRC: "USAAA0000009", Title: "Brand New", Artists: []string{"Heart"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []SearchStatus{
		{State: StateHave},
		{State: StateDownloaded, JobID: done.ID},
		{State: StateQueued, JobID: queued.ID},
		{State: StateDownloading, JobID: running.ID},
		{State: StateWanted},
		{State: StateHave},
		{State: StateNew},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("statuses =\n %+v\nwant\n %+v", got, want)
	}
}

func TestStatusesFindAWantedSongByISRCUnderAnotherTitle(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	m := withShelf(r, shelf{})
	if err := m.AddWanted(ctx, track.Track{Title: "Barracuda (Remastered)", Artists: []string{"Heart"}, ISRC: "USAAA0000006"}, "no_match"); err != nil {
		t.Fatal(err)
	}
	got, err := m.Statuses(ctx, []SearchHit{{ISRC: "usaaa0000006", Title: "Barracuda", Artists: []string{"Heart"}}})
	if err != nil {
		t.Fatal(err)
	}
	if want := []SearchStatus{{State: StateWanted}}; !reflect.DeepEqual(got, want) {
		t.Errorf("statuses = %+v, want %+v", got, want)
	}
}

func TestStatusesReportLibraryAndDatabaseErrors(t *testing.T) {
	ctx := context.Background()
	boom := errors.New("boom")
	r := newRig(t)
	if _, err := withShelf(r, shelf{err: boom}).Statuses(ctx, []SearchHit{{ISRC: "USAAA0000007", Title: "X", Artists: []string{"Heart"}}}); !errors.Is(err, boom) {
		t.Errorf("library error = %v", err)
	}
	m := withShelf(r, shelf{})
	if err := r.m.db.Close(); err != nil {
		t.Fatal(err)
	}
	for _, hits := range [][]SearchHit{{{ISRC: "USAAA0000007", Title: "X"}}, {{Title: "X"}}} {
		if _, err := m.Statuses(ctx, hits); err == nil {
			t.Errorf("Statuses(%+v) on a closed database succeeded", hits)
		}
	}
}

func TestStatusesIgnoreFinishedJobsThatLeftNoFile(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	m := withShelf(r, shelf{})
	j := picked(t, m, "USAAA0000005", "Gone")
	if err := m.SetTrack(ctx, j.ID, 0, TrackFailed, "", 0, "boom"); err != nil {
		t.Fatal(err)
	}
	if err := m.SetStatus(ctx, j.ID, Failed, "boom"); err != nil {
		t.Fatal(err)
	}
	got, err := m.Statuses(ctx, []SearchHit{{ISRC: "USAAA0000005", Title: "Gone", Artists: []string{"Heart"}}})
	if err != nil {
		t.Fatal(err)
	}
	if want := []SearchStatus{{State: StateNew}}; !reflect.DeepEqual(got, want) {
		t.Errorf("statuses = %+v, want %+v", got, want)
	}
}
