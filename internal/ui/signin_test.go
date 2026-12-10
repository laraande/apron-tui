package ui

import (
	"context"
	"errors"
	"io"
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
)

// fakeSignIn is a sign-in that ends with out at once.
type fakeSignIn struct {
	addr     string
	insecure bool
	out      SignInOutcome
}

func (f *fakeSignIn) Run() error             { return nil }
func (f *fakeSignIn) SetStdin(io.Reader)     {}
func (f *fakeSignIn) SetStdout(io.Writer)    {}
func (f *fakeSignIn) SetStderr(io.Writer)    {}
func (f *fakeSignIn) Outcome() SignInOutcome { return f.out }

// fakeAccounts records the sign-ins, connects, and session starts of a
// test shell.
type fakeAccounts struct {
	out      SignInOutcome // the next sign-in's
	runs     []*fakeSignIn
	connects []string // addresses, "+insecure" after a yes
	started  []int
	server   func(addr string) Server // nil: a session
}

// withAccounts gives m fake accounts whose sign-ins end with out.
func withAccounts(m *Shell, out SignInOutcome) *fakeAccounts {
	fa := &fakeAccounts{out: out}
	m.opts.Accounts = &Accounts{
		SignIn: func(addr string, insecure bool) SignIn {
			f := &fakeSignIn{addr, insecure, fa.out}
			fa.runs = append(fa.runs, f)
			return f
		},
		Connect: func(addr string, insecure bool) Server {
			if insecure {
				addr += "+insecure"
			}
			fa.connects = append(fa.connects, addr)
			if fa.server != nil {
				return fa.server(addr)
			}
			return Server{Address: addr, Session: &client.Session{}}
		},
	}
	m.execSignIn = func(c tea.ExecCommand, fn tea.ExecCallback) tea.Cmd {
		return func() tea.Msg { return fn(c.Run()) }
	}
	m.start = func(i int, _ *client.Session) { fa.started = append(fa.started, i) }
	return fa
}

// finish runs what a key started: the sign-in, and its end.
func finish(t *testing.T, m *Shell, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatal("nothing ran")
	}
	msg := cmd()
	if _, ok := msg.(signInDone); !ok {
		t.Fatalf("ran %T, not a sign-in", msg)
	}
	feed(m, msg)
}

func ada() *proto.User { return &proto.User{UserID: "ada", Name: proto.Some("Ada")} }

// ended is a session whose Run returned, as one that ended signed out.
func ended(t *testing.T, addr string) *client.Session {
	t.Helper()
	s, err := client.New(client.Config{Address: addr})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	s.Run(ctx)
	return s
}

// [UX-1] Enter on the welcome screen signs in to the address typed; a
// sign-in adds the server, starts its session, and says who signed in.
func TestSignInFromWelcome(t *testing.T) {
	m := shellWith(Options{}, 72, 18, nil)
	fa := withAccounts(m, SignInOutcome{User: ada(), Notes: []string{"This token is the only way back."}})
	keys(m, typed("chat.example")...)
	finish(t, m, keys(m, "enter"))
	if len(fa.runs) != 1 || fa.runs[0].addr != "wss://chat.example/" || fa.runs[0].insecure {
		t.Fatalf("sign-ins %+v", fa.runs)
	}
	if m.welcome || len(m.servers) != 1 || m.servers[0].addr != "wss://chat.example/" || m.servers[0].signedOut {
		t.Fatalf("welcome %v, servers %+v", m.welcome, m.servers)
	}
	if !slices.Equal(fa.connects, []string{"wss://chat.example/"}) || !slices.Equal(fa.started, []int{0}) {
		t.Errorf("connects %q, started %v", fa.connects, fa.started)
	}
	if got := m.notice.text.String(); got != "signed in as Ada (@ada) · 1 notice" {
		t.Errorf("notice %q", got)
	}
	if len(m.pending) != 1 || m.pending[0].text != "This token is the only way back." || !m.pending[0].anyRoom {
		t.Errorf("pending %+v", m.pending)
	}
}

// B5, N55: with a room in view, each of login's notices becomes one of
// the client's notices in that room, under the apron-tui header, whether
// the sign-in signed in or failed; none is left held.
func TestSignInNoticesInRoomInView(t *testing.T) {
	notes := []string{"This token is the only way back.", "servers.toml was not updated"}
	for _, tc := range []struct {
		name string
		out  SignInOutcome
	}{
		{"signed in", SignInOutcome{User: ada(), Notes: notes}},
		{"failed", SignInOutcome{Reason: "connection refused", Notes: notes}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := signedOutShell(t, tc.out)
			finish(t, m, keys(m, "enter"))
			if m.cur != (roomRef{0, "general"}) {
				t.Fatalf("room in view %+v", m.cur)
			}
			var got []string
			if p := m.panes[m.cur]; p != nil {
				for _, o := range p.own {
					got = append(got, o.text)
				}
			}
			if !slices.Equal(got, notes) {
				t.Errorf("own notices in #general %q, want %q", got, notes)
			}
			if len(m.pending) != 0 {
				t.Errorf("still held %+v", m.pending)
			}
			sc := plainScreen(m)
			if !strings.Contains(sc, ownName) || !strings.Contains(sc, notes[0]) {
				t.Errorf("screen:\n%s", sc)
			}
		})
	}
}

