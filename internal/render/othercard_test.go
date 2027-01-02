package render

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// The card of an embed that is no file (slice M4.6a, docs/briefs/M4.6a.md).

// M4.6a C9 (B7): at every width from 8 to 120 cells the first row is one row
// within the width; the kind's name goes first, then the title is cut, to no
// fewer than 4 cells, then the hint goes, then the host is cut at its start;
// a host is whole wherever it has room beside 4 cells of title; else it loses
// its port, also one of 60 digits, and a name cut then ends as it does.
func TestOtherCardWidthProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	words := []string{"a", "demo", "日本語", "👩\u200d💻", " ", ".", "verylongwordwithoutanybreak", "é", "-"}
	pick := func(n int) string {
		var b strings.Builder
		for range n {
			b.WriteString(words[r.IntN(len(words))])
		}
		return b.String()
	}
	label := func(n int) string {
		const chars = "abcdefghij0123456789-"
		b := make([]byte, n)
		for i := range b {
			b[i] = chars[r.IntN(len(chars))]
		}
		return string(b)
	}
	names := map[string]string{"": ""} // each host without its port
	for i := range 20000 {
		o := Options{Width: 8 + i%113, ASCII: i%2 == 0}
		c := Card{Other: true, Title: sanitize.Ident("T" + pick(r.IntN(14))), Link: r.IntN(3) != 0}
		if r.IntN(4) != 0 {
			c.Kind = sanitize.Ident("kind" + label(r.IntN(12)))
		}
		if r.IntN(4) != 0 {
			name := "h" + label(r.IntN(40)) + ".example"
			if r.IntN(5) == 0 {
				name = "[2001:db8::" + strconv.Itoa(1+r.IntN(9999)) + "]"
			}
			ports := []string{"", ":8443", ":" + strings.Repeat("0", 57) + "443"}
			c.Host = sanitize.Line(name + ports[r.IntN(len(ports))])
			names[c.Host.String()] = name
		}
		if r.IntN(5) == 0 {
			c.Desc = sanitize.LineCells("d"+pick(r.IntN(30)), 1024)
		}
		rows := Body(Message{Cards: []Card{c}}, o)
		want := 1
		if c.Desc.String() != "" {
			want = 2
		}
		if len(rows) != want {
			t.Fatalf("width %d: %d rows for %+v", o.Width, len(rows), c)
		}
		for _, l := range rows {
			if l.Width() > o.width() {
				t.Fatalf("width %d: %d cells: %q", o.Width, l.Width(), l.Text())
			}
		}
		g := o.glyphs()
		glyph := g.card
		row := rows[0].Text()
		room := o.width() - sanitize.StringWidth(g.gutter) - sanitize.StringWidth(glyph)
		if room < cardTitleMin {
			continue // the glyph leaves the title no room: only the width holds
		}
		rest, ok := strings.CutPrefix(row, g.gutter+glyph)
		if !ok {
			t.Fatalf("width %d: %q", o.Width, row)
		}
		pieces := strings.Split(rest, "  ")
		title := c.Title.String()
		tw := sanitize.StringWidth(title)
		floor := min(tw, cardTitleMin)
		cells := func(s string) int {
			if s == "" {
				return 0
			}
			return 2 + sanitize.StringWidth(s)
		}
		kind, host, hint := c.Kind.String(), c.Host.String(), ""
		if c.Link {
			hint = cardHint
		}
		all := tw+cells(kind)+cells(host)+cells(hint) <= room
		name := names[host]
		var wantHost string
		alone := false
		switch beside := room - floor - 2; {
		case host == "":
		case beside >= sanitize.StringWidth(host):
			wantHost = host
		case beside >= sanitize.StringWidth(name):
			wantHost = name
		case beside >= sanitize.StringWidth(g.ellipsis)+1:
			wantHost = "cut"
		default:
			alone = true
		}
		wantHint := hint != "" && !alone && room-cells(host)-cells(hint) >= floor
		var gotKind, gotHost, gotHint string
		for _, p := range pieces[1:] {
			switch {
			case p == cardHint:
				gotHint = p
			case strings.HasPrefix(p, "kind"):
				gotKind = p
			default:
				gotHost = p
			}
		}
		if (gotKind != "") != (all && kind != "") {
			t.Fatalf("width %d: kind %q, all fits %v: %q", o.Width, gotKind, all, row)
		}
		if (gotHint != "") != wantHint {
			t.Fatalf("width %d: hint %q, want %v: %q (%+v)", o.Width, gotHint, wantHint, row, c)
		}
		switch {
		// A title cut at a wide rune may leave the cell the host lacks.
		case wantHost == "cut" && gotHost == name && sanitize.StringWidth(pieces[0]) < floor:
		case wantHost == "cut":
			end, ok := strings.CutPrefix(gotHost, g.ellipsis)
			if !ok || end == "" || !strings.HasSuffix(name, end) {
				t.Fatalf("width %d: host %q cut as %q: %q", o.Width, host, gotHost, row)
			}
		case gotHost != wantHost:
			t.Fatalf("width %d: host %q, want %q: %q", o.Width, gotHost, wantHost, row)
		}
		// The title: whole, or cut with the ellipsis to no fewer than its
		// floor (a wide rune may leave one cell unused).
		if got := pieces[0]; got != title {
			if !strings.HasSuffix(got, g.ellipsis) {
				t.Fatalf("width %d: title %q of %q", o.Width, got, title)
			}
			if w := sanitize.StringWidth(got); wantHost != "" && w < floor-1 {
				t.Fatalf("width %d: title %q of %d cells beside %q", o.Width, got, w, gotHost)
			}
			if tw < cardTitleMin && wantHost != "" {
				t.Fatalf("width %d: a title of %d cells cut: %q", o.Width, tw, row)
			}
		}
	}
}

