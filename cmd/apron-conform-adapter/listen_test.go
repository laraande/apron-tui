package main

import (
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"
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

// fakeListener is a bound port in fakePorts.
type fakeListener struct {
	ports *fakePorts
	port  int
}

func (l *fakeListener) Accept() (net.Conn, error) { return nil, errors.New("fake") }
func (l *fakeListener) Close() error              { l.ports.open--; return nil }
func (l *fakeListener) Addr() net.Addr            { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: l.port} }

// fakePorts stands in for the kernel: a bind to port 0 gets the next
// port of kernel (the last one again once they run out), a bind to a
// port in taken fails. It binds no real port, so the tests never hold
// the driver's default ports while another worktree's run needs them.
type fakePorts struct {
	kernel []int
	taken  map[int]bool
	zero   int // binds to port 0 so far
	open   int // listeners not yet closed
}

func (f *fakePorts) listen(addr string) (net.Listener, error) {
	_, p, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(p)
	if err != nil {
		return nil, err
	}
	if port == 0 {
		port = f.kernel[min(f.zero, len(f.kernel)-1)]
		f.zero++
	} else if f.taken[port] {
		return nil, errors.New("address already in use")
	}
	f.open++
	return &fakeListener{ports: f, port: port}, nil
}

// freeListen skips a run whose next ports are taken, or that would go
// past port 65535, and closes every port it bound.
func TestFreeListenWith_SkipsRun(t *testing.T) {
	for _, tc := range []struct {
		name   string
		kernel []int
		taken  []int
	}{
		{"port+1 taken", []int{40000, 41000}, []int{40001}},
		{"port+2 taken", []int{40000, 41000}, []int{40002}},
		{"past 65535", []int{65534, 41000}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakePorts{kernel: tc.kernel, taken: map[int]bool{}}
			for _, p := range tc.taken {
				f.taken[p] = true
			}
			got, err := freeListenWith(f.listen)
			if err != nil {
				t.Fatal(err)
			}
			if got != "127.0.0.1:41000" {
				t.Errorf("freeListenWith = %q, want 127.0.0.1:41000", got)
			}
			if f.open != 0 {
				t.Errorf("%d ports left bound", f.open)
			}
		})
	}
}

func TestFreeListenWith_GivesUp(t *testing.T) {
	f := &fakePorts{kernel: []int{40000}, taken: map[int]bool{40001: true}}
	_, err := freeListenWith(f.listen)
	if err == nil || !strings.Contains(err.Error(), "no 3 free ports in a row") {
		t.Fatalf("err = %v, want one naming 3 free ports", err)
	}
	if f.zero != listenTries {
		t.Errorf("tried %d ports, want %d", f.zero, listenTries)
	}
	if f.open != 0 {
		t.Errorf("%d ports left bound", f.open)
	}
}

func TestFreeListenWith_BindError(t *testing.T) {
	want := errors.New("no sockets")
	_, err := freeListenWith(func(string) (net.Listener, error) { return nil, want })
	if !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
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
