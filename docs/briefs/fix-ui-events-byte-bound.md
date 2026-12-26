# fix-ui-events-byte-bound: events that wait have no byte bound

Agreed: 2026-12-26
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "The events that wait for the UI have
no byte bound".

A session tells its user what happens as events (`client.Event`). A
`MessageApplied` holds its record twice, as received and decoded, and a
record can be 16 MiB (`ReadLimit`, N13). Two places hold events that nobody
has taken yet, and both are bounded by count only:

- `relay` (`internal/ui/run.go`): 4 096 events (`relayCap`) while the shell
  takes none, as with an editor open from the Preferences;
- the session's own channel (`Session.events`, `internal/client/session.go`):
  64 events, also for `tail`, whose output may be paused.

A server that sends large records meanwhile can run apron-tui out of memory.
It is then killed, and the posts not yet sent, which live only in memory, are
lost. Found while writing the brief of fix-recovery-byte-bound and by its
code review (2026-12-25), by reading the code; severity low. The user lifted
the hold on low bugs for this one (2026-12-26).

The channel can't count bytes by itself: the session does not see when its
user takes an event. So it gets no places at all, and `relay` holds what
waits, for the UI and for `tail`. Without a relay, `tail` would lose the 64
places it has: with its output paused, the session would stop at the second
event, answer no pings, and lose its connection sooner than today.

## Reproducing test

Two tests in `internal/client/relay_test.go`, a new file. At the brief commit
the package's tests don't build, since `relay` is still in `internal/ui`:

```
relay_test.go:34:4: undefined: Relay
```

With the `relay` of the brief commit copied to `internal/client` as `Relay`,
both fail for the reason above:

```
relay_test.go:53: 9 events taken, 112 MiB held, want 6 events: none once 64 MiB wait
relay_test.go:82: the session went on past 9 events nobody took, 126 MiB
```

- `TestRelayByteBound`: nine events of 14 MiB each while the user takes none.
  One waits in `send`; the fifth of the others reaches 64 MiB, and the next is
  not taken. Then the user takes them: all nine arrive, in order.
- `TestSessionHoldsNoEvents`: a session emits nine such events and nobody
  reads. It waits with the first; then all nine are read, in order.

The limit is written out in the test, so that a changed constant fails it.

## Intended behavior

- **F1** `Relay` takes no more events from a session once those it holds take
  64 MiB or more, or are 4 096 as today. The event that reaches the bound is
  taken, since its size is known only then. Each session has its own bound.
- **F2** Past the bound the session waits, as it does past 4 096 events today,
  until enough events were taken. No event is dropped, and their order stays.
- **F3** An event counts for the server data it holds (planner, 2026-12-26):
  - `MessageApplied`: the larger of its raw JSON times two, the store's
    rule (docs/DESIGN.md §4.6), and its raw JSON plus what its decoded
    message holds, counted as for every other kind (the user, 2026-12-26):
    a list of many small entries takes far more decoded than as JSON. Plus
    the room's title;
  - `RoomView`: nothing. At most one per room is held, as today, and its
    messages are the store's own, which has its budget;
  - every other kind: the length of each string and raw JSON value in it, at
    any depth, plus the size of the entries of its lists and maps, and of
    what each of its pointers leads to (the user, 2026-12-26: replies nested
    in a message, each empty, take memory too). Strings that the session
    holds too count in full, so the count is never too low.
- **F4** The size of an event is worked out once, when it is taken; taking one
  out does not walk the queue (planner, 2026-12-26).
- **F5** `Session.events` has no places: the session waits with one event until
  its user takes it.
- **F6** `tail` takes its events through `Relay` too. While its output is
  paused, up to 4 096 events or 64 MiB wait, where 64 events do today, and the
  session goes on reading and answering pings meanwhile.
- **F7** When a session ends by itself, every event held is still delivered,
  to the UI and to `tail`, before the relay ends. When the program ends (a
  quit, a signal), the UI's relay drops what it holds, as today.
