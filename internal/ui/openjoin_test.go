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
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// A post or a reaction in a room open to read joins it first (slice
// M3.10k1, docs/briefs/M3.10k1.md).

// joinHooks records the writes that join a room first, but a post, which
// outbox.posts holds.
type joinHooks struct {
	reacts  []string // "msg room +adds -removes"
	retries []uint64
}

// joiningShell is readingShell of a server with reactions, with a message of
// Bob's in #Lab.
func joiningShell(t *testing.T, o Options, w, h int) (*Shell, *outbox, *joinRec, *joinHooks) {
	t.Helper()
	m, s, rec := readingShell(t, o, w, h)
	srvFrame(m, 0, "Example Chat", "rooms", "history", "command", "reactions")
	feed(m, labMsgs(), readingEv("lab", client.ReadUpToDate))
	publish(m, client.NewPeopleIndexRooms(map[string][]client.Person{"lab": {{UserID: "bob", Name: "Bob"}}}, nil))
	got := &joinHooks{}
	m.reactJoin = func(_ int, msg store.LogID, room string, adds, removes []string) (uint64, error) {
		got.reacts = append(got.reacts, msg.String()+" "+room+" +"+strings.Join(adds, ",")+" -"+strings.Join(removes, ","))
		return 700, nil
	}
	m.retryJoin = func(_ int, key uint64, _ client.RetryFor) bool { got.retries = append(got.retries, key); return true }
	return m, s, rec, got
}

// joinSay is joinLineRun of a message in a room open to read and y at the
// question it asks before joining (M3.10k3, B1).
func joinSay(m *Shell, line string) {
	joinLineRun(m, line)
	joinYes(m)
}

// joinYes answers y, after the time the question takes no key.
func joinYes(m *Shell) {
	step(m, settleTime)
	keys(m, "y")
}

// labMsgs is a view of #Lab that holds a message of its own.
func labMsgs() serverMsg {
	st := store.New(store.Config{History: true})
	st.ApplyMessage([]byte(rec{id: at(4, 15, 0), from: "bob", name: "Bob", text: "deploy 42 is out", room: "lab"}.json()))
	return serverMsg{0, roomViewOf(st, "lab", "lars")}
}

// labPost is an outbox entry of a post in #Lab that joins first.
func labPost(key uint64, text string, st client.EntryState) client.OutboxEntry {
	return client.OutboxEntry{Key: key, Post: client.Post{RoomID: "lab", Text: text, Format: "markdown", Join: true}, State: st, Joins: true}
}

// labRefused is it failed by its join's refusal.
func labRefused(key uint64, text string, err *proto.Error) client.OutboxEntry {
	e := labPost(key, text, client.Failed)
	e.Failure = &client.Failure{Cause: client.JoinRefused, Err: err}
	return e
}

func refusedEv(e []client.OutboxEntry, f ...client.JoinFailed) serverMsg {
	return serverMsg{0, client.OutboxChanged{Entries: e, Last: newestKey(e), JoinsFailed: f}}
}

var nope = &proto.Error{Code: proto.CodeDenied, Message: "nope"}

// labReaction is a reaction in #lab that ended as its join was refused.
func labReaction(key uint64) client.OutboxEntry {
	return client.OutboxEntry{Key: key, Method: proto.MethodReactions, State: client.Failed, Joins: true,
		React:   &client.ReactInfo{Room: "lab", Message: store.LogID(at(4, 15, 3)), Adds: []string{"👍"}},
		Failure: &client.Failure{Cause: client.JoinRefused, Err: nope}}
}

// endsAs has ev report e as an action that ended.
func endsAs(ev *serverMsg, e client.OutboxEntry) {
	oc := ev.ev.(client.OutboxChanged)
	oc.Ended = append(oc.Ended, e)
	oc.Last = max(oc.Last, e.Key)
	ev.ev = oc
}

var labJoined = serverMsg{0, client.OutboxChanged{Memberships: []client.MembershipDone{{Room: "lab", Join: true}}}}

