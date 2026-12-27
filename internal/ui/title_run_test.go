package ui

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// titleWrite matches a window title written to the terminal.
var titleWrite = regexp.MustCompile("\x1b]2;([^\x07]*)\x07")

// titles are the window titles written to the terminal so far, each change
// once. Bubble Tea's empty one, as it gives the terminal away, is left out.
func titles(out string) []string {
	var got []string
	for _, f := range titleWrite.FindAllStringSubmatch(out, -1) {
		if f[1] != "" {
			got = append(got, f[1])
		}
	}
	return slices.Compact(got)
}

// waitTitles waits until the titles written are want.
func waitTitles(t *testing.T, out *syncWriter, want ...string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !slices.Equal(titles(out.String()), want); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("titles %q, want %q", titles(out.String()), want)
		}
	}
}

// C14 (B3, B11): the whole UI on a fake terminal writes the title with the
// count, then the plain one once it is read; after the terminal was handed
// to the editor and taken back, the title follows what came meanwhile.
func TestRunShellTitleUnread(t *testing.T) {
	fs := fakeserver.Start(t)
	sess, err := client.New(client.Config{Address: fs.URL})
	if err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	dir := t.TempDir()
	open, end := filepath.Join(dir, "open"), filepath.Join(dir, "end")
	p, o := samplePrefs()
	o.TitleUnread, o.Status, p.Edit = true, false, func() (*exec.Cmd, bool, error) {
		// The editor stays until the test makes end.
		return exec.Command("sh", "-c", `: > "$0"; n=0; while [ ! -e "$1" ] && [ $n -lt 400 ]; do sleep 0.05; n=$((n+1)); done`, open, end), false, nil
	}
	p.Reload = func() PrefsReload { return PrefsReload{Opts: o, Same: true} }
	out := &syncWriter{}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- RunShell(ctx, r, out, []Server{{Address: fs.URL, Session: sess}}, o) }()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("RunShell: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("RunShell did not return")
		}
	}()
	send := func(s string) {
		t.Helper()
		if _, err := io.WriteString(w, s); err != nil {
			t.Fatal(err)
		}
	}

	c := fs.Accept()
	c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms","history"],"title":"Fake"}`)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
	rl := c.Expect("room_list")
	c.Reply(rl.ID, `{"joined":[{"room_id":"general","title":"General","log_id":"1","latest_log_id":"10","history_log_id":"1"},`+
		`{"room_id":"ops","title":"ops","log_id":"2","latest_log_id":"10","history_log_id":"1"}]}`)
	// The terminal says its size (an in-band resize report).
	send("\x1b[48;24;100;480;800t")
	mention := func(id, room string) {
		c.Notify("message", `{"message_id":"`+id+`","log_id":"`+id+`","room_id":"`+room+`","from":{"user_id":"bob"},`+
			`"body":{"text":"@ada","mentions":["ada"]}}`)
	}
	history := func(room, id string) {
		h := c.Take("history", `{"room_id":"`+room+`"}`)
		msg := `{"message_id":"` + id + `","log_id":"` + id + `","room_id":"` + room + `","from":{"user_id":"bob"},"body":{"text":"hi"}}`
		c.Reply(h.ID, `{"messages":[`+msg+`],"first_log_id":"`+id+`","last_log_id":"`+id+`","more":false,"latest_log_id":"10","history_log_id":"1"}`)
	}
	history("general", "10")
	history("ops", "10") // what is unread is counted from it
	waitTitles(t, out, "apron-tui")

	mention("20", "ops")
	waitTitles(t, out, "apron-tui", "apron-tui (1)")

	send("\x0e") // ctrl+n: the next room, ops, which is read
	waitTitles(t, out, "apron-tui", "apron-tui (1)", "apron-tui")

	send("\x1bOQ") // F2
	time.Sleep(200 * time.Millisecond)
	send("e")
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(open); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the editor never ran")
		}
	}
	writes := func() int { return len(titleWrite.FindAllString(out.String(), -1)) }
	had := writes()
	mention("30", "general")
	mention("31", "general")
	// Past a held title's time: one is due while the editor runs.
	time.Sleep(statusEvery + 500*time.Millisecond)
	if n := writes(); n != had {
		t.Errorf("%d titles written while the editor had the terminal", n-had)
	}
	if err := os.WriteFile(end, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// The count may pass through 1 on its way.
	for deadline := time.Now().Add(10 * time.Second); !strings.HasSuffix(strings.Join(titles(out.String()), "|"), "|apron-tui (2)"); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("after the editor: titles %q", titles(out.String()))
		}
	}
}
