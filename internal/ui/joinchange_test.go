package ui

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// An edit, a deletion or a new thread joins a room open to read first (slice
// M3.10k2, docs/briefs/M3.10k2.md).

const (
	editQuestion   = "saving joins #Lab, and its members see it: join and save? y/N"
	deleteQuestion = "deleting joins #Lab, and its members see it: join and delete? y/N"
	threadQuestion = "creating it joins #Lab, and its members see it: join and create? y/N"
)

// changeHooks records the edits, deletions and creates, the ones that join
// marked "join ".
type changeHooks struct{ sent []string }

// changeShell is joiningShell with a message of yours in #Lab and a server
// that edits.
func changeShell(t *testing.T, o Options, w, h int) (*Shell, *changeHooks, *joinRec) {
	t.Helper()
	m, _, rec, _ := joiningShell(t, o, w, h)
	got := &changeHooks{}
	hookChanges(m, got)
	srvFrame(m, 0, "Example Chat", "rooms", "history", "command", "reactions", "edit")
	feed(m, labOwn())
	return m, got, rec
}

func hookChanges(m *Shell, got *changeHooks) {
	n := uint64(800)
	say := func(f string, a ...any) (uint64, error) {
		got.sent = append(got.sent, fmt.Sprintf(f, a...))
		n++
		return n, nil
	}
	m.editSave = func(_ int, b store.Message, text string, _ *[]string) (uint64, error) {
		return say("edit %s %s", b.RoomID, text)
	}
	m.editJoin = func(_ int, b store.Message, text string, _ *[]string) (uint64, error) {
		return say("join edit %s %s", b.RoomID, text)
	}
	m.deleteSave = func(_ int, b store.Message) (uint64, error) { return say("delete %s", b.RoomID) }
	m.deleteJoin = func(_ int, b store.Message) (uint64, error) { return say("join delete %s", b.RoomID) }
	m.createRoom = func(_ int, r client.NewRoom) (uint64, error) {
		return say("create %s %s %v", r.Parent, *r.Title, r.Private)
	}
	m.createJoin = func(_ int, r client.NewRoom) (uint64, error) {
		return say("join create %s %s %v", r.Parent, *r.Title, r.Private)
	}
}

// changeAsks starts each change in #Lab, up to its question, from selection
// mode on your message.
var changeAsks = map[string]struct {
	do       func(m *Shell)
	question string
	sent     string
	no       string
}{
	"edit": {func(m *Shell) { keys(m, "e"); m.draft = []rune("new"); keys(m, "enter") },
		editQuestion, "join edit lab new", "nothing sent"},
	"deletion": {func(m *Shell) { keys(m, "d") }, deleteQuestion, "join delete lab", "not deleted"},
	"thread": {func(m *Shell) { keys(m, "t"); m.draft = []rune("Plan"); keys(m, "enter") },
		threadQuestion, "join create lab Plan false", "nothing sent"},
}

// C1 (B1): e and t open with nothing queued, Enter asks and y queues each
// with its join; d asks one question and y queues the deletion with its join.
func TestJoinChangeAsks(t *testing.T) {
	for name, tc := range changeAsks {
		t.Run(name, func(t *testing.T) {
			m, got, rec := changeShell(t, Options{}, 100, 30)
			keys(m, "esc")
			tc.do(m)
			if questionOf(m) != tc.question || len(got.sent) != 0 || len(rec.rooms) != 0 {
				t.Fatalf("asked %q, sent %v", questionOf(m), got.sent)
			}
			joinYes(m)
			if !slices.Equal(got.sent, []string{tc.sent}) || m.edit != nil || m.asking() {
				t.Errorf("sent %v, edit %v, bar %q", got.sent, m.edit, noteText(m))
			}
		})
	}
}

// C2 (B1): Up with up_edits_last edits your newest message; without it, it
// selects.
func TestJoinChangeUp(t *testing.T) {
	m, _, _ := changeShell(t, Options{UpEditsLast: true}, 100, 30)
	if keys(m, "up"); !m.editing() || string(m.draft) != "mine" {
		t.Errorf("edit: mode %v, bar %q", m.top(), noteText(m))
	}
	m, _, _ = changeShell(t, Options{}, 100, 30)
	if keys(m, "up"); m.edit != nil || m.top() != modeSelection {
		t.Errorf("select: mode %v", m.top())
	}
}

// C4 (B3): what waits in the room decides whether a change asks, as for a
// post; a retry never asks.
func TestJoinChangeWhatWaits(t *testing.T) {
	for name, tc := range map[string]struct {
		set  func(m *Shell)
		asks bool
	}{
		"nothing":         {func(*Shell) {}, true},
		"an agreed write": {func(m *Shell) { feed(m, outboxOf(labPost(1, "hello", client.Queued))) }, false},
		"a /join":         {func(m *Shell) { keys(m, "i"); joinLineRun(m, "/join"); keys(m, "esc") }, false},
		"a failed write":  {func(m *Shell) { feed(m, outboxOf(labRefused(1, "hello", nope))) }, true},
		"a confirmed join": {func(m *Shell) {
			m.servers[0].unlisted = map[string]bool{"lab": true}
		}, false},
	} {
		for what, c := range changeAsks {
			t.Run(name+" "+what, func(t *testing.T) {
				m, got, _ := changeShell(t, Options{}, 100, 30)
				keys(m, "esc")
				tc.set(m)
				c.do(m)
				switch {
				case tc.asks && questionOf(m) != c.question:
					t.Errorf("asked %q, sent %v", questionOf(m), got.sent)
				case !tc.asks && what == "deletion" && questionOf(m) != deleteAsk:
					t.Errorf("asked %q", questionOf(m))
				case !tc.asks && what != "deletion" && (m.asking() || len(got.sent) != 1):
					t.Errorf("asked %q, sent %v", questionOf(m), got.sent)
				}
			})
		}
	}
	t.Run("Enter", func(t *testing.T) {
		m, _, _ := changeShell(t, Options{}, 100, 30)
		var retried []uint64
		m.retryJoin = func(_ int, k uint64, _ client.RetryFor) bool { retried = append(retried, k); return true }
		feed(m, outboxOf(labSave(5, client.SaveEdit, client.JoinRefused)))
		keys(m, "esc", "enter")
		if m.asking() || !slices.Equal(retried, []uint64{5}) {
			t.Errorf("asked %q, retried %v:\n%s", questionOf(m), retried, plainScreen(m))
		}
	})
}

