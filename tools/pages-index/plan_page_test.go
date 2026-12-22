package main

import (
	"strings"
	"testing"
)

// planPage draws the plan page of incs.
func planPage(t *testing.T, incs ...*Increment) string {
	t.Helper()
	out, err := render("plan", Page{Repo: "a/b", Plan: &Plan{Increments: incs}, Journal: &Journal{}})
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// The increment in progress comes first and open, then what is next in the
// plan's order, then the done ones, newest first.
func TestPlanPageOrder(t *testing.T) {
	page := planPage(t,
		&Increment{ID: "M1", Status: "done"}, &Increment{ID: "M2", Status: "done"}, &Increment{ID: "M3", Status: "in progress"},
		&Increment{ID: "M4", Status: "next"}, &Increment{ID: "M5", Status: "deferred"})
	last := -1
	for _, want := range []string{"<b>2 of 5</b> increments done", `class="today"`, ">M3<", "<h2>Next</h2>", ">M4<", ">M5<", ">deferred<", "<h2>Done</h2>", ">M2<", ">M1<"} {
		i := strings.Index(page, want)
		if i <= last {
			t.Errorf("%s at %d, not after %d", want, i, last)
		}
		last = i
	}
	// With nothing in progress there is no empty box.
	if page := planPage(t, &Increment{ID: "M1", Status: "done"}); strings.Contains(page, `class="today"`) || strings.Contains(page, "<h2>Next</h2>") {
		t.Error("an empty part is drawn")
	}
}

// An increment counts each of its pull requests once, whether its slice,
// its Done row or both name it.
func TestPRCount(t *testing.T) {
	inc := &Increment{PRs: []PR{{Num: 1}, {Num: 2}}, Slices: []*Slice{{PRs: []int{2, 3}}, {PRs: []int{3}}}}
	if got := inc.PRCount(); got != 3 {
		t.Errorf("got %d, want 3", got)
	}
}

// All an increment has is on the page: its scope in full, its slices with
// their code spans, links and details, and each pull request's own line,
// the ones outside the plan marked.
func TestPlanPageComplete(t *testing.T) {
	page := planPage(t, &Increment{
		ID: "M2", Status: "done", Scope: "Reactions: the `+` picker — sliced", Mockups: []string{"m2-x.html"},
		PRs:    []PR{{Num: 1, Inc: "M2a", What: "the `+` key"}, {Num: 2, Inc: "fix", What: "a fix", Unplanned: true}},
		Slices: []*Slice{{Letter: "a", Name: "`+` picker", Status: "done", Detail: "closes 5; brief", PRs: []int{1}, Mockups: []string{"m2a-y.html"}}},
	})
	for _, want := range []string{
		"Reactions: the <code>+</code> picker ·", "<code>+</code> picker</span>", `href="mockups/m2-x.html"`, `href="mockups/m2a-y.html"`,
		"<li>closes 5</li><li>brief</li>", `/pull/1">#1</a> <span class="id">M2a</span> the <code>+</code> key`,
		`/pull/2">#2</a> <span class="id">fix</span> a fix <span class="tag">not in the plan</span>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("no %q in\n%s", want, page[strings.Index(page, "<body>"):])
		}
	}
}
