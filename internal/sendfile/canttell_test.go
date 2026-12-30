package sendfile

import (
	"errors"
	"fmt"
	"os"
	"testing"
)

// A refusal that is no fault of the file names the folder of apron-tui's own
// that is, and says what is wrong with it (docs/briefs/
// fix-upload-large-state-folder.md, F1 to F3).
func TestOpenSaysWhyItCantTell(t *testing.T) {
	d := dir(t)
	file := write(t, d+"/file", "x")
	config, state := d+"/config", d+"/state"
	refused := func(t *testing.T, home, want string) {
		t.Helper()
		f, err := Open(file, Env{Home: home, Own: []string{config, state}})
		if err == nil {
			f.File.Close()
		}
		if !errors.Is(err, ErrCantTell) || err.Error() != want {
			t.Errorf("home %q: %v\nwant %s", home, err, want)
		}
	}
	fill := func(t *testing.T, folder string, n int) {
		t.Helper()
		if err := os.RemoveAll(folder); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		for i := range n {
			write(t, fmt.Sprintf("%s/%d", folder, i), "")
		}
	}
	closed := func(t *testing.T, folder string, mode os.FileMode) {
		t.Helper()
		if os.Geteuid() == 0 {
			t.Skip("root reads all")
		}
		if err := os.Chmod(folder, mode); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })
	}

	t.Run("too many", func(t *testing.T) {
		// The folder that holds the most is named, not the one being listed
		// when the limit is passed: the state folder is listed last.
		fill(t, config, maxEntries)
		fill(t, state, 1)
		refused(t, d, "can't send any file: too many files in ~/config (limit 10,000)")
		fill(t, config, 1)
		fill(t, state, maxEntries)
		refused(t, d, "can't send any file: too many files in ~/state (limit 10,000)")
		refused(t, d+"/", "can't send any file: too many files in ~/state (limit 10,000)")
		// Not under the home directory, though its path starts the same.
		refused(t, d+"/sta", "can't send any file: too many files in "+state+" (limit 10,000)")
		refused(t, "", "can't send any file: too many files in "+state+" (limit 10,000)")
	})
	t.Run("a folder that can't be listed", func(t *testing.T) {
		fill(t, config, 1)
		fill(t, state, 1)
		if err := os.Mkdir(state+"/inner", 0o700); err != nil {
			t.Fatal(err)
		}
		closed(t, state+"/inner", 0)
		refused(t, d, "can't send any file: can't read ~/state/inner: permission denied")
	})
	t.Run("a folder whose entries can't be looked at", func(t *testing.T) {
		fill(t, config, 1)
		fill(t, state, 1)
		closed(t, state, 0o400)
		refused(t, d, "can't send any file: can't read ~/state: permission denied")
	})
	t.Run("a symlink whose target can't be looked at", func(t *testing.T) {
		fill(t, config, 1)
		fill(t, state, 1)
		write(t, d+"/shut/target", "")
		link(t, d+"/shut/target", state+"/pointer")
		closed(t, d+"/shut", 0)
		refused(t, d, "can't send any file: can't read ~/state/pointer: permission denied")
	})
}
