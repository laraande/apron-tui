package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// The question before a write joins a room open to read (slice M3.10k3,
// docs/briefs/M3.10k3.md).

const (
	postQuestion   = "posting joins #Lab, and its members see it: join and send? y/N"
	reactQuestion  = "reacting joins #Lab, and its members see it: join and react? y/N"
	removeQuestion = "removing it joins #Lab, and its members see it: join and remove? y/N"
	noLonger       = "nothing sent: #Lab is no longer open"
	otherAccount   = "nothing sent: you are signed in as another account now"
)

// questionOf is the question open, or "".
func questionOf(m *Shell) string {
	if !m.asking() {
		return ""
	}
	return m.confirm.question
}

// labReacted is a view of #Lab whose message has your 👍.
func labReacted() serverMsg {
	ev := labMsgs()
	v := ev.ev.(client.RoomView)
	for i := range v.Rows {
		if v.Rows[i].Kind == store.RowMessage {
			v.Rows[i].Mine = client.MySet{Emojis: []string{"👍"}}
		}
	}
	return serverMsg{0, v}
}

// reached is what reached a session: posts, reactions and joins.
func reached(s *outbox, rec *joinRec, got *joinHooks) int {
	return len(s.posts) + len(got.reacts) + len(rec.rooms)
}

// C1 (B1, B10): a message, a // line and a reply ask; before y nothing is
// queued, joined or saved; y and Y send each with its join and reply_to.
func TestAskJoinPosts(t *testing.T) {
	for name, tc := range map[string]struct {
		line, want string
		reply      bool
		yes        string
	}{
		"message":    {line: "hello", want: "hello", yes: "y"},
		"slash line": {line: "//x", want: "/x", yes: "Y"},
		"reply":      {line: "yes", want: "yes", reply: true, yes: "y"},
	} {
		t.Run(name, func(t *testing.T) {
			m, s, rec, got := joiningShell(t, Options{}, 100, 30)
			id := ""
			if tc.reply {
				keys(m, "esc", "r")
				id = store.LogID(at(4, 15, 0)).String()
			}
			joinLineRun(m, tc.line)
			if questionOf(m) != postQuestion || reached(s, rec, got) != 0 || len(m.historyHere()) != 0 || string(m.draft) != tc.line || len(m.servers[0].agreed) != 0 {
				t.Fatalf("asked %q, sent %v, draft %q, history %v", questionOf(m), s.posts, string(m.draft), m.historyHere())
			}
			step(m, settleTime)
			keys(m, tc.yes)
			if len(s.posts) != 1 || !s.posts[0].Join || s.posts[0].Text != tc.want || s.posts[0].ReplyTo != id || s.posts[0].RoomID != "lab" {
				t.Fatalf("posts %+v", s.posts)
			}
			if len(m.draft) != 0 || m.replying() || m.asking() || noteText(m) != "" || !slices.Equal(m.historyHere(), []string{tc.line}) {
				t.Errorf("draft %q, replying %v, bar %q, history %v", string(m.draft), m.replying(), noteText(m), m.historyHere())
			}
		})
	}
}

// C2 (B1, B9): a pick by digit, by the search's Enter and one that takes a
// reaction back ask; y sends it with its join, and only then the recent
// emojis change; r, + and /join ask nothing.
func TestAskJoinPicks(t *testing.T) {
	for name, tc := range map[string]struct {
		view     serverMsg
		pick     func(m *Shell)
		question string
		want     string
	}{
		"digit":  {labMsgs(), func(m *Shell) { keys(m, "esc", "+", "1") }, reactQuestion, " lab +👍 -"},
		"search": {labMsgs(), func(m *Shell) { keys(m, "esc", "+"); keys(m, typed(":eyes")...); keys(m, "enter") }, reactQuestion, " lab +👀 -"},
		"remove": {labReacted(), func(m *Shell) { keys(m, "esc", "+", "1") }, removeQuestion, " lab + -👍"},
	} {
		t.Run(name, func(t *testing.T) {
			m, s, rec, got := joiningShell(t, Options{}, 100, 30)
			feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "lars"}}}, tc.view)
			recent := slices.Clone(m.recentEmojis())
			keys(m, "esc", "r")
			keys(m, "esc", "esc", "+")
			if m.asking() || m.top() != modeReact {
				t.Fatalf("r and +: asked %q, mode %v", questionOf(m), m.top())
			}
			keys(m, "esc", "i")
			tc.pick(m)
			if questionOf(m) != tc.question || reached(s, rec, got) != 0 || m.top() != modeConfirm || m.react != nil {
				t.Fatalf("asked %q, sent %v", questionOf(m), got.reacts)
			}
			if !slices.Equal(m.recentEmojis(), recent) {
				t.Errorf("recent before y: %v", m.recentEmojis())
			}
			joinYes(m)
			if len(got.reacts) != 1 || !strings.Contains(got.reacts[0], tc.want) || m.top() != modeSelection || noteText(m) != "" {
				t.Errorf("reactions %v, mode %v, bar %q", got.reacts, m.top(), noteText(m))
			}
			if name == "search" && m.recentEmojis()[0] != "👀" {
				t.Errorf("recent after y: %v", m.recentEmojis())
			}
		})
	}
	m, _, rec, _ := joiningShell(t, Options{}, 100, 30)
	joinLineRun(m, "/join")
	if m.asking() || len(rec.rooms) != 1 {
		t.Errorf("/join: asked %q, joins %v", questionOf(m), rec.rooms)
	}
}

