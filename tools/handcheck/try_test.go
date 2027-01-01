package main

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tryRex is a fakeRex whose server pane listens: the last word of the
// server's command is the address handcheck.conf gives it ({listen}).
type tryRex struct {
	*fakeRex
	t *testing.T
}

func (r tryRex) run(args ...string) ([]byte, error) {
	if args[0] == "window" && args[1] == "new" {
		l, err := net.Listen("tcp", args[len(args)-1])
		if err != nil {
			return nil, err
		}
		r.t.Cleanup(func() { l.Close() })
	}
	return r.fakeRex.run(args...)
}

// tryRepo is a checkout (the working directory) whose remote has pull
// request 7, and which builds as both the client and the server. setups
// are the files the pull request adds.
func tryRepo(t *testing.T, setups map[string]string) *fakeRex {
	t.Helper()
	remote := t.TempDir()
	write(t, remote, "go.mod", "module example.test/app\n\ngo 1.21\n")
	write(t, remote, "cmd/app/main.go", "package main\n\nfunc main() {}\n")
	write(t, remote, "handcheck/try.hc", "start\nsee \"the default\"\n")
	pubGit(t, remote, "init", "-q", "-b", "main")
	pubGit(t, remote, "add", ".")
	pubGit(t, remote, "commit", "-q", "-m", "app")
	write(t, remote, "handcheck/handcheck.conf", `client-build ./cmd/app
client-env C={config} S={state}
client-run {bin}
login-token {bin}
login-guest {bin}
quit-keys ctrl+c
servers-file {config}/servers.toml
server-repo ..
server-commit `+pubGit(t, remote, "rev-parse", "HEAD")+`
server-build ./cmd/app
server-args {listen}
server-path /ws
code-match a b
`)
	pubGit(t, remote, "add", ".")
	pubGit(t, remote, "commit", "-q", "-m", "conf")
	pubGit(t, remote, "switch", "-q", "-c", "feature")
	write(t, remote, "README", "changed\n")
	for name, body := range setups {
		write(t, remote, name, body)
	}
	pubGit(t, remote, "add", ".")
	pubGit(t, remote, "commit", "-q", "-m", "pr")
	pubGit(t, remote, "update-ref", "refs/pull/7/head", "feature")
	pubGit(t, remote, "switch", "-q", "main")
	clone := filepath.Join(t.TempDir(), "clone")
	pubGit(t, filepath.Dir(clone), "clone", "-q", remote, clone)
	t.Chdir(clone)
	f := &fakeRex{windows: `{"windows":[]}`, blocks: `{"blocks":[]}`, screens: []string{"the default\nthe pull request's"}}
	orig := newRexer
	t.Cleanup(func() { newRexer = orig })
	newRexer = func() rexer { return tryRex{f, t} }
	t.Setenv("REX_BLOCK", "block:self")
	return f
}

// runTry runs `handcheck try` and returns what it printed.
func runTry(args ...string) (string, error) {
	var out strings.Builder
	err := run(append([]string{"try"}, args...), strings.NewReader(""), &out)
	return out.String(), err
}

// With no setup of the pull request's, the checkout's try.hc sets the app
// up; the app's pane fills a tab of the pull request's own, the sample
// files are there, and no report is written.
func TestTryDefaultSetup(t *testing.T) {
	f := tryRepo(t, nil)
	out, err := runTry("-pr", "7")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(out, `see "the default"`) || !strings.Contains(out, "try-pr7") ||
		!strings.Contains(out, "make try-close PR=7") {
		t.Errorf("out:\n%s", out)
	}
	if got := f.saw("window new"); len(got) != 1 || !strings.Contains(got[0], " try-pr7 --focus=false") {
		t.Errorf("window: %q", got)
	}
	// The server is pane new1, the app new2.
	if got := f.saw("block zoom"); len(got) != 1 || got[0] != "block zoom -s block:self -b block:new2 --on" {
		t.Errorf("zoom: %q", got)
	}
	base, _ := handcheckBase()
	for _, name := range []string{"notes.txt", "picture.png"} {
		p := filepath.Join(base, "runs", "try-pr7", "files", name)
		if fi, err := os.Stat(p); err != nil || fi.Size() == 0 {
			t.Errorf("sample file %s: %v", name, err)
		}
	}
	if !strings.Contains(out, filepath.Join(base, "runs", "try-pr7", "files")) || strings.Contains(out, "report:") {
		t.Errorf("out:\n%s", out)
	}
	// try-close is close with the window's name.
	f.windows = `{"windows":[{"window_id":"w1","label":"try-pr7"}]}`
	f.blocks = `{"blocks":[{"block_id":"b1","label":"hc server","window_id":"w1"}]}`
	n, err := closeRun(&rexDriver{r: f, session: "s", window: "try-pr7"}, "")
	if err != nil || n != 1 {
		t.Errorf("close: %d, %v", n, err)
	}
	if _, err := os.Stat(filepath.Join(base, "runs", "try-pr7")); !os.IsNotExist(err) {
		t.Errorf("the run folder is left: %v", err)
	}
}

