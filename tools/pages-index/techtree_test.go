package main

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// realTree is the tech tree of docs/PLAN.md and techtree.json.
func realTree(t *testing.T) (*Tree, *TechData) {
	t.Helper()
	src, err := os.ReadFile("../../docs/PLAN.md")
	if err != nil {
		t.Fatal(err)
	}
	p, err := ParsePlan(string(src))
	if err != nil {
		t.Fatal(err)
	}
	d, err := loadTech(techData)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := buildTree(p, d)
	if err != nil {
		t.Fatalf("docs/PLAN.md and tools/pages-index/techtree.json do not fit; fix the data file:\n%v", err)
	}
	return tree, d
}

// The real plan and the data file fit: each increment and slice has a
// node, each prerequisite is one, and there is no cycle (buildTree). The
// page has what each node names.
func TestRealTree(t *testing.T) {
	tree, _ := realTree(t)
	checkMap(t, tree)
	icons, err := os.ReadFile("techicons.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range tree.Nodes {
		if !strings.Contains(string(icons), `id="i-`+x.Icon+`"`) {
			t.Errorf("%s: no icon %q in techicons.tmpl", x.ID, x.Icon)
		}
		if x.Name == "" || x.Benefit == "" {
			t.Errorf("%s has no name or no benefit", x.ID)
		}
	}
}

// Each backlog node names entries docs/BACKLOG.md still has: when one is
// done or dropped, its node goes, or moves to the increment that took it.
// A deferred one is deferred there too.
func TestTreeBacklog(t *testing.T) {
	_, d := realTree(t)
	src, err := os.ReadFile("../../docs/BACKLOG.md")
	if err != nil {
		t.Fatal(err)
	}
	entries := map[string]string{}
	for _, e := range strings.Split(string(src), "\n### ")[1:] {
		title, body, _ := strings.Cut(e, "\n")
		entries[title] = strings.Join(strings.Fields(body), " ")
	}
	for _, n := range d.Nodes {
		said := false
		for _, title := range n.Backlog {
			body, ok := entries[title]
			if !ok {
				t.Errorf("%s: docs/BACKLOG.md has no entry %q: update the node in techtree.json", n.ID, title)
			}
			said = said || strings.Contains(body, "deferred indefinitely")
		}
		if n.Deferred != said {
			t.Errorf("%s: deferred is %v in techtree.json, and %v in docs/BACKLOG.md", n.ID, n.Deferred, said)
		}
	}
}

// techPlan is a small plan: M1 done in merged parts, M2 in progress, M3
// planned with labeled rows, M4.x not sliced, M5 tooling.
const techPlan = "## Increments\n\n| Inc | Scope | Try | Status |\n|---|---|---|---|\n" +
	"| **M1.1** | one | x | done |\n| **M2.1** | two | x | in progress |\n| **M3.1** | three | x | next |\n" +
	"| **M4.x** | `/upload`; a list | x | next |\n| **M5** | tools | x | done |\n" +
	"## Done\n### M1\n| #1 | M1.1a | base | c |\n| #2 | M1.1b | more | c |\n| #3 | (fix) | a fix | c |\n" +
	"## Now: M2.1\n| **a1** x | s | c | done | #4 |\n| **a2** y | s | c | in review | #5 |\n| **b** z | s | c | planned | |\n" +
	"## Planned: M3.1\n| **M3.1a** p | s | c | planned | |\n| **M3.1b** q | s | c | planned | |\n"

const techJSON = `{"ages":[{"id":"M1","name":"One"},{"id":"M2","name":"Two"},{"id":"M3","name":"Three"},{"id":"M4","name":"Four"},{"id":"M5","name":"Five"},{"id":"","name":"Last"}],
"lanes":[{"id":"l","name":"Lane"}],"ignore":{"M5":"tooling"},"nodes":[
{"id":"base","name":"Base","lane":"l","covers":["M1.1"]},
{"id":"more","name":"More","lane":"l","covers":["M1.1b"],"inferred":["base"]},
{"id":"a","name":"A","lane":"l","covers":["M2.1a"],"stated":{"more":"PLAN.md"}},
{"id":"b","name":"B","lane":"l","covers":["M2.1"],"inferred":["more"]},
{"id":"p","name":"P","lane":"l","covers":["M3.1a"],"inferred":["b"]},
{"id":"q","name":"Q","lane":"l","covers":["M3.1"]},
{"id":"up","name":"Up","lane":"l","covers":["M4.x"],"feature":"` + "`/upload`" + `","inferred":["base"]},
{"id":"list","name":"List","lane":"l","covers":["M4.x"],"feature":"a list","inferred":["a"]},
{"id":"late","name":"Late","lane":"l","backlog":["Some entry"],"deferred":true}]}`