// C3 (B1): Enter on a failed row and on one left from when the room was joined
// asks nothing.
func TestAskJoinRetry(t *testing.T) {
	left := labPost(1, "hello", client.Failed)
	left.Joins, left.Post.Join = false, false
	left.Failure = &client.Failure{Cause: client.Rejected, Err: nope}
	for name, e := range map[string]client.OutboxEntry{"refused": labRefused(1, "hello", nope), "left": left} {
		t.Run(name, func(t *testing.T) {
			m, _, _, got := joiningShell(t, Options{}, 100, 30)
			feed(m, outboxOf(e))
			keys(m, "up", "enter")
			if m.asking() || !slices.Equal(got.retries, []uint64{1}) {
				t.Errorf("asked %q, retries %v", questionOf(m), got.retries)
			}
		})
	}
}

// C4 (B2, B11): what k1 refuses is refused before the question; a message
// too long to send is said after y.
func TestAskJoinRefusedFirst(t *testing.T) {
	deleted := func(m *Shell) {
		st := store.New(store.Config{History: true})
		st.ApplyMessage([]byte(rec{id: at(4, 15, 0), from: "bob", name: "Bob", text: "gone", room: "lab"}.json()))
		st.ApplyMessage([]byte(`{"log_id":"` + fmt.Sprint(at(4, 15, 2)) + `","message_id":"` + fmt.Sprint(at(4, 15, 0)) + `","room_id":"lab","deleted":true,"from":{"user_id":"bob"}}`))
		feed(m, serverMsg{0, roomViewOf(st, "lab", "ada")})
	}
	state := func(s client.State) func(m *Shell) {
		return func(m *Shell) { feed(m, serverMsg{0, client.StateChanged{State: s}}) }
	}
	for name, tc := range map[string]struct {
		set  func(m *Shell)
		say  string
		pick bool // the pick is checked, not the message
	}{
		"connecting":   {set: state(client.Connecting), say: "! not connected, nothing sent"},
		"backoff":      {set: state(client.Backoff), say: "! not connected, nothing sent"},
		"signing in":   {set: state(client.SigningIn), say: "! not connected, nothing sent"},
		"listing":      {set: state(client.Listing), say: "! not connected, nothing sent"},
		"ended":        {set: state(client.Closed), say: "! Example Chat is not signed in: nothing sent"},
		"no rooms":     {set: func(m *Shell) { srvFrame(m, 0, "Example Chat", "history", "reactions") }, say: "Example Chat has no rooms"},
		"deleted":      {set: deleted, say: "can't react to a deleted message", pick: true},
		"no reactions": {set: func(m *Shell) { srvFrame(m, 0, "Example Chat", "rooms", "history") }, say: "this server doesn't allow reactions", pick: true},
		"backoff pick": {set: state(client.Backoff), say: "! not connected, nothing sent", pick: true},
	} {
		t.Run(name, func(t *testing.T) {
			m, s, rec, got := joiningShell(t, Options{}, 100, 30)
			if tc.pick {
				keys(m, "esc", "+")
				tc.set(m)
				keys(m, "1")
			} else {
				tc.set(m)
				joinLineRun(m, "hello")
			}
			if m.asking() || reached(s, rec, got) != 0 {
				t.Errorf("asked %q, sent %v %v", questionOf(m), s.posts, got.reacts)
			}
			if got := noteText(m); got != tc.say {
				t.Errorf("bar %q, want %q", got, tc.say)
			}
		})
	}
	// Signed out closes the room: nothing typed joins it.
	m, s, rec, got := joiningShell(t, Options{}, 100, 30)
	feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}})
	joinLineRun(m, "hello")
	if m.reading() || m.asking() || len(rec.rooms)+len(got.reacts) != 0 || slices.ContainsFunc(s.posts, func(p client.Post) bool { return p.Join }) {
		t.Errorf("asked %q, posts %v", questionOf(m), s.posts)
	}

	m, s, rec, got = joiningShell(t, Options{}, 100, 30)
	s.err = &proto.TooLargeError{Size: 2 * proto.MaxFrameSize}
	joinLineRun(m, "hello")
	if questionOf(m) != postQuestion {
		t.Fatalf("asked %q, bar %q", questionOf(m), noteText(m))
	}
	joinYes(m)
	if !strings.HasPrefix(noteText(m), "! too long to send:") || string(m.draft) != "hello" || len(rec.rooms)+len(got.reacts) != 0 || len(m.servers[0].agreed) != 0 {
		t.Errorf("bar %q, draft %q", noteText(m), string(m.draft))
	}
}

