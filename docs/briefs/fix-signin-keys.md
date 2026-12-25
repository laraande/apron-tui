# fix-signin-keys: one key reader and a step table for the sign-in

Agreed: 2026-12-25
Kind: fix

## Symptom

One small bug and one chore, one PR (a batch, agreed with the user on
2026-12-25). It closes these `docs/BACKLOG.md` entries:

1. "`login --token` doesn't say that a rotated token was lost".
   `directAuth` (`internal/signin/schemes.go`) signs in with the stored
   token under the token lock. When the server returns a new token and the
   save fails, it returns the save's error alone, though the stored token may
   no longer work (spec 3.2.1). Found while writing this brief: it also saves
   without looking, so it writes over an account file that a newer apron-tui
   made meanwhile, which `docs/DESIGN.md` 7.7 forbids and
   `Grant.Signed` (`--register`) refuses. Severity: low.
2. "One key reader and a step table for the sign-in".
   During a sign-in, six pieces of code in `internal/signin` take turns
   reading the keys, each with its own cancel rule, and pass what they saw on
   through flags. A `SIGINT` takes another path, by ending the context. #486
   fixed a dozen bugs, all at the handovers. The same press can still end
   differently depending on the moment it arrives, and on whether it came as
   a key or as a signal. This is PR 2 of 2; PR 1 (#653,
   `docs/briefs/fix-signin-paste-loop.md`) put the paste loop in one place.

## Reproducing test

Each fails at the brief commit. The builder may tighten them, never weaken
them. "Today" below is that commit.

### Bug 1: "`login --token` doesn't say that a rotated token was lost"

`cmd/apron-tui/token_rotation_lost_test.go`:

- `TestLoginTokenSaysRotatedTokenLost`: the account folder becomes read-only,
  or a newer account file appears, after the token was sent and before the
  reply. Only the save under the auth's lock meets either. Today the first
  prints the error alone, and the second exits 0 and changes the file.

### Bug 2: "One key reader and a step table for the sign-in"

`cmd/apron-tui/signin_signals_test.go` sends signals through the process's
router (`interrupts.route`), as `main` does, so a `SIGINT` reaches whatever
`login` diverts it to, and else ends the context:

- `TestN54_SignInKeptAfterSIGINT`: a `SIGINT` as the finish is answered.
  Today there is no kept line, and the question cancels itself.
- `TestLoginSIGINTBeforeQuestionCancelsUnasked`: a `SIGINT` after the lock
  wait, before the question. Today the question is printed, then cancelled.
- `TestN55_PressBeforeQuestionSaysSavingAndAsks`: with the only copy, a
  `SIGINT` in the lock wait (today the question cancels itself and the token
  is lost), and a key with the lock free (today no saving line).
- `TestN55_SIGTERMOpensNoQuestion`: today the question is printed.
- `TestN59_SaveErrorShownAfterSIGINT`: today only `sign-in cancelled`.
- `TestLoginTwoPressesInOneRead`: today `"\x03\x03"` counts as one press, and
  the wait goes on.
- `TestLoginSIGINTEndsPromptLine`: today `sign-in cancelled` lands on the
  prompt's line.

`internal/signin/tie_test.go`:

- `TestWaitTimeUpWithRedirectReady`: stdin ended first, then the time-up and
  a browser's redirect at the same instant, 200 times. Today `select` picks
  at random, and a run fails within the first few.

## Intended behavior

Bug 1:

- **F1** When `directAuth` sends the stored token, and the reply's new token
  can't be saved, the save's error is followed by the line `--register`
  prints (`tokenLost`), with its rules
  (`docs/briefs/fix-register-unsaved-token.md`, F1 to F5): only for a token
  that differs from the one sent (N49), on a server that offers `token`
  (N47); after `sign-in cancelled` when a press or the end came too; no token
  is ever printed.
- **F2** Before that save it checks what `Signed` checks: a newer
  apron-tui's file is not written over (`ErrNewerFile`, then F1's line), and
  after a lost lock (`ErrLockLost`: the account was removed or replaced)
  nothing is written and the error stands alone.

Bug 2. The tables below hold the outcomes; the list says what they share.

