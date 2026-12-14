package ui

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// The rest of the server panel's top (slice M2.4e3, brief
// docs/briefs/M2.4e3.md): Description, Account, Capabilities and Files.

// topRow is the value of the top's row label in a panel at least 50
// columns inside, the row's continuation rows joined with a space; ""
// when the row is not drawn.
func topRow(m *Shell, label string) string {
	g := m.panelGeom(m.width, m.height)
	rows, refs := m.panelRows(g.inner)
	var out []string
	in := false
	for k, r := range rows {
		if refs[k].seq >= 0 {
			break
		}
		text := ansi.Strip(r.styled(true, false))
		head := strings.TrimSpace(text[:min(panelLabel, len(text))])
		switch {
		case head == label:
			in = true
		case head != "" || strings.TrimSpace(text) == "":
			in = false
		}
		if in {
			out = append(out, strings.TrimSpace(text[min(panelLabel, len(text)):]))
		}
	}
	return strings.Join(out, " ")
}

// topStyle is the style of the value on row label's first row.
func topStyle(m *Shell, label string) style {
	g := m.panelGeom(m.width, m.height)
	rows, _ := m.panelRows(g.inner)
	for _, r := range rows {
		if strings.HasPrefix(ansi.Strip(r.styled(true, false)), label+" ") && len(r) > 1 {
			return r[1].st
		}
	}
	return 255
}

// C3, B2, item 21: no Description row before the first server frame, nor
// for a frame without one, with an empty one, or with one that renders to
// nothing; a later frame without it removes the row, and one with a new
// text replaces it.
func TestServerPanelDescriptionCleared(t *testing.T) {
	m, _ := logShell()
	keys(m, "f3")
	if got := topRow(m, "Description"); got != "" {
		t.Errorf("before the first frame: %q", got)
	}
	for _, d := range []string{"", "   ", "[ref]: https://example.com/", "---"} {
		feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Apron: 11, Description: d}}})
		if got := topRow(m, "Description"); got != "" {
			t.Errorf("%q: %q", d, got)
		}
	}
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Apron: 11, Description: "**first**"}}})
	if got := topRow(m, "Description"); got != "first" {
		t.Errorf("first: %q", got)
	}
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Apron: 11, Description: "second"}}})
	if got := topRow(m, "Description"); got != "second" {
		t.Errorf("replaced: %q", got)
	}
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Apron: 11}}})
	if got := topRow(m, "Description"); got != "" {
		t.Errorf("a frame without it: %q", got)
	}
}

// C2, B2: the description is drawn through render.Markdown: emphasis
// styled, a raw HTML tag as its text; with no gutter.
func TestServerPanelDescriptionMarkdown(t *testing.T) {
	m, _ := logShell()
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Apron: 11, Description: "a *b* <i>c</i>"}}})
	keys(m, "f3")
	if got := topRow(m, "Description"); got != "a b <i>c</i>" {
		t.Errorf("text %q", got)
	}
	row := screenRowStyled(m, "Description")
	if !strings.Contains(row, "\x1b[3mb") {
		t.Errorf("the emphasis is not italic: %q", row)
	}
	if strings.Contains(ansi.Strip(row), "▏") {
		t.Errorf("a gutter: %q", row)
	}
}

// C4, B2: the rendered lines are kept while the text and the width are
// the same, and rendered again when either changes.
func TestServerPanelDescriptionCache(t *testing.T) {
	m, _ := logShell()
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Apron: 11, Description: "words to wrap at the width of the panel, " + strings.Repeat("more ", 20)}}})
	keys(m, "f3")
	s := &m.servers[0]
	_ = screen(m)
	n := s.descR.renders
	if n == 0 {
		t.Fatal("not rendered")
	}
	_ = screen(m)
	keys(m, "k", "g")
	_ = screen(m)
	if s.descR.renders != n {
		t.Errorf("rendered again for the same text and width: %d, then %d", n, s.descR.renders)
	}
	feed(m, tea.WindowSizeMsg{Width: 60, Height: 30})
	_ = screen(m)
	if s.descR.renders != n+1 || s.descR.w == 0 {
		t.Errorf("a new width: %d renders, want %d", s.descR.renders, n+1)
	}
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Apron: 11, Description: "other"}}})
	_ = screen(m)
	if s.descR.renders != n+2 || s.descR.text != "other" {
		t.Errorf("a new text: %d renders, want %d", s.descR.renders, n+2)
	}
	// The same text in a new frame is not rendered again.
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Apron: 11, Description: "other"}}})
	_ = screen(m)
	if s.descR.renders != n+2 {
		t.Errorf("the same text again: %d renders, want %d", s.descR.renders, n+2)
	}
}

