package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// A room's title before its ID (slice M3.10g, docs/briefs/M3.10g.md).

const (
	friday = "1724803200042"
	weekly = "Weekly platform engineering review"
	// weekly cut at 24 cells.
	weeklyCut = "Weekly platform enginee…"
)

// C4 (B3): two titles that look the same once cut are drawn by their IDs,
// and a room not joined changes a sidebar room only as C28 says.
func TestCutRoomTitles(t *testing.T) {
	row := func(id, title string) client.RoomRow {
		return client.RoomRow{Room: client.Room{ID: id, Title: title}}
	}
	general := row("general", "General")
	m := roomTitleShell(Options{}, 100, 30, "see #a1 and #a2.", general,
		row("a1", weekly+" one"), row("a2", weekly+" two"))
	shows(t, m, "see #a1 and #a2.")
	// A title that reads as another's cut form.
	m = roomTitleShell(Options{}, 100, 30, "see #a1 and #a2.", general, row("a1", weekly), row("a2", weeklyCut))
	shows(t, m, "see #a1 and #a2.")
	// Alone, it is cut.
	m = roomTitleShell(Options{}, 100, 30, "see #a1.", general, row("a1", weekly))
	shows(t, m, "see #"+weeklyCut+".")
	// A learned room against a sidebar room, and two learned ones.
	for _, rooms := range [][]client.NotJoinedRoom{
		{nj("r9", weekly+" two")},
		{nj("r9", weeklyCut)},
	} {
		m = roomTitleShell(Options{}, 100, 30, "see #a1 and #r9.", general, row("a1", weekly+" one"))
		feed(m, roomsListed(0, rooms...))
		shows(t, m, "see #"+weeklyCut+" and #r9.")
	}
	m = knownShell(Options{}, 100, 30, "see #r9 and #r8.", true, roomsListed(0, nj("r9", weekly+" a"), nj("r8", weekly+" b")))
	shows(t, m, "see #r9 and #r8.")
}

// C4 (B3): the cut form follows the ellipsis, also after a reload.
func TestCutRoomTitlesFollowASCII(t *testing.T) {
	// Alike in the first 21 cells, not in the first 23.
	const a, b = "abcdefghijklmnopqrstuAAxxxxx", "abcdefghijklmnopqrstuBByyyyy"
	m := roomTitleShell(Options{}, 100, 30, "see #a1 and #r9.",
		client.RoomRow{Room: client.Room{ID: "general", Title: "General"}},
		client.RoomRow{Room: client.Room{ID: "a1", Title: a}})
	feed(m, roomsListed(0, nj("r9", b)))
	shows(t, m, "see #abcdefghijklmnopqrstuAA… and #abcdefghijklmnopqrstuBB….")
	o := m.opts
	o.ASCII = true
	m.applyOptions(o)
	shows(t, m, "see #abcdefghijklmnopqrstu... and #r9.")
}

// C5, C29 (B2, B3): the rules for look-alike titles take the same steps for
// each room, also where all titles read alike, and a rename cuts that title
// alone.
func TestCutRoomTitlesWork(t *testing.T) {
	rooms := func(prefix string, n int) map[string]roomTitle {
		out := map[string]roomTitle{}
		for i := range n {
			id := fmt.Sprintf("%s%d", prefix, i)
			title := []string{weekly + fmt.Sprint(i%50), weekly, "General" + strings.Repeat("!", i%9), "b" + fmt.Sprint(i) + "."}[i%4]
			r := cleanTitle(id, title)
			r.cutAt("…")
			out[id] = r
		}
		return out
	}
	const most = 4 + 6 + 6 // noted, looked up in its own rooms, in the others
	for _, n := range []int{500, 2000} {
		if _, _, steps := roomTitles(rooms("a", n), rooms("b", n)); steps == 0 || steps > most*2*n {
			t.Errorf("%d keys noted and looked up for %d rooms", steps, 2*n)
		}
	}
	var list []client.NotJoinedRoom
	for i := range 500 {
		list = append(list, nj(fmt.Sprintf("r%d", i), weekly+fmt.Sprint(i)))
	}
	m := knownShell(Options{}, 100, 30, "x", true, roomsListed(0, list...))
	cleans, steps := m.titleCleans, m.titleSteps
	list = slices.Clone(list)
	list[7].Title = weekly + "!"
	feed(m, roomsListed(0, list...))
	if got := m.titleCleans - cleans; got != 1 {
		t.Errorf("one title changed, %d cleaned", got)
	}
	n := len(m.servers[0].rooms) + len(list)
	if got := m.titleSteps - steps; got == 0 || got > most*n {
		t.Errorf("%d keys for %d rooms", got, n)
	}
}

