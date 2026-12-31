package ui

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
)

// Enter on the rows that are no message (slice M4.1e4, brief
// docs/briefs/M4.1e4.md): a gap or older row, a failure row, an unsent row,
// one just sent and a command's echo. On a failed row and on a notice that
// offers a retry it tries again at once, unless that would send as another
// account (B2, B3); else it opens the menu (msgmenu.go).

// tryingText refuses a retry while one runs.
const tryingText = "already trying again"

// enterRow is Enter on the selected row, or with tap the second tap on it.
func (m *Shell) enterRow(tap bool) tea.Cmd {
	it := m.selItem()
	if it == nil || m.width < minWidth || m.height < minHeight {
		return nil // B2
	}
	if tap && it.key == m.triedKey && m.within(m.triedAt, enterAgain) {
		// B5: a double tap chooses no row of the menu.
		m.triedAt, m.menuEnter = m.clock(), m.clock()
		return nil
	}
	if !m.retriesAtOnce(it) {
		m.openMsgMenu(!tap)
		return nil
	}
	if m.selOut() != nil && m.cameSel == m.pv.sel && m.within(m.cameAt, discardWait) {
		// B5: as d, on an unsent row the selection came to by itself.
		m.cameAt = m.clock()
		return nil
	}
	// B5: held down, it opens no menu on the row it just queued.
	m.menuEnter = m.clock()
	m.triedKey, m.triedAt = it.key, m.clock()
	if m.reading() && m.selOut() == nil {
		// B2: as a retry, which says nothing of a read no key asked for; Enter
		// says it runs, as /refresh does.
		if it, cmd := m.allowed(actRetry); it == nil {
			return cmd
		}
		cmd, asked := m.askAgain(true)
		if !asked {
			m.notTried()
		}
		return cmd
	}
	cmd, _ := m.do(actRetry, "", tea.KeyPressMsg{})
	return cmd
}

// notTried ends the hold of an Enter or a tap that could ask nothing (B5):
// the session too busy, or a room open to read that the server can't show or
// asks to wait for. The bar may say to try again, which works at once.
func (m *Shell) notTried() { m.menuEnter, m.triedAt = time.Time{}, time.Time{} }

// retriesAtOnce reports that Enter on the selected item it tries again at
// once (B2 to B4): a failure row or notice that can be retried, or a failed
// unsent row that a retry would send again without sending anything as another
// account.
func (m *Shell) retriesAtOnce(it *item) bool {
	if it == nil {
		return false
	}
	if m.selRetry() {
		return true
	}
	o := m.selOut()
	return o != nil && o.e.State == client.Failed && o.retry && !m.queueOther(m.cur.srv, o.e)
}

// queueOther reports a failed entry of e's queue, e too, made as another
// user than you now, which a retry would send with the rest (B3). One pass over
// the server's outbox.
func (m *Shell) queueOther(i int, e client.OutboxEntry) bool {
	return slices.ContainsFunc(m.servers[i].outbox, m.otherIn(i, e))
}

// queueOthers are the keys of the entries that queueOther reports.
func (m *Shell) queueOthers(i int, e client.OutboxEntry) []uint64 {
	var keys []uint64
	other := m.otherIn(i, e)
	for _, d := range m.servers[i].outbox {
		if other(d) {
			keys = append(keys, d.Key)
		}
	}
	return keys
}

// otherIn is the test of queueOther and queueOthers, for one pass over the
// server's outbox.
func (m *Shell) otherIn(i int, e client.OutboxEntry) func(client.OutboxEntry) bool {
	m.queueScans++
	s := &m.servers[i]
	q := entryRoom(e)
	// In a room open to read, what does not join first is not sent
	// (M3.10k1, B15).
	peeking := m.peeking(roomRef{i, q})
	return func(d client.OutboxEntry) bool {
		// An edit that holds nothing is retried alone (docs/DESIGN.md
		// §5.4): no other row's retry takes it, and its retry no other.
		if (d.HoldsNothing || e.HoldsNothing) && d.Key != e.Key {
			return false
		}
		return !isNickEntry(d) && entryRoom(d) == q && d.State == client.Failed && (!peeking || joinable(d)) &&
			d.Failure != nil && d.Failure.Cause == client.OtherUser && d.Failure.MadeAs != s.youID
	}
}

// queueRefusal is why a retry is refused for what the queue of row o holds
// (B9).
func (m *Shell) queueRefusal(i int, o *outRow) *refusal {
	e := o.e
	switch {
	case m.otherBlocks(i, e):
		return nowRefusal("discard the failed one made as another user first")
	case m.aheadBlocks(i, e) && e.Held && !o.above:
		return nowRefusal("discard the move or command ahead of it first")
	case m.aheadBlocks(i, e):
		return nowRefusal("discard the move or command above first")
	}
	return nil
}

