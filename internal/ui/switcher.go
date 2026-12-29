package ui

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// The room switcher (docs/DESIGN.md §8.2, §8.4; slice M2.2c, the mockup's
// agreed options): a mode on the stack, opened by Ctrl+O or Ctrl+K, that lists the
// joined rooms and goes to one. Typing filters them; Up/Down and
// Ctrl+P/Ctrl+N move the ▶; Enter goes; Esc closes at once, also with
// text typed, and so do Ctrl+O and Ctrl+K. A box near the top; under 60 columns the
// whole screen above the status bar.

const (
	switchBoxMax  = 60 // the box is at most this wide, borders included
	switchRowsMax = 10 // the most rooms the box lists
	maxQuery      = 64 // runes of the query; a name is at most 64 cells
)

// match is one room of the list, with the clusters of its name and which
// of them the query matched.
type match struct {
	row      sideRow
	clusters []string
	hit      []bool
	score    int
	// listed: a room not joined (slice M3.1d5), or a thread not joined
	// (M3.7a3): room is its record, name as the sidebar would draw it (a
	// thread's with its room), and row.ref its server and room ID.
	listed bool
	room   client.NotJoinedRoom
	name   sanitize.Safe
}

// switchKey is a stop of the switcher's list, kept across new answers (B1,
// B8): the room's server and ID, and whether it is one not joined.
type switchKey struct {
	ref    roomRef
	listed bool
}

func (mt match) key() switchKey { return switchKey{mt.row.ref, mt.listed} }

// itemKind is what a row of the switcher's list is.
type itemKind int

const (
	itStop    itemKind = iota // a room, joined or not
	itHead                    // the `not joined` heading (B2)
	itNote                    // a dim row: a state, `and N more`, `no rooms yet`
	itNoMatch                 // `no room matches <query>`
)

// swItem is one row of the switcher's list: stops are the rooms, and the
// heading and the dim rows are none (B2).
type swItem struct {
	kind itemKind
	mt   match // itStop
	srv  int   // itNote: the server it is about, -1 for none
	text string
	// noCut: the server's tag is left out when the text would be cut with
	// it (M3.7a3, B6: the threads' failure row).
	noCut bool
}

// shortest finds the query q in clusters cs, its letters in order, case
// ignored, where the first letter and the last are the fewest cells apart
// (docs/DESIGN.md §8.4); at holds each cluster's first cell and the end.
// It returns which clusters matched, the span in cells, and the first
// cell; nil when q is not in cs.
func shortest(cs []string, at []int, q []rune) (hit []bool, span, first int) {
	is := func(k, j int) bool {
		r, _ := utf8.DecodeRuneInString(strings.ToLower(cs[k]))
		return r == q[j]
	}
	best, bestEnd := -1, -1
	for s := range cs {
		if !is(s, 0) {
			continue
		}
		j, e := 1, s
		for k := s + 1; k < len(cs) && j < len(q); k++ {
			if is(k, j) {
				j, e = j+1, k
			}
		}
		if j < len(q) {
			break // no later start can match all of q either
		}
		if best < 0 || at[e+1]-at[s] < at[bestEnd+1]-at[best] {
			best, bestEnd = s, e
		}
	}
	if best < 0 {
		return nil, 0, 0
	}
	hit = make([]bool, len(cs))
	j := 0
	for k := best; k <= bestEnd; k++ {
		if j < len(q) && is(k, j) {
			hit[k] = true
			j++
		}
	}
	return hit, at[bestEnd+1] - at[best], at[best]
}

// matches lists the stops of the switcher for the query: the joined
// rooms, then the rooms not joined (switchList). With nothing typed the
// joined rooms are: the room before the current one, then the others
// visited, most recent first, then the rest in sidebar order, the current
// room last (Ctrl+O Enter flips between two rooms). With a query: the
// rooms whose name holds its letters in order, case ignored; the fewer
// cells between the first and last letter, and the earlier the first, the
// better; ties in sidebar order.
func (m *Shell) matches() []match {
	stops, _ := m.switchList()
	return stops
}

