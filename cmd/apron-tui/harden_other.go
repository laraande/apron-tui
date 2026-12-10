//go:build !linux

package main

import "syscall"

// harden stops core dumps (docs/DESIGN.md §9.6, S-L5). Other systems have
// no PR_SET_DUMPABLE; RLIMIT_CORE 0 is what is left. Only the soft limit is
// lowered, so that pipe (M5) can restore it for its child, which must dump
// core as usual.
func harden() {
	var r syscall.Rlimit
	if syscall.Getrlimit(syscall.RLIMIT_CORE, &r) == nil {
		r.Cur = 0
		_ = syscall.Setrlimit(syscall.RLIMIT_CORE, &r) // best effort hardening
	}
}
