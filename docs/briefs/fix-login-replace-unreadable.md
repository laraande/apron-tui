# fix-login-replace-unreadable: `login` cannot get past a bad account file

Agreed: 2026-12-15
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "`login` cannot get past an
unreadable account file, even with `--replace`".

With an `account.json` that does not read (invalid, too large, or
unsafe: mode 0644, another owner, a symlink),
`apron-tui login --replace <addr>` exits 1 before connecting:
`readAccount` (`cmd/apron-tui/login.go`, after `resolveServer`) refuses
any error. A sign-in from the UI (the welcome screen or `/add-server`)
runs `login`'s code (`cmd/apron-tui/signin_ui.go`) and is refused the
same way. On a terminal there is no way through either: past that
first check, `saveAccount` stops on `h.Load()`'s error under the token
lock, so the replace question is never asked, though `mayAskReplace`
already counts a read error as "may ask". Only an invalid file's error
names `logout`; an unsafe or too-large file's names no way out.
Meanwhile `tail --save --replace` writes over such a file
(docs/briefs/fix-tail-save-unreadable.md), and docs/DESIGN.md §7.6
says an account file that does not read is treated like another user's
account. Found by the M2 code review (2026-12-15, `cmd`). Severity low:
a damaged file only, and `logout` gets past it.

The Fix the entry names: with the accepted `loadAccount` set-up
(already on `main`, `cmd/apron-tui/account.go`), `--replace`, or a yes
to the replace question, writes over an unreadable file, as `tail
--save` does; otherwise the error says to run `logout`. The user chose
this fix for the M2 review's step 4 on 2026-12-15.

## Reproducing test

These fail at the brief commit (`cmd/apron-tui/login_test.go`):

- `TestLoginReplaceWritesOverUnreadable`: a good account of bob's,
  broken four ways (`unreadableAccount`: invalid, mode 0644, over the
  size limit, a symlink to the good file elsewhere); `login --replace`
  without a terminal must reach the server (`mustConnect` fails at once
  if login exits first), sign in as ada with a passkey, exit 0 and
  store ada's account; a link's target is never written. Two more
  cases, a newer file with and without `--replace`, pass today and
  must stay so: refused before connecting, exit 1, no `--replace` and
  no `logout` in the output, the file unchanged.
  ```
  login_test.go:1709: login exited 1 before connecting:
  ```
- `TestLoginAsksOverUnreadable`: the same four files on a terminal,
  no flag: login connects, signs in, prints the question (F2) naming
  the file's path, and `y` writes ada's account over it; `n` (invalid)
  and Enter (mode) keep the file as it was, a link stays a link, exit
  1 and the F3 line.
  ```
  login_test.go:1771: login exited 1 before connecting:
  ```
- `TestLoginRefusesUnreadableWithoutTerminal`: without a terminal and
  without `--replace`, each of the four is refused before connecting
  (exit 1, the path, the file unchanged) with the F4 line; with
  `--register` (mode) and `--register --replace` (invalid), with the
  F5 line. Today the hint lines are missing.
  ```
  login_test.go:1836: exit 1, want "login: --replace writes over it, or apron-tui logout ws://127.0.0.1:49811/ removes it.\n":
  ```
- `TestSaveAccountUnreadableUnderLock`: `saveAccount` itself meets the
  four broken files (they are broken after `storeAccount`, with no
  check before it, so the lock path is the code under test). With no
  ask callback it returns an error and the file is unchanged; with an
  ask that says no it asks once, returns an error, file unchanged; with
  one that says yes it asks once and stores ada. A newer file is never
  asked about and never written (`auth.ErrNewerFile`; passes today).
  The builder may change the ask callback's signature in this test (the
  question names the read error, F2), keeping every case.
  ```
  login_test.go:1877: asked 0 times
  ```

The builder may tighten these tests, never weaken them.

## Intended behavior

- **F1** `login --replace` goes past an account file that does not
  read for any reason but being newer (invalid, too large, unsafe by
  mode, owner or symlink): it signs in and writes the new account over
  it, a symlink replaced by the file and its target never written. A
  newer file, and an unsafe state, servers or server directory, are
  still refused before connecting, with or without `--replace`, with
  today's words (docs/DESIGN.md §7.7; `loadAccount`'s `dirErr`).
- **F2** On a terminal without `--replace`, `login` goes past such a
  file too, and after the sign-in asks the replace question (S-M5),
  as for another user's account, with this first line in place of
  "The stored account of this server is @bob's.":

  ```text
  The stored account file of this server cannot be read: <error>
  Replace it with @ada? [y/N]
  ```

  `<error>` is the read error as today (it names the path), sanitized.
  The prompt line and the answer rule (`isYes`) are today's; a new
  guest is "a new guest", as today. Yes writes over the file.
- **F3** No to that question (or Enter, or a paste) keeps the file as it
  is and ends with exit 1 and, in place of "not stored: the stored
  account of @bob was kept":

  ```text
  login: not stored: the account file was kept. apron-tui logout <addr> removes it.
  ```

  with today's `warnLost` note after it when a token was lost. Ctrl+C
  at the question is cancelled, as today.
- **F4** Without a terminal and without `--replace`, `login` refuses
  such a file before connecting, exit 1, as today: the read error line
  (`login: <error>`), then exactly:

  ```text
  login: --replace writes over it, or apron-tui logout <addr> removes it.
  ```

- **F5** `login --register` adds a passkey to the stored account, so it
  refuses a file that does not read before connecting, exit 1, with or
  without `--replace` and with or without a terminal: the read error
  line, then exactly:

  ```text
  login: apron-tui logout <addr> removes it.
  ```

