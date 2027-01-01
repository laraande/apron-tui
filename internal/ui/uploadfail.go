package ui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/safeget"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
)

// The failed upload's row (docs/DESIGN.md §8.7, "Sending a file", steps 6 and
// 7; slice M4.2a7, docs/briefs/M4.2a7.md): a write of a file that fails
// leaves a red row that says why until `d`, or the post of its `Try again`
// (M4.2a9, uploadtry.go), where its progress row was. The rows live apart from
// server.uploads, which a new session empties (B15), and have no limit: each
// one took a `y` (B16).

// maxNameCells is the most cells of a file's or a room's name in a row (B2).
const maxNameCells = 64

// failedUpload is a write that failed, as its row shows it. It does not
// change once made.
type failedUpload struct {
	srv int
	key uint64
	// place is the file's in its message (M4.2b3, B6).
	place  int
	roomID string
	msg    store.LogID // the message of the file; 0 for none
	at     time.Time
	// name is the file's, for the words that say it came after all (M4.2a8).
	// nameless: name is uploadName's stand-in.
	name     sanitize.Safe
	nameless bool
	// What `Try again` needs (M4.2a9, uploadtry.go): line is the typed
	// /upload line, "" for a row without one, which has no try; reply the
	// reply its message carries; user whom the file was sent as; room the
	// name at the yes, "" without a room; maybe says that the server may
	// have the file (B6).
	line  string
	reply *replyDraft
	user  string
	room  sanitize.Safe
	maybe bool
	// here are the row's words in the pane of the room it was sent to, and
	// elsewhere those of another pane, which name it (B2).
	here, elsewhere sanitize.Safe
}

// words are what the row says in ref's pane.
func (f *failedUpload) words(ref roomRef) sanitize.Safe {
	if f.roomID != "" && ref.id != f.roomID {
		return f.elsewhere
	}
	return f.here
}

// newFailedRow is the row of write u of server i, which ended as f says.
func (m *Shell) newFailedRow(i int, u client.UploadEnd, f uploadFailure) *failedUpload {
	row := &failedUpload{srv: i, key: u.Key, place: u.Place, roomID: u.RoomID, at: m.clock(), name: f.name, nameless: nameless(u.Name), user: u.User, room: f.room,
		maybe: errors.Is(u.Err, safeget.ErrNoAnswer) || u.Taken && errors.Is(u.Err, context.Canceled)}
	if id, err := proto.ParseLogID(u.MessageID); err == nil {
		row.msg = id
	}
	failed, reason := f.words()
	start := m.cutCells(f.name, maxNameCells) + failed
	row.here = sanitize.Line(start + ": " + reason)
	row.elsewhere = row.here
	if room := m.cutCells(f.room, maxNameCells); room != "" {
		row.elsewhere = sanitize.Line(start + " to " + room + ": " + reason)
	}
	return row
}

// failIn reports that row f belongs in ref's pane (B5): where a failed
// message of its room has its row.
func (m *Shell) failIn(ref roomRef, f *failedUpload) bool {
	return f.srv == ref.srv && m.postRoom(f.srv, f.roomID) == ref
}

// failsAt are the failed uploads that have a row in ref's pane.
func (m *Shell) failsAt(ref roomRef) []*failedUpload {
	var out []*failedUpload
	for _, f := range m.failed {
		if m.failIn(ref, f) {
			out = append(out, f)
		}
	}
	return out
}

// selHeader reports whether the selected message has a header (head), and
// whether only a write's row above, running or failed, gives it (byRow;
// M4.2a7, B6; M4.2a3, B2).
func (m *Shell) selHeader() (head, byRow bool) {
	items := m.items()
	p := m.panes[m.cur]
	if p == nil || len(items) == 0 || m.pv.ref != m.cur || !m.pv.hasSel {
		return false, false
	}
	k := index(items, m.pv.sel)
	if items[k].key != m.pv.sel {
		return false, false
	}
	m.groups(p)
	return p.grouped.head[k], p.grouped.byRow[k]
}

// failLines draws row f of pane p at width w (B1): red, wrapped between
// words, a word longer than a line in pieces, each line two cells in. No line
// is wider than w from 4 cells on; the narrowest pane has more.
func (m *Shell) failLines(p *paneData, f *failedUpload, w int) []line {
	var out []line
	for _, l := range wrapWords(f.words(p.ref).String(), max(w-2, 1)) {
		out = append(out, line{glyph("  ", stPlain), sp(sanitize.Line(strings.TrimRight(l, " ")), stFailed)})
	}
	return out
}

// failShown reports that the first line of row f is drawn in the pane, with
// nothing open over the messages (B12).
func (m *Shell) failShown(f *failedUpload) bool {
	if m.welcome || m.menuOpen() || m.compShown() {
		return false
	}
	switch m.top() {
	case modeInput, modeSelection, modeRooms:
	default:
		return false
	}
	w, n := m.paneSize()
	if w <= 0 || n <= 0 || !m.hasPane() || m.loadingPane() {
		return false
	}
	items := m.items()
	k := slices.IndexFunc(items, func(it item) bool { return it.lost == f })
	if k < 0 {
		return false
	}
	c, top, _, newer := m.paneWindow(w, n)
	if len(c.first) != len(items) {
		return false
	}
	// The newer row covers the pane's last row.
	r := c.first[k]
	return r >= top && r < top+n && (newer == 0 || r != top+n-1)
}

// discardFailed is `d` on row f (B9): the row alone goes, and the message
// stays.
func (m *Shell) discardFailed(f *failedUpload) tea.Cmd {
	m.dropRow(f)
	return m.say("discarded", stWarn)
}

// dropRow takes red row f, and keeps the pane's place.
func (m *Shell) dropRow(f *failedUpload) {
	m.holdUploadRows(func() {
		m.failed = slices.DeleteFunc(m.failed, func(o *failedUpload) bool { return o == f })
	})
}

// dropFailed forgets the writes of server i, running and failed, and keeps
// the pane's place (M4.2a7, B7, B15).
func (m *Shell) dropFailed(i int) {
	if len(m.servers[i].uploads) == 0 && !slices.ContainsFunc(m.failed, func(f *failedUpload) bool { return f.srv == i }) {
		return
	}
	m.holdUploadRows(func() {
		m.servers[i].uploads = nil
		m.failed = slices.DeleteFunc(m.failed, func(f *failedUpload) bool { return f.srv == i })
	})
}
