package library

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// TrashDir is hidden, so neither Navidrome nor dredge's own scan indexes it.
const TrashDir = ".dredge-trash"

func (l Layout) Trash(path string) (string, error) {
	rel, err := filepath.Rel(l.Root, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("library: " + path + " is outside the library")
	}
	dst := filepath.Join(l.Root, TrashDir, rel)
	if Exists(dst) {
		ext := filepath.Ext(dst)
		dst = strings.TrimSuffix(dst, ext) + "." + time.Now().UTC().Format("20060102T150405.000000000") + ext
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	if err := MoveWithoutReplacing(path, dst); err != nil {
		return "", err
	}
	return dst, nil
}
