package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// Each window has its own run directory, under runs/ in the cache: parallel
// sessions, each in its own window, never share one.
func TestRunDirPerWindow(t *testing.T) {
	base := t.TempDir()
	a, err := windowRunDir(base, "hc-a")
	if err != nil {
		t.Fatal(err)
	}
	b, err := windowRunDir(base, "hc-b")
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatalf("both windows run in %s", a)
	}
	for _, d := range []string{a, b} {
		if filepath.Dir(d) != filepath.Join(base, "runs") {
			t.Errorf("%s is not under %s", d, filepath.Join(base, "runs"))
		}
	}
}

// A label that is no single plain path element (-window takes any text)
// is refused, never joined into a path.
func TestRunDirRefusesBadLabel(t *testing.T) {
	for _, bad := range []string{"", ".", "..", "../x", "a/b", `a\b`, "-x", "a b", "hc\x00"} {
		if d, err := windowRunDir(t.TempDir(), bad); err == nil {
			t.Errorf("%q: run directory %s, want an error", bad, d)
		}
	}
}

// The hit (2026-12-19): a run that starts while another window's run is
// going leaves that run's files alone; it empties only its own directory.
func TestFreshRunDirKeepsOtherWindows(t *testing.T) {
	base := t.TempDir()
	other, err := freshRunDir(base, "hc-other")
	if err != nil {
		t.Fatal(err)
	}
	client := filepath.Join(other, "client")
	write(t, other, "client", "binary")
	mine, err := freshRunDir(base, "hc-mine")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(client); err != nil {
		t.Errorf("the other window's client is gone: %v", err)
	}
	for _, d := range []string{"config", "state"} {
		if fi, err := os.Stat(filepath.Join(mine, d)); err != nil || !fi.IsDir() {
			t.Errorf("%s/%s: %v", mine, d, err)
		}
	}
	// Its own last run's files go.
	write(t, mine, "state/old", "x")
	if _, err := freshRunDir(base, "hc-mine"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(mine, "state", "old")); !os.IsNotExist(err) {
		t.Errorf("the last run's state is left: %v", err)
	}
}

// Two runs that build the same commit at once (two sessions on the same
// aprond commit) both get a working binary: neither removes the other's
// source or half-built file.
func TestBuildCommitConcurrent(t *testing.T) {
	repo := t.TempDir()
	write(t, repo, "go.mod", "module example.test/srv\n\ngo 1.21\n")
	write(t, repo, "cmd/s/main.go", "package main\n\nfunc main() {}\n")
	cmd := exec.Command("sh", "-c", "git init -q && git add . && git -c user.name=t -c user.email=t@x.test -c commit.gpgsign=false commit -q -m x && git rev-parse HEAD")
	cmd.Dir = repo
	cmd.Env = cleanGitEnv(os.Environ())
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	sha := lines[len(lines)-1]
	cache := t.TempDir()
	const n = 6
	var wg sync.WaitGroup
	errs := make([]error, n)
	bins := make([]string, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			bins[i], errs[i] = buildServer(repo, sha, "./cmd/s", cache)
		}()
	}
	wg.Wait()
	for i := range n {
		if errs[i] != nil {
			t.Fatalf("build %d: %v", i, errs[i])
		}
		if fi, err := os.Stat(bins[i]); err != nil || fi.Size() == 0 {
			t.Errorf("build %d: %s: %v", i, bins[i], err)
		}
	}
	// No source or half-built file left beside the binary.
	ents, _ := os.ReadDir(filepath.Dir(bins[0]))
	for _, e := range ents {
		if e.Name() != "bin" {
			t.Errorf("left in the cache: %s", e.Name())
		}
	}
}

// Closing a window removes its run directory, and only its: one per
// branch would otherwise pile up where one shared directory was replaced
// by the next run. A label no run directory takes removes nothing.
func TestRemoveRunDir(t *testing.T) {
	base := t.TempDir()
	mine, _ := freshRunDir(base, "hc-mine")
	other, _ := freshRunDir(base, "hc-other")
	if err := removeRunDir(base, "hc-mine"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mine); !os.IsNotExist(err) {
		t.Errorf("%s is left: %v", mine, err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("the other window's run directory is gone: %v", err)
	}
	if err := removeRunDir(base, "../hc-other"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("a bad label removed %s: %v", other, err)
	}
}

// The tests' runner cache is not the user's (TestMain), so closeRun in a
// test removes nothing of the user's.
func TestHandcheckBaseIsTemporaryInTests(t *testing.T) {
	base, err := handcheckBase()
	if err != nil {
		t.Fatal(err)
	}
	if cache, err := os.UserCacheDir(); err == nil && strings.HasPrefix(base, cache) {
		t.Errorf("tests use the user's cache: %s", base)
	}
}

// Closing a window (handcheck close, stale -close) closes its blocks and
// then removes its run directory, never another window's; a window with
// nothing left in it still loses its run directory.
func TestCloseRunRemovesItsRunDir(t *testing.T) {
	base, err := handcheckBase()
	if err != nil {
		t.Fatal(err)
	}
	mine, err := freshRunDir(base, "hc-foo")
	if err != nil {
		t.Fatal(err)
	}
	other, err := freshRunDir(base, "hc-other")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(filepath.Join(base, "runs")) })
	f := &fakeRex{
		windows: `{"windows":[{"window_id":"w1","label":"hc-foo"},{"window_id":"w2","label":"hc-other"}]}`,
		blocks:  `{"blocks":[{"block_id":"b1","label":"hc server","window_id":"w1"},{"block_id":"b2","label":"hc server","window_id":"w2"}]}`,
	}
	n, err := closeRun(&rexDriver{r: f, session: "s", window: "hc-foo"}, "self")
	if err != nil || n != 1 {
		t.Fatalf("closeRun = %d, %v", n, err)
	}
	if _, err := os.Stat(mine); !os.IsNotExist(err) {
		t.Errorf("%s is left: %v", mine, err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("the other window's run directory is gone: %v", err)
	}
	// No window by that label any more: its run directory still goes.
	empty := &fakeRex{windows: `{"windows":[]}`, blocks: `{"blocks":[]}`}
	if n, err := closeRun(&rexDriver{r: empty, session: "s", window: "hc-other"}, ""); err != nil || n != 0 {
		t.Fatalf("closeRun with no window = %d, %v", n, err)
	}
	if _, err := os.Stat(other); !os.IsNotExist(err) {
		t.Errorf("%s is left: %v", other, err)
	}
}

// A -window label no run directory can take stops a run and a close
// before either fetches, builds or closes anything: the refusal comes
// before the rex session is even looked for.
func TestBadWindowLabelRefusedFirst(t *testing.T) {
	t.Setenv("REX_BLOCK", "")
	for _, args := range [][]string{
		{"-window", "my check", "x.hc"},
		{"close", "-window", "a/b"},
	} {
		err := run(args, nil, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "not a label a run directory can take") {
			t.Errorf("%q: %v, want the label refused", args, err)
		}
	}
}
