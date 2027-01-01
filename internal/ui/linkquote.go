package ui

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
)

// The quote of the message a link leads to (slice M3.10m, brief
// docs/briefs/M3.10m.md; docs/DESIGN.md §8.5): under a message, two dim
// rows for each of the first three messages it links to. The UI names the
// linked messages of the messages it has laid out, and the authors that the
// pane remembers as quoted (handQuotes); the linked server's session tells
// the messages it holds and each author's newest user_id (client.Quotes),
// and the server is asked nothing. The rows are no part of the body, so
// they don't count for the fold. Authors, titles and text are server bytes;
// they reach the screen through sanitize and render.

const (
	// maxQuotes is the linked messages of a message that are quoted (B5).
	maxQuotes = 3
	// maxQuotedAuthors is the authors a pane remembers as quoted (B12), and
	// maxQuotedBytes what they may take (docs/DESIGN.md §4.6): a user_id has
	// no length cap.
	maxQuotedAuthors = 500
	maxQuotedBytes   = 256 << 10
	// The cells of the first row's names (B10): where they start, and how
	// far the room's and the author's are cut before the author's ID is.
	quoteName      = 24
	quoteRoomLeast = 8
	quoteWhoLeast  = 6
)

// quoteRef is a message that a message's text links to with a label: the
// server and room the label names, and the link's message as written, which
// may be no message_id.
type quoteRef struct {
	srv       int
	room, msg string
}

// named is r as its session is asked about it; false when r's message is
// no message_id.
func (r quoteRef) named() (client.QuoteRef, bool) {
	id, err := proto.ParseLogID(r.msg)
	return client.QuoteRef{Room: r.room, ID: id}, err == nil
}

// quoted is a linked message as the server's session told it, read once for
// each change of it.
type quoted struct {
	q client.QuotedMessage
	m proto.Message
	// author is who the pane remembers as quoted, worked out once (by).
	author *quotedAuthor
	// row is the second row as last rendered, for its key.
	row struct {
		ok      bool
		key     quoteRowKey
		apron   bool
		labels  int
		line    render.Line
		hasLine bool
	}
}

// quoteRowKey is what a quote's second row depends on, besides the message.
type quoteRowKey struct {
	width          int
	ascii, noColor bool
	viewer         int // the pane's server: a label says ` on ` of another
}

// quotedAuthor is an author a pane has quoted, of server srv, by the name
// they had when last quoted (B12): the collision keys of that name and of
// their user_id, not the name, which may be of any length. One user_id is
// here once for each different name its quotes show together: those of a
// user who is not kept have the name recorded in each message (§3.3.1).
type quotedAuthor struct {
	srv    int
	id     string
	newest string // the newest user_id of the account, when id is earlier
	name   string // the key of the name
	idKey  string
}

// size is what a counts towards maxQuotedBytes.
func (a quotedAuthor) size() int { return len(a.id) + len(a.newest) + len(a.name) + len(a.idKey) }

// by is q's author, a message of server srv.
func (q *quoted) by(srv int) quotedAuthor {
	if q.author == nil {
		u := q.user()
		name, _ := u.Name.Get()
		q.author = &quotedAuthor{srv, u.UserID, q.q.Newest, sanitize.NameKey(name, u.UserID), sanitize.Key(u.UserID)}
	}
	return *q.author
}

// user is q's author as the client names them now: a kept name before the
// one in the message (B12).
func (q *quoted) user() *proto.User {
	u := &proto.User{UserID: q.q.Msg.From}
	if q.m.From != nil {
		u.Name = q.m.From.Name
	}
	if q.q.Named {
		u.Name = proto.Some(q.q.Name)
	}
	return u
}

// quoteOf is the quote of ref, nil for none.
func (m *Shell) quoteOf(ref quoteRef) *quoted {
	k, ok := ref.named()
	if !ok || ref.srv < 0 || ref.srv >= len(m.servers) {
		return nil
	}
	return m.servers[ref.srv].quoted[k]
}

