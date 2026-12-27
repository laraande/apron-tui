package preview

import (
	"encoding/binary"
	"image"
	"iter"
)

// segments are the markers of a JPEG, with what each holds, up to the
// picture's data. It skips what Go's decoder skips to find the next marker.
func segments(data []byte) iter.Seq2[byte, []byte] {
	return func(yield func(byte, []byte) bool) {
		for i := 2; i+2 <= len(data); {
			if data[i] != 0xff { // a stray byte
				i++
				continue
			}
			marker := data[i+1]
			i += 2
			if marker == 0 { // stray too
				continue
			}
			for marker == 0xff && i < len(data) { // fill bytes
				marker = data[i]
				i++
			}
			if marker >= 0xd0 && marker <= 0xd7 { // a restart, with no length
				continue
			}
			// The picture's data, its end, or a marker Go refuses.
			if marker == 0xda || marker == 0xd9 || marker < 0xc0 || i+2 > len(data) {
				return
			}
			end := i + int(binary.BigEndian.Uint16(data[i:]))
			if end < i+2 || end > len(data) || !yield(marker, data[i+2:end]) {
				return
			}
			i = end
		}
	}
}

// decoderBytes is more than any decoder takes whatever the picture: its own
// state, a first partition of a WebP, a few Huffman groups.
const decoderBytes = 3 << 19

// decodeBytes is the most memory that decoding data, whose header states c,
// allocates, read from the decoders of Go 1.27.5 and golang.org/x/image
// v0.49.0: the sender picks how much each pixel takes. A PNG can allocate
// more, as garbage: pngBytes.
func decodeBytes(data []byte, c image.Config) int64 {
	pixels := int64(c.Width) * int64(c.Height)
	switch data[0] {
	case 0xff:
		return decoderBytes + jpegBytes(data, pixels)
	case 0x89:
		return decoderBytes + pngBytes(data, int64(c.Width), pixels)
	case 'R':
		return decoderBytes + webpBytes(data, int64(c.Width), int64(c.Height))
	}
	return decoderBytes + 2*pixels // a GIF, with the copy of an interlaced one
}

// pngBytes is the most a PNG's decode adds to the heap of a program that has
// nothing else in use, by its header's bits a channel and whether it is
// interlaced. Go's decoder skips other chunks before the header: with one
// there it counts as both.
func pngBytes(data []byte, width, pixels int64) int64 {
	first := string(data[12:16]) == "IHDR"
	pixel := int64(4)
	if !first || data[24] == 16 {
		pixel = 8
	}
	n := pixel * pixels
	if !first || data[28] != 0 { // each pass is a picture too, of half the pixels at most
		n += n / 2
	}
	n += 2 * pixel * width // the row read and the one before it
	// The file can have new tables made for every 31 bytes, and a buffer for
	// every chunk skipped, for as long as it goes on: the collector lets that
	// garbage, with the passes and rows done with, grow to as much as is in
	// use. That is counted for the picture and the file, not for what else the
	// program has in use, which lets the garbage grow by as much again.
	return 2*n + int64(cap(data))
}

// webpBytes is decodeBytes of a WebP.
func webpBytes(data []byte, width, height int64) int64 {
	// The file states how much of it is read into memory at once.
	stated := int64(binary.LittleEndian.Uint32(data[4:]))
	// Lossy, in blocks of 16 by 16: 3/2 bytes a pixel, and four a block.
	lossy := (width + 15) / 16 * ((height + 15) / 16) * (16*16*3/2 + 4)
	part := webpPart(data)
	if part == "VP8 " {
		return stated + lossy
	}
	// A lossless picture, which a compressed alpha is too: a packed one and
	// its copy unpacked, 6 bytes a pixel, and up to three pictures of tiles,
	// a quarter of a byte each. Whatever its size, it can have 2600 groups of
	// Huffman tables, each made of up to 84,000 bytes.
	pixels := width * height
	lossless := pixels*27/4 + 2600*84_000
	if part == "VP8L" {
		return stated + lossless
	}
	return stated + lossy + pixels + lossless // with alpha, or not known
}

// webpPart is the first chunk of a WebP that holds a picture or its alpha: it
// says what the decode costs, for the decoder ends with the picture, and
// reads an alpha only before it. "" where a chunk's length goes past the
// data, or there is none.
func webpPart(data []byte) string {
	for rest := data[12:]; len(rest) >= 8; {
		end := 8 + int64(binary.LittleEndian.Uint32(rest[4:]))
		if end > int64(len(rest)) {
			return ""
		}
		switch id := string(rest[:4]); id {
		case "ALPH", "VP8L", "VP8 ":
			return id
		}
		rest = rest[min(end+end%2, int64(len(rest))):] // padded to an even length
	}
	return ""
}

// jpegBytes is decodeBytes of a JPEG. One without a frame, which has no size
// either, counts as the costliest: progressive, with four whole components.
func jpegBytes(data []byte, pixels int64) int64 {
	for marker, body := range segments(data) {
		if marker < 0xc0 || marker > 0xc2 {
			continue
		}
		if len(body) < 9 {
			break
		}
		height, width := int64(binary.BigEndian.Uint16(body[1:])), int64(binary.BigEndian.Uint16(body[3:]))
		var maxH, maxV, blocks, components int64 = 1, 1, 0, 0
		for s := body[6:]; len(s) >= 3; s = s[3:] {
			h, v := int64(s[1]>>4), int64(s[1]&15)
			if len(body) == 9 { // one component: its sampling means nothing
				h, v = 1, 1
			}
			maxH, maxV = max(maxH, h), max(maxV, v)
			blocks += h * v
			components++
		}
		// Units of maxH by maxV blocks of 8 by 8 samples.
		units := (width + 8*maxH - 1) / (8 * maxH) * ((height + 8*maxV - 1) / (8 * maxV))
		n := units * 64 * maxH * maxV * components
		if components > 1 { // it may be copied to four bytes a pixel
			n += 4 * width * height
		}
		if marker == 0xc2 { // progressive: four bytes a sample, all kept
			n += units * 64 * blocks * 4
		}
		return n
	}
	return 24 * pixels
}