// docs/DESIGN.md §7.1: a sign-in that fails keeps the typed address and
// says why under the field, with its notes; a cancel says so there.
func TestSignInWelcomeFails(t *testing.T) {
	for _, tc := range []struct {
		out  SignInOutcome
		want []string
	}{
		{SignInOutcome{Reason: "connection refused"}, []string{"connection refused"}},
		{SignInOutcome{Reason: "not stored", Notes: []string{"the token was not stored"}}, []string{"not stored", "the token was not stored"}},
		{SignInOutcome{Cancelled: true}, []string{"sign-in cancelled"}},
	} {
		m := shellWith(Options{}, 72, 18, nil)
		fa := withAccounts(m, tc.out)
		keys(m, typed("chat.example")...)
		finish(t, m, keys(m, "enter"))
		if !m.welcome || string(m.addr) != "chat.example" || !slices.Equal(m.welcomeSays, tc.want) || len(fa.connects) != 0 {
			t.Errorf("%+v: welcome %v, addr %q, says %q, connects %q", tc.out, m.welcome, string(m.addr), m.welcomeSays, fa.connects)
		}
	}
}

// signedOutShell is outShell with Home Lab signed out, the sidebar cursor
// on its heading, a draft in #general, and a failed post in its outbox.
func signedOutShell(t *testing.T, out SignInOutcome) (*Shell, *fakeAccounts) {
	t.Helper()
	m, _ := outShell(Options{}, 100, 24)
	fa := withAccounts(m, out)
	feed(m, outboxOf(denied(post(1, "rolling back now", client.Sending))))
	keys(m, typed("half typed")...)
	feed(m, serverMsg{1, client.StateChanged{State: client.SignedOut, Reason: "denied"}})
	m.servers[1].session = ended(t, "wss://home.example/")
	keys(m, "esc", "left")
	m.cursor, m.cursorHead = roomRef{srv: 1}, true
	return m, fa
}

// [UX-1], [V-UX-1]: Enter on a signed-out server's heading signs in; the
// draft and the outbox are as they were, whether it is cancelled, fails,
// or signs in.
func TestSignInKeepsDraftAndOutbox(t *testing.T) {
	for _, tc := range []struct {
		name   string
		out    SignInOutcome
		notice string
	}{
		{"cancelled", SignInOutcome{Cancelled: true}, "sign-in cancelled"},
		{"failed", SignInOutcome{Reason: "connection refused"}, "! connection refused"},
		{"signed in", SignInOutcome{User: ada()}, "signed in as Ada (@ada)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, fa := signedOutShell(t, tc.out)
			finish(t, m, keys(m, "enter"))
			if len(fa.runs) != 1 || fa.runs[0].addr != "wss://home.example/" {
				t.Fatalf("sign-ins %+v", fa.runs)
			}
			if m.notice == nil || m.notice.text.String() != tc.notice {
				t.Errorf("notice %+v", m.notice)
			}
			if m.cur != (roomRef{0, "general"}) || string(m.draft) != "half typed" {
				t.Errorf("draft %q", string(m.draft))
			}
			if len(m.servers[0].outbox) != 1 || m.servers[0].outbox[0].Key != 1 {
				t.Errorf("outbox %+v", m.servers[0].outbox)
			}
			signedIn := tc.out.User != nil
			if m.servers[1].signedOut == signedIn || (len(fa.started) == 1) != signedIn {
				t.Errorf("signed out %v, started %v", m.servers[1].signedOut, fa.started)
			}
		})
	}
}

// The new session takes over the outbox of the one that ended signed out
// (client.Session.Adopt): its rows stay, and nothing says they were lost.
func TestSignInReplacesSignedOutSession(t *testing.T) {
	m, fa := signedOutShell(t, SignInOutcome{User: ada()})
	old := m.servers[1].session
	m.servers[1].outbox = []client.OutboxEntry{denied(post(7, "from before", client.Sending))}
	var made *client.Session
	fa.server = func(addr string) Server {
		s, err := client.New(client.Config{Address: addr})
		if err != nil {
			t.Fatal(err)
		}
		made = s
		return Server{Address: addr, Session: s}
	}
	finish(t, m, keys(m, "enter"))
	if m.servers[1].session != made || made == old || len(m.servers[1].outbox) != 1 {
		t.Errorf("session replaced %v, outbox %+v", m.servers[1].session == made, m.servers[1].outbox)
	}
	if strings.Contains(m.notice.text.String(), "could not be kept") {
		t.Errorf("notice %q", m.notice.text)
	}
}

