package ui

import (
	"cmp"
	"hash/fnv"
	"slices"
	"strings"
	"time"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
)

// The message pane (docs/DESIGN.md §8.5; slice M2.2d, the mockup's agreed
// options): the current room's messages, from the session's RoomView of
// it, and the server's notices. Each group of one author's messages within
// 5 minutes of its first gets one header (the name, then the time), a rule
// with the day in the middle marks each new day, and the body is drawn by
// render behind the gutter. The pane lays every row out and records what
// each holds (prow), so that M2.4's taps need no second layout. The
// loading, failure, gap, and older rows are slice e and M2.4: this slice
// draws the message rows of the view.

// groupSpan is how long a group lasts from its first message (agreed on
// the M2.2d mockup): a header's time is never more than this off.
const groupSpan = 5 * time.Minute

// maxNotices bounds the notices a room keeps for the session (the notice
// ring, docs/DESIGN.md §4.6).
const maxNotices = 200

// itemKey orders the pane's items: a message by its message_id (n = 0), a
// notice after the newest message its room had when it came, or at the
// time it came when that is later (n > 0, in arrival order). Notices have
// no log_id (N17): they sit where they came.
type itemKey struct {
	id store.LogID
	n  int
}

func (a itemKey) cmp(b itemKey) int { return cmp.Or(cmp.Compare(a.id, b.id), cmp.Compare(a.n, b.n)) }

// notice is a transient notice (§3.5.3, A.1), kept by the UI: the store
// keeps none.
type notice struct {
	key itemKey
	at  time.Time // when it came
	m   proto.Message
}

// item is one message or notice of the pane, as its rows draw it. Its
// strings are raw server data, drawn only through sanitize and render.
type item struct {
	key    itemKey
	notice bool // a transient notice
	// sys: from a system identity (a user_id that starts with ~, §3.3.1),
	// logged or not: drawn in the notice style under its sender ID
	// (docs/DESIGN.md §4.4, §8.5; found by the M2.2d2 code review).
	sys    bool
	at     time.Time // the time its header shows
	userID string    // the author's, or the notice's sender ID
	m      proto.Message
	row    client.ViewRow // a message's row of the view
	log    store.LogID    // the snapshot's log_id; 0 for a notice
}

// paneData is what the shell holds of one room's pane.
type paneData struct {
	view    *client.RoomView // the latest; nil until the first
	notices []notice
	items   []item
	dirty   bool // items are to be built again
	rev     int  // counts the builds: the layout's cache key
	// parsed holds each message's parsed snapshot, by message_id, for the
	// snapshot's log_id; bodies its rendered body (paneBody).
	parsed map[store.LogID]parsedMsg
	bodies map[itemKey]paneBody
	// owners are the user_ids under each shown name's key (sanitize.Key)
	// among the view's authors, the quoted ones, and you: a name with two
	// is told apart (§3.3.1 MUST, N86; found by the M2.2d2 spec review).
	owners map[string]map[string]bool
}

type parsedMsg struct {
	log     store.LogID
	deleted bool
	m       proto.Message
}

// paneBody is an item's rendered body, for the key it was rendered with.
type paneBody struct {
	key   bodyKey
	lines []render.Line
}

// bodyKey is what a body's lines depend on: the snapshot, the width and
// glyphs, and the reply target's snapshot.
type bodyKey struct {
	log store.LogID
	// deleted: a redaction keeps the log_id and replaces the snapshot
	// with a tombstone (§2.3, §4.4; found by the M2.2d2 spec review).
	deleted   bool
	width     int
	ascii     bool
	noColor   bool
	reply     store.LogID // the target's log_id; 0 for none held
	replyDel  bool
	replyTwin bool // the quoted author's name is shared (owners)
}

