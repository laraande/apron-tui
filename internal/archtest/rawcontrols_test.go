package archtest

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// A raw control or bidi character in a source file (docs/DESIGN.md §2) is
// invisible in an editor and a diff, and a bidi control can make code read
// differently from how it compiles (CVE-2021-42574, "Trojan Source"), or a
// doc or skill read differently by an agent. staticcheck ST1018 checks Go
// string literals only, so this test reads every byte of every source,
// script, workflow, doc and mockup file (sourceGlobs): comments and
// identifiers too. Write such a character as an escape (\u202e, \x1b).
// Golden files are not checked: they hold real escape sequences on
// purpose.

// rawControl is one character a source file may not hold.
type rawControl struct {
	line, col int    // 1-based; col counts bytes
	what      string // "U+202E", or "invalid UTF-8 byte 0x9B"
}

// forbidden reports a rune a source file may not hold raw: C0 but tab and
// newline (so CR is caught), DEL, C1, the bidi controls sanitize removes (design
// §9.1 step 4: U+202A–U+202E, U+2066–U+2069, LRM, RLM, ALM), the BOM, and
// the line and paragraph separators U+2028 and U+2029, which some editors
// and JavaScript take as line breaks. Zero-width characters are allowed:
// emoji need ZWJ, Persian needs ZWNJ, the docs show a ZWSP in a lookalike
// name, and Go identifiers can't hold them.
func forbidden(r rune) bool {
	switch {
	case r == '\t', r == '\n':
		return false
	case r < 0x20, r == 0x7f, r >= 0x80 && r <= 0x9f:
		return true
	case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069,
		r == 0x200e, r == 0x200f, r == 0x061c:
		return true
	case r == 0xfeff, r == 0x2028, r == 0x2029:
		return true
	}
	return false
}

// rawControls returns every forbidden rune and invalid UTF-8 byte in b.
func rawControls(b []byte) []rawControl {
	var found []rawControl
	line, start := 1, 0
	for i := 0; i < len(b); {
		r, n := utf8.DecodeRune(b[i:])
		switch {
		case r == utf8.RuneError && n == 1:
			found = append(found, rawControl{line, i - start + 1, fmt.Sprintf("invalid UTF-8 byte 0x%02X", b[i])})
		case forbidden(r):
			found = append(found, rawControl{line, i - start + 1, fmt.Sprintf("U+%04X", r)})
		}
		i += n
		if r == '\n' {
			line, start = line+1, i
		}
	}
	return found
}

