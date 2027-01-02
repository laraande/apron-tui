package ui

import (
	"strconv"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// The box of a menu that opens at a row: a message's (msgmenu.go) and a
// person's in the member list (membermenu.go): where it goes, how it is
// drawn and what a cell of it holds.

// menuBox places a box of rows rows, with their choice sel, that starts at
// column x and is bw wide: where at says, which is given the box's height,
// else at the bottom of the avail rows above the status bar. Where they
// don't all fit it shows k of them from top; its bottom border is then off
// the box's lines.
func menuBox(x, bw, rows, sel, avail int, at func(bh int) (y int, ok bool)) (b box, top, k int) {
	b = box{x: x, bw: bw}
	k = rows
	bh := rows + 2
	y, ok := at(bh)
	switch {
	case ok:
		b.y = y
	case bh <= avail:
		b.y = avail - bh
	case rows+1 <= avail:
		b.y = avail - rows - 1
	default:
		k = max(avail-1, 0)
		b.y = 0
		top = max(sel-k+1, 0)
	}
	b.bh = k + 2
	return b, top, k
}

// drawMenu draws box b of menuBox over a w × h screen: the title, cut to
// the room it is given, the count where only some of the rows show, and
// the rows, each row(i, inner) cells wide.
func (m *Shell) drawMenu(out []line, w, h int, b box, top, k, rows int, title func(room int) sanitize.Safe, row func(i, inner int) line) {
	g := m.glyphs()
	inner := b.bw - 2
	if inner < 1 {
		return
	}
	f := boxFrame{st: stPlain}
	if k < rows {
		dash := "–"
		if m.opts.ASCII {
			dash = "-"
		}
		f.right = " " + strconv.Itoa(top+1) + dash + strconv.Itoa(top+k) + " of " + strconv.Itoa(rows) + " "
	}
	f.title = " " + title(max(b.bw-6-sanitize.StringWidth(f.right), 0)).String() + " "
	for _, s := range []string{" Enter or its letter" + g.sep + "Esc ", " Enter" + g.sep + "Esc "} {
		if sanitize.StringWidth(s) <= b.bw-3 {
			f.footer = s
			break
		}
	}
	var lines []line
	for i := top; i < top+k && i < rows; i++ {
		lines = append(lines, row(i, inner))
	}
	m.drawBox(out[:min(max(h-1, 0), len(out))], w, b, f, lines)
}

// The cells of a menu's box that are no row (boxCell).
const (
	menuBorder  = -1
	menuOutside = -2
)

// boxCell is what cell x, y holds of box b of menuBox, above the avail
// rows' end: a row's number, its border or what is outside it.
func boxCell(b box, top, k, rows, avail, x, y int) int {
	switch {
	case x < b.x || x >= b.x+b.bw || y < b.y || y >= b.y+b.bh || y >= avail:
		return menuOutside
	case x == b.x || x == b.x+b.bw-1 || y == b.y || y > b.y+k:
		return menuBorder
	}
	if i := top + y - b.y - 1; i < rows {
		return i
	}
	return menuBorder
}
