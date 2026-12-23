package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// A browser that the opener runs itself, as xdg-open can, gets no hangup
// when the terminal apron-tui runs in closes: the opener is in a session of
// its own (review of slice M3.10a2). It gets the URL as one argument.
func TestStartBrowserOwnSession(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\n[ $# = 1 ] && echo \"$$ $1\" >\"$0.tmp\" && mv \"$0.tmp\" \"$0.ran\"\nexec sleep 60\n"
	for _, name := range []string{"open", "xdg-open"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	const url = "https://a.example/?q=$(id) x"
	if err := startBrowser(url); err != nil {
		t.Fatal(err)
	}
	var ran []string
	for deadline := time.Now().Add(10 * time.Second); len(ran) == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the opener did not run")
		}
		ran, _ = filepath.Glob(filepath.Join(dir, "*.ran"))
	}
	b, err := os.ReadFile(ran[0])
	if err != nil {
		t.Fatal(err)
	}
	id, arg, _ := strings.Cut(strings.TrimSuffix(string(b), "\n"), " ")
	pid, err := strconv.Atoi(id)
	if err != nil || pid <= 1 {
		t.Fatalf("pid %q", id)
	}
	defer func() { _ = syscall.Kill(pid, syscall.SIGKILL) }()
	if arg != url {
		t.Errorf("argument %q", arg)
	}
	if sid, err := unix.Getsid(pid); err != nil || sid != pid {
		t.Errorf("session %d of process %d (%v), want its own", sid, pid, err)
	}
}