// C27 (B2, B3): beside a sidebar room the one not joined gives way, whichever
// has the punctuation, also at the end of a cut title.
func TestPunctuatedTitleBesideSidebar(t *testing.T) {
	const cut = "Weekly platform enginee"
	for _, tc := range []struct{ joined, known, shown string }{
		{"Plans", "Plans.", "Plans"},
		{"Plans.", "Plans", "Plans."},
		{"Plans?", "Plans!", "Plans?"},
		{weekly, cut, weeklyCut},
		{cut, weekly, cut},
	} {
		m := roomTitleShell(Options{}, 100, 30, "see #a1 and #r9 now",
			client.RoomRow{Room: client.Room{ID: "general", Title: "General"}},
			client.RoomRow{Room: client.Room{ID: "a1", Title: tc.joined}})
		feed(m, roomsListed(0, nj("r9", tc.known)))
		shows(t, m, "see #"+tc.shown+" and #r9 now")
	}
}

// C28 (B3): a sidebar room whose title reads as the ID of a known room not
// joined is drawn by its own ID, until that one is forgotten; its line in the
// `o` view says so too, and no title is cleaned for it.
func TestSidebarTitleIsKnownID(t *testing.T) {
	long := strings.Repeat("a", 23) + "bcd"
	for _, tc := range []struct{ title, id, shown string }{
		{"payroll", "payroll", "payroll"},
		{"Payroll", "payroll", "Payroll"},
		{"payroll.", "payroll", "payroll."},
		{"payroll ?!", "payroll", "payroll ?!"},
		{long, long, long[:23] + "…"},                       // whole
		{long, long[:23], long[:23] + "…"},                  // cut, without its dots
		{long + "?", long, long[:23] + "…"},                 // the mark is not drawn
		{"payroll", "p\u0430yroll", "payroll"},              // a look-alike ID
		{"payroll and more", "payroll", "payroll and more"}, // not that ID
	} {
		m := roomTitleShell(Options{}, 100, 30, "pay #r_82 now",
			client.RoomRow{Room: client.Room{ID: "general", Title: "General"}},
			client.RoomRow{Room: client.Room{ID: "r_82", Title: tc.title}})
		title, id := "pay #"+tc.shown+" now", "pay #r_82 now"
		shows(t, m, title)
		cleans := m.titleCleans
		if tc.title == "payroll and more" || tc.title == long+"?" {
			id = title
		}
		feed(m, roomsListed(0, nj(tc.id, "Other")))
		shows(t, m, id)
		if got := m.titleCleans - cleans; got != 1 {
			t.Errorf("%q: %d titles cleaned for one room learned", tc.title, got)
		}
		cleans = m.titleCleans
		m.forgetLearned(0)
		shows(t, m, title)
		if got := m.titleCleans - cleans; got != 0 {
			t.Errorf("%q: %d titles cleaned when it was forgotten", tc.title, got)
		}
	}
}

