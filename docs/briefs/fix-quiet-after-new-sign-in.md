# fix-quiet-after-new-sign-in: a server stays paused after a new sign-in

Agreed: 2026-12-27
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "A server stays paused here after
you sign in to it again".

You pause a server, or set `dnd`, and are signed out of it. The pause or
the `dnd` ends elsewhere, and you sign in again from inside apron-tui, as
the same user or another. The status bar and the Preferences still say
`paused` or `dnd`, and the unread record and the window title count
nothing from that server. The bell rings as it should.

The sign-in starts a new session, which `Shell.connect`
(`internal/ui/signin.go`) puts in the old one's place. A new session
starts from "nothing silenced" and sends `Quiet` only when that changes
(`sendQuiet`, `internal/client/bell.go`), so with nothing silenced it
sends none. `connect` clears much of what the old session said, but not
`server.quiet`.

Your chosen status has the same fault, found while writing this brief:
`setStatus` (`internal/client/status.go`) sends `YourStatus` only on a
change from "not known", so when the new sign-in's `you` carries no
`status`, `server.status` and `server.statusKnown` keep the old one: the
heading says `dnd` for a user who never set it. aprond sends a status at
each sign-in, so it does not show there.

A room's own mute has no such fault: a sign-out drops the rooms, and
`syncStatus` (`internal/ui/record.go`) drops their scopes with them.

Found by the brief of M3.11a (2026-12-27), by reading the code;
reproduced for this brief against aprond: a new guest on a restarted
server sees `paused`. Severity medium: unread mentions are missing from
the record with no error, until a restart or a new pause that ends.

## Reproducing test

Both are in `internal/ui/quietsignin_test.go`, each as the same user and
as another. They run a real session against the fake server through
`connect`, after a server that was silenced ended signed out. Each fails
at the brief commit.

`TestQuietForgottenAtNewSignIn`, for a pause and for `dnd`:

```
quiet {On:true ... Paused:true} after the sign-in, want none
the status bar says "paused", want nothing
```

`TestStatusForgottenAtNewSignIn`, with a `you` that carries no `status`:

```
status "dnd", known true, want not known
```

The new session must be Live when they look: before that, no `Quiet`
could have come in any case (N102). The helper `signInAgain` fails the
test if it is not. The builder may tighten them, never weaken them.

## Intended behavior

- **F1** When a new session takes a server's place (`connect`), the UI
  forgets the pause and the `dnd` the old session told it. What the new
  session sends is all that counts.
- **F2** It forgets your chosen status too: not known until the new
  session says one.
- **F3** From then until the new session is Live, the Preferences say
  `Not known until the connection is live.` for that server, not
  `notifications on`: the mutes come after the sign-in with no end
  marker (N102). Before the new session's sign-in is in, too. A server
  this run never signed in to says `Not known until signed in.` until
  its first sign-in is in, as today.
- **F4** A pause or `dnd` still in force on the server shows again once
  the new session is Live, as at a start.
- **F5** A reconnect within one session is as today: the last pause and
  `dnd` (`Quiet`) stay until Live (N102), and your chosen status changes
  as soon as the server says so. So is a server that is signed out, until you
  sign in again; and so is a sign-in that ends with no session to take
  over, where `connect` keeps the old one.

No new words on screen.

What a server says of your pause and status, by the state of its session:

| State | Status bar, record | Preferences |
|---|---|---|
| Signed out, no new sign-in yet | the old values, as today | `Not known until signed in.`, as today |
| New session, its sign-in not in: connecting or in Backoff | nothing silenced, no status (F1, F2) | `Not known until the connection is live.` (F3); never signed in to in this run: `Not known until signed in.`, as today |
| New session, signed in, never Live yet: listing, or dropped and in Backoff | nothing silenced; the status its `you` carried | `Not known until the connection is live.`, as today |
| New session, Live | what the new session sent (F1, F4) | the same values |
| New session that ends signed out itself | nothing silenced if it was never Live, else its own last values | `Not known until signed in.`, as today |
| New session Closed for good before its sign-in (rare) | nothing silenced, no status | as in the second row, for the rest of the run |
| The same session reconnects | the last `Quiet` until Live; the status as the server says it, as today (F5) | as today |

