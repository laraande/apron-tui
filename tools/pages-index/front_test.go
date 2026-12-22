package main

import (
	"strings"
	"testing"
	"time"
)

// front draws the front page of p.
func front(t *testing.T, p Page) string {
	t.Helper()
	p.Repo = "a/b"
	if p.Journal == nil {
		p.Journal = &Journal{}
	}
	out, err := render("journal", p)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// A day's merged pull requests go in one group each: what the plan had,
// the other fixes, the rest. A fix the plan had counts as planned, and an
// empty group is left out.
func TestDayGroups(t *testing.T) {
	merged := func(titles ...string) []ghPR {
		var out []ghPR
		for i, s := range titles {
			when := at("2026-12-03T20:00:00Z")
			out = append(out, ghPR{Number: i + 1, Title: s, CreatedAt: when, MergedAt: &when})
		}
		return out
	}
	plan := &Plan{Increments: []*Increment{{ID: "M1.1", PRs: []PR{{Num: 1, Inc: "M1.1a"}, {Num: 2, Inc: "M1.1b"}}}}}
	for _, c := range []struct {
		name          string
		prs           []ghPR
		plan          *Plan
		want, summary string
	}{
		{"all", merged("feat: a", "fix(ui): planned", "fix: x", "fix!: y", "docs: z", "no type"), plan, "In the plan:1,2 Fixes:3,4 Tooling, docs and the rest:5,6", "6 merged · 2 planned"},
		{"no plan", merged("feat: a", "chore: b"), nil, "Tooling, docs and the rest:1,2", "2 merged"},
		{"only opened", []ghPR{{Number: 7, Title: "feat: a", CreatedAt: at("2026-12-03T20:00:00Z")}}, nil, "", "1 opened"},
		{"nothing", nil, nil, "", "no pull requests"},
	} {
		d := buildJournal(at("2026-12-03T21:00:00Z"), time.UTC, c.plan, Data{PRs: c.prs}).Today
		var got []string
		for _, g := range d.Groups() {
			var nums []string
			for _, p := range g.PRs {
				nums = append(nums, string(rune('0'+p.Num)))
			}
			got = append(got, g.Name+":"+strings.Join(nums, ","))
		}
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("%s: groups %q, want %q", c.name, s, c.want)
		}
		if s := d.Summary(); s != c.summary {
			t.Errorf("%s: summary %q, want %q", c.name, s, c.summary)
		}
	}
}

// An earlier day with notes alone says so while it is closed.
func TestSummaryNotes(t *testing.T) {
	for want, d := range map[string]*Day{
		"Project start": {Notes: []*Note{{Title: "Project start"}}},
		"2 notes":       {Notes: []*Note{{Title: "a"}, {Title: "b"}}},
		"1 opened":      {Notes: []*Note{{Title: "a"}}, Opened: []DayPR{{Num: 1}}},
	} {
		if got := d.Summary(); got != want {
			t.Errorf("summary %q, want %q", got, want)
		}
	}
}

// Failed runs of every workflow count; a run whose job was only cancelled
// is no failure. An earlier day's line says so while it is closed.
func TestDayFailures(t *testing.T) {
	d := &Day{Date: at("2026-12-02T00:00:00Z"), CI: []*Workflow{
		{Name: "CI", Runs: 4, Failed: []RunNote{{ID: 1}, {ID: 2}}, JobCancelled: []RunNote{{ID: 3}}},
		{Name: "CodeQL", Runs: 1, Failed: []RunNote{{ID: 4}}},
	}}
	if got := d.Failures(); got != 3 {
		t.Errorf("failures: %d, want 3", got)
	}
	page := front(t, Page{Journal: &Journal{Recent: []*Day{d}}})
	line, _, _ := strings.Cut(page[strings.Index(page, `<details class="d">`):], "</summary>")
	if !strings.Contains(line, `<span class="bad">3 failed</span>`) {
		t.Errorf("the day's line: %s", line)
	}
}

// The reports are links above the journal, each only when its page is
// there; a preview has the plan, the mockups and the archive alone.
func TestReportLinks(t *testing.T) {
	month := &Month{Name: "December 2026", File: "2026-12", Days: []*Day{{}}}
	full := Page{
		Plan:       &Plan{Increments: []*Increment{{ID: "M1", Status: "done"}, {ID: "M2", Status: "next"}}},
		Journal:    &Journal{Today: &Day{}, Archive: []*Month{month}},
		HandChecks: true, Health: &Health{}, Roi: &Roi{}, Mockups: []Mockup{{File: "a.html"}},
	}
	page := front(t, full)
	nav, _, ok := strings.Cut(page, "</nav>")
	if !ok || strings.Contains(nav, `class="today"`) {
		t.Fatalf("the reports are not above today:\n%s", nav)
	}
	for _, href := range []string{"plan.html", "handcheck/", "health.html", "roi.html", "mockups/", "journal/2026-12.html"} {
		if !strings.Contains(nav, `<a href="`+href+`"><span>`) {
			t.Errorf("no link to %s", href)
		}
	}
	if !strings.Contains(nav, "<b>1 of 2</b>") {
		t.Error("the plan's link does not count the increments done")
	}
	nav, _, _ = strings.Cut(front(t, Page{}), "</nav>")
	if strings.Contains(nav, "<a href=") {
		t.Errorf("links to pages that are not there:\n%s", nav)
	}
}

