//go:build unix

package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// Lock takes an exclusive lock on the data directory, so only one gozar
// process changes the state at a time. Close the file to release it.
func Lock(dir string) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_RDWR|os.O_CREATE, 0o600) //nolint:gosec // inside the data directory
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close() //nolint:gosec // already failing
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, fmt.Errorf("another gozar is using %s; stop it first (systemctl stop gozar)", dir)
		}
		return nil, err
	}
	return f, nil
}
