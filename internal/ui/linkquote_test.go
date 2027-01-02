package ui

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// The quote of the message a link leads to (slice M3.10m,
// docs/briefs/M3.10m.md).

// qm is a linked message as a session tells it, its log_id its id.
func qm(room string, id int64, from, name, text string) client.QuotedMessage {
	return qmBody(room, id, from, name, map[string]any{"text": text})
}

func qmBody(room string, id int64, from, name string, body map[string]any) client.QuotedMessage {
	r := rec{id: id, room: room, from: from, name: name, extra: map[string]any{"body": body}}
	raw := r.json()
	return client.QuotedMessage{Msg: store.Message{ID: store.LogID(id), Log: store.LogID(id), RoomID: room,
		From: from, Delivered: true, Raw: []byte(raw)}}
}

// linkTo is a link to message id of room.
func linkTo(room string, id int64) string {
	return fmt.Sprintf("https://link.apron.chat/#room=%s&message=%d", room, id)
}

// tell feeds server i's answer.
func tell(m *Shell, i int, q ...client.QuotedMessage) {
	feed(m, serverMsg{i, client.Quotes{Messages: q}})
}

// quoteShell is labelShell's #general showing recs, with the names handed to
// each server's session kept in named.
func quoteShell(o Options, w, h int, recs []rec, servers ...labelSrv) (m *Shell, named map[int][]client.QuoteRef) {
	if servers == nil {
		servers = []labelSrv{chat()}
	}
	m = labelShell(o, w, h, "", servers...)
	named = map[int][]client.QuoteRef{}
	m.nameQuotes = func(i int, r []client.QuoteRef) { named[i] = r }
	showRecs(m, recs...)
	return m, named
}

func showRecs(m *Shell, recs ...rec) {
	v := viewOf(recs...)
	v.RoomID = m.cur.id
	for i := range v.Rows {
		v.Rows[i].Msg.RoomID = m.cur.id
	}
	feed(m, serverMsg{0, v})
}

// genRec is a message of #general.
func genRec(min int, from, name, text string) rec {
	return rec{id: at(0, 9, min), from: from, name: name, text: text}
}

// quotePane is the pane's rows without styles and the sidebar.
func quotePane(m *Shell) string {
	var out []string
	side := sidebarWidth(m.width)
	for _, l := range strings.Split(plainScreen(m), "\n")[:m.bodyHeight()] {
		if side > 0 {
			if i := strings.IndexAny(l, "│|"); i >= 0 {
				_, n := utf8.DecodeRuneInString(l[i:])
				l = strings.TrimPrefix(l[i+n:], " ")
			}
		}
		out = append(out, strings.TrimRight(l, " "))
	}
	return strings.Join(out, "\n")
}

// quoteRowsOf is the rows of the pane that the quote rows make: each row
// after the mark, and the row under it when it starts with two blanks.
func quoteRowsOf(m *Shell) []string {
	mark := "↗ "
	if m.opts.ASCII {
		mark = "^ "
	}
	lines := strings.Split(quotePane(m), "\n")
	var out []string
	for i, l := range lines {
		if strings.HasPrefix(l, mark) {
			out = append(out, l)
			if i+1 < len(lines) && strings.HasPrefix(lines[i+1], "  ") {
				out = append(out, lines[i+1])
			}
		}
	}
	return out
}

var (
	errMsg  = qm("ops", at(-15, 13, 31), "bob", "Bob", "error rate was 2.4% at 14:20, back to normal by 15:00")
	depMsg  = qm("dep", at(0, 9, 44), "carol", "Carol", "rolled back, looking at the logs\nmore later")
	daveMsg = qm("ops", at(0, 8, 2), "dave", "Dave", "pager handover at 11")
)

// C1 (B1, B7, B8, B9).
func TestLinkQuoteGolden(t *testing.T) {
	recs := []rec{
		genRec(1, "ada", "Ada", "the numbers are here: "+linkTo("ops", at(-15, 13, 31))),
		{id: at(0, 9, 5), from: "lars", name: "Lars", text: "three: " + linkTo("dep", at(0, 9, 44)) +
			" and " + linkTo("ops", at(-15, 13, 31)) + " and " + linkTo("ops", at(0, 8, 2)),
			reactions: map[string][]string{"ada": {"👍"}}},
		genRec(7, "ada", "Ada", "thanks"),
	}
	for _, o := range []struct {
		name string
		o    Options
	}{{"unicode", Options{}}, {"ascii", Options{ASCII: true}}, {"nocolor", Options{NoColor: true}}} {
		for _, w := range []int{44, 100} {
			for _, sel := range []bool{false, true} {
				name := fmt.Sprintf("%s%d", o.name, w)
				if sel {
					name += "-select"
				}
				t.Run(name, func(t *testing.T) {
					m, _ := quoteShell(o.o, w, 30, recs)
					tell(m, 0, errMsg, depMsg, daveMsg)
					if sel {
						feed(m, dark())
						keys(m, "esc", "k", "k")
					}
					checkGrid(t, m, w, 30)
					golden.RequireEqual(t, screen(m))
				})
			}
		}
	}
}

// C2 (B2): a name that would read as a quote's first row gets the ID.
func TestN86_NameWithAQuoteMark(t *testing.T) {
	for _, tc := range []struct {
		name string
		add  bool
	}{
		{"↗ x", true}, {"↗\ufe0f x", true}, {"↗x", true}, {"↪ x", true}, {"^ x", true}, {"> x", true},
		{"^\u00a0x", true}, {">\u2800x", true}, {"^", true}, {">", true}, {" ^ ", true},
		{"^_^", false}, {">x", false}, {"⬈ x", false}, {"a ↗ b", false},
	} {
		checkNameWithID(t, tc.name, tc.add)
	}
}

// docs/DESIGN.md §4.3 (M4.4a3, B8): a name that could pass for a name with
// its ID, or with the look-alike mark, gets the ID too, but not one that is
// the user's own ID.
func TestN86_NameThatHoldsAnID(t *testing.T) {
	for _, tc := range []struct {
		name string
		add  bool
	}{
		{"alice (@alice)", true}, {"alice [≈]", true}, {"alice [~=]", true}, {"@alice", true},
		{"alice @alice", true}, {"alice|@alice", true}, {"alice (@\u0301alice)", true},
		{"alice (\uff20alice)", true}, {"alice (\ufe6balice)", true}, {"\uff20alice", true},
		{"alice (\u200d@alice)", true}, {"alice\u3164@alice)", false}, {"alice \u3164@alice)", true},
		{"alice [\uff5e\uff1d]", true}, {"alice [~\u200d=]", true},
		{"alice", false}, {"a@lice", false}, {"7@lice", false}, {"é@x", false}, {"e\u0301@x", false},
		{"漢@x", false}, {"a\uff20lice", false}, {"alice (alice)", false}, {"a ~ b = c", false},
	} {
		checkNameWithID(t, tc.name, tc.add)
	}
	for _, id := range []string{"a:@b", "x~=y", "x≈"} {
		for _, name := range []string{"", id} {
			if n, _, add := shownAuthor(&proto.User{UserID: id, Name: proto.Some(name)}, true); add || n.String() != id {
				t.Errorf("%q of %q: %q, add %v", name, id, n, add)
			}
		}
	}
	// An ID that is drawn as another name with its ID: U+2800 shows as a
	// space. It is no own ID to leave out, with the name or without one.
	const fake = "alice\u2800(@alice)"
	if !proto.ValidOpaqueID(fake) {
		t.Fatalf("%q is no ID", fake)
	}
	for _, name := range []proto.Opt[string]{{}, proto.Some(""), proto.Some("alice (@alice)"), proto.Some(fake)} {
		u := &proto.User{UserID: fake, Name: name}
		if got, want := authorName(u, false).String(), "alice (@alice) (@alice (@alice))"; got != want {
			t.Errorf("%+v: %q, want %q", name, got, want)
		}
	}
}

// checkNameWithID checks that eve's name is followed by the ID, or is not,
// everywhere that shownAuthor names an author.
func checkNameWithID(t *testing.T, name string, add bool) {
	t.Helper()
	for _, o := range []Options{{}, {ASCII: true}} {
		u := &proto.User{UserID: "eve", Name: proto.Some(name)}
		if _, _, got := shownAuthor(u, false); got != add {
			t.Errorf("%q: add %v", name, got)
			continue
		}
		want := sanitize.Name(name, "eve").String() + " (@eve)"
		// A header, a reply's quote, the view overlay, the message's menu,
		// a link's quote and /invite.
		m, _ := quoteShell(o, 100, 30, []rec{
			genRec(1, "eve", name, "hi"),
			{id: at(0, 9, 2), from: "ada", name: "Ada", text: "re",
				extra: map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(at(0, 9, 1))}}},
		})
		screens := []string{quotePane(m)}
		keys(m, "esc", "k", "v")
		screens = append(screens, plainScreen(m))
		keys(m, "esc", "enter")
		screens = append(screens, plainScreen(m))
		want3 := []int{2, 1, 3}
		q, _ := quoteShell(o, 100, 30, []rec{genRec(1, "ada", "Ada", "see "+linkTo("ops", at(0, 8, 2)))}, chat(rrow("general", "General"), rrow("ops", "ops")))
		tell(q, 0, qm("ops", at(0, 8, 2), "eve", name, "x"))
		screens, want3 = append(screens, quotePane(q)), append(want3, 1)
		for k, s := range screens {
			if got := strings.Count(s, want); add && got < want3[k] || !add && got != 0 {
				t.Errorf("%q %+v screen %d: %d times:\n%s", name, o, k, got, s)
			}
		}
		p, rec, _ := peopleShell(client.Person{UserID: "eve", Name: name})
		p.opts.ASCII = o.ASCII
		runYes(p, "/invite @eve")
		if said := noteText(p); strings.Contains(said, want) != add {
			t.Errorf("%q: /invite says %q (writes %v)", name, said, rec.rec)
		}
	}
}

