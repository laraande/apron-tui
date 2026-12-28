package archtest

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// A living doc that sends its reader to a section by name ("docs/PROCESS.md,
// "Rebasing a branch"") sends them to nothing once the section is
// renamed (patterns/skill-names-doc-section-repo: a skill named a CHAIN.md
// heading that had changed). TestDocPathsExist checks the paths; this test
// checks the section names quoted after them, in the living docs and in
// the scripts and prompts under .claude/ (sectionSource), which agents
// read as docs.
//
// A section reference is a Markdown file name, an optional comma, and a
// name in double quotes: `docs/PROCESS.md, "Safety"`, `CONTRIBUTING.md
// "Saying you're on it"`, the name possibly broken across lines. The file
// is found as the repo path it names, else next to the doc, else as the
// one tracked .md file of that base name (`PROCESS.md`); a base name more
// than one file has is reported, and so is a path that no tracked file
// has under a top-level folder holding a tracked doc or .claude/ script
// (docs/, .claude/, handcheck/, tools/: another repository's docs/API.md
// is reported too, so name such a file by its repository). The path may
// be backticked (`docs/PROCESS.md`, "Safety"). The name must be one of the
// file's named parts: a heading, the bold lead of a line or list item (`- **What gets
// harder.**`), or a list item's lead before a colon (`- Starting the
// workflow: ...`), the same text, or for a heading that text then " (", ": " or ", "
// (the heading "Testing standard (every PR)" takes "Testing standard",
// "Intake: what goes into the backlog" takes "Intake", and "Triage,
// questions and the review mark" takes "Triage").
//
// Not checked: a name without quotes (`docs/PROCESS.md, Safety`, which
// reads the same as a path followed by a phrase), a reference without
// the .md file (`BACKLOG "Fixes ..."`), a file not in this repository
// (the server's SERVER.md, a path whose first folder holds no tracked
// doc: apron-go/..., and also this repository's internal/ or cmd/), lines in code fences, files under protocol/ (the spec's own
// anchors are its numbers), and docs that are records (livingDoc).

// sectionRef matches a file name, possibly backticked, and a quoted name
// after it: a comma, a
// space or a line break between them (never nothing, which is code:
// `"docs/BACKLOG.md", "x"`), at most one line break in the name.
var sectionRef = regexp.MustCompile(`([A-Za-z0-9_./-]+\.md)` + "`?" + `(?:,[ \t]*|[ \t]+|,?[ \t]*\n` + lineLead + `)"([^"\n]+(?:\n[^"\n]+)?)"`)

// lineLead is what starts a continued line before its text: indentation,
// a quote mark, a comment's // or #.
const lineLead = `[ \t>/#*]*`

// continued matches a line break and the next line's lead.
var continued = regexp.MustCompile(`\n` + lineLead)

// boldLead is the bold text that starts a line or list item, with the
// period or colon at its end dropped.
var boldLead = regexp.MustCompile(`^(?:[-*+]|\d+\.)?\s*\*\*([^*]+?)[.:]?\*\*`)

// itemLead is a list item's text before its first colon.
var itemLead = regexp.MustCompile(`^(?:[-*+]|\d+\.)\s+([^:*` + "`" + `]+):`)

// headingLine is an ATX heading's text.
var headingLine = regexp.MustCompile(`^#{1,6}\s+(.+?)\s*#*\s*$`)

// unfenced returns text with every line inside a code fence, and each
// fence line, emptied; line breaks are kept, so offsets map to lines.
func unfenced(text string) string {
	lines := strings.Split(text, "\n")
	fence := ""
	for i, line := range lines {
		if run := fenceRun(line); run != "" {
			switch {
			case fence == "":
				fence = run
			case run[0] == fence[0] && len(run) >= len(fence) &&
				strings.TrimSpace(strings.TrimLeft(strings.TrimLeft(line, " \t>"), run[:1])) == "":
				fence = ""
			}
			lines[i] = ""
			continue
		}
		if fence != "" {
			lines[i] = ""
		}
	}
	return strings.Join(lines, "\n")
}

