//go:build unix

package ui

import (
	"errors"
	"time"

	"golang.org/x/sys/unix"
)

// fdReady reports whether input is waiting on fd, or arrives within d. It
// uses select, not poll: poll does not work on a terminal on macOS.
func fdReady(fd int, d time.Duration) bool {
	if fd < 0 || fd >= unix.FD_SETSIZE {
		return false
	}
	deadline := time.Now().Add(d)
	for {
		var set unix.FdSet
		set.Set(fd)
		tv := unix.NsecToTimeval(max(time.Until(deadline), 0).Nanoseconds())
		n, err := unix.Select(fd+1, &set, nil, nil, &tv)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		return err == nil && n > 0
	}
}