// M4.6a C9 (B7): a port can't push the name of the host out of a short row.
func TestOtherCardLongPort(t *testing.T) {
	port := ":" + strings.Repeat("0", 57) + "443"
	for _, tc := range []struct {
		host  string
		width int
		want  string
	}{
		{"evil.example" + port, 44, "▏ ▤ Your bank  evil.example"},
		{"evil.example" + port, 120, "▏ ▤ Your bank  evil.example" + port + "  o: link"},
		{"evil.example" + port, 20, "▏ ▤ You…  …l.example"},
		{"evil.example:8443", 26, "▏ ▤ Your ba…  evil.example"},
		{"[2001:db8::1]" + port, 44, "▏ ▤ Your bank  [2001:db8::1]"},
		{"[2001:db8::1]", 18, "▏ ▤ You…  …db8::1]"},
	} {
		c := Card{Other: true, Title: sanitize.Ident("Your bank"), Host: sanitize.Line(tc.host), Link: true}
		if got := Body(Message{Cards: []Card{c}}, Options{Width: tc.width})[0].Text(); got != tc.want {
			t.Errorf("%s at %d: %q, want %q", tc.host, tc.width, got, tc.want)
		}
	}
}

// M4.6a C14 (B11): in the text view, where the first row wraps, the kind's
// name and the host are on rows of their own, indented 4 cells, which no row
// of the title or of the description is.
func TestOtherCardViewRows(t *testing.T) {
	c := Card{Other: true, Title: sanitize.Ident("Sign in to your account at chat.example"),
		Kind: sanitize.Ident("poll"), Host: sanitize.Line("evil.example"), Link: true}
	// No host that can be read: a description that looks like one stays under
	// the title.
	unread := Card{Other: true, Title: sanitize.Ident("Sign in to your account now"),
		Desc: sanitize.LineCells("bank.example", 1024), Link: true}
	unreadKind, read := unread, unread
	unreadKind.Kind = sanitize.Ident("poll")
	read.Host = sanitize.Line("login.evil.example:8443")
	for _, tc := range []struct {
		name  string
		card  Card
		width int
		want  []string
	}{
		{"one row", c, 80, []string{"▤ Sign in to your account at chat.example  poll  evil.example"}},
		{"the title alone fits", c, 45, []string{"▤ Sign in to your account at chat.example", "    poll  evil.example"}},
		{"the title wraps", c, 30, []string{"▤ Sign in to your account at", "chat.example", "    poll  evil.example"}},
		{"the kind and the host wrap", c, 16, []string{"▤ Sign in to", "your account at", "chat.example", "    poll", "    evil.example"}},
		{"no host", unread, 28, []string{"▤ Sign in to your account", "now", "  bank.example"}},
		{"a kind, no host", unreadKind, 30, []string{"▤ Sign in to your account now", "    poll", "  bank.example"}},
		{"a host", read, 30, []string{"▤ Sign in to your account now", "    login.evil.example:8443", "  bank.example"}},
		{"a host that wraps", read, 15, []string{"▤ Sign in to", "your account", "now", "    login.evil.", "    example:", "    8443", "  bank.example"}},
		{"no kind and no host", Card{Other: true, Title: c.Title, Desc: sanitize.Line("about")}, 30,
			[]string{"▤ Sign in to your account at", "chat.example", "  about"}},
	} {
		var got []string
		for _, l := range View(Message{Cards: []Card{tc.card}}, Options{Width: tc.width}) {
			got = append(got, strings.TrimRight(l.Text(), " "))
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s, width %d: %q, want %q", tc.name, tc.width, got, tc.want)
		}
	}
	// In the narrowest views too, and no row is wider than the view.
	read.Kind = unreadKind.Kind
	for w := range 41 {
		o := Options{Width: w}
		inHost := 0
		for _, l := range View(Message{Cards: []Card{read}}, o) {
			if l.Width() > o.width() {
				t.Errorf("width %d: %d cells: %q", w, l.Width(), l.Text())
			}
			if strings.HasPrefix(l.Text(), "    ") {
				inHost += len(strings.ReplaceAll(l.Text(), " ", ""))
			}
		}
		if want := len("poll" + "login.evil.example:8443"); inHost != want {
			t.Errorf("width %d: %d of %d characters at the host's indent", w, inHost, want)
		}
	}
}

