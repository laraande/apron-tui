# fix-tail-save-unreadable: `tail --save` writes over an account file it cannot read

Agreed: 2026-12-15
Kind: fix

## Symptom

Two bugs in docs/BACKLOG.md Bugs, fixed together because both live in
the same branch of `Grant.Signed` (`internal/auth/store.go`) and in the
same check before connecting in `tailWith` (`cmd/apron-tui/tail.go`):

1. **`tail --save` writes over an account file it cannot read.** Without
   `--replace`, `tail --save` signs in and saves over an account file
   that does not read: one that is not valid (hand-edited, cut short), or
   a good one refused as unsafe (mode not 0600, another owner, a
   symlink). `login` refuses all of these before connecting
   (`login.go`, the `store.Load` after `stateDir`). `tail --save` refuses
   only a newer file's format (`tail.go`, the `ErrNewerFile` check in the
   `given != nil && *save` case). Under the lock, `Signed` asks "another
   user's account?" only when the stored file reads cleanly
   (`err == nil && ok`), so a read error counts as no account and the
   other-user check is skipped. Found by the code review of
   `fix/save-keeps-passkey` (2026-12-10, CR3), on code in `main`.
   Severity medium: a good file with the wrong mode (copied from another
   machine) is lost without a word, and with it the stored account,
   which may be another user's; a guest's token is its only way back in.
2. **`tail --save` refuses to replace a stored guest without a token.**
   With a tokenless guest stored (one that can never sign back in),
   `tail --token-stdin --save` as another user keeps the guest, warns
   "not saved: the stored account of this server is guest_1's", and
   keeps the new token for this run only. `login` replaces such a guest
   without asking (`replaceable` in `cmd/apron-tui/login.go`, decision
   D1; docs/DESIGN.md §7.2). Found by the same reviews. Severity low.
   The user decided on 2026-12-10 that `tail --save` follows `login`
   here, and on 2026-12-15 that it is fixed in this branch.

The fix also brings `loadAccount` in `cmd/apron-tui`, which `login` and
`tail` both use to read an account file before connecting: the
2026-12-10 repo health review's recommendation 1
(docs/health/2026-12-10-m2.4.md), accepted for this fix; the rest of
that recommendation (`resolveServer`, `openDebug`, `checkName`,
`persist.OpenPositions`) is the later refactor in docs/PLAN.md Next,
step 3, not this fix.

## Reproducing test

These fail at the brief commit:

- `TestTailSaveRefusesUnreadableAccount` (`cmd/apron-tui/token_test.go`):
  a good account of bob's is stored, then broken in three ways (invalid
  JSON for version 1, mode 0644, a symlink to the good file elsewhere);
  `tail --token adas --save <addr>` must exit 1 before the fake server
  sees any request (`waitRefused` fails the test on the first hit),
  name the file's path, print `tail: --save --replace writes over it`
  as its own line, and leave the file (and the link) as it was. Today
  it connects. Two more cases: a server directory of mode 0755, with
  `--save` and with `--save --replace`, is refused before connecting
  with the directory's path and *without* the hint (`--replace` cannot
  help there). Today both connect.
  ```
  token_test.go:685: tail connected before it refused; stderr:
  ```
- `TestTailSaveReplacesTokenlessGuest` (`cmd/apron-tui/token_test.go`):
  a stored `{scheme guest, user_id guest_1, passkey true}`;
  `tail --token adas --save` signs in as ada and must store ada's
  account (scheme token, token adas, no passkey note, N59), print
  "stored the account", and print neither "not saved" nor `--replace`.
  The "with token" case (a guest_1 account with a token) is still kept
  with the other-user warning; it passes today.
  ```
  token_test.go:765: stderr: ... tail: warning: not saved: the stored account of this server is guest_1's ...
  ```
