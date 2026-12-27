package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// The local commands of slice M3.1b3: /nick, /status, /mute, /unmute
// (docs/DESIGN.md §8.7; brief docs/briefs/M3.1b3.md).

// localRec is what the shell asked of its sessions, besides the outbox's.
type localRec struct {
	names    []string
	statuses []string
	mutes    []sent
}

// localShell is outShell with the status capability (dnd offered), and the
// requests of /nick, /status and /mute recorded. Without status: the
// server's frame lists no status.
func localShell(withStatus bool) (*Shell, *outbox, *localRec) {
	m, s := outShell(Options{}, 100, 30)
	rec := &localRec{}
	caps := []string{"rooms", "history", "command"}
	var list []string
	if withStatus {
		caps, list = append(caps, "status"), []string{"dnd"}
	}
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: caps, Status: list}}})
	m.sendName = func(_ int, name string) (uint64, error) {
		rec.names = append(rec.names, name)
		return uint64(200 + len(rec.names)), nil
	}
	m.setStatus = func(_ int, v string) bool { rec.statuses = append(rec.statuses, v); return true }
	m.setMute = func(i int, room string, mu client.Mute) bool {
		rec.mutes = append(rec.mutes, sent{i, room, mu})
		return true
	}
	return m, s, rec
}

// enterLine types line and presses Enter.
func enterLine(m *Shell, line string) {
	m.draft, m.back = nil, 0
	keys(m, typed(line)...)
	keys(m, "enter")
}

// noteText is the status bar's notice, "" for none.
func noteText(m *Shell) string {
	if m.notice == nil {
		return ""
	}
	return m.notice.text.String()
}

// nickEntry is a name write's outbox entry.
func nickEntry(key uint64, name string, st client.EntryState) client.OutboxEntry {
	return client.OutboxEntry{Key: key, Method: proto.MethodMe, Name: name, State: st}
}

// C1, C2 (B1): /nick queues a name write: it is saved, the draft clears,
// no row and no echo, the bar says it waits, it counts as unsent, and
// quitting asks about it.
func TestNickQueuedWithNoRow(t *testing.T) {
	m, _, rec := localShell(true)
	enterLine(m, "/nick Ada")
	if !slices.Equal(rec.names, []string{"Ada"}) || len(m.draft) != 0 || !slices.Equal(m.historyHere(), []string{"/nick Ada"}) {
		t.Fatalf("names %q, draft %q, history %q", rec.names, string(m.draft), m.historyHere())
	}
	if want := m.glyphs().prompt + "/nick Ada"; noteText(m) != want || m.notice.st != stPlain {
		t.Errorf("bar %q, want %q", noteText(m), want)
	}
	feed(m, outboxOf(nickEntry(201, "Ada", client.Queued)))
	if rows := m.postsAt(m.cur); len(rows) != 0 {
		t.Errorf("rows %+v", rows)
	}
	if n, _, _, _ := m.unsent(); n != 1 || !strings.Contains(linePlain(m.status(100)), "1 unsent") {
		t.Errorf("unsent %d, bar %q", n, linePlain(m.status(100)))
	}
	// The name is the rest of the line, trimmed.
	enterLine(m, "/nick   Ada  Lovelace  ")
	if rec.names[len(rec.names)-1] != "Ada  Lovelace" {
		t.Errorf("names %q", rec.names)
	}
	keys(m, "ctrl+c")
	if m.confirm == nil || !strings.Contains(m.confirm.question, "quit and drop 1 unsent") {
		t.Errorf("quit question %+v", m.confirm)
	}
}

// C3 (B1): a failed name write says why in the bar, and leaves the
// outbox, the session's too.
func TestNickFailureLeavesTheOutbox(t *testing.T) {
	m, s, _ := localShell(true)
	enterLine(m, "/nick Ada")
	e := nickEntry(201, "Ada", client.Failed)
	e.Failure, e.MayBePosted = &client.Failure{Cause: client.Expired}, true
	feed(m, outboxOf(e))
	want := "/nick Ada failed: may not have been sent: no answer before the connection dropped; it is in the input history"
	if noteText(m) != want || m.notice.st != stWarn {
		t.Errorf("bar %q, want %q", noteText(m), want)
	}
	if !slices.Equal(s.discards, []uint64{201}) {
		t.Errorf("discards %v", s.discards)
	}
	if n, _, _, _ := m.unsent(); n != 0 {
		t.Errorf("still %d unsent", n)
	}
}

// C4 (B2): /nick with no name warns, nothing sent, the draft kept.
func TestNickNeedsAName(t *testing.T) {
	for _, line := range []string{"/nick", "/nick  ", "/nick \u202e\u202c"} {
		m, _, rec := localShell(true)
		enterLine(m, line)
		if noteText(m) != "/nick <name>" || m.notice.st != stWarn || len(rec.names) != 0 || len(m.draft) == 0 || len(m.historyHere()) != 0 {
			t.Errorf("%q: bar %q, names %q, draft %q, history %q", line, noteText(m), rec.names, string(m.draft), m.historyHere())
		}
	}
}

// C5 (B3): the result's name changes yours on screen and the bar says so;
// a result with no name says nothing more.
func TestNickResultSaysYourName(t *testing.T) {
	m, _, _ := localShell(true)
	enterLine(m, "/nick Ada")
	feed(m, serverMsg{0, client.YouUpdated{You: proto.User{UserID: "lars", Name: proto.Some("Ada L")}}},
		serverMsg{0, client.OutboxChanged{Names: []client.NameDone{{Key: 201, Name: "Ada", Got: "Ada L", Named: true}}}})
	if noteText(m) != "Example Chat: your name is Ada L." || m.notice.st != stPlain || m.servers[0].youName != "Ada L" {
		t.Errorf("bar %q, name %q", noteText(m), m.servers[0].youName)
	}
	enterLine(m, "/nick Bea")
	waiting := noteText(m)
	feed(m, serverMsg{0, client.OutboxChanged{Names: []client.NameDone{{Key: 202, Name: "Bea"}}}})
	if noteText(m) != waiting {
		t.Errorf("a result without a name changed the bar: %q", noteText(m))
	}
}

