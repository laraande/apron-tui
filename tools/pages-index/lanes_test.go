package main

import (
	"os"
	"strings"
	"testing"
)

// lanePlan is a plan whose "Two lanes" section holds list. M1.1 is done,
// M2.1 is being built and M2.2 is planned.
func lanePlan(list string) string {
	return "## How\n### Two lanes\n\nAs in M2.1c, prose is not read.\n\n" + list + "\n\nNor is M9.9a here.\n\n" +
		"- a list that is no lane, M9.8a\n\n" +
		"## Increments\n| **M1.1** | x | y | done |\n| **M2.1** | x | y | in progress |\n| **M2.2** | x | y | next |\n" +
		"## Done\n### M1.1: x\n| **a** first | s | c | done | #1 |\n" +
		"## Now: M2.1, x\n| **a1** `one` | s | c | done | #2 |\n| **a2** two | s | c | in progress (m2/two) | |\n" +
		"| **b** three | s | c | next | |\n| **c** later | s | c | deferred | |\n" +
		"## Planned: M2.2, x\n| **M2.2a** <i>four</i> | s | c | in review | #3 |\n| **M2.2b** five | s | c | planned | |\n"
}

// laneHTML is what the front page shows of the lanes, in plain words: each
// tag is a space. Without lanes it is the start of the side column.
func laneHTML(t *testing.T, src string) string {
	t.Helper()
	p, err := ParsePlan(src)
	if err != nil {
		t.Fatal(err)
	}
	return laneText(t, p)
}