// quotedOSC8 is a terminal link to the address in TestLinkQuoteIsNoLink's
// quote, whatever its id.
var quotedOSC8 = regexp.MustCompile("\x1b\\]8;[^;]*;https://quoted\\.example")

// C3 (B3, B16): a quote's address is no terminal link, `o` does not list it,
// and a click on either row selects the message, then folds it.
func TestLinkQuoteIsNoLink(t *testing.T) {
	long := strings.Repeat("line\n", 30) + linkTo("ops", at(0, 8, 2))
	m, _ := quoteShell(Options{}, 100, 30, []rec{genRec(1, "ada", "Ada", long)})
	tell(m, 0, qm("ops", at(0, 8, 2), "dave", "Dave", "https://quoted.example/page"))
	// The same address in a message's own text is one: the check sees it.
	own, _ := quoteShell(Options{}, 100, 30, []rec{genRec(1, "ada", "Ada", "https://quoted.example/page")})
	if !quotedOSC8.MatchString(screen(own)) {
		t.Fatalf("no terminal link in a text:\n%q", screen(own))
	}
	out := screen(m)
	if !strings.Contains(out, "quoted.example") || quotedOSC8.MatchString(out) {
		t.Fatalf("no quote, or a terminal link:\n%q", out)
	}
	for _, row := range []string{"quoted.example", "Dave · 08:02"} {
		keys(m, "i")
		tapText(t, m, row)
		if !m.selecting() || m.selItem() == nil || m.selItem().key.id != store.LogID(at(0, 9, 1)) {
			t.Fatalf("%q: the message is not selected", row)
		}
		// The first row's taps unfold the message, the second's fold it.
		was := len(m.unfolded)
		tapText(t, m, row)
		keys(m, "1") // M4.1e2: the menu's first row
		if len(m.unfolded) == was {
			t.Errorf("%q: a second tap does nothing", row)
		}
	}
	links := linksOf(m, m.selItem())
	for _, l := range links {
		if strings.Contains(l, "quoted.example") {
			t.Errorf("o lists %q", l)
		}
	}
	if len(links) == 0 {
		t.Error("o lists nothing")
	}
}

// linksOf is what `o` lists on item it.
func linksOf(m *Shell, it *item) []string {
	var out []string
	rm := m.renderMessage(m.panes[m.cur], it)
	for _, f := range render.Links(rm) {
		out = append(out, f.Text().String())
	}
	return out
}

// C4 (B4): which rows get quotes.
func TestLinkQuoteRows(t *testing.T) {
	link := "see " + linkTo("ops", at(0, 8, 2))
	quoted := func(t *testing.T, m *Shell) int {
		t.Helper()
		tell(m, 0, daveMsg)
		return len(quoteRowsOf(m))
	}
	t.Run("a message", func(t *testing.T) {
		m, _ := quoteShell(Options{}, 100, 30, []rec{genRec(1, "ada", "Ada", link)})
		if n := quoted(t, m); n != 2 {
			t.Errorf("%d rows", n)
		}
	})
	t.Run("a server notice", func(t *testing.T) {
		m, _ := quoteShell(Options{}, 100, 30, nil)
		showRecs(m, genRec(1, "ada", "Ada", "x"))
		feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
			RoomID: "general", From: &proto.User{UserID: "~server"}, Body: &proto.Body{Text: proto.Some(link)}}}})
		if n := quoted(t, m); n != 2 {
			t.Errorf("%d rows:\n%s", n, quotePane(m))
		}
	})
	t.Run("a room open to read", func(t *testing.T) {
		m, _, _ := readingShell(t, Options{}, 100, 30)
		feed(m, labRecs(linkTo("ops", at(0, 8, 2))))
		tell(m, 0, daveMsg)
		if n := len(quoteRowsOf(m)); n != 2 || m.cur.id != "lab" {
			t.Errorf("%d rows in %v:\n%s", n, m.cur, quotePane(m))
		}
	})
	t.Run("a deleted message", func(t *testing.T) {
		m, _ := quoteShell(Options{}, 100, 30, []rec{{id: at(0, 9, 1), from: "ada", name: "Ada",
			extra: map[string]any{"deleted": true}, text: link}})
		if n := quoted(t, m); n != 0 {
			t.Errorf("%d rows", n)
		}
	})
	t.Run("the outbox, a command and the client's notice", func(t *testing.T) {
		m, named := quoteShell(Options{}, 100, 30, []rec{genRec(1, "ada", "Ada", "x")})
		post := func(st client.EntryState) client.OutboxEntry {
			return client.OutboxEntry{Key: uint64(st) + 1, Method: proto.MethodMessage, Room: "general", State: st,
				Post: client.Post{RoomID: "general", Text: link}}
		}
		for _, st := range []client.EntryState{client.Queued, client.Failed, client.Sending, client.Unconfirmed} {
			feed(m, serverMsg{0, client.OutboxChanged{Entries: []client.OutboxEntry{post(st)}}})
			if n := quoted(t, m); n != 0 || len(named[0]) != 0 {
				t.Errorf("state %v: %d rows, named %v\n%s", st, n, named[0], quotePane(m))
			}
			if !strings.Contains(quotePane(m), "Message in") {
				t.Errorf("state %v: no label:\n%s", st, quotePane(m))
			}
		}
		p := m.panes[m.cur]
		p.own = append(p.own, ownNote{key: itemKey{store.LogID(at(0, 9, 30)), 1, 0}, at: paneNow, text: link})
		p.echoes = append(p.echoes, echoNote{key: itemKey{store.LogID(at(0, 9, 31)), 2, 0}, at: paneNow, text: "/say " + link})
		p.sent = append(p.sent, sentNote{key: itemKey{store.LogID(at(0, 9, 32)), 3, 0}, id: store.LogID(at(0, 9, 32)), at: paneNow, room: "general", text: link})
		cmd := command(9, "/say "+link, client.Queued)
		feed(m, serverMsg{0, client.OutboxChanged{Entries: []client.OutboxEntry{cmd}}})
		p.dirty, m.lay = true, nil
		feed(m, tea.FocusMsg{})
		if n := quoted(t, m); n != 0 || len(named[0]) != 0 {
			t.Errorf("own notice, echo, sent and command: %d rows, named %v", n, named[0])
		}
		// Each of the four is there, with its link: a label in the sent row,
		// the address in the others.
		var own, echo, sent, waiting bool
		for _, it := range m.items() {
			own, echo = own || it.own, echo || it.echo != nil
			sent = sent || it.out != nil && it.out.sent
			waiting = waiting || it.out != nil && isCommandEntry(it.out.e)
		}
		got := quotePane(m)
		if !own || !echo || !sent || !waiting || strings.Count(got, "Message in #ops") != 1 || strings.Count(got, "link.apron.chat") != 3 {
			t.Errorf("own %v, echo %v, sent %v, command %v:\n%s", own, echo, sent, waiting, got)
		}
	})
}

// C6 (B6): a message of the pane's own room, on screen or not, is quoted.
func TestLinkQuoteOwnRoom(t *testing.T) {
	for _, id := range []int64{at(0, 9, 1), at(0, 8, 2)} {
		m, named := quoteShell(Options{}, 100, 30, []rec{
			genRec(1, "bob", "Bob", "the first"),
			genRec(2, "ada", "Ada", "as in "+linkTo("general", id)),
		})
		if want := []client.QuoteRef{{Room: "general", ID: store.LogID(id)}}; !slices.Equal(named[0], want) {
			t.Fatalf("named %v, want %v", named[0], want)
		}
		tell(m, 0, qm("general", id, "bob", "Bob", "the first"))
		want := []string{"↗ #General · Bob · " + time.UnixMilli(id).UTC().Format("15:04"), "  the first"}
		if got := quoteRowsOf(m); !slices.Equal(got, want) {
			t.Errorf("rows %q, want %q", got, want)
		}
	}
}

