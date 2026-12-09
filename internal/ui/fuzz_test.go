package ui

import (
	"encoding/json"
	"fmt"
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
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
			m.discard = func(int, uint64) (client.OutboxEntry, bool) { return client.OutboxEntry{}, false }
			check(t, m, width, height)
			// Hostile records in the pane [S-M11]: names, text in both
			// formats, a reply, reactions, an embed's label, and notices,
			// from the server's bytes; then selection mode over them.
			if len(servers) > 0 {
				feed(m, serverMsg{0, hostileView(title, paste, draft, host)},
					serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
						RoomID: "a", From: &proto.User{UserID: draft, Name: proto.Some(title)}, Body: &proto.Body{Text: proto.Some(paste)}}}},
					serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
						From: &proto.User{UserID: "~private"}, Body: &proto.Body{Text: proto.Some(title)}}}},
					// The pane's state rows and the client's notices
					// (M2.2e), with the server's strings in them.
					serverMsg{0, client.RoomRecovery{RoomID: "a", Phase: client.PhaseFailed, Reason: draft}},
					serverMsg{0, client.Warning{Text: paste}},
					serverMsg{0, client.ServerChanged{Server: proto.Server{Title: title, Apron: 12}, OtherVersion: true}},
					serverMsg{0, client.SignedIn{You: proto.User{UserID: title}, NewIdentity: true, Previous: host}},
					// N93: a server error, in a room and as the reason of a
					// server without one.
					serverMsg{0, client.Notice{Text: paste}},
					serverMsg{1, client.Notice{Text: title}},
					// Your status (M2.2h5): the server's values, on the
					// heading, in a notice, and in the menu.
					serverMsg{0, client.ServerChanged{Server: proto.Server{Title: title, Capabilities: []string{"status"}, Status: []string{draft, "dnd"}}}},
					serverMsg{0, client.YourStatus{Value: title, Known: true}},
					serverMsg{0, client.StatusResult{Asked: "dnd", Got: paste, Echoed: true}},
					// The outbox's rows (slice M2.3b2): the server's message
					// in a failed row, the user's own text in each, a sent
					// row (N115), and the count [S-M11].
					serverMsg{0, client.OutboxChanged{Entries: []client.OutboxEntry{
						{Key: 1, Post: client.Post{RoomID: "a", Text: paste}, State: client.Failed,
							Failure: &client.Failure{Cause: client.Rejected, Err: &proto.Error{Code: -32099, Message: title}}},
						{Key: 2, Post: client.Post{RoomID: "a", Text: title, Format: "markdown"}, State: client.Queued, Held: true},
						{Key: 3, Post: client.Post{Text: draft}, State: client.Queued}},
						Confirmed: []client.Confirmed{{Key: 4, Post: client.Post{RoomID: "a", Text: host}, MessageID: "9"}}}},
					tea.BackgroundColorMsg{Color: color.White})
				check(t, m, width, height)
				for _, k := range []string{"esc", "k", "g", "space", "b", "G", "e", "esc", "k", "k", "e"} {
					keys(m, k)
					check(t, m, width, height)
				}
				keys(m, "g")
				feed(m, serverMsg{0, hostileView(paste, title, host, draft)})
				check(t, m, width, height)
				// The sidebar cursor over them: its ▶ row, the current
				// room's, the dim selection and the "N more" rows (M2.2d4).
				for _, k := range []string{"left", "j", "G", "g"} {
					keys(m, k)
					check(t, m, width, height)
				}
				// The status menu on the first heading (M2.2h5).
				keys(m, "s")
				check(t, m, width, height)
				keys(m, "esc", "i")
			}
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

// hostileView is room a's view of records built from the fuzzer's strings:
// a, b, c, d go into names, texts, an embed's kind and title, a reply
// target, and reaction keys.
func hostileView(a, b, c, d string) client.RoomView {
	recs := []rec{
		{id: at(-400, 23, 59), from: c, name: a, markdown: true, text: b, room: "a"},
		{id: at(0, 9, 0), from: d, name: b, text: a + "\n" + c, room: "a",
			extra:     map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(at(-400, 23, 59))}},
			reactions: map[string][]string{"u": {a, b}, "ada": {c}}},
		{id: at(0, 9, 1), log: at(0, 9, 2), from: d, name: "~" + a, markdown: true, text: d, room: "a",
			extra: map[string]any{"body": map[string]any{"text": d, "format": "markdown", "embeds": []any{map[string]any{"kind": a, "title": c}}}}},
		{id: at(0, 9, 3), from: a, room: "a", extra: map[string]any{"deleted": true}},
	}
	st := store.New(store.Config{}) // a server without history: its top row (M2.2e)
	for i, r := range recs {
		st.ApplyMessage([]byte(r.json()))
		for uid, emojis := range r.reactions {
			b, _ := json.Marshal(map[string]any{"log_id": fmt.Sprint(r.id + 1), "message_id": fmt.Sprint(r.id), "room_id": "a",
				"reactions": []any{map[string]any{"from": map[string]any{"user_id": uid}, "emojis": emojis}}})
			st.ApplyReactions(b)
		}
		if i == 1 {
			st.MarkNoHistory("a")
		}
	}
	st.ForgetUser(a) // a removed account's row (N74)
	return roomViewOf(st, "a", "ada")
}
