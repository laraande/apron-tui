package ui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// The input (docs/DESIGN.md §8.2, §8.3; slice M2.3a, the M2.3a mockup's
// agreed options): typing, a draft per room in memory only (§4.6), the
// input growing with its text to a third of the pane, Return and Ctrl+J,
// return_key and /set return, and sending through the session's outbox
// (§5.4). Until slice b2 draws the outbox's rows, a message shows when its
// broadcast arrives, the status bar counts what waits, and a failed post
// becomes a note in its room that holds its text (decision 4A).
//
// Each choice of the mockup is in one place here, so that it can change
// with feedback: inputShare (how far the input grows), crlfWindow, the
// texts of notes and notices (failureText, setReturn, command), and the
// status bar's words (unsentText, the hints in view.go).

// draftState is a room's draft while another room is current: its text
// and the cursor, as runes after it.
type draftState struct {
	text []rune
	back int
}

// returnSetting is what /set return chose for this run, if anything.
type returnSetting uint8

const (
	returnFromConfig returnSetting = iota // return_key as config.toml has it
	returnCR                              // /set return cr
	returnLF                              // /set return lf
)

// postRef names a post of server srv's outbox.
type postRef struct {
	srv int
	key uint64
}

const (
	// crlfWindow: a \n this soon after a \r is the same key press, the
	// \r\n some terminals send for Return (docs/DESIGN.md §8.3). Both
	// arrive in one read, microseconds apart; a person cannot press
	// Ctrl+J this soon after Return.
	crlfWindow = 30 * time.Millisecond
	// inputShare: the input grows to a third of the screen's rows
	// without the status bar and the rule (the mockup: 9 rows at 30, 7
	// at 24).
	inputShare = 3
	// maxDraft bounds a draft in runes: a post's frame is at most 256 KiB
	// (P-m8), and a paste may be a whole clipboard.
	maxDraft = proto.MaxFrameSize
)

// returnLF reports whether a \n from the keyboard sends (return_key =
// "lf", or /set return lf), in a terminal without keyboard enhancements.
func (m *Shell) returnLF() bool {
	switch m.returnSet {
	case returnCR:
		return false
	case returnLF:
		return true
	}
	return m.opts.ReturnLF
}

// returnKeyName is return_key's value in effect: "cr" or "lf".
func (m *Shell) returnKeyName() string {
	if m.returnLF() {
		return "lf"
	}
	return "cr"
}

// pos is the cursor's place in the draft, in runes.
func (m *Shell) pos() int { return len(m.draft) - min(max(m.back, 0), len(m.draft)) }

// setPos puts the cursor at rune p of the draft.
func (m *Shell) setPos(p int) { m.back = len(m.draft) - min(max(p, 0), len(m.draft)) }

// cleanTyped is typed or pasted text as the draft holds it (S-M11; the
// widget's part of docs/DESIGN.md §9.1): each of \r\n, \r and \n is one
// \n (V-UX-3), a tab is a space, and other control characters and the
// bidirectional controls (N1, which sanitize.Outgoing removes anyway when
// it is sent) are dropped, so that the draft is drawn as it is measured.
func cleanTyped(s string) string {
	s = strings.ToValidUTF8(s, "�")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case r == '\t':
			return ' '
		case unicode.IsControl(r), sanitize.Outgoing(string(r)) == "":
			return -1
		}
		return r
	}, s)
}

// insert puts typed or pasted text at the cursor; the draft holds at most
// maxDraft runes, and the status bar says when text was left out.
//
// The draft is never changed in place: each edit makes a new array or a
// shorter slice of the old one, so the layout cache can tell drafts apart
// by their first rune's address and their length (inputKey).
func (m *Shell) insert(s string) tea.Cmd {
	add := []rune(cleanTyped(s))
	room := max(maxDraft-len(m.draft), 0)
	cut := len(add) > room
	add = add[:min(len(add), room)]
	if len(add) > 0 {
		p := m.pos()
		d := make([]rune, 0, len(m.draft)+len(add))
		d = append(append(append(d, m.draft[:p]...), add...), m.draft[p:]...)
		m.draft = d
	}
	if cut {
		return m.sayErr(fmt.Sprintf("the input holds at most %d KiB: the rest was left out", maxDraft/1024))
	}
	return nil
}

