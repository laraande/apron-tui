package ui

import (
	"cmp"
	"hash/fnv"
	"image/color"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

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
//
// A local row of the view (states.go) sits after the message before it in
// the view: at that message's id, n = 0, and sub > 0 in the view's order,
// so before the notices that came after the message.
type itemKey struct {
	id  store.LogID
	n   int
	sub int
}

func (a itemKey) cmp(b itemKey) int {
	return cmp.Or(cmp.Compare(a.id, b.id), cmp.Compare(a.n, b.n), cmp.Compare(a.sub, b.sub))
}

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
	// target is a reply's parsed target, nil when it is not held or is
	// deleted ("message unavailable", §3.5.4).
	target *proto.Message
	// reply is the reply of an outbox row (M3.4a1, B9): the quote it draws.
	reply *replyDraft
	log   store.LogID // the snapshot's log_id; 0 for a notice
	// The pane's state rows (states.go): local is a local row of the
	// view, nil for a message or notice; own marks one of the client's
	// notices, retry one that Enter tries again, retrying a failure row whose
	// retry runs.
	local    *localRow
	own      bool
	retry    bool
	retrying bool
	// out is an outbox row (outbox.go): a post that waits, or one posted
	// whose message the room lacks; nil for anything else.
	out *outRow
	// echo is a command that ended, shown as its echo (command.go); nil
	// for anything else.
	echo *echoNote
	// write is the row of a file that is written or waits (uploadrow.go), writeUnder
	// one drawn under its message; nil for anything else. It is no outRow:
	// `d` cancels it (M4.2a3). lost is the row of a write that failed
	// (uploadfail.go), and writeUnder one of either drawn under its message.
	write      *upWrite
	lost       *failedUpload
	writeUnder bool
}

// block reports an item drawn as a block of its own, in no day or group:
// a state row, an outbox row, an echo or a write's row, running or failed.
func (it *item) block() bool {
	return it.local != nil || it.out != nil || it.echo != nil || it.write != nil || it.lost != nil
}

// viewable reports an item that `v` opens on (openView): a message or a
// notice.
func (it *item) viewable() bool { return !it.block() }

// under reports a row drawn under its message: a save's (M3.5a2, B10), a
// write's (M4.2a6, B5), a failed one's too (M4.2a7, B4).
func (it *item) under() bool { return it.out != nil && it.out.under || it.writeUnder }

// message reports an item that is a message of the room.
func (it *item) message() bool { return !it.block() && !it.notice }

// paneData is what the shell holds of one room's pane.
type paneData struct {
	srv     int              // the index of the room's server in m.servers
	ref     roomRef          // the room, or the server's placeholder
	view    *client.RoomView // the latest; nil until the first
	notices []notice
	own     []ownNote // the client's own notices (states.go)
	// echoes are the commands that ended in this room (command.go).
	echoes []echoNote
	// retrying: a retry ran the room's recovery again, and no result came yet.
	retrying bool
	// The outbox's rows (outbox.go): the posts that wait, as of the last
	// syncOut, and what they drew then; the posts sent whose messages the
	// room lacks (N115).
	outs     []outRow
	outStamp string
	// The writes' rows (uploadrow.go): as of the last syncUploads, and what
	// they said then.
	ups     []upWrite
	upStamp string
	// The failed writes' rows (uploadfail.go), as of the last syncUploads.
	fails []*failedUpload
	// loadStamp is the countdown a gap or older row shows (paging.go).
	loadStamp string
	sent      []sentNote
	items     []item
	dirty     bool // items are to be built again
	// The "new messages" divider (unread.go): after message div, when
	// hasDiv; divK is the item it goes above, -1 for none.
	div    store.LogID
	hasDiv bool
	divK   int
	rev    int // counts the builds: the layout's cache key
	// ownGen counts the builds that changed owners or the view's links
	// (newest): a name that becomes shared (or stops being) redraws the
	// mentions that carry it.
	ownGen int
	// newest is the view's Newest as of the last build.
	newest map[string]string
	// parsed holds each message's parsed snapshot, by message_id, for the
	// snapshot's log_id; bodies its rendered body (paneBody).
	parsed map[store.LogID]parsedMsg
	// targets holds each reply target's parsed snapshot, by the target's
	// message_id, for its log_id and deletion (M3.4a1 B10); parses counts
	// the snapshots unmarshalled, for the work-bound test.
	targets map[store.LogID]parsedMsg
	parses  int
	keyed   int // the users noteOwner worked out the keys of, for the tests
	bodies  map[itemKey]paneBody
	// files holds each item's files that have a preview, for its snapshot
	// (previews.go).
	files map[itemKey]itemFiles
	// hash says whether an item's text may write a `#room_id`, as of
	// revision hashRev-1 (mayWriteRooms, askrooms.go).
	hash    bool
	hashRev int
	// owners are the accounts, each by its newest user_id (account), under
	// the keys (sanitize.Key) of their shown names and IDs (addOwners), among the view's authors, the quoted
	// ones, and you: a name whose key has two is told apart (§3.3.1 MUST, N86; found
	// by the M2.2d2 spec review). N86: the names are the kept ones where
	// the view has them (shown).
	owners map[string]map[string]bool
	// quoted are the copies of reply targets the pane may draw (the
	// draft's reply, the outbox and sent rows'; M3.4a1 B5): their authors
	// count among the owners while the view lacks the target; quotedStamp
	// names them, so that a change rebuilds (syncQuoted).
	quoted      []*replyDraft
	quotedStamp string
	// authors are those the pane has quoted under a linked message, the
	// latest last (noteQuoted; M3.10m, B12); foreign are the owners of
	// names among those of each other server.
	authors []quotedAuthor
	foreign map[int]map[string]map[string]bool
	// grouped caches groups for a build and time zone: a window is laid
	// out on most keys scrolled back, and a room holds up to 50,000 items
	// (found by the M2.2d3 spec review).
	grouped struct {
		rev          int
		loc          *time.Location
		newDay, head []bool
		byRow        []bool // a header that only a write's row above gives (M4.2a7)
	}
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
	// written are the `#room_id` IDs the text draws (M3.10e B1, B2).
	written []string
	// apron: the text or the quote has an Apron link, so the lines hold
	// only while labels is the labels' generation (M3.10f, B10, B13).
	apron  bool
	labels int
	// addrs are the addresses the lines draw, for their terminal links
	// (M3.10l).
	addrs render.Addresses
	// quotes are the linked messages the text draws with a label, the
	// first three (M3.10m, B5).
	quotes []quoteRef
	// cards are the rows in lines of every card, a file's or another embed's
	// (M3.12c2; M4.6a, B15).
	cards []render.CardSpan
}

