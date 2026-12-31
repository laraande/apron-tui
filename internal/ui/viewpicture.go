package ui

import (
	"context"
	"errors"
	"image"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/addr"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// The view's picture (docs/DESIGN.md §8.10; slice M3.12e1, brief
// docs/briefs/M3.12e1.md): `v` on a message with a file it can show
// (slice M4.1e3, brief docs/briefs/M4.1e3.md)
// shows the picture over everything above the status bar, whole at first (its
// other sizes, and moving over it: picturesize.go), and `p` switches between
// it and the text. One copy at the
// picture's own size is kept, while it is shown (B10); the room's previews
// are fetched no further meanwhile (B12).

// maxBoxCells is the most columns and rows of the view's picture: kitty
// graphics can't address more cells of one picture (B6).
const maxBoxCells = 297

// viewPic is the view's picture, while viewState.pic.on: the file shown, and
// either the picture (img) or what the fetch of it came to. The file shown
// last is kept in key when the view goes to the text (B3).
type viewPic struct {
	on  bool
	key previewKey
	url string
	// img is the picture at its own size, size its pixels, both zero while
	// it waits or loads and after a failure.
	img    image.Image
	size   image.Point
	failed string
	ask    *previewAsk // the view's one ask, nil with none
	// zoom is the size chosen and atX, atY the place, in the picture's
	// pixels, both for a picture of dims pixels of this file (M3.12e2, B10,
	// B11); parts is what Bubble Tea was given of an enlarged one (B12).
	zoom     zoom
	atX, atY float64
	dims     image.Point
	parts    pictureParts
	// look is the last findFile, for the snapshot look.snap.
	look struct {
		ok    bool
		snap  snapshot
		key   previewKey
		file  previewFile
		found bool
	}
}

// pictureMsg is the answer to the view's ask n.
type pictureMsg struct {
	n   uint64
	p   client.Preview
	err error
}

// viewItem is the message the view is on, where it is in the room in view
// (B19).
func (m *Shell) viewItem() (*paneData, *item) {
	v := &m.viewer
	p := m.panes[m.cur]
	if v.ref != m.cur || p == nil || m.viewRoom(m.cur) == nil {
		return nil, nil
	}
	items := m.items()
	if len(items) == 0 {
		return nil, nil
	}
	it := &items[index(items, v.key)]
	if it.key != v.key || it.block() {
		return nil, nil
	}
	return p, it
}

// findFile is the file of key k among item it's, read once per snapshot: a
// record may hold ten thousand (DESIGN §9.10).
func (m *Shell) findFile(p *paneData, it *item, k previewKey) (previewFile, bool) {
	l := &m.viewer.pic.look
	if s := it.snapshot(); !l.ok || l.snap != s || l.key != k {
		l.ok, l.snap, l.key, l.file, l.found = true, s, k, previewFile{}, false
		if it.hasFiles() {
			eachFile(p, it, func(f previewFile) {
				if f.key == k {
					l.file, l.found = f, true
				}
			})
		}
	}
	return l.file, l.found
}

// roomCopy is the room's picture of k, from url, where it is kept at its own
// size (B11).
func (m *Shell) roomCopy(k previewKey, url string) (client.Preview, bool) {
	// M4.3a, B22: a ready one is the room's too.
	o, e := m.previews[k], m.auto[k]
	if (o == nil || o.url != url) && (e == nil || e.url != url || e.state != autoReady) {
		return client.Preview{}, false
	}
	p, ok := m.pictures.Get(k)
	if !ok || p.Image == nil || p.Image.Bounds().Size() != p.Size {
		return client.Preview{}, false
	}
	return p, true
}

// viewFiles are the files of the view's message that it can show (B19):
// those p counts whose address the server lists now or that the room keeps
// at its own size, and the one the view is at.
func (m *Shell) viewFiles() []previewFile {
	p, it := m.viewItem()
	if it == nil {
		return nil
	}
	return m.filesToView(p, it)
}

// filesToView is viewFiles of item it of pane p.
func (m *Shell) filesToView(p *paneData, it *item) []previewFile {
	v := &m.viewer.pic
	at := v.on && m.viewer.ref == p.ref && m.viewer.key == it.key
	var out []previewFile
	held := false
	for _, f := range m.countedFiles(p, it) {
		is := at && f.key == v.key
		if _, kept := m.roomCopy(f.key, f.url); is || kept || m.serverHasPreview(p.srv, f.url) {
			out = append(out, f)
			held = held || is
		}
	}
	if at && !held {
		if f, ok := m.findFile(p, it, v.key); ok {
			i := slices.IndexFunc(out, func(o previewFile) bool { return o.card > f.card })
			if i < 0 {
				i = len(out)
			}
			out = slices.Insert(out, i, f)
		}
	}
	return out
}

// opensPicture reports whether `v` on the selected row shows the picture
// (M4.1e3, B1, B2): a message or notice with a file the view can show, on a
// terminal and a screen that show pictures, of a server from which one can
// be fetched. Whether `p` has it open in the room makes no difference.
func (m *Shell) opensPicture() bool {
	it := m.selItem()
	w, n := m.paneSize()
	p := m.panes[m.cur]
	i := m.cur.srv
	if it == nil || !it.viewable() || p == nil || w <= 0 || n <= 0 || !m.canShow() {
		return false
	}
	// B2: by ws:// from another machine nothing is fetched (§9.5), though
	// the server may list the address.
	if i < 0 || i >= len(m.servers) || addr.IsInsecure(m.servers[i].addr) {
		return false
	}
	return len(m.filesToView(p, it)) > 0
}

// askImageSupport asks the terminal how it draws pictures, the first time a
// picture is opened (M4.1e3, B5).
func (m *Shell) askImageSupport() tea.Cmd {
	if m.imageSupportAsked {
		return nil
	}
	m.imageSupportAsked = true // M3.12e1, B14
	return tea.RequestImageSupport
}

// viewText lets the view's picture go and cancels its ask: the view shows the
// text (B10, B13). The files are read again: its address may have left the
// server's list, and the room would ask for it by itself (M4.3a2, B10).
func (m *Shell) viewText() {
	v := &m.viewer.pic
	if v.on {
		m.readFilesAgain(v.key)
	}
	if v.ask != nil {
		v.ask.cancel()
		v.ask = nil
	}
	v.on, v.img, v.size, v.failed, v.parts = false, nil, image.Point{}, "", pictureParts{}
}

// dropViewPicture is viewText where the view is on a message of server i,
// whose session ended or was replaced (B15).
func (m *Shell) dropViewPicture(i int) {
	if m.viewer.pic.on && m.viewer.ref.srv == i {
		m.viewText()
	}
}

// showFile shows f in the view, the one shown before let go first (B10): the
// room's copy when it is at its own size (B11), else it waits for its fetch.
func (m *Shell) showFile(f previewFile) {
	m.viewText()
	v := &m.viewer.pic
	if f.key != v.key || f.url != v.url {
		v.zoom, v.atX, v.atY, v.dims = zoomWhole, 0, 0, image.Point{} // B11
	}
	v.on, v.key, v.url = true, f.key, f.url
	if p, ok := m.roomCopy(f.key, f.url); ok {
		m.holdPicture(p)
	}
}

// holdPicture takes p as the view's picture. One of other dimensions than
// the last starts whole (M3.12e2, B11).
func (m *Shell) holdPicture(p client.Preview) {
	v := &m.viewer.pic
	if v.dims != p.Size {
		v.zoom, v.atX, v.atY, v.dims = zoomWhole, 0, 0, p.Size
	}
	v.img, v.size = p.Image, p.Size
}

// askViewPicture asks for the view's picture where it waits and its server
// has no ask of the room's (B12).
func (m *Shell) askViewPicture() tea.Cmd {
	v := &m.viewer.pic
	if !v.on || v.img != nil || v.failed != "" || v.ask != nil {
		return nil
	}
	if p, ok := m.roomCopy(v.key, v.url); ok {
		m.holdPicture(p) // it came to the room (B11)
		return nil
	}
	srv := v.key.ref.srv
	if a := m.previewAsks[srv]; a != nil && !a.byItself {
		return nil
	}
	m.cancelByItself(srv) // M4.3a, B8, B9
	ctx, cancel := context.WithCancel(context.Background())
	m.askCount++
	n := m.askCount
	v.ask = &previewAsk{key: v.key, n: n, cancel: cancel}
	var fetch func() (client.Preview, error)
	if m.fetchPicture != nil {
		fetch = m.fetchPicture(srv, ctx, v.url)
	} else {
		fetch = m.servers[srv].session.FetchPicture(ctx, v.url)
	}
	return func() tea.Msg {
		p, err := fetch()
		return pictureMsg{n: n, p: p, err: err}
	}
}

// pictureDone applies the answer to the view's ask; one for an ask that was
// cancelled is dropped (B13). An address without a preview, and a session
// that ended, take the view to the text with no words (B15, B16).
func (m *Shell) pictureDone(msg pictureMsg) {
	v := &m.viewer.pic
	if v.ask == nil || v.ask.n != msg.n {
		return
	}
	v.ask.cancel()
	v.ask = nil
	switch {
	case errors.Is(msg.err, context.Canceled) || errors.Is(msg.err, client.ErrNoPreview):
		m.viewText()
	case msg.err != nil:
		v.failed = sanitize.Line(msg.err.Error()).String()
	default:
		m.holdPicture(msg.p)
	}
}

// checkViewPicture takes the view to the text once what it shows is gone
// (B15, B16): the view closed, the message deleted or out of the room in
// view, the file gone or with another URL, or no picture possible; and, but
// for a shown one, an address no longer listed.
func (m *Shell) checkViewPicture() {
	v := &m.viewer.pic
	if !v.on {
		return
	}
	if !slices.Contains(m.stack, modeView) || m.links != nil || !m.canShow() || m.viewer.ref != m.cur || m.viewRoom(m.cur) == nil {
		m.viewText()
		return
	}
	if p := m.panes[m.cur]; p == nil || p.view == nil && m.viewer.key.n == 0 {
		return // no view to look the message up in
	}
	p, it := m.viewItem()
	if it == nil {
		m.viewText()
		return
	}
	f, ok := m.findFile(p, it, v.key)
	if !ok || f.url != v.url || v.img == nil && !m.serverHasPreview(p.srv, v.url) {
		m.viewText()
		return
	}
	m.refreshView() // the text's last copy (B15)
}

// viewPictureKey is p in the view's text (B3): the file shown last, else the
// first.
func (m *Shell) viewPictureKey() tea.Cmd {
	files := m.viewFiles()
	switch {
	case len(files) == 0:
		return m.say("no preview in this message", stWarn)
	case !m.canShow():
		return m.say("no preview: this terminal can't show one", stWarn)
	}
	i := slices.IndexFunc(files, func(f previewFile) bool { return f.key == m.viewer.pic.key })
	m.showFile(files[max(i, 0)])
	return m.askImageSupport()
}

// pictureKey is a key on the view's picture (B4).
func (m *Shell) pictureKey(msg tea.KeyPressMsg, k string) tea.Cmd {
	if k == "ctrl+j" && !m.enhanced && m.returnLF() {
		k = "enter" // Return, where it sends \n
	}
	switch k {
	case "esc", "q", "v":
		if m.pictureMoves() {
			m.holdWheel() // M3.12e2, B15
		}
		m.viewText()
		m.pop()
	case "p":
		m.viewText()
	case "ctrl+c", "ctrl+l", "ctrl+t":
		cmd, _ := m.do(lookupAnywhere(k), k, msg)
		return cmd
	case "tab":
		m.stepPicture(1)
	case "shift+tab":
		m.stepPicture(-1)
	case "enter":
		if m.viewer.pic.failed != "" {
			m.viewer.pic.failed = "" // asked again after this update
			break
		}
		m.nextSize()
	default:
		m.pictureMoveKey(k)
	}
	return nil
}

// stepPicture goes by files from the one shown, round at the ends (B4).
func (m *Shell) stepPicture(by int) {
	files := m.viewFiles()
	i := slices.IndexFunc(files, func(f previewFile) bool { return f.key == m.viewer.pic.key })
	if len(files) < 2 || i < 0 {
		return
	}
	m.showFile(files[(i+by+len(files))%len(files)])
}

// pictureBox is the box of the view's picture on a screen of w by h cells
// (B6), and whether the picture is made smaller to fit it.
func (m *Shell) pictureBox(w, h int) (cols, rows int, smaller bool) {
	v := &m.viewer.pic
	// The first line and the status bar take a row each.
	maxC, maxR := max(min(w, maxBoxCells), 1), max(min(h-2, maxBoxCells), 1)
	cols, rows = boxIn(v.size, m.cell, maxC, maxR)
	return cols, rows, v.size.X > maxC*m.cell.X || v.size.Y > maxR*m.cell.Y
}

// overlayPicture draws the view's rows above the status bar: the first line
// (B5), and under it the picture's blank rows, or the loading or failure line
// (B7). Until the terminal said how it draws pictures it is loading.
func (m *Shell) overlayPicture(out []line, w, h int) {
	v := &m.viewer.pic
	for i := range h - 1 {
		out[i] = line{}.fit(w)
	}
	size, short := "", ""
	switch {
	case v.failed != "":
		out[1] = line{sp(sanitize.Line("no preview: "+v.failed), stWarn)}.fit(w)
	case v.img == nil || m.cell == (image.Point{}):
		out[1] = line{glyph(m.loadingWords(), stFaint)}.fit(w)
	default:
		g, ok := m.pictureGeom()
		_, _, smaller := m.pictureBox(w, h)
		switch {
		case ok && g.moves():
			size, short = pictureFar(g, m.glyphs().sep)
		case ok && g.zoom != zoomWhole:
			size = g.zoom.name()
		case smaller:
			size = zoomWhole.name()
		default:
			size = zoomActual.name()
		}
	}
	out[0] = m.pictureTitle(w, size, short).fit(w)
}

// pictureTitle is the first line of the picture (B5): the author, day and
// time, the file's name, its place among the message's and, at the right,
// size. Where that does not fit w cells the size goes first, then the reason
// for half-blocks is cut, then the time, then the author, then the name is
// cut. short is given for a picture that moves (M3.12e2, B6): it takes
// size's place first and stays.
func (m *Shell) pictureTitle(w int, size, short string) line {
	v := &m.viewer
	g := m.glyphs()
	name := sanitize.Line("")
	of := ""
	files := m.viewFiles()
	if i := slices.IndexFunc(files, func(f previewFile) bool { return f.key == v.pic.key }); i >= 0 {
		if c := files[i].card; c < len(v.msg.Cards) {
			name = v.msg.Cards[c].Title
		}
		if len(files) > 1 {
			of = g.sep + strconv.Itoa(i+1) + " of " + strconv.Itoa(len(files))
		}
	}
	sep := glyph(g.sep, stFaint)
	// The header as the text's; without the time it ends before the blanks
	// and the time.
	whole := append(slices.Clone(v.head), sep)
	author := append(slices.Clone(v.head[:max(len(v.head)-2, 0)]), sep)
	long, coarse := "", ""
	if m.halfBlocks {
		long, coarse = g.sep+"coarse: no graphics in this terminal", g.sep+"coarse"
	}
	// Each form drops one part more, and a dropped one never comes back.
	for _, f := range []struct {
		left         line
		reason, size string
	}{{whole, long, size}, {whole, long, short}, {whole, coarse, short}, {author, coarse, short}, {nil, coarse, short}} {
		l := append(slices.Clone(f.left), sp(name, stPlain), glyph(of+f.reason, stFaint))
		need := l.width()
		if f.size != "" {
			need += glyph(f.size, stFaint).text.Width() + 2
		}
		if need <= w {
			return rightOf(l, f.size, w)
		}
	}
	tail := glyph(of+coarse, stFaint)
	room := w
	if short != "" {
		room -= glyph(short, stFaint).text.Width() + 2
	}
	cut := sanitize.Fit(name, max(room-tail.text.Width(), 4))
	l := line{sp(cut, stPlain), tail}
	if short == "" {
		return l
	}
	if l.width() > room {
		l = l.fit(room) // the short part stays (B6)
	}
	return rightOf(l, short, w)
}

// rightOf is l with s at the right end of w cells.
func rightOf(l line, s string, w int) line {
	if s == "" {
		return l
	}
	gap := max(w-l.width()-glyph(s, stFaint).text.Width(), 0)
	return append(l.fit(l.width()+gap), glyph(s, stFaint))
}

// viewHints is the view's key hint, longest first (B8).
func (m *Shell) viewHints(g glyphs) []string {
	hints, _ := m.viewForms(g)
	return hints
}

// viewForms is viewHints, and how many of its forms, from the first, name
// all there is to do on a picture: the keys that move where it moves, and
// Enter for a next size or to try again (M3.12e2, B17).
func (m *Shell) viewForms(g glyphs) (hints []string, naming int) {
	v := &m.viewer.pic
	if !v.on {
		if m.canShow() && len(m.viewFiles()) > 0 {
			return []string{"p picture" + g.sep + "q close", "q close"}, 0
		}
		return []string{"q close"}, 0
	}
	if on, ok := m.pictureGeom(); ok {
		if _, more := on.after(); more {
			return largerHints(g, on, len(m.viewFiles()) > 1)
		}
	}
	full := []string{"p text" + g.sep + "q close", "q close"}
	if len(m.viewFiles()) > 1 {
		full = slices.Insert(full, 0, "Tab next"+g.sep+full[0])
	}
	if v.failed != "" {
		// Before each but the shortest.
		for i := range full[:len(full)-1] {
			full[i] = "Enter try again" + g.sep + full[i]
		}
		full = slices.Insert(full, len(full)-1, "Enter try again"+g.sep+"q close")
		return full, len(full) - 1
	}
	return full, 0
}

// pictureNames is how many of hints, from the first, name all there is to
// do on the view's picture (viewForms): 0 where there is no picture, and
// while other hints stand in the picture's place.
func (m *Shell) pictureNames(top mode, hints []string) int {
	if top != modeView || m.links != nil || !m.viewer.pic.on {
		return 0
	}
	forms, naming := m.viewForms(m.glyphs())
	if !slices.Equal(hints, forms) {
		return 0
	}
	return naming
}

// largerHints are the hints of a shown picture with more sizes than one,
// longest first (M3.12e2, B7): the keys that move where it does, Enter and
// the next size, and what M3.12e1's bar has. naming is viewForms's: with a
// picture that moves, the forms with its keys; else the forms with Enter.
func largerHints(g glyphs, on picGeom, files bool) (hints []string, naming int) {
	next, _ := on.after()
	enter, tab := "Enter "+next.next(), ""
	if files {
		tab = "Tab next"
	}
	join := func(parts ...string) string {
		return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), g.sep)
	}
	sized := []string{join(enter, tab, "p text", "q close"), join(enter, "p text", "q close"), join(enter, "q close")}
	if !on.moves() {
		sized = slices.Compact(sized)
		return append(sized, "q close"), len(sized)
	}
	keys := "h/j/k/l"
	if on.maxX() == 0 {
		keys = "j/k"
	}
	move := keys + " move"
	out := slices.Compact([]string{
		join(move, enter, tab, "p text", "q close"),
		join(move, enter, "p text", "q close"),
		join(move, enter, "q close"),
		join(keys, enter, "q close"),
	})
	naming = len(out)
	return slices.Compact(append(append(out, sized...), "q close")), naming
}
