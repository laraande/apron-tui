package ui

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
)

// React to a message (docs/DESIGN.md §8.6, UX-16; slice M3.6a2, brief
// docs/briefs/M3.6a2.md): `+` in selection mode on a message opens the
// REACT mode, a box above the input drawn with the one box (box.go), titled
// `react to <author>`, with my recent emojis on `1`–`5`. A digit hands the
// emoji to the session's React, as an add, or as a remove when it is in my
// set as it will be (B4), and closes the picker; Esc closes it. A dim row
// under the message says `adding 👍…` or `removing 👍…` until the server's
// record arrives (react rows, outbox.go's neighbours: reactRowOf); the
// reactions row itself changes only with that record. The `:` search is
// M3.6a3 (B1).

// recentDefault is the recent list before the run's first reaction.
var recentDefault = []string{"👍", "❤️", "😂", "🎉", "👀"}

// reactBoxRows is the picker's height: its two edges and the recent line.
const reactBoxRows = 3

// reactState is the open picker: the message `+` was pressed on, its room
// and author as they were then, and the account it was pressed as (B3).
type reactState struct {
	ref  roomRef
	id   store.LogID
	room string // the message's room_id, where the reaction is queued
	from *proto.User
	you  string
	// The pane as the box found it, for reactBack: the selected item sel
	// off rows below the top of w×n cells; bottom: at the newest rows.
	placed, bottom bool
	sel            itemKey
	off, w, n      int
}

// recentEmojis is the picker's `1`–`5`: the run's list, kept in memory for
// every server, never saved (the PLAN row).
func (m *Shell) recentEmojis() []string {
	if m.reactRecent == nil {
		m.reactRecent = slices.Clone(recentDefault)
	}
	return m.reactRecent
}

// recentFront moves emoji e to the front of the recent list, with no
// repeats (compared without U+FE0F, §4.7), keeping five.
func (m *Shell) recentFront(e string) {
	k := store.EmojiKey(e)
	out := []string{e}
	for _, r := range m.recentEmojis() {
		if store.EmojiKey(r) != k {
			out = append(out, r)
		}
	}
	m.reactRecent = out[:min(len(out), len(recentDefault))]
}

// selReactable is the selected item when `+` may open the picker on it: a
// message of the room's view, deleted ones too (reactOpen says why not).
// An outbox row, a notice, a state row and nothing selected give nil.
func (m *Shell) selReactable() *item {
	it := m.selItem()
	if it == nil || !it.message() || it.row.Kind != store.RowMessage || it.row.Msg.ID == 0 {
		return nil
	}
	return it
}

// selReactHint reports a selected message `+` opens the picker on, for the
// selection hint (C15): only where reactOpen would refuse nothing.
func (m *Shell) selReactHint() bool {
	it := m.selReactable()
	return it != nil && reactRefusal(m.current(), it.row.Msg.Deleted, it.row.Mine.Cut) == ""
}

// reactRefusal is why a reaction to a message of server s is refused (B2,
// B3), "" when it may: the first match wins. deleted and cut are what the
// room's view says of the message.
func reactRefusal(s *server, deleted, cut bool) string {
	switch {
	case deleted:
		return "can't react to a deleted message"
	case s == nil || !s.hasStatusKnown: // no server frame yet
		return "not connected yet"
	case !s.has("reactions"):
		return "this server doesn't allow reactions"
	case cut:
		// N37: a set the session holds cut would fail SetCut.
		return "can't react: this message has more reactions than the client keeps"
	}
	return ""
}