// C28 (B3): each way the known room goes: forgotten with the account, dropped
// as the oldest of earlier lists, and joined, where it is a sidebar room's ID
// as before.
func TestSidebarTitleKnownIDGoes(t *testing.T) {
	general := client.RoomRow{Room: client.Room{ID: "general", Title: "General"}}
	pay := client.RoomRow{Room: client.Room{ID: "r_82", Title: "payroll"}}
	for name, tc := range map[string]struct {
		do   func(m *Shell)
		want string
	}{
		"another account": {func(m *Shell) {
			feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "eve"}, Previous: "lars"}})
		}, "payroll"},
		"dropped": {func(m *Shell) {
			for k := range 3 {
				var list []client.NotJoinedRoom
				for i := range 500 {
					list = append(list, nj(fmt.Sprintf("x%d_%d", k, i), fmt.Sprintf("X %d %d", k, i)))
				}
				feed(m, roomsListed(0, list...))
			}
		}, "payroll"},
		"joined": {func(m *Shell) {
			feed(m, serverMsg{0, client.RoomList{Listed: true, Rooms: []client.RoomRow{general, pay,
				{Room: client.Room{ID: "payroll", Title: "Wages"}}}}})
		}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			m := roomTitleShell(Options{}, 100, 30, "pay #r_82 now", general, pay)
			feed(m, roomsListed(0, nj("payroll", "Wages")))
			shows(t, m, "pay #r_82 now")
			keys(m, "up", "o")
			plainScreen(m)
			if head, _ := rowsOfView(t, m, 0); head != "#r_82 · #payroll" {
				t.Errorf("the line %q", head)
			}
			keys(m, "esc")
			gen := m.servers[0].titleGen
			tc.do(m)
			if got := m.servers[0].titles["r_82"].String(); got != tc.want || m.servers[0].titleGen == gen {
				t.Errorf("drawn by the title %q, want %q; gen %d, was %d", got, tc.want, m.servers[0].titleGen, gen)
			}
		})
	}
}

// C26 (B2): a mention's name with a # or @ in it, or with punctuation after
// another's name, is drawn as before.
func TestMentionNameKeepsItsRule(t *testing.T) {
	for _, name := range []string{"C# help", "Lab \uff03ops", "a@b", "General."} {
		if !nameAfterID(sanitize.Ident(name).String(), "u1") {
			t.Errorf("%q is refused after a mention", name)
		}
	}
}

// C31 (B2): a letter or symbol drawn like a # or like end punctuation counts
// as that mark, of a sidebar room and a known one; an Arabic zero does not, so
// rooms 1 and 10 keep their titles.
func TestLookAlikeMarksInTitles(t *testing.T) {
	general := client.RoomRow{Room: client.Room{ID: "general", Title: "General"}}
	for _, tc := range []struct{ a, b, want string }{
		{"General\uA4F8", "Plans", "see #a1 and #Plans now"},
		{"General\u01C3", "Plans", "see #a1 and #Plans now"},
		{"General\u2236", "Plans", "see #a1 and #Plans now"},
		{"General\uA4FA", "Plans", "see #a1 and #Plans now"},
		{"General \u266FOps", "Plans", "see #a1 and #Plans now"},
		{"\u0661", "\u0661\u0660", "see #\u0661 and #\u0661\u0660 now"},
		{"\u06F1", "\u06F1\u06F0", "see #\u06F1 and #\u06F1\u06F0 now"},
	} {
		const text = "see #a1 and #a2 now"
		m := roomTitleShell(Options{}, 100, 30, text, general,
			client.RoomRow{Room: client.Room{ID: "a1", Title: tc.a}},
			client.RoomRow{Room: client.Room{ID: "a2", Title: tc.b}})
		shows(t, m, tc.want)
		m = roomTitleShell(Options{}, 100, 30, text, general)
		feed(m, roomsListed(0, nj("a1", tc.a), nj("a2", tc.b)))
		shows(t, m, tc.want)
	}
}

