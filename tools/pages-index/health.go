package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Snapshot is one day's numbers, as tools/repo-health writes them; the
// site keeps them in data/health/<date>.json. The tool's own type is not
// imported: a tool imports nothing from this module.
type Snapshot struct {
	Date     string         `json:"date"`
	Commit   string         `json:"commit"`
	Lines    map[string]int `json:"lines"`
	Packages []struct {
		Path  string `json:"path"`
		Code  int    `json:"code"`
		Tests int    `json:"tests"`
	} `json:"packages"`
	Clones  [][]string `json:"clones"`
	Funcs   int        `json:"funcs"`
	Cyclo   float64    `json:"avg_cyclo"`
	Hot     []HotFunc  `json:"hot"`
	Biggest []struct {
		File  string `json:"file"`
		Lines int    `json:"lines"`
	} `json:"biggest"`
	day time.Time
}

// HotFunc is a function over cognitive complexity 40.
type HotFunc struct {
	Score int    `json:"score"`
	Pkg   string `json:"pkg"`
	Func  string `json:"func"`
	At    string `json:"at"`
}

// healthDir is where the site keeps the days' numbers.
const healthDir = "data/health"

var (
	snapshotName = regexp.MustCompile(`^([0-9]{4}-[0-9]{2}-[0-9]{2})\.json$`)
	commitID     = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
)

// trendDays is how many measured days the trend lines show: the last 30
// files, which span more than 30 days when some days were not measured.
const trendDays = 30

// loadSnapshots reads the last trendDays measured days of site's data/health,
// oldest first. A file that does not parse is left out with a warning.
func loadSnapshots(site string) ([]*Snapshot, error) {
	dir := filepath.Join(site, healthDir)
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []*Snapshot
	for _, e := range entries { // sorted by name: by date
		m := snapshotName.FindStringSubmatch(e.Name())
		if m == nil || !e.Type().IsRegular() {
			continue
		}
		day, err := time.Parse(time.DateOnly, m[1])
		if err != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		s := &Snapshot{}
		if err := json.Unmarshal(b, s); err != nil || s.Date != m[1] || !commitID.MatchString(s.Commit) {
			fmt.Fprintf(os.Stderr, "::warning::%s/%s: not a day's numbers (%v)\n", healthDir, e.Name(), err)
			continue
		}
		s.day = day
		out = append(out, s)
	}
	if len(out) > trendDays {
		out = out[len(out)-trendDays:]
	}
	return out, nil
}

// Health is what the health page draws.
type Health struct {
	Latest   *Snapshot
	Since    string // the day before Latest that "since" compares with, if any
	First    string // the first day of the trend
	Tiles    []Tile
	Changes  []Change
	Types    []TypeRow
	Packages []PkgRow
	Hot      []HotRow
	Reviews  []*Review // newest first
	Open     int       // the newest review's open recommendations
}

// Tile is a number with its change and its trend line.
type Tile struct {
	Name, Value, Delta string
	Worse              bool   // it grew, and growing is worse
	Points             string // the trend line's points, in a 160×34 box
}

// Change is something that crossed a line since the day before: a
// function passing complexity 40 (Func) or a new clone group (Clone).
type Change struct {
	Func  *HotRow
	Clone []string
}

// TypeRow is a type's lines now and their change over the trend.
type TypeRow struct {
	Name  string
	Lines int
	Delta string
}

// PkgRow is a package's production and test lines, with the bar's widths
// in percent of the biggest package.
type PkgRow struct {
	Path              string
	Code, Tests       int
	Ratio             string
	CodePct, TestsPct float64
}

// HotRow is a hot function and the open recommendation of the newest
// review that names it, if one does.
type HotRow struct {
	HotFunc
	Rec    int
	Review string // the review's page name
}

// typeNames are docs/health/README.md's types, in its table's order.
var typeNames = [][2]string{
	{"production", "Production Go"},
	{"tests", "Unit tests"},
	{"testinfra", "Test infrastructure"},
	{"integration", "Integration and conformance tests"},
	{"testdata", "Test data, goldens, fuzz seeds"},
	{"tooling", "Tooling Go"},
	{"website", "Website (mockups, page templates)"},
	{"ci", "CI (workflows, scripts)"},
	{"docs", "Docs (markdown)"},
}

