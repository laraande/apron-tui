package main

import (
	"bytes"
	"fmt"
	"net"
	"strconv"
)

// driverPorts is how many ports in a row conform_client.py takes for
// --listen HOST:PORT: server A on PORT, server B on PORT+1, the OAuth
// issuer on PORT+2.
const driverPorts = 3

// listenTries is how many kernel-chosen ports freeListen tries before
// it gives up.
const listenTries = 20

// freeListen returns a --listen value, 127.0.0.1:PORT, whose run of
// driverPorts ports is free now, so that two conformance runs at once
// (two worktrees' `make conform`) rarely bind the same ports, as they
// did on the driver's default ports, 38765-38767. PORT comes from the
// kernel's free ports, and every port of the run is bound once and
// closed again before it is returned. Another program can still take
// one in between; the kernel hands out such ports in no fixed order, so
// two runs rarely meet.
func freeListen() (string, error) {
	return freeListenWith(func(addr string) (net.Listener, error) {
		return net.Listen("tcp", addr)
	})
}

// freeListenWith is freeListen with the bind step given, so that tests
// can mark ports as taken without binding real ones.
func freeListenWith(listen func(addr string) (net.Listener, error)) (string, error) {
	for range listenTries {
		l, err := listen("127.0.0.1:0")
		if err != nil {
			return "", err
		}
		port := l.Addr().(*net.TCPAddr).Port
		held := []net.Listener{l}
		free := port+driverPorts-1 <= 65535
		for i := 1; free && i < driverPorts; i++ {
			n, err := listen("127.0.0.1:" + strconv.Itoa(port+i))
			if err != nil {
				free = false
				break
			}
			held = append(held, n)
		}
		for _, h := range held {
			_ = h.Close()
		}
		if free {
			return "127.0.0.1:" + strconv.Itoa(port), nil
		}
	}
	return "", fmt.Errorf("found no %d free ports in a row on 127.0.0.1 in %d tries",
		driverPorts, listenTries)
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
// them, so another program can take one in between.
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
