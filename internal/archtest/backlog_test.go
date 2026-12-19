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
// intro): bug only under "Bugs", which stays its own section, and under
// roomlessSection, which holds bugs and requests alike.
var backlogKinds = []string{"bug", "feature", "enhancement", "chore"}

// roomlessSection is the BACKLOG section for support of servers without
// `rooms`, frozen until one is in use (the M2 design review, decision
// 6): its bugs are kept out of "Bugs", so the fix lane does not offer
// them.
const roomlessSection = "Servers without `rooms`"

var kindLine = regexp.MustCompile(`^- \*\*Kind:\*\* (.*)$`)

// backlogKindProblems returns one line per entry of a BACKLOG text whose
// first line after its ### title (blank lines skipped) is not a known
// `- **Kind:**`, or whose Kind is bug outside "## Bugs" and
// roomlessSection, or another kind inside "## Bugs", or that has a
// second Kind line. Lines in ``` fences are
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
		case kind == "bug" && section != "Bugs" && section != roomlessSection:
			problems = append(problems, fmt.Sprintf("%q: Kind bug outside the Bugs section and %q (%q)", title, roomlessSection, section))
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
		{"bug and request in the roomless section", head + "## Servers without `rooms`\n\n### A\n\n- **Kind:** bug\n\n### B\n\n- **Kind:** enhancement\n", nil},
		{"roomless prefix is not the section", head + "## Servers without `rooms` later\n\n### A\n\n- **Kind:** bug\n", []string{`"A": Kind bug outside the Bugs section`}},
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

// backlogFields are the fields each entry needs (the BACKLOG intro): a
// bug's under "Bugs" and for a bug under roomlessSection, a request's
// elsewhere. A request's "Why
// later" may be "When" instead, and an entry titled "(the user decides)"
// needs neither: what it waits for is the user. A field counts when its
// name is the one needed, or that name then "," or " (" ("Why later, and
// a decision"); "What the move changes" is another field, not What.
var (
	bugFields     = []string{"What goes wrong", "Where seen", "Severity", "Fix"}
	requestFields = []string{"What", "Done when"}
)

var fieldLine = regexp.MustCompile(`^- \*\*([^*]+?):\*\*`)

// backlogFieldProblems returns one line per BACKLOG entry missing a field
// it needs (backlogFields). Only top-level `- **Name:**` lines count;
// lines in ``` fences are skipped.
func backlogFieldProblems(text string) []string {
	var problems []string
	section, title := "", ""
	var fields []string
	bug := false // the entry's Kind is bug
	fenced := false
	has := func(want string) bool {
		return slices.ContainsFunc(fields, func(f string) bool {
			return f == want || strings.HasPrefix(f, want+",") || strings.HasPrefix(f, want+" (")
		})
	}
	end := func() {
		if title == "" {
			return
		}
		asBug := section == "Bugs" || (section == roomlessSection && bug)
		need := requestFields
		if asBug {
			need = bugFields
		}
		var missing []string
		for _, f := range need {
			if !has(f) {
				missing = append(missing, f)
			}
		}
		if !asBug && !strings.HasSuffix(title, "(the user decides)") && !has("Why later") && !has("When") {
			missing = append(missing, "Why later (or When)")
		}
		if missing != nil {
			problems = append(problems, fmt.Sprintf("%q: no %s field (the BACKLOG intro)", title, strings.Join(missing, ", ")))
		}
	}
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(line, "```") {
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
		case strings.HasPrefix(line, "### "):
			end()
			title, fields, bug = strings.TrimSpace(line[4:]), nil, false
		case title != "":
			if m := fieldLine.FindStringSubmatch(line); m != nil {
				fields = append(fields, m[1])
			}
			if m := kindLine.FindStringSubmatch(line); m != nil && m[1] == "bug" {
				bug = true
			}
		}
	}
	end()
	return problems
}

