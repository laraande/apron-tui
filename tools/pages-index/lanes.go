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

// Lane is a list of "### Two lanes": "- **<name>:** ...", up to the next
// blank line or list. Its items are, in the list's order, each slice, by its
// full id (M4.2b3), and each part of the work not sliced yet, by its name
// in bold. A name in bold that has ids after it, before the next one, is
// what those slices make up, and no item. The rest of the text, and all
// that is in parentheses, is for the reader of PLAN.md.
type Lane struct {
	Name  string
	Items []LaneItem
}

// LaneItem is a slice in a lane, or with no ID work not sliced yet. Status
// is its row's state, as track corrects it, or "not sliced yet"; Inc is its
// increment's id, PRs are its row's pull requests, and Open is the one
// being worked on, 0 without.
type LaneItem struct {
	ID, Name, Status string
	Inc              string
	PRs              []int
	Open             int
}

const notSliced = "not sliced yet"

var (
	laneLine = regexp.MustCompile(`^- \*\*([^*]+):\*\*(.*)$`)
	laneNote = regexp.MustCompile(`\([^()]*\)`)
	// lanePart is a name in bold, a slice's full id, or the end of an id
	// (a2), which deal warns about.
	lanePart = regexp.MustCompile(`\*\*([^*]+)\*\*|\bM[0-9]+(?:\.(?:[0-9]+|x))?[a-z][0-9]*\b|\b[a-z][0-9]+\b`)
	titleID  = regexp.MustCompile(`\((M[0-9]+(?:\.(?:[0-9]+|x))?[a-z][0-9]*)\)$`)
)

// slices are the plan's slices that have a row, in its order.
func (p *Plan) slices() []LaneItem {
	var out []LaneItem
	seen := map[string]bool{}
	for _, inc := range p.Increments {
		for _, list := range [][]*Slice{inc.Slices, inc.Planned} {
			for _, s := range list {
				id := inc.ID + s.Letter
				if !seen[id] { // as in units: the row under "## Now:" wins
					seen[id] = true
					out = append(out, LaneItem{ID: id, Name: s.Name, Status: s.Status, Inc: inc.ID, PRs: s.PRs})
				}
			}
		}
	}
	return out
}

// noNotes is s without what is in parentheses, nested ones too.
func noNotes(s string) string {
	for laneNote.MatchString(s) {
		s = laneNote.ReplaceAllString(s, "")
	}
	return s
}

// deal fills p's lanes from lines, the "### Two lanes" section, with the
// names and states of its slices from their rows, which p has by now. An
// id that the plan does not have, one that is not written in full, one
// dealt twice, and a section without a lane add a warning to p.
func (p *Plan) deal(lines []string) {
	type text struct{ name, body string }
	var lists []text
	open := false // in a lane's list
	for _, line := range lines {
		if m := laneLine.FindStringSubmatch(line); m != nil {
			lists, open = append(lists, text{m[1], m[2]}), true
		} else if open = open && strings.TrimSpace(line) != "" && !strings.HasPrefix(line, "- "); open {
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
	all := p.slices()
	for _, it := range all {
		rows[it.ID] = it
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
		for _, m := range lanePart.FindAllStringSubmatch(noNotes(t.body), -1) {
			if m[1] != "" {
				flush()
				part = strings.TrimSuffix(m[1], ":")
				continue
			}
			part = ""
			id := m[0]
			row, ok := rows[id]
			switch {
			case id[0] != 'M':
				p.Warnings = append(p.Warnings, fmt.Sprintf("lane %s: write the full id of %s", l.Name, id))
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
	for _, it := range all {
		if !dealt[it.ID] && statusClass(it.Status) != "done" && !deferred(it.Status) {
			p.NoLane = append(p.NoLane, it)
		}
	}
}

// track corrects the states of the lanes' slices, and of those in no lane,
// by GitHub's pull requests: a row on main changes only when a pull request
// merges. An open one whose title ends with the slice's id, "(M4.4b)", or
// with that of a part of it without a row of its own, "(M4.4b2)", says that
// it is being built: in progress as a draft, in review once ready. Of
// two, a ready one counts before a draft, then the newer one. One from a
// fork does not count, since anyone can open it, and a row that is done
// stays done, whatever follows it. A row still in review whose pull
// requests are all merged is done; one in progress may have parts to come.
func (p *Plan) track(prs []ghPR) {
	rows := map[string]bool{}
	for _, it := range p.slices() {
		rows[it.ID] = true
	}
	merged, building := map[int]bool{}, map[string]ghPR{}
	for _, pr := range prs {
		merged[pr.Number] = pr.MergedAt != nil
		m := titleID.FindStringSubmatch(pr.Title)
		if m == nil || pr.State != "open" || pr.Fork {
			continue
		}
		id := m[1]
		if !rows[id] { // a part, M4.4b2, of the row M4.4b
			id = strings.TrimRight(id, "0123456789")
		}
		if old, ok := building[id]; !ok || old.Draft && !pr.Draft || old.Draft == pr.Draft && pr.Number > old.Number {
			building[id] = pr
		}
	}
	fix := func(it *LaneItem) {
		if statusClass(it.Status) == "done" {
			return
		}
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

// LaneView is what the front page shows of a lane's items that are not done:
// Now, the slices being built; Next, the first that waits to be started, nil
// without one: the lane then stands empty once Now is merged; and More, the
// others.
type LaneView struct {
	Now  []LaneItem
	Next *LaneItem
	More []LaneItem
}

// View sorts the lane's items, each part in the lane's order. Only Next has
// "next" as its state: the lane's order counts, not the rows'.
func (l *Lane) View() LaneView {
	var v LaneView
	for _, it := range l.Items {
		class := statusClass(it.Status)
		switch {
		case class == "done":
		case class == "now":
			v.Now = append(v.Now, it)
		case v.Next == nil && !deferred(it.Status):
			it.Status = "next"
			v.Next = &it
		default:
			if strings.EqualFold(it.Status, "next") {
				it.Status = "planned"
			}
			v.More = append(v.More, it)
		}
	}
	return v
}

// started are the increments with a slice, in a lane or in none, that is
// being built, or done in a lane.
func (p *Plan) started() map[string]bool {
	out := map[string]bool{}
	items := slices.Clone(p.NoLane)
	for _, l := range p.Lanes {
		items = append(items, l.Items...)
	}
	for _, it := range items {
		if it.ID != "" && statusClass(it.Status) != "later" {
			out[it.Inc] = true
		}
	}
	return out
}