// reactOpen is `+` on the selected item (B2): it opens the picker, or says
// why not, or does nothing on the rows that are no message.
func (m *Shell) reactOpen() tea.Cmd {
	it := m.selReactable()
	if it == nil {
		return nil
	}
	if why := reactRefusal(m.current(), it.row.Msg.Deleted, it.row.Mine.Cut); why != "" {
		return m.say(why, stWarn)
	}
	st := &reactState{ref: m.cur, id: it.row.Msg.ID, room: it.row.Msg.RoomID, you: m.youIn(m.cur)}
	if it.m.From != nil {
		from := *it.m.From
		st.from = &from
	}
	w, n := m.paneRoom()
	items := m.items()
	if c, k := m.viewLayout(w, n), index(items, m.pv.sel); len(c.first) == len(items) && c.first[k] >= 0 {
		st.placed, st.bottom, st.sel, st.off, st.w, st.n = true, m.pv.bottom, m.pv.sel, c.first[k]-m.paneTop(c, n), w, n
	}
	m.react = st
	m.push(modeReact)
	return nil
}

// reactBack puts the pane back where it was when picker st opened: the box
// may have scrolled it to keep the message in view (C16). Not after a
// resize, a room switch or a change of the selection. The place is kept as
// the message's row, as keepSel keeps it, so that messages that came or
// went above it meanwhile don't move it.
func (m *Shell) reactBack(st *reactState) {
	if w, n := m.paneRoom(); st.placed && st.ref == m.cur && st.sel == m.pv.sel && st.w == w && st.n == n {
		m.pv.anchor, m.pv.delta, m.pv.anchored, m.pv.bottom = st.sel, -st.off, true, st.bottom
	}
}

// closeReact ends the picker: its mode leaves the stack, wherever a
// question put it, and the selection stays.
func (m *Shell) closeReact() {
	m.react = nil
	if i := slices.Index(m.stack, modeReact); i > 0 {
		m.stack = slices.Delete(m.stack, i, i+1)
	}
}

// reactKey is a key in the REACT mode (B5): `1`–`5` pick, Esc closes, and
// every other key does nothing, but those that quit or redraw (N180).
func (m *Shell) reactKey(msg tea.KeyPressMsg, k string) tea.Cmd {
	switch k {
	case "esc":
		st := m.react
		m.closeReact()
		if st != nil {
			m.reactBack(st)
		}
		return nil
	case "1", "2", "3", "4", "5":
		return m.reactPick(int(k[0] - '1'))
	}
	switch a := lookupAnywhere(k); a {
	case actQuit, actRedraw: // N180: they work as anywhere
		cmd, _ := m.do(a, k, msg)
		return cmd
	}
	return nil
}

// heldRow is the room's current row of message id; nil when the view lacks
// it.
func (m *Shell) heldRow(ref roomRef, id store.LogID) *client.ViewRow {
	p := m.panes[ref]
	if p == nil || p.view == nil {
		return nil
	}
	for k := range p.view.Rows {
		if r := &p.view.Rows[k]; r.Kind == store.RowMessage && r.Msg.ID == id {
			return r
		}
	}
	return nil
}

// reactPick is a digit (B3, B4): the picker closes whatever comes, the
// checks run again, in order, and the emoji goes to the session as an add,
// or as a remove when my set as it will be holds it. The pane goes back to
// where it was, as with Esc, but when the reaction is sent: its row comes
// under the message, in the rows the box took.
func (m *Shell) reactPick(n int) tea.Cmd {
	st := m.react
	m.closeReact()
	if st == nil {
		return nil
	}
	shown := m.pv
	m.reactBack(st)
	i, id := st.ref.srv, st.id
	if i < 0 || i >= len(m.servers) {
		return m.sayErr("no server to send to: nothing sent")
	}
	s := &m.servers[i]
	var held client.MySet
	var deleted, cut bool
	if r := m.heldRow(st.ref, id); r != nil {
		held, deleted, cut = r.Mine, r.Msg.Deleted, r.Mine.Cut
	}
	switch why := reactRefusal(s, deleted, cut); {
	case why != "":
		return m.say(why, stWarn)
	case st.you != "" && m.youIn(st.ref) != st.you:
		return m.say("nothing sent: you are signed in as another account now", stPlain)
	case m.refused(s, gaReactSend):
		// Signed out, ended or not connected: the gate table's row for a
		// write (gate.go).
		return m.sayErr(s.name().String() + " is not signed in: nothing sent")
	}
	emoji := m.recentEmojis()[n]
	key := store.EmojiKey(emoji)
	var adds, removes []string
	if slices.ContainsFunc(held.WillBe(id, s.outbox), func(e string) bool { return store.EmojiKey(e) == key }) {
		removes = []string{emoji} // B4: a marked one always removes
	} else {
		adds = []string{emoji}
	}
	var err error
	switch {
	case m.reactSend != nil:
		_, err = m.reactSend(i, id, st.room, adds, removes)
	case s.session != nil:
		_, err = s.session.React(id, st.room, adds, removes)
	}
	if tl, ok := errors.AsType[*proto.TooLargeError](err); ok {
		return m.sayErr(fmt.Sprintf("too long to send: %d KiB, at most %d KiB", (tl.Size+1023)/1024, proto.MaxFrameSize/1024))
	}
	if err != nil {
		return m.sayErr("not sent: " + err.Error())
	}
	m.pv = shown
	m.recentFront(emoji)
	return nil
}

