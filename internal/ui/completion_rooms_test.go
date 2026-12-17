package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// The `#` rooms of the completion popup, slice M3.1c2
// (docs/briefs/M3.1c2.md, B1–B11).

// roomIDs are the rows' room IDs and the chosen one's.
func roomIDs(m *Shell) ([]string, string) {
	s := m.compSet()
	var out []string
	for _, mt := range s.meta {
		out = append(out, mt.id)
	}
	if len(out) == 0 {
		return nil, ""
	}
	return out, out[min(m.comp.sel, len(out)-1)]
}

// listRooms replaces server 0's joined rooms with rooms, as a new
// listing does.
func listRooms(m *Shell, rooms ...client.Room) {
	feed(m, serverMsg{0, client.RoomsListed{Joined: rooms}})
}

// C1 (B1, B2): `#` shows the popup titled rooms with the current
// server's joined rooms and threads in sidebar order, the ID and its name
// in one column, the name empty when it is the ID; the other server's
// rooms are not listed; the open room is.
func TestCompletionRoomsRows(t *testing.T) {
	m, _ := compShell()
	keys(m, "#")
	ids, chosen := roomIDs(m)
	var want []string
	for _, r := range m.order {
		if r.ref.srv == 0 {
			want = append(want, r.ref.id)
		}
	}
	if !m.compShown() || !slices.Equal(ids, want) || chosen != want[0] || len(ids) != 7 {
		t.Fatalf("shown %v, rows %q, want %q, chosen %q", m.compShown(), ids, want, chosen)
	}
	if !slices.Contains(ids, "general") || !slices.Contains(ids, "o1") || slices.Contains(ids, "rm-4f2a91") {
		t.Errorf("rows %q", ids)
	}
	s := plainScreen(m)
	for _, w := range []string{"┌─ rooms ", "#general  ", "#o1  ", "deploy friday", "ada, bob"} {
		if !strings.Contains(s, w) {
			t.Errorf("no %q on the screen:\n%s", w, s)
		}
	}
	if got := badges(m); got != "INSERT" {
		t.Errorf("stack %s", got)
	}
	// A name equal to the ID is left empty; the name is dim, in a column.
	_, rows, _ := m.compState()
	for i, r := range rows {
		if r.name != "#"+ids[i] {
			t.Errorf("row %d name %q", i, r.name)
		}
		if (r.desc == "") != (ids[i] == "general" || ids[i] == "ops" || ids[i] == "random") {
			t.Errorf("row %q desc %q", ids[i], r.desc)
		}
	}
	// With no room open, the first server's rooms.
	w := shellWith(Options{}, 100, 30, oneServer(), frame("rooms"), serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "a", Title: "A"}, {ID: "b", Title: "B"}}}})
	w.cur = roomRef{}
	w.draft = []rune("#")
	w.setPos(1)
	if ids, _ := roomIDs(w); len(ids) != 2 {
		t.Errorf("no room open: rows %q", ids)
	}
	// The second server's rooms when a room of it is open.
	m, _ = compShell()
	goRoom(m, roomRef{1, "rm-4f2a91"})
	keys(m, "#")
	if ids, _ := roomIDs(m); len(ids) != 5 || ids[0] != "rm-1a07d4" {
		t.Errorf("Home Lab: rows %q", ids)
	}
	// A current room no server lists: the status bar's server, the
	// first (currentIndex), not the server it names.
	m, _ = compShell()
	m.cur = roomRef{1, "gone"}
	m.draft = []rune("#")
	m.setPos(1)
	if ids, _ := roomIDs(m); len(ids) != 7 || slices.Contains(ids, "rm-1a07d4") {
		t.Errorf("room gone: rows %q", ids)
	}
	// A server with no rooms gives none.
	w = shellWith(Options{}, 100, 30, oneServer(), frame("rooms"))
	w.draft = []rune("#")
	w.setPos(1)
	if w.compShown() {
		t.Error("shown with no rooms")
	}
}

// C2 (B1): where `#` opens it.
func TestCompletionRoomsOpens(t *testing.T) {
	for _, tc := range []struct {
		draft string
		at    int // the cursor, -1 for the end
		shown bool
	}{
		{"#", -1, true},
		{"#o", -1, true},
		{"see #o", -1, true},
		{"(#o", -1, true},
		{"_#o", -1, true},
		{"a\n#o", -1, true},
		{"tag#ops", -1, false},
		{"2#ops", -1, false},
		{"#a b", -1, false},
		{"##", -1, false},
		{"#o#", -1, false},
		{"#ops", 0, false},
		{"hello", -1, false},
		{"#ops tail", 4, true}, // the cursor inside the draft, after the word
		{"#ops", 2, true},
		{"/nick #o", -1, true},
	} {
		m, _ := compShell()
		m.draft = []rune(tc.draft)
		m.setPos(len(m.draft))
		if tc.at >= 0 {
			m.setPos(tc.at)
		}
		feed(m)
		if m.compShown() != tc.shown {
			t.Errorf("%q at %d: shown %v", tc.draft, tc.at, m.compShown())
		}
	}
	// Tab opens it on such a word, after Esc too.
	m, _ := compShell()
	keys(m, typed("#o")...)
	cpress(m, "esc")
	if m.compShown() {
		t.Fatal("Esc did not close it")
	}
	cpress(m, "tab")
	if !m.compShown() {
		t.Error("Tab did not open it")
	}
	// A paste never opens it, and closes an open one.
	m, _ = compShell()
	keys(m, "#")
	feed(m, tea.PasteMsg{Content: "o"})
	if string(m.draft) != "#o" || m.compShown() {
		t.Errorf("after a paste: %q, shown %v", string(m.draft), m.compShown())
	}
	m, _ = compShell()
	feed(m, tea.PasteMsg{Content: "#o"})
	if m.compShown() {
		t.Error("a paste opened it")
	}
	// Not on the welcome screen, in selection mode.
	w := shellWith(Options{}, 100, 30, nil)
	keys(w, "#")
	if w.compShown() || string(w.addr) != "#" {
		t.Errorf("welcome: shown %v, address %q", w.compShown(), string(w.addr))
	}
	m, _ = compShell()
	keys(m, "#")
	m.stack = append(m.stack, modeSelection)
	if m.compShown() {
		t.Error("shown in selection mode")
	}
}

