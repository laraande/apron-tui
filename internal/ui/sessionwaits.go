package ui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
)

// Ten waits of the UI that a change of a server's session ends
// (docs/briefs/fix-session-state-ends.md), in one list: each says what
// every cause does to it. What each state allows is gate.go's table.
// What is none of the causes is not listed, also where it ends one of the
// ten. Among the steps of (*Shell).event that do:
//   - at Live, the waiting /join lines' lookup and the ends of the two
//     follows (joinsState, joinState, followState);
//   - in AwaitServer, SigningIn and Listing, a relist's too, the command
//     list's ask;
//   - a server frame without rooms (the join follow and the room ask) or
//     without the command capabilities (the command list);
//   - at SignedIn, a command list kept for another user_id, also when no
//     previous user is named (cmdList.signedIn);
//   - a room list with no room, the sign-in follow (followListed);
//   - the answers: NotJoined (the /join lines, and with them the room ask on a
//     loss or a failed write: joinSaid), OutboxChanged (the join follow),
//     CommandList, StatusResult and MuteResult (their asks);
//     RoomThreads ends none; an OutboxChanged that ends a later command
//     also ends a hold (commandDone).
//
// One end reaches past its own wait: where the /join lines' ends a line, it
// ends the server's room ask too (linesEnd, joinSaid).
//
// Nor listed is what the user does, or what Update does after each event:
// the follows' opens, the create checks' run, and settleAsk, which ends the
// room ask on its RoomAsked or once the room is known. The open of either
// follow is a move to another room, which ends the other follow (userMoved);
// so a /join line that waited and ended in `already in`, at Live, at
// NotJoined or at causeLost, ends the sign-in follow with its move
// (followJoined), though the table keeps it. The retrying mark of a failure
// row is no wait of the list: rowsState (states.go) clears it.

// endCause is a change of a server's session that ends waits.
type endCause int

const (
	causeLost           endCause = iota // Idle, Connecting or Backoff
	causeSignedOut                      // SignedOut
	causeClosed                         // Closed
	causeAnotherAccount                 // signed in, or told, as another user_id
	causeRenamed                        // N70: the same account under another user_id
	causeReplaced                       // a new session takes the old one's place
	endCauses                           // how many there are
)

func (c endCause) String() string {
	return [endCauses]string{"connection lost", "signed out", "closed", "another account", "renamed", "replaced"}[c]
}

// waitEnd ends one wait of server i for one cause.
type waitEnd func(m *Shell, i int) tea.Cmd

// keptWait is the end of a cause that leaves a wait alone.
func keptWait(*Shell, int) tea.Cmd { return nil }

// noText is the end that says nothing and returns no command.
func noText(end func(*Shell, int)) waitEnd {
	return func(m *Shell, i int) tea.Cmd {
		end(m, i)
		return nil
	}
}

// linesEnd is the end of the /join lines by end; where it ends one, a room
// ask of the server goes with nothing said (M3.10j2, B14).
func linesEnd(end waitEnd) waitEnd {
	return func(m *Shell, i int) tea.Cmd {
		was, n := m.notice, len(m.servers[i].joins)
		cmd := end(m, i)
		if len(m.servers[i].joins) < n {
			m.joinSaid(i, was, true)
		}
		return cmd
	}
}

type sessionWait struct {
	name string
	end  [endCauses]waitEnd
}