// headWaits refuses a retry of held row o whose holder waits for the server:
// it would do nothing (B9).
func (m *Shell) headWaits(i int, o *outRow) *refusal {
	d, held := m.holderOf(i, o.e)
	now := m.clock()
	if !held || d.State == client.Failed || !d.RetryAt.After(now) {
		return nil
	}
	which := "the one it waits for"
	if o.above {
		which = "the one above"
	}
	return nowRefusal(which + " is sent again " + m.untilWords(d.RetryAt, now))
}

// editWaits reports a post or command that e will work on again: it is
// being sent, joining or has no reply (B7, B9).
func (m *Shell) editWaits(o *outRow) bool {
	e := o.e
	if o.sent || e.Save != nil || e.React != nil || isThreadEntry(e) {
		return false
	}
	if isCommandEntry(e) && m.peeking(m.postRoom(m.cur.srv, entryRoom(e))) {
		return false
	}
	return e.State == client.Sending || e.State == client.Unconfirmed || e.Joining || e.Stalled
}

// rowKind tells the rows apart that may come to stand under one key.
func rowKind(it *item) int {
	switch {
	case it.local != nil:
		return 100 + int(it.local.kind)
	case it.out != nil && it.out.sent:
		return 1
	case it.out != nil:
		return 2
	case it.echo != nil:
		return 3
	case it.notice:
		return 4
	case it.lost != nil:
		return 5
	case it.write != nil:
		return 6 // M4.2a3, B3: it turns red under the same key
	}
	return 0
}

// pagingRow reports a gap or older row.
func pagingRow(it *item) bool {
	return it.local != nil && (it.local.kind == store.RowGap || it.local.kind == store.RowOlder)
}

// retryRowShown reports that unsent row o has the retry row: it failed, has
// no reply yet or waits for the one above, and a retry sends it again or will
// (B7, B9).
func (m *Shell) retryRowShown(o *outRow) bool {
	e := o.e
	return (o.retry || o.blocked) && (e.State == client.Failed || e.Stalled || e.Held)
}

// retryWords are the retry row's words, what a retry of unsent row o would do now
// (B8), and whether that sends as another account.
func (m *Shell) retryWords(o *outRow) (string, bool) {
	i, e := m.cur.srv, o.e
	// The session sets Held on a failed entry behind a failed head too: its
	// row says why it failed, and names nothing it waits for.
	held := e.Held && e.State != client.Failed
	s := &m.servers[i]
	at := "@" + sanitize.Ident(s.youID).String()
	other := (e.Held || e.State == client.Failed) && m.queueOther(i, e)
	which := "the one it waits for"
	if o.above {
		which = "the one above"
	}
	switch {
	case held && other:
		return "Send " + which + " as " + at, true
	case held:
		return "Try " + which + " again", false
	case e.State == client.Failed && e.Failure != nil && e.Failure.Cause == client.OtherUser && e.Failure.MadeAs != s.youID:
		return "Send as " + at, true
	case other:
		return "Try all again as " + at, true
	}
	return "Try again", false
}

// rowRows are the menu's rows on an item that is no message, in B7's
// order. What can never be done is left out; what is refused only for now
// stays and says why when chosen (B9).
func (m *Shell) rowRows(it *item) []msgRow {
	var rows []msgRow
	add := func(a action, words, letter string) {
		rows = append(rows, msgRow{act: a, words: words, letter: letter})
	}
	offered := map[action]offer{}
	for _, o := range m.offers() {
		offered[o.act] = o
	}
	can := func(a action) bool {
		o, ok := offered[a]
		return ok && o.gone() == nil
	}
	reading := m.reading()
	o := m.selOut()
	failure := it.local != nil && it.local.kind == store.RowFailure
	if pagingRow(it) && it.local.tracked {
		add(actLoad, "Load them", "")
	}
	switch {
	case o != nil && m.retryRowShown(o):
		words, other := m.retryWords(o)
		rows = append(rows, msgRow{act: actRetry, words: words, other: other})
	case failure && it.local.tracked && !reading:
		add(actRetry, "Try again", "")
	case it.lost != nil && it.lost.line != "":
		// M4.2a9, B1, B2: the first row of a red row's menu.
		words, other := m.tryWords(it.lost)
		rows = append(rows, msgRow{act: actRetry, words: words, other: other})
	}
	if m.selMarkable() {
		add(actMarkRead, "Mark read past them", "")
	}
	if o != nil && (o.edit || m.editWaits(o)) {
		words := "Edit"
		if o.does("e", "edit") == editAgainKey.does {
			words = "Edit again"
		}
		add(actEditPost, words, "e")
	}
	if can(actCopy) {
		add(actCopy, "Copy text", "c")
	}
	post := o != nil && o.e.Save == nil && o.e.React == nil && !isCommandEntry(o.e) && !isThreadEntry(o.e)
	if post && can(actThreadFrom) {
		add(actThreadFrom, "Start a thread", "t")
	}
	if can(actCopyLink) {
		add(actCopyLink, "Copy link to message", "")
	}
	if post && can(actMove) {
		add(actMove, "Move to another room"+m.glyphs().ell, "")
	}
	switch {
	case it.write != nil:
		add(actDelete, "Cancel upload", "d") // M4.2a3, B5
	case o != nil || it.lost != nil:
		add(actDelete, "Discard", "d")
	case reading:
		rows = append(rows, msgRow{act: actRetry, words: "Read the room again", reread: true})
	}
	return rows
}

