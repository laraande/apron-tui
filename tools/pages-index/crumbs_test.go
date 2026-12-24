package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Each page's trail, on main and in a preview: every link relative to
// the page, so it works on the site and in /pr-preview/pr-n/ alike.
func TestTrail(t *testing.T) {
	for _, tc := range []struct {
		preview    int
		page, name string
		want       string
	}{
		{0, "journal", "", "apron-tui"},
		{0, "plan", "", "apron-tui(./) › Plan"},
		{0, "techtree", "", "apron-tui(../) › Tech tree"},
		{57, "techtree", "", "apron-tui(../../../) › PR #57 preview(../) › Tech tree"},
		{0, "backlog", "", "apron-tui(./) › Backlog"},
		{57, "backlog", "", "apron-tui(../../) › PR #57 preview(./) › Backlog"},
		{0, "mockups", "", "apron-tui(../) › Mockups"},
		{0, "mockup", "M2.2c sidebar", "apron-tui(../) › Mockups(./) › M2.2c sidebar"},
		{57, "journal", "", "apron-tui(../../) › PR #57 preview"},
		{57, "plan", "", "apron-tui(../../) › PR #57 preview(./) › Plan"},
		{57, "mockups", "", "apron-tui(../../../) › PR #57 preview(../) › Mockups"},
		{57, "mockup", "journal", "apron-tui(../../../) › PR #57 preview(../) › Mockups(./) › journal"},
		{0, "health", "", "apron-tui(./) › Health"},
		{0, "roi", "", "apron-tui(./) › Tooling ROI"},
		{0, "month", "December 2026", "apron-tui(../) › December 2026"},
		{57, "month", "December 2026", "apron-tui(../../../) › PR #57 preview(../) › December 2026"},
		{0, "review", "2026-12-04, during M2.2", "apron-tui(../) › Health(../health.html) › 2026-12-04, during M2.2"},
	} {
		var parts []string
		for _, c := range trail(tc.preview, tc.page, tc.name) {
			if c.Href != "" {
				parts = append(parts, fmt.Sprintf("%s(%s)", c.Name, c.Href))
			} else {
				parts = append(parts, c.Name)
			}
		}
		if got := strings.Join(parts, " › "); got != tc.want {
			t.Errorf("trail(%d, %q, %q) = %s, want %s", tc.preview, tc.page, tc.name, got, tc.want)
		}
	}
}

func TestMockupTitle(t *testing.T) {
	p := &Plan{Increments: []*Increment{{ID: "M2.2", Slices: []*Slice{{Letter: "c", Name: "sidebar"}}}}}
	for name, want := range map[string]string{
		"m2.2c-sidebar.html":   "M2.2c sidebar",
		"m2.2-overview.html":   "M2.2",
		"m2.2z-nowhere.html":   "M2.2",
		"journal.html":         "journal",
		"m9.1a-elsewhere.html": "m9.1a-elsewhere",
	} {
		if got := mockupTitle(p, name); got != want {
			t.Errorf("mockupTitle(%q) = %q, want %q", name, got, want)
		}
	}
}

// The real <body> tag, past comments, scripts and styles that mention
// one, with a ">" in a quoted attribute.
func TestBodyEnd(t *testing.T) {
	for page, want := range map[string]string{
		"<html><body><p>":                          "<html><body>",
		"<BODY class=x>y":                          "<BODY class=x>",
		"<!-- the <body> picks --><body>x":         "<!-- the <body> picks --><body>",
		"<script>s='<body>'</script>\n<body id=a>": "<script>s='<body>'</script>\n<body id=a>",
		"<style>/* <body> */</style><body>":        "<style>/* <body> */</style><body>",
		`<body data-x="a>b" class='c>d'>z`:         `<body data-x="a>b" class='c>d'>`,
		"<p>bodyH <bodyH> no tag":                  "",
		"<script>let bodyH=1</script><body>":       "<script>let bodyH=1</script><body>",
	} {
		got := ""
		if e := bodyEnd([]byte(page)); e >= 0 {
			got = page[:e]
		}
		if got != want {
			t.Errorf("bodyEnd(%q): %q, want %q", page, got, want)
		}
	}
}

// Only the bar right after <body> is the site's: marker comments a
// mockup has elsewhere stay, so they cannot hide an edit.
func TestStripBarOnlyTheSites(t *testing.T) {
	own := "<body><p>" + barStart + "mine" + barEnd + "</p>"
	if got := string(stripBar([]byte(own))); got != own {
		t.Errorf("stripBar(%q) = %q", own, got)
	}
	// A pair of markers right after <body> without the bar in it is
	// the mockup's own too.
	pair := "<body>" + barStart + "x" + barEnd + "<p>"
	if got := string(stripBar([]byte(pair))); got != pair {
		t.Errorf("stripBar(%q) = %q", pair, got)
	}
	open := "<body>" + barStart + "no end"
	if got := string(stripBar([]byte(open))); got != open {
		t.Errorf("stripBar(%q) = %q", open, got)
	}
}

