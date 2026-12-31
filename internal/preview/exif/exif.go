// Package exif reads the one thing apron-tui takes from a JPEG's Exif: how
// the picture is turned. A leaf: preview shows a picture upright by it, and
// sendfile puts it back in the JPEG it makes of a HEIC photo
// (docs/briefs/M4.2b4.md, B6).
package exif

import "encoding/binary"

// Orientation is the orientation, 1 to 8, that tiff, what follows
// "Exif\x00\x00" in an Exif segment, gives: 1, as stored, for one with none,
// a broken one or another value. It looks at the first directory only.
func Orientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 1
	}
	dir := uint64(order.Uint32(tiff[4:]))
	if order.Uint16(tiff[2:]) != 42 || dir+2 > uint64(len(tiff)) {
		return 1
	}
	entries := tiff[dir+2:]
	for range order.Uint16(tiff[dir:]) {
		if len(entries) < 12 {
			break
		}
		// Tag 0x0112, one SHORT, held in the value field.
		if order.Uint16(entries) == 0x0112 {
			v := int(order.Uint16(entries[8:]))
			if order.Uint16(entries[2:]) != 3 || order.Uint32(entries[4:]) != 1 || v < 1 || v > 8 {
				return 1
			}
			return v
		}
		entries = entries[12:]
	}
	return 1
}