// TestBacklogFields fails when an entry of docs/BACKLOG.md lacks a field
// its section needs (backlogFields).
func TestBacklogFields(t *testing.T) {
	text, err := os.ReadFile(filepath.Join(repoRoot(t), "docs", "BACKLOG.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range backlogFieldProblems(string(text)) {
		t.Errorf("docs/BACKLOG.md: %s", p)
	}
}

func TestBacklogFieldProblems(t *testing.T) {
	const bug = "- **Kind:** bug\n- **What goes wrong:** x\n- **Where seen:** y\n- **Severity:** low.\n- **Fix:** z\n"
	const req = "- **Kind:** chore\n- **What:** x\n- **Proposal:** p\n- **Why later:** y\n- **Done when:** z\n"
	for _, tc := range []struct {
		name, text string
		want       []string
	}{
		{"good", "# B\n\nIntro.\n\n## Bugs\n\n### A\n\n" + bug + "\n## Any time\n\n### B\n\n" + req, nil},
		{"a longer name is another field", "## Any time\n\n### B\n\n- **Kind:** chore\n- **What the move changes:** x\n- **Why later:** y\n- **Done when:** z\n",
			[]string{`"B": no What field`}},
		{"no Proposal is fine", "## Any time\n\n### B\n\n- **Kind:** chore\n- **What:** x\n- **Why later:** y\n- **Done when:** z\n", nil},
		{"When for Why later", "## Before the first release\n\n### B\n\n- **Kind:** chore\n- **What:** x\n- **When:** y\n- **Done when:** z\n", nil},
		{"Why later with more", "## After M5\n\n### B\n\n- **Kind:** feature\n- **What:** x\n- **Why later, and a decision:** y\n- **Done when:** z\n", nil},
		{"the user decides", "## Any time\n\n### B (the user decides)\n\n- **Kind:** feature\n- **What:** x\n- **Done when:** the user picks\n", nil},
		{"bug missing two", "## Bugs\n\n### A\n\n- **Kind:** bug\n- **What goes wrong:** x\n- **Severity:** low.\n",
			[]string{`"A": no Where seen, Fix field`}},
		{"request fields under Bugs", "## Bugs\n\n### A\n\n" + req,
			[]string{`"A": no What goes wrong, Where seen, Severity, Fix field`}},
		{"request missing all", "## After M5\n\n### B\n\n- **Kind:** chore\n- **Rules:** r\n",
			[]string{`"B": no What, Done when, Why later (or When) field`}},
		{"the user decides still needs Done when", "## Any time\n\n### B (the user decides)\n\n- **Kind:** feature\n- **What:** x\n",
			[]string{`"B (the user decides)": no Done when field`}},
		{"nested and prose don't count", "## Any time\n\n### B\n\n- **Kind:** chore\n- **What:** x\n  - **Why later:** no\nThe **Done when:** no\n",
			[]string{`"B": no Done when, Why later (or When) field`}},
		{"fenced fields don't count", "## Any time\n\n### B\n\n- **Kind:** chore\n- **What:** x\n```\n- **Why later:** y\n- **Done when:** z\n```\n",
			[]string{`"B": no Done when, Why later (or When) field`}},
		{"last entry checked", "## Any time\n\n### B\n\n" + req + "\n### C\n\n- **Kind:** chore\n",
			[]string{`"C": no What, Done when, Why later (or When) field`}},
		{"section intro is no entry", "## Bugs\n\nThe format: `- **Kind:** bug` first.\n\n### A\n\n" + bug, nil},
		{"roomless section: a bug's fields and a request's", "## Servers without `rooms`\n\n### A\n\n" + bug + "\n### B\n\n" + req, nil},
		{"roomless bug needs a bug's fields", "## Servers without `rooms`\n\n### A\n\n- **Kind:** bug\n- **What:** x\n- **Why later:** y\n- **Done when:** z\n",
			[]string{`"A": no What goes wrong, Where seen, Severity, Fix field`}},
		{"roomless request needs Why later", "## Servers without `rooms`\n\n### B\n\n- **Kind:** enhancement\n- **What:** x\n- **Done when:** z\n",
			[]string{`"B": no Why later (or When) field`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := backlogFieldProblems(tc.text)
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