// C6, C29 (B3): the labels of Apron links are not changed by the cut rule.
func TestCutRoomTitlesLeaveLabels(t *testing.T) {
	row := func(id, title string) client.RoomRow {
		return client.RoomRow{Room: client.Room{ID: id, Title: title}}
	}
	text := "https://link.apron.chat/#room=a1 https://link.apron.chat/#room=a2 #a1"
	m := roomTitleShell(Options{}, 100, 30, text, row("general", "General"),
		row("a1", weekly+" one"), row("a2", weekly+" two"))
	p := plainScreen(m)
	if n := strings.Count(p, "↗ #Weekly platform engine…"); n != 2 || !strings.Contains(p, " #a1") {
		t.Errorf("%d labels:\n%s", n, p)
	}
	// Nor by the rules of C26 to C28.
	text = "https://link.apron.chat/#room=a1 https://link.apron.chat/#room=a2 https://link.apron.chat/#room=a3 #a1 #a2 #a3"
	m = roomTitleShell(Options{}, 120, 30, text, row("general", "General"),
		row("a1", "C# help"), row("a2", "General."), row("a3", "payroll"))
	feed(m, roomsListed(0, nj("payroll", "Wages")))
	shows(t, m, "↗ #C# help ↗ #General. ↗ #payroll #a1 #a2 #a3")
}

// head is the host line of the i-th link of `o` on a message saying text.
func titleHead(t *testing.T, w int, text string, msgs ...serverMsg) string {
	t.Helper()
	m := knownOn(t, Options{}, w, 30, text, msgs...)
	head, _ := rowsOfView(t, m, 0)
	return head
}

// C9, C10, C18 (B5, B6): the title, `not joined`, then the ID.
func TestTitleHostLine(t *testing.T) {
	for _, tc := range []struct {
		w           int
		title, want string
	}{
		{44, "Friday deploy", "#Friday deploy · not joined · #" + friday},
		{43, "Friday deploy", "#Friday deploy · not joined"},
		{44, weekly, "#" + weeklyCut + " · not joined"},
		{100, weekly, "#" + weeklyCut + " · not joined · #" + friday},
		{30, weekly, "#Weekly platform… · not joined"},
		{44, "accounts.google.com", "#accounts.google.com · not joined"},
	} {
		got := titleHead(t, tc.w, "#"+friday, roomsListed(0, nj(friday, tc.title)))
		if got != tc.want {
			t.Errorf("%d %q: %q, want %q", tc.w, tc.title, got, tc.want)
		}
	}
}

// C9 (B5, B8): a room you are in has its title, then the ID, without `not
// joined`; a thread stands without its room.
func TestTitleHostLineJoined(t *testing.T) {
	m := roomTitleShell(Options{}, 100, 30, "#r_82 #t1")
	keys(m, "up", "o")
	plainScreen(m)
	for i, want := range []string{"#Operations · #r_82", "#Plans · #t1"} {
		if head, _ := rowsOfView(t, m, i); head != want {
			t.Errorf("%d: %q, want %q", i, head, want)
		}
	}
}

// C11 (B6, B7, B9): no line is wider than the row, and `not joined` stays
// whole where 8 cells of the name and it fit.
func TestTitleHostLineWidths(t *testing.T) {
	g := (&Shell{}).glyphs()
	title := sanitize.Ident(weekly)
	items := map[string]linkItem{
		"title":      {token: sanitize.Line("#" + friday), title: title, notJoined: true, dropped: true, name: sanitize.Ident("notes.txt")},
		"wide title": {token: sanitize.Line("#" + friday), title: sanitize.Ident(strings.Repeat("漢", 20)), notJoined: true},
		"id":         {token: sanitize.Line("#" + strings.Repeat("7", 60)), other: title, notJoined: true, dropped: true},
		"joined":     {token: sanitize.Line("#" + friday), title: title},
		"apron":      {lead: sanitize.Line("#Releases, a message"), notJoined: true},
	}
	for name, it := range items {
		for w := 20; w <= 100; w++ {
			var row line
			if name == "apron" {
				row = apronRow(it, w, g)
			} else {
				row = roomRow(it, w, g)
			}
			text := lineText(row)
			if got := sanitize.StringWidth(text); got > w {
				t.Errorf("%s %d: %d cells: %q", name, w, got, text)
			}
			// `#` and 8 cells, or `Apron link`, then ` · not joined`.
			least := 1 + 8 + 13
			if name == "apron" {
				least = 10 + 13
			}
			if it.notJoined && w >= least && !strings.Contains(text, " · not joined") {
				t.Errorf("%s %d: %q", name, w, text)
			}
		}
	}
}

