package ui

import (
	"hash/maphash"
	"image"
	"slices"

	"github.com/laraande/apron-tui/internal/addr"
)

// Pictures that open by themselves (docs/DESIGN.md §8.10; slice M4.3b,
// docs/briefs/M4.3b.md), with auto_pictures = "show": the pictures that
// "download" fetches are drawn in the room with no key. That one is opened by
// itself is not stored: it is worked out from what is known of it
// (Shell.auto) each time its message is laid out (B4, B17), so that its rows
// are there above and below the view too (B5). Only the closed ones are
// kept, in memory.

// maxClosedPictures is the most closed pictures remembered (B14).
const maxClosedPictures = 1000

// closedPic is the mark of a closed picture of server srv: a hash of its
// key, and of its address where the file has no embed_id of its own, for it
// is then the same one only with the same address (N204). The two strings
// are the server's and as long as a frame may be, so neither is kept (D§4.6).
type closedPic struct {
	srv int
	sum uint64
}

var closedSeed = maphash.MakeSeed()

func closedMark(k previewKey, url string) closedPic {
	if k.place < 0 {
		url = ""
	}
	return closedPic{k.ref.srv, maphash.Comparable(closedSeed, struct {
		key previewKey
		url string
	}{k, url})}
}

// showSet reports that the setting is "show", where pictures can be shown.
func (m *Shell) showSet() bool { return m.opts.AutoShow && m.downloading() }

// showActs reports that pictures open by themselves now: under 8 rows "show"
// acts as "download" (B13).
func (m *Shell) showActs() bool { return m.showSet() && !m.compact() }

// showsIn reports that pictures of ref's room open by themselves: you joined
// it, and its server is not a ws:// one that is not loopback (B4).
func (m *Shell) showsIn(ref roomRef) bool {
	return m.showActs() && m.roomOf(ref) != nil && !addr.IsInsecure(m.servers[ref.srv].addr)
}

// opened reports that f, a counted file that p did not open, is opened by
// itself (B4, B11, B12, B14): kept free, being fetched or shown. A fold that
// hides its card is the caller's to ask about. Its address is not judged here,
// at each draw: filesOf did, and does again when the server's list changes
// (mediaFrame, readFilesAgain).
func (m *Shell) opened(f previewFile) bool {
	k := f.key
	if m.previews[k] != nil || !m.showsIn(k.ref) || m.isClosed(k, f.url) {
		return false
	}
	e := m.auto[k]
	if e != nil && e.url != f.url {
		e = nil // sweepAuto forgets it
	}
	switch {
	case e == nil:
		return m.autoBytes < autoTotal
	case e.state == autoLoading:
		return true
	case e.state != autoReady:
		return false
	}
	if _, kept := m.pictures.Get(k); kept {
		return true // also where its address left the list (B11)
	}
	// Dropped: it is fetched again, where it still can be (B12).
	return e.why == "" && m.autoBytes < autoTotal && f.listed
}

// rest reports that f's card is one p still opens beside the open ones: it
// was held back or failed by itself (B15). A closed or put away one is not.
func (m *Shell) rest(f previewFile) (held, failed bool) {
	k := f.key
	e := m.auto[k]
	if e == nil || m.previews[k] != nil || m.isClosed(k, f.url) {
		return false, false
	}
	return m.held(k, e), e.state == autoFailed
}

// isClosed reports whether you closed the picture of k, from url.
func (m *Shell) isClosed(k previewKey, url string) bool {
	return len(m.closedPics) > 0 && m.closedPics[closedMark(k, url)]
}

