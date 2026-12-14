package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/getsentry/sentry-go"

	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/telemetry"
)

// Crash reports are opt-in: only crash_reports = true turns them on, and
// nothing else (no file, false, a bad value, a broken file) does.
func TestStartReportsOptIn(t *testing.T) {
	for _, tc := range []struct {
		name, file string
		on         bool
	}{
		{"no file", "", false},
		{"false", "crash_reports = false\n", false},
		{"bad value", "crash_reports = \"yes\"\n", false},
		{"broken", "crash_reports = \n", false},
		{"true", "crash_reports = true\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", home)
			if tc.file != "" {
				dir := filepath.Join(home, "apron-tui")
				if err := os.Mkdir(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(tc.file), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			var errs bytes.Buffer
			stop := startReports(out.New(&errs))
			if telemetry.On() != tc.on {
				t.Errorf("reports on: %v, want %v", telemetry.On(), tc.on)
			}
			stop()
			if telemetry.On() {
				t.Error("reports still on after stop")
			}
			if errs.Len() != 0 {
				t.Errorf("wrote %q", errs.String())
			}
		})
	}
}

// The Preferences show whether reports are on in this run, at the start
// and after a reload, whatever config.toml says by then: it is read at
// the start only (the code review).
func TestUIPrefsCrashReportsOn(t *testing.T) {
	env := uiEnv{getenv: func(string) string { return "" }}
	dir := t.TempDir()
	yes := true
	if p := uiOptions(env, dir, config.Config{CrashReports: &yes}).Prefs; p.CrashReportsOn {
		t.Error("on before reporting started")
	}
	stop, err := telemetry.Start(telemetry.Options{DSN: "https://public@sentry.invalid/1", Transport: &sentry.MockTransport{}})
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if p := uiOptions(env, dir, config.Config{}).Prefs; !p.CrashReportsOn {
		t.Error("off while reporting is on")
	}
}
