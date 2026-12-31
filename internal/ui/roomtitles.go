package ui

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// Room titles in message text (A.3; slice M3.10b, brief
// docs/briefs/M3.10b.md, B11 to B16; docs/DESIGN.md §4.3): what the pane
// gives render for a `#room_id` that names a room or thread of its server's
// sidebar, or one not joined that a list has named (slice M3.10d, brief
// docs/briefs/M3.10d.md, B1 to B7) or an ask's answer has (slice M3.10e,
// brief docs/briefs/M3.10e.md). Titles and IDs are server bytes; they
// reach the screen through sanitize and render only.

// textHasHash reports a text that may hold a `#room_id`: one with a `#`,
// or in markdown one with an `&`, which a character reference turns into a
// `#` as drawn (B15). A command's row, as its echo (echoLines), has no room
// style and no title: it is no message's or notice's text (B11). Nor has a
// waiting thread's: its title is drawn as it will be created.
func textHasHash(it *item) bool {
	if it.m.Body == nil || it.out != nil && (isCommandEntry(it.out.e) || isThreadEntry(it.out.e)) {
		return false
	}
	t, md := bodyText(it.m.Body)
	return strings.Contains(t, "#") || md && strings.Contains(t, "&")
}

// roomLookup is the lookup render asks about a `#room_id` of p's messages.
func (m *Shell) roomLookup(p *paneData) func(string) (sanitize.Safe, bool) {
	i := p.srv
	return func(id string) (sanitize.Safe, bool) { return m.shownTitle(i, id) }
}

// shownTitle is the title drawn in place of `#id` on server i, "" for a room
// drawn by its ID (M3.10g, B1, B2), and whether id names a room at all: the
// rooms of the server's sidebar (B11), then the learned ones (M3.10d, B1).
func (m *Shell) shownTitle(i int, id string) (sanitize.Safe, bool) {
	if i < 0 || i >= len(m.servers) {
		return sanitize.Safe{}, false
	}
	t, ok := m.servers[i].titles[id]
	if !ok {
		t, ok = m.servers[i].learned.titles[id]
	}
	return t, ok
}

// otherTitle is the title of a room of server i that is drawn by its ID, for
// the dim part after it in the `o` view (M3.10g, B7): "" when the room has
// none, one that shows nothing, or the ID's own ignoring case.
func (m *Shell) otherTitle(i int, id string) sanitize.Safe {
	raw := ""
	if r := m.servers[i].rooms[id]; r != nil {
		raw = r.title
	} else if e := m.servers[i].learned.rooms[id]; e != nil {
		raw = e.title
	}
	t := unprefixed(sanitize.Ident(raw).String())
	if !sanitize.Visible(t) || strings.EqualFold(t, sanitize.Ident(id).String()) {
		return sanitize.Safe{}
	}
	return sanitize.Ident(t)
}

// noteTitles works out server i's titles again when a room's ID or title
// changed, in the sidebar or among the learned ones, and then draws its
// panes again (B15, B16; M3.10d, B7): not for an unread count, and not per
// message or draw.
func (m *Shell) noteTitles(i int) {
	s := &m.servers[i]
	ell := m.glyphs().ell
	side := !s.sameTitles(ell)
	if side {
		// Only a room that is new or renamed is cleaned: a title and an ID
		// have no length cap, and cleaning reads all of them.
		src := make(map[string]roomTitle, len(s.rooms))
		for id, r := range s.rooms {
			t, ok := s.titleSrc[id]
			if !ok || t.raw != r.title || t.ell != ell {
				t = cleanTitle(id, r.title)
				t.cutAt(ell)
				m.titleCleans++
			}
			src[id] = t
		}
		s.titleSrc = src
		s.learned.forgetJoined(s.rooms)
	}
	if !side && !s.learned.changed {
		return
	}
	s.learned.changed = false
	known, cleaned := s.learned.cleaned(ell)
	m.titleCleans += cleaned
	var steps int
	s.titles, s.learned.titles, steps = roomTitles(s.titleSrc, known)
	m.titleSteps += steps
	s.titleGen++
	m.dirtyPanes(i)
}

// sameTitles reports whether the sidebar's rooms and their titles are those
// the titles were worked out from, cut with the ellipsis ell.
func (s *server) sameTitles(ell string) bool {
	if len(s.rooms) != len(s.titleSrc) {
		return false
	}
	for id, r := range s.rooms {
		if t, ok := s.titleSrc[id]; !ok || t.raw != r.title || t.ell != ell {
			return false
		}
	}
	return true
}