// B1, B2: a message, a reply and a // line are sent to join first; a pick
// joins at the pick, removing too; r, + and Esc send nothing. Since
// M3.10k3 each of them asks first, and y sends it.
func TestOpenToReadWritesJoin(t *testing.T) {
	m, s, rec, got := joiningShell(t, Options{}, 100, 30)
	joinSay(m, "hello")
	// The second is queued behind the first, with no question (M3.10k3, B3).
	joinLineRun(m, "//x")
	keys(m, "esc", "r")
	if !m.replying() || m.top() != modeInput || noteText(m) != "" {
		t.Fatalf("r: replying %v, mode %v, bar %q", m.replying(), m.top(), noteText(m))
	}
	joinLineRun(m, "yes")
	want := []client.Post{
		{RoomID: "lab", Text: "hello", Join: true}, {RoomID: "lab", Text: "/x", Join: true},
		{RoomID: "lab", Text: "yes", Join: true, ReplyTo: store.LogID(at(4, 15, 0)).String()},
	}
	if len(s.posts) != len(want) {
		t.Fatalf("posts %+v", s.posts)
	}
	for i, p := range s.posts {
		if p.RoomID != want[i].RoomID || p.Text != want[i].Text || !p.Join || p.ReplyTo != want[i].ReplyTo {
			t.Errorf("post %d: %+v", i, p)
		}
	}
	if len(m.draft) != 0 || noteText(m) != "" || len(rec.rooms) != 0 {
		t.Errorf("draft %q, bar %q, joins %v", string(m.draft), noteText(m), rec.rooms)
	}
	keys(m, "esc", "+")
	if m.top() != modeReact {
		t.Fatalf("+: mode %v, bar %q", m.top(), noteText(m))
	}
	keys(m, "esc")
	if len(got.reacts) != 0 || len(rec.rooms) != 0 {
		t.Errorf("Esc: %v, %v", got.reacts, rec.rooms)
	}
	keys(m, "+", "1")
	if len(got.reacts) != 1 || !strings.Contains(got.reacts[0], " lab +") || noteText(m) != "" {
		t.Errorf("pick: %v, bar %q", got.reacts, noteText(m))
	}
}

// B4, C6: the join takes the line, the hint and the open row's look; the
// draft, the scroll and the selection stay, and nothing is said.
// Sends and picks answer y at the question first (M3.10k3).
func TestOpenToReadJoinedByAPost(t *testing.T) {
	m, _, _, _ := joiningShell(t, Options{}, 100, 30)
	joinSay(m, "hello")
	feed(m, outboxOf(labPost(1, "hello", client.Queued)))
	keys(m, typed("next")...)
	keys(m, "esc")
	sel := selText(m)
	queued := labPost(1, "hello", client.Queued)
	feed(m, roomsPut(0, client.Room{ID: "lab", Title: "Lab"}), serverMsg{0, client.OutboxChanged{Entries: []client.OutboxEntry{queued}, Memberships: []client.MembershipDone{{Room: "lab", Join: true}}}})
	if p := plainScreen(m); strings.Contains(p, "not joined:") || strings.Contains(p, "posting joins") || !strings.Contains(p, "hello") {
		t.Errorf("still open to read:\n%s", p)
	}
	k := m.index(labRef)
	if string(m.draft) != "next" || selText(m) != sel || noteText(m) != "" || k < 0 || m.order[k].open {
		t.Errorf("draft %q, selected %q, bar %q, row %v\n%s", string(m.draft), selText(m), noteText(m), m.order, plainScreen(m))
	}
}

// B4, C6: a pane scrolled up stays where it is when the join comes.
// Sends and picks answer y at the question first (M3.10k3).
func TestOpenToReadJoinKeepsTheScroll(t *testing.T) {
	m, _, _, _ := joiningShell(t, Options{}, 100, 20)
	st := store.New(store.Config{History: true})
	for i := range 40 {
		st.ApplyMessage([]byte(rec{id: at(4, 15, i), from: "bob", name: "Bob", text: fmt.Sprintf("line %d", i), room: "lab"}.json()))
	}
	feed(m, serverMsg{0, roomViewOf(st, "lab", "ada")})
	joinSay(m, "hello")
	feed(m, outboxOf(labPost(1, "hello", client.Queued)))
	keys(m, "esc", "b", "b")
	was := m.pv
	if !was.anchored || strings.Contains(plainScreen(m), "line 39") {
		t.Fatalf("not scrolled up: %+v\n%s", was, plainScreen(m))
	}
	feed(m, roomsPut(0, client.Room{ID: "lab", Title: "Lab"}), serverMsg{0, client.OutboxChanged{
		Entries: []client.OutboxEntry{labPost(1, "hello", client.Queued)}, Memberships: []client.MembershipDone{{Room: "lab", Join: true}}}})
	plainScreen(m)
	if m.pv.anchor != was.anchor || m.pv.delta != was.delta || !m.pv.anchored || m.pv.sel != was.sel {
		t.Errorf("the pane moved: %+v, was %+v\n%s", m.pv, was, plainScreen(m))
	}
}

// B5, C7: with the join confirmed and no row, the sent post's row shows and
// a move still says the room is not listed.
func TestOpenToReadNotListedSent(t *testing.T) {
	m, s, _, _ := joiningShell(t, Options{}, 100, 30)
	feed(m, labJoined)
	joinLineRun(m, "hello")
	feed(m, outboxOf(labPost(1, "hello", client.Sending)))
	p := labPost(1, "hello", client.Sending).Post
	feed(m, serverMsg{0, client.OutboxChanged{Confirmed: []client.Confirmed{{Key: 1, Post: p, MessageID: fmt.Sprint(at(4, 15, 1))}}}})
	if len(s.posts) != 1 || !strings.Contains(plainScreen(m), "hello") {
		t.Errorf("posts %v:\n%s", s.posts, plainScreen(m))
	}
	keys(m, "esc")
	movePick(m)
	if got := noteText(m); got != "! #Lab is not listed yet, nothing sent" {
		t.Errorf("M: bar %q", got)
	}
}