// clustersOf splits a name into its clusters and the cell each starts at,
// and the end.
func clustersOf(name sanitize.Safe) (cs []string, at []int) {
	cell := 0
	sanitize.Clusters(name.String(), func(c string, w int) bool {
		cs = append(cs, c)
		at = append(at, cell)
		cell += w
		return true
	})
	return cs, append(at, cell)
}

// switchJoined lists the joined rooms for the query q (matches' rules).
func (m *Shell) switchJoined(q []rune) []match {
	var out []match
	if len(q) == 0 {
		seen := map[roomRef]bool{m.cur: true}
		add := func(ref roomRef) {
			if row, ok := m.rowOfRef(ref); ok && !row.open && !seen[ref] {
				seen[ref] = true
				out = append(out, match{row: row})
			}
		}
		for _, ref := range m.recent {
			add(ref)
		}
		for _, row := range m.order {
			add(row.ref)
		}
		// The room open to read is listed with those not joined (M3.10i,
		// B2), so it is not among these.
		if row, ok := m.rowOfRef(m.cur); ok && !row.open {
			out = append(out, match{row: row})
		}
		return out
	}
	for i, row := range m.order {
		if row.open {
			continue
		}
		cs, at := clustersOf(m.fullName(row))
		hit, span, first := shortest(cs, at, q)
		if hit == nil {
			continue
		}
		out = append(out, match{row: row, clusters: cs, hit: hit, score: (span*1024+first)*len(m.order) + i})
	}
	slices.SortStableFunc(out, func(a, b match) int { return cmp.Compare(a.score, b.score) })
	return out
}

// listsNotJoined reports server i asked for, and shown, the rooms not
// joined (B1, B5): live, with rooms.
func (m *Shell) listsNotJoined(i int) bool {
	s := &m.servers[i]
	return !m.refused(s, gaListRooms) && s.hasRooms
}

// groupState is what server i's listing adds to the switcher (B5): a note
// instead of rooms, or "" to show its rooms (none, when it has none).
func (m *Shell) groupState(i int) (note string, rooms bool) {
	s := &m.servers[i]
	ev := s.nj
	switch {
	case !m.listsNotJoined(i), ev.Lost != client.NotLost, ev.NotSent == client.NotLive, ev.NotSent == client.NoRooms:
		return "", false
	case ev.NotSent == client.AlreadyAsked:
		// An open while an ask waits sends nothing (B1); the event holds
		// the wait as it is, which is no failure.
		ev.NotSent = client.Sent
	}
	if why := m.listingFailure(ev); why != "" {
		return "not available: " + why, false
	}
	if ev.Waiting && !s.njHad && len(ev.Rooms) == 0 && ev.More == 0 {
		return "asking" + m.glyphs().ell, false
	}
	return "", true
}

// threadState is what the threads of the switcher's room add to it (slice
// M3.7a3, B6), as groupState says for a server's rooms: a note instead of
// threads, or "" to show them; failed says that the note is a failure.
func (m *Shell) threadState() (note string, failed, threads bool) {
	ref := m.switchThreads
	if ref.id == "" || !m.listsNotJoined(ref.srv) {
		return "", false, false
	}
	const no = "threads not available: "
	if m.threadsUnsent {
		return no + "the request could not be sent", true, false
	}
	kept := m.servers[ref.srv].threads
	ev := kept.List
	if kept.Parent != ref.id || ev.Lost != client.NotLost {
		return "", false, false
	}
	if ev.NotSent == client.AlreadyAsked {
		ev.NotSent = client.Sent // the wait as it is
	}
	if why := m.listingFailure(ev); why != "" {
		return no + why, true, false
	}
	if ev.Waiting && !kept.Answered {
		return "asking for threads" + m.glyphs().ell, false, false
	}
	return "", false, true
}