// markClosed remembers that you closed k's picture (B14), and forgets the
// oldest mark past maxClosedPictures: that picture opens again when its
// message is laid out.
func (m *Shell) markClosed(k previewKey, url string) {
	m.unmarkClosed(k, url)
	if m.closedPics == nil {
		m.closedPics = map[closedPic]bool{}
	}
	c := closedMark(k, url)
	m.closedPics[c] = true
	m.closedOrder = append(m.closedOrder, c)
	if len(m.closedOrder) <= maxClosedPictures {
		return
	}
	old := m.closedOrder[0]
	m.closedOrder = m.closedOrder[1:]
	delete(m.closedPics, old)
	if !m.showSet() {
		return // with "download" it stays put away: a mark changes nothing
	}
	for o, e := range m.auto {
		if e.state == autoAway && closedMark(o, e.url) == old {
			delete(m.auto, o) // else it would not open
			m.lay, m.quotesFrom = nil, nil
		}
	}
}

func (m *Shell) unmarkClosed(k previewKey, url string) {
	if !m.isClosed(k, url) {
		return
	}
	c := closedMark(k, url)
	delete(m.closedPics, c)
	m.closedOrder = slices.DeleteFunc(m.closedOrder, func(o closedPic) bool { return o == c })
}

// forgetClosed forgets the closed pictures of server srv (B14).
func (m *Shell) forgetClosed(srv int) {
	m.closedOrder = slices.DeleteFunc(m.closedOrder, func(c closedPic) bool {
		if c.srv != srv {
			return false
		}
		delete(m.closedPics, c)
		return true
	})
}

// closeByItself is p closing f, a picture opened by itself (B14, B16): its
// fetch is cancelled, and a picture in memory stays ready.
func (m *Shell) closeByItself(f previewFile) {
	k := f.key
	m.markClosed(k, f.url)
	if a := m.previewAsks[k.ref.srv]; a != nil && a.key == k && a.byItself {
		a.cancel()
		delete(m.previewAsks, k.ref.srv)
		m.auto[k] = &autoPic{url: f.url, state: autoAway}
		return
	}
	if e := m.auto[k]; e != nil && !m.serverHasPreview(k.ref.srv, e.url) {
		m.forgetAuto(k) // B11: it stayed only for being shown
	}
}

// holdAuto applies apply, which may change the rows of a picture that opens
// by itself, or of one you opened with "show", holding the pane's place
// (B10). With any other setting no row of one changes here.
func (m *Shell) holdAuto(ref roomRef, apply func()) {
	m.holdRows(m.showSet() && ref == m.cur, apply)
}

// keptRows are the rows of f, opened by itself, at width w (B5, B6): the
// box of its picture, by the picture's own size once it came, else by the
// size the server stated; one row where neither is there.
func (m *Shell) keptRows(f previewFile, w int) []prow {
	size := f.size
	if e := m.auto[f.key]; e != nil && e.url == f.url && e.size != (image.Point{}) {
		size = e.size
	}
	return m.boxRows(fileRow{key: f.key, url: f.url, listed: f.listed, auto: true}, size, w)
}

// boxRows are the rows kept for a picture of size, marked as mark: drawRow
// draws the picture or the words in them (B8, B9). Until the terminal said
// how it draws images the box is worked out with defaultCell.
func (m *Shell) boxRows(mark fileRow, size image.Point, w int) []prow {
	m.keptFree = true
	if size == (image.Point{}) {
		return []prow{{l: m.previewLine("", stPlain), file: &mark}}
	}
	cell := m.cell
	if cell == (image.Point{}) {
		cell = defaultCell
	}
	cols, rows := previewBox(size, cell, w)
	out := make([]prow, rows)
	for i := range out {
		f := mark
		f.row, f.cols, f.rows = i, cols, rows
		out[i] = prow{l: m.previewLine("", stPlain), file: &f}
	}
	return out
}

// waitLine is the first row of a picture whose rows are kept and that is not
// drawn: the loading words while it is being fetched or waits for its turn,
// blank while none may start (B8). Yours say it always.
func (m *Shell) waitLine(f *fileRow) line {
	w, _ := m.paneSize()
	words := m.loadingWords()
	if f.auto {
		_, kept := m.pictures.Get(f.key)
		a := m.previewAsks[f.key.ref.srv]
		if !kept && (a == nil || a.key != f.key) && !m.mayLoad(f.key.ref.srv) {
			words = ""
		}
	}
	return m.previewLine(words, stFaint).fit(w)
}
