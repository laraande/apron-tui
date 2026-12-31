package sendfile

import (
	"encoding/binary"
	"io"
	"path/filepath"
	"strings"
)

// types are the media types named by an extension. N105: a table of our own,
// not the system's MIME files, which differ between machines; no charset,
// since we don't know it.
var types = map[string]string{
	"png":  "image/png",
	"jpg":  "image/jpeg",
	"jpeg": "image/jpeg",
	"gif":  "image/gif",
	"webp": "image/webp",
	"heic": "image/heic",
	"heif": "image/heif",
	"pdf":  "application/pdf",
	"txt":  "text/plain",
	"log":  "text/plain",
	"md":   "text/markdown",
	"json": "application/json",
	"csv":  "text/csv",
	"zip":  "application/zip",
	"gz":   "application/gzip",
	"mp4":  "video/mp4",
	"mov":  "video/quicktime",
	"webm": "video/webm",
	"mp3":  "audio/mpeg",
	"m4a":  "audio/mp4",
	"wav":  "audio/wav",
	"ogg":  "audio/ogg",
}

// ContentType is the type of a file of that name, by its extension without
// regard to case; "" for another name, whose write has no Content-Type
// (N105).
func ContentType(name string) string {
	ext, ok := strings.CutPrefix(filepath.Ext(name), ".")
	if !ok {
		return ""
	}
	return types[strings.ToLower(ext)]
}

// isPicture reports whether name ends as a PNG, JPEG, GIF or WebP does and
// the first bytes of f are those of one of the four. ReadAt leaves f's
// offset where it is.
func isPicture(f io.ReaderAt, name string) bool {
	switch ContentType(name) {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
	default:
		return false
	}
	var b [12]byte
	n, _ := f.ReadAt(b[:], 0) // a short file is no picture
	head := string(b[:n])
	return strings.HasPrefix(head, "\x89PNG\r\n\x1a\n") ||
		strings.HasPrefix(head, "\xff\xd8\xff") ||
		strings.HasPrefix(head, "GIF87a") || strings.HasPrefix(head, "GIF89a") ||
		len(head) == 12 && head[:4] == "RIFF" && head[8:] == "WEBP"
}

// HEICName reports whether name ends as a HEIC photo's does, in any case
// (docs/briefs/M4.2b4.md, B1).
func HEICName(name string) bool {
	switch ContentType(name) {
	case "image/heic", "image/heif":
		return true
	}
	return false
}

// headBytes is how far into a file its `ftyp` box is read (M4.2b4, B1).
const headBytes = 64

// isHEIC reports whether name ends as a HEIC does and the first bytes of f
// name one. ReadAt leaves f's offset where it is.
func isHEIC(f io.ReaderAt, name string) bool {
	if !HEICName(name) {
		return false
	}
	var b [headBytes]byte
	n, _ := f.ReadAt(b[:], 0) // a short file is judged by what it has
	return heicHead(b[:n])
}

// heicHead reports whether b starts with an `ftyp` box that names a HEVC
// picture, as its major brand or among the compatible ones in the first 64
// bytes (M4.2b4, B1).
func heicHead(b []byte) bool {
	b = b[:min(len(b), headBytes)]
	if len(b) < 12 || string(b[4:8]) != "ftyp" {
		return false
	}
	// A size of 0 goes to the file's end; 1 says that a longer size
	// follows, where the brands would be: no photo has that.
	switch size := binary.BigEndian.Uint32(b); {
	case size == 1 || size > 1 && size < 12:
		return false
	case size > 1 && uint64(size) < uint64(len(b)):
		b = b[:size]
	}
	for i := 8; i+4 <= len(b); i += 4 {
		if i == 12 {
			continue // the minor version
		}
		switch string(b[i : i+4]) {
		case "heic", "heix", "heim", "heis":
			return true
		}
	}
	return false
}
