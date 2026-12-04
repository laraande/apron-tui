package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// FuzzShellView feeds the shell a server title (server bytes), a paste
// and a draft (the user's), and a size, and checks what it draws: every row
// is exactly as wide as the screen by the client's own width table
// (sanitize, docs/DESIGN.md §9.1) and by the renderer's grapheme measure,
// and nothing but the shell's own styling reaches the terminal (§3.5.2,
// §5.4); the help over it too. The title and the paste also name rooms
// (server bytes, slice M2.2c), drawn in the sidebar, the header, and the
// switcher, with the draft as the switcher's query.
func FuzzShellView(f *testing.F) {
	for _, s := range []struct {
		title, paste, draft, host string
		w, h                      uint8
	}{
		{"Example Chat", "wss://a.example/ws", "hello", "a.example", 100, 12},
		{"Evil\x1b]0;pwned\x07\u202eChat\x1b[2J", "a\x1b[31mb\r\nsecond", "x\u202ey", "chat.example.com-" + strings.Repeat("a", 60) + ".attacker.net/%1b%5b2J", 72, 12},
		{"中文聊天室中文聊天室", "\u0301\u0301\u0301", "\U0001F468\u200d\U0001F469\u200d\U0001F467", "xn--80ak6aa92e.com:8443/%E4%B8%AD", 44, 9},
		{"\x9b31m\u200b", strings.Repeat("a", 3000), strings.Repeat("中", 700), "[::1]:8443/ws", 30, 8},
		{"", "", "", "", 12, 3},
		{"中文聊天室中文聊天室中文聊天室", "", "sel", "中文.example", 73, 20},
		{"\u0e33a", "\uff9e", "\u0eb3", "a.example", 80, 12},
		{"\u0602", "\U0001F3FDx", "#\ufe0f\u20e3 \U0001F1FA\U0001F1F8", "a.example", 79, 16},
	} {
		f.Add(s.title, s.paste, s.draft, s.host, s.w, s.h)
	}
	f.Fuzz(func(t *testing.T, title, paste, draft, host string, w, h uint8) {
		width, height := int(w)%160+1, int(h)%40+1
		for _, servers := range [][]Server{nil, {{Address: "wss://" + host, Session: &client.Session{}}, {Address: "wss://" + host + "/b", Problem: title}}} {
			m := shellWith(Options{}, width, height, servers,
				serverMsg{0, client.ServerChanged{Server: proto.Server{Title: title}}},
				tea.PasteMsg{Content: paste},
				serverMsg{0, client.RoomsListed{Joined: []client.Room{
					{ID: "a", Title: title},
					{ID: "t", Title: paste, Parent: "a"},
					{ID: "p", Title: draft, Private: true},
					{ID: "b", Title: host},
					// N85: named after its people, whose names are the server's.
					{ID: "q", Private: true, People: &client.People{Known: true, Others: []client.Person{{UserID: host, Name: title}, {UserID: draft, Name: paste}}}},
				}}})
			m.draft = []rune(draft)
			check(t, m, width, height)
			// The thread is current, and the switcher is over it, with the
			// draft as its query (the user's text).
			keys(m, "ctrl+n")
			check(t, m, width, height)
			m.openSwitcher()
			check(t, m, width, height)
			m.query = []rune(draft)
			check(t, m, width, height)
			m.query = []rune(title)
			check(t, m, width, height)
			m.pop()
			// The help over it, with the draft as its filter (the user's
			// text), typed and kept.
			m.openHelp()
			m.filter, m.filtering = []rune(draft), true
			check(t, m, width, height)
			m.filtering = false
			check(t, m, width, height)
		}
	})
}

// check fails unless every row of m's view is width cells by the client's
// own width table and by the renderer's, and holds no control.
func check(t *testing.T, m *Shell, width, height int) {
	t.Helper()
	rows := strings.Split(m.View().Content, "\n")
	if width >= minWidth && height >= minHeight && len(rows) != height {
		t.Fatalf("%d×%d: %d rows", width, height, len(rows))
	}
	for i, r := range rows {
		plain := ansi.Strip(r)
		if got := sanitize.StringWidth(plain); got != width {
			t.Fatalf("%d×%d: row %d is %d cells: %q", width, height, i, got, r)
		}
		// The renderer's measure agrees: by grapheme in grapheme mode,
		// and without it by code point (WcWidth), thanks to the stand-ins.
		if got := ansi.StringWidth(r); got != width {
			t.Fatalf("%d×%d: row %d is %d cells to the renderer: %q", width, height, i, got, r)
		}
		if got := ansi.StringWidthWc(r); !m.grapheme && got != width {
			t.Fatalf("%d×%d: row %d is %d cells by code point: %q", width, height, i, got, r)
		}
		if j := strings.IndexFunc(plain, unsafeRune); j >= 0 {
			t.Fatalf("row %d holds %q at %d: %q", i, plain[j:], j, plain)
		}
	}
}

// unsafeRune: a C0 or C1 control, or a bidi control.
func unsafeRune(r rune) bool {
	return r < 0x20 || (r >= 0x7f && r <= 0x9f) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069)
}