// smallTree builds the tree of a plan and a data file.
func smallTree(t *testing.T, plan, data string) (*Tree, error) {
	t.Helper()
	p, err := ParsePlan(plan)
	if err != nil {
		t.Fatal(err)
	}
	d, err := loadTech([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	return buildTree(p, d)
}

func TestTreeStates(t *testing.T) {
	tree, err := smallTree(t, techPlan, techJSON)
	if err != nil {
		t.Fatal(err)
	}
	checkMap(t, tree)
	got := map[string]string{}
	for _, x := range tree.Nodes {
		var ids []string
		for _, u := range x.Units {
			ids = append(ids, u.ID+u.Name)
		}
		got[x.ID] = fmt.Sprintf("%s %d/%d %s", x.State, x.UnitsDone, len(x.Units), strings.Join(ids, ","))
	}
	for id, want := range map[string]string{
		"base": "researched 1/1 M1.1abase",        // the fix is no part
		"more": "researched 1/1 M1.1bmore",        // the longer id takes it
		"a":    "researching 1/2 M2.1a1x,M2.1a2y", // in review
		"b":    "available 0/1 M2.1bz",            // what a leaves of M2.1
		"p":    "locked 0/1 M3.1ap",               // b is not done
		"q":    "available 0/1 M3.1bq",            // from the Planned rows
		"up":   "available 0/1 M4.x`/upload`",     // one of two in M4.x
		"list": "locked 0/1 M4.xa list",           // a is not done
		"late": "deferred 0/1 Some entry",         //
	} {
		if got[id] != want {
			t.Errorf("%s: got %q, want %q", id, got[id], want)
		}
	}
	if tree.Current.ID != "M2" || tree.Done != 2 || len(tree.Now) != 1 {
		t.Errorf("current %q, %d done, %d now", tree.Current.ID, tree.Done, len(tree.Now))
	}
	for _, x := range tree.Nodes {
		if want := map[string]string{"up": "M2.1 M3.1", "p": "M2.1"}[x.ID]; want != "" && strings.Join(x.Before, " ") != want {
			t.Errorf("%s: the plan builds %v first, want %s", x.ID, x.Before, want)
		}
	}
	// With nothing in progress the age is the first with a tech left.
	idle := strings.NewReplacer("in progress", "next", "| done | #4", "| planned | #4", "in review", "planned").Replace(techPlan)
	if tree, err = smallTree(t, idle, techJSON); err != nil {
		t.Fatal(err)
	} else if tree.Current.ID != "M2" || len(tree.Now) != 0 {
		t.Errorf("idle: current %q, %d now", tree.Current.ID, len(tree.Now))
	}
}

// A deferred slice is no part left to do: the others decide the state.
func TestTreeDeferredSlice(t *testing.T) {
	for _, c := range []struct{ a1, a2, want string }{
		{"done", "deferred", "researched 1/1"},
		{"in review", "deferred", "researching 0/1"},
		{"planned", "deferred", "available 0/1"},
		{"deferred", "deferred", "deferred 0/2"},
	} {
		plan := strings.NewReplacer("| done | #4", "| "+c.a1+" | #4", "| in review | #5", "| "+c.a2+" | #5").Replace(techPlan)
		tree, err := smallTree(t, plan, techJSON)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range tree.Nodes {
			if got := fmt.Sprintf("%s %d/%d", x.State, x.UnitsDone, x.UnitsAll); x.ID == "a" && got != c.want {
				t.Errorf("a1 %s, a2 %s: got %s, want %s", c.a1, c.a2, got, c.want)
			}
		}
	}
}

// An increment without slices, one of whose parts has merged: that part is
// done, and the increment is still a part of the techs that share it.
func TestTreeMergedPart(t *testing.T) {
	merged := func(id string) string {
		plan := strings.Replace(techPlan, "a list | x | next |", "a list | x | in progress |", 1)
		return strings.Replace(plan, "| #3 |", "### M4\n| #6 | "+id+" | the upload | c |\n| #3 |", 1)
	}
	own := strings.Replace(techJSON, `"covers":["M4.x"],"feature":"`+"`/upload`"+`"`, `"covers":["M4.xa"]`, 1)
	for name, c := range map[string]struct{ plan, data, up, list string }{
		"a part of its own": {merged("M4.xa"), own, "researched 1/1 [6]", "researching 0/1 []"},
		"the whole's id":    {merged("M4.x"), techJSON, "researching 0/1 [6]", "researching 0/1 [6]"},
	} {
		tree, err := smallTree(t, c.plan, c.data)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, x := range tree.Nodes {
			want := map[string]string{"up": c.up, "list": c.list}[x.ID]
			if got := fmt.Sprintf("%s %d/%d %v", x.State, x.UnitsDone, x.UnitsAll, x.Units[0].PRs); want != "" && got != want {
				t.Errorf("%s: %s is %s, want %s", name, x.ID, got, want)
			}
		}
	}
}

// Each way the plan and the data can part is an error that names it.
func TestTreeErrors(t *testing.T) {
	for name, c := range map[string]struct{ plan, data, new, want string }{
		"increment without a node": {plan: "| **M3.1** |", new: "| **M2.2** | new | x | next |\n| **M3.1** |", want: "M2.2 (new) has no node"},
		"slice left over":          {data: `["M2.1"]`, new: `["M2.1c"]`, want: "M2.1b (z) has no node"},
		"covers nothing":           {data: `["M3.1a"]`, new: `["M3.1a","M3.1z"]`, want: "p: covers M3.1z, which the plan does not have"},
		"unknown prerequisite":     {data: `"inferred":["b"]`, new: `"inferred":["nope"]`, want: `p: the prerequisite "nope" is no node`},
		"unknown stated":           {data: `{"more":"PLAN.md"}`, new: `{"nomore":"PLAN.md"}`, want: `a: the prerequisite "nomore" is no node`},
		"cycle":                    {data: `"covers":["M1.1"]}`, new: `"covers":["M1.1"],"inferred":["more"]}`, want: "in a circle: base → more → base"},
		"own prerequisite":         {data: `"covers":["M1.1"]}`, new: `"covers":["M1.1"],"inferred":["base"]}`, want: "in a circle: base → base"},
		"later age":                {data: `"covers":["M1.1"]}`, new: `"covers":["M1.1"],"inferred":["q"]}`, want: "base: its prerequisite q is of a later age"},
		"no source":                {data: `"PLAN.md"`, new: `""`, want: "a: more is stated, but not where"},
		"stated and inferred":      {data: `{"more":"PLAN.md"}`, new: `{"more":"PLAN.md"},"inferred":["more"]`, want: "both stated and inferred"},
		"two owners":               {data: `["M3.1a"]`, new: `["M3.1"]`, want: "covered by another node too"},
		"feature not in the scope": {data: `"feature":"a list"`, new: `"feature":"a map"`, want: `M4.x's scope does not name "a map"`},
		"feature after slicing":    {plan: "## Planned: M3.1\n", new: "## Planned: M3.1\n| **M4.xa** u | s | c | planned | |\n", want: "M4.x has slices now"},
		"two milestones":           {data: `["M3.1a"]`, new: `["M3.1a","M4.x"]`, want: "of two milestones"},
		"id twice":                 {data: `"id":"q"`, new: `"id":"p"`, want: `node "p": the id`},
		"no lane":                  {data: `"name":"Q","lane":"l"`, new: `"name":"Q","lane":"m"`, want: `q: no lane "m"`},
		"no age":                   {data: `{"id":"M3","name":"Three"},`, new: ``, want: `p: no age "M3"`},
		"ignored without a reason": {data: `"tooling"`, new: `""`, want: "M5 is ignored without a reason"},
		"ignored and gone":         {data: `"M5":"tooling"`, new: `"M5":"tooling","M9":"gone"`, want: "M9 is ignored, but"},
	} {
		t.Run(name, func(t *testing.T) {
			plan, data := techPlan, techJSON
			if c.plan != "" {
				if !strings.Contains(plan, c.plan) {
					t.Fatalf("no %q in the plan", c.plan)
				}
				plan = strings.Replace(plan, c.plan, c.new, 1)
			} else {
				if !strings.Contains(data, c.data) {
					t.Fatalf("no %q in the data", c.data)
				}
				data = strings.Replace(data, c.data, c.new, 1)
			}
			if _, err := smallTree(t, plan, data); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want %q", err, c.want)
			}
		})
	}
	if _, err := loadTech([]byte(`{"nodes":[{"id":"a","needs":["b"]}]}`)); err == nil {
		t.Error("an unknown field is read")
	}
}

// The rows under "## Planned:" are read, and one that cannot be is an
// error of the tech tree, the only page that shows them.
func TestPlannedRows(t *testing.T) {
	p, err := ParsePlan(techPlan)
	if err != nil {
		t.Fatal(err)
	}
	inc := p.Increments[2]
	if len(inc.Planned) != 2 || inc.Planned[1].Letter != "b" || inc.Planned[1].Name != "q" || len(inc.Slices) != 0 {
		t.Errorf("M3.1: %+v", inc)
	}
	for row, want := range map[string]string{
		"| **M8.1a** x | s | c | planned | |\n": "M8.1a",
		"| **M3.1c** x | s |\n":                 "want 5",
	} {
		if _, err := smallTree(t, techPlan+row, techJSON); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("the planned row %q: %v", row, err)
		}
	}
}

