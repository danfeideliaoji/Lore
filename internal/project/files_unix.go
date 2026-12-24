//go:build linux || darwin || freebsd || openbsd || netbsd || dragonfly

package project

import (
	"errors"
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
)

func lockFile(f *os.File) error   { return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) }
func unlockFile(f *os.File) error { return unix.Flock(int(f.Fd()), unix.LOCK_UN) }
func replaceFile(source, target string) error {
	if err := os.Rename(source, target); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(target))
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

func moveProjectDirectory(source, target string) error {
	if err := os.Rename(source, target); err != nil {
		return err
	}
	var result error
	for _, parent := range []string{filepath.Dir(source), filepath.Dir(target)} {
		dir, err := os.Open(parent)
		if err != nil {
			return errors.Join(result, err)
		}
		result = errors.Join(result, dir.Sync(), dir.Close())
	}
	return result
}
