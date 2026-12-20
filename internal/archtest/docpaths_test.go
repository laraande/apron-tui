package archtest

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// A living doc that names a repo path which no longer exists sends its
// reader, person or agent, to nothing (the backlog and docs review,
// 2026-12-11, found docs describing files that had moved). This test
// checks every backticked repo path in every living doc: it exists, or
// the doc marks it *(planned)* right after the closing backtick.
//
// A repo path is a backticked span with no space whose first segment is
// a top-level folder of this repository (`internal/store`,
// `.claude/scripts/rebase.py`), with a leading ./ dropped and a
// trailing :line, #anchor or / ignored. A span with a pattern or a
// placeholder in it (* ? [ { < $ ...) is not checked: it names many
// paths or none. Lines in code fences (``` or ~~~) are not checked:
// they are commands and output, not references. protocol/ is the spec's
// submodule and is not checked. A *(planned)* mark on a path that
// exists is reported too: the doc should drop it.
//
// Records, never edited after the fact, are not living docs
// (docRecords, the records of pr-ready step 0): HISTORY.md, the journal, the
// chain's ledgers, the nits and pattern files, the briefs, the
// 2026-12-01 reviews, the dated health reviews, the mockups, and test
// data. A brief also names the files its slice is still to make, and
// it is the slice branch's first commit, which passes go test alone.

// docRecords are the path prefixes of docs that are records, not
// living docs. docs/health/README.md is the one living doc under
// docs/health/ (docHealthReview tells the two apart).
var docRecords = []string{"HISTORY.md", "docs/journal/", "docs/chain/", "docs/review/nits/",
	"docs/review/patterns/", "docs/briefs/", "docs/reviews/", "docs/mockups/", "protocol/"}

// docHealthReview matches a dated health review, docs/health/YYYY-MM-DD-*.md.
var docHealthReview = regexp.MustCompile(`^docs/health/\d{4}-\d{2}-\d{2}-[^/]*\.md$`)

// livingDoc reports whether the tracked .md file at path is a living doc.
func livingDoc(path string) bool {
	if !strings.HasSuffix(path, ".md") || docHealthReview.MatchString(path) ||
		strings.Contains("/"+path, "/testdata/") {
		return false
	}
	for _, p := range docRecords {
		if strings.HasPrefix(path, p) {
			return false
		}
	}
	return true
}

var backticked = regexp.MustCompile("`([^`\n]+)`")

// docPathPattern is what makes a span a pattern or a placeholder.
const docPathPattern = "*?[]{}<>$|\\"

var docPathSuffix = regexp.MustCompile(`(:\d+(-\d+)?(:\d+)?|#[^/]*)$`)

// plannedMark, right after a span's closing backtick (a space between
// allowed), says the path is to be made, not yet there.
const plannedMark = "*(planned)*"

// docPathProblems returns one line per backticked repo path in text
// (the doc at name) that is neither in exists nor marked planned, and
// one per path marked planned that exists. top holds the top-level
// folders; exists holds every tracked file and every folder above one,
// without a trailing slash.
func docPathProblems(name, text string, top, exists map[string]bool) []string {
	var problems []string
	fence := "" // the open fence's run of ` or ~, "" outside one
	fenceLine := 0
	for i, line := range strings.Split(text, "\n") {
		if run := fenceRun(line); run != "" {
			switch {
			case fence == "":
				fence, fenceLine = run, i+1
			case run[0] == fence[0] && len(run) >= len(fence) &&
				strings.TrimSpace(strings.TrimLeft(strings.TrimLeft(line, " \t>"), run[:1])) == "":
				fence = "" // a closing fence has nothing after its run
			}
			continue
		}
		if fence != "" {
			continue
		}
		for _, m := range backticked.FindAllStringSubmatchIndex(line, -1) {
			span := line[m[2]:m[3]]
			p, ok := repoPath(span, top)
			if !ok {
				continue
			}
			planned := strings.HasPrefix(strings.TrimPrefix(line[m[1]:], " "), plannedMark)
			switch {
			case exists[p] && planned:
				problems = append(problems, fmt.Sprintf("%s:%d: `%s` exists; drop its %s mark", name, i+1, span, plannedMark))
			case !exists[p] && !planned:
				problems = append(problems, fmt.Sprintf("%s:%d: `%s` does not exist; fix the path, or mark it %s", name, i+1, span, plannedMark))
			}
		}
	}
	if fence != "" {
		// An unclosed fence would hide every path after it.
		problems = append(problems, fmt.Sprintf("%s:%d: the code fence opened here never closes", name, fenceLine))
	}
	return problems
}