// C3 (B3): a room matches by the start of its ID or its name, case
// ignored; `#` alone lists all; "contains" lists nothing.
func TestCompletionRoomsMatch(t *testing.T) {
	m, _ := compShell()
	for _, tc := range []struct {
		text string
		want []string
	}{
		{"", []string{"dm", "design", "general", "ops", "o1", "o2", "random"}},
		{"des", []string{"design"}},
		{"DES", []string{"design"}},
		{"design-r", []string{"design"}}, // by its name
		{"ada", []string{"dm"}},          // a private room's people
		{"deploy", []string{"o1"}},
		{"o", []string{"ops", "o1", "o2"}},
		{"esign", nil}, // contains: no
		{"zzz", nil},
	} {
		m.draft = []rune("#" + tc.text)
		m.setPos(len(m.draft))
		feed(m)
		ids, _ := roomIDs(m)
		want := tc.want
		if tc.text == "" {
			ids2 := ids
			slices.Sort(ids2)
			slices.Sort(want)
			ids = ids2
		}
		if !slices.Equal(ids, want) && !(len(ids) == 0 && len(want) == 0) {
			t.Errorf("#%s: rows %q, want %q", tc.text, ids, want)
		}
		if (len(ids) > 0) != m.compShown() {
			t.Errorf("#%s: shown %v with %d rows", tc.text, m.compShown(), len(ids))
		}
	}
	// Simple folding: the Kelvin sign and a plain k match each other.
	listRooms(m, client.Room{ID: "kilo", Title: "Kilo"}, client.Room{ID: "other", Title: "\u212aelvin"})
	m.draft = []rune("#k")
	m.setPos(2)
	feed(m)
	if ids, _ := roomIDs(m); len(ids) != 2 {
		t.Errorf("#k: rows %q", ids)
	}
}

// bigRooms is n rooms of server 0 named r0000, r0001, ...
func bigRooms(m *Shell, n int) {
	rooms := make([]client.Room, n)
	for i := range rooms {
		rooms[i] = client.Room{ID: fmt.Sprintf("r%05d", i), Title: fmt.Sprintf("room %05d", i)}
	}
	listRooms(m, rooms...)
}

// C4 (B4): 10,000 rooms give 200 rows, the edge says `1–8 of 200+`, and
// working out the rows visits each room at most once.
func TestCompletionRoomsCap(t *testing.T) {
	m, _ := compShell()
	bigRooms(m, 10000)
	keys(m, "#")
	s := m.compSet()
	if len(s.rows) != compRooms || !s.more {
		t.Fatalf("%d rows, more %v", len(s.rows), s.more)
	}
	if got := plainScreen(m); !strings.Contains(got, "1–8 of 200+") {
		t.Errorf("no count in the edge:\n%s", got)
	}
	// The count of visits, not the time.
	srv := &m.servers[0]
	for _, tc := range []struct {
		text      string
		rows      int
		more      bool
		maxVisits int
	}{
		{"", 200, true, 201},
		{"r", 200, true, 201},
		{"room 0", 200, true, 201},
		{"nothing", 0, false, 10000},
		{"r09999", 1, false, 10000},
	} {
		rows, meta, more, visits := compRoomRows(m.order, srv, 0, tc.text, "[≈] ")
		if len(rows) != tc.rows || len(meta) != tc.rows || more != tc.more || visits > tc.maxVisits {
			t.Errorf("%q: %d rows, more %v, %d visits", tc.text, len(rows), more, visits)
		}
	}
	// Drawing works over the kept rows: the keys wrap over 200, not 10,000.
	cpress(m, "up")
	if m.comp.sel != 199 {
		t.Errorf("Up from the first row: %d", m.comp.sel)
	}
	// Exactly 200 matches say no more.
	bigRooms(m, 200)
	if s := m.compSet(); len(s.rows) != 200 || s.more {
		t.Errorf("200 rooms: %d rows, more %v", len(s.rows), s.more)
	}
}

