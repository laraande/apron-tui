package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/out"
)

func TestCheckName(t *testing.T) {
	cases := []struct {
		prog, in, want, stderr string
		code                   int
	}{
		{"tail", "Ada", "Ada", "", 0},
		{"login", "", "", "", 0},
		{"login", "A\u202eda", "Ada", "", 0}, // N1: bidi controls are not sent
		{"tail", "A\x1bda", "", "tail: --name must not contain control characters\n", 2},
		{"login", "A\u0085", "", "login: --name must not contain control characters\n", 2},
	}
	for _, c := range cases {
		var b bytes.Buffer
		got, code := checkName(c.prog, c.in, out.New(&b))
		if got != c.want || code != c.code || b.String() != c.stderr {
			t.Errorf("checkName(%q, %q) = %q, %d, stderr %q; want %q, %d, %q", c.prog, c.in, got, code, b.String(), c.want, c.code, c.stderr)
		}
	}
}

// openDebug says where the log is, in the words of the command, wires the
// frames and log lines into the session's config, and marks the start.
func TestOpenDebug(t *testing.T) {
	sd := filepath.Join(t.TempDir(), "state")
	const url = "wss://chat.example/ws"
	var b bytes.Buffer
	var ccfg client.Config
	l, err := openDebug(sd, url, "tail", "every frame, message text included,", &ccfg, out.New(&b))
	if err != nil {
		t.Fatal(err)
	}
	path := debugLogPath(t, sd, url)
	if want := "tail: --debug writes every frame, message text included, to " + path + "\n"; b.String() != want {
		t.Errorf("stderr = %q, want %q", b.String(), want)
	}
	if ccfg.Frames == nil || ccfg.Log == nil {
		t.Error("the config's Frames and Log are not set")
	}
	l.Close()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "tail started") {
		t.Errorf("the log does not mark the start:\n%s", data)
	}
}

// A debug log that cannot open is an error to print after the command's
// name; nothing is printed and the config is left alone.
func TestOpenDebugFails(t *testing.T) {
	sd := filepath.Join(t.TempDir(), "state")
	if err := os.WriteFile(sd, nil, 0o600); err != nil { // a file where the directory goes
		t.Fatal(err)
	}
	var b bytes.Buffer
	var ccfg client.Config
	l, err := openDebug(sd, "wss://chat.example/ws", "login", "every frame (redacted)", &ccfg, out.New(&b))
	if err == nil {
		l.Close()
		t.Fatal("no error")
	}
	if !strings.HasPrefix(err.Error(), "cannot open the debug log: ") {
		t.Errorf("err = %q", err)
	}
	if b.Len() != 0 || ccfg.Frames != nil || ccfg.Log != nil {
		t.Errorf("stderr %q, Frames set %v, Log set %v", b.String(), ccfg.Frames != nil, ccfg.Log != nil)
	}
}