// labSave is a failed save of your message in #Lab.
func labSave(key uint64, kind client.SaveKind, cause client.FailCause) client.OutboxEntry {
	return client.OutboxEntry{Key: key, Method: proto.MethodMessage, State: client.Failed, Joins: true,
		Save:    &client.SaveInfo{Kind: kind, Message: store.LogID(at(4, 15, 3)), From: "lab", Text: "edited"},
		Failure: &client.Failure{Cause: cause, Err: nope}}
}

// C5 (B3): d while a join is on its way asks the plain question; the join
// refused before y, the join question follows; asked in a joined room, left
// meanwhile, it goes.
func TestJoinChangePlainDelete(t *testing.T) {
	lab := roomsPut(0, client.Room{ID: "lab", Title: "Lab"})
	for name, tc := range map[string]struct {
		msgs []tea.Msg
		say  string
		sent []string
		asks string
	}{
		"that join refused": {msgs: []tea.Msg{refusedEv([]client.OutboxEntry{labRefused(1, "hello", nope)}, client.JoinFailed{Room: "lab", Post: true, Err: nope})}, asks: deleteQuestion},
		"not live":          {msgs: []tea.Msg{serverMsg{0, client.StateChanged{State: client.Backoff}}}, say: "! not connected, nothing sent"},
		"joined and left":   {msgs: []tea.Msg{lab, roomsLeave(0, "lab")}, say: noLonger},
		"joined meanwhile":  {msgs: []tea.Msg{lab}, sent: []string{"delete lab"}},
		"nothing":           {sent: []string{"join delete lab"}},
	} {
		t.Run(name, func(t *testing.T) {
			m, got, _ := changeShell(t, Options{}, 100, 30)
			keys(m, "esc")
			feed(m, outboxOf(labPost(1, "hello", client.Queued)))
			keys(m, "d")
			if questionOf(m) != deleteAsk {
				t.Fatalf("asked %q", questionOf(m))
			}
			feed(m, tc.msgs...)
			keys(m, "y")
			if tc.asks != "" {
				if questionOf(m) != tc.asks || len(got.sent) != 0 {
					t.Errorf("asked %q, sent %v", questionOf(m), got.sent)
				}
				return
			}
			if !slices.Equal(got.sent, tc.sent) || (tc.say != "" && noteText(m) != tc.say) {
				t.Errorf("sent %v, bar %q", got.sent, noteText(m))
			}
		})
	}
	t.Run("a joined room left meanwhile", func(t *testing.T) {
		m, got, _ := changeShell(t, Options{}, 100, 30)
		feed(m, lab)
		keys(m, "esc", "d")
		feed(m, roomsLeave(0, "lab"))
		keys(m, "y")
		if !slices.Equal(got.sent, []string{"delete lab"}) {
			t.Errorf("sent %v, bar %q", got.sent, noteText(m))
		}
	})
}

// C6 (B4): the three questions, long at 100 columns and short at 44, and at
// 30 with a long title y/N whole.
func TestJoinChangeGolden(t *testing.T) {
	for _, name := range []string{"edit", "deletion", "thread"} {
		for _, w := range []int{100, 44} {
			t.Run(fmt.Sprintf("%s-%d", name, w), func(t *testing.T) {
				m, _, _ := changeShell(t, Options{}, w, 14)
				keys(m, "esc")
				changeAsks[name].do(m)
				checkGrid(t, m, w, 14)
				golden.RequireEqual(t, screen(m))
			})
		}
		t.Run(name+"-long title", func(t *testing.T) {
			m, _, _ := changeShell(t, Options{}, 30, 14)
			m.peek.room = newRoom(client.Room{ID: "lab", Title: strings.Repeat("abcdefgh", 10)})
			m.reorder()
			keys(m, "esc")
			changeAsks[name].do(m)
			if bar := lastRow(m); !strings.Contains(bar, "y/N") || !strings.Contains(bar, "…") {
				t.Errorf("bar %q", bar)
			}
		})
	}
}

// C7 (B3, B5): a no says its words, queues nothing and keeps the text,
// cursor and selection; y is ignored for the first 500 ms.
func TestJoinChangeNo(t *testing.T) {
	for name, tc := range changeAsks {
		t.Run(name, func(t *testing.T) {
			m, got, rec := changeShell(t, Options{}, 100, 30)
			keys(m, "esc")
			tc.do(m)
			draft, back, sel := string(m.draft), m.back, m.pv.sel
			keys(m, "y")
			if !m.asking() || len(got.sent) != 0 {
				t.Fatalf("y at once: sent %v", got.sent)
			}
			step(m, settleTime)
			keys(m, "n")
			if m.asking() || noteText(m) != tc.no || len(got.sent)+len(rec.rooms) != 0 {
				t.Fatalf("bar %q, sent %v", noteText(m), got.sent)
			}
			if string(m.draft) != draft || m.back != back || m.pv.sel != sel || name != "deletion" && !m.asideOpen() {
				t.Errorf("draft %q, back %d, sel %v", string(m.draft), m.back, m.pv.sel)
			}
		})
	}
}

