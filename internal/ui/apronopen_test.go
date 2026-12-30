package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// Apron links that open a known room to read (slice M3.10j1,
// docs/briefs/M3.10j1.md). The shell is joinShell's: #general in view, and
// #Lab listed, so known and not joined.

var (
	heldID  = at(4, 15, 0) // a message of #Lab its view holds
	linkID  = at(4, 15, 1) // the message of #Lab that holds a link
	otherID = at(4, 16, 0) // a message no view holds
)

// labLink is a link to #Lab; message "" names none.
func labLink(message string) string {
	if message == "" {
		return "apron:?room=lab"
	}
	return "apron:?room=lab&message=" + message
}

// linkKinds are the four links of the first table.
var linkKinds = []struct{ name, message string }{
	{"no message", ""},
	{"held", fmt.Sprint(heldID)},
	{"not held", fmt.Sprint(otherID)},
	{"no ID", "zz"},
}

// labRecs is #Lab's view: the held message, then one with a link.
func labRecs(dest string, more ...rec) serverMsg {
	link := linkMsg(dest)
	link.id = linkID
	v := viewOf(append([]rec{{id: heldID, from: "bob", name: "Bob", text: "beakers"}, link}, more...)...)
	v.RoomID = "lab"
	return serverMsg{0, v}
}

// fromGeneral is the `o` view on a link in #general.
func fromGeneral(t *testing.T, dest string) (*Shell, *joinRec) {
	t.Helper()
	m, _, rec := joinShell(Options{}, 100, 30)
	feed(m, replyView(m, linkMsg(dest)))
	keys(m, "up", "o")
	if m.links == nil {
		t.Fatalf("no view:\n%s", plainScreen(m))
	}
	plainScreen(m)
	return m, rec
}

// inLab is the `o` view on a link in #Lab, open to read, after msgs.
func inLab(t *testing.T, dest string, msgs ...tea.Msg) (*Shell, *joinRec) {
	t.Helper()
	m, _, rec := readingShell(t, Options{}, 100, 30)
	feed(m, labRecs(dest))
	feed(m, msgs...)
	m.notice = nil
	keys(m, "up", "o")
	if m.links == nil {
		t.Fatalf("no view:\n%s", plainScreen(m))
	}
	plainScreen(m)
	rec.reads = nil
	return m, rec
}

func selID(m *Shell) int64 {
	if it := m.selItem(); it != nil {
		return int64(it.key.id)
	}
	return 0
}

var (
	labReading = readingEv("lab", client.ReadReading)
	labRead    = readingEv("lab", client.ReadUpToDate)
	labFailed  = readingEv("lab", client.ReadFailed, func(r *client.RoomReading) { r.Reason = "broken" })
	labWaits   = readingEv("lab", client.ReadFailed, func(r *client.RoomReading) { r.RetryIn = 5 * time.Second })
	labNot     = readingEv("lab", client.ReadUnavailable)
	labLost    = serverMsg{0, client.StateChanged{State: client.Backoff}}
	labLive    = serverMsg{0, client.StateChanged{State: client.Live}}
)

const readingAgain = "reading again…"

// C1 (B1, B2): a known room and a known thread open with one read, no join
// and nothing copied, on the message's server and on another.
func TestApronOpensKnownRoom(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		ref        roomRef
	}{
		{"an Apron link", "<apron:?room=lab>", labRef},
		{"a room_id", "#lab", labRef},
		{"a thread", "<apron:?room=t9>", roomRef{0, "t9"}},
		{"another server", "<apron:?server=wss://home.example/&room=away>", roomRef{1, "away"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, rec := joinShell(Options{}, 100, 30)
			noCalls(t, m)
			m.servers[1].state, m.servers[1].hasRooms = client.Live, true
			m.servers[1].session = m.servers[0].session
			feed(m, threadsListed("ops", nj("t9", "Plans")), roomsListed(1, nj("away", "Elsewhere")))
			feed(m, replyView(m, mdRec(tc.text)))
			keys(m, "up", "o")
			rec.reads = nil
			openedToRead(t, m, keys(m, "enter"), tc.ref)
			if !slices.Equal(rec.reads, []roomRef{tc.ref}) || len(rec.rooms) != 0 || noteText(m) != "" {
				t.Errorf("reads %v, joins %v, bar %q", rec.reads, rec.rooms, noteText(m))
			}
		})
	}
}

