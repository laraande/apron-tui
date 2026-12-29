package main

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"net"
	"strconv"
	"time"
)

// driverPorts is how many ports in a row conform_client.py takes for
// --listen HOST:PORT: server A on PORT, server B on PORT+1, the OAuth
// issuer on PORT+2.
const driverPorts = 3

// The driver's ports are picked from firstPort up to, not including,
// endPort: below the ports the kernel hands out by default for a bind to
// port 0 or an outgoing connection (from 32768 up on Linux, from 49152
// up on macOS).
const (
	firstPort = 20000
	endPort   = 32768
)

// listenTries is how many picked ports freeListen tries before it gives
// up.
const listenTries = 20

// freeListen returns a --listen value, 127.0.0.1:PORT, whose run of
// driverPorts ports is free now. PORT is picked by chance (pickPort), so
// that two conformance runs at once (two worktrees' `make conform`)
// rarely bind the same ports, and every port of the run is bound once
// and closed again before it is returned. The driver binds them only
// once uv has started it; since the kernel by default hands out none of
// them, a program that asks for any free port (the servers `go test
// ./...` starts) doesn't take one in between.
func freeListen() (string, error) {
	return freeListenWith(func() int { return pickPort(rand.IntN) },
		func(addr string) (net.Listener, error) { return net.Listen("tcp", addr) }, answers)
}

// answers reports whether a program accepts connections at addr. A bind
// alone doesn't tell: macOS lets 127.0.0.1:PORT be bound beside another
// program's listener on all addresses, whose local connections would
// then go to the driver.
func answers(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// pickPort returns the first port of a run of driverPorts ports, all
// from firstPort up and below endPort. intn is rand.IntN, or a test's.
func pickPort(intn func(n int) int) int {
	return firstPort + intn(endPort-firstPort-driverPorts+1)
}

// freeListenWith is freeListen with the pick, the bind and answers given,
// so that tests can mark ports as taken without binding real ones. The
// error after the last try wraps the last port's.
func freeListenWith(pick func() int, listen func(addr string) (net.Listener, error),
	inUse func(addr string) bool) (string, error) {
	var last error
	for range listenTries {
		port := pick()
		var held []net.Listener
		last = nil
		for i := range driverPorts {
			addr := "127.0.0.1:" + strconv.Itoa(port+i)
			if inUse(addr) {
				last = fmt.Errorf("a program answers on %s", addr)
				break
			}
			l, err := listen(addr)
			if err != nil {
				last = err
				break
			}
			held = append(held, l)
		}
		for _, h := range held {
			_ = h.Close()
		}
		if last == nil {
			return "127.0.0.1:" + strconv.Itoa(port), nil
		}
	}
	return "", fmt.Errorf("could not bind %d ports in a row on 127.0.0.1 in %d tries: %w",
		driverPorts, listenTries, last)
}

// driverArgs is uv's command line for one conform_client.py run: the
// adapter command (run by the driver with a shell), where to write the
// JSON report, and the --listen value from freeListen.
func driverArgs(adapter, listen, report string) []string {
	return []string{"run", "protocol/tests/conformance/conform_client.py",
		"--adapter", adapter, "--json", report, "--listen", listen}
}

// bindClash reports whether a conform_client.py run ended because one
// of its ports was taken: it binds them all before it prints its
// "servers:" line, so the output has Python's "address already in use"
// and no such line. freeListen frees its ports before the driver binds
// them, so a program that binds one of them by number (another
// conformance run) can still take it in between.
func bindClash(out []byte) bool {
	for l := range bytes.Lines(out) {
		if bytes.HasPrefix(l, []byte("servers: ")) {
			return false
		}
	}
	return bytes.Contains(bytes.ToLower(out), []byte("address already in use"))
}

// runDriver runs one conform_client.py mode: run on ports from pick,
// and, when that run ends in a bind clash (bindClash), once more on new
// ports from pick, saying so through logf with the first run's output.
// It returns the last run's output and error, the error labelled with
// the step that failed: picking ports, or the driver.
func runDriver(pick func() (string, error), run func(listen string) ([]byte, error),
	logf func(format string, args ...any)) ([]byte, error) {
	for try := 1; ; try++ {
		listen, err := pick()
		if err != nil {
			return nil, fmt.Errorf("picking ports: %w", err)
		}
		out, err := run(listen)
		if err == nil {
			return out, nil
		}
		if try == 2 || !bindClash(out) {
			return out, fmt.Errorf("conform_client.py: %w", err)
		}
		logf("a port of --listen %s was taken before the driver bound it; once more on new ports:\n%s", listen, out)
	}
}
