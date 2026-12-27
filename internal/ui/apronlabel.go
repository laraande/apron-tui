package ui

import (
	"net/url"
	"slices"
	"strings"

	"golang.org/x/net/idna"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// Short labels for Apron links (slice M3.10f, docs/briefs/M3.10f.md;
// docs/DESIGN.md §9.3 "Apron links"): what the pane, the reply quote and
// the reply bar draw in place of a link to a joined room, of any
// listed server, or to a message there. A label is only drawing: it joins
// nothing, asks the server nothing and is no key. Titles, names, IDs and
// addresses are server bytes; they reach the screen through sanitize.

// labelName is the cells each name of a label is cut at (B4, B7, B9).
const labelName = 24

// labelState is what the labels are made from. seen is what the rooms and
// servers were last like, and gen counts the times that changed. rooms and
// servers are worked out from it at most once per gen, when a link first
// needs them (B13).
type labelState struct {
	gen  int
	seen []labelServer
	// ascii is the ASCII mode rooms and servers were worked out in: they
	// hold our glyphs.
	ascii bool
	// rooms is, per server, what names each room of its sidebar; the zero
	// Safe: a link to it keeps the address.
	rooms map[int]map[string]sanitize.Safe
	// servers is what follows ` on ` for each server, likewise.
	servers []sanitize.Safe
	// parts is, per server, the parts of each room's name in rooms, for a
	// quote's first row (M3.10m).
	parts map[int]map[string]labelPart
	// reads and works count the addresses read and the tables worked out,
	// for the tests of B13.
	reads, works int
}

// labelPart is a room's name in a label, in parts: its thread's room, ""
// for no thread, its own name, and the ID that tells it apart, "" for none
// (with the space before it). The names are cut as the label draws them. In a
// quote's row the ID also follows a name that holds the row's separator
// (M3.10m, B18).
type labelPart struct{ under, own, id string }

// labelServer is what a server's part of the labels depends on.
type labelServer struct {
	addr, title string
	rooms       map[string]labelRoom
}

// labelRoom is what a room's part depends on.
type labelRoom struct {
	title, parent, people string
	private, unnamed      bool // unnamed: it has no people to be named by
}

func labelRoomOf(r *room) labelRoom {
	return labelRoom{r.title, r.parent, r.pname.String(), r.private, r.people == nil}
}

func (l labelServer) is(s *server) bool {
	if l.addr != s.addr || l.title != s.title || len(l.rooms) != len(s.rooms) {
		return false
	}
	for id, r := range s.rooms {
		if was, ok := l.rooms[id]; !ok || was != labelRoomOf(r) {
			return false
		}
	}
	return true
}

// noteLabels draws the labels again when what they are made from changed: a
// room joined, left, renamed, moved, made private or public or renamed
// through its people, a server added or retitled (B10). Every pane is built
// again, whatever server it is on, and renders again only the bodies with
// an Apron link (B13). An unread count changes nothing here.
func (m *Shell) noteLabels() {
	l := &m.labels
	same := len(l.seen) == len(m.servers)
	for i := 0; same && i < len(m.servers); i++ {
		same = l.seen[i].is(&m.servers[i])
	}
	if same {
		return
	}
	l.seen = make([]labelServer, len(m.servers))
	for i := range m.servers {
		s := &m.servers[i]
		rooms := make(map[string]labelRoom, len(s.rooms))
		for id, r := range s.rooms {
			rooms[id] = labelRoomOf(r)
		}
		l.seen[i] = labelServer{s.addr, s.title, rooms}
	}
	l.gen++
	l.rooms, l.servers, l.parts = nil, nil, nil
	for _, p := range m.panes {
		p.dirty = true
	}
	m.lay = nil
}

// linkLabel is the lookup render asks about the links of a message of
// server home. It sets apron when one is an Apron link. A link gets a label
// when Enter on it in the `o` view would go to a room now (apronGo, B1).
func (m *Shell) linkLabel(home int, apron *bool) func(sanitize.Link) (sanitize.Safe, bool) {
	return m.labelFor(home, home, apron, nil)
}

// labelFor is linkLabel for a text of server home drawn in a pane of server
// viewer: ` on ` names a server that is not the viewer's (M3.10m, B11).
// found, when not nil, takes each linked message that got a label, once,
// in the order asked, the first maxQuotes of them (B5).
func (m *Shell) labelFor(home, viewer int, apron *bool, found *[]quoteRef) func(sanitize.Link) (sanitize.Safe, bool) {
	return func(l sanitize.Link) (sanitize.Safe, bool) {
		if sanitize.HostChanged(l) {
			return sanitize.Safe{}, false // as linksOf: not the address as written
		}
		m.labels.reads++
		// The view reads addressOf(l), which only percent-encodes: the
		// keys it decodes to are these.
		k, ok := readApron(l.Text().String())
		if !ok {
			return sanitize.Safe{}, false
		}
		*apron = true
		where, ref := m.apronAt(k, home)
		if where != apronGo {
			return sanitize.Safe{}, false
		}
		name := m.labelRooms(ref.srv)[ref.id]
		if name.Width() == 0 {
			return sanitize.Safe{}, false
		}
		s := "\u2197 "
		if m.opts.ASCII {
			s = "link: "
		}
		if k.message != "" {
			s += "Message in "
		}
		s += name.String()
		if ref.srv != viewer {
			on := m.labelServers()[ref.srv]
			if on.Width() == 0 {
				return sanitize.Safe{}, false
			}
			s += " on " + on.String()
		}
		if q := (quoteRef{ref.srv, ref.id, k.message}); found != nil && k.message != "" &&
			len(*found) < maxQuotes && !slices.Contains(*found, q) {
			*found = append(*found, q)
		}
		return sanitize.Line(s), true
	}
}

// labelTables is m.labels, its tables dropped when the ascii setting has
// changed since they were worked out.
func (m *Shell) labelTables() *labelState {
	l := &m.labels
	if l.ascii != m.opts.ASCII {
		l.ascii, l.rooms, l.servers, l.parts = m.opts.ASCII, nil, nil, nil
	}
	return l
}

// labelKey is the collision key of a room's label, word by word: a room and
// a thread with its ID can be longer than what sanitize.Key reads.
func labelKey(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		words[i] = sanitize.Key(w)
	}
	return strings.Join(words, " ")
}

