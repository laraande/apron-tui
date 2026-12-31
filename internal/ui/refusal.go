package ui

// The box of a refusal (fix-refused-actions-end; docs/mockups/
// refusal-notice.html). A move, deletion or reaction that failed with
// nothing left to do, and a room write the server refused, hold nothing:
// each is said once, in a box above the rule, until Enter, Esc or a tap
// closes it. Refusals are held in memory only and are no unsent work.

import (
	"fmt"
	"strings"
	"time"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// refusalNote is one refusal, its words as they were when it came.
type refusalNote struct {
	id uint64
	// title is in the box's top edge (`not moved to #ops`); second is the
	// message or the line it was about, "" for none; reason is why.
	title, second, reason sanitize.Safe
}

// refusalBox are the refusals not acknowledged yet, oldest first.
type refusalBox struct {
	list   []refusalNote
	ids    uint64
	closed int // closed since the box last went
	// enter is menuEnter where that Enter was the box's: Ctrl+J without
	// keyboard enhancements is then another one, whatever return_key says.
	enter time.Time
	// shown: the box, or its status-bar form, was on screen at the end of
	// the last update, since since.
	shown bool
	since time.Time
}

const (
	refusalWidth   = 72 // the box's most cells
	refusalReasons = 4  // the reason's most rows
)

// refuse adds a refusal.
func (m *Shell) refuse(title, second, reason string) {
	r := &m.refusals
	r.ids++
	r.list = append(r.list, refusalNote{id: r.ids, title: sanitize.Line(title), second: sanitize.Line(second), reason: sanitize.Line(reason)})
}

// boxDrawn reports a refusal that is on screen, the completion list over
// it or not: nothing else is open.
func (m *Shell) boxDrawn() bool {
	if len(m.refusals.list) == 0 || m.welcome || m.width < minWidth || m.height < minHeight || m.menuOpen() {
		return false
	}
	switch m.top() {
	case modeInput, modeSelection, modeRooms:
		return true
	}
	return false
}

// boxShows reports a refusal that has its keys: on screen, no completion
// list over it.
func (m *Shell) boxShows() bool { return m.boxDrawn() && !m.compShown() }

// boxInBar reports a refusal shown in the status bar, the pane having no
// rows for its box.
func (m *Shell) boxInBar() bool {
	if !m.boxShows() {
		return false
	}
	_, n := m.paneRoom()
	return m.noteRows(n) == nil
}

// syncBox notes when the box came to show: its keys wait settleTime from
// then.
func (m *Shell) syncBox() {
	r := &m.refusals
	shows := m.boxShows()
	if shows && !r.shown {
		r.since = m.clock()
	}
	r.shown = shows
}

// closeBox closes the oldest refusal.
func (m *Shell) closeBox() {
	r := &m.refusals
	if len(r.list) == 0 {
		return
	}
	r.list, r.closed = r.list[1:], r.closed+1
	if len(r.list) == 0 {
		r.list, r.closed = nil, 0
	}
	// The next one comes to show anew.
	r.shown, r.since = false, m.clock()
}

// boxEarly reports that the box came to show too short a time ago for an
// Enter, Esc or tap to be meant for it.
func (m *Shell) boxEarly() bool { return m.within(m.refusals.since, settleTime) }

// boxTakes reports that k is a key of the refusal on screen: Enter or Esc.
func (m *Shell) boxTakes(k string) bool {
	return (k == "enter" || k == "ctrl+j" && !m.enhanced || k == "esc") && m.boxShows()
}

// boxKey is k while a refusal has its keys: handled reports Enter or Esc,
// which close it, or too early do nothing. Another Enter within enterAgain
// of one does nothing either (menuEnter): a held key neither sends the
// draft nor closes a box unread.
func (m *Shell) boxKey(k string) (handled bool) {
	if !m.boxTakes(k) {
		return false
	}
	if k != "esc" {
		m.boxEnter()
	}
	if !m.boxEarly() {
		m.closeBox()
	}
	return true
}

// boxEnter notes an Enter that was the box's.
func (m *Shell) boxEnter() {
	m.menuEnter = m.clock()
	m.refusals.enter = m.menuEnter
}

// enterAfterBox reports that k is an Enter of the kinds the box takes, and
// that menuEnter is an Enter that was the box's.
func (m *Shell) enterAfterBox(k string) bool {
	return (k == "enter" || k == "ctrl+j" && !m.enhanced) && m.menuEnter.Equal(m.refusals.enter)
}

// boxCount is `1 of 2` when more than one refusal came since the box last
// went, else "".
func (m *Shell) boxCount() string {
	r := &m.refusals
	if r.closed+len(r.list) < 2 {
		return ""
	}
	return fmt.Sprintf("%d of %d", r.closed+1, r.closed+len(r.list))
}

// noteRows are the rows inside the oldest refusal's box in a pane of n
// rows, nil where the box does not fit and the status bar says it. The
// pane keeps two rows while the box can shrink, and one always: the box
// gives up the reason's rows down to one, then the second row.
func (m *Shell) noteRows(n int) []line {
	if len(m.refusals.list) == 0 || m.compact() {
		return nil
	}
	w, _ := m.paneRoom()
	note := m.refusals.list[0]
	second, reason := refusalRows(note, n, min(w, refusalWidth)-4, m.glyphs().ell)
	if reason == nil {
		return nil
	}
	var rows []line
	if second.Width() > 0 {
		rows = append(rows, line{sp(second, stFaint)})
	}
	for _, r := range reason {
		rows = append(rows, line{sp(r, stPlain)})
	}
	return rows
}

// refusalRows are note's rows at most w wide in a pane of n rows: the
// second row, cut to one, and the reason's, at most refusalReasons, the
// last ending in ell where text was left out. reason is nil where even
// one row and the borders leave the pane none.
func refusalRows(note refusalNote, n, w int, ell string) (second sanitize.Safe, reason []sanitize.Safe) {
	if w < 1 {
		return sanitize.Safe{}, nil
	}
	second = cutCells(note.second, w, ell)
	all := wrapWords(note.reason.String(), w)
	k := min(len(all), refusalReasons)
	// The borders and the pane's two rows.
	room := n - 2 - 2
	if second.Width() > 0 {
		room--
	}
	k = max(min(k, room), 1)
	height := 2 + k + b2i(second.Width() > 0)
	if n-height < 2 && second.Width() > 0 {
		second, height = sanitize.Safe{}, height-1
	}
	if n-height < 1 {
		return sanitize.Safe{}, nil
	}
	for _, s := range all[:min(k, len(all))] {
		reason = append(reason, sanitize.Line(s))
	}
	if len(reason) == 0 {
		reason = []sanitize.Safe{{}}
	}
	if k < len(all) {
		last := &reason[k-1]
		*last = sanitize.Line(cutCells(*last, w-sanitize.StringWidth(ell), "").String() + ell)
	}
	return second, reason
}

// boxAt is where the box of rows goes: across the pane, right above the
// rule.
func (m *Shell) boxAt(rows int) box {
	w, _ := m.paneRoom()
	x := 0
	if side := sidebarWidth(m.width); side > 0 {
		x = side + 2
	}
	return box{x: x, y: m.bodyHeight() - rows - 2, bw: min(w, refusalWidth), bh: rows + 2}
}

// boxHeight is the rows the box takes from a pane of n rows.
func (m *Shell) boxHeight(n int) int {
	if !m.boxDrawn() {
		return 0
	}
	return m.boxNeeds(n)
}

// boxNeeds is the rows the oldest refusal's box needs of a pane of n rows,
// on screen or not.
func (m *Shell) boxNeeds(n int) int {
	if rows := m.noteRows(n); rows != nil {
		return len(rows) + 2
	}
	return 0
}

// overlayRefusal draws the oldest refusal's box.
func (m *Shell) overlayRefusal(out []line, w int) {
	_, n := m.paneRoom()
	rows := m.noteRows(n)
	if rows == nil {
		return
	}
	g := m.glyphs()
	b := m.boxAt(len(rows))
	right := " Enter ok "
	if c := m.boxCount(); c != "" {
		right = " " + c + g.sep + "Enter ok "
	}
	cw := b.bw - 4
	for i := range rows {
		rows[i] = rows[i].fit(cw)
	}
	title := cutCells(m.refusals.list[0].title, max(b.bw-6-sanitize.StringWidth(right), 0), g.ell)
	m.drawBox(out, w, b, boxFrame{st: stPlain, pad: " ", title: " " + title.String() + " ", warn: true, right: right}, rows)
}

// refusalStatus is the status bar where the pane has no rows for the box:
// the title and `Enter ok`, with `1 of 2` where the bar is wide enough.
func (m *Shell) refusalStatus(w int, badge seg) line {
	title := m.refusals.list[0].title
	keys := []string{"Enter ok"}
	if c := m.boxCount(); c != "" {
		keys = []string{c + m.glyphs().sep + "Enter ok", "Enter ok"}
	}
	head := line{badge, glyph(" ", stPlain)}
	right := keys[len(keys)-1]
	for _, k := range keys {
		if head.width()+title.Width()+2+sanitize.StringWidth(k) <= w {
			right = k
			break
		}
	}
	title = cutCells(title, max(w-head.width()-2-sanitize.StringWidth(right), 0), m.glyphs().ell)
	l := append(head, sp(title, stWarn))
	gap := max(w-l.width()-sanitize.StringWidth(right), 1)
	return append(l, glyph(strings.Repeat(" ", gap), stPlain), glyph(right, stWarn)).fit(w)
}

// endWaiting takes note's waiting words (`joining #lab…`) off the bar: the
// write they wait for was refused.
func (m *Shell) endWaiting(note cmdNote) {
	if note.bar != nil && m.notice == note.bar {
		m.notice = nil
	}
}

// refusedAction is the refusal of action e of server i, which ended: a
// move, a deletion or a reaction. All it says is taken now.
func (m *Shell) refusedAction(i int, e client.OutboxEntry) {
	var title string
	switch {
	case e.React != nil:
		verb, emoji := " not added", ""
		switch {
		case len(e.React.Adds) > 0:
			emoji = e.React.Adds[0]
		case len(e.React.Removes) > 0:
			verb, emoji = " not removed", e.React.Removes[0]
		}
		title = cutCells(sanitize.Line(emoji), reactKeyCells, m.glyphs().ell).String() + verb
	case e.Save == nil:
		return
	case e.Save.Kind == client.SaveMove:
		title = "not moved to " + m.moveName(i, e)
	default:
		title = "not deleted"
	}
	m.refuse(title, m.refusedMessage(i, e), m.refusedReason(i, e))
}

// refusedMessage names the message action e was about: its author, room
// and first line, as far as they are known.
func (m *Shell) refusedMessage(i int, e client.OutboxEntry) string {
	s := &m.servers[i]
	room := m.messageRoom(i, e)
	ref := m.postRoom(i, room)
	in := " in " + m.joinedName(i, room).String()
	msg := m.heldMessage(ref, aboutID(e))
	if msg == nil {
		if base, ok := s.saveBases[e.Key]; ok {
			msg = &base
		}
	}
	var pm proto.Message
	if msg == nil || proto.Unmarshal(msg.Raw, &pm) != nil || pm.From == nil {
		return "a message" + in
	}
	who := "your message"
	if pm.From.UserID != m.youIn(ref) {
		who = m.paneOf(ref).author(pm.From).String()
	}
	if pm.Body == nil {
		return who + in
	}
	text, _ := pm.Body.Text.Get()
	for l := range strings.SplitSeq(text, "\n") {
		if t := strings.TrimSpace(sanitize.Line(l).String()); t != "" {
			open, shut := "“", "”"
			if m.glyphs().ell != "…" {
				open, shut = `"`, `"`
			}
			return who + in + ": " + open + m.cutText(t) + shut
		}
	}
	if embeds, _ := pm.Body.Embeds.Get(); len(embeds) > 0 {
		return who + in + ": a file"
	}
	return who + in
}

// refusedReason is why action e of server i failed: the server's words
// after its name, or the client's own.
func (m *Shell) refusedReason(i int, e client.OutboxEntry) string {
	f := e.Failure
	if f == nil {
		return ""
	}
	switch f.Cause {
	case client.Rejected, client.TooLarge:
		if f.Err != nil && f.Err.Code != 0 {
			return m.serverSaid(i, f.Err)
		}
	case client.RateLimited:
		return rateLimitedWords
	case client.Changed:
		return "deleted meanwhile"
	case client.JoinRefused:
		why := m.joinWhy(f.Err)
		if f.Err != nil && f.Err.Code == proto.CodeRetryAfter {
			why = rateLimitedWords
		}
		return "could not join " + m.joinedName(i, entryRoom(e)).String() + ": " + why
	}
	// An action that ended did not run: another user's needs no doubt.
	words := strings.TrimPrefix(m.failWords(e), "failed: ")
	return strings.TrimPrefix(words, "may not have been sent: ")
}

// rateLimitedWords end a write after the third retry_after.
const rateLimitedWords = "rate limited three times in a row"

// serverSaid is server i's error as a refusal gives it: `<server>: <its
// message>`, or the code where it sent none. A retry_after says
// rateLimitedWords: it ends a write at the third, and a /join with the write
// whose join it was. A late first one can also end a room write that stalled
// and was retried (N146); it says the same.
func (m *Shell) serverSaid(i int, err *proto.Error) string {
	if err.Code == proto.CodeRetryAfter {
		return rateLimitedWords
	}
	words := m.serverText(err.Message)
	if words == "" {
		if n := err.Name(); n != "" {
			words = "(" + n + ")"
		} else {
			words = fmt.Sprintf("(error %d)", err.Code)
		}
	}
	return m.servers[i].name().String() + ": " + words
}
