# fix-config-read-fifo-limit: config reads hang on a pipe, one reads past the limit

Agreed: 2026-12-20
Kind: fix

## Symptom

Fixes two docs/BACKLOG.md Bugs entries: "A named pipe as `servers.toml`
or `config.toml` hangs the commands that read it" and "`WriteServers`
reads `servers.toml` with no size limit".

`internal/config/config.go` opens the config files in three places with
a plain `os.Open` or `os.ReadFile`, and opening a named pipe (FIFO) to
read blocks until a writer comes:

- `decode` (from `Load` and `LoadSettings`) opens the file before
  `checkInfo` can refuse it as "not a regular file", so `login`,
  `logout`, `tail`, `check` without an address and the UI hang at start
  with no error when `servers.toml` or `config.toml` is a pipe, or a
  symlink to one.
- `readLimited` (from `Recheck`, the Preferences overlay's "changed
  since" notice) opens it with no check at all.
- `WriteServers` reads the file it is about to replace with
  `os.ReadFile`, only to find its version line: a pipe hangs it too
  (`UpdateServers` calls `Load` first, but `WriteServers` is exported),
  and that read has no size limit. If `servers.toml` grows past 1 MiB
  between `UpdateServers`' `Load` and this read (a hand edit, or a
  generator that does not take the lock), it is read whole into memory
  and then replaced, where `Load` refuses such a file.

Both found by the code review of fix/servers-toml-limit (2026-12-19),
by reading the code; not seen in use. Severity: low. The pipe is one the
user made in their own config directory; the size case needs a write in
a short window by something that skips the lock. They are fixed together
because both are about how this file opens and reads the config files.

## Reproducing test

`TestLoadRefusesNamedPipe`, `TestRecheckNamedPipe`,
`TestWriteServersNamedPipe` and `TestWriteServersPastLimit`
(`internal/config/fifo_test.go`) fail at the brief commit:

```
fifo_test.go:90: hung on the named pipe .../apron-tui/config.toml: want a refusal at once
fifo_test.go:112: hung on the named pipe .../apron-tui/config.toml: want a refusal at once
fifo_test.go:127: hung on the named pipe .../apron-tui/servers.toml: want a refusal at once
fifo_test.go:145: err <nil>, want ".../apron-tui/servers.toml is larger than 1 MiB"
fifo_test.go:148: servers.toml changed (140 bytes, <nil>), want it as it was
```

The pipe tests make a real FIFO (`syscall.Mkfifo`) and run the call in a
goroutine; if it has not returned within 2 seconds the test opens the
pipe for writing without blocking, again and again until the call
returns (each open the code makes waits again), then fails. So a hang
fails the test in seconds and leaves no goroutine behind. Each wants
`ErrUnsafe` with the text `<path> is not a regular file`, `<path>` the
configured name (the symlink's, not the pipe's, as `decode` words it
today for a symlink to a directory).

- `TestLoadRefusesNamedPipe`: `Load` with `config.toml` a pipe, with
  `servers.toml` a pipe, and with `servers.toml` a symlink to a pipe;
  `LoadSettings` with `config.toml` a pipe.
- `TestRecheckNamedPipe`: `Load` with no `config.toml`, then the pipe
  made, then `Recheck`: `Changed` and `Settings` true, `Err` the
  refusal. Its `readLimited` and its `Load` both open the pipe: both
  must not block.
- `TestWriteServersNamedPipe`: `WriteServers` straight on a
  `servers.toml` pipe, not through `UpdateServers` (whose `Load` would
  refuse it first and keep `WriteServers`' own read from being
  reached): refused, and the pipe left in place.
- `TestWriteServersPastLimit`: `WriteServers` straight on a
  `servers.toml` of `maxFile` + 2 bytes (a valid file padded with
  comments), standing for one that grew after `Load`: refused with
  `<path> is larger than 1 MiB`, the file's bytes unchanged.

The builder may tighten them, never weaken them (the 2-second wait may
not grow, and a test may not skip on darwin or linux).

## Intended behavior

