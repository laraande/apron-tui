package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// boxedPane is pagePane with a refusal's box open: the pane over it has n
// rows, and MESSAGES is at the top message.
func boxedPane(t *testing.T, n int, heights ...int) (*Shell, []rec, []string) {
	t.Helper()
	recs, texts := pageRoom(heights)
	for i := range recs {
		recs[i].id = at(0, 8, 0) + int64(i)*60_000 // one day
	}
	for h := n; h < n+20; h++ {
		m := paneShell(Options{}, 72, h, recs...)
		keys(m, "esc")
		feed(m, joinEnd(7, "lab", nope))
		if _, got := m.paneSize(); got == n && m.boxDrawn() && !m.boxInBar() {
			keys(m, "g")
			return m, recs, texts
		}
	}
	t.Fatalf("no height leaves a pane of %d rows over the box", n)
	return nil, nil, nil
}

// F8, F13: with a box open Space and PgDn page as without one: the view stays
// where the page put it, no line passed that was not on the screen, also
// after a menu, the picker and the help.
func TestRefusalBoxPages(t *testing.T) {
	const n = 12
	for _, k := range []string{"space", "pgdown"} {
		m, _, texts := boxedPane(t, n, 1, n-3, 2*n, 1)
		pageReactions(m)
		_, was := pageShown(t, m, texts)
		keys(m, k)
		first, last := pageShown(t, m, texts)
		if first > was+1 || index(m.items(), m.pv.sel) != 2 || texts[last] != "m2-6" {
			t.Errorf("%s: shows %s to %s after %s, selected %d:\n%s", k, texts[first], texts[last], texts[was], index(m.items(), m.pv.sel), plainScreen(m))
		}
		before := pageTexts(m)
		for _, over := range []string{"menu", "picker", "help"} {
			switch over {
			case "menu":
				m.openMsgMenu(false) // Enter is the box's
				feed(m, tea.FocusMsg{})
			case "picker":
				keys(m, "+")
			case "help":
				keys(m, "?")
			}
			if m.boxDrawn() {
				t.Fatalf("no %s:\n%s", over, plainScreen(m))
			}
			feed(m, tea.FocusMsg{})
			keys(m, "esc")
			if got := pageTexts(m); !m.boxDrawn() || !slices.Equal(got, before) {
				t.Errorf("%s, after the %s: shows %v, want %v:\n%s", k, over, got, before, plainScreen(m))
			}
		}
	}
}

// F8, F13: near the room's end too, where the pane over a waiting box would
// come to the bottom: the view is as it was after the message menu, the
// picker, the help and the switcher, and what they leave of the pane is
// drawn full.
func TestRefusalBoxPagesNearEnd(t *testing.T) {
	const n = 12
	for _, last := range []int{1, 13} {
		for _, over := range []string{"menu", "picker", "help", "switcher"} {
			tried := 0
			for pages := 1; pages < 6; pages++ {
				m, _, _ := boxedPane(t, n, 1, n-3, 2*n, last)
				pageReactions(m)
				for range pages {
					keys(m, "space")
				}
				if m.pv.bottom {
					continue
				}
				tried++
				before, sel := pageTexts(m), m.pv.sel
				switch over {
				case "menu":
					m.openMsgMenu(false) // Enter is the box's
					feed(m, tea.FocusMsg{})
				case "picker":
					keys(m, "+")
				case "help":
					keys(m, "?")
				case "switcher":
					keys(m, "ctrl+k")
				}
				if m.boxDrawn() {
					t.Fatalf("no %s:\n%s", over, plainScreen(m))
				}
				feed(m, tea.FocusMsg{})
				checkGrid(t, m, 72, m.height)
				w, size := m.paneSize()
				if c, top, pad, _ := m.paneWindow(w, size); pad != 0 || top+size > len(c.rows) {
					t.Errorf("%d lines last, %s: %d rows blank:\n%s", last, over, pad, plainScreen(m))
				}
				keys(m, "esc")
				if got := pageTexts(m); !m.boxDrawn() || !slices.Equal(got, before) || m.pv.sel != sel {
					t.Errorf("%d lines last, %d pages, after the %s: shows %v, want %v:\n%s", last, pages, over, got, before, plainScreen(m))
				}
			}
			if tried < 2 {
				t.Errorf("%d lines last: only %d views off the bottom", last, tried)
			}
		}
	}
}