// The ROI figure is the newest week's that has one: a week that has just
// begun has no product pull request to divide by.
func TestRoiCost(t *testing.T) {
	r := buildRoi([]*RoiDay{
		roiDay(t, "2026-12-01", func(d *RoiDay) { d.PRs.Product = 2; d.Cost.Product = 3_000_000 }),
		roiDay(t, "2026-12-07", func(d *RoiDay) { d.Cost.Product = 1 }),
	})
	if c := r.Cost(); c == nil || c.Value != "1.5M" || c.Week != "30 Nov–6 Dec" {
		t.Errorf("cost: %+v", c)
	}
	if c := (&Roi{}).Cost(); c != nil {
		t.Errorf("cost of nothing: %+v", c)
	}
}

// The first increments not started come after the one in progress, named
// by the start of their scope.
func TestUpcoming(t *testing.T) {
	p := &Plan{Increments: []*Increment{
		{ID: "M1", Status: "done"}, {ID: "M2", Status: "in progress"},
		{ID: "M3", Status: "next", Scope: "Threads: `t`, `/thread` — sliced"},
		{ID: "M4", Status: "next", Scope: "Sync through `activity` — sliced"},
		{ID: "M5", Status: "next", Scope: "<b>plain</b>"},
	}}
	page := front(t, Page{Plan: p, Journal: &Journal{Now: p.Increments[1]}})
	_, next, ok := strings.Cut(page, `<div class="next">`)
	if !ok {
		t.Fatal("no list of what is next")
	}
	next, _, _ = strings.Cut(next, "</div>")
	for _, want := range []string{"M3</span> <span>Threads<", "M4</span> <span>Sync through <code>activity</code><", "M5</span> <span>&lt;b&gt;plain&lt;/b&gt;<"} {
		if !strings.Contains(next, want) {
			t.Errorf("no %q in %s", want, next)
		}
	}
	if strings.Contains(next, "M1<") || strings.Contains(next, "M2<") {
		t.Errorf("a done or current increment is listed: %s", next)
	}
	if got := len((&Plan{Increments: append(p.Increments, p.Increments[2:]...)}).Upcoming()); got != upcomingMax {
		t.Errorf("%d listed, want %d", got, upcomingMax)
	}
}

// A long scope is cut between words, never inside a code span; the real
// plan's names all fit the front page's card.
func TestShort(t *testing.T) {
	for _, c := range []struct{ scope, want string }{
		{"Threads: `t`, `/thread` — sliced", "Threads"},
		{"`pipe`; `send`; `login --qr`; the server panel's row for the server's section", "`pipe`; `send`; `login --qr`; the server panel's row for…"},
		{"a name of many words that ends in a long code span `one two three four`", "a name of many words that ends in a long code span…"},
		{strings.Repeat("é", 80), strings.Repeat("é", shortMax) + "…"},
		{"`" + strings.Repeat("x", 80) + "`", strings.Repeat("x", shortMax) + "…"},
	} {
		if got := (&Increment{Scope: c.scope}).Short(); got != c.want {
			t.Errorf("%q: %q, want %q", c.scope, got, c.want)
		}
	}
}

// The rows of a slice list are its own items alone: the list in a slice's
// details keeps its bullets and its sentences in one piece.
func TestStepsStyleNotNested(t *testing.T) {
	if page := front(t, Page{}); strings.Contains(page, ".steps li") || !strings.Contains(page, ".steps>li{") {
		t.Error("the .steps style reaches the lists inside its items")
	}
	// A state keeps its width: squeezed, its text ran past a phone's edge.
	if page := front(t, Page{}); !strings.Contains(page, ".steps .st{flex:none;") {
		t.Error("a slice's state can be squeezed")
	}
}

// Everything a day has is on the front page: folded, not dropped.
func TestFrontDayComplete(t *testing.T) {
	d := &Day{
		Date:      at("2026-12-02T00:00:00Z"),
		Merged:    []DayPR{{Num: 1, What: "one", Fix: true, Unplanned: true}},
		Opened:    []DayPR{{Num: 2, What: "two", Unplanned: true}},
		Reviews:   []PRReviews{{Num: 1, Lines: []string{"a finding"}}},
		Decisions: []Decision{{Text: "a decision"}},
		CI:        []*Workflow{{Name: "CodeQL", Runs: 1, Passed: 1}},
		Notes:     []*Note{{Title: "a note", File: "x.md"}},
		MaxNum:    1,
	}
	for name, j := range map[string]*Journal{"today": {Today: d}, "earlier": {Recent: []*Day{d}}} {
		page := front(t, Page{Journal: j})
		for _, want := range []string{"/pull/1\">#1</a> one", "/pull/2\">#2</a> two", "a finding", "a decision", "CodeQL</strong> 1 run: 1 passed", "<h3>a note</h3>", `href="journal/2026-12.html#2026-12-02"`} {
			if !strings.Contains(page, want) {
				t.Errorf("%s: no %q", name, want)
			}
		}
	}
}
