package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Where apron-tui's own folders stop every upload, the status bar says which
// folder and why, whole at 44 columns too (docs/briefs/
// fix-upload-large-state-folder.md, F1, F2, F4).
func TestUploadSaysWhyNoFileGoes(t *testing.T) {
	shell := func(t *testing.T) (m *Shell, state string) {
		t.Helper()
		m, _, d := uploadShell(t, Options{}, 100, 30)
		state = filepath.Join(d.dir, ".local", "state", "apron-tui")
		if err := os.MkdirAll(state, 0o700); err != nil {
			t.Fatal(err)
		}
		d.env.Own[1] = state
		return m, state
	}
	refused := func(t *testing.T, m *Shell, long, short string) {
		t.Helper()
		uploadEnter(t, m, "/upload a.png")
		wholeOnBar(t, m, long, short)
		if m.confirm != nil || m.look != nil || string(m.draft) != "/upload a.png" {
			t.Errorf("asked %q, draft %q", askedText(m), string(m.draft))
		}
	}
	t.Run("too many files", func(t *testing.T) {
		m, state := shell(t)
		for i := range 10_001 {
			if err := os.WriteFile(filepath.Join(state, fmt.Sprint(i)), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		refused(t, m, "can't send any file: too many files in ~/.local/state/apron-tui (limit 10,000)",
			"too many in ~/.local/state/apron-tui")
	})
	t.Run("can't be read", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root reads all")
		}
		m, state := shell(t)
		if err := os.Chmod(state, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(state, 0o700) })
		refused(t, m, "can't send any file: can't read ~/.local/state/apron-tui: permission denied",
			"can't read ~/.local/state/apron-tui")
	})
	// A folder's name can hold anything a file system takes.
	t.Run("a name with controls", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root reads all")
		}
		m, state := shell(t)
		odd := filepath.Join(state, "x\x1b[31m\u202ey")
		if err := os.Mkdir(odd, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(odd, 0o700) })
		uploadEnter(t, m, "/upload a.png")
		for _, got := range []string{noteText(m), shortNote(m)} {
			if !strings.Contains(got, "can't read ~/.local/state/apron-tui/x") || strings.ContainsAny(got, "\x1b\u202e") {
				t.Errorf("bar %q", got)
			}
		}
	})
}
