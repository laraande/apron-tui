package sendfile

import (
	"bytes"
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/unix"
)

// fdPath is where the open file f is, as the system says it (F_GETPATH).
func fdPath(f *os.File) (string, error) {
	rc, err := f.SyscallConn()
	if err != nil {
		return "", err
	}
	buf := make([]byte, 4*unix.PathMax) // F_GETPATH writes at most MAXPATHLEN
	// The address is passed as a number: pinning keeps buf where it is.
	var pin runtime.Pinner
	pin.Pin(&buf[0])
	defer pin.Unpin()
	var perr error
	if err := rc.Control(func(fd uintptr) {
		_, perr = unix.FcntlInt(fd, unix.F_GETPATH, int(uintptr(unsafe.Pointer(&buf[0]))))
	}); err != nil {
		return "", err
	}
	if perr != nil {
		return "", perr
	}
	n := bytes.IndexByte(buf, 0)
	if n <= 0 {
		return "", unix.EINVAL
	}
	return string(buf[:n]), nil
}
