package ui

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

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
// reactions row itself changes only with that record.
//
// `:` on the recent line searches emojis by gemoji's names (slice M3.6a3,
// docs/briefs/M3.6a3.md): the exact name first, then the message's own
// reactions, at most 8 rows, worked out when the query changes and never in
// a draw; Up and Down move the `▶`, Enter picks.

// recentDefault is the recent list before the run's first reaction.
var recentDefault = []string{"👍", "❤️", "😂", "🎉", "👀"}

const (
	// reactMaxMatches is the most rows a search lists (B5).
	reactMaxMatches = 8
	// reactKeyCells is the most cells of a key or an emoji a row keeps.
	reactKeyCells = 64
	// reactNameCells is the fewest cells a narrow box cuts a name to
	// before the note goes (B5).
	reactNameCells = 8
	// reactNoRoom refuses a search on a pane under 5 rows (B9).
	reactNoRoom = "no room to search here"
	// reactBehind refuses a reaction built from a set that may be behind
	// (N179), on the row and in the status bar; there reactBehindShort
	// stands in where it does not fit whole.
	reactBehind      = "can't react: later history isn't loaded"
	reactBehindShort = "can't react: history not loaded"
)

// reactMatch is one row of the search.
type reactMatch struct {
	emoji string // what Enter sends (B8)
	// recent is the form that moves to the front of the recent list: the
	// table's; "" for a key the table lacks.
	recent string
	drawn  sanitize.Safe // the emoji; a key the table lacks, its text
	name   sanitize.Safe // `:name:`; empty for a key the table lacks
	own    bool          // on the message when the rows were worked out
	quoted bool          // drawn in double quotes (B5, oddKey)
}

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
	// The `:` search: query starts with `:`, and is empty while the recent
	// line is active; matches are its rows, at the one with the `▶`.
	query   []rune
	matches []reactMatch
	at      int
}

func (st *reactState) searching() bool { return len(st.query) > 0 }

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
	return it != nil && reactRefusal(m.current(), it.row.Msg.Deleted, it.row.Mine) == ""
}

// reactRefusal is why a reaction to a message of server s is refused (B2,
// B3), "" when it may: the first match wins. deleted and mine are what the
// room's view says of the message.
func reactRefusal(s *server, deleted bool, mine client.MySet) string {
	switch {
	case deleted:
		return "can't react to a deleted message"
	case s == nil || !s.hasStatusKnown: // no server frame yet
		return "not connected yet"
	case !s.has("reactions"):
		return "this server doesn't allow reactions"
	case mine.Cut:
		// N37: a set the session holds cut would fail SetCut.
		return "can't react: this message has more reactions than the client keeps"
	case mine.Behind:
		return reactBehind // N179: it would fail SetBehind
	}
	return ""
}

// sayRefusal says why a reaction is refused (reactRefusal) in the status
// bar.
func (m *Shell) sayRefusal(why string) tea.Cmd {
	cmd := m.say(why, stWarn)
	if why == reactBehind {
		m.notice.short = sanitize.Line(reactBehindShort)
	}
	return cmd
}