// labOwnDeleted is labOwn with the message deleted since.
func labOwnDeleted() serverMsg {
	st := store.New(store.Config{History: true})
	st.ApplyMessage([]byte(rec{id: at(4, 15, 3), from: "lars", name: "Lars", text: "mine", room: "lab"}.json()))
	st.ApplyMessage([]byte(`{"log_id":"` + fmt.Sprint(at(4, 15, 4)) + `","message_id":"` + fmt.Sprint(at(4, 15, 3)) + `","room_id":"lab","deleted":true,"from":{"user_id":"lars"}}`))
	return serverMsg{0, roomViewOf(st, "lab", "lars")}
}

// C8 (B6): refusals before the question; e and t open while not live and
// Enter keeps the text; an unchanged and an empty edit ask nothing; a message
// deleted meanwhile is refused at Enter and at y.
func TestJoinChangeRefusedFirst(t *testing.T) {
	gone := func(m *Shell) { feed(m, labOwnDeleted()) }
	offline := func(m *Shell) { feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}}) }
	signedOut := func(m *Shell) { feed(m, serverMsg{0, client.StateChanged{State: client.Closed}}) }
	noRooms := func(m *Shell) { srvFrame(m, 0, "Example Chat", "history", "edit") }
	streaming := func(m *Shell) {
		st := store.New(store.Config{History: true})
		st.ApplyMessage([]byte(rec{id: at(4, 15, 3), log: at(4, 15, 4), from: "lars", name: "Lars", room: "lab", extra: map[string]any{"body": map[string]any{
			"text": "mine", "embeds": []any{map[string]any{"embed_id": "embed_1", "kind": "append"}}}}}.json()))
		feed(m, serverMsg{0, roomViewOf(st, "lab", "lars")})
	}
	pending := func(kind client.SaveKind) func(m *Shell) {
		return func(m *Shell) {
			e := labSave(5, kind, client.JoinRefused)
			e.State, e.Failure = client.Queued, nil
			feed(m, outboxOf(e))
		}
	}
	both := func(fs ...func(m *Shell)) func(m *Shell) {
		return func(m *Shell) {
			for _, f := range fs {
				f(m)
			}
		}
	}
	for name, tc := range map[string]struct {
		set func(m *Shell)
		key string
		say string
	}{
		"d not live":     {offline, "d", "! not connected, nothing sent"},
		"e signed out":   {signedOut, "e", "! Example Chat is not signed in: nothing sent"},
		"t no rooms":     {noRooms, "t", "Example Chat has no rooms"},
		"e no edit":      {func(m *Shell) { srvFrame(m, 0, "Example Chat", "rooms", "history") }, "e", "this server doesn't allow editing"},
		"d someones":     {func(m *Shell) { feed(m, labMsgs()) }, "d", "can't delete someone else's message"},
		"e of a deleted": {gone, "e", "can't edit a deleted message"},
		"e streaming":    {streaming, "e", "still streaming; edit when it ends"},
		"e saving":       {pending(client.SaveEdit), "e", "still saving your edit"},
		"d saving":       {pending(client.SaveEdit), "d", "still saving your edit"},
		"d deleting":     {pending(client.SaveDelete), "d", "still deleting this message"},
		// Two at once: the first of B6's order says it.
		"d someones, not live":     {both(func(m *Shell) { feed(m, labMsgs()) }, offline), "d", "can't delete someone else's message"},
		"d of a deleted, not live": {both(gone, offline), "d", "already deleted"},
		"d saving, not live":       {both(pending(client.SaveEdit), offline), "d", "still saving your edit"},
		"e streaming, signed out":  {both(streaming, signedOut), "e", "still streaming; edit when it ends"},
		"e saving, no rooms":       {both(pending(client.SaveEdit), noRooms), "e", "still saving your edit"},
		"d signed out, no rooms":   {both(noRooms, signedOut), "d", "! Example Chat is not signed in: nothing sent"},
		"d no rooms, not live":     {both(noRooms, offline), "d", "Example Chat has no rooms"},
	} {
		t.Run(name, func(t *testing.T) {
			m, got, _ := changeShell(t, Options{}, 100, 30)
			tc.set(m)
			keys(m, "esc")
			if it := m.selItem(); it != nil && it.out != nil {
				keys(m, "k") // the message, above its save's row
			}
			keys(m, tc.key)
			if m.asking() || m.edit != nil || noteText(m) != tc.say || len(got.sent) != 0 {
				t.Errorf("asked %q, bar %q, edit %v", questionOf(m), noteText(m), m.edit)
			}
		})
	}
	for _, key := range []string{"e", "t"} {
		t.Run(key+" while not live", func(t *testing.T) {
			m, got, _ := changeShell(t, Options{}, 100, 30)
			offline(m)
			keys(m, "esc", key)
			m.draft = []rune("new")
			keys(m, "enter")
			if !m.asideOpen() || string(m.draft) != "new" || noteText(m) != "! not connected, nothing sent" || len(got.sent) != 0 || m.asking() {
				t.Errorf("bar %q, draft %q", noteText(m), string(m.draft))
			}
		})
	}
	for name, text := range map[string]string{"unchanged": "mine", "empty": ""} {
		t.Run(name, func(t *testing.T) {
			m, got, _ := changeShell(t, Options{}, 100, 30)
			keys(m, "esc", "e")
			m.draft = []rune(text)
			keys(m, "enter")
			if m.asking() || len(got.sent) != 0 {
				t.Errorf("asked %q, sent %v", questionOf(m), got.sent)
			}
		})
	}
	for _, when := range []string{"at Enter", "at y"} {
		t.Run("deleted "+when, func(t *testing.T) {
			m, got, _ := changeShell(t, Options{}, 100, 30)
			keys(m, "esc", "e")
			m.draft = []rune("new")
			if when == "at Enter" {
				gone(m)
				keys(m, "enter")
			} else {
				keys(m, "enter")
				gone(m)
				joinYes(m)
			}
			if !m.editing() || noteText(m) != editDeleted || len(got.sent) != 0 {
				t.Errorf("bar %q, sent %v", noteText(m), got.sent)
			}
		})
	}
}

