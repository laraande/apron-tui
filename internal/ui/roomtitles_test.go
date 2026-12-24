package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// Room titles for `#room_id` in text (A.3; slice M3.10b,
// docs/briefs/M3.10b.md).

// titleShell is outShell with rooms, and one message of text.
func roomTitleShell(o Options, w, h int, text string, rows ...client.RoomRow) *Shell {
	m, _ := outShell(o, w, h)
	if rows == nil {
		rows = []client.RoomRow{
			{Room: client.Room{ID: "general", Title: "General"}},
			{Room: client.Room{ID: "r_82", Title: "Operations"}},
			{Room: client.Room{ID: "t1", Title: "Plans", Parent: "general"}},
		}
	}
	feed(m, serverMsg{0, client.RoomList{Listed: true, Rooms: rows}})
	m.goTo(roomRef{0, "general"})
	v := viewOf(rec{id: at(4, 14, 30), from: "bob", name: "Bob", text: text})
	v.RoomID = "general"
	feed(m, serverMsg{0, v})
	return m
}

// C11 (B11, B13): sidebar rooms and threads, not others.
func TestRoomTitleInText(t *testing.T) {
	const text = "see #r_82, #t1, #nope and #away"
	for _, o := range []Options{{}, {NoColor: true}, {ASCII: true}} {
		m := roomTitleShell(o, 100, 30, text)
		// A room of another server's sidebar is not this pane's.
		feed(m, serverMsg{1, client.RoomList{Listed: true, Rooms: []client.RoomRow{{Room: client.Room{ID: "away", Title: "Elsewhere"}}}}})
		plain := plainScreen(m)
		if want := "see #Operations, #Plans, #nope and #away"; !strings.Contains(plain, want) {
			t.Errorf("%+v: %q not on screen:\n%s", o, want, plain)
		}
		styled := screen(m)
		if got := strings.Contains(styled, "\x1b[36m#Operations\x1b[m"); got == o.NoColor {
			t.Errorf("%+v: cyan %v:\n%q", o, got, styled)
		}
		if strings.Contains(styled, "\x1b[36m#nope") || strings.Contains(styled, "\x1b[36m#away") {
			t.Errorf("%+v: a room not joined is styled", o)
		}
	}
}

