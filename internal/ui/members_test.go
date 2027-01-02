package ui

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// The member list on screen (slice M4.4a3, docs/briefs/M4.4a3.md).

// hookMembers records what m names to its sessions from here on, as
// "srv:room", and gives what was named since the last call.
func hookMembers(m *Shell) func() []string {
	var got []string
	m.showMembers = func(i int, room string) { got = append(got, fmt.Sprintf("%d:%s", i, room)) }
	return func() []string {
		out := got
		got = nil
		return out
	}
}

func memberShell(o Options, w, h int) (*Shell, *outbox, func() []string) {
	m, s := outShell(o, w, h)
	return m, s, hookMembers(m)
}

func openList(m *Shell) {
	keys(m, typed("/members")...)
	keys(m, "enter")
}

// person is an entry whose status is known.
func person(id, name, status string) client.ListedMember {
	p := client.ListedMember{UserID: id, Name: name, Status: status, StatusKnown: true, Group: client.MembersOther}
	switch status {
	case "online", "idle", "dnd":
		p.Group = client.MembersHere
	case "offline":
		p.Group = client.MembersOffline
	}
	return p
}

// listOf is a whole list of the room in view.
func listOf(m *Shell, people ...client.ListedMember) client.MemberList {
	return client.MemberList{RoomID: m.members.ref.id, People: people, Held: len(people), Total: len(people)}
}

func tellList(m *Shell, l client.MemberList) { feed(m, serverMsg{m.members.ref.srv, l}) }

func wroteHere(m *Shell, failed client.MemberFailure, people ...client.ListedMember) client.MemberList {
	l := listOf(m, people...)
	l.Source, l.Failed = client.MembersWrote, failed
	return l
}

func team() []client.ListedMember {
	ada := person("ada", "Ada", "online")
	ada.Roles = []string{"admin"}
	alice := person("alice", "alice", "online")
	alice.LookAlike, alice.NameShared = true, true
	dee := person("dee", "Dee", "dnd")
	dee.You = true
	eli := person("eli", "Eli", "idle")
	eli.Roles, eli.NameShared = []string{"moderator", "on-call"}, true
	gus := person("gus", "Gus", "away")
	hana := person("hana", "Hana", "")
	u := client.ListedMember{UserID: "u_5512", Group: client.MembersOther}
	alice2 := person("aIice", "alice", "offline")
	alice2.LookAlike, alice2.NameShared = true, true
	alice2.Seen = time.Date(2026, 12, 7, 9, 12, 0, 0, time.UTC)
	eh := person("eli-h", "Eli", "offline")
	eh.NameShared = true
	eh.Seen = time.Date(2026, 12, 8, 14, 20, 0, 0, time.UTC)
	return []client.ListedMember{ada, alice, dee, eli, gus, hana, u, alice2, eh}
}

// listRows are the list's rows as drawn, the title first, without the frame.
func listRows(m *Shell) []string {
	c := m.membersLayout(m.width, m.height)
	out := make([]line, m.height)
	for i := range out {
		out[i] = line{}.fit(m.width)
	}
	m.overlayMembers(out, m.width, m.height)
	var rows []string
	for i := range c.g.rows {
		r := ansi.Strip(out[c.g.row0+i].styled(true, true))
		if c.g.framed {
			r = string([]rune(r)[c.g.col : c.g.col+c.g.inner])
		} else {
			r = r[1:]
		}
		rows = append(rows, strings.TrimRight(r, " "))
	}
	return rows
}

func listText(m *Shell) string { return strings.Join(listRows(m), "\n") }

// noClose is the title without `× close`, which TestMembersTitle pins.
func noClose(title string) string {
	return strings.TrimRight(strings.TrimSuffix(title, "× close"), " ")
}