- **F6** Under the token lock, `saveAccount` treats a file that does
  not read as another user's account (the race after the check before
  connecting): asked, a no keeps it (F3) and a yes writes over it; with
  `--replace` it writes over it; with nobody to ask it writes nothing,
  and `login` ends with exit 1, `login: not stored: <error>`, then F4's
  line. A newer file is never written and never asked about.
- **F7** The UI's sign-in (welcome screen, `/add-server`) gets F2 and
  F3, as it runs `login` on its terminal: the question shows in the
  sign-in screen and the outcome (signed in, or F3's reason) comes back
  to the UI as today.
- **F8** `<addr>` in F3–F5 is the normalized address, sanitized, as
  `login`'s other lines print it.

## Code

- `cmd/apron-tui/login.go`: the read before connecting uses
  `loadAccount`'s two errors (F1, F4, F5); `saveAccount` and its ask
  handle a read error (F2, F3, F6); the outcome messages (F3, F6).
- `cmd/apron-tui/signin.go`: `askReplace` takes the unreadable case
  (F2); `needsNoTermRefusal` and the guest checks see no stored
  account for a file that does not read (today's zero `stored`).
- Docs: README.md, `apron-tui login`, the paragraph on logging in as
  another user: `--replace`, or a yes, also writes over an account file
  that cannot be read (never a newer one), and without either
  `apron-tui logout <addr>` removes it. docs/DESIGN.md §7.6, "Replacing
  another user's account": `login` follows the same rule, citing this
  brief. docs/BACKLOG.md loses the entry.
- Tests: the four reproducing tests. No existing test pins today's
  refusal by `login` of an unreadable file under `--replace` or on a
  terminal (grep found none); if one does, see Stop and ask.
- No NOTES.md change: no spec question; S-M5, N53, N55 and N59 are
  reached by existing answers (C8).

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | The four reproducing tests fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test TestLoginReplaceWritesOverUnreadable; test TestLoginAsksOverUnreadable; test TestLoginRefusesUnreadableWithoutTerminal; test TestSaveAccountUnreadableUnderLock |
| C2 | `--replace` writes over each of the four (a link replaced, its target unchanged); a newer file and an unsafe server directory refused before connecting with and without `--replace`, words unchanged | F1 | test TestLoginReplaceWritesOverUnreadable; test TestTailSaveRefusesUnreadableAccount |
| C3 | On a terminal: the F2 lines exactly, yes writes over, no and Enter keep it with the F3 line, Ctrl+C at the question cancelled with the file kept | F2; F3 | test TestLoginAsksOverUnreadable; test |
| C4 | Without a terminal or `--replace`: refused before connecting with the F4 line | F4 | test TestLoginRefusesUnreadableWithoutTerminal |
| C5 | `--register` refuses with the F5 line, with and without `--replace` and a terminal | F5 | test TestLoginRefusesUnreadableWithoutTerminal; test |
| C6 | Under the lock: no ask keeps it with an error, no keeps it, yes writes over, `--replace` writes over, newer never | F6 | test TestSaveAccountUnreadableUnderLock |
| C7 | A guest sign-in on a terminal over an unreadable file asks "Replace it with a new guest?" and a yes stores the guest | F2 | test |
| C8 | After a yes, the "only way back" note (N55), the guest note (D1) and the passkey note rule (N59: no note carried from a file that did not read) behave as with nothing stored; a result without a token stores nothing and leaves the file (N53) | F2; N53; N55; N59 | test |
| C9 | The UI sign-in from the welcome screen reaches the F2 question and, after yes, the server signs in | F7 | test |
| C10 | Every server string on the new path (the read error holds the path only, but the question's `@ada` and `<addr>`) printed through `sanitize` (`out` takes `Safe`) | F2; F8 | test TestLoginHostileServerPrintsNoEscapes |
| C11 | README `apron-tui login` updated as Code says | F1; F4 | readme |
| C12 | DESIGN §7.6 states `login`'s rule, citing this brief | F1; F2 | design |
| C13 | The BACKLOG Bugs entry removed | F1 | test |
| C14 | `make conform` passes: the sign-in paths changed | F1 | by-hand make conform, both modes (docs/CONFORMANCE.md) |
| C15 | By hand against a local aprond, in a rex shell pane, before running `login`: store an account with `login`, `chmod 644` its account.json, run `apron-tui login <addr>`, sign in; the F2 question shows, `n` prints the F3 line and `echo $?` prints 1, `ls -l` shows the file still 0644; again with `y`: `echo $?` prints 0 and the file is 0600 | F2; F3 | by-hand |

## Out of scope

- The UI's start-up row for a server whose account file does not read
  (its Problem text): unchanged; the sign-in from the welcome screen
  is the way through (F7).
- `tail`'s messages for an unreadable file: done in
  fix-tail-save-unreadable.
- Carrying unknown keys through a save (BACKLOG "An older build's save
  drops keys a newer build added to its files"): its own fix.
- `logout`'s own handling of such a file: unchanged.

## Stop and ask

- If any existing `login`, UI sign-in or conformance test would have to
  change its expected words or exit code beyond the cases above: leave
  it and return the question.
- If `--register` over an unreadable file seems to need anything but
  the F5 refusal (say, making a new account and writing over the
  file): leave F5 as written and return the question.
- If the UI shows the server as failed or not connected after a yes
  (F7) for a reason outside `cmd/apron-tui`: leave `internal/ui`
  unchanged and return the question.