// C5 (B5, V-S-3): an ID that cannot be typed safely, and one that is no
// whole A.3 ID, are marked, insert nothing, keep the popup open and
// say why.
func TestCompletionRoomsUnsafe(t *testing.T) {
	for _, o := range []Options{{}, {ASCII: true}} {
		m, _ := compShell()
		listRooms(m,
			client.Room{ID: "evil\u202eid", Title: "evil"},
			client.Room{ID: "has space", Title: "space"},
			client.Room{ID: "dash-", Title: "dash"},
			client.Room{ID: "-lead", Title: "lead"},
			client.Room{ID: "fine.id", Title: "fine"},
			client.Room{ID: "ünï", Title: "uni"},
		)
		m.opts = o
		keys(m, "#")
		bad := map[string]int{}
		for _, mt := range m.compSet().meta {
			bad[mt.id] = mt.bad
		}
		want := map[string]int{"evil\u202eid": compUnsafe, "has space": compNotAnID, "dash-": compNotAnID, "-lead": compNotAnID, "fine.id": compOK, "ünï": compNotAnID}
		for id, w := range want {
			if bad[id] != w {
				t.Errorf("%q: mark %d, want %d", id, bad[id], w)
			}
		}
		mark := "[≈] "
		if o.ASCII {
			mark = "[~=] "
		}
		if s := plainScreen(m); !strings.Contains(s, mark+"#") || strings.Contains(s, "\u202e") {
			t.Errorf("ascii %v: no %q:\n%s", o.ASCII, mark, s)
		}
		ids, _ := roomIDs(m)
		for _, tc := range []struct {
			id, note string
		}{
			{"evil\u202eid", "this ID holds characters that cannot be typed safely; not inserted"},
			{"dash-", "this room's ID cannot be written as #id; not inserted"},
			{"has space", "this room's ID cannot be written as #id; not inserted"},
		} {
			m.notice = nil
			m.comp.sel = slices.Index(ids, tc.id)
			m.comp.selID = tc.id
			cmd := cpress(m, "enter")
			if string(m.draft) != "#" || !m.compShown() || m.comp.sel != slices.Index(ids, tc.id) {
				t.Errorf("%q: draft %q, shown %v, sel %d", tc.id, string(m.draft), m.compShown(), m.comp.sel)
			}
			if m.notice == nil || !strings.Contains(m.notice.text.String(), tc.note) || cmd == nil {
				t.Errorf("%q: notice %+v", tc.id, m.notice)
			}
		}
		// The notice shows in the status bar, the hint stays.
		if bar := statusBar(m); !strings.Contains(bar, "Esc close") || !strings.Contains(bar, "not inserted") {
			t.Errorf("status bar %q", bar)
		}
		// A typable one inserts.
		m.comp.sel, m.comp.selID = slices.Index(ids, "fine.id"), "fine.id"
		cpress(m, "enter")
		if string(m.draft) != "#fine.id " {
			t.Errorf("draft %q", string(m.draft))
		}
	}
	// A row never matches on the characters Ident removed: they are not
	// part of what is shown.
	m, _ := compShell()
	listRooms(m, client.Room{ID: "ab\u202ecd", Title: "t"})
	rows, _, _, _ := compRoomRows(m.order, &m.servers[0], 0, "ab\u202ec", "[≈] ")
	if len(rows) != 0 {
		t.Errorf("matched the removed character: %q", rows)
	}
}

// C6 (B11): look-alike IDs are listed unmarked, each inserting its own.
func TestCompletionRoomsLookAlike(t *testing.T) {
	m, _ := compShell()
	listRooms(m, client.Room{ID: "ops", Title: "ops"}, client.Room{ID: "0ps", Title: "zero"})
	keys(m, "#")
	for _, mt := range m.compSet().meta {
		if mt.bad != compOK {
			t.Errorf("%q marked", mt.id)
		}
	}
	ids, _ := roomIDs(m)
	if len(ids) != 2 {
		t.Fatalf("rows %q", ids)
	}
	for _, id := range ids {
		keys(m, "ctrl+u")
		keys(m, "#")
		m.comp.sel, m.comp.selID = slices.Index(ids, id), id
		cpress(m, "enter")
		if string(m.draft) != "#"+id+" " {
			t.Errorf("%q: draft %q", id, string(m.draft))
		}
	}
}

// C7 (B6): Enter puts `#id ` in place of the word, keeps the text after
// the cursor, sends nothing, holds the popup closed; a `#id` typed in
// full sends.
func TestCompletionRoomsChoose(t *testing.T) {
	m, s := compShell()
	m.draft = []rune("see #des now")
	m.setPos(8)
	feed(m)
	if ids, _ := roomIDs(m); !slices.Equal(ids, []string{"design"}) {
		t.Fatalf("rows %q", ids)
	}
	cpress(m, "enter")
	if string(m.draft) != "see #design  now" || m.pos() != 12 || len(s.posts) != 0 || m.compShown() {
		t.Errorf("draft %q, pos %d, posts %d, shown %v", string(m.draft), m.pos(), len(s.posts), m.compShown())
	}
	// A choice from `#`.
	m, s = compShell()
	keys(m, "#")
	cpress(m, "down", "enter")
	if string(m.draft) != "#design " || len(s.posts) != 0 {
		t.Errorf("draft %q", string(m.draft))
	}
	// Typed in full: Enter sends.
	m, s = compShell()
	keys(m, typed("hi #design")...)
	if !m.compShown() {
		t.Fatal("not shown")
	}
	cpress(m, "enter") // the ID is the whole word: sends
	if len(s.posts) != 1 || s.posts[0].Text != "hi #design" {
		t.Errorf("sent %v", s.texts())
	}
	// A choice that would pass the limit inserts nothing.
	m, s = compShell()
	m.draft = []rune("#d" + strings.Repeat("x", maxDraft-2))
	m.setPos(2)
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	before := string(m.draft)
	cpress(m, "enter")
	if string(m.draft) != before || len(s.posts) != 0 {
		t.Errorf("limit: draft changed")
	}
}