// C5, B3: the capabilities sorted, once each, through sanitize.Ident,
// joined by `, ` and wrapped; `not yet` before the first frame, `none`
// for an empty list, and the latest frame's while not live.
func TestServerPanelCapabilities(t *testing.T) {
	m, _ := logShell()
	keys(m, "f3")
	if got, st := topRow(m, "Capabilities"), topStyle(m, "Capabilities"); got != "not yet" || st != stFaint {
		t.Errorf("before the first frame: %q (%v)", got, st)
	}
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Apron: 11}}})
	if got, st := topRow(m, "Capabilities"), topStyle(m, "Capabilities"); got != "none" || st != stFaint {
		t.Errorf("none: %q (%v)", got, st)
	}
	caps := []string{"typing", "rooms", "ed\u200bit", "rooms", "\u200b", "history"}
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Apron: 11, Capabilities: caps}}})
	if got, st := topRow(m, "Capabilities"), topStyle(m, "Capabilities"); got != "?, edit, history, rooms, typing" || st != stPlain {
		t.Errorf("listed: %q (%v)", got, st)
	}
	feed(m, backoffWhy(reasonReset, 0), st(client.Connecting))
	if got := topRow(m, "Capabilities"); got != "?, edit, history, rooms, typing" {
		t.Errorf("not live: %q", got)
	}
	// Wrapped at its spaces, at most the value column wide.
	var many []string
	for i := range 30 {
		many = append(many, "capability"+string(rune('a'+i%26))+strings.Repeat("x", i%5))
	}
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Apron: 11, Capabilities: many}}})
	g := m.panelGeom(m.width, m.height)
	rows, _ := m.panelRows(g.inner)
	n := 0
	for _, r := range rows {
		text := ansi.Strip(r.styled(true, false))
		if strings.Contains(text, "capability") {
			n++
			if v := strings.TrimRight(text[panelLabel:], " "); len(v) > g.inner-panelLabel || strings.HasPrefix(v, " ") {
				t.Errorf("a row past the value column: %q", v)
			}
		}
	}
	if n < 2 {
		t.Errorf("not wrapped: %d rows", n)
	}
}

// C5, B3 (the M2.4e3 code review, C1): a frame whose only capability
// names have nothing visible lists capabilities, so the row is not `none`:
// each such name shows as `?`, as sanitize.Name shows an invisible
// user_id.
func TestServerPanelCapabilitiesInvisibleName(t *testing.T) {
	m, _ := logShell()
	keys(m, "f3")
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Apron: 11, Capabilities: []string{"\u200b", "\u2060"}}}})
	if got, st := topRow(m, "Capabilities"), topStyle(m, "Capabilities"); got != "?" || st != stPlain {
		t.Errorf("invisible names: %q (%v), want ? in the plain color", got, st)
	}
}

