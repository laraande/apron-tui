package archtest

import (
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

// The two backlogs, docs/BACKLOG.md and docs/TOOLING.md, hold their
// rules and sections; each entry is a file of its own in the folder its
// section names, so that branches that add or close entries don't
// conflict. .claude/scripts/entries.py reads them for the scripts and
// says the form in full; tools/pages-index reads them for the site.

// entryFolders is each backlog's folder of entries.
var entryFolders = map[string]string{"docs/BACKLOG.md": "docs/backlog", "docs/TOOLING.md": "docs/tooling"}

// entriesLine names a section's folder, relative to docs/.
var entriesLine = regexp.MustCompile(`^Entries: \[([a-z0-9/-]+)/\]\(([a-z0-9/-]+)/\)$`)

// entryName is an entry's file name.
var entryName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*\.md$`)

// withEntries returns the text of a backlog (doc, a key of
// entryFolders) with its entries in place of the lines that name their
// folders, each title a heading one level below its section's, and one
// line per problem with the form. files maps each path to its text.
func withEntries(doc string, files map[string]string) (string, []string) {
	var problems []string
	var out strings.Builder
	problem := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	folder := entryFolders[doc]
	named := map[string]bool{}
	titles := map[string]string{} // each entry's file, by title
	level, fenced := 1, false
	paths := slices.Sorted(maps.Keys(files))
	for line := range strings.Lines(files[doc]) {
		if strings.HasPrefix(line, "```") {
			fenced = !fenced
		}
		if fenced {
			out.WriteString(line)
			continue
		}
		if m := headingLine.FindStringSubmatch(strings.TrimRight(line, "\n")); m != nil {
			level = len(line) - len(strings.TrimLeft(line, "#"))
			if doc == "docs/BACKLOG.md" && level > 2 || level > 3 {
				problem("%s: %q is a heading in the file; an entry is a file of its own in %s/", doc, m[1], folder)
			}
		}
		m := entriesLine.FindStringSubmatch(strings.TrimRight(line, "\n"))
		if m == nil {
			if strings.HasPrefix(line, "Entries:") {
				problem("%s: %q does not have the form `Entries: [<folder>/](<folder>/)`", doc, strings.TrimSpace(line))
			}
			out.WriteString(line)
			continue
		}
		dir := "docs/" + m[1]
		if m[1] != m[2] || !strings.HasPrefix(dir, folder+"/") || named[dir] {
			problem("%s: %q names two folders, one outside %s/, or one named before", doc, strings.TrimSpace(line), folder)
			continue
		}
		named[dir] = true
		for _, p := range paths {
			if path.Dir(p) != dir || !strings.HasSuffix(p, ".md") {
				continue
			}
			text := files[p]
			first, rest, _ := strings.Cut(text, "\n")
			title, ok := strings.CutPrefix(first, "# ")
			switch {
			case !ok || strings.TrimSpace(title) != title || title == "":
				problem("%s: the first line is not `# <title>`", p)
			case titles[title] != "":
				problem("%s: %s has the same title, %q", p, titles[title], title)
			case rest != "" && !strings.HasPrefix(rest, "\n"):
				problem("%s: no blank line after the title", p)
			}
			titles[title] = p
			for l := range strings.SplitSeq(unfenced(rest), "\n") {
				if h := headingLine.FindStringSubmatch(l); h != nil {
					problem("%s: a second heading, %q: a file holds one entry", p, h[1])
				}
			}
			if strings.Count("\n"+text, "\n```")%2 != 0 {
				problem("%s: a ``` fence is left open", p)
			}
			out.WriteString(strings.Repeat("#", level) + strings.Trim(text, "\n") + "\n\n")
		}
	}
	for _, p := range paths {
		if !strings.HasPrefix(p, folder+"/") {
			continue
		}
		if !named[path.Dir(p)] {
			problem("%s: no section of %s names its folder", p, doc)
		}
		if !entryName.MatchString(path.Base(p)) {
			problem("%s: an entry's file name is lower-case words joined by `-`, then .md", p)
		}
	}
	return out.String(), problems
}