// eachQuote calls do for each linked message of item it that is held, with
// its place among the links. foldBody has rendered the body, which names
// them.
func (m *Shell) eachQuote(p *paneData, it *item, do func(j int, ref quoteRef, q *quoted)) {
	if it.block() || it.own {
		return
	}
	for j, ref := range p.bodies[it.key].quotes {
		if q := m.quoteOf(ref); q != nil {
			do(j, ref, q)
		}
	}
}

// linkQuotes is the rows under item it's body: two for each linked message
// that is held, one for one without text or embeds (B7, B11). A row's quote
// is odd for a first row and even for a second, and grows with the link's
// place among them.
func (m *Shell) linkQuotes(p *paneData, it *item, w int) []prow {
	var out []prow
	m.eachQuote(p, it, func(j int, ref quoteRef, q *quoted) {
		o := m.renderOpts(w)
		out = append(out, prow{l: fromRender(render.QuoteHead(m.quoteHead(p, ref, q, w), o), m.opts.NoColor, nil), quote: 2*j + 1})
		if l, ok := m.quoteText(p, ref, q, w); ok {
			out = append(out, prow{l: fromRender(l, m.opts.NoColor, nil), quote: 2*j + 2})
		}
	})
	return out
}

// linkQuoteRows is how many rows linkQuotes gives.
func (m *Shell) linkQuoteRows(p *paneData, it *item, w int) int {
	rows := 0
	m.eachQuote(p, it, func(_ int, ref quoteRef, q *quoted) {
		_, second := m.quoteText(p, ref, q, w)
		rows += 1 + b2i(second)
	})
	return rows
}

// quoteText is the second row of q in pane p: the quoted message's first
// line, its links named as of its own server and worded for p's (B11).
func (m *Shell) quoteText(p *paneData, ref quoteRef, q *quoted, w int) (render.Line, bool) {
	c := &q.row
	key := quoteRowKey{w, m.opts.ASCII, m.opts.NoColor, p.srv}
	if c.ok && c.key == key && (!c.apron || c.labels == m.labels.gen) {
		return c.line, c.hasLine
	}
	m.quoteRenders++
	var apron bool
	text, md := bodyText(q.m.Body)
	r := render.Reply{Text: text, Markdown: md, Link: m.labelFor(ref.srv, p.srv, &apron, nil)}
	l, has := render.QuoteText(r, embedLabels(q.m.Body), m.renderOpts(w))
	c.ok, c.key, c.apron, c.labels, c.line, c.hasLine = true, key, apron, m.labels.gen, l, has
	return l, has
}

// quoteHead is the first row's text: the room, the author and the time, in
// the cells after the mark (B8, B9, B10). The author's ID also follows a name
// that holds the row's separator, and one that the row cuts to quoteName
// cells (B18), but no name that is the ID already.
func (m *Shell) quoteHead(p *paneData, ref quoteRef, q *quoted, w int) sanitize.Safe {
	m.quoteHeads++
	g := m.glyphs()
	n, id, add := shownAuthor(q.user(), p.quotedTwin(q.by(ref.srv)))
	if !add && (isOwnID(n, id) || n.Width() <= quoteName && !holdsSep(n, g.sep)) {
		id = ""
	}
	at := time.UnixMilli(int64(q.q.Msg.ID))
	return quoteHeadFit(m.labelParts(ref.srv)[ref.room], n, id, quoteTime(at, m.clock(), m.zone()),
		w-sanitize.StringWidth(g.mark), g)
}

// holdsSep reports whether t, between the blanks that stand around it in a
// quote's first row, holds the row's separator sep: also one that ends in
// the separator's mark or starts with it (B18).
func holdsSep(t sanitize.Safe, sep string) bool {
	return strings.Contains(" "+t.String()+" ", sep)
}