// B6, C8: not live, a message, a reply, + and a pick say so, the draft and
// the reply stay and r still starts one; ended, signed out and no rooms say
// their own.
func TestOpenToReadWriteNotLive(t *testing.T) {
	const notLive = "! not connected, nothing sent"
	for name, tc := range map[string]struct {
		msg  tea.Msg
		say  string
		hint bool
	}{
		"connecting": {serverMsg{0, client.StateChanged{State: client.Connecting}}, notLive, true},
		"backoff":    {serverMsg{0, client.StateChanged{State: client.Backoff}}, notLive, true},
		"signing in": {serverMsg{0, client.StateChanged{State: client.SigningIn}}, notLive, true},
		"listing":    {serverMsg{0, client.StateChanged{State: client.Listing}}, notLive, true},
		"ended":      {serverMsg{0, client.StateChanged{State: client.Closed}}, "! Example Chat is not signed in: nothing sent", false},
	} {
		t.Run(name, func(t *testing.T) {
			m, s, rec, got := joiningShell(t, Options{}, 100, 30)
			feed(m, tc.msg)
			if has := strings.Contains(plainScreen(m), "posting joins"); has != tc.hint {
				t.Errorf("posting joins %v, want %v", has, tc.hint)
			}
			keys(m, "esc", "r")
			if !m.replying() || m.top() != modeInput {
				t.Fatalf("r: mode %v, bar %q", m.top(), noteText(m))
			}
			joinLineRun(m, "hello")
			if noteText(m) != tc.say || string(m.draft) != "hello" || !m.replying() {
				t.Errorf("enter: bar %q, draft %q, replying %v", noteText(m), string(m.draft), m.replying())
			}
			m.draft, m.notice = nil, nil
			keys(m, "esc", "esc", "+")
			if noteText(m) != tc.say || m.top() == modeReact {
				t.Errorf("+: bar %q, mode %v", noteText(m), m.top())
			}
			if len(s.posts)+len(got.reacts)+len(rec.rooms) != 0 {
				t.Errorf("sent %v %v %v", s.posts, got.reacts, rec.rooms)
			}
		})
	}
	// A sign-out closes the room (M3.10i, B4), so nothing typed joins it.
	t.Run("signed out", func(t *testing.T) {
		m, s, rec, got := joiningShell(t, Options{}, 100, 30)
		feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}})
		if m.reading() || strings.Contains(plainScreen(m), "posting joins") {
			t.Errorf("still open:\n%s", plainScreen(m))
		}
		// The view is another room now, which takes what is typed next.
		joinLineRun(m, "hello")
		if slices.ContainsFunc(s.posts, func(p client.Post) bool { return p.Join || p.RoomID == "lab" }) || len(got.reacts)+len(rec.rooms) != 0 {
			t.Errorf("sent %v %v %v", s.posts, got.reacts, rec.rooms)
		}
	})
	t.Run("a pick after the connection went", func(t *testing.T) {
		m, _, _, got := joiningShell(t, Options{}, 100, 30)
		keys(m, "esc", "+")
		feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
		keys(m, "1")
		if noteText(m) != notLive || len(got.reacts) != 0 {
			t.Errorf("bar %q, %v", noteText(m), got.reacts)
		}
	})
	t.Run("no rooms", func(t *testing.T) {
		m, s, _, got := joiningShell(t, Options{}, 100, 30)
		srvFrame(m, 0, "Example Chat", "history", "reactions")
		joinLineRun(m, "hello")
		m.draft = nil
		keys(m, "esc", "+")
		if noteText(m) != "Example Chat has no rooms" || len(s.posts)+len(got.reacts) != 0 {
			t.Errorf("bar %q", noteText(m))
		}
	})
}

