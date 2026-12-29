package main

import (
	"errors"
	"fmt"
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

// freeListen itself picks below the kernel's ports, and its run is free.
// One call: it binds real ports of the range another worktree's `make
// conform` may be using.
func TestFreeListen_RunIsFree(t *testing.T) {
	listen, err := freeListen()
	if err != nil {
		t.Fatal(err)
	}
	_, p, err := net.SplitHostPort(listen)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(p)
	if err != nil {
		t.Fatal(err)
	}
	if port < 20000 || port+driverPorts-1 >= 32768 {
		t.Fatalf("freeListen = %q, want its %d ports in 20000-32767", listen, driverPorts)
	}
	bindRun(t, listen)
}

func TestAnswers(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	addr := l.Addr().String()
	if !answers(addr) {
		t.Errorf("answers(%s) = false with a listener there", addr)
	}
	_ = l.Close()
	if answers(addr) {
		t.Errorf("answers(%s) = true with the listener closed", addr)
	}
}

// fakeListener is a bound port in fakePorts.
type fakeListener struct {
	ports *fakePorts
	port  int
}

func (l *fakeListener) Accept() (net.Conn, error) { return nil, errors.New("fake") }
func (l *fakeListener) Close() error              { l.ports.open--; return nil }
func (l *fakeListener) Addr() net.Addr            { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: l.port} }

// fakePorts stands in for the kernel and for chance: pick returns the next
// port of picks (the last one again once they run out), and a bind to a
// port in taken fails. A port in served binds, as on macOS, but a program
// answers there. It binds no real port, so the tests never hold one that
// another worktree's run picked.
type fakePorts struct {
	picks  []int
	taken  map[int]bool
	served map[int]bool
	picked int // picks so far
	open   int // listeners not yet closed
}

func (f *fakePorts) pick() int {
	port := f.picks[min(f.picked, len(f.picks)-1)]
	f.picked++
	return port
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
	if f.taken[port] {
		return nil, errors.New("address already in use")
	}
	f.open++
	return &fakeListener{ports: f, port: port}, nil
}

func (f *fakePorts) answers(addr string) bool {
	_, p, _ := net.SplitHostPort(addr)
	port, _ := strconv.Atoi(p)
	return f.served[port]
}

// By default the kernel gives a bind to port 0, or an outgoing connection, a port
// from 32768 up on Linux and from 49152 up on macOS. The driver's ports
// all stay below both, at each end of what chance can give.
func TestPickPort_BelowKernelPorts(t *testing.T) {
	for _, tc := range []struct {
		name string
		intn func(n int) int
		want int
	}{
		{"lowest", func(int) int { return 0 }, 20000},
		{"highest", func(n int) int { return n - 1 }, 32765},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := pickPort(tc.intn)
			if got != tc.want {
				t.Errorf("pickPort = %d, want %d", got, tc.want)
			}
			if last := got + driverPorts - 1; last >= 32768 {
				t.Errorf("the run's last port is %d, want it below 32768", last)
			}
		})
	}
}

// freeListen skips a run with a taken port, whichever of its ports it
// is, and closes every port it bound.
func TestFreeListenWith_SkipsRun(t *testing.T) {
	for _, tc := range []struct {
		name  string
		taken int
	}{
		{"port taken", 21000},
		{"port+1 taken", 21001},
		{"port+2 taken", 21002},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakePorts{picks: []int{21000, 22000}, taken: map[int]bool{tc.taken: true}}
			got, err := freeListenWith(f.pick, f.listen, f.answers)
			if err != nil {
				t.Fatal(err)
			}
			if got != "127.0.0.1:22000" {
				t.Errorf("freeListenWith = %q, want 127.0.0.1:22000", got)
			}
			if f.open != 0 {
				t.Errorf("%d ports left bound", f.open)
			}
		})
	}
}

// A program that listens on all addresses doesn't stop the bind on macOS,
// but the driver would take its connections: its port counts as taken.
func TestFreeListenWith_SkipsServedPort(t *testing.T) {
	for _, served := range []int{21000, 21001, 21002} {
		f := &fakePorts{picks: []int{21000, 22000}, served: map[int]bool{served: true}}
		got, err := freeListenWith(f.pick, f.listen, f.answers)
		if err != nil {
			t.Fatal(err)
		}
		if got != "127.0.0.1:22000" {
			t.Errorf("port %d served: freeListenWith = %q, want 127.0.0.1:22000", served, got)
		}
		if f.open != 0 {
			t.Errorf("port %d served: %d ports left bound", served, f.open)
		}
	}
}

func TestFreeListenWith_GivesUp(t *testing.T) {
	f := &fakePorts{picks: []int{21000}, taken: map[int]bool{21001: true}}
	_, err := freeListenWith(f.pick, f.listen, f.answers)
	if err == nil || !strings.Contains(err.Error(), "could not bind 3 ports in a row") ||
		!strings.Contains(err.Error(), "address already in use") {
		t.Fatalf("err = %v, want one naming 3 ports and the last bind's error", err)
	}
	if f.picked != listenTries {
		t.Errorf("tried %d ports, want %d", f.picked, listenTries)
	}
	if f.open != 0 {
		t.Errorf("%d ports left bound", f.open)
	}
}