// offeredThreadNames names the threads not joined of room parent of server
// i as joined ones are (slice M3.7a3, B4): with the room when the sidebar
// has it, else by their own name alone. The room's title is cleaned once,
// for them all.
func (m *Shell) offeredThreadNames(i int, parent string) func(client.NotJoinedRoom) sanitize.Safe {
	name := m.threadNames(i, parent)
	return func(r client.NotJoinedRoom) sanitize.Safe {
		return name(newRoom(client.Room{ID: r.ID, Title: r.Title, Private: r.Private, Parent: parent}))
	}
}

// groupRooms is one server's listed rooms that match q, as rows (B3, B4,
// B6): at most client.MaxNotJoined are matched. skip holds the sidebar's
// rows, and the threads listed above (M3.7a3, B10).
func (m *Shell) groupRooms(i int, q []rune, skip map[roomRef]bool) []match {
	list := m.servers[i].nj.Rooms
	// M3.10i B2: the room open to read is listed also when the listing,
	// which may be partial, lacks it.
	if p := m.peek; p != nil && p.ref.srv == i && m.roomOf(p.ref) == nil {
		if !slices.ContainsFunc(list, func(r client.NotJoinedRoom) bool { return r.ID == p.ref.id }) {
			list = append([]client.NotJoinedRoom{{ID: p.ref.id, Title: p.room.title, Private: p.room.private}}, list...)
		}
	}
	return m.offered(i, list, q, skip, m.withOpenName(i, m.listedName))
}

// withOpenName is name, but for the room of server i open to read its name
// elsewhere on the screen: the list may hold an older title (M3.10i).
func (m *Shell) withOpenName(i int, name func(client.NotJoinedRoom) sanitize.Safe) func(client.NotJoinedRoom) sanitize.Safe {
	return func(r client.NotJoinedRoom) sanitize.Safe {
		if m.peeking(roomRef{i, r.ID}) {
			return m.openRoomName()
		}
		return name(r)
	}
}

// offered is the rooms of list, of server i, that are not in skip and match
// q, as rows, named by name.
func (m *Shell) offered(i int, list []client.NotJoinedRoom, q []rune, skip map[roomRef]bool, name func(client.NotJoinedRoom) sanitize.Safe) []match {
	var out []match
	for _, r := range list[:min(len(list), client.MaxNotJoined)] {
		if skip[roomRef{i, r.ID}] {
			continue // joined already (B3)
		}
		m.switchMatched++
		mt := match{row: sideRow{ref: roomRef{i, r.ID}}, listed: true, room: r, name: name(r)}
		if len(q) > 0 {
			cs, at := clustersOf(mt.name)
			hit, span, first := shortest(cs, at, q)
			if hit == nil {
				continue
			}
			mt.clusters, mt.hit, mt.score = cs, hit, span*1024+first
		}
		out = append(out, mt)
	}
	return out
}

