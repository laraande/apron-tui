package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// wordsOf are the words of the row of entry key.
func wordsOf(t *testing.T, m *Shell, key uint64) string {
	t.Helper()
	for _, e := range m.servers[0].outbox {
		if e.Key == key {
			return m.outRowOf(0, e, m.clock()).words
		}
	}
	t.Fatalf("no entry %d", key)
	return ""
}

func cmdOf(key uint64, st client.EntryState) client.OutboxEntry {
	return client.OutboxEntry{Key: key, Method: proto.MethodCommand, State: st,
		Command: client.Command{RoomID: "general", Text: "/me waves"}}
}

// F1, F3: each holder of the table names what a held message, move, edit,
// deletion, reaction, command and new thread wait for. The holder has no
// reply, so it is a row or an entry that holds; a row in between keeps a
// message's words off `the message above`.
func TestWaitingHolders(t *testing.T) {
	entry := func(method string, mod func(*client.OutboxEntry)) client.OutboxEntry {
		e := client.OutboxEntry{Key: 1, Method: method, Room: "general"}
		if mod != nil {
			mod(&e)
		}
		return noAnswer(e)
	}
	title, topic := "Ops", "deploys"
	other := theirsFailed(1)
	cleanup := delOf(1, client.Sending)
	cleanup.Save.Cleanup = true
	holders := []struct {
		name string
		e    client.OutboxEntry
		want string
	}{
		{"message", stalledPost(1), "your unsent message"},
		{"another's message", other, "an unsent message"},
		{"move", noAnswer(mvOf(1, client.Sending)), "the move to #ops"},
		{"edit", noAnswer(saveOf(1, "new words", client.Sending)), "an edit"},
		{"deletion", noAnswer(delOf(1, client.Sending)), "a deletion"},
		{"cleanup", noAnswer(cleanup), "a deletion"},
		{"reaction", noAnswer(reactEntry(1, client.Sending, []string{"👍"}, nil)), "a reaction"},
		{"command", noAnswer(cmdOf(1, client.Sending)), "your command"},
		{"thread", noAnswer(threadOf(1, "first", client.Sending)), "a new thread"},
		{"leave", entry(proto.MethodRoomLeave, nil), "your /leave"},
		{"rename", entry(proto.MethodRoomSet, func(e *client.OutboxEntry) { e.Fields.Title = &title }), "your /rename"},
		{"topic", entry(proto.MethodRoomSet, func(e *client.OutboxEntry) { e.Fields.Description = &topic }), "your /topic"},
		{"invite", entry(proto.MethodRoomJoin, func(e *client.OutboxEntry) { e.User = "bob" }), "your /invite"},
		{"remove", entry(proto.MethodRoomLeave, func(e *client.OutboxEntry) { e.User = "bob" }), "your /remove"},
	}
	// Entries that hold nothing for the room: an edit that failed so, a name
	// write and a create with no parent, each before the holder.
	free := failed(saveOf(1, "x", client.Failed), client.Rejected)
	free.HoldsNothing, free.Failure.Err = true, &proto.Error{Message: "no"}
	create := noAnswer(threadOf(1, "top", client.Sending))
	create.Room = ""
	skipped := map[string]client.OutboxEntry{"nothing": {}, "free edit": free,
		"nick": noAnswer(nickEntry(1, "Lars", client.Sending)), "create": create}
	waits := []struct {
		name string
		e    client.OutboxEntry
		lead string
	}{
		{"message", post(4, "later", client.Queued), "waiting for "},
		{"move", mvOf(4, client.Queued), "moving to #ops: waiting for "},
		{"edit", saveOf(4, "newer", client.Queued), "saving: waiting for "},
		{"deletion", delOf(4, client.Queued), "deleting: waiting for "},
		{"reaction", reactEntry(4, client.Queued, []string{"👍"}, nil), "adding 👍: waiting for "},
		{"command", cmdOf(4, client.Queued), "waiting for "},
		{"thread", threadOf(4, "pager rota", client.Queued), "waiting for "},
	}
	for _, h := range holders {
		for skip, s := range skipped {
			for _, w := range waits {
				// Between them a row that is itself held: not the holder.
				mid := heldEntry(post(3, "between", client.Queued))
				var es []client.OutboxEntry
				if skip != "nothing" {
					s.Key = 2
					es = append(es, s)
				}
				holder := h.e
				holder.Key = 1
				es = append(es, holder, mid, heldEntry(w.e))
				m, _ := holdShell(100, 40, es...)
				if got := wordsOf(t, m, 4); got != w.lead+h.want {
					t.Errorf("%s held by %s (%s): %q, want %q", w.name, h.name, skip, got, w.lead+h.want)
				}
			}
		}
	}
}

// F2: `the message above` is for the row right under the message alone. A
// command or a row under an older message says which.
func TestWaitingAbove(t *testing.T) {
	head := denied(post(1, "refused", client.Failed))
	m, _ := holdShell(100, 30, head, heldEntry(post(2, "second", client.Queued)), heldEntry(post(3, "third", client.Queued)))
	if a, b := wordsOf(t, m, 2), wordsOf(t, m, 3); a != "waiting for the message above" || b != "waiting for your unsent message" {
		t.Errorf("two behind: %q, %q", a, b)
	}
	// An edit under its message is not at the bottom.
	m, _ = holdShell(100, 30, head, heldEntry(saveOf(2, "newer", client.Queued)), heldEntry(post(3, "third", client.Queued)))
	if a, b := wordsOf(t, m, 2), wordsOf(t, m, 3); a != "saving: waiting for your unsent message" || b != "waiting for the message above" {
		t.Errorf("behind an edit: %q, %q", a, b)
	}
	m, _ = holdShell(100, 30, head, heldEntry(cmdOf(2, client.Queued)), heldEntry(post(3, "third", client.Queued)))
	if b := wordsOf(t, m, 3); b != "waiting for your unsent message" {
		t.Errorf("behind a command: %q", b)
	}
}