// otherMockup are the mockup's four cards (docs/mockups/m4.6-append-embeds.html),
// then one with each of a kind and a host alone, and neither.
var otherMockup = []Card{
	{Other: true, Title: sanitize.Ident("Deploys, last 24 h"), Host: sanitize.Line("status.chat.example"),
		Desc: sanitize.Line("Twelve deploys, one rolled back"), Link: true},
	{Other: true, Title: sanitize.Ident("actions"), Desc: sanitize.Line("Type /join #1724803950000 to accept.")},
	{Other: true, Title: sanitize.Ident("make test"), Kind: sanitize.Ident("terminal"),
		Desc: sanitize.Line("Terminal output. Open it to watch."), Link: true},
	{Other: true, Title: sanitize.Ident("Lunch on Friday?"), Kind: sanitize.Ident("poll"), Host: sanitize.Line("vote.example"), Link: true},
	{Other: true, Title: sanitize.Ident("Build 12"), Kind: sanitize.Ident("iframe"), Link: true},
	{Other: true, Title: sanitize.Ident("Build 12"), Host: sanitize.Line("ci.example"), Link: true},
	{Other: true, Title: sanitize.Ident("Build 12")},
}

// M4.6a C6 (B4): in ASCII mode the glyph is `[card]`, and a file's stays.
func TestOtherCardGlyph(t *testing.T) {
	rows := Body(Message{Cards: slices.Concat(otherMockup[3:4], []Card{{Title: sanitize.Ident("a.bin")}})}, Options{Width: 72, ASCII: true})
	if got := []string{rows[0].Text(), rows[1].Text()}; !slices.Equal(got, []string{
		": [card] Lunch on Friday?  poll  vote.example  o: link", ": [file] a.bin  o: link"}) {
		t.Errorf("%q", got)
	}
}