// quoteTime is at as a quote says it (B9): the time today, the day too on
// another day, and the year in another one.
func quoteTime(at, now time.Time, loc *time.Location) string {
	at, now = at.In(loc), now.In(loc)
	switch {
	case sameDay(at, now):
		return at.Format("15:04")
	case at.Year() == now.Year():
		return at.Format("Mon Jan 2 15:04")
	}
	return at.Format("Mon Jan 2 2006 15:04")
}

// quoteHeadFit is `room · who · time` in at most w cells. A row too narrow
// loses, in this order: a thread's room; the end of the room's (or
// thread's) name, down to quoteRoomLeast cells; the end of the author's
// name, down to quoteWhoLeast; the end of the author's ID id, "" for none
// (B10). The row is then cut at its end. The room's own ID, where its label
// has one, stays whole: it is what tells the room from another.
func quoteHeadFit(room labelPart, who sanitize.Safe, id, at string, w int, g glyphs) sanitize.Safe {
	name, uid := cutCells(sanitize.Line(room.own), quoteName, g.ell), sanitize.Safe{}
	who = cutCells(who, quoteName, g.ell)
	under := ""
	if room.under != "" {
		under = room.under + g.sub
	}
	// over is how many cells the row is too wide with its names as they are.
	fixed := sanitize.StringWidth(room.id+at) + 2*sanitize.StringWidth(g.sep)
	if id != "" {
		uid = sanitize.IdentCells(id, authorIDCells)
		fixed += sanitize.StringWidth(" (@)")
	}
	over := func() int { return fixed + name.Width() + who.Width() + uid.Width() - w }
	if sanitize.StringWidth(under)+over() > 0 {
		under = ""
	}
	// cut takes what the row is too wide from the end of t, down to least
	// cells; a wide character can take one cell more.
	cut := func(t sanitize.Safe, least int) sanitize.Safe {
		if n := over(); n > 0 && t.Width() > least {
			return cutCells(t, max(t.Width()-n, least), g.ell)
		}
		return t
	}
	name = cut(name, quoteRoomLeast)
	who = cut(who, quoteWhoLeast)
	uid = cut(uid, sanitize.StringWidth(g.ell)+1)
	s := under + name.String() + room.id + g.sep + who.String()
	if id != "" {
		s += " (@" + uid.String() + ")"
	}
	return cutCells(sanitize.Line(s+g.sep+at), max(w, 0), g.ell)
}

// handQuotes hands each server's session the linked messages of the
// messages that are laid out, when they changed (B13), drops the quotes of
// those no longer named, notes the authors of the quotes of the pane in
// view (B12) and names the authors it remembers (nameAuthors).
func (m *Shell) handQuotes() {
	w, n := m.paneSize()
	var c *paneLayout
	if w > 0 && n > 0 && m.hasPane() && !m.loadingPane() && len(m.items()) > 0 {
		c = m.viewLayout(w, n)
	}
	if c != nil && c == m.quotesFrom {
		// The same layout names the same messages.
		return
	}
	m.quotesFrom = c
	want := make([][]client.QuoteRef, len(m.servers))
	var p *paneData
	var refs []quoteRef
	if c != nil {
		p = c.p
		for k := c.start; k < c.end && k < len(p.items); k++ {
			it := &p.items[k]
			if it.block() || it.own {
				continue
			}
			for _, ref := range p.bodies[it.key].quotes {
				if r, ok := ref.named(); ok && ref.srv < len(want) {
					want[ref.srv] = append(want[ref.srv], r)
					refs = append(refs, ref)
				}
			}
		}
	}
	for i := range m.servers {
		s := &m.servers[i]
		ids := want[i]
		slices.SortFunc(ids, func(a, b client.QuoteRef) int {
			return cmp.Or(cmp.Compare(a.ID, b.ID), strings.Compare(a.Room, b.Room))
		})
		ids = slices.Compact(ids)
		if slices.Equal(s.quoteNamed, ids) {
			continue
		}
		s.quoteNamed = ids
		for k := range s.quoted {
			if !slices.Contains(ids, k) {
				delete(s.quoted, k) // its changes are not told any more
			}
		}
		m.sendNames(i, ids)
	}
	m.quoteRefs = refs
	if p == nil {
		// Nothing is laid out: the authors last named stay named.
		return
	}
	if m.noteQuoted(p, refs) {
		m.lay, m.quotesFrom = nil, nil
	}
	m.nameAuthors(p)
}