// B8, B12, C9: with another room in view the write goes on, no row of it
// shows there, and the bar says how the join went; opened again the room
// shows the failed row.
// Sends and picks answer y at the question first (M3.10k3).
func TestOpenToReadWriteOtherRoom(t *testing.T) {
	m, _, _, _ := joiningShell(t, Options{}, 100, 30)
	joinSay(m, "brave new words")
	e := labPost(1, "brave new words", client.Queued)
	e.Joining = true
	feed(m, outboxOf(e))
	keys(m, "ctrl+n")
	if m.cur == labRef {
		t.Fatalf("view %v", m.cur)
	}
	shown := func() bool { return strings.Contains(plainScreen(m), "brave new words") }
	if shown() {
		t.Errorf("queued, shown elsewhere:\n%s", plainScreen(m))
	}
	wait := labPost(1, "brave new words", client.Queued)
	wait.RetryAt = m.clock().Add(12 * time.Second)
	stalled := labPost(1, "brave new words", client.Sending)
	stalled.NoReply, stalled.Stalled = true, true
	for name, ev := range map[string]serverMsg{
		"waiting": outboxOf(wait),
		"sending": outboxOf(labPost(1, "brave new words", client.Sending)),
		"stalled": outboxOf(stalled),
		"sent":    {0, client.OutboxChanged{Confirmed: []client.Confirmed{{Key: 1, Post: e.Post, MessageID: fmt.Sprint(at(4, 15, 1))}}}},
	} {
		if feed(m, ev); shown() {
			t.Errorf("%s, shown elsewhere:\n%s", name, plainScreen(m))
		}
	}
	feed(m, refusedEv([]client.OutboxEntry{labRefused(1, "brave new words", nope)}, client.JoinFailed{Room: "lab", Err: nope, Post: true}))
	if got := noteText(m); got != "not sent: could not join #Lab: nope" || shown() {
		t.Errorf("failed: bar %q, shown %v", got, shown())
	}
	keys(m, "ctrl+p")
	openFirstNotJoined(m)
	if p := plainScreen(m); m.cur != labRef || !strings.Contains(p, "brave new words") || !strings.Contains(p, "could not join #Lab: nope") {
		t.Errorf("opened again, view %v:\n%s", m.cur, p)
	}

	m, _, _, _ = joiningShell(t, Options{}, 100, 30)
	joinSay(m, "hello")
	keys(m, "ctrl+n")
	view := m.cur
	feed(m, roomsPut(0, client.Room{ID: "lab", Title: "Lab"}), labJoined)
	if noteText(m) != "joined #Lab" || m.cur != view {
		t.Errorf("joined: bar %q, view %v", noteText(m), m.cur)
	}
}

// B9, C10: a mention of someone whose message is loaded is sent and drawn
// as one, of anyone else neither.
// Sends and picks answer y at the question first (M3.10k3).
func TestOpenToReadMention(t *testing.T) {
	m, s, _, _ := joiningShell(t, Options{}, 100, 30)
	m.draft = []rune("@bob @nobody hi")
	m.comp.closed = true
	spans := m.mentionSpans(m.draft)
	if len(spans) != 1 || spans[0].from != 0 || spans[0].to != 4 {
		t.Errorf("drawn %+v", spans)
	}
	joinSay(m, "@bob @nobody hi")
	if len(s.posts) != 1 || !slices.Equal(s.posts[0].Mentions, []string{"bob"}) {
		t.Errorf("posts %+v", s.posts)
	}
}

// B9: `@` in a message there lists the people a mention can name, and a
// line that is refused there lists nobody.
func TestOpenToReadAtList(t *testing.T) {
	for draft, want := range map[string]int{"@bo": 1, "hi @bo": 1, "//x @bo": 1, "/kick @bo": 0, "/remove @bo": 0} {
		m, s, _, _ := joiningShell(t, Options{}, 100, 30)
		keys(m, typed(draft)...)
		if _, rows, _ := m.compState(); len(rows) != want {
			t.Errorf("%q: %d rows, want %d", draft, len(rows), want)
		}
		if draft != "@bo" {
			continue
		}
		keys(m, "enter")
		if string(m.draft) != "@bob " || len(s.posts) != 0 {
			t.Errorf("chosen: draft %q, posts %+v", string(m.draft), s.posts)
		}
	}
}