// C8 (B7): Esc closes one `#` word while typing on in it; another `#` word
// opens afresh.
func TestCompletionRoomsEsc(t *testing.T) {
	m, _ := compShell()
	keys(m, typed("#o")...)
	cpress(m, "esc")
	keys(m, "p")
	if m.compShown() || string(m.draft) != "#op" {
		t.Fatalf("typing on: shown %v, draft %q", m.compShown(), string(m.draft))
	}
	keys(m, " ", "#")
	if !m.compShown() {
		t.Error("another # word stayed closed")
	}
	// A choice holds it closed for the word.
	m, _ = compShell()
	keys(m, typed("#des")...)
	cpress(m, "enter")
	if m.compShown() || string(m.draft) != "#design " {
		t.Errorf("after a choice: %q shown %v", string(m.draft), m.compShown())
	}
	// Two # words in a draft: closing one does not close the other.
	m, _ = compShell()
	m.draft = []rune("#o and #r")
	m.setPos(2)
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	cpress(m, "esc")
	if m.compShown() {
		t.Fatal("Esc did not close it")
	}
	// The cursor moved to the second word: it opens there on Tab or as
	// the user types (B1), not on the move (found by the second code
	// review).
	cpress(m, "right", "right", "right", "right", "right", "right")
	if m.pos() != 8 || m.compShown() {
		t.Errorf("the second word: pos %d, shown %v", m.pos(), m.compShown())
	}
	cpress(m, "tab")
	if !m.compShown() {
		t.Error("Tab on the second word did not open it")
	}
	// A jump from one word to the other, with no gap seen, opens it as
	// the user types.
	m, _ = compShell()
	m.draft = []rune("#o and #r")
	m.setPos(2)
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	cpress(m, "esc")
	m.setPos(9)
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	if m.compShown() {
		t.Error("a jump to the second word opened it")
	}
	cpress(m, "backspace")
	if !m.compShown() || string(m.draft) != "#o and #" {
		t.Errorf("typing in the second word: %q shown %v", string(m.draft), m.compShown())
	}
}

// C9 (B8): the box is at the `#`'s column, never over the sidebar, its
// bottom edge on the rule above an input of two rows.
func TestCompletionRoomsPlace(t *testing.T) {
	m, _ := compShell()
	m.draft = []rune("abc #d")
	m.setPos(6)
	feed(m)
	rows := strings.Split(plainScreen(m), "\n")
	var top string
	for _, r := range rows {
		if strings.Contains(r, "┌─ rooms") {
			top = r
		}
	}
	// The `#` is at cell 2+4 of the input; the box is no further left than
	// the pane's first cell, which is right of the 6th.
	if top == "" {
		t.Fatalf("no box:\n%s", strings.Join(rows, "\n"))
	}
	m, _ = outShell(Options{}, 44, 24)
	m.draft = []rune("abcdef #d")
	m.setPos(9)
	feed(m)
	var col int
	for _, r := range strings.Split(plainScreen(m), "\n") {
		if i := strings.Index(r, "┌─ rooms"); i >= 0 {
			col = len([]rune(r[:i]))
		}
	}
	if col != 44-min(44, compBoxMax) {
		t.Errorf("44 wide: left edge at %d", col)
	}
}

// C10 (B9): rooms joined, left or renamed while it is open change the
// rows; the ▶ stays on its room, or goes to the first row.
func TestCompletionRoomsFollow(t *testing.T) {
	m, _ := compShell()
	keys(m, "#")
	cpress(m, "down", "down")
	_, chosen := roomIDs(m)
	if chosen != "general" {
		t.Fatalf("chosen %q", chosen)
	}
	// A room joined before it: the ▶ stays on general.
	feed(m, serverMsg{0, client.RoomsUpdated{Joined: []client.Room{{ID: "aaa", Title: "aaa"}}}})
	if ids, chosen := roomIDs(m); chosen != "general" || ids[0] != "aaa" {
		t.Errorf("joined: rows %q, chosen %q", ids, chosen)
	}
	// Renamed: the row's name follows.
	feed(m, serverMsg{0, client.RoomsUpdated{Joined: []client.Room{{ID: "general", Title: "main hall", Tracked: true}}}})
	if got := plainScreen(m); !strings.Contains(got, "main hall") {
		t.Errorf("rename not shown:\n%s", got)
	}
	// Left: the ▶ goes to the first row.
	cpress(m, "down")
	_, gone := roomIDs(m)
	if gone == "general" || gone == "aaa" {
		t.Fatalf("chosen %q", gone)
	}
	listRooms(m, client.Room{ID: "general", Title: "main hall"}, client.Room{ID: "aaa", Title: "aaa"})
	if ids, chosen := roomIDs(m); chosen != ids[0] || m.comp.sel != 0 || slices.Contains(ids, gone) {
		t.Errorf("left %q: rows %q, chosen %q", gone, ids, chosen)
	}
	// All rooms gone: not shown; back when one joins.
	w := shellWith(Options{}, 100, 30, oneServer(), frame("rooms"),
		serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "ops", Title: "ops"}}}})
	keys(w, "#")
	if !w.compShown() {
		t.Fatal("not shown")
	}
	feed(w, serverMsg{0, client.RoomsListed{}})
	if w.compShown() {
		t.Error("shown with no rooms")
	}
	feed(w, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "ops", Title: "ops"}}}})
	if !w.compShown() {
		t.Error("not back")
	}
}

