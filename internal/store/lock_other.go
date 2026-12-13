//go:build !unix

package store

import (
	"os"
	"path/filepath"
)

// Lock opens the lock file. Other systems get no real lock.
func Lock(dir string) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return os.OpenFile(filepath.Join(dir, "lock"), os.O_RDWR|os.O_CREATE, 0o600) //nolint:gosec // inside the data directory
}
