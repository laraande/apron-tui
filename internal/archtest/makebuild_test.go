package archtest

import (
	"os/exec"
	"strings"
	"testing"
)

// buildCmd is the command README.md's Build section gives for the binary.
const buildCmd = "go build -o apron-tui ./cmd/apron-tui"

// makeDryRun prints what make would run for args in the repo root, without
// running it (make -n).
func makeDryRun(t *testing.T, args ...string) string {
	t.Helper()
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("make not on PATH")
	}
	cmd := exec.Command("make", append([]string{"-n", "--no-print-directory", "-C", repoRoot(t)}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("make -n %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// A bare make, the first thing someone who checked the repo out tries,
// builds ./apron-tui as README's Build section does (TOOLING: "A bare
// `make` builds no binary").
func TestBareMakeBuildsBinary(t *testing.T) {
	if got := makeDryRun(t); strings.TrimSpace(got) != buildCmd {
		t.Errorf("make with no target would run %q; want %q", got, buildCmd)
	}
	if got := makeDryRun(t, "build"); strings.TrimSpace(got) != buildCmd {
		t.Errorf("make build would run %q; want %q", got, buildCmd)
	}
}

// make help still lists the targets, the build target among them.
func TestMakeHelpListsBuild(t *testing.T) {
	if got := makeDryRun(t, "help"); !strings.Contains(got, "make build") {
		t.Errorf("make help does not list make build:\n%s", got)
	}
}