// bodyKey is what a body's lines depend on: the snapshot, the width and
// glyphs, and the reply target's snapshot.
type bodyKey struct {
	log store.LogID
	// deleted: a redaction keeps the log_id and replaces the snapshot
	// with a tombstone (§2.3, §4.4; found by the M2.2d2 spec review).
	deleted  bool
	width    int
	ascii    bool
	noColor  bool
	grapheme bool        // Shell.grapheme: cards' titles (standInTitle)
	reply    store.LogID // the target's log_id; 0 for none held
	replyDel bool
	// replyAuthor is the quote's author as shown: a rename, or a name
	// that becomes shared (owners), changes it without a new snapshot.
	replyAuthor string
	// ment: the mentions' dependencies, for a body whose text holds an @
	// (mentiontext.go, M3.3a3 B7).
	ment mentionDeps
	// rooms: the server's titleGen, for a body whose text holds a #
	// (roomtitles.go, M3.10b B15).
	rooms int
	// preview: the cards' hint of the previews, and which cards have it
	// (previews.go, M3.12c2).
	preview string
}

// paneOf is ref's pane data, made when missing.
func (m *Shell) paneOf(ref roomRef) *paneData {
	if m.panes == nil {
		m.panes = map[roomRef]*paneData{}
	}
	p := m.panes[ref]
	if p == nil {
		p = &paneData{srv: ref.srv, ref: ref, parsed: map[store.LogID]parsedMsg{}, bodies: map[itemKey]paneBody{}, divK: -1}
		m.panes[ref] = p
	}
	return p
}

// The steps of the message pane for a session event of server i
// (events.go).

// paneRoomView stores a room's new view.
func (m *Shell) paneRoomView(i int, ev client.RoomView) {
	ref := roomRef{i, ev.RoomID}
	p := m.paneOf(ref)
	if failureUntracked(&ev) {
		// Slice M2.4c B2: nothing retries an untracked room, and no
		// result will come for a retry it had running: its failure's
		// notice (`— Enter to retry`) and retrying mark go, also for a room
		// that had no segment (Direct, no failure row).
		p.dropFailure()
	}
	if ref == m.cur && m.pv.ref == ref {
		m.pv.viewed = true // M2.4h: a lower bound ends the late placement (waitsLate)
		m.noteLoad(&ev)    // M2.4a3 B7
		if m.selecting() {
			// M2.4a3 B6: a view that changed keeps the load ahead up,
			// once the pane has settled (ahead).
			if viewChanged(p.view, &ev) && m.pv.ahead.pend == aheadNone {
				m.pv.ahead.pend = aheadView
			}
		}
		m.holdView(func() { // M3.12c2, B16
			if m.selecting() {
				m.keepSel(p, &ev) // M2.4a2 C9
				return
			}
			p.view, p.dirty = &ev, true
		})
		return
	}
	p.view, p.dirty = &ev, true
}

// paneNotice adds a notice the session applied to its room's pane.
func (m *Shell) paneNotice(i int, ev client.MessageApplied) {
	if ev.Change == client.ChangeNotice {
		m.addNotice(i, ev.Message)
	}
}

// paneSignedIn applies a sign-in of server i to its panes.
func (m *Shell) paneSignedIn(i int, ev client.SignedIn) {
	delete(m.preAuth, i)
	if ev.AnotherAccount() {
		m.dropPanes(i)
	}
	m.dirtyPanes(i)
}

// paneIdentity applies a new identity of server i to its panes.
func (m *Shell) paneIdentity(i int, ev client.IdentityChanged) {
	if !ev.SameAccount {
		m.dropPanes(i)
	}
	m.dirtyPanes(i)
}

// paneState applies a new connection state of server i to its panes.
func (m *Shell) paneState(i int, ev client.StateChanged) {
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
		m.dropPanes(i)
	}
	if ev.State == client.Closed {
		m.dropViewPicture(i) // M3.12e1, B15; the room's drawn previews stay
	}
}

// addNotice keeps a notice of server i in the room of the sidebar it
// names (N17: shown where it came). One without such a room is the
// server log's (notices.go; N89, slice M2.4e2 B1): it is put in no room,
// and no pane is made for it (found by the M2.2d2 code review: a pane per
// unknown room_id, never freed).
func (m *Shell) addNotice(i int, msg proto.Message) {
	ref := roomRef{i, msg.RoomID}
	if !m.inSidebar(i, msg.RoomID) {
		return
	}
	p := m.paneOf(ref)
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
	p.notices = append(p.notices, notice{key: itemKey{after, m.seq, 0}, at: m.clock(), m: msg})
	if len(p.notices) > maxNotices {
		m.closeItemPreviews(ref, p.notices[0].key) // dropped from memory (M3.12c2, B10)
		p.notices = p.notices[1:]
	}
	p.dirty = true
}