// sectionNames returns the named parts of a Markdown text: its headings,
// the bold leads of its lines and list items, and its list items' leads
// before a colon, each mapped to whether it is a heading. Fenced lines
// are skipped.
func sectionNames(text string) map[string]bool {
	names := map[string]bool{}
	for line := range strings.SplitSeq(unfenced(text), "\n") {
		l := strings.TrimLeft(line, " \t>")
		if m := headingLine.FindStringSubmatch(l); m != nil {
			names[m[1]] = true
			continue
		}
		for _, re := range []*regexp.Regexp{boldLead, itemLead} {
			if m := re.FindStringSubmatch(l); m != nil {
				if n := strings.TrimSpace(m[1]); !names[n] {
					names[n] = false
				}
			}
		}
	}
	return names
}

// hasSection reports whether name is one of names, or the start of a
// heading followed by " (", ": " or ", ". An item's lead must match whole:
// an item's text runs on after its lead ("Seeing what a run is doing, and
// auditing it: resolved ..." is no section "Seeing what a run is doing").
func hasSection(names map[string]bool, name string) bool {
	if _, ok := names[name]; ok {
		return true
	}
	for n, heading := range names {
		if heading && (strings.HasPrefix(n, name+" (") || strings.HasPrefix(n, name+": ") || strings.HasPrefix(n, name+", ")) {
			return true
		}
	}
	return false
}

// docSectionProblems returns one line per section reference in text (the
// doc at name) whose file has no part of that name, or whose base name
// more than one file has.
// files maps each tracked .md path to its text.
func docSectionProblems(name, text string, files map[string]string) []string {
	var problems []string
	body := unfenced(text)
	cache := map[string]map[string]bool{}
	for _, m := range sectionRef.FindAllStringSubmatchIndex(body, -1) {
		ref, quoted := body[m[2]:m[3]], body[m[4]:m[5]]
		section := strings.Join(strings.Fields(continued.ReplaceAllString(quoted, " ")), " ")
		line := 1 + strings.Count(body[:m[0]], "\n")
		target, why := sectionFile(name, ref, files)
		if target == "" && why == "" {
			continue // not in this repository
		}
		if target == "" {
			problems = append(problems, fmt.Sprintf("%s:%d: %s, %q: %s", name, line, ref, section, why))
			continue
		}
		if strings.HasPrefix(target, "protocol/") {
			continue
		}
		if cache[target] == nil {
			cache[target] = sectionNames(files[target])
		}
		if !hasSection(cache[target], section) {
			problems = append(problems, fmt.Sprintf("%s:%d: %s has no heading or item %q", name, line, target, section))
		}
	}
	return problems
}

// sectionFile finds the tracked .md file a reference in the doc at name
// means. It returns "" and why when the name is ambiguous or names a
// missing file under a top-level folder that holds one of files, and ""
// and "" otherwise (another repository's SERVER.md, apron-go/...).
func sectionFile(name, ref string, files map[string]string) (string, string) {
	p := path.Clean(strings.TrimPrefix(ref, "./"))
	if hasFile(files, p) {
		return p, ""
	}
	if near := path.Join(path.Dir(name), p); hasFile(files, near) {
		return near, ""
	}
	if top, _, ok := strings.Cut(p, "/"); ok {
		for f := range files {
			if strings.HasPrefix(f, top+"/") {
				return "", "no such file"
			}
		}
		return "", ""
	}
	var same []string
	for f := range files {
		if path.Base(f) == p && !strings.HasPrefix(f, "protocol/") {
			same = append(same, f)
		}
	}
	switch len(same) {
	case 0:
		return "", ""
	case 1:
		return same[0], ""
	}
	slices.Sort(same)
	return "", fmt.Sprintf("more than one file has that name (%s); give its path", strings.Join(same, ", "))
}

// hasFile reports whether files holds p.
func hasFile(files map[string]string, p string) bool {
	_, ok := files[p]
	return ok
}

