//go:build !linux

package main

import "syscall"

// harden stops core dumps (docs/DESIGN.md §9.6, S-L5). Other systems have
// no PR_SET_DUMPABLE; RLIMIT_CORE 0 is what is left. pipe (M5) will not
// call it, because its child would inherit the limit.
func harden() {
	syscall.Setrlimit(syscall.RLIMIT_CORE, &syscall.Rlimit{Cur: 0, Max: 0})
}