// C5 (B3, B4): when a write in a room open to read asks, by what waits
// there.
func TestAskJoinWhatWaits(t *testing.T) {
	queued := labPost(1, "one", client.Queued)
	joining := queued
	joining.Joining = true
	waiting := queued
	waiting.RetryAt = time.Now().Add(time.Hour)
	written := queued
	written.Written = time.Now()
	failed := labRefused(1, "one", nope)
	behind := labPost(2, "two", client.Queued)
	behind.Held = true
	// Writes left from when the room was joined have no join.
	left := labPost(1, "one", client.Queued)
	left.Joins, left.Post.Join = false, false
	leftReact := client.OutboxEntry{Key: 3, Method: proto.MethodReactions, State: client.Queued,
		React: &client.ReactInfo{Message: 1, Room: "lab"}}
	leftEdit := client.OutboxEntry{Key: 4, Method: proto.MethodMessage, State: client.Failed, Post: client.Post{RoomID: "lab"},
		Save:    &client.SaveInfo{Kind: client.SaveDelete, Message: 1, From: "lab"},
		Failure: &client.Failure{Cause: client.Rejected, Err: nope}}
	leftCommand := client.OutboxEntry{Key: 5, Method: proto.MethodCommand, State: client.Failed,
		Command: client.Command{RoomID: "lab", Text: "/kick bob"}, Failure: &client.Failure{Cause: client.NoCommands}}
	out := func(e ...client.OutboxEntry) func(m *Shell) { return func(m *Shell) { feed(m, outboxOf(e...)) } }
	join := func(m *Shell) { joinLineRun(m, "/join") }
	for name, tc := range map[string]struct {
		set  func(m *Shell)
		asks bool
	}{
		"nothing":                     {func(*Shell) {}, true},
		"y just given":                {func(m *Shell) { joinSay(m, "one") }, false},
		"a second Enter before event": {func(m *Shell) { joinSay(m, "one"); feed(m, outboxOf()) }, false},
		"a pick just agreed": {func(m *Shell) {
			keys(m, "esc", "+", "1")
			joinYes(m)
			keys(m, "i")
		}, false},
		"queued":        {out(queued), false},
		"joining":       {out(joining), false},
		"server's wait": {out(waiting), false},
		"not live": {func(m *Shell) {
			feed(m, outboxOf(queued), serverMsg{0, client.StateChanged{State: client.Backoff}})
		}, false},
		"/join queued":         {join, false},
		"failed, /join queued": {func(m *Shell) { feed(m, outboxOf(failed)); join(m) }, false},
		"failed, /join not answered": {func(m *Shell) {
			feed(m, outboxOf(failed))
			join(m)
			e := joinEntry(401, "lab", client.Queued)
			e.Written = time.Now()
			feed(m, outboxOf(e, failed))
		}, false},
		"failed, /join refused": {func(m *Shell) {
			feed(m, outboxOf(failed))
			join(m)
			feed(m, joinEnd(401, "lab", nope), outboxOf(failed))
		}, true},
		"/join answered": {func(m *Shell) { join(m); feed(m, joinEnd(401, "lab", nope)) }, true},
		"/join looking": {func(m *Shell) {
			joinLineRun(m, "/join Nowhere")
			if len(m.servers[0].joins) != 1 {
				t.Fatalf("not looking: %q", noteText(m))
			}
		}, true},
		"failed":                {out(failed), true},
		"failed, agreed behind": {out(failed, behind), true},
		"failed, Enter pressed": {func(m *Shell) { feed(m, outboxOf(failed, behind)); keys(m, "up", "up", "enter", "i") }, false},
		"last one discarded":    {func(m *Shell) { feed(m, outboxOf(joining)); keys(m, "up", "d", "i") }, true},
		"discarded, a late event": {func(m *Shell) {
			feed(m, outboxOf(joining))
			keys(m, "up", "d", "i")
			feed(m, outboxOf(joining)) // made before the d
		}, true},
		"failed one discarded, a late event": {func(m *Shell) {
			feed(m, outboxOf(failed, behind))
			keys(m, "up", "up", "d", "i")
			feed(m, outboxOf(failed, behind))
		}, false},
		"done before shown": {func(m *Shell) {
			keys(m, "esc", "+", "1") // the reaction is there already: no event lists it
			joinYes(m)
			keys(m, "i")
			feed(m, serverMsg{0, client.OutboxChanged{Last: 700}})
		}, true},
		"y given, an older event": {func(m *Shell) {
			keys(m, "esc", "+", "1")
			joinYes(m)
			keys(m, "i")
			feed(m, serverMsg{0, client.OutboxChanged{Last: 699}})
		}, false},
		"message left":           {out(left), true},
		"reaction left":          {out(leftReact), true},
		"edit left":              {out(leftEdit), true},
		"command left":           {out(leftCommand), true},
		"written, then the drop": {out(written), true},
		"join confirmed, no row": {func(m *Shell) { feed(m, labJoined) }, false},
		"confirmed before shown": {func(m *Shell) {
			joinSay(m, "one")
			feed(m, serverMsg{0, client.OutboxChanged{Last: 1, Confirmed: []client.Confirmed{{Key: 1, Post: client.Post{RoomID: "lab"}}}}})
		}, true},
		"refused before shown":     {func(m *Shell) { joinSay(m, "one"); feed(m, refusedEv(nil, client.JoinFailed{Room: "lab", Err: nope})) }, true},
		"join done before shown":   {func(m *Shell) { joinSay(m, "one"); feed(m, joinEnd(0, "lab", nope)) }, true},
		"another room's, not this": {out(func() client.OutboxEntry { e := queued; e.Post.RoomID = "general"; return e }()), true},
	} {
		t.Run(name, func(t *testing.T) {
			m, _, _, _ := joiningShell(t, Options{}, 100, 30)
			tc.set(m)
			m.draft, m.notice = nil, nil
			m.refusals = refusalBox{} // a refusal's box acknowledged
			state := m.servers[0].state
			joinLineRun(m, "next")
			if state != client.Live {
				if m.asking() || noteText(m) != "! not connected, nothing sent" {
					t.Errorf("not live: asked %q, bar %q", questionOf(m), noteText(m))
				}
				return
			}
			if got := m.asking(); got != tc.asks {
				t.Errorf("asks %v, want %v (bar %q)", got, tc.asks, noteText(m))
			}
		})
	}
}