// B10 (slice M2.3d2): a sign-in from a signed-out row as another user
// than before drops the old user's queued messages, and a notice says how
// many; as the same user, they are kept (TestSignInReplacesSignedOutSession).
func TestSignInOtherUserDropsQueued(t *testing.T) {
	for _, tc := range []struct {
		name string
		out  SignInOutcome
		drop bool
	}{
		{"other user", SignInOutcome{User: ada()}, true},
		{"guest", SignInOutcome{User: &proto.User{UserID: "g1"}, Guest: true}, true},
		{"same user", SignInOutcome{User: &proto.User{UserID: "bob"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, fa := signedOutShell(t, tc.out)
			s := &m.servers[1]
			s.youID = "bob"
			var ks []uint64
			for _, text := range []string{"one", "two"} {
				k, err := s.session.Send(client.Post{RoomID: "general", Text: text})
				if err != nil {
					t.Fatal(err)
				}
				ks = append(ks, k)
			}
			s.outbox = []client.OutboxEntry{denied(post(ks[0], "one", client.Failed)), post(ks[1], "two", client.Queued)}
			var made *client.Session
			fa.server = func(addr string) Server {
				n, err := client.New(client.Config{Address: addr})
				if err != nil {
					t.Fatal(err)
				}
				made = n
				return Server{Address: addr, Session: n}
			}
			finish(t, m, keys(m, "enter"))
			if s.session != made {
				t.Fatal("the session was not replaced")
			}
			const note = "2 queued messages of @bob were dropped: signed in as another user"
			var got []string
			if p := m.panes[m.cur]; p != nil {
				for _, o := range p.own {
					got = append(got, o.text)
				}
			}
			for _, n := range m.pending {
				got = append(got, n.text)
			}
			if !tc.drop {
				if len(s.outbox) != 2 || slices.Contains(got, note) {
					t.Errorf("outbox %+v, notices %q", s.outbox, got)
				}
				if _, ok := made.DiscardSend(ks[0]); !ok {
					t.Error("the new session did not take the outbox over")
				}
				return
			}
			if len(s.outbox) != 0 || !slices.Contains(got, note) {
				t.Errorf("outbox %+v, notices %q", s.outbox, got)
			}
			if !strings.HasSuffix(m.notice.text.String(), " · 1 notice") {
				t.Errorf("status %q", m.notice.text)
			}
			// The new session has none of them.
			for _, k := range ks {
				if _, ok := made.DiscardSend(k); ok {
					t.Errorf("the new session took post %d over", k)
				}
			}
		})
	}
}

// B10: the notice of the dropped messages says how many of them may
// have been sent already (N4: written, with no usable answer), as the
// outbox rows do (found by the d2 fix PR's spec review).
func TestSignInOtherUserDropNoticeMayHaveBeenSent(t *testing.T) {
	maybe := func(e client.OutboxEntry) client.OutboxEntry { e.MayBePosted = true; return e }
	for _, tc := range []struct {
		name   string
		outbox []client.OutboxEntry
		note   string
	}{
		{"one", []client.OutboxEntry{maybe(post(1, "one", client.Failed))},
			"1 queued message of @bob was dropped: signed in as another user; it may have been sent"},
		{"some", []client.OutboxEntry{maybe(post(1, "one", client.Failed)), post(2, "two", client.Queued)},
			"2 queued messages of @bob were dropped: signed in as another user; 1 of them may have been sent"},
		{"all", []client.OutboxEntry{maybe(post(1, "one", client.Failed)), maybe(post(2, "two", client.Failed))},
			"2 queued messages of @bob were dropped: signed in as another user; they may have been sent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, fa := signedOutShell(t, SignInOutcome{User: ada()})
			s := &m.servers[1]
			s.youID = "bob"
			s.outbox = tc.outbox
			fa.server = func(addr string) Server {
				n, err := client.New(client.Config{Address: addr})
				if err != nil {
					t.Fatal(err)
				}
				return Server{Address: addr, Session: n}
			}
			finish(t, m, keys(m, "enter"))
			var got []string
			if p := m.panes[m.cur]; p != nil {
				for _, o := range p.own {
					got = append(got, o.text)
				}
			}
			for _, n := range m.pending {
				got = append(got, n.text)
			}
			if !slices.Contains(got, tc.note) {
				t.Errorf("notices %q, want %q", got, tc.note)
			}
		})
	}
}

// A sign-in whose session cannot be started (Connect gives a Problem)
// keeps the session that ended signed out, and so its outbox: R and x
// still act on the rows shown (found by the spec and code reviews).
func TestSignInConnectFailsKeepsOutbox(t *testing.T) {
	m, fa := signedOutShell(t, SignInOutcome{User: ada()})
	old := m.servers[1].session
	m.servers[1].outbox = []client.OutboxEntry{denied(post(7, "from before", client.Sending))}
	fa.server = func(addr string) Server {
		return Server{Address: addr, Problem: "the account file is newer"}
	}
	finish(t, m, keys(m, "enter"))
	s := m.servers[1]
	if s.session != old || !s.signedOut || len(s.outbox) != 1 {
		t.Errorf("session kept %v, signed out %v, outbox %+v", s.session == old, s.signedOut, s.outbox)
	}
	if len(fa.started) != 0 {
		t.Errorf("started %v", fa.started)
	}
	if sc := plainScreen(m); !strings.Contains(sc, "the account file is newer") {
		t.Errorf("the problem is not shown:\n%s", sc)
	}
}

// A new session is told the room in view afresh: connect forgets what
// the ended one was told (§4.3.5: a client recovers each room it shows).
func TestSignInWatchesAfresh(t *testing.T) {
	m, _ := signedOutShell(t, SignInOutcome{User: ada()})
	s := &m.servers[1]
	s.watching, s.keep, s.up = "general", 5, true
	m.connect(1, Server{Address: s.addr, Session: &client.Session{}})
	if s.watching != "" || s.keep != 0 || s.up {
		t.Errorf("watching %q, keep %d, up %v", s.watching, s.keep, s.up)
	}
}

// A sign-in that could not get the terminal says why.
func TestSignInExecError(t *testing.T) {
	m, _ := signedOutShell(t, SignInOutcome{})
	feed(m, signInDone{i: 1, addr: "wss://home.example/", err: errors.New("no terminal")})
	if m.notice == nil || m.notice.text.String() != "! no terminal" {
		t.Errorf("notice %+v", m.notice)
	}
}

// N118: a guest without a token is not named: the session that follows
// the sign-in signs in as another new guest.
func TestN118_UIGuestNotNamed(t *testing.T) {
	m, _ := signedOutShell(t, SignInOutcome{User: &proto.User{UserID: "guest_1"}, Guest: true})
	finish(t, m, keys(m, "enter"))
	if m.notice == nil || m.notice.text.String() != "signed in as a guest" {
		t.Errorf("notice %+v", m.notice)
	}
}

// With no room at all, Enter in the empty input signs in to the first
// signed-out server, as the pane says; with text it does not.
func TestSignInFromEmptyPane(t *testing.T) {
	m := shellWith(Options{}, 80, 20, []Server{{Address: "wss://a.example/", Problem: "refused"}, {Address: "wss://b.example/"}, {Address: "wss://c.example/"}})
	fa := withAccounts(m, SignInOutcome{Cancelled: true})
	if s := plainScreen(m); !strings.Contains(s, "b.example is signed out") || strings.Count(s, "Enter to sign in") != 1 {
		t.Errorf("pane:\n%s", s)
	}
	finish(t, m, keys(m, "enter"))
	if len(fa.runs) != 1 || fa.runs[0].addr != "wss://b.example/" {
		t.Fatalf("sign-ins %+v", fa.runs)
	}
	keys(m, "x", "backspace", " ")
	if cmd := keys(m, "enter"); cmd != nil || len(fa.runs) != 1 {
		t.Errorf("Enter with a space signed in: %d", len(fa.runs))
	}
}

