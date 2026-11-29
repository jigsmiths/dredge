package recs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jigsmiths/dredge/internal/jobs"
	"github.com/jigsmiths/dredge/internal/navidrome"
)

const (
	// TrashDir is hidden, so neither Navidrome nor dredge's own scan indexes it.
	TrashDir  = ".dredge-trash"
	trashDays = 7
)

type Due struct {
	Path       string    `json:"path"`
	UnlistedAt time.Time `json:"unlisted_at"`
	ExpiresAt  time.Time `json:"expires_at"`
}

func (s store) trash(ctx context.Context, trashPath, path string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO rec_trash (trash_path, original_path, trashed_at) VALUES (?, ?, ?)`, trashPath, path, at.Unix())
	return err
}

func (s store) trashedBefore(ctx context.Context, t time.Time) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT trash_path FROM rec_trash WHERE trashed_at <= ? ORDER BY trash_path`, t.Unix())
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s store) untrash(ctx context.Context, trashPath string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM rec_trash WHERE trash_path = ?`, trashPath)
	return err
}

func (s *Service) insideLibrary(rel string) (string, bool) {
	root := filepath.Clean(s.opt.Layout.Root)
	p := filepath.Join(root, filepath.FromSlash(rel))
	if rel == "" || root == "." || root == "" || !strings.HasPrefix(p, root+string(filepath.Separator)) {
		return "", false
	}
	return p, true
}

func (s *Service) Due(ctx context.Context) ([]Due, error) {
	set, err := s.st.settings(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.opt.Jobs.ListProvisional(ctx)
	if err != nil {
		return nil, err
	}
	out := []Due{}
	for _, p := range rows {
		if p.KeptAt == nil && p.UnlistedAt != nil {
			out = append(out, Due{p.Path, *p.UnlistedAt, p.UnlistedAt.Add(time.Duration(set.GraceDays) * 24 * time.Hour)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ExpiresAt.Before(out[j].ExpiresAt) })
	return out, nil
}

func (s *Service) Expire(ctx context.Context, now time.Time) error {
	set, err := s.st.settings(ctx)
	if err != nil {
		return err
	}
	users, err := s.st.users(ctx)
	if err != nil || len(users) == 0 {
		return err
	}
	var sessions []Session
	starredIDs := map[string]bool{}
	for _, u := range users {
		sess, err := s.session(ctx, u)
		if err != nil {
			return fmt.Errorf("nothing expires: %s: %w", u.NavidromeUser, err)
		}
		sessions = append(sessions, sess)
		starred, err := sess.Starred(ctx)
		if err != nil {
			return fmt.Errorf("nothing expires: stars of %s: %w", u.NavidromeUser, err)
		}
		for _, song := range starred {
			starredIDs[song.ID] = true
			if err := s.opt.Jobs.Keep(ctx, song.Path); err != nil {
				return err
			}
		}
	}

	currents, err := s.followedCurrents(ctx, users)
	if err != nil {
		return err
	}
	listed := map[string]bool{}
	for _, c := range currents {
		members, err := s.opt.Jobs.Members(ctx, c.Playlist)
		if err != nil {
			return err
		}
		for _, m := range members {
			if m.Path != "" {
				listed[m.Path] = true
			}
		}
	}

	rows, err := s.opt.Jobs.ListProvisional(ctx)
	if err != nil {
		return err
	}
	grace := time.Duration(set.GraceDays) * 24 * time.Hour
	var errs []error
	unindexed := 0
	defer func() {
		s.mu.Lock()
		s.unindexed = unindexed
		s.mu.Unlock()
	}()
	for _, p := range rows {
		if p.KeptAt != nil {
			continue
		}
		file, ok := s.insideLibrary(p.Path)
		if !ok {
			continue
		}
		fi, err := os.Lstat(file)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			errs = append(errs, s.opt.Jobs.DropProvisional(ctx, p.Path))
			continue
		case err != nil:
			errs = append(errs, err)
			continue
		}
		switch {
		case listed[p.Path]:
			if p.UnlistedAt != nil {
				errs = append(errs, s.opt.Jobs.SetUnlisted(ctx, p.Path, nil))
			}
			continue
		case p.UnlistedAt == nil:
			errs = append(errs, s.opt.Jobs.SetUnlisted(ctx, p.Path, &now))
			continue
		case now.Sub(*p.UnlistedAt) < grace:
			continue
		case !p.SizeKnown():
			continue
		case !sameFileDredgeWrote(fi, p):
			slog.Info("a recommendation's file was replaced and is left alone", "path", p.Path)
			errs = append(errs, s.opt.Jobs.DropProvisional(ctx, p.Path))
			continue
		}
		song, known, err := s.indexed(ctx, sessions, p.Path)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !known {
			unindexed++
			slog.Warn("not removed: Navidrome does not know this file by dredge's path, so a star on it could not be seen", "path", p.Path)
			continue
		}
		if starredIDs[song.ID] {
			errs = append(errs, s.opt.Jobs.Keep(ctx, p.Path))
			continue
		}
		if set.DryRun {
			slog.Info("dry run: would remove an unkept recommendation", "path", p.Path, "unlisted", p.UnlistedAt.Format(time.DateOnly))
			continue
		}
		errs = append(errs, s.toTrash(ctx, p.Path, file, now))
	}

	if !set.DryRun {
		errs = append(errs, s.purge(ctx, now))
	}
	return errors.Join(errs...)
}

func sameFileDredgeWrote(fi fs.FileInfo, p jobs.Provisional) bool {
	return fi.Mode().IsRegular() && fi.Size() == p.Size
}

func moveWithoutReplacing(src, dst string) error {
	if err := os.Link(src, dst); err != nil {
		return err
	}
	if err := os.Remove(src); err != nil {
		_ = os.Remove(dst)
		return err
	}
	return nil
}

func (s *Service) belowLibraryRootAndSinglesFolder(dir string) bool {
	root := filepath.Clean(s.opt.Layout.Root)
	return dir != filepath.Join(root, s.opt.Layout.SinglesDir) && strings.HasPrefix(dir, root+string(filepath.Separator))
}

func (s *Service) removeEmptyFoldersAbove(file string) {
	dir := filepath.Dir(file)
	for s.belowLibraryRootAndSinglesFolder(dir) && os.Remove(dir) == nil {
		dir = filepath.Dir(dir)
	}
}

func (s *Service) indexed(ctx context.Context, sessions []Session, path string) (navidrome.Song, bool, error) {
	for _, sess := range sessions {
		song, ok, err := sess.SongByPath(ctx, path)
		if err != nil {
			return navidrome.Song{}, false, err
		}
		if ok {
			return song, true, nil
		}
	}
	return navidrome.Song{}, false, nil
}

func (s *Service) toTrash(ctx context.Context, rel, file string, now time.Time) error {
	trashRel := TrashDir + "/" + rel
	dst, ok := s.insideLibrary(trashRel)
	if !ok {
		return nil
	}
	if _, err := os.Lstat(dst); err == nil {
		ext := filepath.Ext(trashRel)
		trashRel = strings.TrimSuffix(trashRel, ext) + "." + now.UTC().Format("20060102T150405") + ext
		if dst, ok = s.insideLibrary(trashRel); !ok {
			return nil
		}
		if _, err := os.Lstat(dst); err == nil {
			return fmt.Errorf("%s is already in the trash", rel)
		}
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := s.st.trash(ctx, trashRel, rel, now); err != nil {
		return err
	}
	if err := moveWithoutReplacing(file, dst); err != nil {
		_ = s.st.untrash(ctx, trashRel)
		return fmt.Errorf("moving %s to the trash: %w", rel, err)
	}
	s.removeEmptyFoldersAbove(file)
	slog.Info("unkept recommendation moved to the trash", "path", rel, "trash", trashRel)
	return s.opt.Jobs.DropProvisional(ctx, rel)
}

func (s *Service) purge(ctx context.Context, now time.Time) error {
	old, err := s.st.trashedBefore(ctx, now.Add(-trashDays*24*time.Hour))
	if err != nil {
		return err
	}
	var errs []error
	for _, rel := range old {
		file, ok := s.insideLibrary(rel)
		if !ok || !strings.HasPrefix(rel, TrashDir+"/") {
			continue
		}
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
			continue
		}
		s.removeEmptyFoldersAbove(file)
		slog.Info("trash emptied of an old recommendation", "path", rel)
		errs = append(errs, s.st.untrash(ctx, rel))
	}
	return errors.Join(errs...)
}
