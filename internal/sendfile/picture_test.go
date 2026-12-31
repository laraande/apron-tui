package sendfile

import (
	"os"
	"path/filepath"
	"testing"
)

// M4.2b1, B7: a picture by its name's ending and its first bytes, and whether
// the file itself is a symlink.
func TestOpenPictureAndLink(t *testing.T) {
	dir := t.TempDir()
	png := "\x89PNG\r\n\x1a\n"
	for _, tc := range []struct {
		name, content string
		picture       bool
	}{
		{"a.png", png, true},
		{"A.JPG", "\xff\xd8\xff\xe0", true},
		{"a.jpeg", "GIF87a", true},
		{"a.gif", "GIF89a", true},
		{"a.webp", "RIFF\x01\x02\x03\x04WEBPVP8 ", true},
		{"b.webp", "RIFF\x01\x02\x03\x04WAVE", false},
		{"t.png", "text", false},
		{"e.png", "", false},
		{"p.txt", png, false},
		{"n", png, false},
	} {
		p := filepath.Join(dir, tc.name)
		if err := os.WriteFile(p, []byte(tc.content), 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := Open(p, Env{Own: []string{filepath.Join(dir, "config")}})
		if err != nil {
			t.Fatal(tc.name, err)
		}
		if f.Picture != tc.picture || f.Link {
			t.Errorf("%s: picture %v, link %v", tc.name, f.Picture, f.Link)
		}
		_ = f.File.Close()
	}
	link := filepath.Join(dir, "l.png")
	if err := os.Symlink(filepath.Join(dir, "a.png"), link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, filepath.Join(dir, "via")); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]bool{link: true, filepath.Join(dir, "via", "a.png"): false} {
		f, err := Open(p, Env{Own: []string{filepath.Join(dir, "config")}})
		if err != nil {
			t.Fatal(p, err)
		}
		if f.Link != want {
			t.Errorf("%s: link %v", p, f.Link)
		}
		_ = f.File.Close()
	}
}