// switchList works out the switcher's list: the stops (the rooms, joined
// then not joined, B4) and the rows with the heading, the states and the
// dim rows (B2, B5, B6, B7).
func (m *Shell) switchList() (stops []match, items []swItem) {
	if m.picking() {
		return m.moveList() // M3.5a4, B3
	}
	m.switchMatched = 0
	q := []rune(strings.ToLower(string(m.query)))
	joined := m.switchJoined(q)
	type block struct {
		srv   int
		rooms []match
		note  string
		more  int
	}
	var blocks []block
	var listed []match
	var inSidebar map[roomRef]bool // the sidebar's rows, built once per list
	sidebarRows := func() map[roomRef]bool {
		if inSidebar == nil {
			inSidebar = make(map[roomRef]bool, len(m.order))
			for _, row := range m.order {
				if !row.open {
					inSidebar[row.ref] = true
				}
			}
		}
		return inSidebar
	}
	// The threads of the room in view come first (slice M3.7a3, B3).
	th := block{srv: m.switchThreads.srv}
	note, failed, shown := m.threadState()
	th.note = note
	if shown {
		i, parent := m.switchThreads.srv, m.switchThreads.id
		kept := m.servers[i].threads.List
		skip := sidebarRows()
		th.rooms = m.offered(i, kept.Rooms, q, skip, m.withOpenName(i, m.offeredThreadNames(i, parent)))
		// B10: one listed among the rooms too shows once, here.
		for _, r := range kept.Rooms[:min(len(kept.Rooms), client.MaxNotJoined)] {
			skip[roomRef{i, r.ID}] = true
		}
		if len(q) == 0 {
			th.more = kept.More
		}
		listed = append(listed, th.rooms...)
	}
	for i := range m.servers {
		note, rooms := m.groupState(i)
		b := block{srv: i, note: note}
		if rooms {
			b.rooms = m.groupRooms(i, q, sidebarRows())
			if len(q) == 0 {
				b.more = m.servers[i].nj.More
			}
			listed = append(listed, b.rooms...)
		}
		if note != "" || len(b.rooms) > 0 || b.more > 0 {
			blocks = append(blocks, b)
		}
	}
	// N153: a listing may be partial without saying so (spec 4.2.1); the
	// interim answer takes it as whole, here as for /join.
	if len(q) > 0 {
		slices.SortStableFunc(listed, func(a, b match) int { return cmp.Compare(a.score, b.score) })
	}
	stops = append(slices.Clone(joined), listed...)
	for _, mt := range joined {
		items = append(items, swItem{kind: itStop, mt: mt})
	}
	if len(stops) == 0 {
		any := shown && len(m.servers[m.switchThreads.srv].threads.List.Rooms) > 0 // B13 (M3.7a3)
		for i := range m.servers {
			if _, rooms := m.groupState(i); rooms && len(m.servers[i].nj.Rooms) > 0 {
				any = true
			}
		}
		switch {
		case len(m.order) == 0 && !any:
			items = append(items, swItem{kind: itNote, srv: -1, text: "no rooms yet"})
		default:
			items = append(items, swItem{kind: itNoMatch})
		}
	}
	hasThreads := len(th.rooms) > 0 || th.more > 0 || th.note != ""
	if len(blocks) > 0 || hasThreads { // any row of the group: a room, a state, `and N more` (B2)
		items = append(items, swItem{kind: itHead})
	}
	if len(q) == 0 {
		for _, mt := range th.rooms {
			items = append(items, swItem{kind: itStop, mt: mt})
		}
		if th.more > 0 {
			word := " more threads"
			if th.more == 1 {
				word = " more thread"
			}
			items = append(items, swItem{kind: itNote, srv: th.srv, text: "and " + strconv.Itoa(th.more) + word})
		}
		if th.note != "" {
			items = append(items, swItem{kind: itNote, srv: th.srv, text: th.note, noCut: failed})
		}
		for _, b := range blocks {
			for _, mt := range b.rooms {
				items = append(items, swItem{kind: itStop, mt: mt})
			}
			if b.more > 0 {
				items = append(items, swItem{kind: itNote, srv: b.srv, text: "and " + strconv.Itoa(b.more) + " more"})
			}
			if b.note != "" {
				items = append(items, swItem{kind: itNote, srv: b.srv, text: b.note})
			}
		}
	} else {
		for _, mt := range listed {
			items = append(items, swItem{kind: itStop, mt: mt})
		}
		if th.note != "" {
			items = append(items, swItem{kind: itNote, srv: th.srv, text: th.note, noCut: failed})
		}
		for _, b := range blocks {
			if b.note != "" {
				items = append(items, swItem{kind: itNote, srv: b.srv, text: b.note})
			}
		}
	}
	return stops, items
}

// selIndex is the stop the ▶ is on: the one kept by its key, else the
// first (B8).
func (m *Shell) selIndex(stops []match) int {
	if m.switchKeyed {
		if k := slices.IndexFunc(stops, func(mt match) bool { return mt.key() == m.switchAt }); k >= 0 {
			return k
		}
	}
	return 0
}

// moveSwitchSel puts the ▶ on stop k of stops, kept by key.
func (m *Shell) moveSwitchSel(stops []match, k int) {
	m.switchSeen = false
	if len(stops) == 0 {
		m.switchKeyed = false
		return
	}
	k = max(0, min(k, len(stops)-1))
	m.switchAt, m.switchKeyed = stops[k].key(), true
}

