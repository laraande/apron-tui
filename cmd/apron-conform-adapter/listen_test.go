package main

import (
	"net"
	"slices"
	"strconv"
	"testing"
)

// bindRun binds host:port, port+1 and port+2, the ports the driver
// takes for --listen host:port, and closes them; it fails the test when
// one is taken.
func bindRun(t *testing.T, listen string) {
	t.Helper()
	host, p, err := net.SplitHostPort(listen)
	if err != nil {
		t.Fatalf("listen %q: %v", listen, err)
	}
	port, err := strconv.Atoi(p)
	if err != nil {
		t.Fatalf("listen %q: %v", listen, err)
	}
	for i := range driverPorts {
		l, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port+i)))
		if err != nil {
			t.Fatalf("port %d of --listen %s is taken: %v", port+i, listen, err)
		}
		defer func() { _ = l.Close() }()
	}
}

func TestFreeListen_RunIsFree(t *testing.T) {
	listen, err := freeListen()
	if err != nil {
		t.Fatal(err)
	}
	bindRun(t, listen)
}

// The clash docs/TOOLING.md recorded: another worktree's run holds the
// driver's default ports, 38765-38767. freeListen must pick others.
func TestFreeListen_DefaultPortsTaken(t *testing.T) {
	for i := range driverPorts {
		l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(38765+i))
		if err != nil {
			// Taken already (a conformance run, say): the run below must
			// avoid it all the same.
			continue
		}
		defer func() { _ = l.Close() }()
	}
	listen, err := freeListen()
	if err != nil {
		t.Fatal(err)
	}
	bindRun(t, listen)
}

func TestDriverArgs_PassesListen(t *testing.T) {
	got := driverArgs("/tmp/adapter --paste --bin /tmp/apron-tui", "127.0.0.1:40001", "/tmp/r.json")
	want := []string{"run", "protocol/tests/conformance/conform_client.py",
		"--adapter", "/tmp/adapter --paste --bin /tmp/apron-tui",
		"--json", "/tmp/r.json", "--listen", "127.0.0.1:40001"}
	if !slices.Equal(got, want) {
		t.Errorf("driverArgs = %q, want %q", got, want)
	}
}