// The learned rooms (M3.10d, B2): the rooms and threads not joined that the
// lists in place name, and the latest maxEarlierRooms of earlier lists.
const (
	maxEarlierRooms = 500
	// maxLearnedTitle is how many bytes of a learned title are kept, and
	// maxLearnedID the longest ID learned, of a room and of the room of a
	// thread that an answer or `updated` names (docs/DESIGN.md §4.6): none
	// has a length cap, and an earlier room is held after its frame's list
	// is gone.
	maxLearnedTitle = 4096
	maxLearnedID    = client.MaxRoomAskID // one over it is not asked about
)

// The lists that name rooms not joined.
const (
	listedRooms   = iota // the server's rooms not joined
	listedThreads        // one room's threads not joined
	listKinds
)

// learnedRoom is one of them: the raw title and the private flag that the
// latest list, ask's answer or `updated` gave it (M3.10e B13), a thread's
// room, and the cleaned title.
type learnedRoom struct {
	title   string
	private bool
	parent  string
	clean   *roomTitle // nil until worked out
}

// learnedRooms is what a server keeps of the rooms not joined. A room in
// the sidebar is never in it (B3).
type learnedRooms struct {
	lists [listKinds][]client.NotJoinedRoom // as last received
	asked [listKinds]bool                   // an ask waited at the last event
	rooms map[string]*learnedRoom           // of the lists and of earlier
	// earlier are the rooms no list in place names, the oldest first.
	earlier []string
	// titles are drawn in place of each `#room_id` (B6; M3.10g).
	titles map[string]sanitize.Safe
	// changed: an ID or a title changed since titles was worked out.
	changed bool
}

// learnList takes the list of kind k that an event of server i holds, of
// the threads of room parent for listedThreads. A list that waits, failed or
// is sent again without a room joined since comes with the rooms of the last
// answer, so a repeat changes nothing.
//
// N197: a room a list named is known with its last title until another list,
// an ask's answer or a rename in `updated` (learnTold) gives a new one, also
// when it was deleted or made private since.
func (m *Shell) learnList(i, k int, ev client.NotJoined, parent string) {
	s := &m.servers[i]
	l := &s.learned
	list := make([]client.NotJoinedRoom, 0, min(len(ev.Rooms), client.MaxNotJoined))
	for _, r := range ev.Rooms[:min(len(ev.Rooms), client.MaxNotJoined)] {
		if s.rooms[r.ID] == nil && len(r.ID) <= maxLearnedID {
			r.Title = learnedTitle(r.Title)
			list = append(list, r)
		}
	}
	answer := l.asked[k] && m.answered(ev)
	l.asked[k] = ev.Waiting
	old := l.lists[k]
	if !answer && slices.Equal(old, list) {
		return
	}
	had := make(map[string]client.NotJoinedRoom, len(old))
	for _, r := range old {
		had[r.ID] = r
	}
	l.lists[k] = list
	if l.rooms == nil {
		l.rooms = map[string]*learnedRoom{}
	}
	named := make(map[string]bool, len(list))
	for _, r := range list {
		named[r.ID] = true
		e := l.rooms[r.ID]
		// B2: the latest title counts, so a room this list held just so does
		// not take back what the other list said since, unless answered again.
		if e != nil && !answer && had[r.ID] == r {
			continue
		}
		if e == nil {
			e = &learnedRoom{}
			l.rooms[r.ID] = e
			l.changed = true
		} else if e.title != r.Title {
			l.changed = true
		}
		e.title, e.private = r.Title, r.Private
		if k == listedThreads {
			e.parent = parent
		}
	}
	for _, other := range l.lists {
		for _, r := range other {
			named[r.ID] = true
		}
	}
	l.earlier = slices.DeleteFunc(l.earlier, func(id string) bool { return named[id] })
	for _, r := range old {
		if !named[r.ID] && l.rooms[r.ID] != nil {
			named[r.ID] = true
			l.earlier = append(l.earlier, r.ID)
		}
	}
	l.trim()
	m.noteTitles(i)
	m.peekLearned(i)
}

// learnTold takes what an ask's answer or a room_update's updated told of
// rooms not joined of server i (slice M3.10e, docs/briefs/M3.10e.md, B5,
// B12): an answer (ev.Teach) makes its room known, among the rooms of
// earlier lists as the latest; an update only renames a known one. The
// latest to arrive counts (B13; the session has compared an answer with a
// newer record it holds): the lists in place keep the titles they came with,
// so a list only sent again takes no rename back.
//
// N197: what an ask and `updated` teach.
func (m *Shell) learnTold(i int, ev client.RoomsNamed) {
	s := &m.servers[i]
	l := &s.learned
	for _, r := range ev.Rooms {
		if s.rooms[r.ID] != nil || len(r.ID) > maxLearnedID {
			continue
		}
		e := l.rooms[r.ID]
		if e == nil && !ev.Teach {
			continue
		}
		if ev.Teach && !l.listed(r.ID) {
			l.earlier = slices.DeleteFunc(l.earlier, func(id string) bool { return id == r.ID })
			l.earlier = append(l.earlier, r.ID)
		}
		title := learnedTitle(r.Title)
		if e == nil {
			if l.rooms == nil {
				l.rooms = map[string]*learnedRoom{}
			}
			e = &learnedRoom{}
			l.rooms[r.ID] = e
			l.changed = true
		} else if e.title != title {
			l.changed = true
		}
		e.title, e.private = title, r.Private
		if r.Parent != "" && len(r.Parent) <= maxLearnedID {
			e.parent = r.Parent
		}
	}
	l.trim()
	m.noteTitles(i)
	m.peekLearned(i)
}