// reactOpen is `+` on the selected item (B2): it opens the picker, or says
// why not, or does nothing on the rows that are no message.
func (m *Shell) reactOpen() tea.Cmd {
	it := m.selReactable()
	if it == nil {
		return nil
	}
	if m.reading() {
		if cmd, no := m.joinRefusal(m.cur, gaReactSend); no {
			return cmd // M3.10k1, B6
		}
	}
	if why := reactRefusal(m.current(), it.row.Msg.Deleted, it.row.Mine); why != "" {
		return m.sayRefusal(why)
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
	// B11: the room in view is your choice, so that a room list that
	// arrives can't move the view and close the picker under your typing.
	m.moved = true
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

// reactKey is a key in the REACT mode (M3.6a2, B5; M3.6a3, B1, B6): Esc
// closes, searching or not; on the recent line `1`–`5` pick and `:` opens
// the search; while searching, reactSearchKey has the keys. Every other
// key does nothing, but those that quit or redraw (N180).
func (m *Shell) reactKey(msg tea.KeyPressMsg, k string) tea.Cmd {
	st := m.react
	if k == "esc" {
		m.closeReact()
		if st != nil {
			m.reactBack(st)
		}
		return nil
	}
	if a := lookupAnywhere(k); a == actQuit || a == actRedraw { // N180
		cmd, _ := m.do(a, k, msg)
		return cmd
	}
	switch {
	case st == nil:
	case st.searching():
		return m.reactSearchKey(msg, k)
	case k == "1", k == "2", k == "3", k == "4", k == "5":
		return m.reactPick(int(k[0] - '1'))
	case k == ":":
		return m.reactStartSearch(k)
	}
	return nil
}

// reactSearchKey is a key while searching (B1, B6).
func (m *Shell) reactSearchKey(msg tea.KeyPressMsg, k string) tea.Cmd {
	st := m.react
	if k == "ctrl+j" && !m.enhanced {
		k = "enter" // as the completion popup takes it (compKey)
	}
	_, n := m.paneRoom()
	rows := len(st.matches)
	move := func(by int) {
		if n >= 5 && rows > 0 { // B9: no box, nothing to move in
			st.at = (st.at + by + rows) % rows
		}
	}
	switch k {
	case "up", "ctrl+p", "shift+tab":
		move(-1)
	case "down", "ctrl+n", "tab":
		move(1)
	case "enter":
		if n < 5 {
			return m.say(reactNoRoom, stWarn) // B9
		}
		if rows > 0 {
			mt := st.matches[st.at]
			return m.reactDo(mt.emoji, mt.recent)
		}
	case "backspace", "ctrl+h":
		// B1: on a bare `:` it removes the `:`.
		m.setReactQuery(st.query[:len(st.query)-1])
	default:
		if msg.Text != "" && msg.Mod&^(tea.ModShift|tea.ModCapsLock|tea.ModNumLock) == 0 {
			m.addReactQuery(msg.Text)
		}
	}
	return nil
}

// reactPaste is a paste in the REACT mode (B7): its first line, cleaned as
// the input's. It joins the query; on the recent line one that starts with
// `:` opens the search with it. It never picks.
func (m *Shell) reactPaste(s string) tea.Cmd {
	st := m.react
	if st == nil {
		return nil
	}
	s, _, _ = strings.Cut(strings.ReplaceAll(s, "\r", "\n"), "\n")
	switch {
	case st.searching():
		m.addReactQuery(s)
	case strings.HasPrefix(cleanTyped(s), ":"):
		return m.reactStartSearch(s)
	}
	return nil
}

// reactStartSearch opens the search with s, which starts with `:`, or
// refuses it on a pane under 5 rows (B9).
func (m *Shell) reactStartSearch(s string) tea.Cmd {
	if _, n := m.paneRoom(); n < 5 {
		return m.say(reactNoRoom, stWarn)
	}
	m.addReactQuery(s)
	return nil
}

// addReactQuery adds typed or pasted text, one line, to the query, up to
// maxQuery runes (B6).
func (m *Shell) addReactQuery(s string) {
	q := append(slices.Clone(m.react.query), []rune(cleanTyped(s))...)
	m.setReactQuery(q[:min(len(q), maxQuery)])
}

// setReactQuery makes q the query and works out its rows, the `▶` on the
// first (B3, B6). The same query changes neither.
func (m *Shell) setReactQuery(q []rune) {
	st := m.react
	if slices.Equal(q, st.query) {
		return
	}
	st.query, st.at, st.matches = q, 0, nil
	if st.searching() {
		st.matches = m.reactSearch(st)
	}
}

// reactText is what a query searches for (B4): without the `:`s it starts
// with and without one closing `:`, in lower case.
func reactText(q []rune) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimLeft(string(q), ":"), ":"))
}

