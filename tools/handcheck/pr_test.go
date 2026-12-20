package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// prRepos makes a "remote" with main and pull request 7 (which adds
// handcheck/new.hc and changes nothing else there), and a clone of it.
func prRepos(t *testing.T) (remote, clone string) {
	t.Helper()
	g := func(dir string, args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@x.test", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = cleanGitEnv(os.Environ())
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	remote = t.TempDir()
	write(t, remote, "handcheck/handcheck.conf", "x\n")
	write(t, remote, "handcheck/old.hc", "pause\n")
	write(t, remote, "README", "r\n")
	g(remote, "init", "-q", "-b", "main")
	g(remote, "add", ".")
	g(remote, "commit", "-q", "-m", "base")
	g(remote, "switch", "-q", "-c", "feature")
	write(t, remote, "handcheck/new.hc", "pause\n")
	write(t, remote, "README", "changed\n")
	g(remote, "add", ".")
	g(remote, "commit", "-q", "-m", "pr")
	g(remote, "update-ref", "refs/pull/7/head", "feature")
	g(remote, "switch", "-q", "main")
	clone = filepath.Join(t.TempDir(), "clone")
	g(filepath.Dir(clone), "clone", "-q", remote, clone)
	return remote, clone
}

func TestPRScenarios(t *testing.T) {
	_, clone := prRepos(t)
	head, base, err := fetchPR(clone, "origin", "main", "7")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := git(clone, "branch", "--show-current"); b != "main" {
		t.Errorf("the checkout moved to %q", b)
	}
	dir := filepath.Join(t.TempDir(), "pr")
	got, err := prScenarios(clone, head, base, "handcheck", dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != filepath.Join(dir, "handcheck", "new.hc") {
		t.Fatalf("scenarios: %q", got)
	}
	// The pull request's copy has the project file, so the scenario finds it.
	if c, err := findConf(got[0]); err != nil || c != filepath.Join(dir, "handcheck", "handcheck.conf") {
		t.Errorf("conf: %q, %v", c, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "README")); err == nil {
		t.Error("files outside the scenarios were written")
	}
	if _, _, err := fetchPR(clone, "origin", "main", "8"); err == nil || !strings.Contains(err.Error(), "pull request 8") {
		t.Errorf("unknown pull request: %v", err)
	}
	for _, bad := range [][3]string{{"-x", "main", "7"}, {"origin", "--upload-pack=x", "7"}, {"origin", "main", "7;x"}} {
		if _, _, err := fetchPR(clone, bad[0], bad[1], bad[2]); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestLocalScenarios(t *testing.T) {
	_, clone := prRepos(t)
	if got, err := localScenarios(clone, "origin", "main", "handcheck"); err != nil || len(got) != 0 {
		t.Fatalf("a clean checkout: %q, %v", got, err)
	}
	write(t, clone, "handcheck/old.hc", "pause\npause\n") // changed, not committed
	write(t, clone, "handcheck/mine.hc", "pause\n")       // new, untracked
	write(t, clone, "handcheck/notes.txt", "x\n")
	got, err := localScenarios(clone, "origin", "main", "handcheck")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(clone, "handcheck", "old.hc"), filepath.Join(clone, "handcheck", "mine.hc")}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("scenarios: %q, want %q", got, want)
	}
}

const testConf = `client-build ./cmd/c
client-env XDG_CONFIG_HOME={config} XDG_STATE_HOME={state}
client-run {bin}
login-token {bin} login --token-stdin {address}
login-guest {bin} login --guest --name {name} {address}
quit-keys ctrl+c
server-repo ../../srv
server-commit 1111111
server-build ./cmd/s
server-args --addr {listen}
server-path /ws
code-match "code" code=
servers-file {config}/c/servers.toml
`

// A pull request's handcheck.conf can name the server commit, and nothing
// else: the commands and paths are this checkout's.
func TestPRConfTakesOnlyTheServerCommit(t *testing.T) {
	local := write(t, t.TempDir(), "handcheck.conf", testConf)
	theirs := strings.NewReplacer("client-run {bin}", "client-run /bin/sh -c evil",
		"XDG_STATE_HOME={state}", "STATE={state}", "server-commit 1111111", "server-commit 2222222",
		"servers-file {config}/c/servers.toml", "servers-file {config}/../../escape/servers.toml").Replace(testConf)
	pr := write(t, t.TempDir(), "handcheck.conf", theirs)
	c, err := prConf(local, pr)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(c.vals["client-run"], " "); got != "{bin}" {
		t.Errorf("client-run %q", got)
	}
	if got := strings.Join(c.vals["servers-file"], " "); got != "{config}/c/servers.toml" {
		t.Errorf("servers-file %q", got)
	}
	if got := strings.Join(c.vals["client-env"], " "); !strings.Contains(got, "XDG_STATE_HOME") {
		t.Errorf("client-env %q", got)
	}
	if c.vals["server-commit"][0] != "2222222" || c.root != filepath.Dir(local) {
		t.Errorf("server-commit %q, root %q", c.vals["server-commit"], c.root)
	}
	// A pull request without a conf: this checkout's, as it is.
	if c, err := prConf(local, filepath.Join(t.TempDir(), "handcheck.conf")); err != nil || c.vals["server-commit"][0] != "1111111" {
		t.Errorf("no PR conf: %v %v", c, err)
	}
	bad := write(t, t.TempDir(), "handcheck.conf", "server-commit HEAD~1\n")
	if _, err := prConf(local, bad); err == nil || !strings.Contains(err.Error(), "not a commit hash") {
		t.Errorf("bad server-commit: %v", err)
	}
}

func TestScenarioFilesZAndFolder(t *testing.T) {
	got := scenarioFiles("handcheck/a.hc\x00handcheck/é b.hc\x00other/c.hc\x00handcheck/a.hc\x00handcheck/n.txt\x00", "./handcheck/")
	if strings.Join(got, "|") != "handcheck/a.hc|handcheck/é b.hc" {
		t.Errorf("scenarioFiles = %q", got)
	}
}

// A refused name in the pull request's scenarios folder ends the run with
// an error, even with more of the archive after it than a pipe holds.
func TestPRScenariosRefusedNameDoesNotHang(t *testing.T) {
	repo := t.TempDir()
	g := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@x.test", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = cleanGitEnv(os.Environ())
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write(t, repo, "handcheck/old.hc", "pause\n")
	g("init", "-q", "-b", "main")
	g("add", ".")
	g("commit", "-q", "-m", "base")
	g("switch", "-q", "-c", "feature")
	write(t, repo, "handcheck/new.hc", "pause\n")
	write(t, repo, "handcheck/notes..md", "x\n")
	write(t, repo, "handcheck/zz.dat", strings.Repeat("0123456789abcdef", 1<<14)) // 256 KiB, after the bad name
	g("add", ".")
	g("commit", "-q", "-m", "pr")
	done := make(chan error, 1)
	go func() {
		_, err := prScenarios(repo, "feature", "main", "handcheck", filepath.Join(t.TempDir(), "pr"))
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "leaves the directory") {
			t.Errorf("prScenarios: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("prScenarios hangs")
	}
}

func TestRunnerHint(t *testing.T) {
	parse := fmt.Errorf("x.hc:17: status: %w", errUnknownCommand)
	got := runnerHint(parse, "80", "/home/u/apron-tui", true)
	for _, want := range []string{"x.hc:17: status: unknown command", "changes the runner",
		"cd /home/u/apron-tui && make handcheck PR=80 RUNNER=pr", "can't be published"} {
		if !strings.Contains(got.Error(), want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
	if !errors.Is(got, errUnknownCommand) {
		t.Error("the hint hides the error")
	}
	// No hint: the runner unchanged, or another error.
	//nolint:errorlint // the same error, not one wrapped with a hint
	if runnerHint(parse, "80", "/c", false) != parse || runnerHint(errFailed, "80", "/c", true) != errFailed {
		t.Error("hinted where it doesn't apply")
	}
}

func TestPRChangesRunner(t *testing.T) {
	dir := t.TempDir()
	pubGit(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "handcheck/a.hc", "x\n")
	pubGit(t, dir, "add", ".")
	pubGit(t, dir, "commit", "-q", "-m", "base")
	pubGit(t, dir, "update-ref", "refs/handcheck/base", "HEAD")
	write(t, dir, "handcheck/b.hc", "x\n")
	pubGit(t, dir, "add", ".")
	pubGit(t, dir, "commit", "-q", "-m", "scenario only")
	if prChangesRunner(dir, "HEAD", "refs/handcheck/base") {
		t.Error("a scenario-only change counted as a runner change")
	}
	write(t, dir, "tools/handcheck/script_test.go", "package main\n")
	pubGit(t, dir, "add", ".")
	pubGit(t, dir, "commit", "-q", "-m", "runner tests only")
	if prChangesRunner(dir, "HEAD", "refs/handcheck/base") {
		t.Error("a test-only change counted as a runner change")
	}
	write(t, dir, "tools/handcheck/script.go", "package main\n")
	pubGit(t, dir, "add", ".")
	pubGit(t, dir, "commit", "-q", "-m", "runner")
	if !prChangesRunner(dir, "HEAD", "refs/handcheck/base") {
		t.Error("a runner change not seen")
	}
}

func TestUnknownCommandIsErrUnknownCommand(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.hc")
	if err := os.WriteFile(p, []byte("check \"a\"\n  start\n  frobnicate\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := parseFile(p, "")
	if !errors.Is(err, errUnknownCommand) || !strings.Contains(err.Error(), "x.hc:3: frobnicate: unknown command") {
		t.Errorf("err %v", err)
	}
}

func TestWithPRRunner(t *testing.T) {
	_, clone := prRepos(t)
	t.Chdir(clone)
	orig := runChild
	t.Cleanup(func() { runChild = orig })
	wt := prWorktree(clone, "7")
	for _, childErr := range []error{nil, errFailed} {
		var gotDir string
		var gotArgs []string
		runChild = func(dir string, args []string, _ io.Reader, _ io.Writer) error {
			gotDir, gotArgs = dir, args
			if _, err := os.Stat(filepath.Join(dir, "handcheck", "new.hc")); err != nil {
				t.Errorf("the worktree is not the pull request's: %v", err)
			}
			return childErr
		}
		var out strings.Builder
		err := run([]string{"with-pr-runner", "7", "-pr", "7", "-comment", "no"}, strings.NewReader(""), &out)
		if err != childErr { //nolint:errorlint // passed through as it is, not wrapped
			t.Errorf("err %v, want %v", err, childErr)
		}
		if gotDir != wt || strings.Join(gotArgs, " ") != "-window hc-pr7 -pr 7 -comment no" {
			t.Errorf("ran in %s with %q", gotDir, gotArgs)
		}
		if _, err := os.Stat(wt); !os.IsNotExist(err) {
			t.Errorf("the worktree is still there: %v\n%s", err, out.String())
		}
		if !strings.Contains(out.String(), "removed the worktree") || !strings.Contains(out.String(), "can't be published") {
			t.Errorf("printed:\n%s", out.String())
		}
	}
	// Something in the way: refused, and left alone.
	mustMkdirAll(t, wt, 0o755)
	err := run([]string{"with-pr-runner", "7", "-pr", "7"}, strings.NewReader(""), io.Discard)
	if err == nil || !strings.Contains(err.Error(), "in the way") {
		t.Errorf("err %v", err)
	}
	if _, err := os.Stat(wt); err != nil {
		t.Error("removed a folder it didn't make")
	}
	// Not a pull request number.
	if err := run([]string{"with-pr-runner", "7; rm -rf /"}, strings.NewReader(""), io.Discard); err == nil {
		t.Error("accepted a bad number")
	}
}

func TestFlagValue(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "origin"}, {[]string{"-remote", "up"}, "up"}, {[]string{"--remote=up"}, "up"}, {[]string{"-pr", "7", "-remote=up", "x.hc"}, "up"},
		{[]string{"remote", "x.hc"}, "origin"}, {[]string{"-pr", "7", "remote"}, "origin"},
	} {
		if got := flagValue(tc.args, "remote", "origin"); got != tc.want {
			t.Errorf("%q: %q", tc.args, got)
		}
	}
}

func TestWithPRRunnerSurvivesCtrlC(t *testing.T) {
	_, clone := prRepos(t)
	t.Chdir(clone)
	orig := runChild
	t.Cleanup(func() { runChild = orig })
	runChild = func(string, []string, io.Reader, io.Writer) error {
		// As Ctrl-C at the terminal: the runner gets it too, and stops.
		if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
			t.Fatal(err)
		}
		time.Sleep(200 * time.Millisecond)
		return errors.New("signal: interrupt")
	}
	var out strings.Builder
	_ = run([]string{"with-pr-runner", "7", "-pr", "7"}, strings.NewReader(""), &out) // the interrupt makes it fail; only the cleanup is checked
	if _, err := os.Stat(prWorktree(clone, "7")); !os.IsNotExist(err) {
		t.Errorf("the worktree survived Ctrl-C:\n%s", out.String())
	}
}

func TestChildErr(t *testing.T) {
	exit := func(code int) error {
		return exec.Command("sh", "-c", "exit "+strconv.Itoa(code)).Run()
	}
	if childErr(nil) != nil || childErr(exit(1)) != errFailed { //nolint:errorlint // errFailed itself, not wrapped
		t.Error("pass or a failed check mapped wrong")
	}
	if err := childErr(exit(2)); err == nil || errors.Is(err, errFailed) {
		t.Errorf("a runner error became %v", err)
	}
}

// The runner is behind when the base has commits changing tools/handcheck
// (its tests aside) that the runner's HEAD lacks; a runner ahead of the
// base, or one that has merged it, is not.
func TestRunnerBehind(t *testing.T) {
	dir := t.TempDir()
	pubGit(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "tools/handcheck/script.go", "package main\n")
	pubGit(t, dir, "add", ".")
	pubGit(t, dir, "commit", "-q", "-m", "base")
	pubGit(t, dir, "switch", "-q", "-c", "branch")
	pubGit(t, dir, "switch", "-q", "main")
	write(t, dir, "handcheck/a.hc", "x\n")
	write(t, dir, "tools/handcheck/script_test.go", "package main\n")
	pubGit(t, dir, "add", ".")
	pubGit(t, dir, "commit", "-q", "-m", "scenario and tests only")
	pubGit(t, dir, "update-ref", "refs/remotes/origin/main", "HEAD")
	pubGit(t, dir, "switch", "-q", "branch")
	if got, err := runnerBehind(dir, "HEAD", "refs/remotes/origin/main"); err != nil || len(got) != 0 {
		t.Errorf("scenario and test changes on main: %q, %v; want none", got, err)
	}
	// The branch changes its own runner: ahead, not behind.
	write(t, dir, "tools/handcheck/run.go", "package main\n")
	pubGit(t, dir, "add", ".")
	pubGit(t, dir, "commit", "-q", "-m", "branch runner")
	if got, err := runnerBehind(dir, "HEAD", "refs/remotes/origin/main"); err != nil || len(got) != 0 {
		t.Errorf("a runner ahead of main: %q, %v; want none", got, err)
	}
	pubGit(t, dir, "switch", "-q", "main")
	write(t, dir, "tools/handcheck/script.go", "package main\n// user id\n")
	pubGit(t, dir, "add", ".")
	pubGit(t, dir, "commit", "-q", "-m", "a user step can ask for an id")
	pubGit(t, dir, "update-ref", "refs/remotes/origin/main", "HEAD")
	pubGit(t, dir, "switch", "-q", "branch")
	got, err := runnerBehind(dir, "HEAD", "refs/remotes/origin/main")
	if err != nil || len(got) != 1 || !strings.HasSuffix(got[0], " a user step can ask for an id") {
		t.Errorf("main changed the runner: %q, %v; want that one commit", got, err)
	}
	pubGit(t, dir, "merge", "-q", "--no-edit", "refs/remotes/origin/main")
	if got, err := runnerBehind(dir, "HEAD", "refs/remotes/origin/main"); err != nil || len(got) != 0 {
		t.Errorf("main merged in: %q, %v; want none", got, err)
	}
	if _, err := runnerBehind(dir, "HEAD", "refs/remotes/origin/nothing"); err == nil {
		t.Error("a missing base ref gave no error")
	}
}

// Subjects from the remote reach the terminal without their controls.
func TestRunnerBehindScreenSafe(t *testing.T) {
	dir := t.TempDir()
	pubGit(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "tools/handcheck/script.go", "package main\n")
	pubGit(t, dir, "add", ".")
	pubGit(t, dir, "commit", "-q", "-m", "base")
	write(t, dir, "tools/handcheck/script.go", "package main\n// x\n")
	pubGit(t, dir, "add", ".")
	pubGit(t, dir, "commit", "-q", "-m", "evil \x1b]52;c;aGk=\x07 \u202eok\u0085")
	got, err := runnerBehind(dir, "HEAD~1", "HEAD")
	if err != nil || len(got) != 1 || strings.ContainsAny(got[0], "\x1b\x07\u202e\u0085") || !strings.HasSuffix(got[0], " evil ]52;c;aGk= ok") {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestBehindNotice(t *testing.T) {
	commits := []string{"abc1234 a user step can ask for an id", "def5678 another"}
	base := behind{commits: commits, runnerDir: "/home/u/apron-tui", remote: "origin", base: "main"}
	has := func(t *testing.T, got string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("lacks %q:\n%s", w, got)
			}
		}
	}
	lacks := func(t *testing.T, got string, not ...string) {
		t.Helper()
		for _, w := range not {
			if strings.Contains(got, w) {
				t.Errorf("has %q:\n%s", w, got)
			}
		}
	}
	t.Run("pull request runner has them", func(t *testing.T) {
		n := base
		n.pr = "80"
		got := behindNotice(n)
		has(t, got, "this runner (tools/handcheck in /home/u/apron-tui) is behind origin/main:", "2 commits",
			"abc1234 a user step can ask for an id", "def5678 another", "git -C /home/u/apron-tui pull on main",
			"a rebase onto origin/main (the planner rebases slice and fix branches)", "make handcheck PR=80 RUNNER=pr")
		lacks(t, got, "as last fetched", "merge")
	})
	t.Run("pull request runner lacks them too", func(t *testing.T) {
		n := base
		n.pr, n.prBehind = "80", true
		got := behindNotice(n)
		has(t, got, "git -C /home/u/apron-tui pull on main", "(RUNNER=pr) lacks some of them too")
		lacks(t, got, "make handcheck PR=80 RUNNER=pr")
	})
	t.Run("this is the pull request's runner", func(t *testing.T) {
		n := base
		n.pr, n.prRunner, n.prBehind = "80", true, true
		got := behindNotice(n)
		has(t, got, "pull request 80's runner is behind origin/main", "branch needs them: a rebase onto origin/main")
		lacks(t, got, "pull on main", "RUNNER=pr", "/home/u/apron-tui")
	})
	t.Run("local run, last fetched", func(t *testing.T) {
		n := base
		n.commits, n.lastFetched = commits[:1], true
		got := behindNotice(n)
		has(t, got, "behind origin/main (as last fetched: git fetch origin main):", "1 commit there changes it")
		lacks(t, got, "RUNNER=pr")
	})
	t.Run("more than five", func(t *testing.T) {
		n := base
		n.commits = []string{"c1 a", "c2 b", "c3 c", "c4 d", "c5 e", "c6 f", "c7 g"}
		got := behindNotice(n)
		has(t, got, "7 commits", "  c5 e\n  ... and 2 more\n")
		lacks(t, got, "c6 f")
	})
}

// A pull request's run measures the runner against the base it fetched,
// and offers the pull request's own runner only when that has the
// changes; run as the pull request's own runner, it says the branch needs
// them.
func TestRunSaysRunnerBehindPR(t *testing.T) {
	remote, clone := prRepos(t)
	write(t, remote, "tools/handcheck/script.go", "package main\n")
	pubGit(t, remote, "add", ".")
	pubGit(t, remote, "commit", "-q", "-m", "a new step")
	missing := filepath.Join(t.TempDir(), "missing.hc")
	args := []string{"-session", "s", "-pr", "7", "-comment", "no", "-publish", "no", missing}
	t.Chdir(clone)
	var out strings.Builder
	if err := run(args, strings.NewReader(""), &out); err == nil || !strings.Contains(err.Error(), "no such file") {
		t.Fatalf("run: %v\n%s", err, out.String())
	}
	got := out.String()
	if !strings.Contains(got, "this runner (tools/handcheck in ") || !strings.Contains(got, " a new step") ||
		!strings.Contains(got, "(RUNNER=pr) lacks some of them too") || strings.Contains(got, "as last fetched") {
		t.Errorf("a stale checkout, pull request also behind:\n%s", got)
	}
	wt := filepath.Join(t.TempDir(), "pr7")
	pubGit(t, clone, "worktree", "add", "-q", "--detach", wt, "refs/handcheck/pr-7")
	t.Chdir(wt)
	out.Reset()
	_ = run(args, strings.NewReader(""), &out)
	got = out.String()
	if !strings.Contains(got, "pull request 7's runner is behind origin/main") || strings.Contains(got, "RUNNER=pr") {
		t.Errorf("run as the pull request's runner:\n%s", got)
	}
}

// run says the runner is behind before it parses a scenario (here a
// missing one), and says nothing once the runner has main's changes.
func TestRunSaysRunnerBehind(t *testing.T) {
	dir := t.TempDir()
	pubGit(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "tools/handcheck/script.go", "package main\n")
	pubGit(t, dir, "add", ".")
	pubGit(t, dir, "commit", "-q", "-m", "base")
	write(t, dir, "tools/handcheck/script.go", "package main\n// new step\n")
	pubGit(t, dir, "add", ".")
	pubGit(t, dir, "commit", "-q", "-m", "a new step")
	pubGit(t, dir, "update-ref", "refs/remotes/origin/main", "HEAD")
	pubGit(t, dir, "reset", "-q", "--hard", "HEAD~1")
	t.Chdir(dir)
	missing := filepath.Join(t.TempDir(), "missing.hc")
	var out strings.Builder
	if err := run([]string{"-session", "s", "-client", dir, missing}, strings.NewReader(""), &out); err == nil || !strings.Contains(err.Error(), "no such file") {
		t.Errorf("run: %v", err)
	}
	if !strings.Contains(out.String(), "is behind origin/main") || !strings.Contains(out.String(), " a new step") {
		t.Errorf("no notice:\n%s", out.String())
	}
	pubGit(t, dir, "merge", "-q", "--ff-only", "refs/remotes/origin/main")
	out.Reset()
	_ = run([]string{"-session", "s", "-client", dir, missing}, strings.NewReader(""), &out)
	if strings.Contains(out.String(), "behind") {
		t.Errorf("a notice on an up-to-date runner:\n%s", out.String())
	}
}