func wantText(t *testing.T, m *Shell, want ...string) {
	t.Helper()
	got := listRows(m)
	got[0] = noClose(got[0])
	for len(got) > 0 && got[len(got)-1] == "" {
		got = got[:len(got)-1]
	}
	if !slices.Equal(got, want) {
		t.Errorf("list:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// C1, B1: /members opens the list of a joined room, a thread and a room
// open to read, is saved, clears the line and sends nothing, also on a
// server without rooms.
func TestN116_MembersIsLocal(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(m *Shell)
		ref   roomRef
	}{
		{"joined", func(*Shell) {}, roomRef{0, "general"}},
		{"thread", func(m *Shell) { goRoom(m, roomRef{0, "o2"}) }, roomRef{0, "o2"}},
		{"open to read", func(m *Shell) {
			m.askRead = func(int, string) bool { return true }
			m.putPeek(roomRef{0, "far"}, client.NotJoinedRoom{ID: "far", Title: "far"})
			feed(m, nil)
		}, roomRef{0, "far"}},
		{"no rooms", func(m *Shell) { srvFrame(m, 0, "Example Chat", "history", "command") }, roomRef{0, "general"}},
		{"from the command line", func(m *Shell) { keys(m, "esc") }, roomRef{0, "general"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, s, named := memberShell(Options{}, 100, 30)
			tc.setup(m)
			if tc.name == "from the command line" {
				keys(m, "/")
				keys(m, typed("members")...)
				keys(m, "enter")
			} else {
				openList(m)
			}
			if !m.membersOpen() || m.members.ref != tc.ref {
				t.Fatalf("open %v of %v, stack %s, bar %q", m.membersOpen(), m.members.ref, badges(m), noteText(m))
			}
			if len(s.cmds)+len(s.posts) != 0 || len(m.draft) != 0 {
				t.Errorf("sent %q, %v; draft %q", s.cmdTexts(), s.posts, string(m.draft))
			}
			if !slices.Equal(m.historyHere(), []string{"/members"}) {
				t.Errorf("history %q", m.historyHere())
			}
			wantHanded(t, "opening", named(), fmt.Sprintf("0:%s", tc.ref.id))
			keys(m, "esc")
			if m.membersOpen() {
				t.Errorf("stack %s", badges(m))
			}
		})
	}
}

// C2, B2.
func TestMembersRefused(t *testing.T) {
	for _, tc := range []struct {
		name, line, want string
		setup            func(m *Shell)
		open             bool
	}{
		{"a word", "/members x", "/members takes nothing after it", func(*Shell) {}, false},
		{"a word, signed out", "/members x", "/members takes nothing after it", func(m *Shell) { feed(m, state(client.SignedOut, "")) }, false},
		{"signed out", "/members", "! Example Chat is not signed in: nothing sent", func(m *Shell) {
			feed(m, state(client.SignedOut, ""))
			m.cur, m.draftAt = roomRef{0, "general"}, roomRef{0, "general"}
		}, false},
		{"closed", "/members", "! Example Chat is not signed in: nothing sent", func(m *Shell) { feed(m, state(client.Closed, "")) }, false},
		{"no session", "/members", "! Example Chat is not signed in: nothing sent", func(m *Shell) { m.showMembers, m.servers[0].session = nil, nil }, false},
		{"no room", "/members", "no room here", func(m *Shell) { m.cur = roomRef{0, "gone"} }, false},
		{"reconnecting", "/members", "", func(m *Shell) { feed(m, state(client.Backoff, "")) }, true},
		{"connecting", "/members", "", func(m *Shell) { feed(m, state(client.Connecting, "")) }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, s, named := memberShell(Options{}, 100, 30)
			tc.setup(m)
			named()
			if tc.name == "no room" {
				m.draft = []rune(tc.line)
				m.membersLine(tc.line, strings.Fields(tc.line))
			} else {
				m.draft = []rune(tc.line)
				keys(m, "enter")
			}
			if m.membersOpen() != tc.open {
				t.Fatalf("open %v, bar %q", m.membersOpen(), noteText(m))
			}
			if tc.open {
				return
			}
			if noteText(m) != tc.want || m.notice.st != stWarn || string(m.draft) != tc.line || len(s.cmds) != 0 || len(named()) != 0 {
				t.Errorf("bar %q, draft %q, sent %q", noteText(m), string(m.draft), s.cmdTexts())
			}
		})
	}
}

// B2: at a server's first connect, before its rooms come.
func TestMembersBeforeTheRooms(t *testing.T) {
	m := shellWith(Options{}, 100, 30, []Server{{Address: "wss://chat.example/", Session: &client.Session{}}},
		serverMsg{0, client.StateChanged{State: client.Connecting}})
	hookMembers(m)
	m.membersLine("/members", []string{"/members"})
	if m.membersOpen() || noteText(m) != "no room here" {
		t.Errorf("open %v, bar %q", m.membersOpen(), noteText(m))
	}
}

// C4, B3.
func TestMembersBox(t *testing.T) {
	many := func(n int) []client.ListedMember {
		var out []client.ListedMember
		for i := range n {
			out = append(out, person("u"+strconv.Itoa(i), "P"+strconv.Itoa(i), "online"))
		}
		return out
	}
	var heights []int
	for _, n := range []int{1, 50} {
		m, _, _ := memberShell(Options{}, 100, 30)
		openList(m)
		tellList(m, listOf(m, many(n)...))
		g := m.membersLayout(100, 30).g
		if !g.framed || g.bw > 66 {
			t.Fatalf("box %+v", g)
		}
		heights = append(heights, g.bh)
		checkGrid(t, m, 100, 30)
	}
	if heights[0] != heights[1] {
		t.Errorf("heights %v", heights)
	}
	m, _, _ := memberShell(Options{}, 44, 20)
	openList(m)
	tellList(m, listOf(m, many(3)...))
	if g := m.membersLayout(44, 20).g; g.framed || g.rows != 19 {
		t.Errorf("at 44 columns: %+v", g)
	}
	m, _, _ = memberShell(Options{}, 44, 4)
	openList(m)
	tellList(m, listOf(m, many(3)...))
	rows := shortRows(m)
	if !strings.Contains(rows[0], "#general · 3 people") || !strings.Contains(rows[1], "Here now · 3") ||
		!strings.Contains(rows[2], "P0") || !strings.Contains(rows[3], "MEMBERS") {
		t.Errorf("44×4:\n%s", plainScreen(m))
	}
	checkGrid(t, m, 44, 4)
}

// C5, B4.
func TestMembersTitle(t *testing.T) {
	m, _, _ := memberShell(Options{}, 44, 30)
	openList(m)
	closed := func() string { return listRows(m)[0] }
	title := func() string { return noClose(closed()) }
	// `× close` ends the title, also with nothing told yet (M4.4a6, B14).
	if got := closed(); title() != "#general" || !strings.HasSuffix(got, " × close") || sanitize.StringWidth(got) != 42 {
		t.Errorf("no list: %q", got)
	}
	for _, tc := range []struct {
		name string
		l    client.MemberList
		want string
	}{
		{"12", client.MemberList{Held: 12, Total: 12}, "#general · 12 people"},
		{"1", client.MemberList{Held: 1, Total: 1}, "#general · 1 person"},
		{"cut", client.MemberList{Held: 200, Total: 3214}, "#general · 200 of 3214"},
		{"0", client.MemberList{}, "#general · 0 people"},
		{"0 of 12", client.MemberList{Total: 12}, "#general · 0 of 12"},
		{"wrote", client.MemberList{Source: client.MembersWrote, Held: 2, Total: 2}, "#general"},
		{"asking", client.MemberList{Source: client.MembersAsked, Asking: true}, "#general"},
	} {
		tc.l.RoomID = "general"
		tc.l.People = make([]client.ListedMember, tc.l.Held)
		tellList(m, tc.l)
		if got := title(); !strings.HasPrefix(got, tc.want) || strings.Contains(got[len(tc.want):], "·") {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	listRooms(m, client.Room{ID: "general", Title: strings.Repeat("long name ", 8), Tracked: true})
	var people []client.ListedMember
	for i := range 200 {
		people = append(people, person("u"+strconv.Itoa(i), "P", "online"))
	}
	l := listOf(m, people...)
	l.Total = 3214
	tellList(m, l)
	if got := title(); !strings.Contains(got, "… · 200 of 3214") || !strings.HasSuffix(got, "↓ more") || sanitize.StringWidth(closed()) != 42 {
		t.Errorf("long name: %q", got)
	}
	keys(m, "space", "space")
	if got := title(); !strings.HasSuffix(got, "↑↓ more") || !strings.Contains(got, "200 of 3214") {
		t.Errorf("middle: %q", got)
	}
	keys(m, "G")
	if got := title(); !strings.HasSuffix(got, "↑ more") {
		t.Errorf("end: %q", got)
	}
}

// C6, B5.
func TestMembersGroups(t *testing.T) {
	m, _, _ := memberShell(Options{}, 44, 30)
	openList(m)
	a, b, c := person("a", "A", "online"), person("b", "B", "away"), person("c", "C", "offline")
	tellList(m, listOf(m, a, b, c))
	wantText(t, m, "#general · 3 people",
		"  Here now · 1", "▶ ● A (@a)                          online", "",
		"  Other · 1", "  · B (@b)                   unknown: away", "",
		"  Offline · 1", "  ○ C (@c)                         offline")
	tellList(m, listOf(m, a, c))
	if s := listText(m); strings.Contains(s, "Other") {
		t.Errorf("an empty group:\n%s", s)
	}
	unknown := client.ListedMember{UserID: "z", Name: "Z", Group: client.MembersOther}
	tellList(m, listOf(m, unknown))
	wantText(t, m, "#general · 1 person", "▶ · Z (@z)")

	l := listOf(m, a)
	l.Total = 3015
	tellList(m, l)
	wantText(t, m, "#general · 1 of 3015", "  Here now · 1", "▶ ● A (@a)                          online", "",
		"  3014 more are not in this list")
	l.Total = 2
	tellList(m, l)
	if s := listText(m); !strings.Contains(s, "  1 more is not in this list") {
		t.Errorf("one more:\n%s", s)
	}
	tellList(m, listOf(m))
	wantText(t, m, "#general · 0 people", "  nobody is in this room")
	l = listOf(m)
	l.Total = 12
	tellList(m, l)
	wantText(t, m, "#general · 0 of 12", "  12 more are not in this list")

	// Under 8 rows no blank row.
	m, _, _ = memberShell(Options{}, 44, 7)
	openList(m)
	l = listOf(m, a, c)
	l.Total = 5
	tellList(m, l)
	c2 := m.membersLayout(44, 7)
	if c2.total() != 5 {
		t.Errorf("compact: %d rows", c2.total())
	}
}

// C7, B6.
func TestMembersMarksAndWords(t *testing.T) {
	for _, ascii := range []bool{false, true} {
		m, _, _ := memberShell(Options{ASCII: ascii}, 100, 30)
		openList(m)
		inv := person("me", "Me", "invisible")
		inv.You, inv.Group = true, client.MembersHere
		none := client.ListedMember{UserID: "n", Name: "N", Group: client.MembersOther}
		marks := []string{"●", "◐", "■", "○", "○", "·", "·", "·", "·"}
		if ascii {
			marks = []string{"+", "~", "!", "-", "-", ".", ".", ".", "."}
		}
		for i, tc := range []struct {
			p    client.ListedMember
			word string
		}{
			{person("a", "A", "online"), "online"},
			{person("b", "B", "idle"), "idle"},
			{person("c", "C", "dnd"), "dnd"},
			{inv, "invisible"},
			{person("d", "D", "offline"), "offline"},
			{person("e", "E", "invisible"), "unknown: invisible"},
			{person("f", "F", "sleeping"), "unknown: sleeping"},
			{person("g", "G", ""), "no status"},
			{none, ""},
		} {
			row := ansi.Strip(m.rosterLine(&tc.p, false, 60).styled(true, true))
			if !strings.HasPrefix(row, "  "+marks[i]+" ") {
				t.Errorf("ascii %v %s: mark of %q", ascii, tc.p.UserID, row)
			}
			if tc.word == "" {
				if strings.TrimSpace(row) != marks[i]+" N (@n)" {
					t.Errorf("no word: %q", row)
				}
			} else if !strings.HasSuffix(row, " "+tc.word) {
				t.Errorf("ascii %v %s: %q, want %q", ascii, tc.p.UserID, row, tc.word)
			}
		}
		p := person("a", "A", "online")
		p.You, p.Roles = true, []string{"admin", "bot"}
		sep := m.glyphs().sep
		row := ansi.Strip(m.rosterLine(&p, false, 60).styled(true, true))
		if want := strings.Join([]string{"you", "admin", "bot", "online"}, sep); !strings.HasSuffix(row, want) {
			t.Errorf("roles: %q, want %q", row, want)
		}
	}
}

// N203, B8, B9: the row cuts a role and an unknown status to 16 cells, and
// where it is narrow the roles shrink to the first and how many more.
func TestN203_ListedRoleAndStatusCut(t *testing.T) {
	m, _, _ := memberShell(Options{}, 100, 30)
	p := person("a", "A", "gone to the mountains")
	p.Roles = []string{"keeper of the archive", "bot", "on-call"}
	for _, tc := range []struct {
		w    int
		want string
	}{
		{80, "keeper of the a… · bot · on-call · unknown: gone to the mou…"},
		{54, "keeper of the a… +2 · unknown: gone to the mou…"},
		{40, "  · A          unknown: gone to the mou…"},
	} {
		if got := rosterText(m, p, tc.w); !strings.HasSuffix(got, tc.want) {
			t.Errorf("%d: %q, want %q", tc.w, got, tc.want)
		}
	}
}

// C8, B7.
func TestMembersSeen(t *testing.T) {
	m, _, _ := memberShell(Options{}, 100, 30)
	for _, tc := range []struct {
		seen time.Time
		want string
	}{
		{time.Date(2026, 12, 8, 9, 5, 0, 0, time.UTC), "seen 09:05"},
		{time.Date(2026, 12, 7, 23, 0, 0, 0, time.UTC), "seen Dec 7"},
		{time.Date(2025, 12, 28, 23, 0, 0, 0, time.UTC), "seen Dec 28 2025"},
		{time.Time{}, "offline"},
	} {
		p := person("a", "A", "offline")
		p.Seen = tc.seen
		if got := m.memberWord(&p).String(); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.seen, got, tc.want)
		}
	}
	// In the local zone.
	m.loc = time.FixedZone("x", 10*3600)
	p := person("a", "A", "offline")
	p.Seen = time.Date(2026, 12, 7, 20, 0, 0, 0, time.UTC)
	if got := m.memberWord(&p).String(); got != "seen Dec 8" {
		t.Errorf("zone: %q", got)
	}
	p.Seen = time.Date(2026, 12, 8, 14, 20, 0, 0, time.UTC)
	if got := m.memberWord(&p).String(); got != "seen 00:20" {
		t.Errorf("zone, today: %q", got)
	}
}

// C9, B8, V-S-3: a shared name shows the ID, and IDs that look alike are
// marked, also without a name.
func TestMembersMarkedIDs(t *testing.T) {
	m, _, _ := memberShell(Options{}, 100, 30)
	openList(m)
	a := person("alice", "", "online")
	a.LookAlike = true
	b := person("aIice", "Alice", "online")
	b.LookAlike = true
	c, d := person("eli", "Eli", "online"), person("eli-h", "Eli", "online")
	c.NameShared, d.NameShared = true, true
	tellList(m, listOf(m, a, b, c, d))
	s := listText(m)
	for _, want := range []string{"● @alice [≈] ", "Alice (@aIice [≈])", "Eli (@eli)", "Eli (@eli-h)"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	if strings.Count(s, "alice") != 1 {
		t.Errorf("the ID twice:\n%s", s)
	}
}

// C10, B9: at every width, no row is wider than the list, a marked ID has
// its whole mark, and a person is told by a part of the name or ID.
func TestMembersRowWidths(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	word := func(max int) string {
		set := []rune("abcdefgh 漢é")
		var b []rune
		for range r.IntN(max + 1) {
			b = append(b, set[r.IntN(len(set))])
		}
		return string(b)
	}
	for _, ascii := range []bool{false, true} {
		m, _, _ := memberShell(Options{ASCII: ascii}, 100, 30)
		for i := range 400 {
			p := person("x"+strings.ReplaceAll(word(40), " ", ""), word(40), []string{"online", "away", "offline", ""}[r.IntN(4)])
			p.LookAlike, p.NameShared, p.You = r.IntN(3) == 0, r.IntN(3) == 0, r.IntN(4) == 0
			for range r.IntN(4) {
				p.Roles = append(p.Roles, word(25))
			}
			if i%5 == 0 {
				p.Name = ""
			}
			for w := 24; w <= 100; w++ {
				l := m.rosterLine(&p, i%7 == 0, w)
				s := ansi.Strip(l.styled(true, true))
				if l.width() != w {
					t.Fatalf("%d: %d cells: %q", w, l.width(), s)
				}
				if p.LookAlike && !strings.Contains(s, m.idMark()) {
					t.Fatalf("%d: no mark: %q of %+v", w, s, p)
				}
				rest := strings.TrimSpace(string([]rune(s)[4:]))
				name := sanitize.Ident(p.Name).String()
				told := name != "" && strings.HasPrefix(rest, string([]rune(name)[:1])) || strings.HasPrefix(rest, "@x")
				if !told {
					t.Fatalf("%d: not told: %q of %+v", w, s, p)
				}
			}
		}
	}
}

func rosterText(m *Shell, p client.ListedMember, w int) string {
	return strings.TrimRight(ansi.Strip(m.rosterLine(&p, false, w).styled(true, true)), " ")
}

// C11, B9: a needed ID outlasts the role, the word and part of the name.
func TestMembersNeededIDStays(t *testing.T) {
	m, _, _ := memberShell(Options{}, 44, 30)
	p := person("deploy-bot-production", "Deployments", "online")
	p.Roles, p.LookAlike = []string{"bot"}, true
	for _, tc := range []struct {
		w    int
		want string
	}{
		{60, "  ● Deployments (@deploy-bot-production [≈])    bot · online"},
		{55, "  ● Deployments (@deploy-bot-production [≈])     online"},
		{46, "  ● Deployments (@deploy-bot-production [≈])"},
		{42, "  ● Deployme… (@deploy-bot-production [≈])"},
		{34, "  ● Deplo… (@deploy-bot-prod… [≈])"},
	} {
		if got := rosterText(m, p, tc.w); got != tc.want {
			t.Errorf("%d: %q, want %q", tc.w, got, tc.want)
		}
	}
}

// C32, B8, B9, docs/DESIGN.md §4.3: a name that could pass for an ID, a name
// with its ID, the client's own notices or a quote keeps the ID too, as the message pane has it, and so does
// the name of a system identity (§3.3.1).
func TestMembersNameLikeAnIDKeepsIt(t *testing.T) {
	m, _, _ := memberShell(Options{}, 44, 30)
	const uuid = "6f1c2a9e-3b57-4d80-9c41-aa02be77d015"
	for _, tc := range []struct {
		id, name, want string
	}{
		{uuid, "@alice", "  ● @alice (@6f1c2a9e-3b57-4d80-9c41-aa0…)"},
		{uuid, "~server", "  ● ~serv… (@6f1c2a9e-3b57-4d80-9c41-aa0…)"},
		{uuid, "#ops", "  ● #ops (@6f1c2a9e-3b57-4d80-9c41-aa02b…)"},
		{uuid, "apron-tui", "  ● apron… (@6f1c2a9e-3b57-4d80-9c41-aa0…)"},
		{uuid, "> hi", "  ● > hi (@6f1c2a9e-3b57-4d80-9c41-aa02b…)"},
		{"~" + uuid, "alice", "  ● alice (@~6f1c2a9e-3b57-4d80-9c41-aa0…)"},
		{uuid, "alice", "  ● alice                           online"},
		{uuid, "a@lice", "  ● a@lice                          online"},
		{uuid, "alice (@alice)", "  ● alice… (@6f1c2a9e-3b57-4d80-9c41-aa0…)"},
		{uuid, "alice (\uff20alice)", "  ● alice… (@6f1c2a9e-3b57-4d80-9c41-aa0…)"},
		{uuid, "alice [≈]", "  ● alice… (@6f1c2a9e-3b57-4d80-9c41-aa0…)"},
		{uuid, "alice [~=]", "  ● alice… (@6f1c2a9e-3b57-4d80-9c41-aa0…)"},
		// Their own ID as the name: not needed twice.
		{"bot:@" + uuid[:20], "bot:@" + uuid[:20], "  ● bot:@6f1c2a9e-3b57-4d80-9       online"},
	} {
		if got := rosterText(m, person(tc.id, tc.name, "online"), 42); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// C12, B9: a row without a needed ID loses the ID first, then shows the
// first role and how many more, then cuts the name.
func TestMembersUnneededIDGoes(t *testing.T) {
	m, _, _ := memberShell(Options{}, 44, 30)
	p := person("eli", "Elizabeth the Second", "idle")
	p.Roles = []string{"admin", "moderator", "on-call"}
	for _, tc := range []struct {
		w    int
		want string
	}{
		{70, "  ◐ Elizabeth the Second (@eli)     admin · moderator · on-call · idle"},
		{63, "  ◐ Elizabeth the Second     admin · moderator · on-call · idle"},
		{50, "  ◐ Elizabeth the Second           admin +2 · idle"},
		{34, "  ◐ Elizabeth th…  admin +2 · idle"},
		{24, "  ◐ Elizabeth the…  idle"},
		{18, "  ◐ Elizabe…  idle"},
		{15, "  ◐ Elizabeth …"},
	} {
		if got := rosterText(m, p, tc.w); got != tc.want {
			t.Errorf("%d: %q, want %q", tc.w, got, tc.want)
		}
	}
}

// B9: you are the first of the roles that `+N` counts after.
func TestMembersYouCountsFirst(t *testing.T) {
	m, _, _ := memberShell(Options{}, 44, 30)
	p := person("eli", "Eli", "idle")
	p.You, p.Roles = true, []string{"admin", "moderator"}
	if got := rosterText(m, p, 30); got != "  ◐ Eli          you +2 · idle" {
		t.Errorf("%q", got)
	}
}

// C31, B6: `you` is bold, a role is not, one whose text is `you` among them,
// in color and without; also where the roles shrink to `+N`.
func TestMembersYouIsBold(t *testing.T) {
	you := person("dee", "Dee", "online")
	you.You, you.Roles = true, []string{"you", "admin"}
	other := person("eve", "Eve", "online")
	other.Roles = []string{"you", "you · admin"}
	for _, noColor := range []bool{false, true} {
		for _, ascii := range []bool{false, true} {
			m, _, _ := memberShell(Options{NoColor: noColor, ASCII: ascii}, 100, 30)
			bold := func(p client.ListedMember, w int) string {
				var b []string
				for _, s := range m.rosterLine(&p, false, w) {
					if strings.HasPrefix(styleOf(s.st, noColor).Styled("x"), "\x1b[1") {
						b = append(b, s.text.String())
					}
				}
				return strings.Join(b, "|")
			}
			for _, tc := range []struct {
				p    client.ListedMember
				w    int
				has  string
				want string
			}{
				{you, 80, strings.Join([]string{"you", "you", "admin", "online"}, m.glyphs().sep), "you"},
				{you, 30, "you +2" + m.glyphs().sep + "online", "you"},
				{other, 80, strings.Join([]string{"you", "you · admin", "online"}, m.glyphs().sep), ""},
				{other, 30, "you +1" + m.glyphs().sep + "online", ""},
			} {
				if got := rosterText(m, tc.p, tc.w); !strings.HasSuffix(got, tc.has) {
					t.Errorf("%d: %q, want %q", tc.w, got, tc.has)
				}
				// Under the cursor the same words stay the bold ones.
				var under []string
				for _, s := range m.cursorLine(m.rosterLine(&tc.p, false, tc.w)) {
					if strings.HasPrefix(styleOf(s.st, noColor).Styled("x"), "\x1b[1") {
						under = append(under, s.text.String())
					}
				}
				if got := strings.Join(under, "|"); got != tc.want {
					t.Errorf("no color %v, %s at %d under the cursor: bold %q, want %q", noColor, tc.p.Name, tc.w, got, tc.want)
				}
				if got := bold(tc.p, tc.w); got != tc.want {
					t.Errorf("no color %v, %s at %d: bold %q, want %q", noColor, tc.p.Name, tc.w, got, tc.want)
				}
			}
		}
	}
	if got := styleOf(stYou, false).Styled("you"); got != "\x1b[1;35myou\x1b[m" {
		t.Errorf("color: %q", got)
	}
	if got := styleOf(stYou, true).Styled("you"); got != "\x1b[1myou\x1b[m" {
		t.Errorf("no color: %q", got)
	}
}

func manyList(m *Shell, n int) client.MemberList {
	var people []client.ListedMember
	for i := range n {
		people = append(people, person("u"+strconv.Itoa(i), "P"+strconv.Itoa(i), "online"))
	}
	return listOf(m, people...)
}

// C5, B4 of M4.4a6; C13, B10 of M4.4a3.
func TestMembersKeys(t *testing.T) {
	m, _, named := memberShell(Options{}, 44, 12)
	openList(m)
	// Two groups: the heading and the blank row between are passed.
	people := append(numbered(20), person("o1", "O1", "offline"), person("o2", "O2", "offline"))
	l := listOf(m, people...)
	l.Total = 30
	tellList(m, l)
	named()
	c := m.membersLayout(44, 12)
	page, max := c.page(), c.maxTop()
	// at is the person a page of rows on from i, or the nearest past it.
	at := func(i, rows int) int {
		want := c.rowOf(i) + rows
		for ; i >= 0 && i < len(people); i += rows / page {
			if (c.rowOf(i)-want)*(rows/page) >= 0 {
				return i
			}
		}
		t.Fatalf("no person %d rows from %d", rows, i)
		return 0
	}
	on := 0
	for _, tc := range []struct {
		key  string
		want func() int
	}{
		{"j", func() int { return 1 }}, {"down", func() int { return 2 }}, {"k", func() int { return 1 }},
		{"up", func() int { return 0 }}, {"up", func() int { return 0 }},
		{"space", func() int { return at(on, page) }}, {"b", func() int { return 0 }},
		{"pgdown", func() int { return at(on, page) }}, {"pgup", func() int { return 0 }},
		{"shift+down", func() int { return 1 }}, {"shift+up", func() int { return 0 }},
		{"G", func() int { return 21 }}, {"j", func() int { return 21 }},
		{"k", func() int { return 20 }}, {"k", func() int { return 19 }}, {"j", func() int { return 20 }},
		{"space", func() int { return 21 }}, {"space", func() int { return 21 }},
		{"g", func() int { return 0 }}, {"b", func() int { return 0 }},
	} {
		on = tc.want()
		keys(m, tc.key)
		if m.members.cur != on {
			t.Errorf("%s: on %d, want %d", tc.key, m.members.cur, on)
		}
		if r, _ := onCursor(t, m); r < 0 && tc.key != "G" && tc.key != "j" {
			t.Errorf("%s: out of view:\n%s", tc.key, listText(m))
		}
	}
	// The ends: the top, and the rows after the last person.
	keys(m, "G")
	if got := m.membersTop(c); got != max {
		t.Errorf("G: top %d, want %d", got, max)
	}
	keys(m, "g")
	if got := m.membersTop(c); got != 0 {
		t.Errorf("g: top %d", got)
	}
	keys(m, "j")
	cur, stack := m.cur, badges(m)
	for _, k := range []string{"f1", "f2", "f3", "ctrl+n", "ctrl+p", "alt+down", "alt+up", "alt+a", "alt+1", "x", "1", "/", "?", ",", "n", "tab", "i"} {
		keys(m, k)
		if m.cur != cur || badges(m) != stack || m.members.cur != 1 || len(m.draft) != 0 {
			t.Fatalf("%s: room %v, stack %s, on %d", k, m.cur, badges(m), m.members.cur)
		}
	}
	feed(m, tea.PasteMsg{Content: "pasted"})
	if len(m.draft) != 0 || badges(m) != stack {
		t.Errorf("paste: draft %q", string(m.draft))
	}
	wantHanded(t, "keys", named())
	// A shorter list still fills the page.
	keys(m, "G")
	tellList(m, manyList(m, 12))
	if c := m.membersLayout(44, 12); m.membersTop(c) != c.maxTop() {
		t.Errorf("top %d, want %d", m.membersTop(c), c.maxTop())
	}
	for _, k := range []string{"q", "esc"} {
		if !m.membersOpen() {
			openList(m)
		}
		keys(m, k)
		if m.membersOpen() {
			t.Errorf("%s: open", k)
		}
	}
	// Ctrl+L and Ctrl+T act, and the list stays.
	var asked []int
	m.reconnect = func(i int) { asked = append(asked, i) }
	openList(m)
	stack = badges(m)
	if cmd := keys(m, "ctrl+l"); !isClearScreen(cmd) || badges(m) != stack {
		t.Errorf("ctrl+l: redraw %v, %s", isClearScreen(cmd), badges(m))
	}
	if keys(m, "ctrl+t"); len(asked) == 0 || badges(m) != stack {
		t.Errorf("ctrl+t: asked %v, %s", asked, badges(m))
	}
	// Ctrl+C asks over the list, which is there again after a no; with
	// nothing unsent it quits.
	feed(m, outboxOf(post(1, "hello", client.Queued)))
	keys(m, "ctrl+c")
	if m.top() != modeConfirm || m.confirm == nil || !m.confirm.quit || !m.membersOpen() {
		t.Errorf("ctrl+c: %s", badges(m))
	}
	if keys(m, "esc"); badges(m) != stack {
		t.Errorf("ctrl+c, then no: %s", badges(m))
	}
	feed(m, outboxOf())
	if cmd := keys(m, "ctrl+c"); cmd == nil {
		t.Error("ctrl+c did not quit")
	} else if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Errorf("ctrl+c: %T", cmd())
	}
	for _, k := range []string{"ctrl+o", "ctrl+k"} {
		m, _, _ := memberShell(Options{}, 100, 30)
		openList(m)
		keys(m, k)
		if m.membersOpen() || m.top() != modeSwitch {
			t.Errorf("%s: %s", k, badges(m))
		}
	}
	// M4.4a2, B1: Enter opens the menu on the cursor's person.
	m = menuList(Options{}, 44, 20, bo(), cy())
	keys(m, "j", "enter")
	if mm := m.members.menu; mm == nil || mm.p.UserID != "cy" {
		t.Errorf("enter: menu %+v", mm)
	}
}

// C15, B3, B10.
func TestMembersBar(t *testing.T) {
	for _, w := range []int{44, 100} {
		m, _, _ := memberShell(Options{}, w, 20)
		openList(m)
		bar := func() string { return strings.TrimRight(statusBar(m), " ") }
		if s := bar(); !strings.HasPrefix(s, " MEMBERS ") || !strings.HasSuffix(s, "Esc close") || strings.Contains(s, "scroll") {
			t.Errorf("%d: %q", w, s)
		}
		// M4.4a2, B16: with a person in the list, the menu's and c.
		hint := "Enter menu · Esc close"
		if w == 100 {
			hint = "Enter menu · c copy ID · Esc close"
		}
		tellList(m, manyList(m, 40))
		if s := bar(); !strings.HasSuffix(s, hint) {
			t.Errorf("%d: %q", w, s)
		}
		tellList(m, manyList(m, 2))
		if s := bar(); !strings.HasSuffix(s, hint) {
			t.Errorf("%d, two: %q", w, s)
		}
		// One, also one that scrolls.
		l := listOf(m, numbered(1)...)
		l.Total = 5
		tellList(m, l)
		resize(m, w, 4)
		if s := bar(); !strings.HasSuffix(s, hint) {
			t.Errorf("%d, one that scrolls: %q", w, s)
		}
		resize(m, w, 20)
		if s := bar(); !strings.HasSuffix(s, hint) {
			t.Errorf("%d, one: %q", w, s)
		}
		// Nobody, and it scrolls.
		l = wroteHere(m, client.MembersWait)
		l.Err, l.RetryAt = tooLong(), m.clock().Add(time.Hour)
		tellList(m, l)
		resize(m, 38, 4)
		if s := bar(); !strings.HasSuffix(s, "j/k scroll · Esc close") {
			t.Errorf("%d, nobody, scrolls: %q\n%s", w, s, listText(m))
		}
		resize(m, w, 20)
		if s := bar(); !strings.HasSuffix(s, "Esc close") || strings.Contains(s, "j/k") || strings.Contains(s, "Enter") {
			t.Errorf("%d, nobody: %q", w, s)
		}
		tellList(m, wroteHere(m, client.MembersNoAnswer))
		if s := bar(); !strings.HasSuffix(s, "r try again · Esc close") {
			t.Errorf("%d: %q", w, s)
		}
	}
}

// B10: only the list's own keys push the server's name out of the bar, not
// the words that stand in their place while you are idle or away.
func TestMembersBarIdleKeepsTheName(t *testing.T) {
	m, _, _ := memberShell(Options{}, 44, 20)
	openList(m)
	tellList(m, manyList(m, 40))
	if s := statusBar(m); strings.Contains(s, "Example Chat") || !strings.Contains(s, "Enter menu") {
		t.Errorf("attended: %q", s)
	}
	now := m.clock().Add(time.Hour)
	m.now = func() time.Time { return now }
	if s := statusBar(m); !strings.Contains(s, "Example Chat") || !strings.Contains(s, "idle") {
		t.Errorf("idle: %q", s)
	}
}

// C16, B11.
func TestMembersCloses(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(m *Shell)
	}{
		{"another room", func(m *Shell) { m.goTo(roomRef{0, "ops"}); feed(m, nil) }},
		{"no room", func(m *Shell) { listRooms(m) }},
		{"signed out", func(m *Shell) { feed(m, state(client.SignedOut, "")) }},
		{"closed", func(m *Shell) { feed(m, state(client.Closed, "")) }},
		{"replaced", func(m *Shell) {
			m.servers[0].session = nil
			m.connect(0, Server{Address: m.servers[0].addr, Session: &client.Session{}})
			feed(m, nil)
		}},
	} {
		for _, asked := range []bool{false, true} {
			t.Run(tc.name+fmt.Sprint(asked), func(t *testing.T) {
				m, _, named := memberShell(Options{}, 100, 30)
				openList(m)
				tellList(m, listOf(m, team()...))
				listRows(m)
				named()
				if asked {
					m.confirm = &confirmState{question: "q"}
					m.push(modeConfirm)
				}
				was := m.confirm
				tc.run(m)
				if m.membersOpen() {
					t.Fatalf("open: %s", badges(m))
				}
				if m.members.list != nil || m.members.rows != nil {
					t.Error("the list is kept")
				}
				if asked && (m.confirm != was || m.top() != modeConfirm) {
					t.Errorf("the question went: %s", badges(m))
				}
				if got := named(); tc.name != "replaced" && !slices.Equal(got, []string{"0:"}) {
					t.Errorf("named %q", got)
				}
			})
		}
	}
}

// C17, B11, B16.
func TestMembersStays(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(m *Shell)
	}{
		{"lost", func(m *Shell) { feed(m, state(client.Backoff, "")) }},
		{"renamed", func(m *Shell) {
			feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "lars2"}, Previous: "lars", SameAccount: true}})
		}},
		{"another account", func(m *Shell) {
			feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "eve"}, Previous: "lars"}})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, named := memberShell(Options{}, 100, 30)
			openList(m)
			tellList(m, listOf(m, person("a", "A", "online")))
			named()
			tc.run(m)
			if !m.membersOpen() || !strings.Contains(listText(m), "A (@a)") {
				t.Errorf("open %v:\n%s", m.membersOpen(), listText(m))
			}
			wantHanded(t, tc.name, named())
		})
	}
	m, _, named := memberShell(Options{}, 100, 30)
	m.askRead = func(int, string) bool { return true }
	m.putPeek(roomRef{0, "far"}, client.NotJoinedRoom{ID: "far", Title: "far"})
	feed(m, nil)
	openList(m)
	named()
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "eve"}, Previous: "lars"}})
	if m.membersOpen() {
		t.Error("open to read, another account: open")
	}
	wantHanded(t, "dropped", named(), "0:")
}

