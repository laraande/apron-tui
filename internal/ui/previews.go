package ui

import (
	"context"
	"errors"
	"image"
	"math"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// Image previews in the message pane (docs/DESIGN.md §8.10; slice M3.12c2,
// docs/briefs/M3.12c2.md). `p` opens and closes the previews of a message's
// file cards. An open preview is fetched only while it is in view, one ask
// at a server at a time; its picture is kept in Shell.pictures, and Bubble
// Tea draws it from View.Images where the finished screen shows its rows.
// Pictures that load by themselves: autopictures.go.

const (
	// maxPreviews is the most files of a message one p opens (B2).
	maxPreviews = 10
	// The box of a picture, in cells (B14).
	maxPreviewCols = 40
	maxPreviewRows = 12
	// previewIndent is the cells before a preview: the gutter and two
	// blanks (B13).
	previewIndent = 4
)

// defaultCell is a cell's size in pixels where none is known.
var defaultCell = image.Pt(10, 20)

// previewKey names the preview of one file: its room, its message or
// notice, and its embed_id, or the file's place among the message's files
// where the embed_id is missing or repeated (place is -1 with an id).
type previewKey struct {
	ref   roomRef
	item  itemKey
	id    string
	place int
}

// previewFile is a finished file whose og.image has a preview, or whose
// preview is open and drawn from an address no longer listed (filesOf): only
// serverHasPreview says whether it may be asked for.
type previewFile struct {
	key  previewKey
	card int // its index among all the message's cards
	url  string
	size image.Point // as the server states it, zero for none (N205)
	// listed: the server had a preview at url when filesOf read the files.
	listed bool
}

// itemFiles are an item's files with a preview, for one snapshot, until a
// server frame, the closing of a preview, or readFilesAgain clears them.
type itemFiles struct {
	snap snapshot
	list []previewFile
	// counted are the files p is about, where list has more than ten, as
	// of the Shell's previewGen gen.
	counted []previewFile
	gen     int
}

// snapshot tells a message's snapshots apart: a tombstone may have the
// log_id of the one it replaces (§4.4, store.wins).
type snapshot struct {
	log     uint64
	deleted bool
}

func (it *item) snapshot() snapshot { return snapshot{uint64(it.log), it.row.Msg.Deleted} }

// hasFiles reports whether item it can have files with a preview: not a row
// of your own, nor a tombstone.
func (it *item) hasFiles() bool {
	return !it.block() && !it.own && it.m.Body != nil && (it.notice || !it.row.Msg.Deleted)
}

// openPreview is a preview that p opened and nothing closed yet: waiting or
// loading (neither got nor failed), drawn (got; its picture may have been
// dropped), or failed.
type openPreview struct {
	url string
	got bool
	// size is the picture's own, which the box is worked out from (B14).
	size   image.Point
	failed string
	// why it was held back, when it had been, before it was opened
	// (M4.3a, B17), or while it was made yours (M4.3a2, B8).
	why string
}

// previewAsk is a server's one ask that is not cancelled (B6).
type previewAsk struct {
	key    previewKey
	n      uint64
	cancel context.CancelFunc
	// byItself: nobody asked for it, so yours cancels it (M4.3a, B8).
	// limited: it has the limits of one that loads by itself, also once p
	// made it yours (B9).
	byItself, limited bool
}

// previewMsg is the answer to server srv's ask n.
type previewMsg struct {
	srv int
	n   uint64
	p   client.Preview
	err error
	// bytes are those of a body that loaded by itself (M4.3a, B11).
	bytes int64
}

// picCells marks the cells of one row of a picture's box.
type picCells struct {
	key             previewKey
	row, cols, rows int
}

// fileRow marks a pane row of a card that has a preview (row -1), or of the
// preview under it; cols and rows are the picture's box, zero for a line.
type fileRow struct {
	key             previewKey
	row, cols, rows int
	// url and listed are the previewFile's, of a card's row (M4.3a) and of
	// the box of a picture opened by itself (M4.3b).
	url    string
	listed bool
	// auto: of a picture opened by itself; wait: of yours whose rows are
	// kept while it waits (M4.3b, B7, B8).
	auto, wait bool
}

// stayRow holds the selected message's header on its screen row (B16),
// while the selection and the pane's size stay; paneView.asked is held as
// long, with the height paneKept gives.
type stayRow struct {
	ok   bool
	sel  itemKey
	w, n int
}

// canShow reports whether pictures can be shown at all (B4).
func (m *Shell) canShow() bool { return !m.opts.ASCII && !m.opts.NoColor && !m.noColors }

// serverHasPreview reports whether server i's session would fetch url.
func (m *Shell) serverHasPreview(i int, url string) bool {
	if url == "" || i < 0 || i >= len(m.servers) {
		return false
	}
	if m.hasPreview != nil {
		return m.hasPreview(i, url)
	}
	s := m.servers[i].session
	return s != nil && s.HasPreview(url)
}

// filesOf are item it's files that have a preview, in the embeds' order,
// read once per snapshot, and again after a server frame (mediaFrame), after
// a preview of it closed (closePreview), and after an ask found no preview
// or was cancelled for yours, or the view let its picture go
// (readFilesAgain).
func (m *Shell) filesOf(p *paneData, it *item) []previewFile {
	if !it.hasFiles() {
		return nil
	}
	if f, ok := p.files[it.key]; ok && f.snap == it.snapshot() {
		return f.list
	}
	var list []previewFile
	eachFile(p, it, func(f previewFile) {
		// M3.12d, B7: a drawn one stays when its address is no longer
		// listed, for what is shown is not removed (§3.1).
		o := m.previews[f.key]
		// M4.3b, B11: a shown one stays too.
		f.listed = m.serverHasPreview(p.srv, f.url)
		if f.listed || o != nil && o.got && o.url == f.url || m.shownDelisted(f.key, f.url) {
			list = append(list, f)
		}
	})
	if p.files == nil {
		p.files = map[itemKey]itemFiles{}
	}
	p.files[it.key] = itemFiles{snap: it.snapshot(), list: list}
	return list
}

// eachFile calls do for each finished file of item it, in the embeds' order,
// with its key, its index among all the message's cards and its og.image
// URL.
func eachFile(p *paneData, it *item, do func(previewFile)) {
	all := embeds(it.m.Body)
	ids := map[string]int{}
	for _, e := range all {
		ids[e.id]++
	}
	// card counts the cards, as embedRows makes them (M4.6a, B15), and place
	// the files alone, which tells two without their own id apart (N204).
	card, place := 0, 0
	for _, e := range all {
		if !e.hasCard() {
			continue
		}
		if e.kind != "upload" {
			card++
			continue
		}
		if _, finished := e.link(); finished {
			k := previewKey{ref: p.ref, item: it.key, id: e.id, place: -1}
			// N204: an id that is missing or not the file's alone names no file.
			if e.id == "" || ids[e.id] > 1 {
				k.id, k.place = "", place
			}
			do(previewFile{key: k, card: card, url: e.image, size: e.size})
		}
		card++
		place++
	}
}

// countedFiles are the files p is about (B2): the first ten that have a
// preview, and an open one past them. Those past the first ten, which a
// record may hold by the ten thousand, are walked only when a preview opened
// or closed since (DESIGN §9.10).
func (m *Shell) countedFiles(p *paneData, it *item) []previewFile {
	all := m.filesOf(p, it)
	if len(all) <= maxPreviews {
		return all
	}
	c := p.files[it.key]
	if c.counted != nil && c.gen == m.previewGen {
		return c.counted
	}
	out := slices.Clone(all[:maxPreviews])
	for _, f := range all[maxPreviews:] {
		m.filesWalked++
		if m.previews[f.key] != nil {
			out = append(out, f)
		}
	}
	c.counted, c.gen = out, m.previewGen
	p.files[it.key] = c
	return out
}

// previewHint is the cards' hint for files (B1): what p does with them,
// where the fold hides none (hintShown). One that failed by itself makes it
// `p: try again` (M4.3a, B18).
func (m *Shell) previewHint(files []previewFile) string {
	hint := "p: preview"
	for _, f := range files {
		switch o := m.previews[f.key]; {
		case o == nil && m.opened(f):
			return "p: close" // M4.3b, B15
		case o == nil:
			if e := m.auto[f.key]; e != nil && e.state == autoFailed {
				hint = "p: try again"
			}
		case o.failed == "":
			return "p: close"
		default:
			hint = "p: try again"
		}
	}
	return hint
}

// cardShown reports whether a body that shows its first shown rows shows
// card i, whose rows are in spans: a card that the fold cuts is hidden, as
// one past it is (B5).
func cardShown(spans []render.CardSpan, i, shown int) bool {
	return i < len(spans) && spans[i].End <= shown
}

// hintShown is the hint of files in a body that shows its first shown rows:
// where the open ones' cards are all hidden, p closes nothing (B5). One of
// yours that failed counts as open here, as p closes its line too (B1).
func (m *Shell) hintShown(files []previewFile, spans []render.CardSpan, shown int) string {
	hint := m.previewHint(files)
	if hint != "p: close" {
		return hint
	}
	if !slices.ContainsFunc(files, func(f previewFile) bool {
		return (m.previews[f.key] != nil || m.opened(f)) && cardShown(spans, f.card, shown)
	}) {
		hint = "p: preview"
	}
	// M4.3b, B15: beside an open one, also one under the fold, p first opens
	// the held and failed.
	for _, f := range files {
		if !cardShown(spans, f.card, shown) || !m.showsIn(f.key.ref) {
			continue
		}
		switch held, failed := m.rest(f); {
		case failed:
			return "p: try again"
		case held:
			hint = "p: preview"
		}
	}
	return hint
}

// previewMark is what an item's cards show of the previews, for bodyKey.
func (m *Shell) previewMark(p *paneData, it *item) string {
	files := m.countedFiles(p, it)
	if len(files) == 0 || !m.canShow() {
		return ""
	}
	var b strings.Builder
	b.WriteString(m.previewHint(files))
	if m.unfolded[foldKey{m.cur, it.key}] {
		b.WriteString(",unfolded") // the hint depends on the fold (hintShown)
	}
	if m.showActs() {
		b.WriteString(",show") // M4.3b: the hint of a mixed message (B15)
	}
	for _, f := range files {
		b.WriteString("," + strconv.Itoa(f.card))
		if m.previews[f.key] != nil {
			b.WriteString("o") // and on which are open
			continue
		}
		if m.opened(f) {
			b.WriteString("s")
		}
		if m.isClosed(f.key, f.url) {
			b.WriteString("c")
		}
		if e := m.auto[f.key]; e != nil && e.state == autoFailed {
			b.WriteString("f")
		}
		if e := m.auto[f.key]; e != nil && m.held(f.key, e) {
			b.WriteString("h" + e.why) // M4.3a, B17
		}
	}
	return b.String()
}

// cardHints puts hint on rm's cards that p is about.
func (m *Shell) cardHints(p *paneData, it *item, rm *render.Message, hint string) {
	files := m.countedFiles(p, it)
	if len(files) == 0 || !m.canShow() {
		return
	}
	for _, f := range files {
		if f.card >= len(rm.Cards) {
			continue
		}
		rm.Cards[f.card].Preview = hint
		// M4.3a, B17: on that card alone, and never after `p: close`.
		if e := m.auto[f.key]; e != nil && hint != "p: close" && m.previews[f.key] == nil && m.held(f.key, e) {
			rm.Cards[f.card].Why = e.why
		}
	}
}

// underRows are what an item's previews add to the first shown rows of its
// body: the marks of the card rows, and the preview's rows after each card.
type underRows struct {
	cards map[int]*fileRow // by body row
	under map[int][]prow   // by the card's last body row
}

func (u underRows) card(j int) *fileRow { return u.cards[j] }
func (u underRows) after(j int) []prow  { return u.under[j] }

// cardRows is underRows for item it at width w, whose body shows its first
// shown rows: a card past the fold is hidden with its preview (B5).
func (m *Shell) cardRows(p *paneData, it *item, w, shown int) (u underRows) {
	marks := m.marksCards()
	if len(m.previews) == 0 && !marks {
		return u
	}
	files := m.countedFiles(p, it)
	if len(files) == 0 {
		return u
	}
	m.body(p, it, w)
	spans := p.bodies[it.key].cards
	for _, f := range files {
		o := m.previews[f.key]
		if o == nil && !marks || !cardShown(spans, f.card, shown) {
			// Nothing of it in this body (B5).
			continue
		}
		if u.cards == nil {
			u = underRows{map[int]*fileRow{}, map[int][]prow{}}
		}
		s := spans[f.card]
		for j := s.Start; j < s.End; j++ {
			u.cards[j] = &fileRow{key: f.key, row: -1, url: f.url, listed: f.listed}
		}
		if o != nil {
			u.under[s.End-1] = m.previewRows(f, o, w)
		} else if m.opened(f) {
			u.under[s.End-1] = m.keptRows(f, w) // M4.3b, B5
		}
	}
	return u
}

// previewRows are the rows of an open preview at width w (B13): the box of
// its picture, blank, or one line. Until the terminal said how it draws
// images the loading line stands, also with the picture there (B18).
func (m *Shell) previewRows(f previewFile, o *openPreview, w int) []prow {
	key := f.key
	switch {
	case o.failed != "":
		return []prow{{l: m.previewLine("no preview: "+o.failed, stWarn), file: &fileRow{key: key}}}
	case (!o.got || m.cell == (image.Point{})) && m.showsIn(key.ref):
		// M4.3b, B7: its rows are kept while it waits.
		size := o.size
		if size == (image.Point{}) {
			size = f.size
		}
		if size != (image.Point{}) {
			return m.boxRows(fileRow{key: key, wait: true}, size, w)
		}
		fallthrough
	case !o.got || m.cell == (image.Point{}):
		return []prow{{l: m.previewLine(m.loadingWords(), stFaint), file: &fileRow{key: key}}}
	}
	cols, rows := previewBox(o.size, m.cell, w)
	out := make([]prow, rows)
	for i := range out {
		out[i] = prow{l: m.previewLine("", stPlain), file: &fileRow{key: key, row: i, cols: cols, rows: rows}}
	}
	return out
}

func (m *Shell) loadingWords() string { return "loading the preview" + m.glyphs().ell }

// previewLine is a preview's row behind the gutter and two blank cells.
func (m *Shell) previewLine(text string, st style) line {
	gut := seg{text: sanitize.Line(m.gutterGlyph() + " "), st: stFaint, gutter: true}
	return line{gut, glyph("  ", stPlain), sp(sanitize.Line(text), st)}
}

// previewBox is the box of a picture of size in a pane w cells wide, with
// cells of cell pixels (B14): at most 40 by 12 and the room behind the
// indent (boxIn).
func previewBox(size, cell image.Point, w int) (cols, rows int) {
	return boxIn(size, cell, max(min(maxPreviewCols, w-previewIndent), 1), maxPreviewRows)
}

// boxIn is the box of a picture of size within maxC by maxR cells of cell
// pixels: the picture's shape kept, at least 1 by 1; a picture that fits
// keeps its size, to whole cells below it.
func boxIn(size, cell image.Point, maxC, maxR int) (cols, rows int) {
	sx, sy := max(size.X, 1), max(size.Y, 1)
	cw, ch := max(cell.X, 1), max(cell.Y, 1)
	if sx <= maxC*cw && sy <= maxR*ch {
		// One side to whole cells below the picture and the other above,
		// so that fitting never enlarges it: the pair that shrinks it
		// less. A side under a cell has none below, so the other one is
		// taken; a picture under a cell both ways gets the one cell.
		fc, fr := sx/cw, sy/ch
		if fr == 0 || fc > 0 && fc*cw*sy >= fr*ch*sx {
			return max(fc, 1), (sy + ch - 1) / ch
		}
		return (sx + cw - 1) / cw, fr
	}
	scale := min(float64(maxC*cw)/float64(sx), float64(maxR*ch)/float64(sy))
	in := func(px, c, most int) int {
		return min(max(int(math.Round(float64(px)*scale/float64(c))), 1), most)
	}
	return in(sx, cw, maxC), in(sy, ch, maxR)
}

// drawRow is a pane row as it is drawn now: a picture's row is marked for
// images, and a picture the store dropped leaves its rows blank but for the
// loading line in the first (B7).
func (m *Shell) drawRow(r prow) line {
	f := r.file
	if f == nil || f.cols == 0 {
		if f != nil && f.auto && f.row == 0 {
			return m.waitLine(f) // M4.3b, B8: no stated size, one row
		}
		return r.l
	}
	w, _ := m.paneSize()
	if _, ok := m.pictures.Get(f.key); !ok || f.wait || m.cell == (image.Point{}) {
		if f.row > 0 {
			return r.l
		}
		return m.waitLine(f)
	}
	cells := glyph(strings.Repeat(" ", f.cols), stPlain)
	cells.pic = &picCells{key: f.key, row: f.row, cols: f.cols, rows: f.rows}
	l := m.previewLine("", stPlain)
	return append(l[:len(l)-1], cells).fit(w)
}

// images are the pictures of the finished screen rows: each is shown once
// for every rectangle of its cells that nothing covers (B15).
func (m *Shell) images(rows []line) []tea.Image {
	if len(m.previews) == 0 && len(m.auto) == 0 {
		return nil
	}
	x := previewIndent
	if side := sidebarWidth(m.width); side > 0 {
		x += side + 2
	}
	type shown struct {
		pic     picCells // as on row y0 of the screen
		box     int      // the screen row of the box's first
		visible image.Rectangle
	}
	var all []shown
	for y, l := range rows {
		at := 0
		for i := 0; i < len(l); i++ {
			s := l[i]
			end := at + s.text.Width()
			if s.pic == nil || end == at {
				at = end
				continue
			}
			for i+1 < len(l) && l[i+1].pic != nil && l[i+1].pic.key == s.pic.key {
				i++
				end += l[i].text.Width()
			}
			r := image.Rect(at, y, end, y+1)
			k := slices.IndexFunc(all, func(o shown) bool {
				return o.pic.key == s.pic.key && o.box == y-s.pic.row &&
					o.visible.Min.X == r.Min.X && o.visible.Max.X == r.Max.X && o.visible.Max.Y == y
			})
			if k >= 0 {
				all[k].visible.Max.Y++
			} else {
				all = append(all, shown{*s.pic, y - s.pic.row, r})
			}
			at = end
		}
	}
	var out []tea.Image
	for _, s := range all {
		p, ok := m.pictures.Get(s.pic.key)
		if !ok {
			continue
		}
		clip := s.visible
		out = append(out, tea.Image{Image: p.Image, X: x, Y: s.box, Width: s.pic.cols, Height: s.pic.rows, Clip: &clip})
	}
	return out
}

// previewKey is p on the selected row (B1 to B5).
func (m *Shell) previewKey() tea.Cmd {
	it, o := m.offerOf(actPreview)
	w, n := m.paneSize()
	if o == nil || n <= 0 {
		return nil
	}
	p := m.panes[m.cur]
	files, no := m.previewFiles(it)
	if no != nil {
		return m.sayRefused(no)
	}
	hint, folded := m.itemHint(p, it, w, files)
	closing := hint == "p: close"
	// M4.3b, B16: told before any closes.
	var byItself []previewFile
	if closing {
		spans, shown := p.bodies[it.key].cards, len(p.bodies[it.key].lines)
		shown = m.foldShown(it, shown)
		for _, f := range files {
			if m.opened(f) && cardShown(spans, f.card, shown) {
				byItself = append(byItself, f)
			}
		}
	}
	m.holdRows(true, func() {
		if closing {
			for _, f := range files {
				m.closeByKey(f.key)
			}
			for _, f := range byItself {
				m.closeByItself(f)
			}
			return
		}
		if folded {
			if m.unfolded == nil {
				m.unfolded = map[foldKey]bool{}
			}
			m.unfolded[foldKey{m.cur, it.key}] = true
		}
		for _, f := range files {
			if o := m.previews[f.key]; o == nil || o.failed != "" {
				m.openCard(f)
			}
		}
	})
	m.showSelected()
	// B17: p is a move after an unfold.
	m.pv.moved, m.foldBack = true, foldBack{}
	_, room := m.paneKept()
	m.pv.asked = stayRow{ok: !closing, sel: it.key, w: w, n: room}
	if !closing {
		return m.askImageSupport()
	}
	return nil
}

// itemHint is the hint of it's cards as the pane draws it at width w, and
// whether it is folded.
func (m *Shell) itemHint(p *paneData, it *item, w int, files []previewFile) (hint string, folded bool) {
	lines, hidden := m.foldBody(p, it, w)
	return m.hintShown(files, p.bodies[it.key].cards, len(lines)), hidden > 0
}

// previewStatus is what p does on a selected message whose cards have the
// hint: `p preview`, `p close` or `p try again` (B12). The message menu's
// row for p follows it (previewWords; M4.1e2, B8).
func (m *Shell) previewStatus() string {
	it := m.selItem()
	w, _ := m.paneSize()
	p := m.panes[m.cur]
	if it == nil || it.block() || p == nil || w <= 0 || !m.canShow() {
		return ""
	}
	files := m.countedFiles(p, it)
	if len(files) == 0 {
		return ""
	}
	hint, _ := m.itemHint(p, it, w, files)
	return strings.Replace(hint, ":", "", 1)
}

// closePreview closes one preview: its ask is cancelled and its picture
// freed (B9).
func (m *Shell) closePreview(k previewKey) { m.closeOpen(k, true) }

// closeOpen is closePreview; with free unset the picture stays kept.
func (m *Shell) closeOpen(k previewKey, free bool) {
	o := m.previews[k]
	if o == nil {
		return
	}
	// M3.12d, B8: a drawn one may be listed only for being open (filesOf).
	// M4.3a2, B10: nor is one that closes before the UI has the list that
	// dropped it asked for again by itself.
	if p := m.panes[k.ref]; p != nil {
		delete(p.files, k.item)
	}
	delete(m.previews, k)
	m.previewGen++
	if free {
		m.pictures.Drop(k)
	}
	if a := m.previewAsks[k.ref.srv]; a != nil && a.key == k {
		a.cancel()
		delete(m.previewAsks, k.ref.srv)
	}
}

// closeItemPreviews closes the previews of one item.
func (m *Shell) closeItemPreviews(ref roomRef, item itemKey) {
	for k := range m.previews {
		if k.ref == ref && k.item == item {
			m.closePreview(k)
		}
	}
	for k := range m.auto {
		if k.ref == ref && k.item == item {
			m.forgetAuto(k)
		}
	}
}

// closeServerPreviews closes server i's previews.
func (m *Shell) closeServerPreviews(i int) {
	m.dropViewPicture(i) // M3.12e1, B15: a sign-out or another account
	var gone []previewKey
	for k := range m.previews {
		if k.ref.srv == i {
			gone = append(gone, k)
		}
	}
	m.closeHeld(gone)
	for k := range m.auto {
		if k.ref.srv == i {
			m.forgetAuto(k)
		}
	}
	m.forgetClosed(i) // M4.3b, B14
}

// closeHeld closes gone, holding the pane's place.
func (m *Shell) closeHeld(gone []previewKey) {
	if len(gone) == 0 {
		return
	}
	here := slices.ContainsFunc(gone, func(k previewKey) bool { return k.ref == m.cur })
	m.holdRows(here, func() {
		for _, k := range gone {
			m.closePreview(k)
		}
	})
}

// mediaFrame brings server i's cards and previews to its session's list
// after a server frame (M3.12d, B7, B8), in every room: a preview whose
// address has none any more closes, but for a drawn one that is not being
// fetched again, and the files are read again. A server that never had
// ext:media has nothing to bring up to date.
func (m *Shell) mediaFrame(i int, srv proto.Server) {
	s := &m.servers[i]
	had := s.listsMedia
	s.listsMedia = srv.HasCapability("ext:media")
	if !had && !s.listsMedia {
		return
	}
	// M4.3b, B10: the rows of those opened by themselves go or come with
	// their files.
	m.holdRows(m.showSet() && m.cur.srv == i, func() {
		// Closed first: the place is held by the rows that still have them.
		m.closeHeld(m.unlisted(func(k previewKey) bool { return k.ref.srv == i }))
		for ref, p := range m.panes {
			if ref.srv == i {
				p.files = nil
			}
		}
		m.lay, m.quotesFrom = nil, nil
	})
}

// unlisted are the open previews, of those that of names, whose address has
// no preview any more, but for a drawn one that is not being fetched again.
func (m *Shell) unlisted(of func(previewKey) bool) []previewKey {
	var gone []previewKey
	for k, o := range m.previews {
		if !of(k) || m.serverHasPreview(k.ref.srv, o.url) {
			continue
		}
		if a := m.previewAsks[k.ref.srv]; !o.got || a != nil && a.key == k {
			gone = append(gone, k)
		}
	}
	return gone
}

// closeGonePreviews closes each preview whose file, message or room went, or
// whose og.image URL changed, and all of them where no picture can be shown
// (B4, B10). A room out of view is looked at when it is back in view, with
// its new view.
func (m *Shell) closeGonePreviews() { m.closeHeld(m.gonePreviews()) }

// gonePreviews are the previews closeGonePreviews closes.
func (m *Shell) gonePreviews() []previewKey {
	if len(m.previews) == 0 {
		return nil
	}
	var items []item
	if p := m.panes[m.cur]; p != nil && p.view != nil {
		items = m.items()
	}
	var gone []previewKey
	for k, o := range m.previews {
		p := m.panes[k.ref]
		switch {
		case !m.canShow() || p == nil || m.viewRoom(k.ref) == nil:
		case k.item.n > 0: // a server's notice, kept in the ring
			if slices.ContainsFunc(p.notices, func(n notice) bool { return n.key == k.item }) {
				continue
			}
		case k.ref != m.cur || p.view == nil:
			continue
		default:
			i, found := slices.BinarySearchFunc(items, k.item, func(it item, k itemKey) int { return it.key.cmp(k) })
			if found && slices.ContainsFunc(m.countedFiles(p, &items[i]), func(f previewFile) bool {
				return f.key == k && f.url == o.url
			}) {
				continue
			}
		}
		gone = append(gone, k)
	}
	return gone
}

// syncPreviews hands the pictures the keys in view, when they changed, and
// asks for the topmost preview in view that waits, where its server has no
// ask of ours (B6, B7); then, with nothing of yours waiting, for the topmost
// picture that loads by itself (M4.3a, B7).
func (m *Shell) syncPreviews() tea.Cmd {
	var view []previewKey
	var cards []*fileRow // of the pictures that are not open (M4.3a)
	if w, n := m.paneSize(); (len(m.previews) > 0 || m.downloading()) && w > 0 && n > 0 && m.hasPane() && !m.loadingPane() {
		c, top, _, _ := m.paneWindow(w, n)
		for _, r := range c.rows[top:min(top+n, len(c.rows))] {
			f := r.file
			if f == nil || m.previews[f.key] == nil && !m.marksCards() || slices.Contains(view, f.key) {
				continue
			}
			view = append(view, f.key)
			if m.previews[f.key] == nil {
				cards = append(cards, f)
			}
		}
	}
	if !slices.Equal(view, m.previewsInView) {
		m.previewsInView = view
		m.pictures.SetView(view)
	}
	if m.lookAtCards(cards) {
		// Look again at what is in view. It ends: each time a ready picture
		// was forgotten or held.
		return m.syncPreviews()
	}
	// M3.12e1, B12: while the view shows a picture or its lines, the room
	// asks for no other.
	if m.viewer.pic.on {
		return m.askViewPicture()
	}
	var cmds []tea.Cmd
	for _, k := range view {
		o, srv := m.previews[k], k.ref.srv
		if o == nil || o.failed != "" {
			continue
		}
		if _, held := m.pictures.Get(k); o.got && held {
			continue
		}
		if a := m.previewAsks[srv]; a != nil && !a.byItself {
			continue
		}
		m.cancelByItself(srv) // M4.3a, B8
		if m.previews[k] == nil {
			return m.syncPreviews() // its address left the list too: look again
		}
		cmds = append(cmds, m.askPreview(k, o.url))
	}
	cmds = append(cmds, m.loadByItself(cards))
	return tea.Batch(cmds...)
}

// askPreview takes a place in the order of the server's previews, here in
// Update, and returns the command that waits for the picture.
func (m *Shell) askPreview(k previewKey, url string) tea.Cmd {
	srv := k.ref.srv
	ctx, cancel := context.WithCancel(context.Background())
	m.askCount++
	n := m.askCount
	m.previewAsks[srv] = &previewAsk{key: k, n: n, cancel: cancel}
	var fetch func() (client.Preview, error)
	if m.fetchPreview != nil {
		fetch = m.fetchPreview(srv, ctx, url)
	} else {
		fetch = m.servers[srv].session.FetchPreview(ctx, url)
	}
	return func() tea.Msg {
		p, err := fetch()
		return previewMsg{srv: srv, n: n, p: p, err: err}
	}
}

// previewDone applies an answer; one for an ask that was cancelled is
// dropped (B9). A cancel we did not ask for, the session having ended,
// closes the preview with no words (B10).
func (m *Shell) previewDone(msg previewMsg) {
	// M4.3a, B11: also where the answer is dropped.
	if m.autoBytes < autoTotal && m.autoBytes+msg.bytes >= autoTotal {
		// M4.3b, B12: the rows still kept free go.
		m.holdRows(m.showSet(), func() { m.autoBytes += msg.bytes })
	} else {
		m.autoBytes += msg.bytes
	}
	a := m.previewAsks[msg.srv]
	if a == nil || a.n != msg.n {
		return
	}
	delete(m.previewAsks, msg.srv)
	a.cancel()
	if a.byItself {
		m.autoDone(a.key, msg)
		return
	}
	o := m.previews[a.key]
	switch {
	case o == nil:
	case a.limited && errors.Is(msg.err, client.ErrOverBytes):
		// M4.3a, B9: asked again as yours, with the loading line standing.
	case a.limited && errors.Is(msg.err, client.ErrOwnNetwork):
		// M4.3a2, B8: the same, and why is remembered, unless the setting
		// was turned off meanwhile (M4.3a, B3).
		if m.downloading() {
			o.why = heldNetwork
		}
	case errors.Is(msg.err, context.Canceled):
		// In one, so that no rows are kept free between (M4.3b).
		m.holdRows(a.key.ref == m.cur, func() {
			m.closePreview(a.key)
			m.putAway(a.key, o.url, o.why) // M4.3a, B23
		})
	case errors.Is(msg.err, client.ErrNoPreview):
		m.closeHeld([]previewKey{a.key})
	case msg.err != nil:
		m.holdRows(a.key.ref == m.cur, func() { o.got, o.failed = false, sanitize.Line(msg.err.Error()).String() })
	case o.got && o.size == msg.p.Size:
		m.pictures.Add(a.key, msg.p) // back in the rows it had (B7)
	default:
		asked := !o.got && m.askedFor(a.key) // not one that was dropped (B7)
		m.pictures.Add(a.key, msg.p)
		m.holdRows(a.key.ref == m.cur, func() { o.got, o.size = true, msg.p.Size })
		if asked {
			m.showSelected()
		}
	}
}

// imageSupport notes a cell's size, which the boxes are worked out from
// (B14, B18).
func (m *Shell) imageSupport(msg tea.ImageSupportMsg) {
	m.halfBlocks = msg.Protocol == tea.ImageProtocolHalfBlocks // M3.12e1, B5
	m.imagesOver = msg.Protocol == tea.ImageProtocolSixel || msg.Protocol == tea.ImageProtocolITerm2
	cell := image.Pt(msg.CellWidth, msg.CellHeight)
	if cell.X <= 0 || cell.Y <= 0 {
		cell = defaultCell
	}
	if cell == m.cell {
		return
	}
	first := m.cell == image.Point{}
	here, asked := false, false // a box in the room in view changes
	for k, o := range m.previews {
		here = here || k.ref == m.cur && o.got
		// With the terminal's first answer the pictures that waited for it
		// come (B18).
		asked = asked || first && o.got && m.askedFor(k)
	}
	m.holdRows(here || m.showSet(), func() { m.cell = cell })
	if asked {
		m.showSelected()
	}
}

// askedFor reports whether the last p asked for preview k and the user moved
// neither the selection nor the view since, with the newest rows out of view:
// its picture then comes into view as p itself shows it (B16).
func (m *Shell) askedFor(k previewKey) bool {
	return m.pv.asked.ok && !m.pv.bottom && k.ref == m.cur && k.item == m.pv.asked.sel
}

// letGo ends what holds until the user moves the selection or the view: the
// view before an unfold (M3.4a2 B7), a page's view, a header's row and what
// p asked for (M3.12c2, B16), and a header out of view (M4.2a7, B7).
func (m *Shell) letGo() {
	m.foldBack, m.pv.stay, m.pv.asked, m.pv.lent = foldBack{}, stayRow{}, stayRow{}, itemKey{}
	m.pv.paged = stayRow{}
}

// holdRows applies apply, which changes the number of a preview's rows, and
// holds the pane's place (B16): at the newest rows they stay; scrolled back,
// the selected message's header keeps its screen row; where it is out of
// view, and in the input, the top row stays. With here unset the preview is
// of another room: no row of the pane changes, and its place is let be.
func (m *Shell) holdRows(here bool, apply func()) {
	if !here {
		apply()
		return
	}
	done := func() {
		apply()
		m.lay, m.quotesFrom = nil, nil
	}
	w, n := m.paneSettled()
	c, top, head := m.heldAt(w, n)
	// B17: right after an unfold the header keeps its row, also where the
	// newest rows are in view.
	if c == nil || m.pv.bottom && (head < 0 || !m.foldBack.ok || m.foldBack.sel != m.pv.sel) {
		done()
		return
	}
	if head >= 0 {
		done()
		m.pv.anchor, m.pv.delta, m.pv.anchored, m.pv.bottom = m.pv.sel, top-head, true, false
		m.pv.stay = stayRow{ok: true, sel: m.pv.sel, w: w, n: n}
		m.foldBack = foldBack{}
		return
	}
	r := m.heldRowOf(c, top)
	done()
	m.keepTop(r, w, n)
}

// holdView applies apply, a new view of the room in view, and where the view
// takes an open preview away holds the top row, unless the newest rows or
// the selected message's header are in view, which hold by themselves (B16).
// The top row is told before: in the new view the preview has no rows any
// more (found by the second code review).
func (m *Shell) holdView(apply func()) {
	here := m.showSet() // M4.3b, B6: a stated size may change
	for k := range m.previews {
		here = here || k.ref == m.cur
	}
	w, n := m.paneSettled()
	if !here {
		apply()
		return
	}
	c, top, head := m.heldAt(w, n)
	if c == nil || m.pv.bottom || head >= 0 {
		apply()
		return
	}
	r := m.heldRowOf(c, top)
	apply()
	gone := m.gonePreviews()
	if !m.showSet() && !slices.ContainsFunc(gone, func(k previewKey) bool { return k.ref == m.cur }) {
		return
	}
	for _, k := range gone {
		m.closePreview(k)
	}
	m.lay, m.quotesFrom = nil, nil
	m.keepTop(r, w, n)
}

// heldAt is the pane's layout at w by n cells, its top row, and the row of
// the selected message's header, -1 where it is out of view or nothing is
// selected; no layout where the pane has no place to hold.
func (m *Shell) heldAt(w, n int) (c *paneLayout, top, head int) {
	if w <= 0 || n <= 0 || m.pv.ref != m.cur || !m.hasPane() || len(m.items()) == 0 || !m.pv.anchored {
		return nil, 0, -1
	}
	items := m.items()
	c = m.viewLayout(w, n)
	if len(c.first) != len(items) {
		return nil, 0, -1
	}
	top, head = m.paneTop(c, n), -1
	if m.selecting() && m.pv.hasSel {
		if f := c.first[index(items, m.pv.sel)]; f >= top && f < top+n {
			head = f
		}
	}
	return c, top, head
}

// heldRow is the pane's top row, told so that it is found again after the
// previews' rows changed in number: its item, its distance from the item's
// first row, how many of the item's rows stand above it that are no
// preview's, and its place in the preview where it is one's.
type heldRow struct {
	ok           bool
	key          itemKey
	delta, above int
	in           *fileRow
}

// heldRowOf is c's row top, or the first of an item below it.
func (m *Shell) heldRowOf(c *paneLayout, top int) (t heldRow) {
	k := -1
	for r := top; r < len(c.rows) && k < 0; r++ {
		k = c.rows[r].item
	}
	if k < 0 {
		return t
	}
	t = heldRow{ok: true, key: m.items()[k].key, delta: top - c.first[k]}
	for r := c.first[k]; r < top; r++ {
		if !c.rows[r].preview() {
			t.above++
		}
	}
	if t.delta > 0 && c.rows[top].preview() {
		t.in = c.rows[top].file
	}
	return t
}

// keepTop makes t the top row again; where its item is gone, the view stays
// as it is.
func (m *Shell) keepTop(t heldRow, w, n int) {
	items := m.items()
	if !t.ok || len(items) == 0 {
		return
	}
	k := index(items, t.key)
	if items[k].key != t.key {
		return
	}
	delta := t.delta
	if delta > 0 {
		after := m.layoutAround(w, k, n, 2*n)
		row := after.first[k]
		for seen := 0; row <= after.last[k]; row++ {
			if r := after.rows[row]; r.preview() {
				if t.in != nil && seen == t.above && r.file.key == t.in.key && r.file.row == t.in.row {
					break
				}
			} else if seen == t.above {
				break
			} else {
				seen++
			}
		}
		delta = row - after.first[k]
	}
	m.pv.anchor, m.pv.delta, m.pv.anchored = t.key, delta, true
}

// preview reports whether r is a row of a preview.
func (r prow) preview() bool { return r.file != nil && r.file.row >= 0 }

// showSelected moves the view as little as it takes to show all of the
// selected message, or its header at the top where it is taller than the
// pane (B16).
func (m *Shell) showSelected() {
	w, n := m.paneSize()
	items := m.items()
	m.pv.stay, m.pv.paged = stayRow{}, stayRow{}
	if w <= 0 || n <= 0 || len(items) == 0 || !m.pv.hasSel {
		return
	}
	k := index(items, m.pv.sel)
	c := m.viewLayout(w, n)
	if len(c.first) != len(items) || c.first[k] < 0 {
		return
	}
	maxTop := max(len(c.rows)-n, 0)
	top := m.paneTop(c, n)
	follow := m.pv.bottom && c.end == len(items)
	a, b := m.selRows(c, items, k, top, follow)
	if follow {
		top = maxTop
	}
	if b-a+1 > n {
		top = a
	} else {
		top = showRows(top, a, b, n)
	}
	top = min(max(top, 0), maxTop)
	m.setTop(c, top)
	m.pv.bottom = atBottom(c, items, top, n)
}