// C5 (B5): which links count.
func TestLinkQuoteWhichLinks(t *testing.T) {
	const id = 1724803200042
	l := func(n int) string { return linkTo("ops", int64(id+n)) }
	for _, tc := range []struct {
		name, text string
		md         bool
		want       []int
	}{
		{"twice the same", l(1) + " " + l(1), false, []int{1}},
		{"written two ways", l(1) + " <apron:?room=ops&message=1724803200043>", true, []int{1}},
		{"a room link between", l(1) + " https://link.apron.chat/#room=ops " + l(2), false, []int{1, 2}},
		{"one in code", "`" + l(1) + "` " + l(2), true, []int{2}},
		{"one with a token", l(1) + "&token=x " + l(2), false, []int{2}},
		{"one to a room not joined", linkTo("nope", id+1) + " " + l(2), false, []int{2}},
		{"four, the first not held", l(1) + " " + l(2) + " " + l(3) + " " + l(4), false, []int{1, 2, 3}},
		{"one that is no message_id first", "https://link.apron.chat/#room=ops&message=x " + l(1) + " " + l(2) + " " + l(3), false, []int{1, 2}},
		{"in a folded line", strings.Repeat("a\n", 40) + l(1), false, []int{1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := genRec(1, "ada", "Ada", tc.text)
			r.markdown = tc.md
			_, named := quoteShell(Options{}, 120, 60, []rec{r})
			var want []client.QuoteRef
			for _, n := range tc.want {
				want = append(want, client.QuoteRef{Room: "ops", ID: store.LogID(id + n)})
			}
			if !slices.Equal(named[0], want) {
				t.Errorf("named %v, want %v", named[0], want)
			}
		})
	}
	// The reply quote's link does not count, and a fourth is not quoted
	// when the first is not held.
	m, named := quoteShell(Options{}, 120, 60, []rec{
		genRec(1, "ada", "Ada", l(9)),
		{id: at(0, 9, 2), from: "bob", name: "Bob", text: l(1) + " " + l(2) + " " + l(3) + " " + l(4),
			extra: map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(at(0, 9, 1))}}},
	})
	if len(named[0]) != 4 { // 9 of the first message, 1 to 3 of the reply
		t.Errorf("named %v", named[0])
	}
	var q []client.QuotedMessage
	for _, n := range []int{2, 3, 4} {
		q = append(q, qm("ops", int64(id+n), "dave", "Dave", fmt.Sprintf("number %d", n)))
	}
	tell(m, 0, q...)
	got := strings.Join(quoteRowsOf(m), "\n")
	if strings.Count(got, "↗ ") != 2 || !strings.Contains(got, "number 2") || !strings.Contains(got, "number 3") || strings.Contains(got, "number 4") {
		t.Errorf("quotes:\n%s", got)
	}
}

// C7 (B7): the quote's rows don't count for the fold.
func TestLinkQuoteFold(t *testing.T) {
	text := func(n int) string { return strings.Repeat("a line\n", n-1) + linkTo("ops", at(0, 8, 2)) }
	for _, n := range []int{30, 31} {
		m, _ := quoteShell(Options{}, 100, 80, []rec{genRec(1, "ada", "Ada", text(n))})
		tell(m, 0, daveMsg)
		got := quotePane(m)
		if folded := strings.Contains(got, "more lines"); folded != (n > 30) {
			t.Fatalf("%d lines: folded %v", n, folded)
		}
		rows := strings.Split(got, "\n")
		i := slices.IndexFunc(rows, func(s string) bool { return strings.HasPrefix(s, "↗ #ops") })
		if i < 1 {
			t.Fatalf("%d lines: no quote:\n%s", n, got)
		}
		if n > 30 && !strings.Contains(rows[i-1], "more lines") {
			t.Errorf("the quote is not under the more lines row: %q", rows[i-1])
		}
		if n <= 30 && !strings.Contains(rows[i-1], "Message in") {
			t.Errorf("the quote is not under the text: %q", rows[i-1])
		}
		if n > 30 {
			golden.RequireEqual(t, screen(m))
			keys(m, "esc")
			before := screen(m)
			keys(m, "enter", "1")
			rows = strings.Split(quotePane(m), "\n")
			i = slices.IndexFunc(rows, func(s string) bool { return strings.HasPrefix(s, "↗ #ops") })
			if i < 1 || !strings.Contains(rows[i-1], "Message in") {
				t.Errorf("unfolded: the quote is not under the text:\n%s", quotePane(m))
			}
			keys(m, "enter", "1")
			if screen(m) != before {
				t.Errorf("folded again:\n%s\nwant\n%s", plainScreen(m), ansi.Strip(before))
			}
		}
	}
}