// C2 (B1): the hint follows the selected link.
func TestApronOpenHint(t *testing.T) {
	for _, w := range []int{100, 44} {
		m, _, _ := joinShell(Options{}, w, 30)
		takesAsks(m)
		feed(m, replyView(m, linkMsg("apron:?room=lab", "apron:?room=ops", "apron:?room=nope", "apron:?room=ops&token=x")))
		keys(m, "up", "o")
		// A room not known is read too (M3.10j2, B1), also while asked.
		for k, want := range []string{"Enter read · y copy · q close", "Enter go · y copy · q close",
			"Enter read · y copy · q close", "Enter copy · q close"} {
			bar := lastRow(m)
			if w == 44 {
				want = "q close"
				if strings.Contains(bar, "Enter") {
					t.Errorf("44: %q", bar)
				}
			}
			if !strings.Contains(bar, want) {
				t.Errorf("%d: %q, want %q", w, bar, want)
			}
			if k == 2 {
				keys(m, "enter")
				if bar := lastRow(m); w == 100 && !strings.Contains(bar, want) || w == 44 && strings.Contains(bar, "Enter read") {
					t.Errorf("%d asking: %q", w, bar)
				}
			}
			keys(m, "j")
		}
	}
}

// C4 (B3): from a room open to read, a link to another opens that one.
func TestApronOpensAnotherInPlace(t *testing.T) {
	m, rec := inLab(t, "apron:?room=two")
	feed(m, roomsListed(0, nj("two", "Second")))
	openedToRead(t, m, keys(m, "enter"), roomRef{0, "two"})
	var open []roomRef
	for _, r := range m.order {
		if r.open {
			open = append(open, r.ref)
		}
	}
	if !slices.Equal(open, []roomRef{{0, "two"}}) || m.index(labRef) >= 0 || m.panes[labRef] != nil ||
		!slices.Equal(rec.reads, []roomRef{{0, "two"}}) {
		t.Errorf("open %v, reads %v", open, rec.reads)
	}
	feed(m, listing(0, client.NotJoinedRoom{ID: "lab", Title: "Lab"}))
	keys(m, "ctrl+k")
	if !slices.Contains(njItems(m), "+#Lab") {
		t.Errorf("switcher %q", njItems(m))
	}
}

// C5 (B4, B14): what an open ends and says beside itself.
func TestApronOpenAsFromSwitcher(t *testing.T) {
	t.Run("a held Enter", func(t *testing.T) {
		m, rec := fromGeneral(t, labLink(""))
		keys(m, "enter")
		feed(m, labRecs("apron:?room=ops"))
		sel := selID(m)
		rec.reads = nil
		silent(t, keys(m, "enter"))
		if m.cur != labRef || selID(m) != sel || len(rec.reads) != 0 || m.links != nil {
			t.Errorf("view %v, reads %v", m.cur, rec.reads)
		}
	})
	for _, open := range []bool{false, true} {
		t.Run(fmt.Sprintf("a waiting join, open %v", open), func(t *testing.T) {
			var m *Shell
			if open {
				m, _ = inLab(t, labLink(""))
			} else {
				m, _ = fromGeneral(t, labLink(""))
			}
			m.jf = &joinFollow{srv: 0, room: "ops", key: 7, keyed: true, replied: true}
			m.follow, m.following, m.followDue = 1, true, true
			keys(m, "enter")
			feed(m, attendTick{})
			if m.cur != labRef || m.jf != nil || m.following {
				t.Errorf("view %v, join %v, following %v", m.cur, m.jf != nil, m.following)
			}
		})
		for _, message := range []string{"", "zz"} {
			t.Run(fmt.Sprintf("created, open %v %q", open, message), func(t *testing.T) {
				var m *Shell
				if open {
					m, _ = inLab(t, labLink(message), labRead)
				} else {
					m, _ = fromGeneral(t, labLink(message))
				}
				m.jf = &joinFollow{srv: 0, create: true, replied: true, name: "#new"}
				keys(m, "enter")
				if noteText(m) != "created #new" {
					t.Errorf("bar %q", noteText(m))
				}
			})
		}
	}
	for _, message := range []string{"", "zz"} {
		t.Run("an edit kept "+message, func(t *testing.T) {
			m, _ := fromGeneral(t, labLink(message))
			if m.drafts == nil {
				m.drafts = map[roomRef]draftState{}
			}
			m.drafts[labRef] = draftState{text: textOf([]rune("changed")),
				edit: &editDraft{loaded: "old", room: typedName("Lab"), aside: draftState{text: textOf([]rune("half"))}}}
			keys(m, "enter")
			// M3.10k2, B16: it comes back, as from the switcher.
			if m.edit == nil || string(m.draft) != "changed" || !m.editing() {
				t.Errorf("draft %q, bar %q", string(m.draft), noteText(m))
			}
		})
		t.Run("a full queue "+message, func(t *testing.T) {
			m, rec := fromGeneral(t, labLink(message))
			rec.noRead = true
			keys(m, "enter")
			if noteText(m) != busyText || !m.reading() {
				t.Errorf("bar %q", noteText(m))
			}
		})
	}
	t.Run("a server without history", func(t *testing.T) {
		m, _ := fromGeneral(t, labLink(""))
		keys(m, "enter")
		feed(m, labNot)
		if noteText(m) != unavailableText {
			t.Errorf("bar %q", noteText(m))
		}
	})
}

