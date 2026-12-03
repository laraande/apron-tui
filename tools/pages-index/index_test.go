package main

import (
	"bytes"
	"flag"
	"fmt"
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
	if got != rows {
		t.Errorf("parsed %d rows, the file has %d increment, PR and slice rows", got, rows)
	}
	var now int
	for _, inc := range p.Increments {
		if len(inc.Slices) > 0 {
			now++
		}
	}
	if now > 1 {
		t.Errorf("%d increments have slices, want at most 1 (the one under \"## Now:\")", now)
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
}

func TestParsePlanErrors(t *testing.T) {
	head := "## Increments\n\n| Inc | Scope | Try | Status |\n|---|---|---|---|\n| **M1.1** | a | b | done |\n"
	for name, src := range map[string]string{
		"no increments":  "# nothing\n",
		"short row":      "## Increments\n| **M1.1** | a | done |\n",
		"twice":          head + "| **M1.1** | a | b | done |\n",
		"unknown owner":  head + "## Done\n| #3 | M9.1 | x | y |\n",
		"short done row": head + "## Done\n| #3 | M1.1 | x |\n",
		"short other":    head + "## Done\n### Other work\n| #3 | x | y |\n",
		"fix first":      head + "## Done\n### M1\n| #3 | (fix) | x | y |\n",
		"now unknown":    head + "## Now: M7.2, later\n",
		"short slice":    head + "## Now: M1.1\n| **a** x | y | z | done |\n",
	} {
		if _, err := ParsePlan(src); err == nil {
			t.Errorf("%s: no error", name)
		}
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
		"-notes", "testdata/journal", "-now", "2026-12-03T20:00:00Z", "-zone", "America/Los_Angeles"}
	// Main twice: the second run sees the list the first wrote.
	for range 2 {
		if err := run(base); err != nil {
			t.Fatal(err)
		}
	}
	if err := run(append(base, "-preview", "44")); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"index.html", "plan.html", "mockups/index.html",
		"pr-preview/pr-44/index.html", "pr-preview/pr-44/plan.html", "pr-preview/pr-44/mockups/index.html"} {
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