// A "<!--" in an attribute before <body>, with no "-->" in the page: the
// bar's own markers must not make it a comment hiding the <body> tag.
// And many blocks before <body> take linear time, not quadratic.
func TestBarRoundTrip(t *testing.T) {
	p := &Plan{}
	for name, page := range map[string]string{
		"attr.html":   `<html><head><meta name="x" content="a <!-- b"></head><body><p>hi</p></body></html>`,
		"styles.html": strings.Repeat("<style>a</style>", 20000) + "<body>x",
		"notes.html":  strings.Repeat("<!--x-->", 30000) + "<body>x",
		// A lone start marker of the mockup's own closes the comment
		// that hides the first <body>.
		"lone.html":  "<!-- <body>" + barStart + "<body>hi",
		"pairs.html": strings.Repeat(barStart+"x"+barEnd, 5000) + "<body>x",
	} {
		dir := t.TempDir()
		writeFiles(t, dir, map[string]string{name: page})
		for range 2 {
			if err := addBars(dir, 0, p, []string{name}); err != nil {
				t.Fatal(err)
			}
		}
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if n, own := strings.Count(string(b), barStart), strings.Count(page, barStart); n != own+1 {
			t.Errorf("%s: %d start markers, want the page's %d and one bar", name, n, own)
		}
		if string(stripBar(b)) != page {
			t.Errorf("%s: stripped page differs", name)
		}
	}
}

// The site's copy of a mockup gets one bar right after <body>; a second
// run replaces it rather than adding another; taking it out gives the
// committed file back; a page without <body> is left alone; names from
// the plan are escaped.
func TestAddBars(t *testing.T) {
	dir := t.TempDir()
	page := "<!DOCTYPE html>\n<head><style>body{}</style></head>\n<Body class=\"L\">\n<p>x</p>\n</body>\n"
	writeFiles(t, dir, map[string]string{
		"m2.2c-sidebar.html": page,
		"bare.html":          "<p>no body</p>",
	})
	p := &Plan{Increments: []*Increment{{ID: "M2.2", Slices: []*Slice{{Letter: "c", Name: "<b>side</b>"}}}}}
	names := []string{"bare.html", "m2.2c-sidebar.html"}
	for range 2 {
		if err := addBars(dir, 57, p, names); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(filepath.Join(dir, "m2.2c-sidebar.html"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	if n := strings.Count(got, barStart); n != 1 {
		t.Errorf("%d bars, want 1:\n%s", n, got)
	}
	if !strings.HasPrefix(got, "<!DOCTYPE html>\n<head><style>body{}</style></head>\n<Body class=\"L\">"+barStart) {
		t.Errorf("bar not right after <body>:\n%s", got)
	}
	for _, want := range []string{
		`<a href="../../../" `, `>apron-tui</a>`,
		`<a href="../" `, `>PR #57 preview</a>`,
		`<a href="./" `, `>Mockups</a>`,
		`>M2.2c &lt;b&gt;side&lt;/b&gt;</span>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in\n%s", want, got)
		}
	}
	if s := string(stripBar(b)); s != page {
		t.Errorf("stripped:\n%s\nwant\n%s", s, page)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "bare.html")); err != nil || string(b) != "<p>no body</p>" {
		t.Errorf("bare.html: %q %v", b, err)
	}
	if err := addBars(dir, 0, p, []string{"missing.html"}); err == nil {
		t.Error("a missing page: no error")
	}
}

// Main's copy and a preview's copy of the same mockup carry different
// bars; the mockup is the same, so it is not an edit.
func TestProposedIgnoresBars(t *testing.T) {
	site := t.TempDir()
	page := "<!DOCTYPE html>\n<body>\n<p>a</p>\n"
	writeFiles(t, site, map[string]string{
		"mockups/m2.2a-render.html":                  page,
		"pr-preview/pr-47/mockups/m2.2a-render.html": page,
		"pr-preview/pr-48/mockups/m2.2a-render.html": page,
		"pr-preview/pr-48/mockup-changes.json":       `[{"filename":"docs/mockups/m2.2a-render.html","status":"added"}]`,
	})
	p := &Plan{}
	if err := addBars(filepath.Join(site, "mockups"), 0, p, []string{"m2.2a-render.html"}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{47, 48} {
		if err := addBars(filepath.Join(site, fmt.Sprintf("pr-preview/pr-%d/mockups", n)), n, p, []string{"m2.2a-render.html"}); err != nil {
			t.Fatal(err)
		}
	}
	pv, err := previews(site, map[int]ghPR{47: {}, 48: {}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := proposedMockups(site, p, pv)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("proposed:\n%s", rowLines(got))
	}
}
