package main

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// What the front page (journal.html.tmpl) shows of a day, the plan and
// the reports, and the plan page (plan.html.tmpl) of the plan, short
// enough for a phone.

// Group is a day's merged pull requests of one kind. Class is its part of
// today's bar.
type Group struct {
	Name, Class string
	PRs         []DayPR
}

// Groups splits the merged pull requests into those of the plan, the
// other fixes and the rest, each in one group; an empty group is left out.
func (d *Day) Groups() []Group {
	all := []Group{{Name: "In the plan", Class: "plan"}, {Name: "Fixes", Class: "fix"}, {Name: "Tooling, docs and the rest", Class: "rest"}}
	for _, p := range d.Merged {
		i := 2
		switch {
		case !p.Unplanned:
			i = 0
		case p.Fix:
			i = 1
		}
		all[i].PRs = append(all[i].PRs, p)
	}
	return slices.DeleteFunc(all, func(g Group) bool { return len(g.PRs) == 0 })
}

// Failures counts the day's failed runs, of every workflow.
func (d *Day) Failures() int {
	n := 0
	for _, w := range d.CI {
		n += len(w.Failed)
	}
	return n
}

// Summary is an earlier day in a few words, before its failed runs.
func (d *Day) Summary() string {
	switch {
	case d.Planned > 0:
		return fmt.Sprintf("%d merged · %d planned", len(d.Merged), d.Planned)
	case len(d.Merged) > 0:
		return fmt.Sprintf("%d merged", len(d.Merged))
	case len(d.Opened) > 0:
		return fmt.Sprintf("%d opened", len(d.Opened))
	case len(d.Notes) == 1:
		return d.Notes[0].Title
	case len(d.Notes) > 1:
		return fmt.Sprintf("%d notes", len(d.Notes))
	}
	return "no pull requests"
}

// Done counts the plan's done increments.
func (p *Plan) Done() int { return len(p.In("done")) }

// In is the plan's increments whose status is of class: "now" and "later"
// in the plan's order, "done" newest first.
func (p *Plan) In(class string) []*Increment {
	var out []*Increment
	for _, inc := range p.Increments {
		if statusClass(inc.Status) == class {
			out = append(out, inc)
		}
	}
	if class == "done" {
		slices.Reverse(out)
	}
	return out
}

// PRCount counts the increment's pull requests: its slices' and its Done
// rows', each once.
func (i *Increment) PRCount() int {
	seen := map[int]bool{}
	for _, p := range i.PRs {
		seen[p.Num] = true
	}
	for _, s := range i.Slices {
		for _, n := range s.PRs {
			seen[n] = true
		}
	}
	return len(seen)
}

// shortMax is how many characters of a scope the front page shows.
const shortMax = 60

// upcomingMax is how many increments the front page lists as next.
const upcomingMax = 4

// Upcoming is the plan's first increments not started yet: one with a slice
// that the lanes show as started is left out, whatever its own Status.
func (p *Plan) Upcoming() []*Increment {
	started := p.started()
	out := slices.DeleteFunc(slices.Clone(p.In("later")), func(i *Increment) bool { return started[i.ID] })
	return out[:min(len(out), upcomingMax)]
}

// Text is the increment's scope without PLAN.md's " — sliced" mark.
func (i *Increment) Text() string { return strings.TrimSuffix(i.Scope, " — sliced") }

// Short is the start of the increment's scope, before " — " or ": ", and
// no longer than shortMax: a longer one is cut between words, outside code
// spans.
func (i *Increment) Short() string {
	s, _, _ := strings.Cut(i.Scope, " — ")
	s, _, _ = strings.Cut(s, ": ")
	if utf8.RuneCountInString(s) <= shortMax {
		return s
	}
	runes := []rune(s)[:shortMax]
	cut, code := 0, false
	for i, r := range runes {
		switch {
		case r == '`':
			code = !code
		case r == ' ' && !code:
			cut = i
		}
	}
	if cut == 0 { // one long word or code span
		plain := []rune(strings.ReplaceAll(s, "`", ""))
		return string(plain[:min(len(plain), shortMax)]) + "…"
	}
	return strings.TrimRight(string(runes[:cut]), ",;") + "…"
}

// OpenSlices are the increment's slices not done yet.
func (i *Increment) OpenSlices() []*Slice {
	return slices.DeleteFunc(slices.Clone(i.Slices), func(s *Slice) bool { return statusClass(s.Status) == "done" })
}

// SlicesDone counts the increment's done slices.
func (i *Increment) SlicesDone() int { return len(i.Slices) - len(i.OpenSlices()) }

// Current is the increment in progress; nil without one.
func (p Page) Current() *Increment {
	if p.Journal == nil {
		return nil
	}
	return p.Journal.Now
}

// RoiFigure is a week's value of a measure.
type RoiFigure struct{ Value, Week string }

// Cost is the cost per product pull request in the newest week that has
// one; nil without any.
func (r *Roi) Cost() *RoiFigure {
	for _, row := range r.Rows {
		if row.Name != roiCostName {
			continue
		}
		for i, c := range row.Cells {
			if c.Text != "—" {
				return &RoiFigure{c.Text, r.Weeks[i].Label}
			}
		}
	}
	return nil
}
