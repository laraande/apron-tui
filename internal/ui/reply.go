package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
)

// Replies (docs/DESIGN.md §8.2, §8.6, §8.7; slice M3.4a1, brief
// docs/briefs/M3.4a1.md; spec 3.5.4): `r` on a selected message makes the
// room's draft a reply to it. The reply is the draft's (B1): it goes with
// the room's draft when the room changes, a line the client takes ends it
// (B4; a thread's link stays through apron-tui's own commands, M3.7a4), and
// Esc drops it and keeps the text. A dim bar above the input and the badge
// say whom it is to; the posts and commands sent from it carry a bare
// reply_to, and their outbox rows draw the quote.

// replyDraft is the target of a reply: its message_id, and a copy of its
// snapshot taken when `r` was pressed, which the bar, the badge and the
// outbox rows use when the room's view no longer holds the message (B5).
type replyDraft struct {
	id store.LogID
	// link: the reply is a thread's link to the message it started from
	// (M3.7a4), which a line apron-tui runs itself leaves (B4).
	link bool
	// have: the copy was taken (a reply put back by `e` has none, B12);
	// log is its log_id, msg its author and text (not its embeds); gone: it
	// was a tombstone.
	have bool
	log  store.LogID
	msg  proto.Message
	gone bool
	// shown caches what the bar says, for the target's log_id and the
	// glyphs (the first line is rendered markdown).
	shown struct {
		ok     bool
		log    store.LogID
		gone   bool
		author string
		ascii  bool
		val    replyShown
		// apron and labels: as paneBody (M3.10f, B10).
		apron  bool
		labels int
	}
}

// newReplyDraft is the reply to the message of item it: its copy.
func newReplyDraft(it *item) *replyDraft {
	return copyTarget(it.row.Msg.ID, it.row.Msg.Log, it.row.Msg.Deleted, &it.m)
}

// copyTarget is the reply to message id, with the copy of its snapshot msg
// (log_id log; gone: a tombstone).
func copyTarget(id, log store.LogID, gone bool, msg *proto.Message) *replyDraft {
	r := &replyDraft{id: id, have: true, log: log, gone: gone}
	if msg.From != nil {
		from := *msg.From
		r.msg.From = &from
	}
	text, md := bodyText(msg.Body)
	r.msg.Body = &proto.Body{Text: proto.Some(text)}
	if md {
		r.msg.Body.Format = proto.Some("markdown")
	}
	return r
}

// keptByCommand is what is left of reply r after a line apron-tui ran
// itself (M3.4a1, B4; M3.7a4, B4): a thread's link, else nothing. A post
// and a server command end both.
func keptByCommand(r *replyDraft) *replyDraft {
	if r != nil && r.link {
		return r
	}
	return nil
}

// clearParked drops the draft parked in ref, which held a line apron-tui
// ran; a thread's link parked with it stays (M3.7a4, B4).
func (m *Shell) clearParked(ref roomRef) {
	if r := keptByCommand(m.drafts[ref].reply); r != nil {
		m.drafts[ref] = draftState{reply: r}
		return
	}
	delete(m.drafts, ref)
}

// dropLink drops a thread's link from the draft of room ref, which goes;
// the rest of the draft stays (M3.7a4, B4; M4.1a2, B13).
func (m *Shell) dropLink(ref roomRef) {
	if m.draftAt == ref {
		r := &m.reply
		if m.slash != nil {
			r = &m.slash.aside.reply
		}
		if *r != nil && (*r).link {
			*r = nil
		}
		return
	}
	d, ok := m.drafts[ref]
	if !ok || d.reply == nil || !d.reply.link {
		return
	}
	d.reply = nil
	if len(d.text) == 0 && d.edit == nil {
		delete(m.drafts, ref)
		return
	}
	m.drafts[ref] = d
}

// parkLink puts link, the link of a thread made by `t`, into the draft of
// that thread, ref (M3.7a4, B2): the input when it is the thread's, else the
// draft parked there. It never goes under something of yours (B7): text, a
// reply, an edit or a title there, and the thread gets none.
func (m *Shell) parkLink(ref roomRef, link *replyDraft) {
	if link == nil {
		return
	}
	if m.draftAt == ref {
		// M4.1a2, B14: none while the command line is open, as with a
		// title.
		if m.slash == nil && len(m.draft) == 0 && m.reply == nil && m.edit == nil {
			m.reply = link
		}
		return
	}
	d := m.drafts[ref]
	if len(d.text) > 0 || d.reply != nil || d.edit != nil {
		return
	}
	if m.drafts == nil {
		m.drafts = map[roomRef]draftState{}
	}
	d.reply = link
	m.drafts[ref] = d
}