// F5: held rows come before (offline), and offer what they did; a holder
// with no reply holds no more once dropped; a retry_after of its own says so.
func TestWaitingOffline(t *testing.T) {
	m, _ := holdShell(100, 30, denied(post(1, "refused", client.Failed)), heldEntry(delOf(2, client.Queued)), heldEntry(saveOf(3, "newer", client.Queued)))
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
	for key, want := range map[uint64]string{2: "deleting: waiting for your unsent message", 3: "saving: waiting for your unsent message"} {
		o := m.outRowOf(0, m.servers[0].outbox[key-1], m.clock())
		if o.words != want || o.keys != "d discard" || o.st != stFaint {
			t.Errorf("%d: %q %q", key, o.words, o.keys)
		}
	}
	// A holder with no reply holds no more once the connection drops: the
	// session lists it as unconfirmed, and what waited as not held.
	for _, tc := range []struct {
		e              client.OutboxEntry
		held, dropped  string
		keys, dropKeys string
	}{
		{post(2, "later", client.Queued), "waiting for the message above", "queued (offline)",
			"R retry the one above · d discard · e edit", "d discard · e edit"},
		{mvOf(2, client.Queued), "moving to #ops: waiting for your unsent message", "moving to #ops… (offline)", "d discard", "d discard"},
		{saveOf(2, "newer", client.Queued), "saving: waiting for your unsent message", "saving… (offline)", "d discard", "d discard"},
		{delOf(2, client.Queued), "deleting: waiting for your unsent message", "deleting… (offline)", "d discard", "d discard"},
		{reactEntry(2, client.Queued, []string{"👍"}, nil), "adding 👍: waiting for your unsent message", "adding 👍… (offline)",
			"R retry the one it waits for · d discard", "d discard"},
	} {
		row := func() outRow { return m.outRowOf(0, m.servers[0].outbox[1], m.clock()) }
		// Failed, the holder still holds offline: the same words.
		m, _ = holdShell(100, 30, denied(post(1, "refused", client.Failed)), heldEntry(tc.e))
		feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
		if o := row(); o.words != tc.held || o.keys != tc.keys {
			t.Errorf("behind a failed one, offline: %q %q, want %q %q", o.words, o.keys, tc.held, tc.keys)
		}
		m, _ = holdShell(100, 30, stalledPost(1), heldEntry(tc.e))
		if o := row(); o.words != tc.held || o.keys != tc.keys {
			t.Errorf("no reply: %q %q, want %q %q", o.words, o.keys, tc.held, tc.keys)
		}
		feed(m, outboxOf(post(1, "no reply yet", client.Unconfirmed), tc.e), serverMsg{0, client.StateChanged{State: client.Backoff}})
		if o := row(); o.words != tc.dropped || o.keys != tc.dropKeys {
			t.Errorf("no reply, then a drop: %q %q, want %q %q", o.words, o.keys, tc.dropped, tc.dropKeys)
		}
	}
	rate := heldEntry(post(2, "later", client.Queued))
	clock, _ := outShell(Options{}, 100, 30)
	rate.RetryAt = clock.clock().Add(time.Hour)
	m, _ = holdShell(100, 30, stalledPost(1), rate)
	if got := wordsOf(t, m, 2); !strings.HasPrefix(got, "rate limited") {
		t.Errorf("own wait: %q", got)
	}
}

// F1: between the discard of a holder and the session's next event, what was
// behind it reads as not held; the event names the next holder.
func TestWaitingHolderDiscarded(t *testing.T) {
	a, b := heldEntry(post(2, "a", client.Queued)), heldEntry(post(3, "b", client.Queued))
	m, _ := holdShell(100, 30, denied(post(1, "refused", client.Failed)), a, b)
	m.discard = func(int, uint64) (client.OutboxEntry, bool) { return post(1, "refused", client.Failed), true }
	selectKey(t, m, 1)
	keys(m, "d")
	for _, k := range []uint64{2, 3} {
		if got := wordsOf(t, m, k); got != "queued" {
			t.Errorf("%d: %q", k, got)
		}
	}
	feed(m, outboxOf(noAnswer(post(2, "a", client.Sending)), b))
	if got := wordsOf(t, m, 3); got != "waiting for the message above" {
		t.Errorf("next event: %q", got)
	}
}