// C3, C12 (B7): a room drawn by its ID has the title dim at the end.
func TestIDHostLine(t *testing.T) {
	long := strings.Repeat("7", 50)
	for _, tc := range []struct {
		w     int
		id    string
		title string
		want  string
	}{
		{100, "r9", "~bob", "#r9 · not joined · #~bob"},
		{100, "r9", "@bob", "#r9 · not joined · #@bob"},
		{100, "r9", "#ops", "#r9 · not joined · ##ops"},
		{100, "r9", "Design-Reviews", "#r9 · not joined · #Design-Reviews"},
		{100, "r9", "", "#r9 · not joined"},
		{100, "r9", " \u200b ", "#r9 · not joined"},
		{100, "r9", "R9", "#r9 · not joined"},
		{30, "r9", "~" + weekly, "#r9 · not joined · #~Weekly p…"},
		{44, long, "~x", "#" + strings.Repeat("7", 29) + "… · not joined"},
	} {
		got := titleHead(t, tc.w, "#"+tc.id, roomsListed(0, nj(tc.id, tc.title)))
		if got != tc.want {
			t.Errorf("%d %q %q: %q, want %q", tc.w, tc.id, tc.title, got, tc.want)
		}
	}
	m := knownOn(t, Options{}, 100, 30, "#r9", roomsListed(0, nj("r9", "~bob")))
	styled := screen(m)
	for _, want := range []string{"\x1b[1;7m#r9\x1b[m", "\x1b[2;7m#~bob\x1b[m", "\x1b[7mnot joined\x1b[m"} {
		if !strings.Contains(styled, want) {
			t.Errorf("%q not in %q", want, styled)
		}
	}
}

// C13 (B8): that the address left a query out comes last, whole or not at
// all, and the query is never on screen.
func TestTitleHostLineQuery(t *testing.T) {
	for w := 30; w <= 100; w++ {
		m := knownShell(Options{}, w, 30, "#r9", true)
		m.servers[0].addr = "wss://chat.example/?k=s3cret"
		feed(m, roomsListed(0, nj("r9", "Releases")))
		keys(m, "up", "o")
		plainScreen(m)
		head, _ := rowsOfView(t, m, 0)
		const left = " · without the address's ?…"
		want := "#Releases · not joined · #r9"
		if sanitize.StringWidth(want+left) <= w {
			want += left
		}
		if head != want {
			t.Errorf("%d: %q, want %q", w, head, want)
		}
		if strings.Contains(plainScreen(m), "s3cret") {
			t.Errorf("%d: the query is on screen", w)
		}
	}
}

// C14 (B9): an Apron link's line says `not joined` first, and names the
// server only when it is not the message's own.
func TestApronHostLineNotJoinedFirst(t *testing.T) {
	list := roomsListed(0, nj("r9", weekly))
	m := knownOn(t, Options{}, 44, 30, "<apron:?room=r9&message=5>", list)
	if head, _ := rowsOfView(t, m, 0); !strings.HasPrefix(head, "Apron link · not joined · #Weekly") {
		t.Errorf("%q", head)
	}
	for text, want := range map[string]string{
		"<apron:?room=general>":                         "Apron link · #general",
		"<apron:?server=wss://home.example/&room=nope>": "Apron link · #nope in Home Lab",
		"<apron:?room=ops&token=abc>":                   "Apron link · invite or sign-in link",
		"<apron:?server=wss://other.example/&room=ops>": "Apron link · other.example, not one of your servers",
	} {
		if got := titleHead(t, 100, text, list); got != want {
			t.Errorf("%s: %q, want %q", text, got, want)
		}
	}
}