// B3: a new session's keys start again, so a write agreed to in the old one
// is forgotten where a session is replaced, and the next write asks: one test
// for each place that does it.
func TestAskJoinSessionReplaced(t *testing.T) {
	for name, replace := range map[string]func(m *Shell, srv Server){
		"connect": func(m *Shell, srv Server) {
			m.servers[0].session = nil // no outbox to take over
			m.connect(0, srv)
		},
		"another user": func(m *Shell, srv Server) {
			m.servers[0].session = ended(t, srv.Address)
			m.dropOtherUsers(0, srv, SignInOutcome{User: ada()})
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, _, _, _ := joiningShell(t, Options{}, 100, 30)
			joinSay(m, "one")
			joinLineRun(m, "two")
			if m.asking() || len(m.servers[0].agreed) == 0 {
				t.Fatalf("before: asked %q, agreed %v", questionOf(m), m.servers[0].agreed)
			}
			replace(m, Server{Address: m.servers[0].addr, Session: &client.Session{}})
			feed(m, serverMsg{0, client.StateChanged{State: client.Live}})
			if !m.reading() {
				t.Fatalf("not open to read: view %v", m.cur)
			}
			joinLineRun(m, "next")
			if questionOf(m) != postQuestion {
				t.Errorf("asked %q, bar %q", questionOf(m), noteText(m))
			}
		})
	}
}

// C6 (B5): the three questions, long at 100 columns and short at 44.
func TestAskJoinWords(t *testing.T) {
	for _, tc := range []struct {
		name string
		view serverMsg
		do   func(m *Shell)
		long string
		cut  string
	}{
		{"message", labMsgs(), func(m *Shell) { joinLineRun(m, "hi") }, postQuestion, "join #Lab and send? y/N"},
		{"reaction", labMsgs(), func(m *Shell) { keys(m, "esc", "+", "1") }, reactQuestion, "join #Lab and react? y/N"},
		{"removal", labReacted(), func(m *Shell) { keys(m, "esc", "+", "1") }, removeQuestion, "join #Lab and remove? y/N"},
	} {
		for _, w := range []int{100, 44} {
			m, _, _, _ := joiningShell(t, Options{}, w, 14)
			feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "lars"}}}, tc.view)
			tc.do(m)
			want := tc.long
			if w == 44 {
				want = tc.cut
			}
			if bar := lastRow(m); !strings.Contains(bar, want) {
				t.Errorf("%s at %d: %q, want %q", tc.name, w, bar, want)
			}
		}
	}
}

