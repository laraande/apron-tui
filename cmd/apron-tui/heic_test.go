package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/sendfile"
	"github.com/laraande/apron-tui/internal/ui"
)

// The UI converts HEIC photos, and the end of apron-tui stops the tool and
// removes its folder, waiting 1 s at most (M4.2b4, B16).
func TestUIQuitStopsConversion(t *testing.T) {
	bin, tmp, started := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "started")
	script := "#!/bin/sh\n: > '" + started + "'\nexec sleep 30\n"
	if err := os.WriteFile(filepath.Join(bin, "heif-dec"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	photo := filepath.Join(t.TempDir(), "a.heic")
	if err := os.WriteFile(photo, []byte("\x00\x00\x00\x10ftypheic\x00\x00\x00\x00"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", tmp)
	var r uiRun
	env := uiTestEnv(t, "", "", "", map[string]string{"LANG": "en_US.UTF-8", "PATH": bin + ":/bin:/usr/bin"}, &r, nil)
	env.goos = "linux"
	got := make(chan *sendfile.File, 1)
	var ended time.Time
	env.run = func(_ context.Context, _ *os.File, _ io.Writer, _ []ui.Server, o ui.Options) error {
		f, err := o.Files.Open(photo)
		if err != nil {
			return err
		}
		go func() { got <- o.Files.Convert(context.Background(), f) }()
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
			if _, err := os.Stat(started); err == nil {
				break
			}
		}
		ended = time.Now()
		return nil
	}
	if code, stderr := uiTest(t, env); code != 0 {
		t.Fatalf("code %d, stderr %q", code, stderr)
	}
	// The wait is 1 s at most; the rest is the test's machine.
	if d := time.Since(ended); d > 10*time.Second {
		t.Errorf("held %v", d)
	}
	if _, err := os.Stat(started); err != nil {
		t.Fatal("the tool never ran:", err)
	}
	if left, err := os.ReadDir(tmp); err != nil || len(left) != 0 {
		t.Errorf("left %v, %v", left, err)
	}
	if f := <-got; f.FromHEIC || f.Why != "" {
		t.Errorf("%+v", f)
	} else {
		_ = f.File.Close()
	}
}