// F1: a holder that ends by itself, with no discard: what was behind it says
// what the event that lacks the holder makes of it.
func TestWaitingHolderEnds(t *testing.T) {
	holder := noAnswer(mvOf(1, client.Sending))
	a, b := post(2, "a", client.Queued), saveOf(3, "newer", client.Queued)
	for _, tc := range []struct {
		name  string
		after []client.OutboxEntry
		want  [2]string
	}{
		{"the next one is sent", []client.OutboxEntry{post(2, "a", client.Sending), b}, [2]string{"sending…", "saving…"}},
		{"the next one is refused", []client.OutboxEntry{denied(a), heldEntry(b)},
			[2]string{"failed: posting needs membership (denied)", "saving: waiting for your unsent message"}},
	} {
		m, _ := holdShell(100, 30, holder, heldEntry(a), heldEntry(b))
		if x, y := wordsOf(t, m, 2), wordsOf(t, m, 3); x != "waiting for the move to #ops" || y != "saving: waiting for the move to #ops" {
			t.Errorf("%s, before: %q, %q", tc.name, x, y)
		}
		feed(m, outboxOf(tc.after...))
		if got := [2]string{wordsOf(t, m, 2), wordsOf(t, m, 3)}; got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// F4: a save with no reply says what it is, under its message and at the
// bottom.
func TestNoReplyBottom(t *testing.T) {
	for _, tc := range []struct {
		e    client.OutboxEntry
		want string
	}{
		{mvOf(1, client.Sending), "moving to #ops: no reply yet"},
		{saveOf(1, "new words", client.Sending), "saving: no reply yet"},
		{delOf(1, client.Sending), "deleting: no reply yet"},
		{reactEntry(1, client.Sending, []string{"👍"}, nil), "adding 👍 to a message no longer loaded: no reply yet"},
	} {
		e := tc.e
		if e.Save != nil {
			e.Save.Message = 1
		} else {
			e.React.Message = 1
		}
		m, _ := holdShell(100, 30, noAnswer(e))
		if got := wordsOf(t, m, 1); got != tc.want {
			t.Errorf("%q, want %q", got, tc.want)
		}
	}
}

// threadRows is how many of the screen's rows name the thread.
func threadRows(m *Shell) int { return strings.Count(plainScreen(m), "new thread: pager rota") }

// F7: when the thread's row comes, what it says, and when it goes.
func TestWaitingThreadStates(t *testing.T) {
	th := func(st client.EntryState, mod func(*client.OutboxEntry)) client.OutboxEntry {
		e := threadOf(2, "pager rota", st)
		if mod != nil {
			mod(&e)
		}
		return e
	}
	clock, _ := outShell(Options{}, 100, 30)
	rate := func(e *client.OutboxEntry) { e.RetryAt = clock.clock().Add(45 * time.Second) }
	offline := serverMsg{0, client.StateChanged{State: client.Backoff}}
	for _, tc := range []struct {
		name string
		msgs []any
		want string
	}{
		{"sent at once", []any{th(client.Sending, nil)}, ""},
		{"behind a message being sent", []any{outboxOf(post(1, "x", client.Sending), th(client.Queued, nil))}, ""},
		{"rate limited", []any{th(client.Queued, rate)}, "rate limited — sending again in 45s"},
		{"queued offline", []any{offline, th(client.Queued, nil)}, "queued (offline)"},
		{"unconfirmed offline", []any{offline, th(client.Unconfirmed, nil)}, "creating…"},
		{"a drop with no outbox event", []any{th(client.Queued, nil), offline}, "queued (offline)"},
		{"queued live keeps it", []any{th(client.Queued, rate), th(client.Queued, nil)}, "queued"},
		{"may be posted", []any{th(client.Queued, rate), th(client.Queued, func(e *client.OutboxEntry) { e.MayBePosted = true })}, "queued — it may have been created already"},
		{"sending keeps it", []any{th(client.Queued, rate), th(client.Sending, nil)}, "creating…"},
		{"joining", []any{th(client.Queued, rate), th(client.Queued, func(e *client.OutboxEntry) { e.Joining = true })}, "joining #general…"},
		{"no reply", []any{th(client.Queued, rate), noAnswer(th(client.Sending, nil))}, "no reply yet"},
		{"made", []any{th(client.Queued, rate), outboxOf()}, ""},
		{"refused", []any{th(client.Queued, rate), denied(th(client.Failed, nil))}, ""},
		{"another user", []any{th(client.Queued, rate), th(client.Failed, func(e *client.OutboxEntry) {
			e.Failure = &client.Failure{Cause: client.OtherUser, MadeAs: "guest"}
		})}, ""},
		{"dropped", []any{th(client.Queued, rate), th(client.Sending, func(e *client.OutboxEntry) {
			e.NoReply, e.Stalled, e.HeardSince = true, true, true
		})}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := holdShell(100, 30)
			m.discard = func(int, uint64) (client.OutboxEntry, bool) { return th(client.Failed, nil), true }
			m.servers[0].cmds[2] = cmdNote{create: true, thread: true}
			for _, msg := range tc.msgs {
				if e, ok := msg.(client.OutboxEntry); ok {
					feed(m, outboxOf(e))
				} else {
					feed(m, msg.(serverMsg))
				}
			}
			if tc.want == "" {
				if n := threadRows(m); n != 0 {
					t.Errorf("a row:\n%s", plainScreen(m))
				}
				return
			}
			if _, ok := lineWith(m, tc.want); !ok || threadRows(m) != 1 {
				t.Errorf("no row %q:\n%s", tc.want, plainScreen(m))
			}
		})
	}
}

// F6: a thread made from a thread waits in the parent's room; a parent that
// is gone, in the server's first room; a thread that joins shows in its own
// room alone.
func TestWaitingThreadRoom(t *testing.T) {
	th := heldEntry(threadOf(2, "pager rota", client.Queued))
	gone := th
	gone.Room = "nowhere"
	m, _ := holdShell(100, 30, th)
	for _, tc := range []struct {
		e    client.OutboxEntry
		ref  roomRef
		rows int
	}{
		{th, roomRef{0, "general"}, 1},
		{th, roomRef{0, "ops"}, 0},
		{gone, m.order[0].ref, 1},
		{gone, roomRef{0, "general"}, 0},
	} {
		m, _ := holdShell(100, 30, tc.e)
		if got := len(m.postsAt(tc.ref)); got != tc.rows {
			t.Errorf("parent %s in %s: %d rows", tc.e.Room, tc.ref.id, got)
		}
	}
	joins := th
	joins.Joins, joins.Room = true, "lab"
	m, _ = holdShell(100, 30, joins)
	for _, r := range m.order {
		if len(m.postsAt(r.ref)) != 0 {
			t.Errorf("closed room: a row in %s", r.ref.id)
		}
	}
	// Open to read and viewed: in that room alone.
	m, _, _ = readingShell(t, Options{}, 100, 30)
	m.servers[0].cmds = map[uint64]cmdNote{2: {create: true, thread: true}}
	feed(m, outboxOf(joins))
	for _, r := range m.order {
		want := 0
		if r.ref == labRef {
			want = 1
		}
		if got := len(m.postsAt(r.ref)); got != want {
			t.Errorf("open to read: %d rows in %s", got, r.ref.id)
		}
	}
}

// typedThread is a /thread typed in the thread #th1, joined, of #far, which is
// not: its entry is held, or as mod makes it.
func typedThread(t *testing.T, mod func(*client.OutboxEntry)) (*Shell, client.OutboxEntry) {
	t.Helper()
	m, _ := holdShell(100, 30)
	m.createRoom = func(_ int, n client.NewRoom) (uint64, error) {
		if n.Parent != "far" {
			t.Fatalf("made under %q", n.Parent)
		}
		return 2, nil
	}
	feed(m, roomsPut(0, client.Room{ID: "th1", Title: "deploys", Parent: "far"}))
	m.goTo(roomRef{0, "th1"})
	joinLineRun(m, "/thread pager rota")
	if _, ok := m.servers[0].cmds[2]; !ok || m.cur.id != "th1" {
		t.Fatalf("not made, in %v: %q\n%s", m.cur, noteText(m), plainScreen(m))
	}
	e := heldEntry(threadOf(2, "pager rota", client.Queued))
	e.Room = "far"
	if mod != nil {
		mod(&e)
	}
	feed(m, outboxOf(e))
	return m, e
}

// onlyIn checks that the thread, entry 2, has its row in ref's pane and in no
// other; in none for nowhere. It counts as unsent all the same.
var nowhere = roomRef{srv: -1}

func onlyIn(t *testing.T, what string, m *Shell, ref roomRef) {
	t.Helper()
	refs := []roomRef{{0, ""}}
	for _, r := range m.order {
		refs = append(refs, r.ref)
	}
	found := false
	for _, r := range refs {
		has := slices.Contains(keysAt(m, r), 2)
		found = found || has
		if has != (r == ref) {
			t.Errorf("%s: a row in %q: %t, want it in %q alone", what, r.id, has, ref.id)
		}
	}
	if !found && ref != nowhere {
		t.Errorf("%s: no row", what)
	}
	if n, _, _, _ := m.unsent(); n < 1 {
		t.Errorf("%s: not counted", what)
	}
}

// F6 (C8): a /thread typed in a thread whose room is not joined waits in the
// thread it was typed in, moves to the room it is made under once that one is
// joined or open to read, and goes to the first room when both are gone.
func TestWaitingThreadTypedRoom(t *testing.T) {
	th1, far := roomRef{0, "th1"}, roomRef{0, "far"}
	m, _ := typedThread(t, nil)
	onlyIn(t, "typed", m, th1)
	if threadRows(m) != 1 {
		t.Errorf("not drawn:\n%s", plainScreen(m))
	}
	first, _ := m.firstRoom(0)

	feed(m, roomsPut(0, client.Room{ID: "far", Title: "Far"}))
	onlyIn(t, "its room joined", m, far)
	if threadRows(m) != 0 {
		t.Errorf("still drawn where it was typed:\n%s", plainScreen(m))
	}
	feed(m, roomsLeave(0, "far"))
	onlyIn(t, "its room left", m, th1)
	m.putPeek(far, client.NotJoinedRoom{ID: "far", Title: "Far"})
	m.reorder()
	onlyIn(t, "its room open to read", m, far)
	m.dropPeek()
	onlyIn(t, "its room closed", m, th1)
	feed(m, roomsLeave(0, "th1"))
	onlyIn(t, "both gone", m, first)
}

// F6: the row works where the thread was typed: the count, Up, the menu and d.
func TestWaitingThreadTypedRoomKeys(t *testing.T) {
	m, e := typedThread(t, nil)
	var gone []uint64
	m.discard = func(_ int, k uint64) (client.OutboxEntry, bool) {
		gone = append(gone, k)
		return e, true
	}
	if bar := lastRow(m); !strings.Contains(bar, "1 unsent") {
		t.Errorf("bar %q", bar)
	}
	keys(m, "up")
	if o := m.selOut(); o == nil || o.e.Key != 2 || o.keys != "d discard" {
		t.Fatalf("selected %+v", o)
	}
	keys(m, "enter")
	if got := menuWords(m); !slices.Equal(got, []string{"Copy text", "Discard"}) {
		t.Errorf("menu %q", got)
	}
	keys(m, "esc", "d")
	if !slices.Equal(gone, []uint64{2}) || noteText(m) != "discarded" || threadRows(m) != 0 {
		t.Errorf("d: %v, bar %q", gone, noteText(m))
	}
}

// F6: made with t in a thread open to read, of a joined room: once that room
// is left the row is in the open thread, and nowhere when that is closed too,
// also with no reply for 30 s. It is back once either is.
func TestWaitingThreadTypedOpenToRead(t *testing.T) {
	m, got, _ := changeShell(t, Options{}, 100, 30)
	openThread(t, m, "general")
	keys(m, "esc", "t")
	m.draft = []rune("pager rota")
	keys(m, "enter")
	if !slices.Equal(got.sent, []string{"create general pager rota false"}) {
		t.Fatalf("sent %q", got.sent)
	}
	s := &m.servers[0]
	s.cmds = map[uint64]cmdNote{2: s.cmds[801]} // onlyIn's key
	e := heldEntry(threadOf(2, "pager rota", client.Queued))
	feed(m, outboxOf(e))
	t1 := roomRef{0, "t-1"}
	onlyIn(t, "queued", m, generalRef)
	feed(m, roomsLeave(0, "general"))
	onlyIn(t, "its room left", m, t1)
	keys(m, "up")
	if o := m.selOut(); o == nil || o.e.Key != 2 || o.keys != "d discard" {
		t.Errorf("selected %+v\n%s", o, plainScreen(m))
	}
	keys(m, "enter")
	if got := menuWords(m); !slices.Equal(got, []string{"Copy text", "Discard"}) {
		t.Errorf("menu %q", got)
	}
	keys(m, "esc", "i")
	m.dropPeek()
	onlyIn(t, "both closed", m, nowhere)
	if n, _, _, _ := m.unsent(); n != 1 {
		t.Errorf("%d unsent", n)
	}
	e = noAnswer(e)
	e.Held = false
	feed(m, outboxOf(e))
	onlyIn(t, "both closed, no reply", m, nowhere)
	openThread(t, m, "general")
	onlyIn(t, "open again", m, t1)
	m.dropPeek()
	feed(m, roomsPut(0, client.Room{ID: "general", Title: "general"}))
	onlyIn(t, "its room joined again", m, generalRef)
}

// F2, F6: `the message above` compares the rows as drawn. The holder, a message
// to the room not joined, is in the server's first room: above the thread's row
// only where that is the room the thread was typed in, with no unsent message
// of that room between them.
func TestWaitingThreadTypedAbove(t *testing.T) {
	head := denied(post(1, "refused", client.Failed))
	head.Post.RoomID = "far"
	own := post(1, "of the thread", client.Queued)
	own.Post.RoomID = "th1"
	for _, tc := range []struct {
		name  string
		alone bool   // #th1 is the one room, so the first
		own   string // where an unsent message of #th1 is
		want  string
	}{
		{"the holder in another room", false, "", "waiting for your unsent message"},
		{"and an unsent message right above", false, "between", "waiting for your unsent message"},
		{"the holder right above", true, "", "waiting for the message above"},
		{"an unsent message between", true, "between", "waiting for your unsent message"},
		{"an unsent message before both", true, "before", "waiting for the message above"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, e := typedThread(t, nil)
			if tc.alone {
				for _, r := range slices.Clone(m.order) {
					if r.ref.srv == 0 && r.ref.id != "th1" {
						feed(m, roomsLeave(0, r.ref.id))
					}
				}
			}
			m.servers[0].cmds[10] = m.servers[0].cmds[2]
			e.Key = 10
			h, o := head, own
			h.Key, o.Key = 5, 7
			es := []client.OutboxEntry{h, e}
			switch tc.own {
			case "before":
				o.Key = 3
				es = []client.OutboxEntry{o, h, e}
			case "between":
				es = []client.OutboxEntry{h, o, e}
			}
			feed(m, outboxOf(es...))
			if got := keysAt(m, roomRef{0, "th1"}); !slices.Contains(got, 10) {
				t.Fatalf("rows %v", got)
			}
			if got := wordsOf(t, m, 10); got != tc.want {
				t.Errorf("%q, want %q\n%s", got, tc.want, plainScreen(m))
			}
		})
	}
}

