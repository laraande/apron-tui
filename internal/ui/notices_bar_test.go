package ui

import (
	"encoding/json/jsontext"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// noteShell is connShell at w columns with #general of server 0 in view,
// on a clock the test moves.
func noteShell(w int, evs ...tea.Msg) (*Shell, *time.Time) {
	m := connShell(w, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "general"}}}}, serverMsg{0, startView()})
	now := paneNow
	m.now = func() time.Time { return now }
	feed(m, evs...)
	return m, &now
}

// later moves m's clock on by d, as a tick would wake it.
func later(m *Shell, now *time.Time, d time.Duration) {
	*now = now.Add(d)
	feed(m, noteTickMsg{})
}

var restart = noticeMsg("", "~server", "restart at noon")

// C7, N89 (B3): a welcome goes to the status bar on the server's first
// connection in the run only; a reconnect's welcome, a guest's new
// identity's and a new session's after a sign-out are logged only.
func TestN89_WelcomeBarFirstConnection(t *testing.T) {
	m, now := noteShell(160)
	welcome := func(text string) {
		feed(m, st(client.Connecting), st(client.AwaitServer), noticeMsg("", "~private", text), st(client.SigningIn))
	}
	welcome("welcome, guest")
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "guest-1"}, NewIdentity: true}}, liveMsg)
	if bar := statusBar(m); !strings.Contains(bar, "~private: welcome, guest") {
		t.Fatalf("the first connection's welcome: %q", bar)
	}
	later(m, now, time.Minute)
	// Each step's own sign-in: a reconnect keeps the identity, a guest's
	// new identity changes it, and a sign-out starts a new session.
	same := serverMsg{0, client.SignedIn{You: proto.User{UserID: "guest-1"}}}
	for _, step := range []struct {
		name   string
		evs    []tea.Msg
		signIn tea.Msg
	}{
		{"reconnect", []tea.Msg{backoff(0, "reset")}, same},
		{"new identity", []tea.Msg{backoff(0, "reset")},
			serverMsg{0, client.SignedIn{You: proto.User{UserID: "guest-2"}, Previous: "guest-1", NewIdentity: true}}},
		{"after a sign-out", []tea.Msg{state(client.SignedOut, "")},
			serverMsg{0, client.SignedIn{You: proto.User{UserID: "guest-3"}, NewIdentity: true}}},
	} {
		feed(m, step.evs...)
		welcome("welcome again (" + step.name + ")")
		feed(m, step.signIn, liveMsg)
		if bar := statusBar(m); strings.Contains(bar, "welcome") {
			t.Errorf("%s: %q", step.name, bar)
		}
		if got := logTexts(m, 0); !strings.Contains(got[len(got)-1]+got[len(got)-2]+got[len(got)-3]+got[len(got)-4], "welcome again ("+step.name+")") {
			t.Errorf("%s: not logged:\n%s", step.name, strings.Join(got, "\n"))
		}
	}
	// A server added during the run: its first connection's welcome
	// shows.
	m, _ = noteShell(100)
	i := m.addServer(Server{Address: "wss://new.example/", Session: &client.Session{}})
	feed(m, serverMsg{i, client.StateChanged{State: client.Connecting}},
		serverMsg{i, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{From: &proto.User{UserID: "~server"}, Body: &proto.Body{Text: proto.Some("hello new")}}}})
	if n := m.servers[i].latest; n == nil || n.text.String() != "~server: hello new" {
		t.Errorf("an added server's first welcome: %+v", n)
	}
}

// C11 (B6): the current server's notice shows in the status bar for a
// minute from arrival, after the name and guest mark, or after the reason
// and `Ctrl+T now` while not live, in the notice color; keys and state
// changes don't clear it.
func TestNoticeBarMinute(t *testing.T) {
	m, now := noteShell(180)
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "guest-1"}, NewIdentity: true}}, restart)
	if bar := statusBar(m); !strings.Contains(bar, "live · Example Chat · guest (new identity) · ~server: restart at noon") {
		t.Fatalf("live: %q", bar)
	}
	if !strings.Contains(m.View().Content, styleOf(stNoticeText, false).Styled("~server: restart at noon")) {
		t.Error("not in the notice color")
	}
	keys(m, "h", "i", "esc", "i")
	later(m, now, 30*time.Second)
	feed(m, backoff(20*time.Second, "connection refused"))
	if bar := statusBar(m); !strings.HasSuffix(strings.TrimRight(bar[:strings.Index(bar, "  F3")], " "), "connection refused · Ctrl+T now · ~server: restart at noon") {
		t.Errorf("waiting: %q", bar)
	}
	later(m, now, 29*time.Second)
	if bar := statusBar(m); !strings.Contains(bar, "restart at noon") {
		t.Errorf("at 59 s: %q", bar)
	}
	later(m, now, time.Second)
	if bar := statusBar(m); strings.Contains(bar, "restart at noon") || strings.Contains(bar, "F3 log") {
		t.Errorf("after its minute: %q", bar)
	}
}

