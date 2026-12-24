package main

import (
	"fmt"
	"slices"
)

// The map's measures, in CSS pixels at 100%.
const (
	techCardW  = 204
	techCardH  = 74
	techLabelW = 132 // the lane names' column
	techHeadH  = 92  // the age banners' row
	techGutter = 26  // the least space between two columns
	techGap    = 22  // the least space between two rows
	techTrack  = 7   // between two connectors side by side
	techLane   = 14  // more space above a lane, for the line that starts it
)

// span is a stretch of a connector that takes a track of its own in a
// gutter or a channel: from lo to hi, for the tech net it starts from.
type span struct {
	net    *Tech
	lo, hi int
	track  int
}

// tracks holds the connectors of one gutter (between two columns) or
// channel (between two rows). A tech's connectors share one track, so that
// they read as a trunk with branches.
type tracks struct {
	spans []*span
	n     int
}

// add makes room for net from a to b, widening the span it has.
func (t *tracks) add(net *Tech, a, b int) {
	lo, hi := min(a, b), max(a, b)
	for _, s := range t.spans {
		if s.net == net {
			s.lo, s.hi = min(s.lo, lo), max(s.hi, hi)
			return
		}
	}
	t.spans = append(t.spans, &span{net: net, lo: lo, hi: hi})
}

// assign gives each span the first track where it meets no other.
func (t *tracks) assign(margin int) {
	slices.SortStableFunc(t.spans, func(a, b *span) int { return a.lo - b.lo })
	var end []int
	for _, s := range t.spans {
		i := slices.IndexFunc(end, func(e int) bool { return e+margin < s.lo })
		if i < 0 {
			i = len(end)
			end = append(end, 0)
		}
		end[i], s.track = s.hi, i
	}
	t.n = len(end)
}

// at is the offset of net's track from the middle of the tracks.
func (t *tracks) at(net *Tech) int {
	for _, s := range t.spans {
		if s.net == net {
			return s.track*techTrack - (t.n-1)*techTrack/2
		}
	}
	return 0
}

