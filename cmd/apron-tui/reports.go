package main

import (
	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/telemetry"
)

// startReports turns crash reports on when config.toml's crash_reports is
// true (opt-in: unset or false sends nothing), and returns what turns them
// off. A config.toml that does not load leaves them off here; the command
// itself reports the file's error when it reads it.
func startReports(e *out.Printer) (stop func()) {
	dir, err := config.Dir()
	if err != nil {
		return func() {}
	}
	c, err := config.LoadSettings(dir)
	if err != nil || c.CrashReports == nil || !*c.CrashReports {
		return func() {}
	}
	stop, err = telemetry.Start(telemetry.Options{Version: version})
	if err != nil {
		e.Printf("apron-tui: %s", sanitize.Line(err.Error()))
		return func() {}
	}
	return stop
}
