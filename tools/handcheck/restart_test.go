package main

import (
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// `server restart` is a step of its own: it parses, takes nothing after
// it, and is never one of the flags added to the server's command line.
func TestServerRestartParses(t *testing.T) {
	steps := mustParse(t, "server --title \"Demo\"\nserver restart\nserver --disable-guests\n")
	if got := serverFlags(steps); strings.Join(got, " ") != "--title Demo --disable-guests" {
		t.Errorf("serverFlags = %q", got)
	}
	p := write(t, t.TempDir(), "s.hc", "server restart now\n")
	if _, err := parseFile(p, ""); err == nil || !strings.Contains(err.Error(), "server restart takes nothing after it") {
		t.Errorf("server restart now: %v", err)
	}
}

// restartRunner is a test runner with a server log and a listener on
// the server's address, as prepare leaves them.
func restartRunner(t *testing.T) (*runner, *fakeRex) {
	t.Helper()
	f := &fakeRex{screens: []string{""}}
	r := newTestRunner(t, f)
	r.logPath = filepath.Join(r.dir, "server.log")
	mustWriteFile(t, r.logPath, []byte("first server\n"), 0o600)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	r.listen = l.Addr().String()
	r.serverWait = 2 * time.Second
	return r, f
}

func appendLog(t *testing.T, path, line string) {
	t.Helper()
	fh, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Error(err)
		return
	}
	defer fh.Close()
	if _, err := fh.WriteString(line + "\n"); err != nil {
		t.Error(err)
	}
}

// The step presses Ctrl-C in the server's pane, waits for the pane's
// loop to say it starts the server again, and the runner forgets the
// users, rooms and account the old server had: later steps set them up
// again (the client keeps its stored token, which the new server
// refuses).
func TestServerRestartStepRestartsAndForgets(t *testing.T) {
	r, f := restartRunner(t)
	bob, err := connect("bob", fakeServer(t, func(string, map[string]any) (any, *apronError) { return map[string]any{}, nil }))
	if err != nil {
		t.Fatal(err)
	}
	r.actors["bob"] = bob
	r.rooms["ops"] = "r-ops"
	r.members["r-ops"] = map[string]bool{"bob": true}
	r.meKind, r.meID = "email", "u-me"
	go func() {
		time.Sleep(200 * time.Millisecond)
		appendLog(t, r.logPath, restartLine)
	}()
	res := r.play(mustParse(t, "server --title x\ncheck \"signed out\"\nserver restart\n"))
	if len(res) != 2 || res[1].err != nil {
		t.Fatalf("results: %+v", res)
	}
	if got := f.saw("send-key"); len(got) != 1 || got[0] != "send-key -s s -b srv -- ctrl+c" {
		t.Errorf("keys: %q", got)
	}
	if len(r.actors) != 0 || len(r.rooms) != 0 || len(r.members) != 0 || r.meKind != "" || r.meID != "" {
		t.Errorf("kept: actors %v rooms %v members %v me %q %q", r.actors, r.rooms, r.members, r.meKind, r.meID)
	}
}

// Only a restart line written after the step began counts: an earlier
// restart's line doesn't make a second one pass at once.
func TestServerRestartWaitsForItsOwnLine(t *testing.T) {
	r, _ := restartRunner(t)
	appendLog(t, r.logPath, restartLine)
	r.serverWait = 300 * time.Millisecond
	err := r.do(mustParse(t, "server restart")[0])
	if err == nil || !strings.Contains(err.Error(), "did not start again within") {
		t.Errorf("err = %v", err)
	}
}