- **F8** `tail` handles every event its relay took, also after Ctrl+C and
  after `tail` stops the session itself, as it does today with the 64 places
  (planner, 2026-12-26): a `CheckpointMoved`, a `SignedIn` with `--save` or
  the reason of a sign-out among them is not lost, and no position is saved
  past a line that was not printed. So its relay does not end with the run's
  context, only once the session has ended and all is read.
- **F9** A line of `tail` that shows a time, or a notice, has the time at which
  it is handled, as today, so after a pause those that waited show the time
  the output went on (planner, 2026-12-26).

Beside the 64 MiB, these are not counted: the part of the last event taken
that passes the bound, the one in `send`, the one the session waits with,
and in `tail` the one being written. Nor is the unused capacity of a decoded
list, up to about half of what the list counts. A record of 16 MiB of text
counts 32 MiB, so with such records at worst about 160 MiB wait for each
server, 192 MiB in `tail`. With records of 16 MiB full of tiny list entries,
each about 310 MiB decoded and raw, about 1 GiB can wait for each server,
1.3 GiB in `tail`: that is three or four records, which a bound on what
waits can't prevent. A `RoomList` names every room and can be larger than
one frame. On an account with 5 000 rooms one takes about 1 MiB, so there
the bound comes after some tens of them, not after 4 096 events (planner,
2026-12-26: they do take that memory).

The relay, its state against its inputs:

| State | An event comes | A `RoomView` of a room whose view is held | The user takes one | The session ends by itself | The program ends it (the UI only: F8) |
|---|---|---|---|---|---|
| holds none | taken (F1) | can't happen: none is held | can't happen: nothing to take | returns once the event in `send`, if any, is delivered (F7) | as today: returns once `send` does |
| holds some, under both bounds | taken, also when it passes the bound (F1) | as today: replaces the held one and goes last | its bytes are free (F1) | delivers all, then returns (F7) | drops what it holds, returns once `send` does (F7) |
| at a bound (64 MiB or 4 096) | not taken: the session waits (F2) | not taken either, as at 4 096 today | its bytes and place are free; takes again once under both (F2) | seen once an event is taken; delivers all, then returns: the last event can be the one that reached the bound (F7) | drops what it holds; the session's wait ends too (`emit`) (F7) |
| the session ended, some still held | can't happen: closed | can't happen: closed | as today: the next is offered | can't happen: ended | drops what it holds (F7) |

What `tail` does with it:

| State of `tail` | An event comes | Its save timer | The session ends by itself | Ctrl+C, or `tail` stops the session | A second Ctrl+C, or a SIGTERM after the first |
|---|---|---|---|---|---|
| waits for an event | handled at once (F6) | as today: `flush` | reads until the relay ends, then `flush` and the exit code, as today (F7) | the session ends; the same (F8) | as today: the process ends at once |
| writes, with its output paused | waits in the relay (F6) | as today: waits for the write | the relay keeps the events until `tail` reads (F7) | as today: nothing more until the write ends, then every event held is handled, `flush`, the exit code (F8) | as today: the process ends at once, with no `flush` |
| the session has ended, events still held | can't happen: closed | as today: `flush` | can't happen: ended | every event held is handled, with the reason of the end and its hint; the exit code as today (F8) | as today: the process ends at once |

The orders in which events come:

| Order | What happens |
|---|---|
| a message, then the `CheckpointMoved` for it, then the program ends | in the UI both, only the message, or neither: never the position alone, so nothing is delivered after the first event dropped (F7); in `tail` both, once the relay has them (F8) |
| a large event, then small ones | the small ones wait behind it, in order (F2) |
| one event larger than the bound (a `RoomList`) | taken when under the bound, then nothing until it is out (F1) |
| an event held for a room, then a new view of it | as today: the event stays before the view |

## Code

- `internal/client/relay.go` (new): `Relay`, moved from `internal/ui/run.go`
  with `relayCap` and its comment; the byte bound, a constant
  `relayBytesMax`; the size of an event.