// The setup a pull request adds (try-*.hc) goes before the default; its
// other scenarios are not setups. A file named on the command line goes
// before both, wherever it is, with this checkout's handcheck.conf.
func TestTryPicksTheSetup(t *testing.T) {
	tryRepo(t, map[string]string{
		"handcheck/try-x.hc": "start\nsee \"the pull request's\"\n",
		"handcheck/x.hc":     "pause\n",
	})
	if out, err := runTry("-pr", "7"); err != nil || !strings.Contains(out, `see "the pull request's"`) {
		t.Errorf("the pull request's: %v\n%s", err, out)
	}
	named := write(t, t.TempDir(), "mine.hc", "start\nsee-not \"mine\"\n")
	if out, err := runTry("-pr", "7", named); err != nil || !strings.Contains(out, `see-not mine`) {
		t.Errorf("a named one: %v\n%s", err, out)
	}
}

// A pull request that changes try.hc itself is set up with its copy: the
// checkout's may look for what the pull request changed.
func TestTryChangedDefault(t *testing.T) {
	tryRepo(t, map[string]string{"handcheck/try.hc": "start\nsee \"the pull request's\"\n"})
	if out, err := runTry("-pr", "7"); err != nil || !strings.Contains(out, `see "the pull request's"`) {
		t.Errorf("%v\n%s", err, out)
	}
}

// An app that has ended by the end of the setup is not ready to try.
func TestTryAppEnded(t *testing.T) {
	f := tryRepo(t, map[string]string{"handcheck/try-x.hc": "start\n"})
	f.exited, f.exitCode = true, 2
	out, err := runTry("-pr", "7")
	if !errors.Is(err, errFailed) || strings.Contains(out, "Ready to try") ||
		!strings.Contains(out, "has ended") || !strings.Contains(out, "make try-close PR=7") {
		t.Errorf("%v\n%s", err, out)
	}
}

// The people of the default setup have accounts: aprond takes a guest out
// of every room when its connection closes, as the runner's do at the end.
func TestTryDefaultHasNoGuests(t *testing.T) {
	dir := filepath.Join("..", "..", "handcheck")
	steps, _, err := parseScenario(filepath.Join(dir, trySetup), dir)
	if err != nil {
		t.Fatal(err)
	}
	users := 0
	for _, s := range steps {
		if s.cmd == "user" {
			users++
			if s.args[1] != "email" {
				t.Errorf("%s: a guest is gone once the app is ready to try", s)
			}
		}
	}
	if users == 0 {
		t.Error("no other people")
	}
}

// Two panes of the app stay side by side: neither is zoomed.
func TestTryTwoPanesNotZoomed(t *testing.T) {
	f := tryRepo(t, map[string]string{"handcheck/try-x.hc": "start\nstart on 2\n"})
	if out, err := runTry("-pr", "7"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := f.saw("block zoom"); len(got) != 0 {
		t.Errorf("zoomed: %q", got)
	}
}

// A setup that fails says so, is a failed check (exit 1), and keeps the
// window to look at; it never says the app is ready.
func TestTrySetupFails(t *testing.T) {
	f := tryRepo(t, map[string]string{"handcheck/try-x.hc": "start\nsee nowhere\n"})
	out, err := runTry("-pr", "7", "-timeout", "300ms")
	if !errors.Is(err, errFailed) {
		t.Errorf("err = %v", err)
	}
	if strings.Contains(out, "Ready to try") || !strings.Contains(out, "make try-close PR=7") {
		t.Errorf("out:\n%s", out)
	}
	if len(f.saw("block zoom")) != 0 || len(f.saw("block close")) != 0 {
		t.Errorf("calls: %q", f.calls)
	}
}

// What can't be tried is refused before a window is touched.
func TestTryRefuses(t *testing.T) {
	f := tryRepo(t, map[string]string{"handcheck/try-x.hc": "start\n", "handcheck/try-y.hc": "start\n"})
	noStart := write(t, t.TempDir(), "s.hc", "me email me@hc.test\n")
	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, "make try PR=<n>"},
		{[]string{"-pr", "x"}, "not a pull request number"},
		{[]string{"-pr", "7"}, "try-y.hc"}, // two setups: name one
		{[]string{"-pr", "7", noStart}, "never starts the app"},
		{[]string{"-pr", "7", "a.hc", "b.hc"}, "one setup"},
		{[]string{"-pr", "7", filepath.Join(t.TempDir(), "gone.hc")}, "no such file"},
	} {
		if out, err := runTry(c.args...); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v\n%s", c.args, err, out)
		}
	}
	t.Setenv("REX_BLOCK", "")
	if _, err := runTry("-pr", "7"); err == nil || !strings.Contains(err.Error(), "no rex session") {
		t.Errorf("no session: %v", err)
	}
	if len(f.calls) != 0 {
		t.Errorf("rex was called: %q", f.calls)
	}
}

// stale finds the try tabs of merged and closed pull requests too, by
// their number.
func TestStaleWindowsTry(t *testing.T) {
	prs := []prState{{Number: 7, Head: "m4/x", State: "MERGED"}, {Number: 8, Head: "m4/y", State: "OPEN"}}
	got := staleWindows([]string{"try-pr7", "try-pr8", "try-pr9", "try-x"}, prs, nil)
	if len(got) != 1 || got[0] != (staleWindow{Label: "try-pr7", PR: 7, State: "merged"}) {
		t.Errorf("staleWindows = %v", got)
	}
}
