# fix-bounded-reader: one bounded reader for the config and state files

Agreed: 2026-12-20
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "The Preferences editor key hangs
on a config.toml made a named pipe", and builds the "Any time" chore
"One bounded reader for the files the commands read" (agreed at the
step-back review of 2026-12-20, #514), which this fix removes from
BACKLOG too.

`internal/config` and `internal/persist` each open a file, refuse one
that is not regular and cap its size their own way. #513 made config's
three reads safe against a named pipe (Stat first, then `O_NONBLOCK`
and a check on the descriptor); persist's were left as they were, and
opening a named pipe blocks in the open itself:

- `persist.OpenPrivate` (and `ReadPrivate` on it) opens with
  `O_RDONLY|O_NOFOLLOW`: a named pipe as `account.json`, `state.json`
  or a tail positions file hangs every command that reads it (`login`,
  `tail`, the UI) until something writes to the pipe. `LoadPositions`
  reads through `ReadPrivate`, and its `streamVersion` opens the file
  again through `OpenPrivate`.
- `persist.OpenAppend` opens with `O_WRONLY|O_APPEND|O_CREATE`: a named
  pipe as the `--debug` log or `reads.log` hangs until a reader comes.
- The Preferences edit key (`cmd/apron-tui/ui.go`, the `Edit` hook)
  calls `config.Create`, which fails with `fs.ErrExist` on the pipe;
  `Edit` lets that through and starts the editor on the pipe, and vi
  blocks opening it, with the UI suspended behind it.

Found: the edit key by the code review of fix/config-read-fifo-limit
(2026-12-20); the persist hangs while mapping the readers for this
fix, and seen by a probe test (both `OpenPrivate` and `OpenAppend`
blocked on a pipe on the Mac). Severity: low. Each needs the user to
put a named pipe in place of their own file in a 0700 state directory
or their config directory; the command can be killed.

The two readers keep their own rules (docs/DESIGN.md §9.6): config
follows a symlink and checks the target's owner (the user or root) and
that nobody else can write it; persist refuses a symlink (`O_NOFOLLOW`)
and checks the owner (the user) and mode 0600. Only the opening and the
capped read are shared.

## Reproducing test

These fail at the brief commit:

- `TestOpenPrivateRefusesNamedPipe`, `TestOpenAppendRefusesNamedPipe`,
  `TestLoadPositionsRefusesNamedPipe`, `TestOpenPrivateNamesKind`,
  `TestReadPrivateTooLargeWords` (`internal/persist/notregular_test.go`)
- `TestNotRegularNamesKind` (`internal/config/kind_test.go`)
- `TestAccountFileNamedPipe` (`internal/auth/notregular_test.go`)
- `TestUIPrefsEditNamedPipe` (`cmd/apron-tui/prefs_fifo_test.go`)
- `TestReadsAreBounded` (`internal/archtest/boundedread_test.go`)

```
notregular_test.go:116: hung on the named pipe .../state.json: want a refusal at once
notregular_test.go:130: hung on the named pipe .../reads.log: want a refusal at once
notregular_test.go:147: hung on the named pipe .../state.json: want a refusal at once
notregular_test.go:175: err open .../s: operation not supported on socket, want ErrUnsafe with ".../s is not a regular file (a socket)"
notregular_test.go:198: limit 65536: err .../account.json is larger than 65536 bytes, want ".../account.json is larger than 64 KiB"
kind_test.go:34: err unsafe config: .../config.toml is not a regular file, want ErrUnsafe with ".../config.toml is not a regular file (a named pipe)"
notregular_test.go:67: hung on the named pipe .../account.json: want a refusal at once
prefs_fifo_test.go:38: Edit: cmd /bin/sh -c true "$1" sh .../config.toml, created false, err <nil>; want no command and ".../config.toml is not a regular file (a named pipe)"
boundedread_test.go:72: .../internal/config/config.go:470:12: io.ReadAll reads with no cap; read through internal/safeopen
```

The pipe tests make a real FIFO (`syscall.Mkfifo`, mode 0600, in a 0700
directory) and run the call in a goroutine; if it has not returned in 2
seconds the test opens the pipe both ways without blocking, again and
again until the call returns, then fails. So a hang fails in seconds and
leaves no goroutine behind.

- Persist's pipe tests call `OpenPrivate`, `ReadPrivate`, `OpenAppend`
  and `LoadPositions` straight on the pipe; each wants `ErrUnsafe` with
  `<path> is not a regular file (a named pipe)`, and the pipe left.
- `TestOpenPrivateNamesKind`: a Unix socket (mode 0600) and a directory
  (mode 0600, so only the kind is wrong) through `ReadPrivate`. The
  socket shows the path is checked before it is opened: opening one
  fails with an errno of its own.
- `TestReadPrivateTooLargeWords`: a file one byte over the limit, for
  limits of 64 KiB, 4 MiB and 1000 bytes; the whole error text is
  matched, and it still matches `ErrTooLarge`.
- `TestNotRegularNamesKind`: `Load` with `config.toml` a pipe, and a
  symlink to `/dev/null` (a device: followed, the rule is for the
  target).
- `TestAccountFileNamedPipe`: `Store.Load` with `account.json` a pipe
  (its server directory made by `persist.EnsureServerDir`, so the read
  is reached), wanting the refusal; then `Held.Save`, which reads the
  old file for its unknown members, must return at once (its result is
  not checked).
- `TestUIPrefsEditNamedPipe`: the UI runs once with no `config.toml`
  (so it starts), then the pipe is made, then `Edit`: no command, not
  created, an error holding the refusal; the pipe left.
- `TestReadsAreBounded`: no non-test file of `internal/config`,
  `internal/persist` or `internal/auth` calls `os.ReadFile` or
  `io.ReadAll` (matched by import path), and `internal/safeopen`
  exists.

The builder may tighten them, never weaken them (the 2-second wait may
not grow, and no test may skip on darwin or linux). #513's tests in
`internal/config/fifo_test.go` stay unchanged and keep passing: they
match `<path> is not a regular file`, which the new words keep.

## Intended behavior

- **F1** A new leaf package, `internal/safeopen` (no import from this
  module), holds the opening and the capped read:
  - `Open(path string, follow bool) (*os.File, fs.FileInfo, error)`:
    a Stat (`follow`) or an Lstat (not `follow`) first, and a file that
    is not regular is refused without being opened (opening a device
    can have side effects; opening a pipe waits). Then the open, with
    `O_NONBLOCK` (and `O_NOFOLLOW` when not `follow`), a check on the
    descriptor's info, and the flag cleared before the file is read.
    Not following, a symlink is refused before anything else, so
    persist keeps its words for it.
  - `ReadCapped(r io.Reader, path string, limit int64) ([]byte, error)`:
    reads at most `limit` bytes; one more is a `*TooLargeError` (path
    and limit) that matches `ErrTooLarge`.
  - `OpenAppend`'s opening (write, append, create) gets the same: no
    wait on a pipe, the check on the descriptor. The builder may put a
    second function in `safeopen` for it, or open it in persist with the
    same flags; either way a pipe is refused at once and left in place.
- **F2** A file that is not regular is refused with words that name
  what it is, after today's words (#513's tests match the start):

  ```text
  <path> is not a regular file (a named pipe)
  <path> is not a regular file (a device)
  <path> is not a regular file (a socket)
  <path> is not a regular file (a directory)
  <path> is not a regular file
  ```

  the last for anything else. Each package keeps its own prefix by
  wrapping its own `ErrUnsafe` (`unsafe config: `, `unsafe path: `).
