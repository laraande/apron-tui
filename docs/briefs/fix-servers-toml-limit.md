# fix-servers-toml-limit: a config file over 1 MiB is read cut

Agreed: 2026-12-19
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "`servers.toml` over 1 MiB is
cut, and the cut is saved".

`decode` (`internal/config/config.go`) reads at most `maxFile` (1 MiB)
of `servers.toml` or `config.toml` through `io.LimitReader`, and says
nothing of the rest. Cut at a line break, the part read still parses:
the servers past the limit are missing, and the next `UpdateServers`
(`login`, `logout`, `tail --save`, the welcome screen's sign-in) loads
the short list and writes it back, so those entries are lost for good.
`readLimited`, which `Recheck` uses for the Preferences overlay's
"changed since" notice, cuts the same way, so a change to
`config.toml` past 1 MiB is not seen. `persist.ReadPrivate` already
refuses an oversized file instead (it reads one byte past its limit).

Found in the M2 code review (2026-12-15, `auth`, `persist`, `config`,
`debuglog`), by reading the code. Severity: low. Only a very large
hand-written or generated file is cut, but the loss is silent and kept.

## Reproducing test

`TestUpdateServersRefusesOversized`, `TestLoadSettingsSizeLimit` and
`TestRecheckSeesChangePastLimit` (`internal/config/config_test.go`) fail
at the brief commit:

```
config_test.go:860: Load: <nil>, want ".../servers.toml is larger than 1 MiB"
config_test.go:866: UpdateServers: no error over the limit
config_test.go:869: servers.toml rewritten: 185 bytes, want the 1048618 it had
config_test.go:884: past the limit: <nil>
config_test.go:901: changed past the limit: {Changed:false ... Err:<nil> Settings:false}
```

The helper `pad` builds a file whose first `maxFile` bytes end on a line
break, so the cut part parses and the test reaches the cut, not a TOML
error. `TestUpdateServersRefusesOversized` puts a second server past the
limit, then calls `Load` and `UpdateServers` with an edit that adds a
third: the file must come back byte for byte. `TestLoadSettingsSizeLimit`
loads a `config.toml` of exactly `maxFile` bytes (still fine), then one
of `maxFile`+2. `TestRecheckSeesChangePastLimit` loads a `config.toml` of
exactly `maxFile` bytes, appends a line past it, and wants `Recheck` to
say Changed with `Err` and `Settings` set. The builder may tighten these
tests, never weaken them.

## Intended behavior

- **F1** `decode` reads at most `maxFile`+1 bytes; with more than
  `maxFile` it returns an error and parses nothing. The error's text:

  ```text
  <path> is larger than 1 MiB
  ```

  So `Load`, `LoadSettings` and `UpdateServers` fail with it, and
  `UpdateServers` writes nothing. Where each command prints a `Load`
  error today, it prints this one, with the same exit status.
- **F2** A file of exactly `maxFile` bytes loads as today.
- **F3** `readLimited` refuses a file over `maxFile` the same way, so
  `Recheck` reports the file Changed (its bytes are no longer the ones
  read), with `Err` from `Load` and `Settings` set.

## Code

- `internal/config/config.go`: `decode` and `readLimited` share one
  limited read that refuses past `maxFile` (F1, F3).
- Tests: the reproducing tests; no other test changes.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestUpdateServersRefusesOversized`, `TestLoadSettingsSizeLimit` and `TestRecheckSeesChangePastLimit` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | Over the limit, `Load` and `LoadSettings` fail with `<path> is larger than 1 MiB`, and `UpdateServers` leaves the file as it was | F1 | test |
| C3 | A `servers.toml` and a `config.toml` of exactly `maxFile` bytes, the last line ending at the limit, load with every entry | F2 | test |
| C4 | `Recheck` on a `config.toml` grown past the limit: Changed, `Err` set, `Settings` set | F3 | test |
| C5 | By hand, in a shell pane: `export XDG_CONFIG_HOME=$(mktemp -d)` and `XDG_STATE_HOME=$(mktemp -d)`, echoed; write a `servers.toml` of two servers with over 1 MiB of comment lines between them (mode 0600, in `$XDG_CONFIG_HOME/apron-tui/`, made 0700); run `apron-tui logout wss://localhost:1`; it prints the error, `echo $?` is not 0, and `wc -c` of the file is as before | F1 | by-hand |

## Out of scope

- Raising or lowering the 1 MiB limit, or making it a setting.
- Other readers with a limit (`persist.ReadPrivate`, the logs): they
  already refuse or rotate.

## Stop and ask

- Any other wording of the error than F1's.
- Any change to how a command reports a `Load` error (its prefix, its
  exit status).