// B16: a picture that comes under the menu over a waiting box, near the
// room's end, leaves the selected message's header on its row.
func TestRefusalBoxPictureUnderMenu(t *testing.T) {
	tried := 0
	for after := range 24 {
		var recs []rec
		for i := range 30 {
			recs = append(recs, picRec(i, fmt.Sprintf("message %d", i)))
		}
		recs = append(recs, picRec(30, "the file", pics("a")...))
		for i := range after {
			recs = append(recs, picRec(31+i, fmt.Sprintf("after %d", i)))
		}
		m, _ := picShell(Options{}, 100, 30, recs...)
		keys(m, "esc")
		feed(m, joinEnd(7, "lab", nope))
		keys(m, "g")
		for m.pv.sel != m.items()[30].key {
			keys(m, "j")
		}
		keys(m, "p", "k", "j") // a move: the picture only holds the header
		if m.pv.bottom {
			continue
		}
		tried++
		row := rowWith(m, "the file")
		m.openMsgMenu(false)
		feed(m, tea.FocusMsg{})
		picAnswer(t, m, pictureSize)
		keys(m, "esc")
		feed(m, tea.FocusMsg{})
		if got := rowWith(m, "the file"); !m.boxDrawn() || got != row {
			t.Errorf("%d after: header %d to %d:\n%s", after, row, got, plainScreen(m))
		}
	}
	if tried == 0 {
		t.Error("the view never left the bottom")
	}
}

// F13: a box that comes while a pick's join question is open changes the
// pane's rows: after y the picked message is in view over it. One that was
// there before changes nothing.
func TestRefusalBoxPickJoins(t *testing.T) {
	for _, when := range []string{"before", "while asked"} {
		m, _, _, got := joiningShell(t, Options{}, 100, 20)
		st := store.New(store.Config{History: true})
		for i := range 40 {
			st.ApplyMessage([]byte(rec{id: at(4, 15, i), from: "bob", name: "Bob", text: fmt.Sprintf("line %d", i), room: "lab"}.json()))
		}
		feed(m, serverMsg{0, roomViewOf(st, "lab", "ada")})
		keys(m, "esc")
		no := joinEnd(7, "zoo", nope)
		if when == "before" {
			feed(m, no)
		}
		// The message on the pane's last rows: the picker scrolls to show it.
		keys(m, "b", "b", "j")
		for at := m.pv.anchor; m.pv.anchor == at; {
			keys(m, "j")
		}
		at := m.pv
		keys(m, "+")
		picker := m.pv
		if picker.anchor == at.anchor && picker.delta == at.delta {
			t.Fatal("the picker did not scroll the pane")
		}
		keys(m, "1")
		if when != "before" {
			feed(m, no)
		}
		was := m.pv
		joinYes(m)
		if len(got.reacts) != 1 || !m.boxDrawn() {
			t.Fatalf("%s: reactions %v, bar %q:\n%s", when, got.reacts, noteText(m), plainScreen(m))
		}
		want := picker
		if when != "before" {
			want = was
		}
		if m.pv.anchor != want.anchor || m.pv.delta != want.delta || m.pv.sel != picker.sel {
			t.Errorf("%s: pane %+v, want %+v (the picker's %+v)", when, m.pv, want, picker)
		}
		if !strings.Contains(plainScreen(m), selText(m)) {
			t.Errorf("%s: %q out of view:\n%s", when, selText(m), plainScreen(m))
		}
	}
}

// F13: a tap on the box ends the hold on Enter after a followed link, as
// any click and the box's keys do.
func TestRefusalTapEndsLinkHold(t *testing.T) {
	ws := waitOn(t, 100, 20, toOps(5), opsList(false), waitOps(0, manyRecs(5)...))
	m := ws.m
	feed(m, joinEnd(7, "lab", nope))
	if m.goEnter.IsZero() {
		t.Fatal("the link's Enter holds nothing")
	}
	ws.now = ws.now.Add(settleTime)
	_, n := m.paneRoom()
	b := m.boxAt(m.boxHeight(n) - 2)
	tap(t, m, b.x+3, b.y+1)
	if len(m.refusals.list) != 0 || m.msgWait == nil {
		t.Fatalf("boxes %q, waits %v", refusals(m), m.msgWait != nil)
	}
	keys(m, "enter")
	if m.msgMenu == nil {
		t.Errorf("Enter within a second of the link's opened no menu:\n%s", plainScreen(m))
	}
}

