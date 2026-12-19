package main

import (
	"errors"
	"net"
	"strconv"
)

// driverPorts is how many ports in a row conform_client.py takes for
// --listen HOST:PORT: server A on PORT, server B on PORT+1, the OAuth
// issuer on PORT+2.
const driverPorts = 3

// freeListen returns a --listen value, 127.0.0.1:PORT, whose run of
// driverPorts ports is free now, so that two conformance runs at once
// (two worktrees' `make conform`) don't both bind the driver's default
// ports, 38765-38767. PORT comes from the kernel's free ports, and every
// port of the run is bound once and closed again before it is returned.
// Another program can still take one in between; the kernel hands out
// such ports in no fixed order, so two runs rarely meet.
func freeListen() (string, error) {
	for range 20 {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return "", err
		}
		port := l.Addr().(*net.TCPAddr).Port
		held := []net.Listener{l}
		free := port+driverPorts-1 <= 65535
		for i := 1; free && i < driverPorts; i++ {
			n, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port+i))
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
	return "", errors.New("found no 3 free ports in a row on 127.0.0.1 in 20 tries")
}

// driverArgs is uv's command line for one conform_client.py run: the
// adapter command (run by the driver with a shell), where to write the
// JSON report, and the --listen value from freeListen.
func driverArgs(adapter, listen, report string) []string {
	return []string{"run", "protocol/tests/conformance/conform_client.py",
		"--adapter", adapter, "--json", report, "--listen", listen}
}
