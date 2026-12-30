package sendfile

import (
	"os"
	"strconv"
)

// fdPath is where the open file f is, as the kernel says it.
func fdPath(f *os.File) (string, error) {
	rc, err := f.SyscallConn()
	if err != nil {
		return "", err
	}
	var path string
	var perr error
	if err := rc.Control(func(fd uintptr) {
		path, perr = os.Readlink("/proc/self/fd/" + strconv.FormatUint(uint64(fd), 10))
	}); err != nil {
		return "", err
	}
	return path, perr
}
