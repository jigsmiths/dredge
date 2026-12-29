package main

import (
	"context"
	"log/slog"
	"slices"

	"github.com/jigsmiths/dredge/internal/jobs"
	"github.com/jigsmiths/dredge/internal/listenbrainz"
	"github.com/jigsmiths/dredge/internal/musicbrainz"
	"github.com/jigsmiths/dredge/internal/track"
)

type recordingFinder interface {
	FindRecording(ctx context.Context, artist, title string) (listenbrainz.Recording, error)
}

type recordingDetails interface {
	Recording(ctx context.Context, mbid string) (musicbrainz.Recording, error)
}

type songLookup struct {
	finder     recordingFinder
	recordings recordingDetails
	fallback   jobs.Lookup
}

func (l songLookup) Lookup(ctx context.Context, t track.Track) (track.Track, bool, error) {
	if len(t.Artists) > 0 {
		found, ok, err := l.find(ctx, t)
		switch {
		case ctx.Err() != nil:
			return t, false, ctx.Err()
		case err != nil:
			slog.Warn("cannot look a song up on ListenBrainz, so asking Deezer", "title", t.Title, "err", err)
		case ok:
			return found, true, nil
		}
	}
	return l.fallback.Lookup(ctx, t)
}

func (l songLookup) find(ctx context.Context, t track.Track) (track.Track, bool, error) {
	hit, err := l.finder.FindRecording(ctx, t.Artists[0], t.Title)
	if err != nil || hit.MBID == "" {
		return t, false, err
	}
	r, err := l.recordings.Recording(ctx, hit.MBID)
	if err != nil {
		return t, false, err
	}
	if reason := mismatchReason(t, r); reason != "" {
		slog.Info("dropped the recording ListenBrainz found, so asking Deezer", "title", t.Title, "reason", reason, "recording", hit.MBID, "found", r.Title, "note", r.Note)
		return t, false, nil
	}
	t.Title, t.Artists, t.Album, t.DurationMS, t.ISRC = r.Title, r.Artists, hit.Release, r.DurationMS, r.ISRC
	return t, true, nil
}

func mismatchReason(want track.Track, r musicbrainz.Recording) string {
	switch {
	case track.NormTitle(want.Title) != track.NormTitle(r.Title):
		return "another title"
	// MusicBrainz often marks a live take only in the note, not in the title
	case track.IsOtherVersion("("+r.Note+")") && !track.IsOtherVersion(want.Title):
		return "another version"
	case !slices.Contains(track.NormArtists(r.Artists), track.NormArtist(want.Artists[0])):
		return "another artist"
	case r.DurationMS <= 0 && r.ISRC == "":
		return "no length or ISRC"
	}
	return ""
}
