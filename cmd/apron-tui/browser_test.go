package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
	"github.com/laraande/apron-tui/internal/ui"
)

// A browser that the opener runs itself, as xdg-open can, gets no hangup
// when the terminal apron-tui runs in closes: the opener is in a session of
// its own (review of slice M3.10a2). It gets the URL as one argument.
func TestStartBrowserOwnSession(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\n[ $# = 1 ] && echo \"$$ $1\" >\"$0.tmp\" && mv \"$0.tmp\" \"$0.ran\"\nexec sleep 60\n"
	for _, name := range []string{"open", "xdg-open"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	const url = "https://a.example/?q=$(id) x"
	if err := startBrowser(url); err != nil {
		t.Fatal(err)
	}
	var ran []string
	for deadline := time.Now().Add(10 * time.Second); len(ran) == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the opener did not run")
		}
		ran, _ = filepath.Glob(filepath.Join(dir, "*.ran"))
	}
	b, err := os.ReadFile(ran[0])
	if err != nil {
		t.Fatal(err)
	}
	id, arg, _ := strings.Cut(strings.TrimSuffix(string(b), "\n"), " ")
	pid, err := strconv.Atoi(id)
	if err != nil || pid <= 1 {
		t.Fatalf("pid %q", id)
	}
	defer func() { _ = syscall.Kill(pid, syscall.SIGKILL) }()
	if arg != url {
		t.Errorf("argument %q", arg)
	}
	if sid, err := unix.Getsid(pid); err != nil || sid != pid {
		t.Errorf("session %d of process %d (%v), want its own", sid, pid, err)
	}
}

// fakeBrowser writes a program in a directory of its own that notes its
// process, its arguments and whether its input, output and error are
// /dev/null, then runs then. ran waits for the note of its one run.
func fakeBrowser(t *testing.T, then string) (path string, ran func() browserNote) {
	t.Helper()
	dir := t.TempDir()
	path = filepath.Join(dir, "fake")
	script := `#!/bin/sh
i=other; [ /dev/fd/0 -ef /dev/null ] && i=null
o=other; [ /dev/fd/1 -ef /dev/null ] && o=null
e=other; [ /dev/fd/2 -ef /dev/null ] && e=null
{ echo "$$"; echo "$i $o $e"; for a in "$@"; do printf '%s\n' "$a"; done; } >"$0.tmp" && mv "$0.tmp" "$0.ran"
` + then + "\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return path, func() browserNote {
		t.Helper()
		var b []byte
		for deadline := time.Now().Add(10 * time.Second); b == nil; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("the program did not run")
			}
			b, _ = os.ReadFile(path + ".ran")
		}
		lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
		pid, err := strconv.Atoi(lines[0])
		if err != nil || pid <= 1 {
			t.Fatalf("pid %q", lines[0])
		}
		// Only one that stays: the pid of one that ended may be another's.
		if strings.HasPrefix(then, "exec sleep") {
			t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
		}
		return browserNote{pid: pid, streams: lines[1], args: lines[2:]}
	}
}

type browserNote struct {
	pid     int
	streams string
	args    []string
}

// ended waits for the status of a run.
func ended(t *testing.T, c <-chan int) int {
	t.Helper()
	select {
	case code := <-c:
		return code
	case <-time.After(10 * time.Second):
		t.Fatal("the run did not end")
		return 0
	}
}

// M3.10c C1, C2, C8 (B2, B4): one argument, the address, after the value's
// own words; no terminal, a session of its own.
func TestEnvBrowserRuns(t *testing.T) {
	const url = "https://a.example/?q=$(id);x='&y"
	for _, tc := range []struct {
		name  string
		value func(string) string
		args  []string
	}{
		{"one word", func(p string) string { return p }, []string{url}},
		{"arguments", func(p string) string { return "  " + p + " \t open  -n " }, []string{"open", "-n", url}},
		{"as written", func(p string) string { return p + " ~ $HOME A=b &" }, []string{"~", "$HOME", "A=b", "&", url}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, ran := fakeBrowser(t, "exec sleep 60")
			if _, err := envBrowser(tc.value(path)).Start(url); err != nil {
				t.Fatal(err)
			}
			n := ran()
			if !slices.Equal(n.args, tc.args) {
				t.Errorf("args %q, want %q", n.args, tc.args)
			}
			if n.streams != "null null null" {
				t.Errorf("streams %q", n.streams)
			}
			if sid, err := unix.Getsid(n.pid); err != nil || sid != n.pid {
				t.Errorf("session %d of process %d (%v), want its own", sid, n.pid, err)
			}
		})
	}
}

