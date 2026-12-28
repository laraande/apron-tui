package ui

import (
	"cmp"
	"image"
	"image/color"
	"math"
	"slices"
	"strconv"

	tea "charm.land/bubbletea/v2"
)

// The view's picture larger than whole (docs/DESIGN.md §8.10; slice
// M3.12e2, brief docs/briefs/M3.12e2.md): the sizes Enter goes round, the
// place on a picture larger than the screen, and what Bubble Tea is given to
// draw. Nothing here reads a picture's pixels but Bubble Tea, through piece.

// zoom is a size of the view's picture, in Enter's order (B1).
type zoom int

const (
	zoomWhole  zoom = iota // as M3.12e1 draws it
	zoomWidth              // as wide as the screen
	zoomActual             // one of its pixels to one of the screen
)

// name is the size on the first line, next the size after Enter in the
// status bar.
func (z zoom) name() string { return [...]string{"whole picture", "full width", "actual size"}[z] }
func (z zoom) next() string { return [...]string{"whole", "full width", "actual size"}[z] }

// pictureSizes are the sizes of a picture of size pixels on a screen of w by
// h cells (B1): the whole, and each of the other two only where it is more
// than 1.1 times as large as the size before it, and, for the full width,
// actual size more than 1.1 times as large as it.
func pictureSizes(size, cell image.Point, w, h int) []zoom {
	out := []zoom{zoomWhole}
	sx, sy := int64(size.X), int64(size.Y)
	if sx <= 0 || sy <= 0 || cell.X <= 0 || cell.Y <= 0 {
		return out
	}
	maxC, maxR := int64(max(min(w, maxBoxCells), 1)), int64(max(min(h-2, maxBoxCells), 1))
	// The whole's scale is the least of these three.
	whole := [...][2]int64{{1, 1}, {maxC * int64(cell.X), sx}, {maxR * int64(cell.Y), sy}}
	wide := int64(w) * int64(cell.X) // the full width's pixels: its scale is wide/sx
	larger := func(num, den int64) bool {
		return slices.ContainsFunc(whole[:], func(f [2]int64) bool { return num*f[1]*10 > f[0]*den*11 })
	}
	if larger(wide, sx) && sx*10 > wide*11 {
		return append(out, zoomWidth, zoomActual)
	}
	if larger(1, 1) {
		out = append(out, zoomActual)
	}
	return out
}

// resolveZoom is the size shown where chosen was asked for (B10): itself
// where it is one of the sizes, else the one it now is about as large as.
func resolveZoom(chosen zoom, sizes []zoom, size, cell image.Point, w int) zoom {
	switch {
	case slices.Contains(sizes, chosen):
		return chosen
	case chosen == zoomActual:
		return sizes[len(sizes)-1]
	case slices.Contains(sizes, zoomActual) && int64(size.X)*10 <= int64(w)*int64(cell.X)*11:
		return zoomActual
	}
	return zoomWhole
}

// picGeom is the view's picture as it is on screen.
type picGeom struct {
	zoom  zoom
	sizes []zoom
	size  image.Point // the picture's pixels
	cell  image.Point
	// dw and dh are the pixels it is drawn at, cols and rows the cells.
	dw, dh       float64
	cols, rows   int
	viewW, viewH int // the screen's columns and the picture rows
	x, y         int // the cell of the picture at the top left
}

func (g picGeom) maxX() int   { return max(g.cols-g.viewW, 0) }
func (g picGeom) maxY() int   { return max(g.rows-g.viewH, 0) }
func (g picGeom) moves() bool { return g.maxX() > 0 || g.maxY() > 0 }

// after is the size Enter goes on to, and whether there is another (B3).
func (g picGeom) after() (zoom, bool) {
	i := slices.Index(g.sizes, g.zoom)
	return g.sizes[(i+1)%len(g.sizes)], len(g.sizes) > 1
}