- **F3** One type, `input`, owns the keys from the start of the sign-in
  until the terminal is given back. It holds the current step, and it alone
  decides what a cancel means. Nothing else takes from the keys channel,
  except a prompt while its step is the current one. Changing step is atomic:
  under one lock, the keys already read are handled by the old step's rule,
  then the new step starts. A prompt's answer ends its step at once: a read
  after it belongs to the next step, so `y` and then Ctrl+C is a press at
  step 12 (today it is dropped), and a token typed right after `t` is still
  the token prompt's. Each wait runs under its step's own context,
  which only `input` cancels; the flow reports the end of a wait to `input`
  and gets one answer: go on, or cancelled.
- **F4** A `SIGINT` during `signin.Run` is a press, the same event as a
  cancel key, with or without a terminal, in `login` and in the UI's
  sign-in. It comes through the router's `divert`. The end of the context
  then means only that the program is ending: a `SIGTERM`, or the UI closing.
  - Diversions nest: undoing `login`'s gives the `SIGINT` back to the UI's
    sign-in, which has its own from before `Run` until `Outcome` (as today:
    a Ctrl+C there never quits the UI). Before `Run`, a `SIGINT` ends the
    sign-in's context, as today: step 1 then cancels.
  - `login`'s ends once the sign-in is cancelled, or at step 14, so more
    signals can still end a process that is stuck. A save that must finish
    comes first: the diversion and the hold stay until it has ended. That is
    an only copy's save, an addition's (9b, 13), and the save of a rotated
    stored token (4b, 5, 8b), which has no hold today, so that a second
    signal can kill the process in the middle of it.
- **F5** A press that `input` handles after the server signed in keeps the
  sign-in: the kept line, and the flow goes on, to the question or
  `--register`'s next link. Presses are counted, not flagged: each `\x03`,
  `\x04` and lone `Esc` in one read is one (`isCancelKey`'s rules for an
  `Esc` stay). The kept line uses up one press and the rest pass to the next
  step.
- **F6** The end never leaves a question open and prints no kept line. Only
  an only copy, or an addition's save, is still finished. A step that
  succeeds as the context ends is followed by no new prompt or link. A press
  and the end are handled in the order they came: a press first may print the
  kept line, and the end then decides.
- **F7** In `--register`, a press that came before a `reauthenticate` refusal
  is handled cancels at once: the refusal is not printed and no begin is
  sent.
- **F8** A save that a press or the end no longer cancels shows its error
  when it fails, not `sign-in cancelled`: in an addition (the stored token may
  be dead), with an only copy (and the lost note, as today), and in any save
  once the token lock is taken (F11).
- **F9** Before the question, with nothing to lose, a press cancels at once
  and the question is not printed.
- **F10** Before the question, with an only copy, a press prints the saving
  line, once for each save, and the question is asked and waits.
- **F11** With no question left, a press cancels until the token lock is
  taken, whether the lock was free or not. After that the account is stored.
- **F12** Every prompt left by a cancel ends its own line first. `tail`'s
  token prompt prints what it prints today.
- **F13** Without a terminal, when the time is up and stdin has ended, in
  either order, a browser's redirect that has already arrived is taken first
  (the user, 2026-12-25).
- **F14** Nothing else changes: no wording, exit code or signature that
  `cmd` uses, and `tail` and `logout` stay as they are.

**The words of the tables.** *Press*: a cancel key (`Ctrl+C`, `Ctrl+D`, a
lone `Esc`) or a `SIGINT`. *Repeat*: the first press after a kept sign-in, in
a run that is not an addition; the next one is a Press. *End*: the context
ended. *An addition*: `--register` with a stored token account
(`addsPasskey`); `--register` without one makes a new account, and is a run
like any other here. *Keys end*: stdin closed or its read failed.
*Cancelled*: `sign-in cancelled`, exit 1, no reason, nothing stored. *Only
copy*: a token in the result of a guest or token sign-in (`lost` in
`finishLogin`; N55), a rotated one included. *Lost note*: `warnLost`'s line.
*Lost line*: F1's.

A key event without a terminal can't happen outside step 7: stdin is data,
and what comes early waits for that prompt.