// listed reports a room that a list in place names.
func (l *learnedRooms) listed(id string) bool {
	for _, list := range l.lists {
		if slices.ContainsFunc(list, func(r client.NotJoinedRoom) bool { return r.ID == id }) {
			return true
		}
	}
	return false
}

// trim forgets the oldest rooms of earlier lists past maxEarlierRooms.
func (l *learnedRooms) trim() {
	if n := len(l.earlier) - maxEarlierRooms; n > 0 {
		for _, id := range l.earlier[:n] {
			delete(l.rooms, id)
		}
		l.earlier = slices.Delete(l.earlier, 0, n)
		l.changed = true
	}
}

// learnedTitle is t cut to maxLearnedTitle bytes, at a rune's start.
func learnedTitle(t string) string {
	if len(t) <= maxLearnedTitle {
		return t
	}
	n := maxLearnedTitle
	for n > 0 && !utf8.RuneStart(t[n]) {
		n--
	}
	return strings.Clone(t[:n])
}

// forgetJoined drops the rooms the sidebar holds (B3).
func (l *learnedRooms) forgetJoined(joined map[string]*room) {
	gone := func(id string) bool { return joined[id] != nil }
	for id := range l.rooms {
		if gone(id) {
			delete(l.rooms, id)
		}
	}
	l.earlier = slices.DeleteFunc(l.earlier, gone)
	for k := range l.lists {
		l.lists[k] = slices.DeleteFunc(l.lists[k], func(r client.NotJoinedRoom) bool { return gone(r.ID) })
	}
}

// cleaned are the learned rooms' titles, cut with the ellipsis ell, and how
// many of them it cleaned for that.
func (l *learnedRooms) cleaned(ell string) (src map[string]roomTitle, n int) {
	src = make(map[string]roomTitle, len(l.rooms))
	for id, e := range l.rooms {
		if e.clean == nil || e.clean.raw != e.title || e.clean.ell != ell {
			t := cleanTitle(id, e.title)
			t.cutAt(ell)
			e.clean = &t
			n++
		}
		src[id] = *e.clean
	}
	return src, n
}

// forgetLearned forgets server i's learned rooms (M3.10d, B4). A sidebar
// room drawn by its ID because of one is drawn by its title again (M3.10g,
// B3).
func (m *Shell) forgetLearned(i int) {
	s := &m.servers[i]
	drawn := len(s.learned.rooms) > 0
	s.learned = learnedRooms{changed: drawn}
	if drawn {
		m.noteTitles(i)
	}
}

// roomTitle is a room's title for its `#room_id` in text, before other
// rooms' titles and IDs are looked at.
type roomTitle struct {
	raw   string
	shown sanitize.Safe // the zero Safe: the ID is drawn
	// key and idKey are the collision keys of the title and of the ID; key
	// is "" for a title that shows nothing.
	key, idKey string
	// cutKey is the collision key of shown as drawn when it is cut, ""
	// when it is drawn whole; ell is the ellipsis it was cut with (M3.10g,
	// B3).
	cutKey, ell string
	// endKey is the collision key of shown as drawn, without the punctuation
	// at its end; ended: it had some (M3.10g, B2).
	endKey string
	ended  bool
}

// cutAt works out r's cut form with the ellipsis ell, and its endKey.
func (r *roomTitle) cutAt(ell string) {
	r.ell, r.cutKey, r.endKey, r.ended = ell, "", "", false
	if r.shown.String() == "" {
		return
	}
	drawn := r.key
	if r.shown.Width() > render.MaxRoomTitle {
		r.cutKey = sanitize.Key(cutCells(r.shown, render.MaxRoomTitle, ell).String())
		drawn = r.cutKey
	}
	r.endKey = withoutEnd(drawn)
	r.ended = r.endKey != drawn
}

// withoutEnd is the collision key k without the punctuation at its end,
// spaces between it and marks on it too. A `_` is part of the word, as in a
// `#room_id` (A.3).
func withoutEnd(k string) string {
	for {
		bare := strings.TrimRightFunc(k, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsMark(r) })
		r, n := utf8.DecodeLastRuneInString(bare)
		if !unicode.IsPunct(r) || r == '_' {
			return k
		}
		k = strings.TrimRightFunc(bare[:len(bare)-n], unicode.IsSpace)
	}
}