// F8, F9, F10: the thread row's keys in each state; its menu; the input's
// hint; the counts.
func TestWaitingThreadKeys(t *testing.T) {
	never := heldEntry(threadOf(2, "pager rota", client.Queued))
	sending := threadOf(2, "pager rota", client.Sending)
	maybe := threadOf(2, "pager rota", client.Queued)
	maybe.MayBePosted = true
	for _, tc := range []struct {
		name string
		e    client.OutboxEntry
		said string
	}{
		{"never sent", never, "discarded"},
		{"sending", sending, "discarded; it may still be created"},
		{"unconfirmed", threadOf(2, "pager rota", client.Unconfirmed), "discarded; it may still be created"},
		{"no reply", noAnswer(sending), "discarded; it may still be created"},
		{"may be posted", maybe, "discarded; it may have been created"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			shell := func() (*Shell, *outbox) {
				m, s := holdShell(100, 30, never)
				feed(m, outboxOf(tc.e))
				m.discard = func(_ int, k uint64) (client.OutboxEntry, bool) {
					s.discards = append(s.discards, k)
					return tc.e, true
				}
				return m, s
			}
			m, s := shell()
			if bar := lastRow(m); strings.Contains(bar, "retry or discard") || !strings.Contains(bar, "1 unsent") {
				t.Errorf("bar %q", bar)
			}
			keys(m, "up")
			if o := m.selOut(); o == nil || o.keys != "d discard" || o.retry || o.edit || o.attention {
				t.Fatalf("selected %+v", o)
			}
			if bar := lastRow(m); !strings.Contains(bar, "Enter actions · d discard") || strings.Contains(bar, "e edit") {
				t.Errorf("hint %q", bar)
			}
			for _, k := range []string{"e", "t", "+", "r"} {
				keys(m, k)
				if len(s.discards) != 0 || len(m.draft) != 0 || m.top() != modeSelection {
					t.Fatalf("%s did something: %q", k, noteText(m))
				}
			}
			copies(t, keys(m, "c"), "pager rota")
			keys(m, "enter")
			if got := menuWords(m); !slices.Equal(got, []string{"Copy text", "Discard"}) || m.msgMenuTitle(100).String() != "your new thread" {
				t.Errorf("menu %q %q", got, m.msgMenuTitle(100))
			}
			feed(m, outboxOf())
			if m.msgMenu != nil || threadRows(m) != 0 {
				t.Errorf("gone under the menu: menu %v", m.msgMenu != nil)
			}
			m, s = shell()
			m.jf = &joinFollow{srv: 0, create: true, keyed: true, key: 2}
			keys(m, "up", "d")
			if noteText(m) != tc.said || !slices.Equal(s.discards, []uint64{2}) || m.jf != nil || threadRows(m) != 0 {
				t.Errorf("d: %q %v, follow %v", noteText(m), s.discards, m.jf)
			}
		})
	}
}

