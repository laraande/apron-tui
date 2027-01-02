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
// which sends WebSocket pings. Three more kinds outlive a connection
// (upload.go), and take nothing of the loop's state. Each write of a file has
// one: it reads the file, notes its end in the outbox under the outbox's
// mutex and starts the write of the message's next file (uploadEnded), also
// between connections, pokes the loop, and closes the file. It ends with the
// write, or when the session or the program ends: a session that ends signed
// out or closed waits for it, 2 s at most, one that the program ends does not.
// Each file closed without a write has one (closeApart), which touches nothing
// but the file, ends with the close, and is waited for by nobody. A close or a
// read that hangs can keep either past the session's end. And where files of a
// message still wait after its result, a timer runs startWaiting on one a
// minute later: under the outbox's mutex it starts those that wait then, and
// pokes the loop. Nothing stops the timer, so it can fire up to a minute after
// the session ended, and then starts nothing. One session loop goroutine owns
// the server's state: the store, the tracks and recoveries, pending requests,
// timers.
// The reader waits, and reads nothing more, while the frames queued for the
// loop hold QueueBytesMax or no place is free (queue.go).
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
//   - queue.go: the bytes of the server's frames that wait for the loop,
//     and the reader's wait for them.
//   - signin.go: auth, its result, and going live.
//   - listing.go: the rooms listing.
//   - message.go: applying a message record, and what it changed.
//   - names.go: room and people names, members.
//   - track.go: tracked rooms and their phases across connections.
//   - recover.go: the recovery of one room (§4.3.5, D§6.3): the queue,
//     history requests, pages, completion, failure; nextLimit, the
//     halving rule page loads and the probe share.
//   - live.go: live records, buffered while a room recovers, and live room
//     updates; endConnection, which stops the recoveries when a connection
//     ends.
//   - paging.go: older history and gaps the pane asks for.
//   - readroom.go: a room or thread read without joining it (ReadRoom, the
//     RoomReading event; docs/DESIGN.md §6.4 "Reading without joining").
//   - request.go: a history request of a recovery or a page load
//     (historyCall: its write with the kept id, its timeout, its short
//     retry_after wait), and what its reply says (classifyHistory, for
//     historyReply and loadReply alike; the history probe of identity.go
//     reads and applies its own reply, probeResult); the clamped retry_after
//     wait (clampedWait) and the count of them in a row (waitCount), which
//     the outbox shares; an auth or room-list reply's retry_after, and a
//     page sign-in's closing notice, take the same wait.
//   - events.go: the events.
//   - relay.go: Relay, which holds the events that wait for the UI or
//     tail, up to a count and a byte bound.
//   - roomlist.go: the joined rooms as the sidebar draws them, sent whole
//     as RoomList when they change: listings, room_update, rooms learned
//     from messages; a change of marks alone (ready, failed, a thread's
//     changed mark) as RoomMarks.
//   - notjoined.go: the rooms not joined, kept as the NotJoined snapshot
//     beside RoomList (its state lives in the sidebar of roomlist.go), and
//     one room's threads not joined, kept as the RoomThreads snapshot.
//   - askrooms.go: the asks for a room the UI names by its ID alone, the
//     automatic ones and Enter's (AskRoom, told with RoomAsked), and the
//     RoomsNamed event, which also tells of a rename (`updated`).
//   - quotes.go: the messages the UI draws quotes of (NameQuotes) and the
//     authors it remembers as quoted (NameQuoteAuthors), and the
//     Quotes event, which tells those that are held and each author's
//     newest user_id.
//   - relist.go: the relist of one joined room the store dropped past the
//     room limit. rowless.go: the joined rooms with no row.
//   - outbox.go: the outbox's types, the write interface and its optional
//     interfaces, and the Session methods (Send, SendCommand, RetrySend,
//     DiscardSend, Adopt). outboxstep.go: the step, which writes the heads
//     that can go and arms the timer for the next mark. outboxreply.go: the
//     replies to its writes. outboxunanswered.go: an entry's writes that
//     have no answer, and whether one may have run. outboxidentity.go: what
//     a lost connection and a sign-in, as the same user or another, do to
//     its entries.
//   - The writes, in their own files. command.go: command. name.go: me
//     {name}. membership.go: the join and leave (room_join, room_leave).
//     roomwrites.go: room_set (create and change), and the add and remove
//     of someone (room_join, room_leave with a user_id). saves.go: an edit,
//     a delete or a move of a message. reaction.go: a reaction (the user's
//     set on a message). joinwrite.go: the join a
//     post, a reaction, an edit, a deletion or a new thread waits for.
//   - ends.go: what a failure does with its entry: an action ends, an edit
//     holds nothing, any other write holds its queue.
//   - commandlist.go: the server's command list (ext:command_list).
//   - people.go: the people index (Session.People).
//   - saved.go: the saved positions, which the session owns.
//   - epoch.go: the log epoch, which tells a Read, a ReadEdited or a mark
//     that its log or account has gone (N3).
//   - threadpos.go: a joined thread's position and its "changed" mark.
//   - cursor.go, cursorsend.go: the read cursor the server sends, and the
//     one the session sends.
//   - late.go: the timed-out room requests kept on a connection (N13).
//   - roomrules.go: RoomRules, the session's room rules for tests that
//     feed a UI events by hand.
//   - idle.go: the idle report.
//   - typing.go: the others who type, per room, and the Typing event.
//   - typingsend.go: your own typing, as the server is told it.
//   - members.go: the people of the one room the screen names (ShowMembers,
//     MemberList): their sources, the ask for a room not joined, the order,
//     the marks, and how often a change is told.
//   - userstate.go: the status, roles and seen kept of users beside their
//     names (users.go).
//   - unread.go, view.go, bell.go, identity.go, users.go, mute.go,
//     status.go, readlog.go, classify.go: the topics they name.
//   - upload.go: the files of a post, and their writes, one after another,
//     once the post's result gives the addresses: what runs, what waits, what
//     ended, and how they stop. Each write runs on a goroutine of its own.
//   - followed.go: the writes that ended badly, followed in their message's
//     snapshots, and the deletion of a message they left empty.
//   - previews.go: a server's image previews (HasPreview, FetchPreview,
//     FetchPicture), fetched one at a time. A fetch runs on its caller's goroutine, not on
//     the session loop, and the order of the asks has its own mutex.
//   - pictures.go: Pictures, the preview pictures kept for all sessions,
//     within a byte bound.
//   - bare.go: the bare connection of a page sign-in. wire.go, ws.go: the
//     socket.
//   - doc.go: this overview.
//
// # A frame's path from the socket to the screen
//
// A live message record, in order:
//
//  1. proto.Conn's reader reads the frame, and (*proto.Conn).dispatch hands
//     it to the Handler: the loop's handler (loop.go), which waits until
//     the frame's bytes fit the queue (postFrame, queue.go), then posts it
//     to the loop as a frameMsg.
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
//  5. Relay (relay.go) takes each event from the session and holds it
//     until its user does; in internal/ui, RunShell's send passes it to
//     Bubble Tea as a serverMsg; (*Shell).event (internal/ui/events.go)
//     takes it.
//
// A reply takes the same road to run, then reply, which finds the request
// it answers (authResult, applyList, historyReply, loadReply, ...).
//
// # Events and the ui steps that take them
//
// Events (events.go and the files of their topics) carry snapshots, never
// pointers into the loop's state. What the UI draws comes as a snapshot of
// the whole thing, sent when it changes: RoomList, the joined rooms
// (roomlist.go), which comes just before the event that changed them, if
// any (a new session starts from the rooms the UI shows, SeedRooms); when
// only their marks changed, RoomMarks, with the rows that did, comes there
// in its place;
// RoomView, the watched room (view.go); Typing, who types in it
// (typing.go). Unread is sent per room;
// record events (MessageApplied, CheckpointMoved) stay for tail and the
// bell. The strings in events are raw server data: the UI sanitizes or
// renders each one before it draws it (D§9.1). In internal/ui, (*Shell).event (internal/ui/events.go) is one switch on
// the event's type; each case calls the steps its event needs, in a fixed
// order (event's comment names each step):
//
//   - log… (serverlog.go): the server log's lines, before anything
//     changes;
//   - room… (mostly rooms.go): the sidebar's rooms, put in place whole
//     from RoomList (roomsList), then sideRooms (internal/ui/events.go)
//     orders them again, and moves a room-less server's input history to
//     its first room (N6); the marks of the rows a RoomMarks names
//     (roomsMarks), with no sideRooms after it, as no order, name or label
//     changes; the read state of each room (Unread, unread.go);
//   - pane… (pane.go): the message pane;
//   - notices… (notices.go): the connection count and the notices of a
//     server with no rooms, and server messages;
//   - rows… (states.go): the pane's state rows;
//   - the shell's own fields, among them the status bar's (YourStatus,
//     Notice's reason, the state and frame of StateChanged and
//     ServerChanged, and Typing, which setTyping of internal/ui/typing.go
//     takes), the bell (Notify), the record's room scopes
//     (RoomScope) and the quiet state (Quiet);
//   - follow… (signin.go): a sign-in started from inside the UI.
//
// PeopleIndexed (people.go) says a new people index is published
// (Session.People); its UI case has the panes built again (dirtyPanes), for
// the names in their texts, and the compSync after every event reads the new
// index.
//
// MemberList (members.go) is the people of the one room that ShowMembers
// named, told whole when they change. It has no UI case yet: no screen names
// a room before slice M4.4a3.
//
// RoomReading (readroom.go) tells how reading a room not joined goes; its
// UI case, roomReading (internal/ui/openread.go), keeps that for the room
// open to read, and says when a read failed or found nothing new.
//
// StatusResult, MuteResult, Marked, OutboxChanged, NotJoined and RoomReading
// each end in one step that returns a command.
//
// # Commands from the UI
//
// Session methods return at once (Run aside, which runs the session). A
// command takes one of four shapes:
//
//   - A mailbox: the method sets a field under a mutex and pokes the loop,
//     which takes the field when it next runs. Watch and Scrolled
//     (view.go), SetIdle (idle.go), AskRooms (askrooms.go), NameQuotes and
//     NameQuoteAuthors (quotes.go) and ShowMembers (members.go) keep the
//     latest call; Read (unread.go)
//     the highest id per room and epoch (a newer epoch's replaces an older
//     one's). ReadEdited keeps up to 64 ids per room and
//     drops later ones without a word, as the session does, at its turn,
//     those of another epoch than the room's. MarkRead keeps up to 16 asks, each
//     answered with Marked (Dropped when the room's epoch or the account
//     changed), and answers false for an ask it drops (16 already wait, or
//     it names no room and not All). SetTyping (typingsend.go) keeps the
//     latest change of the message draft and counts the drafts that ended,
//     so that an end between two changes is not lost. ReconnectNow pokes
//     only.
//   - The outbox, for every post the user makes: Send, RetrySend and
//     DiscardSend (outbox.go); the writes beside them, SendCommand,
//     SetName, JoinRoom, LeaveRoom, CreateRoom, UpdateRoom, AddMember,
//     RemoveMember, EditMessage, MoveMessage and DeleteMessage. The outbox
//     survives a reconnect, and Adopt moves it from a session that has
//     ended to a new one. DropOutbox (upload.go) drops what no new session
//     adopts, and closes the files its posts hold. DeleteEmptied
//     (followed.go) adds the one write the user does not ask for: the
//     deletion of a message left empty, which OutboxChanged.Due offers.
//   - A queue of functions the loop runs, 16 deep, for one-off asks.
//     SetMute, SetStatus, Retry, ReadRoom, AskCommands, AskNotJoined,
//     AskThreads and AskRoom answer false when it is full; LoadOlder, LoadNewer and LoadGap drop the ask
//     without a word.
//   - A function the caller runs: FetchPreview and FetchPicture
//     (previews.go) take their place in the order of the session's previews
//     at once, without the loop, and the function they return blocks its
//     caller until the picture or a failure is there, so it runs in a
//     Bubble Tea command, never in Update. HasPreview beside it only answers.
//
// CancelUpload (upload.go) takes none of the four shapes: from any goroutine
// and without the loop, under the outbox's lock, it stops the running write of
// one file of an entry, or ends a file that waits for its write, at once, and
// answers false when that file neither runs nor waits. How it ended comes
// later, in an OutboxChanged's Uploaded.
//
// UploadSent (upload.go) is no command but a read, under the outbox's lock:
// how much of a file's running write is sent. It sends no event.
package client
