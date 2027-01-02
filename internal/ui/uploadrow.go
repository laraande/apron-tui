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

// The upload's row (docs/DESIGN.md §8.7, "Sending a file", step 6; slice
// M4.2a6, docs/briefs/M4.2a6.md): while a file is written, one faint line
// says how much of it is sent, under its message where the room in view
// holds it, else at the room's bottom. The numbers are read by Update
// (readUploads) and kept, never read while drawing. Selected, `d` cancels
// the write (slice M4.2a3, docs/briefs/M4.2a3.md). Each file of a message
// has a row of its own, one that waits its turn too (slice M4.2b3,
// docs/briefs/M4.2b3.md).

// uploadRowAfter is how long a write runs before it has a row (B4), and
// how old its numbers may get before they are read again (B11).
const uploadRowAfter = time.Second

// rowStep is the room an outbox entry's key takes in the item keys of rows,
// so that each of its files has one of its own: more than client.MaxFiles.
const rowStep = 16

// entryAt is where the row of outbox entry key stands among rows.
func entryAt(key uint64) int { return int(key) * rowStep }

// fileAt is where the row of the file at place of entry key stands: after the
// entry's own, by place (M4.2b3, B3), and never where another entry's is.
func fileAt(key uint64, place int) int { return entryAt(key) + 1 + place }

// bottomRow is the key of a row at its room's bottom that stands at n.
func bottomRow(n int) itemKey { return itemKey{lastKey, postBase + n, 0} }

// underRow is the key of a row under message id that stands at n.
func underRow(id store.LogID, n int) itemKey { return itemKey{id, 0, 1 + n} }

// upWrite is a write that runs or waits, as the shell keeps it.
type upWrite struct {
	client.Upload
	since time.Time // when an outbox event first listed it
	shown bool      // it has run or waited a second, and has a row
	sent  int64     // the bytes last read
	read  time.Time // when sent was read; zero until then, on a shown row too
	// cancelled: `d` asked the session to stop it, and its end is not told
	// yet (M4.2a3, B4).
	cancelled bool
}

// waiting reports a file whose row says that it waits: it waits its turn, or
// it has started and its bytes were never read (M4.2b3, B2).
func (w *upWrite) waiting() bool { return w.Waiting || w.shown && w.read.IsZero() }

// keptWrites is uploads as the shell keeps them, with what old held of each
// that ran before; a new one starts its second at now.
func keptWrites(old []upWrite, uploads []client.Upload, now time.Time) []upWrite {
	var out []upWrite
	for _, u := range uploads {
		w := upWrite{since: now}
		for _, o := range old {
			if o.Key == u.Key && o.Place == u.Place {
				w = o
			}
		}
		w.Upload = u
		out = append(out, w)
	}
	return out
}

// setUploads makes writes the ones that run on server i, adds the red rows of
// those that failed (M4.2a7) and takes the rows gone, whose file came
// (M4.2a8, B3). A row of the room in view that comes or goes keeps the
// pane's place (B9).
func (m *Shell) setUploads(i int, writes []upWrite, gone []*failedUpload, failed ...*failedUpload) {
	moves := slices.ContainsFunc(m.writeRows(m.cur), func(o upWrite) bool {
		return m.cur.srv == i && !slices.ContainsFunc(writes, func(w upWrite) bool { return w.Key == o.Key && w.Place == o.Place })
	}) || slices.ContainsFunc(slices.Concat(gone, failed), func(f *failedUpload) bool { return m.failIn(m.cur, f) })
	// M4.2a3, B3: the red row takes the selected progress row's place under
	// the same key, so it has come there by itself: d leaves it a while.
	if it := m.selItem(); it != nil && it.write != nil && m.cur.srv == i &&
		slices.ContainsFunc(failed, func(f *failedUpload) bool { return f.key == it.write.Key && f.place == it.write.Place }) {
		m.cameSel, m.cameAt = m.pv.sel, m.clock()
	}
	apply := func() {
		m.servers[i].uploads = writes
		m.failed = append(slices.DeleteFunc(m.failed, func(f *failedUpload) bool { return slices.Contains(gone, f) }), failed...)
	}
	if !moves {
		apply()
		return
	}
	m.holdUploadRows(apply)
}

// writeIn reports that write w of ref's server belongs in ref's pane (B6):
// the room it was sent to, while that one is open; without a room, the
// server's first.
func (m *Shell) writeIn(ref roomRef, w *upWrite) bool {
	if w.RoomID == "" {
		r, ok := m.firstRoom(ref.srv)
		return ok && r == ref
	}
	return w.RoomID == ref.id && m.viewRoom(ref) != nil
}