// C6 (B3): an error says so as a warning; nothing goes back in the input.
func TestNickErrorResult(t *testing.T) {
	m, _, _ := localShell(true)
	enterLine(m, "/nick Ada")
	feed(m, serverMsg{0, client.OutboxChanged{Names: []client.NameDone{{Key: 201, Name: "Ada", Err: &proto.Error{Code: proto.CodeDenied, Message: "that name is taken"}}}}})
	if want := m.glyphs().prompt + "/nick Ada" + m.glyphs().dash + "that name is taken"; noteText(m) != want || m.notice.st != stWarn {
		t.Errorf("bar %q, want %q", noteText(m), want)
	}
	if len(m.draft) != 0 {
		t.Errorf("draft %q", string(m.draft))
	}
}

// C7 (B3, S-M11): the name and the error in the status bar are sanitized.
func TestNickHostileResult(t *testing.T) {
	render := func(p string) (okBar, errBar string) {
		m, _, _ := localShell(true)
		var u proto.User
		if err := proto.Unmarshal([]byte(`{"user_id":"lars","name":"`+hostile.JSON(p)+`MARK"}`), &u); err != nil {
			t.Fatal(err)
		}
		got, _ := u.Name.Get()
		enterLine(m, "/nick Ada")
		feed(m, serverMsg{0, client.OutboxChanged{Names: []client.NameDone{{Key: 201, Name: "Ada", Got: got, Named: true}}}})
		okBar = m.status(100).styled(false, true)
		enterLine(m, "/nick Bea")
		feed(m, serverMsg{0, client.OutboxChanged{Names: []client.NameDone{{Key: 202, Name: "Bea", Err: &proto.Error{Code: proto.CodeDenied, Message: p + "MARK"}}}}})
		return okBar, m.status(100).styled(false, true)
	}
	plainOK, plainErr := render("plain ")
	okBar, errBar := render(hostile.All)
	hostile.Check(t, "name", okBar, hostile.Styles(plainOK))
	hostile.Check(t, "error", errBar, hostile.Styles(plainErr))
	for where, s := range map[string]string{"name": okBar, "error": errBar} {
		if !strings.Contains(ansi.Strip(s), "MARK") {
			t.Errorf("%s: marker lost: %q", where, ansi.Strip(s))
		}
	}
}

// C8 (B4, N142): your name, exactly as typed, sends nothing and says so;
// another form of it is sent.
func TestN142_NickIsAlreadyYours(t *testing.T) {
	m, _, rec := localShell(true)
	enterLine(m, "/nick Lars")
	if noteText(m) != "your name on Example Chat is already Lars; nothing sent" || len(rec.names) != 0 || len(m.draft) != 0 || !slices.Equal(m.historyHere(), []string{"/nick Lars"}) {
		t.Errorf("bar %q, names %q, draft %q, history %q", noteText(m), rec.names, string(m.draft), m.historyHere())
	}
	enterLine(m, "/nick lars")
	if !slices.Equal(rec.names, []string{"lars"}) {
		t.Errorf("names %q", rec.names)
	}
}

// N142: a held name this long may be the start of a longer one, so /nick
// with it is sent; the longest name compared is not.
func TestN142_NickLongNameIsNeverAlreadyYours(t *testing.T) {
	for n, sent := range map[int]int{4092: 0, 4093: 1, 4096: 1} {
		m, _, rec := localShell(true)
		name := strings.Repeat("n", n)
		m.servers[0].youName = name
		m.draft, m.back = []rune("/nick "+name), 0
		keys(m, "enter")
		if len(rec.names) != sent {
			t.Errorf("%d bytes: %d writes, want %d", n, len(rec.names), sent)
		}
	}
}

// C8 (B4): while an earlier name write waits, the name held now does not
// decide: the newest /nick is queued behind it, and the client's check
// decides when its turn comes (found by the code and spec reviews).
func TestN142_NickNewestWinsOverAWaitingWrite(t *testing.T) {
	m, _, rec := localShell(true)
	enterLine(m, "/nick Bea")
	// Before the outbox's event, and after it.
	enterLine(m, "/nick Lars")
	feed(m, outboxOf(nickEntry(201, "Bea", client.Queued), nickEntry(202, "Lars", client.Queued)))
	enterLine(m, "/nick Lars")
	if !slices.Equal(rec.names, []string{"Bea", "Lars", "Lars"}) {
		t.Errorf("names %q, bar %q", rec.names, noteText(m))
	}
}

// C9 (B5): signed out, /nick is refused with the draft kept; offline it is
// queued.
func TestNickSignedOutAndOffline(t *testing.T) {
	m, _, _ := localShell(true)
	m.sendName, m.servers[0].session = nil, nil
	enterLine(m, "/nick Ada")
	if noteText(m) != "! Example Chat is not signed in: nothing sent" || string(m.draft) != "/nick Ada" || len(m.historyHere()) != 0 {
		t.Errorf("bar %q, draft %q", noteText(m), string(m.draft))
	}
	m, _, rec := localShell(true)
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
	enterLine(m, "/nick Ada")
	if !slices.Equal(rec.names, []string{"Ada"}) || len(m.draft) != 0 {
		t.Errorf("offline: names %q, draft %q", rec.names, string(m.draft))
	}
}

