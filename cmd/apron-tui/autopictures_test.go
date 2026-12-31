package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/config"
)

// M4.3a C1, C2; M4.3b C1: the UI downloads with "download" and "show",
// shows with "show", and a reload of a file with another word, a number or a
// boolean says why, so that the settings in effect stay.
func TestAutoPicturesOption(t *testing.T) {
	env := uiEnv{getenv: func(string) string { return "" }}
	for _, value := range []string{"", "off", "download", "show"} {
		o := uiOptions(env, t.TempDir(), config.Config{AutoPictures: value})
		if o.AutoDownload != (value == "download" || value == "show") || o.AutoShow != (value == "show") || o.Prefs.AutoPictures != value {
			t.Errorf("%q: %v, %v, %q", value, o.AutoDownload, o.AutoShow, o.Prefs.AutoPictures)
		}
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	o := uiOptions(env, dir, config.Config{})
	file := filepath.Join(dir, config.ConfigFile)
	for _, value := range []string{`"shown"`, "1", "true"} {
		if err := os.WriteFile(file, []byte("auto_pictures = "+value+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if r := o.Prefs.Reload(); !strings.Contains(r.Err, `auto_pictures must be "off", "download" or "show"`) {
			t.Errorf("%s: reload: %q", value, r.Err)
		}
	}
	if err := os.WriteFile(file, []byte("auto_pictures = \"show\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := o.Prefs.Reload(); r.Err != "" || !r.Opts.AutoShow {
		t.Errorf("show: %q", r.Err)
	}
}