// C18, B11.
func TestMembersReadsAndTypesNothing(t *testing.T) {
	m, _, _ := memberShell(Options{}, 100, 30)
	handed := hookTyping(m)
	keys(m, "h")
	keys(m, "ctrl+u")
	handed()
	openList(m)
	handed()
	if m.inView() {
		t.Error("read as it is drawn")
	}
	if m.typingForms() != nil {
		t.Error("typing drawn")
	}
	keys(m, "h", "i", "j")
	feed(m, tea.PasteMsg{Content: "x"})
	wantHanded(t, "open", handed())
	keys(m, "esc")
	if !m.inView() {
		t.Error("not read after")
	}
}

// C19, B12.
func TestMembersWaitingRow(t *testing.T) {
	m, _, _ := memberShell(Options{}, 100, 30)
	openList(m)
	live := "  asking for the people here…"
	down := "  not connected: asks once it is"
	wantText(t, m, "#general", live)
	feed(m, state(client.Backoff, ""))
	wantText(t, m, "#general", down)
	feed(m, state(client.Live, ""))
	wantText(t, m, "#general", live)
	l := listOf(m)
	l.Source, l.Asking = client.MembersAsked, true
	tellList(m, l)
	wantText(t, m, "#general", live)
	feed(m, state(client.Connecting, ""))
	wantText(t, m, "#general", down)
}