// nameAuthors hands each server's session the user_ids of its authors that
// pane p remembers, when they changed, so that the newest one of each is
// told also once its quote has gone (N87).
func (m *Shell) nameAuthors(p *paneData) {
	want := make([][]string, len(m.servers))
	for _, a := range p.authors {
		if a.srv < len(want) {
			want[a.srv] = append(want[a.srv], a.id)
		}
	}
	for i := range m.servers {
		ids := want[i]
		slices.Sort(ids)
		ids = slices.Compact(ids)
		if !slices.Equal(m.servers[i].authorsNamed, ids) {
			m.sendAuthors(i, ids)
		}
	}
}

// sendAuthors hands server i's session the named authors.
func (m *Shell) sendAuthors(i int, ids []string) {
	s := &m.servers[i]
	s.authorsNamed = ids
	switch {
	case m.nameQuoteAuthors != nil:
		m.nameQuoteAuthors(i, ids)
	case s.session != nil:
		s.session.NameQuoteAuthors(ids)
	}
}

// sendNames hands server i's session the named messages.
func (m *Shell) sendNames(i int, ids []client.QuoteRef) {
	switch s := &m.servers[i]; {
	case m.nameQuotes != nil:
		m.nameQuotes(i, ids)
	case s.session != nil:
		s.session.NameQuotes(ids)
	}
}

// noteQuoted keeps the authors of the quotes of refs among pane p's, the
// latest quoted last, at most maxQuotedAuthors of them in maxQuotedBytes
// (boundAuthors). An author quoted now counts by the names of these quotes
// alone. It reports whether that changes who is told apart: the pane is then
// built again.
func (m *Shell) noteQuoted(p *paneData, refs []quoteRef) bool {
	type user struct {
		srv int
		id  string
	}
	users, seen := map[user]bool{}, map[quotedAuthor]bool{}
	var now []quotedAuthor
	for _, ref := range refs {
		q := m.quoteOf(ref)
		if q == nil {
			continue
		}
		if a := q.by(ref.srv); a.id != "" && !seen[a] {
			users[user{a.srv, a.id}], seen[a] = true, true
			now = append(now, a)
		}
	}
	if len(now) == 0 {
		return false
	}
	var next []quotedAuthor
	had := make(map[quotedAuthor]bool, len(p.authors))
	for _, a := range p.authors {
		had[a] = true
		if !users[user{a.srv, a.id}] {
			next = append(next, a)
		}
	}
	next = append(next, now...)
	next = boundAuthors(next, len(now))
	// Compared whole: the same quotes again change nothing (B14).
	changed := len(next) != len(p.authors) ||
		slices.ContainsFunc(next, func(a quotedAuthor) bool { return !had[a] })
	p.authors = next
	p.dirty = p.dirty || changed
	return changed
}

// boundAuthors is authors, the last now of them quoted now, within both
// bounds. Past the count the earliest go. Past the bytes an author that does
// not fit is passed over, and takes none of the others with it: those quoted
// now are taken first, the smallest first, so that no large one pushes out
// another beside it, then the latest of the others. The result of the same
// quotes again is the same (noteQuoted would build the pane at each draw).
func boundAuthors(authors []quotedAuthor, now int) []quotedAuthor {
	authors = authors[max(len(authors)-maxQuotedAuthors, 0):]
	order := make([]int, len(authors))
	for i := range order {
		order[i] = len(authors) - 1 - i // the latest first
	}
	slices.SortStableFunc(order[:min(now, len(order))], func(a, b int) int {
		return cmp.Compare(authors[a].size(), authors[b].size())
	})
	keep, bytes := make([]bool, len(authors)), 0
	for _, i := range order {
		if n := authors[i].size(); bytes+n <= maxQuotedBytes {
			keep[i], bytes = true, bytes+n
		}
	}
	var out []quotedAuthor // new: the ones passed over are not held
	for i, a := range authors {
		if keep[i] {
			out = append(out, a)
		}
	}
	return out
}

