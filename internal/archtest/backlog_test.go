package archtest

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// backlogKinds are the values of an entry's Kind field (the BACKLOG
// intro): bug only under "Bugs", which stays its own section.
var backlogKinds = []string{"bug", "feature", "enhancement", "chore"}

var kindLine = regexp.MustCompile(`^- \*\*Kind:\*\* (.*)$`)

// backlogKindProblems returns one line per entry of a BACKLOG text whose
// first line after its ### title (blank lines skipped) is not a known
// `- **Kind:**`, or whose Kind is bug outside "## Bugs" or another kind
// inside it, or that has a second Kind line. Lines in ``` fences are
// skipped. It also returns the number of entries seen.
func backlogKindProblems(text string) (problems []string, entries int) {
	section, title := "", ""
	first, kinds := false, 0
	fenced := false
	missing := func() {
		problems = append(problems, fmt.Sprintf("%q: the line after the title is not `- **Kind:** <kind>`", title))
	}
	// end closes the entry at a heading or the end of the text: one
	// with no line after its title has no Kind either.
	end := func() {
		if title != "" && first {
			missing()
		}
		if title != "" && kinds > 1 {
			problems = append(problems, fmt.Sprintf("%q: more than one Kind line", title))
		}
	}
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(line, "```") {
			if !fenced && title != "" && first {
				// A fence is the entry's first line, not its Kind.
				first = false
				missing()
			}
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		switch {
		case strings.HasPrefix(line, "## "):
			end()
			section, title = strings.TrimSpace(line[3:]), ""
			continue
		case strings.HasPrefix(line, "### "):
			end()
			title, first, kinds = strings.TrimSpace(line[4:]), true, 0
			entries++
			continue
		}
		if title == "" {
			continue
		}
		m := kindLine.FindStringSubmatch(line)
		if m != nil {
			kinds++
		}
		if !first || strings.TrimSpace(line) == "" {
			continue
		}
		first = false
		if m == nil {
			missing()
			continue
		}
		kind := m[1]
		switch {
		case !slices.Contains(backlogKinds, kind):
			problems = append(problems, fmt.Sprintf("%q: Kind %q is not one of %s", title, kind, strings.Join(backlogKinds, ", ")))
		case kind == "bug" && section != "Bugs":
			problems = append(problems, fmt.Sprintf("%q: Kind bug outside the Bugs section (%q)", title, section))
		case kind != "bug" && section == "Bugs":
			problems = append(problems, fmt.Sprintf("%q: Kind %s under Bugs, which holds only bugs", title, kind))
		}
	}
	end()
	return problems, entries
}

// TestBacklogKinds fails when an entry of docs/BACKLOG.md has no known
// Kind as its first line. It is here, not in make hooktest, because a
// pull request that changes only BACKLOG runs only this package in CI.
func TestBacklogKinds(t *testing.T) {
	text, err := os.ReadFile(filepath.Join(repoRoot(t), "docs", "BACKLOG.md"))
	if err != nil {
		t.Fatal(err)
	}
	problems, entries := backlogKindProblems(string(text))
	// A broken parse must not pass by finding nothing.
	if entries < 10 {
		t.Errorf("found %d entries in docs/BACKLOG.md; is the parse broken?", entries)
	}
	for _, p := range problems {
		t.Errorf("docs/BACKLOG.md: %s", p)
	}
}

func TestBacklogKindProblems(t *testing.T) {
	const head = "# Backlog\n\nIntro, with a `- **Kind:**` mention.\n\n"
	for _, tc := range []struct {
		name, text string
		want       []string
	}{
		{"good", head + "## Bugs\n\n### A\n\n- **Kind:** bug\n- **What goes wrong:** x\n\n## Any time\n\n### B\n- **Kind:** chore\n- **What:** y\n", nil},
		{"each known kind", head + "## Any time\n\n### A\n\n- **Kind:** feature\n\n### B\n\n- **Kind:** enhancement\n\n### C\n\n- **Kind:** chore\n", nil},
		{"missing", head + "## Any time\n\n### A\n\n- **What:** x\n- **Kind:** chore\n", []string{`"A": the line after the title is not`}},
		{"missing at the end", head + "## Any time\n\n### A\n", []string{`"A": the line after the title is not`}},
		{"missing before the next entry", head + "## Any time\n\n### A\n\n### B\n\n- **Kind:** chore\n", []string{`"A": the line after the title is not`}},
		{"missing before the next section", head + "## Any time\n\n### A\n\n## After M5\n\n### B\n\n- **Kind:** chore\n", []string{`"A": the line after the title is not`}},
		{"fence before the Kind", head + "## Any time\n\n### A\n\n```text\nx\n```\n- **Kind:** chore\n", []string{`"A": the line after the title is not`}},
		{"unknown", head + "## Any time\n\n### A\n\n- **Kind:** idea\n", []string{`"A": Kind "idea" is not one of`}},
		{"case matters", head + "## Any time\n\n### A\n\n- **Kind:** Chore\n", []string{`"A": Kind "Chore" is not one of`}},
		{"bug outside Bugs", head + "## Any time\n\n### A\n\n- **Kind:** bug\n", []string{`"A": Kind bug outside the Bugs section`}},
		{"other under Bugs", head + "## Bugs\n\n### A\n\n- **Kind:** chore\n", []string{`"A": Kind chore under Bugs`}},
		{"two Kind lines", head + "## Any time\n\n### A\n\n- **Kind:** chore\n- **Kind:** feature\n\n### B\n\n- **Kind:** chore\n", []string{`"A": more than one Kind line`}},
		{"fenced heading skipped", head + "## Any time\n\n### A\n\n- **Kind:** chore\n\n```\n### not an entry\n```\n", nil},
		{"fence in a section intro", head + "## Bugs\n\n```text\n- **Kind:** bug\n```\n\n### A\n\n- **Kind:** bug\n", nil},
		{"section intro is not an entry", head + "## Bugs\n\nThe format: `- **Kind:** bug` first.\n\n### A\n\n- **Kind:** bug\n", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, _ := backlogKindProblems(tc.text)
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