// C20, B13.
func TestMembersWrote(t *testing.T) {
	m, _, _ := memberShell(Options{}, 100, 30)
	openList(m)
	a := client.ListedMember{UserID: "ada", Name: "Ada", Group: client.MembersOther}
	tellList(m, wroteHere(m, client.MembersOK, a))
	wantText(t, m, "#general", "  This server sent no list of people.", "", "  Wrote here · 1", "▶   Ada (@ada)")
	tellList(m, wroteHere(m, client.MembersOK))
	wantText(t, m, "#general", "  This server sent no list of people.", "", "  Wrote here · 0")
	c := m.membersLayout(100, 30)
	if c.head[0][1].st != stFaint {
		t.Errorf("style %v", c.head[0][1].st)
	}
	tellList(m, wroteHere(m, client.MembersNoAnswer, a))
	if st := m.membersLayout(100, 30).head[0][1].st; st != stWarn {
		t.Errorf("style %v", st)
	}
	m, _, _ = memberShell(Options{}, 100, 7)
	openList(m)
	tellList(m, wroteHere(m, client.MembersOK, a))
	wantText(t, m, "#general", "  This server sent no list of people.", "  Wrote here · 1", "▶   Ada (@ada)")
}

// C21, B14.
func TestMembersFailures(t *testing.T) {
	m, _, _ := memberShell(Options{}, 44, 20)
	m.ticking = true
	now := m.clock()
	m.now = func() time.Time { return now }
	openList(m)
	why := func() string {
		s := strings.Replace(listText(m), "× close", "", 1)
		return strings.Join(strings.Fields(strings.Split(s, "Wrote here")[0]), " ")
	}
	for _, tc := range []struct {
		l    client.MemberFailure
		want string
	}{
		{client.MembersRefused, "#general No list: you may not see this · r tries again"},
		{client.MembersNoAnswer, "#general No list: no answer · r tries again"},
		{client.MembersUnreadable, "#general No list: the server's answer can't be read · r tries again"},
		{client.MembersNotNamed, "#general No list: the server doesn't list this room · r tries again"},
		{client.MembersNotSent, "#general No list: the server left out the people · r tries again"},
		{client.MembersLost, "#general No list: the connection was lost twice · r tries again"},
	} {
		l := wroteHere(m, tc.l)
		l.Err = &proto.Error{Code: 403, Message: "you may not see this."}
		tellList(m, l)
		if got := why(); got != tc.want {
			t.Errorf("%q, want %q", got, tc.want)
		}
		checkGrid(t, m, 44, 20)
	}
	l := wroteHere(m, client.MembersWait)
	l.Err, l.RetryAt = &proto.Error{Code: proto.CodeRetryAfter}, now.Add(45*time.Second)
	if m.members.due != (time.Time{}) {
		t.Fatal("a tick before the wait")
	}
	tellList(m, l)
	if got := why(); got != "#general No list: the server asks to wait 45s" {
		t.Errorf("%q", got)
	}
	if !m.members.due.Equal(now.Add(time.Second)) {
		t.Errorf("due %v", m.members.due.Sub(now))
	}
	due := m.members.due
	now = now.Add(time.Second)
	feed(m, memberTickMsg{due})
	if got := why(); got != "#general No list: the server asks to wait 44s" {
		t.Errorf("%q", got)
	}
	if !m.members.due.Equal(now.Add(time.Second)) {
		t.Errorf("due %v", m.members.due.Sub(now))
	}
	due = m.members.due
	now = now.Add(time.Minute)
	feed(m, memberTickMsg{due})
	if got := why(); got != "#general No list: the server asked to wait · r tries again" {
		t.Errorf("%q", got)
	}
	if !m.members.due.IsZero() {
		t.Error("a tick after the wait")
	}
	// None while the list is closed.
	l.RetryAt = now.Add(45 * time.Second)
	keys(m, "esc")
	if m.members.due = (time.Time{}); m.membersTick() != nil {
		t.Error("a tick with the list closed")
	}
}

