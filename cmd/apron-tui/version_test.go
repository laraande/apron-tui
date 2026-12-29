package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/debuglog"
	"github.com/laraande/apron-tui/internal/persist"
)

func TestDescribeVersion(t *testing.T) {
	const rev = "c77494fdc4be419cde6b4a822a8893bbc64719a6"
	info := func(module string, kv ...string) *debug.BuildInfo {
		bi := &debug.BuildInfo{Main: debug.Module{Version: module}}
		for i := 0; i < len(kv); i += 2 {
			bi.Settings = append(bi.Settings, debug.BuildSetting{Key: kv[i], Value: kv[i+1]})
		}
		return bi
	}
	const pseudo = "v0.0.0-20261228232459-c77494fdc4be"
	checkout := info(pseudo, "vcs.revision", rev, "vcs.time", "2026-12-28T23:24:59Z", "vcs.modified", "false")
	for _, tt := range []struct {
		name, v string
		bi      *debug.BuildInfo
		want    string
	}{
		{"a release", "v0.1.0", checkout, "v0.1.0"},
		{"CI's build", "c77494fdc4be", checkout, "c77494fdc4be"},
		{"a checkout", "dev", checkout, "dev (c77494fdc4be, 2026-12-28)"},
		{"uncommitted changes", "dev", info(pseudo+"+dirty", "vcs.revision", rev, "vcs.time", "2026-12-28T23:24:59Z", "vcs.modified", "true"), "dev (c77494fdc4be, 2026-12-28, modified)"},
		{"the day in UTC", "dev", info(pseudo, "vcs.revision", rev, "vcs.time", "2026-12-28T23:24:59-05:00"), "dev (c77494fdc4be, 2026-12-29)"},
		{"no time", "dev", info(pseudo, "vcs.revision", rev), "dev (c77494fdc4be)"},
		{"a short revision", "dev", info(pseudo, "vcs.revision", "42"), "dev (42)"},
		{"unpacked in another repository", "dev", info("(devel)", "vcs.revision", rev, "vcs.time", "2026-12-28T23:24:59Z", "vcs.modified", "true"), "dev"},
		{"go install", "dev", info("v0.1.0"), "v0.1.0"},
		{"no checkout", "dev", info("(devel)"), "dev"},
		{"nothing recorded", "dev", info(""), "dev"},
		{"no build info", "dev", nil, "dev"},
	} {
		if got := describeVersion(tt.v, tt.bi); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

// The same text everywhere a person reads it: --version, the help
// and the start note of reads.log, in a build from a checkout.
func TestVersionTextUses(t *testing.T) {
	old := readBuildInfo
	t.Cleanup(func() { readBuildInfo = old })
	readBuildInfo = func() (*debug.BuildInfo, bool) {
		return &debug.BuildInfo{Main: debug.Module{Version: "v0.0.0-20261228232459-c77494fdc4be"}, Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "c77494fdc4be419cde6b4a822a8893bbc64719a6"},
			{Key: "vcs.time", Value: "2026-12-28T23:24:59Z"},
		}}, true
	}
	const want = "dev (c77494fdc4be, 2026-12-28)"

	var out, errOut bytes.Buffer
	if code := run(t.Context(), []string{"--version"}, &out, &errOut); code != 0 || out.String() != "apron-tui "+want+"\n" {
		t.Errorf("--version: code %d, %q, stderr %q", code, out.String(), errOut.String())
	}
	o := uiOptions(uiEnv{getenv: func(string) string { return "" }}, t.TempDir(), config.Config{})
	if o.Version != want {
		t.Errorf("the help's version = %q", o.Version)
	}
	const addr = "wss://a.example/"
	sd, _ := storeAccount(t, addr, auth.Account{Scheme: "token", Token: "T", UserID: "ada"})
	l := (&uiAccounts{}).readLog(sd, addr)
	if l == nil {
		t.Fatal("reads.log did not open")
	}
	l.Close()
	b, err := os.ReadFile(filepath.Join(persist.LogDir(sd, addr), debuglog.ReadsFileName))
	if err != nil || !strings.Contains(string(b), `"version":"`+want+`"`) {
		t.Errorf("reads.log: %v\n%s", err, b)
	}
}
