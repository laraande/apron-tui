package main

import "syscall"

// prSetDumpable is PR_SET_DUMPABLE from <linux/prctl.h>.
const prSetDumpable = 4

// harden stops core dumps, and stops other processes of the same user from
// attaching with ptrace or reading /proc/<pid>/mem, where a token lives
// while a sign-in runs (docs/DESIGN.md §9.6, S-L5). execve resets the flag,
// so a child of pipe (M5) is not affected.
func harden() {
	_, _, _ = syscall.RawSyscall(syscall.SYS_PRCTL, prSetDumpable, 0, 0) // best effort hardening
}
