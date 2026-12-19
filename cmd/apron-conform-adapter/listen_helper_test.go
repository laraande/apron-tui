package main

import (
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