| Step | Press | Repeat | End | Keys end | Other keys |
|---|---|---|---|---|---|
| 1 Connect, redial | Cancelled, also if it had just connected (F4) | can't happen: nothing was kept yet | Cancelled, also if it had just connected; no question is printed (F6) | as today: goes on (`guard`) | as today: dropped (`guard`) |
| 2 Choose a scheme | Cancelled (F4) | can't happen: as step 1 | as today: Cancelled (`ask`) | as today: Cancelled (`ask`) | as today: the answer, else asked again (`ask`) |
| 3 Token prompt | Cancelled (F4) | can't happen: as step 1 | as today: Cancelled (`PromptToken`) | as today: nothing typed: Cancelled; else it is the token (`PromptToken`) | as today: the token (`PromptToken`) |
| 4a Token or guest sign-in | no answer yet, a refusal, or a result with no identity: Cancelled. Signed in: kept line, goes on (F5) | can't happen in this step: a second press passes to step 10 or 12 (F5) | Cancelled; signed in with an only copy: goes on to 10b or 12b (F6) | as today: goes on (`guard`) | as today: dropped (`guard`) |
| 4b the same with the stored token, under the token lock | in the lock wait: Cancelled; then as 4a. Signed in and the save failed: Cancelled, lost line (F1) | as 4a | as 4a; the save failed: Cancelled, lost line (F1) | as 4a | as 4a |
| 5 An addition: sign in with the stored token | Cancelled, also if it signed in; a new token is saved first, and a failed save adds the lost line (F4) | can't happen: an addition has none, every press acts (F5) | as Press; no further line of the addition is printed (F6) | as today: goes on (`guard`) | as today: dropped (`guard`) |
| 6 Start the page sign-in | Cancelled, whatever the answer (F4) | can't happen but in an addition; there it is a Press (F5) | as today: Cancelled (`round`) | as today: goes on (`guard`) | as today: dropped (`guard`) |
| 7 Wait for the redirect | Cancelled (F4) | as step 6 | as today: Cancelled (`attempt`) | as today: a terminal with nothing typed: Cancelled; piped: the listener goes on until the time is up (F13); else what was typed is the paste (`attempt`) | as today: the paste; Enter starts a new attempt once the time is up or after an old address (`attempt`) |
| 8 Finish | no answer, a refusal (F7), or no identity: Cancelled. Signed in: kept line, goes on (F5) | as 4a | Cancelled; an addition, signed in: goes on to step 9 or 13 (F6) | as today: goes on (`guard`) | as today: dropped (`guard`) |
| 8b the same on a new connection, in an addition: the stored token signs in first | as step 5 until the finish is sent, then as 8 (F4) | as 4a | as step 5, then as 8 (F6) | as today: goes on (`guard`) | as today: dropped (`guard`) |
| 9a An addition, before the new link, no new token | Cancelled at once; as the lock is taken too (F4) | can't happen: every press acts (F5) | as today: Cancelled (`add`) | as today: goes on (`lockWithKeys`) | as today: dropped (`lockWithKeys`) |
| 9b the same, with a new token | saving line, saved, then Cancelled; a failed save shows its error (F8) | can't happen: as 9a | as Press (F8) | as 9a | as 9a |
| 10a Save, a question may follow | Cancelled at once, no question (F9); no question needed after all, once the lock is taken: stored (F11) | dropped (F5) | as Press (F6) | as today: goes on; the question is then a no (`askReplace`) | as today: dropped (`lockWithKeys`, `askReplace`) |
| 10b the same, with an only copy | saving line, goes on, the question is asked (F10); the save fails: its error, lost note (F8) | dropped, no line (F5) | saving line, goes on; a question would be needed: not opened, Cancelled, lost note; else stored (F6) | as 10a | as 10a |
| 11 Replace question | as today: Cancelled; only copy: and the lost note (`finishLogin`) | a Press: it was seen with the question open (F5) | as today: as Press (`askReplace`) | as today: a no (`askReplace`) | as today: `y` or `Y`, alone or with Enter: yes; else a no (`isYes`) |
| 12a Save, no question left | Cancelled until the lock is taken; after that stored, or the save's error (F8, F11) | dropped (F5) | as Press (F6) | as today: not read (`stopKeys`) | as today: left for the UI or the shell (`stopKeys`) |
| 12b the same, with an only copy | saving line, stored; a question would be needed on a terminal: Cancelled, lost note (F10); the save fails: its error, lost note (F8) | dropped, no line (F5) | as Press (F6) | as 12a | as 12a |
| 13 An addition, passkey added | as today: "The passkey was added; ..." line, the save finishes; if it fails, its error (`finishAdd`) | can't happen: as 9a | as today: as Press (`finishAdd`) | as today: goes on (`lockWithKeys`) | as today: dropped (`lockWithKeys`) |
| 14 Done: the last lines, `servers.toml` | nothing; a `SIGINT` goes where it went before the sign-in (F4) | as Press (F4) | as today: nothing (`finishLogin`) | as 12a | as 12a |

