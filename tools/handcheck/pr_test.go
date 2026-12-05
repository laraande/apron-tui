package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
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