// reactSearch is the rows of the query (B4): the emoji with a table name
// equal to the text, on the message or not; then the message's own
// reactions, then the table's names, each group with the names that start
// with the text before those that only hold it; own ones in the reactions
// row's order, the table's in byte order; one row per emoji (§4.7: compared
// without U+FE0F), at most reactMaxMatches. A bare `:` lists the own ones
// alone (B2). It reads the message's reactions and the table once.
func (m *Shell) reactSearch(st *reactState) []reactMatch {
	m.reactSearches++
	text := reactText(st.query)
	var totals []store.Reaction
	if r := m.heldRow(st.ref, st.id); r != nil {
		totals = r.Reactions
	}
	// ownKey is one of the message's keys and what the table says of it:
	// its form, its first names that start with the text and hold it, and
	// whether one is the text.
	type ownKey struct {
		emoji, form, starts, holds string
		exact                      bool
	}
	own := make([]ownKey, 0, len(totals))
	at := make(map[string]int, len(totals))
	for _, r := range totals {
		m.reactSteps++
		k := store.EmojiKey(r.Emoji)
		if _, ok := at[k]; !ok {
			at[k] = len(own)
			own = append(own, ownKey{emoji: r.Emoji})
		}
	}
	var exact, starts, holds []gemojiName // exact: one at most
	for _, g := range gemojiTable() {
		m.reactSteps++
		if i, ok := at[store.EmojiKey(g.emoji)]; ok {
			o := &own[i]
			if o.form == "" {
				o.form = g.emoji
			}
			o.exact = o.exact || g.name == text
			switch {
			case strings.HasPrefix(g.name, text):
				o.starts = cmp.Or(o.starts, g.name)
			case strings.Contains(g.name, text):
				o.holds = cmp.Or(o.holds, g.name)
			}
			continue
		}
		switch {
		case text == "": // B2
		case g.name == text:
			exact = append(exact, g)
		case strings.HasPrefix(g.name, text):
			starts = append(starts, g)
		case strings.Contains(g.name, text):
			holds = append(holds, g)
		}
	}
	ell := m.glyphs().ell
	cut := func(s string) sanitize.Safe { return cutCells(sanitize.Line(s), reactKeyCells, ell) }
	var out, first, second []reactMatch
	seen := map[string]bool{}
	table := func(names []gemojiName) {
		for _, g := range names {
			if len(out) >= reactMaxMatches {
				return
			}
			if k := store.EmojiKey(g.emoji); !seen[k] {
				seen[k] = true
				out = append(out, reactMatch{emoji: g.emoji, recent: g.emoji, drawn: cut(g.emoji), name: cut(":" + g.name + ":")})
			}
		}
	}
	table(exact)
	for _, o := range own {
		m.reactSteps++
		mt := reactMatch{emoji: o.emoji, recent: o.form, own: true}
		var name string
		var start bool
		if o.form != "" {
			if name = cmp.Or(o.starts, o.holds); name == "" {
				continue
			}
			start = o.starts != ""
			mt.drawn, mt.name = cut(o.emoji), cut(":"+name+":")
		} else {
			// A key the table lacks matches by its text as drawn, without
			// one `:` at each end; one that shows nothing is left out.
			if !showsText(o.emoji) {
				continue
			}
			drawn := sanitize.Line(o.emoji)
			t := strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(drawn.String(), ":"), ":"))
			if !strings.Contains(t, text) {
				continue
			}
			start = strings.HasPrefix(t, text)
			mt.drawn, mt.quoted = cutCells(drawn, reactKeyCells, ell), oddKey(o.emoji)
		}
		switch {
		case o.exact:
			out = append(out, mt)
		case start:
			first = append(first, mt)
		default:
			second = append(second, mt)
		}
	}
	out = append(append(out, first...), second...)
	table(starts)
	table(holds)
	return out[:min(len(out), reactMaxMatches)]
}

// showsText reports whether key, drawn whole by Line, shows anything (B4),
// as sanitize.Visible decides it for a name. It reads past the cuts of Line
// and Ident: the `…` of a cut is no text of the key, and text may follow
// many blanks.
func showsText(key string) bool {
	whole := sanitize.Tail(key, 2*len(key)+2).String() // more cells than it can take
	return sanitize.Visible(sanitize.IdentTail(whole, 2*len(whole)+2).String())
}

// oddKey reports whether key, which the table lacks, is drawn in double
// quotes (B5), so that a key whose text is `💯 :100:` can't pass for 💯's
// row: any but one emoji and a plain `:name:`.
func oddKey(key string) bool { return !plainName(key) && !oneEmoji(key) }

// plainName reports a `:name:` of ASCII letters, digits, `_`, `+` and `-`.
func plainName(key string) bool {
	return len(key) > 2 && key[0] == ':' && key[len(key)-1] == ':' &&
		!strings.ContainsFunc(key[1:len(key)-1], func(r rune) bool { return !emojiChar(r) && !asciiAlnum(r) })
}

// tonedPairs are the sequences that exist only with skin tones: without
// them each is an emoji of one character (👭, 👫, 👬, 🤝, 💑, 💏).
var tonedPairs = []string{
	"👩\u200d🤝\u200d👩", "👩\u200d🤝\u200d👨", "👨\u200d🤝\u200d👨", "🫱\u200d🫲",
	"🧑\u200d❤\u200d🧑", "🧑\u200d❤\u200d💋\u200d🧑",
}