// bounds are the rune offsets at which the draft's grapheme clusters start,
// and its length: where the cursor may stand.
func (m *Shell) bounds() []int {
	b := []int{0}
	n := 0
	sanitize.Clusters(string(m.draft), func(c string, _ int) bool {
		n += utf8.RuneCountInString(c)
		b = append(b, n)
		return true
	})
	return b
}

// left and right move the cursor one cluster.
func (m *Shell) left() {
	p := m.pos()
	b := m.bounds()
	for i := len(b) - 1; i >= 0; i-- {
		if b[i] < p {
			m.setPos(b[i])
			return
		}
	}
}

func (m *Shell) right() {
	p := m.pos()
	for _, x := range m.bounds() {
		if x > p {
			m.setPos(x)
			return
		}
	}
}

// deleteBack deletes the cluster before the cursor (Backspace, Ctrl+H).
func (m *Shell) deleteBack() {
	p := m.pos()
	if p == 0 {
		return
	}
	end := m.back
	m.left()
	q := m.pos()
	m.draft = append(m.draft[:q:q], m.draft[p:]...)
	m.back = end
}

// lineAt is the start and end (before its \n) of the draft's line that
// holds rune p.
func (m *Shell) lineAt(p int) (int, int) {
	a := p
	for a > 0 && m.draft[a-1] != '\n' {
		a--
	}
	b := p
	for b < len(m.draft) && m.draft[b] != '\n' {
		b++
	}
	return a, b
}

// lineUp and lineDown move the cursor to the same column of the line above
// or below, or to that line's end; on the first or last line nothing
// moves (the mockup's smaller choices: by the draft's lines, not by the
// rows they wrap into).
func (m *Shell) lineUp() {
	a, _ := m.lineAt(m.pos())
	if a == 0 {
		return
	}
	col := m.pos() - a
	pa, pb := m.lineAt(a - 1)
	m.setPos(min(pa+col, pb))
	m.snap()
}

func (m *Shell) lineDown() {
	a, b := m.lineAt(m.pos())
	if b >= len(m.draft) {
		return
	}
	col := m.pos() - a
	na, nb := m.lineAt(b + 1)
	m.setPos(min(na+col, nb))
	m.snap()
}

// snap moves the cursor back to the start of the cluster it is in.
func (m *Shell) snap() {
	p := m.pos()
	at := 0
	for _, x := range m.bounds() {
		if x <= p {
			at = x
		}
	}
	m.setPos(at)
}

// deleteLine is Ctrl+U on a draft: the cursor's line goes, with a line
// break next to it; a draft of one line becomes empty.
func (m *Shell) deleteLine() {
	a, b := m.lineAt(m.pos())
	switch {
	case b < len(m.draft):
		b++ // its \n
	case a > 0:
		a-- // the last line: the \n before it
	}
	m.draft = append(m.draft[:a:a], m.draft[b:]...)
	m.setPos(a)
}

// keyEnter is Return: \r in a terminal without keyboard enhancements, or
// the Return key with them. It sends.
func (m *Shell) keyEnter() tea.Cmd {
	m.lastEnter, m.justCR = m.clock(), true
	if !m.enhanced {
		m.sawCR, m.lfHint = true, false
	}
	return m.sendDraft()
}

// keyNewline is Ctrl+J, Alt+Enter, and Shift+Enter (docs/DESIGN.md §8.3,
// line endings). Ctrl+J without keyboard enhancements is a \n: right after
// a \r it is the same key press, and with return_key = "lf" it sends.
func (m *Shell) keyNewline(k string) tea.Cmd {
	if k == "ctrl+j" && m.afterCR && m.clock().Sub(m.lastEnter) < crlfWindow {
		// The key right before was the \r, just now: a \r\n. Also with
		// keyboard enhancements, where Ctrl+J is an escape sequence and a
		// bare \n can only be a terminal's \r\n (found by the M2.3c hand
		// check in rex).
		return nil
	}
	if k == "ctrl+j" && !m.enhanced {
		if m.returnLF() {
			return m.sendDraft()
		}
		if d := string(m.draft); isCommand(d) && !strings.Contains(d, "\n") {
			// A command is one line, so a \n runs it: otherwise /set
			// return lf could not be run where Return sends a \n (found
			// in the browser check of the mockup).
			return m.sendDraft()
		}
		m.insert("\n")
		if !m.sawCR {
			// The hint (decision 3A): until a \r arrives, or /set return.
			m.lfHint = true
		}
		return nil
	}
	m.insert("\n")
	return nil
}

