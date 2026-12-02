package main

import (
	"syscall"
	"testing"
)

// prGetDumpable is PR_GET_DUMPABLE from <linux/prctl.h>.
const prGetDumpable = 3

// S-L5: on Linux, PR_GET_DUMPABLE is 0 after start in every command; main
// calls harden before it parses anything.
func TestHardenNotDumpable(t *testing.T) {
	harden()
	v, _, errno := syscall.RawSyscall(syscall.SYS_PRCTL, prGetDumpable, 0, 0)
	if errno != 0 || v != 0 {
		t.Errorf("PR_GET_DUMPABLE = %d (errno %v), want 0", v, errno)
	}
}