// oneEmoji reports whether key, which the table lacks, is one emoji: one of
// the table with skin tones, each after an emoji that takes one, or a single
// character of the blocks that newer emojis are added to. What only draws as
// one is none: an emoji with a joiner, a variation selector other than
// U+FE0F (§4.7), a tag or a tone it doesn't take.
func oneEmoji(key string) bool {
	if sanitize.Line(key).String() != key {
		return false
	}
	k := store.EmojiKey(key)
	if r, n := utf8.DecodeRuneInString(k); n == len(k) && (r >= 0x1f680 && r <= 0x1f6ff || r >= 0x1fa70 && r <= 0x1faff) {
		return true
	}
	tones := emojiTones()
	var bare strings.Builder // k without its tones
	prev := ""
	for _, r := range k {
		if r < 0x1f3fb || r > 0x1f3ff {
			bare.WriteRune(r)
		} else if !tones[prev] {
			return false
		}
		prev = string(r)
	}
	if bare.Len() == len(k) {
		return false // no tone: not the table's
	}
	return tones[bare.String()] || slices.Contains(tonedPairs, bare.String())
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

// reactPick is a digit (B3, B4).
func (m *Shell) reactPick(n int) tea.Cmd {
	e := m.recentEmojis()[n]
	return m.reactDo(e, e)
}

// reactDo is a pick, by a digit or by Enter in the search: the picker
// closes whatever comes, the checks run again, in order, and emoji goes to
// the session as an add, or as a remove when my set as it will be holds
// it. The pane goes back to where it was, as with Esc, but when the
// reaction is sent: its row comes under the message, in the rows the box
// took. Sent, recent moves to the front of the recent list, unless it is ""
// (M3.6a3, B8). In a room open to read it asks first (M3.10k3, B1), add or
// remove settled before the question (B12).
func (m *Shell) reactDo(emoji, recent string) tea.Cmd {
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
	var deleted bool
	if r := m.heldRow(st.ref, id); r != nil {
		held, deleted = r.Mine, r.Msg.Deleted
	}
	joins := m.peeking(st.ref) // M3.10k1, B2: the pick joins first
	if joins {
		if cmd, no := m.joinRefusal(st.ref, gaReactSend); no {
			return cmd
		}
	}
	switch why := reactRefusal(s, deleted, held); {
	case why != "":
		return m.sayRefusal(why)
	case st.you != "" && m.youIn(st.ref) != st.you:
		return m.say("nothing sent: you are signed in as another account now", stPlain)
	case !joins && m.refused(s, gaReactSend):
		// Signed out, ended or not connected: the gate table's row for a
		// write (gate.go).
		return m.sayErr(s.name().String() + " is not signed in: nothing sent")
	}
	remove := emojiMarked(held.WillBe(id, s.outbox), emoji) // B4: a marked one always removes
	if !m.asksJoin(st.ref) {
		return m.reactWrite(st, emoji, recent, remove, func() { m.pv = shown })
	}
	words := joinReact
	if remove {
		words = joinRemove
	}
	// M3.10k3, B10: after y the pane shows the reaction's row, unless the
	// window or the pane's rows changed while it asked.
	w, n := m.paneRoom()
	rows := m.itemKeys()
	m.askJoin(st.ref, words, gaReactSend, func() tea.Cmd {
		var held client.MySet
		var deleted bool
		if r := m.heldRow(st.ref, id); r != nil {
			held, deleted = r.Mine, r.Msg.Deleted
		}
		if why := reactRefusal(&m.servers[i], deleted, held); why != "" {
			return m.sayRefusal(why)
		}
		return m.reactWrite(st, emoji, recent, remove, func() {
			if w2, n2 := m.paneRoom(); w2 == w && n2 == n && m.pv.sel == shown.sel && slices.Equal(rows, m.itemKeys()) {
				m.pv.anchor, m.pv.delta, m.pv.anchored, m.pv.bottom = shown.anchor, shown.delta, shown.anchored, shown.bottom
			}
		})
	})
	return nil
}

// itemKeys are the keys of the pane's items, in order.
func (m *Shell) itemKeys() []itemKey {
	var out []itemKey
	for _, it := range m.items() {
		out = append(out, it.key)
	}
	return out
}

// reactWrite hands the reaction of picker st to the session, joining first
// in a room open to read; sent, it puts the pane back with back.
func (m *Shell) reactWrite(st *reactState, emoji, recent string, remove bool, back func()) tea.Cmd {
	i, id := st.ref.srv, st.id
	s := &m.servers[i]
	joins := m.peeking(st.ref)
	var adds, removes []string
	if remove {
		removes = []string{emoji}
	} else {
		adds = []string{emoji}
	}
	var key uint64
	var err error
	switch {
	case joins && m.reactJoin != nil:
		key, err = m.reactJoin(i, id, st.room, adds, removes)
	case joins && s.session != nil:
		key, err = s.session.ReactJoining(id, st.room, adds, removes)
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
	if joins {
		m.noteJoinName(i, st.room)
		m.noteAgreed(i, key, st.room)
	}
	back()
	if recent != "" {
		m.recentFront(recent)
	}
	return nil
}

// reactRows is the rows the picker takes of the pane when it is open and
// the pane of n rows has room for it; the pane is that much shorter, so
// that it keeps the message in view above the box (C16). The pane keeps at
// least one row (M3.6a3, B9): on the recent line 4 rows from a pane of 5,
// 3 on one of 4, none under that (N180); while searching the recent line,
// the query and the rows that fit, on a pane of 5 the query and one row,
// none under 5. n is the pane's height without the picker (paneRoom),
// never the one paneSize already made shorter.
func (m *Shell) reactRows(n int) int {
	if !slices.Contains(m.stack, modeReact) {
		return 0
	}
	if st := m.react; st != nil && st.searching() {
		switch {
		case n < 5:
			return 0
		case n == 5:
			return 4
		}
		return 4 + m.reactShown(n)
	}
	switch {
	case n < 4:
		return 0
	case n == 4:
		return 3
	}
	return 4
}

// reactShown is how many rows of the search a pane of n rows, 5 or more,
// draws: one when there are none, for the words that say so (B9).
func (m *Shell) reactShown(n int) int {
	return min(max(len(m.react.matches), 1), max(n-5, 1))
}

// reactMine is my set on the picker's message as it will be (B4).
func (m *Shell) reactMine() []string {
	st := m.react
	if st == nil || st.ref.srv < 0 || st.ref.srv >= len(m.servers) {
		return nil
	}
	var held client.MySet
	if r := m.heldRow(st.ref, st.id); r != nil {
		held = r.Mine
	}
	return held.WillBe(st.id, m.servers[st.ref.srv].outbox)
}

// emojiMarked reports whether e is in mine, compared without U+FE0F (§4.7).
func emojiMarked(mine []string, e string) bool {
	k := store.EmojiKey(e)
	return slices.ContainsFunc(mine, func(x string) bool { return store.EmojiKey(x) == k })
}

// reactLine is the picker's recent line: each emoji after its digit, in
// brackets when it is in my set as it will be (B4). dim: while searching,
// when the digits pick nothing (M3.6a3). N180: where the line is wider
// than the box, its spaces go, the widest first, so that every emoji a
// digit picks is drawn.
func (m *Shell) reactLine(inner int, dim bool) line {
	mine := m.reactMine()
	digit, emoji := stBold, stPlain
	if dim {
		digit, emoji = stFaint, stFaint
	}
	var l line
	for _, gap := range []struct{ between, digit string }{{"  ", " "}, {" ", " "}, {" ", ""}, {"", ""}} {
		l = line{glyph(" ", stPlain)}
		for i, e := range m.recentEmojis() {
			if i > 0 {
				l = append(l, glyph(gap.between, stPlain))
			}
			show := sanitize.Line(e).String()
			if emojiMarked(mine, e) {
				show = "[" + show + "]"
			}
			l = append(l, glyph(strconv.Itoa(i+1)+gap.digit, digit), glyph(show, emoji))
		}
		if l.width() <= inner {
			break
		}
	}
	return l.fit(inner)
}

// reactMatchLine is one row of the search, inner cells wide (B5): the `▶`
// on the chosen one, the emoji and its `:name:`, or a key's text alone,
// in quotes when odd (oddKey), in brackets when marked, and on an own row
// the note. In a narrow box the name is cut first, down to reactNameCells,
// then the note goes; the quotes and brackets stay.
func (m *Shell) reactMatchLine(mt reactMatch, chosen, isMarked bool, inner int) line {
	g := m.glyphs()
	st, noteSt, mark := stPlain, stFaint, "  "
	if chosen {
		st, noteSt, mark = stChosen, stChosen, g.sel
	}
	l := line{glyph(mark, st)}
	name, before, after := mt.name, "", ""
	if mt.name.Width() == 0 {
		name = mt.drawn
		if mt.quoted {
			before, after = `"`, `"`
		}
		if isMarked {
			before, after = "["+before, after+"]"
		}
	} else if isMarked {
		l = append(l, glyph("[", st), sp(mt.drawn, st), glyph("] ", st))
	} else {
		l = append(l, sp(mt.drawn, st), glyph(" ", st))
	}
	note := ""
	if mt.own {
		note = "  on this message"
	}
	room := inner - l.width() - len(before) - len(after)
	if name.Width()+len(note) > room {
		if room-len(note) >= min(name.Width(), reactNameCells) {
			room -= len(note)
		} else {
			note = ""
		}
		name = cutCells(name, max(room, 0), g.ell)
	}
	if before != "" {
		l = append(l, glyph(before, st), sp(name, st), glyph(after, st))
	} else {
		l = append(l, sp(name, st))
	}
	l = append(l, glyph(note, noteSt))
	if pad := inner - l.width(); pad > 0 {
		l = append(l, glyph(strings.Repeat(" ", pad), st))
	}
	return l.fit(inner)
}

// overlayReact draws the picker over the bottom of the pane, which
// paneSize made room for (reactRows), and says where the cursor goes: at
// the query's end while searching (M3.6a3, B10), else nil.
func (m *Shell) overlayReact(out []line, w, h int) *tea.Cursor {
	st := m.react
	pw, n := m.paneRoom()
	bh := m.reactRows(n)
	if st == nil || bh == 0 || pw <= 0 {
		return nil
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
	inner := pw - 2
	var rows []line
	var cur *tea.Cursor
	if !st.searching() {
		rows = []line{m.reactLine(inner, false)}
		if bh > 3 {
			rows = append(rows, line{glyph(" : search", stFaint)}.fit(inner))
		}
	} else {
		if n > 5 {
			rows = append(rows, m.reactLine(inner, true))
		}
		// A query wider than the box shows its end (B10).
		q := sanitize.Tail(string(st.query), max(inner-2, 0))
		cur = tea.NewCursor(b.x+2+q.Width(), b.y+1+len(rows))
		rows = append(rows, line{glyph(" ", stPlain), sp(q, stPlain)}.fit(inner))
		if len(st.matches) == 0 {
			say := "  no match"
			if reactText(st.query) == "" {
				say = "  type an emoji's name" // B2
			}
			rows = append(rows, line{glyph(say, stFaint)}.fit(inner))
		} else {
			shown, mine := m.reactShown(n), m.reactMine()
			// The list scrolls to keep the `▶` in view (B9).
			for i := max(st.at-shown+1, 0); len(rows) < bh-2 && i < len(st.matches); i++ {
				rows = append(rows, m.reactMatchLine(st.matches[i], i == st.at, emojiMarked(mine, st.matches[i].emoji), inner))
			}
		}
	}
	m.drawBox(out, w, b, boxFrame{st: stFaint, title: title + " ", right: " Esc close "}, rows)
	return cur
}

// reactHints is the REACT mode's hints (M3.6a3, B10): `: search` only
// where `:` is not refused, and the search's keys only with a row to pick.
func (m *Shell) reactHints(g glyphs) []string {
	_, n := m.paneRoom()
	if st := m.react; st != nil && st.searching() {
		if n < 5 || len(st.matches) == 0 {
			return []string{"Esc close"}
		}
		arrows := g.up[:len(g.up)-1] + g.down[:len(g.down)-1]
		return []string{"Enter pick" + g.sep + arrows + " move" + g.sep + "Esc close", "Esc close"}
	}
	digits := "1–5"
	if m.opts.ASCII {
		digits = "1-5"
	}
	search := ""
	if n >= 5 {
		search = g.sep + ": search"
	}
	return []string{digits + " pick" + search + g.sep + "Esc close", "Esc close"}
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
	case e.Joining:
		o.words = led("joining " + m.joinedName(i, e.React.Room).String() + g.ell)
		o.keys = keys("x discard")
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
// session holds it, drawn as text (sanitize.Line keeps its joiners), a
// long key cut as the picker cuts it.
func (m *Shell) reactWhat(e client.OutboxEntry) string {
	r := e.React
	verb, emoji := "adding", ""
	switch {
	case len(r.Adds) > 0:
		emoji = r.Adds[0]
	case len(r.Removes) > 0:
		verb, emoji = "removing", r.Removes[0]
	}
	return verb + " " + cutCells(sanitize.Line(emoji), reactKeyCells, m.glyphs().ell).String()
}

// reactHeld reports whether the room's view holds the message of reaction e
// (its row under the message, B6; at the room's bottom otherwise, B8).
func (m *Shell) reactHeld(i int, e client.OutboxEntry) bool {
	return m.heldRow(m.postRoom(i, entryRoom(e)), e.React.Message) != nil
}