// isCommand reports whether text is a command: it starts with one /.
func isCommand(text string) bool {
	return strings.HasPrefix(text, "/") && !strings.HasPrefix(text, "//")
}

// sendDraft sends the draft to the current room through the outbox, runs
// it when it is a command, or says why not and keeps it.
func (m *Shell) sendDraft() tea.Cmd {
	text := strings.TrimRight(string(m.draft), "\n")
	if strings.TrimSpace(text) == "" {
		return nil
	}
	if isCommand(text) {
		return m.command(text)
	}
	text = strings.TrimPrefix(text, "/") // "//x" sends "/x"
	i, room := m.cur.srv, m.cur.id
	if m.roomOf(m.cur) == nil {
		room = "" // a server's own row: that server's default room
	}
	if i < 0 || i >= len(m.servers) {
		return m.sayErr("no server to send to: nothing sent")
	}
	s := &m.servers[i]
	if s.session == nil && m.send == nil {
		return m.sayErr(s.name().String() + " is not signed in: nothing sent")
	}
	if room == "" && (s.hasRooms || !s.hasStatusKnown) {
		// A post without room_id goes to the server's one default room:
		// sent only to a server known to lack rooms (§4, the rooms
		// fallback); the design's choice, not a §3.5.1 rule.
		return m.sayErr("no room to send to yet: nothing sent")
	}
	// No mentions until M3's completion; the format is markdown
	// (docs/DESIGN.md §8.6).
	post := client.Post{RoomID: room, Text: sanitize.Outgoing(text), Format: "markdown"}
	var err error
	if m.send != nil {
		_, err = m.send(i, post)
	} else {
		_, err = s.session.Send(post)
	}
	if tl, ok := errors.AsType[*proto.TooLargeError](err); ok {
		// P-m8: not sent; the text stays to be cut.
		return m.sayErr(fmt.Sprintf("too long to send: %d KiB, at most %d KiB", (tl.Size+1023)/1024, proto.MaxFrameSize/1024))
	}
	if err != nil {
		return m.sayErr("not sent: " + err.Error())
	}
	// Enter clears the input at once (docs/DESIGN.md §5.4).
	m.draft, m.back, m.inTop = nil, 0, 0
	return nil
}

// command runs a line that starts with one /. N116: the client runs only
// /set return cr|lf itself; until M3's commands the others are not sent
// (the mockup's decision 6A; §4.1 sends them as a command), and the draft
// stays.
func (m *Shell) command(text string) tea.Cmd {
	f := strings.Fields(text)
	name := f[0]
	if name == "/set" {
		if len(f) == 3 && f[1] == "return" && (f[2] == "cr" || f[2] == "lf") {
			return m.setReturn(f[2])
		}
		return m.say("/set return cr|lf is the one setting for now", stWarn)
	}
	if utf8.RuneCountInString(name) > 24 {
		name = string([]rune(name)[:23]) + m.glyphs().ell
	}
	return m.say(name+" not sent: commands come with M3 (// sends it)", stWarn)
}

// setReturn is /set return cr|lf (docs/DESIGN.md §8.3): until quit, and a
// note in the room that gives the line to keep it.
func (m *Shell) setReturn(v string) tea.Cmd {
	m.draft, m.back, m.inTop = nil, 0, 0
	m.lfHint = false
	text := "Return sends and Ctrl+J makes a new line, until apron-tui quits. To keep it, add to config.toml:\n  return_key = \"cr\""
	m.returnSet = returnCR
	if v == "lf" {
		m.returnSet = returnLF
		text = "Return sends now, until apron-tui quits. To keep it, add to config.toml:\n  return_key = \"lf\""
	}
	if m.roomOf(m.cur) == nil {
		return m.say("return_key = \""+v+"\" until apron-tui quits; add it to config.toml to keep it", stPlain)
	}
	m.addOwn(m.cur, text, false, false)
	return nil
}

// unsent counts the posts not yet confirmed, on every server (the status
// bar's "2 unsent").
func (m *Shell) unsent() int {
	n := 0
	for _, s := range m.servers {
		n += s.unsent
	}
	return n
}