// fenceRun returns the run of three or more ` or ~ that starts line
// (after indentation and blockquote marks), or "" when line is no fence.
func fenceRun(line string) string {
	l := strings.TrimLeft(line, " \t>")
	for _, c := range "`~" {
		run := l[:len(l)-len(strings.TrimLeft(l, string(c)))]
		if len(run) >= 3 {
			return run
		}
	}
	return ""
}

// repoPath returns the repo path a backticked span names, cleaned, and
// whether it names one at all.
func repoPath(span string, top map[string]bool) (string, bool) {
	if strings.ContainsAny(span, " \t"+docPathPattern) || strings.Contains(span, "...") {
		return "", false
	}
	p := strings.TrimPrefix(span, "./")
	first, _, ok := strings.Cut(p, "/")
	if !ok || !top[first] {
		return "", false
	}
	p = strings.TrimSuffix(docPathSuffix.ReplaceAllString(p, ""), "/")
	if p == first {
		return p, true
	}
	return filepath.ToSlash(filepath.Clean(p)), true
}

// TestDocPathsExist fails on each backticked repo path in a living doc
// that does not exist and is not marked *(planned)*, or is marked and
// exists. Existing means tracked by git (in the index), as in CI's
// checkout: a file not yet added fails here too, before the push. It is
// in archtest because a pull request that changes only docs runs this
// package in CI.
func TestDocPathsExist(t *testing.T) {
	root, err := gitOutput("rev-parse", "--show-toplevel")
	if err != nil {
		skipOutsideCheckout(t, err)
		t.Fatal(err)
	}
	dir := strings.TrimSpace(string(root))
	out, err := gitOutput("-C", dir, "ls-files", "-z", "--cached")
	if err != nil {
		t.Fatal(err)
	}
	top, exists := map[string]bool{}, map[string]bool{}
	var docs []string
	for _, f := range bytes.Split(bytes.TrimSuffix(out, []byte{0}), []byte{0}) {
		path := string(f)
		if _, err := os.Lstat(filepath.Join(dir, path)); err != nil {
			continue // deleted in the working tree
		}
		exists[path] = true
		for d := filepath.Dir(path); d != "."; d = filepath.Dir(d) {
			exists[filepath.ToSlash(d)] = true
		}
		if first, _, ok := strings.Cut(path, "/"); ok && first != "protocol" {
			top[first] = true
		}
		if livingDoc(path) {
			docs = append(docs, path)
		}
	}
	// A wrong listing must not pass by checking nothing.
	if !slices.Contains(docs, "CLAUDE.md") || !slices.Contains(docs, "docs/health/README.md") || !top["internal"] {
		t.Fatalf("listed %d living docs and top-level folders %v: the listing is wrong", len(docs), slices.Sorted(maps.Keys(top)))
	}
	for _, d := range slices.Sorted(slices.Values(docs)) {
		text, err := os.ReadFile(filepath.Join(dir, d))
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range docPathProblems(d, string(text), top, exists) {
			t.Error(p)
		}
	}
}