// A bind that always fails, for a reason other than a taken port, ends
// in an error that says why.
func TestFreeListenWith_BindError(t *testing.T) {
	want := errors.New("no sockets")
	f := &fakePorts{picks: []int{21000}}
	_, err := freeListenWith(f.pick, func(string) (net.Listener, error) { return nil, want }, f.answers)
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

// The driver binds its three ports before it prints its "servers:"
// line; a port taken in between ends it with Python's bind error.
func TestBindClash(t *testing.T) {
	for _, tc := range []struct {
		name, out string
		want      bool
	}{
		{"asyncio, macOS", "Traceback (most recent call last):\nOSError: [Errno 48] error while attempting to bind on address ('127.0.0.1', 41000): [errno 48] address already in use\n", true},
		{"asyncio, Linux", "OSError: [Errno 98] error while attempting to bind on address ('127.0.0.1', 41001): address already in use\n", true},
		{"issuer", "OSError: [Errno 48] Address already in use\n", true},
		{"after the servers started", "servers: A ws://127.0.0.1:41000, B ws://127.0.0.1:41001, issuer http://127.0.0.1:41002\nFAIL   x  §1  t: OSError: [Errno 48] Address already in use\n", false},
		{"other failure", "Traceback (most recent call last):\nFileNotFoundError: adapter\n", false},
		{"empty", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := bindClash([]byte(tc.out)); got != tc.want {
				t.Errorf("bindClash = %v, want %v", got, tc.want)
			}
		})
	}
}

// fakeDriver plays conform_client.py runs: each run returns the next
// output, failing when it is a bind clash or says "fail" (any case).
type fakeDriver struct {
	outs    []string
	listens []string
	picks   int
}

func (f *fakeDriver) pick() (string, error) {
	f.picks++
	return "127.0.0.1:" + strconv.Itoa(41000+10*f.picks), nil
}

func (f *fakeDriver) run(listen string) ([]byte, error) {
	out := f.outs[len(f.listens)]
	f.listens = append(f.listens, listen)
	if bindClash([]byte(out)) || strings.Contains(strings.ToLower(out), "fail") {
		return []byte(out), errors.New("exit status 1")
	}
	return []byte(out), nil
}

const clashOut = "OSError: [Errno 48] Address already in use\n"

func TestRunDriver_RetriesBindClashOnNewPorts(t *testing.T) {
	f := &fakeDriver{outs: []string{clashOut, "servers: A\n13 pass\n"}}
	var logged []string
	out, err := runDriver(f.pick, f.run, func(format string, args ...any) {
		logged = append(logged, fmt.Sprintf(format, args...))
	})
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if string(out) != "servers: A\n13 pass\n" {
		t.Errorf("out = %q, want the second run's", out)
	}
	if len(f.listens) != 2 || f.listens[0] == f.listens[1] {
		t.Errorf("runs on %q, want two runs on different ports", f.listens)
	}
	if len(logged) != 1 {
		t.Fatalf("logged %d lines, want 1 for the retry", len(logged))
	}
	if !strings.Contains(logged[0], clashOut) || !strings.Contains(logged[0], f.listens[0]) {
		t.Errorf("logged %q, want the first run's --listen and output", logged[0])
	}
}

func TestRunDriver_NoRetryOnOtherFailure(t *testing.T) {
	f := &fakeDriver{outs: []string{"servers: A\nfail\n", "unused"}}
	out, err := runDriver(f.pick, f.run, func(string, ...any) {})
	if err == nil || string(out) != "servers: A\nfail\n" || len(f.listens) != 1 {
		t.Errorf("out %q, err %v, %d runs; want the failure of one run", out, err, len(f.listens))
	}
}

// A clash after the servers started is a test's failure, not the
// driver's bind: it is not run again.
func TestRunDriver_NoRetryOnClashAfterServers(t *testing.T) {
	late := "servers: A\nFAIL   x  t: OSError: [Errno 48] Address already in use\n"
	f := &fakeDriver{outs: []string{late, "unused"}}
	out, err := runDriver(f.pick, f.run, func(string, ...any) {})
	if err == nil || string(out) != late || len(f.listens) != 1 {
		t.Errorf("out %q, err %v, %d runs; want the failure of one run", out, err, len(f.listens))
	}
}

func TestRunDriver_OnceMoreOnly(t *testing.T) {
	second := "OSError: [Errno 98] Address already in use\n"
	f := &fakeDriver{outs: []string{clashOut, second, "unused"}}
	out, err := runDriver(f.pick, f.run, func(string, ...any) {})
	if err == nil || len(f.listens) != 2 || string(out) != second {
		t.Errorf("out %q, err %v after %d runs; want the second run's failure after 2", out, err, len(f.listens))
	}
}

// The first run clashes and no new ports can be picked: the pick's
// error, after one run and its log line.
func TestRunDriver_SecondPickError(t *testing.T) {
	want := errors.New("no ports")
	f := &fakeDriver{outs: []string{clashOut}}
	pick := func() (string, error) {
		if f.picks == 1 {
			return "", want
		}
		return f.pick()
	}
	logs := 0
	out, err := runDriver(pick, f.run, func(string, ...any) { logs++ })
	if !errors.Is(err, want) || out != nil || len(f.listens) != 1 || logs != 1 {
		t.Errorf("out %q, err %v, %d runs, %d logs; want the pick error after one run and one log", out, err, len(f.listens), logs)
	}
}

func TestRunDriver_PickError(t *testing.T) {
	want := errors.New("no ports")
	_, err := runDriver(func() (string, error) { return "", want },
		func(string) ([]byte, error) { t.Fatal("ran without ports"); return nil, nil },
		func(string, ...any) {})
	if !errors.Is(err, want) {
		t.Errorf("err = %v, want %v", err, want)
	}
}
