package ui

import (
	"cmp"
	"slices"
)

// The input history (docs/DESIGN.md §8.3; slice M2.3e, the brief's
// decisions B1–B4 and B12): what Enter accepted in this run, per room,
// in memory only (§4.6), within a byte limit across all rooms.

// defaultHistory is the history's limit when config.toml does not set
// input_history_mib (B4): 5 MiB.
const defaultHistory = 5 << 20

// histKey is a room's history (B2): the server's normalized address, as
// the token store keys it, the account's user_id on it, and the room id;
// "" for a post without a room (the placeholder pane of a server
// without rooms).
type histKey struct{ addr, user, room string }

// histEntry is one saved text and when it was saved, by a count that
// orders entries across rooms.
type histEntry struct {
	text string
	seq  uint64
}

// inputHistory holds each room's entries, oldest first, and their total
// size in bytes. Nothing of it is ever written to disk (B3).
type inputHistory struct {
	rooms map[histKey][]histEntry
	bytes int
	seq   uint64
	// gen counts the changes, so that what is worked out from the
	// history can be kept until the next one (history_popup.go).
	gen uint64
}

// add saves text in room k at the top, the copy already there moving
// up (B2), then drops the oldest entries, of whichever room holds them,
// while the total is over limit (B4). A text larger than the whole
// limit, or any with a limit of 0 or less, is not saved.
func (h *inputHistory) add(k histKey, text string, limit int) {
	if len(text) > limit || text == "" {
		return
	}
	if h.rooms == nil {
		h.rooms = map[histKey][]histEntry{}
	}
	es := h.rooms[k]
	for i, e := range es {
		if e.text == text {
			es = append(es[:i:i], es[i+1:]...)
			h.bytes -= len(text)
			break
		}
	}
	h.seq++
	h.rooms[k] = append(es, histEntry{text, h.seq})
	h.bytes += len(text)
	h.gen++
	h.trim(limit)
}

// trim drops the oldest entries, across rooms, until the total is at
// most limit (B4: also when the limit is lowered).
func (h *inputHistory) trim(limit int) {
	for h.bytes > max(limit, 0) {
		var oldest histKey
		found := false
		for k, es := range h.rooms {
			if !found || es[0].seq < h.rooms[oldest][0].seq {
				oldest, found = k, true
			}
		}
		if !found {
			h.bytes = 0
			return
		}
		es := h.rooms[oldest]
		h.bytes -= len(es[0].text)
		h.gen++
		// The slice keeps its array: nothing dropped stays referenced.
		es[0] = histEntry{}
		if len(es) == 1 {
			delete(h.rooms, oldest)
		} else {
			h.rooms[oldest] = es[1:]
		}
	}
}

// move puts the entries of from under to, merged with to's own by when
// each was saved; a text in both is kept once, at its newer place (B2's
// rule), so the total changes only by what the merge drops.
func (h *inputHistory) move(from, to histKey) {
	src := h.rooms[from]
	if from == to || len(src) == 0 {
		return
	}
	delete(h.rooms, from)
	all := append(slices.Clone(h.rooms[to]), src...)
	slices.SortStableFunc(all, func(a, b histEntry) int { return cmp.Compare(a.seq, b.seq) })
	seen := make(map[string]bool, len(all))
	out := make([]histEntry, 0, len(all))
	for i := len(all) - 1; i >= 0; i-- {
		if seen[all[i].text] {
			h.bytes -= len(all[i].text)
			continue
		}
		seen[all[i].text] = true
		out = append(out, all[i])
	}
	slices.Reverse(out)
	h.rooms[to] = out
	h.gen++
}

// moveUser moves every room of user from on the server at addr to user
// to (B15: the same account under a new user_id, N70, or a guest without
// a token, new at each connection).
func (h *inputHistory) moveUser(addr, from, to string) {
	for _, k := range h.keys(func(k histKey) bool { return k.addr == addr && k.user == from }) {
		h.move(k, histKey{addr, to, k.room})
	}
}

// moveRoomless moves the room-less entries of each account on the
// server at addr to room (B16, N6: the first room a server without
// rooms learns).
func (h *inputHistory) moveRoomless(addr, room string) {
	for _, k := range h.keys(func(k histKey) bool { return k.addr == addr && k.room == "" }) {
		h.move(k, histKey{addr, k.user, room})
	}
}

// drop forgets every room of user on the server at addr (N94: the
// server removed the account).
func (h *inputHistory) drop(addr, user string) {
	for _, k := range h.keys(func(k histKey) bool { return k.addr == addr && k.user == user }) {
		for _, e := range h.rooms[k] {
			h.bytes -= len(e.text)
		}
		delete(h.rooms, k)
		h.gen++
	}
}

