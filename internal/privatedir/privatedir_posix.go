//go:build !windows

package privatedir

import (
	"os"
	"syscall"
)

func create(path string) error { return os.Mkdir(path, 0o700) }

func check(_ string, information os.FileInfo) error {
	owner, ok := information.Sys().(*syscall.Stat_t)
	if !ok || int(owner.Uid) != os.Geteuid() || information.Mode().Perm()&0o077 != 0 {
		return ErrNotPrivate
	}
	return nil
}
