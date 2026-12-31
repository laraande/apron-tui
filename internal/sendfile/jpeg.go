package sendfile

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"github.com/laraande/apron-tui/internal/preview/exif"
)

// The cleaning of a converter's JPEG (docs/briefs/M4.2b4.md, B5, B6): only
// what a decoder needs is kept, so that no date, place or camera goes with
// the picture.

// errJPEG: the bytes are no JPEG that can be read to its end.
var errJPEG = errors.New("not a whole JPEG")

// The markers named here; a segment starts with 0xFF and its marker.
const (
	markSOI  = 0xd8
	markEOI  = 0xd9
	markSOS  = 0xda
	markAPP1 = 0xe1
	markAPP2 = 0xe2
	markAPPE = 0xee
)

// kept reports whether a segment stays: the frame, the tables, the scans,
// the restart interval, an ICC profile and an Adobe segment of its fixed
// length (B5).
func kept(marker byte, body []byte) bool {
	switch {
	// The frames, with the Huffman (C4) and arithmetic (CC) tables; C8 is
	// reserved.
	case marker >= 0xc0 && marker <= 0xcf && marker != 0xc8:
		return true
	// SOS, DQT, DNL (the frame's number of lines) and DRI.
	case marker == markSOS || marker == 0xdb || marker == 0xdc || marker == 0xdd:
		return true
	case marker == markAPP2:
		return bytes.HasPrefix(body, []byte("ICC_PROFILE\x00"))
	case marker == markAPPE:
		return len(body) == 12 && bytes.HasPrefix(body, []byte("Adobe"))
	}
	return false
}

// isFrame reports a frame's marker.
func isFrame(m byte) bool { return m >= 0xc0 && m <= 0xcf && m != 0xc4 && m != 0xc8 && m != 0xcc }

// cleanJPEG writes to w the JPEG of r with only the kept segments, up to the
// picture's end. With turn, the first Exif segment's turn mark, 2 to 8, is
// put back in one that holds nothing else (B6). It streams: it holds one
// segment at a time. An error that is not the JPEG's (errJPEG) is w's or
// r's.
func cleanJPEG(w io.Writer, r io.Reader, turn bool) error {
	br, bw := bufio.NewReader(r), bufio.NewWriter(w)
	var head [2]byte
	if _, err := io.ReadFull(br, head[:]); err != nil || head != [2]byte{0xff, markSOI} {
		return jpegErr(err)
	}
	put := func(b ...byte) { _, _ = bw.Write(b) } // the error stays for Flush
	put(head[:]...)
	var frame, scan, seenExif bool
	marker, err := nextMarker(br)
	for {
		if err != nil {
			return err
		}
		switch {
		case marker == markEOI:
			if !scan {
				return errJPEG
			}
			put(0xff, markEOI)
			return bw.Flush()
		case marker == markSOI || marker == 0:
			return errJPEG
		case marker == 0x01 || marker >= 0xd0 && marker <= 0xd7: // no length
			marker, err = nextMarker(br)
			continue
		}
		var size [2]byte
		if _, err := io.ReadFull(br, size[:]); err != nil {
			return jpegErr(err)
		}
		n := int(binary.BigEndian.Uint16(size[:]))
		if n < 2 {
			return errJPEG
		}
		body := make([]byte, n-2)
		if _, err := io.ReadFull(br, body); err != nil {
			return jpegErr(err)
		}
		if kept(marker, body) {
			put(0xff, marker, size[0], size[1])
			put(body...)
		}
		if tiff, ok := bytes.CutPrefix(body, []byte("Exif\x00\x00")); ok && marker == markAPP1 && !seenExif {
			seenExif = true
			if o := exif.Orientation(tiff); turn && o > 1 {
				put(turnMark(o)...)
			}
		}
		frame = frame || isFrame(marker)
		if marker == markSOS {
			if !frame {
				return errJPEG
			}
			scan = true
			marker, err = copyScan(bw, br)
			continue
		}
		marker, err = nextMarker(br)
	}
}

// turnMark is an Exif segment that holds the orientation o and nothing else.
func turnMark(o int) []byte {
	seg := []byte{0xff, markAPP1, 0, 34, 'E', 'x', 'i', 'f', 0, 0,
		'M', 'M', 0, 42, 0, 0, 0, 8, // the header: the directory follows
		0, 1, // one entry
		0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, byte(o), 0, 0, // tag, SHORT, one, value
		0, 0, 0, 0} // no next directory
	return seg
}

// jpegErr is a failed read: an end that comes too soon is the JPEG's fault.
func jpegErr(err error) error {
	if err == nil || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return errJPEG
	}
	return fmt.Errorf("reading the JPEG: %w", err)
}

// nextMarker reads the marker that comes next, past fill bytes.
func nextMarker(br *bufio.Reader) (byte, error) {
	b, err := br.ReadByte()
	if err != nil || b != 0xff {
		return 0, jpegErr(err)
	}
	for b == 0xff {
		if b, err = br.ReadByte(); err != nil {
			return 0, jpegErr(err)
		}
	}
	return b, nil
}

// copyScan copies a scan's data, its stuffed bytes and restarts included,
// and gives the marker that ends it.
func copyScan(bw *bufio.Writer, br *bufio.Reader) (byte, error) {
	for {
		chunk, err := br.ReadSlice(0xff)
		if errors.Is(err, bufio.ErrBufferFull) {
			_, _ = bw.Write(chunk)
			continue
		}
		if err != nil {
			return 0, jpegErr(err)
		}
		_, _ = bw.Write(chunk[:len(chunk)-1])
		b := byte(0xff)
		for b == 0xff {
			if b, err = br.ReadByte(); err != nil {
				return 0, jpegErr(err)
			}
		}
		if b != 0 && (b < 0xd0 || b > 0xd7) {
			return b, nil
		}
		_, _ = bw.Write([]byte{0xff, b})
	}
}