func TestRawControls(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want []rawControl
	}{
		{"package x\n\tvar s = \"\\u202e\\x1b\" // tab and newline are fine\n", nil},
		{"\u00e9\u4e16\U0001F600 \u00a0\u200b\n", nil}, // printable non-ASCII is fine
		{"a\r\n", []rawControl{{1, 2, "U+000D"}}},
		{"\x00\x1b\x7f", []rawControl{{1, 1, "U+0000"}, {1, 2, "U+001B"}, {1, 3, "U+007F"}}},
		{"\n\n// \u0085 \u009b", []rawControl{{3, 4, "U+0085"}, {3, 7, "U+009B"}}},
		{"// x\u202ay\u202ez", []rawControl{{1, 5, "U+202A"}, {1, 9, "U+202E"}}},
		{"\u2066\u2069\u200e\u200f\u061c", []rawControl{{1, 1, "U+2066"}, {1, 4, "U+2069"}, {1, 7, "U+200E"}, {1, 10, "U+200F"}, {1, 13, "U+061C"}}},
		{"\ufeffpackage x", []rawControl{{1, 1, "U+FEFF"}}},
		{"a\u2028b\u2029", []rawControl{{1, 2, "U+2028"}, {1, 6, "U+2029"}}},
		{"ok\n\x9bx\xff", []rawControl{{2, 1, "invalid UTF-8 byte 0x9B"}, {2, 3, "invalid UTF-8 byte 0xFF"}}},
	} {
		got := rawControls([]byte(tc.in))
		if fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Errorf("rawControls(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

// TestNoRawControlsInSource reads every file git tracks that matches
// sourceGlobs, outside the protocol/ submodule, and fails on each raw control or bidi
// character (forbidden) and each invalid UTF-8 byte, naming file:line:col
// and the code point.
func TestNoRawControlsInSource(t *testing.T) {
	files := sourceFiles(t)
	for _, f := range slices.Sorted(maps.Keys(files)) {
		for _, c := range rawControls(files[f]) {
			t.Errorf("%s:%d:%d: raw %s; write it as an escape", f, c.line, c.col, c.what)
		}
	}
}

// Git sets GIT_DIR in hooks, and `git rebase --exec` sets it in a linked
// worktree: the scan must still read the files, not pass on none.
func TestSourceFilesIgnoreGitEnv(t *testing.T) {
	gitDir, err := gitOutput("rev-parse", "--absolute-git-dir")
	if err != nil {
		skipOutsideCheckout(t, err)
		t.Fatal(err)
	}
	t.Setenv("GIT_DIR", strings.TrimSpace(string(gitDir)))
	t.Setenv("GIT_WORK_TREE", t.TempDir())
	sourceFiles(t)
}

// sourceGlobs is the files the scan reads: code, scripts and the files
// that run them, docs, templates and mockups. A pathspec * crosses /.
// Golden files are left out: they hold real escape sequences on purpose.
var sourceGlobs = []string{"*.go", "*.py", "*.md", "*.sh", "*.js", "*.mjs",
	"*.yml", "*.yaml", "*Makefile", "*.tmpl", "*.hc", "*.html", "*.json"}

// sourceFiles returns each file git tracks that matches sourceGlobs,
// outside protocol/, by its path from the repository root. Outside a git checkout
// (a source tarball) it skips the test; it fails unless it read
// internal/archtest/imports_test.go, so a wrong listing can't pass.
func sourceFiles(t *testing.T) map[string][]byte {
	t.Helper()
	root, err := gitOutput("rev-parse", "--show-toplevel")
	if err != nil {
		skipOutsideCheckout(t, err)
		t.Fatal(err)
	}
	dir := strings.TrimSpace(string(root))
	args := slices.Concat([]string{"-C", dir, "ls-files", "-z", "--"}, sourceGlobs, []string{":(exclude)protocol/"})
	out, err := gitOutput(args...)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, f := range bytes.Split(bytes.TrimSuffix(out, []byte{0}), []byte{0}) {
		b, err := os.ReadFile(filepath.Join(dir, string(f)))
		if errors.Is(err, fs.ErrNotExist) {
			continue // deleted in the working tree: nothing to check
		}
		if err != nil {
			t.Fatal(err)
		}
		files[string(f)] = b
	}
	if _, ok := files["internal/archtest/imports_test.go"]; !ok {
		t.Fatalf("read %d files from %s, not internal/archtest/imports_test.go: the listing is wrong", len(files), dir)
	}
	return files
}

// skipOutsideCheckout skips the test when err says there is no git
// checkout (a source tarball); any other git error is the caller's to
// fail on.
func skipOutsideCheckout(t *testing.T, err error) {
	t.Helper()
	if strings.Contains(err.Error(), "not a git repository") {
		t.Skipf("not in a git checkout: %v", err)
	}
}

// repoEnv is the variables that point git at another repository, index
// or worktree, or change how a pathspec matches (with GIT_GLOB_PATHSPECS
// a * would not cross /). gitOutput drops them and keeps the rest (GIT_CONFIG_*, for
// a CI that sets safe.directory that way).
var repoEnv = []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE",
	"GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY", "GIT_PREFIX",
	"GIT_GLOB_PATHSPECS", "GIT_NOGLOB_PATHSPECS", "GIT_LITERAL_PATHSPECS",
	"GIT_ICASE_PATHSPECS", "LC_ALL"}

// gitOutput runs git in this checkout, whatever repository the caller's
// environment names, and in the C locale, so its messages can be matched.
func gitOutput(args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	env := []string{"LC_ALL=C"}
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if !slices.Contains(repoEnv, name) {
			env = append(env, kv)
		}
	}
	cmd.Env = env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w\n%s", strings.Join(args, " "), err, stderr.String())
	}
	return out, nil
}