// B14: scrolled past the reason, one tick at the wait's end.
func TestMembersWaitScrolledPast(t *testing.T) {
	m, _, _ := memberShell(Options{}, 44, 10)
	m.ticking = true
	now := m.clock()
	m.now = func() time.Time { return now }
	openList(m)
	l := manyList(m, 30)
	l.Source, l.Failed, l.RetryAt = client.MembersWrote, client.MembersWait, now.Add(45*time.Second)
	tellList(m, l)
	keys(m, "G")
	m.members.due = time.Time{}
	feed(m, nil)
	if !m.members.due.Equal(now.Add(45 * time.Second)) {
		t.Errorf("due %v", m.members.due.Sub(now))
	}
	keys(m, "g")
	if !m.members.due.Equal(now.Add(time.Second)) {
		t.Errorf("back at the reason: due %v", m.members.due.Sub(now))
	}
}

// C22, B15.
func TestMembersRetry(t *testing.T) {
	m, _, named := memberShell(Options{}, 100, 30)
	now := m.clock()
	m.now = func() time.Time { return now }
	openList(m)
	named()
	quiet := func(what string) {
		t.Helper()
		keys(m, "r")
		wantHanded(t, what, named())
	}
	quiet("none told")
	l := listOf(m)
	l.Source, l.Asking = client.MembersAsked, true
	tellList(m, l)
	quiet("asking")
	tellList(m, listOf(m, person("a", "A", "online")))
	quiet("people")
	tellList(m, wroteHere(m, client.MembersOK))
	quiet("wrote")
	for _, f := range []client.MemberFailure{client.MembersRefused, client.MembersNoAnswer, client.MembersUnreadable,
		client.MembersNotNamed, client.MembersNotSent, client.MembersLost} {
		l := wroteHere(m, f)
		l.Err = &proto.Error{Message: "no"}
		tellList(m, l)
		keys(m, "r")
		wantHanded(t, fmt.Sprint(f), named(), "0:general")
		if !strings.Contains(listText(m), "r tries again") {
			t.Errorf("%d: the reason went", f)
		}
		keys(m, "r")
		wantHanded(t, "twice", named(), "0:general")
	}
	l = wroteHere(m, client.MembersWait)
	l.RetryAt = now.Add(30 * time.Second)
	tellList(m, l)
	quiet("waiting")
	now = now.Add(31 * time.Second)
	feed(m, nil)
	wantHanded(t, "the wait over", named())
	keys(m, "r")
	wantHanded(t, "after the wait", named(), "0:general")
}