- **F3** A file over its limit is refused as
  `<path> is larger than <size>`, the size in KiB or MiB when the limit
  is a whole number of them, else in bytes: `64 KiB`, `1 MiB`, `4 MiB`,
  `1000 bytes`. Config's `errTooLarge` and persist's `ErrTooLarge` keep
  matching (`errors.Is`), and the existing texts with `1 MiB` and
  `4 MiB` (config_test.go, resume_test.go) stay as they are.
- **F4** Every read of a config or state file goes through `safeopen`:
  config's `openFile` and `readCapped` (follow), persist's
  `OpenPrivate` and `ReadPrivate` (not follow), and through them
  `LoadPositions`, `streamVersion` and the auth account reads. Each
  caller still runs its own rule on the info `Open` returns (config's
  `checkInfo`, persist's `checkPrivate`). The caps stay as they are:
  config 1 MiB, account files 64 KiB, positions 4 MiB.
- **F5** The Preferences edit key, with a `config.toml` that is there
  but not a regular file (or a symlink to one), runs no editor and
  shows the refusal in the Preferences' notice, through the existing
  "The editor did not run: " line:

  ```text
  The editor did not run: unsafe config: <path> is not a regular file (a named pipe)
  ```

  It checks through a `config` function on `safeopen.Open` (follow),
  opened and closed, not read. A missing `config.toml` still gets the
  starter file; a symlink to a missing file still opens in the editor;
  a regular file still opens as it is (TestUIPrefsEdit and
  TestUIPrefsEditCreate unchanged).
- **F6** Regular files read as before: every existing test of
  `internal/config`, `internal/persist`, `internal/auth` and
  `cmd/apron-tui` passes unchanged, apart from texts F2 or F3 change
  (none is known: say in the PR if one is).

## Code

- `internal/safeopen/` (new): `Open`, `ReadCapped`, `TooLargeError`,
  `ErrTooLarge`, the kind words; its own tests (the Stat-then-swap race
  shown by the descriptor check, the flag cleared so a regular file
  reads whole, each kind), and a fuzz test is not needed (it takes no
  server bytes).
- `internal/config/config.go`: `openFile` and `readCapped` on
  `safeopen`; `errNotRegular` takes the kind; the edit check for F5.
- `internal/persist/private.go`, `files.go`: `OpenPrivate`,
  `ReadPrivate`, `OpenAppend` on `safeopen`; `tooLargeError` replaced
  by or wrapping `safeopen`'s, `ErrTooLarge` still exported from
  persist.
- `cmd/apron-tui/ui.go`: `Edit` calls the config check after
  `config.Create` returns `fs.ErrExist`.
- `internal/archtest/imports_test.go`: `safeopen` a leaf, imported by
  `config` and `persist` only; docs/DESIGN.md §2: its row in the
  package table and the import rules.
- docs/BACKLOG.md: remove the Bugs entry and the "Any time" chore
  entry.
- Tests: the reproducing tests; no existing test changes (F6).

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | The nine reproducing tests fail at the brief commit and pass at HEAD, not weakened (2-second wait, no skip) | Reproducing test | test |
| C2 | `safeopen.Open` refuses a non-regular file unopened (a device symlink: no open), and one swapped in after the Stat by the descriptor check; a regular file reads whole after the flag is cleared | F1 | test |
| C3 | `safeopen.Open` not following refuses a symlink with persist's words (`is a symlink`), before any Stat of its target | F1 | test |
| C4 | `OpenAppend` on a pipe refused at once, pipe left; on a regular file still appends, 0600 | F1 | test |
| C5 | Each kind's words, pipe, device, socket, directory, and the plain fallback, in config and persist, with each package's prefix | F2 | test |
| C6 | Size words in KiB, MiB and bytes; `errors.Is` with config's `errTooLarge` and persist's `ErrTooLarge` | F3 | test |
| C7 | `LoadPositions` on an oversized file still discards it, and a newer oversized one is still an error (the `streamVersion` path reached through `safeopen`) | F4 | test |
| C8 | The archtest rule passes; `safeopen` is a leaf and imported by `config` and `persist` only | F4 | test |
| C9 | The edit key: a missing file gets the starter file, a link to a missing file opens, a regular file opens as it is (existing tests), a pipe runs nothing and gives the F5 line | F5 | test |
| C10 | A golden of the Preferences with the F5 notice (a fixed path such as `/home/u/.config/apron-tui/config.toml`) at 44 columns: the line wraps, nothing is cut | F5 | test |
| C11 | Every existing test passes unchanged; `GOOS=linux go vet ./...` is clean | F6 | test |
| C12 | By hand in rex on the Mac, in a shell pane with `XDG_CONFIG_HOME` and `XDG_STATE_HOME` set to a scratch dir (echo both first; also in your own Bash): after `apron-tui` is up in a second pane, `mkfifo $XDG_CONFIG_HOME/apron-tui/config.toml` (no config.toml before), then `,` and `e` in the UI: the notice line of F5 shows and no editor starts; `rm` the pipe after | F5 | by-hand |
| C13 | By hand, same shell pane, UI not running: `mkfifo $XDG_STATE_HOME/apron-tui/servers/<key>/state.json` for a signed-in local aprond, then `go run ./cmd/apron-tui tail <address>` exits at once with `... is not a regular file (a named pipe)`, nonzero (`echo $?`); `rm` the pipe after | F4 | by-hand |

## Out of scope

- The size caps themselves, and one table of them: the next "Any time"
  chore ("One table of the size and count limits").
- The lock files (`openLockFile`, config's `lock`): opened read-write,
  which does not wait on a pipe, and already refused by the descriptor
  check.
- `WritePrivate` and `WriteServers`' temp-file write: they write a new
  file and rename it.
- A `config.toml` that is a pipe at the UI's start: `Load` refuses it
  since #513.
- Any reader outside `internal/config`, `internal/persist` and
  `internal/auth` (the protocol fixtures, tools): not files the
  commands read.
- CLAUDE.md's Layout list: the builder never edits CLAUDE.md; the
  planner asks the user about a `internal/safeopen` line there.

## Stop and ask

- If keeping an open from waiting needs anything but flags and a check
  before and after the open (a platform file, a build tag, cgo), stop
  and ask.
- If an existing test's expected text must change for F2 or F3, stop
  and ask, naming the test and the text.
- If `auth` would need to import `safeopen` itself (beyond going
  through persist), stop and ask: the import table allows only
  `config` and `persist`.
