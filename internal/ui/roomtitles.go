package ui

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/laraande/apron-tui/internal/client"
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
// style and no title: it is no message's or notice's text (B11).
func textHasHash(it *item) bool {
	if it.m.Body == nil || it.out != nil && isCommandEntry(it.out.e) {
		return false
	}
	t, md := bodyText(it.m.Body)
	return strings.Contains(t, "#") || md && strings.Contains(t, "&")
}

// roomLookup is the lookup render asks about a `#room_id` of p's messages:
// the rooms of p's own server's sidebar (B11), then the learned ones
// (M3.10d, B1).
func (m *Shell) roomLookup(p *paneData) func(string) (sanitize.Safe, bool) {
	i := p.srv
	return func(id string) (sanitize.Safe, bool) {
		if i < 0 || i >= len(m.servers) {
			return sanitize.Safe{}, false
		}
		t, ok := m.servers[i].titles[id]
		if !ok {
			t, ok = m.servers[i].learned.titles[id]
		}
		return t, ok
	}
}

// noteTitles works out server i's titles again when a room's ID or title
// changed, in the sidebar or among the learned ones, and then draws its
// panes again (B15, B16; M3.10d, B7): not for an unread count, and not per
// message or draw.
func (m *Shell) noteTitles(i int) {
	s := &m.servers[i]
	side := !s.sameTitles()
	if side {
		// Only a room that is new or renamed is cleaned: a title and an ID
		// have no length cap, and cleaning reads all of them.
		src := make(map[string]roomTitle, len(s.rooms))
		for id, r := range s.rooms {
			t, ok := s.titleSrc[id]
			if !ok || t.raw != r.title {
				t = cleanTitle(id, r.title)
				m.titleCleans++
			}
			src[id] = t
		}
		s.titleSrc, s.titles = src, roomTitles(src)
		s.learned.forgetJoined(s.rooms)
	}
	if !side && !s.learned.changed {
		return
	}
	s.learned.changed = false
	m.titleCleans += s.learned.work(s.titleSrc)
	s.titleGen++
	m.dirtyPanes(i)
}

// sameTitles reports whether the sidebar's rooms and their titles are those
// the titles were worked out from.
func (s *server) sameTitles() bool {
	if len(s.rooms) != len(s.titleSrc) {
		return false
	}
	for id, r := range s.rooms {
		if t, ok := s.titleSrc[id]; !ok || t.raw != r.title {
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
	maxLearnedID    = 4096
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
	// titles are what follows each `#room_id` (B6).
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

// work works out the titles that follow the learned IDs (B6): by the
// sidebar's rule among themselves, and none with the collision key of a
// sidebar room's title or ID, whose titles are side. It returns how many
// it cleaned.
func (l *learnedRooms) work(side map[string]roomTitle) (cleaned int) {
	if len(l.rooms) == 0 {
		l.titles = nil
		return 0
	}
	src := make(map[string]roomTitle, len(l.rooms))
	for id, e := range l.rooms {
		if e.clean == nil || e.clean.raw != e.title {
			t := cleanTitle(id, e.title)
			e.clean = &t
			cleaned++
		}
		src[id] = *e.clean
	}
	taken := make(map[string]bool, 2*len(side))
	for _, r := range side {
		taken[r.idKey] = true
		if r.key != "" {
			taken[r.key] = true
		}
	}
	l.titles = roomTitles(src)
	for id, r := range src {
		if taken[r.key] {
			l.titles[id] = sanitize.Safe{}
		}
	}
	return cleaned
}

// forgetLearned forgets server i's learned rooms (M3.10d, B4).
func (m *Shell) forgetLearned(i int) {
	s := &m.servers[i]
	drawn := len(s.learned.rooms) > 0
	s.learned = learnedRooms{}
	if drawn {
		s.titleGen++
		m.dirtyPanes(i)
	}
}

// roomTitle is a room's title for its `#room_id` in text, before other
// rooms' titles and IDs are looked at.
type roomTitle struct {
	raw   string
	shown sanitize.Safe // the zero Safe: none may follow the ID
	// key and idKey are the collision keys of the title and of the ID; key
	// is "" for a title that shows nothing.
	key, idKey string
}

// cleanTitle is raw as the title of room id: locks and muted marks at its
// start dropped, as for a public thread's name, and not shown where
// nameAfterID refuses it (B13).
func cleanTitle(id, raw string) roomTitle {
	r := roomTitle{raw: raw, idKey: sanitize.Key(id)}
	t := unprefixed(sanitize.Ident(raw).String())
	if !sanitize.Visible(t) {
		return r
	}
	r.key = sanitize.Key(t)
	if nameAfterID(t, id) {
		r.shown = sanitize.Ident(t)
	}
	return r
}

// roomTitles is the title that follows each `#room_id` of rooms, by the
// rule for a mention's name (B13; docs/DESIGN.md §4.3): the cleaned one,
// or none when another room has its collision key as title or as ID. It is
// linear in the rooms.
func roomTitles(rooms map[string]roomTitle) map[string]sanitize.Safe {
	shared := sharedKeys(rooms)
	out := make(map[string]sanitize.Safe, len(rooms))
	for id, r := range rooms {
		if shared[r.key] {
			r.shown = sanitize.Safe{}
		}
		out[id] = r.shown
	}
	return out
}

// sharedKeys are the collision keys that two of rooms have, as title or as
// ID. A link's label follows the same rule (M3.10f, B7).
func sharedKeys(rooms map[string]roomTitle) map[string]bool {
	// owner is the room of each collision key; shared, a key of two.
	owner, shared := make(map[string]string, 2*len(rooms)), map[string]bool{}
	note := func(k, id string) {
		if o, ok := owner[k]; ok && o != id {
			shared[k] = true
		}
		owner[k] = id
	}
	for id, r := range rooms {
		note(r.idKey, id)
		if r.key != "" {
			note(r.key, id)
		}
	}
	return shared
}
