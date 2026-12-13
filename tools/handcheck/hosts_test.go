package main

import (
	"strings"
	"testing"
)

// A URL cut at a row's end inside its host is read by its joined host
// only: an allowed host cut that way is not refused for the cut part
// (chat.exa), and a refused one is still refused, by its joined host.
// A host that ends at a row's end with nothing joined to it is read as
// it is, and so is one the joined host goes on from with a dot (a whole
// host, the next row starting with .example.com), or that the cut ends
// with a dot (a whole host ending a sentence).
func TestProblemsHostCutAtRowEnd(t *testing.T) {
	h := hostRules{allowed: map[string]bool{"chat.scenario-host.net": true}}
	for _, c := range []struct {
		text string
		want string // the host refused, "" for none
	}{
		{"dial https://chat.exa\nmple.com/x: refused", ""},
		{"dial https://chat.exa   \nmple.com/x: refused", ""}, // padding before the row's end
		{"dial https://chat.scenario-\nhost.net/ws: refused", ""},
		{"dial https://intranet.corp-se\ncret.net/ws: refused", "intranet.corp-secret.net"},
		{"mail admin@chat.exa\nmple.com", ""},
		{"dial https://intranet.corp-secret.net\n", "intranet.corp-secret.net"},
		{"dial https://intranet.corp-secret.net\n/ws", "intranet.corp-secret.net"},
		// A host cut after a dot is read as it is too: it may be a whole
		// host ending a sentence, the next row starting with example.com.
		{"dial https://intranet.corp-secret.net.\nexample.com/x", "intranet.corp-secret.net"},
		{"dial https://chat.\nexample.com/x: refused", "chat"},
		// A whole host at a row's end, the next row starting with a dot:
		// read as it is, though the joined host is allowed.
		{"dial https://intranet.corp-secret.net\n.example.com/x", "intranet.corp-secret.net"},
		// The same reading refuses an allowed host cut just before a dot.
		{"dial https://chat\n.example.com/x", "chat"},
		// Only the joined host at the same place counts: a longer host
		// named elsewhere in the text doesn't make this one a cut.
		{"https://secret.corp\nuser@x.example.com and https://secret.corporate.example.com", "secret.corp"},
		{"https://chat.exa\nmple.com and https://chat.exa", "chat.exa"},
		// A letter whose lower case is shorter (the Kelvin sign) on the
		// next row doesn't move where the joined host starts.
		{"dial https://chat.exa\nmple.co\u212A/x: refused", "chat.example.cok"},
	} {
		got := h.problems("the comment", c.text)
		if c.want == "" {
			if len(got) > 0 {
				t.Errorf("%q: %q, want none", c.text, got)
			}
			continue
		}
		if len(got) != 1 || !strings.HasSuffix(got[0], ": "+c.want) {
			t.Errorf("%q: %q, want only %s", c.text, got, c.want)
		}
	}
}