// F8, F13: with a box open an unfold keeps the header's screen row, and
// folding again puts the view back, through the menu over the box.
func TestRefusalBoxUnfoldFold(t *testing.T) {
	const n = 12
	m, _, _ := boxedPane(t, n, 1, n-3, 40, 1)
	keys(m, "space")
	before := pageTexts(m)
	if index(m.items(), m.pv.sel) != 2 || !slices.Contains(before, "m2-1") {
		t.Fatalf("selected %d:\n%s", index(m.items(), m.pv.sel), plainScreen(m))
	}
	for _, what := range []string{"unfold", "fold"} {
		m.openMsgMenu(false)
		feed(m, tea.FocusMsg{})
		keys(m, "1")
		if folded := m.foldHint() == "Enter unfold"; folded != (what == "fold") {
			t.Fatalf("%s: folded %v:\n%s", what, folded, plainScreen(m))
		}
		feed(m, tea.FocusMsg{})
		if got := pageTexts(m); !slices.Equal(got, before) || !m.boxDrawn() {
			t.Errorf("%s: shows %v, want %v:\n%s", what, got, before, plainScreen(m))
		}
	}
	// Scrolled back with the header lower in the pane.
	recs := append(bigRoom(10), foldRecs(40)...)
	for i := range 20 {
		recs = append(recs, rec{id: at(0, 9, 30+i), from: "carol", name: "Carol", text: fmt.Sprintf("after %d", i)})
	}
	m = paneShell(Options{}, 100, 30, recs...)
	keys(m, "esc")
	feed(m, joinEnd(7, "lab", nope))
	keys(m, "g")
	for k := messageAt(m.items(), store.LogID(foldRecs(40)[1].id)); index(m.items(), m.pv.sel) < k; {
		keys(m, "j")
	}
	want := plainScreen(m)
	for range 2 {
		m.openMsgMenu(false)
		feed(m, tea.FocusMsg{})
		keys(m, "1")
	}
	if got := plainScreen(m); got != want {
		t.Errorf("not put back:\n%s\nwant\n%s", got, want)
	}
}

// F13, B16: with a box open, p's picture comes into view whole, as without
// one, and stays there.
func TestRefusalBoxPreview(t *testing.T) {
	tried := 0
	for h := 1; h < 30; h++ {
		recs := []rec{picRec(0, "start"), picRec(1, strings.TrimSuffix(strings.Repeat("line\n", h), "\n")),
			picRec(2, "the file", pics("a")...)}
		for i := 3; i < 40; i++ {
			recs = append(recs, picRec(i, fmt.Sprintf("message %d", i)))
		}
		m, _ := picShell(Options{}, 100, 23, recs...)
		keys(m, "esc")
		feed(m, joinEnd(7, "lab", nope))
		keys(m, "g", "space")
		if _, b, top, n := selRows(t, m); index(m.items(), m.pv.sel) != 2 || b < top+n {
			continue
		}
		tried++
		keys(m, "p")
		picAnswer(t, m, pictureSize)
		feed(m, tea.FocusMsg{})
		if a, b, top, n := selRows(t, m); a < top || b >= top+n || !m.boxDrawn() {
			t.Errorf("%d lines above: rows %d to %d, the view from %d has %d:\n%s", h, a, b, top, n, plainScreen(m))
		}
	}
	if tried == 0 {
		t.Error("Space never left only the start of the file's message in view")
	}
}

