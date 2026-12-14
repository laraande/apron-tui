package main

import (
	"fmt"
	"os"
	"testing"
)

// TestMain points the config and state folders at an empty folder for
// every test that does not set its own: run() reads config.toml to start
// crash reports, and a developer's own crash_reports = true must never
// start them in a test (the code review).
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "apron-tui-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for k, v := range map[string]string{"XDG_CONFIG_HOME": dir + "/config", "XDG_STATE_HOME": dir + "/state"} {
		if err := os.Setenv(k, v); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
