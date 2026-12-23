package ui

import (
	"strings"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// Room titles in message text (A.3; slice M3.10b, brief
// docs/briefs/M3.10b.md, B11 to B16; docs/DESIGN.md §4.3): what the pane
// gives render for a `#room_id` that names a room or thread of its server's
// sidebar. Titles and IDs are server bytes; they reach the screen through
// sanitize and render only.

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
// the rooms of p's own server's sidebar (B11).
func (m *Shell) roomLookup(p *paneData) func(string) (sanitize.Safe, bool) {
	i := p.srv
	return func(id string) (sanitize.Safe, bool) {
		if i < 0 || i >= len(m.servers) {
			return sanitize.Safe{}, false
		}
		t, ok := m.servers[i].titles[id]
		return t, ok
	}
}

// noteTitles works out server i's titles again when a room's ID or title
// changed, and then draws its panes again (B15, B16): not for an unread
// count, and not per message or draw.
func (m *Shell) noteTitles(i int) {
	s := &m.servers[i]
	same := len(s.rooms) == len(s.titleSrc)
	for id, r := range s.rooms {
		if t, ok := s.titleSrc[id]; !same || !ok || t.raw != r.title {
			same = false
			break
		}
	}
	if same {
		return
	}
	// Only a room that is new or renamed is cleaned: a title and an ID have
	// no length cap, and cleaning reads all of them.
	src := make(map[string]roomTitle, len(s.rooms))
	for id, r := range s.rooms {
		t, ok := s.titleSrc[id]
		if !ok || t.raw != r.title {
			t = cleanTitle(id, r.title)
		}
		src[id] = t
	}
	s.titleSrc, s.titles = src, roomTitles(src)
	s.titleGen++
	m.dirtyPanes(i)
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
	out := make(map[string]sanitize.Safe, len(rooms))
	for id, r := range rooms {
		if shared[r.key] {
			r.shown = sanitize.Safe{}
		}
		out[id] = r.shown
	}
	return out
}