// paneOf is ref's pane data, made when missing.
func (m *Shell) paneOf(ref roomRef) *paneData {
	if m.panes == nil {
		m.panes = map[roomRef]*paneData{}
	}
	p := m.panes[ref]
	if p == nil {
		p = &paneData{parsed: map[store.LogID]parsedMsg{}, bodies: map[itemKey]paneBody{}}
		m.panes[ref] = p
	}
	return p
}

// paneEvent applies what the pane shows of a session event of server i.
func (m *Shell) paneEvent(i int, ev client.Event) {
	switch ev := ev.(type) {
	case client.RoomView:
		p := m.paneOf(roomRef{i, ev.RoomID})
		p.view, p.dirty = &ev, true
	case client.MessageApplied:
		if ev.Change == client.ChangeNotice {
			m.addNotice(i, ev.Message)
		}
	case client.SignedIn:
		delete(m.preAuth, i)
		if ev.Previous != "" && ev.Previous != ev.You.UserID {
			m.dropPanes(i)
		}
		m.dirtyPanes(i)
	case client.IdentityChanged:
		if !ev.SameAccount {
			m.dropPanes(i)
		}
		m.dirtyPanes(i)
	case client.YouUpdated:
		m.dirtyPanes(i)
	case client.RoomsListed, client.RoomsUpdated:
		m.prunePanes(i)
	case client.StateChanged:
		switch ev.State {
		case client.Connecting, client.AwaitServer, client.SigningIn:
			if m.preAuth == nil {
				m.preAuth = map[int]bool{}
			}
			m.preAuth[i] = true
		default:
			delete(m.preAuth, i)
		}
		if ev.State == client.SignedOut {
			// Its rooms are gone from the sidebar; so are their panes.
			// (On a change of account, held notices are the new
			// connection's: they stay.)
			m.dropPanes(i)
			delete(m.held, i)
		}
	}
	// A room may have come with any event, a message's too (found by the
	// re-check: rooms learned without a listing).
	if len(m.held[i]) > 0 && !m.preAuth[i] {
		m.placeHeld(i)
	}
}

// addNotice keeps a notice of server i in its room: the one it names, or
// for one that names none, the current room when it is on that server,
// else the server's first room (N17: shown where it came).
func (m *Shell) addNotice(i int, msg proto.Message) {
	room := msg.RoomID
	if room == "" || !proto.ValidOpaqueID(room) || m.roomOf(roomRef{i, room}) == nil {
		// Not a room of the sidebar: no pane is made for it (found by the
		// M2.2d2 code review: a pane per unknown room_id, never freed).
		room = ""
		if m.cur.srv == i && m.roomOf(m.cur) != nil {
			room = m.cur.id
		}
		for _, r := range m.order {
			if room == "" && r.ref.srv == i {
				room = r.ref.id
			}
		}
	}
	if room == "" || (msg.RoomID == "" && m.preAuth[i]) {
		// No room to show it in yet: held until one is listed (N89; found
		// by the M2.2d2 spec review: the first welcome was dropped). A
		// room-less notice before sign-in, such as each connection's
		// welcome (B.1), is held until it: a change of account would drop
		// it with the previous account's (found by the re-check).
		if m.held == nil {
			m.held = map[int][]proto.Message{}
		}
		h := slices.DeleteFunc(m.held[i], func(n proto.Message) bool { return sameNotice(n, msg) })
		m.held[i] = append(h, msg)
		if len(m.held[i]) > maxHeld {
			m.held[i] = m.held[i][1:]
		}
		return
	}
	p := m.paneOf(roomRef{i, room})
	if msg.RoomID == "" {
		// A room-less notice, such as the welcome sent on every connection
		// (B.1), replaces its earlier copy rather than piling up, until
		// the server's notice log (N17, M2.4).
		p.notices = slices.DeleteFunc(p.notices, func(n notice) bool { return n.m.RoomID == "" && sameNotice(n.m, msg) })
	}
	// The arrival time sorts it among messages it came before, when the
	// view is not held or not current (log_ids are times, §2.1).
	after := store.LogID(m.clock().UnixMilli())
	if p.view != nil {
		for _, r := range p.view.Rows {
			if r.Kind == store.RowMessage {
				after = max(after, r.Msg.ID)
			}
		}
	}
	for _, n := range p.notices {
		after = max(after, n.key.id)
	}
	m.seq++
	p.notices = append(p.notices, notice{key: itemKey{after, m.seq}, at: m.clock(), m: msg})
	if len(p.notices) > maxNotices {
		p.notices = p.notices[1:]
	}
	p.dirty = true
}