// C13: `/` keeps working beside `#`.
func TestCompletionRoomsSlashUnchanged(t *testing.T) {
	m, _ := compShell()
	keys(m, "/")
	if names, _ := compNames(m); !slices.Equal(names, helpOrder) {
		t.Errorf("rows %q", names)
	}
	if got := plainScreen(m); !strings.Contains(got, "┌─ commands ") || strings.Contains(got, "rooms ──") {
		t.Errorf("title:\n%s", got)
	}
	keys(m, "ctrl+u")
	keys(m, typed("/nick #o")...)
	if s := m.compSet(); s.kind != kindRoom {
		t.Errorf("a # word in a command line: kind %q", s.kind)
	}
}

// C11 (S-M11, decision 6): a room ID and title holding every hostile
// payload, decoded from JSON as a frame carries them, draw without a
// control, an escape or a bidi control, and a marker after the payload
// shows.
func TestCompletionRoomsHostile(t *testing.T) {
	room := func(id, title string) client.Room {
		var r struct {
			ID    string `json:"room_id"`
			Title string `json:"title"`
		}
		if err := proto.Unmarshal([]byte(`{"room_id":"`+hostile.JSON(id)+`","title":"`+hostile.JSON(title)+`MARK"}`), &r); err != nil {
			t.Fatal(err)
		}
		return client.Room{ID: r.ID, Title: r.Title}
	}
	base, _ := compShell()
	listRooms(base, room("a", ""))
	keys(base, "#")
	plain := screen(base)
	for _, p := range []string{hostile.All, hostile.CSI, hostile.OSC, hostile.Escapes, hostile.C1, hostile.C0, hostile.Bidi} {
		m, _ := compShell()
		listRooms(m, room("ok"+p+"MARK", p), room("b", p))
		keys(m, "#")
		if !m.compShown() {
			t.Fatal("not shown")
		}
		s := screen(m)
		hostile.Check(t, "rooms popup", s, hostile.Styles(plain))
		if !strings.Contains(ansi.Strip(s), "MARK") {
			t.Errorf("no marker:\n%s", ansi.Strip(s))
		}
		// And what Enter inserts holds none of them.
		for range 3 {
			cpress(m, "enter")
			cpress(m, "down")
		}
		for _, r := range string(m.draft) {
			if unicode.IsControl(r) || strings.ContainsRune(hostile.Bidi, r) {
				t.Errorf("draft %q holds %U", string(m.draft), r)
			}
		}
	}
}

// C12 (item 9, S-M11): for any room ID and name, the draft after Enter on
// its row holds no bidi control and no control character: it is the
// draft before, or that draft with `#id ` where the ID is typable.
func FuzzCompletionRoomsChoose(f *testing.F) {
	for _, s := range []string{"ops", "a b", "ab\u202ecd", "x\x1b[2J", "\u2066id\u2069", "-", "", "_a_", "é", "a\nb", "\x9b"} {
		f.Add(s, s)
	}
	f.Add(hostile.All, hostile.Bidi)
	f.Fuzz(func(t *testing.T, id, title string) {
		if id == "" {
			t.Skip("the client never lists a room with no room_id (§2.4)")
		}
		m, _ := compShell()
		listRooms(m, client.Room{ID: id, Title: title})
		keys(m, "#")
		before := string(m.draft)
		cpress(m, "enter")
		got := string(m.draft)
		for _, r := range got {
			if unicode.IsControl(r) || strings.ContainsRune(hostile.Bidi, r) {
				t.Fatalf("id %q: draft %q holds %U", id, got, r)
			}
		}
		if got != before && got != before+id+" " {
			t.Fatalf("id %q: draft %q", id, got)
		}
		if got != before && (!wholeID(id) || id != "" && got != "#"+id+" ") {
			t.Fatalf("id %q inserted but is no whole ID: %q", id, got)
		}
		checkGrid(t, m, 100, 30)
	})
}

// goldenRooms is the rooms of the `#` goldens with an unsafe ID, one that
// is no whole ID, and one too long for its column.
func goldenRooms(m *Shell) {
	listRooms(m,
		client.Room{ID: "ops", Title: "ops", Tracked: true},
		client.Room{ID: "evil\u202eid", Title: "evil"},
		client.Room{ID: "has space", Title: "spacey"},
		client.Room{ID: "a-room-with-a-very-long-id-that-gets-cut-off", Title: "A long one"},
		client.Room{ID: "plain", Title: "plain"},
	)
}

