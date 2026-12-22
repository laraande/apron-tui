package main

import (
	"bytes"
	"flag"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The standard library only, here too: tools may move to their own module
// (DESIGN §2), so no golden-file package.
var update = flag.Bool("update", false, "rewrite the golden files")

// requireGolden compares got with testdata/TestGolden/<name>.golden, or
// writes it there with -update.
func requireGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", "TestGolden", name+".golden")
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update)", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs from %s (run with -update to rewrite):\n%s", name, path, got)
	}
}

// The real plan must parse completely: a table edit that breaks the
// format fails here, in CI, rather than dropping rows from the page.
func TestRealPlan(t *testing.T) {
	src, err := os.ReadFile("../../docs/PLAN.md")
	if err != nil {
		t.Fatal(err)
	}
	p, err := ParsePlan(string(src))
	if err != nil {
		t.Fatal(err)
	}
	rows := 0
	for _, line := range strings.Split(string(src), "\n") {
		if incCell.MatchString(firstCell(line)) || prCell.MatchString(firstCell(line)) || sliceCell.MatchString(firstCell(line)) {
			rows++
		}
	}
	got := len(p.Increments) + len(p.Other)
	for _, inc := range p.Increments {
		got += len(inc.PRs) + len(inc.Slices)
		if inc.Status == "" {
			t.Errorf("%s has no status", inc.ID)
		}
	}
	for _, w := range p.Warnings {
		t.Error(w)
	}
	if got != rows {
		t.Errorf("parsed %d rows, the file has %d increment, PR and slice rows", got, rows)
	}
	var now int
	for _, inc := range p.Increments {
		if len(inc.Slices) > 0 && statusClass(inc.Status) != "done" {
			now++
		}
	}
	if now > 1 {
		t.Errorf("%d increments not done have slices, want at most 1 (the one under \"## Now:\")", now)
	}
}

func firstCell(line string) string {
	if !strings.HasPrefix(line, "|") {
		return ""
	}
	return splitRow(line)[0]
}

func TestParsePlan(t *testing.T) {
	src, err := os.ReadFile("testdata/plan.md")
	if err != nil {
		t.Fatal(err)
	}
	p, err := ParsePlan(string(src))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Increments) != 4 || p.Increments[1].Scope != "Reconnect | recovery" || p.Increments[2].Status != "now" {
		t.Errorf("increments: %+v", p.Increments)
	}
	if prs := p.Increments[1].PRs; len(prs) != 3 || prs[1].Num != 34 || prs[1].Inc != "M2.1d2" || prs[1].Unplanned ||
		prs[2].Num != 35 || !prs[2].Unplanned || prs[2].Inc != "fix" {
		t.Errorf("M2.1 PRs: %+v", prs)
	}
	if prs := p.Increments[2].PRs; len(prs) != 1 || prs[0].Num != 36 || !prs[0].Unplanned {
		t.Errorf("M2.2 PRs (an early fix names it): %+v", prs)
	}
	sl := p.Increments[2].Slices
	if len(sl) != 3 || sl[1].Name != "welcome + shell" || len(sl[1].PRs) != 2 || sl[2].Scope != "rooms" || len(sl[2].PRs) != 0 {
		t.Errorf("slices: %+v", sl)
	}
	if len(p.Other) != 2 {
		t.Errorf("other: %+v", p.Other)
	}
	// A done increment's slice table, kept under its Done subsection.
	done := p.Increments[1].Slices
	if len(done) != 2 || done[0].Letter != "a" || done[0].Name != "backoff" || done[0].Status != "done" ||
		done[1].Detail != "d1 and d2" || fmt.Sprint(done[1].PRs) != "[33 34]" {
		t.Errorf("M2.1 slices: %+v", done)
	}
}

// A finished increment's mockups link to its slices, as they did while
// the increment was under "## Now:".
func TestDoneSliceMockups(t *testing.T) {
	src, err := os.ReadFile("testdata/plan.md")
	if err != nil {
		t.Fatal(err)
	}
	p, err := ParsePlan(string(src))
	if err != nil {
		t.Fatal(err)
	}
	loose := attachMockups(p, []string{"m2.1a-backoff.html", "m2.1d2-limits.html", "m2.1-overview.html"})
	sl := p.Increments[1].Slices
	if len(sl) != 2 {
		t.Fatalf("M2.1 slices: %+v", sl)
	}
	if len(loose) != 0 || strings.Join(sl[0].Mockups, ",") != "m2.1a-backoff.html" ||
		strings.Join(sl[1].Mockups, ",") != "m2.1d2-limits.html" || strings.Join(p.Increments[1].Mockups, ",") != "m2.1-overview.html" {
		t.Errorf("loose %q, slices %+v, increment %q", loose, sl, p.Increments[1].Mockups)
	}
	var got []string
	for _, m := range mockupList(p, loose) {
		got = append(got, m.ID+" "+m.Name)
	}
	if want := "M2.1 ,M2.1a backoff,M2.1d limits"; strings.Join(got, ",") != want {
		t.Errorf("mockup list %q, want %q", got, want)
	}
}