// C30 (B9): on a link to another server the name is cut before ` in <server>`,
// down to 8 cells, and `, a message` takes none of them.
func TestApronHostLineOtherServer(t *testing.T) {
	const link = "<apron:?server=wss://home.example/&room=" + friday
	at := func(w int, title, server, more string) (string, linkItem) {
		m := knownShell(Options{}, w, 30, link+more+">", true)
		feed(m, serverMsg{1, client.ServerChanged{Server: proto.Server{Title: server,
			Capabilities: []string{"rooms"}}}},
			roomsListed(1, nj(friday, title)))
		keys(m, "up", "o")
		plainScreen(m)
		head, _ := rowsOfView(t, m, 0)
		return head, m.links.list[0]
	}
	for _, tc := range []struct {
		w                         int
		title, server, more, want string
	}{
		{100, "Friday deploy", "Home Lab", "&message=5", "#Friday deploy in Home Lab, a message"},
		{44, "Friday deploy", "Acme", "", "#Friday d… in Acme"},
		{44, "Friday deploy", "Acme", "&message=5", "#Friday d… in Acme"},
		{44, "Friday deploy", "Home Lab", "", "#Friday… in Home …"},
		{48, "Friday deploy", "Acme", "&message=5", "#Friday deploy in Acme"},
		{49, "Friday deploy", "Acme", "&message=5", "#Friday deploy in Acme…"},
		{52, "Friday deploy", "Acme", "&message=5", "#Friday deploy in Acme, a…"},
	} {
		want := "Apron link · not joined · " + tc.want
		if got, _ := at(tc.w, tc.title, tc.server, tc.more); got != want {
			t.Errorf("%d %q %q: %q, want %q", tc.w, tc.title, tc.server, got, want)
		}
	}
	const on = " in Home Lab"
	for _, more := range []string{"", "&message=5"} {
		for _, title := range []string{"Friday deploy", weekly, strings.Repeat("漢", 20), "Ops"} {
			_, it := at(100, title, "Home Lab", more)
			for w := 20; w <= 100; w++ {
				got := lineText(apronRow(it, w, (&Shell{}).glyphs()))
				if n := sanitize.StringWidth(got); n > w {
					t.Errorf("%d %q: %d cells: %q", w, title, n, got)
				}
				name := min(8, sanitize.StringWidth("#"+title))
				if w >= sanitize.StringWidth("Apron link · not joined · "+on)+name && !strings.Contains(got, on) {
					t.Errorf("%d %q: %q", w, title, got)
				}
			}
		}
	}
}

// C17 (S-M11): a hostile title in a message and in the `o` line, as the
// title and as the dim part, draws nothing unsafe, and the marker after it
// is drawn.
func TestTitleHostLineHostile(t *testing.T) {
	// A title that starts with ~ is drawn by its ID, so it is the dim part.
	for _, prefix := range []string{"", "~"} {
		for _, o := range []Options{{}, {NoColor: true}, {ASCII: true}} {
			// see gets the message, then the `o` view.
			run := func(h string, see func(m *Shell)) {
				m := knownShell(o, 100, 30, "see #r9 QM", true, roomsListed(0, nj("r9", prefix+h+"QQ")))
				see(m)
				keys(m, "up", "o")
				see(m)
			}
			allowed := hostile.Styles("")
			run("p", func(m *Shell) {
				for sgr := range hostile.Styles(m.View().Content) {
					allowed[sgr] = true
				}
			})
			for _, h := range []string{hostile.All, "\x1b]52;c;x\x07", "a\u202eb", "\x1b[2J"} {
				run(h, func(m *Shell) {
					hostile.Check(t, "title", m.View().Content, allowed)
					// The marker after the token, then what follows the
					// line; after a short title, the marker after it too.
					p, want := ansi.Strip(m.View().Content), "QM"
					if m.links != nil {
						want = "room=r9"
						if h != hostile.All && !strings.Contains(p, "QQ") {
							t.Errorf("%q %q: no marker:\n%s", prefix, h, p)
						}
					}
					if !strings.Contains(p, want) {
						t.Errorf("%q %q: no %q:\n%s", prefix, h, want, p)
					}
				})
			}
		}
	}
}