// F13: Enter, Esc and a tap that the box takes, or ignores in its first
// settleTime, leave the wait for a followed link's message: it is selected
// when it comes. Another key ends the wait, as without a box.
func TestRefusalKeysKeepLinkWait(t *testing.T) {
	for name, state := range waitStates(t) {
		for _, early := range []bool{true, false} {
			for _, k := range []string{"enter", "esc", "ctrl+j", "tap", "k"} {
				t.Run(fmt.Sprintf("%s/%s, early %v", name, k, early), func(t *testing.T) {
					ws := state()
					m := ws.m
					ws.now = ws.now.Add(time.Minute) // past the Enter that followed it
					feed(m, joinEnd(7, "lab", nope))
					if !early {
						ws.now = ws.now.Add(settleTime)
					}
					if k == "tap" {
						_, n := m.paneRoom()
						b := m.boxAt(m.boxHeight(n) - 2)
						tap(t, m, b.x+3, b.y+1)
					} else {
						keys(m, k)
					}
					if open := len(m.refusals.list) == 1; open != (early || k == "k") {
						t.Fatalf("boxes %q", refusals(m))
					}
					if waits := m.msgWait != nil; waits != (k != "k") {
						t.Fatalf("waits %v", waits)
					}
					feed(m, waitOps(0, manyRecs(9)...))
					if got := ws.sel() == store.LogID(msgID(5)) && m.msgWait == nil; got != (k != "k") {
						t.Errorf("selected %d, waits %v", ws.sel(), m.msgWait != nil)
					}
				})
			}
		}
	}
}

// F2, F6: a reaction that may have been done and whose join was refused
// keeps its row, which says that the join was what failed, as an edit's
// does: with an error, the client's own, and no answer.
func TestReactionKeptJoinRefusedRow(t *testing.T) {
	for name, tc := range map[string]struct {
		err  *proto.Error
		want string
	}{
		"error":        {nope, "could not join #Lab: nope"},
		"client's own": {&proto.Error{Message: client.ErrNoRooms}, "could not join #Lab: this server has no rooms to join or leave"},
		"no answer":    {nil, "could not join #Lab: no reply in 30 s"},
	} {
		t.Run(name, func(t *testing.T) {
			m, _, _ := changeShell(t, Options{}, 120, 30)
			e := labReaction(5)
			e.MayBePosted, e.Failure = true, &client.Failure{Cause: client.JoinRefused, Err: tc.err}
			for _, id := range []store.LogID{labSave(5, client.SaveEdit, client.JoinRefused).Save.Message, store.LogID(at(4, 9, 0))} {
				e.React.Message = id
				feed(m, outboxOf(e))
				o := m.outRowOf(0, e, m.clock())
				want := tc.want
				held := m.reactHeld(0, e)
				if held && o.words != want || !strings.HasSuffix(o.words, want) || len(refusals(m)) != 0 {
					t.Errorf("held %v: words %q, want %q, boxes %q", held, o.words, want, refusals(m))
				}
				if !strings.Contains(plainScreen(m), "could not join #Lab: ") {
					t.Errorf("held %v: no row:\n%s", held, plainScreen(m))
				}
			}
		})
	}
}

// F7, F10: a room write ended by a retry_after says the third one's words,
// never the server's: a /join ended with the write whose join it was
// carries that error, and so may each other end.
func TestRefusalRetryAfterEnds(t *testing.T) {
	slow := &proto.Error{Code: proto.CodeRetryAfter, Message: "slow down"}
	member := func(line string) func(t *testing.T) *Shell {
		return func(t *testing.T) *Shell { m, _, _ := inviteQueued(t, line); return m }
	}
	change := func(line string, f client.RoomFields) func(t *testing.T) *Shell {
		return func(t *testing.T) *Shell { m, _, _ := changeQueued(t, line, f); return m }
	}
	plain := func(*testing.T) *Shell { m, _ := refusalShell(Options{}, 100, 30, quietRec); return m }
	for name, tc := range map[string]struct {
		m   func(t *testing.T) *Shell
		end tea.Msg
	}{
		"join":   {plain, joinEnd(401, "lab", slow)},
		"leave":  {plain, memberMsg(301, "ops", slow)},
		"create": {plain, createEnd(501, "", slow)},
		"nick":   {plain, serverMsg{0, client.OutboxChanged{Names: []client.NameDone{{Key: 201, Name: "Ada", Err: slow}}}}},
		"invite": {member("/invite @carol"), memberEnd(701, true, "carol", slow)},
		"remove": {member("/remove @carol"), memberEnd(701, false, "carol", slow)},
		"rename": {change("/rename x", client.RoomFields{Title: strp("x")}), changeEnd(601, "ops", false, slow)},
		"topic":  {change("/topic x", client.RoomFields{Description: strp("x")}), changeEnd(601, "ops", false, slow)},
	} {
		m := tc.m(t)
		feed(m, tc.end)
		if got := refusals(m); len(got) != 1 || !strings.HasSuffix(got[0], "|"+rateLimitedWords) {
			t.Errorf("%s: %q", name, got)
		}
	}
}