// unsentText is the status bar's count; "" for none.
func (m *Shell) unsentText() string {
	if n := m.unsent(); n > 0 {
		return fmt.Sprint(n) + " unsent"
	}
	return ""
}

// outboxEvent applies server i's outbox. Until slice b2 draws its rows, a
// failed post leaves the outbox at once, so that it does not hold its
// room's queue with no key to act on it, and becomes a note in its room
// that holds its text; when the room's input is empty, the text is back in
// it (the mockup's decision 4A).
func (m *Shell) outboxEvent(i int, ev client.OutboxChanged) tea.Cmd {
	s := &m.servers[i]
	n := 0
	var cmd tea.Cmd
	for _, e := range ev.Entries {
		if e.State != client.Failed {
			n++
			continue
		}
		ref := postRef{i, e.Key}
		if m.gone[ref] {
			continue
		}
		if m.gone == nil {
			m.gone = map[postRef]bool{}
		}
		m.gone[ref] = true
		m.discardPost(i, e.Key)
		if c := m.failed(i, e); c != nil {
			cmd = c
		}
	}
	s.unsent = n
	if m.unsent() == 0 {
		m.quitArmed = false
	}
	return cmd
}

// discardPost takes a post out of server i's outbox.
func (m *Shell) discardPost(i int, key uint64) {
	switch {
	case m.discard != nil:
		m.discard(i, key)
	case m.servers[i].session != nil:
		m.servers[i].session.DiscardSend(key)
	}
}

// failed shows a failed post: a note in its room, and the text back in the
// room's input when that is empty. With no room to show the note in yet,
// the note waits for one of its server's rooms, and the status bar says
// the post failed.
func (m *Shell) failed(i int, e client.OutboxEntry) tea.Cmd {
	ref := roomRef{i, e.Post.RoomID}
	if m.roomOf(ref) == nil {
		ref = roomRef{i, ""}
		if m.cur.srv == i && m.roomOf(m.cur) != nil {
			ref = m.cur
		}
	}
	// S-M11: a failed send returned to the input goes through Block.
	back := cleanTyped(sanitize.Block(e.Post.Text).String())
	if strings.HasPrefix(back, "/") {
		back = "/" + back // it was typed as //x: Enter sends it as a message again
	}
	put := false
	if ref == m.cur || ref.id == "" && m.cur.srv == i {
		if len(m.draft) == 0 {
			m.draft, m.back, put = []rune(back), 0, true
		}
	} else if d := m.drafts[ref]; ref.id != "" && len(d.text) == 0 {
		if m.drafts == nil {
			m.drafts = map[roomRef]draftState{}
		}
		m.drafts[ref], put = draftState{text: []rune(back)}, true
	}
	text, maybe := failureText(e.Failure, !e.Written.IsZero(), m.glyphs().ell)
	why := text
	switch {
	case put && maybe:
		// N4: sending it again takes a new id, which the server cannot
		// deduplicate; the room shows whether it came.
		text += " — the text is back in the input: check the room before sending it again"
	case put:
		text += " — the text is back in the input"
	}
	var b strings.Builder
	b.WriteString(text + ":")
	for l := range strings.SplitSeq(e.Post.Text, "\n") {
		b.WriteString("\n  " + l)
	}
	if ref.id == "" {
		m.pend(pendNote{srv: i, text: b.String()})
		return m.sayErr(m.servers[i].name().String() + ": " + why)
	}
	m.addOwn(ref, b.String(), false, false)
	return nil
}