// writesIn are the writes that run for ref's pane, those not yet a second
// old too.
func (m *Shell) writesIn(ref roomRef) []*upWrite {
	if ref.srv < 0 || ref.srv >= len(m.servers) {
		return nil
	}
	var out []*upWrite
	for k := range m.servers[ref.srv].uploads {
		if w := &m.servers[ref.srv].uploads[k]; m.writeIn(ref, w) {
			out = append(out, w)
		}
	}
	return out
}

// writeRows are the writes that have a row in ref's pane.
func (m *Shell) writeRows(ref roomRef) []upWrite {
	var out []upWrite
	for _, w := range m.writesIn(ref) {
		if w.shown {
			out = append(out, *w)
		}
	}
	return out
}

// readUploads gives the writes of the room in view that have run or waited a
// second their rows, and reads the numbers of those that are a second old or
// were never read (B4, B11; M4.2b3, B1, B2).
func (m *Shell) readUploads() {
	now := m.clock()
	var due []*upWrite
	var sent []int64
	for _, w := range m.writesIn(m.cur) {
		if now.Sub(w.since) < uploadRowAfter || w.shown && (w.Waiting || now.Sub(w.read) < uploadRowAfter) {
			continue
		}
		// M4.2b3, B1: one that waits has a row and no bytes to ask for.
		if w.Waiting {
			due, sent = append(due, w), append(sent, 0)
			continue
		}
		// B10: one that has ended keeps its last numbers; one never read has
		// none, and gets no row (found by the code review).
		if n, ok := m.sentOf(m.cur.srv, w.Key, w.Place); ok {
			due, sent = append(due, w), append(sent, n)
		}
	}
	if len(due) == 0 {
		return
	}
	m.holdUploadRows(func() {
		for k, w := range due {
			w.shown = true
			if !w.Waiting {
				w.sent, w.read = sent[k], now
			}
		}
	})
}

// sentOf is how much of the file at place of write key of server i is sent;
// false when none runs, as for one that waits.
func (m *Shell) sentOf(i int, key uint64, place int) (int64, bool) {
	if m.uploadSent != nil {
		return m.uploadSent(i, key, place)
	}
	if s := m.servers[i].session; s != nil {
		return s.UploadSent(key, place)
	}
	return 0, false
}

// syncUploads gives ref's pane its writes' rows as last read and its failed
// writes' rows, and marks it to be built again when what they say changed.
func (m *Shell) syncUploads(ref roomRef, p *paneData) {
	// A failed write's words are made once: which rows there are says all.
	if failed := m.failsAt(ref); !slices.Equal(failed, p.fails) {
		p.fails, p.dirty = failed, true
	}
	rows := m.writeRows(ref)
	var b strings.Builder
	for _, w := range rows {
		fmt.Fprintf(&b, "%d\x00%d\x00%s\n", w.Key, w.Place, m.uploadWords(&w, false))
	}
	if stamp := b.String(); stamp != p.upStamp {
		p.ups, p.upStamp, p.dirty = rows, stamp, true
	}
}

// uploadItems are p's writes as items: under their message where the view
// holds it, else at the room's bottom in the order sent (B5), the rows of one
// message by their files' places, running, waiting and failed ones mixed
// (M4.2b3, B3).
func (p *paneData) uploadItems() []item {
	var items []item
	for k := range p.ups {
		w := &p.ups[k]
		it := item{key: bottomRow(fileAt(w.Key, w.Place)), at: w.since, write: w, m: proto.Message{}}
		if id, err := proto.ParseLogID(w.MessageID); err == nil && p.holds(id) {
			it.key, it.writeUnder = underRow(id, fileAt(w.Key, w.Place)), true
		}
		items = append(items, it)
	}
	for _, f := range p.fails {
		// M4.2a7, B4: where the progress row of the write was.
		it := item{key: bottomRow(fileAt(f.key, f.place)), at: f.at, lost: f, m: proto.Message{}}
		if p.holds(f.msg) {
			it.key, it.writeUnder = underRow(f.msg, fileAt(f.key, f.place)), true
		}
		items = append(items, it)
	}
	return items
}

// holds reports that the pane's view has message id, a deleted one too.
func (p *paneData) holds(id store.LogID) bool {
	_, ok := p.parsed[id]
	return ok
}