// C8 (B9): the time.
func TestLinkQuoteTime(t *testing.T) {
	m, _ := quoteShell(Options{}, 100, 30, []rec{genRec(1, "ada", "Ada", "see "+linkTo("ops", at(0, 8, 2)))})
	for _, tc := range []struct {
		name string
		id   int64
		want string
	}{
		{"today", at(0, 8, 2), "08:02"},
		{"yesterday", at(-1, 13, 31), "Thu Dec 3 13:31"},
		{"another year", at(-400, 13, 31), "Thu Oct 30 2025 13:31"},
	} {
		if got := quoteTime(time.UnixMilli(tc.id), paneNow, time.UTC); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	q := daveMsg
	q.Msg.Log += 5 // edited: the time stays that of the message
	tell(m, 0, q)
	if got := quotePane(m); !strings.Contains(got, "Dave · 08:02") {
		t.Fatalf("edited:\n%s", got)
	}
	m.now = func() time.Time { return paneNow.Add(24 * time.Hour) }
	feed(m, tea.FocusMsg{})
	if got := quotePane(m); !strings.Contains(got, "Dave · Fri Dec 4 08:02") {
		t.Errorf("past midnight:\n%s", got)
	}
}

// C9 (B10): the first row at widths.
func TestLinkQuoteHead(t *testing.T) {
	g := unicodeShell
	long := labelPart{own: "#platform-engineering-w…"}
	thread := labelPart{under: "#operations-weekly", own: "Friday's deploy rollback"}
	id := labelPart{own: "#ops", id: " (r_42)"}
	who := sanitize.Line("Bartholomew Winterbottom")
	for _, tc := range []struct {
		room     labelPart
		who      sanitize.Safe
		id, at   string
		w        int
		want     string
		contains []string
	}{
		{thread, sanitize.Line("Bob"), "", "13:31", 98, "#operations-weekly › Friday's deploy rollback · Bob · 13:31", nil},
		// The thread's room goes first.
		{thread, sanitize.Line("Bob"), "", "13:31", 42, "Friday's deploy rollback · Bob · 13:31", nil},
		// Then the thread's name is cut, down to 8 cells, then the
		// author's, down to 6.
		{thread, who, "", "13:31", 42, "Friday'… · Bartholomew Winterbott… · 13:31", nil},
		{long, who, "", "13:31", 28, "#platfo… · Bartholo… · 13:31", nil},
		{long, who, "", "13:31", 25, "#platfo… · Barth… · 13:31", nil},
		{long, who, "", "Fri Dec 19 2025 13:31", 41, "#platfo… · Barth… · Fri Dec 19 2025 13:31", nil},
		{long, who, "", "Fri Dec 19 2025 13:31", 40, "#platfo… · Barth… · Fri Dec 19 2025 13:…", nil},
		{id, sanitize.Line("Bob"), "", "13:31", 98, "#ops (r_42) · Bob · 13:31", nil},
		{long, who, "01234567-89ab-cdef-0123-456789abcdef", "13:31", 45, "", []string{"#platfo… · Barth… (@0123", ") · 13:31"}},
		{long, who, "01234567-89ab-cdef-0123-456789abcdef", "13:31", 99, "#platform-engineering-w… · Bartholomew Winterbottom (@01234567-89ab-cdef-0123-456789abcdef) · 13:31", nil},
		// The author's ID goes down to one cell and …, the room's stays
		// whole, and the time is cut before it.
		{id, who, "01234567-89ab-cdef-0123-456789abcdef", "13:31", 34, "#ops (r_42) · Barth… (@0…) · 13:31", nil},
		{id, who, "01234567-89ab-cdef-0123-456789abcdef", "13:31", 32, "#ops (r_42) · Barth… (@0…) · 13…", nil},
	} {
		got := quoteHeadFit(tc.room, tc.who, tc.id, tc.at, tc.w, g).String()
		if tc.want != "" && got != tc.want {
			t.Errorf("w %d: %q, want %q", tc.w, got, tc.want)
		}
		for _, c := range tc.contains {
			if !strings.Contains(got, c) {
				t.Errorf("w %d: %q, without %q", tc.w, got, c)
			}
		}
	}
	for w := 28; w <= 98; w++ {
		for _, part := range []labelPart{long, thread, id} {
			for _, uid := range []string{"", "01234567-89ab-cdef-0123-456789abcdef"} {
				got := quoteHeadFit(part, who, uid, "Fri Dec 19 2025 13:31", w, g).String()
				if n := sanitize.StringWidth(got); n > w {
					t.Errorf("w %d: %d cells: %q", w, n, got)
				}
				if w >= 43 && uid == "" && part.id == "" && !strings.HasSuffix(got, "13:31") {
					t.Errorf("w %d: the time is cut: %q", w, got)
				}
			}
		}
	}
	// The pane's own rows: no row is wider than the pane.
	for w := 30; w <= 100; w += 7 {
		m, _ := quoteShell(Options{}, w, 30, []rec{genRec(1, "ada", "Ada", "see "+linkTo("dep", at(-400, 9, 44)))})
		q := qm("dep", at(-400, 9, 44), "01234567-89ab-cdef-0123-456789abcdef", "~Bartholomew Winterbottom", "x")
		tell(m, 0, q)
		checkGrid(t, m, w, 30)
		if len(quoteRowsOf(m)) != 2 {
			t.Errorf("w %d:\n%s", w, quotePane(m))
		}
	}
}

// C9 (B10, B18): what a name or a title holds can't read as another part of
// the first row, and a name that the row cuts says whose it is.
func TestN86_QuoteHeadParts(t *testing.T) {
	const uuid = "01234567-89ab-cdef-0123-456789abcdef"
	n25 := strings.Repeat("n", 25)
	for _, tc := range []struct {
		name               string
		uid, who           string
		title, room        string // of the room linked to; room "dep" is a thread
		under              string // of the thread's room
		want, ascii, wants string // wants: also in it, at 44 columns
	}{
		{"a name", "mallory", "Lars · 23:10", "ops", "ops", "", "#ops · Lars · 23:10 (@mallory) · 08:02", "#ops - Lars · 23:10 - 08:02", ""},
		{"a name, ASCII", "mallory", "Lars - 23:10", "ops", "ops", "", "#ops · Lars - 23:10 · 08:02", "#ops - Lars - 23:10 (@mallory) - 08:02", ""},
		{"at a name's end", "mallory", "Lars ·", "ops", "ops", "", "#ops · Lars · (@mallory) · 08:02", "#ops - Lars · - 08:02", ""},
		{"at a name's start", "mallory", "· Lars", "ops", "ops", "", "#ops · · Lars (@mallory) · 08:02", "#ops - · Lars - 08:02", ""},
		{"a name of the mark alone", "mallory", "·", "ops", "ops", "", "#ops · · (@mallory) · 08:02", "#ops - · - 08:02", ""},
		{"no blanks", "mallory", "Lars·23:10", "ops", "ops", "", "#ops · Lars·23:10 · 08:02", "", ""},
		{"another dot", "mallory", "Lars • 23:10", "ops", "ops", "", "#ops · Lars • 23:10 · 08:02", "", ""},
		{"a padded blank", "mallory", "Lars\u00a0·\u280023:10", "ops", "ops", "", "#ops · Lars · 23:10 (@mallory) · 08:02", "", ""},
		{"their own ID", "a · b", "a · b", "ops", "ops", "", "#ops · a · b · 08:02", "", ""},
		{"no name", "a · b", "", "ops", "ops", "", "#ops · a · b · 08:02", "", ""},
		{"a system identity", "~a · b", "Lars", "ops", "ops", "", "#ops · ~a · b · 08:02", "", ""},
		{"24 cells", "mallory", n25[1:], "ops", "ops", "", "#ops · " + n25[1:] + " · 08:02", "", ""},
		{"25 cells", "mallory", n25, "ops", "ops", "", "#ops · " + n25[2:] + "… (@mallory) · 08:02", "#ops - " + n25[4:] + "... (@mallory) - 08:02", ""},
		{"25 cells, wide", "mallory", strings.Repeat("漢", 12) + "n", "ops", "ops", "", "#ops · " + strings.Repeat("漢", 11) + "… (@mallory) · 08:02", "", ""},
		{"no name, a UUID", uuid, "", "ops", "ops", "", "#ops · " + uuid[:23] + "… · 08:02", "", ""},
		{"a title", "bob", "Bob", "general · Lars", "ops", "", "#general · Lars (ops) · Bob · 08:02", "#general · Lars - Bob - 08:02", ""},
		{"a title, ASCII", "bob", "Bob", "general - Lars", "ops", "", "#general - Lars · Bob · 08:02", "#general - Lars (ops) - Bob - 08:02", ""},
		{"at a title's end", "bob", "Bob", "general ·", "ops", "", "#general · (ops) · Bob · 08:02", "", ""},
		{"a thread's title", "bob", "Bob", "x · Lars", "dep", "ops", "#ops › x · Lars (dep) · Bob · 08:02", "", ""},
		{"at a thread's start", "bob", "Bob", "· Lars", "dep", "ops", "#ops › · Lars (dep) · Bob · 08:02", "", ""},
		// Dropped for width, the thread's room leaves the thread's ID.
		{"a thread's room", "bob", "Bob", "deploy", "dep", "operations · Lars · x", "#operations · Lars · x › deploy (dep) · Bob · 08:02", "", "deploy (dep) · Bob · 08:02"},
	} {
		for _, ascii := range []bool{false, true} {
			want := tc.want
			if ascii {
				want = tc.ascii
			}
			if want == "" {
				continue
			}
			rows := []client.RoomRow{rrow("general", "General"), rrow("ops", tc.title)}
			if tc.room == "dep" {
				rows = []client.RoomRow{rrow("general", "General"), rrow("ops", tc.under), trow("dep", tc.title, "ops")}
			}
			head := func(w int) string {
				m, _ := quoteShell(Options{ASCII: ascii}, w, 30, []rec{genRec(1, "ada", "Ada", "see "+linkTo(tc.room, at(0, 8, 2)))}, chat(rows...))
				tell(m, 0, qm(tc.room, at(0, 8, 2), tc.uid, tc.who, "x"))
				got := quoteRowsOf(m)
				if len(got) == 0 {
					t.Fatalf("%s: no quote:\n%s", tc.name, quotePane(m))
				}
				return got[0]
			}
			if got := head(120); got[strings.Index(got, " ")+1:] != want {
				t.Errorf("%s, ascii %v: %q, want %q", tc.name, ascii, got, want)
			}
			if !ascii && tc.wants != "" {
				if got := head(44); got != "↗ "+tc.wants {
					t.Errorf("%s at 44: %q, want %q", tc.name, got, tc.wants)
				}
			}
		}
	}
	// Only in this row: a header and a label stay as they are.
	m, _ := quoteShell(Options{}, 100, 30, []rec{genRec(1, "mallory", "Lars · 23:10", "see "+linkTo("ops", at(0, 8, 2)))},
		chat(rrow("general", "General"), rrow("ops", "general · Lars")))
	tell(m, 0, daveMsg)
	if got := quotePane(m); !strings.Contains(got, "Lars · 23:10  09:01") || !strings.Contains(got, "↗ Message in #general · Lars\n") {
		t.Errorf("a header or a label changed:\n%s", got)
	}
}

// B2, docs/DESIGN.md §4.3: a header too wide for the pane loses the end of
// the name, then the time, before the ID that says whose it is.
func TestN86_NarrowHeaderKeepsID(t *testing.T) {
	const uuid = "01234567-89ab-cdef-0123-456789abcdef"
	fake := "↗ #operations · Barbara · Sat Dec 19 13:31"
	for _, tc := range []struct {
		w              int
		uid, name      string
		want           string
		ascii, twinned bool
	}{
		{44, "mallory", fake, "↗ #operations · Barbara ·… (@mallory)  09:01", false, false},
		{30, "mallory", fake, "↗ #operatio… (@mallory)  09:01", false, false},
		{44, uuid, fake, "↗ #op… (@01234567-89ab-cdef-0123-456789abc…)", false, false},
		{30, uuid, fake, "↗ #op… (@01234567-89ab-cdef-…)", false, false},
		// The time gone, the name gets its room.
		{50, uuid, fake, "↗ #operat… (@" + uuid + ")", false, false},
		{44, "mallory", "^ " + fake[len("↗ "):], "^ #operations · Barbara... (@mallory)  09:01", true, false},
		{30, "mallory", "Bartholomew Winterbottom", "Bartholomew… (@mallory)  09:01", false, true},
		{30, "mallory", "漢字漢字漢字漢字", "漢字漢字漢… (@mallory)  09:01", false, true},
		// As before: one that fits, and one with no ID.
		{44, "mallory", "Bartholomew", "Bartholomew (@mallory)  09:01", false, true},
		{30, "mallory", "Bartholomew Winterbottom", "Bartholomew Winterbottom  09:…", false, false},
	} {
		recs := []rec{genRec(1, tc.uid, tc.name, "hi")}
		if tc.twinned {
			recs = append(recs, genRec(2, "other", tc.name, "ho"))
		}
		m, _ := quoteShell(Options{ASCII: tc.ascii}, tc.w, 30, recs)
		checkGrid(t, m, tc.w, 30)
		if got := quotePane(m); !strings.Contains("\n"+got+"\n", "\n"+tc.want+"\n") {
			t.Errorf("w %d, %s: no %q:\n%s", tc.w, tc.uid, tc.want, got)
		}
	}
	// A notice's header is cut at its end, its own words kept: its sender's
	// name takes no place among them. One who poses as apron-tui is named after
	// `notice`.
	for _, tc := range []struct {
		w               int
		uid, name, want string
	}{
		{30, "~" + uuid, "Bob", "~01234567-89ab-cdef-0123-4567…"},
		{30, "ａｐｒｏｎ－ｔｕｉ", "Bob", "notice (@ａｐｒｏｎ－ｔｕｉ)"},
		{30, "maintenance-announcements", "Bob", "maintenance-announcements  09…"},
	} {
		m, _ := quoteShell(Options{}, tc.w, 30, []rec{genRec(1, "ada", "Ada", "x")})
		feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{RoomID: "general",
			From: &proto.User{UserID: tc.uid, Name: proto.Some(tc.name)}, Body: &proto.Body{Text: proto.Some("restart")}}}})
		checkGrid(t, m, tc.w, 30)
		if got := quotePane(m); !strings.Contains("\n"+got+"\n", "\n"+tc.want+"\n") {
			t.Errorf("w %d, a notice from %s: no %q:\n%s", tc.w, tc.uid, tc.want, got)
		}
	}
	// Your own rows that wait are named by the same rule.
	m, _ := outShell(Options{}, 30, 30)
	name := "Lars Bartholomew Winterbottom"
	feed(m, twinView(m, map[string]string{"lars": name, "lars2": name},
		rec{id: at(4, 14, 26), from: "lars2", name: "Lars", text: "x"}))
	feed(m, ownPosts())
	sc := plainScreen(m)
	rows := 0
	for _, l := range strings.Split(sc, "\n") {
		rows += b2i(strings.HasPrefix(l, "Lars Bartholomew Wint… (@lars)"))
	}
	if rows != 2 {
		t.Errorf("%d of your two rows show your ID:\n%s", rows, sc)
	}
}