// buildHealth makes the health page from the days (oldest first) and the
// reviews (newest first); nil when there is neither.
func buildHealth(days []*Snapshot, reviews []*Review) *Health {
	if len(days) == 0 && len(reviews) == 0 {
		return nil
	}
	h := &Health{Reviews: reviews}
	if len(reviews) > 0 {
		h.Open = reviews[0].Open
	}
	if len(days) == 0 {
		return h
	}
	last := days[len(days)-1]
	h.Latest = last
	h.First = shortDay(days[0].day)
	var prev *Snapshot
	if len(days) > 1 {
		prev = days[len(days)-2]
		h.Since = shortDay(prev.day)
	}
	series := func(f func(*Snapshot) float64) []float64 {
		v := make([]float64, len(days))
		for i, d := range days {
			v[i] = f(d)
		}
		return v
	}
	h.Tiles = []Tile{
		tile("Production Go lines", series(func(s *Snapshot) float64 { return float64(s.Lines["production"]) }), false, false),
		tile("Test Go lines", series(func(s *Snapshot) float64 { return float64(s.Lines["tests"]) }), false, false),
		tile("Clone groups", series(func(s *Snapshot) float64 { return float64(len(s.Clones)) }), true, false),
		tile("Functions over 40", series(func(s *Snapshot) float64 { return float64(len(s.Hot)) }), true, false),
		tile("Average complexity", series(func(s *Snapshot) float64 { return s.Cyclo }), true, true),
	}
	for _, t := range typeNames {
		row := TypeRow{Name: t[1], Lines: last.Lines[t[0]]}
		if len(days) > 1 {
			row.Delta = signed(float64(last.Lines[t[0]]-days[0].Lines[t[0]]), false)
		}
		h.Types = append(h.Types, row)
	}
	top := 1
	for _, p := range last.Packages {
		top = max(top, p.Code+p.Tests)
	}
	for _, p := range last.Packages {
		row := PkgRow{Path: p.Path, Code: p.Code, Tests: p.Tests, CodePct: pct(p.Code, top), TestsPct: pct(p.Tests, top)}
		if p.Code > 0 {
			row.Ratio = fmt.Sprintf("%.1f", float64(p.Tests)/float64(p.Code))
		}
		h.Packages = append(h.Packages, row)
	}
	var newest *Review
	if len(reviews) > 0 {
		newest = reviews[0]
	}
	for _, f := range last.Hot {
		row := HotRow{HotFunc: f}
		if newest != nil {
			if n := namedIn(newest, f.Func); n > 0 {
				row.Rec, row.Review = n, newest.Name
			}
		}
		h.Hot = append(h.Hot, row)
	}
	if prev != nil {
		was := map[string]bool{}
		for _, f := range prev.Hot {
			was[f.Pkg+" "+f.Func] = true
		}
		for i, f := range last.Hot {
			if !was[f.Pkg+" "+f.Func] {
				h.Changes = append(h.Changes, Change{Func: &h.Hot[i]})
			}
		}
		groups := map[string]bool{}
		for _, g := range prev.Clones {
			groups[cloneKey(g)] = true
		}
		for _, g := range last.Clones {
			if !groups[cloneKey(g)] {
				h.Changes = append(h.Changes, Change{Clone: g})
			}
		}
	}
	return h
}

// cloneKey names a clone group by its files, not its lines, which move
// with every edit above them.
func cloneKey(g []string) string {
	files := make([]string, len(g))
	for i, p := range g {
		files[i] = p[:max(strings.LastIndex(p, ":"), 0)]
	}
	sort.Strings(files)
	return strings.Join(files, " ")
}

var method = regexp.MustCompile(`^\(\*?([A-Za-z0-9_]+)\)\.([A-Za-z0-9_]+)$`)

// namedIn gives the number of the first open recommendation of r that
// names function fn in `code`, or 0. A method (*T).m is also found as
// `T.m`.
func namedIn(r *Review, fn string) int {
	names := []string{fn}
	if m := method.FindStringSubmatch(fn); m != nil {
		names = append(names, m[1]+"."+m[2])
	}
	for _, rc := range r.Recs {
		if rc.State != "open" {
			continue
		}
		for _, n := range names {
			if strings.Contains(rc.Raw, "`"+n+"`") {
				return rc.Num
			}
		}
	}
	return 0
}

// tile makes the tile of series v (oldest first); worse says growing is
// worse, decimals that the value has two.
func tile(name string, v []float64, worse, decimals bool) Tile {
	now := v[len(v)-1]
	t := Tile{Name: name, Value: number(now, decimals), Points: sparkline(v)}
	if len(v) > 1 {
		d := now - v[len(v)-2]
		t.Delta = signed(d, decimals)
		t.Worse = worse && d > 0.004
	}
	return t
}

// sparkline gives the points of v's line in a 160×34 box, 4 from the top
// and bottom; a flat series is a line in the middle.
func sparkline(v []float64) string {
	if len(v) < 2 {
		return ""
	}
	lo, hi := v[0], v[0]
	for _, x := range v {
		lo, hi = math.Min(lo, x), math.Max(hi, x)
	}
	var b strings.Builder
	for i, x := range v {
		y := 17.0
		if hi > lo {
			y = 30 - (x-lo)/(hi-lo)*26
		}
		if i > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "%.1f,%.1f", float64(i)*160/float64(len(v)-1), y)
	}
	return b.String()
}

// number writes x with thousands separators, or with two decimals.
func number(x float64, decimals bool) string {
	if decimals {
		return fmt.Sprintf("%.2f", x)
	}
	return thousands(int(math.Round(x)))
}

// signed writes d as a change: "+1,507", "−3", "±0".
func signed(d float64, decimals bool) string {
	switch s := number(math.Abs(d), decimals); {
	case d > 0 && s != number(0, decimals):
		return "+" + s
	case d < 0 && s != number(0, decimals):
		return "−" + s
	default:
		return "±" + number(0, decimals)
	}
}

func thousands(n int) string {
	s := fmt.Sprint(n)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	if neg {
		return "-" + s
	}
	return s
}

func pct(n, top int) float64 { return math.Round(float64(n)/float64(top)*1000) / 10 }

// shortDay writes "4 Dec".
func shortDay(t time.Time) string { return t.Format("2 Jan") }
