package render

import (
	"slices"
	"strings"
	"testing"
)

// TestURLRunningTextForms: in running text, a URL with its scheme in capitals
// is a URL like any other, and the host after any other "://" shows in ASCII
// but is no link, in the pane and in the v view (fix-unopenable-url-host, F4,
// F8).
func TestURLRunningTextForms(t *testing.T) {
	const evil, safe = "ex\u0430mple.com", "xn--exmple-4nf.com"
	for _, tc := range []struct {
		name, in, want string
		links          []string
	}{
		{"a scheme in capitals", "see HTTPS://" + evil + "/ z", "see https://" + safe + "/ z", []string{"https://" + safe + "/"}},
		{"a capital, an ASCII host", "see Https://Example.com/a z", "see https://example.com/a z", []string{"https://example.com/a"}},
		{"ftp in capitals", "see FTP://" + evil + "/ z", "see FTP://" + safe + "/ z", []string{"FTP://" + safe + "/"}},
		{"another scheme", "see wss://" + evil + "/ and irc://" + evil + "/ z", "see wss://" + safe + "/ and irc://" + safe + "/ z", nil},
		{"an invisible character in the scheme", "see ht\u200btps://" + evil + "/ z", "see ht\u200btps://" + safe + "/ z", nil},
		{"www. in capitals", "see WWW." + evil + "/ z", "see WWW." + safe + "/ z", nil},
		{"a closing quote before an escape", "\u201chttps://" + evil + "\u201d\x1b[m z", "\u201chttps://" + safe + "\u201d␛ z", nil},
	} {
		for _, md := range []bool{false, true} {
			m := Message{Text: tc.in, Markdown: md}
			for _, ph := range []bool{false, true} {
				want := tc.want
				if ph {
					want = strings.ReplaceAll(want, "␛", "⟨ESC⟩[m")
				}
				if got := linesText(Body(m, Options{Width: 200, Placeholders: ph})); got != "▏ "+want+"\n" {
					t.Errorf("%s, markdown %v, placeholders %v: drew %q, want %q", tc.name, md, ph, got, want)
				}
			}
			if got := linkTexts(m); !slices.Equal(got, tc.links) {
				t.Errorf("%s, markdown %v: listed %q, want %q", tc.name, md, got, tc.links)
			}
		}
	}
}