// C10 (B6): /status sends the s menu's request, in any case, with its
// words; refusals keep the draft and are not saved.
func TestStatusLine(t *testing.T) {
	m, _, rec := localShell(true)
	enterLine(m, "/status DND")
	if !slices.Equal(rec.statuses, []string{"dnd"}) || noteText(m) != "setting your status on Example Chat…" || len(m.draft) != 0 || !slices.Equal(m.historyHere(), []string{"/status DND"}) {
		t.Fatalf("statuses %q, bar %q, draft %q, history %q", rec.statuses, noteText(m), string(m.draft), m.historyHere())
	}
	// B11: the request waits.
	enterLine(m, "/status online")
	if noteText(m) != "Example Chat: asking…" || len(rec.statuses) != 1 || string(m.draft) != "/status online" || len(m.historyHere()) != 1 {
		t.Errorf("asking: bar %q, statuses %q, draft %q, history %q", noteText(m), rec.statuses, string(m.draft), m.historyHere())
	}
	feed(m, serverMsg{0, client.StatusResult{Asked: "dnd", Got: "dnd", Echoed: true}}, yours(0, "dnd"))
	// In effect: nothing sent, the line saved and the draft cleared.
	enterLine(m, "/status dnd")
	if noteText(m) != "Example Chat: already Do not disturb; nothing sent." || len(rec.statuses) != 1 || len(m.draft) != 0 || len(m.historyHere()) != 2 {
		t.Errorf("in effect: bar %q, statuses %q, draft %q, history %q", noteText(m), rec.statuses, string(m.draft), m.historyHere())
	}
	enterLine(m, "/status invisible")
	if noteText(m) != "! Example Chat does not take Invisible: nothing sent." || len(rec.statuses) != 1 || string(m.draft) != "/status invisible" || len(m.historyHere()) != 2 {
		t.Errorf("not taken: bar %q, draft %q, history %q", noteText(m), string(m.draft), m.historyHere())
	}
	for _, line := range []string{"/status", "/status away", "/status dnd now"} {
		enterLine(m, line)
		if noteText(m) != "/status online, dnd or none" || m.notice.st != stWarn || string(m.draft) != line || len(rec.statuses) != 1 {
			t.Errorf("%q: bar %q, draft %q", line, noteText(m), string(m.draft))
		}
	}
}

// C11 (B7): /mute and its times.
func TestMuteLineTimes(t *testing.T) {
	for _, tc := range []struct {
		line string
		want client.Mute
		bad  bool
	}{
		{line: "/mute", want: client.Mute{On: true}},
		{line: "/mute 90", want: client.Mute{On: true, For: 90 * time.Second}},
		{line: "/mute 30m", want: client.Mute{On: true, For: 30 * time.Minute}},
		{line: "/mute 2h", want: client.Mute{On: true, For: 2 * time.Hour}},
		{line: "/mute 1h30m", want: client.Mute{On: true, For: 90 * time.Minute}},
		{line: "/mute 0", bad: true}, {line: "/mute 0m", bad: true}, {line: "/mute 0h0m", bad: true},
		{line: "/mute x", bad: true}, {line: "/mute -5", bad: true}, {line: "/mute +5", bad: true},
		{line: "/mute 30m1h", bad: true}, {line: "/mute 1.5h", bad: true}, {line: "/mute 10s", bad: true},
		{line: "/mute 2 3", bad: true}, {line: "/mute 99999999999999999999", bad: true},
		{line: "/mute 9999999999999h", bad: true},
	} {
		m, _, rec := localShell(true)
		enterLine(m, tc.line)
		if tc.bad {
			if noteText(m) != "/mute [30m, 2h or seconds]" || m.notice.st != stWarn || len(rec.mutes) != 0 || string(m.draft) != tc.line || len(m.historyHere()) != 0 {
				t.Errorf("%q: bar %q, mutes %v, draft %q", tc.line, noteText(m), rec.mutes, string(m.draft))
			}
			continue
		}
		if want := []sent{{0, "general", tc.want}}; !slices.Equal(rec.mutes, want) || len(m.draft) != 0 || !strings.HasPrefix(noteText(m), "muting #general on Example Chat") {
			t.Errorf("%q: mutes %v, want %v, draft %q, bar %q", tc.line, rec.mutes, want, string(m.draft), noteText(m))
		}
	}
}

// C12 (B8): /unmute for a room and a room that is not muted; a thread
// muted with its room: TestN104_UnmuteLineUnmutesTheRoom.
func TestUnmuteLine(t *testing.T) {
	general := serverMsg{0, client.RoomScope{RoomID: "general", Joined: true, Muted: true, Own: true}}
	m, _, rec := localShell(true)
	feed(m, general)
	enterLine(m, "/unmute")
	if want := []sent{{0, "general", client.Mute{}}}; !slices.Equal(rec.mutes, want) || noteText(m) != "unmuting #general on Example Chat…" || len(m.draft) != 0 {
		t.Errorf("room: mutes %v, bar %q", rec.mutes, noteText(m))
	}
	// Not muted.
	m, _, rec = localShell(true)
	enterLine(m, "/unmute")
	if noteText(m) != "#general is not muted; nothing sent" || len(rec.mutes) != 0 || len(m.draft) != 0 || !slices.Equal(m.historyHere(), []string{"/unmute"}) {
		t.Errorf("not muted: bar %q, mutes %v, draft %q, history %q", noteText(m), rec.mutes, string(m.draft), m.historyHere())
	}
	// With words after it.
	enterLine(m, "/unmute now")
	if noteText(m) != "/unmute takes nothing after it" || m.notice.st != stWarn || string(m.draft) != "/unmute now" {
		t.Errorf("words: bar %q, draft %q", noteText(m), string(m.draft))
	}
}