// B2, B6 (found in the slice's code review): a notice with no text and no
// embed label, with or without a sender, has nothing to show: it adds no
// log entry and leaves the notice in the status bar where it is.
func TestNoticeEmptyIgnored(t *testing.T) {
	m, _ := noteShell(100, restart)
	n := len(m.servers[0].log.entries)
	feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{Body: &proto.Body{}}}},
		noticeMsg("", "~server", " \n "))
	if got := len(m.servers[0].log.entries); got != n {
		t.Errorf("%d log entries, want %d: %q", got, n, logTexts(m, 0))
	}
	if bar := statusBar(m); !strings.Contains(bar, "~server: restart at noon") {
		t.Errorf("the notice went: %q", bar)
	}
}

// B6: a tick is asked for the minute's end, so the bar redraws without
// the notice.
func TestNoticeBarTick(t *testing.T) {
	m, _ := noteShell(100)
	m.ticking = true
	feed(m, restart)
	if m.noteDue != paneNow.Add(noteFor) {
		t.Errorf("tick due %v, want %v", m.noteDue, paneNow.Add(noteFor))
	}
}

// C12 (B6): a newer notice of the same server replaces it and starts a
// new minute; opening the panel on that server (F3, Tab or Shift+Tab
// onto it) clears it.
func TestNoticeBarReplacedAndCleared(t *testing.T) {
	m, now := noteShell(100)
	feed(m, restart)
	later(m, now, 40*time.Second)
	feed(m, noticeMsg("", "~server", "postponed"))
	later(m, now, 40*time.Second)
	if bar := statusBar(m); !strings.Contains(bar, "~server: postponed") || strings.Contains(bar, "restart") {
		t.Errorf("replaced: %q", bar)
	}
	for _, k := range [][]string{{"f3"}, {"esc", "f3"}} {
		m, _ := noteShell(100, restart)
		keys(m, k...)
		keys(m, "esc")
		if k[0] == "esc" {
			keys(m, "i")
		}
		if bar := statusBar(m); strings.Contains(bar, "restart") {
			t.Errorf("after %q: %q", k, bar)
		}
	}
	for _, k := range []string{"tab", "shift+tab"} {
		m, _ := noteShell(100, restart)
		feed(m, serverMsg{1, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
			From: &proto.User{UserID: "~server"}, Body: &proto.Body{Text: proto.Some("home notice")}}}})
		m.setCursor(roomRef{1, ""})
		keys(m, "esc", "left")
		m.cursor, m.cursorHead = roomRef{1, ""}, true
		keys(m, "f3")
		if m.servers[1].latest != nil || m.servers[0].latest == nil {
			t.Fatalf("S on home: home %v, chat %v", m.servers[1].latest, m.servers[0].latest)
		}
		keys(m, k)
		if m.servers[0].latest != nil {
			t.Errorf("%s onto chat: kept", k)
		}
	}
}

// C13 (B6): only the current server's notice shows; switching to another
// server within its minute shows that one for the time left.
func TestNoticeBarCurrentServerOnly(t *testing.T) {
	servers, ev := twoServers()
	servers[1].Session = &client.Session{}
	m := NewShell(servers, Options{})
	now := paneNow
	m.now, m.loc = func() time.Time { return now }, time.UTC
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 10})
	feed(m, ev...)
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "general"}}}},
		serverMsg{1, client.StateChanged{State: client.Live}},
		serverMsg{1, client.RoomsListed{Joined: []client.Room{{ID: "lab", Title: "lab"}}}},
		serverMsg{1, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
			From: &proto.User{UserID: "~server"}, Body: &proto.Body{Text: proto.Some("home notice")}}}})
	if bar := statusBar(m); strings.Contains(bar, "home notice") {
		t.Errorf("another server's: %q", bar)
	}
	later(m, &now, 50*time.Second)
	m.goTo(roomRef{1, "lab"})
	feed(m, noteTickMsg{})
	if bar := statusBar(m); !strings.Contains(bar, "home notice") {
		t.Errorf("switched to it: %q", bar)
	}
	later(m, &now, 10*time.Second)
	if bar := statusBar(m); strings.Contains(bar, "home notice") {
		t.Errorf("after the time left: %q", bar)
	}
}