// C9 (B3, B6, B17): what happens at y as the state changes while it asks.
func TestJoinChangeAtY(t *testing.T) {
	state := func(s client.State) tea.Msg { return serverMsg{0, client.StateChanged{State: s}} }
	lab := roomsPut(0, client.Room{ID: "lab", Title: "Lab"})
	eve := serverMsg{0, client.SignedIn{You: proto.User{UserID: "eve", Name: proto.Some("Eve")}}}
	for name, tc := range map[string]struct {
		msgs   []tea.Msg
		say    string
		direct bool // goes with no join
	}{
		"not live":         {msgs: []tea.Msg{state(client.Backoff)}, say: "! not connected, nothing sent"},
		"joined meanwhile": {msgs: []tea.Msg{lab}, direct: true},
		"joined, not live": {msgs: []tea.Msg{lab, state(client.Backoff)}, direct: true},
		"another account":  {msgs: []tea.Msg{eve}, say: otherAccount},
		"a new user_id":    {msgs: []tea.Msg{serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "lars2"}, Previous: "lars", SameAccount: true}}}, say: otherAccount},
		"out of view":      {msgs: []tea.Msg{lab, roomsLeave(0, "lab")}, say: noLonger},
	} {
		for what, c := range changeAsks {
			t.Run(name+" "+what, func(t *testing.T) {
				m, got, _ := changeShell(t, Options{}, 100, 30)
				feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "lars"}}}, labOwn())
				keys(m, "esc")
				c.do(m)
				feed(m, tc.msgs...)
				joinYes(m)
				if tc.direct {
					want := strings.TrimPrefix(c.sent, "join ")
					if !slices.Equal(got.sent, []string{want}) {
						t.Errorf("sent %v, want %q, bar %q", got.sent, want, noteText(m))
					}
					return
				}
				if len(got.sent) != 0 || noteText(m) != tc.say {
					t.Errorf("sent %v, bar %q, want %q", got.sent, noteText(m), tc.say)
				}
			})
		}
	}
}

// C9 (B6): the message deleted while a deletion asks: nothing is joined. (An
// edit's is in TestJoinChangeRefusedFirst.)
func TestJoinChangeDeletedAtY(t *testing.T) {
	m, got, rec := changeShell(t, Options{}, 100, 30)
	keys(m, "esc")
	changeAsks["deletion"].do(m)
	feed(m, labOwnDeleted())
	joinYes(m)
	if len(got.sent)+len(rec.rooms) != 0 || noteText(m) != "already deleted" {
		t.Errorf("sent %v, bar %q", got.sent, noteText(m))
	}
}

// A failed edit whose message was moved here since: y joins the room asked
// about, the one in view, never the one the failed edit was made in.
func TestJoinChangeMovedFailedEdit(t *testing.T) {
	m, got, _ := changeShell(t, Options{}, 100, 30)
	e := labSave(5, client.SaveEdit, client.Rejected)
	e.Save.From, e.Joins = "general", false
	m.servers[0].saveBases = map[uint64]store.Message{5: {ID: e.Save.Message, Log: e.Save.Message, RoomID: "general"}}
	feed(m, outboxOf(e))
	keys(m, "esc", "e", "enter")
	if questionOf(m) != editQuestion {
		t.Fatalf("asked %q, bar %q", questionOf(m), noteText(m))
	}
	joinYes(m)
	if !slices.Equal(got.sent, []string{"join edit lab edited"}) {
		t.Errorf("sent %v", got.sent)
	}
	if !slices.Contains(slices.Collect(maps.Values(m.servers[0].agreed)), "lab") {
		t.Errorf("agreed %v", m.servers[0].agreed)
	}
}

// A refused edit that holds nothing does not hide the join on its way behind
// it: the next message asks nothing. One that holds the queue does.
func TestJoinComingPastRefusedEdit(t *testing.T) {
	for _, free := range []bool{true, false} {
		m, _, _ := changeShell(t, Options{}, 100, 30)
		e := labSave(5, client.SaveEdit, client.Rejected)
		e.HoldsNothing = free
		if !m.asksJoin(labRef) {
			t.Fatal("asks nothing with nothing on its way")
		}
		feed(m, outboxOf(e))
		if !m.asksJoin(labRef) {
			t.Errorf("free %v: the refused edit counts as a join on its way", free)
		}
		feed(m, outboxOf(e, labPost(6, "one", client.Queued)))
		if got := m.asksJoin(labRef); got == free {
			t.Errorf("free %v: asks to join %v", free, got)
		}
	}
}

// `e edit again` on a failed edit's own row is refused as `e` on the message
// is, before the failed edit is discarded (B6).
func TestJoinChangeEditAgainRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		set func(m *Shell)
		say string
	}{
		"no rooms": {func(m *Shell) { srvFrame(m, 0, "Example Chat", "history", "edit") }, "Example Chat has no rooms"},
		"ended":    {func(m *Shell) { feed(m, serverMsg{0, client.StateChanged{State: client.Closed}}) }, "! Example Chat is not signed in: nothing sent"},
	} {
		for _, on := range []string{"row", "message"} {
			t.Run(name+" "+on, func(t *testing.T) {
				m, _, _ := changeShell(t, Options{}, 100, 30)
				feed(m, outboxOf(labSave(5, client.SaveEdit, client.JoinRefused)))
				tc.set(m)
				keys(m, "esc")
				if on == "message" {
					keys(m, "k")
				}
				if it := m.selItem(); it == nil || (it.out != nil) != (on == "row") {
					t.Fatalf("selected %+v", it)
				}
				keys(m, "e")
				if m.edit != nil || noteText(m) != tc.say || len(m.servers[0].outbox) != 1 || m.servers[0].discarded[5] {
					t.Errorf("edit %v, bar %q, outbox %v", m.edit, noteText(m), m.servers[0].outbox)
				}
			})
		}
	}
}