// maxHeld bounds the room-less notices a server holds while it has no room.
const maxHeld = 16

// placeHeld shows server i's held notices once it has a room.
func (m *Shell) placeHeld(i int) {
	h := m.held[i]
	delete(m.held, i)
	for _, msg := range h {
		m.addNotice(i, msg)
	}
}

// sameNotice: a and b have the same sender and text.
func sameNotice(a, b proto.Message) bool {
	var fa, fb string
	if a.From != nil {
		fa = a.From.UserID
	}
	if b.From != nil {
		fb = b.From.UserID
	}
	ta, _ := bodyText(a.Body)
	tb, _ := bodyText(b.Body)
	return fa == fb && ta == tb
}

// dropPanes drops server i's panes and held notices: after a change to
// another account they may be the previous one's (N84; found by the
// M2.2d2 code and spec reviews).
func (m *Shell) dropPanes(i int) {
	for ref, p := range m.panes {
		switch {
		case ref.srv != i:
		case ref == m.cur && m.roomOf(ref) != nil:
			// The client sends the watched room's view only when it
			// changes, and N84 keeps its rows from the previous account:
			// the pane keeps its view, and loses its notices.
			p.notices, p.dirty = nil, true
		default:
			delete(m.panes, ref)
		}
	}
	m.lay = nil
}

// dirtyPanes marks server i's panes to be built again: your name changed,
// and with it who is told apart (N86).
func (m *Shell) dirtyPanes(i int) {
	for ref, p := range m.panes {
		if ref.srv == i {
			p.dirty = true
		}
	}
}

// prunePanes drops the panes of server i's rooms that left the sidebar.
func (m *Shell) prunePanes(i int) {
	for ref := range m.panes {
		if ref.srv == i && m.roomOf(ref) == nil {
			delete(m.panes, ref)
		}
	}
}

// build makes p's items from its view and notices, parsing each snapshot
// once, and drops what no item uses from the caches.
func (p *paneData) build(youID, youName string) {
	if !p.dirty {
		return
	}
	p.dirty = false
	p.rev++
	p.items = p.items[:0]
	parsed := make(map[store.LogID]parsedMsg, len(p.parsed))
	if p.view != nil {
		for _, r := range p.view.Rows {
			if r.Kind != store.RowMessage {
				continue // slice e and M2.4 draw the other rows
			}
			pm, ok := p.parsed[r.Msg.ID]
			if !ok || pm.log != r.Msg.Log || pm.deleted != r.Msg.Deleted {
				// The store installed it, so its head parses; a body of
				// the wrong shape leaves the fields it holds empty.
				pm = parsedMsg{log: r.Msg.Log, deleted: r.Msg.Deleted}
				proto.Unmarshal(r.Msg.Raw, &pm.m)
			}
			parsed[r.Msg.ID] = pm
			it := item{key: itemKey{r.Msg.ID, 0}, at: time.UnixMilli(int64(r.Msg.ID)), m: pm.m, row: r, log: r.Msg.Log}
			if pm.m.From != nil {
				it.userID = pm.m.From.UserID
			}
			it.sys = strings.HasPrefix(it.userID, "~")
			p.items = append(p.items, it)
		}
	}
	p.parsed = parsed
	p.owners = map[string]map[string]bool{}
	own := func(u *proto.User) {
		if u == nil || strings.HasPrefix(u.UserID, "~") {
			return
		}
		name, _ := u.Name.Get()
		addOwners(p.owners, &client.People{Others: []client.Person{{UserID: u.UserID, Name: name}}})
	}
	for _, it := range p.items {
		own(it.m.From)
		if t := it.row.Reply; t != nil && !t.Deleted {
			var tm proto.Message
			proto.Unmarshal(t.Raw, &tm)
			own(tm.From)
		}
	}
	if youID != "" {
		own(&proto.User{UserID: youID, Name: proto.Some(youName)})
	}
	for _, n := range p.notices {
		it := item{key: n.key, notice: true, sys: true, at: n.at, m: n.m}
		if n.m.From != nil {
			it.userID = n.m.From.UserID
		}
		p.items = append(p.items, it)
	}
	slices.SortStableFunc(p.items, func(a, b item) int { return a.key.cmp(b.key) })
	for k := range p.bodies {
		if _, ok := slices.BinarySearchFunc(p.items, k, func(it item, k itemKey) int { return it.key.cmp(k) }); !ok {
			delete(p.bodies, k)
		}
	}
}