// C2 (B1): a paste that starts another word, while a `#` or `/` word was
// being followed, does not open the popup; nor does a paste that asked
// first and was put in as it is (found by the code and spec reviews).
func TestCompletionRoomsPasteNewWord(t *testing.T) {
	for _, before := range []string{"#x", "#o", "/he"} {
		m, _ := compShell()
		keys(m, typed(before)...)
		feed(m, tea.PasteMsg{Content: " #o"})
		if string(m.draft) != before+" #o" || m.compShown() {
			t.Errorf("%q then a paste: draft %q, shown %v", before, string(m.draft), m.compShown())
		}
		// Typing on in the pasted word keeps it closed; Tab opens it.
		keys(m, "p")
		if m.compShown() {
			t.Errorf("%q: typing on in the pasted word opened it", before)
		}
		cpress(m, "tab")
		if !m.compShown() {
			t.Errorf("%q: Tab did not open it", before)
		}
	}
	for _, k := range []string{"n", "y"} {
		m, _ := compShell()
		keys(m, typed("#o")...)
		feed(m, tea.PasteMsg{Content: pasteOf(20) + "#o"})
		if m.top() != modeConfirm {
			t.Fatalf("%s: no question", k)
		}
		keys(m, k)
		if m.top() != modeInput || m.compShown() {
			t.Errorf("%s: mode %v, draft %.30q, shown %v", k, m.top(), string(m.draft), m.compShown())
		}
	}
	// A word typed after a paste opens it as before.
	m, _ := compShell()
	feed(m, tea.PasteMsg{Content: "see "})
	keys(m, typed("#o")...)
	if !m.compShown() {
		t.Error("a typed word after a paste did not open it")
	}
}

// C7 (B6): a room ID typed in full sends with Enter, also when the ▶ is
// on another room that starts with it (found by the code review).
func TestCompletionRoomsTypedInFullNotFirst(t *testing.T) {
	m, s := compShell()
	listRooms(m, client.Room{ID: "general-old", Title: "Archive"}, client.Room{ID: "general", Title: "General"})
	keys(m, typed("hi #general")...)
	// The ▶ starts on the room typed in full, not on the first row.
	if ids, chosen := roomIDs(m); !m.compShown() || len(ids) != 2 || chosen != "general" {
		t.Fatalf("shown %v, rows %q, chosen %q", m.compShown(), ids, chosen)
	}
	cpress(m, "enter")
	if len(s.posts) != 1 || s.posts[0].Text != "hi #general" {
		t.Errorf("draft %q, sent %q", string(m.draft), s.texts())
	}
	// A ▶ the user moved to another room inserts that room (B6: the
	// chosen row's ID), and sends nothing.
	m, s = compShell()
	listRooms(m, client.Room{ID: "general-old", Title: "Archive"}, client.Room{ID: "general", Title: "General"})
	keys(m, typed("hi #general")...)
	cpress(m, "down")
	if _, chosen := roomIDs(m); chosen != "general-old" {
		t.Fatalf("chosen %q", chosen)
	}
	cpress(m, "enter")
	if string(m.draft) != "hi #general-old " || len(s.posts) != 0 {
		t.Errorf("moved: draft %q, sent %q", string(m.draft), s.texts())
	}
	// Rows match ignoring case: `#General` starts on general, and Enter
	// puts the ID as the server sent it.
	m, s = compShell()
	listRooms(m, client.Room{ID: "general-old", Title: "Archive"}, client.Room{ID: "general", Title: "General"})
	keys(m, typed("hi #General")...)
	if _, chosen := roomIDs(m); chosen != "general" {
		t.Fatalf("case: chosen %q", chosen)
	}
	cpress(m, "enter")
	if string(m.draft) != "hi #general " || len(s.posts) != 0 {
		t.Errorf("case: draft %q, sent %q", string(m.draft), s.texts())
	}
	// A start of an ID that is no listed ID still chooses the ▶'s row.
	m, s = compShell()
	listRooms(m, client.Room{ID: "general-old", Title: "Archive"}, client.Room{ID: "general", Title: "General"})
	keys(m, typed("hi #gen")...)
	cpress(m, "enter")
	if string(m.draft) != "hi #general-old " || len(s.posts) != 0 {
		t.Errorf("draft %q, sent %q", string(m.draft), s.texts())
	}
}

// N147 (A.3, interim): "not preceded by a letter or digit" is read as
// ASCII, as A.3's ID characters are: `é#o` opens the popup, `e#o` does
// not.
func TestN147_HashAfterNonASCIILetterOpens(t *testing.T) {
	for _, tc := range []struct {
		draft string
		shown bool
	}{
		{"é#o", true},
		{"日#o", true},
		{"e#o", false},
		{"9#o", false},
	} {
		m, _ := compShell()
		keys(m, typed(tc.draft)...)
		if m.compShown() != tc.shown {
			t.Errorf("%q: shown %v", tc.draft, m.compShown())
		}
	}
}