// C23, B16: named once at the opening, and let go by each way of closing.
func TestMembersNamedOnce(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(m *Shell)
	}{
		{"esc", func(m *Shell) { keys(m, "esc") }},
		{"q", func(m *Shell) { keys(m, "q") }},
		{"ctrl+o", func(m *Shell) { keys(m, "ctrl+o") }},
		{"ctrl+k", func(m *Shell) { keys(m, "ctrl+k") }},
		{"room", func(m *Shell) { m.goTo(roomRef{0, "ops"}); feed(m, nil) }},
		{"signed out", func(m *Shell) { feed(m, state(client.SignedOut, "")) }},
	} {
		m, _, named := memberShell(Options{}, 100, 30)
		openList(m)
		wantHanded(t, tc.name+" open", named(), "0:general")
		feed(m, state(client.Backoff, ""), state(client.Live, ""))
		tellList(m, listOf(m))
		keys(m, "j")
		wantHanded(t, tc.name+" still", named())
		tc.run(m)
		wantHanded(t, tc.name, named(), "0:")
		feed(m, nil)
		wantHanded(t, tc.name+" after", named())
		if m.members.list != nil || m.members.rows != nil {
			t.Errorf("%s: the list is kept", tc.name)
		}
	}
}

// C24, B16.
func TestMembersOtherLists(t *testing.T) {
	m, _, _ := memberShell(Options{}, 100, 30)
	of := func(room string) client.MemberList {
		return client.MemberList{RoomID: room, People: []client.ListedMember{person("z", "Zed", "online")}, Held: 1, Total: 1}
	}
	openList(m)
	keys(m, "esc")
	feed(m, serverMsg{0, of("general")})
	if m.members.list != nil && m.membersOpen() {
		t.Error("taken while closed")
	}
	openList(m)
	if strings.Contains(listText(m), "Zed") {
		t.Error("opened with a list")
	}
	feed(m, serverMsg{0, of("ops")})
	feed(m, serverMsg{1, of("general")})
	if m.members.list != nil {
		t.Errorf("another room's or server's: %+v", m.members.list)
	}
	feed(m, serverMsg{0, of("general")})
	if !strings.Contains(listText(m), "Zed") {
		t.Errorf("its own:\n%s", listText(m))
	}
}