// openThread puts the thread t-1 of parent, not joined, in view, open to
// read.
func openThread(t *testing.T, m *Shell, parent string) {
	t.Helper()
	m.putPeek(roomRef{0, "t-1"}, client.NotJoinedRoom{ID: "t-1", Title: "Deploy"})
	m.peek.room = newRoom(client.Room{ID: "t-1", Title: "Deploy", Parent: parent})
	m.reorder()
	st := store.New(store.Config{History: true})
	st.ApplyMessage([]byte(rec{id: at(4, 15, 0), from: "bob", name: "Bob", text: "start here", room: "t-1"}.json()))
	feed(m, serverMsg{0, roomViewOf(st, "t-1", "lars")})
}

// C12 (B8): t from a thread open to read: in a joined room's thread no
// question and no join, queued also while reconnecting; else refused at t and
// at Enter.
func TestJoinChangeThreadFromThread(t *testing.T) {
	t.Run("room joined", func(t *testing.T) {
		m, got, _ := changeShell(t, Options{}, 100, 30)
		openThread(t, m, "general")
		feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
		keys(m, "esc", "t")
		m.draft = []rune("Plan")
		keys(m, "enter")
		if m.asking() || !slices.Equal(got.sent, []string{"create general Plan false"}) || !m.reading() {
			t.Errorf("sent %v, bar %q", got.sent, noteText(m))
		}
	})
	t.Run("room not joined", func(t *testing.T) {
		m, got, _ := changeShell(t, Options{}, 100, 30)
		openThread(t, m, "lab")
		keys(m, "esc", "t")
		if m.edit != nil || noteText(m) != strandedText {
			t.Errorf("t: bar %q", noteText(m))
		}
		if len(got.sent) != 0 {
			t.Errorf("sent %v", got.sent)
		}
	})
	t.Run("room left since t", func(t *testing.T) {
		m, got, _ := changeShell(t, Options{}, 100, 30)
		openThread(t, m, "general")
		keys(m, "esc", "t")
		m.draft = []rune("Plan")
		feed(m, roomsLeave(0, "general"))
		keys(m, "enter")
		if !m.titling() || noteText(m) != strandedText || len(got.sent) != 0 {
			t.Errorf("Enter: bar %q, sent %v", noteText(m), got.sent)
		}
	})
}

// C13, C14 (B9, B10): the new thread's words when its join fails, the last
// one's of two, whatever else failed.
func TestJoinChangeThreadFails(t *testing.T) {
	m, _, _ := changeShell(t, Options{}, 100, 30)
	keys(m, "esc")
	changeAsks["thread"].do(m)
	joinYes(m)
	done := client.RoomSetDone{Key: 801, Create: true, JoinRoom: "lab", Err: nope}
	feed(m, serverMsg{0, client.OutboxChanged{Last: 801, RoomSets: []client.RoomSetDone{done},
		JoinsFailed: []client.JoinFailed{{Room: "lab", Creates: 1, Reactions: 1, Edit: true, Err: nope}}}})
	want := []string{"not created: #Lab › Plan||could not join #Lab: " + m.errWords(nope)}
	if got := refusals(m); !slices.Equal(got, want) || m.notice != nil {
		t.Errorf("boxes %q, bar %q, want %q", got, noteText(m), want)
	}
	if m.jf != nil || len(m.servers[0].outbox) != 0 || len(m.servers[0].cmds) != 0 || !slices.Contains(m.historyHere(), "/thread Plan") {
		t.Errorf("follow %v, history %v", m.jf, m.historyHere())
	}
	two := []client.RoomSetDone{done, {Key: 802, Create: true, JoinRoom: "lab", JoinNoReply: true, Err: &proto.Error{}}}
	feed(m, serverMsg{0, client.OutboxChanged{Last: 802, RoomSets: two}})
	if got := refusals(m); len(got) != 3 || !strings.HasSuffix(got[2], "|could not join #Lab: no reply in 30 s") {
		t.Errorf("two: %q", got)
	}
	// A server's own error with no code and no words is no missing answer.
	odd := client.RoomSetDone{Key: 804, Create: true, JoinRoom: "lab", Err: &proto.Error{}}
	feed(m, serverMsg{0, client.OutboxChanged{Last: 804, RoomSets: []client.RoomSetDone{odd}}})
	if got := noteText(m); !strings.HasSuffix(got, "could not join #Lab: error 0") {
		t.Errorf("an empty error: %q", got)
	}
	noRooms := client.RoomSetDone{Key: 803, Create: true, Err: &proto.Error{Message: client.ErrNoRooms}}
	feed(m, serverMsg{0, client.OutboxChanged{Last: 803, RoomSets: []client.RoomSetDone{noRooms}}})
	if got := noteText(m); !strings.HasSuffix(got, "Example Chat has no rooms") {
		t.Errorf("no rooms: %q", got)
	}
}

// C15 (B11): a refused join's row, words and keys, under the message and at
// the room's bottom.
func TestJoinChangeFailedRows(t *testing.T) {
	for name, tc := range map[string]struct {
		kind   client.SaveKind
		msg    int
		keys   string
		bottom string
	}{
		"edit":     {client.SaveEdit, 0, "R retry · d discard · e edit again", "R retry · d discard · e edit again"},
		"deletion": {client.SaveDelete, 0, "R retry · d discard", "d discard"},
	} {
		t.Run(name, func(t *testing.T) {
			m, _, _ := changeShell(t, Options{}, 120, 30)
			e := labSave(5, tc.kind, client.JoinRefused)
			feed(m, outboxOf(e))
			o := m.outRowOf(0, e, m.clock())
			if o.words != "could not join #Lab: "+m.errWords(nope) || o.keys != tc.keys {
				t.Errorf("words %q, keys %q", o.words, o.keys)
			}
			if !strings.Contains(plainScreen(m), "could not join #Lab") {
				t.Errorf("no row:\n%s", plainScreen(m))
			}
			e.Save.Message = store.LogID(at(4, 9, 0)) // not held
			if o := m.outRowOf(0, e, m.clock()); o.keys != tc.bottom || o.retry != (tc.kind == client.SaveEdit) {
				t.Errorf("bottom keys %q, retry %v", o.keys, o.retry)
			}
		})
	}
}

