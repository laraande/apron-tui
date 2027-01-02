package ui

import (
	"slices"
	"strconv"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/addr"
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
// posts stay failed until a retry; as another user, B10, the old user's queued
// messages are dropped instead, and a notice says how many). The sign-in's own connection is a Bare
// one, never adopted (S-L3, N53).
//
// N79: a ws:// address of another machine asks first, in the status bar:
// before a sign-in to it, and at the start for each such server listed
// with an account, one at a time, on every run. A no leaves it `not
// connected` for this run; /add-server asks again (slice M2.3f, B3, B10).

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

// signInDone: the sign-in to addr for server i (-1: a new address) ended;
// err is the terminal's, from tea.Exec. add is the /add-server line it
// ran for (slice M2.3f); nil: the welcome screen (i -1) or a signed-out
// row.
type signInDone struct {
	i        int
	addr     string
	insecure bool
	add      *addLine
	out      SignInOutcome
	err      error
}

// addLine is the /add-server line a sign-in or question runs for (slice
// M2.3f): as typed, and the room whose draft it is. Its outcome goes in
// the status bar, never under the welcome screen's field.
type addLine struct {
	text string
	at   roomRef
}

// fromWelcome reports whether a sign-in to server i (-1: a new address)
// is the welcome screen's.
func fromWelcome(i int, add *addLine) bool { return i < 0 && add == nil }

// insecureNo is why a server the user said no to is not connected (N79).
// A no is not remembered, unlike a yes: the next Enter or sign-in asks
// again, so it says nothing about the rest of the run (S4, decided
// 2026-12-09).
const insecureNo = "insecure connection (ws:// to another machine)"

// signIn runs the sign-in to addr for server i (-1: from the welcome
// screen), asking first about a ws:// address of another machine (N79).
func (m *Shell) signIn(i int, addr string) tea.Cmd { return m.signInFor(i, addr, nil) }

// signInFor runs the sign-in to address for server i (-1: a new address), for
// the /add-server line add (nil: the welcome screen or a signed-out row).
func (m *Shell) signInFor(i int, address string, add *addLine) tea.Cmd {
	if m.signing {
		return nil
	}
	if !addr.IsInsecure(address) {
		return m.runSignIn(i, address, false, add)
	}
	if (i >= 0 && m.servers[i].insecureYes) || (i < 0 && add != nil && m.insecureYes[address]) {
		// N79: a yes holds for the run (B4: also for a new address whose
		// sign-in failed or was cancelled).
		return m.runSignIn(i, address, true, add)
	}
	a := sanitize.Line(addr.Label(address)).String()
	m.ask(&confirmState{
		question: "insecure connection to " + a + ": sign in? y/N",
		short:    "insecure connection: sign in? y/N",
		settle:   true,
		yes: func() tea.Cmd {
			if i >= 0 {
				m.servers[i].insecureYes = true
			} else if add != nil {
				if m.insecureYes == nil {
					m.insecureYes = map[string]bool{}
				}
				m.insecureYes[address] = true
			}
			return m.runSignIn(i, address, true, add)
		},
		no: func() tea.Cmd {
			if fromWelcome(i, add) {
				m.welcomeSays = []string{"not connected: " + insecureNo}
				return nil
			}
			return m.say("not connected: "+insecureNo, stFaint)
		},
	})
	return nil
}

// runSignIn gives the terminal to the sign-in.
func (m *Shell) runSignIn(i int, addr string, insecure bool, add *addLine) tea.Cmd {
	a := m.opts.Accounts
	if a == nil || a.SignIn == nil || a.Connect == nil {
		why := noSignInHere(addr)
		if fromWelcome(i, add) {
			m.welcomeSays = []string{why} // under the field: the status bar says `no servers`
			return nil
		}
		return m.sayErr(why)
	}
	c := a.SignIn(addr, insecure)
	m.signing, m.signingFor = true, add
	m.welcomeSays = nil
	run := m.execSignIn
	if run == nil {
		run = tea.Exec
	}
	m.handOver()
	return run(c, func(err error) tea.Msg {
		return signInDone{i: i, addr: addr, insecure: insecure, add: add, out: c.Outcome(), err: err}
	})
}

// signedIn shows how the sign-in ended, and starts the server's session
// when it signed in.
func (m *Shell) signedIn(d signInDone) tea.Cmd {
	m.signing, m.signingFor = false, nil
	// B12: the return is input, but reads no room: that waits for the
	// next key, as for a room made current on its own (decision 4B).
	m.resumed()
	m.chosen = false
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
		if fromWelcome(d.i, d.add) {
			// Under the welcome screen's field, the address kept.
			m.welcomeSays = append(says, o.Notes...)
			return nil
		}
		// A listed server's notes, or (B7) an address not listed, which
		// has no rooms of its own: in the room in view, or held for one.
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
		if d.add == nil {
			m.welcome, m.addr, m.welcomeSays = false, nil, nil
		}
		// Last in the sidebar (B8). srv.Note is pended by connect, as for
		// any server.
		i = m.addServer(Server{Address: d.addr, State: srv.State, Files: srv.Files})
		m.servers[i].insecureYes = d.insecure
		if d.add != nil {
			// B8: the view moves to its first room when it comes, unless
			// the user moves first (followAdded).
			m.follow, m.following, m.followDue = i, true, false
		}
	}
	notes := o.Notes
	if dropped := m.dropOtherUsers(i, srv, o); dropped != "" {
		notes = append([]string{dropped}, notes...)
	}
	cmd := m.connect(i, srv)
	for _, n := range notes {
		m.pend(pendNote{srv: i, anyRoom: true, text: n})
	}
	if d.add != nil && srv.Session == nil && srv.Problem != "" {
		// B5, B6: signed in, but the server cannot start (the pane says
		// why, connect): a failure, as askConnect's yes that cannot
		// connect: the reason in the status bar and the line kept. Run
		// again, the line signs in to the listed server (B10). Found by
		// the M2.3f pr-ready code review.
		if m.follow == i {
			m.following = false
		}
		return tea.Batch(cmd, m.sayErr(srv.Problem))
	}
	if d.add != nil {
		m.addDone(d.add, i, o)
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
	m.dropUploads(i, s.session) // M4.2a4, B20
	m.takeFiles(i, "")          // M4.2b1, B12
	n, was, maybe := 0, s.youID, 0
	for _, e := range s.outbox {
		if isCleanup(e) {
			continue // M4.2a8, B10: not named
		}
		n++
		if e.MayBePosted {
			maybe++
		}
	}
	// The commands' notes go with their entries: a name write left
	// noted would keep nameWaits true (N142).
	s.session, s.outbox, s.cmds, s.agreed, s.due = nil, nil, nil, nil, nil
	s.saveBases, s.saveBodies, s.saveMoves, s.discarded, s.homes = nil, nil, nil, nil, nil // the new session's keys start again
	// What the shell said of them goes too: the new session's keys start
	// from 1 again.
	s.saidDropped = nil
	m.dropJoins(i, false) // the old user's waits, holds and listing go too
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
		signedOut: s.Session == nil && s.Problem == "" && !s.Ask, problem: s.Problem, saved: s.State, rlog: s.ReadLog,
		askInsecure: s.Ask, files: s.Files})
	i := len(m.servers) - 1
	m.noteState(i, s.Note)
	if s.Ask {
		m.asks = append(m.asks, i)
	}
	m.noteLabels()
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
		// signed out, so its rows wait for the next sign-in. They are out
		// of view until then (paneState drops the panes on SignedOut).
		return nil
	}
	m.dropViewPicture(i) // M3.12e1, B15: the session is replaced
	s.session, s.problem, s.askInsecure = srv.Session, srv.Problem, false
	if srv.Session != nil {
		m.setUploads(i, nil, nil) // M4.2a6, B4: the old session's writes ended with it
	}
	// What an adopted outbox holds, its first event shows; with none adopted
	// the keys start again.
	s.agreed = nil
	// No answer comes from the old session for the lines that wait for
	// its listing, nor is that listing the new one's (B5); nor for the
	// commands d or e ended (N145).
	m.dropJoins(i, false)
	s.signedOut = srv.Session == nil && srv.Problem == ""
	s.state, s.conn = client.Idle, connWords{}
	// The new session is told the room in view afresh (watchCurrent).
	s.watching, s.keep, s.up = "", 0, false
	s.membersNamed = ""
	if s.saved == nil {
		s.saved = srv.State
	}
	if s.rlog == nil {
		s.rlog = srv.ReadLog
	}
	if srv.Files != "" {
		s.files = srv.Files
	}
	if srv.Session == nil {
		return nil
	}
	// N102: a new session says only what differs from nothing silenced and
	// no status, so what the old one said goes now; its mutes are in once
	// it is Live.
	s.quiet, s.status, s.statusKnown, s.scopesKnown = client.Quiet{}, "", false, false
	// M3.1a B3: a new session sends only the marks it sets, and none
	// before it has a room, so the old marks go now, the same user's too (found by the second code review).
	for _, r := range s.rooms {
		r.changed = false
	}
	// The new session goes on from the rooms shown, as one session does
	// across a reconnect: its RoomList or RoomMarks says what changes of
	// them, such as none left at a sign-out before its listing.
	srv.Session.SeedRooms(s.roomList())
	var cmd tea.Cmd
	if old != nil {
		if err := srv.Session.Adopt(old); err != nil {
			s.outbox, s.cmds = nil, nil                                                            // the notes go with their entries (N142)
			s.saveBases, s.saveBodies, s.saveMoves, s.discarded, s.homes = nil, nil, nil, nil, nil // and the saves' bases with theirs
			s.saidDropped = nil                                                                    // what the shell said of them, as dropOtherUsers
			m.dropUploads(i, old)                                                                  // M4.2a4, B20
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
	m.askConnect(i, nil)
}

// askConnect asks the N79 question for listed server i, which has an
// account: a yes connects it with that account, no sign-in. add is the
// /add-server line that asks it again (B3, B10); nil: the start's.
func (m *Shell) askConnect(i int, add *addLine) {
	address := m.servers[i].addr
	a := sanitize.Line(addr.Label(address)).String()
	m.ask(&confirmState{
		question: "insecure connection to " + a + ": connect? y/N",
		short:    "insecure connection: connect? y/N",
		settle:   true,
		yes: func() tea.Cmd {
			a := m.opts.Accounts
			if a == nil || a.Connect == nil {
				// B5: nothing connected, the line kept; B6: the
				// /add-server line says why, as runSignIn does (found by
				// the M2.3f code and spec reviews).
				if add != nil {
					return m.sayErr(noSignInHere(address))
				}
				return nil
			}
			srv := a.Connect(address, true)
			m.servers[i].insecureYes = true
			cmd := m.connect(i, srv)
			if add == nil {
				return cmd
			}
			if srv.Session == nil && srv.Problem == "" {
				// No stored account any more: the server is signed out,
				// so its sign-in runs, as B3 says for a signed-out server,
				// with this yes (found by the M2.3f code review).
				return tea.Batch(cmd, m.runSignIn(i, address, true, add))
			}
			if srv.Session == nil {
				// B5, B6: not connected (the pane says why, connect): a
				// failure, the reason in the status bar and the line kept.
				return tea.Batch(cmd, m.sayErr(srv.Problem))
			}
			m.addDone(add, -1, SignInOutcome{}) // B5: a yes that connects is a success
			return cmd
		},
		no: func() tea.Cmd {
			s := &m.servers[i]
			if s.askInsecure {
				// The start's question, answered now.
				s.askInsecure, s.problem = false, insecureNo
				m.pend(pendNote{srv: i, anyRoom: true, text: s.name().String() + " is not connected: " + insecureNo})
			}
			if add != nil {
				// B3: as it was, the line kept (B5).
				return m.say("not connected: "+insecureNo, stFaint)
			}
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

// addUsage is what /add-server without one address says (B2).
const addUsage = "/add-server needs an address, for example /add-server chat.example"

// serverWith is the listed server whose address is addr, normalized
// (addr.Normalize), or -1.
func (m *Shell) serverWith(addr string) int {
	return slices.IndexFunc(m.servers, func(s server) bool { return s.addr == addr })
}

// addServerLine runs /add-server <address>, typed as text and split into
// f (slice M2.3f, B1–B3, B10). It is never sent to a server (B9, N116).
// A line break inside never reaches it: command refuses it (M3.1b1, B3).
func (m *Shell) addServerLine(text string, f []string) tea.Cmd {
	if len(f) != 2 {
		return m.say(addUsage, stWarn)
	}
	// As the welcome screen reads it (B2).
	addr, err := addr.Normalize(strings.TrimSpace(f[1]))
	if err != nil {
		return m.say("not an address: "+err.Error(), stWarn)
	}
	add := &addLine{text: text, at: m.draftAt}
	i := m.serverWith(addr)
	if i < 0 {
		// B4: a ws:// address of another machine asks first (signInFor).
		return m.signInFor(-1, addr, add)
	}
	s := &m.servers[i]
	switch {
	case s.signedOut:
		// B3: signed out, as Enter on its row; the new session takes
		// over the old one's outbox (connect).
		return m.signInFor(i, s.addr, add)
	case s.session != nil:
		// B3, B10: connecting, live, waiting to retry, or closed for
		// good before its first sign-in.
	case s.problem == insecureNo || s.askInsecure:
		// B3: an N79 no of this run, asked again; B10: its start-up
		// question, still in the queue, asked now and taken out of it.
		m.asks = slices.DeleteFunc(m.asks, func(j int) bool { return j == i })
		m.askConnect(i, add)
		return nil
	default:
		// B10: a stored account that cannot start (not connected: the
		// reason): its sign-in runs.
		return m.signInFor(i, s.addr, add)
	}
	m.addDone(add, -1, SignInOutcome{})
	if r, ok := m.firstRoom(i); ok {
		m.goTo(r)
	}
	return m.sayListed(s.title, s.addr)
}

// sayListed says that the server with this title and address is already
// listed: fitted to the bar each time it is drawn, and naming the server as
// it is now, whatever it changes later.
func (m *Shell) sayListed(title, addr string) tea.Cmd {
	s := server{title: title, addr: addr}
	cmd := m.say(s.listedNotice(sanitize.MaxLineWidth).String(), stPlain)
	m.notice.narrow = s.listedNotice
	return cmd
}

// addDone is an /add-server line that succeeded (B5): it leaves the
// input of the room it was typed in, and is saved in that room's input
// history as typed. A sign-in to server i with outcome o (i -1 for none)
// that ends it, typed on i's own rows, saves it for o's user: the
// session's SignedIn, which names that user, comes later. A guest
// without a stored token is named only by that SignedIn (N118), so the
// line is not saved for the user before it.
func (m *Shell) addDone(a *addLine, i int, o SignInOutcome) {
	// strip is d without the line: the whole draft, or its end after a
	// line break (a joined draft, swapDraft); ok false when not there.
	strip := func(d []rune) ([]rune, bool) {
		// command gave the run the line without the spaces and line
		// breaks at its end (M3.1b1, B4): compare the draft so too.
		s := strings.TrimRightFunc(string(d), unicode.IsSpace)
		if s == a.text {
			return nil, true
		}
		if p, ok := strings.CutSuffix(s, "\n"+a.text); ok {
			return []rune(p), true
		}
		return nil, false
	}
	// Where it was typed first; a line typed in a placeholder pane may
	// have gone with the view to a room while the sign-in ran (swapDraft,
	// F2), so that room next. Its input history is saved under a.at.
	at := []roomRef{a.at}
	if a.at.id == "" && m.draftWent.from == a.at {
		at = append(at, m.draftWent.to)
	}
	for _, r := range at {
		// An edit holds the line in the draft it set aside (M3.5a2, B5):
		// stripped there, the edit kept.
		if l := m.slash; m.draftAt == r && l != nil {
			// M4.1a2, B13: the command line first, then the draft set aside.
			if d, ok := strip(m.draft); ok {
				m.restoreDraft(m.with(d))
				m.inTop = 0
				break
			}
			if t, ok := strip(l.aside.text.draft); ok {
				l.aside = draftState{text: l.aside.text.with(t), reply: keptByCommand(l.aside.reply)}
				break
			}
		} else if e := m.edit; m.draftAt == r && e != nil {
			if t, ok := strip(e.aside.text.draft); ok {
				e.aside = draftState{text: e.aside.text.with(t), reply: keptByCommand(e.aside.reply)}
				break
			}
		} else if d, ok := m.drafts[r]; m.draftAt != r && ok && d.edit != nil {
			if t, ok := strip(d.edit.aside.text.draft); ok {
				d.edit.aside = draftState{text: d.edit.aside.text.with(t), reply: keptByCommand(d.edit.aside.reply)}
				break
			}
		} else if m.draftAt == r {
			if d, ok := strip(m.draft); ok {
				// The line ran: it ends the reply (M3.4a1, B4), but not a
				// thread's link (M3.7a4, B4).
				m.restoreDraft(m.with(d))
				m.inTop, m.reply = 0, keptByCommand(m.reply)
				break
			}
		} else if d, ok := m.drafts[r]; ok {
			if t, ok := strip(d.text.draft); ok {
				if len(t) == 0 {
					m.clearParked(r)
				} else {
					// The line ran: no reply (M3.4a1, B4) but a thread's link.
					m.drafts[r] = draftState{text: d.text.with(t), reply: keptByCommand(d.reply)}
				}
				break
			}
		}
	}
	k, ok := m.histKeyOf(a.at)
	if i >= 0 && a.at.srv == i && o.User != nil {
		user := o.User.UserID
		if o.Guest {
			user = ""
		}
		if user != m.servers[i].youID {
			k, ok = m.histKeyAs(a.at, user)
		}
	}
	if ok {
		m.history.add(k, a.text, m.historyLimit())
	}
}

// followListed and followState note, for the server /add-server added,
// whether its first room list after the sign-in came with a room (B8,
// B11): the move is then due (followAdded). A list with no room, or the
// connection going live without a list (N62) ends the wait: rooms that
// come later do not take the view. A server frame without rooms does not
// end it: one may come before the sign-in, and rooms only in the frame
// after it (§3.1); a server with no rooms at all goes live without a
// list.
func (m *Shell) followListed(i int, ev client.RoomsListed) {
	if !m.followsServer(i) {
		return
	}
	if ev.Partial {
		return // N6: rooms learned without rooms, not a list
	}
	_, m.followDue = m.firstRoom(i)
	m.following = m.followDue
}

// followState ends the wait when the connection goes live without a
// room list (see followListed).
func (m *Shell) followState(i int) {
	if m.followsServer(i) && !m.servers[i].listed {
		m.following = false
	}
}

// endFollowAdded ends the wait for the first room of server i when its
// session ends for good, the move due or not.
func (m *Shell) endFollowAdded(i int) {
	if m.follow == i {
		m.following = false
	}
}

// followsServer reports whether the shell waits for server i's first
// room list.
func (m *Shell) followsServer(i int) bool {
	return m.following && !m.followDue && i == m.follow
}

// editEndsFollow ends the wait for the first room of the server
// /add-server added when msg, a key, a paste, the editor's return or a
// path that Tab fills in, changed the draft of the room in view (was: the draft before it): typed
// or deleted text, a recalled line, or a send, which empties it. From then on the view never
// moves by itself, so a line being typed can't go to the new server.
// B13 (brief M2.3f). The /add-server line leaving the input on success
// (B5, addDone) comes with the sign-in's outcome, not a key, so it does
// not count.
func (m *Shell) editEndsFollow(msg tea.Msg, was []rune) {
	if m.draftEdited(msg, was) {
		m.following = false
	}
}

// draftEdited reports whether msg, a key, a paste, the editor's return
// (M4.1d2, B10) or the end of a folder's read, whose one name Tab fills in
// (M4.2a5, B3), changed the draft (was: the draft before it). The draft is
// never changed in place (draftText): a changed one is another array or
// length.
func (m *Shell) draftEdited(msg tea.Msg, was []rune) bool {
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg, editorReturnMsg, pathReadMsg:
		return first(was) != first(m.draft) || len(was) != len(m.draft)
	}
	return false
}

// editChoosesRoom makes the room in view the user's choice (m.moved) when
// msg, a key, a paste, the editor's return or a path that Tab fills in,
// changed its draft (was: the draft before it), or a key or a paste opened the paste question, as a key
// that moves does: a room that appears later, sorting first, then never
// takes the view or the draft.
// Where there is no room (a placeholder pane) typing chooses nothing: the
// draft follows the view (swapDraft). Brief fix-room-change-draft, F1.
func (m *Shell) editChoosesRoom(msg tea.Msg, was []rune) {
	if m.roomOf(m.cur) == nil {
		return
	}
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg:
		if m.draftEdited(msg, was) || m.confirm != nil && m.confirm.paste != nil {
			m.moved = true
		}
	case editorReturnMsg, pathReadMsg:
		if m.draftEdited(msg, was) {
			m.moved = true
		}
	}
}

// viewMayMove reports whether a follow may move the view now: the input
// or selection mode on top and no popup open. Under an overlay, a popup
// or a question the move waits (B11 here; M3.1d4's B5 for /join).
func (m *Shell) viewMayMove() bool {
	top := m.top()
	return (top == modeInput || top == modeSelection) && !m.menuOpen()
}

// followAdded moves the view to the first room of the server /add-server
// added, once its first room list came with a room, when the input or
// selection mode is on top: under an overlay, a popup or a question it
// waits (B8, B11). The user moving first ends it (goTo, and the keys that
// move: do), as does its session ending, or a change to the draft
// (editEndsFollow, B13).
func (m *Shell) followAdded() {
	if !m.following {
		return
	}
	if s := m.servers[m.follow]; s.session == nil {
		// Not connected: a later sign-in from its row does not take the
		// view (B8 is for this /add-server's session only). A session that
		// ended signed out or Closed ended the wait already
		// (endFollowAdded, by sessionWaits).
		m.following = false
		return
	}
	if !m.followDue {
		return
	}
	if !m.viewMayMove() {
		return // B11: after the overlay, popup or question
	}
	m.following = false
	if r, ok := m.firstRoom(m.follow); ok {
		m.goTo(r)
		// Made current on its own, also when the key that closed an
		// overlay let it happen: not read until input (decision 4B).
		m.chosen = false
	}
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

// noSignInHere says that the UI cannot sign in to address, with the command
// that can: its address without its query, "?…" in its place and the
// note when it had one (docs/DESIGN.md §8.13).
func noSignInHere(address string) string {
	c, hidden := addr.CommandLabel(address)
	why := "signing in from here is not available: run apron-tui login " + c
	if hidden {
		why += " " + addr.HiddenQueryNote
	}
	return why
}
