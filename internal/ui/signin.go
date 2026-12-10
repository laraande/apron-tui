package ui

import (
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// Slice M2.3d2, the sign-in from inside the UI (docs/DESIGN.md §7.1; PLAN
// row M2.3d, decided at its start with no mockup). Enter on the welcome
// screen, on a signed-out server's heading in the sidebar, or in the
// input of a pane with no room while a server is signed out, runs the
// sign-in on the plain terminal (tea.Exec) under a one-line header, and
// the UI comes back at once with the outcome: a `signed in` notice, the
// reason (under the welcome screen's field, the typed address kept, or in
// the status bar), or `sign-in cancelled`. The drafts and the outbox are
// the shell's and the sessions', which the sign-in does not touch.
//
// A successful sign-in starts a new session for the server (adding it, or
// in place of a signed-out one, whose outbox it takes over: its failed
// posts stay failed until R; as another user, B10, the old user's queued
// messages are dropped instead, and a notice says how many). The sign-in's own connection is a Bare
// one, never adopted (S-L3, N53).
//
// N79: a ws:// address of another machine asks first, in the status bar:
// before a sign-in to it, and at the start for each such server listed
// with an account, one at a time, on every run. A no leaves it `not
// connected` for this run.

// Accounts signs in and connects servers for the shell; cmd/apron-tui
// gives it, as it gives the sessions. (A pointer keeps Options
// comparable.)
type Accounts struct {
	// SignIn makes the sign-in to addr, a normalized address; insecure:
	// the user said yes to a ws:// address of another machine (N79).
	SignIn func(addr string, insecure bool) SignIn
	// Connect makes the Server of addr from its stored account, after a
	// sign-in or a yes to the N79 question: its session, not yet run,
	// and its saved state; or why it cannot connect.
	Connect func(addr string, insecure bool) Server
}

// SignIn is a sign-in that runs on the plain terminal while the UI is
// suspended (tea.Exec).
type SignIn interface {
	tea.ExecCommand
	// Outcome is how it ended, once Run returned.
	Outcome() SignInOutcome
}

// SignInOutcome is how a sign-in ended. Its strings are drawn through
// sanitize.
type SignInOutcome struct {
	// User is who signed in; nil when nobody did.
	User *proto.User
	// Cancelled: Ctrl+C, Ctrl+D, or Esc (docs/DESIGN.md §7.1).
	Cancelled bool
	// Reason is why it failed, when User is nil and it was not
	// cancelled.
	Reason string
	// Guest: User is a guest without a token, whom the session that
	// follows makes (N118, B12): User then has no user_id.
	Guest bool
	// Notes are what the user must not miss beside the outcome, such as
	// a token that is the only way back into the account (§3.2.1, N55).
	Notes []string
}

// signInDone: the sign-in to addr for server i (-1: from the welcome
// screen) ended; err is the terminal's, from tea.Exec.
type signInDone struct {
	i        int
	addr     string
	insecure bool
	out      SignInOutcome
	err      error
}

// insecureNo is why a server the user said no to is not connected (N79).
// A no is not remembered, unlike a yes: the next Enter or sign-in asks
// again, so it says nothing about the rest of the run (S4, decided
// 2026-12-09).
const insecureNo = "insecure connection (ws:// to another machine)"

// signIn runs the sign-in to addr for server i (-1: from the welcome
// screen), asking first about a ws:// address of another machine (N79).
func (m *Shell) signIn(i int, addr string) tea.Cmd {
	if m.signing {
		return nil
	}
	if !auth.IsInsecure(addr) {
		return m.runSignIn(i, addr, false)
	}
	if i >= 0 && m.servers[i].insecureYes {
		// N79: a yes holds for the run.
		return m.runSignIn(i, addr, true)
	}
	a := sanitize.Line(addr).String()
	m.ask(&confirmState{
		question: "insecure connection to " + a + ": sign in? y/N",
		short:    "insecure connection: sign in? y/N",
		settle:   true,
		yes: func() tea.Cmd {
			if i >= 0 {
				m.servers[i].insecureYes = true
			}
			return m.runSignIn(i, addr, true)
		},
		no: func() tea.Cmd {
			if i < 0 {
				m.welcomeSays = []string{"not connected: " + insecureNo}
				return nil
			}
			return m.say("not connected: "+insecureNo, stFaint)
		},
	})
	return nil
}

// runSignIn gives the terminal to the sign-in.
func (m *Shell) runSignIn(i int, addr string, insecure bool) tea.Cmd {
	a := m.opts.Accounts
	if a == nil || a.SignIn == nil || a.Connect == nil {
		why := "signing in from here is not available: run apron-tui login " + addr
		if i < 0 {
			m.welcomeSays = []string{why} // the welcome screen has no notices
			return nil
		}
		return m.sayErr(why)
	}
	c := a.SignIn(addr, insecure)
	m.signing = true
	m.welcomeSays = nil
	run := m.execSignIn
	if run == nil {
		run = tea.Exec
	}
	return run(c, func(err error) tea.Msg {
		return signInDone{i: i, addr: addr, insecure: insecure, out: c.Outcome(), err: err}
	})
}

// signedIn shows how the sign-in ended, and starts the server's session
// when it signed in.
func (m *Shell) signedIn(d signInDone) tea.Cmd {
	m.signing = false
	o := d.out
	if d.err != nil && o.User == nil && !o.Cancelled && o.Reason == "" {
		o.Reason = d.err.Error()
	}
	if o.User == nil {
		says := []string{"sign-in cancelled"}
		if !o.Cancelled {
			says[0] = o.Reason
			if says[0] == "" {
				says[0] = "the sign-in failed"
			}
		}
		if d.i < 0 {
			// Under the welcome screen's field, the address kept.
			m.welcomeSays = append(says, o.Notes...)
			return nil
		}
		for _, n := range o.Notes {
			m.pend(pendNote{srv: d.i, anyRoom: true, text: n})
		}
		if o.Cancelled {
			return m.say(says[0], stFaint)
		}
		return m.sayErr(says[0])
	}
	srv := m.opts.Accounts.Connect(d.addr, d.insecure)
	i := d.i
	if i < 0 {
		m.welcome, m.addr, m.welcomeSays = false, nil, nil
		// srv.Note is pended by connect, as for any server.
		i = m.addServer(Server{Address: d.addr, State: srv.State})
		m.servers[i].insecureYes = d.insecure
	}
	notes := o.Notes
	if dropped := m.dropOtherUsers(i, srv, o); dropped != "" {
		notes = append([]string{dropped}, notes...)
	}
	cmd := m.connect(i, srv)
	for _, n := range notes {
		m.pend(pendNote{srv: i, anyRoom: true, text: n})
	}
	text := "signed in as " + sanitize.Name(nameOf(*o.User), o.User.UserID).String() +
		" (@" + sanitize.Ident(o.User.UserID).String() + ")"
	if o.Guest {
		// N118, B12: no token was stored, so the session's guest is the
		// account: the sign-in made none, or the server gave its guest
		// no token (a guest with a token is stored as a token account,
		// and named above). The session's SignedIn names it.
		text = "signed in as a guest"
	}
	if n := len(notes); n > 0 {
		text += m.glyphs().sep + strconv.Itoa(n) + " notice"
		if n > 1 {
			text += "s"
		}
	}
	return tea.Batch(cmd, m.say(text, stPlain))
}

// dropOtherUsers is B10 (slice M2.3d2): a sign-in to server i, which
// ended signed out, as another user than before (a guest always is one)
// drops the old user's queued messages: the new session does not take
// the old one's outbox over. What the UI holds of the old user goes
// too. It returns the notice that says how many, "" for none. A session that cannot start keeps the old one, and its
// rows (connect).
func (m *Shell) dropOtherUsers(i int, srv Server, o SignInOutcome) string {
	s := &m.servers[i]
	if srv.Session == nil || s.session == nil || s.youID == "" || (!o.Guest && o.User.UserID == s.youID) {
		return ""
	}
	n, was, maybe := len(s.outbox), s.youID, 0
	for _, e := range s.outbox {
		if e.MayBePosted {
			maybe++
		}
	}
	s.session, s.outbox = nil, nil
	// DESIGN §5.7 (N84), as a reconnect as another user does: the new
	// session's first SignedIn names no previous user (it adopted
	// nothing), so the old user's panes, sent rows, and rooms' ready and
	// read state go now (found by the M2.3d2 spec review).
	m.dropPanes(i)
	s.forgetRecovered()
	// N4: a post written with no usable answer may have been sent; the
	// notice says so, as its row did (found by the d2 fix PR's spec
	// review).
	var text string
	switch n {
	case 0:
		return ""
	case 1:
		text = "1 queued message of @" + sanitize.Ident(was).String() + " was dropped: signed in as another user"
		if maybe > 0 {
			text += "; it may have been sent"
		}
		return text
	}
	text = strconv.Itoa(n) + " queued messages of @" + sanitize.Ident(was).String() + " were dropped: signed in as another user"
	switch {
	case maybe == n:
		text += "; they may have been sent"
	case maybe > 0:
		text += "; " + strconv.Itoa(maybe) + " of them may have been sent"
	}
	return text
}

// nameOf is u's display name, "" for none.
func nameOf(u proto.User) string {
	n, _ := u.Name.Get()
	return n
}

// addServer adds s after the others, and returns its index.
func (m *Shell) addServer(s Server) int {
	m.servers = append(m.servers, server{addr: s.Address, session: s.Session,
		signedOut: s.Session == nil && s.Problem == "" && !s.Ask, problem: s.Problem, saved: s.State,
		askInsecure: s.Ask})
	i := len(m.servers) - 1
	m.noteState(i, s.Note)
	if s.Ask {
		m.asks = append(m.asks, i)
	}
	return i
}

// noteState says note, why server i's state is not saved, unless it
// said the same before: a state that cannot be opened is not cached, so
// each sign-in brings the note again (found by the d2 fix PR's code
// review).
func (m *Shell) noteState(i int, note string) {
	if note == "" || note == m.servers[i].noted {
		return
	}
	m.servers[i].noted = note
	m.pend(pendNote{srv: i, text: note})
}

// connect puts srv's session in place for server i, which has none
// running, and starts it. The session takes over the outbox of the one
// that ended signed out before it (client.Session.Adopt).
func (m *Shell) connect(i int, srv Server) tea.Cmd {
	s := &m.servers[i]
	old := s.session
	if srv.Session == nil && srv.Problem != "" {
		m.pend(pendNote{srv: i, anyRoom: true, text: s.name().String() + " is not connected: " + srv.Problem})
	}
	// Why its state is not saved (openState), as addServer says it for a
	// server listed at the start (found by the M2.3d2 code review).
	m.noteState(i, srv.Note)
	if srv.Session == nil && old != nil {
		// No session to take the outbox over: keep the one that ended
		// signed out, so its rows stay where R and x act on them.
		return nil
	}
	s.session, s.problem, s.askInsecure = srv.Session, srv.Problem, false
	s.signedOut = srv.Session == nil && srv.Problem == ""
	s.state = client.Idle
	// The new session is told the room in view afresh (watchCurrent).
	s.watching, s.keep, s.up = "", 0, false
	if s.saved == nil {
		s.saved = srv.State
	}
	if srv.Session == nil {
		return nil
	}
	var cmd tea.Cmd
	if old != nil {
		if err := srv.Session.Adopt(old); err != nil {
			s.outbox = nil
			cmd = m.sayErr("the unsent messages of " + s.name().String() + " could not be kept")
		}
	}
	if m.start != nil {
		m.start(i, srv.Session)
	}
	return cmd
}

// nextAsk asks the N79 question for the next listed server that waits for
// it, once no other question is open: one at a time.
func (m *Shell) nextAsk() {
	if m.top() == modeConfirm || len(m.asks) == 0 {
		return
	}
	i := m.asks[0]
	m.asks = m.asks[1:]
	addr := m.servers[i].addr
	a := sanitize.Line(addr).String()
	m.ask(&confirmState{
		question: "insecure connection to " + a + ": connect? y/N",
		short:    "insecure connection: connect? y/N",
		settle:   true,
		yes: func() tea.Cmd {
			m.servers[i].insecureYes = true
			if a := m.opts.Accounts; a != nil && a.Connect != nil {
				return m.connect(i, a.Connect(addr, true))
			}
			return nil
		},
		no: func() tea.Cmd {
			s := &m.servers[i]
			s.askInsecure, s.problem = false, insecureNo
			m.pend(pendNote{srv: i, anyRoom: true, text: s.name().String() + " is not connected: " + insecureNo})
			return nil
		},
	})
}

// enterSignsIn reports whether Enter signs in to server i now from the
// input: it is open and empty, and i is signInTarget. Only then do the
// sidebar and the pane offer Enter (docs/DESIGN.md §7.1).
func (m *Shell) enterSignsIn(i int) bool {
	return m.top() == modeInput && len(m.draft) == 0 && m.signInTarget() == i
}

// signInTarget is the server Enter in the input signs in to: with no room
// at all, the first that is signed out; -1 for none.
func (m *Shell) signInTarget() int {
	if len(m.order) > 0 {
		return -1
	}
	for i, s := range m.servers {
		if s.signedOut {
			return i
		}
	}
	return -1
}