// C18 (B12): with another room in view the bar says so; the row is there when
// the room is opened again.
func TestJoinChangeAway(t *testing.T) {
	for name, tc := range map[string]struct {
		kind client.SaveKind
		f    client.JoinFailed
		say  string
	}{
		"edit":     {client.SaveEdit, client.JoinFailed{Room: "lab", Edit: true, Err: nope}, "not saved: could not join #Lab: "},
		"deletion": {client.SaveDelete, client.JoinFailed{Room: "lab", Delete: true, Err: nope}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			m, _, _ := changeShell(t, Options{}, 100, 30)
			keys(m, "esc")
			changeAsks[name].do(m)
			joinYes(m)
			keys(m, "esc", "i", "alt+1")
			e := labSave(801, tc.kind, client.JoinRefused)
			if tc.kind == client.SaveDelete {
				// A deletion ends with its join: a box, and no words in
				// the bar (F6).
				ev := refusedEv(nil, tc.f)
				endsAs(&ev, e)
				feed(m, ev)
				if got := refusals(m); len(got) != 1 || !strings.HasPrefix(got[0], "not deleted|") || noteText(m) != "" {
					t.Errorf("boxes %q, bar %q", got, noteText(m))
				}
				return
			}
			feed(m, refusedEv([]client.OutboxEntry{e}, tc.f))
			if got := noteText(m); got != tc.say+m.errWords(nope) {
				t.Errorf("bar %q", got)
			}
			if strings.Contains(plainScreen(m), "could not join #Lab:\n") || len(m.postsAt(m.cur)) != 0 {
				t.Errorf("a row here:\n%s", plainScreen(m))
			}
			openFirstNotJoined(m)
			feed(m, labOwn(), readingEv("lab", client.ReadUpToDate))
			if len(m.postsAt(labRef)) != 1 || !strings.Contains(plainScreen(m), "could not join #Lab") {
				t.Errorf("no row:\n%s", plainScreen(m))
			}
		})
	}
}

// C19 (B13): the row under the message says joining, with only d.
func TestJoinChangeJoiningRow(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind client.SaveKind
	}{{"edit", client.SaveEdit}, {"delete", client.SaveDelete}} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _ := changeShell(t, Options{}, 80, 14)
			e := labSave(5, tc.kind, client.JoinRefused)
			e.State, e.Failure, e.Joining = client.Queued, nil, true
			feed(m, outboxOf(e))
			o := m.outRowOf(0, e, m.clock())
			if o.words != "joining #Lab…" || o.keys != "d discard" {
				t.Errorf("words %q, keys %q", o.words, o.keys)
			}
			checkGrid(t, m, 80, 14)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// C20 (B14): a left edit and deletion offer a retry, which joins with no
// question; a left move only d.
func TestJoinChangeLeft(t *testing.T) {
	for name, tc := range map[string]struct {
		kind  client.SaveKind
		retry bool
	}{"edit": {client.SaveEdit, true}, "deletion": {client.SaveDelete, true}, "move": {client.SaveMove, false}} {
		t.Run(name, func(t *testing.T) {
			m, _, _ := changeShell(t, Options{}, 120, 30)
			var retried []uint64
			m.retryJoin = func(_ int, k uint64, _ client.RetryFor) bool { retried = append(retried, k); return true }
			e := labSave(5, tc.kind, client.Rejected)
			e.Joins = false
			feed(m, outboxOf(e))
			o := m.outRowOf(0, e, m.clock())
			if o.retry != tc.retry || !tc.retry && o.keys != "d discard" {
				t.Errorf("retry %v, keys %q", o.retry, o.keys)
			}
			keys(m, "up", "enter")
			if m.asking() || (len(retried) == 1) != tc.retry {
				t.Errorf("asked %q, retried %v", questionOf(m), retried)
			}
		})
	}
}

// C20 (B14): a command left in the room offers only d too. A left edit shown
// in the server's first room, its own not open, is sent by Enter with no join.
func TestJoinChangeLeftElsewhere(t *testing.T) {
	m, _, _ := changeShell(t, Options{}, 120, 30)
	cmd := client.OutboxEntry{Key: 5, Method: proto.MethodCommand, State: client.Failed,
		Command: client.Command{RoomID: "lab", Text: "/kick bob"}, Failure: &client.Failure{Cause: client.Rejected, Err: nope}}
	feed(m, outboxOf(cmd))
	if o := m.outRowOf(0, cmd, m.clock()); o.retry || o.edit || o.keys != "d discard" {
		t.Errorf("command: retry %v, keys %q", o.retry, o.keys)
	}

	m, _, _ = changeShell(t, Options{}, 120, 30)
	var plain, joined []uint64
	m.retrySend = func(_ int, k uint64, _ client.RetryFor) bool { plain = append(plain, k); return true }
	m.retryJoin = func(_ int, k uint64, _ client.RetryFor) bool { joined = append(joined, k); return true }
	e := labSave(5, client.SaveEdit, client.Rejected)
	e.Joins = false
	feed(m, outboxOf(e))
	keys(m, "alt+1")
	if first, _ := m.firstRoom(0); m.cur != first || m.cur == labRef {
		t.Fatalf("view %v", m.cur)
	}
	keys(m, "up", "enter")
	if m.asking() || !slices.Equal(plain, []uint64{5}) || len(joined) != 0 {
		t.Errorf("asked %q, sent %v, joined %v:\n%s", questionOf(m), plain, joined, plainScreen(m))
	}
}