// C14 (B6): where the width runs out the notice is cut first and dropped
// first, before the reason, the tail and the pause; at no width is it
// drawn while one of those is cut or left out, and the bar keeps its
// width.
func TestNoticeBarFit(t *testing.T) {
	long := noticeMsg("", "~server", strings.Repeat("maintenance window ", 6))
	wide := noticeMsg("", "~server", strings.Repeat("維護時間", 12)+"supercalifragilisticexpialidocious")
	for w := 20; w <= 200; w++ {
		for _, tc := range []struct {
			waiting bool
			n       serverMsg
		}{{false, long}, {true, long}, {false, wide}, {true, wide}} {
			waiting := tc.waiting
			m, _ := noteShell(w, tc.n)
			m.servers[0].hasStatus, m.servers[0].quiet = true, client.Quiet{Paused: true}
			if waiting {
				feed(m, backoff(20*time.Second, "connection refused"))
			}
			bar := statusBar(m)
			if ansi.StringWidth(bar) != w {
				t.Fatalf("%d: width %d: %q", w, ansi.StringWidth(bar), bar)
			}
			if !strings.Contains(bar, "~server") {
				continue
			}
			for _, must := range []string{"paused", "Example Chat"} {
				if !strings.Contains(bar, must) {
					t.Errorf("%d waiting %v: the notice drawn without %q: %q", w, waiting, must, bar)
				}
			}
			if waiting && !strings.Contains(bar, "connection refused · Ctrl+T now") {
				t.Errorf("%d: the notice drawn before the reason and tail whole: %q", w, bar)
			}
		}
	}
	m, _ := noteShell(60, long)
	if bar := statusBar(m); !strings.Contains(bar, "~server: maint") || !strings.Contains(bar, "…") {
		t.Errorf("cut: %q", bar)
	}
}

// C15 (B7): a status-bar result covers the notice, which comes back
// within its minute; the held hint covers it; under the help, the
// Preferences, the panel, the switcher, the input history, a menu or a
// question the bar is as before.
func TestNoticeBarCovered(t *testing.T) {
	m, _ := noteShell(100, restart)
	m.sayErr("nothing to retry")
	if bar := statusBar(m); strings.Contains(bar, "restart") || !strings.Contains(bar, "! nothing to retry") {
		t.Errorf("under a result: %q", bar)
	}
	feed(m, noticeTick{at: m.notice.at})
	if bar := statusBar(m); !strings.Contains(bar, "restart") {
		t.Errorf("after the result: %q", bar)
	}
	for _, md := range []mode{modeHelp, modePrefs, modeServer, modeSwitch, modeHistory} {
		m, _ := noteShell(100, restart)
		before := m.servers[0].latest
		m.push(md)
		if bar := m.status(100).styled(true, true); strings.Contains(bar, "restart") || strings.Contains(bar, "F3 log") {
			t.Errorf("under %s: %q", md.badge(), bar)
		}
		if m.servers[0].latest != before {
			t.Errorf("under %s: cleared", md.badge())
		}
	}
	m, _ = noteShell(100, restart)
	m.menu = &muteMenu{title: line{glyph("menu", stBold)}}
	if bar := m.status(100).styled(true, true); strings.Contains(bar, "restart") {
		t.Errorf("under a menu: %q", bar)
	}
	m.menu = nil
	m.ask(&confirmState{question: "really? y/N"})
	if bar := statusBar(m); strings.Contains(bar, "restart") {
		t.Errorf("under a question: %q", bar)
	}
	h := heldShell(100, 40, gapView(true, nil), store.LogID(gapRecs()[1].id), 2)
	feed(h, restart)
	if bar := statusBar(h); strings.Contains(bar, "restart") || !strings.Contains(bar, "not loaded") {
		t.Errorf("under the held hint: %q", bar)
	}
}