// quotedOwners is the owners of names that quoted authors of server srv are
// told apart among: the pane's for its own server, else those of that
// server's quoted authors alone (B12).
func (p *paneData) quotedOwners(srv int) map[string]map[string]bool {
	if srv == p.srv {
		return p.owners
	}
	return p.foreign[srv]
}

// quotedAccount is a's account: its newest user_id.
func (p *paneData) quotedAccount(a quotedAuthor) string {
	switch {
	case a.newest != "":
		return a.newest
	case a.srv == p.srv:
		return p.account(a.id)
	}
	return a.id
}

// quotedTwin: a's shown name is also another account's name or is its ID, as
// twin. An author too large to be remembered (maxQuotedBytes) is no owner,
// but is told apart from those that are.
func (p *paneData) quotedTwin(a quotedAuthor) bool {
	who := p.quotedOwners(a.srv)[a.name]
	_, own := who[p.quotedAccount(a)]
	return len(who)+b2i(!own) > 1
}

// ownQuoted adds the quoted authors to the owners of names (B12): those of
// the pane's server among its own, those of another server apart, compared
// only with each other. A system identity is named by its ID (noteOwner).
func (p *paneData) ownQuoted() {
	p.foreign = nil
	for _, a := range p.authors {
		if strings.HasPrefix(a.id, "~") {
			continue
		}
		if a.srv != p.srv && p.foreign[a.srv] == nil {
			if p.foreign == nil {
				p.foreign = map[int]map[string]map[string]bool{}
			}
			p.foreign[a.srv] = map[string]map[string]bool{}
		}
		ownKeys(p.quotedOwners(a.srv), p.quotedAccount(a), a.name, a.idKey)
	}
}

// paneQuotes applies what server i's session told of the named messages and
// authors. Only what a quote shows, and an author's newest ID, counts: the
// same again changes nothing (B14).
func (m *Shell) paneQuotes(i int, ev client.Quotes) {
	s := &m.servers[i]
	got := map[client.QuoteRef]client.QuotedMessage{}
	for _, q := range ev.Messages {
		got[client.QuoteRef{Room: q.Msg.RoomID, ID: store.LogID(q.Msg.ID)}] = q
	}
	next := map[client.QuoteRef]*quoted{}
	changed := false
	for _, ref := range s.quoteNamed {
		q, ok := got[ref]
		old := s.quoted[ref]
		switch {
		case !ok:
			changed = changed || old != nil
		case old != nil && old.q.Msg.Log == q.Msg.Log && old.q.Named == q.Named && old.q.Name == q.Name && old.q.Newest == q.Newest:
			next[ref] = old
		default:
			x := &quoted{q: q}
			if old != nil && old.q.Msg.Log == q.Msg.Log {
				x.m, x.row = old.m, old.row
			} else {
				// The store installed it, so its head parses; a body of
				// the wrong shape leaves the fields it holds empty.
				m.quoteReads++
				_ = proto.Unmarshal(q.Msg.Raw, &x.m)
			}
			next[ref], changed = x, true
		}
	}
	var stale []*paneData // those with an author under another newest ID
	for _, p := range m.panes {
		if slices.ContainsFunc(p.authors, func(a quotedAuthor) bool { return a.moved(i, ev.Newest) }) {
			stale = append(stale, p)
		}
	}
	if !changed && len(stale) == 0 {
		return
	}
	m.holdQuotes(func() {
		s.quoted = next
		for _, p := range stale {
			for k, a := range p.authors {
				if a.moved(i, ev.Newest) {
					p.authors[k].newest = newerID(a.id, ev.Newest[a.id])
				}
			}
			p.dirty = true
		}
		p := m.panes[m.cur]
		if p != nil {
			// The quotes laid out count as quoted now, as at a draw.
			m.noteQuoted(p, m.quoteRefs)
			p.dirty = p.dirty || changed
		}
		// A newer ID counts in the bytes. The pane in view is bounded
		// already when it has quotes laid out.
		for _, p := range stale {
			p.authors = boundAuthors(p.authors, 0)
		}
	})
}