// C6 (B1, B2, B5, B8, B9, B10): the first table.
func TestApronOpenTable(t *testing.T) {
	// cell is what one link does: reads asked, the message selected (0 for
	// no claim), the wait on, and the bar.
	type cell struct {
		reads   int
		sel     int64
		waiting bool
		bar     string
	}
	notHeld := func(reads int, bar string) cell { return cell{reads: reads, waiting: true, bar: bar} }
	held := func(reads int) cell { return cell{reads: reads, sel: heldID} }
	const once = "reads again once connected"
	const wait = "#Lab: the server asks to wait 5s"
	for _, tc := range []struct {
		name  string
		msgs  []tea.Msg
		full  bool // the queue was full at the open: never asked
		cells [4]cell
	}{
		{name: "read up to date", msgs: []tea.Msg{labReading, labRead},
			cells: [4]cell{{reads: 1, bar: readingAgain}, held(0), notHeld(1, readingAgain), {bar: notLoaded}}},
		{name: "a read runs", msgs: []tea.Msg{labReading},
			cells: [4]cell{{}, held(0), notHeld(0, ""), {bar: notLoaded}}},
		{name: "failed", msgs: []tea.Msg{labReading, labFailed},
			cells: [4]cell{{reads: 1, bar: readingAgain}, held(0), notHeld(1, readingAgain), {bar: notLoaded}}},
		{name: "never asked", full: true,
			cells: [4]cell{{reads: 1, bar: readingAgain}, held(0), notHeld(1, readingAgain), {bar: notLoaded}}},
		{name: "the long wait", msgs: []tea.Msg{labReading, labWaits},
			cells: [4]cell{{bar: wait}, held(0), notHeld(0, wait), {bar: notLoaded}}},
		{name: "not available", msgs: []tea.Msg{labReading, labNot},
			cells: [4]cell{{bar: unavailableText}, held(0), notHeld(0, unavailableText), {bar: notLoaded}}},
		{name: "not live", msgs: []tea.Msg{labReading, labRead, labLost},
			cells: [4]cell{{reads: 1, bar: once}, held(0), notHeld(1, once), {bar: notLoaded}}},
		{name: "no rooms any more", msgs: []tea.Msg{labReading, labRead, hookMsg(func(m *Shell) { m.servers[0].hasRooms = false })},
			cells: [4]cell{{reads: 1, bar: readingAgain}, held(0), notHeld(1, readingAgain), {bar: notLoaded}}},
	} {
		for i, kind := range linkKinds {
			t.Run("open, "+tc.name+", "+kind.name, func(t *testing.T) {
				m, _, rec := joinShell(Options{}, 100, 30)
				rec.noRead = tc.full
				openFirstNotJoined(m)
				rec.noRead = false
				feed(m, labRecs(labLink(kind.message)))
				for _, msg := range tc.msgs {
					if h, ok := msg.(hookMsg); ok {
						h(m)
						continue
					}
					feed(m, msg)
				}
				m.notice = nil
				keys(m, "up", "o")
				plainScreen(m)
				shows(t, m, "Enter read · y copy · q close")
				rec.reads = nil
				silent(t, keys(m, "enter"))
				c := tc.cells[i]
				if m.links != nil || m.cur != labRef || m.top() != modeSelection {
					t.Fatalf("view %v, mode %v", m.cur, m.top())
				}
				if len(rec.reads) != c.reads || (m.msgWait != nil) != c.waiting || noteText(m) != c.bar || len(rec.rooms) != 0 {
					t.Errorf("reads %v, waiting %v, bar %q, want %+v", rec.reads, m.msgWait != nil, noteText(m), c)
				}
				if c.sel != 0 && selID(m) != c.sel {
					t.Errorf("selected %d, want %d", selID(m), c.sel)
				}
			})
		}
	}

	for _, kind := range linkKinds {
		t.Run("another room, live, "+kind.name, func(t *testing.T) {
			m, rec := fromGeneral(t, labLink(kind.message))
			openedToRead(t, m, keys(m, "enter"), labRef)
			bar := ""
			if kind.name == "no ID" {
				bar = notLoaded
			}
			if len(rec.reads) != 1 || noteText(m) != bar || (m.msgWait != nil) != (kind.name == "held" || kind.name == "not held") {
				t.Errorf("reads %v, bar %q", rec.reads, noteText(m))
			}
			feed(m, labRecs("apron:?room=ops"))
			switch kind.name {
			case "held":
				if selID(m) != heldID || m.msgWait != nil {
					t.Errorf("selected %d", selID(m))
				}
			case "not held":
				if m.msgWait == nil || noteText(m) != "" {
					t.Errorf("bar %q", noteText(m))
				}
			case "no ID":
				// B8: a failed read's text takes its place.
				feed(m, labReading, labFailed)
				if want := "can't read #Lab: broken · /refresh tries again"; noteText(m) != want {
					t.Errorf("bar %q, want %q", noteText(m), want)
				}
			}
		})
		for name, tc := range map[string]struct {
			set func(m *Shell)
			why string
		}{
			"signed out": {func(m *Shell) { m.servers[0].state = client.SignedOut }, "Lab is not signed in"},
			"not live":   {stateSet(client.Backoff), "is not connected"},
			"no rooms":   {func(m *Shell) { m.servers[0].hasRooms = false }, "has no rooms"},
		} {
			t.Run("another room, "+name+", "+kind.name, func(t *testing.T) {
				m, rec := fromGeneral(t, labLink(kind.message))
				tc.set(m)
				copies(t, keys(m, "enter"), labLink(kind.message))
				if len(rec.reads) != 0 || m.peek != nil || m.msgWait != nil || m.top() != modeView {
					t.Errorf("reads %v, peek %v", rec.reads, m.peek != nil)
				}
				if got := noteText(m); !strings.HasPrefix(got, "copied; ") || !strings.HasSuffix(got, strings.TrimPrefix(tc.why, "Lab ")) {
					t.Errorf("bar %q, want %q", got, tc.why)
				}
			})
		}
		t.Run("joined since the view opened, "+kind.name, func(t *testing.T) {
			m, rec := fromGeneral(t, labLink(kind.message))
			feed(m, roomsPut(0, client.Room{ID: "lab", Title: "Lab"}))
			silent(t, keys(m, "enter"))
			bar := ""
			if kind.name == "no ID" {
				bar = notLoaded
			}
			if m.cur != labRef || m.reading() || m.peek != nil || len(rec.reads) != 0 || noteText(m) != bar {
				t.Errorf("view %v, reading %v, bar %q", m.cur, m.reading(), noteText(m))
			}
		})
	}
}