// Text from the docs and the data is escaped wherever the page shows it.
func TestTreePageEscapes(t *testing.T) {
	evil := `<img src=x onerror=alert(1)>"'`
	d, err := loadTech([]byte(techJSON))
	if err != nil {
		t.Fatal(err)
	}
	d.Nodes[0].Name, d.Nodes[0].Benefit = "N"+evil, "B"+evil
	d.Nodes[2].Stated["more"] = "S" + evil
	d.Lanes[0].Name, d.Ages[0].Name = "L"+evil, "A"+evil
	d.Nodes[8].Backlog[0] = "K" + evil
	p, err := ParsePlan(strings.ReplaceAll(techPlan, "| base |", "| W"+evil+" |"))
	if err != nil {
		t.Fatal(err)
	}
	tree, err := buildTree(p, d)
	if err != nil {
		t.Fatal(err)
	}
	out, err := render("techtree", Page{Repo: "a/b", Plan: p, Tree: tree, Journal: &Journal{}})
	if err != nil {
		t.Fatal(err)
	}
	page := string(out)
	if strings.Contains(page, "<img") {
		t.Error("markup from the docs is on the page as markup")
	}
	for _, s := range []string{"N", "B", "S", "L", "A", "K", "W"} {
		if !strings.Contains(page, s+"&lt;img src=x") {
			t.Errorf("the text %s… is not on the page", s)
		}
	}
	// It is one file: nothing is loaded from elsewhere.
	if m := regexp.MustCompile(`(?i)<link|<script[^>]+src|@import|url\(`).FindString(page); m != "" {
		t.Errorf("the page loads something: %q", m)
	}
	// Every state is a word on its card, not only a color.
	for _, x := range tree.Nodes {
		card := page[strings.Index(page, `id="n-`+x.ID+`"`):]
		card = card[:strings.Index(card, "</button>")]
		if !strings.Contains(strings.ToLower(card[strings.Index(card, "</b>"):]), x.State) {
			t.Errorf("%s's card does not say %s", x.ID, x.State)
		}
	}
}