// B10, B15, C11: a refused join's row, its keys and what they do.
// Sends and picks answer y at the question first (M3.10k3).
func TestOpenToReadRefusedJoinRow(t *testing.T) {
	m, s, rec, got := joiningShell(t, Options{}, 100, 30)
	joinSay(m, "hello")
	keys(m, typed("later")...)
	feed(m, refusedEv([]client.OutboxEntry{labRefused(1, "hello", nope)}, client.JoinFailed{Room: "lab", Err: nope, Post: true}))
	if p := plainScreen(m); !strings.Contains(p, "could not join #Lab: nope") {
		t.Errorf("row:\n%s", p)
	}
	if bar := lastRow(m); string(m.draft) != "later" || noteText(m) != "" || !strings.Contains(bar, "↑ retry or discard") {
		t.Errorf("draft %q, note %q, bar %q", string(m.draft), noteText(m), bar)
	}
	m.draft = nil
	keys(m, "up")
	if bar := lastRow(m); !strings.Contains(bar, "Enter retry · d discard · e edit") {
		t.Errorf("selected: bar %q", bar)
	}
	keys(m, "enter")
	if !slices.Equal(got.retries, []uint64{1}) || len(s.retries) != 0 || len(rec.reads) != 1 {
		t.Errorf("Enter: %v, %v, reads %v", got.retries, s.retries, rec.reads)
	}
	step(m, discardWait) // the row came to the selection by itself
	keys(m, "d")
	if !slices.Equal(s.discards, []uint64{1}) {
		t.Errorf("d: %v", s.discards)
	}

	m, s, _, _ = joiningShell(t, Options{}, 100, 30)
	feed(m, outboxOf(labRefused(1, "hello", nope)))
	keys(m, "up", "e")
	if string(m.draft) != "hello" || !slices.Equal(s.discards, []uint64{1}) {
		t.Errorf("e: draft %q, discards %v", string(m.draft), s.discards)
	}

	// /join there joins, and leaves the failed row.
	m, s, rec, _ = joiningShell(t, Options{}, 100, 30)
	feed(m, outboxOf(labRefused(1, "hello", nope)))
	joinLineRun(m, "/join")
	feed(m, serverMsg{0, client.OutboxChanged{Entries: []client.OutboxEntry{labRefused(1, "hello", nope)}, Memberships: []client.MembershipDone{{Key: 401, Room: "lab", Join: true}}}})
	if len(rec.rooms) != 1 || len(s.retries) != 0 || !strings.Contains(plainScreen(m), "could not join #Lab: nope") {
		t.Errorf("/join: %v, %v:\n%s", rec.rooms, s.retries, plainScreen(m))
	}

	// No answer.
	m, _, _, _ = joiningShell(t, Options{}, 100, 30)
	feed(m, outboxOf(labRefused(1, "hello", nil)))
	if p := plainScreen(m); !strings.Contains(p, "could not join #Lab: no reply in 30 s") {
		t.Errorf("no reply:\n%s", p)
	}
}

// B11, C12: a reaction of a refused join ends, a refusal's box of its own,
// and the bar says nothing of it. Sends and picks answer y at the question
// first (M3.10k3).
func TestOpenToReadRefusedReaction(t *testing.T) {
	for _, away := range []bool{false, true} {
		m, _, _, _ := joiningShell(t, Options{}, 100, 30)
		keys(m, "esc", "+", "1")
		joinYes(m)
		if away {
			keys(m, "i", "ctrl+n")
		}
		ev := refusedEv(nil, client.JoinFailed{Room: "lab", Err: nope, Reactions: 1})
		endsAs(&ev, labReaction(2))
		feed(m, ev)
		want := []string{"👍 not added|a message in #Lab|could not join #Lab: nope"}
		if got := refusals(m); !slices.Equal(got, want) || noteText(m) != "" {
			t.Errorf("away %v: boxes %q, bar %q", away, got, noteText(m))
		}
	}
}

// B13, B14, C13: the row while the join runs and in the server's wait.
func TestOpenToReadJoiningRow(t *testing.T) {
	m, s, _, _ := joiningShell(t, Options{}, 100, 30)
	e := labPost(1, "hello", client.Queued)
	e.Joining = true
	feed(m, outboxOf(e))
	if p := plainScreen(m); !strings.Contains(p, "joining #Lab…") {
		t.Errorf("joining:\n%s", p)
	}
	// B3: /join says so, queued as its own, which the session joins once.
	joinLineRun(m, "/join")
	if got := noteText(m); !strings.Contains(got, "joining #Lab") {
		t.Errorf("/join: bar %q", got)
	}
	keys(m, "up")
	if bar := lastRow(m); !strings.Contains(bar, "d discard") || strings.Contains(bar, "retry") || strings.Contains(bar, "e edit") {
		t.Errorf("selected: bar %q", bar)
	}
	keys(m, "d")
	if !slices.Equal(s.discards, []uint64{1}) {
		t.Errorf("d: %v", s.discards)
	}
	m, _, _, _ = joiningShell(t, Options{}, 100, 30)
	w := labPost(1, "hello", client.Queued)
	w.RetryAt = m.clock().Add(12 * time.Second)
	feed(m, outboxOf(w))
	if p := plainScreen(m); !strings.Contains(p, "rate limited — sending again in 12s") {
		t.Errorf("waiting:\n%s", p)
	}
}

// B15, C14: a move left from when the room was joined offers only d. Since
// M3.10k2 (B14) an edit offers a retry and e.
func TestOpenToReadLeftSave(t *testing.T) {
	m, s, rec, got := joiningShell(t, Options{}, 100, 30)
	e := client.OutboxEntry{Key: 5, Method: proto.MethodMessage, Room: "lab", State: client.Failed,
		Post:    client.Post{RoomID: "lab", Text: "edited"},
		Save:    &client.SaveInfo{Kind: client.SaveMove, Message: 1, From: "lab", Text: "edited"},
		Failure: &client.Failure{Cause: client.Rejected, Err: nope}}
	feed(m, outboxOf(e))
	keys(m, "up")
	if bar := lastRow(m); !strings.Contains(bar, "d discard") || strings.Contains(bar, "retry") || strings.Contains(bar, "e edit") {
		t.Errorf("bar %q:\n%s", bar, plainScreen(m))
	}
	keys(m, "enter")
	if len(got.retries)+len(s.retries) != 0 {
		t.Errorf("R retried %v %v, reads %v", got.retries, s.retries, rec.reads)
	}
}

