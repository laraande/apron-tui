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
	got := staleWindows(labels, prs)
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

func staleFakes(t *testing.T, prs []prState, prErr error, terminal bool) *fakeRex {
	t.Helper()
	f := &fakeRex{
		windows: `{"windows":[{"window_id":"w1","label":"hc-compose"},{"window_id":"w2","label":"hc-open-one"},{"window_id":"w3","label":"hc-pr430"},{"window_id":"w4","label":"idle"}]}`,
		blocks:  `{"blocks":[{"block_id":"b1","label":"hc server","window_id":"w1"},{"block_id":"b2","label":"hc client 1","window_id":"w1"},{"block_id":"b3","label":"hc server","window_id":"w3"},{"block_id":"b4","label":"shell","window_id":"w2"}]}`,
	}
	origRex, origPRs, origTerm := newRexer, listPRs, isTerminal
	t.Cleanup(func() { newRexer, listPRs, isTerminal = origRex, origPRs, origTerm })
	newRexer = func() rexer { return f }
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
