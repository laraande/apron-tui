package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// offerPublish says posted only when the yes was given (asked or
// PUBLISH=yes), the push succeeded and the comment was posted: every
// other outcome keeps the run's window open.
func TestOfferPublishPostedOnlyWhenPushedAndCommented(t *testing.T) {
	for _, tc := range []struct {
		name, mode, comment, answer string
		served                      bool  // Pages serves the page
		postErr                     error // the comment fails
		notPublishable              bool
		noTerminal                  bool // PUBLISH=ask with nothing to ask on
		refused                     bool // the comment failed the privacy check
		posted                      bool
	}{
		{name: "ask, yes", mode: "ask", comment: "ask", answer: "y\n", served: true, posted: true},
		{name: "PUBLISH=yes", mode: "yes", comment: "ask", served: true, posted: true},
		{name: "ask, declined", mode: "ask", comment: "ask", answer: "n\n", served: true},
		{name: "PUBLISH=no", mode: "no", comment: "ask", served: true},
		{name: "yes, COMMENT=no", mode: "yes", comment: "no", served: true},
		{name: "yes, the page is never served", mode: "ask", comment: "ask", answer: "y\n"},
		{name: "yes, the comment fails", mode: "ask", comment: "ask", answer: "y\n", served: true, postErr: errors.New("gh: HTTP 502")},
		{name: "PUBLISH=yes, not publishable", mode: "yes", comment: "ask", served: true, notPublishable: true},
		{name: "ask, no terminal", mode: "ask", comment: "ask", served: true, noTerminal: true},
		{name: "yes, the comment refused", mode: "ask", comment: "ask", answer: "y\n", served: true, refused: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, _, _ := publishFixture(t)
			isTerminal = func() bool { return !tc.noTerminal }
			if !tc.served {
				pageServed = func(string) (int, error) { return 404, nil }
			}
			if tc.postErr != nil {
				postComment = func(string, string) (string, error) { return "", tc.postErr }
			}
			f.o.stepMode = tc.notPublishable
			var out strings.Builder
			p := preparePublish(f.o, []*report{f.rep}, nil, &out)
			if tc.refused {
				refuseComment(t, p)
			}
			_, posted, _ := offerPublish(tc.mode, tc.comment, f.o, p, strings.NewReader(tc.answer), &out)
			if posted != tc.posted {
				t.Errorf("posted %v, want %v\n%s", posted, tc.posted, out.String())
			}
			if tc.refused && !strings.Contains(out.String(), "published; the comment was not posted: it names this machine") {
				t.Errorf("the refused comment's exit was not reached:\n%s", out.String())
			}
		})
	}
}

