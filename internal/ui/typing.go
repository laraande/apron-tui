package ui

import (
	"strconv"
	"strings"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// The status bar's typing part (docs/DESIGN.md §8.9 "Show typing"; slice
// M3.9b1, docs/briefs/M3.9b1.md, the m3.9b-typing mockup): who else types
// in the room or thread in view, last on the left.

// typistCells is how many cells of a typist's name or ID are shown (B2).
const typistCells = 16

// typingKept is the typing part's forms as last worked out, and from
// what: the event is the server's typing, whose change empties it; own is
// the pane's ownGen, which counts the changes of its authors. A name
// is cleaned whole, several times, and a hostile one is slow to clean
// (docs/DESIGN.md §9.10), so not at each draw.
type typingKept struct {
	forms []sanitize.Safe
	idx   *client.PeopleIndex
	pane  *paneData
	own   int
	ascii bool
}

// setTyping keeps ev as who types in the watched room.
func (s *server) setTyping(ev client.Typing) { s.typing, s.typingKept = ev, typingKept{} }

// typingForms is the typing part's forms, longest first; nil where it is
// not drawn: nobody types in the room in view, or an overlay covers the
// pane (B9).
func (m *Shell) typingForms() []sanitize.Safe {
	if m.welcome || m.roomOf(m.cur) == nil {
		return nil
	}
	for _, md := range m.stack {
		switch md {
		case modeHelp, modePrefs, modeSwitch, modeHistory, modeServer, modeView:
			return nil
		}
	}
	s := &m.servers[m.cur.srv]
	if s.typing.RoomID != m.cur.id || len(s.typing.Who) == 0 {
		return nil // B8: never another room's
	}
	// shellLines drew the pane before the bar, so its authors are of now.
	now := typingKept{idx: m.peopleOf(m.cur.srv), pane: m.panes[m.cur], ascii: m.opts.ASCII}
	if now.pane != nil {
		now.own = now.pane.ownGen
	}
	k := &s.typingKept
	if k.forms == nil || k.idx != now.idx || k.pane != now.pane || k.own != now.own || k.ascii != now.ascii {
		now.forms = m.typingWords(s.typing.Who, now.idx, now.pane)
		*k = now
	}
	return k.forms
}

// typingWords is the forms for who, named with the people index idx and
// the authors of p, their room's pane (nil: none yet).
func (m *Shell) typingWords(who []client.Typist, idx *client.PeopleIndex, p *paneData) []sanitize.Safe {
	g := m.glyphs()
	n := len(who)
	var full, short string
	switch {
	case n == 1:
		a := m.typistName(who, 0, idx, p)
		full, short = a+" is typing"+g.ell, a+" typing"+g.ell
	case n == 2:
		full = m.typistName(who, 0, idx, p) + " and " + m.typistName(who, 1, idx, p) + " are typing" + g.ell
		short = "2 typing" + g.ell
	default:
		full = strconv.Itoa(n) + " people are typing" + g.ell
		short = strconv.Itoa(n) + " typing" + g.ell
	}
	return []sanitize.Safe{sanitize.Line(full), sanitize.Line(short), sanitize.Line("typing" + g.ell)}
}

// typistName is how typist k of who is named (B2): the name, or in its
// place the ID where nothing visible is left of the name, where it starts
// with ~, @ or #, and where another user has its collision key: a user of
// the people index (a person or a sender) or another typist, as their name or their user_id, or one
// the pane p tells apart (nameOwned). N187: the ID alone, where §3.3.1 has
// `Name (@user_id)`. An ID that message text would mark is marked, and so
// is one the index does not hold that looks like one it does, or like
// another typist's. It is asked for one or two typists only, so who holds
// no more. A user who gets another ID is under the new one at once, but
// their own old ID can still take the name, and the ID shows: in idx for
// up to a second, and in p for as long as it holds a message of theirs
// under the old one (N187, accepted; docs/BACKLOG.md).
func (m *Shell) typistName(who []client.Typist, k int, idx *client.PeopleIndex, p *paneData) string {
	t := who[k]
	name := sanitize.Ident(t.Name)
	byID := !sanitize.Visible(name.String()) || strings.IndexAny(name.String(), "~@#") == 0 ||
		idx.NameTaken(t.Name, t.UserID) || p.nameOwned(t.Name, t.UserID)
	alike := idx.HeldLike(t.UserID) != "" || !sanitize.IdentUnchanged(t.UserID)
	key, idKey, held := sanitize.NameKey(t.Name, t.UserID), sanitize.Key(t.UserID), idx.Holds(t.UserID)
	for i, o := range who {
		if i == k {
			continue
		}
		oID := sanitize.Key(o.UserID)
		byID = byID || oID == key || sanitize.NameKey(o.Name, o.UserID) == key
		alike = alike || !held && oID == idKey
	}
	if !byID {
		return cutCells(name, typistCells, m.glyphs().ell).String()
	}
	s := "@" + cutCells(sanitize.Ident(t.UserID), typistCells-1, m.glyphs().ell).String()
	if alike {
		s += m.idMark()
	}
	return s
}