// B10: the row's work does not grow with the cells it has to lose, and a
// layout draws each first row once.
func TestLinkQuoteHeadWork(t *testing.T) {
	room := labelPart{under: "#operations-weekly", own: "Friday's deploy rollback", id: " (r_42)"}
	who := sanitize.Line("Bartholomew Winterbottom")
	allocs := func(w int) float64 {
		return testing.AllocsPerRun(20, func() {
			quoteHeadFit(room, who, "01234567-89ab-cdef-0123-456789abcdef", "Fri Dec 19 2025 13:31", w, unicodeShell)
		})
	}
	wide := allocs(200)
	for _, w := range []int{100, 70, 50, 30, 10} {
		if n := allocs(w); n > 4*wide+40 {
			t.Errorf("w %d: %.0f allocations, %.0f with room for all", w, n, wide)
		}
	}
	m, _ := quoteShell(Options{}, 100, 30, []rec{
		genRec(1, "ada", "Ada", linkTo("ops", at(0, 8, 2))+" "+linkTo("dep", at(0, 9, 44))),
		genRec(2, "bob", "Bob", linkTo("ops", at(0, 8, 2))),
	})
	tell(m, 0, daveMsg, depMsg)
	screen(m)
	p := m.layoutPane()
	w, n := m.paneSize()
	newDay, head := m.groups(p)
	before := m.quoteHeads
	for k := range p.items {
		m.itemRows(p, w, k, newDay, head)
	}
	if m.quoteHeads != before {
		t.Errorf("counting rows drew %d first rows", m.quoteHeads-before)
	}
	m.lay = nil
	m.viewLayout(w, n)
	if got := m.quoteHeads - before; got != 3 {
		t.Errorf("a layout of three quotes drew %d first rows", got)
	}
}

// C10 (B11): the second row.
func TestLinkQuoteSecondRow(t *testing.T) {
	embed := func(kind, title string) map[string]any { return map[string]any{"kind": kind, "title": title} }
	body := func(text string, embeds ...map[string]any) map[string]any {
		b := map[string]any{"text": text, "format": "markdown"}
		if len(embeds) > 0 {
			b["embeds"] = embeds
		}
		return b
	}
	for _, tc := range []struct {
		name string
		body map[string]any
		want string // "" for no second row
	}{
		{"more lines", body("first\nsecond"), "first…"},
		{"markdown", body("\n\n**bold** and `code`"), "bold and `code`"},
		{"a mention and a room id", body("@ada see #ops"), "@ada see #ops"},
		{"a label for the pane's server", body("<apron:?room=ops>"), "↗ #ops"},
		{"a label of another server", body("<" + toNorth + "ops>"), "↗ #ops on North Club"},
		{"no quote in a quote", body("<apron:?room=ops&message=5>"), "↗ Message in #ops"},
		{"over 1,024 bytes a link keeps its address", body("<apron:?room=ops> " + strings.Repeat("y", 1100)), "apron:?room=ops yyyy"},
		{"a file", body("", embed("upload", "error-rates.png")), "[upload: error-rates.png]"},
		{"two embeds", body("", embed("upload", "a.png"), embed("image", "b")), "[upload: a.png] [image: b]"},
		{"nothing", body(""), ""},
		{"blank past 1,024 bytes", body(strings.Repeat("\n", 1024) + "late"), "…"},
		{"blank past 1,024 bytes, a file", body(strings.Repeat("\n", 1024)+"late", embed("upload", "a.png")), "…"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := quoteShell(Options{}, 100, 30, []rec{genRec(1, "ada", "Ada", "see "+linkTo("ops", at(0, 8, 2)))}, chat(), north())
			tell(m, 0, qmBody("ops", at(0, 8, 2), "dave", "Dave", tc.body))
			got := quoteRowsOf(m)
			if tc.want == "" {
				if len(got) != 1 {
					t.Errorf("rows %q", got)
				}
				return
			}
			if len(got) != 2 || !strings.HasPrefix(got[1], "  "+tc.want) {
				t.Errorf("rows %q, want %q", got, tc.want)
			}
			if strings.Contains(quotePane(m), "↗ Dave") {
				t.Error("a quote of the quote")
			}
		})
	}
}

// C11 (B12, B17): the authors.
func TestN86_QuotedAuthorsToldApart(t *testing.T) {
	near := "see " + linkTo("ops", at(0, 8, 2))
	far := "see " + "https://link.apron.chat/#server=wss://north.example/&room=ops&message=" + fmt.Sprint(at(0, 8, 2))
	bob := func(from, name string) client.QuotedMessage { return qm("ops", at(0, 8, 2), from, name, "x") }
	rows := func(m *Shell) string { return quotePane(m) }

	// Two people of one name on the pane's server: both get their ID,
	// headers too.
	m, _ := quoteShell(Options{}, 100, 30, []rec{genRec(1, "bob", "Bob", near)})
	tell(m, 0, bob("bob2", "Bob"))
	if got := rows(m); !strings.Contains(got, "Bob (@bob)") || !strings.Contains(got, "Bob (@bob2)") {
		t.Errorf("near:\n%s", got)
	}
	// One from another server is compared only with that server's.
	m, _ = quoteShell(Options{}, 100, 30, []rec{genRec(1, "bob", "Bob", far)}, chat(), north())
	tell(m, 1, bob("bob2", "Bob"))
	if got := rows(m); strings.Contains(got, "Bob (@") {
		t.Errorf("one far:\n%s", got)
	}
	// Two from another server: both get it, the header of the pane none.
	m, _ = quoteShell(Options{}, 100, 30, []rec{genRec(1, "bob", "Bob",
		far+" and https://link.apron.chat/#server=wss://north.example/&room=ops&message="+fmt.Sprint(at(0, 8, 3)))}, chat(), north())
	second := qm("ops", at(0, 8, 3), "bob3", "Bob", "y")
	tell(m, 1, bob("bob2", "Bob"), second)
	got := rows(m)
	if !strings.Contains(got, "Bob (@bob2)") || !strings.Contains(got, "Bob (@bob3)") || strings.Contains(got, "Bob (@bob)") {
		t.Errorf("two far:\n%s", got)
	}

	// A kept name before the message's, and an earlier user_id is the same
	// account.
	m, _ = quoteShell(Options{}, 100, 30, []rec{genRec(1, "bob", "Bob", near)})
	q := bob("bob_old", "Bob")
	q.Named, q.Name, q.Newest = true, "Bob", "bob"
	tell(m, 0, q)
	if got := rows(m); strings.Contains(got, "(@bob") {
		t.Errorf("earlier id:\n%s", got)
	}
	q.Name = "Robert"
	tell(m, 0, q)
	if got := rows(m); !strings.Contains(got, "· Robert ·") {
		t.Errorf("a rename:\n%s", got)
	}

	// The header stays the same as the quote scrolls away.
	recs := []rec{genRec(1, "ada", "Ada", near)}
	for i := 2; i < 60; i++ {
		recs = append(recs, genRec(i, "bob", "Bob", "line"))
	}
	m, named := quoteShell(Options{}, 100, 30, recs)
	keys(m, "esc", "g")
	tell(m, 0, bob("bob2", "Bob"))
	keys(m, "G")
	if len(named[0]) != 0 {
		t.Fatalf("still named %v", named[0])
	}
	if got := rows(m); !strings.Contains(got, "Bob (@bob)") {
		t.Errorf("scrolled away:\n%s", got)
	}

	// Past 500 the oldest goes.
	p := m.panes[m.cur]
	p.authors = nil
	var refs []quoteRef
	for i := range 501 {
		s := &m.servers[0]
		id := store.LogID(1000 + i)
		x := qm("ops", int64(id), fmt.Sprintf("u%d", i), "n", "x")
		if s.quoted == nil {
			s.quoted = map[client.QuoteRef]*quoted{}
		}
		e := &quoted{q: x}
		s.quoted[client.QuoteRef{Room: "ops", ID: id}] = e
		refs = append(refs, quoteRef{0, "ops", id.String()})
	}
	m.noteQuoted(p, refs)
	if len(p.authors) != maxQuotedAuthors || p.authors[0].id != "u1" {
		t.Errorf("%d authors, first %q", len(p.authors), p.authors[0].id)
	}
	// Those of a server go with its quotes.
	m.dropQuotes(0)
	if len(p.authors) != 0 {
		t.Errorf("%d authors left", len(p.authors))
	}
}

