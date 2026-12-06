package main

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"html/template"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestRecordingDropsRepeatedFrames(t *testing.T) {
	f := &fakeRex{html: `<div style="color: var(--vt-palette-2);">hello</div>`}
	r := newTestRunner(t, f)
	r.play(mustParse(t, "check \"c\"\n  start\n  key a\n  see \"hello\"\n  key b\n"))
	fs := r.rec.frames
	// start: a frame; key a: the same screen; see: judged on that screen,
	// so a frame of its own; key b: the same again.
	if len(fs) != 2 {
		t.Fatalf("%d frames: %+v", len(fs), fs)
	}
	if fs[0].Step != "start" || fs[0].Judged {
		t.Errorf("first frame: %+v", fs[0])
	}
	if fs[1].Step != `see hello` || !fs[1].Judged || fs[1].Pos != "s.hc:4" {
		t.Errorf("judged frame: %+v", fs[1])
	}
	if got := r.checks[1].Steps[2].FrameID; got != fs[1].ID {
		t.Errorf("the see step links frame %d, want %d", got, fs[1].ID)
	}
}

func TestRecordingKeepsEachChange(t *testing.T) {
	// The capture changes on each call, then stays: one frame per change,
	// as the check waits.
	f := &fakeRex{screens: []string{"one", "two", "three", "hello", "hello"}}
	r := newTestRunner(t, f)
	r.play(mustParse(t, "check \"c\"\n  start\n  see \"hello\"\n"))
	var got []string
	for _, fr := range r.rec.frames {
		got = append(got, screenText(string(fr.Panes[0].Screen)))
	}
	if strings.Join(got, ",") != "one,two,three,hello" {
		t.Errorf("frames: %q", got)
	}
	if last := r.rec.frames[len(r.rec.frames)-1]; !last.Judged {
		t.Errorf("the last frame is not judged: %+v", last)
	}
}

func TestRecordingShowsEveryPane(t *testing.T) {
	f := &fakeRex{screens: []string{"same"}}
	r := newTestRunner(t, f)
	r.play(mustParse(t, "check \"c\"\n  start\n  start on 2\n  see \"same\" on 2\n"))
	last := r.rec.frames[len(r.rec.frames)-1]
	if len(last.Panes) != 2 || last.Panes[0].Name != "1" || last.Panes[1].Name != "2" || last.Pane != "2" {
		t.Errorf("panes of the last frame: %+v", last)
	}
}

func frames(n, perStep, size int) []frame {
	fs := make([]frame, n)
	for i := range fs {
		fs[i] = frame{ID: i + 1, Seq: i / perStep, size: size}
	}
	return fs
}

func TestThinKeepsJudgedFramesAndStepEnds(t *testing.T) {
	fs := frames(1000, 10, 100)
	fs[3].Judged = true
	fs[504].Failed = true
	out, tail := thin(fs, 120, 1<<30)
	if len(out) > 120 {
		t.Errorf("%d frames kept", len(out))
	}
	ids := map[int]bool{}
	left := tail
	for _, f := range out {
		ids[f.ID] = true
		left += f.Gap
	}
	if !ids[4] || !ids[505] {
		t.Error("a judged or failed frame was thinned")
	}
	// Every step's last frame fits (100 steps, 2 pinned): all kept.
	for s := range 100 {
		if !ids[s*10+10] {
			t.Errorf("step %d lost its last frame", s)
		}
	}
	if left+len(out) != 1000 {
		t.Errorf("kept %d and left out %d of 1000", len(out), left)
	}
	// By bytes: 50 frames' worth.
	out, tail = thin(frames(1000, 10, 100), 600, 5000)
	if len(out) > 50 {
		t.Errorf("%d frames kept under a 50-frame byte cap", len(out))
	}
	sum := tail
	for _, f := range out {
		sum += f.Gap
	}
	if sum+len(out) != 1000 {
		t.Errorf("gaps add to %d", sum+len(out))
	}
	// Under the caps: untouched.
	if out, tail := thin(frames(10, 2, 1), 600, 1<<20); len(out) != 10 || tail != 0 {
		t.Errorf("thinned a short run: %d, %d", len(out), tail)
	}
}