// B15: a post or a reaction behind a move or a command left from when the
// room was joined offers no retry, which would act on that one; one ahead of
// it does. Since M3.10k2 (B14) an edit and a deletion join on a retry and
// block none.
func TestOpenToReadBehindALeftWrite(t *testing.T) {
	left := map[string]client.OutboxEntry{
		"move": {Key: 5, Method: proto.MethodMessage, Room: "lab", State: client.Failed, Post: client.Post{RoomID: "lab"},
			Save: &client.SaveInfo{Kind: client.SaveMove, Message: 1, From: "lab"}, Failure: &client.Failure{Cause: client.Rejected, Err: nope}},
		"command": {Key: 5, Method: proto.MethodCommand, State: client.Failed,
			Command: client.Command{RoomID: "lab", Text: "/kick bob"}, Failure: &client.Failure{Cause: client.NoCommands}},
	}
	for name, l := range left {
		t.Run(name, func(t *testing.T) {
			m, s, _, got := joiningShell(t, Options{}, 100, 30)
			post := labPost(6, "hello", client.Queued)
			post.Held = true
			feed(m, outboxOf(l, post))
			keys(m, "up")
			if bar := lastRow(m); strings.Contains(bar, "retry") || !strings.Contains(bar, "d discard · e edit") {
				t.Errorf("behind: bar %q\n%s", bar, plainScreen(m))
			}
			keys(m, "enter")
			if len(got.retries)+len(s.retries) != 0 {
				t.Errorf("R: %v %v", got.retries, s.retries)
			}
			l.Key = 7
			feed(m, outboxOf(labRefused(6, "hello", nope), l))
			if o := m.outRowOf(0, m.servers[0].outbox[0], m.clock()); !o.retry {
				t.Errorf("ahead: keys %q", o.keys)
			}
		})
	}
}

// B3, B10: a /join typed while a post's join is out is queued as its own,
// once, so its end is told, also with the post discarded meanwhile; with no
// answer to the post's join it still runs, and the bar says so.
func TestOpenToReadJoinOverAPostsJoin(t *testing.T) {
	const joining = "joining #Lab…"
	start := func(t *testing.T) *Shell {
		m, _, rec, _ := joiningShell(t, Options{}, 100, 30)
		e := labPost(1, "hello", client.Queued)
		e.Joining = true
		feed(m, outboxOf(e))
		joinLineRun(m, "/join")
		feed(m, outboxOf(joinEntry(401, "lab", client.Queued), e))
		joinLineRun(m, "/join")
		if len(rec.rooms) != 1 || noteText(m) != joining || len(m.draft) != 0 {
			t.Fatalf("joins %v, bar %q, draft %q", rec.rooms, noteText(m), string(m.draft))
		}
		return m
	}
	refused := []client.MembershipDone{{Key: 401, Room: "lab", Join: true, Err: nope}}

	m := start(t)
	keys(m, "up", "d")
	box := []string{"not joined: #Lab||Example Chat: nope"}
	feed(m, serverMsg{0, client.OutboxChanged{Memberships: refused}})
	if got := refusals(m); !slices.Equal(got, box) || noteText(m) != "discarded" {
		t.Errorf("x, then refused: boxes %q, bar %q", got, noteText(m))
	}

	m = start(t)
	feed(m, serverMsg{0, client.OutboxChanged{Entries: []client.OutboxEntry{labRefused(1, "hello", nope)}, Memberships: refused,
		JoinsFailed: []client.JoinFailed{{Room: "lab", Err: nope, Post: true}}}})
	if got := refusals(m); !slices.Equal(got, box) || noteText(m) != "" {
		t.Errorf("refused: boxes %q, bar %q", got, noteText(m))
	}

	m = start(t)
	feed(m, refusedEv([]client.OutboxEntry{joinEntry(401, "lab", client.Queued), labRefused(1, "hello", nil)}, client.JoinFailed{Room: "lab", Post: true}))
	if got := noteText(m); got != joining {
		t.Errorf("no answer: bar %q", got)
	}
}