// B12: an author who is not a kept user is quoted under the name each message
// has. All of them count, and the same quotes again build nothing.
func TestN86_QuotedAuthorUnderTwoNames(t *testing.T) {
	text := "see " + linkTo("ops", at(0, 8, 2)) + " and " + linkTo("ops", at(0, 8, 3))
	m, _ := quoteShell(Options{}, 100, 30, []rec{genRec(1, "eve", "Bob", text)})
	bob, bobby := qm("ops", at(0, 8, 2), "u7", "Bob", "x"), qm("ops", at(0, 8, 3), "u7", "Bobby", "y")
	tell(m, 0, bob, bobby)
	got := quotePane(m)
	for _, want := range []string{"Bob (@eve)", "· Bob (@u7) ·", "· Bobby ·"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q:\n%s", want, got)
		}
	}
	p := m.panes[m.cur]
	rev, keyed := p.rev, p.keyed
	for range 3 {
		feed(m, tea.FocusMsg{})
		tell(m, 0, bob, bobby)
		screen(m)
	}
	if p.rev != rev || p.keyed != keyed || p.dirty {
		t.Errorf("built %d times more, %d users' keys", p.rev-rev, p.keyed-keyed)
	}
	// A kept name takes the place of the recorded ones.
	bob.Named, bob.Name, bobby.Named, bobby.Name = true, "Rob", true, "Rob"
	tell(m, 0, bob, bobby)
	if got := quotePane(m); strings.Contains(got, "Bob (@eve)") || len(p.authors) != 1 {
		t.Errorf("%d authors after the kept name:\n%s", len(p.authors), got)
	}
}

// docs/DESIGN.md §4.6: the authors a pane remembers have a byte bound, and
// hold nothing of the messages' long names.
func TestLinkQuoteAuthorBytes(t *testing.T) {
	m, _ := quoteShell(Options{}, 100, 30, []rec{genRec(1, "ada", "Ada", "x")})
	p := m.panes[m.cur]
	note := func(i int, uid, name string) {
		id := store.LogID(1000 + i)
		m.servers[0].quoted = map[client.QuoteRef]*quoted{{Room: "ops", ID: id}: {q: client.QuotedMessage{
			Msg: store.Message{ID: id, From: uid, RoomID: "ops"}, Named: true, Name: name}}}
		m.noteQuoted(p, []quoteRef{{0, "ops", id.String()}})
	}
	size := func() (n int) {
		for _, a := range p.authors {
			n += a.size()
		}
		return n
	}
	for i := range 50 {
		note(i, fmt.Sprintf("u%d", i), strings.Repeat("n", 1<<20))
	}
	if n := size(); len(p.authors) != 50 || n > 50<<10 {
		t.Errorf("%d authors of long names take %d bytes", len(p.authors), n)
	}
	for i := range 50 {
		note(i, fmt.Sprintf("%d%s", i, strings.Repeat("u", maxQuotedBytes/10)), "n")
	}
	if n := size(); n > maxQuotedBytes || len(p.authors) == 0 {
		t.Errorf("%d authors of long IDs take %d bytes", len(p.authors), n)
	}
	if last := p.authors[len(p.authors)-1].id; !strings.HasPrefix(last, "49u") {
		t.Errorf("the latest is not kept: %.4q", last)
	}
	// One past the bound alone is not remembered, and takes no one with it.
	kept := slices.Clone(p.authors)
	note(0, strings.Repeat("u", maxQuotedBytes), "n")
	if !slices.Equal(p.authors, kept) {
		t.Errorf("%d authors with one past the bound, %d before", len(p.authors), len(kept))
	}
}

// B12, docs/DESIGN.md §4.6: an author too large to be remembered switches
// off no one's name check: not that of an author beside it, of the pane's
// server or another, nor its own. The authors on screen that fit stay, and
// the same quotes again build nothing.
func TestN86_QuotedAuthorPastTheBound(t *testing.T) {
	north8 := "https://link.apron.chat/#server=wss://north.example/&room=ops&message="
	huge := func(size int) string { return "M" + strings.Repeat("u", size) }
	steady := func(t *testing.T, m *Shell) {
		t.Helper()
		screen(m)
		p := m.panes[m.cur]
		rev, authors := p.rev, slices.Clone(p.authors)
		for range 3 {
			feed(m, tea.FocusMsg{})
			screen(m)
		}
		if p.rev != rev || p.dirty || !slices.Equal(p.authors, authors) {
			t.Errorf("built %d times more", p.rev-rev)
		}
	}
	bob2 := qm("ops", at(0, 8, 2), "bob2", "Bob", "x")

	t.Run("the same server", func(t *testing.T) {
		m, _ := quoteShell(Options{}, 100, 30, []rec{genRec(1, "bob", "Bob",
			linkTo("ops", at(0, 8, 2))+" "+linkTo("ops", at(0, 8, 3)))})
		tell(m, 0, bob2, qm("ops", at(0, 8, 3), huge(maxQuotedBytes), "Mallory", "y"))
		if got := quotePane(m); !strings.Contains(got, "Bob (@bob)") || !strings.Contains(got, "Bob (@bob2)") {
			t.Errorf("the namesakes:\n%s", got)
		}
		steady(t, m)
	})
	t.Run("another server's", func(t *testing.T) {
		m, _ := quoteShell(Options{}, 100, 30, []rec{genRec(1, "bob", "Bob",
			linkTo("ops", at(0, 8, 2))+" "+north8+fmt.Sprint(at(0, 8, 3)))}, chat(), north())
		tell(m, 0, bob2)
		tell(m, 1, qm("ops", at(0, 8, 3), huge(maxQuotedBytes), "Mallory", "y"))
		if got := quotePane(m); !strings.Contains(got, "Bob (@bob)") || !strings.Contains(got, "Bob (@bob2)") {
			t.Errorf("the namesakes:\n%s", got)
		}
		steady(t, m)
	})
	t.Run("its own name", func(t *testing.T) {
		m, _ := quoteShell(Options{}, 100, 30, []rec{genRec(1, "bob", "Bob", linkTo("ops", at(0, 8, 3)))})
		tell(m, 0, qm("ops", at(0, 8, 3), huge(maxQuotedBytes), "Bob", "y"))
		if got := quotePane(m); !strings.Contains(got, "· Bob (@Muuu") {
			t.Errorf("the large one passes for Bob:\n%s", got)
		}
		steady(t, m)
	})
	t.Run("large ones on screen", func(t *testing.T) {
		// Three that fit alone, but with none beside them, not even the small
		// one, which is quoted before them.
		m, _ := quoteShell(Options{}, 100, 30, []rec{
			genRec(1, "bob", "Bob", linkTo("ops", at(0, 8, 2))),
			genRec(2, "ada", "Ada", linkTo("ops", at(0, 8, 3))+" "+linkTo("ops", at(0, 8, 4))+" "+linkTo("ops", at(0, 8, 5))),
		})
		q := []client.QuotedMessage{bob2}
		for i := range 3 {
			// The key of an ID so long is 67 bytes, that of the name 7.
			q = append(q, qm("ops", at(0, 8, 3+i), fmt.Sprint(i)+huge(maxQuotedBytes-77-i), "Mallory", "y"))
		}
		tell(m, 0, q...)
		size := func(q client.QuotedMessage) int {
			ref := quoteRef{srv: 0, room: q.Msg.RoomID, msg: fmt.Sprint(int64(q.Msg.ID))}
			return m.quoteOf(ref).by(0).size()
		}
		for i, large := range q[1:] {
			if free := maxQuotedBytes - size(large); free < 0 || free >= size(bob2) {
				t.Fatalf("large author %d leaves %d bytes, Bob takes %d", i, free, size(bob2))
			}
		}
		if got := quotePane(m); !strings.Contains(got, "Bob (@bob)") || !strings.Contains(got, "Bob (@bob2)") {
			t.Errorf("the namesakes:\n%s", got)
		}
		steady(t, m)
	})
}

