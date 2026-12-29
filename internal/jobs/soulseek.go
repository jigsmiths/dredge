package jobs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jigsmiths/dredge/internal/download"
	"github.com/jigsmiths/dredge/internal/flacmeta"
	"github.com/jigsmiths/dredge/internal/library"
	"github.com/jigsmiths/dredge/internal/match"
	"github.com/jigsmiths/dredge/internal/mp3meta"
	"github.com/jigsmiths/dredge/internal/resolve"
	"github.com/jigsmiths/dredge/internal/slskd"
	"github.com/jigsmiths/dredge/internal/track"
)

// Soulseek fetches a wanted track the catalogue lacks. The returned file sits
// alone in its own folder, which is removed once the file is filed.
type Soulseek interface {
	Fetch(ctx context.Context, t track.Track, lossyOK bool, progress func(done, total int64)) (string, error)
}

const holdingAnMP3 = "have an MP3, looking for a FLAC"

// a Soulseek job is named after the wanted entry it fetches
const soulseekPrefix = "slskd:"

const (
	defaultSoulseekQueue = 10
	soulseekQueuePoll    = time.Second
)

// queueSoulseek has a wanted track looked for on Soulseek. Only a track with a
// known length is: the length is what tells a fitting file from a wrong one.
func (m *Manager) queueSoulseek(ctx context.Context, w Wanted) {
	if m.deps.Soulseek == nil || w.DurationMS <= 0 || len(w.Artists) == 0 {
		return
	}
	url := soulseekPrefix + strconv.FormatInt(w.ID, 10)
	active, err := m.hasActiveJob(ctx, url)
	if err != nil {
		slog.Error("looking for a Soulseek job", "title", w.Title, "err", err)
		return
	}
	if !active && !m.waitForSoulseekPlace(ctx) {
		return
	}
	_, created, err := m.Create(ctx, url, w.Origin, &Seed{
		Kind: "track", Name: w.Artists[0] + " - " + w.Title + " (Soulseek)",
		Tracks: []Track{{Title: w.Title, Artists: w.Artists, Album: w.Album, ISRC: w.ISRC, Status: TrackPending}},
	})
	if err != nil {
		slog.Error("queueing a Soulseek job", "title", w.Title, "err", err)
		return
	}
	if created {
		slog.Info("soulseek job queued", "title", w.Title, "artist", w.Artists[0])
		m.poke()
	}
}

func (m *Manager) waitForSoulseekPlace(ctx context.Context) bool {
	for {
		n, err := m.queuedSoulseek(ctx)
		if err != nil {
			if ctx.Err() == nil {
				slog.Error("counting queued Soulseek jobs", "err", err)
			}
			return ctx.Err() == nil
		}
		if n < m.deps.SoulseekQueue {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(soulseekQueuePoll):
		}
	}
}