// C12 (B8), N104: in a thread muted with its room, /unmute unmutes the
// room, as the m menu does, and /mute is refused.
func TestN104_UnmuteLineUnmutesTheRoom(t *testing.T) {
	m, _, rec := localShell(true)
	feed(m, serverMsg{0, client.RoomScope{RoomID: "ops", Joined: true, Muted: true, Own: true}},
		serverMsg{0, client.RoomScope{RoomID: "o1", Joined: true, Muted: true}})
	m.goTo(roomRef{0, "o1"})
	feed(m, outboxOf()) // the draft follows the room
	enterLine(m, "/mute 5m")
	if want := "deploy friday is muted with #ops: /unmute unmutes the room"; !strings.HasSuffix(noteText(m), "muted with #ops: /unmute unmutes the room") || len(rec.mutes) != 0 || string(m.draft) != "/mute 5m" || m.notice.st != stWarn {
		t.Errorf("/mute in a muted thread: bar %q, want %q", noteText(m), want)
	}
	m.draft = nil
	enterLine(m, "/unmute")
	if want := []sent{{0, "ops", client.Mute{}}}; !slices.Equal(rec.mutes, want) || noteText(m) != "unmuting #ops on Example Chat…" {
		t.Errorf("/unmute in it: mutes %v, bar %q", rec.mutes, noteText(m))
	}
}

// C13 (B9): with no room in the pane /mute and /unmute say so.
func TestMuteNoRoom(t *testing.T) {
	for _, line := range []string{"/mute", "/unmute"} {
		m, _, rec := localShell(true)
		m.cur, m.draftAt = roomRef{0, ""}, roomRef{0, ""}
		enterLine(m, line)
		if noteText(m) != "no room here: p in Preferences pauses every server" || m.notice.st != stWarn || len(rec.mutes) != 0 || string(m.draft) != line {
			t.Errorf("%s: bar %q, draft %q", line, noteText(m), string(m.draft))
		}
	}
}

// C14 (B10): without status in the server's frame the three go to the
// server as a command, as typed, line breaks kept; without commands too
// they say the menus' words; not live they are never queued.
func TestStatusLinesWithoutStatus(t *testing.T) {
	for _, line := range []string{"/status dnd", "/mute 5m", "/unmute", "/mute 5\nx"} {
		m, s, rec := localShell(false)
		m.draft = []rune(line)
		keys(m, "enter")
		if !slices.Equal(s.cmdTexts(), []string{line}) || len(m.draft) != 0 || len(rec.statuses)+len(rec.mutes) != 0 {
			t.Errorf("%q: commands %q, draft %q", line, s.cmdTexts(), string(m.draft))
		}
	}
	for line, want := range map[string]string{"/status dnd": "! Example Chat has no status.", "/mute": "! Example Chat has no mutes.", "/unmute": "! Example Chat has no mutes."} {
		m, s, _ := localShell(false)
		feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"rooms", "history"}}}})
		enterLine(m, line)
		if noteText(m) != want || string(m.draft) != line || len(s.cmds) != 0 || len(m.historyHere()) != 0 {
			t.Errorf("%q: bar %q, draft %q, commands %q", line, noteText(m), string(m.draft), s.cmdTexts())
		}
	}
	for _, line := range []string{"/status dnd", "/mute", "/unmute"} {
		m, _, rec := localShell(true)
		feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
		enterLine(m, line)
		if noteText(m) != "! Example Chat is not connected: nothing sent." || string(m.draft) != line || len(rec.statuses)+len(rec.mutes) != 0 {
			t.Errorf("%q offline: bar %q, draft %q", line, noteText(m), string(m.draft))
		}
	}
}

// C15 (B10): a local line with a line break inside is refused.
func TestStatusLinesTakeOneLine(t *testing.T) {
	for _, line := range []string{"/status dnd\nx", "/mute\n5m", "/unmute\nx", "/nick Ada\nBea"} {
		m, _, rec := localShell(true)
		m.draft = []rune(line)
		keys(m, "enter")
		name := strings.Fields(line)[0]
		if noteText(m) != name+" takes one line" || string(m.draft) != line || len(rec.names)+len(rec.statuses)+len(rec.mutes) != 0 {
			t.Errorf("%q: bar %q", line, noteText(m))
		}
	}
}

// C16 (B11): a request of the same kind waiting says asking, sends
// nothing, and the line is not saved.
func TestMuteLineWhileAsking(t *testing.T) {
	m, _, rec := localShell(true)
	enterLine(m, "/mute 5m")
	enterLine(m, "/mute 1h")
	if noteText(m) != "Example Chat: asking…" || len(rec.mutes) != 1 || string(m.draft) != "/mute 1h" || !slices.Equal(m.historyHere(), []string{"/mute 5m"}) {
		t.Errorf("bar %q, mutes %v, draft %q, history %q", noteText(m), rec.mutes, string(m.draft), m.historyHere())
	}
}

