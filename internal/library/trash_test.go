package library

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTrashMovesAFileUnderTheHiddenTrashFolder(t *testing.T) {
	root := t.TempDir()
	l := Layout{Root: root, SinglesDir: "Singles"}
	src := filepath.Join(root, "Singles", "Ashe", "Song.mp3")
	if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("first"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := l.Trash(src)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(root, TrashDir, "Singles", "Ashe", "Song.mp3")
	if got != want {
		t.Errorf("Trash = %q, want %q", got, want)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Errorf("the file is still in the library: %v", err)
	}
	if b, _ := os.ReadFile(want); string(b) != "first" {
		t.Errorf("trashed file = %q", b)
	}
}

func TestTrashNeverReplacesWhatIsAlreadyInTheTrash(t *testing.T) {
	root := t.TempDir()
	l := Layout{Root: root, SinglesDir: "Singles"}
	src := filepath.Join(root, "Singles", "Ashe", "Song.mp3")
	if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
		t.Fatal(err)
	}
	var trashed []string
	for _, body := range []string{"first", "second"} {
		if err := os.WriteFile(src, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := l.Trash(src)
		if err != nil {
			t.Fatal(err)
		}
		trashed = append(trashed, got)
	}
	if trashed[0] == trashed[1] {
		t.Fatalf("both went to %q", trashed[0])
	}
	for i, body := range []string{"first", "second"} {
		if b, _ := os.ReadFile(trashed[i]); string(b) != body {
			t.Errorf("%s = %q, want %q", trashed[i], b, body)
		}
	}
}

func TestTrashRefusesAFileOutsideTheLibrary(t *testing.T) {
	l := Layout{Root: t.TempDir()}
	outside := filepath.Join(t.TempDir(), "Song.mp3")
	if err := os.WriteFile(outside, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Trash(outside); err == nil {
		t.Error("Trash of a file outside the library succeeded")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Errorf("the outside file was touched: %v", err)
	}
}