// sectionSource reports whether the tracked file at p is read for
// section references: a living doc, or a script or prompt under .claude/
// that is not a test (a test's strings are made-up cases).
func sectionSource(p string) bool {
	if strings.HasSuffix(p, ".md") {
		return livingDoc(p)
	}
	base := path.Base(p)
	return strings.HasPrefix(p, ".claude/") && !strings.HasPrefix(base, "test_") &&
		(strings.HasSuffix(p, ".js") || strings.HasSuffix(p, ".py") || strings.HasSuffix(p, ".sh"))
}

// TestDocSectionsExist fails on each quoted section name in a living doc,
// or a script or prompt under .claude/, that its file doesn't have. It is in archtest because a pull request
// that changes only docs runs this package in CI.
func TestDocSectionsExist(t *testing.T) {
	root, err := gitOutput("rev-parse", "--show-toplevel")
	if err != nil {
		skipOutsideCheckout(t, err)
		t.Fatal(err)
	}
	dir := strings.TrimSpace(string(root))
	out, err := gitOutput("-C", dir, "ls-files", "-z", "--cached", "--", "*.md", ".claude/")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range bytes.Split(bytes.TrimSuffix(out, []byte{0}), []byte{0}) {
		p := string(f)
		text, err := os.ReadFile(filepath.Join(dir, p))
		if err != nil {
			continue // deleted in the working tree
		}
		if strings.HasSuffix(p, ".md") || sectionSource(p) {
			files[p] = string(text)
		}
	}
	// A wrong listing must not pass by checking nothing.
	if !strings.Contains(files["docs/PROCESS.md"], "## Safety") || files[".claude/scripts/rebase.py"] == "" {
		t.Fatalf("listed %d .md files, without docs/PROCESS.md's Safety: the listing is wrong", len(files))
	}
	// A backlog's entries are parts of it, each in a file of its own.
	named := maps.Clone(files)
	for doc := range entryFolders {
		named[doc], _ = withEntries(doc, files)
	}
	refs := 0
	for _, d := range slices.Sorted(func(yield func(string) bool) {
		for p := range files {
			if sectionSource(p) && !yield(p) {
				return
			}
		}
	}) {
		refs += len(sectionRef.FindAllString(unfenced(files[d]), -1))
		for _, p := range docSectionProblems(d, files[d], named) {
			t.Error(p)
		}
	}
	if refs < 20 {
		t.Errorf("found %d section references in the living docs; is the pattern broken?", refs)
	}
}

func TestSectionSource(t *testing.T) {
	for p, want := range map[string]bool{
		"CLAUDE.md":                        true,
		".claude/skills/pr-ready/SKILL.md": true,
		".claude/workflows/slice-build.js": true,
		".claude/scripts/rebase.py":        true,
		".claude/hooks/mark-ready.sh":      true,
		".claude/scripts/test_rebase.py":   false,
		".claude/settings.json":            false,
		"docs/chain/proposals.md":          false,
		"tools/x.py":                       false,
	} {
		if got := sectionSource(p); got != want {
			t.Errorf("sectionSource(%q) = %v, want %v", p, got, want)
		}
	}
}