// M3.10c C10, C11 (B6): the status a run ends with, and every run reaped,
// with nothing reading it.
func TestEnvBrowserEnds(t *testing.T) {
	for then, want := range map[string]int{"exit 0": 0, "exit 3": 3, "kill -TERM $$": -1} {
		path, ran := fakeBrowser(t, then)
		c, err := envBrowser(path).Start("https://a.example/")
		if err != nil {
			t.Fatal(err)
		}
		n := ran()
		// Gone, not a zombie, before anything reads the status.
		for deadline := time.Now().Add(10 * time.Second); syscall.Kill(n.pid, 0) == nil; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: not reaped", then)
			}
		}
		if got := ended(t, c); got != want {
			t.Errorf("%s: %d, want %d", then, got, want)
		}
	}
}

// M3.10c C4, C5, C6 (B1, B2): unset, not supported, and not to be started.
func TestEnvBrowserValues(t *testing.T) {
	for _, v := range []string{"", "   ", " \t\n"} {
		if envBrowser(v) != nil {
			t.Errorf("%q: set", v)
		}
	}
	path, _ := fakeBrowser(t, "exit 0")
	for _, v := range []string{path + " %s", path + " '%s'", `"` + path + `"`, path + " it's", "%s"} {
		if b := envBrowser(v); b == nil || !b.Unsupported || b.Start != nil {
			t.Errorf("%q: %+v", v, b)
		}
	}
	for _, v := range []string{"firefox:chromium", filepath.Join(t.TempDir(), "none"), "~/bin/x", "apron-tui-no-such-program"} {
		b := envBrowser(v)
		if b == nil || b.Unsupported {
			t.Fatalf("%q: %+v", v, b)
		}
		if _, err := b.Start("https://a.example/"); err == nil {
			t.Errorf("%q: started", v)
		}
	}
	if _, err := os.Stat(path + ".ran"); err == nil {
		t.Error("an unsupported value ran")
	}
}

// M3.10c C3, C4, C5 (B1, B10): with BROWSER set, the UI has it and no local
// browser, though one is here.
func TestUIEnvBrowser(t *testing.T) {
	for _, tc := range []struct {
		name, goos, value     string
		display               bool
		set, unsupported, loc bool
	}{
		{"mac", "darwin", "rex-open", false, true, false, false},
		{"display", "linux", "rex-open", true, true, false, false},
		{"headless", "linux", "rex-open", false, true, false, false},
		{"not there", "darwin", "/no/such", true, true, false, false},
		{"quotes on a mac", "darwin", "x '%s'", false, true, true, false},
		{"empty on a mac", "darwin", "", false, false, false, true},
		{"white space with a display", "linux", " \t", true, false, false, true},
		{"white space, headless", "linux", "  ", false, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vars := map[string]string{"BROWSER": tc.value}
			if tc.display {
				vars["DISPLAY"] = ":0"
			}
			var r uiRun
			env := uiTestEnv(t, "", "", "", vars, &r, nil)
			env.goos = tc.goos
			env.openBrowser = func(string) error { t.Error("the local browser"); return nil }
			if code, stderr := uiTest(t, env); code != 0 {
				t.Fatalf("code %d: %s", code, stderr)
			}
			b := r.opts.EnvBrowser
			if (b != nil) != tc.set || b != nil && b.Unsupported != tc.unsupported || (r.opts.Browser != nil) != tc.loc {
				t.Errorf("env %+v, local %v", b, r.opts.Browser != nil)
			}
		})
	}
}

