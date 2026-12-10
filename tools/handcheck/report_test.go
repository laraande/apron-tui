package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRedrawKeepsOnlyTextStyles(t *testing.T) {
	h := `<div style="font-family: monospace;"><div style="display: inline;color: var(--vt-palette-1);font-weight: bold;">rule &lt;b&gt;</div>` +
		`<div style="display: inline;background-image: url(http://x.test/a);color: rgb(1, 2, 3);">x</div>` +
		`<div style="display: inline;color: expression(alert(1));">y</div></div>`
	got := string(redraw(h))
	want := `<span style="color: var(--vt-palette-1);font-weight: bold">rule &lt;b&gt;</span><span style="color: rgb(1, 2, 3)">x</span>y`
	if got != want {
		t.Errorf("redraw:\n%s\nwant\n%s", got, want)
	}
}

func TestWriteReportKeepsTheNewest(t *testing.T) {
	dir := t.TempDir()
	for i := range keepReports + 3 {
		mustMkdirAll(t, filepath.Join(dir, fmt.Sprintf("2000010%d-000000-old%02d", 1, i)), 0o700)
	}
	rep := report{Scenario: "handcheck/m.hc", Checks: []checkReport{
		{Label: "setup", Status: "pass"},
		{Label: "a <check>", Status: "fail", Steps: []shot{{Pos: "m.hc:3", Step: `see "x"`, Err: "not so", Screen: redraw(`<div style="color: var(--vt-palette-1);">x</div>`), Pane: "2"}}},
	}, Log: "code=<secret>", Failed: 1}
	p, err := writeReport(dir, rep)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	page := string(b)
	for _, s := range []string{"a &lt;check&gt;", `class="fail"`, "pane 2", `<span style="color: var(--vt-palette-1)">x</span>`, "code=&lt;secret&gt;", "handcheck/m.hc"} {
		if !strings.Contains(page, s) {
			t.Errorf("the page lacks %q", s)
		}
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode().Perm())
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != keepReports {
		t.Errorf("%d reports kept", len(entries))
	}
	if _, err := os.Stat(filepath.Dir(p)); err != nil {
		t.Error("the new report was removed")
	}

}

func TestRecordShowsJudgedScreens(t *testing.T) {
	f := &fakeRex{screens: []string{"hello"}, html: `<div style="color: var(--vt-palette-2);">hello</div>`}
	r := newTestRunner(t, f)
	steps := mustParse(t, "check \"c\"\n  start\n  key a\n  see \"hello\"\n  see \"absent\"\n")
	r.timeout = 100 * time.Millisecond
	r.play(steps)
	c := r.checks[1]
	if c.Status != "fail" || len(c.Steps) != 4 {
		t.Fatalf("check: %+v", c)
	}
	if c.Steps[0].Screen != "" || c.Steps[1].Screen != "" {
		t.Error("start and key carry a screen")
	}
	if !strings.Contains(string(c.Steps[2].Screen), "palette-2") || c.Steps[2].Err != "" {
		t.Errorf("see: %+v", c.Steps[2])
	}
	if c.Steps[3].Err == "" || strings.Contains(c.Steps[3].Err, "│") || c.Steps[3].Screen == "" {
		t.Errorf("failed see: %+v", c.Steps[3])
	}
}

func TestWriteReportTwiceInOneSecondAndLeavesOtherFolders(t *testing.T) {
	dir := t.TempDir()
	mustMkdirAll(t, filepath.Join(dir, "0-keep"), 0o700)
	for i := range keepReports {
		mustMkdirAll(t, filepath.Join(dir, fmt.Sprintf("20000101-0000%02d-old", i)), 0o700)
	}
	rep := report{Scenario: "m.hc", Checks: []checkReport{{Label: "setup", Status: "pass"}}}
	p1, err := writeReport(dir, rep)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := writeReport(dir, rep)
	if err != nil {
		t.Fatal(err)
	}
	if p1 == p2 {
		t.Fatalf("two runs wrote one report: %s", p1)
	}
	for _, p := range []string{p1, p2, filepath.Join(dir, "0-keep")} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s is gone", p)
		}
	}
}

func TestReportDrawsReverseVideo(t *testing.T) {
	// rex captures reverse video as filter: invert(100%), which on the dark
	// screen turns light text dark on nothing: the page draws it as reverse.
	for _, c := range []struct{ in, want string }{
		{`<div style="display: inline;filter: invert(100%);">1 #design</div>`,
			`<span style="background-color: #ddd;color: #1e1e1e">1 #design</span>`},
		// Colored text in reverse: its color becomes the background.
		{`<div style="display: inline;color: var(--vt-palette-1);font-weight: bold;filter: invert(100%);">● ops</div>`,
			`<span style="font-weight: bold;background-color: var(--vt-palette-1);color: #1e1e1e">● ops</span>`},
		{`<div style="display: inline;color: rgb(1, 2, 3);background-color: var(--vt-palette-4);filter: invert(100%);">x</div>`,
			`<span style="background-color: rgb(1, 2, 3);color: var(--vt-palette-4)">x</span>`},
	} {
		if got := string(redraw(c.in)); got != c.want {
			t.Errorf("redraw(%s):\n%s\nwant\n%s", c.in, got, c.want)
		}
	}
}
