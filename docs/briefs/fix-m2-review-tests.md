# fix-m2-review-tests: the debuglog, persist and logout tests that were missing

Agreed: 2026-12-22
Kind: fix

## Symptom

A product chore, not a bug: it closes no docs/BACKLOG.md Bugs entry. It
is the first part of the BACKLOG chore "Tests the M2 code review found
missing" (in part): its `persist`, `debuglog` and `cmd` items. Its
`client`, `render` and `proto` items stay. Nothing a user sees changes,
and no product code does.

Four branches can break today without a test noticing:

- `FuzzRedact` (`internal/debuglog/log_test.go`) checks only that
  `Redact` writes one line of JSON, not that the secrets are gone.
- `TryLock` (`internal/persist/private.go`) opens the lock file, locks
  it, then checks that the file is still the one at the path, and tries
  again when it is not (a logout removed it between the two).
  `TestTryLockAfterRemove` removes the file before `TryLock` runs, so it
  never reaches the retry.
- `logoutWith` (`cmd/apron-tui/logout.go`) answers `auth.ErrLockBusy`
  from `store.Remove` when a sign-in took the lock after `store.Busy`
  said it was free. The tests hold the lock before logout starts, so
  they all stop at the busy check.
- `logoutWith`, when `servers.toml` can't be changed after the token
  went, says that the token is gone and then the error.
  `TestLogoutStateWithoutAccountListUnwritable` has no account, so it
  takes the other line.

## Reproducing test

`TestRedactLeakFindsLeaks` (`internal/debuglog/redactcheck_test.go`)
fails at the brief commit, as the check it tests is not there:

```
redactcheck_test.go:42:15: undefined: redactLeak
```

There is no bug, so no test of product code is red. This one tests the
new check itself: `redactLeak(in, out []byte) string` must name a leak
in each `bad` line, which a broken `Redact` would write, and none in
each `good` line, which `Redact` writes today. A check that passes
everything can't get by. The builder may tighten it, never weaken it.

## Intended behavior

- **F1** `redactLeak(in, out)`, in a `_test.go` file, reads the frame and
  the redacted line side by side and returns "" when no secret shows:
  - the value of every `token`, `code`, `code_verifier`, `credential`,
    `write_url` and `state` member, at any depth, is exactly
    `"[redacted]"`; names are compared decoded, so an escaped name
    counts. One exception: a number that is the `code` directly inside
    an `error` object, which must come out unchanged;
  - in a string value, what follows `token=`, `code=`, `state=` or
    `code_verifier=` (any case, at a word boundary) starts with
    `[redacted]`;
  - the values of `url`, `avatar` and `ext` have rules of their own
    (origin only; names and sizes), and are skipped.

  It has its own list of names and its own search: it uses neither
  `secretKeys` nor `secretParam`, or a name dropped there would be
  dropped here too.
