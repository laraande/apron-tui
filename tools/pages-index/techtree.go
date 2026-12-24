package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// techData is the tech tree's data file: what docs/PLAN.md does not say
// of each capability. Its states, slices and pull requests are PLAN.md's.
//
//go:embed techtree.json
var techData []byte

// TechData is techtree.json.
type TechData struct {
	// Ages are the milestones, by id ("M3"). The last has no id: it takes
	// the nodes that come from docs/BACKLOG.md or after the milestones.
	Ages []struct{ ID, Name string }
	// Lanes are the rows of the map, top to bottom.
	Lanes []struct{ ID, Name string }
	// Ignore names the increments that have no node, each with its reason.
	Ignore map[string]string
	Nodes  []*TechNode
}

// TechNode is a capability in techtree.json.
type TechNode struct {
	ID, Name, Lane, Icon, Benefit string
	// Covers are the PLAN.md ids the node stands for: an increment
	// (M3.10), a slice or its parts (M3.1c), or a merged part of an
	// increment without slices (M1.1a). The longest id that fits a slice
	// takes it, so "M2.1" is what "M2.1c" leaves of M2.1.
	Covers []string
	// Feature is set where several nodes share an increment that is not
	// sliced yet (M4.x): the words of its scope that name this one.
	Feature string
	// Backlog are the titles of the docs/BACKLOG.md entries of a node no
	// increment has. The test checks that they exist.
	Backlog []string
	// Deferred marks a backlog node put off with no date.
	Deferred bool
	Wonder   bool
	// Stated are the prerequisites the docs give, with where; Inferred
	// the ones that are our reading.
	Stated   map[string]string
	Inferred []string
}

// A tech's state.
const (
	Researched  = "researched"
	Researching = "researching"
	Available   = "available"
	Locked      = "locked"
	Deferred    = "deferred"
)

// Tree is the tech tree page: the nodes with their states, laid out.
type Tree struct {
	Ages          []*TechAge
	Lanes         []*TechLane
	Nodes         []*Tech
	Edges         []TechEdge
	Width, Height int
	Current       *TechAge
	Done          int
	Now           []*Tech // being researched
	States        []TechCount
}

// TechCount is how many techs are in a state.
type TechCount struct {
	State string
	N     int
}

// TechAge is a column of the map.
type TechAge struct {
	ID, Name    string
	N           int // its place, from 0
	Left, Width int
	Done        int
	Nodes       []*Tech
}

// TechLane is a band of the map.
type TechLane struct {
	ID, Name    string
	Top, Height int
	rows, first int
}

// Tech is a node with what the plan says of it.
type Tech struct {
	*TechNode
	State       string
	Age         *TechAge
	LaneName    string
	Units       []TechUnit
	UnitsDone   int
	UnitsAll    int // the parts that count: not the deferred, unless all are
	Needs       []TechNeed
	Unlocks     []*Tech
	Before      []string // the unfinished increments the plan builds first
	X, Y        int
	col, row    int
	lane, depth int
}

// TechNeed is a prerequisite. Source says where the docs state it, and is
// empty for an inferred one.
type TechNeed struct {
	*Tech
	Source string
}

// TechUnit is a part of a tech: a slice, a merged part of an increment
// that has no slices, an increment, or a backlog entry.
type TechUnit struct {
	ID, Name, Status string
	PRs              []int
}

// TechEdge is a connector: an SVG path of horizontal and vertical lines.
type TechEdge struct {
	From, To, Path string
	Gold           bool
}

// Percent is the share of the tech's parts that are done.
func (t *Tech) Percent() int {
	if len(t.Units) == 0 {
		return 0
	}
	return t.UnitsDone * 100 / t.UnitsAll
}

// IDs are the ids of ts, for a data attribute.
func techIDs(ts []*Tech) string {
	var ids []string
	for _, t := range ts {
		ids = append(ids, t.ID)
	}
	return strings.Join(ids, " ")
}