// askNotJoinedAll asks each server that lists rooms not joined for its
// listing (B1); an ask while one waits sends nothing.
func (m *Shell) askNotJoinedAll() {
	for i := range m.servers {
		if m.listsNotJoined(i) {
			m.asksListing(i)
		}
	}
}

// asksThreads asks server i's session for the threads of parent; false
// when its queue is full.
func (m *Shell) asksThreads(i int, parent string) bool {
	switch s := &m.servers[i]; {
	case m.askThreads != nil:
		return m.askThreads(i, parent)
	case s.session != nil:
		return s.session.AskThreads(parent)
	}
	return true // no session to ask
}

// askThreadsOfView fixes the room whose threads the switcher lists, the
// one /thread would use (slice M3.7a3, B1, B2, B7), and asks its server
// for them when it lists rooms not joined.
func (m *Shell) askThreadsOfView() {
	m.switchThreads, m.threadsUnsent = roomRef{}, false
	r := m.viewRoom(m.cur)
	if r == nil {
		return
	}
	i := m.cur.srv
	parent, _ := m.threadParent(i, r)
	m.switchThreads = roomRef{i, parent}
	if parent != "" && m.listsNotJoined(i) {
		m.threadsUnsent = !m.asksThreads(i, parent)
	}
}

// threadsEvent keeps the last snapshot of server i's threads not joined
// (slice M3.7a3). One that says only that an ask found the server not live
// or without rooms changes nothing (B8). One with no room says that the
// session forgot them: a failed ask goes too.
func (m *Shell) threadsEvent(i int, ev client.RoomThreads) {
	switch ev.List.NotSent {
	case client.NotLive, client.NoRooms:
		return
	}
	m.servers[i].threads = ev
	m.learnList(i, listedThreads, ev.List, ev.Parent)
	if ev.Parent == "" {
		m.forgetUnsent(i)
	}
}

// forgetUnsent drops the open switcher's note that server i's queue was
// full (B6), where its threads are forgotten. The session kept nothing of
// that ask, so it may send no RoomThreads for it.
func (m *Shell) forgetUnsent(i int) {
	if m.switchThreads.srv == i {
		m.threadsUnsent = false
	}
}

// openSwitcher pushes the switcher with an empty query.
func (m *Shell) openSwitcher() {
	m.push(modeSwitch)
	m.move = nil
	m.query, m.switchKeyed, m.switchSeen = nil, false, false
	m.askNotJoinedAll() // B1
	m.askThreadsOfView()
}

// switchKey handles a key while the switcher is open. Ctrl+C, Ctrl+L,
// Ctrl+T and Ctrl+Y (slice M2.4g) work as anywhere (Ctrl+C always quits,
// docs/DESIGN.md §8.2).
func (m *Shell) switchKey(msg tea.KeyPressMsg, k string) tea.Cmd {
	if k == "esc" || lookupAnywhere(k) == actSwitcher {
		// Esc rule 1; the switcher's own keys close it too (§8.2).
		m.pop()
		m.move = nil
		return nil
	}
	switch k {
	case "enter":
		// The rows are worked out again here (B11), and Enter goes to the
		// room the user saw the ▶ on (B8).
		ms := m.matches()
		want, ok := m.switchChosen(ms)
		k := -1
		if ok {
			k = slices.IndexFunc(ms, func(mt match) bool { return mt.key() == want })
		}
		if k < 0 {
			return m.switchGone(ms, want, ok)
		}
		mt := ms[k]
		picker := m.picking()
		m.pop()
		if picker {
			return m.moveEnter(mt) // M3.5a4, B4
		}
		if mt.listed {
			return m.openToRead(mt)
		}
		// A switch keeps the mode it came from (M2.4h B1): opened over
		// the cursor, the room opens in selection mode as the cursor's
		// Enter; by Left in its place under 60 columns, or from
		// selection mode, it stays there; from the input, there.
		m.cursorGo(mt.row.ref)
		return nil
	case "down", "ctrl+n":
		ms := m.matches()
		m.moveSwitchSel(ms, m.selIndex(ms)+1)
		return nil
	case "up", "ctrl+p":
		ms := m.matches()
		m.moveSwitchSel(ms, m.selIndex(ms)-1)
		return nil
	case "backspace", "ctrl+h":
		if n := len(m.query); n > 0 {
			m.query = m.query[:n-1]
		}
		m.switchKeyed, m.switchSeen = false, false
		return nil
	}
	switch a := lookupAnywhere(k); a {
	case actQuit, actRedraw, actReconnect, actMouse:
		cmd, _ := m.do(a, k, msg)
		return cmd
	}
	if msg.Text != "" && msg.Mod&^(tea.ModShift|tea.ModCapsLock|tea.ModNumLock) == 0 {
		m.addQuery(msg.Text)
	}
	return nil
}

