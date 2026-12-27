package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
)

// The picture of `share … picture`: large enough for several rows and
// columns of cells, on a high-resolution screen too, since a client may
// draw a smaller one at its own size.
const pictureWidth, pictureHeight = 320, 192

// pictureColors are its four areas: the top left and right quarters, then
// the bottom ones. `see … in COLOR` names each (see nearest).
var pictureColors = color.Palette{
	color.RGBA{0xe0, 0x20, 0x20, 0xff}, // red
	color.RGBA{0x20, 0xc0, 0x20, 0xff}, // green
	color.RGBA{0x20, 0x40, 0xe0, 0xff}, // blue
	color.RGBA{0xe0, 0xe0, 0x20, 0xff}, // yellow
}

// pictureFile is that picture as a PNG file.
func pictureFile() ([]byte, error) {
	img := image.NewPaletted(image.Rect(0, 0, pictureWidth, pictureHeight), pictureColors)
	for y := range pictureHeight {
		for x := range pictureWidth {
			img.SetColorIndex(x, y, uint8(2*(2*y/pictureHeight)+2*x/pictureWidth))
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
