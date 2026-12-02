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
// (docs/DESIGN.md §11). It needs uv:
//
//	go test -tags conformance ./cmd/apron-conform-adapter
func TestConformance(t *testing.T) {
	if _, err := exec.LookPath("uv"); err != nil {
		t.Skip("needs uv")
	}
	dir := t.TempDir()
	bin, adapter := filepath.Join(dir, "apron-tui"), filepath.Join(dir, "adapter")
	for out, pkg := range map[string]string{bin: "../apron-tui", adapter: "."} {
		if b, err := exec.Command("go", "build", "-o", out, pkg).CombinedOutput(); err != nil {
			t.Fatalf("go build %s: %v\n%s", pkg, err, b)
		}
	}
	for _, mode := range []string{"", "--paste"} {
		t.Run("listener"+mode, func(t *testing.T) {
			report := filepath.Join(t.TempDir(), "report.json")
			cmd := exec.Command("uv", "run", "protocol/tests/conformance/conform_client.py",
				"--adapter", strings.TrimSpace(adapter+" "+mode+" --bin "+bin), "--json", report)
			cmd.Dir = "../.."
			b, err := cmd.CombinedOutput()
			t.Logf("%s", b)
			if err != nil {
				t.Fatalf("conform_client.py: %v", err)
			}
			// What DESIGN §11 expects: no failure or warning, and a skip
			// only for email and the token endpoint check.
			for _, l := range strings.Split(string(b), "\n") {
				f := strings.Fields(l)
				if len(f) < 2 {
					continue
				}
				switch f[0] {
				case "FAIL", "WARN":
					t.Errorf("%s", l)
				case "SKIP":
					if !strings.HasPrefix(f[1], "email.") && f[1] != "external.A1.iss" {
						t.Errorf("unexpected skip: %s", l)
					}
				}
			}
			if _, err := os.Stat(report); err != nil {
				t.Errorf("no report: %v", err)
			}
		})
	}
}