// addQuery adds typed or pasted text to the query: its first line, up to
// maxQuery runes.
func (m *Shell) addQuery(s string) {
	s, _, _ = strings.Cut(strings.ReplaceAll(s, "\r", "\n"), "\n")
	m.query = append(m.query, []rune(s)...)
	m.query = m.query[:min(len(m.query), maxQuery)]
	m.switchKeyed, m.switchSeen = false, false
}

// switchChosen is the room Enter goes to (B8): the one the last frame
// drew the ▶ on, when a frame came after the user's last key; else the one
// that key put it on, kept by its key, or the first. ok is false when no
// room had the ▶.
func (m *Shell) switchChosen(stops []match) (switchKey, bool) {
	switch {
	case m.switchSeen:
		return m.switchDrawn, m.switchDrawnAny
	case m.switchKeyed:
		return m.switchAt, true
	case len(stops) > 0:
		return stops[0].key(), true
	}
	return switchKey{}, false
}

// switchGone is Enter when the room the user chose (want, if ok) has left
// the list since. A room not joined whose server signed out by then says
// so, as d3's join does (B11); else the ▶ goes to the first room (B8),
// drawn by the next frame, and nothing is sent.
func (m *Shell) switchGone(stops []match, want switchKey, ok bool) tea.Cmd {
	if i := want.ref.srv; ok && want.listed && i >= 0 && i < len(m.servers) && m.refused(&m.servers[i], gaJoin) {
		m.pop()
		return m.openToRead(match{row: sideRow{ref: want.ref}, listed: true})
	}
	m.moveSwitchSel(stops, 0)
	return nil
}

// switchHeight is the rows the box is sized for: the list with nothing
// typed, so that the box keeps its height while the user types (n rows
// are drawn now). Typed, it counts the rows of the listings as they are,
// with no match worked out (B6), and their heading; not `and N more`,
// which comes past client.MaxNotJoined, far above the box's rows.
func (m *Shell) switchHeight(n int) int {
	if len(m.query) == 0 {
		return n
	}
	if m.picking() {
		return max(len(m.moveStops(m.move.from, nil)), n)
	}
	group := 0 // the rows under the heading
	switch note, _, threads := m.threadState(); {
	case note != "":
		group++
	case threads:
		group += min(len(m.servers[m.switchThreads.srv].threads.List.Rooms), client.MaxNotJoined)
	}
	for i := range m.servers {
		note, rooms := m.groupState(i)
		switch {
		case note != "":
			group++
		case rooms:
			group += min(len(m.servers[i].nj.Rooms), client.MaxNotJoined)
		}
	}
	if group > 0 {
		group++ // the heading
	}
	rows := len(m.order)
	for _, row := range m.order {
		if row.open {
			rows-- // listed with those not joined
		}
	}
	return max(rows+group, n)
}

// switchGeom is where the switcher goes on a w × h screen: a box near the
// top, or under 60 columns (or with too few rows for a box) the whole
// screen above the status bar.
type switchGeom struct {
	framed      bool // a box, else the whole screen
	box              // the box with its borders
	inner, list int  // the content's width; rows of the list
	noRule      bool // no rule under the query: it gave way to a row of the list
	col, row0   int  // the content's first cell
}