// C25, S-M11.
func TestMembersHostileText(t *testing.T) {
	bad := func(s string) string { return "\x1b]0;x\x07\x1b[31m\u202e" + s + "\u009bZ" }
	m, _, _ := memberShell(Options{}, 100, 30)
	listRooms(m, client.Room{ID: "general", Title: bad("ROOM"), Tracked: true})
	openList(m)
	p := person(bad("ID"), bad("NAME"), bad("STAT"))
	p.Roles, p.NameShared = []string{bad("ROLE"), "\u202e"}, true
	l := listOf(m, p)
	tellList(m, l)
	check := func(markers ...string) {
		t.Helper()
		s := m.View().Content
		for _, r := range []string{"\x1b]", "\u202e", "\u009b", "\x07", "\x1b[31m"} {
			if strings.Contains(s, r) {
				t.Errorf("%q drawn", r)
			}
		}
		for _, mk := range markers {
			if !strings.Contains(ansi.Strip(s), mk) {
				t.Errorf("no %q:\n%s", mk, ansi.Strip(s))
			}
		}
	}
	check(m.glyphs().sel, "ROOM", "NAME", "ID", "STAT", "ROLE")
	l = wroteHere(m, client.MembersRefused)
	l.Err = &proto.Error{Message: bad("ERR")}
	tellList(m, l)
	check("ROOM", "ERR")
}

