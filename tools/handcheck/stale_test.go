package main

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// A window is stale when the pull requests that name it (by their
// branch, hc-<slug>, or their number, hc-pr<N>) have all merged or
// closed; one still open, or none at all, keeps it.
func TestStaleWindows(t *testing.T) {
	prs := []prState{
		{Number: 376, Head: "m3/compose", State: "MERGED"},
		{Number: 380, Head: "chore/roomlist-snapshot", State: "CLOSED"},
		{Number: 381, Head: "chore/roomlist-snapshot", State: "MERGED"},
		{Number: 400, Head: "fix/reused", State: "MERGED"},
		{Number: 410, Head: "chore/reused", State: "OPEN"},
		{Number: 420, Head: "m3/open-one", State: "OPEN"},
		{Number: 430, Head: "main", State: "MERGED"},
		{Number: 440, Head: "fork/compose", State: "MERGED", Cross: true},
		{Number: 450, Head: "fix/Odd_Name.v2", State: "CLOSED"},
	}
	labels := []string{
		"hc-compose", "hc-roomlist-snapshot", "hc-reused", "hc-open-one",
		"hc-pr430", "hc-pr420", "hc-no-pr-yet", "handcheck", "shell",
		"compose", "hc-odd-name-v2",
	}
	got := staleWindows(labels, prs, nil)
	want := []staleWindow{
		{Label: "hc-compose", PR: 376, State: "merged"},
		{Label: "hc-roomlist-snapshot", PR: 381, State: "merged"},
		{Label: "hc-pr430", PR: 430, State: "merged"},
		{Label: "hc-odd-name-v2", PR: 450, State: "closed"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("staleWindows =\n %v\nwant\n %v", got, want)
	}
}

// A local branch with no closed or merged pull request of its own keeps
// the window its name gives, even when an older branch of another kind
// with the same last part (fix/reused, then chore/reused) merged: that
// window may be the new branch's live run.
func TestStaleWindowsKeepsLocalBranch(t *testing.T) {
	prs := []prState{
		{Number: 400, Head: "fix/reused", State: "MERGED"},
		{Number: 376, Head: "m3/compose", State: "MERGED"},
	}
	labels := []string{"hc-reused", "hc-compose"}
	got := staleWindows(labels, prs, []string{"chore/reused", "m3/compose", "main"})
	want := []staleWindow{{Label: "hc-compose", PR: 376, State: "merged"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("staleWindows = %v, want %v", got, want)
	}
}

// A fork's pull request never names a window by its branch, which may
// collide with ours, but does by its number (make handcheck PR=<n>).
func TestStaleWindowsForkByNumber(t *testing.T) {
	prs := []prState{{Number: 470, Head: "compose", State: "MERGED", Cross: true}}
	got := staleWindows([]string{"hc-compose", "hc-pr470"}, prs, nil)
	want := []staleWindow{{Label: "hc-pr470", PR: 470, State: "merged"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("staleWindows = %v, want %v", got, want)
	}
}

func staleFakes(t *testing.T, prs []prState, prErr error, terminal bool) *fakeRex {
	t.Helper()
	f := &fakeRex{
		windows: `{"windows":[{"window_id":"w1","label":"hc-compose"},{"window_id":"w2","label":"hc-open-one"},{"window_id":"w3","label":"hc-pr430"},{"window_id":"w4","label":"idle"}]}`,
		blocks:  `{"blocks":[{"block_id":"b1","label":"hc server","window_id":"w1"},{"block_id":"b2","label":"hc client 1","window_id":"w1"},{"block_id":"b3","label":"hc server","window_id":"w3"},{"block_id":"b4","label":"shell","window_id":"w2"}]}`,
	}
	origRex, origPRs, origTerm, origBr := newRexer, listPRs, isTerminal, listBranches
	t.Cleanup(func() { newRexer, listPRs, isTerminal, listBranches = origRex, origPRs, origTerm, origBr })
	newRexer = func() rexer { return f }
	listBranches = func() ([]string, error) { return []string{"main", "m3/compose"}, nil }
	listPRs = func() ([]prState, error) { return prs, prErr }
	isTerminal = func() bool { return terminal }
	t.Setenv("REX_BLOCK", "block:self")
	return f
}

var staleTestPRs = []prState{
	{Number: 376, Head: "m3/compose", State: "MERGED"},
	{Number: 420, Head: "m3/open-one", State: "OPEN"},
	{Number: 430, Head: "main", State: "MERGED"},
}

// `handcheck stale` lists the stale windows and closes nothing.
func TestStaleCmdLists(t *testing.T) {
	f := staleFakes(t, staleTestPRs, nil, true)
	var out bytes.Buffer
	if err := run([]string{"stale"}, strings.NewReader("y\ny\n"), &out); err != nil {
		t.Fatal(err)
	}
	want := "hc-compose: #376 merged\nhc-pr430: #430 merged\n"
	if out.String() != want {
		t.Errorf("out = %q, want %q", out.String(), want)
	}
	if c := f.saw("block close"); len(c) != 0 {
		t.Errorf("list closed blocks: %q", c)
	}
}

// With -close it asks for each window and closes those said yes to, as
// handcheck close does: every block in it.
func TestStaleCmdCloseAsks(t *testing.T) {
	f := staleFakes(t, staleTestPRs, nil, true)
	var out bytes.Buffer
	if err := run([]string{"stale", "-close"}, strings.NewReader("y\nn\n"), &out); err != nil {
		t.Fatal(err)
	}
	if c := f.saw("block close"); len(c) != 1 || c[0] != "block close -s block:self b1 b2" {
		t.Errorf("closed: %q", c)
	}
	for _, s := range []string{
		"close the hc-compose window (#376 merged)? [y/N] ",
		"Closed the hc-compose window's 2 panes.",
		"close the hc-pr430 window (#430 merged)? [y/N] ",
		"kept hc-pr430: you said no",
	} {
		if !strings.Contains(out.String(), s) {
			t.Errorf("out lacks %q:\n%s", s, out.String())
		}
	}
}

// With no terminal to ask on, -close keeps every window.
func TestStaleCmdCloseNoTerminal(t *testing.T) {
	f := staleFakes(t, staleTestPRs, nil, false)
	var out bytes.Buffer
	if err := run([]string{"stale", "-close"}, strings.NewReader("y\ny\n"), &out); err != nil {
		t.Fatal(err)
	}
	if c := f.saw("block close"); len(c) != 0 {
		t.Errorf("closed with no terminal: %q", c)
	}
	if !strings.Contains(out.String(), "no terminal to ask on: kept hc-compose") {
		t.Errorf("out = %q", out.String())
	}
}

func TestStaleCmdNone(t *testing.T) {
	staleFakes(t, []prState{{Number: 420, Head: "m3/open-one", State: "OPEN"}}, nil, true)
	var out bytes.Buffer
	if err := run([]string{"stale"}, nil, &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "No hand-check window of a merged or closed pull request.\n" {
		t.Errorf("out = %q", out.String())
	}
}

// A gh failure is an error, never "none": nothing is known.
func TestStaleCmdGhFails(t *testing.T) {
	staleFakes(t, nil, errors.New("gh pr list: not signed in"), true)
	err := run([]string{"stale"}, nil, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "not signed in") {
		t.Errorf("err = %v", err)
	}
}

func TestStaleCmdNoSession(t *testing.T) {
	staleFakes(t, staleTestPRs, nil, true)
	t.Setenv("REX_BLOCK", "")
	err := run([]string{"stale"}, nil, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "no rex session") {
		t.Errorf("err = %v", err)
	}
}

// failingRex is fakeRex with one command, by its first words, failing.
type failingRex struct {
	*fakeRex
	failOn string
}

func (r failingRex) run(args ...string) ([]byte, error) {
	out, err := r.fakeRex.run(args...)
	if strings.HasPrefix(strings.Join(args, " "), r.failOn) {
		return nil, errors.New(r.failOn + ": refused")
	}
	return out, err
}

// A rex failure is an error, never "none", and so is rex output that
// does not parse.
func TestStaleCmdRexFails(t *testing.T) {
	f := staleFakes(t, staleTestPRs, nil, true)
	newRexer = func() rexer { return failingRex{f, "window list"} }
	if err := run([]string{"stale"}, nil, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Errorf("err = %v", err)
	}
	f.windows = "not json"
	newRexer = func() rexer { return f }
	if err := run([]string{"stale"}, nil, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "rex window list") {
		t.Errorf("err = %v", err)
	}
}

func TestStaleCmdGitFails(t *testing.T) {
	staleFakes(t, staleTestPRs, nil, true)
	listBranches = func() ([]string, error) { return nil, errors.New("git for-each-ref: not a repository") }
	if err := run([]string{"stale"}, nil, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "not a repository") {
		t.Errorf("err = %v", err)
	}
}

func TestStaleCmdNoArguments(t *testing.T) {
	staleFakes(t, staleTestPRs, nil, true)
	if err := run([]string{"stale", "extra"}, nil, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "no arguments") {
		t.Errorf("err = %v", err)
	}
}

// A window that fails to close is named, the others are still asked
// about, and the command fails at the end.
func TestStaleCmdCloseFailsGoesOn(t *testing.T) {
	f := staleFakes(t, staleTestPRs, nil, true)
	newRexer = func() rexer { return failingRex{f, "block close -s block:self b1"} }
	var out bytes.Buffer
	err := run([]string{"stale", "-close"}, strings.NewReader("y\ny\n"), &out)
	if err == nil || !strings.Contains(err.Error(), "could not close: hc-compose") {
		t.Errorf("err = %v", err)
	}
	for _, s := range []string{"could not close hc-compose:", "Closed the hc-pr430 window's 1 panes."} {
		if !strings.Contains(out.String(), s) {
			t.Errorf("out lacks %q:\n%s", s, out.String())
		}
	}
}

// A window gone, or emptied, since it was listed closes nothing, and
// says so.
func TestStaleCmdCloseNothingLeft(t *testing.T) {
	f := staleFakes(t, staleTestPRs, nil, true)
	f.blocks = `{"blocks":[{"block_id":"b3","label":"hc server","window_id":"w3"}]}`
	var out bytes.Buffer
	if err := run([]string{"stale", "-close"}, strings.NewReader("y\nn\n"), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "No hc-compose window, or nothing in it to close.") {
		t.Errorf("out = %q", out.String())
	}
	if c := f.saw("block close"); len(c) != 0 {
		t.Errorf("closed: %q", c)
	}
}