// The empty pane holds no blank line for a signed-out server that Enter
// does not sign in to (found by the code review).
func TestSignInEmptyPaneNoBlankLine(t *testing.T) {
	m := shellWith(Options{}, 80, 20, []Server{{Address: "wss://b.example/"}, {Address: "wss://c.example/"}, {Address: "wss://d.example/"}})
	lines := m.noRoomLines(60, 20)
	var text []string
	for _, l := range lines {
		text = append(text, strings.TrimSpace(ansi.Strip(l.styled(true, false))))
	}
	got := strings.TrimSpace(strings.Join(text, "\n"))
	want := "b.example is signed out\nEnter to sign in\nc.example is signed out\nd.example is signed out"
	if got != want {
		t.Errorf("pane:\n%s\nwant:\n%s", got, want)
	}
}

// A signed-out row offers Enter only where Enter signs in: with the
// sidebar cursor on its heading; in the input, Enter sends the draft, and
// the row says only that it is signed out (found by the code review).
func TestSignInHintOnlyWhereEnterWorks(t *testing.T) {
	m, _ := signedOutShell(t, SignInOutcome{Cancelled: true})
	if s := plainScreen(m); !strings.Contains(s, "signed out · Enter") {
		t.Errorf("cursor on the heading:\n%s", s)
	}
	keys(m, "k")
	if s := plainScreen(m); strings.Contains(s, "signed out · Enter") || !strings.Contains(s, "signed out") {
		t.Errorf("cursor on a room:\n%s", s)
	}
	m.stack = m.stack[:1] // back to the input
	if s := plainScreen(m); strings.Contains(s, "signed out · Enter") || !strings.Contains(s, "signed out") {
		t.Errorf("in the input:\n%s", s)
	}
}

// With no room at all, the sidebar offers Enter only while Enter in the
// input signs in: the input is open and empty. With a draft, or in
// selection mode, Enter does something else; the pane says the same
// (found by the M2.3d2 code review).
func TestSignInHintNoRoomOnlyWhereEnterWorks(t *testing.T) {
	m := shellWith(Options{}, 100, 20, []Server{{Address: "wss://a.example/", Session: &client.Session{}}, {Address: "wss://b.example/"}})
	withAccounts(m, SignInOutcome{Cancelled: true})
	if s := plainScreen(m); !strings.Contains(s, "signed out · Enter") {
		t.Fatalf("empty input:\n%s", s)
	}
	keys(m, typed("hello")...)
	if s := plainScreen(m); strings.Contains(s, "Enter") || !strings.Contains(s, "signed out") {
		t.Errorf("with a draft:\n%s", s)
	}
	m.draft = nil
	keys(m, "esc") // selection mode: Enter there does not sign in
	if s := plainScreen(m); strings.Contains(s, "signed out · Enter") || strings.Contains(s, "Enter to sign in") {
		t.Errorf("in selection mode:\n%s", s)
	}
}

// Enter on a heading that is not signed out still says what s does.
func TestSignInOnlyOnSignedOutHeading(t *testing.T) {
	m, fa := signedOutShell(t, SignInOutcome{})
	m.cursor = roomRef{srv: 0}
	keys(m, "enter")
	if len(fa.runs) != 0 || m.notice == nil || m.notice.text.String() != "s sets your status here" {
		t.Errorf("runs %d, notice %+v", len(fa.runs), m.notice)
	}
}

// docs/DESIGN.md §9.1: who signed in is server text, drawn through
// sanitize (M2.3d1's review).
func TestSignInSanitizesUser(t *testing.T) {
	signIn := func(out SignInOutcome) *Shell {
		m := shellWith(Options{}, 72, 18, nil)
		withAccounts(m, out)
		keys(m, typed("chat.example")...)
		finish(t, m, keys(m, "enter"))
		return m
	}
	plain := signIn(SignInOutcome{User: &proto.User{UserID: "evil", Name: proto.Some("Eve")}, Notes: []string{"note"}})
	m := signIn(SignInOutcome{User: &proto.User{UserID: "ev\x1b[2Jil", Name: proto.Some("Eve\x1b]0;pwned\x07\u202e")},
		Notes: []string{"note\x1b[31m"}})
	if got := m.notice.text.String(); strings.ContainsAny(got, "\x1b\x07\u202e") {
		t.Errorf("notice %q", got)
	}
	controlFree(t, "signed in", screen(m), styles(screen(plain)))
}

// hostile is server text (or a paste) that tries to reach the terminal:
// CSI, OSC, DCS, an SGR the view never draws, 8-bit CSI as a character
// and as a lone byte, C0, DEL, C1, and bidi overrides and isolates.
const hostile = "\x1b[2J\x1b]0;pwned\x07\x1bP+q\x1b\\" + hostileSGR + "\u009b6n\x9b6n\x08\x7f\u0085\u202e\u2066"

// hostileSGR is styling the view never uses itself, so it is the server's
// if it reaches the screen.
const hostileSGR = "\x1b[1;38;5;199m"

// viewSGR matches an SGR sequence.
var viewSGR = regexp.MustCompile(`\x1b\[[0-9;:]*m`)

// styles returns the SGR sequences in the rendered view s: rendered from
// plain text, they are the ones the view draws its own styles with.
func styles(s string) map[string]bool {
	set := map[string]bool{}
	for _, sgr := range viewSGR.FindAllString(s, -1) {
		set[sgr] = true
	}
	return set
}

