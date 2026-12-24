//go:build linux || darwin || freebsd || openbsd || netbsd || dragonfly

package worldbook

import (
	"errors"
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
)

func lockEditFile(f *os.File) error   { return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) }
func unlockEditFile(f *os.File) error { return unix.Flock(int(f.Fd()), unix.LOCK_UN) }
func replaceEntryFile(source, target string) error {
	if err := os.Rename(source, target); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(target))
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}