// F8: a second tap opens the row's menu, as Enter does.
func TestWaitingThreadTap(t *testing.T) {
	m, _ := holdShell(100, 30, noAnswer(mvOf(1, client.Sending)), heldEntry(threadOf(2, "pager rota", client.Queued)))
	tap(t, m, 60, rowWith(m, "new thread: pager rota"))
	if o := m.selOut(); o == nil || o.e.Key != 2 || m.msgMenu != nil {
		t.Fatalf("the first tap: %+v, menu %v", o, m.msgMenu != nil)
	}
	tap(t, m, 60, rowWith(m, "new thread: pager rota"))
	if got := menuWords(m); !slices.Equal(got, []string{"Copy text", "Discard"}) {
		t.Errorf("the second tap: menu %q\n%s", got, plainScreen(m))
	}
}

// F8: the row leaves the outbox while selected: the selection goes to the
// nearest row. An open menu closes by itself, saying nothing, as for any row
// that goes, and a key meant for it discards nothing.
func TestWaitingThreadGoesSelected(t *testing.T) {
	first, th := noAnswer(post(1, "first", client.Sending)), heldEntry(threadOf(2, "pager rota", client.Queued))
	for _, menu := range []bool{false, true} {
		m, s := holdShell(100, 30, first, th)
		selectKey(t, m, 2)
		if menu {
			keys(m, "enter")
			if m.msgMenu == nil {
				t.Fatal("no menu")
			}
		}
		feed(m, outboxOf(first))
		if o := m.selOut(); o == nil || o.e.Key != 1 || m.msgMenu != nil || noteText(m) != "" {
			t.Errorf("menu %t: selected %+v, menu %v, bar %q", menu, o, m.msgMenu != nil, noteText(m))
		}
		if menu {
			keys(m, "d")
			if len(s.discards) != 0 {
				t.Errorf("d, meant for the menu, discarded %v", s.discards)
			}
		}
	}
}