- **F2** `FuzzRedact` fails when `redactLeak` returns a leak, and keeps
  its two checks. Its seeds are `secretFrames` and every `in` of
  `redactCases` (the red test's table), so nested arrays and escaped
  forms are among them. All secrets are made up.
- **F3** `TestTryLockRace` (`internal/persist/private_test.go`), with one
  case where the holder removes the lock file and one where it renames a
  new file over it. Several goroutines call `TryLock` on one path; each
  that gets the lock checks `Holds(path)`, removes or replaces the file
  while it still holds the lock, as a logout does, then unlocks. Only a
  holder changes the file, so a lock that does not hold when `TryLock`
  returns means the retry is broken. `TryLock` returns no error either.
- **F4** `TestLogoutLockRace` (`cmd/apron-tui/token_test.go`): a goroutine
  takes and releases the token lock while logout runs again and again,
  the account file put back each time, until logout prints

  ```text
  logout: another apron-tui process is signing in to wss://chat.example/; run again, or with --yes
  ```

  Then: exit 1, nothing on stdout, the account file unchanged and the
  server still in `servers.toml`. Every other round ends as a logout
  that worked or as the busy check's own line ("run again with --yes to
  log out anyway"); anything else fails the test. It stops at the first
  race, and fails if none came in 30 seconds.
- **F5** `TestLogoutAccountListUnwritable` (`cmd/apron-tui/token_test.go`):
  an account is stored and the config directory is read-only. Exit 1;
  stdout is exactly N10's two lines ("Removed the local token and state
  for ...", "The server was not told: ..."); stderr has "logout: could
  not remove the server from servers.toml: "; the account file is gone
  and the server is still listed. Skipped as root, as its neighbors.

## Code

- `internal/debuglog/redactcheck_test.go`: `redactLeak` beside its test
  (F1); `internal/debuglog/log_test.go`: `FuzzRedact` (F2).
- `internal/persist/private_test.go` (F3).
- `cmd/apron-tui/token_test.go` (F4, F5), with `storeAccount`,
  `logoutRun`, `mustChmod` and `restoreMode`, which are there.
- docs/BACKLOG.md: the entry loses its `persist`, `debuglog` and `cmd`
  items; the other three and the rest of the entry stay as they are.
- No file outside `_test.go` files and docs changes.
- At most three commits: debuglog, persist, cmd. The BACKLOG change goes
  into the last.

A trial on a Mac: with `TryLock`'s check disabled, F3's loop (4
goroutines, 5,000 calls each) failed both cases in 10 of 10 runs on 1, 2
and 8 CPUs, and in none with it in place. F4's loop, the lock held and
free for about 20 µs in turn, met the race within 10 ms on 2 CPUs and
within 1 second on 1. F1's check passed 3 million fuzz inputs.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestRedactLeakFindsLeaks` fails at the brief commit and passes at HEAD, not weakened | Reproducing test, F1 | test |
| C2 | `FuzzRedact` passes its seeds, and `go test -run '^$' -fuzz '^FuzzRedact$' -fuzztime 60s ./internal/debuglog` finds nothing | F2 | test |
| C3 | In a scratch worktree, each of these alone makes `FuzzRedact`'s seeds fail: each of the five names taken out of `secretKeys`; the `code` case taken out of `copyMember`; `secretParam` not applied | F1, F2 | by-hand record each change and its failure |
| C4 | `TestTryLockRace` passes with `-race -count=20` | F3 | test |
| C5 | In a scratch worktree, both cases of `TestTryLockRace` fail in 10 of 10 runs with `TryLock`'s `isPath` check disabled; the removed case fails when `fs.ErrNotExist` is returned as an error | F3 | by-hand record each change and its failure |
| C6 | `TestLogoutLockRace` passes with `-race -count=20` and with `-cpu 1,2 -count=5` | F4 | test |
| C7 | In a scratch worktree, `TestLogoutLockRace` fails when logout's `ErrLockBusy` case is taken out, and when `Remove` is called with force | F4 | by-hand record each change and its failure |
| C8 | `TestLogoutAccountListUnwritable` passes | F5 | test |
| C9 | In a scratch worktree, `TestLogoutAccountListUnwritable` fails when logout returns on the `servers.toml` error before the token lines, and when that error exits 0 | F5 | by-hand record each change and its failure |
| C10 | `git diff --name-only` from the base lists only `_test.go` files, this brief, docs/BACKLOG.md and docs/HISTORY.md if it has an entry; the BACKLOG entry keeps its `client`, `render` and `proto` items | F1, F2, F3, F4, F5 | by-hand read the diff |

The scratch worktrees are made as CLAUDE.md, "Testing standard", says.
The PR description lists what was broken and the failure for C3, C5, C7
and C9.

## Out of scope

- The entry's `client`, `render` and `proto` items.
- What `Redact` does not cover today: a member name that holds
  `token=...`; a quoted value (`code="..."`); JSON quoted inside a
  string; a percent-encoded `token%3D...`; `access_token=...`. No seed
  has one, and `redactLeak` does not look for them.
- A missed retry that `TryLock` reports as "held by another": from
  outside it looks the same as a lock that is held.
- Any other weakness of these tests or their code: a finding of the run.

## Stop and ask

- Any change outside `_test.go` files and docs, a test hook in product
  code included.
- Any input for which `Redact` leaves a secret that F1 covers: return the
  input at once, and don't narrow the check or drop the seed.
- A test of F3 or F4 that fails or finds no race in any run on unbroken
  code: don't add a retry or a skip.
