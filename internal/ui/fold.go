package ui

import (
	"strconv"

	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// Folding long messages (docs/DESIGN.md §8.5, "Long messages"; slice
// M3.4a2, docs/briefs/M3.4a2.md): a message or notice whose body is over
// foldOver lines as drawn at the pane's width shows its first foldKeep
// lines and a marker row. The message menu (Enter, or a second tap) unfolds
// it and folds it again; the state is the Shell's, for the run.

const (
	foldOver = 30 // B1: more body lines than this fold
	foldKeep = 10 // and show this many
)

// foldKey names an unfolded message or notice: its room and item key (a
// message's message_id, B5).
type foldKey struct {
	ref roomRef
	key itemKey
}

// foldBack is the view before the last unfold and the top row it left, so
// that folding again with no move since puts the pane back (B7).
type foldBack struct {
	ok   bool
	ref  roomRef
	sel  itemKey
	w, n int
	// before: the view as it was (the pane's anchor, or the newest rows).
	anchor           itemKey
	delta            int
	anchored, bottom bool
	// after: the top row the unfold left.
	aAnchor   itemKey
	aDelta    int
	aAnchored bool
}

// foldable reports an item the fold applies to (B3): a message of the
// room's view that is not a tombstone, and the server's notices. A state
// row, an outbox row (a post that waits or was sent) and a command's echo
// are blocks, and the client's own notices (own) are not the server's:
// none of them fold.
func (it *item) foldable() bool {
	return !it.block() && !it.own && (it.notice || !it.row.Msg.Deleted)
}

// quoteRows is how many of an item's first body rows are its reply quote.
func (it *item) quoteRows() int {
	if !it.notice && it.row.Msg.ReplyTo != 0 && !it.row.Msg.Deleted {
		return 1
	}
	return 0
}

// foldLines is the body rows the cache holds for an item at width w, how
// many of the first are its reply quote, and whether it folds (B1, B4):
// over foldOver body lines, folded or not.
func (m *Shell) foldLines(p *paneData, it *item, w int) ([]render.Line, int, bool) {
	lines := m.body(p, it, w)
	return lines, it.quoteRows(), it.foldsAt(len(lines))
}

// foldsAt reports whether an item whose body has n rows folds (B1).
func (it *item) foldsAt(n int) bool { return it.foldable() && n-it.quoteRows() > foldOver }

// foldShown is how many of the n rows of an item's body the pane draws: all
// of them, or where it is folded the first foldKeep after the reply quote.
func (m *Shell) foldShown(it *item, n int) int {
	if !it.foldsAt(n) || m.unfolded[foldKey{m.cur, it.key}] {
		return n
	}
	return it.quoteRows() + foldKeep
}

// foldBody is the body rows the pane draws for an item at width w, and how
// many body lines the marker row stands for (0: none hidden). The cached
// body is sliced, never rendered again (B1).
// N170: the lines past the tenth are hidden with all they hold, cards,
// an `append`'s label and an `(edited)` line among them, and the marker
// counts them.
func (m *Shell) foldBody(p *paneData, it *item, w int) ([]render.Line, int) {
	lines := m.body(p, it, w)
	n := m.foldShown(it, len(lines))
	return lines[:n], len(lines) - n
}

// folds reports an item that folds at width w (B4), folded or not.
func (m *Shell) folds(p *paneData, it *item, w int) bool {
	_, _, over := m.foldLines(p, it, w)
	return over
}

// foldRow is the marker row (B2): behind the gutter like a body line, in
// the faint style: `… 42 more lines · Enter`.
func (m *Shell) foldRow(hidden int) line {
	g := m.glyphs()
	gut := seg{text: sanitize.Line(m.gutterGlyph() + " "), st: stFaint, gutter: true}
	return line{gut, glyph(g.ell+" "+strconv.Itoa(hidden)+" more lines"+g.sep+"Enter", stFaint)}
}

// foldHint is `Enter unfold` or `Enter fold` on a selected message that
// folds, "" for any other row. The message menu's first row follows it
// (foldWords; M4.1e2, B8).
func (m *Shell) foldHint() string {
	it := m.selItem()
	w, _ := m.paneSize()
	if it == nil || w <= 0 {
		return ""
	}
	p := m.panes[m.cur]
	if p == nil || !m.folds(p, it, w) {
		return ""
	}
	if m.unfolded[foldKey{m.cur, it.key}] {
		return "Enter fold"
	}
	return "Enter unfold"
}

// toggleFold is the menu's Unfold or Fold row on a message or notice that
// folds (M3.4a2 B4; M4.1e2, B6): it unfolds a folded one, keeping the view's top row
// (B6), and folds an unfolded one, putting the view back when it has not
// moved since the unfold (B7). It says whether the item folds.
func (m *Shell) toggleFold() bool {
	w, n := m.paneSize()
	it := m.selItem()
	p := m.panes[m.cur]
	if it == nil || p == nil || w <= 0 || n <= 0 || !m.folds(p, it, w) {
		return false
	}
	sel := it.key
	items := m.items()
	k := index(items, sel)
	c := m.viewLayout(w, n)
	if len(c.first) != len(items) {
		return false
	}
	fk := foldKey{m.cur, sel}
	m.pv.stay, m.pv.asked = stayRow{}, stayRow{}
	if m.unfolded[fk] {
		m.foldAgain(c, k, fk, w, n)
		return true
	}
	// B6: the rows above the message stay, so its header stays on its
	// screen row; a pane at its newest rows is held where it is.
	before := foldBack{ok: true, ref: m.cur, sel: sel, w: w, n: n,
		anchor: m.pv.anchor, delta: m.pv.delta, anchored: m.pv.anchored, bottom: m.pv.bottom}
	m.setTop(c, m.paneTop(c, n))
	m.pv.bottom = false
	if m.unfolded == nil {
		m.unfolded = map[foldKey]bool{}
	}
	m.unfolded[fk] = true
	m.lay = nil
	m.pv.moved = true
	m.foldBack = before // settle keeps the header where it is while it holds
	m.settle()
	m.foldBack.aAnchor, m.foldBack.aDelta, m.foldBack.aAnchored = m.pv.anchor, m.pv.delta, m.pv.anchored
	return true
}

// foldAgain folds item k again (B7): where the view has not moved since the
// unfold it goes back to where it was; otherwise the header keeps its
// screen row, or becomes the top row when it is above the view.
func (m *Shell) foldAgain(c *paneLayout, k int, fk foldKey, w, n int) {
	b := m.foldBack
	delete(m.unfolded, fk)
	m.foldBack = foldBack{}
	m.lay = nil
	m.pv.moved = true
	if b.ok && b.ref == m.cur && b.sel == fk.key && b.w == w && b.n == n &&
		m.pv.anchored == b.aAnchored && m.pv.anchor == b.aAnchor && m.pv.delta == b.aDelta {
		m.pv.anchor, m.pv.delta, m.pv.anchored, m.pv.bottom = b.anchor, b.delta, b.anchored, b.bottom
		m.settle()
		return
	}
	top := m.paneTop(c, n)
	if f := c.first[k]; f >= 0 && f < top {
		top = f
	}
	m.setTop(c, top)
	m.pv.bottom = false
	m.settle()
}