// NeedIDs and UnlockIDs are the tech's neighbors on the map.
func (t *Tech) NeedIDs() string {
	var ts []*Tech
	for _, n := range t.Needs {
		ts = append(ts, n.Tech)
	}
	return techIDs(ts)
}
func (t *Tech) UnlockIDs() string { return techIDs(t.Unlocks) }

// loadTech reads a data file.
func loadTech(b []byte) (*TechData, error) {
	d := &TechData{}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(d); err != nil {
		return nil, fmt.Errorf("techtree.json: %w", err)
	}
	return d, nil
}

var techID = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// milestone is the age an increment id belongs to: M3.10a and M3 are M3's.
func milestone(id string) string {
	id, _, _ = strings.Cut(id, ".")
	return id
}

// covers reports whether the PLAN.md id ref takes in id: the same, or
// id goes on from it with a slice's letter or a part's number.
func covers(ref, id string) bool {
	rest, ok := strings.CutPrefix(id, ref)
	if !ok || rest == "" {
		return ok
	}
	last := ref[len(ref)-1]
	if last >= 'a' && last <= 'z' && last != 'x' {
		return rest[0] >= '0' && rest[0] <= '9' // M3.1c takes in c1
	}
	return rest[0] >= 'a' && rest[0] <= 'z' // M3.1 takes in a, never M3.10
}

// units are the parts of inc: its slices (those under "## Planned:" before
// it starts), else its merged parts, each done, and until it is done the
// increment itself, for what is still to come.
func units(inc *Increment) []TechUnit {
	var out []TechUnit
	list := inc.Slices
	if len(list) == 0 {
		list = inc.Planned
	}
	for _, s := range list {
		out = append(out, TechUnit{ID: inc.ID + s.Letter, Name: s.Name, Status: s.Status, PRs: s.PRs})
	}
	if len(out) > 0 {
		return out
	}
	for _, pr := range inc.PRs {
		if pr.Unplanned {
			continue
		}
		if i := slices.IndexFunc(out, func(u TechUnit) bool { return u.ID == pr.Inc }); i >= 0 {
			out[i].PRs = append(out[i].PRs, pr.Num)
			continue
		}
		out = append(out, TechUnit{ID: pr.Inc, Name: pr.What, Status: "done", PRs: []int{pr.Num}})
	}
	if len(out) > 0 && statusClass(inc.Status) == "done" {
		return out
	}
	rest := TechUnit{ID: inc.ID, Name: inc.Text(), Status: inc.Status}
	if i := slices.IndexFunc(out, func(u TechUnit) bool { return u.ID == inc.ID }); i >= 0 {
		rest.PRs = out[i].PRs // merged under the increment's own id
		out = slices.Delete(out, i, i+1)
	}
	return append(out, rest)
}