// A status or mute asked as the session ends for good (an id-less
// denied, or a permanent failure: Run returns) gets no result, as the
// session never reads its queue again: the asking marks end with the
// session, so the next session's status menu and mute menus open.
func TestAskingEndsWhenSessionEnds(t *testing.T) {
	for _, end := range []client.State{client.SignedOut, client.Closed} {
		t.Run(end.String(), func(t *testing.T) {
			m, _, rec := localShell(true)
			enterLine(m, "/status dnd")
			enterLine(m, "/mute 5m")
			s := &m.servers[0]
			if len(rec.statuses) != 1 || len(rec.mutes) != 1 || !s.askingStatus || !s.asking(rec.mutes[0].room) {
				t.Fatalf("before: statuses %q, mutes %v, asking %v %v", rec.statuses, rec.mutes, s.askingStatus, s.askingFor)
			}
			feed(m, serverMsg{0, client.StateChanged{State: end, Reason: "denied"}})
			if s.askingStatus || len(s.askingFor) != 0 {
				t.Errorf("after %v: askingStatus %v, askingFor %v", end, s.askingStatus, s.askingFor)
			}
		})
	}
}

// F1: the asking notice ends with the session too, as no result comes to
// end it: the bar shows the sign-out's state, not "setting your status"
// for its 10 s. Another server's asking notice stays.
func TestAskingNoticeEndsWithSession(t *testing.T) {
	asks := map[string][]string{
		"status": {"/status dnd"},
		"mute":   {"/mute 5m"},
		"pause":  {"f2 p 1"},
	}
	for _, end := range []client.State{client.SignedOut, client.Closed} {
		for name, steps := range asks {
			t.Run(end.String()+"/"+name, func(t *testing.T) {
				m, _, _ := localShell(true)
				feed(m, serverMsg{0, client.StateChanged{State: client.Live}})
				for _, st := range steps {
					if strings.HasPrefix(st, "/") {
						enterLine(m, st)
					} else {
						keys(m, strings.Fields(st)...)
					}
				}
				if !strings.HasSuffix(noteText(m), "…") {
					t.Fatalf("no asking notice: %q", noteText(m))
				}
				feed(m, serverMsg{0, client.StateChanged{State: end, Reason: "denied"}})
				if noteText(m) != "" {
					t.Errorf("after %v: bar %q", end, noteText(m))
				}
			})
		}
	}
	t.Run("other server", func(t *testing.T) {
		m, _, _ := localShell(true)
		enterLine(m, "/status dnd")
		want := noteText(m)
		feed(m, serverMsg{1, client.StateChanged{State: client.SignedOut, Reason: "denied"}})
		if noteText(m) != want {
			t.Errorf("bar %q, want %q", noteText(m), want)
		}
	})
}

// C18 (B12): under 60 columns the Preferences name /status, /mute and
// /unmute, as there is no sidebar.
func TestPrefsNarrowNamesTheCommands(t *testing.T) {
	m, _ := muteShell(Options{}, 50, 40, false)
	keys(m, "f2")
	for range 60 {
		keys(m, "j")
	}
	text := ansi.Strip(screen(m))
	for _, w := range []string{"/status", "/mute", "/unmute"} {
		if !strings.Contains(text, w) {
			t.Errorf("%s is not in the Preferences:\n%s", w, text)
		}
	}
}