// pictureGeom is the view's picture on screen: none while it waits, loads or
// failed, nor in a terminal too small to draw the room (B16).
func (m *Shell) pictureGeom() (picGeom, bool) {
	v := &m.viewer.pic
	w, h := m.width, m.height
	if !v.on || v.img == nil || m.cell == (image.Point{}) || m.welcome || w < minWidth || h < minHeight {
		return picGeom{}, false
	}
	g := picGeom{size: v.size, cell: m.cell, viewW: w, viewH: h - 2, sizes: pictureSizes(v.size, m.cell, w, h)}
	g.zoom = resolveZoom(v.zoom, g.sizes, v.size, m.cell, w)
	sx, sy := max(v.size.X, 1), max(v.size.Y, 1)
	switch g.zoom {
	case zoomWhole:
		g.cols, g.rows, _ = m.pictureBox(w, h)
		return g, true
	case zoomWidth:
		wide := w * m.cell.X
		g.dw, g.dh = float64(wide), float64(sy)*float64(wide)/float64(sx)
		g.cols, g.rows = w, max(ceilQuo(sy*wide, sx*m.cell.Y), 1)
	case zoomActual:
		g.dw, g.dh = float64(sx), float64(sy)
		g.cols, g.rows = ceilQuo(sx, m.cell.X), ceilQuo(sy, m.cell.Y)
	}
	scale := g.dw / float64(sx)
	at := func(px float64, cell, most int) int {
		return min(max(int(math.Round(px*scale/float64(cell))), 0), most)
	}
	g.x, g.y = at(v.atX, m.cell.X, g.maxX()), at(v.atY, m.cell.Y, g.maxY())
	return g, true
}

func ceilQuo(a, b int) int { return (a + b - 1) / b }

// pictureMoves reports whether a shown picture has something to move over.
func (m *Shell) pictureMoves() bool {
	g, ok := m.pictureGeom()
	return ok && g.moves()
}

// keepPlace makes the size and the place on screen the remembered ones
// (B10), the place in the picture's own pixels.
func (m *Shell) keepPlace(g picGeom) {
	v := &m.viewer.pic
	v.zoom, v.atX, v.atY = g.zoom, 0, 0
	if g.zoom != zoomWhole {
		per := float64(g.size.X) / g.dw // picture pixels a drawn one
		v.atX, v.atY = float64(g.x*g.cell.X)*per, float64(g.y*g.cell.Y)*per
	}
}

// nextSize is Enter on a shown picture (B3): the next size, round to the
// whole, which starts at the top left; else the place stays.
func (m *Shell) nextSize() {
	g, ok := m.pictureGeom()
	if !ok {
		return
	}
	next, more := g.after()
	if !more {
		return
	}
	m.keepPlace(g)
	v := &m.viewer.pic
	v.zoom = next
	if next == zoomWhole {
		v.atX, v.atY = 0, 0
		return
	}
	if on, ok := m.pictureGeom(); ok {
		m.keepPlace(on)
	}
}

// movePicture moves by dx columns and dy rows, as far as the edges (B4).
func (m *Shell) movePicture(dx, dy int) {
	g, ok := m.pictureGeom()
	if !ok {
		return
	}
	x, y := min(max(g.x+dx, 0), g.maxX()), min(max(g.y+dy, 0), g.maxY())
	if x != g.x || y != g.y {
		g.x, g.y = x, y
		m.keepPlace(g)
	}
}

// pictureMoveKey is a key that moves over the picture (B4).
func (m *Shell) pictureMoveKey(k string) {
	page := max(m.height-4, 1) // the picture rows less two
	const end = 1 << 40
	switch k {
	case "j", "down":
		m.movePicture(0, 2)
	case "k", "up":
		m.movePicture(0, -2)
	case "l", "right":
		m.movePicture(4, 0)
	case "h", "left":
		m.movePicture(-4, 0)
	case "space", "pgdown":
		m.movePicture(0, page)
	case "b", "pgup":
		m.movePicture(0, -page)
	case "g":
		m.movePicture(0, -end)
	case "G":
		m.movePicture(0, end)
	}
}

