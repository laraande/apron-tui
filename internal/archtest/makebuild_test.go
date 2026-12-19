package archtest

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// buildCmd is the command README.md's Build section gives for the binary.
const buildCmd = "go build -o apron-tui ./cmd/apron-tui"

// makeEnv is the environment without the variables a parent make passes on
// (jobserver fds, flags such as --trace): under `make -j check` the inner
// make would warn about them, or print more than the dry run.
func makeEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		switch name {
		case "MAKEFLAGS", "MFLAGS", "GNUMAKEFLAGS", "MAKELEVEL":
			continue
		}
		env = append(env, kv)
	}
	return env
}

// makeDryRun prints what make would run for args in the repo root, without
// running it (make -n). Only stdout counts: a warning on stderr can't change
// the result.
func makeDryRun(t *testing.T, args ...string) string {
	t.Helper()
	// A make that can't run (on a Mac without the Command Line Tools,
	// /usr/bin/make is a shim that fails) skips, as no make does.
	ver := exec.Command("make", "--version")
	ver.Env = makeEnv()
	if err := ver.Run(); err != nil {
		t.Skipf("no working make: %v", err)
	}
	cmd := exec.Command("make", append([]string{"-n", "--no-print-directory", "-C", repoRoot(t)}, args...)...)
	cmd.Env = makeEnv()
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		var stderr []byte
		if errors.As(err, &ee) {
			stderr = ee.Stderr
		}
		t.Fatalf("make -n %s: %v\n%s%s", strings.Join(args, " "), err, out, stderr)
	}
	return string(out)
}

// A bare make, the first thing someone who checked the repo out tries,
// builds ./apron-tui as README's Build section does.
func TestBareMakeBuildsBinary(t *testing.T) {
	if got := makeDryRun(t); strings.TrimSpace(got) != buildCmd {
		t.Errorf("make with no target would run %q; want %q", got, buildCmd)
	}
	if got := makeDryRun(t, "build"); strings.TrimSpace(got) != buildCmd {
		t.Errorf("make build would run %q; want %q", got, buildCmd)
	}
}

// make help still lists the targets, the build target first.
func TestMakeHelpListsBuildFirst(t *testing.T) {
	got := makeDryRun(t, "help")
	first, _, _ := strings.Cut(strings.TrimSpace(got), "\n")
	if !strings.Contains(first, "make, make build") {
		t.Errorf("make help's first line is not make build's:\n%s", got)
	}
}
