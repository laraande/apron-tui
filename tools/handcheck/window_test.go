package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Each branch gets its own window, so parallel sessions don't share one
// (docs/TOOLING.md: "Parallel sessions share one hand-check window").
func TestWindowLabel(t *testing.T) {
	for _, c := range []struct{ branch, pr, want string }{
		{"fix/handcheck-window-per-branch", "", "hc-handcheck-window-per-branch"},
		{"m2/sidebar", "73", "hc-sidebar"},
		{"chore/Odd_Name.v2", "", "hc-odd-name-v2"},
		{"plain", "", "hc-plain"},
		// main, or no branch: the pull request's number, else the old name.
		{"main", "73", "hc-pr73"},
		{"", "73", "hc-pr73"},
		{"main", "", "handcheck"},
		{"", "", "handcheck"},
		{"fix/---", "", "handcheck"},
	} {
		if got := windowLabel(c.branch, c.pr); got != c.want {
			t.Errorf("windowLabel(%q, %q) = %q, want %q", c.branch, c.pr, got, c.want)
		}
	}
}

func TestCheckoutBranch(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(cleanGitEnv(os.Environ()), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init", "-q", "-b", "fix/a-b")
	if got := checkoutBranch(dir); got != "fix/a-b" {
		t.Errorf("on a branch: %q", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "f"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("add", "f")
	run("-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "x")
	run("checkout", "-q", "--detach")
	if got := checkoutBranch(dir); got != "" {
		t.Errorf("detached: %q, want none", got)
	}
	if got := checkoutBranch(filepath.Join(dir, "nope")); got != "" {
		t.Errorf("no repository: %q, want none", got)
	}
}

// Closing the branch's window closes every block in it, the runner's and
// those of a by-hand check, which stops what they run; never a block of
// another window, nor the terminal it runs in.
func TestRexDriverCloseWindow(t *testing.T) {
	f := &fakeRex{
		windows: `{"windows":[{"window_id":"w1","label":"handcheck"},{"window_id":"w2","label":"hc-foo"}]}`,
		blocks:  `{"blocks":[{"block_id":"b1","label":"hc server","window_id":"w2"},{"block_id":"b2","label":"aprond","window_id":"w2"},{"block_id":"b3","label":"hc server","window_id":"w1"},{"block_id":"self","label":"shell","window_id":"w2"}]}`,
	}
	d := &rexDriver{r: f, session: "s", window: "hc-foo"}
	n, err := d.closeWindow("self")
	if err != nil || n != 2 {
		t.Fatalf("closeWindow = %d, %v", n, err)
	}
	if got := f.saw("block close"); len(got) != 1 || got[0] != "block close -s s b1 b2" {
		t.Errorf("closed: %q", got)
	}
	// No such window: nothing to close.
	f2 := &fakeRex{windows: `{"windows":[]}`, blocks: `{"blocks":[]}`}
	d2 := &rexDriver{r: f2, session: "s", window: "hc-foo"}
	if n, err := d2.closeWindow(""); err != nil || n != 0 || len(f2.saw("block close")) != 0 {
		t.Errorf("no window: %d, %v, %q", n, err, f2.calls)
	}
}

// With no branch to name it, close would hit the shared handcheck window,
// which may be another session's: it asks for -window instead.
func TestCloseRefusesSharedWindow(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.Command("git", "-C", dir, "init", "-q", "-b", "main")
	cmd.Env = append(cleanGitEnv(os.Environ()), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	err := run([]string{"close", "-client", dir, "-session", "s"}, nil, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "-window") {
		t.Errorf("close on main: %v", err)
	}
}

// A pull request's own runner (RUNNER=pr) runs from a detached worktree,
// which names no branch: it gets the window the caller's checkout names,
// so make handcheck-close there closes it; a -window given is kept.
func TestWithPRRunnerUsesCallersWindow(t *testing.T) {
	_, clone := prRepos(t)
	t.Chdir(clone)
	orig := runChild
	t.Cleanup(func() { runChild = orig })
	var got string
	runChild = func(_ string, args []string, _ io.Reader, _ io.Writer) error {
		got = strings.Join(args, " ")
		return nil
	}
	for _, c := range []struct {
		branch string
		args   []string
		want   string
	}{
		{"", []string{"-pr", "7"}, "-window hc-pr7 -pr 7"},
		{"fix/foo-bar", []string{"-pr", "7"}, "-window hc-foo-bar -pr 7"},
		{"fix/foo-bar", []string{"-pr", "7", "-window", "mine"}, "-pr 7 -window mine"},
	} {
		if c.branch != "" {
			pubGit(t, clone, "checkout", "-q", "-B", c.branch)
		}
		if err := run(append([]string{"with-pr-runner", "7"}, c.args...), strings.NewReader(""), io.Discard); err != nil {
			t.Fatal(err)
		}
		if got != c.want {
			t.Errorf("on %q with %q: ran with %q, want %q", c.branch, c.args, got, c.want)
		}
	}
}
