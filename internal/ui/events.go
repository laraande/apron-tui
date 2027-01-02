package ui

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
)

// event applies what the shell shows of a session event of server msg.i.
// Each event type the shell shows has one case here, which runs the steps
// that event needs, always in this order:
//
//  1. the server log (log…, serverlog.go), before anything changes what
//     it reads;
//  2. the sidebar's rooms (room… and you, rooms.go; unreadEvent,
//     unread.go), then their order when they
//     changed (sideRooms, below);
//  3. the message pane (pane…, dirtyPanes and prunePanes, pane.go);
//  4. the notices without a room (notices… and heardOn, notices.go);
//  5. the pane's state rows (rows… and pend, states.go);
//  6. the shell's own fields: the status bar's (connState, serverFrame,
//     below, and the fields set in the case), the rooms of the messages
//     your rows are about (outMessage, outbox.go), the bell (bellEvent,
//     bell.go), the record's room scopes (noteScope, record.go) and the
//     quiet state;
//  7. the in-UI sign-in's follow-up (follow…, signin.go).
//
// An event that may change what names a room or a server notes the labels
// (noteLabels, apronlabel.go), by itself or through sideRooms.
//
// A ServerChanged brings the panes' cards and the open previews to the
// session's media addresses after step 6 (mediaFrame, previews.go): a step
// that reads the previews goes after it.
//
// A StateChanged, SignedIn or IdentityChanged that ends the server's
// waits does so in one step (endWaits, sessionwaits.go).
//
// StatusResult, MuteResult, Marked, OutboxChanged, NotJoined and RoomReading
// each end in one step that returns a command (NotJoined keeps the last listing of
// the rooms not joined and ends the /join lines that wait for it, join.go).
// RoomThreads is only kept, for the switcher (switcher.go); no /join line
// waits for it. RoomsNamed adds to and renames the learned rooms
// (roomtitles.go). RoomAsked is the outcome of Enter's ask about a room not
// known (apronask.go), which settleAsk applies after the update.
// An event without a case (CheckpointMoved, UserRemoved, RoomRestarted)
// changes nothing on screen: a restarted room's saved cursor is its
// session's to forget (D-M1), and its view and Unread follow. MemberList
// goes to the open member list (members.go).
//
// The sidebar's rooms are the session's RoomList, whole (roomsList), with
// the marks of each RoomMarks since (roomsMarks): each comes just before
// the event that changed them, if any, so each case sees the rooms as that
// event left them.
func (m *Shell) event(msg serverMsg) tea.Cmd {
	i := msg.i
	if i < 0 || i >= len(m.servers) {
		return nil
	}
	s := &m.servers[i]
	roomless := !s.hasRooms && len(s.rooms) == 0
	var out tea.Cmd
	switch ev := msg.ev.(type) {
	case client.StateChanged:
		m.logState(i, ev)
		m.roomsState(i, ev)
		m.paneState(i, ev)
		m.noticesState(i, ev)
		m.rowsState(i, ev)
		m.peekState(i, ev.State) // before connState changes the state
		m.connState(i, ev)
		m.noteLabels() // M3.10f, B10
		if ev.State == client.SignedOut {
			m.dropPeekOf(i) // M3.10i, B4
		}
		switch cause, ends := stateCause(ev.State); {
		case ends:
			out = m.endWaits(i, cause)
		case ev.State == client.Live:
			m.followState(i)
			m.joinState(i)
			out = m.joinsState(i)
		default: // AwaitServer, SigningIn, Listing: a relist too
			s.cl.idle() // B6, B7: the next Live asks again
		}
	case client.ServerChanged:
		m.autoStale = true // M4.3a, B23
		m.logServer(i, ev)
		s.roomsFrame(ev)
		if !s.hasRooms {
			m.endJoinFollow(i) // B9: a frame without rooms
			m.forgetUnsent(i)  // slice M3.7a3, B6
			m.forgetLearned(i) // M3.10d, B4
			// M3.10j2, B9.
			out = m.endAsk(i, s.name().String()+" has no rooms")
		}
		s.heardOn()
		m.rowsServer(i, ev)
		s.serverFrame(ev)
		m.mediaFrame(i, ev.Server)
		m.noteLabels() // M3.10f, B10: the server's title
	case client.SignedIn:
		m.autoStale = true // M4.3a, B23
		m.logSignedIn(i, ev)
		if ev.AnotherAccount() {
			out = m.endWaits(i, causeAnotherAccount)
			m.forgetLearned(i) // M3.10d, B4
			m.dropPeekOf(i)    // M3.10i, B4
			m.dropQuotes(i)    // M3.10m, B17
		}
		m.roomsSignedIn(i, ev)
		m.sideRooms(i, roomless, true)
		m.paneSignedIn(i, ev)
		m.rowsSignedIn(i, ev)
		s.scopesKnown = false
		s.cl.signedIn(ev.You.UserID, ev.Previous)
		s.acct = account{scheme: ev.Scheme, id: ev.You.UserID, tokenless: ev.NewIdentity && !ev.TokenIssued, known: true}
	case client.IdentityChanged:
		m.autoStale = true // M4.3a, B23
		m.logIdentity(i, ev.You.UserID, ev.Previous)
		// A §3.3.3 user notification as another account, or an N70
		// rename.
		cause := causeAnotherAccount
		if ev.SameAccount {
			cause = causeRenamed
		}
		out = m.endWaits(i, cause)
		if cause == causeAnotherAccount {
			m.forgetLearned(i) // M3.10d, B4
			m.dropPeekOf(i)    // M3.10i, B4
			m.dropQuotes(i)    // M3.10m, B17
		}
		m.roomsIdentity(i, ev)
		m.sideRooms(i, roomless, true)
		m.paneIdentity(i, ev)
		s.acct.id = ev.You.UserID // B4: the scheme stays
	case client.YouUpdated:
		s.you(ev.You)
		m.sideRooms(i, roomless, true)
		m.dirtyPanes(i)
	case client.RoomList:
		m.autoStale = true // M4.3a, B23
		s.roomsList(ev)
		m.sideRooms(i, roomless, true)
		m.prunePanes(i)
	case client.RoomMarks:
		s.roomsMarks(ev) // marks alone: no order, name or label changes
	case client.RoomsListed:
		m.autoStale = true // M4.3a, B23
		m.logListed(i, ev)
		m.followListed(i, ev)
		m.forgetUnlisted(i, ev)
	case client.RoomRecovery:
		m.logRecovery(i, ev)
		m.rowsRecovery(i, ev)
	case client.RoomRecovered:
		m.rowsRecovered(i, ev)
	case client.MessageApplied:
		m.paneNotice(i, ev)
		m.noticesMessage(i, ev)
		m.outMessage(i, ev)
	case client.Unread:
		s.unreadEvent(ev)
	case client.RoomView:
		m.autoStale = true // M4.3a, B23
		m.paneRoomView(i, ev)
	case client.Typing:
		s.setTyping(ev) // drawn by the status bar (typing.go)
	case client.Warning:
		m.logWarning(i, ev)
		m.pend(pendNote{srv: i, text: ev.Text})
	case client.Notice:
		m.logError(i, ev)
		// N93: D§4.6, an error that replies to no request (§1.1). The
		// latest is the server's reason (statusbar.go, sidebar.go); it
		// is never put in a room (slice M2.4e2, B5).
		s.lastErr = serverErrText(ev.Text)
	case client.CommandList:
		m.logCommandList(i, ev)
		before := m.compSet()
		chosen := ""
		if i := m.compSel(len(before.rows)); before.kind == kindCommand && i >= 0 {
			chosen = before.rows[i].name
		}
		s.commandList(ev, m.compMark())
		if after := m.compSet(); before.kind == kindCommand && after.kind == kindCommand {
			// The ▶ stays on its command by name when the rows change (c1);
			// with no such row, or none before (the `asking` row alone), it
			// starts as on a typed word, so a name typed in full sends
			// (c4, B10).
			row := -1
			for i, r := range after.rows {
				if chosen != "" && r.name == chosen {
					row = i
					break
				}
			}
			if row < 0 && (chosen != "" || len(before.rows) == 0) {
				row = after.typedRow()
			}
			if row >= 0 {
				m.compPut(after, row)
			}
		}
	case client.YourStatus:
		s.status, s.statusKnown = ev.Value, ev.Known
	case client.Notify:
		m.bellEvent(i, ev)
		m.bannerEvent(i, ev)
	case client.RoomScope:
		s.noteScope(ev)
	case client.Quiet:
		s.quiet = ev
	case client.StatusResult:
		return m.statusResult(i, ev)
	case client.MuteResult:
		return m.muteResult(i, ev)
	case client.Marked:
		return m.markedEvent(i, ev)
	case client.OutboxChanged:
		return m.outboxEvent(i, ev)
	case client.NotJoined:
		return m.notJoinedEvent(i, ev)
	case client.RoomThreads:
		m.threadsEvent(i, ev)
	case client.MemberList:
		m.membersTold(i, ev) // M4.4a3
	case client.RoomsNamed:
		m.learnTold(i, ev) // M3.10e B5, B12
	case client.Quotes:
		m.paneQuotes(i, ev) // M3.10m
	case client.RoomAsked:
		m.roomAsked(i, ev) // M3.10j2
	case client.RoomReading:
		return m.roomReading(i, ev)
	case client.PeopleIndexed:
		// M3.3a2, B12: nothing to keep here; the compSync and the draw
		// that follow every message read the new index, so an open `@`
		// popup follows it with no key pressed. M3.3a3, B7: the panes
		// are built again, and each body textHasAt passes (an `@`, or
		// in markdown an `&`) renders again for the new index
		// (bodyKey); the others keep theirs.
		m.dirtyPanes(i)
	}
	return out
}