// part is what a pane row holds (the row map for M2.4's taps, DESIGN §8.1).
type part uint8

const (
	partNone      part = iota // a blank row between groups
	partDay                   // a day separator: a tap does nothing
	partHeader                // the author and time
	partQuote                 // a reply's ↪ quote line
	partBody                  // the text, labels, "(edited)"
	partReactions             // the reactions row
	partNewer                 // "↓ N newer messages · G": acts as G
)

// prow is one row of the pane's layout.
type prow struct {
	l    line
	item int // the index of its item; -1 for none
	part part
}

// paneLayout is a room's rows at a width, cached until something it is
// built from changes.
type paneLayout struct {
	ref   roomRef
	p     *paneData // a pane made again counts rev from 0 (M2.2d2 code review)
	rev   int
	width int
	day   string // today's date: the day separators name it
	opts  Options
	need  int // the rows it was asked for
	rows  []prow
	// first and last are each item's first and last row; -1 for an item
	// older than the layout starts.
	first []int
	last  []int
}

// layout is the current room's layout at width w (docs/DESIGN.md §8.1,
// §8.5): the rows of its newest items, at least need of them when the room
// has that many. Only those items are rendered: a room holds up to 5,000
// messages, and hostile markdown takes up to ~20 ms each (found by the
// M2.2d2 code review: a resize rendered them all).
func (m *Shell) layout(w, need int) *paneLayout {
	ref := m.cur
	if m.roomOf(ref) == nil {
		return &paneLayout{}
	}
	p := m.paneOf(ref)
	s := &m.servers[ref.srv]
	p.build(s.youID, s.youName)
	now := m.clock()
	today := now.In(m.zone()).Format(time.DateOnly)
	if c := m.lay; c != nil && c.ref == ref && c.p == p && c.rev == p.rev && c.width == w && c.day == today && c.opts == m.opts && c.need >= need {
		return c
	}
	c := &paneLayout{ref: ref, p: p, rev: p.rev, width: w, day: today, opts: m.opts, need: need}
	m.lay = c
	// Days and headers come from every item, which is cheap; only the
	// items from start are rendered.
	newDay, head := m.groups(p)
	start := m.layoutStart(p, w, need, newDay, head)
	for range start {
		c.first, c.last = append(c.first, -1), append(c.last, -1)
	}
	add := func(l line, k int, pt part) { c.rows = append(c.rows, prow{l.fit(w), k, pt}) }
	for k := start; k < len(p.items); k++ {
		it := &p.items[k]
		at := it.at.In(m.zone())
		if newDay[k] {
			if k > 0 {
				add(nil, -1, partNone)
			}
			add(m.daySep(at, now, w), -1, partDay)
		} else if head[k] {
			add(nil, -1, partNone)
		}
		c.first = append(c.first, len(c.rows))
		if head[k] {
			add(m.itemHeader(p, it, at), k, partHeader)
		}
		lines := m.body(p, it, w)
		for j, rl := range lines {
			pt := partBody
			if j == 0 && it.row.Msg.ReplyTo != 0 && !it.row.Msg.Deleted {
				pt = partQuote
			}
			add(fromRender(rl, m.opts.NoColor), k, pt)
		}
		if !it.notice && !it.row.Msg.Deleted {
			for _, rl := range render.Reactions(reactions(it, p.you()), it.row.NotKept, m.renderOpts(w)) {
				add(fromRender(rl, m.opts.NoColor), k, partReactions)
			}
		}
		c.last = append(c.last, len(c.rows)-1)
	}
	return c
}