- **F1** Every read of `config.toml` or `servers.toml` in
  `internal/config` (`decode`, `readLimited`, `WriteServers`' read of
  the old file) opens the file so that a named pipe, or a symlink to
  one, cannot block, and checks it through the descriptor it reads
  from, as `decode` does today; a file that is not regular is refused
  with today's `checkInfo` error:

  ```text
  unsafe config: <path> is not a regular file
  ```

  (`ErrUnsafe`'s prefix as it is now; no new words.)
- **F2** `Recheck` with `config.toml` not a regular file reports it as
  there and changed (it is not missing), with `Load`'s refusal as `Err`
  and `Settings` true, as it does today for a directory.
- **F3** `WriteServers` reads the old file through `readCapped` and
  refuses to replace one over `maxFile`, with `readCapped`'s error
  (`<path> is larger than 1 MiB`), leaving the file as it was. A
  missing file is still written; a file whose version this build cannot
  read is still replaced (only a newer version is refused, DESIGN 7.7).
- **F4** A `servers.toml` that is not a regular file (a pipe, a device)
  is refused by `WriteServers` and left in place, never replaced by the
  rename. A symlink keeps today's rules (written through to a target
  that passes the rule).
- **F5** Regular files read as before: every existing `internal/config`
  test passes unchanged, the size limit and the version check included.

## Code

- `internal/config/config.go`: one opener for the three reads (for
  example `os.OpenFile` with `O_RDONLY|O_NONBLOCK`, then `Stat` on the
  descriptor and `checkInfo`, or `Lstat`/`Stat` first and refuse before
  opening: the builder's choice, as long as no read can block on a
  pipe and the check is on what is read); `readLimited` and
  `WriteServers` use it (F1, F3, F4). If `O_NONBLOCK` is used, the
  descriptor reads a regular file as before (F5); say in a comment why
  the flag is there.
- Docs: the comment on `decode` and `WriteServers` say a non-regular
  file is refused before it is read.
- Tests: the reproducing tests; no existing test changes.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | The four reproducing tests fail at the brief commit and pass at HEAD, not weakened (2-second wait, no skip) | Reproducing test | test |
| C2 | `Load`/`LoadSettings` refuse a pipe and a symlink to a pipe at once, with the `checkInfo` words, path as configured | F1 | test |
| C3 | `Recheck` on a pipe `config.toml`: returns, Changed, Settings, Err the refusal | F2 | test |
| C4 | `WriteServers` over a file past `maxFile`: refused with `readCapped`'s error, bytes unchanged | F3 | test |
| C5 | `WriteServers` with no `servers.toml` still writes it, and over an unreadable-version (garbage) regular file still replaces it: each case set up so it reaches the new read | F3 | test |
| C6 | `WriteServers` on a pipe `servers.toml`: refused at once, pipe still there | F4 | test |
| C7 | Every existing `internal/config` test passes unchanged; `GOOS=linux go vet ./...` is clean | F5 | test |
| C8 | By hand on the Mac, in a shell pane with `XDG_CONFIG_HOME` set to a scratch dir (echo it first): `mkfifo $XDG_CONFIG_HOME/apron-tui/servers.toml`, then `go run ./cmd/apron-tui check` (no address) prints `... is not a regular file` and exits at once, nonzero (`echo $?`); `rm` the pipe after | F1 | by-hand |

## Out of scope

- Other files this program opens (the state directory, tokens,
  checkpoints, `reads.log`): they live under `~/.local/state`, have
  their own readers in `internal/persist` and `internal/auth`, and are
  not part of these entries. A like bug found there is filed as its own
  Bugs entry.
- The lock file `.servers.lock` (opened read-write with `O_CREATE` and
  `O_NOFOLLOW`; a pipe there is a separate question).
- The wording of `ErrUnsafe` or of the size refusal.

## Stop and ask

- If keeping a pipe from blocking needs anything but a flag or a check
  before the open (a platform file, a build tag, cgo), stop and ask.
- If any existing test has to change for F5 to hold, stop and ask
  rather than change it.