func TestRoomTitleGolden(t *testing.T) {
	for name, o := range map[string]Options{"color": {}, "nocolor": {NoColor: true}, "ascii": {ASCII: true}} {
		t.Run(name, func(t *testing.T) {
			m := roomTitleShell(o, 72, 14, "see #r_82 and the thread #t1, not #nope")
			checkGrid(t, m, 72, 14)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// C13 (B13): each rule that leaves the title out.
func TestRoomTitleRules(t *testing.T) {
	for _, tc := range []struct {
		name   string
		titles map[string]string
		want   string // of room r
	}{
		{"a title", map[string]string{"r": "Operations"}, "Operations"},
		{"none", map[string]string{"r": ""}, ""},
		{"shows nothing", map[string]string{"r": " \u200b "}, ""},
		{"the ID", map[string]string{"r": "R"}, ""},
		{"starts with ~", map[string]string{"r": "~x"}, ""},
		{"starts with @", map[string]string{"r": "@x"}, ""},
		{"starts with #", map[string]string{"r": "#x"}, ""},
		{"a lock", map[string]string{"r": "\U0001F512 x"}, "x"},
		{"a muted mark and a lock", map[string]string{"r": "\U0001F515\U0001F512 x"}, "x"},
		{"only a lock", map[string]string{"r": "\U0001F512"}, ""},
		{"a lock before #", map[string]string{"r": "\U0001F512 #x"}, ""},
		{"another's title", map[string]string{"r": "Ops", "s": "ops"}, ""},
		{"another's title behind a lock", map[string]string{"r": "Ops", "s": "\U0001F512 Ops"}, ""},
		{"another's ID", map[string]string{"r": "Ops", "ops": "Else"}, ""},
		{"a look-alike of another's", map[string]string{"r": "Ops", "s": "\u041eps"}, ""},
		{"its own ID's key twice", map[string]string{"r": "Operations", "s": "Other"}, "Operations"},
		// M3.10g, C26 (B2): a # or @ anywhere, as the collision key reads it.
		{"a # after a word", map[string]string{"r": "General #Ops", "s": "Ops"}, ""},
		{"a # in a word", map[string]string{"r": "C# help"}, ""},
		{"an @", map[string]string{"r": "ask @bob"}, ""},
		{"a full-width #", map[string]string{"r": "General \uff03Ops"}, ""},
		{"a small @", map[string]string{"r": "ask \ufe6bbob"}, ""},
		{"a # with a mark on it", map[string]string{"r": "General #\u0301Ops"}, ""},
		{"a # past the cut", map[string]string{"r": weekly + " #Ops"}, ""},
		// C27 (B2): another's title or ID with punctuation after it.
		{"another's title and a full stop", map[string]string{"r": "General.", "s": "General"}, ""},
		{"another's title, which has one", map[string]string{"r": "General", "s": "General."}, "General"},
		{"both have some", map[string]string{"r": "Help!", "s": "Help?"}, ""},
		{"several marks and spaces", map[string]string{"r": "General . . ?!", "s": "general"}, ""},
		{"a full-width mark", map[string]string{"r": "General\uff01", "s": "General"}, ""},
		{"a mark with an accent on it", map[string]string{"r": "General.\u0301", "s": "General"}, ""},
		{"another's ID and a full stop", map[string]string{"r": "Ops.", "ops": "Else"}, ""},
		{"another's ID that ends in _", map[string]string{"r": "ops_!", "ops_": "Else"}, ""},
		{"a _ is no punctuation", map[string]string{"r": "Ops_", "s": "Ops"}, "Ops_"},
		{"its own ID and a full stop", map[string]string{"r": "r.", "s": "Other"}, "r."},
		{"no other", map[string]string{"r": "What now?", "s": "What"}, "What now?"},
		{"only punctuation", map[string]string{"r": "?!", "s": "..."}, "?!"},
		{"another's cut form, and the cut's own dots", map[string]string{"r": weekly, "s": "Weekly platform enginee"}, ""},
		{"a cut title beside it", map[string]string{"r": "Weekly platform enginee", "s": weekly}, "Weekly platform enginee"},
		{"another's title once cut", map[string]string{"r": "Weekly platform enginee!", "s": weekly}, ""},
	} {
		rooms := map[string]roomTitle{}
		for id, raw := range tc.titles {
			c := cleanTitle(id, raw)
			c.cutAt("…")
			rooms[id] = c
		}
		side, _, _ := roomTitles(rooms, nil)
		if got := side["r"].String(); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	m := roomTitleShell(Options{}, 100, 30, "#r", client.RoomRow{Room: client.Room{ID: "general"}},
		client.RoomRow{Room: client.Room{ID: "r", Title: "\U0001F512 x", Private: false}})
	if !strings.Contains(plainScreen(m), "#x") {
		t.Errorf("a public room titled with a lock:\n%s", plainScreen(m))
	}
}

// C14 (B14): no title in the `v` view or a reply quote, and `y` copies the
// ID alone.
func TestRoomTitleNotEverywhere(t *testing.T) {
	m := roomTitleShell(Options{}, 100, 30, "see #r_82")
	keys(m, "up")
	copies(t, keys(m, "y"), "see #r_82")
	keys(m, "v")
	if p := plainScreen(m); strings.Contains(p, "#Operations") {
		t.Errorf("the view:\n%s", p)
	}
	if m.viewer.bkey.rooms != 0 {
		t.Error("the view draws again when a title changes")
	}
	keys(m, "esc", "r")
	if p := plainScreen(m); !strings.Contains(p, "see #Operations") || strings.Contains(barRow(m), "Operations") {
		t.Errorf("the bar:\n%s", p)
	}
}

// A command's row has no room style and no title, waiting and failed, as its
// echo has none once it ended (B11: a message's or notice's text). An unsent
// post is message text and has the title.
func TestRoomTitleNotInACommand(t *testing.T) {
	const line = "/kick #r_82"
	for name, e := range map[string]client.OutboxEntry{
		"waiting": command(101, line, client.Queued),
		"failed":  failed(command(101, line, client.Queued), client.Rejected),
	} {
		m := roomTitleShell(Options{}, 100, 30, "hello")
		feed(m, outboxOf(e))
		if p := plainScreen(m); !strings.Contains(p, line) || strings.Contains(p, "kick #Operations") {
			t.Errorf("%s:\n%s", name, p)
		}
		if strings.Contains(screen(m), "\x1b[36m#r_82") || strings.Contains(screen(m), "\x1b[36m#Operations") {
			t.Errorf("%s: the room is styled", name)
		}
	}
	m := roomTitleShell(Options{}, 100, 30, "hello")
	keys(m, typed(line)...)
	keys(m, "enter")
	e := command(101, line, client.Queued)
	feed(m, outboxOf(e), outboxOf(), doneMsg(done(e, nil)))
	if p := plainScreen(m); !strings.Contains(p, line) || strings.Contains(p, "kick #Operations") {
		t.Errorf("ended:\n%s", p)
	}
	m = roomTitleShell(Options{}, 100, 30, "hello")
	feed(m, outboxOf(post(101, "see #r_82", client.Queued)))
	if p := plainScreen(m); !strings.Contains(p, "see #Operations") {
		t.Errorf("unsent post:\n%s", p)
	}
}

// C15, C16 (B15, B16): a rename, a join and a leave draw a message with a #
// again, and not one without; an unread count draws neither, and drawing
// works out no titles.
func TestRoomTitleRedraws(t *testing.T) {
	rows := []client.RoomRow{
		{Room: client.Room{ID: "general", Title: "General"}},
		{Room: client.Room{ID: "r_82", Title: "Operations"}},
	}
	m := roomTitleShell(Options{}, 100, 30, "see #r_82 and #new", rows...)
	v := viewOf(rec{id: at(4, 14, 30), from: "bob", name: "Bob", text: "see #r_82 and #new"},
		rec{id: at(4, 14, 31), from: "bob", name: "Bob", text: "nothing here"})
	v.RoomID = "general"
	feed(m, serverMsg{0, v})
	bodies := func() (hash, none string, hp, np any) {
		p := m.paneOf(m.cur)
		a, b := p.bodies[itemKey{id: proto.LogID(at(4, 14, 30))}], p.bodies[itemKey{id: proto.LogID(at(4, 14, 31))}]
		return "", "", &a.lines[0], &b.lines[0]
	}
	plainScreen(m)
	_, _, hash, none := bodies()
	gen := m.servers[0].titleGen
	feed(m, serverMsg{0, client.Unread{RoomID: "r_82", Count: 4}})
	rows[1].Ready = true // a RoomList that changes a mark and no name
	feed(m, serverMsg{0, client.RoomList{Listed: true, Rooms: rows}})
	plainScreen(m)
	plainScreen(m)
	if _, _, h, n := bodies(); h != hash || n != none || m.servers[0].titleGen != gen {
		t.Errorf("an unread count drew again (gen %d, %d)", gen, m.servers[0].titleGen)
	}
	for _, tc := range []struct {
		name string
		rows []client.RoomRow
		want string
	}{
		{"rename", []client.RoomRow{rows[0], {Room: client.Room{ID: "r_82", Title: "Ops"}}}, "see #Ops and #new"},
		{"join", []client.RoomRow{rows[0], rows[1], {Room: client.Room{ID: "new", Title: "Newest"}}}, "see #Operations and #Newest"},
		{"leave", []client.RoomRow{rows[0]}, "see #r_82 and #new"},
	} {
		_, _, hash, none = bodies()
		feed(m, serverMsg{0, client.RoomList{Listed: true, Rooms: tc.rows}})
		if p := plainScreen(m); !strings.Contains(p, tc.want) {
			t.Errorf("%s: %q not on screen:\n%s", tc.name, tc.want, p)
		}
		if _, _, h, n := bodies(); h == hash || n != none {
			t.Errorf("%s: hash drawn again %v, other drawn again %v", tc.name, h != hash, n != none)
		}
	}
}

// B16: a change cleans the title and ID of the changed room only, whose
// lengths have no cap; what the others show may still change with it.
func TestRoomTitleCleansOnlyTheChanged(t *testing.T) {
	row := func(id, title string) client.RoomRow {
		return client.RoomRow{Room: client.Room{ID: id, Title: title}}
	}
	m := roomTitleShell(Options{}, 100, 30, "#r_82 #ops #lab", row("general", "General"),
		row("r_82", "Operations"), row("ops", "Tools"), row("lab", "Lab room"))
	// A mark no cleaning gives: it stays where a title is not cleaned again.
	for id, r := range m.servers[0].titleSrc {
		r.shown = sanitize.Ident(r.shown.String() + "+")
		m.servers[0].titleSrc[id] = r
	}
	feed(m, serverMsg{0, client.RoomList{Listed: true, Rooms: []client.RoomRow{row("general", "General"),
		row("r_82", "Operations"), row("ops", "Renamed"), row("lab", "Lab room")}}})
	if p := plainScreen(m); !strings.Contains(p, "#Operations+ #Renamed #Lab room+") {
		t.Errorf("a rename:\n%s", p)
	}
	feed(m, serverMsg{0, client.RoomList{Listed: true, Rooms: []client.RoomRow{row("general", "General"),
		row("r_82", "Operations"), row("ops", "operations"), row("lab", "Lab room")}}})
	if p := plainScreen(m); !strings.Contains(p, "#r_82 #ops #Lab room+") {
		t.Errorf("a rename to another's title:\n%s", p)
	}
	feed(m, serverMsg{0, client.RoomList{Listed: true, Rooms: []client.RoomRow{row("general", "General"),
		row("r_82", "Operations"), row("lab", "Lab room")}}})
	if p := plainScreen(m); !strings.Contains(p, "#Operations+ #ops #Lab room+") {
		t.Errorf("a leave:\n%s", p)
	}
}

// C17 (S-M11): a hostile room title and text with `#` tokens.
func TestRoomTitleHostile(t *testing.T) {
	run := func(h string) *Shell {
		return roomTitleShell(Options{}, 100, 30, "x "+h+" #r_82 "+h+" #r_82QM",
			client.RoomRow{Room: client.Room{ID: "general"}},
			client.RoomRow{Room: client.Room{ID: "r_82", Title: h + "QT"}})
	}
	plain, hot := screen(run("x")), screen(run(hostile.All))
	hostile.Check(t, "title", hot, hostile.Styles(plain))
	for _, w := range []string{"QT", "QM"} {
		if !strings.Contains(ansi.Strip(hot), w) {
			t.Errorf("%s not on screen:\n%s", w, ansi.Strip(hot))
		}
	}
}