// sentWords is sent bytes in the unit of total, as fileSize writes total,
// rounded down.
func sentWords(sent int64, total string) string {
	_, unit, _ := strings.Cut(total, " ")
	step := int64(1)
	switch unit {
	case "KB":
		step = 1_000
	case "MB":
		step = 1_000_000
	case "GB":
		step = 1_000_000_000
	case "TB":
		step = 1_000_000_000_000
	}
	if step < 1_000_000 {
		return fmt.Sprintf("%d", sent/step)
	}
	q := sent / (step / 10)
	return fmt.Sprintf("%d.%d", q/10, q%10)
}

// uploadWords is what a write's row says after its name (B1, B2; M4.2b3, B2);
// short is B2's words in a narrow pane.
func (m *Shell) uploadWords(w *upWrite, short bool) string {
	if w.cancelled {
		return "cancelling" + m.glyphs().ell // M4.2a3, B4
	}
	if w.waiting() {
		if short {
			return "waiting"
		}
		return "waiting its turn"
	}
	total := fileSize(w.Size, false)
	if w.sent < w.Size {
		return sentWords(w.sent, total) + " of " + total
	}
	if short {
		return total + ", waiting" + m.glyphs().ell
	}
	return total + ", waiting for the server" + m.glyphs().ell
}

// uploadRowLine is a write's row at width width (B3): the name is cut at
// its end, never the numbers, while 4 cells are left for it.
func (m *Shell) uploadRowLine(w *upWrite, width int) line {
	mark := m.glyphs().up
	name, words := m.uploadParts(w, width)
	if left := uploadRoom(mark, words, width); left >= 4 && name.Width() > left {
		name = sanitize.Line(m.cutCells(name, left))
	}
	text := sanitize.Line(mark + name.String() + "  " + words)
	if text.Width() > width-2 {
		text = sanitize.Line(m.cutCells(text, width-2))
	}
	return line{glyph("  ", stPlain), sp(text, stFaint)}
}

// uploadParts are the name, whole, and the words of a write's row at width
// width.
func (m *Shell) uploadParts(w *upWrite, width int) (name sanitize.Safe, words string) {
	name = uploadName(w.Name)
	words = m.uploadWords(w, false)
	if left := uploadRoom(m.glyphs().up, words, width); name.Width() > left && left < 8 && (w.waiting() || w.sent >= w.Size) {
		words = m.uploadWords(w, true)
	}
	return name, words
}

// uploadRoom is how many cells a row of width width leaves for the name
// before words.
func uploadRoom(mark, words string, width int) int {
	return width - 2 - sanitize.StringWidth(mark) - 2 - sanitize.StringWidth(words)
}

// uploadName is a file's name as it is drawn, `the file` where nothing
// visible is in it.
func uploadName(s string) sanitize.Safe {
	if nameless(s) {
		return sanitize.Line("the file")
	}
	return sanitize.LineCells(s, sanitize.MaxLineWidth)
}

// nameless reports that nothing visible is in the file name s.
func nameless(s string) bool {
	return sanitize.LineCells(s, sanitize.MaxLineWidth).Width() == 0
}

// uploadCopy is what a copy of a write's row takes: the row's words as drawn,
// without the mark and with the whole name (M4.2a3, B5).
func (m *Shell) uploadCopy(w *upWrite) string {
	width, _ := m.paneSize()
	name, words := m.uploadParts(w, width)
	return name.String() + "  " + words
}

// cancelKey is `d` on the row of write w (M4.2a3, B4): it cancels at once,
// without asking, but not for discardWait after the selection came there by
// itself or a question closed. A second d does nothing.
func (m *Shell) cancelKey(w *upWrite) tea.Cmd {
	if w.cancelled || m.discardHeld() {
		return nil
	}
	i, key, place := m.cur.srv, w.Key, w.Place
	if !m.cancelWrite(i, key, place) {
		return m.say("too late to cancel: the upload has ended", stWarn)
	}
	for k := range m.servers[i].uploads {
		if u := &m.servers[i].uploads[k]; u.Key == key && u.Place == place {
			u.cancelled = true
		}
	}
	return nil
}

// cancelWrite stops the file at place of write key of server i; false when
// none runs or waits.
func (m *Shell) cancelWrite(i int, key uint64, place int) bool {
	if m.uploadCancel != nil {
		return m.uploadCancel(i, key, place)
	}
	if s := m.servers[i].session; s != nil {
		return s.CancelUpload(key, place)
	}
	return false
}