// buildTree joins the plan and the data, checks the graph, works out each
// tech's state and lays the map out. It returns every problem it finds:
// an increment or a slice with no node, a prerequisite that names no node
// or a later age, a cycle, a row under "## Planned:" that cannot be read.
func buildTree(p *Plan, d *TechData) (*Tree, error) {
	errs := slices.Clone(p.PlannedErrs)
	bad := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	t := &Tree{}
	ageOf := map[string]*TechAge{}
	for i, a := range d.Ages {
		age := &TechAge{ID: a.ID, Name: a.Name, N: i}
		t.Ages = append(t.Ages, age)
		ageOf[a.ID] = age
	}
	laneOf := map[string]int{}
	for i, l := range d.Lanes {
		t.Lanes = append(t.Lanes, &TechLane{ID: l.ID, Name: l.Name})
		laneOf[l.ID] = i
	}
	byID := map[string]*Tech{}
	for _, n := range d.Nodes {
		if !techID.MatchString(n.ID) || byID[n.ID] != nil {
			bad("node %q: the id is not lower-case words, or is there twice", n.ID)
			continue
		}
		x := &Tech{TechNode: n}
		lane, ok := laneOf[n.Lane]
		if !ok {
			bad("%s: no lane %q", n.ID, n.Lane)
			continue
		}
		x.lane, x.LaneName = lane, t.Lanes[lane].Name
		id := ""
		for i, ref := range n.Covers {
			if m := milestone(ref); i == 0 {
				id = m
			} else if m != id {
				bad("%s: covers %s and %s, of two milestones", n.ID, n.Covers[0], ref)
			}
		}
		if x.Age = ageOf[id]; x.Age == nil {
			bad("%s: no age %q", n.ID, id)
			continue
		}
		byID[n.ID] = x
		t.Nodes = append(t.Nodes, x)
	}
	errs = append(errs, t.assign(p, d)...)

	// The graph.
	for _, x := range t.Nodes {
		for _, y := range t.Nodes { // the data's order, not the map's
			src, stated := x.Stated[y.ID]
			inferred := slices.Contains(x.Inferred, y.ID)
			if stated && inferred {
				bad("%s: %s is both stated and inferred", x.ID, y.ID)
			}
			if stated && src == "" {
				bad("%s: %s is stated, but not where", x.ID, y.ID)
			}
			if !stated && !inferred {
				continue
			}
			if y.Age.N > x.Age.N {
				bad("%s: its prerequisite %s is of a later age", x.ID, y.ID)
			}
			x.Needs = append(x.Needs, TechNeed{y, src})
			y.Unlocks = append(y.Unlocks, x)
		}
		for id := range x.Stated {
			if byID[id] == nil {
				bad("%s: the prerequisite %q is no node", x.ID, id)
			}
		}
		for _, id := range x.Inferred {
			if byID[id] == nil {
				bad("%s: the prerequisite %q is no node", x.ID, id)
			}
		}
	}
	order, cycle := topo(t.Nodes)
	if cycle != "" {
		bad("the prerequisites go in a circle: %s", cycle)
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	for _, x := range order {
		x.setState()
	}
	t.sum()
	t.layout(order)
	return t, nil
}

// assign gives each tech its parts of the plan.
func (t *Tree) assign(p *Plan, d *TechData) (errs []error) {
	bad := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	used := map[string]bool{}
	var unfinished []string
	for _, inc := range p.Increments {
		if reason, ok := d.Ignore[inc.ID]; ok {
			if reason == "" {
				bad("%s is ignored without a reason", inc.ID)
			}
			used[inc.ID] = true
			continue
		}
		for _, u := range units(inc) {
			var ref string
			var owners []*Tech
			for _, x := range t.Nodes {
				for _, r := range x.Covers {
					switch {
					case !covers(r, u.ID) || len(r) < len(ref):
					case len(r) > len(ref):
						ref, owners = r, []*Tech{x}
					default:
						owners = append(owners, x)
					}
				}
			}
			used[ref] = true
			if len(owners) == 0 {
				bad("%s (%s) has no node in techtree.json: add it to one's covers", u.ID, clip(u.Name, 40))
			}
			for _, x := range owners {
				v := u
				if x.Feature != "" {
					if u.ID != inc.ID {
						bad("%s: %s has slices now: cover the slices, and drop the feature", x.ID, inc.ID)
					}
					if !strings.Contains(inc.Scope, x.Feature) {
						bad("%s: %s's scope does not name %q", x.ID, inc.ID, x.Feature)
					}
					v.Name = x.Feature
				} else if len(owners) > 1 {
					bad("%s: %s is covered by another node too, and it has no feature", x.ID, u.ID)
				}
				x.Units = append(x.Units, v)
				for _, b := range unfinished {
					if b != inc.ID && !slices.Contains(x.Before, b) {
						x.Before = append(x.Before, b)
					}
				}
			}
		}
		if statusClass(inc.Status) != "done" {
			unfinished = append(unfinished, inc.ID)
		}
	}
	for id := range d.Ignore {
		if !used[id] {
			bad("%s is ignored, but the plan has no such increment", id)
		}
	}
	for _, x := range t.Nodes {
		for _, r := range x.Covers {
			if !used[r] {
				bad("%s: covers %s, which the plan does not have", x.ID, r)
			}
		}
		for _, title := range x.Backlog {
			x.Units = append(x.Units, TechUnit{Name: title, Status: "in the backlog"})
		}
	}
	return errs
}

// topo orders nodes so that each comes after its prerequisites, in the
// data's order otherwise, and sets their depth within their age. With a
// cycle it names one instead.
func topo(nodes []*Tech) (order []*Tech, cycle string) {
	state := map[*Tech]int{} // 1: on the path, 2: ordered
	var path []string
	var visit func(*Tech)
	visit = func(x *Tech) {
		if cycle != "" || state[x] == 2 {
			return
		}
		path = append(path, x.ID)
		if state[x] == 1 {
			cycle = strings.Join(path[slices.Index(path, x.ID):], " → ")
			return
		}
		state[x] = 1
		for _, n := range x.Needs {
			visit(n.Tech)
			if n.Age == x.Age {
				x.depth = max(x.depth, n.depth+1)
			}
		}
		path = path[:len(path)-1]
		state[x] = 2
		order = append(order, x)
	}
	for _, x := range nodes {
		visit(x)
	}
	return order, cycle
}

// setState works out x's state, its prerequisites' being known.
func (x *Tech) setState() {
	started, deferred := false, 0
	for _, u := range x.Units {
		switch statusClass(u.Status) {
		case "done":
			x.UnitsDone++
			started = true
		case "now":
			started = true
		}
		if strings.EqualFold(u.Status, "deferred") {
			deferred++
		}
	}
	x.UnitsAll = len(x.Units)
	if deferred < x.UnitsAll {
		x.UnitsAll -= deferred
		deferred = 0
	}
	switch {
	case x.UnitsAll > 0 && x.UnitsDone == x.UnitsAll:
		x.State = Researched
	case started:
		x.State = Researching
	case deferred > 0 || x.Deferred:
		x.State = Deferred
	case slices.ContainsFunc(x.Needs, func(n TechNeed) bool { return n.State != Researched }):
		x.State = Locked
	default:
		x.State = Available
	}
}

// sum counts the states and finds the current age: the first with a tech
// being researched, else the first with one left to research.
func (t *Tree) sum() {
	for _, s := range []string{Researched, Researching, Available, Locked, Deferred} {
		c := TechCount{State: s}
		for _, x := range t.Nodes {
			if x.State == s {
				c.N++
			}
		}
		t.States = append(t.States, c)
	}
	t.Done = t.States[0].N
	var open *TechAge
	for _, a := range t.Ages {
		for _, x := range t.Nodes {
			if x.Age != a {
				continue
			}
			a.Nodes = append(a.Nodes, x)
			switch x.State {
			case Researched:
				a.Done++
			case Researching:
				t.Now = append(t.Now, x)
				if t.Current == nil {
					t.Current = a
				}
			case Available, Locked:
				if open == nil {
					open = a
				}
			}
		}
	}
	if t.Current == nil {
		t.Current = open
	}
	if t.Current == nil {
		t.Current = t.Ages[len(t.Ages)-1]
	}
}

// Find is what the search looks through: the tech's words, in lower case.
func (t *Tech) Find() string {
	words := []string{t.Name, t.Benefit, t.LaneName, t.Age.Name}
	for _, u := range t.Units {
		words = append(words, u.ID, u.Name)
	}
	return strings.ToLower(strings.ReplaceAll(strings.Join(words, " "), "`", ""))
}

// Corners is one for each corner of the frame.
func (t *Tree) Corners() [4]struct{} { return [4]struct{}{} }

// joinAnd writes a list as text: "a", "a and b", "a, b and c".
func joinAnd(s []string) string {
	if len(s) < 2 {
		return strings.Join(s, "")
	}
	return strings.Join(s[:len(s)-1], ", ") + " and " + s[len(s)-1]
}
