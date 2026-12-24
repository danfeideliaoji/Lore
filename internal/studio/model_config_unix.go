//go:build !windows

package studio

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func protectModelKey(key string) (string, string, error) { return "private-file", key, nil }
func unprotectModelKey(kind, key string) (string, error) {
	if kind != "private-file" {
		return "", fmt.Errorf("密钥保护格式与本机不兼容")
	}
	return key, nil
}
func replaceModelConfigFile(source, target string) error {
	if err := os.Rename(source, target); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(target))
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}
