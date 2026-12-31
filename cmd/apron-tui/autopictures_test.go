package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/config"
)

// M4.3a C1, C2: the UI downloads only with "download", and a reload of a
// file with another word says why, so that the settings in effect stay.
func TestAutoPicturesOption(t *testing.T) {
	env := uiEnv{getenv: func(string) string { return "" }}
	for _, value := range []string{"", "off", "download"} {
		o := uiOptions(env, t.TempDir(), config.Config{AutoPictures: value})
		if o.AutoDownload != (value == "download") || o.Prefs.AutoPictures != value {
			t.Errorf("%q: %v, %q", value, o.AutoDownload, o.Prefs.AutoPictures)
		}
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	o := uiOptions(env, dir, config.Config{})
	if err := os.WriteFile(filepath.Join(dir, config.ConfigFile), []byte("auto_pictures = \"show\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := o.Prefs.Reload(); !strings.Contains(r.Err, `auto_pictures must be "off" or "download"`) {
		t.Errorf("reload: %q", r.Err)
	}
}