// controlFree fails when the rendered view s holds an SGR sequence that
// is not one of own (the view's styles), an ESC, a C0 control other than
// newline, DEL, a C1 control, a bidi control, or invalid UTF-8: what
// sanitize removes from a line (docs/DESIGN.md §9.1). A tab fails too:
// sanitize keeps it only in a block, which the sign-in never draws.
// It checks the raw view, before any ansi.Strip, which would hide a
// hostile sequence among the view's own.
func controlFree(t *testing.T, where, s string, own map[string]bool) {
	t.Helper()
	if strings.Contains(s, hostileSGR) {
		t.Errorf("%s: the server's SGR reached the screen", where)
	}
	for _, sgr := range viewSGR.FindAllString(s, -1) {
		if !own[sgr] {
			t.Errorf("%s: %q on screen, which the view does not draw", where, sgr)
			return
		}
	}
	rest := []rune(viewSGR.ReplaceAllString(s, ""))
	if !utf8.ValidString(s) {
		t.Errorf("%s: invalid UTF-8 on screen", where)
	}
	for i, r := range rest {
		bidi := (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) ||
			r == 0x200e || r == 0x200f || r == 0x061c
		if r != '\n' && (r < 0x20 || (r >= 0x7f && r <= 0x9f) || bidi) {
			t.Errorf("%s: %U on screen, at %q", where, r, string(rest[max(0, i-20):min(len(rest), i+20)]))
			return
		}
	}
}

// C19 (M2.3d2's validator trial): the reason, the notices and who signed
// in reach the screen only through sanitize, from the welcome screen and
// from a signed-out heading, and so does an address typed or pasted in
// the field, and a listed server's address in the status bar's N79
// question. Each case runs once with plain text, for the view's own
// styles and the text it must show, and once with hostile text.
func TestSignInSanitizesServerText(t *testing.T) {
	failed := func(h string) SignInOutcome {
		return SignInOutcome{Reason: "WHY" + h + "/W", Notes: []string{"NOTE" + h + "/N"}}
	}
	eve := func(h string) SignInOutcome {
		return SignInOutcome{User: &proto.User{UserID: "eve" + h + "/e", Name: proto.Some("EVE" + h + "/E")},
			Notes: []string{"NOTE" + h + "/N"}}
	}
	for _, tc := range []struct {
		name string
		run  func(t *testing.T, h string) *Shell
		want []string // visible on screen, so the path was drawn; each ends past where hostile goes
	}{
		{"welcome fails", func(t *testing.T, h string) *Shell {
			m := shellWith(Options{}, 72, 18, nil)
			withAccounts(m, failed(h))
			keys(m, typed("chat.example")...)
			finish(t, m, keys(m, "enter"))
			return m
		}, []string{"WHY", "/W", "NOTE", "/N"}},
		{"welcome signs in", func(t *testing.T, h string) *Shell {
			// The notes wait for a room (the status bar counts them);
			// "heading signs in" draws them.
			m := shellWith(Options{}, 72, 18, nil)
			withAccounts(m, eve(h))
			keys(m, typed("chat.example")...)
			finish(t, m, keys(m, "enter"))
			return m
		}, []string{"signed in as EVE", "/E (@eve", "/e)"}},
		{"heading fails", func(t *testing.T, h string) *Shell {
			m, _ := signedOutShell(t, failed(h))
			finish(t, m, keys(m, "enter"))
			return m
		}, []string{"WHY", "/W", "NOTE", "/N"}},
		{"heading signs in", func(t *testing.T, h string) *Shell {
			m, _ := signedOutShell(t, eve(h))
			finish(t, m, keys(m, "enter"))
			return m
		}, []string{"signed in as EVE", "/E (@eve", "/e)", "NOTE", "/N"}},
		{"signs in without a name", func(t *testing.T, h string) *Shell {
			// Who signed in is then the user ID.
			m, _ := signedOutShell(t, SignInOutcome{User: &proto.User{UserID: "eve" + h + "END"}})
			finish(t, m, keys(m, "enter"))
			return m
		}, []string{"signed in as eve", "END"}},
		{"pasted address", func(t *testing.T, h string) *Shell {
			// With hostile, the field is not an address; that line's
			// style is one the plain screen draws too.
			m := shellWith(Options{}, 72, 18, nil)
			feed(m, tea.PasteMsg{Content: "chat" + h + ".example"})
			return m
		}, []string{"Address › chat", ".example"}},
		{"typed address", func(t *testing.T, h string) *Shell {
			m := shellWith(Options{}, 72, 18, nil)
			feed(m, tea.KeyPressMsg{Code: 'x', Text: "chat" + h + "END"})
			return m
		}, []string{"Address › chat", "END"}},
		{"typed address asks", func(t *testing.T, h string) *Shell {
			// Normalize escapes a bidi control, and refuses the rest of
			// hostile; the field shows what was typed, sanitized.
			bidi := ""
			if h != "" {
				bidi = "\u202e\u2066"
			}
			m := shellWith(Options{}, 120, 18, nil)
			withAccounts(m, SignInOutcome{Cancelled: true})
			feed(m, tea.PasteMsg{Content: "ws://chat.example/" + bidi + "ab"})
			keys(m, "enter")
			if !m.asking() {
				t.Fatal("did not ask")
			}
			return m
		}, []string{"Address › ws://chat.example/ab", "insecure connection to ws://chat.example/"}},
		{"listed address asks", func(t *testing.T, h string) *Shell {
			// An address from servers.toml reaches the question as it is.
			m := shellWith(Options{}, 160, 18, []Server{{Address: "ws://chat.example/" + h + "END", Ask: true}})
			withAccounts(m, SignInOutcome{})
			m.nextAsk()
			if !m.asking() {
				t.Fatal("did not ask")
			}
			return m
		}, []string{"insecure connection to ws://chat.example/", "END: connect?"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plain := screen(tc.run(t, ""))
			for _, w := range tc.want {
				if !strings.Contains(ansi.Strip(plain), w) {
					t.Errorf("%q not on screen:\n%s", w, ansi.Strip(plain))
				}
			}
			s := screen(tc.run(t, hostile))
			controlFree(t, tc.name, s, styles(plain))
			for _, w := range tc.want {
				if !strings.Contains(ansi.Strip(s), w) {
					t.Errorf("hostile: %q not on screen:\n%s", w, ansi.Strip(s))
				}
			}
		})
	}
}