// layout places the cards on a grid, a column for each step within an age
// and as many rows in a lane as it needs, and draws the connectors in the
// space between them: down the gutters between columns, and along the
// channels between rows. No line runs through a card, and lines from two
// techs never lie on each other.
func (t *Tree) layout(order []*Tech) {
	// Columns.
	first, cols := make([]int, len(t.Ages)), 0
	for i, a := range t.Ages {
		first[i] = cols
		deep := 0
		for _, x := range a.Nodes {
			x.col = cols + x.depth
			deep = max(deep, x.depth)
		}
		cols += deep + 1
	}
	// Rows: near the prerequisites, in the lane.
	type cell struct{ lane, col int }
	load := map[cell]int{}
	for _, x := range t.Nodes {
		load[cell{x.lane, x.col}]++
	}
	rows := 0
	for i, l := range t.Lanes {
		l.first, l.rows = rows, 1
		for c, n := range load {
			if c.lane == i {
				l.rows = max(l.rows, n)
			}
		}
		rows += l.rows
	}
	taken := map[[2]int]bool{}
	for _, x := range order {
		l := t.Lanes[x.lane]
		want := l.first
		for _, n := range x.Needs { // the last prerequisite in the lane
			if n.lane == x.lane {
				want = n.row
			}
		}
		x.row = -1
		for r := l.first; r < l.first+l.rows; r++ {
			if !taken[[2]int{r, x.col}] && (x.row < 0 || dist(r, want) < dist(x.row, want)) {
				x.row = r
			}
		}
		taken[[2]int{x.row, x.col}] = true
	}

	// The channel each connector to a column further on takes: the one
	// beside its card nearer to where it comes from. Channel r is above
	// row r.
	channel := func(from, to *Tech) int {
		if from.row > to.row {
			return to.row + 1
		}
		return to.row
	}
	channels := make([]tracks, rows+1)
	for _, x := range t.Nodes {
		for _, y := range x.Unlocks {
			if y.col > x.col+1 {
				channels[channel(x, y)].add(x, x.col, y.col-1)
			}
		}
	}
	rowY, chanY := make([]int, rows), make([]int, rows+1)
	y := techHeadH
	for r := range channels {
		channels[r].assign(0)
		if slices.ContainsFunc(t.Lanes, func(l *TechLane) bool { return l.first == r }) {
			y += techLane
		}
		h := techGap + channels[r].n*techTrack
		chanY[r] = y + h/2
		y += h
		if r < rows {
			rowY[r] = y
			y += techCardH
		}
	}
	t.Height = y
	for i, l := range t.Lanes {
		l.Top = techHeadH
		if i > 0 {
			l.Top = rowY[l.first-1] + techCardH + techLane - 2
			t.Lanes[i-1].Height = l.Top - t.Lanes[i-1].Top
		}
		l.Height = t.Height - l.Top
	}

	// Where each connector ends on its card. Lines leave a card at its
	// middle, so one that ends there must come straight from the card
	// before it, or the two would share a stretch of the gutter.
	ends := map[[2]*Tech]int{}
	mid := techCardH / 2
	for _, x := range t.Nodes {
		needs := slices.Clone(x.Needs)
		slices.SortStableFunc(needs, func(a, b TechNeed) int { return a.row - b.row })
		for i, n := range needs {
			// Spread over the card but for the 16 px around its middle.
			off := (techCardH - 16) * (i + 1) / (len(needs) + 1)
			switch {
			case n.row == x.row && n.col == x.col-1:
				off = mid // straight
			case off > mid-8 || off == mid-8 && n.row > x.row:
				off += 16
			}
			ends[[2]*Tech{n.Tech, x}] = rowY[x.row] + off
		}
	}

	// The gutters. Gutter c is after column c.
	gutters := make([]tracks, cols)
	for _, x := range t.Nodes {
		out := rowY[x.row] + mid
		for _, y := range x.Unlocks {
			end := ends[[2]*Tech{x, y}]
			if y.col == x.col+1 {
				gutters[x.col].add(x, out, end)
				continue
			}
			ch := channel(x, y)
			line := chanY[ch] + channels[ch].at(x)
			gutters[x.col].add(x, out, line)
			gutters[y.col-1].add(x, line, end)
		}
	}
	colX, gutX := make([]int, cols), make([]int, cols)
	at := techLabelW + techGutter
	for c := range gutters {
		gutters[c].assign(5)
		colX[c] = at
		w := techGutter + gutters[c].n*techTrack
		gutX[c] = at + techCardW + w/2
		at += techCardW + w
	}
	t.Width = at
	for i, a := range t.Ages {
		a.Left = colX[first[i]] - techGutter/2
		if i > 0 {
			a.Left = colX[first[i]] - (colX[first[i]]-colX[first[i]-1]-techCardW)/2
			t.Ages[i-1].Width = a.Left - t.Ages[i-1].Left
		}
		a.Width = t.Width - a.Left
	}
	for _, x := range t.Nodes {
		x.X, x.Y = colX[x.col], rowY[x.row]
	}
	for _, x := range t.Nodes {
		for _, y := range x.Unlocks {
			end := ends[[2]*Tech{x, y}]
			g := gutX[x.col] + gutters[x.col].at(x)
			d := fmt.Sprintf("M%d %dH%d", x.X+techCardW, x.Y+mid, g)
			if y.col > x.col+1 {
				ch := channel(x, y)
				d += fmt.Sprintf("V%dH%d", chanY[ch]+channels[ch].at(x), gutX[y.col-1]+gutters[y.col-1].at(x))
			}
			d += fmt.Sprintf("V%dH%d", end, y.X)
			t.Edges = append(t.Edges, TechEdge{From: x.ID, To: y.ID, Path: d, Gold: x.State == Researched && y.State == Researched})
		}
	}
	// Gold lines are drawn last, over the others where they cross.
	slices.SortStableFunc(t.Edges, func(a, b TechEdge) int {
		switch {
		case a.Gold == b.Gold:
			return 0
		case b.Gold:
			return -1
		}
		return 1
	})
}

func dist(a, b int) int { return max(a-b, b-a) }