// C26 of M4.4a3 and of M4.4a6: a draw cleans no more people than it has rows, and scrolling none
// that it does not show.
func TestMembersWorkBound(t *testing.T) {
	m, _, _ := memberShell(Options{}, 100, 30)
	openList(m)
	tellList(m, manyList(m, 10_000))
	page := m.membersLayout(100, 30).page()
	m.members.cleaned = 0
	m.View()
	if n := m.members.cleaned; n == 0 || n > page {
		t.Errorf("a draw cleaned %d of a page of %d", n, page)
	}
	m.members.cleaned = 0
	keys(m, "G")
	m.View()
	if n := m.members.cleaned; n > 2*page {
		t.Errorf("to the end: %d", n)
	}
	// The pass that looks for the cursor's person runs once for a list told,
	// and never for a key or a draw (M4.4a6).
	m.members.cleaned, m.members.sought = 0, 0
	keys(m, "k", "b", "space", "j")
	m.View()
	if n := m.members.cleaned; n > 5*page || m.members.sought != 0 {
		t.Errorf("keys: cleaned %d, sought %d", n, m.members.sought)
	}
	m.members.cleaned = 0
	feed(m, wheelAt(tea.MouseWheelDown, 1, 1))
	m.View()
	if n := m.members.cleaned; n > page || m.members.sought != 0 {
		t.Errorf("the wheel: cleaned %d, sought %d", n, m.members.sought)
	}
	m.members.cleaned = 0
	tellList(m, manyList(m, 10_000))
	if n := m.members.cleaned; n > page || m.members.sought != 1 {
		t.Errorf("told: cleaned %d, sought %d", n, m.members.sought)
	}
	// With the menu (M4.4a2, C27): opening it, a key, a draw and the wheel
	// look for nobody, and a list told looks once.
	step(m, time.Second)
	m.members.cleaned, m.members.sought = 0, 0
	keys(m, "enter", "j")
	feed(m, wheelAt(tea.MouseWheelDown, 1, 1))
	m.View()
	if n := m.members.cleaned; m.members.menu == nil || n > 5*page || m.members.sought != 0 {
		t.Errorf("the menu: cleaned %d, sought %d", n, m.members.sought)
	}
	// The menu adds one clean to a draw, its title's, of a person of the
	// page (docs/DESIGN.md §9.10).
	m.members.cleaned = 0
	m.View()
	with := m.members.cleaned
	mm := m.members.menu
	m.members.menu, m.members.cleaned = nil, 0
	m.View()
	if n := m.members.cleaned; with != n+1 {
		t.Errorf("a draw cleaned %d with the menu, %d without", with, n)
	}
	m.members.menu = mm
	m.members.cleaned = 0
	tellList(m, manyList(m, 10_000))
	if n := m.members.cleaned; m.members.menu == nil || n > page || m.members.sought != 1 {
		t.Errorf("told under the menu: cleaned %d, sought %d", n, m.members.sought)
	}
}

// youAndRoles is you, with roles that shrink to `+2`, and one whose role is
// `you` (C31).
func youAndRoles(m *Shell) client.MemberList {
	dee, eve := person("dee", "Dee", "online"), person("eve", "Eve", "online")
	dee.You, dee.Roles = true, []string{"moderator of all", "on-call"}
	eve.Roles = []string{"you"}
	return listOf(m, dee, eve)
}

func TestMembersGolden(t *testing.T) {
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
		list func(m *Shell) client.MemberList
	}{
		{"phone", Options{}, 44, 24, func(m *Shell) client.MemberList { return listOf(m, team()...) }},
		{"wide", Options{}, 100, 30, func(m *Shell) client.MemberList { return listOf(m, team()...) }},
		{"ascii", Options{ASCII: true}, 44, 24, func(m *Shell) client.MemberList { return listOf(m, team()...) }},
		{"nocolor", Options{NoColor: true}, 100, 30, func(m *Shell) client.MemberList { return listOf(m, team()...) }},
		{"cut", Options{}, 44, 14, func(m *Shell) client.MemberList {
			l := listOf(m, team()...)
			l.Total = 3214
			return l
		}},
		{"nobody", Options{}, 44, 10, func(m *Shell) client.MemberList { return listOf(m) }},
		{"wrote", Options{}, 44, 14, func(m *Shell) client.MemberList {
			return wroteHere(m, client.MembersOK, client.ListedMember{UserID: "ada", Name: "Ada", Group: client.MembersOther})
		}},
		{"failed", Options{}, 44, 14, func(m *Shell) client.MemberList { return wroteHere(m, client.MembersNotSent) }},
		{"you", Options{}, 44, 10, youAndRoles},
		{"younocolor", Options{NoColor: true}, 44, 10, youAndRoles},
		{"short", Options{}, 44, 4, func(m *Shell) client.MemberList { return listOf(m, team()...) }},
		// The cursor moved to Eli, and others told before them.
		{"moved", Options{}, 44, 14, func(m *Shell) client.MemberList {
			tellList(m, listOf(m, team()...))
			keys(m, "j", "j", "j")
			return listOf(m, append([]client.ListedMember{person("abe", "Abe", "online")}, team()...)...)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _ := memberShell(tc.o, tc.w, tc.h)
			openList(m)
			tellList(m, tc.list(m))
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}