// backlogFiles reads doc and every file under its folder of entries.
func backlogFiles(t *testing.T, doc string) map[string]string {
	t.Helper()
	root := repoRoot(t)
	files := map[string]string{}
	read := func(p string) {
		text, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			t.Fatal(err)
		}
		files[filepath.ToSlash(rel)] = string(text)
	}
	read(filepath.Join(root, filepath.FromSlash(doc)))
	err := filepath.WalkDir(filepath.Join(root, filepath.FromSlash(entryFolders[doc])), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() == ".DS_Store" {
			return err
		}
		read(p)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// backlogText is docs/BACKLOG.md with its entries.
func backlogText(t *testing.T) string {
	t.Helper()
	text, _ := withEntries("docs/BACKLOG.md", backlogFiles(t, "docs/BACKLOG.md"))
	return text
}

// TestEntryFiles fails when an entry of either backlog would not be
// read: a file in a folder no section names, an entry written into the
// .md file itself, no title, or a title two entries share (readers find
// an entry by its title).
func TestEntryFiles(t *testing.T) {
	for doc := range entryFolders {
		text, problems := withEntries(doc, backlogFiles(t, doc))
		for _, p := range problems {
			t.Error(p)
		}
		// A broken reading must not pass by finding nothing.
		if n := strings.Count(text, "\n###"); n < 10 {
			t.Errorf("found %d entries of %s; is the reading broken?", n, doc)
		}
	}
}

func TestWithEntries(t *testing.T) {
	const bugs = "Entries: [backlog/bugs/](backlog/bugs/)\n"
	for _, tc := range []struct {
		name  string
		files map[string]string // docs/BACKLOG.md's text under ""
		text  string            // "" when only the problems are checked
		want  []string
	}{
		{"good", map[string]string{"": "# B\n\n## Bugs\n\n" + bugs, "bugs/b.md": "# B\n\nb\n", "bugs/a.md": "# A\n"},
			"# B\n\n## Bugs\n\n### A\n\n### B\n\nb\n\n", nil},
		{"no entries, no folder", map[string]string{"": "## Bugs\n\n" + bugs}, "## Bugs\n\n", nil},
		{"fenced", map[string]string{"": "```\nEntries: x\n### y\n```\n## Bugs\n" + bugs, "bugs/a.md": "# A\n\n```\n# x\n```\n"}, "", nil},
		{"an entry in the file", map[string]string{"": "## Bugs\n\n### A\n\n" + bugs}, "", []string{`docs/BACKLOG.md: "A" is a heading in the file`}},
		{"a folder no section names", map[string]string{"": "## Bugs\n\n" + bugs, "bug/a.md": "# A\n"}, "", []string{"docs/backlog/bug/a.md: no section"}},
		{"a folder too deep", map[string]string{"": "## Bugs\n\n" + bugs, "bugs/x/a.md": "# A\n"}, "", []string{"docs/backlog/bugs/x/a.md: no section"}},
		{"not Markdown", map[string]string{"": "## Bugs\n\n" + bugs, "bugs/a.txt": "# A\n"}, "", []string{"docs/backlog/bugs/a.txt: an entry's file name"}},
		{"file name", map[string]string{"": "## Bugs\n\n" + bugs, "bugs/A b.md": "# A\n"}, "", []string{"docs/backlog/bugs/A b.md: an entry's file name"}},
		{"a line of another form", map[string]string{"": "## Bugs\n\nEntries: backlog/bugs/\n"}, "", []string{"docs/BACKLOG.md: \"Entries: backlog/bugs/\" does not have"}},
		{"another backlog's folder", map[string]string{"": "## Bugs\n\nEntries: [tooling/now/](tooling/now/)\n"}, "", []string{"docs/BACKLOG.md: \"Entries: [tooling/now/](tooling/now/)\" names"}},
		{"a folder named twice", map[string]string{"": "## Bugs\n\n" + bugs + "\n## Later\n\n" + bugs}, "", []string{"docs/BACKLOG.md: \"Entries: [backlog/bugs/](backlog/bugs/)\" names"}},
		{"no title", map[string]string{"": "## Bugs\n\n" + bugs, "bugs/a.md": "### A\n"}, "", []string{"docs/backlog/bugs/a.md: the first line"}},
		{"one title twice", map[string]string{"": "## Bugs\n\n" + bugs, "bugs/a.md": "# A\n", "bugs/b.md": "# A\n"}, "", []string{"docs/backlog/bugs/b.md: docs/backlog/bugs/a.md has the same title"}},
		{"no blank line", map[string]string{"": "## Bugs\n\n" + bugs, "bugs/a.md": "# A\ntext\n"}, "", []string{"docs/backlog/bugs/a.md: no blank line"}},
		{"two entries", map[string]string{"": "## Bugs\n\n" + bugs, "bugs/a.md": "# A\n\n### B\n"}, "", []string{"docs/backlog/bugs/a.md: a second heading, \"B\""}},
		{"open fence", map[string]string{"": "## Bugs\n\n" + bugs, "bugs/a.md": "# A\n\n```\nx\n"}, "", []string{"docs/backlog/bugs/a.md: a ``` fence"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{}
			for name, text := range tc.files {
				if name == "" {
					files["docs/BACKLOG.md"] = text
				} else {
					files["docs/backlog/"+name] = text
				}
			}
			text, got := withEntries("docs/BACKLOG.md", files)
			if tc.text != "" && text != tc.text {
				t.Errorf("text %q, want %q", text, tc.text)
			}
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