// C21 (B15): the EDIT and title bars take the not joined line's row, also
// under 8 rows; no posting joins, no typing.
func TestJoinChangeBar(t *testing.T) {
	for _, key := range []string{"e", "t"} {
		for _, h := range []int{14, 7} {
			t.Run(fmt.Sprintf("%s/%d", key, h), func(t *testing.T) {
				m, _, _ := changeShell(t, Options{}, 80, h)
				var typing []string
				m.setTyping = func(_ int, r string) { typing = append(typing, r) }
				keys(m, "esc", key)
				m.draft = nil
				keys(m, "x")
				p := plainScreen(m)
				if !strings.Contains(p, "(Esc cancels)") || strings.Contains(p, "not joined") || strings.Contains(p, "posting joins") || len(typing) != 0 {
					t.Errorf("typing %v:\n%s", typing, p)
				}
				keys(m, "ctrl+u")
				if p := plainScreen(m); strings.Contains(p, "posting joins") {
					t.Errorf("hint:\n%s", p)
				}
				checkGrid(t, m, 80, h)
				if h == 14 {
					golden.RequireEqual(t, screen(m))
				}
				keys(m, "esc")
				if h == 14 && !strings.Contains(plainScreen(m), "not joined") {
					t.Errorf("line not back:\n%s", plainScreen(m))
				}
			})
		}
	}
}

// C22 (B16, B17): an open edit and title stay with the room across a switch
// and a join; a sign-out ends the one in view; one that comes back under
// another user_id ends.
func TestJoinChangeKept(t *testing.T) {
	for _, key := range []string{"e", "t"} {
		lost := "your edit in #Lab ended, not saved"
		if key == "t" {
			lost = "your thread title in #Lab was not used"
		}
		open := func(t *testing.T) *Shell {
			m, _, _ := changeShell(t, Options{}, 100, 30)
			feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "lars"}}}, labOwn())
			keys(m, "esc", key)
			m.draft = []rune("new")
			return m
		}
		t.Run(key+" away and back", func(t *testing.T) {
			m := open(t)
			keys(m, "alt+1")
			if m.cur == labRef || m.edit != nil {
				t.Fatalf("view %v, edit %v", m.cur, m.edit)
			}
			openFirstNotJoined(m)
			if !m.asideOpen() || string(m.draft) != "new" {
				t.Errorf("back: draft %q, bar %q", string(m.draft), noteText(m))
			}
		})
		t.Run(key+" joined meanwhile", func(t *testing.T) {
			m := open(t)
			feed(m, roomsPut(0, client.Room{ID: "lab", Title: "Lab"}))
			if !m.asideOpen() || string(m.draft) != "new" {
				t.Errorf("draft %q", string(m.draft))
			}
			feed(m, roomsLeave(0, "lab"))
			if m.edit != nil {
				t.Errorf("a joined room's stays when it goes")
			}
		})
		t.Run(key+" signed out", func(t *testing.T) {
			m := open(t)
			feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}})
			if m.edit != nil || noteText(m) != lost {
				t.Errorf("edit %v, bar %q", m.edit, noteText(m))
			}
		})
		t.Run(key+" renamed, then signed out", func(t *testing.T) {
			m := open(t)
			feed(m, listing(0, client.NotJoinedRoom{ID: "lab", Title: "Infra"}))
			feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}})
			if want := strings.Replace(lost, "#Lab", "#Infra", 1); m.edit != nil || noteText(m) != want {
				t.Errorf("bar %q, want %q", noteText(m), want)
			}
		})
		// Begun while the room was joined, it is named as one begun there is.
		parked := func(t *testing.T) *Shell {
			t.Helper()
			m, _, _ := changeShell(t, Options{}, 100, 30)
			feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "lars"}}}, labOwn(),
				roomsPut(0, client.Room{ID: "lab", Title: "Lab"}), labOwn())
			keys(m, "esc", key)
			if m.reading() || m.edit == nil || m.edit.peek {
				t.Fatalf("not opened in a joined room: %q", noteText(m))
			}
			m.draft = []rune("new")
			keys(m, "alt+1")
			feed(m, roomsLeave(0, "lab"), listing(0, client.NotJoinedRoom{ID: "lab", Title: "Lab"}))
			openFirstNotJoined(m)
			if !m.reading() || !m.asideOpen() || string(m.draft) != "new" {
				t.Fatalf("not back: view %v, draft %q", m.cur, string(m.draft))
			}
			return m
		}
		t.Run(key+" from when it was joined, signed out", func(t *testing.T) {
			m := parked(t)
			feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}})
			if m.edit != nil || noteText(m) != lost {
				t.Errorf("edit %v, bar %q", m.edit, noteText(m))
			}
		})
		t.Run(key+" from when it was joined, renamed, then signed out", func(t *testing.T) {
			m := parked(t)
			feed(m, listing(0, client.NotJoinedRoom{ID: "lab", Title: "Infra"}))
			feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}})
			if want := strings.Replace(lost, "#Lab", "#Infra", 1); m.edit != nil || noteText(m) != want {
				t.Errorf("bar %q, want %q", noteText(m), want)
			}
		})
		t.Run(key+" another user_id", func(t *testing.T) {
			m := open(t)
			keys(m, "alt+1")
			m.servers[0].youID = "eve"
			openFirstNotJoined(m)
			if m.edit != nil || noteText(m) != lost {
				t.Errorf("edit %v, bar %q", m.edit, noteText(m))
			}
		})
	}
}