// newerID is quotedAuthor.newest for an author under id whose account's
// newest ID is nu.
func newerID(id, nu string) string {
	if nu == id {
		return ""
	}
	return nu
}

// moved reports whether newest, which server srv's session told, gives a
// another newest ID than it is remembered under.
func (a quotedAuthor) moved(srv int, newest map[string]string) bool {
	nu, ok := newest[a.id]
	return a.srv == srv && ok && newerID(a.id, nu) != a.newest
}

// dropQuotes drops what the UI holds of server i's quotes, and the authors
// quoted from it, in every pane: it signed out, its session was replaced,
// or it is on another account (B17). Its session is named nothing, so that
// what is named next is told anew.
func (m *Shell) dropQuotes(i int) {
	s := &m.servers[i]
	m.holdQuotes(func() {
		s.quoted = nil
		for _, p := range m.panes {
			n := len(p.authors)
			p.authors = slices.DeleteFunc(p.authors, func(a quotedAuthor) bool { return a.srv == i })
			p.dirty = p.dirty || len(p.authors) != n
		}
		if p := m.panes[m.cur]; p != nil {
			p.dirty = true
		}
	})
	s.quoteNamed = nil
	m.sendNames(i, nil)
	m.sendAuthors(i, nil)
}

// holdQuotes applies apply, which brings or takes quote rows, and holds the
// pane's place (B15; settle): at the newest rows the pane follows them;
// scrolled back, the selected row keeps its screen row in selection mode,
// also where a new view would keep the top row (keepBottomRow), and the top
// row stays in the input.
func (m *Shell) holdQuotes(apply func()) {
	done := func() {
		apply()
		m.lay, m.quotesFrom = nil, nil
	}
	w, n := m.paneSize()
	if w <= 0 || n <= 0 || m.pv.ref != m.cur || !m.hasPane() || len(m.items()) == 0 ||
		!m.pv.anchored || m.pv.bottom {
		done()
		return
	}
	items := m.items()
	c := m.viewLayout(w, n)
	if len(c.first) != len(items) {
		done()
		return
	}
	top := m.paneTop(c, n)
	if m.selecting() {
		if !m.pv.hasSel || c.first[index(items, m.pv.sel)] < 0 {
			done()
			return
		}
		off := c.first[index(items, m.pv.sel)] - top
		done()
		m.pv.anchor, m.pv.delta, m.pv.anchored = m.pv.sel, -off, true
		return
	}
	// The input's pane: the top row. One of the quotes' own is found again
	// by its place among them (prow.quote); a reactions row is below them,
	// so it is counted from its item's end.
	k := -1
	if top < len(c.rows) {
		k = c.rows[top].item
	}
	if k < 0 || c.rows[top].part != partReactions && c.rows[top].quote == 0 {
		done()
		return
	}
	key, fromEnd, quote := items[k].key, c.last[k]-top, c.rows[top].quote
	done()
	items = m.items()
	k = index(items, key)
	after := m.layoutAround(w, k, n, 2*n)
	row := after.last[k] - fromEnd
	if quote > 0 {
		// Gone, what stood after it takes its place: the next quote's row,
		// the reactions, or what follows the message.
		row = after.first[k]
		for row <= after.last[k] && after.rows[row].part != partReactions && after.rows[row].quote < quote {
			row++
		}
	}
	m.pv.anchor, m.pv.delta = key, row-after.first[k]
}