// failureText says why a post failed, in the note's words, and whether it
// may have been posted after all. written: the post was written at least
// once. The server's message is drawn through sanitize with the note.
func failureText(f *client.Failure, written bool, ell string) (string, bool) {
	if f == nil {
		return "not sent", false
	}
	switch f.Cause {
	case client.TooLarge:
		return "not sent: too large for the server", false
	case client.RateLimited:
		text := "not sent: the server asked to wait three times in a row"
		if f.Err != nil {
			// N113: until b2, the wait is not kept; the note gives it.
			if d, ok := f.Err.RetryAfter(); ok && d > 0 {
				text += "; wait " + waitText(d) + " before sending it again"
			}
		}
		return text, false
	case client.Expired:
		// N4: written, but no answer before the connection dropped, and
		// the next sign-in came too late to send it again safely.
		return "may not have been sent: the connection dropped before the server answered", true
	case client.InvalidReply:
		return "may not have been sent: the server's answer was not understood", true
	case client.OtherUser:
		// N4, N114: a post written under the old user_id with no answer
		// may have been posted; one never written was not.
		lead := "not sent: "
		if written {
			lead = "may not have been sent: "
		}
		if f.SameAccount {
			return lead + "your account's user id changed", written
		}
		return lead + "you are signed in as another user now", written
	}
	if f.Err != nil {
		msg := f.Err.Message
		if r := []rune(msg); len(r) > 200 {
			msg = string(r[:199]) + ell
		}
		if n := f.Err.Name(); n != "" {
			return "not sent: " + msg + " (" + n + ")", false
		}
		return fmt.Sprintf("not sent: %s (error %d)", msg, f.Err.Code), false
	}
	return "not sent", false
}

// swapDraft keeps each room's draft (docs/DESIGN.md §8.2: the draft is per
// room): when the current room changed, the draft goes with the room it
// was typed in, and the new room's comes back. It says whether it did.
func (m *Shell) swapDraft() bool {
	if m.cur == m.draftAt {
		return false
	}
	if m.drafts == nil {
		m.drafts = map[roomRef]draftState{}
	}
	if len(m.draft) > 0 {
		m.drafts[m.draftAt] = draftState{m.draft, m.back}
	} else {
		delete(m.drafts, m.draftAt)
	}
	d := m.drafts[m.cur]
	delete(m.drafts, m.cur)
	m.draft, m.back, m.inTop, m.draftAt = d.text, d.back, 0, m.cur
	return true
}

// inputRow is one row of the input: the text of a line of the draft, or
// of the part of a line that wraps, whether it starts the draft, and the
// rune of the draft it starts at.
type inputRow struct {
	text  string
	first bool
	off   int
}

// inputLayout wraps the draft into rows of at most w cells, and gives the
// cursor's row and column. A line break starts a row; a cursor at the end
// of a full row is at the start of the next one.
func inputLayout(draft []rune, pos, w int) (rows []inputRow, cr, cc int) {
	w = max(w, 1)
	off := 0
	for l := range strings.SplitSeq(string(draft), "\n") {
		row, rw, start := strings.Builder{}, 0, off
		put := func() {
			rows = append(rows, inputRow{text: row.String(), first: len(rows) == 0, off: start})
			row.Reset()
			rw, start = 0, off
		}
		sanitize.Clusters(l, func(c string, cw int) bool {
			if rw+cw > w && rw > 0 {
				put()
			}
			// In a cluster, the cursor shows where it starts: an insert
			// can join clusters, such as a ZWJ before an emoji.
			if n := utf8.RuneCountInString(c); off <= pos && pos < off+n {
				cr, cc = len(rows), rw
			}
			row.WriteString(c)
			rw += cw
			off += utf8.RuneCountInString(c)
			return true
		})
		if off == pos {
			cr, cc = len(rows), rw
			if rw >= w {
				put()
				cr, cc = len(rows), 0
			}
		}
		put()
		off++ // the \n
	}
	return rows, cr, cc
}

// inputMax is the most rows the input takes at terminal height h.
func inputMax(h int) int { return max(1, (h-2)/inputShare) }

// inputShape is the input's rows at terminal width w and height h, the
// cursor's row and column among them, and the first row in view.
func (m *Shell) inputShape(w, h int) (rows []inputRow, cr, cc, top int) {
	pw := sanitize.Line(m.glyphs().prompt).Width()
	d, back, _, _ := m.inputText()
	k := inputKey{first(d), len(d), back, w - pw}
	if m.inCache.key != k {
		rows, cr, cc := inputLayout(d, len(d)-min(max(back, 0), len(d)), w-pw)
		m.inCache = inputCache{key: k, draft: d, rows: rows, cr: cr, cc: cc}
	}
	rows, cr, cc = m.inCache.rows, m.inCache.cr, m.inCache.cc
	n := min(len(rows), inputMax(h))
	top = min(max(m.inTop, cr-n+1), cr)
	top = min(max(top, 0), len(rows)-n)
	return rows, cr, cc, top
}

