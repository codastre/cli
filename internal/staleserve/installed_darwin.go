//go:build darwin

package staleserve

import (
	"syscall"
	"time"
)

// ctime, not mtime: installs rename the file into place, which keeps the tarball's mtime.
func InstalledAt(path string) (time.Time, error) {
	var st syscall.Stat_t
	if err := syscall.Stat(path, &st); err != nil {
		return time.Time{}, err
	}
	return time.Unix(st.Ctimespec.Unix()), nil
}
