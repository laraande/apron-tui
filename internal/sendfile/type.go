package sendfile

import (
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