// dropPanes drops server i's panes: after a change to another account
// they may be the previous one's (N84; found by the
// M2.2d2 code and spec reviews).
func (m *Shell) dropPanes(i int) {
	// M3.12c2, B10: a sign-out or another account closes the previews, the
	// room in view's too.
	m.closeServerPreviews(i)
	for ref, p := range m.panes {
		switch {
		case ref.srv != i:
		case ref == m.cur && m.roomOf(ref) != nil:
			// The client sends the watched room's view only when it
			// changes, and N84 keeps its rows from the previous account:
			// the pane keeps its view, and loses its notices and the
			// previous account's sent rows.
			p.notices, p.sent, p.dirty = nil, nil, true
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
		if ref.srv == i && m.viewRoom(ref) == nil {
			delete(m.panes, ref)
		}
	}
}

// failureUntracked reports whether a failure of v's room can no longer be
// retried: v holds the failure row of a room that is not tracked (its
// Loadable false), or the room is Direct (not tracked, no segment, so no
// failure row; slice M2.4c B1, B2).
func failureUntracked(v *client.RoomView) bool {
	if v.Mode == store.Direct {
		return true
	}
	for _, r := range v.Rows {
		if r.Kind == store.RowFailure {
			return !r.Loadable
		}
	}
	return false
}

// build makes p's items from its view and notices, parsing each snapshot
// and each reply target once, and drops what no item uses from the caches.
func (p *paneData) build(youID, youName string) {
	if !p.dirty {
		return
	}
	p.dirty = false
	p.rev++
	p.items = p.items[:0]
	p.viewItems()
	p.ownNames(youID, youName)
	p.mergeItems()
	you := p.you() // the session's user_id, as for reactions
	if you == "" {
		you = youID
	}
	p.divK = p.divAt(you)
	p.trimBodies()
}

// viewItems is build's first step: the items of the view's rows, with the
// state rows' load rules, each message and reply target parsed once while
// its log_id and deletion hold.
func (p *paneData) viewItems() {
	parsed := make(map[store.LogID]parsedMsg, len(p.parsed))
	targets := make(map[store.LogID]parsedMsg, len(p.targets))
	defer func() { p.parsed, p.targets = parsed, targets }()
	if p.view == nil {
		return
	}
	var before store.LogID // the message before, in the view's order
	sub := stateSub        // after a save's row under the message (outbox.go)
	for _, r := range p.view.Rows {
		if r.Kind != store.RowMessage {
			sub++
			p.items = append(p.items, p.localItem(r, before, sub))
			continue
		}
		before, sub = r.Msg.ID, stateSub
		pm, ok := p.parsed[r.Msg.ID]
		if !ok || pm.log != r.Msg.Log || pm.deleted != r.Msg.Deleted {
			// The store installed it, so its head parses; a body of
			// the wrong shape leaves the fields it holds empty.
			pm = parsedMsg{log: r.Msg.Log, deleted: r.Msg.Deleted}
			_ = proto.Unmarshal(r.Msg.Raw, &pm.m)
			p.parses++
		}
		parsed[r.Msg.ID] = pm
		it := item{key: itemKey{r.Msg.ID, 0, 0}, at: time.UnixMilli(int64(r.Msg.ID)), m: pm.m, row: r, log: r.Msg.Log}
		if t := r.Reply; t != nil {
			tm, ok := targets[t.ID]
			if !ok {
				tm, ok = p.targets[t.ID]
			}
			if !ok || tm.log != t.Log || tm.deleted != t.Deleted {
				tm = parsedMsg{log: t.Log, deleted: t.Deleted}
				_ = proto.Unmarshal(t.Raw, &tm.m) // best effort: from a member of the wrong type on, the fields stay empty
				p.parses++
			}
			targets[t.ID] = tm
			if !t.Deleted { // a tombstone is held for the reply bar (B5), not drawn as a quote
				it.target = &tm.m
			}
		}
		if pm.m.From != nil {
			it.userID = pm.m.From.UserID
		}
		it.sys = strings.HasPrefix(it.userID, "~")
		p.items = append(p.items, it)
	}
}

// localItem is the item of a state row r of the view: a gap, an older row,
// a failure or the divider, after the message before.
func (p *paneData) localItem(r client.ViewRow, before store.LogID, sub int) item {
	// A failed room loads no page until a retry brings it back, and a
	// load it kept from before the failure is not drawn.
	l := &localRow{kind: r.Kind, from: r.From, to: r.To, count: r.Count, tracked: r.Loadable,
		load: r.Loadable && p.view.Mode != store.Failed}
	if l.load {
		l.page = pageOf(p.view, r.Row)
		if r.Kind == store.RowOlder && p.view.OlderLimit {
			// Slice M2.4c B5: at the memory limit the older row
			// asks nothing; a failed load's retry would be
			// dropped, so its failure gives way to the limit.
			l.limit = true
			if l.page != nil && l.page.Failed {
				l.page = nil
			}
		}
	}
	return item{key: itemKey{before, 0, sub}, at: time.UnixMilli(int64(before)),
		row: r, retrying: p.retrying && r.Kind == store.RowFailure, local: l}
}

// ownNames is build's second step: the owners of names among the view's
// authors, the quoted ones (the copies of reply targets the view lacks too)
// and you.
func (p *paneData) ownNames(youID, youName string) {
	oldOwners := p.owners
	p.owners = map[string]map[string]bool{}
	done := map[client.Person]bool{}
	own := func(u *proto.User) { p.noteOwner(p.owners, done, u) }
	for _, it := range p.items {
		own(p.shown(it.m.From))
		if it.target != nil {
			own(p.shown(it.target.From))
		}
	}
	for _, r := range p.quoted {
		if _, ok := p.parsed[r.id]; !ok {
			own(p.shown(r.msg.From)) // the view lacks it: the copy names it (targetOf)
		}
	}
	if youID != "" {
		own(p.shown(&proto.User{UserID: youID, Name: proto.Some(youName)}))
	}
	p.ownQuoted()
	var newest map[string]string
	if p.view != nil {
		newest = p.view.Newest
	}
	// A link of a user the owners don't hold, a reactor, changes which
	// owner a mention of theirs is (nameOwned).
	if !ownersEqual(oldOwners, p.owners) || !maps.Equal(p.newest, newest) {
		p.ownGen++
	}
	p.newest = newest
}

// account is the newest user_id of id's account, as the view says
// (RoomView.Newest, N87), else id.
func (p *paneData) account(id string) string {
	if p.view != nil {
		if nu, ok := p.view.Newest[id]; ok {
			return nu
		}
	}
	return id
}

// noteOwner adds u, as shown, to owners (addOwner) under the keys of its
// name and of its own ID, as its account: an earlier ID stays taken, and
// two IDs of one account are one owner (N86, N87). It passes over a system
// identity, which is named by its ID (authorName). done holds the users
// added already: a user's keys are worked out once, not once a message or
// a reaction.
func (p *paneData) noteOwner(owners map[string]map[string]bool, done map[client.Person]bool, u *proto.User) {
	if u == nil || strings.HasPrefix(u.UserID, "~") {
		return
	}
	name, _ := u.Name.Get()
	o := client.Person{UserID: u.UserID, Name: name}
	if done[o] {
		return
	}
	done[o] = true
	p.keyed++
	addOwner(owners, p.account(o.UserID), o)
}

// mergeItems is build's third step: the notices, own notes, echoes and
// outbox rows among the items, in key order.
func (p *paneData) mergeItems() {
	for _, n := range p.notices {
		it := item{key: n.key, notice: true, sys: true, at: n.at, m: n.m}
		if n.m.From != nil {
			it.userID = n.m.From.UserID
		}
		p.items = append(p.items, it)
	}
	for _, o := range p.own {
		if o.retry && p.retrying {
			continue // its reason is stale while the retry runs
		}
		p.items = append(p.items, ownItem(o))
	}
	for k := range p.echoes {
		e := &p.echoes[k]
		p.items = append(p.items, item{key: e.key, at: e.at, echo: e})
	}
	p.items = append(p.items, p.outItems()...)
	p.items = append(p.items, p.uploadItems()...)
	slices.SortStableFunc(p.items, func(a, b item) int { return a.key.cmp(b.key) })
}

// trimBodies is build's last step: the cache of rendered bodies loses
// what no item holds.
func (p *paneData) trimBodies() {
	for k := range p.bodies {
		if _, ok := slices.BinarySearchFunc(p.items, k, func(it item, k itemKey) int { return it.key.cmp(k) }); !ok {
			delete(p.bodies, k)
		}
	}
	for k := range p.files {
		if _, ok := slices.BinarySearchFunc(p.items, k, func(it item, k itemKey) int { return it.key.cmp(k) }); !ok {
			delete(p.files, k)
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
	partBody                  // the text, cards, labels, "(edited)", link quotes
	partReactions             // the reactions row
	partNewer                 // "↓ N newer messages · G": acts as G
	partLocal                 // a state row (states.go)
	partDivider               // the "new messages" divider (unread.go)
	partOut                   // an outbox row (outbox.go)
)

// prow is one row of the pane's layout.
type prow struct {
	l    line
	item int // the index of its item; -1 for none
	part part
	// quote counts the rows of an item's link quotes (linkQuotes), 0 for
	// any other row: its place among them stays the same as others come
	// and go (holdQuotes).
	quote int
	// file marks the rows of a file card that has a preview, and of its
	// preview (previews.go).
	file *fileRow
	// hint is the card whose first row this is, where it draws the hint of
	// the previews, which a tap acts on (M3.12c3); zero for any other row.
	hint render.CardSpan
}

// paneLayout is a room's rows at a width, for a window of its items,
// cached until something it is built from changes.
type paneLayout struct {
	ref   roomRef
	p     *paneData // a pane made again counts rev from 0 (M2.2d2 code review)
	rev   int
	width int
	day   string // today's date: the day separators name it
	opts  Options
	// grapheme is Shell.grapheme, which the titles of cards depend on
	// (standInTitle).
	grapheme bool
	need     int // the rows it was asked for; -1 for a window (layoutAround)
	// start and end are the window: the items from start up to end.
	start, end int
	rows       []prow
	// first and last are each item's first and last row; -1 for an item
	// outside the window.
	first []int
	last  []int
}

// fresh reports whether c is the current room's layout at width w, for its
// latest items.
func (m *Shell) fresh(c *paneLayout, p *paneData, w int) bool {
	return c != nil && c.ref == m.cur && c.p == p && c.rev == p.rev && c.width == w &&
		c.day == m.clock().In(m.zone()).Format(time.DateOnly) && c.opts == m.opts && c.grapheme == m.grapheme
}

// layoutPane is the current room's pane, built from its latest view; nil
// when the room is gone.
func (m *Shell) layoutPane() *paneData {
	if !m.hasPane() {
		return nil
	}
	p := m.paneOf(m.cur)
	m.syncOut(m.cur, p)
	m.syncUploads(m.cur, p)
	m.syncQuoted(p)
	m.syncLoad(p)
	s := &m.servers[m.cur.srv]
	p.build(s.youID, s.youName)
	return p
}

// hasPane reports whether the current room has a pane: it is a room, or a
// server's own placeholder that holds posts without a room (outbox.go) or
// failed uploads (M4.2a7, B5).
func (m *Shell) hasPane() bool {
	return m.viewRoom(m.cur) != nil || (m.cur.id == "" && (len(m.postsAt(m.cur)) > 0 || len(m.failsAt(m.cur)) > 0))
}

// layout is the current room's layout at width w (docs/DESIGN.md §8.1,
// §8.5): the rows of its newest items, at least need of them when the room
// has that many. Only those items are rendered: a room holds up to 5,000
// messages, and hostile markdown takes up to ~20 ms each (found by the
// M2.2d2 code review: a resize rendered them all).
func (m *Shell) layout(w, need int) *paneLayout {
	p := m.layoutPane()
	if p == nil {
		return &paneLayout{}
	}
	if c := m.lay; m.fresh(c, p, w) && c.end == len(p.items) && c.need >= need {
		return c
	}
	now := m.clock() // before any row is made (layoutItems)
	newDay, head := m.groups(p)
	made := make([][]prow, len(p.items))
	c := m.layoutItems(p, w, m.layoutStart(p, w, need, newDay, head, made), len(p.items), newDay, head, made, now)
	c.need = need
	return c
}

// layoutAround is the layout of a window of the current room's items at
// width w: from at least above rows before item k's first row to at least
// below rows from it on, or the ends. Selection mode scrolls back in it
// (select.go): a room scrolled back holds up to 50,000 messages, and g
// must not render them all.
func (m *Shell) layoutAround(w, k, above, below int) *paneLayout {
	p := m.layoutPane()
	if p == nil || k < 0 || k >= len(p.items) {
		return &paneLayout{}
	}
	now := m.clock() // before any row is made (layoutItems)
	newDay, head := m.groups(p)
	start, rows := k, 0
	made := make([][]prow, len(p.items))
	for start > 0 && rows < above {
		start--
		made[start] = m.itemRows(p, w, start, newDay, head)
		rows += len(made[start])
	}
	end := k
	for rows = 0; end < len(p.items) && rows < below; end++ {
		made[end] = m.itemRows(p, w, end, newDay, head)
		rows += len(made[end])
	}
	c := m.layoutItems(p, w, start, end, newDay, head, made, now)
	c.need = -1
	return c
}

// layoutItems lays out items start up to end, and caches the layout. made
// holds the rows of the items whose rows were made already, to count them
// (M4.6a, B1), indexed as p.items; nil for none. now is the clock as read
// before the first of them was made: a layout that runs across midnight then
// counts as the old day's, and is made again (fresh).
func (m *Shell) layoutItems(p *paneData, w, start, end int, newDay, head []bool, made [][]prow, now time.Time) *paneLayout {
	c := &paneLayout{ref: m.cur, p: p, rev: p.rev, width: w, day: now.In(m.zone()).Format(time.DateOnly), opts: m.opts, grapheme: m.grapheme, start: start, end: end}
	m.lay = c
	c.first, c.last = make([]int, len(p.items)), make([]int, len(p.items))
	for k := range p.items {
		c.first[k], c.last[k] = -1, -1
	}
	for k := start; k < end; k++ {
		var rows []prow
		if made != nil {
			rows = made[k]
		}
		if rows == nil {
			rows = m.itemRows(p, w, k, newDay, head)
		}
		lead := slices.IndexFunc(rows, func(r prow) bool { return !r.above() })
		if lead < 0 {
			lead = len(rows)
		}
		c.first[k] = len(c.rows) + lead
		c.rows = append(c.rows, rows...)
		c.last[k] = len(c.rows) - 1
	}
	return c
}

// above reports a row that stands above its item's first row: a blank row,
// the day or the divider.
func (r prow) above() bool { return r.item < 0 || r.part == partDay || r.part == partDivider }

// itemRows are the rows of item k at width w: its blank row, day and
// divider, then its header, body, link quotes and reactions, or the rows of
// a state, outbox or write's row. It is the one place they are made, so
// what is counted is what is drawn (M4.6a, B1). They don't depend on the
// window of the layout. Never nil.
func (m *Shell) itemRows(p *paneData, w, k int, newDay, head []bool) []prow {
	m.rowBuilds++
	rows := []prow{}
	add := func(l line, k int, pt part) { rows = append(rows, prow{l: l.fit(w), item: k, part: pt}) }
	it := &p.items[k]
	if it.block() {
		// A state row (states.go), an outbox row (outbox.go) or a
		// write's (uploadrow.go, uploadfail.go): a blank row above, then the row; one
		// under its message has none (M3.5a2, B10).
		if k > 0 && !it.under() {
			add(nil, -1, partNone)
		}
		if it.write != nil {
			add(m.uploadRowLine(it.write, w), k, partLocal) // M4.2a3, B1
		} else if it.lost != nil {
			for _, l := range m.failLines(p, it.lost, w) {
				add(l, k, partLocal) // M4.2a7, B3: marked as a state row
			}
		} else if it.out != nil {
			for _, l := range m.outLines(p, it, w) {
				add(l, k, partOut)
			}
		} else if it.echo != nil {
			for _, l := range m.echoLines(it, w) {
				add(l, k, partLocal)
			}
		} else {
			for _, l := range m.localLines(it, w) {
				add(l, k, partLocal)
			}
		}
		return rows
	}
	at := it.at.In(m.zone())
	if newDay[k] {
		if k > 0 {
			add(nil, -1, partNone)
		}
		add(m.daySep(at, m.clock(), w), -1, partDay)
	}
	switch {
	case k == p.divK:
		// The divider: a blank row, then the rule; a header follows.
		add(nil, -1, partNone)
		add(m.divider(w), -1, partDivider)
	case head[k] && !newDay[k]:
		add(nil, -1, partNone)
	}
	if head[k] {
		l := m.itemHeader(p, it, at)
		if !it.sys && l.width() > w {
			l[0].text = p.authorIn(it.m.From, w, l[1:].width(), m.glyphs().ell)
		}
		add(l, k, partHeader)
	}
	lines, hidden := m.foldBody(p, it, w)
	addrs := p.bodies[it.key].addrs // foldBody rendered the body
	under := m.cardRows(p, it, w, len(lines))
	cards := p.bodies[it.key].cards // by Start, as drawn
	for j, rl := range lines {
		pt := partBody
		if j < it.quoteRows() {
			pt = partQuote
		}
		add(fromRender(rl, m.opts.NoColor, addrs), k, pt)
		rows[len(rows)-1].file = under.card(j)
		if len(cards) > 0 && cards[0].Start == j {
			rows[len(rows)-1].hint, cards = cards[0], cards[1:]
		}
		// M3.12c2, B13: a preview stands under its whole card.
		for _, r := range under.after(j) {
			add(r.l, k, partBody)
			rows[len(rows)-1].file = r.file
		}
	}
	if hidden > 0 {
		add(m.foldRow(hidden), k, partBody) // B2: a body row for taps
	}
	// M3.10m, B3: body rows for taps too.
	for _, r := range m.linkQuotes(p, it, w) {
		add(r.l, k, partBody)
		rows[len(rows)-1].quote = r.quote
	}
	if !it.notice && !it.row.Msg.Deleted {
		for _, rl := range render.Reactions(reactions(it, p.you()), it.row.NotKept, m.renderOpts(w)) {
			add(fromRender(rl, m.opts.NoColor, nil), k, partReactions)
		}
	}
	return rows
}

// groups says which items start a day (a separator before them) and
// which a group (a header): one author's messages in a row share a header
// while each is within groupSpan of the group's first; a notice has its
// own.
func (m *Shell) groups(p *paneData) (newDay, head []bool) {
	g := &p.grouped
	if g.newDay != nil && g.rev == p.rev && g.loc == m.zone() {
		return g.newDay, g.head
	}
	byRow := make([]bool, len(p.items))
	defer func() { g.rev, g.loc, g.newDay, g.head, g.byRow = p.rev, m.zone(), newDay, head, byRow }()
	newDay, head = make([]bool, len(p.items)), make([]bool, len(p.items))
	var groupAt time.Time
	lastDay := "" // of the last message or notice: a local row has no day
	// The groups without the writes' rows: prev is the item before k then.
	for k, prev := 0, -1; k < len(p.items); k++ {
		it := &p.items[k]
		if it.uploadGoes() {
			continue // M4.2a7, B6: so no header comes or goes
		}
		was := prev
		prev = k
		if it.block() {
			continue // its own block (states.go, outbox.go), in no day or group
		}
		day := it.at.In(m.zone()).Format(time.DateOnly)
		newDay[k], lastDay = day != lastDay, day
		own := newDay[k] || k == p.divK || it.notice || p.items[was].notice || p.items[was].block() ||
			it.userID != p.items[was].userID || it.at.Sub(groupAt) > groupSpan
		if own {
			groupAt = it.at
		}
		byRow[k] = !own && k-1 != was // rows of writes between
		head[k] = own || byRow[k]
	}
	return newDay, head
}

// layoutStart is the oldest item the layout needs for need rows of items,
// counted back from the newest. It puts the rows it made into made.
func (m *Shell) layoutStart(p *paneData, w, need int, newDay, head []bool, made [][]prow) int {
	rows := 0
	for k := len(p.items) - 1; k >= 0; k-- {
		made[k] = m.itemRows(p, w, k, newDay, head)
		rows += len(made[k])
		if rows >= need {
			return k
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
	key := m.bodyKey(p, it, w)
	if b, ok := p.bodies[it.key]; ok && b.key == key && (!b.apron || b.labels == m.labels.gen) {
		return b.lines
	}
	rm := m.renderMessage(p, it)
	var written []string
	if rm.Mentions != nil {
		rm.Mentions.Written = &written
	}
	var apron bool
	var quotes []quoteRef
	// M3.10f, B2: not a command's row or a waiting thread's, whose title is
	// drawn as it will be created, nor the client's own notes: their
	// links are a server's words about itself (its title), not a link of
	// the pane's server to follow.
	if !it.own && (it.out == nil || !isCommandEntry(it.out.e) && !isThreadEntry(it.out.e)) {
		// M3.10m, B4, B5: a message's own links name what is quoted, not
		// its reply quote's; an outbox row has none.
		var found *[]quoteRef
		if !it.block() && !rm.Deleted {
			found = &quotes
		}
		rm.Link = m.labelFor(p.srv, p.srv, &apron, found)
		if rm.Reply != nil {
			rm.Reply.Link = m.linkLabel(p.srv, &apron)
		}
	}
	o := m.renderOpts(w)
	// M3.10l: whatever terminal_links says, so that a reload needs no
	// second render (linkFrame).
	var addrs render.Addresses
	o.Addresses = &addrs
	var cards []render.CardSpan
	o.Cards = &cards
	draw := func(hint string) []render.Line {
		written, addrs, quotes = nil, render.Addresses{}, nil
		m.cardHints(p, it, &rm, hint)
		return render.Body(rm, o)
	}
	// M3.12c2: the hint depends on the cards that the fold leaves, known
	// once the body is drawn. Drawn again it has the same rows.
	files := m.countedFiles(p, it)
	hint := m.previewHint(files)
	lines := draw(hint)
	if h := m.hintShown(files, cards, m.foldShown(it, len(lines))); h != hint {
		lines = draw(h)
	}
	p.bodies[it.key] = paneBody{key, lines, written, apron, m.labels.gen, addrs, quotes, cards}
	return lines
}

// bodyKey is what an item's body at width w depends on.
func (m *Shell) bodyKey(p *paneData, it *item, w int) bodyKey {
	key := bodyKey{log: it.log, deleted: it.row.Msg.Deleted, width: w, ascii: m.opts.ASCII, noColor: m.opts.NoColor, grapheme: m.grapheme}
	if r := it.row.Reply; r != nil {
		key.reply, key.replyDel = r.Log, r.Deleted
		if it.target != nil {
			key.replyAuthor = p.author(it.target.From).String()
		} else {
			key.replyAuthor = p.author(nil).String()
		}
	}
	if it.reply != nil {
		tm, log := p.targetOf(it.reply)
		key.reply, key.replyDel = log, tm == nil
		if tm != nil {
			key.replyAuthor = p.author(tm.From).String()
		}
	}
	key.preview = m.previewMark(p, it)
	key.ment = m.mentionDepsOf(p, it)
	if (it.notice || !it.row.Msg.Deleted) && textHasHash(it) && p.srv >= 0 && p.srv < len(m.servers) {
		key.rooms = m.servers[p.srv].titleGen
	}
	return key
}

// renderMessage is what render needs of an item: the text and its format
// (N76: markdown only for "markdown"), the reply target, "(edited)" (N7),
// a tombstone, the notice style, and the embeds' labels and cards.
func (m *Shell) renderMessage(p *paneData, it *item) render.Message {
	m.messageBuilds++
	rm := render.Message{Notice: it.sys, Deleted: it.row.Msg.Deleted}
	if it.notice || !rm.Deleted {
		rm.Text, rm.Markdown = bodyText(it.m.Body)
		rm.Labels, rm.Cards = embedRows(it.m.Body)
		if !m.grapheme {
			for i := range rm.Cards {
				if c := &rm.Cards[i]; c.Other {
					c.Title = standInTitle(c.Title)
				}
			}
		}
		rm.Mentions = m.textMentions(p, it)
		rm.Edited = !it.notice && client.Edited(it.m)
	}
	if t := it.row.Msg.ReplyTo; t != 0 && !it.notice {
		rm.Reply = p.replyOf(it.target)
	}
	if it.reply != nil {
		rm.Reply = p.replyQuote(it.reply) // an outbox row's quote (B9)
	}
	return rm
}

// ownersEqual reports whether a and b hold the same user_ids under the
// same keys.
func ownersEqual(a, b map[string]map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k, x := range a {
		if !maps.Equal(x, b[k]) {
			return false
		}
	}
	return true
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

// replyOf is the quote of a reply whose parsed target is tm: "message
// unavailable" when it is not held or is deleted (§3.5.4).
func (p *paneData) replyOf(tm *proto.Message) *render.Reply {
	if tm == nil {
		return &render.Reply{Unavailable: true}
	}
	text, md := bodyText(tm.Body)
	return &render.Reply{Author: p.author(tm.From), Text: text, Markdown: md}
}

// shown is u as the pane shows it (§3.3.1, slice M2.4f1 B7): with the kept
// name when the view has u's (a name cleared, "", shows as the user_id,
// B3), else as recorded.
func (p *paneData) shown(u *proto.User) *proto.User {
	if u == nil || p.view == nil {
		return u
	}
	n, ok := p.view.Names[u.UserID]
	if !ok {
		return u
	}
	return &proto.User{UserID: u.UserID, Name: proto.Some(n)}
}

// author is how the pane names u, an author or a quoted one: its shown
// name, told apart from another user_id's (N86).
func (p *paneData) author(u *proto.User) sanitize.Safe {
	s := p.shown(u)
	return authorName(s, p.twin(s))
}

// twin: u's shown name is also another account's name or is its ID, among
// p's owners; u is as shown.
func (p *paneData) twin(u *proto.User) bool {
	if u == nil {
		return false
	}
	name, _ := u.Name.Get()
	return len(p.owners[sanitize.NameKey(name, u.UserID)]) > 1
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
// the user_id when the name shows nothing. A name that could pass for
// something else (passesForOther) is followed by (@user_id), so that a user
// named "~server" cannot pass for a notice; a system identity shows its ID.
// The two share MaxIdentWidth cells: the ID gets up to authorIDCells of them,
// the name the rest, so that a long name never pushes the ID out (N86).
func authorName(u *proto.User, twin bool) sanitize.Safe {
	n, id, add := shownAuthor(u, twin)
	if !add {
		return n
	}
	return nameAndID(n, id)
}

// nameAndID is the shown name n followed by (@id), cut to share
// MaxIdentWidth cells as authorName says.
func nameAndID(n sanitize.Safe, id string) sanitize.Safe {
	uid := sanitize.IdentCells(id, authorIDCells)
	room := sanitize.MaxIdentWidth - uid.Width() - sanitize.StringWidth(" (@)")
	return withID(sanitize.IdentCells(n.String(), room), uid.String())
}

// authorIDCells is how many cells a user_id after a name takes at most
// (nameAndID): a UUID (36) shows whole.
const authorIDCells = 40

// headerNameLeast is the cells that authorIn leaves of a name before it cuts
// the ID after it.
const headerNameLeast = 6

// authorIn is author for the start of a row w cells wide with after more
// cells to follow it, such as the time. Where a name with its ID is too wide
// for that, the end of the name goes first, down to headerNameLeast cells;
// then nothing is left for what follows; then the end of the ID goes, so
// that the row still says whose the name is (M3.10m, B2).
func (p *paneData) authorIn(u *proto.User, w, after int, ell string) sanitize.Safe {
	s := p.shown(u)
	n, id, add := shownAuthor(s, p.twin(s))
	if !add {
		return n
	}
	if who := nameAndID(n, id); who.Width()+after <= w {
		return who
	}
	uid := sanitize.IdentCells(id, authorIDCells)
	marks := sanitize.StringWidth(" (@)")
	least := min(n.Width(), headerNameLeast)
	room := w - after - uid.Width() - marks
	if room < least {
		room = w - uid.Width() - marks
	}
	if room < least {
		room = least
		uid = cutCells(uid, max(w-room-marks, sanitize.StringWidth(ell)+1), ell)
	}
	return withID(cutCells(n, room, ell), uid.String())
}

// withID is name followed by (@id), both as sanitize made them and cut by the
// caller. Line, not Ident: Ident's bounds would cut the ID at the end.
func withID(name sanitize.Safe, id string) sanitize.Safe {
	return sanitize.Line(name.String() + " (@" + id + ")")
}

// shownAuthor is the name authorName shows for u, before any cut for the
// user_id, u's user_id, and whether that follows the name.
func shownAuthor(u *proto.User, twin bool) (n sanitize.Safe, id string, add bool) {
	var name string
	if u != nil {
		name, _ = u.Name.Get()
		id = u.UserID
	}
	if strings.HasPrefix(id, "~") {
		// A system identity (§3.3.1) is named by its ID, as a notice is:
		// a free-text name could pass for anyone.
		return sanitize.Ident(id), id, false
	}
	n = sanitize.Name(name, id)
	// Another user's name or ID (twin) adds nothing to a name that is u's ID
	// already (N86).
	add = twin && !isOwnID(n, id) || passesForOther(n, id)
	return n, id, add
}

// passesForOther reports a shown name of the user id that the ID follows
// whoever else there is (docs/DESIGN.md §4.3): one that starts as an ID or a
// room does, or as a quote, or that is apron-tui, which would pass for the
// client's own notices (states.go, docs/DESIGN.md §9.2); and one that could
// pass for a name with its ID (holdsID), unless it is the ID itself, drawn as
// it is: an ID with a character that shows as a space, or as nothing, can be
// drawn as another user's name with their ID.
func passesForOther(n sanitize.Safe, id string) bool {
	key := sanitize.Key(n.String())
	return strings.IndexAny(n.String(), "~@#") == 0 || key == sanitize.Key(ownName) ||
		startsLikeQuote(n.String()) || holdsID(n.String(), key) && !(isOwnID(n, id) && sanitize.IdentUnchanged(id))
}

// holdsID reports a shown name, key its collision key, that has the look of
// a name with its ID, as `alice (@alice)` and `alice [≈]` have: an @ that
// follows no letter or digit, or the look-alike mark of either glyph mode
// (M4.4a3, B8). An @ counts in each form that the key folds to one (＠, ﹫),
// and marks and joiners before it are passed over.
func holdsID(n, key string) bool {
	if strings.Contains(key, "≈") || strings.Contains(key, "~=") {
		return true
	}
	if !strings.Contains(key, "@") {
		return false
	}
	word := false // the last character was a letter or a digit
	for _, r := range n {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			word = true
		case unicode.IsMark(r) || unicode.Is(unicode.Cf, r):
		default:
			if !word && sanitize.Key(string(r)) == "@" {
				return true
			}
			word = false
		}
	}
	return false
}

// startsLikeQuote reports a name that would read as the first row of a
// quote, a linked message's or a reply's: it starts with ↗ or ↪, or with ^
// or > and a blank, or is only ^ or >, in either glyph mode (M3.10m, B2;
// docs/DESIGN.md §9.2).
func startsLikeQuote(n string) bool {
	if strings.HasPrefix(n, "\u2197") || strings.HasPrefix(n, "\u21aa") {
		return true
	}
	if !strings.HasPrefix(n, "^") && !strings.HasPrefix(n, ">") {
		return false
	}
	r, size := utf8.DecodeRuneInString(n[1:])
	return size == 0 || unicode.IsSpace(r) || !sanitize.Visible(string(r))
}

// isOwnID reports whether n, the shown name of the user id, is that ID as
// shown.
func isOwnID(n sanitize.Safe, id string) bool { return n.String() == sanitize.Ident(id).String() }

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
		if !it.own && sanitize.Key(it.userID) == sanitize.Key(ownName) {
			// A server notice sent as apron-tui would read as one of the
			// client's own (docs/DESIGN.md §9.2; the M2.2e security
			// review): a plain notice, the sender after it.
			l = line{glyph("notice ", stNotice), sp(sanitize.Ident("(@"+it.userID+")"), stFaint)}
		}
		if it.userID == "~private" {
			l = append(l, glyph(" (only you)", stFaint))
		}
		return append(l, glyph("  ", stPlain), t)
	}
	return line{sp(p.author(it.m.From), authorStyle(it.userID)), glyph("  ", stPlain), t}
}

// daySep is a rule across the pane with the day in the middle: Today,
// Yesterday, then "Wednesday 2 December", with the year once it is not
// this year (agreed on the M2.2d mockup).
func (m *Shell) daySep(at, now time.Time, w int) line {
	g := m.glyphs()
	t := glyph(" "+m.dayWords(at, now)+" ", stBold)
	left := max((w-t.text.Width())/2, 0)
	right := max(w-left-t.text.Width(), 0)
	return line{glyph(strings.Repeat(g.hrule, left), stFaint), t, glyph(strings.Repeat(g.hrule, right), stFaint)}
}

// dayWords names at's day as the day separator does, at and now in the
// shell's time zone; the view overlay's header shares them (slice
// M2.4f2, B2).
func (m *Shell) dayWords(at, now time.Time) string {
	at, now = at.In(m.zone()), now.In(m.zone())
	switch y := at.Year(); {
	case sameDay(at, now):
		return "Today"
	case sameDay(at, now.AddDate(0, 0, -1)):
		return "Yesterday"
	case y != now.Year():
		return at.Format("Monday 2 January 2006")
	}
	return at.Format("Monday 2 January")
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// fromRender is a rendered line as the shell's segments, with render's
// styles.
func fromRender(l render.Line, noColor bool, addrs render.Addresses) line {
	var out line
	for _, s := range l.Spans() {
		out = append(out, seg{text: s.Text, rendered: true, sgr: s.Style.SGR(noColor), gutter: s.Style.Gutter(), link: addrs.Of(s.Style)})
	}
	return out
}

// selected is row l of the selected message (docs/DESIGN.md §8.6): ▶
// (ASCII *) in place of the gutter, a reply's ↪ kept; with color and a
// known background, a tint across the row and the mark bold; otherwise the
// mark in reverse video and the text plain. dim: the sidebar cursor has
// the keys, so the mark is faint and there is no tint (the M2.2d4
// mockup's decision 2).
func (m *Shell) selected(l line, dim bool) line {
	tint := m.tint()
	if dim {
		tint = nil
	}
	out := make(line, len(l))
	for i, s := range l {
		if s.gutter {
			st := stMarkRev
			switch {
			case dim:
				st = stFaint
			case tint != nil:
				st = stMark
			}
			mark := s.text
			if m.takesMark(s) {
				// The gutter is one cell on an empty line: the mark
				// keeps its width.
				mark = sanitize.Fit(sanitize.Line(m.glyphs().mark), mark.Width())
			}
			s = seg{text: mark, st: st}
		}
		if tint != nil {
			s.bg = tint
		}
		out[i] = s
	}
	return out
}

// takesMark reports whether the selection's mark takes the place of s: the
// gutter, or an outbox row's mark (outbox.go), but not a quote's ↪ or ↗.
func (m *Shell) takesMark(s seg) bool {
	if !s.gutter {
		return false
	}
	g := strings.TrimSpace(s.text.String())
	return g == m.gutterGlyph() || g == m.glyphs().pend || g == m.glyphs().fail
}

// gutterGlyph is render's gutter in the current glyphs.
func (m *Shell) gutterGlyph() string {
	if m.opts.ASCII {
		return ":"
	}
	return "▏"
}

// tint is the selected message's background: the terminal's own, 12% of
// the way to white on a dark one, to black on a light one; nil without
// color or before the terminal said its background.
func (m *Shell) tint() ansi.Color {
	if m.opts.NoColor || m.bg == nil {
		return nil
	}
	r, g, b, _ := m.bg.RGBA()
	to := uint32(0xffff)
	if (r*299+g*587+b*114)/1000 > 0x7fff {
		to = 0
	}
	mix := func(c uint32) uint8 { return uint8((int(c) + (int(to)-int(c))*12/100) >> 8) }
	return color.RGBA{mix(r), mix(g), mix(b), 0xff}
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
