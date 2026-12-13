//go:build unix

package main

import (
	"os"
	"path/filepath"
	"syscall"
)

// giveBack hands the files in dir to the directory's owner. A command run as
// root (gozar reset-admin) writes files that the gozar service must still read.
func giveBack(dir string) {
	if os.Geteuid() != 0 {
		return
	}
	fi, err := os.Stat(dir)
	if err != nil {
		return
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		_ = os.Lchown(filepath.Join(dir, e.Name()), int(st.Uid), int(st.Gid))
	}
}