// reactRows is the rows the picker takes of the pane when it is open and
// the pane of n rows has room for it; the pane is that much shorter, so
// that it keeps the message in view above the box (C16). N180: under four
// rows no box is drawn. n is the pane's height without the picker
// (paneRoom), never the one paneSize already made shorter.
func (m *Shell) reactRows(n int) int {
	if !slices.Contains(m.stack, modeReact) || n < reactBoxRows+1 {
		return 0
	}
	return reactBoxRows
}

// reactLine is the picker's recent line: each emoji after its digit, in
// brackets when it is in my set as it will be (B4). N180: where the line is
// wider than the box, its spaces go, the widest first, so that every emoji
// a digit picks is drawn.
func (m *Shell) reactLine(inner int) line {
	st := m.react
	var mine []string
	if st != nil && st.ref.srv >= 0 && st.ref.srv < len(m.servers) {
		var held client.MySet
		if r := m.heldRow(st.ref, st.id); r != nil {
			held = r.Mine
		}
		mine = held.WillBe(st.id, m.servers[st.ref.srv].outbox)
	}
	var l line
	for _, gap := range []struct{ between, digit string }{{"  ", " "}, {" ", " "}, {" ", ""}, {"", ""}} {
		l = line{glyph(" ", stPlain)}
		for i, e := range m.recentEmojis() {
			if i > 0 {
				l = append(l, glyph(gap.between, stPlain))
			}
			show := sanitize.Line(e).String()
			if slices.ContainsFunc(mine, func(x string) bool { return store.EmojiKey(x) == store.EmojiKey(e) }) {
				show = "[" + show + "]"
			}
			l = append(l, glyph(strconv.Itoa(i+1)+gap.digit, stBold), glyph(show, stPlain))
		}
		if l.width() <= inner {
			break
		}
	}
	return l.fit(inner)
}

// overlayReact draws the picker over the bottom of the pane, which
// paneSize made room for (reactRows).
func (m *Shell) overlayReact(out []line, w, h int) {
	st := m.react
	pw, n := m.paneRoom()
	bh := m.reactRows(n)
	if st == nil || bh == 0 || pw <= 0 {
		return
	}
	x, y := 0, 0
	if side := sidebarWidth(w); side > 0 {
		x = side + 2
	} else if !m.compact() {
		y = 1 // the room header
	}
	title := " react to "
	if p := m.panes[st.ref]; p != nil {
		title += cutCells(p.author(st.from), max(pw-sanitize.StringWidth(title)-sanitize.StringWidth(" Esc close ")-5, 1), m.glyphs().ell).String()
	}
	b := box{x: x, y: y + n - bh, bw: pw, bh: bh}
	m.drawBox(out, w, b, boxFrame{st: stFaint, title: title + " ", right: " Esc close "}, []line{m.reactLine(pw - 2)})
}

