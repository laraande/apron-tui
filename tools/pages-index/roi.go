package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"
)

// RoiDay is one day's numbers, as tools/roi writes them on the
// maintainer's machine (`make roi`); the site keeps them in
// data/roi/<date>.json. The tool's own type is not imported: a tool
// imports nothing from this module. The lines by area are not drawn.
type RoiDay struct {
	Date          string   `json:"date"`
	PRs           roiKinds `json:"prs"`
	ToolingFixPRs int64    `json:"tooling_fix_prs"`
	Cost          roiKinds `json:"cost"`
	Prompts       roiKinds `json:"prompts"`
	Sessions      roiKinds `json:"sessions"`
	Chain         struct {
		Green    int64 `json:"green"`
		Decision int64 `json:"decision"`
		Chain    int64 `json:"chain"`
	} `json:"chain"`
	day time.Time
}

type roiKinds struct {
	Product int64 `json:"product"`
	Tooling int64 `json:"tooling"`
	Docs    int64 `json:"docs"`
}

func (k roiKinds) total() int64 { return k.Product + k.Tooling + k.Docs }

// valid reports whether no number is below zero.
func (d *RoiDay) valid() bool {
	for _, n := range []int64{
		d.PRs.Product, d.PRs.Tooling, d.PRs.Docs, d.ToolingFixPRs,
		d.Cost.Product, d.Cost.Tooling, d.Cost.Docs,
		d.Prompts.Product, d.Prompts.Tooling, d.Prompts.Docs,
		d.Sessions.Product, d.Sessions.Tooling, d.Sessions.Docs,
		d.Chain.Green, d.Chain.Decision, d.Chain.Chain,
	} {
		if n < 0 {
			return false
		}
	}
	return true
}

// roiDir is where the site keeps the days' numbers.
const roiDir = "data/roi"

const (
	roiWeeks     = 8  // the scorecard's columns
	roiChartDays = 28 // the charts' bars
)

// loadRoi reads the days of site's data/roi, oldest first. A file that
// does not parse, or is not that day's numbers, is left out with a
// warning.
func loadRoi(site string) ([]*RoiDay, error) {
	dir := filepath.Join(site, roiDir)
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []*RoiDay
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
		d := &RoiDay{}
		if err := json.Unmarshal(b, d); err != nil || d.Date != m[1] || !d.valid() {
			fmt.Fprintf(os.Stderr, "::warning::%s/%s: not a day's numbers (%v)\n", roiDir, e.Name(), err)
			continue
		}
		d.day = day
		out = append(out, d)
	}
	return out, nil
}

// Roi is what the tooling ROI page draws.
type Roi struct {
	Last   string    // the newest day, YYYY-MM-DD
	Weeks  []RoiWeek // newest first
	Rows   []RoiRow
	Charts []Chart
}

// RoiWeek is a week's sums, Monday to Sunday.
type RoiWeek struct {
	Label string // "7–13 Dec"
	Days  int    // the days measured
	sum   RoiDay
}

// RoiRow is a measure: its value each week, newest first.
type RoiRow struct {
	Name, Target string
	Cells        []RoiCell
}

// RoiCell is a week's value; Miss says it misses the target.
type RoiCell struct {
	Text string
	Miss bool
}

// Chart is a stacked bar chart of the last roiChartDays days, in a
// chartW × chartH box.
type Chart struct {
	Title  string
	Max    string // the top of the scale
	Bars   []Bar
	Ticks  []Tick
	Legend [][2]string // class, name
}

// Bar is a day's bar; Title is its hover text.
type Bar struct {
	X, W  float64
	Title string
	Segs  []Seg
}

// Seg is one kind's part of a bar.
type Seg struct {
	Y, H  float64
	Class string
}

// Tick names a Monday under its bar, from the bar's left edge.
type Tick struct {
	X     float64
	Label string
}

const (
	chartW      = 560.0
	chartTop    = 16.0  // under the scale's label
	chartBottom = 120.0 // the bars' base line; the ticks go under it
)

// roiMeasure is a scorecard row: value gives a week's value, rounded as
// it is shown, its text, and whether there is one; miss, whether the
// value misses the target.
type roiMeasure struct {
	name, target string
	value        func(w *RoiWeek) (float64, string, bool)
	miss         func(float64) bool
}

func round(x float64, decimals int) float64 {
	p := math.Pow(10, float64(decimals))
	return math.Round(x*p) / p
}