// inputHeight is how many rows the input takes now. It is asked for on
// every update (the sidebar's window, the pane's size), so a draft that
// fits on one row is not laid out, and a longer one's layout is cached
// (inputShape; TestSettleRoomsDrawsNothing, TestInputHeightNotStale).
func (m *Shell) inputHeight() int {
	d, _, _, _ := m.inputText()
	if m.welcome || m.width <= 0 || len(d) == 0 {
		return 1
	}
	// The prompt takes two cells, in both glyph sets; a rune at most two.
	if 2*len(d) < m.width-2 && !slices.Contains(d, '\n') {
		return 1
	}
	rows, _, _, _ := m.inputShape(m.width, m.height)
	return min(len(rows), inputMax(m.height))
}

// inputKey is what the input was laid out for. The draft is never changed
// in place (insert), so its first rune's address and its length name its
// text; the cache holds the draft, so that address is not reused.
type inputKey struct {
	draft          *rune
	runes, back, w int
}

// inputCache is the input's layout as last made: the height, the
// settling and the view each ask for it on every update, and a draft can
// hold maxDraft runes.
type inputCache struct {
	key    inputKey
	draft  []rune
	rows   []inputRow
	cr, cc int
}

// first is the address of d's first rune; nil when d is empty.
func first(d []rune) *rune {
	if len(d) == 0 {
		return nil
	}
	return &d[0]
}

// bodyHeight is the rows above the rule: the sidebar's and, with it, the
// pane's; less the question's row while one is open (paste.go).
func (m *Shell) bodyHeight() int { return m.height - 2 - m.inputHeight() - m.askRows() }

// askRows is the rows the open question takes over the input: one
// (decision 1A of the M2.3c mockup), or none.
func (m *Shell) askRows() int {
	if m.confirm != nil && m.top() == modeConfirm {
		return 1
	}
	return 0
}

// settleInput keeps the input's first row in view where the last update
// left the cursor.
func (m *Shell) settleInput() {
	if m.width <= 0 || m.welcome {
		return
	}
	_, _, _, top := m.inputShape(m.width, m.height)
	m.inTop = top
}

// inputLines draws the input's rows: the prompt on the first, the others
// under its text (decision 1A); and the cursor's place.
func (m *Shell) inputLines(w, h int) ([]line, int, int) {
	g := m.glyphs()
	pst := stFaint
	if m.top() == modeInput {
		pst = stBold
	}
	pw := sanitize.Line(g.prompt).Width()
	rows, cr, cc, top := m.inputShape(w, h)
	_, _, from, to := m.inputText()
	n := min(len(rows), inputMax(h))
	var out []line
	for _, r := range rows[top : top+n] {
		p := glyph(strings.Repeat(" ", pw), stPlain)
		if r.first {
			p = glyph(g.prompt, pst)
		}
		out = append(out, append(line{p}, dimRange(r, from, to)...).fit(w))
	}
	return out, pw + cc, cr - top
}

// dimRange draws row r with the runes from..to of the input faint: a paste
// that waits for the question's answer (paste.go). Without one, from and to
// are 0 and the row is plain.
func dimRange(r inputRow, from, to int) line {
	rs := []rune(r.text)
	a := min(max(from-r.off, 0), len(rs))
	b := min(max(to-r.off, 0), len(rs))
	var l line
	for _, part := range []struct {
		s  string
		st style
	}{{string(rs[:a]), stPlain}, {string(rs[a:b]), stFaint}, {string(rs[b:]), stPlain}} {
		if part.s != "" {
			l = append(l, sp(sanitize.Line(part.s), part.st))
		}
	}
	return l
}

// inputMore is what the rule above the input says of the rows out of view
// (decision 2A): "↑ 5 more · ↓ 2 more"; "" when all show.
func (m *Shell) inputMore(w, h int) string {
	rows, _, _, top := m.inputShape(w, h)
	n := min(len(rows), inputMax(h))
	above, below := top, len(rows)-top-n
	g := m.glyphs()
	var parts []string
	if above > 0 {
		parts = append(parts, g.up+fmt.Sprint(above)+" more")
	}
	if below > 0 {
		parts = append(parts, g.down+fmt.Sprint(below)+" more")
	}
	if len(parts) == 0 {
		return ""
	}
	return " " + strings.Join(parts, g.sep) + " "
}