// C7 (B6): the room as the notices name it, y/N whole at 100, 44 and 30
// columns.
func TestAskJoinNames(t *testing.T) {
	long := strings.Repeat("abcdefgh", 10)
	for name, room := range map[string]client.Room{
		"thread":  {ID: "lab", Title: "plans", Parent: "general"},
		"private": {ID: "lab", Title: "Lab", Private: true},
		"no name": {ID: "lab"},
		"long":    {ID: "lab", Title: long},
	} {
		for _, w := range []int{100, 44, 30} {
			t.Run(fmt.Sprintf("%s/%d", name, w), func(t *testing.T) {
				m, _, _, _ := joiningShell(t, Options{}, w, 14)
				m.peek.room = newRoom(room)
				m.reorder()
				shown := m.roomName(0, "lab").String()
				joinLineRun(m, "hi")
				bar := lastRow(m)
				if !strings.Contains(bar, "y/N") {
					t.Fatalf("no y/N: %q", bar)
				}
				if name == "long" || name == "thread" && w == 30 {
					if !strings.Contains(bar, "…") {
						t.Errorf("not cut: %q", bar)
					}
				} else if !strings.Contains(bar, shown) {
					t.Errorf("%q lacks %q", bar, shown)
				}
				checkGrid(t, m, w, 14)
			})
		}
	}
}

// C8 (B7, B9): any key but y answers no, and what was there stays.
func TestAskJoinNo(t *testing.T) {
	for _, k := range []string{"n", "N", "enter", "esc", "ctrl+c", "a", "left", "space"} {
		t.Run(k, func(t *testing.T) {
			m, s, rec, got := joiningShell(t, Options{}, 100, 30)
			keys(m, "esc", "r")
			keys(m, typed("hello")...)
			keys(m, "left", "left")
			reply, back, mode := m.reply, m.back, m.top()
			keys(m, "enter")
			step(m, settleTime)
			keys(m, k)
			if m.asking() || noteText(m) != "nothing sent" || reached(s, rec, got) != 0 {
				t.Fatalf("asked %q, bar %q, sent %v", questionOf(m), noteText(m), s.posts)
			}
			if string(m.draft) != "hello" || m.back != back || m.reply != reply || m.top() != mode || len(m.historyHere()) != 0 {
				t.Errorf("draft %q, back %d, reply %v, mode %v", string(m.draft), m.back, m.reply, m.top())
			}

			// After a pick: the selection and the pane as Esc leaves them.
			m, s, rec, got = joiningShell(t, Options{}, 100, 30)
			keys(m, "esc", "+")
			keys(m, "esc")
			sel, was, recent := m.pv.sel, m.pv, slices.Clone(m.recentEmojis())
			keys(m, "+", "2")
			step(m, settleTime)
			keys(m, k)
			plainScreen(m)
			if m.top() != modeSelection || noteText(m) != "nothing sent" || reached(s, rec, got) != 0 || m.pv.sel != sel ||
				m.pv.anchor != was.anchor || m.pv.delta != was.delta || !slices.Equal(m.recentEmojis(), recent) {
				t.Errorf("pick: mode %v, bar %q, pv %+v, was %+v", m.top(), noteText(m), m.pv, was)
			}
		})
	}
}

// C9 (B7): a \n that is no Return, a click, the wheel and a paste leave the
// question; with return lf a \n is a no.
func TestAskJoinNoAnswer(t *testing.T) {
	m, s, rec, got := joiningShell(t, Options{}, 100, 30)
	m.enhanced = false
	joinLineRun(m, "hello")
	step(m, settleTime)
	keys(m, "ctrl+j")
	feed(m, tea.MouseClickMsg{X: 50, Y: 1, Button: tea.MouseLeft}, tea.MouseReleaseMsg{X: 50, Y: 1, Button: tea.MouseLeft},
		tea.MouseWheelMsg{X: 50, Y: 1, Button: tea.MouseWheelUp}, tea.PasteMsg{Content: "y"})
	if questionOf(m) != postQuestion || string(m.draft) != "hello" || reached(s, rec, got) != 0 {
		t.Errorf("asked %q, draft %q, sent %v", questionOf(m), string(m.draft), s.posts)
	}
	if !strings.Contains(noteText(m), "a paste while asking was left out") {
		t.Errorf("paste: %q", noteText(m))
	}

	m, s, rec, got = joiningShell(t, Options{}, 100, 30)
	joinLineRun(m, "/set return lf")
	step(m, time.Second)
	m.enhanced = false
	m.draft = []rune("hello")
	m.setPos(5)
	keys(m, "ctrl+j")
	if !m.asking() {
		t.Fatalf("not asked: %q", noteText(m))
	}
	step(m, settleTime)
	keys(m, "ctrl+j")
	if m.asking() || noteText(m) != "nothing sent" || string(m.draft) != "hello" || reached(s, rec, got) != 0 {
		t.Errorf("asked %q, bar %q", questionOf(m), noteText(m))
	}
}