// F6: a title that names a room or holds an Apron link is drawn as it will
// be created, never with the room's title or the link's label.
func TestWaitingThreadTitleAsTyped(t *testing.T) {
	const title = "#ops is broken, see https://link.apron.chat/#room=ops"
	m := labelShell(Options{}, 120, 30, "hello", chat())
	feed(m, serverMsg{0, client.RoomList{Listed: true, Rooms: []client.RoomRow{
		{Room: client.Room{ID: "general", Title: "General"}}, {Room: client.Room{ID: "ops", Title: "Kitchen"}}}}})
	m.servers[0].cmds = map[uint64]cmdNote{2: {create: true, thread: true}}
	feed(m, outboxOf(noAnswer(post(1, title, client.Sending)), heldEntry(threadOf(2, title, client.Queued))))
	p := plainScreen(m)
	if !strings.Contains(p, "#Kitchen is broken, see ↗ ") {
		t.Errorf("the message has no room title and label:\n%s", p)
	}
	if !strings.Contains(p, "new thread: "+title) {
		t.Errorf("the title is not as typed:\n%s", p)
	}
}

// F8: where another row needs you, Up selects it and not the thread under
// it, with up_edits_last too; with none, Up there edits your last message.
func TestWaitingThreadUp(t *testing.T) {
	th := heldEntry(threadOf(2, "pager rota", client.Queued))
	for _, o := range []Options{{}, {UpEditsLast: true}} {
		m, _ := holdShell(100, 30)
		m.opts = o
		m.servers[0].cmds[2] = cmdNote{create: true, thread: true}
		feed(m, outboxOf(denied(post(1, "refused", client.Failed)), th))
		keys(m, "up")
		if got := m.selOut(); got == nil || got.e.Key != 1 {
			t.Errorf("up_edits_last %t: selected %+v", o.UpEditsLast, got)
		}
	}
	mine := rec{id: at(4, 14, 27), from: "ada", name: "Ada", text: "back in 10 min"} // you, in this view
	m, _, _ := mvShell(Options{UpEditsLast: true}, 100, 30, adaRec, mine)
	m.servers[0].cmds = map[uint64]cmdNote{2: {create: true, thread: true}}
	m.servers[0].state = client.Backoff
	feed(m, outboxOf(threadOf(2, "pager rota", client.Queued)))
	keys(m, "up")
	if m.edit == nil || m.edit.base.ID != store.LogID(mine.id) {
		t.Errorf("up did not edit the message:\n%s", plainScreen(m))
	}
	// With no message of yours to edit, it selects the newest row: the thread's.
	m, _, _ = mvShell(Options{UpEditsLast: true}, 100, 30, bobRec)
	m.servers[0].cmds = map[uint64]cmdNote{2: {create: true, thread: true}}
	m.servers[0].state = client.Backoff
	feed(m, outboxOf(threadOf(2, "pager rota", client.Queued)))
	keys(m, "up")
	if o := m.selOut(); m.edit != nil || o == nil || o.e.Key != 2 {
		t.Errorf("nothing to edit: edit %v, selected %+v", m.edit != nil, o)
	}
}