// C13 (B13, B17): on another account and on sign-out the quotes go at once; a
// quote scrolled away never shows the old text on the way back.
func TestLinkQuoteDropped(t *testing.T) {
	recs := []rec{genRec(1, "ada", "Ada", "see "+linkTo("ops", at(0, 8, 2)))}
	shown := func(m *Shell) bool { return strings.Contains(quotePane(m), "pager handover") }
	for name, ev := range map[string]client.Event{
		"another identity": client.IdentityChanged{Previous: "lars", You: proto.User{UserID: "other"}},
		"another sign-in":  client.SignedIn{You: proto.User{UserID: "other"}, Previous: "lars"},
		"signed out":       client.StateChanged{State: client.SignedOut},
	} {
		m, named := quoteShell(Options{}, 100, 30, recs)
		tell(m, 0, daveMsg)
		if !shown(m) {
			t.Fatalf("%s: no quote", name)
		}
		var calls [][]client.QuoteRef
		m.nameQuotes = func(_ int, r []client.QuoteRef) { calls = append(calls, r); named[0] = r }
		feed(m, serverMsg{0, ev})
		if _, out := ev.(client.StateChanged); out && strings.Contains(quotePane(m), "Message in #") {
			t.Errorf("%s: a label stays:\n%s", name, quotePane(m))
		}
		if shown(m) || m.servers[0].quoted != nil {
			t.Errorf("%s: the quote stays:\n%s", name, quotePane(m))
		}
		if len(calls) == 0 || calls[0] != nil {
			t.Errorf("%s: the session is told %v", name, calls)
		}
	}
	// A new session is given the names anew, and the old quote is gone until
	// it answers.
	m, named := quoteShell(Options{}, 100, 30, recs)
	tell(m, 0, daveMsg)
	m.forgetJoins(0)
	feed(m, tea.FocusMsg{})
	if shown(m) || len(named[0]) != 1 {
		t.Errorf("replaced: named %v:\n%s", named[0], quotePane(m))
	}
	// Signed out and in again, as the same user or another: named anew, and
	// no old quote before the session's answer.
	for _, who := range []string{"lars", "other"} {
		m, named := quoteShell(Options{}, 100, 30, recs)
		tell(m, 0, daveMsg)
		feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}})
		if len(named[0]) != 0 || shown(m) {
			t.Fatalf("%s: signed out: named %v", who, named[0])
		}
		m.forgetJoins(0) // a new session
		feed(m, serverMsg{0, client.StateChanged{State: client.Live}},
			serverMsg{0, client.SignedIn{You: proto.User{UserID: who}, Previous: "lars"}},
			serverMsg{0, client.RoomList{Listed: true, Rooms: defaultRows()}})
		m.goTo(roomRef{0, "general"})
		showRecs(m, recs...)
		if got := quotePane(m); shown(m) || !strings.Contains(got, "Message in #ops") || len(named[0]) != 1 {
			t.Errorf("%s: signed in: named %v:\n%s", who, named[0], got)
		}
		tell(m, 0, daveMsg)
		if !shown(m) {
			t.Errorf("%s: no quote after the answer:\n%s", who, quotePane(m))
		}
	}
	// Scrolled away, the message changes: named no longer, the old text is
	// not shown on the way back.
	many := slices.Clone(recs)
	for i := 2; i < 60; i++ {
		many = append(many, genRec(i, "bob", "Bob", "line"))
	}
	m, named = quoteShell(Options{}, 100, 30, many)
	keys(m, "esc", "g")
	tell(m, 0, daveMsg)
	if !shown(m) {
		t.Fatalf("no quote at the top:\n%s", quotePane(m))
	}
	keys(m, "G")
	if len(named[0]) != 0 || len(m.servers[0].quoted) != 0 {
		t.Fatalf("named %v, held %d", named[0], len(m.servers[0].quoted))
	}
	tell(m, 0, qm("ops", at(0, 8, 2), "dave", "Dave", "an answer that came late"))
	keys(m, "g")
	if shown(m) || strings.Contains(quotePane(m), "came late") {
		t.Errorf("the old text:\n%s", quotePane(m))
	}
	if len(named[0]) != 1 {
		t.Errorf("not named again: %v", named[0])
	}
}

// C14 (B13, B14): at most three names a message; a message that did not
// change is read and rendered once; its edit renders no body again.
func TestLinkQuoteWork(t *testing.T) {
	var links []string
	for i := range 10 {
		links = append(links, linkTo("ops", at(0, 8, 2)+int64(i)))
	}
	m, named := quoteShell(Options{}, 100, 30, []rec{genRec(1, "ada", "Ada", strings.Join(links, " "))})
	if len(named[0]) != 3 {
		t.Errorf("named %d", len(named[0]))
	}
	tell(m, 0, daveMsg)
	builds, reads, renders := m.messageBuilds, m.quoteReads, m.quoteRenders
	for range 3 {
		tell(m, 0, daveMsg)
		feed(m, tea.FocusMsg{})
		screen(m)
	}
	if m.quoteReads != reads || m.quoteRenders != renders || m.messageBuilds != builds {
		t.Errorf("reads %d, renders %d, bodies %d more", m.quoteReads-reads, m.quoteRenders-renders, m.messageBuilds-builds)
	}
	edited := qm("ops", at(0, 8, 2), "dave", "Dave", "new")
	edited.Msg.Log++
	tell(m, 0, edited)
	screen(m)
	if m.quoteReads != reads+1 || m.messageBuilds != builds {
		t.Errorf("an edit: %d reads, %d bodies more", m.quoteReads-reads, m.messageBuilds-builds)
	}
}

// C15 (B15): the pane holds its place as quotes come and go.
func TestLinkQuotePlace(t *testing.T) {
	recs := []rec{}
	for i := 1; i < 40; i++ {
		text := fmt.Sprintf("line %d", i)
		if i%8 == 3 {
			text += " " + linkTo("ops", at(0, 8, 2))
		}
		recs = append(recs, genRec(i, []string{"ada", "bob"}[i%2], "n", text))
	}
	rowOf := func(m *Shell, s string) int {
		return slices.IndexFunc(strings.Split(quotePane(m), "\n"), func(l string) bool { return strings.Contains(l, s) })
	}
	// At the newest rows they stay.
	m, _ := quoteShell(Options{}, 100, 30, recs)
	at39 := rowOf(m, "line 39")
	tell(m, 0, daveMsg)
	if got := rowOf(m, "line 39"); got != at39 {
		t.Errorf("newest: row %d, was %d", got, at39)
	}
	tell(m, 0)
	if got := rowOf(m, "line 39"); got != at39 {
		t.Errorf("gone: row %d, was %d", got, at39)
	}
	// Scrolled back in selection mode the selected message keeps its row,
	// with the quote above and below it.
	for _, up := range []int{14, 20, 24, 30} {
		m, _ := quoteShell(Options{}, 100, 30, recs)
		keys(m, "esc")
		for range up {
			keys(m, "k")
		}
		sel := fmt.Sprintf("line %d", 39-up)
		was := rowOf(m, sel)
		if was < 0 {
			t.Fatalf("up %d: %q not in view:\n%s", up, sel, quotePane(m))
		}
		tell(m, 0, daveMsg)
		if got := rowOf(m, sel); got != was {
			t.Errorf("up %d, came: row %d, was %d:\n%s", up, got, was, quotePane(m))
		}
		tell(m, 0)
		if got := rowOf(m, sel); got != was {
			t.Errorf("up %d, went: row %d, was %d:\n%s", up, got, was, quotePane(m))
		}
		if m.selItem() == nil || m.selItem().key.id != store.LogID(at(0, 9, 39-up)) {
			t.Errorf("up %d: the selection moved", up)
		}
	}
	// At the newest rows in selection mode, the selected message above, with
	// rows added below it: it stays in view.
	m, _ = quoteShell(Options{}, 100, 30, recs)
	keys(m, "esc", "k", "k", "k", "k", "k", "k", "k", "k", "k", "k")
	tell(m, 0, daveMsg)
	if rowOf(m, "line 29") < 0 {
		t.Errorf("the selected message left the view:\n%s", quotePane(m))
	}
	tell(m, 0)
	if rowOf(m, "line 29") < 0 {
		t.Errorf("gone: the selected message left the view:\n%s", quotePane(m))
	}
	if m.selItem() == nil || m.selItem().key.id != store.LogID(at(0, 9, 29)) {
		t.Error("the selection moved")
	}
	// Held in the input, scrolled back: the top row stays.
	m, _ = quoteShell(Options{}, 100, 30, recs)
	w, n := m.paneSize()
	m.placeAt(w, n, 12)
	feed(m, tea.FocusMsg{})
	if !m.pv.held {
		t.Fatal("not held")
	}
	top := strings.Split(quotePane(m), "\n")[0]
	tell(m, 0, daveMsg)
	if got := strings.Split(quotePane(m), "\n")[0]; got != top {
		t.Errorf("input: top %q, was %q", got, top)
	}
	tell(m, 0)
	if got := strings.Split(quotePane(m), "\n")[0]; got != top {
		t.Errorf("input, gone: top %q, was %q", got, top)
	}
}

// C15 (B15): held in the input with a quote's row, or the reactions under
// it, at the top: that row stays as the message's other quotes come and go;
// when its own quote goes, what stood after it takes its place.
func TestLinkQuotePlaceInQuotes(t *testing.T) {
	var recs []rec
	for i := 1; i < 40; i++ {
		r := genRec(i, []string{"ada", "bob"}[i%2], "n", fmt.Sprintf("line %d", i))
		if i == 12 {
			r.text = "three " + linkTo("ops", at(0, 8, 2)) + " " + linkTo("ops", at(0, 8, 3)) + " " + linkTo("dep", at(0, 9, 44))
			r.reactions = map[string][]string{"ada": {"👍"}}
		}
		recs = append(recs, r)
	}
	eve := qm("ops", at(0, 8, 3), "eve", "Eve", "second quote")
	noText := qmBody("ops", at(0, 8, 3), "eve", "Eve", map[string]any{"text": ""})
	noText.Msg.Log++
	all := []client.QuotedMessage{daveMsg, eve, depMsg}
	for _, tc := range []struct {
		name          string
		before, after []client.QuotedMessage
		top, want     string
	}{
		{"the first goes, the second at the top", all, all[1:], "· Eve ·", "· Eve ·"},
		{"the first goes, the second's text at the top", all, all[1:], "second quote", "second quote"},
		{"the first comes, the second at the top", all[1:], all, "· Eve ·", "· Eve ·"},
		{"the first goes, itself at the top", all, all[1:], "· Dave ·", "· Eve ·"},
		{"the first goes, its text at the top", all, all[1:], "pager handover", "· Eve ·"},
		{"the second loses its text, at the top", all, []client.QuotedMessage{daveMsg, noText, depMsg}, "second quote", "· Carol ·"},
		{"the last goes, itself at the top", all, all[:2], "· Carol ·", "👍 1"},
		{"all go, the last at the top", all, nil, "rolled back", "👍 1"},
		{"one goes, the reactions at the top", all, all[1:], "👍 1", "👍 1"},
		{"all come, the reactions at the top", nil, all, "👍 1", "👍 1"},
		{"all go, the message at the top", all, nil, "three ", "three "},
		{"all come, the message at the top", nil, all, "three ", "three "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := quoteShell(Options{}, 100, 30, recs)
			w, n := m.paneSize()
			m.placeAt(w, n, 11)
			feed(m, tea.FocusMsg{}) // the message is laid out: named
			tell(m, 0, tc.before...)
			c := m.viewLayout(w, n)
			top := slices.IndexFunc(c.rows, func(r prow) bool { return strings.Contains(lineText(r.l), tc.top) })
			if top < 0 {
				t.Fatalf("no row %q:\n%s", tc.top, quotePane(m))
			}
			m.setTop(c, top)
			first := func() string { return strings.Split(quotePane(m), "\n")[0] }
			if !m.pv.held || !strings.Contains(first(), tc.top) {
				t.Fatalf("held %v, top %q", m.pv.held, first())
			}
			tell(m, 0, tc.after...)
			if got := first(); !strings.Contains(got, tc.want) {
				t.Errorf("top %q, want %q:\n%s", got, tc.want, quotePane(m))
			}
		})
	}
}

