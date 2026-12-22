package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The days come oldest first; a file that is not a day's numbers is left
// out.
func TestLoadRoi(t *testing.T) {
	site := t.TempDir()
	dir := filepath.Join(site, roiDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, src := range map[string]string{
		"2026-12-01.json": `{"date":"2026-12-01","prs":{"product":2}}`,
		"2026-12-03.json": `{"date":"2026-12-03","cost":{"tooling":5}}`,
		"2026-12-04.json": `{"date":"2026-12-01"}`,                   // another day's
		"2026-12-05.json": `{"date":"2026-12-05","prs":{"docs":-1}}`, // below zero
		"2026-12-06.json": `{"date":"2026-12-06","prs":{"docs":1.5}}`,
		"2026-12-07.json": `{"date":"2026-12-07","prs":{"docs":"1"}}`,
		"2026-12-08.json": `{`,
		"2026-13-01.json": `{"date":"2026-13-01"}`,
		"notes.json":      `{"date":"2026-12-02"}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(dir, "2026-12-01.json"), filepath.Join(dir, "2026-12-09.json")); err != nil {
		t.Fatal(err)
	}
	days, err := loadRoi(site)
	if err != nil {
		t.Fatal(err)
	}
	if len(days) != 2 || days[0].Date != "2026-12-01" || days[0].PRs.Product != 2 || days[1].Cost.Tooling != 5 || days[1].day.Day() != 3 {
		t.Fatalf("days %+v", days)
	}
	if days, err := loadRoi(t.TempDir()); err != nil || days != nil {
		t.Errorf("no data: %v %v", days, err)
	}
}

func roiDay(t *testing.T, date string, f func(d *RoiDay)) *RoiDay {
	t.Helper()
	d := &RoiDay{Date: date}
	var err error
	if d.day, err = time.Parse(time.DateOnly, date); err != nil {
		t.Fatal(err)
	}
	if f != nil {
		f(d)
	}
	return d
}

func cells(r *Roi) map[string][]string {
	out := map[string][]string{}
	for _, row := range r.Rows {
		for _, c := range row.Cells {
			text := c.Text
			if c.Miss {
				text += " miss"
			}
			out[row.Name] = append(out[row.Name], text)
		}
	}
	return out
}

// The weeks run Monday to Sunday, newest first; a week with no product
// pull request has nothing to divide by.
func TestBuildRoiWeeks(t *testing.T) {
	days := []*RoiDay{
		roiDay(t, "2026-11-29", func(d *RoiDay) { // a Sunday: the week before
			d.PRs = roiKinds{Tooling: 4}
			d.ToolingFixPRs = 1
			d.Cost = roiKinds{Tooling: 3_000_000, Docs: 1_000_000}
			d.Prompts = roiKinds{Tooling: 9}
			d.Chain.Chain = 2
		}),
		roiDay(t, "2026-11-30", func(d *RoiDay) { // a Monday
			d.PRs = roiKinds{Product: 10, Tooling: 5}
			d.Cost = roiKinds{Product: 90_000_000, Tooling: 30_000_000}
			d.Prompts = roiKinds{Product: 100, Tooling: 20}
			d.Chain.Green, d.Chain.Decision, d.Chain.Chain = 3, 1, 0
		}),
		roiDay(t, "2026-12-01", func(d *RoiDay) {
			d.PRs = roiKinds{Product: 4}
			d.Cost = roiKinds{Product: 20_000_000}
		}),
	}
	r := buildRoi(days)
	if r.Last != "2026-12-01" || len(r.Weeks) != 2 {
		t.Fatalf("roi %+v", r)
	}
	if w := r.Weeks[0]; w.Label != "30 Nov–6 Dec" || w.Days != 2 || w.sum.PRs.Product != 14 {
		t.Errorf("newest week %+v", w)
	}
	if w := r.Weeks[1]; w.Label != "23–29 Nov" || w.Days != 1 {
		t.Errorf("week before %+v", w)
	}
	want := map[string][]string{
		"Product PRs merged per day":   {"7.0", "0.0 miss"},
		"Cost units per product PR":    {"10.0M", "—"},
		"Tooling share of spend":       {"21%", "75% miss"},
		"Chain runs green":             {"3 of 4 (75%)", "0 of 2 (0%) miss"},
		"Chain-caused stops per run":   {"0.00", "1.00 miss"},
		"User prompts per product PR":  {"8.6", "—"},
		"Tooling PRs that fix tooling": {"0%", "25% miss"},
	}
	if got := cells(r); !reflect.DeepEqual(got, want) {
		t.Errorf("cells\n got %v\nwant %v", got, want)
	}
	if r.Rows[1].Target != "≤ 12M" || len(r.Rows) != len(roiMeasures) {
		t.Errorf("rows %+v", r.Rows)
	}
	if buildRoi(nil) != nil {
		t.Error("no days: a page")
	}
}

// A value misses its target as it is shown, rounded: 12.04M shows as
// 12.0M and meets "≤ 12M". With no chain run, there is no value to miss.
func TestRoiTargets(t *testing.T) {
	r := buildRoi([]*RoiDay{roiDay(t, "2026-12-07", func(d *RoiDay) {
		d.PRs = roiKinds{Product: 6, Tooling: 5}
		d.ToolingFixPRs = 1
		d.Cost = roiKinds{Product: 48_160_000, Tooling: 24_080_000}
		d.Prompts = roiKinds{Product: 90}
	})})
	want := map[string][]string{
		"Product PRs merged per day":   {"6.0"},
		"Cost units per product PR":    {"12.0M"},
		"Tooling share of spend":       {"33% miss"},
		"Chain runs green":             {"—"},
		"Chain-caused stops per run":   {"—"},
		"User prompts per product PR":  {"15.0"},
		"Tooling PRs that fix tooling": {"20%"},
	}
	if got := cells(r); !reflect.DeepEqual(got, want) {
		t.Errorf("cells\n got %v\nwant %v", got, want)
	}
	// Just over each line.
	r = buildRoi([]*RoiDay{roiDay(t, "2026-12-07", func(d *RoiDay) {
		d.PRs = roiKinds{Product: 5, Tooling: 4}
		d.ToolingFixPRs = 1
		d.Cost = roiKinds{Product: 62_000_000}
		d.Prompts = roiKinds{Product: 76}
		d.Chain.Green, d.Chain.Chain = 9, 3
	})})
	want = map[string][]string{
		"Product PRs merged per day":   {"5.0 miss"},
		"Cost units per product PR":    {"12.4M miss"},
		"Tooling share of spend":       {"0%"},
		"Chain runs green":             {"9 of 12 (75%)"},
		"Chain-caused stops per run":   {"0.25 miss"},
		"User prompts per product PR":  {"15.2 miss"},
		"Tooling PRs that fix tooling": {"25% miss"},
	}
	if got := cells(r); !reflect.DeepEqual(got, want) {
		t.Errorf("cells\n got %v\nwant %v", got, want)
	}
}

// The scorecard keeps the last roiWeeks weeks, skipping a week without
// numbers.
func TestRoiWeeksLimit(t *testing.T) {
	var days []*RoiDay
	start := time.Date(2026, 9, 7, 0, 0, 0, 0, time.UTC) // a Monday
	for i := range 12 {
		if i == 10 {
			continue
		}
		days = append(days, roiDay(t, start.AddDate(0, 0, 7*i).Format(time.DateOnly), nil))
	}
	r := buildRoi(days)
	if len(r.Weeks) != roiWeeks-1 || r.Weeks[0].Label != "23–29 Nov" || r.Weeks[1].Label != "9–15 Nov" {
		t.Errorf("%d weeks: %+v", len(r.Weeks), r.Weeks)
	}
}

func TestRoiCharts(t *testing.T) {
	days := []*RoiDay{
		roiDay(t, "2026-11-01", func(d *RoiDay) { d.PRs.Product = 99 }), // before the 28 days
		roiDay(t, "2026-12-01", func(d *RoiDay) {
			d.PRs = roiKinds{Product: 2, Tooling: 1, Docs: 1}
			d.Cost = roiKinds{Product: 1_500_000}
		}),
		roiDay(t, "2026-12-03", func(d *RoiDay) {
			d.PRs = roiKinds{Product: 1}
			d.Chain.Green, d.Chain.Chain = 1, 1
		}),
	}
	c := roiCharts(days)
	if len(c) != 3 {
		t.Fatalf("%d charts", len(c))
	}
	prs := c[0]
	if prs.Max != "4 PRs" || len(prs.Bars) != 2 || len(prs.Ticks) != 4 {
		t.Fatalf("prs chart %+v", prs)
	}
	// The 3rd is the last of the 28 slots of 20 units, the 1st two before.
	b := prs.Bars[0]
	if b.X != 503 || b.W != 14 || b.Title != "Tue 1 Dec: 2 product, 1 tooling, 1 docs" {
		t.Errorf("bar %+v", b)
	}
	if want := []Seg{{68, 52, "roi-product"}, {42, 26, "roi-tooling"}, {16, 26, "roi-docs"}}; !reflect.DeepEqual(b.Segs, want) {
		t.Errorf("segments %+v", b.Segs)
	}
	if prs.Bars[1].X != 543 || prs.Ticks[3] != (Tick{483, "30 Nov"}) {
		t.Errorf("last bar %+v, ticks %+v", prs.Bars[1], prs.Ticks)
	}
	if cost := c[1]; cost.Max != "1.5M" || cost.Bars[1].Title != "Thu 3 Dec: 0.0M product, 0.0M tooling, 0.0M docs" || cost.Bars[1].Segs != nil {
		t.Errorf("cost chart %+v", cost)
	}
	if ch := c[2]; ch.Max != "2 runs" || ch.Bars[0].Segs != nil || len(ch.Bars[1].Segs) != 2 || ch.Legend[2] != [2]string{"roi-chain", "stopped by the chain"} {
		t.Errorf("chain chart %+v", ch)
	}
}

// The page draws the table with its misses marked, the charts and the
// rules; its numbers are the site's, so nothing in it is unescaped.
func TestRoiPage(t *testing.T) {
	site := t.TempDir()
	if err := os.CopyFS(site, os.DirFS("testdata/site")); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"-site", site, "-plan", "testdata/plan.md", "-repo", "a/b"}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(site, "roi.html"))
	if err != nil {
		t.Fatal(err)
	}
	page := string(b)
	for _, want := range []string{
		`<span aria-current="page">Tooling ROI</span>`,
		`<th class="n">30 Nov–6 Dec<br><small>3 days</small></th><th class="n">23–29 Nov<br><small>1 day</small></th>`,
		`<tr><td>Chain runs green</td><td class="n">≥ 50%</td><td class="n miss">4 of 9 (44%)</td><td class="n miss">0 of 1 (0%)</td></tr>`,
		`<tr><td>Cost units per product PR</td><td class="n">≤ 12M</td><td class="n">9.4M</td><td class="n">—</td></tr>`,
		`<title>Thu 3 Dec: 7 product, 0 tooling, 2 docs</title>`,
		`class="roi-product"`, `How it is measured`, `make roi`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("roi.html lacks %s", want)
		}
	}
	idx, err := os.ReadFile(filepath.Join(site, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(idx), `<a href="roi.html"><span>Tooling ROI</span><b>9.4M</b><small>cost units per product PR, 30 Nov–6 Dec</small></a>`) {
		t.Error("the journal does not link the page")
	}
	// A preview has no page of its own and no link.
	if err := run([]string{"-site", site, "-plan", "testdata/plan.md", "-repo", "a/b", "-preview", "7"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(site, "pr-preview", "pr-7", "roi.html")); !os.IsNotExist(err) {
		t.Errorf("a preview's roi.html: %v", err)
	}
	pv, err := os.ReadFile(filepath.Join(site, "pr-preview", "pr-7", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(pv), "roi.html") {
		t.Error("a preview links the page")
	}
}

// Without numbers, main's build leaves no page behind.
func TestNoRoiRemovesPage(t *testing.T) {
	site := t.TempDir()
	if err := os.WriteFile(filepath.Join(site, "roi.html"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"-site", site, "-plan", "testdata/plan.md", "-repo", "a/b"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(site, "roi.html")); !os.IsNotExist(err) {
		t.Errorf("roi.html is still on the site (%v)", err)
	}
	b, err := os.ReadFile(filepath.Join(site, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "roi.html") {
		t.Error("the journal links a page that is not there")
	}
}