// The server's pane runs it in a loop that starts it again, with the
// restart line in the log, only after an interrupt (Ctrl-C): a server
// that ends by itself, such as on a bad flag, stays ended. The log is
// appended to, so the old server's lines stay in the report.
func TestServerLoopRestartsOnInterruptOnly(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "server.log")
	if signal.Ignored(syscall.SIGINT) {
		t.Skip("SIGINT is ignored here (nohup, a background job): sh can't trap it")
	}
	// The server says goodbye on the interrupt, as aprond logs its
	// shutdown: tee ignores the interrupt, so the line reaches the log.
	srv := write(t, dir, "srv.sh", "trap 'kill $!; echo \"bye $1\"; exit 0' INT\necho \"up $1\"\nsleep 30 >/dev/null &\nwait\n")
	loop := serverArgv(logPath, "/bin/sh", []string{srv, "--flag"})
	cmd := exec.Command(loop[0], loop[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); _ = cmd.Wait() })
	waitLog := func(want string, n int) {
		t.Helper()
		end := time.Now().Add(5 * time.Second)
		for {
			b, _ := os.ReadFile(logPath)
			if strings.Count(string(b), want) >= n {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("log %q: want %d of %q", b, n, want)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	waitLog("up --flag", 1)
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	waitLog(restartLine, 1)
	waitLog("up --flag", 2)
	if b, _ := os.ReadFile(logPath); !strings.Contains(string(b), "bye --flag\n"+restartLine+"\n") {
		t.Errorf("the old server's last line is not in the log before the restart line: %q", b)
	}

	// A server that exits by itself is not started again.
	quick := write(t, dir, "quick.sh", "echo bad flag\nexit 2\n")
	argv := serverArgv(logPath, "/bin/sh", []string{quick})
	done := make(chan error, 1)
	c2 := exec.Command(argv[0], argv[1:]...)
	go func() { done <- c2.Run() }()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("the loop: %v", err)
		}
	case <-time.After(5 * time.Second):
		_ = c2.Process.Kill()
		t.Fatal("the loop started a server that exited by itself again")
	}
	if b, _ := os.ReadFile(logPath); strings.Count(string(b), restartLine) != 1 || !strings.Contains(string(b), "bad flag") {
		t.Errorf("log: %q", b)
	}
}

// A scenario can't choose aprond's store: `server restart` promises a
// server with nothing in it, and the project file's --store memory is
// what keeps that promise.
func TestServerStoreFlagRefused(t *testing.T) {
	for _, line := range []string{"server --store sqlite:/tmp/x.db", "server --title x -store=file", "server --title x --store"} {
		p := write(t, t.TempDir(), "s.hc", line+"\n")
		if _, err := parseFile(p, ""); err == nil || !strings.Contains(err.Error(), "--store") {
			t.Errorf("%s: %v", line, err)
		}
	}
	if _, err := parseFile(write(t, t.TempDir(), "s.hc", "server --storex 1\n"), ""); err != nil {
		t.Errorf("--storex: %v", err)
	}
}

// Nor where it keeps shared files: at start aprond deletes the ones its
// empty store doesn't know, in whatever folder it is given.
func TestServerUploadDirFlagRefused(t *testing.T) {
	for _, line := range []string{"server --upload.dir /tmp/x", "server --title x -upload.dir=/tmp/x"} {
		p := write(t, t.TempDir(), "s.hc", line+"\n")
		if _, err := parseFile(p, ""); err == nil || !strings.Contains(err.Error(), "--upload.dir") {
			t.Errorf("%s: %v", line, err)
		}
	}
	if _, err := parseFile(write(t, t.TempDir(), "s.hc", "server --upload.max-size 1\n"), ""); err != nil {
		t.Errorf("--upload.max-size: %v", err)
	}
}

// After `server restart` an address can sign in again: the new server
// has a new rate limit. Twice before it is still refused.
func TestServerRestartAllowsEmailAgain(t *testing.T) {
	ok := "me email a@hc.test\nserver restart\nme email a@hc.test\nuser bob email b@hc.test\nserver restart\nuser bob email b@hc.test\n"
	if _, err := parseFile(write(t, t.TempDir(), "s.hc", ok), ""); err != nil {
		t.Errorf("after restart: %v", err)
	}
	twice := "me email a@hc.test\nserver restart\nuser bob email b@hc.test\nuser carol email b@hc.test\n"
	if _, err := parseFile(write(t, t.TempDir(), "s.hc", twice), ""); err == nil {
		t.Error("twice on one server: no error")
	}
}

// A scenario that failed before `server restart` doesn't restart the
// server, and a `server` step with flags never presses Ctrl-C, even
// played on its own.
func TestServerRestartSkippedAfterFailure(t *testing.T) {
	r, f := restartRunner(t)
	res := r.play(mustParse(t, "post ghost ops hi\nserver restart\n"))
	if len(res) != 1 || res[0].err == nil {
		t.Fatalf("results: %+v", res)
	}
	if err := r.do(mustParse(t, "server --title x")[0]); err != nil {
		t.Errorf("flags step: %v", err)
	}
	if got := f.saw("send-key"); len(got) != 0 {
		t.Errorf("keys: %q", got)
	}
}