// laneText is laneHTML for a plan that is read already.
func laneText(t *testing.T, p *Plan) string {
	t.Helper()
	page := front(t, Page{Plan: p, Journal: &Journal{Now: current(p)}})
	_, s, ok := strings.Cut(page, `<section class="dev">`)
	if !ok {
		_, s, _ = strings.Cut(page, "<aside>")
	}
	s, _, _ = strings.Cut(s, "</section>")
	s, _, _ = strings.Cut(s, `<div class="next">`)
	var b strings.Builder
	in := false
	for _, r := range s {
		switch {
		case r == '<':
			in = true
			b.WriteByte(' ')
		case r == '>':
			in = false
		case !in:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// The front page shows each lane of "Two lanes": how many of its slices are
// done, those being built, the next one, and, folded, the rest. It says so
// where nothing is being built, and where nothing follows. A slice in no
// lane is named too, but not a done or a deferred one.
func TestLanes(t *testing.T) {
	for _, c := range []struct{ name, list, want string }{
		{"each state",
			"- **Files:** M1.1a, M2.1a1, M2.1a2,\n  M2.1b.\n  Then (the user, after M2.1c), **Append `embeds`**.\n" +
				"- **Input:** M2.2a.\n  Then **List**, the lane's next work: M2.2b. Then **Release**: a tag, in M4.x. Then **More**.",
			"In development Lane 1 of 2 Files 2 of 4 slices done M2.1a2 two in progress M2.1b three next 1 more Append embeds not sliced yet " +
				"Lane 2 of 2 Input 0 of 2 slices done M2.2a &lt;i&gt;four&lt;/i&gt; in review M2.2b five next 2 more Release not sliced yet More not sliced yet"},
		{"nothing follows, and one is being built after the next",
			"- **Files:** M1.1a, M2.1a1.\n- **Input:** M2.1a2, M2.1b, M2.2a, M2.2b",
			"In development Lane 1 of 2 Files 2 of 2 slices done Nothing in progress Next nothing dealt yet " +
				"Lane 2 of 2 Input 0 of 4 slices done M2.1a2 two in progress M2.2a &lt;i&gt;four&lt;/i&gt; in review M2.1b three next 1 more M2.2b five planned"},
		{"the last one is being built, a deferred one is not next, and work not sliced is next",
			"- **Files:** M2.1a2, M2.1c\n- **Input:** M2.1b, M2.2a, M2.2b\n- **Third:** **Notifications**",
			"In development Lane 1 of 3 Files 0 of 2 slices done M2.1a2 two in progress Next nothing dealt yet 1 more M2.1c later deferred " +
				"Lane 2 of 3 Input 0 of 3 slices done M2.2a &lt;i&gt;four&lt;/i&gt; in review M2.1b three next 1 more M2.2b five planned " +
				"Lane 3 of 3 Third Nothing in progress Notifications next"},
		{"a line that is not indented, a note in a note, and the row's next after the lane's",
			"- **Files:** M2.1a2,\nM2.2b, M2.1b.\n- **Input:** M2.2a (**Polish** waits (see M2.2b)).",
			"In development Lane 1 of 2 Files 0 of 3 slices done M2.1a2 two in progress M2.2b five next 1 more M2.1b three planned " +
				"Lane 2 of 2 Input 0 of 1 slices done M2.2a &lt;i&gt;four&lt;/i&gt; in review Next nothing dealt yet"},
		{"in no lane",
			"- **Files:** M2.1a2\n- **Input:** M2.2a",
			"In development Lane 1 of 2 Files 0 of 1 slices done M2.1a2 two in progress Next nothing dealt yet " +
				"Lane 2 of 2 Input 0 of 1 slices done M2.2a &lt;i&gt;four&lt;/i&gt; in review Next nothing dealt yet In no lane: M2.1b, M2.2b"},
		{"an empty lane",
			"- **Files:** M2.1a2, M2.1b, M2.2a, M2.2b\n- **Input:**",
			"In development Lane 1 of 2 Files 0 of 4 slices done M2.1a2 two in progress M2.2a &lt;i&gt;four&lt;/i&gt; in review M2.1b three next 1 more M2.2b five planned " +
				"Lane 2 of 2 Input Nothing in progress Next nothing dealt yet"},
	} {
		if got := laneHTML(t, lanePlan(c.list)); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
	// Without the section, the increment being built, as before.
	_, src, _ := strings.Cut(lanePlan(""), "## Increments")
	if got := laneHTML(t, "## Increments"+src); !strings.HasPrefix(got, "Now: M2.1 x a2 two in progress") {
		t.Errorf("no lanes: %s", got)
	}
}

// A lane that names a slice the plan doesn't have, a slice dealt twice, and
// a "Two lanes" section with no lane are warnings, on which TestRealPlan
// fails; the page still builds, with the slices it knows, each once.
func TestLaneWarnings(t *testing.T) {
	for _, c := range []struct{ name, list, warn, page string }{
		{"unknown", "- **Files:** M2.1a2, M2.1z9, M2.1b", `lane Files: the plan has no slice M2.1z9`, "0 of 2 slices done"},
		{"twice in a lane", "- **Files:** M2.1a2, M2.1b, M2.1a2", `lane Files: M2.1a2 is dealt twice`, "0 of 2 slices done"},
		{"in two lanes", "- **Files:** M2.1a2\n- **Input:** M2.1b, M2.1a2", `lane Input: M2.1a2 is dealt twice`, "Input 0 of 1 slices done"},
		{"not in full", "- **Files:** M2.1a2, b1, M2.1b", `lane Files: write the full id of b1`, "0 of 2 slices done"},
		{"no lane", "Files: M2.1a2", `"### Two lanes" has no lane`, "Now: M2.1"},
	} {
		src := lanePlan(c.list)
		p, err := ParsePlan(src)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], c.warn) {
			t.Errorf("%s: warnings %q, want one with %q", c.name, p.Warnings, c.warn)
		}
		if got := laneHTML(t, src); !strings.Contains(got, c.page) {
			t.Errorf("%s: no %q in %s", c.name, c.page, got)
		}
	}
}

// A slice's row on main changes only with a merge, so GitHub's pull requests
// say what is being built: an open one that names the slice at its title's
// end, also over a row that says planned; and a row still in review whose
// pull requests are all merged is done. A slice in progress may have parts
// to come, whatever is merged.
func TestLanesFromPullRequests(t *testing.T) {
	merged := at("2026-12-03T18:00:00Z")
	p, err := ParsePlan(lanePlan("- **Files:** M2.1a2, M2.1b, M2.2a\n- **Input:** M2.2b, **Notifications**"))
	if err != nil {
		t.Fatal(err)
	}
	p.Lanes[0].Items[0].PRs = []int{2}
	p.track([]ghPR{
		{Number: 2, Title: "feat(x): two (M2.1a2)", State: "closed", MergedAt: &merged},
		{Number: 3, Title: "feat(x): four (M2.2a)", State: "closed", MergedAt: &merged},
		{Number: 4, Title: "feat(x): three (M2.1b)", State: "open"},
		{Number: 5, Title: "feat(x): five (M2.2b)", State: "open", Draft: true},
		{Number: 6, Title: "docs(x): M2.1a2 (M2.1)", State: "open"},
		{Number: 7, Title: "feat(x): five (M2.2b)", State: "closed"},
		{Number: 8, Title: "feat(x): a stranger's (M2.2b)", State: "open", Fork: true},
	})
	page := front(t, Page{Plan: p})
	for _, want := range []string{
		`<h3>Files <small>1 of 3 slices done</small></h3>`,
		`<b>M2.1a2</b> two</span><span class="st now">in progress</span>`,
		`<b>M2.1b</b> three <a href="https://github.com/a/b/pull/4">#4</a></span><span class="st now">in review</span>`,
		`<b>M2.2b</b> five <a href="https://github.com/a/b/pull/5">#5</a></span><span class="st now">in progress</span>`,
		`<span>Notifications</span><span class="st later">next</span>`,
		`<span>Next</span><span class="st">nothing dealt yet</span>`, // the first lane
	} {
		if !strings.Contains(page, want) {
			t.Errorf("no %s", want)
		}
	}
	if strings.Contains(page, "<b>M2.2a</b>") {
		t.Error("a merged slice whose row still says in review is listed")
	}

	// A slice in no lane is not named once it is merged.
	p, err = ParsePlan(lanePlan("- **Files:** M2.1a2, M2.1b"))
	if err != nil {
		t.Fatal(err)
	}
	p.track([]ghPR{{Number: 3, State: "closed", MergedAt: &merged}})
	if page := front(t, Page{Plan: p}); !strings.Contains(page, "<p>In no lane: M2.2b</p>") {
		t.Error("the slices in no lane are not M2.2b alone")
	}
}

// The lanes are a band of their own over today and the side column, which
// then starts with the previews; a side column with only what is next, which
// a phone leaves out, is left out there whole, and one with neither is not
// drawn at all. Only a lane where something is being built has the orange
// edge.
func TestLanesBand(t *testing.T) {
	p, err := ParsePlan(lanePlan("- **Files:** M2.1a2\n- **Input:** M2.1b"))
	if err != nil {
		t.Fatal(err)
	}
	noLane := p.NoLane // M2.2a is started, so M2.2 is not next
	for _, c := range []struct {
		name     string
		previews []Preview
		noLane   []LaneItem
		want     string
	}{
		{"previews", []Preview{{Num: 7, Path: "x/"}}, nil, "<aside>\n<section>\n <h2>Previews</h2>"},
		{"only next", nil, nil, "<aside>\n<section class=\"next\">\n <div class=\"next\"><h2>Next</h2>"},
		{"previews, nothing next", []Preview{{Num: 7, Path: "x/"}}, noLane, "<aside>\n<section>\n <h2>Previews</h2>"},
		{"neither", nil, noLane, "<aside>\n</aside>"},
		{"one lane idle", nil, nil, "<div class=\"lane\">\n <p class=\"nth\">Lane 1 of 2</p>"},
		{"the other idle", nil, nil, "<div class=\"lane idle\">\n <p class=\"nth\">Lane 2 of 2</p>"},
	} {
		p.NoLane = c.noLane
		page := front(t, Page{Plan: p, Journal: &Journal{Now: current(p)}, Previews: c.previews})
		band, cols := strings.Index(page, `<section class="dev">`), strings.Index(page, `<div class="cols">`)
		if band < 0 || band > cols {
			t.Errorf("%s: the band is at %d, the columns at %d", c.name, band, cols)
		}
		if !strings.Contains(page, c.want) {
			t.Errorf("%s: no %q", c.name, c.want)
		}
		if strings.Contains(page, "<h2>Now") {
			t.Errorf("%s: the side column still has Now", c.name)
		}
	}
}

// What an open pull request says of its slice: a row that is done stays
// done, a part without a row counts for the slice, and of two pull requests
// the ready one counts, then the newer one.
func TestLanesOpenPullRequests(t *testing.T) {
	for _, c := range []struct {
		name string
		prs  []ghPR
		want string
	}{
		{"a follow-up of a done slice", []ghPR{{Number: 9, Title: "fix(x): one (M2.1a1)", State: "open"}}, "Files 1 of 2 slices done Nothing in progress M2.1b three next"},
		{"a part", []ghPR{{Number: 9, Title: "feat(x): three (M2.1b2)", State: "open"}}, "M2.1b three #9 in review"},
		{"ready before a draft", []ghPR{
			{Number: 9, Title: "a (M2.1b)", State: "open", Draft: true}, {Number: 8, Title: "b (M2.1b)", State: "open"},
			{Number: 7, Title: "c (M2.1b)", State: "open", Draft: true},
		}, "M2.1b three #8 in review"},
		{"the newer one", []ghPR{{Number: 9, Title: "a (M2.1b)", State: "open"}, {Number: 8, Title: "b (M2.1b)", State: "open"}}, "M2.1b three #9 in review"},
		{"in no lane", []ghPR{{Number: 9, Title: "a (M2.2b)", State: "open", Draft: true}}, "In no lane: M2.1a2 (in progress), M2.2a (in review), M2.2b (in progress, #9 )"},
	} {
		p, err := ParsePlan(lanePlan("- **Files:** M2.1a1, M2.1b"))
		if err != nil {
			t.Fatal(err)
		}
		p.track(c.prs)
		if got := laneText(t, p); !strings.Contains(got, c.want) {
			t.Errorf("%s: no %q in %s", c.name, c.want, got)
		}
	}
}

// An increment with a slice that the lanes show as started is not in the
// list of what is next, though its own Status says so.
func TestUpcomingWithLanes(t *testing.T) {
	p, err := ParsePlan(lanePlan("- **Files:** M2.1b, M2.2b"))
	if err != nil {
		t.Fatal(err)
	}
	p.NoLane = nil // M2.2a, in review
	if got := p.Upcoming(); len(got) != 1 || got[0].ID != "M2.2" {
		t.Errorf("before: %v, want M2.2", got)
	}
	p.track([]ghPR{{Number: 9, Title: "five (M2.2b)", State: "open", Draft: true}})
	if got := p.Upcoming(); len(got) != 0 {
		t.Errorf("with M2.2b being built: %v, want none", got)
	}
}

// The real plan's two lanes are on the front page, each with slices.
func TestRealLanes(t *testing.T) {
	src, err := os.ReadFile("../../docs/PLAN.md")
	if err != nil {
		t.Fatal(err)
	}
	if got := laneHTML(t, string(src)); strings.Count(got, " slices done ") != 2 {
		t.Errorf("want two lanes with slices: %s", got)
	}
}