// A slice's Status cell is a short state and, after the first ";", the
// detail the plan page folds away.
func TestSliceStatus(t *testing.T) {
	for _, c := range []struct {
		cell, state, detail string
		ok                  bool
	}{
		{"done", "done", "", true},
		{" **in review** ", "in review", "", true},
		{"next; mockup first", "next", "mockup first", true},
		{"done; a1: brief `x.md`; a2: more", "done", "a1: brief `x.md`; a2: more", true},
		{"**in review**; brief x", "in review", "brief x", true},
		{"in progress (m2/memory)", "in progress", "(m2/memory)", true},
		{"in progress (m2/memory); mockup first", "in progress", "(m2/memory); mockup first", true},
		{"in progressing", "in progressing", "", false},
		{"a1 done; a2 done", "a1 done", "a2 done", false},
		{"", "", "", false},
	} {
		state, detail, ok := sliceStatus(c.cell)
		if state != c.state || detail != c.detail || ok != c.ok {
			t.Errorf("sliceStatus(%q) = %q, %q, %v; want %q, %q, %v", c.cell, state, detail, ok, c.state, c.detail, c.ok)
		}
	}
}

// A Status that starts with no state still builds the page, with the
// start of the cell as the state and a warning; the test on the real plan
// fails on the warning.
func TestParsePlanStatusWarning(t *testing.T) {
	src := "## Increments\n\n| Inc | Scope | Try | Status |\n|---|---|---|---|\n| **M1.1** | a | b | in progress |\n" +
		"## Now: M1.1\n| **a** x | y | z | a1 done; a2 in review | |\n"
	p, err := ParsePlan(src)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "slice a's status") {
		t.Errorf("warnings: %q", p.Warnings)
	}
	if s := p.Increments[0].Slices[0]; s.Status != "a1 done" || s.Detail != "a1 done; a2 in review" {
		t.Errorf("slice: %+v", s)
	}
}

// A Status cell past statusMax runes warns, so that the real plan's test
// fails on it: the detail belongs in the brief. The limit counts runes,
// not bytes, and a cell at the limit passes.
func TestParsePlanStatusTooLong(t *testing.T) {
	row := func(cell string) string {
		return "## Increments\n\n| Inc | Scope | Try | Status |\n|---|---|---|---|\n| **M1.1** | a | b | in progress |\n" +
			"## Now: M1.1\n| **a** x | y | z | " + cell + " | |\n"
	}
	head := "in review; brief `docs/briefs/M1.1a.md`; closes "
	atLimit := head + strings.Repeat("é", statusMax-len([]rune(head)))
	for _, c := range []struct {
		cell string
		warn bool
	}{
		{atLimit, false},
		{atLimit + "é", true},
	} {
		p, err := ParsePlan(row(c.cell))
		if err != nil {
			t.Fatal(err)
		}
		warned := len(p.Warnings) == 1 && strings.Contains(p.Warnings[0], "slice a's status is")
		if warned != c.warn || (!c.warn && len(p.Warnings) != 0) {
			t.Errorf("%d runes: warnings %q, want a length warning: %v", len([]rune(c.cell)), p.Warnings, c.warn)
		}
	}
}

// A slice's detail is a short list: split at each "; " outside a code
// span, each part drawn as inline draws a cell, and a brief's path, in a
// code span or not, a link to the file on GitHub. Text stays escaped.
// The links' branch is TestRunRef's.
func TestDetailLines(t *testing.T) {
	for _, c := range []struct {
		detail string
		want   []template.HTML
	}{
		{"brief `docs/briefs/M2.4d.md`; closes [UX-23], item 30", []template.HTML{
			`brief <a href="https://github.com/o/r/blob/main/docs/briefs/M2.4d.md"><code>docs/briefs/M2.4d.md</code></a>`,
			`closes [UX-23], item 30`,
		}},
		{"brief docs/briefs/M2.4e1.md; e2 **next**", []template.HTML{
			`brief <a href="https://github.com/o/r/blob/main/docs/briefs/M2.4e1.md">docs/briefs/M2.4e1.md</a>`,
			`e2 <b>next</b>`,
		}},
		// No split inside a code span; a path elsewhere is not a brief.
		{"the key `a; b`; see `docs/DESIGN.md`", []template.HTML{
			`the key <code>a; b</code>`,
			`see <code>docs/DESIGN.md</code>`,
		}},
		{"<script>x</script>;no space; ", []template.HTML{
			`&lt;script&gt;x&lt;/script&gt;;no space`,
		}},
		// An empty code span is no brief; a backtick with no closing one
		// is text, so the "; " after it still splits.
		{"a `` b; the key ` alone; closes item 9", []template.HTML{
			`a <code></code> b`,
			"the key ` alone",
			`closes item 9`,
		}},
		// A brief's path inside a longer path or a URL is not linked.
		{"old/docs/briefs/x.md; https://github.com/o/r/blob/abc/docs/briefs/y.md; (docs/briefs/z.md)", []template.HTML{
			`old/docs/briefs/x.md`,
			`https://github.com/o/r/blob/abc/docs/briefs/y.md`,
			`(<a href="https://github.com/o/r/blob/main/docs/briefs/z.md">docs/briefs/z.md</a>)`,
		}},
	} {
		got := detailLines(blobBase("o/r", "main"), c.detail)
		if fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("detailLines(%q):\n got %q\nwant %q", c.detail, got, c.want)
		}
	}
}