// cutCells is s cut at its end to at most n cells, in ASCII with ... for
// the … (B3); one that fits is whole.
func (m *Shell) cutCells(s sanitize.Safe, n int) string {
	if !m.opts.ASCII || n < 4 || s.Width() <= n {
		return cutName(s, n)
	}
	return strings.TrimSuffix(cutName(s, n-2), "…") + m.glyphs().ell
}

// uploadGoes reports an item that is a row of a write, running or failed,
// which may go or change its place.
func (it *item) uploadGoes() bool { return it.write != nil || it.lost != nil }

// heldPlace is a row of the pane told by an item, so that it is found again
// after rows came or went.
type heldPlace struct {
	key itemKey
	// off is the row's distance from the item's first row where it is a
	// write's own, from its last row else. For an item before a write that
	// was the top row, it is the distance from the item right before that
	// write: of the writes between the two, all gone where this place is
	// used, no row counts (found by the code review: a row was skipped).
	off   int
	write bool // the item is a write's row: gone, the one before is used
	// sent is a sent post's message_id, or 0: its message takes the row's place.
	// The top row counts from its first line of text (textStart).
	sent store.LogID
}

// textStart is the first row of item k of c behind a gutter: below its header.
func textStart(c *paneLayout, k int) int {
	r := c.first[k]
	for r < c.last[k] && !slices.ContainsFunc(c.rows[r].l, func(s seg) bool { return s.gutter }) {
		r++
	}
	return r
}

// holdUploadRows applies apply, which makes writes' rows come or go, and where the
// pane is scrolled up keeps its top row (B9): what is below the row in view
// makes room, and a top row that goes gives its place to the next. A top row
// is counted from its item's last row, so that the header the item gets or
// loses does not move its text (found by the code review). It reports that the
// top row's item is still there.
func (m *Shell) holdUploadRows(apply func()) (kept bool) {
	_, was := m.selHeader()
	defer func() {
		// Rows of writes never give or take a header of the message's own:
		// this one came where there was none.
		if _, byRow := m.selHeader(); byRow && !was {
			m.pv.lent = m.pv.sel
		}
	}()
	w, n := m.paneSettled()
	if w <= 0 || n <= 0 || m.pv.ref != m.cur || !m.hasPane() || len(m.items()) == 0 || !m.pv.anchored || m.pv.bottom {
		apply()
		return
	}
	items := m.items()
	c := m.viewLayout(w, n)
	if len(c.first) != len(items) {
		apply()
		return
	}
	top := m.paneTop(c, n)
	r := top
	for r < len(c.rows) && c.rows[r].item < 0 {
		r++
	}
	if r == len(c.rows) {
		apply()
		return
	}
	var places []heldPlace
	for k := c.rows[r].item; k >= 0 && c.first[k] >= 0; k-- {
		p := heldPlace{key: items[k].key, off: top - c.last[k], write: items[k].uploadGoes()}
		if o := items[k].out; o != nil && o.sent {
			p.sent = o.id
		}
		if p.write && len(places) == 0 {
			p.off = top - c.first[k]
		} else if p.sent != 0 && len(places) == 0 {
			p.off = top - textStart(c, k)
		} else if len(places) > 1 {
			p.off = places[1].off
		} else if len(places) == 1 && places[0].write {
			// M4.2a7, B7: a later line of the row that goes is its first
			// one to the row before, so that the next one takes its place.
			p.off = min(top, top-places[0].off) - c.last[k]
		}
		places = append(places, p)
		if !p.write {
			break
		}
	}
	apply()
	items = m.items()
	for i, p := range places {
		if len(items) == 0 {
			return
		}
		k := index(items, p.key)
		if items[k].key != p.key {
			k = messageAt(items, p.sent)
		}
		if k < 0 {
			continue
		}
		c = m.layoutAround(w, k, n, 3*n)
		row := c.last[k] + p.off
		if i == 0 && p.write {
			row = c.first[k] + p.off
		} else if i == 0 && p.sent != 0 {
			// The message may be folded: its fold's row then, above the rows
			// of its link quotes and reactions.
			end := c.last[k]
			for end > c.first[k] && (c.rows[end].part == partReactions || c.rows[end].quote > 0) {
				end--
			}
			row = min(textStart(c, k)+p.off, end)
		}
		m.pv.anchor, m.pv.delta, m.pv.anchored = items[k].key, row-c.first[k], true
		return i == 0
	}
	if len(places) > 0 && places[0].write {
		// The row was the first item: the next one, from its start.
		m.pv.delta = min(m.pv.delta, 0)
	}
	return false
}