// labelRooms is what names each room of server i's sidebar in a label: as
// the sidebar does, a thread with its room, each cut on its own (B4). The
// room's ID follows where another room has its title's collision key as
// title or ID (M3.10b's rule, sharedKeys), or the same label by collision
// key (B7). Two that would still look alike get none (B8).
func (m *Shell) labelRooms(i int) map[string]sanitize.Safe {
	l := m.labelTables()
	if t, ok := l.rooms[i]; ok {
		return t
	}
	l.works++
	s, g := &m.servers[i], m.glyphs()
	cut := func(t sanitize.Safe) string { return cutCells(t, labelName, g.ell).String() }
	type entry struct {
		whole, shown string
		part         labelPart
		byID         bool // it has no title, and is named by its ID
		sep          bool // a name of it holds a quote row's separator
	}
	titles := make(map[string]roomTitle, len(s.rooms))
	entries := make(map[string]entry, len(s.rooms))
	wholes := map[string]int{} // rooms per collision key of the whole label
	parents := map[string]sanitize.Safe{}
	for id, r := range s.rooms {
		t, ok := s.titleSrc[id]
		if !ok || t.raw != r.title {
			t = cleanTitle(id, r.title)
		}
		titles[id] = t
		var e entry
		p := m.roomOf(roomRef{i, r.parent})
		thread := p != nil && p.parent == "" // N80
		own := r.label(g, thread)
		e.whole, e.shown = own.String(), cut(own)
		e.part.own = e.shown
		if thread {
			under, ok := parents[r.parent]
			if !ok {
				under = p.label(g, false)
				parents[r.parent] = under
			}
			e.whole = under.String() + g.sub + e.whole
			e.shown = cut(under) + g.sub + e.shown
			e.part.under = cut(under)
			e.sep = holdsSep(under, g.sep)
		}
		e.sep = e.sep || holdsSep(own, g.sep)
		name := r.name().String()
		if r.private || thread {
			name = unprefixed(name)
		}
		e.byID = !sanitize.Visible(unprefixed(sanitize.Ident(r.title).String())) &&
			(name == "" || name == sanitize.Ident(r.id).String())
		entries[id] = e
		wholes[labelKey(e.whole)]++
	}
	shared := sharedKeys(titles)
	flagged := map[string]bool{} // rooms that only an ID tells apart
	alike := map[string]int{}    // rooms per collision key of the shown label
	for id, e := range entries {
		key := titles[id].key
		tell := key != "" && shared[key] || wholes[labelKey(e.whole)] > 1
		if (tell || e.sep) && !e.byID {
			e.part.id = " (" + cutMiddle(id, labelName, g.ell).String() + ")"
			if tell {
				e.shown += e.part.id
			}
			entries[id] = e
		}
		flagged[id] = tell || e.byID
		alike[labelKey(e.shown)]++
	}
	// A flagged room keeps every room that looks like it at the address.
	bad := map[string]bool{}
	for id, e := range entries {
		if k := labelKey(e.shown); flagged[id] && alike[k] > 1 {
			bad[k] = true
		}
	}
	out := make(map[string]sanitize.Safe, len(entries))
	parts := make(map[string]labelPart, len(entries))
	for id, e := range entries {
		if !bad[labelKey(e.shown)] {
			out[id] = sanitize.Line(e.shown)
			parts[id] = e.part
		}
	}
	if l.parts == nil {
		l.parts = map[int]map[string]labelPart{}
	}
	l.parts[i] = parts
	if l.rooms == nil {
		l.rooms = map[int]map[string]sanitize.Safe{}
	}
	l.rooms[i] = out
	return out
}