- `TestSavingKeepsUnreadableAccount` (`internal/auth/store_test.go`):
  the same three broken files, made **after** `Acquire`, so that
  `Signed` under the lock is the code that meets them (the check before
  connecting cannot hide the case). Without replace, `Signed` returns
  the read error, the credentials become ephemeral, and the file (and
  the link) is unchanged. With replace, `Signed` returns nil and ada's
  account is stored, a link replaced by the file and its target
  unchanged (these replace cases pass today).
  ```
  store_test.go:683: Signed = nil; want the read error
  ```
- `TestSavingReplacesTokenlessGuest` (`internal/auth/store_test.go`):
  `Saving(..., replace false)` over a stored tokenless guest: a token
  sign-in as ada is stored, the guest's passkey note dropped (N59); a
  guest sign-in on a server that does not offer `token` is stored as
  guest_2 with scheme guest and no token (N47). A token account of
  guest_1 is still refused with `*OtherUserError` (passes today).
  ```
  store_test.go:755: Signed = the stored account of this server belongs to another user (guest_1)
  ```

Also in the brief commit, passing today and kept passing:
TestTailSaveReplaceWritesOverUnreadable (`--save --replace` writes over
each of the three broken files, a link and never its target). The
builder may tighten these tests, never weaken them.

## Intended behavior

- **F1** `tail --save` without `--replace` refuses, before connecting
  and with exit 1, an account file that does not read for any reason
  other than being newer: invalid, unsafe (mode, owner, symlink, not a
  regular file), unreadable or too large. The first line is the same
  error `login` and plain `tail` print for that file, prefixed
  `tail: ` (the path is in it). Then one more line, exactly:
  `tail: --save --replace writes over it`
- **F2** `tail --save --replace` writes over such a file (a symlink is
  replaced by the file; its target is never written). A newer file is
  still refused with and without `--replace`, with no hint line and no
  `logout` in the message (docs/DESIGN.md §7.7, TestTailNewerAccountFile
  unchanged).
- **F3** A state, servers or server directory that is unsafe is refused
  before connecting with exit 1 and its path, with or without
  `--replace`, and without the F1 hint line.
- **F4** Under the token lock, `Grant.Signed` of `Saving` credentials
  treats a stored file that does not read as it treats another user's
  account: without replace it writes nothing, returns the read error,
  and the credentials become ephemeral (the result kept in memory); with
  replace it saves. This is the race after the check before connecting;
  the user sees the existing warning, unchanged:
  ```
  tail: warning: the new token could not be saved (<error>); it is kept for this run only
  ```
  `Acquire` keeps refusing only a newer file.
- **F5** A stored guest without a token (scheme `guest`, no token) is
  replaced by `tail --save` without `--replace`, as `login` replaces it
  (D1). One rule decides "replaceable" for `login`, the UI sign-in and
  `Saving`: today's `replaceable` moves to `internal/auth` and all three
  use it. A stored account with a token, guest or not, is still refused
  without `--replace` (docs/DESIGN.md §7.6).
- **F6** `loadAccount` in `cmd/apron-tui` is the one way `login` and
  `tail` read the account file before connecting; `login`'s behavior and
  messages do not change (its tests pass unchanged).

## Code

- `cmd/apron-tui`: a new `loadAccount` (in its own file or `servers.go`,
  the builder's choice) used by `login` and by `tail` (both the stored
  and the `--save` case); `tail.go` prints the F1 hint (F1–F3, F6).
  Telling a file error (F1, passed over by `--replace`) from a directory
  error (F3, never) is the builder's design; `persist.CheckServerDir`
  already checks the directories alone.
- `internal/auth/store.go`: `Signed` handles a read error under the
  lock (F4) and asks the shared replaceable rule (F5); the rule moves
  from `cmd/apron-tui/login.go` (F5).
- `cmd/apron-tui/login.go`, `cmd/apron-tui/signin.go`: use the moved
  rule (F5) and `loadAccount` (F6).
- Docs: README.md "tail" (the `--save` paragraph after the sign-in
  table) says that a stored guest without a token is replaced, and that
  `--replace` also writes over an account file that does not read;
  docs/DESIGN.md §7.6 "Replacing another user's account" and §8.12 say
  the same, citing this brief; docs/BACKLOG.md loses both Bugs entries.
