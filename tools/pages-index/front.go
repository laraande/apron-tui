package main

import (
	"fmt"
	"slices"
	"strings"
)

// What the front page (journal.html.tmpl) shows of a day, the plan and
// the reports, short enough for a phone.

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
	}
	return "no pull requests"
}

// Done counts the plan's done increments.
func (p *Plan) Done() int {
	n := 0
	for _, inc := range p.Increments {
		if statusClass(inc.Status) == "done" {
			n++
		}
	}
	return n
}

// upcomingMax is how many increments the front page lists as next.
const upcomingMax = 4

// Upcoming is the plan's first increments not started yet.
func (p *Plan) Upcoming() []*Increment {
	var out []*Increment
	for _, inc := range p.Increments {
		if statusClass(inc.Status) == "later" && len(out) < upcomingMax {
			out = append(out, inc)
		}
	}
	return out
}

// Short is the start of the increment's scope, before " — " or ": ".
func (i *Increment) Short() string {
	s, _, _ := strings.Cut(i.Scope, " — ")
	s, _, _ = strings.Cut(s, ": ")
	return s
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
