package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// laneHead is the heading in PLAN.md over the lists of what each lane
// builds, in its order.
const laneHead = "### Two lanes"

// Lane is a list of "### Two lanes": "- **<name>:** ...", with its further
// lines indented. Its items are, in the list's order, each slice, by its
// full id (M4.2b3), and each part of the work not sliced yet, by its name
// in bold. A name in bold that has ids after it, before the next one, is
// what those slices make up, and no item. The rest of the text, and all
// that is in parentheses, is for the reader of PLAN.md.
type Lane struct {
	Name  string
	Items []LaneItem
}

// LaneItem is a slice in a lane, or with no ID work not sliced yet. Status
// is its row's state, as track corrects it, or "not sliced yet"; PRs are
// its row's pull requests, and Open is the one being worked on, 0 without.
type LaneItem struct {
	ID, Name, Status string
	PRs              []int
	Open             int
}

const notSliced = "not sliced yet"

var (
	laneLine  = regexp.MustCompile(`^- \*\*([^*]+):\*\*(.*)$`)
	laneNote  = regexp.MustCompile(`\([^()]*\)`)
	lanePart  = regexp.MustCompile(`\*\*([^*]+)\*\*|\bM[0-9]+(?:\.[0-9]+)?[a-z][0-9]*\b`)
	titleID   = regexp.MustCompile(`\((M[0-9]+(?:\.[0-9]+)?[a-z][0-9]*)\)$`)
	laneBreak = regexp.MustCompile(`^\s`)
)

// deal fills p's lanes from lines, the "### Two lanes" section, with the
// names and states of its slices from their rows, which p has by now. An
// id that the plan does not have, one dealt twice, and a section without
// a lane add a warning to p.
func (p *Plan) deal(lines []string) {
	type text struct{ name, body string }
	var lists []text
	open := false // in a lane's list
	for _, line := range lines {
		if m := laneLine.FindStringSubmatch(line); m != nil {
			lists, open = append(lists, text{m[1], m[2]}), true
		} else if open = open && laneBreak.MatchString(line); open {
			lists[len(lists)-1].body += " " + line
		}
	}
	if len(lists) == 0 {
		if len(lines) > 0 {
			p.Warnings = append(p.Warnings, fmt.Sprintf("%q has no lane: start each one's list with \"- **<name>:** \"", laneHead))
		}
		return
	}
	rows := map[string]LaneItem{}
	var ids []string // in the plan's order
	for _, inc := range p.Increments {
		for _, list := range [][]*Slice{inc.Slices, inc.Planned} {
			for _, s := range list {
				id := inc.ID + s.Letter
				if _, ok := rows[id]; !ok { // as in units: the row under "## Now:" wins
					rows[id] = LaneItem{ID: id, Name: s.Name, Status: s.Status, PRs: s.PRs}
					ids = append(ids, id)
				}
			}
		}
	}
	dealt := map[string]bool{}
	for _, t := range lists {
		l := &Lane{Name: t.name}
		part := "" // the last name in bold, while no id follows it
		flush := func() {
			if part != "" {
				l.Items = append(l.Items, LaneItem{Name: part, Status: notSliced})
			}
			part = ""
		}
		for _, m := range lanePart.FindAllStringSubmatch(laneNote.ReplaceAllString(t.body, ""), -1) {
			if m[1] != "" {
				flush()
				part = strings.TrimSuffix(m[1], ":")
				continue
			}
			part = ""
			id := m[0]
			row, ok := rows[id]
			switch {
			case !ok:
				p.Warnings = append(p.Warnings, fmt.Sprintf("lane %s: the plan has no slice %s", l.Name, id))
			case dealt[id]:
				p.Warnings = append(p.Warnings, fmt.Sprintf("lane %s: %s is dealt twice", l.Name, id))
			default:
				dealt[id] = true
				l.Items = append(l.Items, row)
			}
		}
		flush()
		p.Lanes = append(p.Lanes, l)
	}
	for _, id := range ids {
		if s := rows[id].Status; !dealt[id] && statusClass(s) != "done" && !deferred(s) {
			p.NoLane = append(p.NoLane, rows[id])
		}
	}
}

// track corrects the states of the lanes' slices, and of those in no lane,
// by GitHub's pull requests: a row on main changes only when a pull request
// merges. An open one whose title ends with the slice's id, "(M4.4a1)",
// says that it is being built: in progress as a draft, in review once
// ready. A row still in review whose pull requests are all merged is done;
// one in progress may have parts to come.
func (p *Plan) track(prs []ghPR) {
	merged, building := map[int]bool{}, map[string]ghPR{}
	for _, pr := range prs {
		merged[pr.Number] = pr.MergedAt != nil
		if m := titleID.FindStringSubmatch(pr.Title); m != nil && pr.State == "open" {
			building[m[1]] = pr
		}
	}
	fix := func(it *LaneItem) {
		if pr, ok := building[it.ID]; ok {
			it.Open, it.Status = pr.Number, "in review"
			if pr.Draft {
				it.Status = "in progress"
			}
		} else if strings.EqualFold(it.Status, "in review") && len(it.PRs) > 0 &&
			!slices.ContainsFunc(it.PRs, func(n int) bool { return !merged[n] }) {
			it.Status = "done"
		}
	}
	for _, l := range p.Lanes {
		for i := range l.Items {
			fix(&l.Items[i])
		}
	}
	for i := range p.NoLane {
		fix(&p.NoLane[i])
	}
	p.NoLane = slices.DeleteFunc(p.NoLane, func(it LaneItem) bool { return statusClass(it.Status) == "done" })
}

func deferred(status string) bool { return strings.EqualFold(status, "deferred") }

// Slices counts the lane's slices, done or not.
func (l *Lane) Slices() int {
	n := 0
	for _, it := range l.Items {
		if it.ID != "" {
			n++
		}
	}
	return n
}

// Done counts the lane's done slices.
func (l *Lane) Done() int {
	n := 0
	for _, it := range l.Items {
		if statusClass(it.Status) == "done" {
			n++
		}
	}
	return n
}

// Waiting says whether something in the lane is still to be started: if
// not, the lane stands empty once what is being built is merged.
func (l *Lane) Waiting() bool {
	for _, it := range l.Items {
		if statusClass(it.Status) == "later" && !deferred(it.Status) {
			return true
		}
	}
	return false
}

// Open is what the lane has that is not done, with "next" as the state of
// the first that waits to be started.
func (l *Lane) Open() []LaneItem {
	var out []LaneItem
	next := false
	for _, it := range l.Items {
		class := statusClass(it.Status)
		if class == "done" {
			continue
		}
		if class == "later" && !deferred(it.Status) && !next {
			it.Status, next = "next", true
		}
		out = append(out, it)
	}
	return out
}