// C16 (B8): the hints with a notice, longest first.
func TestNoticeBarHints(t *testing.T) {
	for _, tc := range []struct {
		name string
		w    int
		keys []string
		head bool
		want string
	}{
		{"insert", 100, nil, false, "F3 log · Esc messages"},
		{"insert short", 58, nil, false, "F3 log"},
		{"select", 100, []string{"esc"}, false, "Enter actions · F3 log · i write"}, // M4.1e2, B15
		{"select short", 58, []string{"esc"}, false, "F3 log"},
		{"rooms room", 100, []string{"esc", "left"}, false, "F3 log · Enter go"},
		{"rooms heading", 100, []string{"esc", "left"}, true, "F3 log · i write"},
	} {
		m, _ := noteShell(tc.w, restart)
		keys(m, tc.keys...)
		if tc.head {
			m.cursor, m.cursorHead = roomRef{0, ""}, true
		}
		bar := statusBar(m)
		if !strings.HasSuffix(strings.TrimRight(bar, " "), "  "+tc.want) || !strings.Contains(bar, "restart") {
			t.Errorf("%s: %q, want the hint %q", tc.name, bar, tc.want)
		}
	}
	// On another server's row, ROOMS keeps its usual hint.
	m, _ := noteShell(100, restart)
	keys(m, "esc", "left")
	m.cursor, m.cursorHead = roomRef{1, ""}, true
	if bar := statusBar(m); strings.Contains(bar, "F3 log") || !strings.Contains(bar, "i write") {
		t.Errorf("on another server's heading: %q", bar)
	}
	// ASCII: the glyph set's separator.
	m, _ = noteShell(100, restart)
	m.opts.ASCII = true
	if bar := statusBar(m); !strings.Contains(bar, "F3 log - Esc messages") {
		t.Errorf("ASCII: %q", bar)
	}
}

// C17 (B8): the away hint, the lf hint, the outbox's attention hint, a
// menu's `Esc back` and the selection mode's retry and outbox-row keys
// win over the notice's hint.
func TestNoticeBarHintsLose(t *testing.T) {
	m, _ := noteShell(100, restart)
	m.lfHint = true
	if bar := statusBar(m); !strings.Contains(bar, "/set return lf") || strings.Contains(bar, "F3 log") {
		t.Errorf("lf: %q", bar)
	}
	m, _ = noteShell(100, restart)
	m.focusOut, m.focusOutAt = true, paneNow.Add(-time.Hour)
	if bar := statusBar(m); !strings.Contains(bar, "away") || strings.Contains(bar, "F3 log") {
		t.Errorf("away: %q", bar)
	}
	m, _ = noteShell(100, restart)
	m.menu = &muteMenu{title: line{glyph("menu", stBold)}}
	if hints, _ := m.statusHints(modeInput, true); len(hints) != 1 || hints[0] != "Esc back" {
		t.Errorf("menu: %q", hints)
	}
	m, _ = outShell(Options{}, 100, 30)
	feed(m, restart, outboxOf(denied(post(1, "the deploy broke the login page", client.Sending))))
	if bar := statusBar(m); !strings.Contains(bar, "retry or discard") || strings.Contains(bar, "F3 log") || !strings.Contains(bar, "restart") {
		t.Errorf("outbox: %q", bar)
	}
	keys(m, "esc")
	if o := m.selOut(); o == nil {
		t.Error("no outbox row selected")
	} else if bar := statusBar(m); strings.Contains(bar, "F3 log") {
		t.Errorf("outbox row: %q", bar)
	}
	m = statesShell(Options{}, 100, 30, failedView(), failedEv)
	feed(m, restart)
	keys(m, "esc", "G")
	if m.selRetry() {
		if bar := statusBar(m); !strings.Contains(bar, "Enter retry") || strings.Contains(bar, "F3 log") {
			t.Errorf("Enter retry: %q", bar)
		}
	} else {
		t.Error("no row offers R")
	}
}

