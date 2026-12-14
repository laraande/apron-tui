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
// with a dot (a whole host ending a sentence). An email domain is read
// on through a hyphen to a row's end, and a row's end may hold tabs and
// a \r before its line break.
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
		// A row's end may have tabs in its padding (a pull request's
		// text keeps them) and a \r before its line break (Windows line
		// ends, should a text keep them).
		{"dial https://chat.exa\t\nmple.com/x: refused", ""},
		{"dial https://chat.exa\r\nmple.com/x: refused", ""},
		{"dial https://chat.exa \t \r\nmple.com/x: refused", ""},
		{"dial https://intranet.corp-se\t\r\ncret.net/ws: refused", "intranet.corp-secret.net"},
		// A \r alone is no row's end.
		{"dial https://chat.exa\rmple.com/x: refused", "chat.exa"},
		// An email domain cut after a hyphen: its match stops short of
		// the row's end (the part before the hyphen ends in letters), so
		// the cut test reads on to the row's end.
		{"mail admin@chat.scenario-h\nost.net", ""},
		{"mail admin@chat.scenario-h \t\r\nost.net", ""},
		{"mail admin@intranet.corp-se\ncret.net", "intranet.corp-secret.net"},
		// Not at a row's end, or with no longer host joined: read as it is.
		{"mail admin@chat.scenario-h ost.net", "chat.scenario"},
		{"mail admin@secret.net-x\n", "secret.net"},
		// What an email domain is read on through holds no dot and ends
		// with a host character: secret.net then .- or - (or --,
		// punctuation) is not taken as cut, and is read as it is.
		{"mail admin@secret.net.-\nx.example.com", "secret.net"},
		{"mail admin@secret.net-\nx.example.com", "secret.net"},
		{"mail admin@secret.net--\nhost.test", "secret.net"},
		{"mail admin@chat.ex-am.p\nle.example.com", "chat.ex"},
		{"mail admin@secret.net.\nexample.com", "secret.net"},
		// A host ending with a dot then hyphens is cut next to a dot too.
		{"dial https://secret.net.-\nx.example.com/x", "secret.net.-"},
		{"dial https://chat.\r\nexample.com/x: refused", "chat"},
		// A URL host holding a character outside a to z, digits, dots and
		// hyphens (markdown emphasis after a whole host ending a
		// sentence) is not taken as cut; the host is read without it.
		{"dial https://secret.net.*\nx.example.com/x", "secret.net"},
		{"see https://secret.net._\nx.example.com", "secret.net"},
		{"see https://secret.net.~~\nx.example.com", "secret.net"},
		{"see https://secret.net*\nx.example.com", "secret.net"},
		// So is a bracketed IPv6 host, and an internationalized one (on
		// the safe side); a Kelvin sign in the cut part lower-cases to k
		// and is cut as before.
		{"dial https://[fe80::1]\nx.example.com/x", "fe80::1"},
		{"dial https://caf\u00e9.exa\nmple.com/x", "caf\u00e9.exa"},
		{"dial https://\u212Achat.exa\nmple.com/x", ""},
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

// A host from the private-hosts file split at a row's end whose padding
// holds a tab, or whose line break is \r\n, is found in the joined form.
func TestProblemsPrivateHostSplitAtRowEndWithTabOrCR(t *testing.T) {
	h := hostRules{private: []string{"corp-secret.net"}}
	for _, text := range []string{"see corp-se\t\ncret.net", "see corp-se\r\ncret.net", "see corp-se \t\r\ncret.net"} {
		got := h.problems("the comment", text)
		if len(got) == 0 || !strings.Contains(got[0], "a host from") {
			t.Errorf("%q: %q, want the private host refused", text, got)
		}
	}
}

// An address in markdown emphasis is read without the marks: an email
// domain ends before a _ (a word character, so a word boundary alone
// missed the address), and a URL's host is read without * _ ~ at its
// end. A _ inside a URL's host stays part of it.
func TestProblemsAddressInEmphasis(t *testing.T) {
	var h hostRules
	for _, c := range []struct {
		text string
		want string // the host refused, "" for none
	}{
		{"mail _admin@secret.net_ now", "secret.net"},
		{"mail admin@secret.net_", "secret.net"},
		{"mail __admin@secret.net__", "secret.net"},
		{"mail _admin@chat.example.com_ now", ""},
		{"see **https://chat.example.com** now", ""},
		{"see _https://chat.example.com_ now", ""},
		{"see ~~https://chat.example.com~~", ""},
		{"see ~~https://secret.net~~", "secret.net"},
		{"see **https://secret.net.**", "secret.net"},
		{"see https://example.com_secret.net/x", "example.com_secret.net"},
		{"see https://example.com*secret.net/x", "example.com*secret.net"},
		// The character after a domain may be the next address's whole
		// local part: that address is read too.
		{"x@chat.example.com.@secret.net", "secret.net"},
		{"x@chat.example.com-@secret.net", "secret.net"},
		{"x@chat.example.com_@secret.net", "secret.net"},
		{"x@chat.example.com+@secret.net", "secret.net"},
		{"x@chat.example.com%@secret.net", "secret.net"},
		// A module version is still no address.
		{"websocket@v1.8.12_x", ""},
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