// soulseek runs a Soulseek job: one wanted track, fetched, checked, tagged
// from the wanted entry and filed as a single.
func (m *Manager) soulseek(ctx context.Context, j Job) error {
	d, st := m.deps, m.Store
	if d.Soulseek == nil {
		return errors.New("slskd is not set up")
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(j.URL, soulseekPrefix), 10, 64)
	if err != nil {
		return fmt.Errorf("bad Soulseek job: %w", err)
	}
	w, err := m.GetWanted(ctx, id)
	if errors.Is(err, ErrWantedNotFound) {
		if j.Counts[TrackDone]+j.Counts[TrackHave] > 0 {
			return nil
		}
		return errors.New("the track is no longer wanted")
	}
	if err != nil {
		return err
	}
	if err := st.SetStatus(ctx, j.ID, Running, ""); err != nil {
		return err
	}
	started := time.Now()
	slog.Info("soulseek job started", "job", j.ID, "title", w.Title, "artist", w.Artists[0])
	set := func(status TrackStatus, path string, bytes int64, reason string) {
		if path != "" {
			path = d.Layout.Rel(path)
		}
		if status != TrackDownloading {
			outcome := string(status)
			if status == TrackPending {
				outcome = "stopped"
			}
			args := []any{"job", j.ID, "title", w.Title, "artist", w.Artists[0], "outcome", outcome,
				"took", time.Since(started).Round(time.Millisecond)}
			level := slog.LevelInfo
			switch status {
			case TrackDone, TrackHave:
				args = append(args, "path", path, "bytes", bytes)
			case TrackPending:
			case TrackFailed:
				level = slog.LevelWarn
				args = append(args, "err", reason)
			default:
				level = slog.LevelWarn
				args = append(args, "reason", reason)
			}
			slog.Log(context.Background(), level, "soulseek track finished", args...)
		}
		if err := st.SetTrack(context.WithoutCancel(ctx), j.ID, 0, status, path, bytes, reason); err != nil {
			slog.Error("recording a track", "job", j.ID, "err", err)
		}
	}
	holding := w.LossyPath != ""
	keep := func(reason string) {
		if holding {
			reason = holdingAnMP3 + ": " + reason
		}
		if err := m.CheckedWanted(context.WithoutCancel(ctx), w.ID, reason); err != nil {
			slog.Error("updating a wanted track", "title", w.Title, "err", err)
		}
	}
	done := func(path string, fresh bool) {
		rel := d.Layout.Rel(path)
		origin := latestOrigin(w.Origin, func() (Origin, error) {
			now, err := m.GetWanted(context.WithoutCancel(ctx), w.ID)
			return now.Origin, err
		})
		m.placed(ctx, w.key, rel, origin, fresh)
		if isMP3(path) && fresh {
			if err := m.HoldLossy(context.WithoutCancel(ctx), w.ID, rel, holdingAnMP3); err != nil {
				slog.Error("keeping a wanted track for a FLAC", "title", w.Title, "err", err)
			}
			return
		}
		if holding {
			m.replaceLossy(ctx, w.LossyPath, rel)
		}
		if err := m.DeleteWanted(context.WithoutCancel(ctx), w.ID); err != nil {
			slog.Error("removing a wanted track", "title", w.Title, "err", err)
		}
	}

	t := w.Track()
	if p, ok, err := m.had(ctx, t); err != nil {
		return err
	} else if ok && (!holding || !isMP3(p)) {
		set(TrackHave, p, 0, "")
		done(p, false)
		return nil
	}

	set(TrackDownloading, "", 0, "")
	src, err := d.Soulseek.Fetch(ctx, t, !holding, func(got, total int64) {
		m.setLive(j.ID, 0, progress{got, total})
	})
	switch {
	case ctx.Err() != nil:
		set(TrackPending, "", 0, "")
		return ctx.Err()
	case errors.Is(err, slskd.ErrNoFile):
		reason := "no FLAC on Soulseek fits"
		var nf slskd.NoFile
		if errors.As(err, &nf) {
			reason = nf.Error()
		}
		set(TrackNoMatch, "", 0, reason)
		keep(reason)
		return nil
	case err != nil:
		set(TrackFailed, "", 0, err.Error())
		keep("Soulseek: " + err.Error())
		return nil
	}
	defer func() { _ = os.RemoveAll(filepath.Dir(src)) }()

	dst, size, err := m.file(ctx, t, src)
	if err != nil {
		set(TrackFailed, "", 0, err.Error())
		keep("Soulseek: " + err.Error())
		return nil
	}
	if isMP3(dst) {
		set(TrackDone, dst, size, "from Soulseek as an MP3")
	} else {
		set(TrackDone, dst, size, "from Soulseek")
	}
	done(dst, true)
	return nil
}

// had is the library's file for t, when it has one.
func (m *Manager) had(ctx context.Context, t track.Track) (string, bool, error) {
	lib := m.deps.Library
	if _, err := lib.Scan(ctx, m.deps.Layout); err != nil {
		return "", false, fmt.Errorf("scanning the library: %w", err)
	}
	if t.ISRC != "" {
		if p, ok, err := lib.ByISRC(ctx, t.ISRC); err != nil || ok {
			return p, ok, err
		}
	}
	return lib.ByMeta(ctx, t.Title, t.Artists)
}