func TestThinCountsEarlierGaps(t *testing.T) {
	fs := frames(30, 1, 1)
	for i := range fs {
		fs[i].Gap = 2 // each already had two left out before it
	}
	out, tail := thin(fs, 10, 1<<20)
	sum := tail
	for _, f := range out {
		sum += f.Gap
	}
	if sum+len(out) != 90 {
		t.Errorf("%d frames accounted for, want 90", sum+len(out))
	}
}

func TestRecorderStaysBoundedWhileRunning(t *testing.T) {
	r := newTestRunner(t, &fakeRex{})
	r.checks = []checkReport{{Label: "setup"}}
	rec := newRecorder()
	for i := range 5 * maxFrames {
		r.seq = i / 3
		f := rec.add(r, step{pos: "s.hc:1", cmd: "see", args: []string{"x"}, pane: "1"}, map[string]string{"1": fmt.Sprint(i)}, false)
		if f == nil || f.raw["1"] != fmt.Sprint(i) {
			t.Fatalf("frame %d: not the one just added", i)
		}
	}
	if len(rec.frames) > 2*maxFrames {
		t.Errorf("%d frames held", len(rec.frames))
	}
	v := rec.view(r.checks, maxFrameBytes)
	if len(v.Frames) > maxFrames || v.LeftOut+len(v.Frames) != 5*maxFrames || v.Captured != 5*maxFrames {
		t.Errorf("view: %d frames, %d left out, %d captured", len(v.Frames), v.LeftOut, v.Captured)
	}
}

func TestFailedCheckOpensAtItsLastFrame(t *testing.T) {
	f := &fakeRex{screens: []string{"hello"}}
	r := newTestRunner(t, f)
	r.timeout = 100 * time.Millisecond
	r.play(mustParse(t, "check \"a\"\n  start\n  see \"hello\"\ncheck \"b\"\n  key x\n  see \"absent\"\ncheck \"c\"\n  key y\n"))
	v := r.rec.view(r.checks, maxFrameBytes)
	start := v.Frames[v.Start-1]
	if !start.Failed || start.Step != "see absent" || start.Err == "" || strings.Contains(start.Err, "│") || start.Check != "b" {
		t.Errorf("opens at %+v", start)
	}
	if v.Start != len(v.Frames) || !start.Initial {
		t.Errorf("start %d of %d", v.Start, len(v.Frames))
	}
	if st := r.checks[2].Steps[1]; st.Frame != v.Start {
		t.Errorf("the failed step links frame %d", st.Frame)
	}
	// A passing run opens at the first frame.
	r2 := newTestRunner(t, &fakeRex{screens: []string{"hello"}})
	r2.play(mustParse(t, "check \"a\"\n  start\n  see \"hello\"\n"))
	if v := r2.rec.view(r2.checks, maxFrameBytes); v.Start != 1 {
		t.Errorf("a pass opens at %d", v.Start)
	}
}

var scriptRE = regexp.MustCompile(`(?s)<script>(.*?)</script>`)

