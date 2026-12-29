//go:build conformance

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestConformance runs the spec's sign-in conformance driver against
// apron-tui, once with each way of handing over the redirect
// (docs/DESIGN.md §11; docs/CONFORMANCE.md). It needs uv. Run it with
// -count=1, since the cache does not see apron-tui or the driver, and -v
// for the driver's report. Each mode's driver listens on free ports
// below the kernel's own (freeListen), so it rarely clashes with another
// run or with `go test ./...`, and a mode whose ports were taken before
// the driver bound them runs once more on new ones (runDriver):
//
//	go test -count=1 -v -tags conformance -run TestConformance ./cmd/apron-conform-adapter
func TestConformance(t *testing.T) {
	if _, err := exec.LookPath("uv"); err != nil {
		// Fail, not skip: whoever sets the tag wants the run, and a skip
		// reads as ok.
		t.Fatal("needs uv (https://docs.astral.sh/uv/), to run conform_client.py")
	}
	dir := t.TempDir()
	bin, adapter := filepath.Join(dir, "apron-tui"), filepath.Join(dir, "adapter")
	for out, pkg := range map[string]string{bin: "../apron-tui", adapter: "."} {
		if b, err := exec.Command("go", "build", "-o", out, pkg).CombinedOutput(); err != nil {
			t.Fatalf("go build %s: %v\n%s", pkg, err, b)
		}
	}
	for _, mode := range []struct{ name, flag string }{{"listener", ""}, {"paste", " --paste"}} {
		t.Run(mode.name, func(t *testing.T) {
			report := filepath.Join(t.TempDir(), "report.json")
			// Free ports, not the driver's default 38765-38767, which
			// another worktree's run may hold, and once more on new ones
			// when a port is taken before the driver binds it
			// (docs/CONFORMANCE.md).
			b, err := runDriver(freeListen, func(listen string) ([]byte, error) {
				cmd := exec.Command("uv", driverArgs(adapter+mode.flag+" --bin "+bin, listen, report)...)
				cmd.Dir = "../.."
				return cmd.CombinedOutput()
			}, t.Logf)
			t.Logf("%s", b)
			if err != nil {
				t.Fatal(err)
			}
			// What DESIGN §11 expects: every other test passes, and these
			// alone skip or need a person.
			want := map[string]string{
				"external.A1.iss":         "SKIP",
				"email.A1.link-server":    "SKIP",
				"email.A1.link-no-server": "SKIP",
				"external.A2.webview":     "MANUAL",
			}
			pass := 0
			for _, l := range strings.Split(string(b), "\n") {
				f := strings.Fields(l)
				if len(f) < 2 {
					continue
				}
				switch f[0] {
				case "PASS":
					pass++
					if want[f[1]] != "" {
						t.Errorf("%s passed; DESIGN §11 says %s", f[1], want[f[1]])
					}
				case "FAIL", "WARN", "SKIP", "MANUAL":
					if want[f[1]] != f[0] {
						t.Errorf("%s", l)
					}
				}
			}
			if pass != 13 {
				t.Errorf("%d tests passed, want 13", pass)
			}
			// token.A1.per-server: the session on A resumes with A's token,
			// so the leak check saw a token to leak.
			if !strings.Contains(string(b), "the client resumed its session on A with A's token") {
				t.Error("the client did not resume its session on A with A's token")
			}
			// docs/DESIGN.md §12 M2: token.shape.latest passes with tail
			// reconnecting by itself, and the held connection too
			// (docs/DESIGN.md §5.5).
			if strings.Contains(string(b), "did not reconnect by itself") {
				t.Error("the client did not reconnect by itself; the driver connected it")
			}
			if _, err := os.Stat(report); err != nil {
				t.Errorf("no report: %v", err)
			}
		})
	}
}
