// Package client runs a connection to one Apron server: dial, server frame,
// sign-in, room listing, ping, per-room recovery, the outbox, and the live
// records (docs/DESIGN.md §5, §6). A Session reconnects with backoff after a
// connection ends (§5.5) and keeps its store across connections. The UI and
// the CLI commands (tail, pipe) use the same Session.
//
// # Goroutines
//
// Each connection has a reader and a writer goroutine (internal/proto.Conn).
// One session loop goroutine owns the state of the server: the store, the
// tracks and recoveries, pending requests, timers. Every state change runs
// on it, in frame arrival order (§1). The UI talks to it only through the
// commands and events below.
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
//     history requests, pages, completion, failure.
//   - live.go: live records, buffered while a room recovers, and live room
//     updates.
//   - paging.go: older history and gaps the pane asks for.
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
//     liveApply (bell.go), which applies it with applyMessage (message.go):
//     the store takes it, and a MessageApplied event goes out.
//  4. After the frame, run calls viewChanged (view.go): a coalesced
//     RoomView of the watched room goes out with sendView.
//  5. ui's Run (internal/ui/run.go) relays each event to Bubble Tea as a
//     serverMsg; (*Shell).event (internal/ui/shell.go) hands it on.
//
// A reply takes the same road to run, then reply, which finds the request
// it answers (authResult, applyList, historyReply, loadReply, ...).
//
// # Events and the ui handlers that take them
//
// Events (events.go and the files of their topics) carry snapshots, never
// pointers into the loop's state. Their strings are raw server data: the UI
// sanitizes or renders each one before it draws it (D§9.1). In
// internal/ui, (*Shell).event passes every event, in this order, to:
//
//   - roomEvent (rooms.go): the sidebar: RoomsListed, RoomsUpdated,
//     Unread, RoomRestarted, RoomRecovered, RoomRecovery, MessageApplied,
//     SignedIn, IdentityChanged, YouUpdated, StateChanged, ServerChanged;
//   - paneEvent (pane.go): the message pane: RoomView, MessageApplied, and
//     the sign-in and state events;
//   - noticeEvent (notices.go) and stateEvent (states.go): the pane's
//     notices and state rows: RoomRecovery, RoomRecovered, Warning, Notice,
//     ServerChanged, SignedIn, StateChanged;
//   - its own switch (shell.go): the server and account in the status bar,
//     StatusResult, Notify, RoomScope, Quiet, MuteResult, Marked,
//     OutboxChanged;
//   - followEvent (signin.go): a sign-in started from inside the UI:
//     RoomsListed, StateChanged.
//
// # Commands from the UI
//
// Session methods return at once. A command takes one of three shapes:
//
//   - A mailbox, for what the UI repeats and only the latest counts: the
//     method sets a field under a mutex and pokes the loop, which takes
//     the field when it next runs. Watch and Scrolled (view.go); Read,
//     ReadEdited and MarkRead (unread.go; MarkRead answers false when its
//     list is full). ReconnectNow pokes only.
//   - The outbox, for every write the user makes: Send, RetrySend and
//     DiscardSend (outbox.go). The outbox survives a reconnect.
//   - A queue of functions the loop runs, 16 deep, for one-off asks. SetMute
//     and SetStatus answer false when it is full; Retry, LoadOlder, LoadNewer
//     and LoadGap drop the ask without a word.
package client