func TestReportPageRecording(t *testing.T) {
	f := &fakeRex{screens: []string{"one", "<b>two</b>", "hello"}}
	r := newTestRunner(t, f)
	r.timeout = 100 * time.Millisecond
	r.play(mustParse(t, "check \"a <i>\"\n  start\n  see \"hello\"\n  key x\n  see \"absent\"\n"))
	rep := report{Scenario: "s.hc", Checks: r.checks}
	rep.Rec = r.rec.view(r.checks, maxFrameBytes)
	p, err := writeReport(t.TempDir(), rep)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	page := string(b)

	// One script, the playback, allowed by its hash, and the policy first
	// in the head.
	scripts := scriptRE.FindAllStringSubmatch(page, -1)
	if len(scripts) != 1 || scripts[0][1] != playback {
		t.Fatalf("%d scripts; the first is the playback: %v", len(scripts), len(scripts) > 0 && scripts[0][1] == playback)
	}
	h := sha256.Sum256([]byte(scripts[0][1]))
	want := "script-src 'sha256-" + base64.StdEncoding.EncodeToString(h[:]) + "'"
	if !strings.Contains(page, want) || !strings.HasPrefix(page[strings.Index(page, "<head>")+6:], `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; `+want) {
		t.Errorf("the policy does not lead the head with %s", want)
	}
	if n := strings.Count(page, "<script"); n != 1 || regexp.MustCompile(`<[^>]+\son[a-z]+=`).MatchString(page) {
		t.Errorf("script beyond the playback: %d script tags or an inline handler", n)
	}

	// Text from the scenario and the screens is escaped.
	if strings.Contains(page, "<b>two</b>") || !strings.Contains(page, "&lt;b&gt;two&lt;/b&gt;") || strings.Contains(page, "a <i>") {
		t.Error("unescaped text on the page")
	}

	// Without script: one radio group, in frame order, kept focusable
	// (never display:none), each frame with labels to the frames around it.
	n := len(rep.Rec.Frames)
	radios := regexp.MustCompile(`<input type="radio" name="frames" id="f(\d+)"`).FindAllStringSubmatch(page, -1)
	if len(radios) != n {
		t.Fatalf("%d radios for %d frames", len(radios), n)
	}
	for i, m := range radios {
		if m[1] != fmt.Sprint(i+1) {
			t.Fatalf("radio %d is f%s", i+1, m[1])
		}
	}
	if regexp.MustCompile(`\.rec>input\{[^}]*display:\s*none`).MatchString(page) {
		t.Error("the radios are hidden from the keyboard")
	}
	for i := 1; i <= n; i++ {
		if !strings.Contains(page, fmt.Sprintf("#f%d:checked~.g .f%d{display:block}", i, i)) {
			t.Errorf("no rule shows frame %d", i)
		}
		if i > 1 && !strings.Contains(page, fmt.Sprintf(`<label for="f%d">‹ prev</label>`, i-1)) {
			t.Errorf("frame %d has no previous label", i)
		}
		if i < n && !strings.Contains(page, fmt.Sprintf(`<label for="f%d">next ›</label>`, i+1)) {
			t.Errorf("frame %d has no next label", i)
		}
	}
	// The failed check's last frame is the one checked.
	if !strings.Contains(page, fmt.Sprintf(`id="f%d" checked`, rep.Rec.Start)) || strings.Count(page, `" checked`) != 1 || rep.Rec.Start != n {
		t.Errorf("frame %d is not the one checked", rep.Rec.Start)
	}
	if !strings.Contains(page, `class="jump">frame `) || !strings.Contains(page, `class="jump">in the recording`) {
		t.Error("the checks do not link into the recording")
	}
}

func TestReportPageWithoutFrames(t *testing.T) {
	rep := report{Scenario: "s.hc", Checks: []checkReport{{Label: "setup", Status: "fail"}}}
	rep.Rec = (*recorder)(nil).view(rep.Checks, maxFrameBytes)
	p, err := writeReport(t.TempDir(), rep)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if strings.Contains(string(b), `name="frames"`) || strings.Contains(string(b), "<h2>Recording") {
		t.Error("a recording without frames")
	}
}

// Review fixes.

func TestThinCapsJudgedFramesToo(t *testing.T) {
	fs := frames(1000, 1, 100)
	for i := range fs {
		fs[i].Judged = true
	}
	fs[700].Failed = true
	out, _ := thin(fs, 100, 1<<30)
	if len(out) > 100 {
		t.Errorf("%d judged frames kept past a 100-frame cap", len(out))
	}
	found := false
	for _, f := range out {
		found = found || f.ID == 701
	}
	if !found {
		t.Error("the failed frame was thinned")
	}
	out, _ = thin(frames(1000, 1, 100), 600, 2000)
	if len(out) > 20 {
		t.Errorf("%d frames kept under a 20-frame byte cap", len(out))
	}
}