// N156, M3.1d4 B10: from another room, a /join whose room a post's join
// brought opens it when its row comes and says no `joined`; the post's own
// end says none either while the /join waits to open the room.
func TestOpenToReadJoinElsewhereAnsweredByAPosts(t *testing.T) {
	m, _, _, _ := joiningShell(t, Options{}, 100, 30)
	e := labPost(1, "hello", client.Queued)
	e.Joining = true
	feed(m, outboxOf(e))
	keys(m, "ctrl+p")
	if m.cur == labRef || m.cur.srv != 0 {
		t.Fatalf("view %v", m.cur)
	}
	joinLineRun(m, "/join lab")
	feed(m, outboxOf(joinEntry(401, "lab", client.Queued), e))
	feed(m, serverMsg{0, client.OutboxChanged{Memberships: []client.MembershipDone{{Room: "lab", Join: true}, {Key: 401, Room: "lab", Join: true}}}})
	if got := noteText(m); got != "" {
		t.Errorf("answered: bar %q", got)
	}
	feed(m, roomsPut(0, client.Room{ID: "lab", Title: "Lab"}))
	if m.cur != labRef || noteText(m) != "" {
		t.Errorf("view %v, bar %q", m.cur, noteText(m))
	}
}

// B15 (M4.1e3, B12): a failed read names /refresh, which reads also with an
// unsent row at the room's bottom.
func TestOpenToReadFailedReadOverUnsent(t *testing.T) {
	m, _, _, _ := joiningShell(t, Options{}, 100, 30)
	feed(m, outboxOf(labRefused(1, "hello", nope)), readingEv("lab", client.ReadFailed, func(r *client.RoomReading) { r.Message = "nope" }))
	if got := noteText(m); got != "can't read #Lab: nope · /refresh tries again" {
		t.Errorf("bar %q", got)
	}
}

// B16, C15: the empty input says posting joins while a post would join.
func TestOpenToReadPostingJoins(t *testing.T) {
	const words = "posting joins"
	has := func(m *Shell, w string) bool { return strings.Contains(plainScreen(m), w) }
	for _, tc := range []struct {
		w, h int
		o    Options
		want string
	}{
		{w: 100, h: 30, want: words}, {w: 44, h: 30, want: words},
		{w: 100, h: 8, want: words}, {w: 100, h: 7, want: words}, {w: 44, h: 4, want: words}, // 7 and under: the compact layout
	} {
		m, _, _ := readingShell(t, tc.o, tc.w, tc.h)
		if !has(m, tc.want) {
			t.Errorf("%dx%d: no %q:\n%s", tc.w, tc.h, tc.want, plainScreen(m))
		}
		keys(m, "esc")
		if !has(m, tc.want) {
			t.Errorf("%dx%d selecting: no %q", tc.w, tc.h, tc.want)
		}
		keys(m, "i", "a")
		if has(m, "posting") {
			t.Errorf("%dx%d: with a character:\n%s", tc.w, tc.h, plainScreen(m))
		}
	}
	// The window is never that narrow (§8.1), but the row is cut to it.
	narrow, _, _ := readingShell(t, Options{}, 100, 30)
	in, _, _ := narrow.inputLines(10, 30)
	if got := linePlain(in[0]); !strings.HasPrefix(got, "› posting") || strings.Contains(got, "joins") {
		t.Errorf("10 columns: %q", got)
	}
	for name, msg := range map[string]tea.Msg{
		"join confirmed": labJoined,
		"no rooms":       serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"history"}}}},
		"signed out":     serverMsg{0, client.StateChanged{State: client.SignedOut}},
		"ended":          serverMsg{0, client.StateChanged{State: client.Closed}},
	} {
		m, _, _ := readingShell(t, Options{}, 100, 30)
		feed(m, msg)
		if has(m, words) {
			t.Errorf("%s:\n%s", name, plainScreen(m))
		}
	}
	m, _, _ := joinShell(Options{}, 100, 30)
	if has(m, words) {
		t.Error("a joined room says it")
	}
}