// The `@` people in a room open to read: an edit lists them whatever its text
// starts with, as in a joined room, since a / line is text there. A title
// lists none, and a / line that is a command, under a reply too, nobody.
func TestJoinChangeAtList(t *testing.T) {
	for _, tc := range []struct {
		keys  []string
		draft string
		want  int
	}{
		{[]string{"esc", "e"}, "/deploy is done @bo", 1},
		{[]string{"esc", "e"}, "/remove @bo", 1},
		{[]string{"esc", "e"}, "//x @bo", 1},
		{[]string{"esc", "e"}, "hi @bo", 1},
		{[]string{"esc", "t"}, "/deploy @bo", 0},
		{[]string{"esc", "t"}, "hi @bo", 0},
		{[]string{"esc", "r"}, "/kick @bo", 0},
		{[]string{"esc", "r"}, "hi @bo", 1},
		{[]string{"esc", "e", "esc", "i"}, "/kick @bo", 0},
		{nil, "/kick @bo", 0},
	} {
		t.Run(strings.Join(append(tc.keys, tc.draft), " "), func(t *testing.T) {
			m, _, _ := changeShell(t, Options{}, 100, 30)
			keys(m, tc.keys...)
			m.draft, m.back = nil, 0
			keys(m, typed(tc.draft)...)
			if !m.reading() || string(m.draft) != tc.draft {
				t.Fatalf("view %v, draft %q", m.cur, string(m.draft))
			}
			s := m.compSet()
			if len(s.rows) != tc.want || tc.want > 0 && s.kind != kindPerson {
				t.Fatalf("%d rows of kind %v, want %d", len(s.rows), s.kind, tc.want)
			}
			if tc.want > 0 {
				keys(m, "enter")
				if want := tc.draft + "b "; string(m.draft) != want {
					t.Errorf("chosen: %q, want %q", string(m.draft), want)
				}
			}
		})
	}
}

// C23 (S-M11): a hostile title and refusal reach the screen only sanitized.
func TestJoinChangeHostile(t *testing.T) {
	bad := "x" + hostile.Bidi + hostile.C0 + hostile.Escapes
	check := func(t *testing.T, m *Shell, name string) {
		t.Helper()
		out := screen(m)
		hostile.Check(t, name, out, hostile.Styles(out))
		if !strings.Contains(plainScreen(m), "NAME") {
			t.Errorf("%s: no marker:\n%s", name, plainScreen(m))
		}
	}
	refusal := &proto.Error{Code: proto.CodeDenied, Message: bad + "NAME"}
	for what, c := range changeAsks {
		t.Run(what, func(t *testing.T) {
			m, _, _ := changeShell(t, Options{}, 200, 20)
			m.peek.room = newRoom(client.Room{ID: "lab", Title: bad + "NAME"})
			m.reorder()
			keys(m, "esc")
			c.do(m)
			if !m.asking() {
				t.Fatalf("not asked: %q", noteText(m))
			}
			check(t, m, "question")
			if got := m.confirm.narrow(29); sanitize.StringWidth(got) > 29 {
				t.Errorf("narrow %q", got)
			}
		})
	}
	// The rows and the bar name the room too: its title is TITLE, the
	// refusal's marker NAME.
	titled := func(t *testing.T) *Shell {
		t.Helper()
		m, _, _ := changeShell(t, Options{}, 200, 20)
		m.peek.room = newRoom(client.Room{ID: "lab", Title: bad + "TITLE"})
		m.reorder()
		return m
	}
	named := func(t *testing.T, m *Shell, where, lead string) {
		t.Helper()
		check(t, m, where)
		if p := plainScreen(m); !strings.Contains(p, lead+"#xTITLE: x") {
			t.Errorf("%s: no title:\n%s", where, p)
		}
	}
	for what, kind := range map[string]client.SaveKind{"edit": client.SaveEdit, "deletion": client.SaveDelete} {
		e := labSave(801, kind, client.JoinRefused)
		e.Failure.Err = refusal
		m := titled(t)
		feed(m, outboxOf(e))
		named(t, m, what+" row", "could not join ")
		m = titled(t)
		keys(m, "esc")
		changeAsks[what].do(m)
		joinYes(m)
		keys(m, "alt+1")
		if kind == client.SaveDelete {
			ev := refusedEv(nil, client.JoinFailed{Room: "lab", Delete: true, Err: refusal})
			endsAs(&ev, e)
			feed(m, ev)
			named(t, m, what+" box", "could not join ")
			continue
		}
		feed(m, refusedEv([]client.OutboxEntry{e}, client.JoinFailed{Room: "lab", Edit: true, Err: refusal}))
		named(t, m, what+" away", ": could not join ")
	}
	m := titled(t)
	keys(m, "esc")
	changeAsks["thread"].do(m)
	joinYes(m)
	feed(m, serverMsg{0, client.OutboxChanged{Last: 801, RoomSets: []client.RoomSetDone{{Key: 801, Create: true, JoinRoom: "lab", Err: refusal}}}})
	named(t, m, "thread", "could not join ")
}

// C13 (B9; N12): the thread made under a room joined for it opens, and its
// first post replies to the message.
func TestJoinChangeThreadOpens(t *testing.T) {
	m, _, _ := changeShell(t, Options{}, 100, 30)
	keys(m, "esc")
	changeAsks["thread"].do(m)
	joinYes(m)
	thread := roomRef{0, "plan"}
	feed(m, roomsPut(0, client.Room{ID: "lab", Title: "Lab"}, client.Room{ID: "plan", Title: "Plan", Parent: "lab"}),
		createEnd(801, "plan", nil), outboxOf())
	if m.cur != thread || m.reply == nil || !m.reply.link || m.reply.id.String() != fmt.Sprint(at(4, 15, 3)) {
		t.Errorf("view %v, reply %+v, bar %q", m.cur, m.reply, noteText(m))
	}
}

// C12 (B9): a thread of a private room is asked for as private.
func TestJoinChangeThreadPrivate(t *testing.T) {
	m, got, _ := changeShell(t, Options{}, 100, 30)
	m.peek.room = newRoom(client.Room{ID: "lab", Title: "Lab", Private: true})
	m.reorder()
	keys(m, "esc")
	changeAsks["thread"].do(m)
	joinYes(m)
	if !slices.Equal(got.sent, []string{"join create lab Plan true"}) {
		t.Errorf("sent %v, bar %q", got.sent, noteText(m))
	}
}