// N148 (§2.4, A.3, interim): a legal room_id that is no whole A.3 ID
// (`ops.`, `a/b`) has no `#` form: listed, marked, and never inserted.
func TestN148_IDWithNoHashFormNotInserted(t *testing.T) {
	for _, id := range []string{"ops.", "a/b"} {
		m, s := compShell()
		listRooms(m, client.Room{ID: id, Title: "t"})
		keys(m, "#")
		if meta := m.compSet().meta; len(meta) != 1 || meta[0].bad != compNotAnID {
			t.Fatalf("%q: meta %+v", id, meta)
		}
		cpress(m, "enter")
		if string(m.draft) != "#" || len(s.posts) != 0 || !m.compShown() {
			t.Errorf("%q: draft %q, sent %q, shown %v", id, string(m.draft), s.texts(), m.compShown())
		}
	}
	// Typed in full, `#ops.` gets the notice too, and is not sent.
	m, s := compShell()
	listRooms(m, client.Room{ID: "general", Title: "General"}, client.Room{ID: "ops.", Title: "t"})
	keys(m, typed("#ops.")...)
	if _, chosen := roomIDs(m); chosen != "ops." {
		t.Fatalf("typed: chosen %q", chosen)
	}
	cpress(m, "enter")
	if string(m.draft) != "#ops." || len(s.posts) != 0 || !m.compShown() {
		t.Errorf("typed: draft %q, sent %q, shown %v", string(m.draft), s.texts(), m.compShown())
	}
}

// B1: the popup opens as the user types and on Tab, not when a cursor
// move reaches a `#` word: Up in a draft of several lines that lands at
// the end of `see #general` moves the cursor, and the next Up goes on
// moving it rather than the ▶ (found by the second code review).
func TestCompletionRoomsCursorMoveStaysClosed(t *testing.T) {
	m, _ := compShell()
	keys(m, typed("see #general")...)
	cpress(m, "esc")
	cpress(m, "shift+enter")
	keys(m, typed("and then some more text")...)
	if m.compShown() || strings.Count(string(m.draft), "\n") != 1 {
		t.Fatalf("draft %q, shown %v", string(m.draft), m.compShown())
	}
	cpress(m, "up")
	if m.pos() != len([]rune("see #general")) || m.compShown() {
		t.Fatalf("after Up: pos %d, shown %v", m.pos(), m.compShown())
	}
	// Typing in the word opens it, and Tab does.
	keys(m, "backspace")
	if !m.compShown() {
		t.Error("typing did not open it")
	}
	cpress(m, "esc")
	keys(m, "l")
	cpress(m, "down", "up")
	if m.compShown() {
		t.Fatal("the cursor move opened it")
	}
	cpress(m, "tab")
	if !m.compShown() {
		t.Error("Tab did not open it")
	}
}

// TestCompletionRoomsUntypedDraftStaysClosed: a draft the shell puts in
// the input, not typed (a recalled history entry, another room's saved
// draft), ending in a `#` word, leaves the popup closed until typing or
// Tab, as a cursor move does, so Up moves the cursor (c2, B1; found by
// the re-check of the review fixes).
func TestCompletionRoomsUntypedDraftStaysClosed(t *testing.T) {
	m, _ := compShell()
	keys(m, typed("abc")...)
	cpress(m, "shift+enter")
	keys(m, typed("#gen")...)
	cpress(m, "esc", "enter")
	if len(m.draft) != 0 {
		t.Fatalf("not sent: %q", string(m.draft))
	}
	cpress(m, "alt+up")
	if string(m.draft) != "abc\n#gen" || m.compShown() {
		t.Fatalf("recalled %q, shown %v", string(m.draft), m.compShown())
	}
	cpress(m, "up")
	if m.pos() > len("abc") {
		t.Errorf("Up did not move the cursor to the first line: pos %d", m.pos())
	}
	cpress(m, "tab")
	if m.compShown() {
		t.Error("Tab on the first line opened it")
	}

	m, _ = compShell()
	keys(m, typed("hi #gen")...)
	cpress(m, "esc", "ctrl+n")
	if len(m.draft) != 0 {
		t.Fatalf("no room switch: draft %q", string(m.draft))
	}
	cpress(m, "ctrl+p")
	if string(m.draft) != "hi #gen" || m.compShown() {
		t.Fatalf("back: %q, shown %v", string(m.draft), m.compShown())
	}
	cpress(m, "tab")
	if !m.compShown() {
		t.Error("Tab did not open it")
	}
}

// TestCompletionRoomsUntypedSameStart: an untyped draft whose `#` word
// starts where the last word seen did (back to a room with such a
// draft; Alt+Up or the Ctrl+R popup's Enter while the popup is shown)
// leaves it closed too; typing in the word opens it (c2, B1; found by
// the re-check of the untyped-draft fix).
func TestCompletionRoomsUntypedSameStart(t *testing.T) {
	m, _ := compShell()
	keys(m, typed("#gen")...)
	cpress(m, "esc", "ctrl+n")
	keys(m, typed("#op")...)
	cpress(m, "esc", "ctrl+p")
	if string(m.draft) != "#gen" || m.compShown() {
		t.Errorf("switched back: %q, shown %v", string(m.draft), m.compShown())
	}
	keys(m, "e")
	if !m.compShown() {
		t.Error("typing did not open it")
	}

	for _, recall := range [][]string{{"alt+up"}, {"ctrl+r", "enter"}} {
		m, _ := compShell()
		keys(m, typed("#gen")...)
		cpress(m, "esc", "enter")
		keys(m, typed("#ge")...)
		if !m.compShown() {
			t.Fatalf("%v: not shown before", recall)
		}
		cpress(m, recall...)
		if string(m.draft) != "#gen" || m.compShown() {
			t.Errorf("%v: %q, shown %v", recall, string(m.draft), m.compShown())
		}
	}

	// The switcher's Enter is a switch the user made, as Ctrl+N is.
	m, _ = compShell()
	keys(m, typed("hi #gen")...)
	cpress(m, "esc", "ctrl+n", "ctrl+k")
	keys(m, typed("general")...)
	cpress(m, "enter")
	if string(m.draft) != "hi #gen" || m.compShown() {
		t.Errorf("switcher: %q, shown %v", string(m.draft), m.compShown())
	}
}

