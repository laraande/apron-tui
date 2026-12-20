package main

import (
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
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, _, _ := publishFixture(t)
			isTerminal = func() bool { return true }
			if !tc.served {
				pageServed = func(string) (int, error) { return 404, nil }
			}
			if tc.postErr != nil {
				postComment = func(string, string) (string, error) { return "", tc.postErr }
			}
			f.o.stepMode = tc.notPublishable
			var out strings.Builder
			p := preparePublish(f.o, []*report{f.rep}, nil, &out)
			_, posted, _ := offerPublish(tc.mode, tc.comment, f.o, p, strings.NewReader(tc.answer), &out)
			if posted != tc.posted {
				t.Errorf("posted %v, want %v\n%s", posted, tc.posted, out.String())
			}
		})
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
		closeIfPublished(false, &rexDriver{r: f, session: "s", window: "hc-pr7"}, "self", &out)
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
		closeIfPublished(true, &rexDriver{r: f, session: "s", window: "hc-pr7"}, "self", &out)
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
		closeIfPublished(true, &rexDriver{r: failingClose{rex()}, session: "s", window: "hc-pr7"}, "self", &out)
		if _, err := os.Stat(dir); err != nil {
			t.Errorf("the run directory is gone after a failed close: %v", err)
		}
		if s := out.String(); !strings.Contains(s, "not closed") || !strings.Contains(s, "make handcheck-close WINDOW=hc-pr7") {
			t.Errorf("printed %q", s)
		}
	})
}
