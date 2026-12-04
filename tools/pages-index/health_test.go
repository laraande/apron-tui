package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// main's reviews must parse: a review that does not is left out of the
// site with only a warning.
func TestRealReviews(t *testing.T) {
	entries, err := os.ReadDir("../../docs/health")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range entries {
		if e.Name() == "README.md" || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		b, err := os.ReadFile(filepath.Join("../../docs/health", e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		r, err := parseReview(e.Name(), string(b))
		if err != nil {
			t.Errorf("%s: %v", e.Name(), err)
			continue
		}
		if len(r.Recs) == 0 {
			t.Errorf("%s: no recommendations", e.Name())
		}
		for i, rc := range r.Recs {
			if rc.Num != i+1 {
				t.Errorf("%s: recommendation %d is numbered %d", e.Name(), i+1, rc.Num)
			}
		}
		n++
	}
	if n == 0 {
		t.Error("no review in docs/health")
	}
}

func TestParseReview(t *testing.T) {
	b, err := os.ReadFile("testdata/health/2026-12-04-m2.2.md")
	if err != nil {
		t.Fatal(err)
	}
	r, err := parseReview("2026-12-04-m2.2.md", string(b))
	if err != nil {
		t.Fatal(err)
	}
	if r.Name != "2026-12-04-m2.2" || r.Title != "Repo health review: 2026-12-04, during M2.2" || len(r.About) != 2 || r.About[0].Label != "Commit" {
		t.Errorf("head: %+v", r)
	}
	if got := []string{r.Sections[0].Heading, r.Sections[1].Heading, r.Sections[2].Heading, r.Sections[3].Heading}; !reflect.DeepEqual(got, []string{"Numbers", "Verdict", "Recommendations", "Not worth doing"}) || !r.Sections[2].Recs {
		t.Errorf("sections %v", got)
	}
	tb := r.Sections[0].Blocks[0].Table
	if tb == nil || !reflect.DeepEqual(tb.Right, []bool{false, true}) || len(tb.Rows) != 2 {
		t.Errorf("table %+v", tb)
	}
	if r.Open != 1 || r.Accepted != 1 || r.Ignored != 1 || len(r.Recs) != 3 {
		t.Fatalf("counts %d/%d/%d of %d", r.Open, r.Accepted, r.Ignored, len(r.Recs))
	}
	rc := r.Recs[0]
	if rc.Num != 1 || rc.State != "open" || len(rc.Fields) != 3 || rc.Fields[1].Text != "`tailWith` and `loginWith` lose most of their complexity." {
		t.Errorf("rec 1 %+v", rc)
	}
	if r.Recs[1].State != "ignored" || r.Recs[1].Note != "the goldens make it cheap later" {
		t.Errorf("rec 2 %+v", r.Recs[1])
	}
	if r.Recs[2].State != "accepted" || r.Recs[2].Note != `BACKLOG.md "Room events"` {
		t.Errorf("rec 3 %+v", r.Recs[2])
	}
}

func TestParseReviewErrors(t *testing.T) {
	const ok = "# T\n\n## Recommendations\n\n### 1. A\n\n- **What:** x\n- **Decision:** open\n"
	if _, err := parseReview("2026-12-04-m2.md", ok); err != nil {
		t.Fatalf("the base case: %v", err)
	}
	for name, c := range map[string]struct{ file, src string }{
		"name":          {"review.md", ok},
		"upper case":    {"2026-12-04-M2.md", ok},
		"bad date":      {"2026-13-04-m2.md", ok},
		"no title":      {"2026-12-04-m2.md", "T\n"},
		"empty title":   {"2026-12-04-m2.md", "#  \n"},
		"text first":    {"2026-12-04-m2.md", "# T\n\nWords.\n"},
		"h4":            {"2026-12-04-m2.md", "# T\n\n## A\n\n#### B\n"},
		"stray h3":      {"2026-12-04-m2.md", "# T\n\n## A\n\n### 1. B\n"},
		"h3 no number":  {"2026-12-04-m2.md", "# T\n\n## Recommendations\n\n### B\n"},
		"no decision":   {"2026-12-04-m2.md", "# T\n\n## Recommendations\n\n### 1. A\n\n- **What:** x\n"},
		"bad decision":  {"2026-12-04-m2.md", "# T\n\n## Recommendations\n\n### 1. A\n\n- **Decision:** maybe\n"},
		"prose in rec":  {"2026-12-04-m2.md", "# T\n\n## Recommendations\n\n### 1. A\n\nWords.\n"},
		"unlabeled":     {"2026-12-04-m2.md", "# T\n\n## Recommendations\n\n### 1. A\n\n- x\n- **Decision:** open\n"},
		"no separator":  {"2026-12-04-m2.md", "# T\n\n## A\n\n| a | b |\n| c | d |\n"},
		"short row":     {"2026-12-04-m2.md", "# T\n\n## A\n\n| a | b |\n|---|---|\n| c |\n"},
		"separator off": {"2026-12-04-m2.md", "# T\n\n## A\n\n| a | b |\n|---|\n"},
		"too long":      {"2026-12-04-m2.md", "# T\n\n## A\n\n" + strings.Repeat("x", maxReview)},
	} {
		if _, err := parseReview(c.file, c.src); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// A review that does not parse is left out; the others stay, newest first.
func TestLoadReviews(t *testing.T) {
	dir := t.TempDir()
	for name, src := range map[string]string{
		"2026-12-01-m1.md": "# Old\n",
		"2026-12-04-m2.md": "# New\n",
		"2026-12-03-m2.md": "not a review\n",
		"README.md":        "# Not a review\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rs, err := loadReviews(dir)
	if err != nil || len(rs) != 2 || rs[0].Title != "New" || rs[1].Title != "Old" {
		t.Fatalf("%v %v", rs, err)
	}
	if rs, err := loadReviews(filepath.Join(dir, "none")); err != nil || rs != nil {
		t.Errorf("missing dir: %v %v", rs, err)
	}
	if rs, err := loadReviews(""); err != nil || rs != nil {
		t.Errorf("no dir: %v %v", rs, err)
	}
}

func snapshotFile(t *testing.T, dir, day string, s Snapshot) {
	t.Helper()
	s.Date = day
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, day+".json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// The trend keeps the last trendDays days, oldest first, and leaves out a
// file that is not a day's numbers.
func TestLoadSnapshots(t *testing.T) {
	site := t.TempDir()
	dir := filepath.Join(site, healthDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	for i := range trendDays + 3 {
		snapshotFile(t, dir, start.AddDate(0, 0, i).Format(time.DateOnly), Snapshot{Commit: "0123456", Funcs: i})
	}
	if err := os.WriteFile(filepath.Join(dir, "2026-12-30.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, src := range map[string]string{
		"2026-12-31.json": `{"date":"2026-12-01","commit":"0123456"}`, // another day's
		"2026-12-29.json": `{"date":"2026-12-29","commit":"<b>"}`,
		"2026-12-28.json": `{"date":"2026-12-28"}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	days, err := loadSnapshots(site)
	if err != nil {
		t.Fatal(err)
	}
	if len(days) != trendDays || days[0].Funcs != 3 || days[len(days)-1].Funcs != trendDays+2 {
		t.Errorf("%d days, %d to %d", len(days), days[0].Funcs, days[len(days)-1].Funcs)
	}
	if days, err := loadSnapshots(t.TempDir()); err != nil || days != nil {
		t.Errorf("no data: %v %v", days, err)
	}
}

func day(t *testing.T, d string, s Snapshot) *Snapshot {
	t.Helper()
	var err error
	s.Date = d
	if s.day, err = time.Parse(time.DateOnly, d); err != nil {
		t.Fatal(err)
	}
	return &s
}

// "Since" lists only what crossed a line: a function new over 40 (by
// package and name, not its line) and a clone group of new files (not
// moved lines).
func TestBuildHealthChanges(t *testing.T) {
	prev := day(t, "2026-12-03", Snapshot{
		Lines:  map[string]int{"production": 100},
		Clones: [][]string{{"a.go:1,4", "b.go:9,12"}},
		Hot:    []HotFunc{{54, "main", "tailWith", "tail.go:89"}},
	})
	last := day(t, "2026-12-04", Snapshot{
		Lines:  map[string]int{"production": 130},
		Clones: [][]string{{"a.go:3,6", "b.go:11,14"}, {"c.go:1,2", "d.go:1,2"}},
		Hot:    []HotFunc{{70, "main", "(*pageSignIn).wait", "signin.go:642"}, {56, "main", "tailWith", "tail.go:95"}},
	})
	rv := &Review{Name: "2026-12-04-m2.2", Recs: []Rec{
		{Num: 1, State: "ignored", Raw: "`pageSignIn.wait`"},
		{Num: 3, State: "open", Raw: "the loop in `pageSignIn.wait` and `tailWith`"},
	}}
	h := buildHealth([]*Snapshot{prev, last}, []*Review{rv})
	if len(h.Changes) != 2 || h.Changes[0].Func == nil || h.Changes[0].Func.Func != "(*pageSignIn).wait" || !reflect.DeepEqual(h.Changes[1].Clone, []string{"c.go:1,2", "d.go:1,2"}) {
		t.Fatalf("changes %+v", h.Changes)
	}
	if h.Hot[0].Rec != 3 || h.Hot[0].Review != rv.Name || h.Hot[1].Rec != 3 {
		t.Errorf("hot %+v", h.Hot)
	}
	if h.Since != "3 Dec" || h.First != "3 Dec" || h.Tiles[0].Delta != "+30" || h.Tiles[0].Worse || h.Tiles[2].Delta != "+1" || !h.Tiles[2].Worse {
		t.Errorf("tiles %+v", h.Tiles)
	}
	if h.Types[0].Lines != 130 || h.Types[0].Delta != "+30" || h.Types[1].Delta != "±0" {
		t.Errorf("types %+v", h.Types[:2])
	}

	// One day: no "since", no deltas.
	h = buildHealth([]*Snapshot{last}, nil)
	if h.Since != "" || h.Changes != nil || h.Tiles[0].Delta != "" || h.Tiles[0].Points != "" || h.Types[0].Delta != "" {
		t.Errorf("one day %+v", h)
	}
	// Reviews only: the page, without numbers.
	if h := buildHealth(nil, []*Review{{Open: 2}}); h == nil || h.Latest != nil || h.Open != 2 {
		t.Errorf("reviews only %+v", h)
	}
	if buildHealth(nil, nil) != nil {
		t.Error("nothing: a page")
	}
}

func TestNumbers(t *testing.T) {
	for _, c := range []struct {
		d    float64
		dec  bool
		want string
	}{{1507, false, "+1,507"}, {-3, false, "−3"}, {0, false, "±0"}, {0.4, false, "±0"}, {0.08, true, "+0.08"}, {-0.001, true, "±0.00"}, {-1234567, false, "−1,234,567"}} {
		if got := signed(c.d, c.dec); got != c.want {
			t.Errorf("signed(%v, %v) = %q, want %q", c.d, c.dec, got, c.want)
		}
	}
	if got := thousands(-1234); got != "-1,234" {
		t.Errorf("thousands(-1234) = %q", got)
	}
	if got := sparkline([]float64{5, 5}); got != "0.0,17.0 160.0,17.0" {
		t.Errorf("flat %q", got)
	}
	if got := sparkline([]float64{0, 10, 5}); got != "0.0,30.0 80.0,4.0 160.0,17.0" {
		t.Errorf("sparkline %q", got)
	}
}

// Whatever a review says, its page has no markup it did not escape.
func FuzzParseReview(f *testing.F) {
	b, err := os.ReadFile("testdata/health/2026-12-04-m2.2.md")
	if err != nil {
		f.Fatal(err)
	}
	f.Add(string(b))
	f.Add("# <script>x\n\n## Recommendations\n\n### 1. <script>\n\n- **<script>:** <script>\n- **Decision:** ignored: <script>\n")
	f.Fuzz(func(t *testing.T, src string) {
		r, err := parseReview("2026-12-04-m2.md", src)
		if err != nil {
			return
		}
		for _, page := range []string{"review", "health"} {
			out, err := render(page, Page{Repo: "a/b", Review: r, Health: buildHealth(nil, []*Review{r})})
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(strings.ToLower(string(out)), "<script") {
				t.Fatalf("%s: unescaped markup in %q", page, out)
			}
		}
	})
}

// A day's numbers come from the site's branch: their strings are escaped.
func TestHealthEscapes(t *testing.T) {
	s := day(t, "2026-12-04", Snapshot{
		Commit: "0123456789abcdef",
		Lines:  map[string]int{},
		Clones: [][]string{{"<script>.go:1,2"}},
		Hot:    []HotFunc{{41, "<script>", "<script>", "<script>"}},
	})
	prev := day(t, "2026-12-03", Snapshot{Lines: map[string]int{}})
	out, err := render("health", Page{Repo: "a/b", Health: buildHealth([]*Snapshot{prev, s}, nil)})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "<script") {
		t.Fatalf("unescaped markup in %s", out)
	}
}

// With no numbers and no reviews, main's build leaves no health page
// behind that links to review pages it removed.
func TestNoHealthRemovesPage(t *testing.T) {
	site := t.TempDir()
	for _, f := range []string{"health.html", "health/2026-12-04-m2.html"} {
		p := filepath.Join(site, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := run([]string{"-site", site, "-plan", "testdata/plan.md", "-repo", "a/b", "-health", t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"health.html", "health"} {
		if _, err := os.Stat(filepath.Join(site, f)); !os.IsNotExist(err) {
			t.Errorf("%s is still on the site (%v)", f, err)
		}
	}
}