Two effects last a moment, and nothing waits to avoid them:

- With a pause still in force, an unread count may show, and the
  Preferences may say `on`, between Live and the pause's `Quiet`. N102
  accepts that at a start or a sign-in; the stale pause hid it here.
- With every server paused, the status bar says `paused (1 of 2)` from
  the new sign-in until that server's pause is told again.

## Code

- `internal/ui/signin.go`, `connect`: where the new session is put in
  place, past the return that keeps the old one, clear `quiet`,
  `status` and `statusKnown`, and set `scopesKnown` false (F1 to F3).
  Nothing changes in `internal/client`.
- `internal/ui/quietsignin_test.go`: the tests of the checklist, with
  `signInAgain`: its `before` runs between the sign-in and Live, its
  `notes` are the mutes the server sends after the `auth` result.
- `handcheck/fix-quiet-after-new-sign-in.hc`: new, as below. Its last
  check fails without the fix (tried on 2026-12-27).
- NOTES.md, N102: its interim says that a new session, after a sign-in
  from the UI, keeps nothing of the old one's; its Tests list and its
  Tracker row name the F4 test.
- docs/DESIGN.md: the sign-in from the UI (the paragraph that says it
  starts a new session), 8.11's "Status record" row and 8.14's "Each
  server", where they say which values stay until Live.
- docs/BACKLOG.md: remove the entry.

```text
# fix-quiet-after-new-sign-in: a pause and a dnd that the server no longer
# has are gone once you sign in to it again from inside the UI. aprond
# restarts with nothing in it and refuses the stored token, so the account
# is signed out; the sign-in is then as a new guest, another user, of whom
# the server says no pause and no status.

me    email me@hc.test
room  "ops" by me

check "a pause and Do not disturb show in the status bar and on the heading"
  start
  see   "#ops"
  key   esc left
  see   "ROOMS" in bold
  key   k
  key   s 2
  see   "· dnd"
  key   ,
  see   "Preferences"
  key   p
  see   "4  Until I resume"
  key   4
  key   esc
  see   "paused"

check "server restart signs the account out"
  server restart
  see   "signed out"

check "after a sign-in as a guest nothing says paused or dnd"
  key   i enter
  see   "Sign in with:"
  type  "g"
  see   "[y/N]"
  type  "y\n"
  see   "signed in as"
  see   "#General"
  see-not "paused"
  see-not "dnd"
```

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | The two reproducing tests fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test TestQuietForgottenAtNewSignIn, TestStatusForgottenAtNewSignIn |
| C2 | A mention unread in the new session is counted by the record after an old pause (`statusCounts`) | F1 | test |
| C3 | The server sends a pause, or `dnd` in `you`, at the new sign-in: once Live, `quiet` holds it and the status bar says it, as the same user and as another | F4 | test |
| C4 | On a server signed in to before, the Preferences say `Not known until the connection is live.` after `connect` and before the sign-in, and between the sign-in and Live | F3 | test |
| C5 | A reconnect of the same session, silenced, keeps `quiet` until Live; a `connect` with no session to take over keeps `quiet` and the status | F5 | test |
| C6 | The scenario passes: a pause and `dnd` set, signed out, signed in as a new guest, nothing says `paused` or `dnd` | F1, F2 | hc handcheck/fix-quiet-after-new-sign-in.hc |
| C7 | N102's interim, Tests list and Tracker row are current | F4, F5 | notes N102 |
| C8 | DESIGN says what a new session starts from | F1, F3 | design |
| C9 | The BACKLOG Bugs entry is removed | F1 | by-hand read the diff |

## Out of scope

- What a signed-out server says of a pause before you sign in again.
- When the session sends `Quiet` and `YourStatus` (`internal/client`).

## Stop and ask

- If an existing test must change.
- If a state other than these four fields turns out to be kept from the
  old session: say which, and leave it.