- `internal/client/session.go`: `events` without places; the comment of
  `Events` says that its user reads it through `Relay`.
- `internal/ui/run.go`: `client.Relay`.
- `cmd/apron-tui/tail.go`: `Relay` into a channel that the loop reads beside
  its timer, until the relay has ended (F8).
- `docs/DESIGN.md`: a row in the limits table of §4.6 beside the frame
  queue's, with the constant and `TestRelayByteBound`, and what is not
  counted; §8's text on the editor (the `relay` in `run.go`) and what §8.12
  says of `tail`.
- `NOTES.md`: N17 names the relay's file. No answer changes.
- `docs/BACKLOG.md`: the entry goes.
- Tests: the relay's tests move from `internal/ui/run_test.go` to
  `internal/client/relay_test.go`, unchanged but for their package. Tests in
  `internal/ui` that start a session and read its events later rely on the
  64 places (`apronask_test.go`, `apronlink_test.go`, `apronopen_test.go`,
  `copylink_test.go`, `invite_test.go`, `seed_test.go`; the planner saw them
  fail with "no connection"): one shared helper reads the events into a large
  channel from the start, and what they check stays.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestRelayByteBound` and `TestSessionHoldsNoEvents` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | The session holds no event but the one it waits with; the moved relay tests pass with what they check unchanged: the count bound, order, one view per room, the end with the context | F1; F2; F5 | test |
| C3 | At the byte bound, taking one event out lets the session go on only once under 64 MiB; a mix of large and small events arrives whole and in order | F2 | test |
| C4 | Every kind of `Event` counts each of its strings and raw values: the test finds the kinds from the source or fails for one it does not know, and fills each field; a message with a list of many small entries counts its decoded list, one with many nested empty replies counts them, an ordinary one twice its raw JSON | F3 | test |
| C5 | Many `RoomView`s and small events of an ordinary size never reach the byte bound before the 4 096 | F3 | test |
| C6 | An event's size is worked out once, counted, not timed | F4 | test |
| C7 | `tail` with its output blocked: the session takes more than 64 further messages and still answers a ping; once unblocked, every line prints, in order | F6 | test |
| C8 | `tail` whose session ends by itself (signed out) prints every event held, then exits with today's code | F7 | test |
| C9 | `tail` interrupted with events held, once its output goes on: every line held prints, a room's first position and a `SignedIn` with `--save` among them are saved, and it returns with today's code, leaving no goroutine | F8 | test |
| C10 | The UI's relay at its byte bound returns when the context ends, delivers nothing after the first event it drops, and the session's `Run` returns too | F7 | test |
| C11 | A session that ended by itself, its last event the one that reached a bound: all is delivered; in `tail` also after an interrupt, with the reason and its hint | F7; F8 | test |
| C12 | A held status line of `tail` shows the time it is handled | F9 | test |
| C13 | §4.6's row names the constant and its test; the editor's text and N17 name the relay where it now is | F1 | design |
| C14 | An editor from the Preferences, and back, with the events of the time between | F1 | hc editor-gets-terminal.hc |
| C15 | By hand in rex against a local aprond: open the Preferences' editor (F2, e), post 200 messages of 20 KB from a second client, leave the editor after a minute; the status bar never shows a reconnect and every message is there once | F1; F2 | by-hand |
| C16 | By hand against a local aprond: `tail` in a pane, Ctrl+S, 200 short messages from a second client, Ctrl+Q after a minute; every line prints once, in order, with no reconnect line | F6 | by-hand |

## Out of scope

- The byte cap of the kept users, which has a BACKLOG entry of its own.
- Dropping or merging events other than `RoomView`, such as `RoomList`.
- Dropping `MessageApplied.Raw` for the UI, which never reads it.
- What the shell itself keeps once it has taken an event.
- A limit on what one record may take once decoded.

## Stop and ask

- Any new text on screen or in `tail`'s output.
- A state of the relay or of `tail` that the tables lack.