// pictureFar is how far the picture was moved, long for the first line and
// short (B5, B6); empty where it does not move.
func pictureFar(g picGeom, sep string) (long, short string) {
	part := func(at, most int, word, arrow string) {
		if most == 0 {
			return
		}
		// Rounded, but 0% only at the very start and 100% only at the end.
		p := (200*at + most) / (2 * most)
		switch {
		case p == 0 && at > 0:
			p = 1
		case p == 100 && at < most:
			p = 99
		}
		n := strconv.Itoa(p) + "%"
		if long != "" {
			long, short = long+", ", short+" "
		}
		long, short = long+n+" "+word, short+n+arrow
	}
	part(g.y, g.maxY(), "down", "↓")
	part(g.x, g.maxX(), "across", "→")
	if long != "" {
		long = g.zoom.name() + sep + long
	}
	return long, short
}

// piece is a part of the view's picture at a size (B12, B14): the pixels of
// r of the picture drawn dw by dh pixels, read from img when Bubble Tea
// sends it. Where the picture ends inside r the rest is blank.
type piece struct {
	img    image.Image
	r      image.Rectangle
	dw, dh float64
}

func (p *piece) ColorModel() color.Model { return color.RGBA64Model }
func (p *piece) Bounds() image.Rectangle { return image.Rect(0, 0, p.r.Dx(), p.r.Dy()) }
func (p *piece) At(x, y int) color.Color { return p.RGBA64At(x, y) }

// RGBA64At is a pixel, smoothed as Bubble Tea smooths the whole: the mean of
// at most 3 by 3 samples (fitImage in its image_render.go).
func (p *piece) RGBA64At(x, y int) color.RGBA64 {
	b := p.img.Bounds()
	sw, sh := float64(b.Dx()), float64(b.Dy())
	fx, fy := sw/p.dw, sh/p.dh // picture pixels a drawn one
	nx, ny := min(max(int(math.Ceil(fx)), 1), 3), min(max(int(math.Ceil(fy)), 1), 3)
	fast, _ := p.img.(image.RGBA64Image)
	var r, g, bl, a, n uint64
	for j := range ny {
		sy := (float64(p.r.Min.Y+y) + (float64(j)+0.5)/float64(ny)) * fy
		if sy >= sh {
			continue
		}
		for i := range nx {
			sx := (float64(p.r.Min.X+x) + (float64(i)+0.5)/float64(nx)) * fx
			if sx >= sw {
				continue
			}
			var c color.RGBA64
			if fast != nil {
				c = fast.RGBA64At(b.Min.X+int(sx), b.Min.Y+int(sy))
			} else {
				cr, cg, cb, ca := p.img.At(b.Min.X+int(sx), b.Min.Y+int(sy)).RGBA()
				c = color.RGBA64{R: uint16(cr), G: uint16(cg), B: uint16(cb), A: uint16(ca)} //nolint:gosec // 16 bits
			}
			r, g, bl, a, n = r+uint64(c.R), g+uint64(c.G), bl+uint64(c.B), a+uint64(c.A), n+1
		}
	}
	if n == 0 {
		return color.RGBA64{}
	}
	return color.RGBA64{R: uint16(r / n), G: uint16(g / n), B: uint16(bl / n), A: uint16(a / n)} //nolint:gosec // means of 16 bits
}

// pieceKey is what the pieces held were cut for: another one lets them all
// go. With cutOut (sixel and iTerm2, B13) the place is part of it.
type pieceKey struct {
	zoom         zoom
	viewW, viewH int
	cell         image.Point
	dw, dh       float64
	cutOut       bool
	x, y         int
}

// heldPiece is a piece that was on screen, by its place in the grid.
type heldPiece struct {
	col, row int
	img      *piece
	seen     uint64 // the last frame that showed it
}

// pictureParts are the pieces, or the cut-out, of an enlarged picture.
type pictureParts struct {
	key   pieceKey
	held  []heldPiece // by row, then column
	frame uint64
}

// cut is the piece of g that covers the cells r of the picture at its size.
func (m *Shell) cut(g picGeom, r image.Rectangle) *piece {
	px := image.Rect(r.Min.X*g.cell.X, r.Min.Y*g.cell.Y, r.Max.X*g.cell.X, r.Max.Y*g.cell.Y)
	return &piece{img: m.viewer.pic.img, r: px, dw: g.dw, dh: g.dh}
}