// refuseComment marks the comment of p's copy as refused, as the
// privacy check does for a comment that names this machine.
func refuseComment(t *testing.T, p *publication) {
	t.Helper()
	if p == nil {
		t.Fatal("not publishable")
	}
	path := filepath.Join(filepath.Dir(p.dir), manifestName)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	m["comment_refused"] = "it names this machine"
	if b, err = json.Marshal(m); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// failingClose is a rex whose block close fails.
type failingClose struct{ *fakeRex }

func (f failingClose) run(args ...string) ([]byte, error) {
	b, err := f.fakeRex.run(args...)
	if len(args) > 1 && args[0] == "block" && args[1] == "close" {
		return nil, errors.New("rex: no server")
	}
	return b, err
}

// closeIfPublished closes the run's window and removes its run
// directory, as handcheck close does, only for a posted run; a run not
// posted, or a close that fails, keeps them and says how to close it.
func TestCloseIfPublished(t *testing.T) {
	base, err := handcheckBase()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(filepath.Join(base, "runs")) })
	rex := func() *fakeRex {
		return &fakeRex{
			windows: `{"windows":[{"window_id":"w1","label":"hc-pr7"}]}`,
			blocks:  `{"blocks":[{"block_id":"b1","label":"hc server","window_id":"w1"},{"block_id":"b2","label":"hc alice","window_id":"w1"}]}`,
		}
	}

	t.Run("not posted", func(t *testing.T) {
		dir, err := freshRunDir(base, "hc-pr7")
		if err != nil {
			t.Fatal(err)
		}
		f := rex()
		var out strings.Builder
		closeIfPublished(false, true, &rexDriver{r: f, session: "s", window: "hc-pr7"}, "self", &out)
		if len(f.calls) != 0 || out.Len() != 0 {
			t.Errorf("calls %q, printed %q", f.calls, out.String())
		}
		if _, err := os.Stat(dir); err != nil {
			t.Errorf("the run directory is gone: %v", err)
		}
	})

	t.Run("posted", func(t *testing.T) {
		dir, err := freshRunDir(base, "hc-pr7")
		if err != nil {
			t.Fatal(err)
		}
		f := rex()
		var out strings.Builder
		closeIfPublished(true, true, &rexDriver{r: f, session: "s", window: "hc-pr7"}, "self", &out)
		if got := f.saw("block close"); len(got) != 1 || got[0] != "block close -s s b1 b2" {
			t.Errorf("closed %q", got)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("%s is left: %v", dir, err)
		}
		if !strings.Contains(out.String(), "Closed the hc-pr7 window's 2 panes") {
			t.Errorf("printed %q", out.String())
		}
	})

	t.Run("posted, the close fails", func(t *testing.T) {
		dir, err := freshRunDir(base, "hc-pr7")
		if err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		closeIfPublished(true, true, &rexDriver{r: failingClose{rex()}, session: "s", window: "hc-pr7"}, "self", &out)
		if _, err := os.Stat(dir); err != nil {
			t.Errorf("the run directory is gone after a failed close: %v", err)
		}
		if s := out.String(); !strings.Contains(s, "not closed") || !strings.Contains(s, "make handcheck-close WINDOW=hc-pr7") {
			t.Errorf("printed %q", s)
		}
	})

	t.Run("posted, a check failed", func(t *testing.T) {
		dir, err := freshRunDir(base, "hc-pr7")
		if err != nil {
			t.Fatal(err)
		}
		f := rex()
		var out strings.Builder
		closeIfPublished(true, false, &rexDriver{r: f, session: "s", window: "hc-pr7"}, "self", &out)
		if got := f.saw("block close"); len(got) != 0 {
			t.Errorf("closed %q after a failed check", got)
		}
		if _, err := os.Stat(dir); err != nil {
			t.Errorf("the run directory is gone after a failed check: %v", err)
		}
		if s := out.String(); !strings.Contains(s, "stays open: a check failed") || !strings.Contains(s, "make handcheck-close WINDOW=hc-pr7") {
			t.Errorf("printed %q", s)
		}
	})

	t.Run("posted, one pane", func(t *testing.T) {
		if _, err := freshRunDir(base, "hc-pr7"); err != nil {
			t.Fatal(err)
		}
		f := &fakeRex{
			windows: `{"windows":[{"window_id":"w1","label":"hc-pr7"}]}`,
			blocks:  `{"blocks":[{"block_id":"b1","label":"hc server","window_id":"w1"}]}`,
		}
		var out strings.Builder
		closeIfPublished(true, true, &rexDriver{r: f, session: "s", window: "hc-pr7"}, "self", &out)
		if !strings.Contains(out.String(), "Closed the hc-pr7 window's 1 pane:") {
			t.Errorf("printed %q", out.String())
		}
	})

	t.Run("posted, the window already gone", func(t *testing.T) {
		dir, err := freshRunDir(base, "hc-pr7")
		if err != nil {
			t.Fatal(err)
		}
		f := &fakeRex{windows: `{"windows":[]}`, blocks: `{"blocks":[]}`}
		var out strings.Builder
		closeIfPublished(true, true, &rexDriver{r: f, session: "s", window: "hc-pr7"}, "self", &out)
		if !strings.Contains(out.String(), "No hc-pr7 window was left to close") {
			t.Errorf("printed %q", out.String())
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("%s is left: %v", dir, err)
		}
	})
}
