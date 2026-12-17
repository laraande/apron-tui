package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
)

// The server commands' rows (docs/DESIGN.md §5.4, §8.7; slice M3.1b2, B2,
// B3, B5, B6, B9, B10): a command waits in the outbox with a row like a
// post's (outbox.go); on its result the row becomes a dim echo of the line
// in its room, and an error result goes on the echo's last line. A command
// with no room has no row and no echo: the status bar says what happens
// to it.

// helpKeysLine is the local line that follows /help's answer (B10).
const helpKeysLine = "apron-tui keys: /keys (or Esc, then ?)"

// cmdNote is where a command's echo goes: the key it sorts at, taken when
// the command was queued (B5): after the newest message the room had, or
// at the client's time when that is later, as a notice's (itemKey); none
// for a command with no room (B9). unsaved: the input history did not
// save its line (no user_id known yet).
type cmdNote struct {
	key     itemKey
	unsaved bool
	name    bool // a name write's (slice M3.1b3)
}

// echoNote is a command that ended, as its room shows it: in memory only,
// gone after a restart (B5).
type echoNote struct {
	key  itemKey
	at   time.Time
	text string // the line as typed, every line of it
	err  string // the error's message, sanitized and cut; "" for none
}

// noteCommand remembers where command key of server i, sent for c, puts
// its echo, and whether the history saved its line.
func (m *Shell) noteCommand(i int, key uint64, c client.Command, saved bool) {
	s := &m.servers[i]
	if s.cmds == nil {
		s.cmds = map[uint64]cmdNote{}
	}
	n := cmdNote{unsaved: !saved}
	if c.RoomID != "" { // B9: no echo without a room
		m.seq++
		n.key = itemKey{m.noticeAfter(m.paneOf(m.postRoom(i, c.RoomID))), m.seq, 0}
	}
	s.cmds[key] = n
}

// noticeAfter is the key id a notice made now gets in p's room: after the
// newest message it has, or the client's time when that is later.
func (m *Shell) noticeAfter(p *paneData) store.LogID {
	after := store.LogID(m.clock().UnixMilli())
	if p.view != nil {
		for _, r := range p.view.Rows {
			if r.Kind == store.RowMessage {
				after = max(after, r.Msg.ID)
			}
		}
	}
	return after
}

// errWords are an error's message as drawn: sanitized and cut (S-M11); a
// server that sent none gets the error's name or number.
func (m *Shell) errWords(e *proto.Error) string {
	if msg := m.serverText(e.Message); msg != "" {
		return msg
	}
	if n := e.Name(); n != "" {
		return n
	}
	return fmt.Sprintf("error %d", e.Code)
}

// commandDone applies the end of command d of server i: its echo in its
// room, or for a command with no room the status bar (B5, B6, B9, B10).
func (m *Shell) commandDone(i int, d client.CommandDone) tea.Cmd {
	s := &m.servers[i]
	note, known := s.cmds[d.Key]
	delete(s.cmds, d.Key)
	words := ""
	if d.Err != nil {
		words = m.errWords(d.Err)
	}
	ref := m.postRoom(i, d.Command.RoomID)
	if d.Command.RoomID == "" || m.roomOf(ref) == nil {
		// B9: it has no row and no echo.
		text := m.glyphs().prompt + m.oneLine(d.Command.Text)
		if d.Err != nil {
			return m.say(text+m.glyphs().dash+words, stWarn)
		}
		return m.say(text, stPlain)
	}
	p := m.paneOf(ref)
	if !known {
		m.seq++
		note = cmdNote{key: itemKey{m.noticeAfter(p), m.seq, 0}}
	}
	p.echoes = append(p.echoes, echoNote{key: note.key, at: m.clock(), text: d.Command.Text, err: words})
	if len(p.echoes) > maxNotices {
		p.echoes = p.echoes[1:]
	}
	p.dirty = true
	if d.Err != nil && ref == m.cur && len(m.draft) == 0 {
		// B6, UX-10: with the input empty the line goes back into it; a
		// draft there is left as it is. S-M11: through Block and cleanTyped.
		m.draft, m.back, m.inTop = []rune(cleanTyped(sanitize.Block(d.Command.Text).String())), 0, 0
	}
	if strings.TrimSpace(d.Command.Text) == "/help" {
		// B10: after the answer, or the error, the way to the keys' help.
		m.addOwn(ref, helpKeysLine, false, false)
	}
	return nil
}

// commandsFailed says, for each command with no room, and each name write
// (slice M3.1b3, B1), in server i's outbox that failed since prev, the
// outbox before this event (M3.1b2's B3 kinds), its
// words in the status bar, and discards it, out of the outbox too, so it
// no longer counts as unsent: it has no row to act on, and would hold its
// queue (B9).
func (m *Shell) commandsFailed(i int, prev []client.OutboxEntry) []tea.Cmd {
	var cmds []tea.Cmd
	s := &m.servers[i]
	for _, e := range slices.Clone(s.outbox) {
		if !(isNickEntry(e) || isCommandEntry(e) && e.Command.RoomID == "") || e.State != client.Failed {
			continue
		}
		if slices.ContainsFunc(prev, func(o client.OutboxEntry) bool { return o.Key == e.Key && o.State == client.Failed }) {
			continue // said already
		}
		words := strings.TrimPrefix(m.failWords(e), "failed: ")
		if !s.cmds[e.Key].unsaved {
			words += "; it is in the input history"
		}
		if _, ok := m.discardPost(i, e.Key); ok {
			m.dropOut(i, e.Key)
		}
		delete(s.cmds, e.Key)
		line := e.Command.Text
		if isNickEntry(e) {
			line = "/nick " + e.Name // B1
		}
		cmds = append(cmds, m.say(m.oneLine(line)+" failed: "+words, stWarn))
	}
	return cmds
}

// echoLines draws an echo (B5, B6) at width w: the prompt's glyph and the
// line, dim, every line of the command; an error follows the last line.
func (m *Shell) echoLines(it *item, w int) []line {
	e := it.echo
	prompt := m.glyphs().prompt
	pad := strings.Repeat(" ", sanitize.Line(prompt).Width())
	src := strings.Split(e.text, "\n")
	var out []line
	for j, t := range src {
		lead := pad
		if j == 0 {
			lead = prompt
		}
		l := line{glyph(lead, stFaint), sp(sanitize.Line(t), stFaint)}
		if j == len(src)-1 && e.err != "" {
			l = append(l, glyph(m.glyphs().dash, stFaint), glyph(e.err, stWarn))
		}
		out = append(out, l.split(w)...)
	}
	return out
}