// pictureImages is what Bubble Tea draws of the view's picture, over the
// blank rows under the first line: the whole in one box (B6 of M3.12e1);
// larger, the pieces on screen and, with an empty clip so that they stay
// sent, those seen last (B12), or one cut-out of what is on screen (B13).
// Each is the same value over frames.
func (m *Shell) pictureImages() []tea.Image {
	v := &m.viewer.pic
	g, ok := m.pictureGeom()
	if !ok || g.zoom == zoomWhole {
		v.parts = pictureParts{}
		if !ok {
			return nil
		}
		clip := image.Rect(0, 1, g.cols, 1+g.rows)
		return []tea.Image{{Image: v.img, Y: 1, Width: g.cols, Height: g.rows, Clip: &clip}}
	}
	seen := image.Rect(g.x, g.y, min(g.x+g.viewW, g.cols), min(g.y+g.viewH, g.rows))
	key := pieceKey{zoom: g.zoom, viewW: g.viewW, viewH: g.viewH, cell: g.cell, dw: g.dw, dh: g.dh, cutOut: m.imagesOver}
	// The grid: a piece is at most a quarter of the screen each way.
	pw, ph := min((g.viewW+3)/4, maxBoxCells), min((g.viewH+3)/4, maxBoxCells)
	if m.imagesOver {
		key.x, key.y = g.x, g.y
		pw, ph = 0, 0
	}
	parts := &v.parts
	if parts.key != key {
		*parts = pictureParts{key: key}
	}
	if m.imagesOver {
		if len(parts.held) == 0 {
			parts.held = []heldPiece{{img: m.cut(g, seen)}}
		}
		clip := image.Rect(0, 1, seen.Dx(), 1+seen.Dy())
		return []tea.Image{{Image: parts.held[0].img, Y: 1, Width: seen.Dx(), Height: seen.Dy(), Clip: &clip}}
	}
	cells := func(col, row int) image.Rectangle {
		return image.Rect(col*pw, row*ph, min((col+1)*pw, g.cols), min((row+1)*ph, g.rows))
	}
	parts.frame++
	for row := seen.Min.Y / ph; row*ph < seen.Max.Y; row++ {
		for col := seen.Min.X / pw; col*pw < seen.Max.X; col++ {
			i, found := slices.BinarySearchFunc(parts.held, image.Pt(col, row), func(p heldPiece, at image.Point) int {
				return cmp.Or(cmp.Compare(p.row, at.Y), cmp.Compare(p.col, at.X))
			})
			if !found {
				parts.held = slices.Insert(parts.held, i, heldPiece{col: col, row: row, img: m.cut(g, cells(col, row))})
			}
			parts.held[i].seen = parts.frame
		}
	}
	letPiecesGo(parts, cells, g.viewW*g.viewH)
	view := image.Rect(0, 1, g.viewW, 1+g.viewH)
	out := make([]tea.Image, 0, len(parts.held))
	for _, p := range parts.held {
		r := cells(p.col, p.row)
		clip := image.Rectangle{}
		if p.seen == parts.frame {
			clip = view
		}
		out = append(out, tea.Image{Image: p.img, X: r.Min.X - g.x, Y: 1 + r.Min.Y - g.y, Width: r.Dx(), Height: r.Dy(), Clip: &clip})
	}
	return out
}

// letPiecesGo keeps, of the pieces out of sight, those seen last, as many as
// have together no more than most cells (B12).
func letPiecesGo(parts *pictureParts, cells func(col, row int) image.Rectangle, most int) {
	var out []heldPiece
	for _, p := range parts.held {
		if p.seen != parts.frame {
			out = append(out, p)
		}
	}
	slices.SortStableFunc(out, func(a, b heldPiece) int { return cmp.Compare(b.seen, a.seen) })
	drop := map[*piece]bool{}
	sum := 0
	for _, p := range out {
		r := cells(p.col, p.row)
		if sum += r.Dx() * r.Dy(); sum > most {
			drop[p.img] = true
		}
	}
	parts.held = slices.DeleteFunc(parts.held, func(p heldPiece) bool { return drop[p.img] })
}