// hookMsg is a step of a table that changes the shell by hand.
type hookMsg func(*Shell)

// The states of the second table's rows: a link from #general to a message
// of #Lab that no view holds, then msgs.
var waitRows = []struct {
	name string
	full bool // the queue was full at the open: never asked
	msgs []tea.Msg
}{
	{name: "a read runs", msgs: []tea.Msg{labReading}},
	{name: "failed", msgs: []tea.Msg{labReading, labFailed}},
	{name: "not available", msgs: []tea.Msg{labReading, labNot}},
	{name: "not asked", full: true},
	{name: "the long wait", msgs: []tea.Msg{labReading, labWaits}},
	{name: "not live", msgs: []tea.Msg{labLost}},
	{name: "not loaded said", msgs: []tea.Msg{labReading, labRead}},
}

// waiting is the shell with the wait of row on.
func waiting(t *testing.T, row int) (*Shell, *joinRec) {
	t.Helper()
	m, rec := fromGeneral(t, labLink(fmt.Sprint(otherID)))
	rec.noRead = waitRows[row].full
	keys(m, "enter")
	rec.noRead = false
	feed(m, labRecs("apron:?room=ops"))
	feed(m, waitRows[row].msgs...)
	if m.msgWait == nil {
		t.Fatal("no wait")
	}
	rec.reads = nil
	return m, rec
}

// withMessage is #Lab's view once it holds the message waited for.
func withMessage() serverMsg {
	return labRecs("apron:?room=ops", rec{id: otherID, from: "bob", text: "found"}, rec{id: otherID + 1000, from: "bob", text: "newest"})
}