// C7, B4: the Account row: the scheme and the user_id, `new each
// connection` for a guest without a token; `signed out` while signed
// out; `not yet` in any other state before the run's first sign-in; the
// last value kept while connecting, reconnecting or disconnected; an
// identity change keeps the scheme; never a name or a token; `-` in
// ASCII.
func TestServerPanelAccount(t *testing.T) {
	m, _ := logShell()
	keys(m, "f3")
	if got, st := topRow(m, "Account"), topStyle(m, "Account"); got != "not yet" || st != stFaint {
		t.Errorf("before a sign-in: %q (%v)", got, st)
	}
	feed(m, st(client.Connecting))
	if got := topRow(m, "Account"); got != "not yet" {
		t.Errorf("connecting: %q", got)
	}
	feed(m, serverMsg{0, client.StateChanged{State: client.Closed, Reason: "refused"}})
	if got := topRow(m, "Account"); got != "not yet" {
		t.Errorf("disconnected before a sign-in: %q", got)
	}
	feed(m, st(client.Connecting), serverMsg{0, client.SignedIn{You: proto.User{UserID: "alice", Name: proto.Some("Alice Liddell")}, Scheme: "token", TokenIssued: true}})
	if got, st := topRow(m, "Account"), topStyle(m, "Account"); got != "token · @alice" || st != stPlain {
		t.Errorf("token: %q (%v)", got, st)
	}
	for _, s := range []client.State{client.Listing, client.Live, client.Backoff, client.Connecting, client.Closed} {
		feed(m, st(s))
		if got := topRow(m, "Account"); got != "token · @alice" {
			t.Errorf("%v: %q", s, got)
		}
	}
	feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "alice2"}, Previous: "alice"}})
	if got := topRow(m, "Account"); got != "token · @alice2" {
		t.Errorf("identity changed: %q", got)
	}
	feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut, Reason: "denied"}})
	if got, st := topRow(m, "Account"), topStyle(m, "Account"); got != "signed out" || st != stFaint {
		t.Errorf("signed out: %q (%v)", got, st)
	}
	// A new sign-in after the sign-out: a guest without a token.
	feed(m, st(client.Connecting), serverMsg{0, client.SignedIn{You: proto.User{UserID: "guest_7"}, Scheme: "guest", NewIdentity: true, Previous: "alice2"}})
	if got := topRow(m, "Account"); got != "guest · @guest_7 · new each connection" {
		t.Errorf("guest without a token: %q", got)
	}
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "guest_8"}, Scheme: "guest", NewIdentity: true, TokenIssued: true, Previous: "guest_7"}})
	if got := topRow(m, "Account"); got != "guest · @guest_8" {
		t.Errorf("guest with a token: %q", got)
	}
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "\u200b"}, Scheme: "token"}})
	if got := topRow(m, "Account"); got != "token · @?" {
		t.Errorf("an invisible user_id: %q", got)
	}
	s := panelText(m)
	if strings.Contains(s, "Alice Liddell") || strings.Contains(s, "s3cr3t") {
		t.Errorf("a name or a token on screen:\n%s", s)
	}
	m.opts.ASCII = true
	if got := topRow(m, "Account"); got != "token - @?" {
		t.Errorf("ASCII: %q", got)
	}
	// A server with no account stored is signed out from the start.
	m2, _ := panelShell(Options{}, 100, 30)
	keys(m2, "f3", "tab")
	if got := topRow(m2, "Account"); got != "signed out" {
		t.Errorf("no account: %q", got)
	}
}

// B4 (the M2.4e3 code review, C4; interim, docs/BACKLOG.md "The Account
// row between a sign-out and the next sign-in"): a sign-out forgets the
// account, so a new sign-in's connection shows `not yet` until it signs
// in, never the account the server denied.
func TestServerPanelAccountAfterSignOut(t *testing.T) {
	m, _ := logShell()
	keys(m, "f3")
	feed(m, st(client.Connecting), serverMsg{0, client.SignedIn{You: proto.User{UserID: "alice"}, Scheme: "token", TokenIssued: true}}, st(client.Live))
	feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut, Reason: "denied"}})
	if got := topRow(m, "Account"); got != "signed out" {
		t.Errorf("signed out: %q", got)
	}
	feed(m, st(client.Connecting))
	if got, st := topRow(m, "Account"), topStyle(m, "Account"); got != "not yet" || st != stFaint {
		t.Errorf("connecting after the sign-out: %q (%v), want not yet, dim", got, st)
	}
	feed(m, serverMsg{0, client.StateChanged{State: client.Closed, Reason: "refused"}})
	if got := topRow(m, "Account"); got != "not yet" {
		t.Errorf("disconnected after the sign-out: %q", got)
	}
	feed(m, st(client.Connecting), serverMsg{0, client.SignedIn{You: proto.User{UserID: "bob"}, Scheme: "token", TokenIssued: true}})
	if got := topRow(m, "Account"); got != "token · @bob" {
		t.Errorf("the new sign-in: %q", got)
	}
}

// C8, B5: the Files row is the server's state directory as given, through
// sanitize.Line, in every state; for a server listed at the start and
// for one a sign-in added; no row when it is not known.
func TestServerPanelFiles(t *testing.T) {
	m, _ := panelShell(Options{}, 100, 30)
	keys(m, "f3")
	if got := topRow(m, "Files"); got != panelFiles {
		t.Errorf("listed: %q", got)
	}
	keys(m, "tab")
	if got := topRow(m, "Files"); got != "~/.local/state/apron-tui/servers/5e6f7a8b1a2b3c4d" {
		t.Errorf("signed out: %q", got)
	}
	m3, _ := logShell()
	keys(m3, "f3")
	if got := topRow(m3, "Files"); got != "" {
		t.Errorf("not known: %q", got)
	}
	m3.servers[0].files = "/state/\x1b[31mred\u202e"
	if got := topRow(m3, "Files"); got != "/state/red" {
		t.Errorf("not sanitized: %q", got)
	}
	// A server a sign-in adds gets the directory Connect gave it.
	w, _, fa := addShell(t, SignInOutcome{User: ada()})
	fa.server = func(addr string) Server {
		return Server{Address: addr, Session: &client.Session{}, Files: "~/state/servers/new"}
	}
	finish(t, w, addLineCmd(w, "/add-server chat2.example"))
	i := slices.IndexFunc(w.servers, func(s server) bool { return s.addr == "wss://chat2.example/" })
	if i < 0 || w.servers[i].files != "~/state/servers/new" {
		t.Fatalf("the added server's files: %+v", w.servers)
	}
}