// chooseRow does what a row of the menu on item it, no message, says,
// checked now (B9, B10): never something else instead.
func (m *Shell) chooseRow(row msgRow, it *item) tea.Cmd {
	gone := func() tea.Cmd { return m.say("no longer possible", stWarn) }
	o := m.selOut()
	switch {
	case row.act == actLoad:
		if !pagingRow(it) {
			return gone()
		}
		return m.loadChosen(it.local)
	case row.act == actRetry && it.lost != nil:
		return m.tryAgain(it.lost) // M4.2a9
	case row.reread && !m.reading():
		return m.say("only in a room not joined", stWarn)
	}
	if _, offered := m.offerOf(row.act); offered == nil {
		if row.act == actRetry && o != nil && (o.e.State == client.Queued || o.e.State == client.Sending || o.e.State == client.Unconfirmed) {
			return m.say(tryingText, stWarn)
		}
		return gone()
	}
	if w := it.write; row.act == actDelete && w != nil {
		// M4.2a3, B5: as d, which says nothing.
		switch {
		case w.cancelled:
			return m.say("already cancelling", stWarn)
		case m.discardHeld():
			return m.say("not cancelled: choose it again", stWarn)
		}
	}
	if row.act == actDelete && (o != nil || it.lost != nil) && m.discardHeld() {
		// B10: as d, which says nothing.
		return m.say("not discarded: choose it again", stWarn)
	}
	cmd, _ := m.do(row.act, row.letter, tea.KeyPressMsg{})
	return cmd
}

// loadChosen is the menu's `Load them` on gap or older row l (B9).
func (m *Shell) loadChosen(l *localRow) tea.Cmd {
	switch {
	case !l.tracked:
		return m.say("not available", stWarn)
	case m.signedOff(m.cur, gaRetryRow):
		return m.sayRefused(notSignedInRefusal(&m.servers[m.cur.srv]))
	case !l.load:
		return m.say("the room's history is unavailable", stWarn)
	case l.page != nil && !l.page.Failed:
		// The pane keeps loading as Enter did.
		m.forget(l)
		m.keepUp(l)
		return m.say("already loading", stPlain)
	case l.kind == store.RowOlder && l.limit:
		return m.say("memory limit reached", stWarn)
	}
	m.loadRow(l)
	return nil
}

// rowTitle names what the menu is of on an item that is no message (B13).
func (m *Shell) rowTitle(it *item) string {
	switch {
	case it.local != nil:
		return "these messages"
	case it.echo != nil:
		return "your command"
	case it.uploadGoes():
		return "your upload" // M4.2a7, B10; M4.2a3, B5
	case it.out == nil || it.out.sent:
		return "your message"
	}
	e := it.out.e
	switch f := e.Failure; {
	case f != nil && f.Cause == client.OtherUser && f.MadeAs != "" && f.MadeAs != m.servers[m.cur.srv].youID:
		return "made as @" + sanitize.Ident(f.MadeAs).String()
	case e.Save != nil && e.Save.Kind == client.SaveDelete:
		return "your deletion"
	case e.Save != nil && e.Save.Kind == client.SaveMove:
		return "your move"
	case e.Save != nil:
		return "your edit"
	case e.React != nil:
		return "your reaction"
	case isCommandEntry(e):
		return "your command"
	case isThreadEntry(e):
		return "your new thread"
	}
	return "your message"
}