// sideRooms orders the sidebar again when server i's rooms changed. When
// the server had no room before the event (roomless) and has one now,
// N6 (B16): the placeholder pane goes, and the view and the posts sent
// without a room move to the first room in the sidebar, however it was
// learned; the history's room-less entries too. Cases without a rooms
// step don't call it: the sidebar's order (firstRoom reads it) changes
// only in reorder, here, so a server without rooms can gain a first
// room only in an event with a rooms step.
func (m *Shell) sideRooms(i int, roomless, changed bool) {
	if changed {
		m.servers[i].namePeople()
		m.reorder()
		m.noteTitles(i)
		m.noteLabels() // M3.10f, B10
	}
	if r, ok := m.firstRoom(i); roomless && ok {
		m.history.moveRoomless(m.servers[i].addr, r.id)
	}
}

// endAsking drops the asking marks of a status and of the mutes when
// the session ends for good. A request queued as the session signs out
// gets no result: Run returns and never reads its queue again
// (docs/briefs/fix-status-asked-at-signout.md). The marks live on the
// server, which outlives the session, so they would stay until a
// restart. Closed comes only before the first sign-in, when the gates
// send nothing, so ending there is only defensive. A Backoff keeps them:
// its requests are answered Lost or NotLive.
//
// The status bar's asking notice goes with them when it names server i:
// no result comes to end it, and the bar shows the sign-out's or the
// failure's state instead (docs/DESIGN.md §8.14). As a result without
// the status does, it goes when it names server i at all.
func (m *Shell) endAsking(i int) {
	s := &m.servers[i]
	s.askingStatus = false
	clear(s.askingFor)
	n := m.notice
	if n == nil {
		return
	}
	if slices.Contains(n.asksStatus, i) || slices.ContainsFunc(n.asks, func(r roomRef) bool { return r.srv == i }) {
		m.notice = nil
	}
}