// C18 (B6, B8): the status bar with a notice in WRITE, MESSAGES and ROOMS,
// live and waiting with a reason, at 100 and 50 columns, with color, in
// ASCII and with NO_COLOR. Each golden holds every bar as drawn, its SGR
// included. ROOMS is at 100 only: under 60 columns there is no sidebar,
// and Left opens the switcher.
func TestNoticeBarGolden(t *testing.T) {
	for _, p := range []struct {
		name string
		o    Options
	}{{"color", Options{}}, {"ascii", Options{ASCII: true}}, {"nocolor", Options{NoColor: true}}} {
		t.Run(p.name, func(t *testing.T) {
			var b strings.Builder
			for _, md := range []struct {
				name string
				keys []string
			}{{"insert", nil}, {"select", []string{"esc"}}, {"rooms", []string{"esc", "left"}}} {
				for _, waiting := range []bool{false, true} {
					for _, w := range []int{100, 50} {
						if md.name == "rooms" && w < 60 {
							continue
						}
						m, _ := noteShell(w, restart)
						m.opts.ASCII, m.opts.NoColor = p.o.ASCII, p.o.NoColor
						if waiting {
							feed(m, backoff(20*time.Second, "connection refused"))
						}
						keys(m, md.keys...)
						rows := strings.Split(m.View().Content, "\n")
						state := "live"
						if waiting {
							state = "waiting"
						}
						b.WriteString(md.name + " " + state + " " + strconv.Itoa(w) + ":\n" + rows[len(rows)-1] + "\n")
					}
				}
			}
			golden.RequireEqual(t, b.String())
		})
	}
}

// C19 (S-M11, B2, B5): hostile data in a notice's sender, text and embed
// labels, and in an error's message, is drawn safely in the status bar,
// with the marker after the payload drawn: only the SGR the same bar
// draws for plain text.
func TestNoticeBarHostile(t *testing.T) {
	bars := func(o Options, p string) (string, string) {
		m, _ := noteShell(300)
		m.opts = o
		embed := jsontext.Value(`{"kind":"` + hostile.JSON(p) + `","title":"` + hostile.JSON(p) + `"}`)
		feed(m, noticeMsg("", "~x"+p, p))
		note := m.status(300).styled(o.NoColor, true)
		feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
			From: &proto.User{UserID: "~server"}, Body: &proto.Body{Embeds: proto.Some([]jsontext.Value{embed})}}}})
		note += "\n" + m.status(300).styled(o.NoColor, true)
		feed(m, serverMsg{0, client.Notice{Text: p}})
		m.servers[0].latest = nil
		return note, m.status(300).styled(o.NoColor, true)
	}
	for _, o := range []Options{{}, {NoColor: true}, {ASCII: true}} {
		plainNote, plainErr := bars(o, "plain END")
		note, errBar := bars(o, hostile.All+"END")
		hostile.Check(t, "notice", note, hostile.Styles(plainNote))
		hostile.Check(t, "error", errBar, hostile.Styles(plainErr))
		for _, l := range strings.Split(ansi.Strip(note), "\n") {
			if !strings.Contains(l, "END") {
				t.Errorf("%+v: marker lost: %q", o, l)
			}
		}
		if e := ansi.Strip(errBar); !strings.Contains(e, "server error: ") || !strings.Contains(e, "END") {
			t.Errorf("%+v: the error: %q", o, e)
		}
	}
}

// C18 (B3): the panel after a welcome replaced the earlier connection's:
// the old welcome gone, the new one at the end with its time, in the
// notice color, with color and in ASCII.
func TestServerPanelWelcomeGolden(t *testing.T) {
	for _, tc := range []struct {
		name string
		o    Options
	}{{"color", Options{}}, {"ascii", Options{ASCII: true}}} {
		t.Run(tc.name, func(t *testing.T) {
			m, now := logShell()
			m.opts = tc.o
			connect := func(welcome string) {
				feed(m, st(client.Connecting), st(client.AwaitServer), noticeMsg("", "~private", welcome), st(client.SigningIn),
					serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada"}}}, st(client.Listing),
					serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "general"}}}}, st(client.Live))
			}
			connect("welcome to Example Chat")
			*now = now.Add(time.Minute)
			feed(m, backoffWhy(reasonReset, time.Second))
			*now = now.Add(time.Second)
			connect("welcome back")
			keys(m, "f3")
			checkGrid(t, m, 100, 30)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// C10, N93 (B5): a server error never takes the status bar's notice slot,