// C7 (B5, B6, B7): the second table.
func TestApronOpenWaitTable(t *testing.T) {
	const cantRead = "can't read #Lab: broken · /refresh tries again"
	for i, row := range waitRows {
		said := row.name == "not loaded said"
		live := row.name != "not live"
		start := ""
		if said {
			start = notLoaded
		}
		t.Run(row.name+"/the view has the message", func(t *testing.T) {
			m, _ := waiting(t, i)
			before := noteText(m)
			feed(m, withMessage())
			if m.msgWait != nil || selID(m) != otherID {
				t.Errorf("selected %d, waiting %v", selID(m), m.msgWait != nil)
			}
			if said && noteText(m) != "" || !said && noteText(m) != before {
				t.Errorf("bar %q, was %q", noteText(m), before)
			}
		})
		if live {
			t.Run(row.name+"/read up to date", func(t *testing.T) {
				m, _ := waiting(t, i)
				if row.name != "a read runs" {
					feed(m, labReading)
				}
				feed(m, labRead)
				want := notLoaded
				if said {
					want = start
				}
				if m.msgWait == nil || noteText(m) != want {
					t.Errorf("bar %q, want %q", noteText(m), want)
				}
				m.notice = nil
				feed(m, labReading, labRead)
				if noteText(m) != "" {
					t.Errorf("said twice: %q", noteText(m))
				}
			})
			for name, msg := range map[string]serverMsg{"the read fails": labFailed, "not available": labNot} {
				t.Run(row.name+"/"+name, func(t *testing.T) {
					m, _ := waiting(t, i)
					feed(m, labReading, msg)
					want := cantRead
					if name == "not available" {
						want = unavailableText
					}
					if m.msgWait == nil || noteText(m) != want {
						t.Errorf("bar %q, want %q", noteText(m), want)
					}
				})
			}
		}
		t.Run(row.name+"/lost, then live", func(t *testing.T) {
			m, rec := waiting(t, i)
			feed(m, labLost, serverMsg{0, client.StateChanged{State: client.Listing}}, labLive)
			if m.msgWait == nil || strings.Contains(noteText(m), "not loaded") && !said || len(rec.reads) != 0 {
				t.Errorf("waiting %v, bar %q, reads %v", m.msgWait != nil, noteText(m), rec.reads)
			}
		})
		// M4.1e3, B14: /refresh is typed, so the wait ends, and the read does
		// not end at the message.
		t.Run(row.name+"//refresh", func(t *testing.T) {
			m, rec := waiting(t, i)
			refresh(m)
			want, reads := "", 0
			switch row.name {
			case "a read runs": // typed, so it says the read
				want = readingAgain
			case "failed", "not asked", "not loaded said":
				want, reads = readingAgain, 1
			case "not available":
				want = unavailableText
			case "the long wait":
				want = "#Lab: the server asks to wait 5s"
			case "not live":
				want, reads = "reads again once connected", 1
			}
			if m.msgWait != nil || noteText(m) != want || len(rec.reads) != reads {
				t.Errorf("waiting %v, bar %q, reads %v", m.msgWait != nil, noteText(m), rec.reads)
			}
		})
		for name, msg := range map[string]tea.Msg{
			"a key":   key("k"),
			"a paste": tea.PasteMsg{Content: "x"},
			"a click": tea.MouseClickMsg{X: 50, Y: 1, Button: tea.MouseLeft},
			"a wheel": tea.MouseWheelMsg{X: 50, Y: 5, Button: tea.MouseWheelUp},
		} {
			t.Run(row.name+"/"+name, func(t *testing.T) {
				m, _ := waiting(t, i)
				feed(m, msg)
				if m.msgWait != nil || strings.Contains(noteText(m), "not loaded") {
					t.Errorf("waiting %v, bar %q", m.msgWait != nil, noteText(m))
				}
				// The read goes on, and its end says nothing (B7).
				if row.name == "a read runs" && name == "a key" {
					feed(m, labRead)
					if noteText(m) != "" {
						t.Errorf("at the end: %q", noteText(m))
					}
				}
			})
		}
		for name, msg := range map[string]tea.Msg{
			"another room":    hookMsg(func(m *Shell) { m.goTo(roomRef{0, "general"}); feed(m, attendTick{}) }),
			"a sign-out":      serverMsg{0, client.StateChanged{State: client.SignedOut}},
			"another account": serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "eve"}, Previous: "lars"}},
		} {
			t.Run(row.name+"/"+name, func(t *testing.T) {
				m, _ := waiting(t, i)
				if h, ok := msg.(hookMsg); ok {
					h(m)
				} else {
					feed(m, msg)
				}
				if m.msgWait != nil || m.cur == labRef {
					t.Errorf("waiting %v, view %v, bar %q", m.msgWait != nil, m.cur, noteText(m))
				}
			})
		}
		t.Run(row.name+"/joined", func(t *testing.T) {
			m, _ := waiting(t, i)
			m.notice = nil
			feed(m, roomsPut(0, client.Room{ID: "lab", Title: "Lab", Tracked: true}))
			if m.msgWait == nil || m.reading() || noteText(m) != "" && live {
				t.Fatalf("waiting %v, bar %q", m.msgWait != nil, noteText(m))
			}
			feed(m, withMessage())
			if m.msgWait != nil || selID(m) != otherID {
				t.Errorf("selected %d", selID(m))
			}
		})
	}
}

