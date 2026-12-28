package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/notify"
	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
)

// Copy the selected row's text (docs/DESIGN.md §8.6, §9.3 "Copying"; slice
// M3.10a1, brief docs/briefs/M3.10a1.md): `y` in selection mode writes the
// client's own OSC 52 (notify.Sequence). More than one line asks first in
// the status bar (B7), and more than notify.MaxCopy bytes is refused (B9).
// The client can't see whether the terminal took it, so it says to press
// v, where `v` opens on the row.

// copyKey is `y` on the selected row. It does nothing with no row selected
// and on a gap, earlier-messages or failure row (B8). It sends the server
// nothing, and works in every connection state (B10).
func (m *Shell) copyKey() tea.Cmd {
	it := m.selItem()
	if it == nil || it.local != nil {
		return nil
	}
	if it.message() && it.row.Msg.Deleted {
		return m.say("can't copy a deleted message", stWarn)
	}
	text := m.copyText(it)
	if text == "" {
		return m.say("no text to copy", stWarn)
	}
	viewable := it.viewable()
	if len(text) > notify.MaxCopy {
		why := "too large to copy"
		if viewable {
			why += "; press v"
			if m.opensPicture() {
				why += ", then p" // M3.12e1, B17
			}
		}
		return m.say(why, stWarn)
	}
	// A row of yours keeps U+2028 and U+2029, which the pane draws as line
	// breaks.
	n := 1 + strings.Count(text, "\n") + strings.Count(text, "\u2028") + strings.Count(text, "\u2029")
	if n == 1 {
		return m.copyNow(text, viewable)
	}
	// B7: the text as it is now, whatever becomes of the row, the room or
	// the connection while it asks. The note names `v` only while it still
	// opens on the message (B9). A quick yy doesn't answer it (settle).
	ref, key := m.cur, it.key
	m.ask(&confirmState{
		question: fmt.Sprintf("copy %d lines? y/N", n),
		anyNo:    true,
		settle:   true,
		yes: func() tea.Cmd {
			now := m.selItem()
			return m.copyNow(text, viewable && m.cur == ref && now != nil && now.key == key &&
				!(now.message() && now.row.Msg.Deleted))
		},
		no: func() tea.Cmd { return m.say("not copied", stPlain) },
	})
	return nil
}

// copyNow writes text to the clipboard and says so, in fewer words where the
// status bar has no room for the whole note (B9).
func (m *Shell) copyNow(text string, viewable bool) tea.Cmd {
	seq, err := notify.Sequence(text)
	if err != nil {
		return m.say("too large to copy", stWarn) // copyKey checked it
	}
	if !viewable {
		return tea.Batch(tea.Raw(seq), m.say("copied", stPlain))
	}
	start := "copied" + m.glyphs().dash
	long, short := "if nothing was copied, press v", "no paste? press v"
	if m.opensPicture() {
		// M3.12e1, B17: with the picture open, v shows that first.
		long, short = "if nothing was copied, press v, then p", "no paste? v, then p"
	}
	said := m.say(start+long, stPlain)
	m.notice.short = sanitize.Line(start + short)
	return tea.Batch(tea.Raw(seq), said)
}

// linkKey is `L` (slice M3.10b, brief docs/briefs/M3.10b.md): it copies an
// Apron link (A.4) to the room or thread under the sidebar cursor, or to
// the server on a heading (B3), and in selection mode to the selected
// message (B1, B2). It sends the server nothing, and works in every
// connection state (B4). It does nothing in any other mode, and on a row
// that is no message's and no row of yours.
func (m *Shell) linkKey() tea.Cmd {
	switch m.top() {
	case modeRooms:
		i := m.cursor.srv
		if i < 0 || i >= len(m.servers) {
			return nil
		}
		s := &m.servers[i]
		if m.cursorHead {
			return m.copyApron(s.addr, "", "", s.name().String())
		}
		row, ok := m.rowOfRef(m.cursor)
		if !ok {
			return nil
		}
		return m.copyApron(s.addr, m.cursor.id, "", m.fullName(row).String())
	case modeSelection:
	default:
		return nil
	}
	it := m.selItem()
	i := m.cur.srv
	if it == nil || it.local != nil || i < 0 || i >= len(m.servers) {
		return nil
	}
	var id store.LogID
	room := m.cur.id
	// The message of a row of yours at the bottom is not in the pane in
	// view: it moved, its room left the sidebar (postRoom), or a sent one is
	// not there yet. The link names its own room (A.4).
	switch {
	case it.out != nil && it.out.sent:
		room = it.out.room
	case it.out != nil && !it.out.under:
		room = m.messageRoom(i, it.out.e)
	}
	switch {
	case it.echo != nil || it.out != nil && !it.out.sent && isCommandEntry(it.out.e):
		return m.say("a command has no link", stWarn)
	case it.out != nil && it.out.sent:
		id = it.out.id
	case it.out != nil && aboutID(it.out.e) != 0:
		id = aboutID(it.out.e)
	case it.out != nil:
		return m.say("not sent yet: no link", stWarn)
	case it.notice:
		return m.say("a notice has no link", stWarn)
	default:
		id = it.key.id
	}
	return m.copyApron(m.servers[i].addr, room, id.String(), "this message")
}

// copyApron writes the link to what, its server at addr, to the clipboard
// and says so; where the address's query was left out (N125), in the
// warning color and in fewer words where the bar has no room.
func (m *Shell) copyApron(addr, room, message, what string) tea.Cmd {
	link, dropped := writeApron(addr, room, message)
	seq, err := notify.Sequence(link)
	if err != nil {
		return m.say("too large to copy", stWarn)
	}
	if !dropped {
		return tea.Batch(tea.Raw(seq), m.say("copied a link to "+what, stPlain))
	}
	without := ", without the address's ?" + m.glyphs().ell
	said := m.say("copied a link to "+what+without, stWarn)
	m.notice.short = sanitize.Line("copied" + without)
	return tea.Batch(tea.Raw(seq), said)
}

// copyText is what `y` copies of item it, "" for nothing: a message's or
// notice's text as drawn (B1 to B5), or what a row of yours keeps, as you
// typed it (B6).
func (m *Shell) copyText(it *item) string {
	switch {
	case it.echo != nil:
		return it.echo.text // the line as typed
	case it.out == nil:
		return m.copyDrawn(it)
	case it.out.sent:
		text, _ := bodyText(it.m.Body)
		return typedPost(text)
	}
	e := it.out.e
	switch {
	case e.React != nil:
		return "" // B8
	case e.Save != nil && e.Save.Kind == client.SaveEdit:
		return e.Save.Text
	case e.Save != nil:
		// B8: a delete's or a move's row under its message has no text of
		// its own; at the room's bottom it draws the message's (B7 of
		// M3.5a3).
		if it.under() {
			return ""
		}
		return m.copyDrawn(it)
	case isCommandEntry(e):
		return e.Command.Text
	}
	return typedPost(e.Post.Text)
}

// copyDrawn is the text of it's message as drawn (render.CopyText).
func (m *Shell) copyDrawn(it *item) string {
	return render.CopyText(m.renderMessage(m.panes[m.cur], it), render.Options{ASCII: m.opts.ASCII})
}

// typedPost is a post's text as it was typed: with the second / of one
// typed as //x put back, so that Enter sends it as a message again. `y`
// and `e` (editRow, saveToDraft) share it.
func typedPost(text string) string {
	if strings.HasPrefix(text, "/") {
		return "/" + text
	}
	return text
}