// labelParts is the parts of the names of server i's labels (labelRooms).
func (m *Shell) labelParts(i int) map[string]labelPart {
	m.labelRooms(i)
	return m.labels.parts[i]
}

// labelTitle is the cells of a title that are searched for a host: one that
// starts in the part a label draws ends in it, also in full-width letters (a
// DNS name has at most 253). What is past it no label shows.
const labelTitle = labelName + 2*253

// openParens are the characters drawn as an opening parenthesis that
// sanitize.Key leaves as they are; it maps the full-width and small ones.
const openParens = "(\u2768\u276A\u2772\u27EE\u2985\u2E28\u3014\uFD3E\u239B"

// spacelessKey is the collision key of s without its white space, cluster by
// cluster: sanitize.Key reads only 64 cells.
func spacelessKey(s string) string {
	var b strings.Builder
	sanitize.Clusters(s, func(c string, _ int) bool {
		b.WriteString(sanitize.Key(c))
		return true
	})
	return b.String()
}

// hostSpellings are the collision keys that the host of s's address has in a
// title, without its port: as it is stored, in ASCII, and in Unicode when it
// is an internationalized one that decodes.
func (s server) hostSpellings() []string {
	h := s.hostname()
	keys := []string{spacelessKey(h)}
	if u, err := idna.ToUnicode(h); err == nil && u != h {
		if k := spacelessKey(sanitize.IdentWhole(u).String()); k != "" {
			keys = append(keys, k)
		}
	}
	return keys
}

// hostname is the host of s's address without its port.
func (s server) hostname() string {
	if u, err := url.Parse(s.addr); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	return s.host()
}

// labelServers is what follows ` on ` for each server (B9): its name, cut.
// N78: a title can be copied, but the label is short, so a titled server is
// followed by its host only where its title could pass for another server:
// its name has the collision key of another's, it contains the host of
// another, as stored or in Unicode (an address starts with its host), or it
// has an opening parenthesis, as our own host after a title. The path is
// added when the other server has the same host. A host and an untitled
// server's name, which is its address, are cut from the left. Two that still
// look alike get none.
func (m *Shell) labelServers() []sanitize.Safe {
	l := m.labelTables()
	if l.servers != nil {
		return l.servers
	}
	l.works++
	g := m.glyphs()
	keys := make([]string, len(m.servers))
	hostKeys := make([][]string, len(m.servers))
	names := map[string][]int{} // the servers of each name key
	for i := range m.servers {
		keys[i] = sanitize.Key(m.servers[i].name().String())
		names[keys[i]] = append(names[keys[i]], i)
		hostKeys[i] = m.servers[i].hostSpellings()
	}
	// hosts counts the servers of each name key and host.
	hosts := map[[2]string]int{}
	for i := range m.servers {
		hosts[[2]string{keys[i], m.servers[i].host()}]++
	}
	shown := make([]string, len(m.servers))
	flagged := make([]bool, len(m.servers))
	alike := map[string]int{}
	for i := range m.servers {
		s := &m.servers[i]
		switch {
		case !s.titled():
			shown[i], flagged[i] = cutLeftWith(s.label(), labelName, g.ell).String(), true
		default:
			shown[i] = cutCells(s.name(), labelName, g.ell).String()
			where := s.host()
			tell, path := len(names[keys[i]]) > 1, hosts[[2]string{keys[i], where}] > 1
			title := spacelessKey(sanitize.IdentCells(s.title, labelTitle).String())
			tell = tell || strings.ContainsAny(title, openParens)
			for j := range m.servers {
				if j != i && slices.ContainsFunc(hostKeys[j], func(h string) bool { return strings.Contains(title, h) }) {
					tell, path = true, path || m.servers[j].host() == where
				}
			}
			if tell {
				if path {
					where = s.label()
				}
				shown[i] += " (" + cutLeftWith(where, labelName, g.ell).String() + ")"
				flagged[i] = true
			}
		}
		alike[sanitize.Key(shown[i])]++
	}
	bad := map[string]bool{}
	for i := range shown {
		if k := sanitize.Key(shown[i]); flagged[i] && alike[k] > 1 {
			bad[k] = true
		}
	}
	l.servers = make([]sanitize.Safe, len(m.servers))
	for i := range shown {
		if !bad[sanitize.Key(shown[i])] {
			l.servers[i] = sanitize.Line(shown[i])
		}
	}
	return l.servers
}

// cutMiddle is raw, cleaned as an identifier, in at most cells cells: whole,
// or its front and its end around ell, so that the end still tells (B7).
func cutMiddle(raw string, cells int, ell string) sanitize.Safe {
	if whole := sanitize.IdentTail(raw, maxHost); whole.Width() <= cells {
		return whole
	}
	room := cells - sanitize.StringWidth(ell)
	front := cutCells(sanitize.Ident(raw), room/2, "")
	return sanitize.Line(front.String() + ell + sanitize.IdentTail(raw, room-front.Width()).String())
}