// C10 (B8): for 500 ms only Ctrl+C answers, with a no.
func TestAskJoinSettles(t *testing.T) {
	m, s, rec, got := joiningShell(t, Options{}, 100, 30)
	joinLineRun(m, "hello")
	step(m, settleTime-time.Millisecond)
	keys(m, "y", "Y", "n", "enter", "esc", "a")
	if !m.asking() || reached(s, rec, got) != 0 || string(m.draft) != "hello" {
		t.Fatalf("asked %q, sent %v, draft %q", questionOf(m), s.posts, string(m.draft))
	}
	step(m, time.Millisecond)
	keys(m, "y")
	if len(s.posts) != 1 {
		t.Errorf("posts %v", s.posts)
	}

	m, s, rec, got = joiningShell(t, Options{}, 100, 30)
	joinLineRun(m, "hello")
	keys(m, "ctrl+c")
	if m.asking() || noteText(m) != "nothing sent" || reached(s, rec, got) != 0 {
		t.Errorf("Ctrl+C: asked %q, bar %q", questionOf(m), noteText(m))
	}
}

// C11 (B11): what changes while it asks; the question stays, y checks
// again.
func TestAskJoinChanges(t *testing.T) {
	state := func(s client.State) serverMsg { return serverMsg{0, client.StateChanged{State: s}} }
	lab := roomsPut(0, client.Room{ID: "lab", Title: "Lab"})
	other := serverMsg{0, client.SignedIn{You: proto.User{UserID: "eve", Name: proto.Some("Eve")}}}
	same := serverMsg{0, client.SignedIn{You: proto.User{UserID: "lars", Name: proto.Some("Lars")}}}
	// Only the room's view says so; in "another account" only the server does.
	viewAs := func(you string) serverMsg {
		ev := labMsgs()
		v := ev.ev.(client.RoomView)
		v.You = you
		return serverMsg{0, v}
	}
	asEve := viewAs("eve")
	// The same account under a new user_id, which the view follows later.
	renamed := func(was, now string) serverMsg {
		return serverMsg{0, client.IdentityChanged{You: proto.User{UserID: now}, Previous: was, SameAccount: true}}
	}
	behind := func(m *Shell) { feed(m, renamed("lars", "lars2")) }
	unknown := func(m *Shell) { m.servers[0].youID = "" }
	for name, tc := range map[string]struct {
		first func(m *Shell) // before the question; nil for nothing
		msgs  []tea.Msg
		say   string // what y says; "" when it is sent
		joins bool
	}{
		"nothing":           {say: "", joins: true},
		"not live":          {msgs: []tea.Msg{state(client.Backoff)}, say: "! not connected, nothing sent"},
		"live again":        {msgs: []tea.Msg{state(client.Backoff), state(client.Live)}, joins: true},
		"joined meanwhile":  {msgs: []tea.Msg{lab}},
		"joined, not live":  {msgs: []tea.Msg{lab, state(client.Backoff)}},
		"joined and left":   {msgs: []tea.Msg{lab, roomsLeave(0, "lab")}, say: noLonger},
		"signed out":        {msgs: []tea.Msg{state(client.SignedOut)}, say: "! Example Chat is not signed in: nothing sent"},
		"ended":             {msgs: []tea.Msg{state(client.Closed)}, say: "! Example Chat is not signed in: nothing sent"},
		"rooms gone":        {msgs: []tea.Msg{serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"history"}}}}}, say: "Example Chat has no rooms"},
		"another account":   {msgs: []tea.Msg{other}, say: otherAccount},
		"the view's you":    {msgs: []tea.Msg{asEve}, say: otherAccount},
		"a new user_id":     {msgs: []tea.Msg{state(client.Backoff), other, state(client.Live)}, say: otherAccount},
		"view behind":       {first: behind, joins: true},
		"view catches up":   {first: behind, msgs: []tea.Msg{viewAs("lars2")}, joins: true},
		"view to a third":   {first: behind, msgs: []tea.Msg{asEve}, say: otherAccount},
		"behind, new again": {first: behind, msgs: []tea.Msg{renamed("lars2", "lars3")}, say: otherAccount},
		"both new again":    {first: behind, msgs: []tea.Msg{renamed("lars2", "lars3"), viewAs("lars3")}, say: otherAccount},
		"behind, and back":  {first: behind, msgs: []tea.Msg{renamed("lars2", "lars")}, say: otherAccount},
		"both new":          {msgs: []tea.Msg{renamed("lars", "lars2"), viewAs("lars2")}, say: otherAccount},
		"unknown, the view": {first: unknown, msgs: []tea.Msg{asEve}, say: otherAccount},
		"unknown, other":    {first: unknown, msgs: []tea.Msg{other}, say: otherAccount},
		"unknown, then set": {first: unknown, msgs: []tea.Msg{same}, joins: true},
		"signed in as same": {msgs: []tea.Msg{state(client.SignedOut), same, state(client.Live)}, say: noLonger},
	} {
		for _, react := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%v", name, react), func(t *testing.T) {
				for _, yes := range []bool{true, false} {
					m, s, _, got := joiningShell(t, Options{}, 100, 30)
					var direct []string
					m.reactSend = func(_ int, msg store.LogID, room string, adds, _ []string) (uint64, error) {
						direct = append(direct, msg.String()+" "+room+" +"+strings.Join(adds, ","))
						return 701, nil
					}
					if tc.first != nil {
						tc.first(m)
					}
					if react {
						keys(m, "esc", "+", "1")
					} else {
						joinLineRun(m, "hello")
					}
					q := questionOf(m)
					feed(m, tc.msgs...)
					if !strings.Contains(plainScreen(m), "y/N") || questionOf(m) != q {
						t.Fatalf("question gone: %q\n%s", questionOf(m), plainScreen(m))
					}
					draft := string(m.draft)
					step(m, settleTime)
					if !yes {
						keys(m, "n")
						if noteText(m) != "nothing sent" || len(s.posts)+len(got.reacts)+len(direct) != 0 || string(m.draft) != draft {
							t.Errorf("no: bar %q, sent %v %v %v", noteText(m), s.posts, got.reacts, direct)
						}
						continue
					}
					keys(m, "y")
					if tc.say != "" {
						if noteText(m) != tc.say || len(s.posts)+len(got.reacts)+len(direct) != 0 {
							t.Errorf("y: bar %q, sent %v %v %v", noteText(m), s.posts, got.reacts, direct)
						}
						continue
					}
					if react {
						if joins := len(got.reacts) == 1; joins != tc.joins || len(got.reacts)+len(direct) != 1 {
							t.Errorf("y: joining %v, direct %v, bar %q", got.reacts, direct, noteText(m))
						}
					} else if len(s.posts) != 1 || s.posts[0].Join != tc.joins {
						t.Errorf("y: posts %+v, bar %q", s.posts, noteText(m))
					}
				}
			})
		}
	}
}