// TestCompletionRoomsServerSwitchStaysClosed: the server removes the
// room in view, and the view moves to another room whose saved draft
// ends in a `#` word: the popup stays closed until typing or Tab. The
// same room coming back after its rooms went keeps B9 (TestCompletion
// RoomsFollow).
func TestCompletionRoomsServerSwitchStaysClosed(t *testing.T) {
	m, _ := compShell()
	keys(m, typed("hi #gen")...)
	cpress(m, "esc", "ctrl+n")
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{
		{ID: "general", Title: "general", Tracked: true},
		{ID: "random", Title: "random", Tracked: true}}}})
	if string(m.draft) != "hi #gen" || m.compShown() {
		t.Errorf("server switch: %q, shown %v", string(m.draft), m.compShown())
	}
	cpress(m, "tab")
	if !m.compShown() {
		t.Error("Tab did not open it")
	}
}

// TestCompletionRoomsRecallAfterEsc: an Esc on a `#` word does not
// carry onto a recalled draft: typing in its `#` word opens the popup,
// and a recalled `/` draft shows its popup (found by the second
// re-check of the untyped-draft fix).
func TestCompletionRoomsRecallAfterEsc(t *testing.T) {
	for _, recall := range [][]string{{"alt+up"}, {"ctrl+r", "enter"}} {
		m, _ := compShell()
		keys(m, typed("#gen")...)
		cpress(m, "esc", "enter")
		keys(m, typed("x #ge")...)
		cpress(m, "esc")
		cpress(m, recall...)
		if string(m.draft) != "#gen" || m.compShown() {
			t.Fatalf("%v: %q, shown %v", recall, string(m.draft), m.compShown())
		}
		keys(m, "backspace")
		if !m.compShown() {
			t.Errorf("%v: typing did not open it", recall)
		}
	}
	m, _ := compShell()
	keys(m, typed("/read")...)
	cpress(m, "enter")
	keys(m, typed("x #ge")...)
	cpress(m, "esc", "alt+up")
	if string(m.draft) != "/read" || !m.compShown() {
		t.Errorf("a recalled / draft after Esc on a # word: %q, shown %v", string(m.draft), m.compShown())
	}
}

// TestCompletionRoomsHistoryRoundTrip: Alt+Up then Alt+Down puts back
// the draft held before the walk with the popup as it was: an Esc on a
// `/` word (c1's B7) or a `#` word (B7) still holds, typing on in the
// `#` word keeps it closed and Tab opens it; a `#` popup that was not
// shown is not opened by the return (B1). Found by the third re-check.
func TestCompletionRoomsHistoryRoundTrip(t *testing.T) {
	for _, word := range []string{"/re", "x #ge"} {
		m, _ := compShell()
		keys(m, typed("/read")...)
		cpress(m, "enter")
		keys(m, typed(word)...)
		if !m.compShown() {
			t.Fatalf("%q: not shown", word)
		}
		cpress(m, "esc", "alt+up", "alt+down")
		if string(m.draft) != word || m.compShown() {
			t.Errorf("%q: back %q, shown %v", word, string(m.draft), m.compShown())
		}
		if word == "x #ge" {
			keys(m, "n")
			if m.compShown() {
				t.Errorf("%q: typing on in the closed word opened it", word)
			}
			cpress(m, "tab")
			if !m.compShown() {
				t.Errorf("%q: Tab did not open it", word)
			}
		}
	}
	// A `#` word the cursor moved to, waiting, still waits after the walk.
	m, _ := compShell()
	keys(m, typed("/read")...)
	cpress(m, "enter")
	keys(m, typed("see #gen")...)
	cpress(m, "esc", "shift+enter")
	keys(m, typed("more")...)
	cpress(m, "up")
	if m.compShown() {
		t.Fatal("the cursor move opened it")
	}
	cpress(m, "alt+up", "alt+down")
	if m.compShown() {
		t.Error("the return opened a popup that was not shown")
	}
}

// TestCompletionRoomsHistoryRoundTripShown: a popup shown when the walk
// began shows again after Alt+Up, Alt+Down, with the same row chosen
// (history.go's comp; found by the re-check).
func TestCompletionRoomsHistoryRoundTripShown(t *testing.T) {
	for _, word := range []string{"/re", "x #"} {
		m, _ := compShell()
		keys(m, typed("/read")...)
		cpress(m, "enter")
		keys(m, typed(word)...)
		cpress(m, "down")
		sel := m.comp.sel
		cpress(m, "alt+up", "alt+down")
		if string(m.draft) != word || !m.compShown() || m.comp.sel != sel {
			t.Errorf("%q: back %q, shown %v, sel %d (was %d)", word, string(m.draft), m.compShown(), m.comp.sel, sel)
		}
	}
}