// F8 (C9): with the row that needs you out of view above a short pane, only Up
// goes to it. A tap, a wheel step, Shift+Up, Esc and PgUp start at the bottom,
// where the pane is.
func TestWaitingThreadOnlyUpGoesToNeedy(t *testing.T) {
	es := []client.OutboxEntry{denied(post(1, "the refused one", client.Failed))}
	for k := uint64(2); k <= 9; k++ {
		es = append(es, behind(k))
	}
	es = append(es, heldEntry(threadOf(10, "pager rota", client.Queued)))
	shell := func(t *testing.T) *Shell {
		m, _ := holdShell(100, 14, es...)
		if _, ok := lineWith(m, "the refused one"); ok || threadRows(m) != 1 || m.top() != modeInput {
			t.Fatalf("the refused message is in view:\n%s", plainScreen(m))
		}
		return m
	}
	sel := func(t *testing.T, m *Shell, want uint64) {
		t.Helper()
		if o := m.selOut(); o == nil || o.e.Key != want {
			t.Fatalf("selected %+v, want row %d:\n%s", o, want, plainScreen(m))
		}
	}
	t.Run("up", func(t *testing.T) {
		m := shell(t)
		keys(m, "up")
		sel(t, m, 1)
		if _, ok := lineWith(m, "the refused one"); !ok {
			t.Errorf("not in view:\n%s", plainScreen(m))
		}
	})
	t.Run("tap", func(t *testing.T) {
		m := shell(t)
		y := rowWith(m, "behind 8")
		tap(t, m, 60, y)
		sel(t, m, 8)
		if got := rowWith(m, "behind 8"); got != y {
			t.Errorf("the row under the finger went from %d to %d:\n%s", y, got, plainScreen(m))
		}
	})
	for name, msg := range map[string]tea.Msg{"wheel": wheelAt(tea.MouseWheelUp, 60, 4), "shift+up": key("shift+up"), "esc": key("esc")} {
		t.Run(name, func(t *testing.T) {
			m := shell(t)
			y := rowWith(m, "behind 8")
			feed(m, msg)
			sel(t, m, 10)
			if got := rowWith(m, "behind 8"); got != y {
				t.Errorf("the view moved: %d to %d:\n%s", y, got, plainScreen(m))
			}
		})
	}
	t.Run("pgup", func(t *testing.T) {
		m := shell(t)
		top := strings.Split(plainScreen(m), "\n")
		keys(m, "pgup")
		// A page less two lines: the old view's second row is still shown, so
		// that no row between is skipped.
		p := plainScreen(m)
		var first string
		for _, l := range top {
			if i := strings.Index(l, "behind "); i >= 0 {
				first = l[i : i+len("behind 7")]
				break
			}
		}
		if o := m.selOut(); first == "" || !strings.Contains(p, first) || o == nil || o.e.Key == 1 {
			t.Errorf("selected %+v, %q not in view:\n%s", o, first, p)
		}
	})
}

// F1, F6 (C11): a title, and a room's in `the move to …`, are drawn plain,
// sanitized and within the pane.
func TestWaitingHostileNames(t *testing.T) {
	for _, title := range []string{"**bold** `code` [x](https://e.example/)", "a\x1b]0;t\x07b\x00c\u202ed\ne", strings.Repeat("long ", 60), strings.Repeat("長", 300)} {
		for _, w := range []int{44, 100} {
			m, _ := holdShell(w, 40, heldEntry(threadOf(2, title, client.Queued)))
			m.servers[0].saveBases = map[uint64]store.Message{1: {ID: store.LogID(adaRec.id)}}
			m.servers[0].saveMoves = map[uint64]string{1: title}
			feed(m, outboxOf(noAnswer(mvOf(1, client.Sending)), heldEntry(threadOf(2, title, client.Queued))))
			screen := plainScreen(m)
			if !strings.Contains(screen, "waiting for the move to") || strings.Contains(screen, "waiting for the move to ops") {
				t.Errorf("the room's title is not in the words:\n%s", screen)
			}
			for _, bad := range []string{"\x1b", "\x00", "\x07", "\u202e"} {
				if strings.Contains(screen, bad) {
					t.Errorf("%q drawn: %q", title, bad)
				}
			}
			for _, l := range strings.Split(screen, "\n") {
				if ansi.StringWidth(l) > w {
					t.Errorf("%d columns: %q", w, l)
				}
			}
			if strings.HasPrefix(title, "**") && w == 100 && !strings.Contains(screen, "↳ new thread: **bold** `code`") {
				t.Errorf("markdown drawn as such:\n%s", screen)
			}
		}
	}
}

