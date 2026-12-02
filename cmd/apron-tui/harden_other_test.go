//go:build !linux

package main

import (
	"syscall"
	"testing"
)

func TestHardenNoCore(t *testing.T) {
	harden()
	var r syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_CORE, &r); err != nil || r.Cur != 0 {
		t.Errorf("RLIMIT_CORE = %+v, %v; want 0", r, err)
	}
}