// C12 (B11, B12): a message deleted while a reaction asks says its words; a
// set changed meanwhile does not change what was asked.
func TestAskJoinReactionMeanwhile(t *testing.T) {
	m, _, _, got := joiningShell(t, Options{}, 100, 30)
	keys(m, "esc", "+", "1")
	st := store.New(store.Config{History: true})
	st.ApplyMessage([]byte(rec{id: at(4, 15, 0), from: "bob", name: "Bob", text: "deploy 42 is out", room: "lab"}.json()))
	st.ApplyMessage([]byte(`{"log_id":"` + fmt.Sprint(at(4, 15, 2)) + `","message_id":"` + fmt.Sprint(at(4, 15, 0)) + `","room_id":"lab","deleted":true,"from":{"user_id":"bob"}}`))
	feed(m, serverMsg{0, roomViewOf(st, "lab", "lars")})
	joinYes(m)
	if len(got.reacts) != 0 || noteText(m) != "can't react to a deleted message" {
		t.Errorf("deleted: %v, bar %q", got.reacts, noteText(m))
	}

	for name, tc := range map[string]struct {
		first, then serverMsg
		want        string
	}{
		"added meanwhile":   {labMsgs(), labReacted(), " lab +👍 -"},
		"removed meanwhile": {labReacted(), labMsgs(), " lab + -👍"},
	} {
		m, _, _, got := joiningShell(t, Options{}, 100, 30)
		feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "lars"}}}, tc.first)
		keys(m, "esc", "+", "1")
		feed(m, tc.then)
		joinYes(m)
		if len(got.reacts) != 1 || !strings.Contains(got.reacts[0], tc.want) {
			t.Errorf("%s: %v, bar %q", name, got.reacts, noteText(m))
		}
	}
}

