package config

import (
	"path/filepath"
	"strings"
	"testing"
)

// M4.3a C1 (B1): auto_pictures is off or download; anything else is an
// error of the file.
func TestLoadAutoPictures(t *testing.T) {
	const words = `auto_pictures must be "off" or "download"`
	for _, tc := range []struct {
		file, want string
		bad        bool
	}{
		{"", "", false},
		{"auto_pictures = \"off\"\n", "off", false},
		{"auto_pictures = \"download\"\n", "download", false},
		{"auto_pictures = \"show\"\n", "", true},
		{"auto_pictures = \"Download\"\n", "", true},
		{"auto_pictures = 1\n", "", true},
		{"auto_pictures = true\n", "", true},
	} {
		dir := cfgDir(t)
		write(t, filepath.Join(dir, ConfigFile), tc.file, 0o600)
		c, err := LoadSettings(dir)
		if tc.bad {
			if err == nil || !strings.Contains(err.Error(), words) {
				t.Errorf("%q: error %v", tc.file, err)
			}
			continue
		}
		if err != nil || c.AutoPictures != tc.want {
			t.Errorf("%q: %q, %v", tc.file, c.AutoPictures, err)
		}
	}
}