// sessionWaits lists the waits, in the order their ends run, which keeps
// the status bar's text: the /join lines' is said after the others', and it
// stays. The room ask's end comes after it, and says its own only when no
// /join line ended by the same change: such a line takes the ask with it
// (linesEnd), also where its list's loss is told before the change
// (notJoinedEvent; M3.10j2, B14). A function, as the ends call what they like
// with no initialization cycle. A rule number is of the brief named beside it.
func sessionWaits() []sessionWait {
	drop, idle := noText((*Shell).dropCommandList), noText((*Shell).idleCommandList)
	follow, checks := noText((*Shell).endJoinFollow), noText((*Shell).dropCreateChecks)
	asks, added := noText((*Shell).endAsking), noText((*Shell).endFollowAdded)
	holds := noText((*Shell).dropHolds)
	return []sessionWait{
		{"command list", [endCauses]waitEnd{
			causeLost:           idle,
			causeSignedOut:      drop, // M3.1c4, B8: sign-out
			causeClosed:         idle,
			causeAnotherAccount: drop,
			causeRenamed:        drop, // M3.1c4, B8
			causeReplaced:       keptWait,
		}},
		{"status and mute asks", [endCauses]waitEnd{
			causeLost:           keptWait, // its requests are answered Lost or NotLive
			causeSignedOut:      asks,
			causeClosed:         asks,
			causeAnotherAccount: keptWait,
			causeRenamed:        keptWait,
			causeReplaced:       keptWait,
		}},
		// M4.2a4, B6, B14: the look at a file goes on; what changed is
		// looked at when it would ask (uploadStops), and it ends where its
		// room goes with the change (lookMoved).
		{"upload look", [endCauses]waitEnd{
			causeLost:           keptWait,
			causeSignedOut:      keptWait,
			causeClosed:         keptWait,
			causeAnotherAccount: keptWait,
			causeRenamed:        keptWait,
			causeReplaced:       keptWait,
		}},
		{"sign-in follow", [endCauses]waitEnd{
			causeLost:           keptWait, // but a /join line's move ends it (followJoined)
			causeSignedOut:      added,
			causeClosed:         added,
			causeAnotherAccount: keptWait,
			causeRenamed:        keptWait,
			causeReplaced:       keptWait, // /add-server starts it, then connects
		}},
		{"join follow", [endCauses]waitEnd{
			causeLost:           noText((*Shell).loseJoinFollow), // M3.1d4, B8
			causeSignedOut:      follow,                          // M3.1d4, B9
			causeClosed:         follow,
			causeAnotherAccount: follow, // M3.1d4, B9: another user_id
			causeRenamed:        follow, // M3.1d4, B9
			causeReplaced:       follow,
		}},
		{"create checks", [endCauses]waitEnd{ // M3.2a2, B6
			causeLost:           checks,
			causeSignedOut:      checks,
			causeClosed:         checks,
			causeAnotherAccount: checks,
			causeRenamed:        checks,
			causeReplaced:       checks,
		}},
		// For a late answer: with the connection, no more comes (N145;
		// fix-late-command-answer, F3, F5, F6).
		{"late answers", [endCauses]waitEnd{
			causeLost:           holds,
			causeSignedOut:      holds,
			causeClosed:         holds,
			causeAnotherAccount: keptWait, // named on the same connection, or the last one's end dropped them
			causeRenamed:        keptWait,
			causeReplaced:       holds,
		}},
		{"/join lines", [endCauses]waitEnd{
			causeLost:           linesEnd((*Shell).loseForLive),
			causeSignedOut:      linesEnd((*Shell).signOutJoins),
			causeClosed:         linesEnd((*Shell).signOutJoins), // M3.1d3, B12
			causeAnotherAccount: linesEnd((*Shell).endForLive),   // fix-join-leave-signed-out, F4
			causeRenamed:        keptWait,                        // fix-join-leave-signed-out, F4: an N70 rename keeps the wait
			causeReplaced:       linesEnd(noText((*Shell).forgetJoins)),
		}},
		// M4.4a3, B11: the member list closes with its server's session, and
		// stays over the other changes.
		{"member list", [endCauses]waitEnd{
			causeLost:           keptWait,
			causeSignedOut:      noText((*Shell).endMembers),
			causeClosed:         noText((*Shell).endMembers),
			causeAnotherAccount: keptWait,
			causeRenamed:        keptWait,
			causeReplaced:       noText((*Shell).endMembers),
		}},
		// M3.10j2, B8, B9: the ask ends with the session's part; a wait a
		// retry_after asked for goes with a sign-out or another account.
		{"room ask", [endCauses]waitEnd{
			causeLost:           (*Shell).loseAsk,
			causeSignedOut:      (*Shell).signOutAsk,
			causeClosed:         (*Shell).loseAsk,
			causeAnotherAccount: (*Shell).otherAccountAsk,
			causeRenamed:        keptWait,
			causeReplaced:       (*Shell).replaceAsk,
		}},
	}
}

// endWaits ends server i's waits for cause c, in the list's order.
func (m *Shell) endWaits(i int, c endCause) tea.Cmd {
	var cmds []tea.Cmd
	for _, w := range sessionWaits() {
		cmds = append(cmds, w.end[c](m, i))
	}
	return tea.Batch(cmds...)
}

// stateCause is the cause by which state st ends waits; false for a state
// that ends none.
func stateCause(st client.State) (endCause, bool) {
	switch st {
	case client.Idle, client.Connecting, client.Backoff:
		return causeLost, true
	case client.SignedOut:
		return causeSignedOut, true
	case client.Closed:
		return causeClosed, true
	}
	return 0, false
}