// B7: the time of /mute.
func TestParseMuteTime(t *testing.T) {
	for in, want := range map[string]time.Duration{"1": time.Second, "90": 90 * time.Second, "30M": 30 * time.Minute, "1h": time.Hour, "1H30m": 90 * time.Minute, "007": 7 * time.Second} {
		if got, ok := parseMuteTime(in); !ok || got != want {
			t.Errorf("%q: %v, %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "0", "-1", "h", "m", "1h1h", "1m1h", "1d", " 1", "1 ", "٣"} {
		if got, ok := parseMuteTime(in); ok {
			t.Errorf("%q: %v", in, got)
		}
	}
}

// FuzzParseMuteTime: whatever is typed, a time is positive and a whole
// number of seconds.
func FuzzParseMuteTime(f *testing.F) {
	for _, s := range []string{"", "0", "90", "30m", "2h", "1h30m", "1h1h", "99999999999999999999", "9223372036854775807h", "-1", "٣"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if d, ok := parseMuteTime(s); ok && (d < time.Second || d%time.Second != 0) {
			t.Errorf("%q: %v", s, d)
		}
	})
}

// N142: a name write the outbox drops (signed in as another user, or a
// new session that cannot take the outbox over) no longer waits, so a
// /nick of the name already held sends nothing (found by the re-check of
// the fixes).
func TestN142_NickAfterTheOutboxIsDropped(t *testing.T) {
	for _, tc := range []struct {
		name string
		drop func(t *testing.T, m *Shell)
		you  proto.User
	}{
		{"signed in as another user", func(t *testing.T, m *Shell) {
			s := &m.servers[0]
			s.session = ended(t, s.addr)
			next := ended(t, s.addr)
			m.dropOtherUsers(0, Server{Address: s.addr, Session: next}, SignInOutcome{User: ada()})
			s.session = next
		}, proto.User{UserID: "ada", Name: proto.Some("Ada")}},
		{"the outbox not taken over", func(t *testing.T, m *Shell) {
			s := &m.servers[0]
			s.session = ended(t, s.addr)
			next, err := client.New(client.Config{Address: s.addr})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := next.SetName("x"); err != nil {
				t.Fatal(err)
			}
			m.connect(0, Server{Address: s.addr, Session: next}) // Adopt after Send fails
			if !strings.Contains(noteText(m), "could not be kept") {
				t.Fatalf("Adopt did not fail: bar %q", noteText(m))
			}
		}, proto.User{UserID: "lars", Name: proto.Some("Lars")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, rec := localShell(true)
			enterLine(m, "/nick Bea")
			tc.drop(t, m)
			feed(m, serverMsg{0, client.SignedIn{You: tc.you}})
			name := tc.you.Name.V
			enterLine(m, "/nick "+name)
			if !slices.Equal(rec.names, []string{"Bea"}) || noteText(m) != "your name on Example Chat is already "+name+"; nothing sent" {
				t.Errorf("names %q, bar %q", rec.names, noteText(m))
			}
		})
	}
}

// F1, C2, C3: the pause's "" mark ends too, and after a new sign-in
// each form that reads a mark is sent, not answered asking: /status and
// the heading's status menu, /mute, the room's m menu and the pause.
func TestAskingEndsPauseAndNewSessionAsks(t *testing.T) {
	m, _, rec := localShell(true)
	feed(m, serverMsg{0, client.StateChanged{State: client.Live}})
	keys(m, "f2", "p", "1") // the pause, from the Preferences
	keys(m, "esc")
	enterLine(m, "/status dnd")
	enterLine(m, "/mute 5m")
	s := &m.servers[0]
	if !s.askingStatus || !s.asking("") || !s.asking("general") || len(rec.statuses) != 1 || len(rec.mutes) != 2 {
		t.Fatalf("before: asking %v %v, statuses %q, mutes %v", s.askingStatus, s.askingFor, rec.statuses, rec.mutes)
	}
	feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut, Reason: "denied"}})
	if s.askingStatus || len(s.askingFor) != 0 {
		t.Fatalf("marks left: %v %v", s.askingStatus, s.askingFor)
	}
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada"}}},
		serverMsg{0, client.StateChanged{State: client.Live}},
		serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "general", Title: "general", Tracked: true}}}})
	// After the sign-out the view is another server's: back to #general,
	// so that the lines go to Example Chat.
	m.goTo(roomRef{0, "general"})
	m.toInput()
	keys(m, "esc") // an Update swaps in the room's draft (swapDraft) before the line
	m.toInput()
	enterLine(m, "/status dnd") // C3
	if len(rec.statuses) != 2 || rec.statuses[1] != "dnd" || !s.askingStatus || noteText(m) != "setting your status on Example Chat…" {
		t.Errorf("/status: statuses %q, bar %q", rec.statuses, noteText(m))
	}
	feed(m, serverMsg{0, client.StatusResult{Asked: "dnd"}})
	toHeading(t, m, 0)
	keys(m, "s", "2") // Do not disturb, from the heading's status menu
	if len(rec.statuses) != 3 || rec.statuses[2] != "dnd" || !s.askingStatus || noteText(m) != "setting your status on Example Chat…" {
		t.Errorf("status menu: statuses %q, bar %q", rec.statuses, noteText(m))
	}
	keys(m, "f2", "p", "1") // the pause
	keys(m, "esc")
	if len(rec.mutes) != 3 || rec.mutes[2].room != "" || !s.asking("") {
		t.Errorf("pause: mutes %v, asking %v", rec.mutes, s.askingFor)
	}
	m.goTo(roomRef{0, "general"})
	m.toInput()
	enterLine(m, "/mute 5m")
	if len(rec.mutes) != 4 || rec.mutes[3].room != "general" || !s.asking("general") {
		t.Errorf("/mute: mutes %v, asking %v, bar %q", rec.mutes, s.askingFor, noteText(m))
	}
	feed(m, serverMsg{0, client.MuteResult{RoomID: "general"}})
	toCursor(t, m, "general")
	keys(m, "m", "1") // the room's mute menu
	if len(rec.mutes) != 5 || rec.mutes[4].room != "general" || !s.asking("general") {
		t.Errorf("m menu: mutes %v, asking %v, bar %q", rec.mutes, s.askingFor, noteText(m))
	}
}

// F2, C4: in the session's order, a request sent before the drop is
// answered Lost before the Backoff, and one still queued runs in the
// wait and is answered NotLive: the Backoff keeps the marks, the results
// clear them.
func TestAskingSurvivesBackoffUntilLost(t *testing.T) {
	t.Run("lost", func(t *testing.T) {
		m, _, rec := localShell(true)
		enterLine(m, "/status dnd")
		enterLine(m, "/mute 5m")
		s := &m.servers[0]
		feed(m, serverMsg{0, client.StatusResult{Asked: "dnd", Lost: true}},
			serverMsg{0, client.MuteResult{RoomID: rec.mutes[0].room, Lost: true}},
			serverMsg{0, client.StateChanged{State: client.Backoff}})
		if s.askingStatus || s.asking("general") {
			t.Errorf("Lost left marks: %v %v", s.askingStatus, s.askingFor)
		}
	})
	t.Run("queued", func(t *testing.T) {
		m, _, rec := localShell(true)
		enterLine(m, "/status dnd")
		enterLine(m, "/mute 5m")
		feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
		s := &m.servers[0]
		if !s.askingStatus || !s.asking("general") {
			t.Fatalf("backoff cleared: %v %v", s.askingStatus, s.askingFor)
		}
		feed(m, serverMsg{0, client.StatusResult{Asked: "dnd", NotSent: client.NotLive}},
			serverMsg{0, client.MuteResult{RoomID: rec.mutes[0].room, NotSent: client.NotLive}})
		if s.askingStatus || s.asking("general") {
			t.Errorf("NotLive left marks: %v %v", s.askingStatus, s.askingFor)
		}
	})
}

// F3, C5: a result after the clear shows its notice as before, with no
// mark set.
func TestAskingResultAfterClear(t *testing.T) {
	m, _, rec := localShell(true)
	enterLine(m, "/status dnd")
	enterLine(m, "/mute 5m")
	feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}})
	s := &m.servers[0]
	feed(m, serverMsg{0, client.StatusResult{Asked: "dnd", Lost: true}})
	if want := "! Example Chat: the connection ended before it answered. Your status comes back when it reconnects."; noteText(m) != want {
		t.Errorf("status bar %q, want %q", noteText(m), want)
	}
	feed(m, serverMsg{0, client.MuteResult{RoomID: rec.mutes[0].room, Lost: true}})
	if !strings.Contains(noteText(m), "the connection ended before it answered") {
		t.Errorf("mute bar %q", noteText(m))
	}
	if s.askingStatus || len(s.askingFor) != 0 {
		t.Errorf("marks: %v %v", s.askingStatus, s.askingFor)
	}
}

