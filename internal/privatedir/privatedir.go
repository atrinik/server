// Package privatedir makes directories that only the server's own user can open.
package privatedir

import (
	"errors"
	"os"
	"path/filepath"
)

// ErrNotPrivate means that someone else can open the directory, or that it is
// not a directory.
var ErrNotPrivate = errors.New("directory is not private to the current user")

// Ensure creates the directory if it is missing, and refuses one that is not
// private. Whatever is created inside is as private as the directory.
func Ensure(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := create(path); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	information, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !information.IsDir() {
		return ErrNotPrivate
	}
	return check(path, information)
}
