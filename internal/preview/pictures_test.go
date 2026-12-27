package preview

// Pictures made in the tests.

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"slices"
	"testing"
)

func gradient(w, h int) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			m.SetRGBA(x, y, color.RGBA{uint8(x), uint8(y), uint8(x + y), 255})
		}
	}
	return m
}

func pngOf(tb testing.TB, m image.Image) []byte {
	tb.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		tb.Fatal(err)
	}
	return b.Bytes()
}

func jpegOf(tb testing.TB, m image.Image) []byte {
	tb.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, m, &jpeg.Options{Quality: 100}); err != nil {
		tb.Fatal(err)
	}
	return b.Bytes()
}

var palette = color.Palette{color.Black, color.White, color.RGBA{255, 0, 0, 255}}

// gifOf is a GIF of the screen's size with one frame for each rectangle,
// the n-th filled with color n+1.
func gifOf(tb testing.TB, screen image.Point, frames ...image.Rectangle) []byte {
	tb.Helper()
	g := &gif.GIF{Config: image.Config{ColorModel: palette, Width: screen.X, Height: screen.Y}}
	for i, r := range frames {
		m := image.NewPaletted(r, palette)
		for j := range m.Pix {
			m.Pix[j] = uint8(i%2 + 1)
		}
		g.Image = append(g.Image, m)
		g.Delay = append(g.Delay, 0)
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, g); err != nil {
		tb.Fatal(err)
	}
	return b.Bytes()
}

// progressive is a gray progressive JPEG whose first scan is sent passes
// times.
func progressive(w, h, passes int) []byte { return progressiveOf(w, h, passes, 0x11) }

// progressiveOf is a progressive JPEG with a component for each sampling
// factor, whose first scan is sent passes times: all its content is the DC
// of each block, zero. One of four components says it is CMYK, as Go asks.
func progressiveOf(w, h, passes int, sampling ...byte) []byte {
	segment := func(b []byte, marker byte, body ...byte) []byte {
		b = append(b, 0xff, marker)
		b = binary.BigEndian.AppendUint16(b, uint16(len(body)+2))
		return append(b, body...)
	}
	b := []byte{0xff, 0xd8}
	if len(sampling) == 4 {
		b = segment(b, 0xee, append([]byte("Adobe"), make([]byte, 7)...)...)
	}
	b = segment(b, 0xdb, append([]byte{0}, bytes.Repeat([]byte{1}, 64)...)...)
	n := byte(len(sampling))
	frame := []byte{8, byte(h >> 8), byte(h), byte(w >> 8), byte(w), n}
	scan := []byte{n}
	maxH, maxV, inUnit := 1, 1, 0
	for i, hv := range sampling {
		frame = append(frame, byte(i+1), hv, 0)
		scan = append(scan, byte(i+1), 0)
		maxH, maxV = max(maxH, int(hv>>4)), max(maxV, int(hv&15))
		inUnit += int(hv>>4) * int(hv&15)
	}
	scan = append(scan, 0, 0, 0)
	b = segment(b, 0xc2, frame...)
	// One DC code, of one bit, for the difference 0.
	b = segment(b, 0xc4, append(append([]byte{0, 1}, make([]byte, 15)...), 0)...)
	blocks := ((w + 8*maxH - 1) / (8 * maxH)) * ((h + 8*maxV - 1) / (8 * maxV)) * inUnit
	bits := make([]byte, blocks/8)
	if rest := blocks % 8; rest != 0 {
		bits = append(bits, 0xff>>rest)
	}
	for range passes {
		b = segment(b, 0xda, scan...)
		b = append(b, bits...)
	}
	return append(b, 0xff, 0xd9)
}

// late is a PNG with an empty chunk, which Go's decoder skips, before its
// header.
func late(data []byte) []byte {
	chunk := binary.BigEndian.AppendUint32([]byte("\x00\x00\x00\x00abCd"), crc32.ChecksumIEEE([]byte("abCd")))
	return slices.Concat(data[:8], chunk, data[8:])
}

// interlacedGIF is a GIF of one interlaced frame.
func interlacedGIF(tb testing.TB, w, h int) []byte {
	tb.Helper()
	b := gifOf(tb, image.Pt(w, h), image.Rect(0, 0, w, h))
	const frame = 13 + 3*4 // after the header and four colors
	if b[frame] != ',' {
		tb.Fatal("no frame there")
	}
	b[frame+9] |= 1 << 6
	return b
}