// F1, C6: another server's marks stay.
func TestAskingEndsOnlyOnItsServer(t *testing.T) {
	m, _, _ := localShell(true)
	for i := range m.servers {
		m.servers[i].askingStatus = true
		m.servers[i].askingFor = map[string]bool{"a": true}
	}
	feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}})
	if s, o := &m.servers[0], &m.servers[1]; s.askingStatus || len(s.askingFor) != 0 || !o.askingStatus || !o.asking("a") {
		t.Errorf("s %v %v, o %v %v", s.askingStatus, s.askingFor, o.askingStatus, o.askingFor)
	}
}

// F1: a menu opened while the server was live and chosen from after the
// session ended sends nothing, so no mark is set that no result clears.
func TestAskingMenuChosenAfterSessionEnds(t *testing.T) {
	for _, end := range []client.State{client.SignedOut, client.Closed} {
		t.Run(end.String()+"/status", func(t *testing.T) {
			m, _, rec := localShell(true)
			toHeading(t, m, 0)
			keys(m, "s")
			if m.menu == nil || !m.menu.status {
				t.Fatalf("no status menu: %+v", m.menu)
			}
			feed(m, serverMsg{0, client.StateChanged{State: end, Reason: "denied"}})
			keys(m, "2")
			if s := &m.servers[0]; s.askingStatus || len(rec.statuses) != 0 || noteText(m) != "! Example Chat is not connected: nothing sent." {
				t.Errorf("askingStatus %v, statuses %q, bar %q", s.askingStatus, rec.statuses, noteText(m))
			}
		})
		t.Run(end.String()+"/mute", func(t *testing.T) {
			m, _, rec := localShell(true)
			toCursor(t, m, "general")
			keys(m, "m")
			if m.menu == nil || m.menu.status {
				t.Fatalf("no mute menu: %+v", m.menu)
			}
			feed(m, serverMsg{0, client.StateChanged{State: end, Reason: "denied"}})
			keys(m, "1")
			if s := &m.servers[0]; len(s.askingFor) != 0 || len(rec.mutes) != 0 || noteText(m) != "! Example Chat is not connected: nothing sent." {
				t.Errorf("askingFor %v, mutes %v, bar %q", s.askingFor, rec.mutes, noteText(m))
			}
		})
		t.Run(end.String()+"/pause", func(t *testing.T) {
			m, _, rec := localShell(true)
			keys(m, "f2", "p")
			if m.menu == nil || !m.menu.pause {
				t.Fatalf("no pause menu: %+v", m.menu)
			}
			feed(m, serverMsg{0, client.StateChanged{State: end, Reason: "denied"}})
			keys(m, "1")
			if s := &m.servers[0]; s.asking("") || len(rec.mutes) != 0 || noteText(m) != "! No connected server has mutes." {
				t.Errorf("asking %v, mutes %v, bar %q", s.askingFor, rec.mutes, noteText(m))
			}
		})
	}
	// The gate also refuses during a Backoff, which never queues these
	// requests (docs/DESIGN.md §5.4).
	t.Run("Backoff/status", func(t *testing.T) {
		m, _, rec := localShell(true)
		toHeading(t, m, 0)
		keys(m, "s")
		feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
		keys(m, "2")
		if s := &m.servers[0]; s.askingStatus || len(rec.statuses) != 0 || noteText(m) != "! Example Chat is not connected: nothing sent." {
			t.Errorf("askingStatus %v, statuses %q, bar %q", s.askingStatus, rec.statuses, noteText(m))
		}
	})
	t.Run("Backoff/mute", func(t *testing.T) {
		m, _, rec := localShell(true)
		toCursor(t, m, "general")
		keys(m, "m")
		feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
		keys(m, "1")
		if s := &m.servers[0]; len(s.askingFor) != 0 || len(rec.mutes) != 0 || noteText(m) != "! Example Chat is not connected: nothing sent." {
			t.Errorf("askingFor %v, mutes %v, bar %q", s.askingFor, rec.mutes, noteText(m))
		}
	})
	// A new frame without status while the menu is open: nothing sent.
	lose := serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"rooms", "history", "command"}}}}
	t.Run("lost status/status", func(t *testing.T) {
		m, _, rec := localShell(true)
		toHeading(t, m, 0)
		keys(m, "s")
		feed(m, lose)
		keys(m, "2")
		if s := &m.servers[0]; s.askingStatus || len(rec.statuses) != 0 || noteText(m) != "! Example Chat has no status." {
			t.Errorf("askingStatus %v, statuses %q, bar %q", s.askingStatus, rec.statuses, noteText(m))
		}
	})
	t.Run("lost status/mute", func(t *testing.T) {
		m, _, rec := localShell(true)
		toCursor(t, m, "general")
		keys(m, "m")
		feed(m, lose)
		keys(m, "1")
		if s := &m.servers[0]; len(s.askingFor) != 0 || len(rec.mutes) != 0 || noteText(m) != "! Example Chat has no mutes." {
			t.Errorf("askingFor %v, mutes %v, bar %q", s.askingFor, rec.mutes, noteText(m))
		}
	})
}