// C5, B3 (the M2.4e3 pr-ready code review): a long list is wrapped in
// full, never cut at sanitize.MaxLineWidth: 60 names of 18 cells, over
// 1 000 cells joined, each show on a row of their own or beside others.
func TestServerPanelCapabilitiesLongList(t *testing.T) {
	m, _ := logShell()
	keys(m, "f3")
	var many []string
	for i := range 60 {
		many = append(many, fmt.Sprintf("ext:capability-%03d", i))
	}
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Apron: 11, Capabilities: many}}})
	g := m.panelGeom(m.width, m.height)
	rows, _ := m.panelRows(g.inner)
	var all strings.Builder
	for _, r := range rows {
		all.WriteString(ansi.Strip(r.styled(true, false)) + "\n")
	}
	if strings.Contains(all.String(), "…") {
		t.Errorf("the list is cut:\n%s", all.String())
	}
	for _, c := range many {
		if !strings.Contains(all.String(), c) {
			t.Errorf("%s missing", c)
		}
	}
}

// B2 (the M2.4e3 pr-ready code review): in a panel too narrow for
// render.Markdown's least width, 8, the description's lines go on
// under each other instead of losing their last cells.
func TestServerPanelDescriptionNarrow(t *testing.T) {
	m, _ := logShell()
	keys(m, "f3")
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Apron: 11, Description: "abcdefgh ijklmnop"}}})
	rows, _ := m.panelRows(9)
	var all strings.Builder
	for _, r := range rows {
		all.WriteString(strings.ReplaceAll(ansi.Strip(r.styled(true, false)), " ", ""))
	}
	for _, want := range []string{"abcdefg", "ijklmno"} {
		if !strings.Contains(all.String(), want) {
			t.Errorf("%q missing from %q", want, all.String())
		}
	}
	for _, c := range "abcdefghijklmnop" {
		if !strings.ContainsRune(all.String(), c) {
			t.Errorf("%c missing from %q", c, all.String())
		}
	}
}

// B2 (the M2.4e3 pr-ready re-check): splitting a rendered line to a
// narrow width keeps every cluster, wide ones whole on the next row,
// with no row past the width (but a lone cluster wider than it) and no
// blank last row (a run of spaces inside the text may fill a row).
func TestLineSplitProperty(t *testing.T) {
	parts := []string{"a", "b", " ", "日", "本", "語", "e\u0301", "x"}
	r := rand.New(rand.NewPCG(1, 2))
	gen := func() string {
		var b strings.Builder
		for range r.IntN(15) + 1 {
			b.WriteString(parts[r.IntN(len(parts))])
		}
		return b.String()
	}
	clusters := func(s string) int {
		n := 0
		sanitize.Clusters(s, func(string, int) bool { n++; return true })
		return n
	}
	for range 2000 {
		a, b := gen(), gen()
		if strings.TrimSpace(a+b) == "" {
			continue
		}
		w := r.IntN(9) + 1
		l := line{sp(sanitize.Line(a), stBold), sp(sanitize.Line(b), stPlain)}
		var got strings.Builder
		rows := l.split(w)
		for k, row := range rows {
			text := ansi.Strip(row.styled(true, false))
			if rw := row.width(); rw > w && clusters(text) != 1 {
				t.Fatalf("%q at %d: row %q is %d wide", a+b, w, text, rw)
			}
			if k == len(rows)-1 && strings.TrimSpace(text) == "" {
				t.Fatalf("%q at %d: a blank last row", a+b, w)
			}
			got.WriteString(text)
		}
		// Only trailing spaces that fill rows of their own are left out.
		if !strings.HasPrefix(a+b, got.String()) || strings.TrimSpace((a+b)[len(got.String()):]) != "" {
			t.Fatalf("%q at %d: split to %q", a+b, w, got.String())
		}
		if tail := len(a+b) - len(strings.TrimRight(a+b, " ")); tail >= 2*w && len(rows) > 1 && got.String() == a+b {
			t.Fatalf("%q at %d: %d trailing spaces kept as rows", a+b, w, tail)
		}
	}
}