// settled lets m's open question take keys now: its first 500 ms are
// over (B8).
func settled(m *Shell) *Shell {
	if m.confirm != nil {
		m.confirm.opened = time.Time{}
	}
	return m
}

// N79: before a sign-in to a ws:// address of another machine typed on
// the welcome screen, the status bar asks; a yes signs in with insecure,
// a no says why under the field.
func TestN79_UIAsksBeforeSignIn(t *testing.T) {
	m := shellWith(Options{}, 72, 18, nil)
	fa := withAccounts(m, SignInOutcome{Cancelled: true})
	keys(m, typed("ws://chat.example/ws")...)
	keys(m, "enter")
	if !m.asking() || len(fa.runs) != 0 {
		t.Fatalf("asking %v, runs %d", m.asking(), len(fa.runs))
	}
	if bar := ansi.Strip(m.status(72).styled(false, true)); !strings.Contains(bar, "insecure connection to ws://chat.example/ws") {
		t.Errorf("bar %q", bar)
	}
	keys(settled(m), "n")
	if len(fa.runs) != 0 || len(m.welcomeSays) != 1 || !strings.Contains(m.welcomeSays[0], "not connected") {
		t.Errorf("no: runs %d, says %q", len(fa.runs), m.welcomeSays)
	}
	keys(m, "enter")
	finish(t, m, keys(settled(m), "y"))
	if len(fa.runs) != 1 || !fa.runs[0].insecure {
		t.Errorf("yes: %+v", fa.runs)
	}
	// A ws:// address of this machine asks nothing.
	m = shellWith(Options{}, 72, 18, nil)
	fa = withAccounts(m, SignInOutcome{Cancelled: true})
	keys(m, typed("ws://localhost:8080/ws")...)
	finish(t, m, keys(m, "enter"))
	if len(fa.runs) != 1 || fa.runs[0].insecure {
		t.Errorf("loopback: %+v", fa.runs)
	}
}

// N79: a paste on the welcome screen while the question is open is left
// out, as the status bar says: the address on screen stays the one a yes
// signs in to (found by the M2.3d2 code and spec reviews).
func TestN79_UIPasteWhileAskingLeavesAddress(t *testing.T) {
	m := shellWith(Options{}, 72, 18, nil)
	fa := withAccounts(m, SignInOutcome{Cancelled: true})
	keys(m, typed("ws://a.lan/ws")...)
	keys(m, "enter")
	if !m.asking() {
		t.Fatal("no question")
	}
	feed(m, tea.PasteMsg{Content: "x"})
	if got := string(m.addr); got != "ws://a.lan/ws" {
		t.Errorf("address %q after a paste while asking", got)
	}
	if m.notice == nil || !strings.Contains(m.notice.text.String(), "left out") {
		t.Errorf("notice %v", m.notice)
	}
	finish(t, m, keys(settled(m), "y"))
	if len(fa.runs) != 1 || fa.runs[0].addr != "ws://a.lan/ws" {
		t.Errorf("sign-ins %+v", fa.runs)
	}
}

// N79: at the start, each listed ws:// server of another machine with an
// account is asked about in the status bar, one at a time, in order; a
// yes connects it, a no leaves it not connected.
func TestN79_UIAsksAtStart(t *testing.T) {
	m := shellWith(Options{}, 100, 20, []Server{{Address: "ws://a.example/", Ask: true},
		{Address: "wss://b.example/", Session: &client.Session{}}, {Address: "ws://c.example/", Ask: true}})
	fa := withAccounts(m, SignInOutcome{})
	m.Init()
	bar := func() string { return ansi.Strip(m.status(100).styled(false, true)) }
	if !m.asking() || !strings.Contains(bar(), "ws://a.example/") {
		t.Fatalf("first question: %q", bar())
	}
	if s := plainScreen(m); !strings.Contains(s, "not connected") {
		t.Errorf("sidebar while asking:\n%s", s)
	}
	keys(settled(m), "n")
	if m.servers[0].problem != insecureNo || m.servers[0].askInsecure {
		t.Errorf("no: %+v", m.servers[0])
	}
	if !m.asking() || !strings.Contains(bar(), "ws://c.example/") {
		t.Fatalf("second question: %q", bar())
	}
	keys(settled(m), "y")
	if m.asking() || !slices.Equal(fa.connects, []string{"ws://c.example/+insecure"}) || !slices.Equal(fa.started, []int{2}) {
		t.Errorf("yes: asking %v, connects %q, started %v", m.asking(), fa.connects, fa.started)
	}
	if m.servers[2].session == nil || m.servers[2].askInsecure {
		t.Errorf("connected: %+v", m.servers[2])
	}
}

// N79: a yes holds for the run. A server said yes to at the start that
// ends signed out signs in again without the question (found by the
// code review).
func TestN79_UIYesHoldsForRun(t *testing.T) {
	m := shellWith(Options{}, 100, 20, []Server{{Address: "ws://a.example/", Ask: true}})
	fa := withAccounts(m, SignInOutcome{Cancelled: true})
	m.Init()
	keys(settled(m), "y")
	m.servers[0].session, m.servers[0].signedOut = ended(t, "wss://a.example/"), true
	m.welcome = false
	cmd := m.signIn(0, "ws://a.example/")
	if m.asking() {
		t.Fatal("asked again after a yes")
	}
	finish(t, m, cmd)
	if len(fa.runs) != 1 || !fa.runs[0].insecure {
		t.Errorf("sign-ins %+v", fa.runs)
	}
}