func (m *Shell) switchGeom(w, h, n int) switchGeom { return popupGeom(w, h, n, 0) }

// popupGeom is the switcher's box for a list of n rows, and the input
// history's (history_popup.go), which has extra rows after its list.
func popupGeom(w, h, n, extra int) switchGeom {
	avail := h - 1 // above the status bar
	if w < narrowWidth || avail < 2+2+1+2+extra {
		g := switchGeom{inner: w - 2, list: max(avail-2-extra, 0), col: 1}
		if g.list < 1 {
			// With no room for a row of the list (the history's with a
			// draft on a 4-row screen), the rule under the query gives way
			// to one (fix-short-screen-compact-layout, F5).
			g.list, g.noRule = max(avail-1-extra, 0), true
		}
		return g
	}
	bw := min(w-6, switchBoxMax)
	list := min(switchRowsMax, avail-6-extra, max(n, 1))
	g := switchGeom{framed: true, inner: bw - 4, list: list}
	g.box = box{x: (w - bw) / 2, bw: bw, bh: list + 4 + extra}
	g.y = (avail - g.bh) / 3
	g.col, g.row0 = g.x+2, g.y+1
	return g
}

// switchTitle is the switcher's title before the query: the picker of a
// move's is `Move to ` (M3.5a4, B3).
func (m *Shell) switchTitle() string {
	if m.picking() {
		return "Move to "
	}
	return "Go to "
}

// switchRows draws the switcher's content: the query, a rule, and the list
// rows (the stops, the heading and the dim rows of switchList), scrolled so
// that the ▶ is in view.
func (m *Shell) switchRows(g switchGeom, stops []match, items []swItem) []line {
	gl := m.glyphs()
	w := g.inner
	title := m.switchTitle()
	q := sanitize.Tail(string(m.query), w-len(title)-1)
	out := []line{line{glyph(title, stBold), sp(q, stPlain)}.fit(w)}
	if !g.noRule {
		out = append(out, line{glyph(strings.Repeat(gl.hrule, w), stFaint)})
	}
	sel := m.selIndex(stops)
	at, n := 0, 0 // the item the ▶ is on; the stops passed
	for k, it := range items {
		if it.kind == itStop {
			if n == sel {
				at = k
			}
			n++
		}
	}
	// The dim rows right after the ▶'s room (`and N more`, a state) are
	// drawn with it where they fit: the ▶'s room stays in view.
	end := at
	for end+1 < len(items) && items[end+1].kind != itStop && end-at < g.list-1 {
		end++
	}
	first := max(0, min(end-g.list+1, at))
	for i := range g.list {
		var l line
		if j := first + i; j < len(items) {
			l = m.switchItem(items[j], w, items[j].kind == itStop && j == at)
		}
		out = append(out, l.fit(w))
	}
	return out
}

// switchItem draws one row of the list (B2, B3, B5, B6, B7).
func (m *Shell) switchItem(it swItem, w int, chosen bool) line {
	switch it.kind {
	case itStop:
		return m.switchRow(it.mt, w, chosen)
	case itHead:
		const head = "not joined "
		return line{glyph(head+strings.Repeat(m.glyphs().hrule, max(w-len(head), 0)), stFaint)}
	case itNoMatch:
		// The query is the user's text: drawn through sanitize.
		return line{glyph("  no room matches ", stFaint), sp(sanitize.Line(string(m.query)), stFaint)}
	}
	// A note: a state, `and N more`, `no rooms yet`; the server's tag at
	// the end with more than one server (B5).
	var tag line
	if it.srv >= 0 && len(m.servers) > 1 {
		tag = line{glyph("  ", stFaint), sp(m.servers[it.srv].nameIn(min(w/3, 20)), stFaint)}
	}
	text := line{glyph("  "+it.text, stFaint)}
	if it.noCut && text.width() > w-tag.width() {
		tag = nil
	}
	return text.fit(w - tag.width()).cat(tag)
}