// blankPNG is a PNG of zeros, with depth bits a channel, interlaced or not.
func blankPNG(w, h int, depth, interlace byte) []byte {
	passes := [][4]int{{0, 0, 1, 1}} // the first column and row, and the steps
	if interlace != 0 {
		passes = [][4]int{{0, 0, 8, 8}, {4, 0, 8, 8}, {0, 4, 4, 8}, {2, 0, 4, 4}, {0, 2, 2, 4}, {1, 0, 2, 2}, {0, 1, 1, 2}}
	}
	n := 0
	for _, p := range passes {
		if cols, rows := (w-p[0]+p[2]-1)/p[2], (h-p[1]+p[3]-1)/p[3]; cols > 0 && rows > 0 {
			n += rows * (1 + cols*int(depth)/2)
		}
	}
	var idat bytes.Buffer
	idat.WriteString("IDAT")
	z := zlib.NewWriter(&idat)
	for block := make([]byte, 1<<16); n > 0; n -= len(block) {
		block = block[:min(n, len(block))]
		_, _ = z.Write(block)
	}
	z.Close()
	b := pngHeaderOf(uint32(w), uint32(h), depth, interlace)
	for _, c := range [][]byte{idat.Bytes(), []byte("IEND")} {
		b = binary.BigEndian.AppendUint32(b, uint32(len(c)-4))
		b = append(b, c...)
		b = binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(c))
	}
	return b
}

// The headers below state a size and hold no pixels.

func pngHeader(w, h uint32) []byte { return pngHeaderOf(w, h, 8, 0) }

func pngHeaderOf(w, h uint32, depth, interlace byte) []byte {
	ihdr := []byte("IHDR")
	ihdr = binary.BigEndian.AppendUint32(ihdr, w)
	ihdr = binary.BigEndian.AppendUint32(ihdr, h)
	ihdr = append(ihdr, depth, 6, 0, 0, interlace) // RGBA
	b := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0d")
	b = append(b, ihdr...)
	b = binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(ihdr))
	return b
}

func jpegHeader(w, h uint16) []byte {
	return []byte{
		0xff, 0xd8, 0xff, 0xc0, 0, 11, 8, byte(h >> 8), byte(h), byte(w >> 8), byte(w), 1, 1, 0x11, 0,
		0xff, 0xda, 0, 8, 1, 1, 0, 0, 0x3f, 0, // Go reads the size up to the first scan
	}
}

func gifHeader(w, h uint16) []byte {
	b := []byte("GIF89a")
	b = binary.LittleEndian.AppendUint16(b, w)
	b = binary.LittleEndian.AppendUint16(b, h)
	return append(b, 0, 0, 0, ';')
}

func riffOf(chunks ...[]byte) []byte {
	body := []byte("WEBP")
	for _, c := range chunks {
		body = append(body, c...)
	}
	b := binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(len(body)))
	return append(b, body...)
}

func chunkOf(id string, data ...byte) []byte {
	b := binary.LittleEndian.AppendUint32([]byte(id), uint32(len(data)))
	b = append(b, data...)
	if len(data)%2 == 1 {
		b = append(b, 0)
	}
	return b
}

func webpLossyHeader(w, h uint16) []byte {
	frame := []byte{0x10, 0, 0, 0x9d, 0x01, 0x2a}
	frame = binary.LittleEndian.AppendUint16(frame, w)
	frame = binary.LittleEndian.AppendUint16(frame, h)
	return riffOf(chunkOf("VP8 ", frame...))
}

func webpLosslessHeader(w, h uint32) []byte {
	return riffOf(chunkOf("VP8L", binary.LittleEndian.AppendUint32([]byte{0x2f}, (w-1)|(h-1)<<14)...))
}

func webpCanvas(flags byte, w, h uint32) []byte {
	w, h = w-1, h-1
	return chunkOf("VP8X", flags, 0, 0, 0, byte(w), byte(w>>8), byte(w>>16), byte(h), byte(h>>8), byte(h>>16))
}

// animated is an animated WebP: a canvas, the animation chunk and a frame.
func animated() []byte {
	return riffOf(webpCanvas(2, 4, 4), chunkOf("ANIM", 0, 0, 0, 0, 0, 0), chunkOf("ANMF", make([]byte, 16)...))
}

// withExif is j with an APP1 Exif segment holding tiff after its start.
func withExif(j, tiff []byte) []byte {
	b := []byte{0xff, 0xd8, 0xff, 0xe1}
	b = binary.BigEndian.AppendUint16(b, uint16(len(tiff)+8))
	b = append(b, "Exif\x00\x00"...)
	b = append(b, tiff...)
	return append(b, j[2:]...)
}

// tiffOf is a TIFF header and a first directory of one entry.
func tiffOf(order binary.AppendByteOrder, tag, kind uint16, count uint32, value uint16) []byte {
	b := []byte("II")
	if order == binary.BigEndian {
		b = []byte("MM")
	}
	b = order.AppendUint16(b, 42)
	b = order.AppendUint32(b, 8)
	b = order.AppendUint16(b, 1)
	b = order.AppendUint16(b, tag)
	b = order.AppendUint16(b, kind)
	b = order.AppendUint32(b, count)
	b = order.AppendUint16(b, value)
	b = order.AppendUint16(b, 0)
	return order.AppendUint32(b, 0)
}
