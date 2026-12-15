// Package client runs a connection to one Apron server: dial, server frame,
// sign-in, room listing, ping, per-room recovery, the outbox, and the live
// records (docs/DESIGN.md D§5, D§6). A Session reconnects with backoff after
// a connection ends (D§5.5) and keeps its store across connections. The UI
// and the CLI commands (tail, pipe) use the same Session.
//
// # Goroutines
//
// Each connection has one reader goroutine, (*proto.Conn).Run, which
// loop.run starts. There is no writer goroutine: the loop writes each frame
// itself, and the Conn's write lock keeps writes whole, so a stalled socket
// write holds up the loop. Two helpers may run beside it: the wait for the
// credential lock that signIn starts (signin.go), which posts its grant to
// the loop, and, when the server gives no ping interval, wsPing (wire.go),
// which sends WebSocket pings. One session loop goroutine owns the server's
// state: the store, the tracks and recoveries, pending requests, timers.
// Every change to them runs on it, in frame arrival order (§1). The UI talks
// to it only through the commands and events below; the outbox and the
// command mailboxes are shared with the UI's goroutine under their own
// mutexes.
//
// # Files
//
//   - session.go: Config, Session, New, Run and its backoff between
//     connections.
//   - loop.go: one connection's loop: run, handle, notification, reply,
//     timeouts, the server frame, ping, and how a connection ends.
//   - signin.go: auth, its result, and going live.
//   - listing.go: the rooms listing.
//   - message.go: applying a message record, and what it changed.
//   - names.go: room and people names, members.
//   - track.go: tracked rooms and their phases across connections.
//   - recover.go: the recovery of one room (§4.3.5, D§6.3): the queue,
//     history requests, pages, completion, failure; halveAfter, the
//     halving rule a page load shares.
//   - live.go: live records, buffered while a room recovers, and live room
//     updates; endConnection, which stops the recoveries when a connection
//     ends.
//   - paging.go: older history and gaps the pane asks for.
//   - request.go: a history request of a recovery or a page load
//     (historyCall: its write with the kept id, its timeout, its short
//     retry_after wait), and what its reply says (classifyHistory, for
//     historyReply and loadReply alike; the history probe of identity.go
//     reads its own reply, which it only logs); the clamped retry_after
//     wait (clampedWait) and the count of them in a row (waitCount), which
//     the outbox shares; an auth or room-list reply's retry_after, and a
//     page sign-in's closing notice, take the same wait.
//   - events.go: the events.
//   - outbox.go, unread.go, view.go, bell.go, identity.go, users.go,
//     mute.go, status.go, readlog.go, classify.go: the topics they name.
//   - bare.go: the bare connection of a page sign-in. wire.go, ws.go: the
//     socket.
//
// # A frame's path from the socket to the screen
//
// A live message record, in order:
//
//  1. proto.Conn's reader reads the frame, and (*proto.Conn).dispatch hands
//     it to the Handler: the loop's handler (loop.go), which posts it to the
//     loop as a frameMsg.
//  2. (*loop).run takes it and calls handle, then notification, then
//     messageFrame (message.go), which decodes it.
//  3. liveMessage (live.go) buffers it while its room recovers, or calls
//     liveApply (bell.go), which applies it with applyDecoded (message.go):
//     the store takes its bytes, and a MessageApplied event goes out. A
//     move (N66) into a room that buffers is both buffered and applied at
//     once with applyDecoded, without the bell. The client decodes it into
//     a proto.Message once, in messageFrame; applyDecoded parses the bytes
//     again only for a reply_to's snapshot, and the store parses them
//     itself. A buffered record keeps its bytes alone, and is decoded
//     again when it applies (applyMessage), as each message record of a
//     history page is decoded there.
//  4. After the frame, run calls viewChanged (view.go): a coalesced
//     RoomView of the watched room goes out with sendView.
//  5. In internal/ui, RunShell's relay (run.go) passes each event to Bubble
//     Tea as a serverMsg; (*Shell).event (shell.go) hands it on.
//
// A reply takes the same road to run, then reply, which finds the request
// it answers (authResult, applyList, historyReply, loadReply, ...).
//
// # Events and the ui handlers that take them
//
// Events (events.go and the files of their topics) carry snapshots, never
// pointers into the loop's state. Their strings are raw server data: the UI
// sanitizes or renders each one before it draws it (D§9.1). In
// internal/ui, (*Shell).event hands each event, in this order, to:
//
//   - logEvent (serverlog.go): the server log's lines, before anything
//     changes: StateChanged, ServerChanged, SignedIn, IdentityChanged,
//     RoomsListed, Warning, Notice, RoomRecovery;
//   - roomEvent (rooms.go): the sidebar: RoomsListed, RoomsUpdated,
//     Unread, RoomRestarted, RoomRecovered, RoomRecovery, MessageApplied,
//     SignedIn, IdentityChanged, YouUpdated, StateChanged, ServerChanged;
//   - paneEvent (pane.go): the message pane: RoomView, MessageApplied,
//     SignedIn, IdentityChanged, YouUpdated, RoomsListed, RoomsUpdated,
//     StateChanged;
//   - noticeEvent (notices.go): StateChanged, ServerChanged, and
//     MessageApplied (notices of a server with no rooms, and server
//     messages);
//   - stateEvent (states.go): the pane's state rows: RoomRecovery,
//     RoomRecovered, Warning, ServerChanged, SignedIn, StateChanged,
//     Notice;
//   - its own switch (shell.go): SignedIn, IdentityChanged, StateChanged,
//     ServerChanged and YourStatus for the status bar, Notify, RoomScope
//     and Quiet; StatusResult, MuteResult, Marked and OutboxChanged end
//     there;
//   - followEvent (signin.go): a sign-in started from inside the UI:
//     RoomsListed, StateChanged.
//
// # Commands from the UI
//
// Session methods return at once (Run aside, which runs the session). A
// command takes one of three shapes:
//
//   - A mailbox: the method sets a field under a mutex and pokes the loop,
//     which takes the field when it next runs. Watch and Scrolled
//     (view.go) keep the latest call; Read (unread.go) the highest id per
//     room. ReadEdited keeps up to 64 ids per room and drops later ones
//     without a word. MarkRead keeps up to 16 asks, each answered with
//     Marked, and answers false for an ask it drops (16 already wait, or
//     it names no room and not All). ReconnectNow pokes only.
//   - The outbox, for every post the user makes: Send, RetrySend and
//     DiscardSend (outbox.go). The outbox survives a reconnect, and Adopt
//     moves it from a session that has ended to a new one.
//   - A queue of functions the loop runs, 16 deep, for one-off asks. SetMute
//     and SetStatus answer false when it is full; Retry, LoadOlder, LoadNewer
//     and LoadGap drop the ask without a word.
package client
