package sendfile_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/safeget"
	"github.com/laraande/apron-tui/internal/sendfile"
)

// N105 (M4.2a1, B7): the type is the extension's, from our own table; another
// name gives none, and the write then has no Content-Type.
func TestN105_ContentType(t *testing.T) {
	want := map[string]string{
		"png": "image/png", "jpg": "image/jpeg", "jpeg": "image/jpeg", "gif": "image/gif", "webp": "image/webp",
		"heic": "image/heic", "heif": "image/heif", "pdf": "application/pdf", "txt": "text/plain", "log": "text/plain",
		"md": "text/markdown", "json": "application/json", "csv": "text/csv", "zip": "application/zip",
		"gz": "application/gzip", "mp4": "video/mp4", "mov": "video/quicktime", "webm": "video/webm",
		"mp3": "audio/mpeg", "m4a": "audio/mp4", "wav": "audio/wav", "ogg": "audio/ogg",
	}
	for ext, ct := range want {
		for _, name := range []string{"a." + ext, "A." + strings.ToUpper(ext), "x.y." + ext} {
			if got := sendfile.ContentType(name); got != ct {
				t.Errorf("%s: %q, want %q", name, got, ct)
			}
		}
	}
	for _, name := range []string{"a", "a.", "a.bin", "png", "a.png.bak", "a.svg", "a.html"} {
		if got := sendfile.ContentType(name); got != "" {
			t.Errorf("%s: %q, want none", name, got)
		}
	}

	got := make(chan []string, 1)
	s := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		got <- r.Header.Values("Content-Type")
	}))
	defer s.Close()
	path := t.TempDir() + "/notes.unknown"
	if err := os.WriteFile(path, []byte("<html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := sendfile.Open(path, sendfile.Env{Own: []string{t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	defer f.File.Close()
	err = safeget.Put(t.Context(), "ws"+strings.TrimPrefix(s.URL, "http")+"/ws", s.URL+"/w", f.File, f.Size,
		safeget.PutOptions{ContentType: sendfile.ContentType(f.Name)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ct := <-got; len(ct) != 0 {
		t.Errorf("Content-Type %q", ct)
	}
}