// C8 (B5, B6, B7): the orders of the events. No older page is asked for.
func TestApronOpenOrders(t *testing.T) {
	noPage := func(t *testing.T, m *Shell) {
		m.loadPage = func(int, loadAsk) { t.Error("an older page asked") }
	}
	// follow is a link from #general, to message, followed.
	follow := func(t *testing.T, message int64) (*Shell, *joinRec) {
		m, rec := fromGeneral(t, labLink(fmt.Sprint(message)))
		noPage(t, m)
		keys(m, "enter")
		return m, rec
	}
	// open is inLab, up to date, on a link to message.
	open := func(t *testing.T, message string) *Shell {
		m, _ := inLab(t, labLink(message), labReading, labRead)
		noPage(t, m)
		return m
	}
	view := labRecs("apron:?room=ops")
	said := func(t *testing.T, m *Shell, want string) {
		t.Helper()
		if noteText(m) != want {
			t.Errorf("bar %q, want %q", noteText(m), want)
		}
	}
	selected := func(t *testing.T, m *Shell, id int64) {
		t.Helper()
		if selID(m) != id || m.msgWait != nil {
			t.Errorf("selected %d, waiting %v:\n%s", selID(m), m.msgWait != nil, plainScreen(m))
		}
	}
	t.Run("the view, then the read's end", func(t *testing.T) {
		m, _ := follow(t, heldID)
		feed(m, labReading, view, labRead)
		selected(t, m, heldID)
		said(t, m, "")
	})
	t.Run("the read's end, then the view", func(t *testing.T) {
		m, _ := follow(t, heldID)
		feed(m, labReading, labRead)
		said(t, m, notLoaded)
		feed(m, view)
		selected(t, m, heldID)
		said(t, m, "")
	})
	t.Run("no such message", func(t *testing.T) {
		m, _ := follow(t, otherID)
		feed(m, view, labReading, labRead)
		said(t, m, notLoaded)
		m.notice = nil
		feed(m, view, labRead)
		said(t, m, "")
	})
	t.Run("held from before, then the read", func(t *testing.T) {
		m, _ := follow(t, heldID)
		feed(m, view)
		selected(t, m, heldID)
		feed(m, labReading, withMessage(), labRead)
		selected(t, m, heldID)
		said(t, m, "")
	})
	t.Run("a failure, /refresh, then the view", func(t *testing.T) {
		m, rec := follow(t, otherID)
		feed(m, view, labReading, labFailed)
		refresh(m)
		if len(rec.reads) != 2 {
			t.Errorf("reads %v", rec.reads)
		}
		feed(m, labReading, withMessage())
		if m.msgWait != nil || m.selItem() != nil && int64(m.selItem().key.id) == otherID {
			t.Errorf("waiting %v: the read ended at the message", m.msgWait != nil) // M4.1e3, B14
		}
	})
	// M4.1e3, B14: Enter on the failure row still ends at the message.
	t.Run("a failure, Enter on its row, then the view", func(t *testing.T) {
		m, rec := follow(t, otherID)
		st := store.New(store.Config{History: true})
		st.SetTracked("lab", true)
		st.SetFailed("lab", true)
		feed(m, serverMsg{0, roomViewOf(st, "lab", "lars")}, labReading, labFailed)
		if !m.selRetry() {
			t.Fatalf("no failure row selected:\n%s", plainScreen(m))
		}
		step(m, discardWait) // as time passing: the row came by itself
		keys(m, "enter")
		if m.msgWait == nil || len(rec.reads) != 2 {
			t.Errorf("waiting %v, reads %v, bar %q", m.msgWait != nil, rec.reads, noteText(m))
		}
		feed(m, labReading, withMessage())
		selected(t, m, otherID)
	})
	for _, how := range []string{"/refresh", "the link"} {
		t.Run("nothing newer, asked by "+how, func(t *testing.T) {
			var m *Shell
			if how == "/refresh" {
				m, _ = follow(t, otherID)
				feed(m, view, labReading, labFailed)
				refresh(m)
			} else {
				m = open(t, fmt.Sprint(otherID))
				keys(m, "enter")
			}
			feed(m, labReading, labRead)
			if how == "/refresh" {
				said(t, m, "nothing new") // M4.1e3, B14
			} else {
				said(t, m, notLoaded)
			}
		})
	}
	for _, message := range []string{fmt.Sprint(heldID), "zz"} {
		t.Run("/refresh, then a link "+message, func(t *testing.T) {
			m := open(t, message)
			keys(m, "q")
			refresh(m)
			keys(m, "o")
			feed(m, labReading)
			keys(m, "enter")
			feed(m, labRead)
			if strings.Contains(noteText(m), "nothing new") || strings.Contains(noteText(m), "reading again") {
				t.Errorf("bar %q", noteText(m))
			}
		})
	}
	t.Run("an older page, then the read", func(t *testing.T) {
		m := open(t, fmt.Sprint(heldID-60000))
		keys(m, "enter")
		older := labRecs("apron:?room=ops")
		v := viewOf(rec{id: heldID - 60000, from: "bob", text: "old"}, rec{id: heldID, from: "bob", text: "beakers"})
		v.RoomID = "lab"
		older.ev = v
		feed(m, labReading, older)
		selected(t, m, heldID-60000)
		feed(m, labRead)
		said(t, m, "")
	})
	t.Run("a second link before the first read's end", func(t *testing.T) {
		m, _ := follow(t, otherID)
		feed(m, labReading, labRecs(labLink(fmt.Sprint(otherID+1))))
		keys(m, "up")
		for m.selItem() != nil && int64(m.selItem().key.id) != linkID {
			keys(m, "down")
		}
		keys(m, "o")
		if m.msgWait != nil {
			t.Fatal("the first wait did not end")
		}
		keys(m, "enter")
		if m.msgWait == nil || m.msgWait.id != store.LogID(otherID+1) {
			t.Fatalf("wait %+v", m.msgWait)
		}
		feed(m, labRead)
		said(t, m, notLoaded)
	})
	t.Run("the reading again text goes at its end", func(t *testing.T) {
		m := open(t, fmt.Sprint(heldID))
		keys(m, "q")
		refresh(m)
		said(t, m, readingAgain)
		feed(m, labReading, labRead)
		said(t, m, "nothing new")
	})
}