// C18: the brief's table of modes: Enter joins nothing but where a message
// is sent and at a pick, each after y at its question (M3.10k3).
func TestOpenToReadEnterByMode(t *testing.T) {
	opened := func(m *Shell) {
		t.Helper()
		if m.menu == nil {
			t.Fatalf("no menu: mode %v, bar %q", m.top(), noteText(m))
		}
	}
	for name, tc := range map[string]struct {
		do     func(m *Shell)
		writes int
	}{
		"message":      {func(m *Shell) { joinSay(m, "hi") }, 1},
		"slash line":   {func(m *Shell) { joinSay(m, "//x") }, 1},
		"empty":        {func(m *Shell) { keys(m, "enter") }, 0},
		"blank":        {func(m *Shell) { joinLineRun(m, "   ") }, 0},
		"refused line": {func(m *Shell) { joinLineRun(m, "/mute") }, 0},
		"selection":    {func(m *Shell) { keys(m, "esc", "enter") }, 0},
		"rooms":        {func(m *Shell) { keys(m, "esc", "left", "enter") }, 0},
		"switcher":     {func(m *Shell) { keys(m, "ctrl+k", "enter") }, 0},
		"help":         {func(m *Shell) { joinLineRun(m, "/help"); keys(m, "enter") }, 0},
		"popup":        {func(m *Shell) { keys(m, typed("/he")...); keys(m, "enter") }, 0},
		"return lf": {func(m *Shell) {
			joinLineRun(m, "/set return lf")
			keys(m, typed("hi")...)
			keys(m, "ctrl+j")
			joinYes(m)
		}, 1},
		"a line break": {func(m *Shell) { keys(m, typed("hi")...); keys(m, "ctrl+j") }, 0},
		"history":      {func(m *Shell) { joinLineRun(m, "/set return cr"); keys(m, "ctrl+r", "enter") }, 0},
		"prefs":        {func(m *Shell) { keys(m, "f2", "enter") }, 0},
		"server panel": {func(m *Shell) { keys(m, "f3", "enter") }, 0},
		"view":         {func(m *Shell) { keys(m, "esc", "v", "enter") }, 0},
		"a question": {func(m *Shell) {
			feed(m, outboxOf(labPost(1, "unsent", client.Queued)))
			keys(m, typed("hi")...)
			keys(m, "ctrl+c", "enter")
		}, 0},
		"a held Enter after a link": {func(m *Shell) { keys(m, "esc"); m.goEnter = m.clock(); keys(m, "enter") }, 0},
		"the pause menu": {func(m *Shell) {
			srvFrame(m, 0, "Example Chat", "rooms", "history", "status")
			keys(m, "f2", "p")
			opened(m)
			keys(m, "enter")
		}, 0},
		"a room's mute menu": {func(m *Shell) {
			srvFrame(m, 0, "Example Chat", "rooms", "history", "status")
			toCursor(t, m, "general")
			keys(m, "m")
			opened(m)
			keys(m, "enter")
		}, 0},
		"the status menu": {func(m *Shell) {
			srvFrame(m, 0, "Example Chat", "rooms", "history", "status")
			toHeading(t, m, 0)
			keys(m, "s")
			opened(m)
			keys(m, "enter")
		}, 0},
		"a paste question just closed": {func(m *Shell) {
			keys(m, typed("hi")...)
			m.droppedAt = m.clock()
			keys(m, "enter")
		}, 0},
		"a pick":         {func(m *Shell) { keys(m, "esc", "+", "1"); joinYes(m) }, 1},
		"a search, pick": {func(m *Shell) { keys(m, "esc", "+"); keys(m, typed(":eyes")...); keys(m, "enter"); joinYes(m) }, 1},
	} {
		t.Run(name, func(t *testing.T) {
			m, s, rec, got := joiningShell(t, Options{}, 100, 30)
			tc.do(m)
			if n := len(s.posts) + len(got.reacts); n != tc.writes || len(rec.rooms) != 0 {
				t.Errorf("posts %v, reactions %v, joins %v, bar %q", s.posts, got.reacts, rec.rooms, noteText(m))
			}
		})
	}
}

// C19 (S-M11; B10, B11, B12): a hostile title and server message are drawn
// safe in the joining row, the failed row and the bar.
// Sends and picks answer y at the question first (M3.10k3).
func TestOpenToReadWriteHostile(t *testing.T) {
	bad := "x" + hostile.Bidi + hostile.C0 + hostile.Escapes
	err := &proto.Error{Code: proto.CodeDenied, Message: bad + "WHY"}
	joining := labPost(1, "hello", client.Queued)
	joining.Joining = true
	for name, tc := range map[string]struct {
		msg    serverMsg
		away   bool
		marker string
	}{
		"joining row": {outboxOf(joining), false, "NAME"},
		"failed row":  {outboxOf(labRefused(1, "hello", err)), false, "WHY"},
		"post's bar":  {refusedEv([]client.OutboxEntry{labRefused(1, "hello", err)}, client.JoinFailed{Room: "lab", Err: err, Post: true}), true, "WHY"},
		"reaction box": {func() serverMsg {
			ev := refusedEv(nil, client.JoinFailed{Room: "lab", Err: err, Reactions: 1})
			e := labReaction(2)
			e.Failure.Err = err
			endsAs(&ev, e)
			return ev
		}(), false, "WHY"},
		"joined bar": {labJoined, true, "NAME"},
	} {
		m, _, _ := joinShell(Options{}, 300, 30)
		feed(m, listing(0, client.NotJoinedRoom{ID: "lab", Title: bad + "NAME"}))
		openFirstNotJoined(m)
		joinSay(m, "hello")
		if tc.away {
			keys(m, "ctrl+n")
		}
		feed(m, tc.msg)
		out := screen(m)
		hostile.Check(t, name, out, hostile.Styles(out))
		if !strings.Contains(plainScreen(m), tc.marker) {
			t.Errorf("%s: no %q:\n%s", name, tc.marker, plainScreen(m))
		}
	}
}
