//go:build unix

package config

import (
	"os"
	"syscall"
)

// keepOwner gives tmp the owner and group of the file it replaces, when the
// caller is allowed to. A failure leaves the new file owned by the caller.
func keepOwner(tmp *os.File, path string) {
	fi, err := os.Stat(path)
	if err != nil {
		return
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return
	}
	_ = tmp.Chown(int(st.Uid), int(st.Gid))
}