// M3.10c C1, C14 (B1, B9): the whole way, in a terminal: Enter in the links
// view runs the program BROWSER names with the address it copied, and the
// UI ends at once while it runs on.
func TestUIEnvBrowserInTerminal(t *testing.T) {
	const url = "https://a.example/?q=$(id);x='&y"
	path, ran := fakeBrowser(t, "exec sleep 60")
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "T", UserID: "lars"})
	master, slave := openPTY(t, 100, 30)
	screen := &syncBuf{}
	go func() { _, _ = io.Copy(screen, master) }()

	var r uiRun
	env := uiTestEnv(t, "[[server]]\naddress = \""+srv.URL+"\"\n", "", sd,
		map[string]string{"BROWSER": path + " open", "LANG": "en_US.UTF-8"}, &r, nil)
	env.stdin = slave
	env.run = ui.RunShell
	done := make(chan int, 1)
	var stdout, stderr bytes.Buffer
	go func() { done <- uiWith(t.Context(), env, out.New(&stdout), out.New(&stderr), slave) }()

	c := srv.Accept()
	c.SendServer(`{"apron":11,"auth":["token"],"capabilities":["rooms"]}`)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"lars","name":"Lars"}}`)
	rl := c.Expect("room_list")
	c.Reply(rl.ID, `{"joined":[{"room_id":"general","title":"General","log_id":"1"}]}`)
	text, err := json.Marshal("see <" + url + ">")
	if err != nil {
		t.Fatal(err)
	}
	c.Notify("message", msg("1724803200042", "1724803200042", "general", `{"user_id":"bob"}`,
		`,"body":{"format":"markdown","text":`+string(text)+`}`))
	waitFor(t, screen, "a.example")
	// A key at a time: keys that come at once are a paste.
	for _, k := range []string{"\x1b[A", "o", "\r"} {
		time.Sleep(300 * time.Millisecond)
		if _, err := master.WriteString(k); err != nil {
			t.Fatal(err)
		}
	}
	n := ran()
	if !slices.Equal(n.args, []string{"open", url}) {
		t.Errorf("args %q", n.args)
	}
	waitFor(t, screen, "\x1b]52;c;"+base64.StdEncoding.EncodeToString([]byte(url))+"\x07")
	waitFor(t, screen, "started $BROWSER")

	time.Sleep(300 * time.Millisecond)
	if _, err := master.WriteString("\x03"); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("code %d: %s", code, stderr.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the UI did not end while the program ran")
	}
	if err := syscall.Kill(n.pid, 0); err != nil {
		t.Errorf("the program ended with the UI: %v", err)
	}
}

// M3.10c C15 (B11): the sign-in, in login and in the UI, starts the local
// opener where there is one, and nothing else, whatever BROWSER holds.
func TestEnvBrowserNotForSignIn(t *testing.T) {
	path, _ := fakeBrowser(t, "exit 0")
	for _, tc := range []struct {
		name, goos string
		env        map[string]string
		want       bool
	}{
		{"login, display", "linux", map[string]string{"BROWSER": path, "DISPLAY": ":0"}, true},
		{"login, headless", "linux", map[string]string{"BROWSER": path}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			r := startLogin(t, loginOpts{env: tc.env, goos: tc.goos}, srv.URL)
			begin(t, r, srv, passkeyServer)
			r.link(t, 1)
			waitFor(t, r.stderr, "Ctrl+C cancels > ")
			if got := r.browser.String(); (got != "") != tc.want {
				t.Errorf("opener %q", got)
			}
		})
		t.Run("the UI's, "+tc.name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			a, _, _ := uiSignInAccounts(t, false)
			a.env.getenv = func(k string) string { return tc.env[k] }
			var opened syncBuf
			login := a.login
			a.login = func(w io.Writer) loginEnv {
				l := login(w)
				l.getenv, l.goos = a.env.getenv, tc.goos
				l.openBrowser = func(u string) error {
					_, err := opened.Write([]byte(u))
					return err
				}
				return l
			}
			ft := newFakeTerm(true)
			t.Cleanup(func() { _ = ft.w.Close() })
			a.term = ft
			c := a.accounts().SignIn(srv.URL, false)
			var term syncBuf
			c.SetStdout(&term)
			done := make(chan error, 1)
			go func() { done <- c.Run() }()
			conn := srv.Accept()
			conn.SendServer(passkeyServer)
			waitFor(t, &term, "Enter = passkey > ")
			ft.typeKeys(t, "p")
			f, _ := expectAuth(t, conn)
			conn.Reply(f.ID, `{"challenge_id":"ch_1","public_key":{"rpId":"127.0.0.1"},"external":{"url":"`+pageURL(srv.URL)+`"}}`)
			waitFor(t, &term, "Ctrl+C cancels > ")
			if got := opened.String(); (got != "") != tc.want {
				t.Errorf("opener %q", got)
			}
			ft.typeKeys(t, "\x03")
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			c.Outcome()
		})
	}
	if _, err := os.Stat(path + ".ran"); err == nil {
		t.Error("the sign-in ran BROWSER")
	}
}