// file checks that src is a FLAC of t's length, then writes it with t's tags
// to its place among the singles and indexes it.
func (m *Manager) file(ctx context.Context, t track.Track, src string) (string, int64, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = in.Close() }()
	lossy := isMP3(src)
	durationMS, rewrite := flacmeta.DurationMS, func(in io.Reader, out io.Writer) error {
		return flacmeta.Rewrite(in, out, flacmeta.Tags{Title: t.Title, Artists: t.Artists, Album: t.Album, AlbumArtist: t.Artists[0], ISRC: t.ISRC})
	}
	if lossy {
		durationMS, rewrite = mp3meta.DurationMS, func(in io.Reader, out io.Writer) error {
			return mp3meta.Rewrite(in, out, mp3meta.Tags{Title: t.Title, Artists: t.Artists, Album: t.Album, AlbumArtist: t.Artists[0], ISRC: t.ISRC})
		}
	}
	got, err := durationMS(in)
	if err != nil {
		return "", 0, err
	}
	if diff := got - t.DurationMS; got == 0 || diff > match.DurationToleranceMS || diff < -match.DurationToleranceMS {
		return "", 0, fmt.Errorf("the file is %s long, wanted %s", ms(got), ms(t.DurationMS))
	}
	if _, err := in.Seek(0, 0); err != nil {
		return "", 0, err
	}

	dst := m.deps.Layout.Path(library.Single, t)
	if lossy {
		dst = strings.TrimSuffix(dst, ".flac") + ".mp3"
	}
	if library.Exists(dst) {
		return "", 0, fmt.Errorf("a file is already at %s", dst)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", 0, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".dredge-*.part")
	if err != nil {
		return "", 0, err
	}
	placed := false
	defer func() {
		if !placed {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if err := rewrite(in, tmp); err != nil {
		return "", 0, fmt.Errorf("tagging: %w", err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		return "", 0, err
	}
	if err := tmp.Close(); err != nil {
		return "", 0, err
	}
	if err := library.MoveWithoutReplacing(tmp.Name(), dst); errors.Is(err, fs.ErrExist) {
		return "", 0, fmt.Errorf("a file is already at %s", dst)
	} else if err != nil {
		return "", 0, err
	}
	placed = true

	var size int64
	if fi, err := os.Stat(dst); err == nil {
		size = fi.Size()
	}
	entry := library.Entry{Path: dst, ISRC: t.ISRC, Title: t.Title, Artists: t.Artists}
	if err := m.deps.Library.Add(context.WithoutCancel(ctx), entry); err != nil {
		return "", 0, fmt.Errorf("filed at %s but not indexed: %w", dst, err)
	}
	return dst, size, nil
}

func (m *Manager) replaceLossy(ctx context.Context, oldRel, newRel string) {
	ctx = context.WithoutCancel(ctx)
	playlists, err := m.ReplacePath(ctx, oldRel, newRel)
	if err != nil {
		slog.Error("pointing playlists at the FLAC", "from", oldRel, "to", newRel, "err", err)
	}
	for _, playlist := range playlists {
		if !writesM3U(playlist) {
			continue
		}
		if err := m.rewriteM3U(ctx, playlist); err != nil {
			slog.Error("pointing a playlist file at the FLAC", "playlist", playlist, "err", err)
		}
	}
	old := filepath.Join(m.deps.Layout.Root, filepath.FromSlash(oldRel))
	if !library.Exists(old) {
		return
	}
	if _, err := m.deps.Layout.Trash(old); err != nil {
		slog.Error("moving the MP3 to the trash", "path", oldRel, "err", err)
		return
	}
	slog.Info("a FLAC replaced an MP3", "mp3", oldRel, "flac", newRel)
}

func (m *Manager) replacedMP3(ctx context.Context, w Wanted, results []download.Result) {
	if len(results) == 1 && results[0].Outcome == download.LossyOnly {
		if err := m.SetCatalogue(context.WithoutCancel(ctx), w.ID, CatalogueLossy); err != nil {
			slog.Error("marking a wanted track lossy in the catalogue", "title", w.Title, "err", err)
		}
		return
	}
	if len(results) != 1 || results[0].Outcome != download.Downloaded || isMP3(results[0].Path) {
		return
	}
	m.replaceLossy(ctx, w.LossyPath, m.deps.Layout.Rel(results[0].Path))
	if err := m.DeleteWanted(context.WithoutCancel(ctx), w.ID); err != nil {
		slog.Error("removing a wanted track", "title", w.Title, "err", err)
	}
}

func isMP3(path string) bool { return strings.EqualFold(filepath.Ext(path), ".mp3") }

type losslessOnly struct{ resolve.Library }

func (l losslessOnly) ByISRC(ctx context.Context, isrc string) (string, bool, error) {
	return lossless(l.Library.ByISRC(ctx, isrc))
}

func (l losslessOnly) ByMeta(ctx context.Context, title string, artists []string) (string, bool, error) {
	return lossless(l.Library.ByMeta(ctx, title, artists))
}

func lossless(path string, ok bool, err error) (string, bool, error) {
	if ok && isMP3(path) {
		return "", false, err
	}
	return path, ok, err
}

func ms(n int) time.Duration { return (time.Duration(n) * time.Millisecond).Round(time.Second) }