// C13 (B9, B10): the pane after a pick's y or no, also when the window is
// resized, messages come or a read fails meanwhile.
func TestAskJoinPane(t *testing.T) {
	long := func(n int) serverMsg {
		st := store.New(store.Config{History: true})
		for i := range n {
			st.ApplyMessage([]byte(rec{id: at(4, 15, i), from: "bob", name: "Bob", text: fmt.Sprintf("line %d", i), room: "lab"}.json()))
		}
		return serverMsg{0, roomViewOf(st, "lab", "ada")}
	}
	start := func(t *testing.T) (*Shell, *joinHooks, paneView) {
		m, _, _, got := joiningShell(t, Options{}, 100, 20)
		feed(m, long(40))
		keys(m, "esc", "b", "b", "+")
		plainScreen(m)
		return m, got, m.pv
	}
	check := func(t *testing.T, m *Shell, sel itemKey) {
		t.Helper()
		if m.pv.sel != sel {
			t.Errorf("selected %+v, picked on %+v", m.pv.sel, sel)
		}
		if !strings.Contains(plainScreen(m), selText(m)) || selText(m) == "" {
			t.Errorf("selected %q out of view:\n%s", selText(m), plainScreen(m))
		}
	}
	m, _, picker := start(t)
	keys(m, "1")
	plainScreen(m)
	joinYes(m)
	if m.pv.anchor != picker.anchor || m.pv.delta != picker.delta {
		t.Errorf("y: pane %+v, was %+v", m.pv, picker)
	}
	check(t, m, picker.sel)

	for name, do := range map[string]func(m *Shell){
		"resized":  func(m *Shell) { feed(m, tea.WindowSizeMsg{Width: 80, Height: 14}) },
		"messages": func(m *Shell) { feed(m, long(45)) },
		"read failed": func(m *Shell) {
			feed(m, readingEv("lab", client.ReadFailed, func(r *client.RoomReading) { r.Message = "nope" }))
		},
	} {
		for _, yes := range []string{"y", "n"} {
			t.Run(name+" "+yes, func(t *testing.T) {
				m, got, picker := start(t)
				keys(m, "1")
				plainScreen(m)
				do(m)
				plainScreen(m)
				if !m.asking() {
					t.Fatalf("closed: %q", noteText(m))
				}
				was := m.pv
				if name == "read failed" && !strings.Contains(lastRow(m), "can't read #Lab: nope") {
					t.Errorf("bar %q", lastRow(m))
				}
				step(m, settleTime)
				keys(m, yes)
				check(t, m, picker.sel)
				if name == "messages" && (m.pv.anchor != was.anchor || m.pv.delta != was.delta) {
					t.Errorf("the pane moved: %+v, was %+v", m.pv, was)
				}
				if (len(got.reacts) == 1) != (yes == "y") {
					t.Errorf("reactions %v", got.reacts)
				}
			})
		}
	}
}

// C14 (B10): while it asks, the draft and the line above the input are
// drawn; after y the bar says nothing.
func TestAskJoinGolden(t *testing.T) {
	for _, tc := range []struct {
		name string
		w    int
		do   func(m *Shell)
	}{
		{"wide", 100, func(m *Shell) { joinLineRun(m, "hello") }},
		{"phone", 44, func(m *Shell) { joinLineRun(m, "hello") }},
		{"phonereact", 44, func(m *Shell) { keys(m, "esc", "+", "1") }},
		{"widereact", 100, func(m *Shell) { keys(m, "esc", "+", "1") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _, _ := joiningShell(t, Options{}, tc.w, 14)
			tc.do(m)
			if p := plainScreen(m); !strings.Contains(p, "not joined") {
				t.Errorf("no line above the input:\n%s", p)
			}
			checkGrid(t, m, tc.w, 14)
			golden.RequireEqual(t, screen(m))
			joinYes(m)
			if noteText(m) != "" {
				t.Errorf("after y: bar %q", noteText(m))
			}
		})
	}
}

// C15 (S-M11; B6): a hostile title is drawn safe in the question, long,
// short and cut.
func TestAskJoinHostile(t *testing.T) {
	bad := "x" + hostile.Bidi + hostile.C0 + hostile.Escapes
	for name, tc := range map[string]struct {
		title string
		w     int
	}{
		"long":  {bad + "NAME", 200},
		"short": {bad + "NAME", 44},
		"cut":   {bad + strings.Repeat("y", 100), 30},
	} {
		m, _, _ := joinShell(Options{}, tc.w, 14)
		feed(m, listing(0, client.NotJoinedRoom{ID: "lab", Title: tc.title}))
		openFirstNotJoined(m)
		joinLineRun(m, "hello")
		if !m.asking() {
			t.Fatalf("%s: not asked: %q", name, noteText(m))
		}
		out := screen(m)
		hostile.Check(t, name, out, hostile.Styles(out))
		bar := lastRow(m)
		if !strings.Contains(bar, "y/N") || name != "cut" && !strings.Contains(bar, "NAME") {
			t.Errorf("%s: %q", name, bar)
		}
		if got := m.confirm.narrow(29); sanitize.StringWidth(got) > 29 || !strings.HasSuffix(got, " and send? y/N") {
			t.Errorf("%s: narrow %q", name, got)
		}
	}
}
