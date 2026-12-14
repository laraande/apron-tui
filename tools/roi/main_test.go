package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func runTestdata(t *testing.T, zone string, extra ...string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "roi")
	args := append([]string{
		"-projects", "testdata/projects", "-match", "apron-tui", "-runs", "testdata/runs",
		"-prs", "testdata/prs.json", "-kinds", "testdata/kinds.json",
		"-since", "2026-12-10", "-until", "2026-12-12", "-zone", zone, "-out", out,
	}, extra...)
	if err := run(args, time.Now()); err != nil {
		t.Fatal(err)
	}
	return out
}

func readDay(t *testing.T, dir, date string) Day {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, date+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var d Day
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestRun(t *testing.T) {
	out := runTestdata(t, "America/Los_Angeles")
	entries, err := os.ReadDir(out)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if want := []string{"2026-12-10.json", "2026-12-11.json", "2026-12-12.json"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("files %v, want %v", names, want)
	}
	want := map[string]Day{
		// #1 merged at noon, #2 at 21:00 (05:00 UTC the next day); s1 and
		// s2 (22:00, 06:00 UTC the next day) started.
		"2026-12-10": {
			Date: "2026-12-10", PRs: ByKind{Product: 1, Tooling: 1}, ToolingFixPRs: 1,
			Lines:    Lines{ProductCode: 110, ProductTest: 205, Tooling: 45, Docs: 2},
			Cost:     ByKind{Product: 3901, Tooling: 10},
			Prompts:  ByKind{Product: 2, Tooling: 1},
			Sessions: ByKind{Product: 1, Tooling: 1},
			Chain:    Outcomes{Green: 1, Decision: 1},
		},
		"2026-12-11": {Date: "2026-12-11", PRs: ByKind{Docs: 1}, Lines: Lines{Tooling: 1, Docs: 20}, Chain: Outcomes{Chain: 1}},
		// #5 is product by its title, #6 tooling; #7 merged after the range.
		"2026-12-12": {Date: "2026-12-12", PRs: ByKind{Product: 1, Tooling: 1}, Lines: Lines{ProductCode: 2, Tooling: 100}, Chain: Outcomes{Chain: 1}},
	}
	for date, w := range want {
		if got := readDay(t, out, date); !reflect.DeepEqual(got, w) {
			t.Errorf("%s:\n got %+v\nwant %+v", date, got, w)
		}
	}
}

// The days are the zone's: in UTC, #2 and s2 move to the next day.
func TestRunZone(t *testing.T) {
	out := runTestdata(t, "UTC")
	d10, d11 := readDay(t, out, "2026-12-10"), readDay(t, out, "2026-12-11")
	if d10.PRs != (ByKind{Product: 1}) || d10.Sessions != (ByKind{Product: 1}) {
		t.Errorf("10th: %+v", d10)
	}
	if d11.PRs != (ByKind{Tooling: 1, Docs: 1}) || d11.Sessions != (ByKind{Tooling: 1}) || d11.Cost != (ByKind{Tooling: 10}) || d11.ToolingFixPRs != 1 {
		t.Errorf("11th: %+v", d11)
	}
}

// The files are published: they hold the date and numbers, never any
// text from the inputs (titles, branch names, prompts, paths).
func TestNoStrings(t *testing.T) {
	out := runTestdata(t, "America/Los_Angeles")
	entries, err := os.ReadDir(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(out, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		var v map[string]any
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatal(err)
		}
		if v["date"] != e.Name()[:10] {
			t.Errorf("%s: date %v", e.Name(), v["date"])
		}
		delete(v, "date")
		walk(t, e.Name(), v)
	}
}

func walk(t *testing.T, at string, v any) {
	switch x := v.(type) {
	case map[string]any:
		for k, y := range x {
			walk(t, at+"."+k, y)
		}
	case []any:
		for i, y := range x {
			walk(t, fmt.Sprintf("%s[%d]", at, i), y)
		}
	case float64:
	default:
		t.Errorf("%s: %T %v: only numbers may be published", at, v, v)
	}
}

// A day with no data still gets its file, of zeros; -until defaults to
// today in the zone.
func TestRunEmptyDays(t *testing.T) {
	out := filepath.Join(t.TempDir(), "roi")
	now := time.Date(2026, 12, 21, 3, 0, 0, 0, time.UTC) // the 20th in Los Angeles
	err := run([]string{"-projects", "testdata/projects", "-match", "nothing", "-runs", "testdata/runs",
		"-prs", "testdata/prs.json", "-kinds", "testdata/kinds.json", "-since", "2026-12-19",
		"-zone", "America/Los_Angeles", "-out", out}, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"2026-12-19", "2026-12-20"} {
		if got := readDay(t, out, d); !reflect.DeepEqual(got, Day{Date: d}) {
			t.Errorf("%s: %+v", d, got)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "2026-12-21.json")); !os.IsNotExist(err) {
		t.Errorf("a day after today: %v", err)
	}
}

func TestRunErrors(t *testing.T) {
	base := map[string]string{
		"-projects": "testdata/projects", "-match": "apron-tui", "-runs": "testdata/runs",
		"-prs": "testdata/prs.json", "-kinds": "testdata/kinds.json", "-since": "2026-12-10",
		"-until": "2026-12-12", "-zone": "UTC", "-out": t.TempDir(),
	}
	args := func(change map[string]string) []string {
		var a []string
		for k, v := range base {
			if c, ok := change[k]; ok {
				v = c
			}
			if v != "" {
				a = append(a, k, v)
			}
		}
		return a
	}
	if err := run(args(nil), time.Now()); err != nil {
		t.Fatalf("the base case: %v", err)
	}
	for name, change := range map[string]map[string]string{
		"no -projects":      {"-projects": ""},
		"no -match":         {"-match": ""},
		"no -out":           {"-out": ""},
		"bad -since":        {"-since": "12/10/2026"},
		"bad -until":        {"-until": "2026-13-01"},
		"until before":      {"-until": "2026-12-09"},
		"too many days":     {"-since": "2020-01-01"},
		"bad -zone":         {"-zone": "Nowhere/Here"},
		"missing -prs":      {"-prs": "testdata/none.json"},
		"bad -prs":          {"-prs": "testdata/kinds.json"},
		"missing -kinds":    {"-kinds": "testdata/none.json"},
		"missing -runs":     {"-runs": "testdata/none"},
		"missing -projects": {"-projects": "testdata/none"},
	} {
		if err := run(args(change), time.Now()); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if err := run(append(args(nil), "stray"), time.Now()); err == nil {
		t.Error("an argument: no error")
	}
}

func TestRunWarnsOfCutFileLists(t *testing.T) {
	// gh pr list gives at most 100 of a pull request's files; one that
	// lists fewer than changedFiles is counted on what it lists, and said.
	dir := t.TempDir()
	prs := `[{"number":7,"title":"feat(ui): big","mergedAt":"2026-12-10T20:00:00Z","headRefName":"m2/big",
	  "changedFiles":150,"files":[{"path":"internal/ui/a.go","additions":1,"deletions":0}]},
	 {"number":8,"title":"docs: small","mergedAt":"2026-12-10T20:00:00Z","headRefName":"docs/small",
	  "changedFiles":1,"files":[{"path":"README.md","additions":1,"deletions":0}]},
	 {"number":9,"title":"docs: old","mergedAt":"2026-12-10T20:00:00Z","headRefName":"docs/old",
	  "files":[{"path":"README.md","additions":1,"deletions":0}]}]`
	if err := os.WriteFile(filepath.Join(dir, "prs.json"), []byte(prs), 0o600); err != nil {
		t.Fatal(err)
	}
	var buf strings.Builder
	old := warnings
	warnings = &buf
	t.Cleanup(func() { warnings = old })
	err := run([]string{"-projects", "testdata/projects", "-match", "apron-tui", "-runs", "testdata/runs",
		"-prs", filepath.Join(dir, "prs.json"), "-kinds", "testdata/kinds.json",
		"-since", "2026-12-10", "-until", "2026-12-10", "-zone", "UTC", "-out", filepath.Join(dir, "roi")}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if want := "roi: pull request #7 lists 1 of its 150 files; its kind and lines count only those\n"; buf.String() != want {
		t.Errorf("warnings %q, want %q", buf.String(), want)
	}
}

// runCut runs the tool on one day of prs (gh pr list's JSON), with -files
// dir when dir is not empty, and gives that day and the warnings.
func runCut(t *testing.T, prs, dir string) (Day, string, error) {
	t.Helper()
	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "prs.json"), []byte(prs), 0o600); err != nil {
		t.Fatal(err)
	}
	var buf strings.Builder
	old := warnings
	warnings = &buf
	t.Cleanup(func() { warnings = old })
	args := []string{"-projects", "testdata/projects", "-match", "apron-tui", "-runs", "testdata/runs",
		"-prs", filepath.Join(tmp, "prs.json"), "-kinds", "testdata/kinds.json",
		"-since", "2026-12-10", "-until", "2026-12-10", "-zone", "UTC", "-out", filepath.Join(tmp, "roi")}
	if dir != "" {
		args = append(args, "-files", dir)
	}
	if err := run(args, time.Now()); err != nil {
		return Day{}, buf.String(), err
	}
	return readDay(t, filepath.Join(tmp, "roi"), "2026-12-10"), buf.String(), nil
}

// writeFiles writes dir/<name> with body and gives dir.
func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// cutPR is a pull request (#7) that lists 1 of its 3 files, a product one,
// with a title that names no kind.
const cutPR = `[{"number":7,"title":"chore: big","mergedAt":"2026-12-10T20:00:00Z","headRefName":"m2/big",
  "changedFiles":3,"files":[{"path":"internal/ui/a.go","additions":1,"deletions":0}]}]`

func TestRunReadsWholeFileLists(t *testing.T) {
	// A pull request that lists fewer files than changedFiles is counted on
	// its whole list from -files (gh api --paginate, one JSON array a page),
	// which decides its kind: here its tooling lines outweigh its product.
	dir := writeFiles(t, map[string]string{"7.json": `[{"filename":"internal/ui/a.go","additions":1,"deletions":0,"status":"modified"},
	  {"filename":"tools/x.go","additions":20,"deletions":5,"status":"added"}]
	[{"filename":"README.md","additions":2,"deletions":1,"status":"modified"}]`})
	d, warned, err := runCut(t, cutPR, dir)
	if err != nil {
		t.Fatal(err)
	}
	if warned != "" {
		t.Errorf("warnings %q, want none", warned)
	}
	if want := (Lines{ProductCode: 1, Tooling: 25, Docs: 3}); d.Lines != want {
		t.Errorf("lines %+v, want %+v", d.Lines, want)
	}
	if want := (ByKind{Tooling: 1}); d.PRs != want {
		t.Errorf("prs %+v, want %+v", d.PRs, want)
	}
}

func TestRunWarnsOfShortWholeLists(t *testing.T) {
	// A whole list that still has fewer files than changedFiles (GitHub
	// gives at most 3000) is counted, and said; without a file for the pull
	// request, gh's list is counted, and said, as before.
	for name, files := range map[string]map[string]string{
		"short": {"7.json": `[{"filename":"internal/ui/a.go","additions":1,"deletions":0},
		  {"filename":"internal/ui/b.go","additions":4,"deletions":0}]`},
		"missing": {"8.json": `[]`},
	} {
		d, warned, err := runCut(t, cutPR, writeFiles(t, files))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		n, lines := 2, 5
		if name == "missing" {
			n, lines = 1, 1
		}
		want := fmt.Sprintf("roi: pull request #7 lists %d of its 3 files; its kind and lines count only those\n", n)
		if warned != want {
			t.Errorf("%s: warnings %q, want %q", name, warned, want)
		}
		if d.Lines.ProductCode != lines {
			t.Errorf("%s: product lines %d, want %d", name, d.Lines.ProductCode, lines)
		}
	}
}

func TestRunKeepsWholeGhLists(t *testing.T) {
	// A pull request gh lists whole is counted on gh's list: a file for it
	// in -files is not read, broken or not.
	prs := `[{"number":7,"title":"feat(ui): small","mergedAt":"2026-12-10T20:00:00Z","headRefName":"m2/small",
	  "changedFiles":1,"files":[{"path":"internal/ui/a.go","additions":1,"deletions":0}]}]`
	d, warned, err := runCut(t, prs, writeFiles(t, map[string]string{"7.json": `not json`}))
	if err != nil {
		t.Fatal(err)
	}
	if warned != "" || d.Lines != (Lines{ProductCode: 1}) {
		t.Errorf("warnings %q, lines %+v", warned, d.Lines)
	}
}

func TestRunKeepsLongerGhList(t *testing.T) {
	// A whole list no longer than gh's (an empty page, or one fetched after
	// a push dropped files) never replaces it: gh's list is counted, and
	// the cut is said.
	gh := `[{"number":7,"title":"chore: big","mergedAt":"2026-12-10T20:00:00Z","headRefName":"m2/big",
	  "changedFiles":3,"files":[{"path":"internal/ui/a.go","additions":1,"deletions":0},
	  {"path":"internal/ui/b.go","additions":4,"deletions":0}]}]`
	for name, body := range map[string]string{
		"empty page": `[]`,
		"shorter":    `[{"filename":"internal/ui/a.go","additions":1,"deletions":0}]`,
		"as long":    `[{"filename":"tools/x.go","additions":9,"deletions":0},{"filename":"tools/y.go","additions":9,"deletions":0}]`,
	} {
		d, warned, err := runCut(t, gh, writeFiles(t, map[string]string{"7.json": body}))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if want := "roi: pull request #7 lists 2 of its 3 files; its kind and lines count only those\n"; warned != want {
			t.Errorf("%s: warnings %q, want %q", name, warned, want)
		}
		if d.Lines != (Lines{ProductCode: 5}) {
			t.Errorf("%s: lines %+v, want gh's", name, d.Lines)
		}
	}
}

func TestRunRefusesBadWholeLists(t *testing.T) {
	for name, body := range map[string]string{
		"not json":        `not json`,
		"not an array":    `{"filename":"a.go"}`,
		"cut short":       `[{"filename":"a.go","additions":1}`,
		"no name":         `[{"additions":1,"deletions":0}]`,
		"page then junk":  `[{"filename":"a.go","additions":1,"deletions":0}] x`,
		"null page":       `null`,
		"array then null": `[{"filename":"a.go","additions":1,"deletions":0}] null`,
		"empty file":      ``,
	} {
		if _, _, err := runCut(t, cutPR, writeFiles(t, map[string]string{"7.json": body})); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, _, err := runCut(t, cutPR, filepath.Join(t.TempDir(), "none")); err == nil {
		t.Error("a missing -files directory: no error")
	}
}

func TestFixTitle(t *testing.T) {
	for title, want := range map[string]bool{
		"fix(hooks): x": true, "fix: x": true, "fix!: x": true,
		"fixtures: x": false, "Fix(hooks): x": false, "feat(hooks): fix x": false,
	} {
		if got := fixTitle.MatchString(title); got != want {
			t.Errorf("%q: %v, want %v", title, got, want)
		}
	}
}