// keys are the history's keys that keep holds.
func (h *inputHistory) keys(keep func(histKey) bool) []histKey {
	var out []histKey
	for k := range h.rooms {
		if keep(k) {
			out = append(out, k)
		}
	}
	return out
}

// list is room k's texts, newest first.
func (h *inputHistory) list(k histKey) []string {
	es := h.rooms[k]
	out := make([]string, 0, len(es))
	for i := len(es) - 1; i >= 0; i-- {
		out = append(out, es[i].text)
	}
	return out
}

// historyLimit is the history's limit in bytes: Options.InputHistory,
// or the default; 0 when it is off.
func (m *Shell) historyLimit() int {
	switch n := m.opts.InputHistory; {
	case n < 0:
		return 0
	case n == 0:
		return defaultHistory
	default:
		return n
	}
}

// histKeyOf is the current room's history key; false while the
// account's user_id on its server is not known (B12), or without a
// server.
func (m *Shell) histKeyOf(ref roomRef) (histKey, bool) {
	if ref.srv < 0 || ref.srv >= len(m.servers) {
		return histKey{}, false
	}
	return m.histKeyAs(ref, m.servers[ref.srv].youID)
}

// histKeyAs is ref's history key for user, a user_id on ref's server;
// false for "" or without a server.
func (m *Shell) histKeyAs(ref roomRef, user string) (histKey, bool) {
	if ref.srv < 0 || ref.srv >= len(m.servers) {
		return histKey{}, false
	}
	if user == "" {
		// B12: before the run's first sign-in on a server without
		// rooms, no account to keep it under.
		return histKey{}, false
	}
	room := ref.id
	if m.viewRoom(ref) == nil {
		room = "" // the server's own row, as sendDraft sends it
	}
	return histKey{m.servers[ref.srv].addr, user, room}, true
}

// remember saves text, as Enter accepted it, in the current room's
// history (B1), and reports whether it did: not while the user_id is not
// known (B12).
func (m *Shell) remember(text string) bool {
	k, ok := m.histKeyOf(m.cur)
	if ok {
		m.history.add(k, text, m.historyLimit())
	}
	return ok
}

// historyHere is the current room's history, newest first; empty while
// the user_id is not known (B12).
func (m *Shell) historyHere() []string {
	k, ok := m.histKeyOf(m.cur)
	if !ok {
		return nil
	}
	return m.history.list(k)
}

// histWalk is a walk through the current room's history with Alt+Up and
// Alt+Down (B10): the room, the entry shown (0 the newest), the draft
// held before the first step and its cursor, and the draft as the last
// step left it.
type histWalk struct {
	on     bool
	room   roomRef
	at     int
	held   []rune
	back   int
	recall []rune
	gen    uint64 // the history's change count when it began
	// comp is the completion popup's state when it began, put back with
	// held: an Esc on held's word holds, and a shown popup shows again
	// (slice M3.1c2, B1 and B7; found by the third re-check).
	comp completion
}

// walking reports whether a walk is on: begun in the current room, its
// recalled text unchanged (B11: any key that changes the draft, or a
// switch of rooms, ends it; the draft is never changed in place, so a
// changed one is another array or length), and the history unchanged
// under it (a lowered limit, or a merge of another user_id's, would
// leave its place pointing into another list).
func (m *Shell) walking() bool {
	w := &m.walk
	return w.on && w.room == m.cur && w.gen == m.history.gen &&
		first(w.recall) == first(m.draft) && len(w.recall) == len(m.draft)
}

// walkHistory is Alt+Up (older, step 1) and Alt+Down (newer, -1), as Up
// and Down in readline: the draft becomes the entry, the cursor at its
// end; past the newest the draft held before the first step comes back.
// The entries are never changed. It reports false, changing nothing,
// when there is nothing to step to: no history, or Alt+Down outside a
// walk (B13: the key is then Esc, then the key).
func (m *Shell) walkHistory(step int) bool {
	list := m.historyHere()
	w := &m.walk
	if !m.walking() {
		if step < 0 || len(list) == 0 {
			m.walk = histWalk{}
			return false
		}
		*w = histWalk{on: true, room: m.cur, at: -1, held: m.draft, back: m.back, gen: m.history.gen, comp: m.comp}
	}
	w.at = min(w.at+step, len(list)-1)
	if w.at < 0 {
		m.draft, m.back, m.inTop = w.held, w.back, 0
		m.comp = w.comp
		m.comp.draft = slices.Clone(m.draft) // as left: no change to follow
		m.walk = histWalk{}
		return true
	}
	m.useHistory(list[w.at])
	w.recall = m.draft
	return true
}