// targetOf is the target of reply r as pane p (nil: none yet) knows it:
// its parsed snapshot and log_id from the room's view, a row's or a
// delivered reply's quote (as that quote draws it), else the copy; nil
// for a target the view holds as a tombstone, or one it lacks with no
// copy, or whose copy is a tombstone (B5).
func (p *paneData) targetOf(r *replyDraft) (*proto.Message, store.LogID) {
	if pm, ok := p.viewTarget(r.id); ok {
		if pm.deleted {
			return nil, pm.log
		}
		return &pm.m, pm.log
	}
	if r.have && !r.gone {
		return &r.msg, r.log
	}
	return nil, 0
}

// viewTarget is message id as pane p's view holds it: a row, else a
// delivered reply's target (a deleted one too, B5).
func (p *paneData) viewTarget(id store.LogID) (parsedMsg, bool) {
	if p == nil {
		return parsedMsg{}, false
	}
	if pm, ok := p.parsed[id]; ok {
		return pm, true
	}
	pm, ok := p.targets[id]
	return pm, ok
}

// targetAuthor is the author of reply r's target, for the badge also when
// the target is unavailable (B1, mockup step 8): the view's, else the
// copy's; nil when neither knows it.
func (p *paneData) targetAuthor(r *replyDraft) *proto.User {
	if pm, ok := p.viewTarget(r.id); ok && pm.m.From != nil {
		return pm.m.From
	}
	if r.have {
		return r.msg.From
	}
	return nil
}

// replyShown is what the bar and the badge say of a reply: the target's
// author and first line as drawn, or that it is unavailable (B5, B6).
type replyShown struct {
	unavailable bool
	author      sanitize.Safe
	first       sanitize.Safe
}

// shownOf is what reply r shows in pane p (B5, B6).
func (m *Shell) shownOf(p *paneData, r *replyDraft) replyShown {
	tm, log := p.targetOf(r)
	if tm == nil {
		sh := replyShown{unavailable: true}
		if u := p.targetAuthor(r); u != nil && p != nil {
			sh.author = p.author(u)
		}
		return sh
	}
	author := p.author(tm.From)
	c := &r.shown
	if c.ok && c.log == log && !c.gone && c.author == author.String() && c.ascii == m.opts.ASCII &&
		(!c.apron || c.labels == m.labels.gen) {
		return c.val
	}
	rq := p.replyOf(tm)
	var apron bool
	rq.Link = m.linkLabel(p.srv, &apron)
	first := render.ReplyFirstLine(*rq, render.Options{ASCII: m.opts.ASCII, NoColor: m.opts.NoColor})
	v := replyShown{author: author, first: sanitize.Line(first)}
	c.ok, c.log, c.gone, c.author, c.ascii, c.val = true, log, false, author.String(), m.opts.ASCII, v
	c.apron, c.labels = apron, m.labels.gen
	return v
}

// replying reports a current room whose draft holds a reply.
func (m *Shell) replying() bool {
	return m.reply != nil && !m.welcome && m.draftAt == m.cur && m.viewRoom(m.cur) != nil
}

// replyBarHeight is the rows the reply bar takes: one while replying.
func (m *Shell) replyBarHeight() int {
	if m.slash != nil {
		return 1 // the command line's bar (M4.1a2, B10)
	}
	// M3.10k2, B15: so does an edit's or a title's.
	if m.reading() && !m.replying() && !m.asideOpen() {
		// M3.10i B10: the line is above the input, but while you reply the
		// reply's bar has the row (M3.10k1, B17).
		return b2i(m.openLineShown())
	}
	if m.replying() || m.asideOpen() { // the edit's or title's bar takes the reply bar's place (M3.5a2, B4; M3.7a2)
		return 1
	}
	return 0
}

// replyPane is the current room's pane, built, for the bar and the badge.
func (m *Shell) replyPane() *paneData {
	if !m.hasPane() {
		return nil
	}
	return m.layoutPane()
}