// A sub-slice row (**d4**, added after d's parts d1–d3) is a slice of its
// own, and its mockup links to it, not to d; a mockup of one of d's
// parts, which have no row, links to d.
func TestSubSliceMockups(t *testing.T) {
	src := "## Increments\n\n| Inc | Scope | Try | Status |\n|---|---|---|---|\n| **M2.2** | UI | run it | done |\n\n" +
		"## Done\n\n### M2.2: the UI\n\n| Slice | Scope | §12 criteria | Status | PR |\n|---|---|---|---|---|\n" +
		"| **d** pane | pane | P1 | done; d1 to d3 | #61, #60 |\n| **d4** sidebar cursor | cursor | none | done | #67 |\n"
	p, err := ParsePlan(src)
	if err != nil {
		t.Fatal(err)
	}
	sl := p.Increments[0].Slices
	if len(sl) != 2 || sl[1].Letter != "d4" || sl[1].Name != "sidebar cursor" || fmt.Sprint(sl[1].PRs) != "[67]" {
		t.Fatalf("M2.2 slices: %+v", sl)
	}
	loose := attachMockups(p, []string{"m2.2d-pane.html", "m2.2d2-part.html", "m2.2d4-sidebar-cursor.html"})
	if len(loose) != 0 || strings.Join(sl[0].Mockups, ",") != "m2.2d-pane.html,m2.2d2-part.html" ||
		strings.Join(sl[1].Mockups, ",") != "m2.2d4-sidebar-cursor.html" {
		t.Errorf("loose %q, d %q, d4 %q", loose, sl[0].Mockups, sl[1].Mockups)
	}
	var got []string
	for _, m := range mockupList(p, loose) {
		got = append(got, m.File+" "+m.ID)
	}
	if want := "m2.2d-pane.html M2.2d,m2.2d2-part.html M2.2d,m2.2d4-sidebar-cursor.html M2.2d4"; strings.Join(got, ",") != want {
		t.Errorf("mockup list %q, want %q", got, want)
	}
}