// switchRow draws one room of the list: the ▶ on the chosen one, the
// name with the matched letters underlined, and, with more than one
// server, the server at the end.
func (m *Shell) switchRow(mt match, w int, chosen bool) line {
	gl := m.glyphs()
	plain, hit := stPlain, stMatch
	if chosen {
		plain, hit = stChosen, stChosenMatch
	}
	mark := "  "
	if chosen {
		mark = gl.sel
	}
	var tag line
	if len(m.servers) > 1 {
		s := m.servers[mt.row.ref.srv]
		tag = line{glyph("  ", plain), sp(s.nameIn(min(w/3, 20)), stFaint)}
		if chosen {
			tag[1].st = stChosen
		}
	}
	name := line{glyph(mark, plain)}
	if mt.clusters == nil {
		if mt.listed {
			name = append(name, sp(mt.name, plain))
		} else {
			name = append(name, sp(m.fullName(mt.row), plain))
		}
	} else {
		// Runs of clusters with one style; whole clusters of safe text are
		// safe text.
		var b strings.Builder
		on := false
		flush := func() {
			if b.Len() > 0 {
				st := plain
				if on {
					st = hit
				}
				name = append(name, sp(sanitize.Line(b.String()), st))
				b.Reset()
			}
		}
		for k, c := range mt.clusters {
			if mt.hit[k] != on {
				flush()
				on = mt.hit[k]
			}
			b.WriteString(c)
		}
		flush()
	}
	// The sidebar's mark (the M2.2f mockup), before the server tag.
	if r := m.roomOf(mt.row.ref); r != nil {
		if mk, ok := m.mark(r, false); ok {
			if chosen && mk.st != stMention {
				mk.st = stChosen
			}
			tag = append(line{mk}, tag...)
		}
	}
	room := w - tag.width()
	var cnt line
	if mt.listed && mt.room.Members >= 0 {
		// B3: the count, dim, before the server's tag; `12 members`, `1
		// member`, and `12` where the name would otherwise be cut. N35:
		// Members is the distinct users of `members`, or `member_count`
		// when larger (client.NotJoinedRoom).
		n := strconv.Itoa(mt.room.Members)
		c := n + " members"
		if mt.room.Members == 1 {
			c = n + " member"
		}
		if name.width()+2+len(c) > room {
			c = n
		}
		st := stFaint
		if chosen {
			st = stChosen
		}
		cnt = line{glyph("  ", plain), glyph(c, st)}
	}
	name = name.fit(max(room-cnt.width(), 0))
	if chosen {
		name[len(name)-1].st = restyle(name[len(name)-1].st)
	}
	return name.cat(cnt).cat(tag)
}

// restyle keeps a padding segment in the chosen row's reverse video.
func restyle(st style) style {
	if st == stPlain {
		return stChosen
	}
	return st
}

// overlaySwitch draws the switcher over the shell's lines (all but the
// status bar), and returns the cursor's place: at the end of the query.
func (m *Shell) overlaySwitch(out []line, w, h int) *tea.Cursor {
	stops, items := m.switchList()
	g := m.switchGeom(w, h, m.switchHeight(len(items)))
	m.drawPopup(out, w, h, g, m.switchRows(g, stops, items))
	// The ▶ as drawn: Enter goes there (B8).
	m.switchSeen, m.switchDrawnAny = true, len(stops) > 0
	if m.switchDrawnAny {
		m.switchDrawn = stops[m.selIndex(stops)].key()
	}
	title := m.switchTitle()
	q := sanitize.Tail(string(m.query), g.inner-len(title)-1)
	return tea.NewCursor(g.col+len(title)+q.Width(), g.row0)
}

// drawPopup draws blk in the switcher's box g, or over the whole screen
// above the status bar.
func (m *Shell) drawPopup(out []line, w, h int, g switchGeom, blk []line) {
	if !g.framed {
		drawFull(out, w, h-1, blk)
		return
	}
	m.drawBox(out, w, g.box, boxFrame{st: stPlain, pad: " "}, blk)
}