// roiCostName is the measure the front page shows too (Roi.Cost).
const roiCostName = "Cost units per product PR"

var roiMeasures = []roiMeasure{
	{"Product PRs merged per day", "≥ 6", func(w *RoiWeek) (float64, string, bool) {
		v := round(float64(w.sum.PRs.Product)/float64(w.Days), 1)
		return v, fmt.Sprintf("%.1f", v), true
	}, func(v float64) bool { return v < 6 }},
	{roiCostName, "≤ 12M", func(w *RoiWeek) (float64, string, bool) {
		if w.sum.PRs.Product == 0 {
			return 0, "—", false
		}
		v := round(float64(w.sum.Cost.total())/float64(w.sum.PRs.Product)/1e6, 1)
		return v, fmt.Sprintf("%.1fM", v), true
	}, func(v float64) bool { return v > 12 }},
	{"Tooling share of spend", "≤ 25%", func(w *RoiWeek) (float64, string, bool) {
		if w.sum.Cost.total() == 0 {
			return 0, "—", false
		}
		v := round(float64(w.sum.Cost.Tooling)/float64(w.sum.Cost.total())*100, 0)
		return v, fmt.Sprintf("%.0f%%", v), true
	}, func(v float64) bool { return v > 25 }},
	{"Chain runs green", "≥ 50%", func(w *RoiWeek) (float64, string, bool) {
		n := w.sum.Chain.Green + w.sum.Chain.Decision + w.sum.Chain.Chain
		if n == 0 {
			return 0, "—", false
		}
		v := round(float64(w.sum.Chain.Green)/float64(n)*100, 0)
		return v, fmt.Sprintf("%d of %d (%.0f%%)", w.sum.Chain.Green, n, v), true
	}, func(v float64) bool { return v < 50 }},
	{"Chain-caused stops per run", "≤ 0.2", func(w *RoiWeek) (float64, string, bool) {
		n := w.sum.Chain.Green + w.sum.Chain.Decision + w.sum.Chain.Chain
		if n == 0 {
			return 0, "—", false
		}
		v := round(float64(w.sum.Chain.Chain)/float64(n), 2)
		return v, fmt.Sprintf("%.2f", v), true
	}, func(v float64) bool { return v > 0.2 }},
	{"User prompts per product PR", "≤ 15", func(w *RoiWeek) (float64, string, bool) {
		if w.sum.PRs.Product == 0 {
			return 0, "—", false
		}
		v := round(float64(w.sum.Prompts.total())/float64(w.sum.PRs.Product), 1)
		return v, fmt.Sprintf("%.1f", v), true
	}, func(v float64) bool { return v > 15 }},
	{"Tooling PRs that fix tooling", "≤ 20%", func(w *RoiWeek) (float64, string, bool) {
		if w.sum.PRs.Tooling == 0 {
			return 0, "—", false
		}
		v := round(float64(w.sum.ToolingFixPRs)/float64(w.sum.PRs.Tooling)*100, 0)
		return v, fmt.Sprintf("%.0f%%", v), true
	}, func(v float64) bool { return v > 20 }},
}

// monday gives the Monday that starts t's ISO week.
func monday(t time.Time) time.Time {
	return t.AddDate(0, 0, -(int(t.Weekday())+6)%7)
}

// weekLabel writes the week from Monday m: "7–13 Dec", "30 Nov–6 Dec".
func weekLabel(m time.Time) string {
	end := m.AddDate(0, 0, 6)
	if m.Month() == end.Month() {
		return fmt.Sprintf("%d–%s", m.Day(), end.Format("2 Jan"))
	}
	return m.Format("2 Jan") + "–" + end.Format("2 Jan")
}

// buildRoi makes the page from the days, oldest first; nil without any.
func buildRoi(days []*RoiDay) *Roi {
	if len(days) == 0 {
		return nil
	}
	last := days[len(days)-1]
	r := &Roi{Last: last.Date}
	newest := monday(last.day)
	weeks := map[time.Time]*RoiWeek{}
	for _, d := range days {
		m := monday(d.day)
		if newest.Sub(m) >= roiWeeks*7*24*time.Hour {
			continue
		}
		w := weeks[m]
		if w == nil {
			w = &RoiWeek{Label: weekLabel(m)}
			weeks[m] = w
		}
		w.Days++
		addDay(&w.sum, d)
	}
	for i := range roiWeeks {
		if w := weeks[newest.AddDate(0, 0, -7*i)]; w != nil {
			r.Weeks = append(r.Weeks, *w)
		}
	}
	for _, m := range roiMeasures {
		row := RoiRow{Name: m.name, Target: m.target}
		for i := range r.Weeks {
			v, text, ok := m.value(&r.Weeks[i])
			row.Cells = append(row.Cells, RoiCell{Text: text, Miss: ok && m.miss(v)})
		}
		r.Rows = append(r.Rows, row)
	}
	r.Charts = roiCharts(days)
	return r
}