// groups says which items start a day (a separator before them) and
// which a group (a header): one author's messages in a row share a header
// while each is within groupSpan of the group's first; a notice has its
// own.
func (m *Shell) groups(p *paneData) (newDay, head []bool) {
	newDay, head = make([]bool, len(p.items)), make([]bool, len(p.items))
	var groupAt time.Time
	for k := range p.items {
		it := &p.items[k]
		newDay[k] = k == 0 || it.at.In(m.zone()).Format(time.DateOnly) != p.items[k-1].at.In(m.zone()).Format(time.DateOnly)
		head[k] = newDay[k] || it.notice || p.items[k-1].notice || it.userID != p.items[k-1].userID || it.at.Sub(groupAt) > groupSpan
		if head[k] {
			groupAt = it.at
		}
	}
	return newDay, head
}

// layoutStart is the oldest item the layout needs for need rows, counted
// back from the newest: each item's rows as layout adds them (found by
// the re-check of the M2.2d2 fixes: an estimate stopped short).
func (m *Shell) layoutStart(p *paneData, w, need int, newDay, head []bool) int {
	rows := 0
	for k := len(p.items) - 1; k >= 0; k-- {
		it := &p.items[k]
		rows += len(m.body(p, it, w))
		if !it.notice && !it.row.Msg.Deleted {
			rows += len(render.Reactions(reactions(it, p.you()), it.row.NotKept, m.renderOpts(w)))
		}
		if head[k] {
			rows++ // the header
		}
		if rows >= need {
			return k
		}
		switch {
		case newDay[k] && k > 0:
			rows += 2 // a blank row and the separator
		case newDay[k] || head[k]:
			rows++ // the separator, or a blank row
		}
	}
	return 0
}

func (m *Shell) renderOpts(w int) render.Options {
	return render.Options{Width: w, ASCII: m.opts.ASCII, NoColor: m.opts.NoColor}
}

// body is an item's rendered body, from the cache when its key is
// unchanged: rendering hostile markdown takes up to ~20 ms (render.
// MaxMarkdownBytes), so a message is rendered once per snapshot and width.
func (m *Shell) body(p *paneData, it *item, w int) []render.Line {
	key := bodyKey{log: it.log, deleted: it.row.Msg.Deleted, width: w, ascii: m.opts.ASCII, noColor: m.opts.NoColor}
	if r := it.row.Reply; r != nil {
		key.reply, key.replyDel = r.Log, r.Deleted
		key.replyTwin = p.twin(replyFrom(r))
	}
	if b, ok := p.bodies[it.key]; ok && b.key == key {
		return b.lines
	}
	lines := render.Body(m.renderMessage(p, it), m.renderOpts(w))
	p.bodies[it.key] = paneBody{key, lines}
	return lines
}

// renderMessage is what render needs of an item: the text and its format
// (N76: markdown only for "markdown"), the reply target, "(edited)" (N7),
// a tombstone, the notice style, and the embeds' labels.
func (m *Shell) renderMessage(p *paneData, it *item) render.Message {
	rm := render.Message{Notice: it.sys, Deleted: it.row.Msg.Deleted}
	if it.notice || !rm.Deleted {
		rm.Text, rm.Markdown = bodyText(it.m.Body)
		rm.Labels = embedLabels(it.m.Body)
		rm.Edited = !it.notice && client.Edited(it.m)
	}
	if t := it.row.Msg.ReplyTo; t != 0 && !it.notice {
		rm.Reply = p.replyOf(it.row.Reply)
	}
	return rm
}

