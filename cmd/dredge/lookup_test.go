package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/jigsmiths/dredge/internal/listenbrainz"
	"github.com/jigsmiths/dredge/internal/musicbrainz"
	"github.com/jigsmiths/dredge/internal/track"
)

type fakeFinder struct {
	found listenbrainz.Recording
	err   error
}

func (f fakeFinder) FindRecording(context.Context, string, string) (listenbrainz.Recording, error) {
	return f.found, f.err
}

type fakeRecordings struct {
	byMBID map[string]musicbrainz.Recording
	err    error
}

func (f fakeRecordings) Recording(_ context.Context, mbid string) (musicbrainz.Recording, error) {
	return f.byMBID[mbid], f.err
}

type fakeDeezer struct{ asked int }

func (f *fakeDeezer) Lookup(_ context.Context, t track.Track) (track.Track, bool, error) {
	f.asked++
	t.Album = "from Deezer"
	return t, true, nil
}

var (
	typed       = track.Track{Title: "karma police", Artists: []string{"radiohead"}}
	karmaPolice = musicbrainz.Recording{Title: "Karma Police", Artists: []string{"Radiohead"}, DurationMS: 262133, ISRC: "GBAYE9701368"}
	mapped      = fakeFinder{found: listenbrainz.Recording{MBID: "m1", Release: "OK Computer"}}
)

func recordings(r musicbrainz.Recording) fakeRecordings {
	return fakeRecordings{byMBID: map[string]musicbrainz.Recording{"m1": r}}
}

func TestLookupTakesTheRecordingListenBrainzFinds(t *testing.T) {
	dz := &fakeDeezer{}
	got, ok, err := songLookup{finder: mapped, recordings: recordings(karmaPolice), fallback: dz}.Lookup(context.Background(), typed)
	want := track.Track{Title: "Karma Police", Artists: []string{"Radiohead"}, Album: "OK Computer", DurationMS: 262133, ISRC: "GBAYE9701368"}
	if err != nil || !ok || !reflect.DeepEqual(got, want) || dz.asked != 0 {
		t.Errorf("got %+v, %v, %v, asked Deezer %d times; want %+v", got, ok, err, dz.asked, want)
	}
}

func TestLookupTakesTheReleaseOnAnotherFormat(t *testing.T) {
	physical := karmaPolice
	physical.Note = "physical version"
	dz := &fakeDeezer{}
	got, ok, err := songLookup{finder: mapped, recordings: recordings(physical), fallback: dz}.Lookup(context.Background(), typed)
	if err != nil || !ok || got.ISRC != physical.ISRC || dz.asked != 0 {
		t.Errorf("got %+v, %v, %v, asked Deezer %d times", got, ok, err, dz.asked)
	}
}

func TestLookupLogsWhyItDropsARecording(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	live := karmaPolice
	live.Note = "live, 2003-08-23"
	_, _, _ = songLookup{finder: mapped, recordings: recordings(live), fallback: &fakeDeezer{}}.Lookup(context.Background(), typed)
	for _, want := range []string{`reason="another version"`, "recording=m1", `note="live, 2003-08-23"`} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("log %q lacks %s", buf.String(), want)
		}
	}
}

func TestLookupKeepsALiveVersionThatWasAskedFor(t *testing.T) {
	live := karmaPolice
	live.Title, live.Note = "Karma Police (live)", "live, 2003-08-23"
	ask := track.Track{Title: "Karma Police (Live)", Artists: []string{"Radiohead"}}
	dz := &fakeDeezer{}
	got, ok, err := songLookup{finder: mapped, recordings: recordings(live), fallback: dz}.Lookup(context.Background(), ask)
	if err != nil || !ok || got.DurationMS != live.DurationMS || dz.asked != 0 {
		t.Errorf("got %+v, %v, %v, asked Deezer %d times", got, ok, err, dz.asked)
	}
}

func TestLookupAsksDeezerWhenListenBrainzHasNoSureAnswer(t *testing.T) {
	with := func(change func(*musicbrainz.Recording)) fakeRecordings {
		r := karmaPolice
		change(&r)
		return recordings(r)
	}
	for name, l := range map[string]songLookup{
		"not found":          {finder: fakeFinder{}, recordings: recordings(karmaPolice)},
		"ListenBrainz fails": {finder: fakeFinder{err: errors.New("status 503")}, recordings: recordings(karmaPolice)},
		"MusicBrainz fails":  {finder: mapped, recordings: fakeRecordings{err: errors.New("HTTP 503")}},
		"no such recording":  {finder: mapped, recordings: fakeRecordings{}},
		"another title":      {finder: mapped, recordings: with(func(r *musicbrainz.Recording) { r.Title = "Karma Chameleon" })},
		"another artist":     {finder: mapped, recordings: with(func(r *musicbrainz.Recording) { r.Artists = []string{"A Cover Band"} })},
		"noted as live":      {finder: mapped, recordings: with(func(r *musicbrainz.Recording) { r.Note = "live, 2003-08-23: Alpine Valley" })},
		"no length or ISRC":  {finder: mapped, recordings: with(func(r *musicbrainz.Recording) { r.DurationMS, r.ISRC = 0, "" })},
	} {
		t.Run(name, func(t *testing.T) {
			dz := &fakeDeezer{}
			l.fallback = dz
			got, ok, err := l.Lookup(context.Background(), typed)
			if err != nil || !ok || got.Album != "from Deezer" || got.Title != typed.Title || dz.asked != 1 {
				t.Errorf("got %+v, %v, %v, asked Deezer %d times; want Deezer asked for the song as typed", got, ok, err, dz.asked)
			}
		})
	}
}

func TestLookupStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	dz := &fakeDeezer{}
	l := songLookup{finder: fakeFinder{err: ctx.Err()}, recordings: fakeRecordings{}, fallback: dz}
	if _, _, err := l.Lookup(ctx, typed); !errors.Is(err, context.Canceled) || dz.asked != 0 {
		t.Errorf("err = %v, asked Deezer %d times", err, dz.asked)
	}
}