// The page is written and linked with the real plan, and left out, with
// the old one, for a plan the data does not fit.
func TestTreePageWritten(t *testing.T) {
	site := t.TempDir()
	file := filepath.Join(site, "tech-tree", "index.html")
	if err := run([]string{"-site", site, "-plan", "../../docs/PLAN.md", "-repo", "a/b"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
	links := func() (n int) {
		for _, f := range []string{"index.html", "plan.html"} {
			b, err := os.ReadFile(filepath.Join(site, f))
			if err != nil {
				t.Fatal(err)
			}
			n += strings.Count(string(b), `href="tech-tree/"`)
		}
		return n
	}
	if n := links(); n != 2 {
		t.Errorf("%d links to the tech tree, want one on the front page and one on the plan", n)
	}
	if err := run([]string{"-site", site, "-plan", "testdata/plan.md", "-repo", "a/b"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("a stale tech tree stays (%v)", err)
	}
	if n := links(); n != 0 {
		t.Errorf("%d links to a page that is not there", n)
	}
}

func TestCovers(t *testing.T) {
	for _, c := range []struct {
		ref, id string
		want    bool
	}{
		{"M3.1", "M3.1", true}, {"M3.1", "M3.1a", true}, {"M3.1", "M3.1a2", true}, {"M3.1", "M3.10", false}, {"M3.1", "M3.10a", false},
		{"M3.1a", "M3.1a2", true}, {"M3.1a", "M3.1b", false}, {"M3.1a1", "M3.1a10", false}, {"M4.x", "M4.xa", true}, {"M5", "M5.1", false},
	} {
		if got := covers(c.ref, c.id); got != c.want {
			t.Errorf("covers(%s, %s) = %v", c.ref, c.id, got)
		}
	}
}

// Random graphs lay out as the real one does: see checkMap.
func TestTreeLayoutRandom(t *testing.T) {
	for seed := range uint64(300) {
		r := rand.New(rand.NewPCG(seed, 1))
		tree := &Tree{}
		for i := range 1 + r.IntN(5) {
			tree.Ages = append(tree.Ages, &TechAge{N: i})
		}
		for range 1 + r.IntN(5) {
			tree.Lanes = append(tree.Lanes, &TechLane{})
		}
		for i := range len(tree.Ages) + r.IntN(40) {
			// Every age has a node, as buildTree's real ones do.
			a := tree.Ages[min(i, len(tree.Ages)-1)]
			if i >= len(tree.Ages) {
				a = tree.Ages[r.IntN(len(tree.Ages))]
			}
			x := &Tech{TechNode: &TechNode{ID: "n" + strconv.Itoa(i)}, Age: a, lane: r.IntN(len(tree.Lanes))}
			for _, y := range tree.Nodes {
				if y.Age.N <= a.N && len(x.Needs) < 9 && r.IntN(4) == 0 {
					x.Needs = append(x.Needs, TechNeed{Tech: y})
					y.Unlocks = append(y.Unlocks, x)
				}
			}
			tree.Nodes = append(tree.Nodes, x)
			a.Nodes = append(a.Nodes, x)
		}
		order, _ := topo(tree.Nodes)
		tree.layout(order)
		checkMap(t, tree)
		if t.Failed() {
			t.Fatalf("seed %d", seed)
		}
	}
}

// checkMap checks a laid out map: no two cards touch, each card is inside
// its age and its lane, each connector goes from its card to the other by
// horizontal and vertical lines through no card, and the connectors of two
// techs cross but never lie on each other.
func checkMap(t *testing.T, tree *Tree) {
	t.Helper()
	byID := map[string]*Tech{}
	for i, x := range tree.Nodes {
		byID[x.ID] = x
		if l := tree.Lanes[x.lane]; x.Y < l.Top || x.Y+techCardH > l.Top+l.Height {
			t.Errorf("%s is outside its lane", x.ID)
		}
		if x.X < x.Age.Left || x.X+techCardW > x.Age.Left+x.Age.Width {
			t.Errorf("%s is outside its age", x.ID)
		}
		for _, y := range tree.Nodes[:i] {
			if dist(x.X, y.X) < techCardW+10 && dist(x.Y, y.Y) < techCardH+10 {
				t.Errorf("the cards %s and %s touch", x.ID, y.ID)
			}
		}
	}
	type line struct {
		from           string
		x1, y1, x2, y2 int // x1 <= x2, y1 <= y2
	}
	var lines []line
	step := regexp.MustCompile(`([MHV])(\d+)(?: (\d+))?`)
	want := 0
	for _, x := range tree.Nodes {
		want += len(x.Needs)
	}
	if len(tree.Edges) != want {
		t.Errorf("%d connectors for %d prerequisites", len(tree.Edges), want)
	}
	for _, e := range tree.Edges {
		from, to := byID[e.From], byID[e.To]
		var x, y int
		for i, m := range step.FindAllStringSubmatch(e.Path, -1) {
			n, _ := strconv.Atoi(m[2])
			nx, ny := x, y
			switch m[1] {
			case "M":
				x = n
				y, _ = strconv.Atoi(m[3])
				if i != 0 || x != from.X+techCardW || y <= from.Y || y >= from.Y+techCardH {
					t.Errorf("%s → %s does not start at its card", e.From, e.To)
				}
				continue
			case "H":
				nx = n
			case "V":
				ny = n
			}
			lines = append(lines, line{e.From, min(x, nx), min(y, ny), max(x, nx), max(y, ny)})
			x, y = nx, ny
		}
		if x != to.X || y <= to.Y || y >= to.Y+techCardH {
			t.Errorf("%s → %s does not end at its card", e.From, e.To)
		}
	}
	for i, l := range lines {
		for _, x := range tree.Nodes {
			if l.x2 > x.X && l.x1 < x.X+techCardW && l.y2 > x.Y && l.y1 < x.Y+techCardH {
				t.Errorf("a connector of %s runs through %s", l.from, x.ID)
			}
		}
		for _, m := range lines[:i] {
			if m.from == l.from {
				continue
			}
			flat := l.y1 == l.y2 && m.y1 == m.y2 && l.y1 == m.y1 && min(l.x2, m.x2) > max(l.x1, m.x1)
			tall := l.x1 == l.x2 && m.x1 == m.x2 && l.x1 == m.x1 && min(l.y2, m.y2) > max(l.y1, m.y1)
			if flat || tall {
				t.Errorf("connectors of %s and %s lie on each other", l.from, m.from)
			}
		}
	}
}