- Tests: the four reproducing tests and
  TestTailSaveReplaceWritesOverUnreadable. Existing tests that pin
  today's guest refusal by `Saving`, if any, change with F5 only.
- No NOTES.md change: no new spec question, and no `TestNxx_` pin (N47
  and N59 are reached by existing interim answers, checked in C6).

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | The four reproducing tests fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test TestTailSaveRefusesUnreadableAccount; test TestTailSaveReplacesTokenlessGuest; test TestSavingKeepsUnreadableAccount; test TestSavingReplacesTokenlessGuest |
| C2 | `tail --save` refuses an invalid, a 0644 and a symlinked account file before connecting, exit 1, the path and the exact hint line; the file unchanged | F1 | test TestTailSaveRefusesUnreadableAccount |
| C3 | `--save --replace` writes over each, a link replaced and its target unchanged; a newer file refused with and without `--replace`, no hint, no `logout` | F2 | test TestTailSaveReplaceWritesOverUnreadable; test TestTailNewerAccountFile |
| C4 | An unsafe server directory is refused before connecting with and without `--replace`, its path named, no hint line | F3 | test TestTailSaveRefusesUnreadableAccount |
| C5 | Under the lock, a file broken after `Acquire` is kept without replace (error returned, credentials ephemeral) and written over with replace | F4 | test TestSavingKeepsUnreadableAccount |
| C6 | A tokenless guest is replaced without `--replace`; its passkey note goes (N59); a guest result on a server without `token` is stored as a guest without the token (N47); an account with a token is still refused | F5; N59; N47 | test TestSavingReplacesTokenlessGuest; test TestTailSaveReplacesTokenlessGuest |
| C7 | One replaceable rule in `internal/auth`, used by `login`, the UI sign-in and `Saving`; no copy left in `cmd/apron-tui` | F5 | test |
| C8 | `login` reads the account through `loadAccount`; its tests pass unchanged (an unsafe or invalid file still refused before connecting, same words) | F6 | test |
| C9 | README "tail" `--save` paragraph updated (tokenless guest replaced; `--replace` writes over an unreadable file) | F1; F5 | readme |
| C10 | DESIGN §7.6 and §8.12 state both rules, citing this brief | F2; F5 | design |
| C11 | Both docs/BACKLOG.md Bugs entries removed | F1; F5 | test |
| C12 | `make conform` passes: the sign-in paths changed | F6 | by-hand make conform, both modes (docs/CONFORMANCE.md) |
| C13 | By hand against a local aprond, in a rex shell pane, before starting tail: store an account with `login`, `chmod 644` its account.json, then run `tail --token-stdin --save <addr>`; it exits at once with the path and `tail: --save --replace writes over it`, and `echo $?` prints 1; `ls -l` shows the file unchanged | F1 | by-hand |

## Out of scope

- The rest of the health review's recommendation 1 (`resolveServer`,
  `openDebug`, `checkName`, `sanitize.HasControl`,
  `persist.OpenPositions`): the refactor after this fix (docs/PLAN.md
  Next, step 3). `loadAccount` only.
- `login` taking `--replace` over an unreadable file: `login` keeps
  refusing it; `apron-tui logout` removes it, as its message says.
- The UI's sign-in (M2.3d) beyond using the moved replaceable rule.
- A warning or hint for the race in F4 beyond today's warning text.

## Stop and ask

- If telling a file error from a directory error (F1 vs F3) seems to
  need a change to `internal/persist`'s errors beyond adding a new
  sentinel or helper: leave F3 undone and return the question.
- If any existing `login` or UI sign-in test would have to change its
  expected words or exit code (F6 says none does): leave it and return
  the question.
- If an existing test pins the refusal of a tokenless guest by `Saving`
  or `tail --save`: that is the behavior F5 changes; change it, and name
  it in the run's report.
