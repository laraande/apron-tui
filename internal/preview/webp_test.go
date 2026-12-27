package preview

// WebP pictures made in the tests, one color each: Go can't write WebP.

import (
	"encoding/binary"
	"slices"
)

// bitWriter writes a lossless WebP's bits, the lowest first.
type bitWriter struct {
	b    []byte
	bits uint64
	n    int
}

func (w *bitWriter) put(v, n int) {
	w.bits |= uint64(v) << w.n
	for w.n += n; w.n >= 8; w.n -= 8 {
		w.b = append(w.b, byte(w.bits))
		w.bits >>= 8
	}
}

// tree is a full Huffman tree of size symbols: the first of them have codes
// of bits-1 bits and the rest of bits. It has the largest tables that size
// symbols can cost.
type tree struct{ size, bits int }

var (
	greens   = tree{256 + 24, 9}         // and the lengths of copies
	cached   = tree{256 + 24 + 2048, 12} // with the largest color cache
	channel  = tree{256, 8}
	distance = tree{40, 6}
)

// symbol writes v of t, the highest bit first.
func (w *bitWriter) symbol(t tree, v int) {
	n := t.bits
	if short := 1<<n - t.size; v < short {
		n--
	} else {
		v += short
	}
	for n--; n >= 0; n-- {
		w.put(v>>n&1, 1)
	}
}

// tree writes t: its codes' lengths, themselves in codes of 0 for "the last
// one again" (16), 10 for bits-1 and 11 for bits.
func (w *bitWriter) tree(t tree) {
	w.put(0, 1)
	w.put(15, 4)
	for _, l := range []int{17, 18, 0, 1, 2, 3, 4, 5, 16, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15} {
		switch l {
		case 16:
			w.put(1, 3)
		case t.bits - 1, t.bits:
			w.put(2, 3)
		default:
			w.put(0, 3)
		}
	}
	w.put(0, 1)
	short := 1<<t.bits - t.size
	for i, left := range []int{short, t.size - short} {
		for left > 0 {
			w.put(1|i<<1, 2)
			for left--; left >= 3; {
				again := min(left, 6)
				w.put(0, 1)
				w.put(again-3, 2)
				left -= again
			}
		}
	}
}

// group writes the five trees of a group.
func (w *bitWriter) group(green tree) {
	for _, t := range []tree{green, channel, channel, channel, distance} {
		w.tree(t)
	}
}

func (w *bitWriter) pixel(green tree, r, g int) {
	w.symbol(green, g)
	w.symbol(channel, r)
	w.symbol(channel, 0)
	w.symbol(channel, 0)
}

// pixels writes n black pixels, as copies of 4096 where it can.
func (w *bitWriter) pixels(green tree, n int) {
	w.pixel(green, 0, 0)
	for n--; n >= 4096; n -= 4096 {
		w.symbol(green, 256+23)
		w.put(1023, 10)
		w.symbol(distance, 1)
	}
	for range n {
		w.pixel(green, 0, 0)
	}
}

// inner writes a picture inside the picture: tiles, or a palette.
func (w *bitWriter) inner(n int) {
	w.put(0, 1)
	w.group(greens)
	w.pixels(greens, n)
}

// losslessBits is a lossless picture without its header. A costly one makes
// the decoder allocate the most: a palette of 16 colors, so a second copy,
// two kinds of tiles, and 2600 groups of full Huffman trees.
func losslessBits(width, height int, costly bool) []byte {
	w := &bitWriter{}
	tiles := func() int { return (width + 3) / 4 * ((height + 3) / 4) }
	green := greens
	if costly {
		for kind := range 2 {
			w.put(1, 1)
			w.put(kind, 2)
			w.put(0, 3)
			w.inner(tiles())
		}
		w.put(1, 1)
		w.put(3, 2)
		w.put(15, 8)
		w.inner(16)
		width = (width + 1) / 2
	}
	w.put(0, 1)
	groups := 1
	if costly {
		green = cached
		w.put(1, 1)
		w.put(11, 4)
		w.put(1, 1)
		w.put(0, 3)
		w.put(0, 1)
		w.group(greens)
		groups = min(2600, tiles())
		for i := range groups {
			w.pixel(greens, i>>8, i&255)
		}
		if rest := tiles() - groups; rest > 0 {
			w.pixels(greens, rest)
		}
	} else {
		w.put(0, 2)
	}
	for range groups {
		w.group(green)
	}
	w.pixels(green, width*height)
	w.put(0, 7)
	return w.b
}

func losslessWebP(width, height int, costly bool) []byte {
	head := webpLosslessHeader(uint32(width), uint32(height))[20:25]
	return riffOf(chunkOf("VP8L", append(slices.Clip(head), losslessBits(width, height, costly)...)...))
}

// lossyFrame is a lossy picture of zeros. The bytes of each of its two parts
// are more than the picture's blocks need.
func lossyFrame(width, height int) []byte {
	head := webpLossyHeader(uint16(width), uint16(height))[20:30]
	part := (width+15)/16*((height+15)/16)*4 + 100
	head[0] |= byte(part << 5)
	head[1], head[2] = byte(part>>3), byte(part>>11)
	return chunkOf("VP8 ", append(slices.Clip(head), make([]byte, 2*part)...)...)
}

// alphaWebP is a lossy picture with a compressed alpha, costly or not.
func alphaWebP(width, height int, costly bool) []byte {
	return riffOf(webpCanvas(1<<4, uint32(width), uint32(height)),
		chunkOf("ALPH", append([]byte{1}, losslessBits(width, height, costly)...)...), lossyFrame(width, height))
}

// overstated is alphaWebP, a costly one, with a lossy picture of a few hundred
// bytes that states 128 MiB, in the eight parts that the decoder takes at most.
func overstated(width, height int) []byte {
	const size = 8<<24 - 1000
	frame := lossyFrame(width, height)[8:18]
	frame[0], frame[1], frame[2] = frame[0]&31, 200>>3, 0 // a first part of 200 bytes
	for range 200 + 7*3 {                                 // ones: eight parts, each of the most bytes
		frame = append(frame, 0xff)
	}
	lossy := chunkOf("VP8 ", frame...)
	b := riffOf(webpCanvas(1<<4, uint32(width), uint32(height)),
		chunkOf("ALPH", append([]byte{1}, losslessBits(width, height, true)...)...), lossy)
	at := len(b) - len(lossy)
	binary.LittleEndian.PutUint32(b[4:], uint32(at+size))
	binary.LittleEndian.PutUint32(b[at+4:], size)
	return b
}

// statedWebP is the headers of a WebP whose first chunk has that name, and
// which states so many bytes.
func statedWebP(chunk string, width, height uint16, stated uint32) []byte {
	b := riffOf(webpLossyHeader(width, height)[12:])
	copy(b[12:], chunk)
	binary.LittleEndian.PutUint32(b[4:], stated)
	return b
}