// C10 (B11): a rename shows at once in the open room's row and header; an
// open view keeps the old name, and Enter goes by the ID.
func TestApronOpenRenamed(t *testing.T) {
	renamed := serverMsg{0, client.RoomsNamed{Rooms: []client.NamedRoom{{ID: "lab", Title: "Vault"}}}}
	m, _ := fromGeneral(t, labLink(""))
	keys(m, "enter")
	feed(m, renamed)
	named := func(where string) {
		t.Helper()
		if p := plainScreen(m); !strings.Contains(p, "#Vault") || strings.Contains(p, "#Lab") {
			t.Errorf("%s:\n%s", where, p)
		}
	}
	named("the sidebar's row")
	feed(m, tea.WindowSizeMsg{Width: 50, Height: 30})
	named("the room header")

	m, _ = fromGeneral(t, labLink(""))
	feed(m, renamed)
	shows(t, m, "not joined · #Lab")
	openedToRead(t, m, keys(m, "enter"), labRef)
	if name := m.roomName(0, "lab").String(); name != "#Vault" {
		t.Errorf("open as %q", name)
	}
}

// C12 (B13): a message draws a link to a room not joined, and to the open
// one, as its address.
func TestApronOpenNoLabel(t *testing.T) {
	m, _ := fromGeneral(t, labLink(""))
	keys(m, "q")
	shows(t, m, "apron:?room=lab")
	keys(m, "o", "enter")
	feed(m, labRecs(labLink(fmt.Sprint(heldID))))
	shows(t, m, "apron:?room=lab&message=")
	if strings.Contains(plainScreen(m), "↗") {
		t.Errorf("a label:\n%s", plainScreen(m))
	}
}

