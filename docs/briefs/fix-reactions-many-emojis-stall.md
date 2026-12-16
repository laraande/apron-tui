# fix-reactions-many-emojis-stall: one reactions record with many emojis stalls the session

Agreed: 2026-12-16
Kind: fix

## Symptom

Fixes the BACKLOG Bugs entry "One reactions record with many emojis
stalls the session". `ApplyReactions` (`internal/store/reactions.go`)
dedupes a user's emojis with `slices.Contains` over the keys kept so
far: quadratic. One reactions notification or history element listing
200,000 distinct emojis for one user (about 1.4 MB, under the read
limit) keeps the session loop busy about 15 s on the Mac, several times
that on the Pi: no frames, pings or UI commands run meanwhile. Nothing
caps the emojis of one set, and `Reactions()` walks them all again on
every view build. Found by the M2 code review (2026-12-15), timed in a
scratch program (40,000 keys 0.75 s, 200,000 keys 15.3 s). Severity
medium: a hostile or broken server only, but one frame is enough.

Decided by the user, 2026-12-16: a set keeps at most 256 distinct
emojis, the first ones in the order given; the rest are dropped with a
line in the log (as other dropped server data), and nothing else shows
in the UI.

## Reproducing test

`TestN37_ReactionEmojisPastLimitDropped` (`internal/store/limits_test.go`)
fails to build at the brief commit (no `Limits.ReactionEmojis`). It
checks the default (256); with a cap of 3, a set `x y x z w v y` keeps
`x y z` in that order, logs one "record dropped" line (the duplicates
`x` and `y` are no drop, and the two emojis past the cap make one line,
not one each), and keeps `Bytes()` equal to a recount.

## Intended behavior

- **F1** `Limits.ReactionEmojis` (default 256) bounds the distinct
  emojis one user's set keeps: the first ones in the order given
  (§4.7: duplicates collapse, U+FE0F ignored, as today). A set over it
  keeps its first 256 and logs one `store: record dropped` line, kind
  `reactions`, per set cut. A duplicate of a kept emoji is no cut.
- **F2** The dedupe of one set takes work linear in the emojis given
  (a set, such as a map, not a scan of the kept keys).
- **F3** Nothing else changes: the bytes accounting, the sets past
  `Limits.ReactionSets` (N37's first bullet), the totals' order and
  forms (N31, N33), a removed account's set (N74), the floor (N5).
- **F4** NOTES.md N37 gets a bullet for the emoji cap (interim: accept
  it), and its Tracker row names the new test.

## Code

- `internal/store/limits.go`: `ReactionEmojis` with its default (F1).
- `internal/store/reactions.go`: the dedupe and the cap (F1, F2).
- `NOTES.md` N37 and its Tracker row (F4), in the PR's `docs(notes)`
  commit.
- Tests: the reproducing test; a work-bound test (F2).

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestN37_ReactionEmojisPastLimitDropped` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | A set over the cap keeps its first 256 in order, one log line per cut set; a set of exactly 256 and one of duplicates only cut nothing, each reached | F1 | test |
| C3 | A test bounds the dedupe's work by counted steps, not time: 200,000 distinct emojis and 200,000 copies of one emoji, each linear | F2 | test |
| C4 | The existing N37, N31, N33, N74 and N5 tests pass unchanged; `Bytes()` equals a recount after a cut set | F3 | test |
| C5 | N37 says the emoji cap; its Tracker row names `TestN37_ReactionEmojisPastLimitDropped` | F4 | notes N37 |

## Out of scope

- A hostile server's 16 MiB records (their own BACKLOG entry).
- A mark in the UI that a set was cut (decided: none).

## Stop and ask

- Any change to what the UI shows for reactions.
- A cap that needs a setting or a config key.
