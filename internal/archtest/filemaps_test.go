package archtest

import (
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var (
	// goFileName finds the Go files a text names. A file of another package
	// is written with its path (internal/client/events.go) and is matched
	// whole.
	goFileName = regexp.MustCompile(`[\w./-]*\w\.go\b`)
	// goFileEntry finds what describes a file: its name, or a list of names,
	// and a colon, at the start of an item or of a sentence, in a text whose
	// line breaks are spaces.
	goFileEntry = regexp.MustCompile(`(?:- |\. )((?:\w+\.go, )*\w+\.go): `)
)

// fileMapProblems compares the "# Files" section of a package comment with
// the package's production files: one line for each file the section has no
// entry for (goFileEntry; a mention in another file's entry, or elsewhere in
// the comment, is none), and for each name in it that is no production file
// of the package. A name with a path is another package's file and is not
// checked.
func fileMapProblems(doc string, files []string) []string {
	_, section, found := strings.Cut("\n"+doc, "\n# Files\n")
	if !found {
		return []string{`no "# Files" section`}
	}
	section, _, _ = strings.Cut(section, "\n# ")
	described := map[string]bool{}
	for _, entry := range goFileEntry.FindAllStringSubmatch(strings.Join(strings.Fields(section), " "), -1) {
		for name := range strings.SplitSeq(entry[1], ", ") {
			described[name] = true
		}
	}
	named := map[string]bool{}
	var problems []string
	for _, name := range goFileName.FindAllString(section, -1) {
		if strings.Contains(name, "/") || named[name] {
			continue
		}
		named[name] = true
		if !slices.Contains(files, name) {
			problems = append(problems, fmt.Sprintf("%s is named under # Files, but is no production file of the package", name))
		}
	}
	for _, f := range files {
		if !described[f] {
			problems = append(problems, fmt.Sprintf("%s has no entry under # Files: add one that says what it holds (`- %s: ...`)", f, f))
		}
	}
	return problems
}

// The doc.go of internal/client and of internal/ui is the map of its
// package. It has an entry for every production file, so that a new file
// comes with its line (docs/health/2026-12-28-m3.md, #6).
func TestDocDescribesEveryFile(t *testing.T) {
	for _, pkg := range []string{"client", "ui"} {
		t.Run(pkg, func(t *testing.T) {
			dir := filepath.Join(repoRoot(t), "internal", pkg)
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			var files []string
			for _, e := range entries {
				name := e.Name()
				if !e.IsDir() && strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
					files = append(files, name)
				}
			}
			f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, "doc.go"), nil, parser.ParseComments|parser.PackageClauseOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range fileMapProblems(f.Doc.Text(), files) {
				t.Errorf("internal/%s/doc.go: %s", pkg, p)
			}
		})
	}
}

func TestFileMapProblems(t *testing.T) {
	files := []string{"a.go", "a_b.go", "doc.go"}
	const all = "Package x.\n\n# Files\n\n  - a.go, a_b.go: the topics.\n  - doc.go: this.\n"
	for _, c := range []struct {
		name, doc string
		want      []string
	}{
		{"every file", all, nil},
		{"another package's file", all + "    It feeds internal/ui/z.go.\n", nil},
		{"a name after the section", all + "\n# Events\n\nold.go is not looked at.\n", nil},
		{"no section", "Package x: a.go, a_b.go, doc.go.\n", []string{`no "# Files" section`}},
		{"a file named only elsewhere", "See a.go.\n\n# Files\n\n  - a_b.go: b.\n  - doc.go: this.\n\n# Events\n\na.go has them.\n",
			[]string{"a.go has no entry under # Files: add one that says what it holds (`- a.go: ...`)"}},
		{"a file named only in another's entry", "# Files\n\n  - a_b.go: what a.go\n    leaves (not a.go): b.\n  - doc.go: this.\n",
			[]string{"a.go has no entry under # Files: add one that says what it holds (`- a.go: ...`)"}},
		{"entries inside an item", "# Files\n\n  - The topics. a.go: a.\n    a_b.go,\n    doc.go: the rest.\n", nil},
		{"a file that is gone", all + "  - old.go: gone.\n",
			[]string{"old.go is named under # Files, but is no production file of the package"}},
		{"a test file", all + "    Tested in a_test.go.\n",
			[]string{"a_test.go is named under # Files, but is no production file of the package"}},
	} {
		if got := fileMapProblems(c.doc, files); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