// C13 (S-M11): a hostile title and a hostile server message, met by opening
// from a link, reach the row, the header, the pane and the bar sanitized.
func TestApronOpenHostile(t *testing.T) {
	run := func(h string) (*Shell, string, string) {
		m, _, _ := joinShell(Options{}, 100, 30)
		feed(m, roomsListed(0, nj("lab", h+"QT")))
		feed(m, replyView(m, linkMsg(labLink(""))))
		keys(m, "up", "o", "enter")
		if !m.reading() {
			t.Fatal("not open")
		}
		feed(m, labRecs("apron:?room=ops", rec{id: otherID, from: "bob", text: h + "QP"}))
		first := m.View().Content
		feed(m, readingEv("lab", client.ReadFailed, func(r *client.RoomReading) { r.Message = h + "QM" }))
		return m, first, m.View().Content
	}
	_, pa, pb := run("x")
	_, ha, hb := run(hostile.All)
	for _, tc := range []struct {
		where      string
		plain, hot string
		marks      []string
	}{
		{"the open room", pa, ha, []string{"QT", "QP"}},
		{"its failed read", pb, hb, []string{"QT", "QM"}},
	} {
		hostile.Check(t, tc.where, tc.hot, hostile.Styles(tc.plain))
		for _, mark := range tc.marks {
			if !strings.Contains(ansi.Strip(tc.hot), mark) {
				t.Errorf("%s: %s not on screen:\n%s", tc.where, mark, ansi.Strip(tc.hot))
			}
		}
	}
	// The room header, without the sidebar.
	hot, _, _ := run(hostile.All)
	plainAt, _, _ := run("x")
	for _, m := range []*Shell{hot, plainAt} {
		feed(m, tea.WindowSizeMsg{Width: 50, Height: 30})
	}
	hostile.Check(t, "the header", hot.View().Content, hostile.Styles(plainAt.View().Content))
	if head, _, _ := strings.Cut(plainScreen(hot), "\n"); !strings.Contains(head, "QT") {
		t.Errorf("header %q", head)
	}
}

// C9 (B5): over a real WebSocket, a link to a message of a room not joined
// opens it and selects the message; no room_join is sent.
func TestApronOpenFakeserver(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fs := fakeserver.StartMem(t)
		sess, err := client.New(client.Config{Address: fs.URL, DialContext: fs.Dial})
		if err != nil {
			t.Fatal(err)
		}
		m := shellWith(Options{}, 100, 30, []Server{{Address: fs.URL, Session: sess}})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		events := readEvents(sess)
		go func() { _ = sess.Run(ctx) }()
		pump := func() {
			for range 3 {
				time.Sleep(time.Second)
				synctest.Wait()
				for more := true; more; {
					select {
					case e := <-events:
						m.Update(serverMsg{0, e})
					default:
						more = false
					}
				}
			}
		}
		c := fs.Accept()
		c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms","history"],"title":"Fake"}`)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		rl := c.Expect("room_list")
		c.Reply(rl.ID, `{"joined":[{"room_id":"a","title":"a","log_id":"1","latest_log_id":"100","history_log_id":"1"}]}`)
		hr := c.Take("history", `{"room_id":"a"}`)
		c.Reply(hr.ID, `{"messages":[{"message_id":"100","log_id":"100","room_id":"a","from":{"user_id":"u"},"body":{"text":"`+
			`[l](<apron:?room=lab&message=10>)","format":"markdown"}}],"first_log_id":"100","last_log_id":"100","more":false,"latest_log_id":"100","history_log_id":"1"}`)
		pump()
		keys(m, "ctrl+k")
		synctest.Wait()
		nl := c.Take("room_list", `{"filter":"not_joined"}`)
		c.Reply(nl.ID, `{"not_joined":[{"room_id":"lab","title":"Lab","log_id":"5","latest_log_id":"11","history_log_id":"1"}]}`)
		pump()
		keys(m, "esc", "up", "o", "enter")
		if m.cur.id != "lab" || !m.reading() {
			t.Fatalf("in %v:\n%s", m.cur, plainScreen(m))
		}
		synctest.Wait()
		hr = c.Take("history", `{"room_id":"lab"}`)
		c.Reply(hr.ID, `{"messages":[{"message_id":"9","log_id":"9","room_id":"lab","from":{"user_id":"u"},"body":{"text":"first"}},`+
			`{"message_id":"10","log_id":"10","room_id":"lab","from":{"user_id":"u"},"body":{"text":"the target"}},`+
			`{"message_id":"11","log_id":"11","room_id":"lab","from":{"user_id":"u"},"body":{"text":"newest"}}],`+
			`"first_log_id":"9","last_log_id":"11","more":false,"latest_log_id":"11","history_log_id":"1"}`)
		pump()
		if selID(m) != 10 || noteText(m) != "" {
			t.Errorf("selected %d, bar %q:\n%s", selID(m), noteText(m), plainScreen(m))
		}
		if f, ok := c.TryTake("room_join", ""); ok {
			t.Errorf("joined: %+v", f)
		}
	})
}