- **Without a terminal nobody can be asked.** Where a question would be
  needed (another user's account, or a file that does not read), the save
  ends as today with its `--replace` lines, and the lost note for an only
  copy, also after a press or the end that did not cancel (`finishLogin`).
- **Signed in, but nothing to store** (`accountFor`'s reason): as today it
  fails with the reason, exit 1, after the kept line if a press came. More
  presses and the end change nothing: there is no step 10 or 12.
- **An addition whose sign-in was another user's:** at step 8 a press prints
  the kept line, then the error, as after a key today; the end cancels. After
  the registration `finishAdd` fails with its line, whatever came (N57).
- **A lone `Esc` that a prompt still holds** (its 100 ms not over) is no press
  yet: when the browser's redirect or the time limit comes first, it is
  dropped, as today.
- **An addition gives the terminal back only at the end**, as today: at its
  step 14 keys are read and dropped, and a press does nothing.
- A press that comes with an answer in one read at step 11 wins, as today.
- After a cancel, a press changes nothing more: one outcome, printed once.
- A key read while a prompt's line is being printed counts as typed at the
  prompt. No program can tell it from a fast answer (planner, 2026-12-25).
- In every other run the terminal is given back at the start of step 12, as
  today, after the keys already read are handled by step 12's rule.

What the server does, by step. A press counted in the step wins over all of
these except "signed in":

| Step | Refused | Connection lost | Time limit |
|---|---|---|---|
| 1 | as today: fails with the reason (`dial`) | as today: fails with the reason (`dial`) | as today: fails (`dial`) |
| 2, 3 | can't happen: nothing was sent | as today: noticed after the answer: step 1 (`dead`) | can't happen: the prompts have none |
| 4a, 4b, 5 | as today: fails with the server's message (`direct`, `signInStored`) | as today: fails (`direct`, `signInStored`) | as today: fails, the lock wait's too (`directAuth`) |
| 6 | as today: the next page, else fails (`begin`) | as today: fails (`begin`) | as today: fails (`begin`) |
| 7 | as today: declined, failed or wrong issuer fails; another fault is shown (`fromBrowser`) | as today: noticed at step 8 (`silent`) | as today: Enter starts a new attempt; stdin ended: fails, but a redirect that is there is taken (F13) |
| 8 | as today: fails; `reauthenticate` in `--register`: a passkey sign-in first (`add`; N59) | as today: sent once more, unless it already went out on a new connection, then fails (`round`; N54) | as today: fails, says the code may be used (`finishErrorFor`) |
| 8b | as step 5, or the stored account is another user's now: fails (`redial`) | as today: fails (`redial`) | as today: fails; it says the code may be used only if the code was sent (`round`) |
| 9a, 9b, 10a, 10b, 12a, 12b, 13 | can't happen: nothing is sent | can't happen: the connection is not used | as today: the lock is busy: fails; only copy at 10b, 12b: lost note (`finishLogin`) |
| 11, 14 | can't happen: nothing is sent | can't happen: the connection is not used | can't happen: they have none |

In `--register`'s first passkey sign-in, a step 6 that fails goes on to the
registration, as today (`add`; N59).

## Code

- Commits, in this order: bug 1 (F1, F2); bug 2 (F3 to F14), with DESIGN;
  then `docs(notes)`.
- `internal/signin/schemes.go`: `directAuth` (F1, F2). `tokenLost` is
  printed by `signIn` (`internal/signin/run.go`) already.
  `internal/auth/store.go`: `Held.holds` is not exported; the builder picks
  how `directAuth` asks (an exported method, or one save that checks).
- `internal/signin/input.go` (new): `input`, the steps and the table (F3,
  F5). These go: `keyCancel`, `guardCancel`, `replaceCancel`, `keepToken`,
  `asking`, `answered`, `keysRead`, `lockKey`, `pressed`, and the functions
  `guard`, `lockWithKeys`, `keptAfterKey` and `cancelsBeforeQuestion`.
  `isCancelKey` stays for a read that holds a press.
- `internal/signin/run.go`: `Options` gets how to divert a `SIGINT` (F4);
  nil means that none comes. `cmd/apron-tui/login.go` sets it to
  `interrupts.divert`. `cmd/apron-tui/signals.go`: an undone diversion
  restores the one before it, and undoing twice does nothing more.
  `cmd/apron-tui/signin_ui.go` keeps its own diversion as it is.
- `PromptToken` returns at the context's end without a new line, and `tail`
  prints it: `readToken` prints it for the sign-in (F12).
- `internal/signin/wait_test.go` and the reproducing test build a
  `pageSignIn` with `env`, `e`, `addr`, `keys` and `raw`, and call
  `wait(ctx, ext, l)` with no `input` started: these names and that signature
  stay.
- The test hooks in `Env` keep their meaning. `KeyRead` is called only for
  keys read outside a prompt. `AfterLockWait` still gets the keys channel. A
  new hook is fine where a cell can't be reached otherwise (F7: between the
  refusal and its handling; F11: before the lock is taken).
- Existing tests: `TestLoginGuardLeftoverCancelKeyIsNotReplaceCancel`
  (`internal/signin/signin_test.go`) calls `guard` and sets `keyCancel`
  itself. It is rewritten: the same three keys and the same result, driven
  through `input` (agreed 2026-12-25). No other existing test changes. Those
  that end the context "as a `SIGINT`" now test End; read against the table,
  their results hold. Their comments that say SIGINT are corrected.
- `docs/DESIGN.md` 7.1: the first table and its words, in place of "Three
  cases are not a plain cancel"; 7.3 step 7: the keys' watcher is now
  `input`, and F13. Comments and docs that name a removed function change.
- `NOTES.md`: N54 (F5 for a `SIGINT`), N55 (F6, F10), N59 (F7, F8), with the
  tests in their lists and Tracker rows.
- `docs/BACKLOG.md`: each entry goes in its own bug's commit.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | The test of bug 1 and the eight of bug 2 fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | `login --token` with the stored token, a save that fails: no lost line when the reply has no token, repeats the one sent, or `token` is not offered | F1 | test |
| C3 | The same with a press, and with the end, as the save fails: `sign-in cancelled`, then the lost line | F1 | test |
| C4 | The account folder removed after the token was sent (a lost lock): the lock's error alone, nothing written | F2 | test |
| C5 | A table test runs every cell of the first table that is an outcome, each press both as a key and as a `SIGINT` with one expected result; a second test fails when a step or an event of the code is missing from it | F3 | test |
| C6 | A source test: in `internal/signin`, only `input`'s file and the prompts (`ask`, `pasteInput`, the replace question) receive from the keys channel | F3 | test |
| C7 | Steps change while keys, signals and the end arrive from other goroutines, many times under `-race`: each press is handled in exactly one step, none is lost but an `Esc` a prompt still held | F3 | test |
| C8 | Nested diversions: undoing the inner one restores the outer; undoing out of order or twice never restores one that was undone | F4 | test |
| C9 | In the UI's sign-in, a `SIGINT` after the server signed in is kept and the question asked; one after `Run` returned and before `Outcome` does not end the program | F4 | test |
| C10 | In `login`, after a cancel while something still blocks, a further `SIGINT` reaches the router's own action, not the sign-in | F4 | test |
| C11 | Without a terminal, a `SIGINT` at steps 1, 4a, 7, 8 and 12a: as the table says, and stdin is not read before step 7 | F4 | test |
| C12 | `"\x03\x03"` in one read as the server signs in: the kept line once, the second is the Repeat and is dropped, the question is asked | F5 | test |
| C13 | A `SIGTERM` at steps 4a, 8, 10a, 10b, 12a and 12b: no kept line, no question, and only an only copy or `--register`'s save is finished | F6 | test |
| C14 | `--register`, a press as the `reauthenticate` refusal arrives: cancelled, the refusal is not printed, no second begin is sent | F7 | test |
| C15 | `--register`, a save that fails after a key, a `SIGINT` and a `SIGTERM`: each shows the save's error | F8 | test |
| C16 | An unreadable account file at step 10a: a press cancels without the question, and at 10b the question is asked | F9 | test |
| C17 | A guest's only copy: the guest's saving line once for two presses, then the question | F10 | test |
| C18 | No question left, the lock free: a press before the lock is taken cancels and stores nothing; one after it stores the account, exit 0 | F11 | test |
| C19 | A `SIGINT` at the scheme question, the token prompt, the redirect prompt and the replace question: `sign-in cancelled` on a line of its own, no empty line added; `tail`'s token prompt prints as before | F12 | test |
| C20 | The tie at the time-up with a declined redirect fails with its reason, and with one that holds no code shows that, then fails with the time-up line | F13 | test |
| C21 | The existing tests of `internal/signin`, `internal/auth` and `cmd/apron-tui` pass with no change but `TestLoginGuardLeftoverCancelKeyIsNotReplaceCancel` | F14 | test |
| C22 | `y` at the question and Ctrl+C in the next read: with nothing to lose Cancelled, with an only copy the saving line and stored; `t` and a token in the next read: the token is taken | F3 | test |
| C23 | A press, then a save that fails, at 10b, 12b and 13, and at 12a once the lock is taken: the save's error, with the lost note for an only copy | F8 | test |
| C24 | A second `SIGINT` and a `SIGTERM` while a rotated stored token is saved (4b, 5, 8b) do not kill the process | F4 | test |
| C25 | `--register` with no stored account, and a page sign-in with nothing to store: a press as the server signs in, and one more, end as the brief says | F5 | test |
| C26 | Without a terminal, an only copy over another user's account, a `SIGINT` and a `SIGTERM` in the lock wait: the `--replace` line and the lost note | F6 | test |
| C27 | An addition's redial that signs in with the stored token: a press and the end in its lock wait cancel | F4 | test |
| C28 | The end as the dial, and as the addition's stored sign-in, succeeds: Cancelled, with no question or link printed | F6 | test |
| C29 | An addition whose passkey sign-in is another user's, with a press as it is answered: the kept line, then the error, nothing changed | F5 | test |
| C30 | N54, N55 and N59 say what F5 to F8 and F10 decide; their Tests lists and Tracker rows name the new tests | F5 | notes N54 |
| C31 | N55 names `TestN55_PressBeforeQuestionSaysSavingAndAsks` and `TestN55_SIGTERMOpensNoQuestion` | F10 | notes N55 |
| C32 | N59 names `TestN59_SaveErrorShownAfterSIGINT` | F8 | notes N59 |
| C33 | DESIGN 7.1 holds the first table and its words, the same as this brief's outcomes; 7.3 step 7 has F13 | F3 | design |
| C34 | By hand in rex, `apron-tui login` against a local aprond with an isolated `XDG_STATE_HOME`: `Esc` at the redirect prompt; from a second pane `kill -INT` at the redirect prompt; then a guest sign-in over a stored account with `Ctrl+C` at the question. Each says `sign-in cancelled` on its own line, `echo $?` prints 1, and the shell's own keys work after it | F12 | by-hand |
| C35 | By hand in rex, the UI's sign-in: `Ctrl+C` at the redirect prompt, three times fast. The UI comes back with `sign-in cancelled` and does not quit | F4 | by-hand |

## Out of scope

- The questions before the sign-in starts (`ws://`, a piped
  `--token-stdin`), which read the terminal in its usual mode.
- A second replace question (still not asked), and the wording of any line.
- A Ctrl+C right after a paste's end marker in the same read: lost, as today.
- The browser settings of the UI's sign-in (its own BACKLOG entry).
- The lost line after `--register`'s other saves (steps 9b and 13): the
  save's error stands alone, as today.

## Stop and ask

- An existing test, other than the one named, that can't pass unchanged.
- A cell of the first table that the code can't do as written.
- Any change to `internal/auth/paste.go`, or to what `tail` prints.