// cleanTitle is raw as the title of room id: locks and muted marks at its
// start dropped, as for a public thread's name, and not shown where
// nameAfterID refuses it (B13) or with a # or @ in it, also one its collision
// key makes of a look-alike (M3.10g, B2): `#General #Ops` reads as two rooms.
func cleanTitle(id, raw string) roomTitle {
	r := roomTitle{raw: raw, idKey: sanitize.Key(id)}
	t := unprefixed(sanitize.Ident(raw).String())
	if !sanitize.Visible(t) {
		return r
	}
	r.key = sanitize.Key(t)
	if nameAfterID(t, id) && !strings.ContainsAny(t, "#@") && !strings.ContainsAny(r.key, "#@") {
		r.shown = sanitize.Ident(t)
	}
	return r
}

// roomTitles is the title drawn in place of each `#room_id` of the sidebar's
// rooms, side, and of the learned ones, known: the cleaned one, or none, by
// the rule for a mention's name (B13; docs/DESIGN.md §4.3) and that of M3.10g
// (B2, B3), when it could be read as another room:
//
//   - among the rooms of either, one whose title, whole or cut, has the
//     collision key of another's title, whole or cut, or ID, or has it
//     without the punctuation at its own end;
//   - a learned room against a sidebar room, also when only the sidebar
//     room's title has punctuation at its end;
//   - a sidebar room only against a learned room's ID.
//
// It is linear in the rooms; steps counts the keys noted and looked up.
func roomTitles(side, known map[string]roomTitle) (sideOut, knownOut map[string]sanitize.Safe, steps int) {
	s, k := newRoomKeys(side), newRoomKeys(known)
	sideOut = shownTitles(side, func(r roomTitle, id string) bool {
		return s.alike(r, id, r.ended) || k.isID(r, id)
	})
	knownOut = shownTitles(known, func(r roomTitle, id string) bool {
		return k.alike(r, id, r.ended) || s.alike(r, id, true)
	})
	return sideOut, knownOut, s.steps + k.steps
}

// shownTitles are the titles of rooms, none for one that hidden reports.
func shownTitles(rooms map[string]roomTitle, hidden func(r roomTitle, id string) bool) map[string]sanitize.Safe {
	out := make(map[string]sanitize.Safe, len(rooms))
	for id, r := range rooms {
		if r.shown.String() != "" && hidden(r, id) {
			r.shown = sanitize.Safe{}
		}
		out[id] = r.shown
	}
	return out
}

// roomKeys are the collision keys of a set of rooms: of their IDs, of their
// titles, whole and cut, and of their titles as drawn without the punctuation
// at the end.
type roomKeys struct {
	ids, titles, ends keyOwners
	steps             int
}

func newRoomKeys(rooms map[string]roomTitle) *roomKeys {
	k := &roomKeys{keyOwners{}, keyOwners{}, keyOwners{}, 0}
	for id, r := range rooms {
		k.steps += 4
		k.ids.note(r.idKey, id)
		k.titles.note(r.key, id)
		k.titles.note(r.cutKey, id)
		k.ends.note(r.endKey, id)
	}
	return k
}

// isID reports whether room id's title r, whole, cut or without the
// punctuation at its end, reads as the ID of another room of k.
func (k *roomKeys) isID(r roomTitle, id string) bool {
	k.steps += 3
	return k.ids.other(r.key, id) || k.ids.other(r.cutKey, id) || k.ids.other(r.endKey, id)
}

// alike reports whether room id's title r reads as the ID or the title of
// another room of k; with ends, also where only the punctuation at the end of
// the two titles differs.
func (k *roomKeys) alike(r roomTitle, id string, ends bool) bool {
	k.steps += 3
	return k.isID(r, id) || k.titles.other(r.key, id) || k.titles.other(r.cutKey, id) ||
		ends && k.ends.other(r.endKey, id)
}

// keyOwners is the room of each collision key, "" for a key of two: no room
// has an empty ID (§2.4).
type keyOwners map[string]string

func (o keyOwners) note(key, id string) {
	if key == "" {
		return
	}
	if was, ok := o[key]; ok && was != id {
		id = ""
	}
	o[key] = id
}

// other reports whether a room other than id has key.
func (o keyOwners) other(key, id string) bool {
	owner, ok := o[key]
	return ok && owner != id
}

// sharedKeys are the collision keys that two of rooms have, as title or as
// ID. A link's label follows the same rule (M3.10f, B7).
func sharedKeys(rooms map[string]roomTitle) map[string]bool {
	keys, shared := keyOwners{}, map[string]bool{}
	for id, r := range rooms {
		keys.note(r.idKey, id)
		keys.note(r.key, id)
	}
	for k, owner := range keys {
		if owner == "" {
			shared[k] = true
		}
	}
	return shared
}