func TestDocSectionProblems(t *testing.T) {
	files := map[string]string{
		"docs/CHAIN.md": "# The chain\n\n## Safety\n\n### Seeing and auditing a run\n\n" +
			"- **What gets harder.** When ...\n- **Nothing private in what the chain writes.** ...\n\n" +
			"## Open points\n\n- Starting the workflow: the tool ...\n- Starting, again: the tool ...\n\n```md\n## Fenced heading\n```\n",
		"CLAUDE.md":                   "# x\n\n## Testing standard (every PR)\n\n## Git workflow\n\n## Intake: what goes in\n\n## Triage, questions\n",
		"README.md":                   "# apron-tui\n",
		"docs/health/README.md":       "# Health\n\n## The docs pass\n",
		".claude/skills/a/SKILL.md":   "# a\n\n- **Nothing private**: ...\n",
		".claude/skills/b/SKILL.md":   "# b\n",
		"protocol/PROTOCOL.md":        "# Apron\n",
		"protocol/docs/CHAIN_ALSO.md": "",
	}
	for _, tc := range []struct {
		name, doc, text string
		want            []string
	}{
		{"heading", "x.md", `See docs/CHAIN.md, "Safety", and (docs/CHAIN.md, "Seeing and auditing a run").`, nil},
		{"no comma", "x.md", `See docs/CHAIN.md "Safety".`, nil},
		{"bold lead with period", "x.md", `As docs/CHAIN.md, "What gets harder" says.`, nil},
		{"item lead before a colon", "x.md", `(docs/CHAIN.md, "Starting the workflow")`, nil},
		{"heading with a parenthesis", "x.md", `CLAUDE.md, "Testing standard"`, nil},
		{"heading with a colon", "x.md", `CLAUDE.md, "Intake"`, nil},
		{"heading with a comma", "x.md", `CLAUDE.md, "Triage"`, nil},
		{"another repository's file", "x.md", `its SERVER.md, "Managing passkeys"; apron-go/SERVER.md, "Safety"`, nil},
		{"a missing file in this repository", "x.md", `docs/GONE.md, "Safety"`,
			[]string{`x.md:1: docs/GONE.md, "Safety": no such file`}},
		{"backticked path", "x.md", "`docs/CHAIN.md`, \"Gone\"",
			[]string{`x.md:1: docs/CHAIN.md has no heading or item "Gone"`}},
		{"an item lead takes no comma lead", "x.md", `docs/CHAIN.md, "Starting"`,
			[]string{`x.md:1: docs/CHAIN.md has no heading or item "Starting"`}},
		{"name across lines", "x.md", "(CLAUDE.md, \"Git\nworkflow\")", nil},
		{"file across a line break", "x.md", "docs/CHAIN.md,\n  \"Safety\"", nil},
		{"name across comment lines", "x.js", "// (docs/CHAIN.md, \"Seeing and\n// auditing a run\")", nil},
		{"code, not a reference", "x.py", `open("docs/CHAIN.md", "r"); f("CLAUDE.md","x")`, nil},
		{"base name", "x.md", `CHAIN.md, "Safety"`, nil},
		{"next to the doc", ".claude/skills/a/SKILL.md", `(SKILL.md, "Nothing private")`, nil},
		{"protocol not checked", "x.md", `protocol/PROTOCOL.md, "3.2.2 Anything"`, nil},
		{"unquoted not checked", "x.md", `(docs/CHAIN.md, Gone)`, nil},
		{"fenced not checked", "x.md", "```\ndocs/CHAIN.md, \"Gone\"\n```\n", nil},
		{"missing", "x.md", "\nSee docs/CHAIN.md, \"Starting the run\".",
			[]string{`x.md:2: docs/CHAIN.md has no heading or item "Starting the run"`}},
		{"a fenced heading is no section", "x.md", `docs/CHAIN.md, "Fenced heading"`,
			[]string{`x.md:1: docs/CHAIN.md has no heading or item "Fenced heading"`}},
		{"a prefix is not enough", "x.md", `docs/CHAIN.md, "Seeing"`,
			[]string{`x.md:1: docs/CHAIN.md has no heading or item "Seeing"`}},
		{"wrong README", ".claude/agents/r.md", `(README.md, "The docs pass")`,
			[]string{`.claude/agents/r.md:1: README.md has no heading or item "The docs pass"`}},
		{"ambiguous base name", "x.md", `SKILL.md, "Nothing private"`,
			[]string{`x.md:1: SKILL.md, "Nothing private": more than one file has that name`}},
		{"two on a line", "x.md", `docs/CHAIN.md, "Safety" and docs/CHAIN.md, "Danger"`,
			[]string{`x.md:1: docs/CHAIN.md has no heading or item "Danger"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := docSectionProblems(tc.doc, tc.text, files)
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
