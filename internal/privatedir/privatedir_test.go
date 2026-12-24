package privatedir

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCreatesAndAcceptsItsOwnDirectory(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "state", "accounts")
	for range 2 {
		if err := Ensure(path); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(path, "file"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRefusesWhatOthersCanOpen(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	open := filepath.Join(directory, "open")
	if err := os.Mkdir(open, 0o700); err != nil {
		t.Fatal(err)
	}
	// On Windows a directory made the normal way inherits access.
	if runtime.GOOS != "windows" {
		if err := os.Chmod(open, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := Ensure(open); !errors.Is(err, ErrNotPrivate) {
		t.Fatalf("open directory: %v", err)
	}
	file := filepath.Join(directory, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Ensure(file); !errors.Is(err, ErrNotPrivate) {
		t.Fatalf("file: %v", err)
	}
	if runtime.GOOS == "windows" {
		return
	}
	private, link := filepath.Join(directory, "private"), filepath.Join(directory, "link")
	if err := Ensure(private); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(private, link); err != nil {
		t.Fatal(err)
	}
	if err := Ensure(link); !errors.Is(err, ErrNotPrivate) {
		t.Fatalf("link: %v", err)
	}
}