// nor its hints: it is the reason.
func TestN93_ErrorNotInNoticeSlot(t *testing.T) {
	m, _ := noteShell(100, serverMsg{0, client.Notice{Text: "Server is shutting down"}})
	bar := statusBar(m)
	if m.servers[0].latest != nil || strings.Contains(bar, "F3 log") || !strings.Contains(bar, "· server error: Server is shutting down") {
		t.Errorf("slot %+v, bar %q", m.servers[0].latest, bar)
	}
}

// N133 (b), the user, 2026-12-13: a notice that comes while its server's
// panel is open is seen there, at the log's end, and does not take the
// status bar's slot after Esc.
func TestN133_NoticeWhilePanelOpenSeen(t *testing.T) {
	m, _ := noteShell(100)
	keys(m, "f3")
	feed(m, restart)
	if got := logTexts(m, 0); !strings.Contains(got[len(got)-1], "~server: restart at noon") {
		t.Errorf("not logged:\n%s", strings.Join(got, "\n"))
	}
	keys(m, "esc")
	if bar := statusBar(m); strings.Contains(bar, "restart at noon") || strings.Contains(bar, "F3 log") {
		t.Errorf("after the panel: %q", bar)
	}
	// With the panel closed, the next one takes the slot again.
	feed(m, restart)
	if bar := statusBar(m); !strings.Contains(bar, "~server: restart at noon") {
		t.Errorf("panel closed: %q", bar)
	}
}

// N134 (b), the user, 2026-12-13: a connection counts as the first once
// the server answered on it (its server frame or a welcome), so a first
// dial that fails doesn't use up the welcome's place in the status bar.
func TestN134_FirstAnsweredConnectionShowsWelcome(t *testing.T) {
	m, _ := noteShell(160)
	m.servers[0].conns, m.servers[0].answered = 0, 0 // a server not yet answered
	feed(m, st(client.Connecting), backoff(time.Second, "connection refused"),
		st(client.Connecting), st(client.AwaitServer), noticeMsg("", "~private", "welcome, guest"))
	if bar := statusBar(m); !strings.Contains(bar, "~private: welcome, guest") {
		t.Errorf("not in the bar: %q", bar)
	}
	if got := logTexts(m, 0); !strings.Contains(got[len(got)-1], "~private: welcome, guest") {
		t.Errorf("not logged:\n%s", strings.Join(got, "\n"))
	}
	// The next connection the server answers is not the first.
	keys(m, "f3", "esc")
	feed(m, backoff(time.Second, "connection lost (reset)"), st(client.Connecting), st(client.AwaitServer),
		noticeMsg("", "~private", "welcome back"))
	if bar := statusBar(m); strings.Contains(bar, "welcome") {
		t.Errorf("a later connection's welcome in the bar: %q", bar)
	}
}

// N134: a server frame answers as a welcome does: a connection that got
// one and then dropped was the first, so the next one's welcome is
// logged only.
func TestN134_ServerFrameAnswers(t *testing.T) {
	m, _ := noteShell(160)
	m.servers[0].conns, m.servers[0].answered = 0, 0 // a server not yet answered
	feed(m, st(client.Connecting), serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Apron: 11}}},
		backoff(time.Second, "connection lost (reset)"), st(client.Connecting), st(client.AwaitServer),
		noticeMsg("", "~private", "welcome, guest"))
	if bar := statusBar(m); strings.Contains(bar, "welcome") {
		t.Errorf("the second connection's welcome in the bar: %q", bar)
	}
	if got := logTexts(m, 0); !strings.Contains(got[len(got)-1], "~private: welcome, guest") {
		t.Errorf("not logged:\n%s", strings.Join(got, "\n"))
	}
}

// N135 (interim (a), B2 as written): a notice without a sender shows its
// text alone, with no prefix of ours, in the log and the status bar.
func TestN135_SenderlessNoticeHasNoPrefix(t *testing.T) {
	m, _ := noteShell(160, noticeMsg("", "", "signed out: token revoked"))
	if got := logTexts(m, 0); got[len(got)-1] != "09:50:00  signed out: token revoked" {
		t.Errorf("log: %q", got[len(got)-1])
	}
	if bar := statusBar(m); !strings.Contains(bar, "Example Chat · signed out: token revoked") {
		t.Errorf("bar: %q", bar)
	}
}