// connState notes server i's new connection state for the status bar.
func (m *Shell) connState(i int, ev client.StateChanged) {
	s := &m.servers[i]
	wasLive := s.conn.liveConn
	if ev.State == client.Live && !wasLive {
		s.liveAt, s.liveEnd = m.clock(), time.Time{}
	}
	s.connEvent(ev, m.clock())
	if wasLive && !s.conn.liveConn {
		s.liveEnd = m.clock()
	}
	s.state = ev.State
	s.noteNeedy(m.clock()) // a drop may give a waiting thread its row
	s.signedOut = ev.State == client.SignedOut
	if s.signedOut {
		// B4 (the user, 2026-12-13, on the M2.4e3 code review): the
		// denied account is forgotten, so the next sign-in's
		// connection reads `not yet`.
		s.acct = account{}
	}
	if ev.State == client.Live {
		s.scopesKnown = true
	}
}

// serverFrame notes what s's server frame says for the status bar and
// the server panel.
func (s *server) serverFrame(ev client.ServerChanged) {
	s.title = ev.Server.Title
	s.apron, s.agent = ev.Server.Apron, ev.Server.Agent
	s.desc, s.caps = ev.Server.Description, slices.Clone(ev.Server.Capabilities)
	s.hasStatus, s.hasStatusKnown = ev.Server.HasCapability("status"), true
	s.hasCommand, s.hasCommandKnown = ev.Server.HasCapability("command"), true
	// c4, B8: a frame without ext:command_list or command drops the list;
	// one with ext:command_list and without command is never asked (N149).
	s.hasCmdList = ev.Server.HasCapability("ext:command_list") && s.hasCommand
	s.cl.serverFrame(s.hasCmdList)
	s.statusList = slices.Clone(ev.Server.Status)
	s.takesFiles, s.limits = ev.Server.HasCapability("embed:upload"), ev.Server.UploadLimits()
}