// F9: a held row that says `the message above` names it in the menu and the
// refusals; another does not.
func TestWaitingRetryWords(t *testing.T) {
	clock, _ := outShell(Options{}, 100, 30)
	waits := post(1, "first", client.Queued)
	waits.RetryAt = clock.clock().Add(5 * time.Second)
	for _, tc := range []struct {
		es        []client.OutboxEntry
		row       uint64
		menu, say string
	}{
		{[]client.OutboxEntry{waits, behind(2)}, 2, "Try the one above again", "the one above is sent again in 5s"},
		{[]client.OutboxEntry{waits, behind(2), behind(3)}, 3, "Try the one it waits for again", "the one it waits for is sent again in 5s"},
		{[]client.OutboxEntry{stalledPost(1), behind(2), behind(3), theirsFailed(4)}, 3, "Send the one it waits for as @lars", ""},
	} {
		m, _ := queueShell(tc.es...)
		selectKey(t, m, tc.row)
		if tc.say != "" {
			pressRetry(m)
			if noteText(m) != tc.say {
				t.Errorf("row %d: %q, want %q", tc.row, noteText(m), tc.say)
			}
		}
		if m.selOut() == nil {
			t.Fatalf("row %d: no longer selected", tc.row)
		}
		m.menuEnter, m.triedAt, m.cameAt = time.Time{}, time.Time{}, time.Time{}
		keys(m, "enter")
		if got := menuWords(m); len(got) == 0 || got[0] != tc.menu {
			t.Errorf("row %d: menu %q, want %q", tc.row, got, tc.menu)
		}
	}
	// The session marks a failed row behind a failed one held too: its menu
	// says what a retry does, not what it waits for.
	for _, tc := range []struct {
		name string
		es   []client.OutboxEntry
		want string
	}{
		{"made as another", []client.OutboxEntry{theirsFailed(1), theirsFailed(2), theirsFailed(3)}, "Send as @lars"},
		{"another in the queue", []client.OutboxEntry{theirsFailed(1), mineFailed(2), mineFailed(3)}, "Try all again as @lars"},
		{"yours", []client.OutboxEntry{mineFailed(1), mineFailed(2), mineFailed(3)}, "Try again"},
	} {
		tc.es[1].Held, tc.es[2].Held = true, true
		for _, key := range []uint64{2, 3} {
			m, _ := queueShell(tc.es...)
			selectKey(t, m, key)
			o := m.selOut()
			if got, _ := m.retryWords(o); got != tc.want || !strings.HasPrefix(o.words, "failed: ") {
				t.Errorf("%s, row %d: %q (%q), want %q", tc.name, key, got, o.words, tc.want)
			}
		}
	}
	// A move ahead in a room open to read, of a held row.
	for _, tc := range []struct {
		above bool
		want  string
	}{
		{true, "discard the move or command above first"},
		{false, "discard the move or command ahead of it first"},
	} {
		m, _, _ := readingShell(t, Options{}, 100, 30)
		e := labPost(7, "x", client.Queued)
		e.Held = true
		feed(m, outboxOf(client.OutboxEntry{Key: 6, Method: proto.MethodCommand, State: client.Failed,
			Command: client.Command{RoomID: "lab", Text: "/me waves"}, Failure: &client.Failure{Cause: client.NoCommands}}, e))
		if r := m.queueRefusal(0, &outRow{e: e, above: tc.above}); r == nil || r.why != tc.want {
			t.Errorf("above %t: %+v", tc.above, r)
		}
	}
}

// F10 (C14): a waiting thread counts as one unsent, and Ctrl+C says so.
func TestWaitingThreadCounts(t *testing.T) {
	m, _ := holdShell(100, 30, denied(post(1, "refused", client.Failed)), heldEntry(threadOf(2, "pager rota", client.Queued)))
	if n, failed, written, _ := m.unsent(); n != 2 || failed != 1 || written != 0 {
		t.Errorf("unsent %d %d %d", n, failed, written)
	}
	keys(m, "ctrl+c")
	if m.confirm == nil || !strings.Contains(m.confirm.question, "quit and drop 2 unsent?") {
		t.Errorf("question %+v", m.confirm)
	}
}

// C13: steps 8 and 10 of the mockup, and a thread's menu.
func TestWaitingRowsGolden(t *testing.T) {
	old := rec{id: at(4, 14, 23), from: "lars", name: "Lars", text: "rolling back nwo"}
	mine := rec{id: at(4, 14, 27), from: "lars", name: "Lars", text: "back in 10 min"}
	bob := rec{id: at(4, 14, 25), from: "bob", name: "Bob", text: "all quiet on #ops"}
	on := func(e client.OutboxEntry, id int64) client.OutboxEntry {
		e.Save.Message = store.LogID(id)
		return e
	}
	th := heldEntry(threadOf(5, "pager rota", client.Queued))
	step8 := []client.OutboxEntry{denied(post(4, "the deploy broke the login page", client.Failed)),
		heldEntry(on(mvOf(6, client.Queued), adaRec.id)), heldEntry(on(saveOf(7, "rolling back now", client.Queued), old.id)),
		heldEntry(on(delOf(8, client.Queued), mine.id)), heldEntry(threadOf(9, "pager rota", client.Queued))}
	step10 := []client.OutboxEntry{noAnswer(on(mvOf(1, client.Sending), adaRec.id)),
		heldEntry(on(delOf(2, client.Queued), mine.id)), th}
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
		es   []client.OutboxEntry
		keys []string
	}{
		{"step8_44", Options{}, 44, 30, step8, nil},
		{"step8_100", Options{}, 100, 30, step8, nil},
		{"step8_ascii", Options{ASCII: true, NoColor: true}, 100, 30, step8, nil},
		{"step10_44", Options{}, 44, 30, step10, nil},
		{"step10_100", Options{}, 100, 30, step10, nil},
		{"menu_44", Options{}, 44, 30, step10, []string{"up", "enter"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _ := mvShell(tc.o, tc.w, tc.h, adaRec, old, bob, mine)
			v := &m.servers[0]
			v.state = client.Live
			v.saveBases, v.saveMoves, v.cmds = map[uint64]store.Message{}, map[uint64]string{}, map[uint64]cmdNote{}
			for _, e := range tc.es {
				switch {
				case e.Save != nil:
					v.saveBases[e.Key] = store.Message{ID: e.Save.Message}
					v.saveMoves[e.Key] = "#ops"
				case e.Create:
					v.cmds[e.Key] = cmdNote{create: true, thread: true}
				}
			}
			feed(m, outboxOf(tc.es...))
			keys(m, tc.keys...)
			golden.RequireEqual(t, []byte(m.View().Content))
		})
	}
}