// bodyText is a body's text, and whether it is markdown: only for format
// "markdown"; "plain", none, and a format this client does not know are
// shown as written (N76).
func bodyText(b *proto.Body) (string, bool) {
	if b == nil {
		return "", false
	}
	t, _ := b.Text.Get()
	f, _ := b.Format.Get()
	return t, f == "markdown"
}

// embedLabels name a body's embeds, which this slice does not draw:
// `kind: title` (§3.5.2: a labelled fallback; the embeds are M4).
func embedLabels(b *proto.Body) []sanitize.Safe {
	if b == nil {
		return nil
	}
	embeds, _ := b.Embeds.Get()
	var out []sanitize.Safe
	for _, raw := range embeds {
		var e struct {
			Kind  string `json:"kind"`
			Title string `json:"title"`
		}
		proto.Unmarshal(raw, &e)
		label := sanitize.Ident(e.Kind).String()
		if label == "" {
			label = "embed"
		}
		if t := sanitize.Ident(e.Title).String(); t != "" {
			label += ": " + t
		}
		out = append(out, sanitize.Line(label))
	}
	return out
}

// replyOf is the quote of a reply whose target is t: "message unavailable"
// when it is not held or is deleted (§3.5.4).
func (p *paneData) replyOf(t *store.Message) *render.Reply {
	if t == nil || t.Deleted {
		return &render.Reply{Unavailable: true}
	}
	var tm proto.Message
	proto.Unmarshal(t.Raw, &tm)
	text, md := bodyText(tm.Body)
	return &render.Reply{Author: authorName(tm.From, p.twin(tm.From)), Text: text, Markdown: md}
}

// replyFrom is the author of a held reply target; nil for a deleted one.
func replyFrom(t *store.Message) *proto.User {
	if t.Deleted {
		return nil
	}
	var tm proto.Message
	proto.Unmarshal(t.Raw, &tm)
	return tm.From
}

// twin: u's shown name is also another user_id's, among p's owners.
func (p *paneData) twin(u *proto.User) bool {
	if u == nil {
		return false
	}
	name, _ := u.Name.Get()
	return len(p.owners[sanitize.Key(sanitize.Name(name, u.UserID).String())]) > 1
}

// reactions are an item's totals as the row draws them: the key as its
// text (one line, no controls), your own (you) in brackets.
func reactions(it *item, you string) []render.Reaction {
	var out []render.Reaction
	for _, r := range it.row.Reactions {
		// Line, not Ident: a key keeps its joiners and variation
		// selectors, one entry each (§4.7, N90; found by the M2.2d2 spec
		// review).
		out = append(out, render.Reaction{Emoji: sanitize.Line(r.Emoji), Count: len(r.UserIDs),
			Mine: you != "" && slices.Contains(r.UserIDs, you)})
	}
	return out
}

// you is your user_id on the room's server, as its latest view says.
func (p *paneData) you() string {
	if p.view != nil {
		return p.view.You
	}
	return ""
}

// authorName is how an author is shown (docs/DESIGN.md §4.3): the name, or
// the user_id when the name shows nothing. What starts with ~, @, or # is
// followed by (@user_id), so that a user named "~server" cannot pass for a
// notice; a system identity shows its ID. Telling apart look-alike names
// is M3.
func authorName(u *proto.User, twin bool) sanitize.Safe {
	var name, id string
	if u != nil {
		name, _ = u.Name.Get()
		id = u.UserID
	}
	if strings.HasPrefix(id, "~") {
		// A system identity (§3.3.1) is named by its ID, as a notice is:
		// a free-text name could pass for anyone.
		return sanitize.Ident(id)
	}
	n := sanitize.Name(name, id)
	if (twin && n.String() != sanitize.Ident(id).String()) || strings.IndexAny(n.String(), "~@#") == 0 {
		return sanitize.Ident(n.String() + " (@" + sanitize.Ident(id).String() + ")")
	}
	return n
}

