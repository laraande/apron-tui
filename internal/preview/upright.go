package preview

import (
	"bytes"
	"image"
	"image/color"

	"github.com/laraande/apron-tui/internal/preview/exif"
)

// orientation is the EXIF orientation of a JPEG, 1 to 8: 1, as stored, for
// one with none, a broken one or another value. It looks at the first Exif
// segment's first directory only.
func orientation(data []byte) int {
	for marker, body := range segments(data) {
		if tiff, ok := bytes.CutPrefix(body, []byte("Exif\x00\x00")); ok && marker == 0xe1 {
			return exif.Orientation(tiff)
		}
	}
	return 1
}

// turned is a picture seen upright: each pixel is turned as it is asked
// for, so no second copy is made.
type turned struct {
	src image.Image
	o   int // the EXIF orientation, 2 to 8
}

// upright is img as orientation o says to show it.
func upright(img image.Image, o int) image.Image {
	if o < 2 || o > 8 {
		return img
	}
	return turned{img, o}
}

func (t turned) Bounds() image.Rectangle {
	b := t.src.Bounds()
	if t.o >= 5 { // on its side
		return image.Rect(0, 0, b.Dy(), b.Dx())
	}
	return image.Rect(0, 0, b.Dx(), b.Dy())
}

// from is the pixel of src that shows at (x, y).
func (t turned) from(x, y int) (int, int) {
	b := t.src.Bounds()
	right, bottom := b.Max.X-1, b.Max.Y-1
	switch t.o {
	case 2: // mirrored
		return right - x, y
	case 3: // half a turn
		return right - x, bottom - y
	case 4: // upside down
		return x, bottom - y
	case 5: // mirrored along the diagonal
		return y, x
	case 6: // a quarter turn clockwise
		return y, bottom - x
	case 7: // mirrored along the other diagonal
		return right - y, bottom - x
	default: // 8: a quarter turn the other way
		return right - y, x
	}
}

func (t turned) ColorModel() color.Model { return t.src.ColorModel() }

func (t turned) At(x, y int) color.Color {
	if !(image.Point{x, y}).In(t.Bounds()) {
		return t.src.ColorModel().Convert(color.Transparent)
	}
	return t.src.At(t.from(x, y))
}

// RGBA64At lets a drawer read a pixel without an allocation.
func (t turned) RGBA64At(x, y int) color.RGBA64 {
	if !(image.Point{x, y}).In(t.Bounds()) {
		return color.RGBA64{}
	}
	sx, sy := t.from(x, y)
	if s, ok := t.src.(image.RGBA64Image); ok {
		return s.RGBA64At(sx, sy)
	}
	r, g, b, a := t.src.At(sx, sy).RGBA()
	return color.RGBA64{uint16(r), uint16(g), uint16(b), uint16(a)}
}