// soloShell is one server with a session, live and signed in, its frame
// with rooms and command, and its sends recorded in place of the session.
func soloShell() (*Shell, *outbox, *localRec) {
	m := NewShell(oneServerWithSession(), Options{})
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	feed(m, serverMsg{0, client.StateChanged{State: client.Live}})
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"rooms", "history", "command"}}}})
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "lars", Name: proto.Some("Lars")}}})
	s, rec := &outbox{}, &localRec{}
	m.send = func(i int, p client.Post) (uint64, error) {
		s.posts, s.srv = append(s.posts, p), append(s.srv, i)
		return uint64(len(s.posts)), nil
	}
	m.sendCmd = func(i int, c client.Command) (uint64, error) {
		s.cmds, s.cmdSrv = append(s.cmds, c), append(s.cmdSrv, i)
		return uint64(100 + len(s.cmds)), nil
	}
	m.sendName = func(_ int, name string) (uint64, error) {
		rec.names = append(rec.names, name)
		return uint64(200 + len(rec.names)), nil
	}
	return m, s, rec
}

// fix-signed-out-send-gates, F1: after StateChanged{SignedOut} or
// {Closed} the UI keeps the ended session (the stubs stand in for it), so
// /nick, a message, a // command and a server command (with words, /help
// too) ask the same gate as /join (the table in gate.go): nothing sent,
// the draft kept and not saved, and DESIGN §8.7's words. After SignedOut the
// server's rooms leave the view, so that case is a lone server with no
// room in view (serverAt takes it); after Closed the room stays in view.
func TestSendGatesAfterSignOut(t *testing.T) {
	const want = "! Example Chat is not signed in: nothing sent"
	for _, st := range []client.State{client.SignedOut, client.Closed} {
		for _, line := range []string{"/nick Ada", "hello", "//me waves", "/kick bob", "/help kick"} {
			t.Run(st.String()+" "+line, func(t *testing.T) {
				var m *Shell
				var s *outbox
				var rec *localRec
				if st == client.SignedOut {
					m, s, rec = soloShell()
				} else {
					m, s, rec = localShell(true)
				}
				feed(m, serverMsg{0, client.StateChanged{State: st, Reason: "denied"}})
				if st == client.Closed && m.cur != (roomRef{0, "general"}) {
					t.Fatalf("view %v", m.cur)
				}
				if i, ok := m.serverAt(); !ok || i != 0 {
					t.Fatalf("serverAt %d %v, view %v", i, ok, m.cur)
				}
				before := m.historyHere()
				enterLine(m, line)
				if len(rec.names) != 0 || len(s.posts) != 0 || len(s.cmds) != 0 {
					t.Errorf("names %q, posts %d, commands %q", rec.names, len(s.posts), s.cmdTexts())
				}
				if noteText(m) != want || string(m.draft) != line || !slices.Equal(m.historyHere(), before) {
					t.Errorf("bar %q, draft %q, history %q", noteText(m), string(m.draft), m.historyHere())
				}
			})
		}
	}
}

// fix-signed-out-send-gates, F2: a bare /help after SignedOut or Closed
// opens the local help overlay, as with no session: saved, the draft
// cleared, nothing sent.
func TestHelpLocalAfterSignOut(t *testing.T) {
	for _, st := range []client.State{client.SignedOut, client.Closed} {
		t.Run(st.String(), func(t *testing.T) {
			var m *Shell
			var s *outbox
			if st == client.SignedOut {
				m, s, _ = soloShell()
			} else {
				m, s, _ = localShell(true)
			}
			feed(m, serverMsg{0, client.StateChanged{State: st, Reason: "denied"}})
			enterLine(m, "/help")
			if len(s.cmds) != 0 || m.top() != modeHelp || len(m.draft) != 0 || !slices.Equal(m.historyHere(), []string{"/help"}) {
				t.Errorf("stack %s, commands %q, draft %q, history %q", badges(m), s.cmdTexts(), string(m.draft), m.historyHere())
			}
		})
	}
}

// fix-signed-out-send-gates, F4: while offline (Idle, Connecting,
// Backoff) or before the first sign-in (AwaitServer, SigningIn, Listing)
// the session is alive, so a message, a // line, a command and /nick
// still reach the gate's send (they are queued, DESIGN §8.7).
func TestSendGatesQueuedWhileOffline(t *testing.T) {
	states := []client.State{client.Idle, client.Connecting, client.AwaitServer, client.SigningIn, client.Listing, client.Backoff}
	for _, st := range states {
		for _, line := range []string{"/nick Ada", "hello", "//me waves", "/kick bob"} {
			t.Run(st.String()+" "+line, func(t *testing.T) {
				m, s, rec := localShell(true)
				feed(m, serverMsg{0, client.StateChanged{State: st}})
				enterLine(m, line)
				if len(rec.names)+len(s.posts)+len(s.cmds) != 1 || len(m.draft) != 0 {
					t.Errorf("names %q, posts %d, commands %q, draft %q", rec.names, len(s.posts), s.cmdTexts(), string(m.draft))
				}
			})
		}
	}
}

// fix-signed-out-send-gates, C4: after Closed, /nick with your own name
// says the not-signed-in text, not N142's "already".
func TestNickClosedBeatsAlready(t *testing.T) {
	m, _, rec := localShell(true)
	m.servers[0].youID, m.servers[0].youName = "u1", "Ada"
	feed(m, serverMsg{0, client.StateChanged{State: client.Closed}})
	enterLine(m, "/nick Ada")
	if noteText(m) != "! Example Chat is not signed in: nothing sent" || len(rec.names) != 0 {
		t.Errorf("bar %q, names %q", noteText(m), rec.names)
	}
}