func TestLivingDoc(t *testing.T) {
	for path, want := range map[string]bool{
		"CLAUDE.md":                          true,
		"docs/PLAN.md":                       true,
		"docs/health/README.md":              true,
		"docs/journal/README.md":             false,
		"docs/health/2026-12-10-m2.4.md":     false,
		"docs/chain/proposals.md":            false,
		"docs/review/nits/chore/x.md":        false,
		"docs/review/patterns/T80.md":        false,
		"docs/review/STANDARDS.md":           true,
		"docs/mockups/README.md":             false,
		"docs/briefs/M2.4b.md":               false,
		"docs/reviews/security.md":           false,
		"tools/pages-index/testdata/x.md":    false,
		"protocol/PROTOCOL.md":               false,
		".claude/skills/pr-ready/SKILL.md":   true,
		"internal/archtest/docpaths_test.go": false,
	} {
		if got := livingDoc(path); got != want {
			t.Errorf("livingDoc(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestDocPathProblems(t *testing.T) {
	top := map[string]bool{"internal": true, "docs": true, ".claude": true, "cmd": true}
	exists := map[string]bool{"internal": true, "internal/store": true, "internal/store/store.go": true,
		"docs": true, "docs/PLAN.md": true, ".claude": true, ".claude/chain": true,
		".claude/chain/audit_run.py": true, "cmd": true, "cmd/apron-tui": true}
	for _, tc := range []struct {
		name, text string
		want       []string
	}{
		{"existing file and folder", "See `internal/store` and `internal/store/store.go`.", nil},
		{"trailing slash", "Under `internal/store/`.", nil},
		{"leading ./", "Run `./cmd/apron-tui`.", nil},
		{"line and anchor", "At `internal/store/store.go:12` and `docs/PLAN.md#m2`.", nil},
		{"dot folder", "The `.claude/chain/audit_run.py` script.", nil},
		{"missing", "See `internal/gone.go`.", []string{"x.md:1: `internal/gone.go` does not exist"}},
		{"missing dot folder", "\n`.claude/chain/gone.py`", []string{"x.md:2: `.claude/chain/gone.py` does not exist"}},
		{"missing folder", "Under `docs/gone/`.", []string{"x.md:1: `docs/gone/` does not exist"}},
		{"planned", "A new `internal/later` *(planned)* package.", nil},
		{"planned, no space", "A new `internal/later`*(planned)*.", nil},
		{"planned but exists", "`internal/store` *(planned)* and `internal/later` *(planned)*", []string{"x.md:1: `internal/store` exists; drop its"}},
		{"planned elsewhere on the line", "*(planned)* `internal/later`", []string{"x.md:1: `internal/later` does not exist"}},
		{"not a top-level folder", "In `store/x.go`, `../apron-server-go`, `~/.config/apron-tui/`.", nil},
		{"no slash", "The `internal` folder and `go.mod`.", nil},
		{"pattern", "Files `internal/*/x.go`, `docs/briefs/<row-id>.md`, `cmd/{a,b}`, `./...`, `internal/x/...`.", nil},
		{"space in a span", "Run `go test internal/gone`.", nil},
		{"fenced", "```sh\ngo run ./cmd/gone\n`internal/gone`\n```\nAfter `internal/gone2`.", []string{"x.md:5: `internal/gone2` does not exist"}},
		{"indented fence", "- item\n  ```\n  `internal/gone`\n  ```\n", nil},
		{"tilde fence", "~~~sh\n`internal/gone`\n~~~\n`internal/gone2`", []string{"x.md:4: `internal/gone2` does not exist"}},
		{"nested fence", "````md\n```sh\n`internal/a`\n```\n`internal/b`\n````\n`internal/c`", []string{"x.md:7: `internal/c` does not exist"}},
		{"other fence char inside", "```\n~~~\n`internal/a`\n```\n`internal/b`", []string{"x.md:5: `internal/b` does not exist"}},
		{"unclosed fence", "`internal/a`\n````\n`internal/b`\n```", []string{"x.md:1: `internal/a` does not exist", "x.md:2: the code fence opened here never closes"}},
		{"fence with info string doesn't close", "```\n```go\n`internal/a`\n```\n`internal/b`", []string{"x.md:5: `internal/b` does not exist"}},
		{"two on a line", "`internal/a` and `internal/store`", []string{"x.md:1: `internal/a` does not exist"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := docPathProblems("x.md", tc.text, top, exists)
			if len(got) != len(tc.want) {
				t.Fatalf("got %q, want %d problems like %q", got, len(tc.want), tc.want)
			}
			for i, w := range tc.want {
				if !strings.HasPrefix(got[i], w) {
					t.Errorf("problem %d = %q, want it to start %q", i, got[i], w)
				}
			}
		})
	}
}