// N79: a no is not remembered: the question is asked again at the next
// Enter or sign-in, so what a no says makes no claim about the rest of the
// run (S4, decided 2026-12-09).
func TestN79_UINoAsksAgain(t *testing.T) {
	const why = "insecure connection (ws:// to another machine)"
	m := shellWith(Options{}, 72, 18, nil)
	fa := withAccounts(m, SignInOutcome{Cancelled: true})
	keys(m, typed("ws://chat.example/ws")...)
	keys(m, "enter")
	keys(settled(m), "n")
	if !slices.Equal(m.welcomeSays, []string{"not connected: " + why}) {
		t.Errorf("welcome no says %q", m.welcomeSays)
	}
	keys(m, "enter")
	if !m.asking() || len(fa.runs) != 0 {
		t.Errorf("Enter after a no: asking %v, runs %d", m.asking(), len(fa.runs))
	}

	m = shellWith(Options{}, 100, 20, []Server{{Address: "ws://a.example/", Ask: true}})
	withAccounts(m, SignInOutcome{Cancelled: true})
	m.Init()
	keys(settled(m), "n")
	if m.servers[0].problem != why {
		t.Errorf("start no: problem %q", m.servers[0].problem)
	}
	if s := plainScreen(m); strings.Contains(s, "in this run") {
		t.Errorf("screen after a no:\n%s", s)
	}
	m.signIn(0, "ws://a.example/")
	if !m.asking() {
		t.Error("a sign-in after a no did not ask")
	}
}

// N79: the question waits while another one is open, such as Ctrl+C's.
func TestN79_UIAskWaitsForOtherQuestion(t *testing.T) {
	m := shellWith(Options{}, 100, 20, []Server{{Address: "wss://b.example/", Session: &client.Session{}}})
	withAccounts(m, SignInOutcome{})
	feed(m, outboxOf(post(1, "x", client.Queued)))
	keys(m, "ctrl+c")
	if !m.asking() || !m.confirm.quit {
		t.Fatal("no quit question")
	}
	m.addServer(Server{Address: "ws://a.example/", Ask: true})
	m.nextAsk()
	if !m.confirm.quit {
		t.Fatal("the N79 question replaced the quit question")
	}
	keys(m, "n")
	if !m.asking() || m.confirm.quit {
		t.Error("the N79 question did not follow")
	}
}