// selReply is the selected item when `r` acts on it (B2): a message of
// the room's view, deleted ones too (replyKey says why not). An outbox
// row, a notice, a state row and nothing selected give nil.
func (m *Shell) selReply() *item {
	it := m.selItem()
	if it == nil || !it.message() || it.row.Kind != store.RowMessage || it.row.Msg.ID == 0 {
		return nil
	}
	return it
}

// selReplyable reports a selected message that `r` replies to: not a
// tombstone (B8).
func (m *Shell) selReplyable() bool {
	it := m.selReply()
	return it != nil && !it.row.Msg.Deleted
}

// replyKey is `r` in selection mode (B2, B3): the draft becomes a reply to
// the selected message, its text kept, and the input takes the keys.
func (m *Shell) replyKey() tea.Cmd {
	it := m.selReply()
	if it == nil {
		return nil
	}
	if m.edit != nil || m.slash != nil {
		return m.editBusy() // an edit is no draft to reply from (M3.5a2)
	}
	if it.row.Msg.Deleted {
		return m.say("can't reply to a deleted message", stWarn)
	}
	m.reply = newReplyDraft(it)
	m.toInput()
	return nil
}

// dropReply is Esc in the input with a reply (B4): the reply goes, the text
// stays. It says whether there was one; a reply not shown (no room in
// view, B1) is not one, and Esc goes on to selection mode.
func (m *Shell) dropReply() bool {
	if !m.replying() {
		return false
	}
	m.reply = nil
	return true
}

// replyID is the message_id the current draft replies to, "" for none; a
// room-less draft never replies (B1).
func (m *Shell) replyID() string {
	if !m.replying() {
		return ""
	}
	return m.reply.id.String()
}

// replyCopyKey names an outbox entry of server srv.
type replyCopyKey struct {
	srv int
	key uint64
}

// replyCopy is the copy of a reply's target that an outbox entry was sent
// with; seen: an OutboxChanged has shown the entry.
type replyCopy struct {
	r    *replyDraft
	seen bool
}

// noteReply keeps the copy of the target of the reply the entry key of
// server i was sent with, for its row's quote (B5, B9) while the view lacks
// the message.
func (m *Shell) noteReply(i int, key uint64, r *replyDraft) {
	if r == nil {
		return
	}
	if m.replyCopies == nil {
		m.replyCopies = map[replyCopyKey]*replyCopy{}
	}
	m.replyCopies[replyCopyKey{i, key}] = &replyCopy{r: r}
}

// pruneReplies drops the copies of server i's entries that left its
// outbox. The outbox's events are snapshots taken before they arrive, so
// one taken before an entry was sent lacks it: a copy goes only once an
// event has shown its entry, or one holds a later entry (keys grow).
func (m *Shell) pruneReplies(i int) {
	have := map[uint64]bool{}
	var newest uint64
	for _, e := range m.servers[i].outbox {
		have[e.Key] = true
		newest = max(newest, e.Key)
	}
	for k, c := range m.replyCopies {
		switch {
		case k.srv != i:
		case have[k.key]:
			c.seen = true
		case c.seen || k.key < newest:
			delete(m.replyCopies, k)
		}
	}
}

// entryReplyID is the message_id an outbox entry replies to; "" for none.
func entryReplyID(e client.OutboxEntry) string {
	if isCommandEntry(e) {
		return e.Command.ReplyTo
	}
	return e.Post.ReplyTo
}

// entryReply is the reply of entry e of server i: its copy when one was
// taken, else the bare target; nil for none.
func (m *Shell) entryReply(i int, e client.OutboxEntry) *replyDraft {
	id := entryReplyID(e)
	if id == "" {
		return nil
	}
	n, err := proto.ParseLogID(id)
	if err != nil {
		return nil
	}
	if c, ok := m.replyCopies[replyCopyKey{i, e.Key}]; ok && c.r.id == n {
		return c.r
	}
	return &replyDraft{id: n}
}