func TestInputStepGetsItsFrame(t *testing.T) {
	// The client redraws a moment after the key: the frame waits for it.
	f := &fakeRex{screens: []string{"a", "a", "a", "b"}}
	r := newTestRunner(t, f)
	r.inputWait = time.Second
	r.play(mustParse(t, "check \"c\"\n  start\n  key x\n  see \"b\"\n"))
	var got []string
	for _, fr := range r.rec.frames {
		got = append(got, fr.Step+"="+screenText(string(fr.Panes[0].Screen)))
	}
	if strings.Join(got, ",") != "start=a,key x=b,see b=b" {
		t.Errorf("frames: %q", got)
	}
}

func TestPageBudgetCountsTheEscapedLog(t *testing.T) {
	rep := report{Log: strings.Repeat(`"<&>'`, 1000)}
	if got, want := pageBudget(rep), maxPageBytes-64<<10-len(template.HTMLEscapeString(rep.Log)); got != want {
		t.Errorf("budget %d, want %d", got, want)
	}
}

func TestFramesLeftOutWhileRunningShowWhereTheyWent(t *testing.T) {
	r := newTestRunner(t, &fakeRex{})
	r.checks = []checkReport{{Label: "setup"}}
	rec := newRecorder()
	for i := range 5 * maxFrames {
		r.seq = i / 3
		rec.add(r, step{pos: "s.hc:1", cmd: "key", args: []string{"x"}, pane: "1"}, map[string]string{"1": fmt.Sprint(i)}, false)
	}
	v := rec.view(r.checks, maxFrameBytes)
	gaps := 0
	for _, f := range v.Frames {
		gaps += f.Gap
	}
	if gaps+len(v.Frames) != 5*maxFrames || gaps != v.LeftOut {
		t.Errorf("gaps on the frames %d, left out %d, frames %d", gaps, v.LeftOut, len(v.Frames))
	}
}

func TestFailedCheckWithoutFramesOpensAtTheLastFrame(t *testing.T) {
	r := newTestRunner(t, &fakeRex{screens: []string{"hello"}})
	r.play(mustParse(t, "check \"a\"\n  start\n  see \"hello\"\ncheck \"b\"\n  post nobody room hi\n"))
	if r.checks[2].Status != "fail" {
		t.Fatalf("check b: %+v", r.checks[2])
	}
	v := r.rec.view(r.checks, maxFrameBytes)
	if v.Start != len(v.Frames) {
		t.Errorf("opens at %d of %d", v.Start, len(v.Frames))
	}
}

func TestWaitingCapturesOtherPanesOnlyOnAChange(t *testing.T) {
	f := &fakeRex{screens: []string{"same"}}
	r := newTestRunner(t, f)
	r.play(mustParse(t, "check \"c\"\n  start\n  start on 2\n  see-not \"zzz\" on 2\n"))
	n := 0
	for _, c := range f.saw("capture") {
		if strings.Contains(c, "-b block:new1 ") {
			n++
		}
	}
	if n > 3 {
		t.Errorf("pane 1 captured %d times while pane 2's check waited on a still screen", n)
	}
}

func TestThinKeepsTheRunsLastFrame(t *testing.T) {
	// One long step: no step ends but the last frame, which is where the
	// run ended, so nothing is left out after it.
	fs := frames(1000, 1000, 100)
	out, tail := thin(fs, 7, 1<<30)
	if tail != 0 || out[len(out)-1].ID != 1000 {
		t.Errorf("tail %d, last kept %d", tail, out[len(out)-1].ID)
	}
	fs = frames(1000, 1, 100) // every frame ends its step
	out, tail = thin(fs, 7, 1<<30)
	if tail != 0 || out[len(out)-1].ID != 1000 {
		t.Errorf("steps: tail %d, last kept %d", tail, out[len(out)-1].ID)
	}
}