func addDay(s, d *RoiDay) {
	add := func(a *roiKinds, b roiKinds) {
		a.Product += b.Product
		a.Tooling += b.Tooling
		a.Docs += b.Docs
	}
	add(&s.PRs, d.PRs)
	add(&s.Cost, d.Cost)
	add(&s.Prompts, d.Prompts)
	add(&s.Sessions, d.Sessions)
	s.ToolingFixPRs += d.ToolingFixPRs
	s.Chain.Green += d.Chain.Green
	s.Chain.Decision += d.Chain.Decision
	s.Chain.Chain += d.Chain.Chain
}

// roiCharts draws the three charts over the roiChartDays days up to the
// newest; a day without numbers has no bar.
func roiCharts(days []*RoiDay) []Chart {
	last := days[len(days)-1].day
	first := last.AddDate(0, 0, -(roiChartDays - 1))
	byDay := map[time.Time]*RoiDay{}
	for _, d := range days {
		byDay[d.day] = d
	}
	type part struct {
		class, name string
		value       func(*RoiDay) int64
	}
	kinds := func(f func(*RoiDay) roiKinds) []part {
		return []part{
			{"roi-product", "product", func(d *RoiDay) int64 { return f(d).Product }},
			{"roi-tooling", "tooling", func(d *RoiDay) int64 { return f(d).Tooling }},
			{"roi-docs", "docs", func(d *RoiDay) int64 { return f(d).Docs }},
		}
	}
	count := func(n int64) string { return fmt.Sprint(n) }
	millions := func(n int64) string { return fmt.Sprintf("%.1fM", float64(n)/1e6) }
	specs := []struct {
		title, unit string
		parts       []part
		format      func(int64) string
	}{
		{"Merged pull requests by kind", " PRs", kinds(func(d *RoiDay) roiKinds { return d.PRs }), count},
		{"Cost units by session kind", "", kinds(func(d *RoiDay) roiKinds { return d.Cost }), millions},
		{"Chain runs by outcome", " runs", []part{
			{"roi-green", "green", func(d *RoiDay) int64 { return d.Chain.Green }},
			{"roi-decision", "stopped for a decision", func(d *RoiDay) int64 { return d.Chain.Decision }},
			{"roi-chain", "stopped by the chain", func(d *RoiDay) int64 { return d.Chain.Chain }},
		}, count},
	}
	slot := chartW / roiChartDays
	var out []Chart
	for _, s := range specs {
		c := Chart{Title: s.title}
		for _, p := range s.parts {
			c.Legend = append(c.Legend, [2]string{p.class, p.name})
		}
		var top int64
		for _, d := range byDay {
			if d.day.Before(first) {
				continue
			}
			var t int64
			for _, p := range s.parts {
				t += p.value(d)
			}
			top = max(top, t)
		}
		c.Max = s.format(top) + s.unit
		for i := range roiChartDays {
			t := first.AddDate(0, 0, i)
			x := float64(i) * slot
			if t.Weekday() == time.Monday {
				c.Ticks = append(c.Ticks, Tick{X: round(x+3, 1), Label: shortDay(t)})
			}
			d := byDay[t]
			if d == nil {
				continue
			}
			b := Bar{X: round(x+3, 1), W: round(slot-6, 1), Title: t.Format("Mon 2 Jan") + ":"}
			y := chartBottom
			for j, p := range s.parts {
				v := p.value(d)
				if j > 0 {
					b.Title += ","
				}
				b.Title += " " + s.format(v) + " " + p.name
				if v == 0 || top == 0 {
					continue
				}
				h := float64(v) / float64(top) * (chartBottom - chartTop)
				y -= h
				b.Segs = append(b.Segs, Seg{Y: round(y, 1), H: round(h, 1), Class: p.class})
			}
			c.Bars = append(c.Bars, b)
		}
		out = append(out, c)
	}
	return out
}