// reactRowOf is the row of a reaction, entry e of server i (B6, B7, B8), as
// saveRowOf gives an edit's: its words, style and the keys it offers. It
// never offers `e`: a reaction has no text to edit.
func (m *Shell) reactRowOf(i int, e client.OutboxEntry, now time.Time, o outRow) outRow {
	g := m.glyphs()
	s := &m.servers[i]
	keys := func(k ...string) string {
		var short []string
		for _, s := range k {
			short = append(short, s[:1])
		}
		o.short = strings.Join(short, " ")
		return strings.Join(k, g.sep)
	}
	waiting := e.RetryAt.After(now)
	held := m.reactHeld(i, e)
	did := m.did(e)
	what := m.reactWhat(e)
	lead := what
	if !held {
		lead += " to a message no longer loaded" // B8
	}
	// The outbox's words for a state: under its message they are enough; at
	// the room's bottom the row says first that it is a reaction (B8).
	led := func(words string) string {
		if held {
			return words
		}
		return lead + g.dash + words
	}
	switch {
	case e.State == client.Failed:
		o.st, o.attention = stFailed, true
		cause := client.FailCause(0)
		f := e.Failure
		if f != nil {
			cause = f.Cause
		}
		o.words = m.failWords(e)
		switch {
		case cause == client.SetCut, cause == client.NoReactions:
			o.keys = keys("x discard")
		case cause == client.Changed:
			o.words = "failed: deleted meanwhile" // N171: a tombstone
			o.keys = keys("x discard")
		case cause == client.OtherUser && f != nil && s.youID != "" && f.MadeAs != s.youID:
			o.keys = keys("x discard") // R would react as you
		default:
			o.retry = !m.retryBlocked(i, e)
			switch {
			case !o.retry:
				o.keys = keys("x discard")
			case waiting:
				o.keys = keys("x discard", "R "+m.untilWords(e.RetryAt, now))
			default:
				o.keys = keys("R retry", "x discard")
			}
		}
		o.words = led(o.words)
	case waiting:
		o.words, o.st = led("rate limited"+g.dash+"sending again "+m.untilWords(e.RetryAt, now)), stWarn
		o.keys = keys("x discard")
	case e.Held:
		// V-UX-7: R acts on the head of the queue.
		o.words, o.retry = led("waiting for the message above"), true
		o.keys = keys("R retry the one above", "x discard")
		if m.retryBlocked(i, e) {
			o.retry = false
			o.keys = keys("x discard")
		}
	case e.Stalled:
		o.words, o.st, o.retry, o.attention = lead+": no reply yet", stWarn, true, true
		o.keys = keys("R retry", "x discard")
	default:
		o.words = lead + g.ell
		if e.State == client.Queued && s.state != client.Live && s.state != client.Listing {
			o.words += " (offline)"
		}
		if e.State == client.Queued && e.MayBePosted {
			// N4: sent again after a failure that may have sent it.
			o.words += g.dash + "it may have " + did + " already"
		}
		o.keys = keys("x discard")
	}
	if !held {
		// B8: at the room's bottom, x discard is its only key.
		o.retry = false
		o.keys = keys("x discard")
	}
	return o
}

// reactWhat is `adding 👍` or `removing 👍`: the intent's emoji as the
// session holds it, drawn as text (sanitize.Line keeps its joiners).
func (m *Shell) reactWhat(e client.OutboxEntry) string {
	r := e.React
	verb, emoji := "adding", ""
	switch {
	case len(r.Adds) > 0:
		emoji = r.Adds[0]
	case len(r.Removes) > 0:
		verb, emoji = "removing", r.Removes[0]
	}
	return verb + " " + sanitize.Line(emoji).String()
}

// reactHeld reports whether the room's view holds the message of reaction e
// (its row under the message, B6; at the room's bottom otherwise, B8).
func (m *Shell) reactHeld(i int, e client.OutboxEntry) bool {
	return m.heldRow(m.postRoom(i, entryRoom(e)), e.React.Message) != nil
}