// syncQuoted gives the current room's pane p the copies of reply targets
// it may draw: the draft's reply, the outbox and sent rows'. Their authors
// are told apart from look-alike names as the view's are (B5, N86;
// DESIGN §3.3.1), also once the view no longer holds the target.
func (m *Shell) syncQuoted(p *paneData) {
	var qs []*replyDraft
	var b strings.Builder
	add := func(r *replyDraft) {
		if r == nil || !r.have || r.gone || r.msg.From == nil {
			return
		}
		qs = append(qs, r)
		name, _ := r.msg.From.Name.Get()
		fmt.Fprintf(&b, "%d\x00%s\x00%s\n", r.id, r.msg.From.UserID, name)
	}
	if m.draftAt == m.cur {
		add(m.reply)
	}
	for k := range p.outs {
		add(p.outs[k].reply)
	}
	for k := range p.sent {
		add(p.sent[k].reply)
	}
	if stamp := b.String(); stamp != p.quotedStamp {
		p.quoted, p.quotedStamp, p.dirty = qs, stamp, true
	}
}

// replyQuote is the quote a reply draft draws as an outbox row's `↪` line
// (B9), from pane p.
func (p *paneData) replyQuote(r *replyDraft) *render.Reply {
	tm, _ := p.targetOf(r)
	return p.replyOf(tm)
}

// replyBadge is the badge's text while replying (B1, B7): `REPLY → name`,
// the name cut at 16 cells, also for an unavailable target; `REPLY` alone
// when no name is known (a reply put back by `e` whose target the view
// lacks, B12).
func (m *Shell) replyBadge() string {
	g := m.glyphs()
	sh := m.shownOf(m.replyPane(), m.reply)
	if sh.author.Width() == 0 {
		return "REPLY"
	}
	return "REPLY " + g.right + " " + cutCells(sh.author, replyBadgeName, g.ell).String()
}

// replyBadgeName is the cells of the name the badge shows (B7).
const replyBadgeName = 16

// replyTail is the end of the bar, always whole (B6).
const replyTail = " (Esc cancels)"

// replyBar draws the reply bar at width w (B6): dim italic as render's
// reply style, `↪ reply to <name>: “<first line>” (Esc cancels)`. The
// first line is cut first, then the name, each ending in …; where the name
// has no cell left, the row is the tail cut at the width.
func (m *Shell) replyBar(w int) line {
	g := m.glyphs()
	lead, open, shut := "↪ ", "\u201c", "\u201d"
	if m.opts.ASCII {
		lead, open, shut = "> ", `"`, `"`
	}
	sh := m.shownOf(m.replyPane(), m.reply)
	tail := sanitize.StringWidth(replyTail)
	budget := w - tail
	var text string
	if sh.unavailable {
		text = lead + "reply to: message unavailable"
		if sanitize.StringWidth(text) > budget {
			text = cutCells(sanitize.Line(text), max(budget, 0), g.ell).String()
		}
	} else {
		ellW := sanitize.StringWidth(g.ell)
		fixed := sanitize.StringWidth(lead + "reply to : " + open + shut)
		name, first := sh.author, sh.first
		firstW := first.Width()
		minFirst := 0
		if firstW > 0 {
			minFirst = ellW
		}
		switch avail := budget - fixed - name.Width(); {
		case firstW <= avail:
		case avail >= minFirst:
			first = cutCells(first, avail, g.ell)
		default:
			first = cutCells(first, minFirst, g.ell)
			// The name cut with its …; an … alone names no one, also where
			// the name's first rune is wider than the cells left for it.
			cut := cutCells(name, max(budget-fixed-first.Width(), 0), g.ell)
			if cut.Width() > ellW || cut.String() == name.String() {
				name = cut
			} else {
				name = sanitize.Safe{}
			}
		}
		if name.Width() == 0 {
			// No cell left for the name: the tail alone.
			text = ""
		} else {
			text = lead + "reply to " + name.String() + ": " + open + first.String() + shut
		}
	}
	full := cutCells(sanitize.Line(text+replyTail), w, "") // the tail alone, cut at the width
	return line{{text: full, rendered: true, sgr: ansi.Style{}.Faint().Italic(true)}}.fit(w)
}

// replyFromEntry is `e` on an outbox entry that had a reply (B12): the
// draft becomes a reply to that target again, replacing one it held.
func (m *Shell) replyFromEntry(e client.OutboxEntry) {
	if r := m.entryReply(m.cur.srv, e); r != nil {
		m.reply = r
	}
}