// authorStyle is one of five colors from the user_id: a help, not a cue
// (docs/DESIGN.md §8.5); the name is bold in every mode.
func authorStyle(userID string) style {
	h := fnv.New32a()
	h.Write([]byte(userID))
	return stAuthor0 + style(h.Sum32()%5)
}

// itemHeader is a group's header: the name, then the time, dim. A notice
// names its sender ID, never its free-text name: ~server, ~room, or
// ~private (only you) (agreed on the M2.2d mockup).
func (m *Shell) itemHeader(p *paneData, it *item, at time.Time) line {
	t := glyph(at.Format("15:04"), stFaint)
	if it.sys {
		l := line{sp(sanitize.Ident(it.userID), stNotice)}
		if it.userID == "" {
			// No sender named: claim no scope (M2.2d2 spec review).
			l = line{glyph("notice", stNotice)}
		}
		if it.userID == "~private" {
			l = append(l, glyph(" (only you)", stFaint))
		}
		return append(l, glyph("  ", stPlain), t)
	}
	return line{sp(authorName(it.m.From, p.twin(it.m.From)), authorStyle(it.userID)), glyph("  ", stPlain), t}
}

// daySep is a rule across the pane with the day in the middle: Today,
// Yesterday, then "Wednesday 2 December", with the year once it is not
// this year (agreed on the M2.2d mockup).
func (m *Shell) daySep(at, now time.Time, w int) line {
	g := m.glyphs()
	now = now.In(m.zone())
	label := at.Format("Monday 2 January")
	switch y, mo, d := at.Date(); {
	case y == now.Year() && mo == now.Month() && d == now.Day():
		label = "Today"
	case sameDay(at, now.AddDate(0, 0, -1)):
		label = "Yesterday"
	case y != now.Year():
		label = at.Format("Monday 2 January 2006")
	}
	t := glyph(" "+label+" ", stBold)
	left := max((w-t.text.Width())/2, 0)
	right := max(w-left-t.text.Width(), 0)
	return line{glyph(strings.Repeat(g.hrule, left), stFaint), t, glyph(strings.Repeat(g.hrule, right), stFaint)}
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// paneSize is the pane's width and height at the current size: beside the
// sidebar after the rule and a space, or under the room header.
func (m *Shell) paneSize() (int, int) {
	if m.width < minWidth || m.height < minHeight || m.welcome {
		return 0, 0
	}
	if side := sidebarWidth(m.width); side > 0 {
		return m.width - side - 2, m.height - 3
	}
	return m.width, m.height - 4
}

// paneLines draws the pane in w×n cells: its newest rows, bottom-aligned.
// Scrolling is selection mode's.
func (m *Shell) paneLines(w, n int) []line {
	out := make([]line, n)
	for i := range out {
		out[i] = line{}.fit(w)
	}
	if w <= 0 || n <= 0 {
		return out
	}
	c := m.layout(w, n)
	vis := c.rows[max(len(c.rows)-n, 0):]
	for i, r := range vis {
		out[n-len(vis)+i] = r.l
	}
	return out
}

// fromRender is a rendered line as the shell's segments, with render's
// styles.
func fromRender(l render.Line, noColor bool) line {
	var out line
	for _, s := range l.Spans() {
		out = append(out, seg{text: s.Text, rendered: true, sgr: s.Style.SGR(noColor)})
	}
	return out
}

func (m *Shell) clock() time.Time {
	if m.now != nil {
		return m.now()
	}
	return time.Now()
}

func (m *Shell) zone() *time.Location {
	if m.loc != nil {
		return m.loc
	}
	return time.Local
}