func TestParsePlanErrors(t *testing.T) {
	head := "## Increments\n\n| Inc | Scope | Try | Status |\n|---|---|---|---|\n| **M1.1** | a | b | done |\n"
	for name, src := range map[string]string{
		"no increments":            "# nothing\n",
		"short row":                "## Increments\n| **M1.1** | a | done |\n",
		"twice":                    head + "| **M1.1** | a | b | done |\n",
		"unknown owner":            head + "## Done\n| #3 | M9.1 | x | y |\n",
		"short done row":           head + "## Done\n| #3 | M1.1 | x |\n",
		"short other":              head + "## Done\n### Other work\n| #3 | x | y |\n",
		"fix first":                head + "## Done\n### M1\n| #3 | (fix) | x | y |\n",
		"now unknown":              head + "## Now: M7.2, later\n",
		"short slice":              head + "## Now: M1.1\n| **a** x | y | z | done |\n",
		"done slice, no increment": head + "## Done\n### M1: sign-in\n| **a** x | y | z | done | #3 |\n",
		"done slice, other work":   head + "## Done\n### Other work\n| **a** x | y | z | done | #3 |\n",
		"short done slice":         head + "## Done\n### M1.1: a\n| **a** x | y | z | done |\n",
		"done slice, no heading":   head + "## Done\n| **a** x | y | z | done | #3 |\n",
		"done slice, not done":     strings.Replace(head, "done", "now", 1) + "## Done\n### M1.1: a\n| **a** x | y | z | done | #3 |\n",
	} {
		if _, err := ParsePlan(src); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	// The message names what is missing, not an empty heading.
	if _, err := ParsePlan(head + "## Done\n| **a** x | y | z | done | #3 |\n"); err == nil || strings.Contains(err.Error(), `""`) {
		t.Errorf("slice row directly under Done: %v", err)
	}
	// A done slice table under an M3.x-style heading is read, as under ## Now:.
	x := "## Increments\n\n| Inc | Scope | Try | Status |\n|---|---|---|---|\n| **M3.x** | a | b | Done |\n" +
		"## Done\n### M3.x: commands\n| **a** x | y | z | done | #3 |\n"
	if p, err := ParsePlan(x); err != nil || len(p.Increments[0].Slices) != 1 {
		t.Errorf("M3.x done slice table: %v", err)
	}
	if p, err := ParsePlan(strings.Replace(x, "## Done\n### M3.x: commands", "## Now: M3.x, commands", 1)); err != nil || len(p.Increments[0].Slices) != 1 {
		t.Errorf("M3.x now slice table: %v", err)
	}
	// An off-plan Done row names an M3.x increment the same way.
	if p, err := ParsePlan(x + "| #4 | (M3.x follow-up) | x | none |\n"); err != nil || len(p.Increments[0].PRs) != 1 {
		t.Errorf("M3.x follow-up row: %v", err)
	}
}

func TestSplitRow(t *testing.T) {
	for _, c := range []struct {
		in   string
		want []string
	}{
		{"| a | b |", []string{"a", "b"}},
		{"|a\\|b|c", []string{"a|b", "c"}},
		{"| `x | y` | z |", []string{"`x", "y`", "z"}}, // as GitHub splits it
		{"| `x \\| y` | z |", []string{"`x | y`", "z"}},
		{"| a \\|", []string{"a |"}},
		{`| a \\| b |`, []string{`a \\`, "b"}},
		{`| a \\|`, []string{`a \\`}},
		{"| | |", []string{"", ""}},
	} {
		if got := splitRow(c.in); strings.Join(got, "¦") != strings.Join(c.want, "¦") {
			t.Errorf("%q: got %q, want %q", c.in, got, c.want)
		}
	}
}

func TestOwner(t *testing.T) {
	incs := []*Increment{{ID: "M2.1"}, {ID: "M2.10"}, {ID: "M2"}, {ID: "M3.x"}}
	for id, want := range map[string]string{"M2.1": "M2.1", "M2.1d2": "M2.1", "M2.10a": "M2.10", "M2.2": "", "M3.x": "M3.x", "M1.1": ""} {
		got := ""
		if o := owner(incs, id); o != nil {
			got = o.ID
		}
		if got != want {
			t.Errorf("owner(%s) = %q, want %q", id, got, want)
		}
	}
}

func TestInlineEscapes(t *testing.T) {
	for in, want := range map[string]string{
		"a `b<c>` **d** <e>": "a <code>b&lt;c&gt;</code> <b>d</b> &lt;e&gt;",
		"unclosed `x":        "unclosed `x",
		"lone ** star":       "lone ** star",
		"`**x**`":            "<code>**x**</code>",
		`"q" & 'a'`:          "&#34;q&#34; &amp; &#39;a&#39;",
	} {
		if got := string(inline(in)); got != want {
			t.Errorf("inline(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAttachMockups(t *testing.T) {
	p := &Plan{Increments: []*Increment{{ID: "M2.2", Slices: []*Slice{{Letter: "a"}}}, {ID: "M3.x"}}}
	loose := attachMockups(p, []string{"m2.2a-x.html", "m2.2-y.html", "m2.2z-q.html", "m9.1a-w.html", "notes.html", "m2.2a-bad name.html", "m3.x-cmd.html", "m2.2a2-part.html"})
	if got := p.Increments[1].Mockups; len(got) != 1 || got[0] != "m3.x-cmd.html" {
		t.Errorf("M3.x: %q", got)
	}
	if got := p.Increments[0].Slices[0].Mockups; len(got) != 2 || got[0] != "m2.2a-x.html" || got[1] != "m2.2a2-part.html" {
		t.Errorf("slice: %q", got)
	}
	// A slice letter the plan doesn't have goes to the increment.
	if got := p.Increments[0].Mockups; strings.Join(got, ",") != "m2.2-y.html,m2.2z-q.html" {
		t.Errorf("increment: %q", got)
	}
	if strings.Join(loose, ",") != "m2.2a-bad name.html,m9.1a-w.html,notes.html" {
		t.Errorf("loose: %q", loose)
	}
}

func TestMockupList(t *testing.T) {
	p := &Plan{Increments: []*Increment{
		{ID: "M2.1", Status: "done", Slices: []*Slice{{Letter: "d", Name: "limits", Status: "done", PRs: []int{30}}}},
		{ID: "M2.2", Status: "now", Slices: []*Slice{{Letter: "a", Name: "render", Status: "done", PRs: []int{40}}}},
	}}
	loose := attachMockups(p, []string{"notes.html", "m2.2a-render.html", "m2.2-overview.html", "m2.1d2-limits.html"})
	var got []string
	for _, m := range mockupList(p, loose) {
		got = append(got, fmt.Sprintf("%s %s %s %s %v", m.File, m.ID, m.Name, m.Status, m.PRs))
	}
	want := []string{
		"m2.1d2-limits.html M2.1d limits done [30]",
		"m2.2-overview.html M2.2  now []",
		"m2.2a-render.html M2.2a render done [40]",
		"notes.html    []",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A colon in a mockup's name is part of the path, not a URL scheme: the
// link must still lead to the page.
func TestMockupLinkColon(t *testing.T) {
	out, err := render("mockups", Page{Repo: "a/b", Mockups: []Mockup{{File: "m2.2c-a:b.html"}}})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(out, []byte(`href="./m2.2c-a:b.html"`)) {
		t.Errorf("no working link in\n%s", out)
	}
}

// A mockup that belongs to a whole increment lists the increment's pull
// requests, as a slice's lists the slice's.
func TestMockupListIncrementPRs(t *testing.T) {
	p := &Plan{Increments: []*Increment{{ID: "M2.1", Status: "done", PRs: []PR{{Num: 30}, {Num: 31}}}}}
	got := mockupList(p, attachMockups(p, []string{"m2.1-overview.html"}))
	if len(got) != 1 || fmt.Sprint(got[0].PRs) != "[30 31]" {
		t.Errorf("got %+v", got)
	}
}

// The list the tool wrote on an earlier run is not a mockup: a preview's
// publish runs main's build again over main's mockups.
func TestMockupsIndexNotListed(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"index.html", "m2.2a-render.html"} {
		if err := os.WriteFile(filepath.Join(dir, f), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := htmlFiles(dir)
	if err != nil || strings.Join(got, ",") != "m2.2a-render.html" {
		t.Errorf("got %q, %v", got, err)
	}
}

// No mockups: no list, and no link to it.
func TestNoMockups(t *testing.T) {
	site := t.TempDir()
	if err := run([]string{"-site", site, "-plan", "testdata/plan.md", "-repo", "a/b"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(site, "mockups")); !os.IsNotExist(err) {
		t.Errorf("mockups/: %v", err)
	}
	for _, f := range []string{"index.html", "plan.html"} {
		b, err := os.ReadFile(filepath.Join(site, f))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(b, []byte(`href="mockups/"`)) {
			t.Errorf("%s links the mockups list", f)
		}
	}
}

// The pages for main and for a preview, as golden files.
func TestGolden(t *testing.T) {
	site := t.TempDir()
	if err := os.CopyFS(site, os.DirFS("testdata/site")); err != nil {
		t.Fatal(err)
	}
	base := []string{"-site", site, "-plan", "testdata/plan.md", "-repo", "laraande/apron-tui",
		"-prs", "testdata/prs.json", "-runs", "testdata/runs.json", "-jobs", "testdata/jobs.json",
		"-notes", "testdata/journal", "-health", "testdata/health", "-now", "2026-12-03T20:00:00Z", "-zone", "America/Los_Angeles"}
	// A review renamed or removed on main: its old page goes.
	stale := filepath.Join(site, "health", "2026-11-01-old.html")
	if err := os.MkdirAll(filepath.Dir(stale), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stale, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A month that has left the data: its page goes.
	staleMonth := filepath.Join(site, "journal", "2026-01.html")
	if err := os.MkdirAll(filepath.Dir(staleMonth), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staleMonth, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Main twice: the second run sees the list the first wrote.
	for range 2 {
		if err := run(base); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("a removed review's page is still on the site (%v)", err)
	}
	if _, err := os.Stat(staleMonth); !os.IsNotExist(err) {
		t.Errorf("a month without days still has its page (%v)", err)
	}
	if err := run(append(base, "-preview", "44")); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"index.html", "plan.html", "mockups/index.html",
		"pr-preview/pr-44/index.html", "pr-preview/pr-44/plan.html", "pr-preview/pr-44/mockups/index.html",
		"mockups/m2.2a-render.html", "pr-preview/pr-44/mockups/m2.2b-shell.html",
		"health.html", "health/2026-12-04-m2.2.html", "roi.html",
		"journal/2026-12.html", "pr-preview/pr-44/journal/2026-11.html"} {
		got, err := os.ReadFile(filepath.Join(site, f))
		if err != nil {
			t.Fatal(err)
		}
		requireGolden(t, strings.ReplaceAll(f, "/", "_"), got)
	}
}

func TestRunErrors(t *testing.T) {
	site := t.TempDir()
	for name, args := range map[string][]string{
		"no site":      {"-plan", "testdata/plan.md", "-repo", "a/b"},
		"no plan":      {"-site", site, "-repo", "a/b"},
		"bad repo":     {"-site", site, "-plan", "testdata/plan.md", "-repo", "a/b/c"},
		"missing plan": {"-site", site, "-plan", "nope.md", "-repo", "a/b"},
		"bad prs":      {"-site", site, "-plan", "testdata/plan.md", "-repo", "a/b", "-prs", "testdata/plan.md"},
		"neg preview":  {"-site", site, "-plan", "testdata/plan.md", "-repo", "a/b", "-preview", "-1"},
		"dotdot ref":   {"-site", site, "-plan", "testdata/plan.md", "-repo", "a/b", "-ref", "a/../b"},
		"empty part":   {"-site", site, "-plan", "testdata/plan.md", "-repo", "a/b", "-ref", "a//b"},
		"empty ref":    {"-site", site, "-plan", "testdata/plan.md", "-repo", "a/b", "-ref", ""},
		"control ref":  {"-site", site, "-plan", "testdata/plan.md", "-repo", "a/b", "-ref", "a\nb"},
		"extra arg":    {"-site", site, "-plan", "testdata/plan.md", "-repo", "a/b", "x"},
		"bad runs":     {"-site", site, "-plan", "testdata/plan.md", "-repo", "a/b", "-runs", "testdata/plan.md"},
		"bad jobs":     {"-site", site, "-plan", "testdata/plan.md", "-repo", "a/b", "-jobs", "testdata/runs.json"},
		"missing runs": {"-site", site, "-plan", "testdata/plan.md", "-repo", "a/b", "-runs", "nope.json"},
		"bad now":      {"-site", site, "-plan", "testdata/plan.md", "-repo", "a/b", "-now", "today"},
		"bad zone":     {"-site", site, "-plan", "testdata/plan.md", "-repo", "a/b", "-zone", "Mars/Olympus"},
	} {
		if err := run(args); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestReport(t *testing.T) {
	var b strings.Builder
	if report(nil, &b) != 0 || b.Len() != 0 {
		t.Error("no error: want exit 0 and no output")
	}
	if report(fmt.Errorf("bad plan"), &b) != 1 || b.String() != "pages-index: bad plan\n" {
		t.Errorf("got %q", b.String())
	}
}

func FuzzParsePlan(f *testing.F) {
	for _, p := range []string{"testdata/plan.md", "../../docs/PLAN.md"} {
		if b, err := os.ReadFile(p); err == nil {
			f.Add(string(b))
		}
	}
	f.Fuzz(func(t *testing.T, src string) {
		p, err := ParsePlan(src)
		if err != nil {
			return
		}
		pg := Page{Repo: "a/b", Plan: p, Journal: buildJournal(time.Now(), time.UTC, p, Data{})}
		for _, name := range []string{"plan", "journal"} {
			out, err := render(name, pg)
			if err != nil {
				t.Fatal(err)
			}
			// Plan text is escaped: no tag the template did not write.
			if strings.Contains(string(out), "<script") {
				t.Fatalf("unescaped markup in %q", out)
			}
		}
	})
}

func FuzzInline(f *testing.F) {
	f.Add("a `b` **c** <d>")
	f.Fuzz(func(t *testing.T, s string) {
		out := string(inline(s))
		stripped := strings.NewReplacer("<code>", "", "</code>", "", "<b>", "", "</b>", "").Replace(out)
		if strings.ContainsAny(stripped, "<>") {
			t.Fatalf("inline(%q) = %q", s, out)
		}
	})
}

// writeFiles writes each path of files under dir with its contents.
func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for path, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// rowLines writes rows for comparing in a test.
func rowLines(rows []Proposed) string {
	var lines []string
	for _, m := range rows {
		lines = append(lines, fmt.Sprintf("#%d draft=%v %s id=%q name=%q %s support=%v %s",
			m.PR.Num, m.PR.Draft, m.File, m.ID, m.Name, m.Kind, m.Support, m.Path))
	}
	return strings.Join(lines, "\n")
}

// A preview published before the lists of changes: its mockups are
// proposed when main lacks them and flagged when they differ from main's;
// a copy of main's mockup is not listed. Newest pull request first, then
// by name.
func TestProposedWithoutChanges(t *testing.T) {
	site := t.TempDir()
	writeFiles(t, site, map[string]string{
		"mockups/m2.2a-render.html":                     "a",
		"mockups/m2.2-overview.html":                    "o",
		"mockups/index.html":                            "list",
		"pr-preview/pr-47/mockups/m2.2a-render.html":    "a",
		"pr-preview/pr-47/mockups/m2.2b-shell.html":     "b",
		"pr-preview/pr-47/mockups/m2.2-overview.html":   "o2",
		"pr-preview/pr-47/mockups/notes.html":           "n",
		"pr-preview/pr-47/mockups/index.html":           "preview list",
		"pr-preview/pr-47/mockups/m2.2z-noslice.html":   "z",
		"pr-preview/pr-12/mockups/m9.1a-elsewhere.html": "e",
		"pr-preview/pr-13/index.html":                   "no mockups",
	})
	p := &Plan{Increments: []*Increment{{ID: "M2.2", Slices: []*Slice{{Letter: "b", Name: "shell"}}}}}
	pv, err := previews(site, map[int]ghPR{47: {Title: "shell", Draft: true}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := proposedMockups(site, p, pv)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		`#47 draft=true m2.2-overview.html id="M2.2" name="" edits support=false pr-preview/pr-47/mockups/m2.2-overview.html`,
		`#47 draft=true m2.2b-shell.html id="M2.2b" name="shell" new support=false pr-preview/pr-47/mockups/m2.2b-shell.html`,
		`#47 draft=true m2.2z-noslice.html id="M2.2" name="" new support=false pr-preview/pr-47/mockups/m2.2z-noslice.html`,
		`#47 draft=true notes.html id="" name="" new support=false pr-preview/pr-47/mockups/notes.html`,
		`#12 draft=false m9.1a-elsewhere.html id="" name="" new support=false pr-preview/pr-12/mockups/m9.1a-elsewhere.html`,
	}, "\n")
	if g := rowLines(got); g != want {
		t.Errorf("got\n%s\nwant\n%s", g, want)
	}
	// Placing a proposed mockup leaves main's plan as it was.
	if p.Increments[0].Mockups != nil || p.Increments[0].Slices[0].Mockups != nil {
		t.Errorf("plan changed: %+v %+v", p.Increments[0], p.Increments[0].Slices[0])
	}
}

// A preview with its pull request's changes lists those, and only those:
// what it inherited from its base, or what main changed since it was
// published, is not its proposal. A change to or removal of a merged
// mockup is flagged; a rename is both a new file and a removal.
func TestProposedFromChanges(t *testing.T) {
	site := t.TempDir()
	writeFiles(t, site, map[string]string{
		"mockups/m2.2a-render.html":                   "a",
		"mockups/m2.2-overview.html":                  "o",
		"mockups/journal.html":                        "j",
		"mockups/m2.1-old.html":                       "old",
		"mockups/assets/site.css":                     "css",
		"pr-preview/pr-50/mockups/m2.2a-render.html":  "a, stale",
		"pr-preview/pr-50/mockups/m2.2b-shell.html":   "b, its base's",
		"pr-preview/pr-50/mockups/m2.2c-side.html":    "c",
		"pr-preview/pr-50/mockups/m2.2-overview.html": "o2",
		"pr-preview/pr-50/mockups/m2.1-new.html":      "old",
		"mockups/m2.2d-landed.html":                   "d",
		"pr-preview/pr-50/mockups/m2.2d-landed.html":  "d",
		"pr-preview/pr-50/mockups/x#1.html":           "x",
		"pr-preview/pr-50/mockups/assets/site.css":    "css2",
		"pr-preview/pr-50/mockup-changes.json": `[
 {"filename": "docs/mockups/m2.2c-side.html", "status": "added"},
 {"filename": "docs/mockups/m2.2-overview.html", "status": "modified"},
 {"filename": "docs/mockups/journal.html", "status": "removed"},
 {"filename": "docs/mockups/m2.2x-unmerged.html", "status": "removed"},
 {"filename": "docs/mockups/m2.1-new.html", "status": "renamed", "previous_filename": "docs/mockups/m2.1-old.html"},
 {"filename": "docs/mockups/assets/site.css", "status": "modified"},
 {"filename": "docs/mockups/index.html", "status": "added"},
 {"filename": "docs/mockups/m2.2d-landed.html", "status": "added"},
 {"filename": "docs/mockups/x#1.html", "status": "added"},
 {"filename": "docs/mockups/other.html", "status": "renamed", "previous_filename": "docs/mockups/index.html"},
 {"filename": "docs/mockups/../../x.html", "status": "added"},
 {"filename": "docs/PLAN.md", "status": "modified"}
]`,
	})
	p := &Plan{Increments: []*Increment{{ID: "M2.2", Slices: []*Slice{{Letter: "c", Name: "sidebar"}}}}}
	got, err := proposedMockups(site, p, []Preview{{Num: 50}})
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		`#50 draft=false assets/site.css id="" name="" edits support=true pr-preview/pr-50/mockups/assets/site.css`,
		`#50 draft=false journal.html id="" name="" removes support=false mockups/journal.html`,
		`#50 draft=false m2.1-new.html id="" name="" new support=false pr-preview/pr-50/mockups/m2.1-new.html`,
		`#50 draft=false m2.1-old.html id="" name="" removes support=false mockups/m2.1-old.html`,
		`#50 draft=false m2.2-overview.html id="M2.2" name="" edits support=false pr-preview/pr-50/mockups/m2.2-overview.html`,
		`#50 draft=false m2.2c-side.html id="M2.2c" name="sidebar" new support=false pr-preview/pr-50/mockups/m2.2c-side.html`,
		`#50 draft=false other.html id="" name="" new support=false pr-preview/pr-50/mockups/other.html`,
		`#50 draft=false x#1.html id="" name="" new support=false pr-preview/pr-50/mockups/x%231.html`,
	}, "\n")
	if g := rowLines(got); g != want {
		t.Errorf("got\n%s\nwant\n%s", g, want)
	}
	// A broken list: the preview is compared with main's mockups.
	writeFiles(t, site, map[string]string{"pr-preview/pr-50/mockup-changes.json": "{"})
	got, err = proposedMockups(site, p, []Preview{{Num: 50}})
	if err != nil || len(got) == 0 || got[0].File != "m2.1-new.html" {
		t.Errorf("broken list: got %s, %v", rowLines(got), err)
	}
}

func TestMockupFile(t *testing.T) {
	for in, want := range map[string]string{
		"docs/mockups/m2.2a-render.html": "m2.2a-render.html",
		"docs/mockups/assets/a.css":      "assets/a.css",
		"docs/mockups/":                  "",
		"docs/mockups/../x.html":         "",
		"docs/mockups/./x.html":          "",
		"docs/mockups/a//b.html":         "",
		"docs/mockups/..":                "",
		"docs/mockups/.":                 "",
		"docs/mockups//x.html":           "",
		"docs/PLAN.md":                   "",
		"":                               "",
	} {
		if got := mockupFile(in); got != want {
			t.Errorf("mockupFile(%q) = %q, want %q", in, got, want)
		}
	}
}

// A closed pull request's preview that was never removed proposes
// nothing; without the list of pull requests every preview counts.
func TestProposedOnlyOpen(t *testing.T) {
	for name, tc := range map[string]struct {
		prs  string
		want bool
	}{
		"closed":     {`[{"number": 47, "state": "closed"}, {"number": 1, "state": "open"}]`, false},
		"open":       {`[{"number": 47, "state": "open"}]`, true},
		"no PR list": {"", true},
	} {
		site := t.TempDir()
		writeFiles(t, site, map[string]string{"pr-preview/pr-47/mockups/m2.2b-shell.html": "b"})
		args := []string{"-site", site, "-plan", "testdata/plan.md", "-repo", "a/b"}
		if tc.prs != "" {
			f := filepath.Join(t.TempDir(), "prs.json")
			writeFiles(t, filepath.Dir(f), map[string]string{"prs.json": tc.prs})
			args = append(args, "-prs", f)
		}
		if err := run(args); err != nil {
			t.Fatal(err)
		}
		_, err := os.Stat(filepath.Join(site, "mockups", mockupsIndex))
		if got := err == nil; got != tc.want {
			t.Errorf("%s: list written = %v, want %v", name, got, tc.want)
		}
	}
}

// Only proposed mockups: the list is written, and the journal and plan
// link it.
func TestOnlyProposed(t *testing.T) {
	site := t.TempDir()
	writeFiles(t, site, map[string]string{"pr-preview/pr-47/mockups/m2.2b-shell.html": "b"})
	if err := run([]string{"-site", site, "-plan", "testdata/plan.md", "-repo", "a/b"}); err != nil {
		t.Fatal(err)
	}
	list, err := os.ReadFile(filepath.Join(site, "mockups", mockupsIndex))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(list, []byte(`href="../pr-preview/pr-47/mockups/m2.2b-shell.html"`)) ||
		bytes.Contains(list, []byte("On main")) || bytes.Count(list, []byte("<ul")) != 1 {
		t.Errorf("list:\n%s", list)
	}
	for _, f := range []string{"index.html", "plan.html"} {
		b, err := os.ReadFile(filepath.Join(site, f))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(b, []byte(`href="mockups/"`)) {
			t.Errorf("%s does not link the mockups list", f)
		}
	}
}

// An open preview links its pull request, the mockup pages it proposes
// (an edit of a merged one flagged, a removal named without a link), and
// its preview: not supporting files, nor the guesses of a preview without
// a list of changes. Both pages with the side column draw them.
func TestPreviewLinks(t *testing.T) {
	pv := []Preview{{Num: 47, Path: "pr-preview/pr-47/"}, {Num: 48, Path: "pr-preview/pr-48/"}}
	linkProposed(pv, []Proposed{
		{File: "m2.2b-shell.html", PR: Preview{Num: 47}, Kind: "new", Path: "pr-preview/pr-47/mockups/m2.2b-shell.html"},
		{File: "m2.2-overview.html", PR: Preview{Num: 47}, Kind: "edits", Path: "pr-preview/pr-47/mockups/m2.2-overview.html"},
		{File: "m2.1-old.html", PR: Preview{Num: 47}, Kind: "removes", Path: "mockups/m2.1-old.html"},
		{File: "assets/a.css", PR: Preview{Num: 47}, Kind: "new", Support: true, Path: "pr-preview/pr-47/mockups/assets/a.css"},
		{File: "m2.2c-guess.html", PR: Preview{Num: 48}, Kind: "edits", Guess: true, Path: "pr-preview/pr-48/mockups/m2.2c-guess.html"},
	})
	want := "[{m2.2b-shell new pr-preview/pr-47/mockups/m2.2b-shell.html} " +
		"{m2.2-overview edits pr-preview/pr-47/mockups/m2.2-overview.html} {m2.1-old removes }]"
	if got := fmt.Sprint(pv[0].Mockups); got != want {
		t.Errorf("#47: %s", got)
	}
	if pv[1].Mockups != nil {
		t.Errorf("#48: %v", pv[1].Mockups)
	}
	for _, page := range []string{"journal", "plan"} {
		out, err := render(page, Page{Repo: "a/b", Plan: &Plan{}, Journal: &Journal{}, Previews: pv})
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			`<a href="https://github.com/a/b/pull/47">#47</a>`,
			`<a class="mock" href="pr-preview/pr-47/mockups/m2.2b-shell.html">m2.2b-shell</a> · `,
			`<a class="mock" href="pr-preview/pr-47/mockups/m2.2-overview.html">m2.2-overview</a> <span class="tag warn">edits</span> · `,
			`<span class="tag warn">removes</span> m2.1-old · `,
			`<a href="pr-preview/pr-47/">preview</a>`,
			`<a href="pr-preview/pr-48/">preview</a>`,
		} {
			if !bytes.Contains(out, []byte(want)) {
				t.Errorf("%s: no %s in\n%s", page, want, out)
			}
		}
		for _, not := range []string{"mockups/m2.1-old.html", "assets/a.css", "m2.2c-guess"} {
			if bytes.Contains(out, []byte(not)) {
				t.Errorf("%s: %s is listed", page, not)
			}
		}
	}
}

// The front page lists the slices still open of the increment in progress,
// and counts the done ones; an increment without slices gets no empty list.
func TestNowSlices(t *testing.T) {
	for _, c := range []struct {
		name   string
		slices []*Slice
		want   []string
		absent string
	}{
		{"some done", []*Slice{{Letter: "a", Name: "one", Status: "done"}, {Letter: "b", Name: "`two`", Status: "in review"}, {Letter: "c", Name: "three", Status: "planned"}},
			[]string{`<b>b</b> <code>two</code></span><span class="st now">in review</span>`, `<b>c</b> three</span><span class="st later">planned</span>`, "1 of 3 slices done"}, "<b>a</b>"},
		{"none done", []*Slice{{Letter: "a", Name: "one", Status: "planned"}}, []string{"<b>a</b> one"}, "slices done"},
		{"no slices", nil, []string{"<h2>Now: M2.4 <small>Polish</small></h2>"}, `<ul class="steps">`},
	} {
		plan := &Plan{Increments: []*Increment{{ID: "M2.4", Scope: "Polish: all of it", Status: "in progress", Slices: c.slices}}}
		page := front(t, Page{Plan: plan, Journal: &Journal{Now: plan.Increments[0]}})
		for _, w := range c.want {
			if !strings.Contains(page, w) {
				t.Errorf("%s: no %q", c.name, w)
			}
		}
		if strings.Contains(page, c.absent) {
			t.Errorf("%s: %q is shown", c.name, c.absent)
		}
	}
}

// A preview's plan page links its briefs on -ref, the pull request's
// branch, since a new slice's brief reaches main only with the merge;
// without -ref, on main. TestRunErrors has the names -ref refuses.
func TestRunRef(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, "https://github.com/a/b/blob/main/docs/briefs/M2.2b.md"},
		{[]string{"-preview", "7", "-ref", "m2/welcome"}, "https://github.com/a/b/blob/m2/welcome/docs/briefs/M2.2b.md"},
		// Any branch git allows builds its preview, escaped in the link.
		{[]string{"-preview", "7", "-ref", "fix/a+b#c%d"}, "https://github.com/a/b/blob/fix/a+b%23c%25d/docs/briefs/M2.2b.md"},
		// & passes the path escape, so the page's HTML escape takes it.
		{[]string{"-preview", "7", "-ref", `fix/a&b"c<d`}, "https://github.com/a/b/blob/fix/a&amp;b%22c%3Cd/docs/briefs/M2.2b.md"},
	} {
		site := t.TempDir()
		args := append([]string{"-site", site, "-plan", "testdata/plan.md", "-repo", "a/b"}, c.args...)
		if err := run(args); err != nil {
			t.Fatal(err)
		}
		dir := site
		if len(c.args) > 0 {
			dir = filepath.Join(site, "pr-preview", "pr-7")
		}
		b, err := os.ReadFile(filepath.Join(dir, "plan.html"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), `href="`+c.want+`"`) {
			t.Errorf("%v: plan.html has no link to %s", c.args, c.want)
		}
	}
}