// The new screen states of slice M2.3d2 (UX-4).
func TestSignInGolden(t *testing.T) {
	for _, tc := range []struct {
		name    string
		w, h    int
		servers []Server
		out     *SignInOutcome
		keys    []string
		init    bool
	}{
		{"welcome-failed", 72, 18, nil, &SignInOutcome{Reason: "not stored: the stored account of @bob was kept",
			Notes: []string{"login: the token of @ada was not stored; if it was the only way back into that account, that account cannot be signed in to again"}},
			typed("chat.example"), false},
		{"welcome-cancelled", 72, 18, nil, &SignInOutcome{Cancelled: true}, typed("chat.example"), false},
		{"welcome-insecure", 72, 18, nil, nil, append(typed("ws://chat.example/ws"), "enter"), false},
		{"welcome-insecure-phone", 40, 18, nil, nil, append(typed("ws://chat.example/ws"), "enter"), false},
		{"signed-in", 72, 12, nil, &SignInOutcome{User: ada(), Notes: []string{"a", "b"}}, typed("chat.example"), false},
		{"signed-out-pane", 72, 12, oneServer(), nil, nil, false},
		{"start-question", 100, 12, []Server{{Address: "ws://192.168.1.10:8080/ws", Ask: true}}, nil, nil, true},
		{"start-question-phone", 40, 12, []Server{{Address: "ws://192.168.1.10:8080/ws", Ask: true}}, nil, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := shellWith(Options{}, tc.w, tc.h, tc.servers)
			out := SignInOutcome{}
			if tc.out != nil {
				out = *tc.out
			}
			withAccounts(m, out)
			if tc.init {
				m.Init()
			}
			keys(m, tc.keys...)
			if tc.out != nil {
				finish(t, m, keys(m, "enter"))
			}
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// B8 (slice M2.3d2): the N79 question ignores keys for its first 500 ms,
// so a key typed before it showed does not answer it; also the next
// question, opened right after an answer.
func TestN79_UIQuestionIgnoresEarlyKeys(t *testing.T) {
	at := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	m := shellWith(Options{}, 100, 20, []Server{{Address: "ws://a.example/", Ask: true},
		{Address: "ws://c.example/", Ask: true}})
	m.now = func() time.Time { return at }
	fa := withAccounts(m, SignInOutcome{})
	m.Init()
	bar := func() string { return ansi.Strip(m.status(100).styled(false, true)) }
	keys(m, "y")
	at = at.Add(499 * time.Millisecond)
	keys(m, "n")
	if !m.asking() || !strings.Contains(bar(), "ws://a.example/") || len(fa.connects) != 0 {
		t.Fatalf("answered in the first 500 ms: %q, connects %q", bar(), fa.connects)
	}
	at = at.Add(time.Millisecond)
	keys(m, "y")
	if !m.asking() || !strings.Contains(bar(), "ws://c.example/") {
		t.Fatalf("second question: %q", bar())
	}
	keys(m, "n")
	if !m.asking() || !strings.Contains(bar(), "ws://c.example/") {
		t.Fatalf("the next question answered at once: %q", bar())
	}
	at = at.Add(500 * time.Millisecond)
	keys(m, "n")
	if m.asking() || !slices.Equal(fa.connects, []string{"ws://a.example/+insecure"}) || m.servers[1].problem != insecureNo {
		t.Errorf("answers: asking %v, connects %q, %+v", m.asking(), fa.connects, m.servers[1])
	}
	// Before a sign-in, too.
	m = shellWith(Options{}, 72, 18, nil)
	m.now = func() time.Time { return at }
	fa = withAccounts(m, SignInOutcome{Cancelled: true})
	keys(m, typed("ws://chat.example/ws")...)
	keys(m, "enter", "y")
	if !m.asking() || len(fa.runs) != 0 {
		t.Fatalf("sign-in question answered at once: asking %v, runs %d", m.asking(), len(fa.runs))
	}
}

// Ctrl+C is not an answer: it quits at once, also in the question's first
// 500 ms (B8, DESIGN §8.2; found by the M2.3d2 code and spec reviews).
func TestN79_UIQuestionCtrlCQuitsWhileSettling(t *testing.T) {
	at := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	m := shellWith(Options{}, 100, 20, []Server{{Address: "ws://a.example/", Ask: true}})
	m.now = func() time.Time { return at }
	withAccounts(m, SignInOutcome{})
	m.Init()
	if !m.asking() {
		t.Fatal("no question at start")
	}
	// confirmKey's own command: Update's batch also holds a cursor tick.
	if !quits(m.confirmKey(key("ctrl+c"), "ctrl+c")) {
		t.Error("Ctrl+C in the first 500 ms does not quit")
	}
}

// The note that says why a server's state is not saved (Server.Note)
// reaches the user however the server connects in the run: after a yes
// to the N79 question, after a sign-in from its signed-out row, and once
// only after a sign-in from the welcome screen (found by the M2.3d2 code
// review).
func TestSignInConnectKeepsStateNote(t *testing.T) {
	const note = "another apron-tui runs for this server; this one saves no state"
	withNote := func(fa *fakeAccounts) {
		fa.server = func(addr string) Server {
			return Server{Address: addr, Session: &client.Session{}, Note: note}
		}
	}
	count := func(m *Shell) int {
		n := 0
		for _, p := range m.panes {
			for _, o := range p.own {
				if o.text == note {
					n++
				}
			}
		}
		for _, p := range m.pending {
			if p.text == note {
				n++
			}
		}
		return n
	}
	t.Run("N79 yes", func(t *testing.T) {
		m := shellWith(Options{}, 100, 20, []Server{{Address: "ws://a.example/", Ask: true}})
		withNote(withAccounts(m, SignInOutcome{}))
		m.Init()
		keys(settled(m), "y")
		if n := count(m); n != 1 {
			t.Errorf("the note is shown %d times, want 1", n)
		}
	})
	t.Run("signed-out row", func(t *testing.T) {
		m, fa := signedOutShell(t, SignInOutcome{User: ada()})
		withNote(fa)
		finish(t, m, keys(m, "enter"))
		if n := count(m); n != 1 {
			t.Errorf("the note is shown %d times, want 1", n)
		}
	})
	t.Run("welcome", func(t *testing.T) {
		m := shellWith(Options{}, 72, 18, nil)
		withNote(withAccounts(m, SignInOutcome{User: ada()}))
		keys(m, typed("chat.example")...)
		finish(t, m, keys(m, "enter"))
		if n := count(m); n != 1 {
			t.Errorf("the note is shown %d times, want 1", n)
		}
	})
	// A state that cannot be opened is not cached (uiAccounts.open), so
	// each sign-in brings the note again: it is shown once (found by the
	// d2 fix PR's code review).
	t.Run("signed in again", func(t *testing.T) {
		m, _ := outShell(Options{}, 100, 20)
		for range 2 {
			m.servers[0].session = nil
			m.connect(0, Server{Address: m.servers[0].addr, Note: note})
			m.placePending()
		}
		if n := count(m); n != 1 {
			t.Errorf("the note is shown %d times, want 1", n)
		}
	})
}

// B10 with DESIGN §5.7 (N84): a sign-in from a signed-out row as another
// user also drops what the UI holds of the old one, as a reconnect as
// another user does: its panes (sent rows included) and its rooms' ready
// and read state. The new session's first SignedIn names no previous
// user, so this cannot wait for it (found by the M2.3d2 spec review).
func TestSignInOtherUserDropsPanes(t *testing.T) {
	for _, tc := range []struct {
		name string
		out  SignInOutcome
		drop bool
	}{
		{"other user", SignInOutcome{User: ada()}, true},
		{"guest", SignInOutcome{User: &proto.User{UserID: "g1"}, Guest: true}, true},
		{"same user", SignInOutcome{User: &proto.User{UserID: "bob"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, fa := signedOutShell(t, tc.out)
			fa.server = func(addr string) Server {
				n, err := client.New(client.Config{Address: addr})
				if err != nil {
					t.Fatal(err)
				}
				return Server{Address: addr, Session: n}
			}
			s := &m.servers[1]
			s.youID = "bob"
			ref := roomRef{1, "bobs"}
			s.addRoom(newRoom(client.Room{ID: ref.id, Title: "bob's room"}))
			p := m.paneOf(ref)
			p.sent = append(p.sent, sentNote{})
			r := s.rooms[ref.id]
			r.ready, r.read.known = true, true
			finish(t, m, keys(m, "enter"))
			_, kept := m.panes[ref]
			if kept == tc.drop || r.ready == tc.drop || r.read.known == tc.drop {
				t.Errorf("pane kept %v, ready %v, read known %v; want dropped %v", kept, r.ready, r.read.known, tc.drop)
			}
		})
	}
}