// C16 (B7, B15): itemRows counts the rows layoutItems adds.
func TestLinkQuoteItemRows(t *testing.T) {
	one := linkTo("ops", at(0, 8, 2))
	two := one + " " + linkTo("ops", at(0, 8, 3))
	three := two + " " + linkTo("dep", at(0, 9, 44))
	m, _ := quoteShell(Options{}, 100, 30, []rec{
		genRec(1, "ada", "Ada", "none"),
		genRec(2, "ada", "Ada", one),
		genRec(3, "bob", "Bob", two),
		genRec(4, "bob", "Bob", three),
		genRec(5, "ada", "Ada", strings.Repeat("a\n", 35)+three),
	})
	// The second one has no second row.
	tell(m, 0, daveMsg, qmBody("ops", at(0, 8, 3), "eve", "Eve", map[string]any{"text": ""}), depMsg)
	p := m.layoutPane()
	w, _ := m.paneSize()
	newDay, head := m.groups(p)
	c := m.layoutItems(p, w, 0, len(p.items), newDay, head)
	total := 0
	for k := range p.items {
		total += m.itemRows(p, w, k, newDay, head)
	}
	if total != len(c.rows) {
		t.Errorf("itemRows %d, layout %d", total, len(c.rows))
	}
}

// C17 (B16): `v`, `y`, `o` and the reply bar are as without the quote, and so
// is a reply's quote of a message that has one.
func TestLinkQuoteNowhereElse(t *testing.T) {
	recs := []rec{genRec(1, "ada", "Ada", "see "+linkTo("ops", at(0, 8, 2)))}
	reply := rec{id: at(0, 9, 2), from: "bob", name: "Bob", text: "re",
		extra: map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(at(0, 9, 1))}}}
	var replies [2]string
	for i := range replies {
		m, _ := quoteShell(Options{}, 100, 30, append(slices.Clone(recs), reply))
		if i == 1 {
			tell(m, 0, daveMsg)
			if len(quoteRowsOf(m)) != 2 {
				t.Fatalf("want the one quote, under the first message:\n%s", quotePane(m))
			}
		}
		_, after, ok := strings.Cut(quotePane(m), "Bob  09:02")
		if !ok || !strings.Contains(after, "↪ Ada: see ↗ Message in #ops") {
			t.Fatalf("no reply:\n%s", quotePane(m))
		}
		replies[i] = strings.TrimRight(after, "\n")
	}
	if replies[0] != replies[1] {
		t.Errorf("the reply differs:\n%s\nwith\n%s", replies[0], replies[1])
	}
	screens := func(quoted bool) (out []string) {
		m, _ := quoteShell(Options{}, 100, 30, recs)
		if quoted {
			tell(m, 0, daveMsg)
		}
		keys(m, "esc")
		keys(m, "v")
		out = append(out, plainScreen(m))
		keys(m, "esc")
		cmd := keys(m, "y")
		out = append(out, fmt.Sprint(cmd != nil), noteText(m))
		keys(m, "o")
		out = append(out, plainScreen(m))
		keys(m, "esc", "r")
		out = append(out, strings.Join(strings.Split(plainScreen(m), "\n")[m.bodyHeight():], "\n"))
		return out
	}
	without, with := screens(false), screens(true)
	for i := range without {
		a, b := without[i], with[i]
		if i == 4 || i == 0 {
			if strings.Contains(b, "pager handover") {
				t.Errorf("%d: the quote is shown:\n%s", i, b)
			}
		}
		if a != b {
			t.Errorf("%d differs:\n%s\nwith\n%s", i, a, b)
		}
	}
}

// C18 (S-L9, S-M11, B8): hostile text in every part.
func TestLinkQuoteHostile(t *testing.T) {
	rooms := []client.RoomRow{rrow("general", "General"), rrow("ops", "R"+hostile.All+"END")}
	text := "see " + linkTo("ops", at(0, 8, 2)) + " " + linkTo("ops", at(0, 8, 3)) + " " + linkTo("ops", at(0, 8, 4))
	for _, o := range []Options{{}, {NoColor: true}, {ASCII: true}} {
		shell := func(h string) *Shell {
			m, _ := quoteShell(o, 120, 30, []rec{genRec(1, "ada", "Ada", text)},
				chat(rooms...))
			if h == "" {
				m, _ = quoteShell(o, 120, 30, []rec{genRec(1, "ada", "Ada", text)},
					chat(rrow("general", "General"), rrow("ops", "REND")))
			}
			a := qm("ops", at(0, 8, 2), "u"+h, "n"+h+"MARK1", "MARK2"+h)
			b := qmBody("ops", at(0, 8, 3), "v", "v", map[string]any{"text": "",
				"embeds": []any{map[string]any{"kind": "upload", "title": "f" + h + "MARK3"}}})
			// Named as the quoted v, so its user_id is drawn.
			d := qm("ops", at(0, 8, 4), "w"+h+"MARK4", "v", "MARK5")
			tell(m, 0, a, b, d)
			return m
		}
		m := shell(hostile.All)
		out := screen(m)
		hostile.Check(t, "screen", out, hostile.Styles(screen(shell(""))))
		rows := quoteRowsOf(m)
		if len(rows) != 6 {
			t.Fatalf("%+v: %d quote rows:\n%s", o, len(rows), quotePane(m))
		}
		// Each part is drawn to its end, in its own row.
		for i, want := range []string{"END", "MARK2", "END", "MARK3", "END", "MARK5"} {
			if !strings.Contains(rows[i], want) {
				t.Errorf("%+v: no %s in row %d: %q", o, want, i, rows[i])
			}
		}
		for _, want := range []string{"MARK1", "MARK4)"} {
			if !strings.Contains(strings.Join(rows, "\n"), want) {
				t.Errorf("%+v: no %s:\n%s", o, want, strings.Join(rows, "\n"))
			}
		}
		for i := 1; i < len(rows); i += 2 {
			if !strings.HasPrefix(rows[i], "  ") {
				t.Errorf("row %q", rows[i])
			}
		}
	}
}

// C19 (B8, B10, B11): the two rows over text, names and width.
func FuzzLinkQuoteRows(f *testing.F) {
	f.Add("text", "name", "room", "uid", 40)
	f.Add("a\nb", "↗ x", "#ops", "~x", 8)
	f.Add("text", "alice (@alice)", "ops", "eve", 60)
	f.Add(hostile.All, hostile.All, hostile.All, hostile.All, 33)
	f.Add("漢字漢字漢字漢字", "漢字漢字漢字漢字", "漢字漢字漢字漢字", "漢字漢字", 20)
	// The rows' own styles.
	ok := render.Options{Width: 40}
	l, _ := render.QuoteText(render.Reply{Text: "a"}, nil, ok)
	benign := hostile.Styles(render.QuoteHead(sanitize.Line("a"), ok).Styled(ok) + l.Styled(ok))
	f.Fuzz(func(t *testing.T, text, name, room, uid string, w int) {
		w = max(w%200, 8)
		g := unicodeShell
		u := &proto.User{UserID: uid, Name: proto.Some(name)}
		n, id, add := shownAuthor(u, true)
		if !add {
			id = ""
		}
		part := labelPart{under: sanitize.Ident(room).String(), own: sanitize.Ident(room).String()}
		head := quoteHeadFit(part, n, id, "Fri Dec 19 2025 13:31", w-2, g)
		lines := []render.Line{render.QuoteHead(head, render.Options{Width: w})}
		if l, ok := render.QuoteText(render.Reply{Text: text, Markdown: true}, []sanitize.Safe{sanitize.Ident(name)}, render.Options{Width: w}); ok {
			lines = append(lines, l)
		}
		if len(lines) > 2 {
			t.Fatalf("%d lines", len(lines))
		}
		for _, l := range lines {
			if l.Width() > w {
				t.Errorf("w %d: %d cells: %q", w, l.Width(), l.Text())
			}
			out := l.Styled(render.Options{Width: w})
			hostile.Check(t, "row", out, benign)
			if !utf8.ValidString(l.Text()) {
				t.Errorf("invalid UTF-8: %q", out)
			}
		}
		if len(lines) == 2 && !strings.HasPrefix(lines[1].Text(), "  ") {
			t.Errorf("second row %q", lines[1].Text())
		}
	})
}
