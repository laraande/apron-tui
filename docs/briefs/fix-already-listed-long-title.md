# fix-already-listed-long-title: "already listed" can lose the host

Agreed: 2026-12-23
Kind: fix

## Symptom

`/add-server` with the address of a listed server says
`<title> (<host>) is already listed` in the status bar (`addServerLine`,
`internal/ui/signin.go`; `server.nameWithHost`, `internal/ui/view.go`).
The bar cuts a notice that is too wide from its end (`fitStatus`,
`internal/ui/statusbar.go`), so the server's own title decides whether
the host shows, and the host is the part that tells two servers apart
(N78). A 64-cell title at 80 columns, or a 40-cell one at 60, leaves
only the host's start. A long host loses its end, the part a copycat
cannot share, and so does an untitled server's long address, which
`server.name` cuts at 64 cells, from its end, at any width.

This is the docs/BACKLOG.md Bugs entry "A long title or host leaves only
the host's start in "already listed"", found by the code and spec reviews
of fix-already-listed-host (2026-12-15). Severity: low. The notice only
says that nothing was added. The user decided on 2026-12-21 that the
title gives way, and on 2026-12-23 to work this low entry before M3 ends.

The width is known only when the bar is drawn: the terminal can be
resized, and the pause (`left.paused`) can come or go, while the notice
shows. So the notice must be fitted when it is drawn, not when `say`
stores it. `confirmState.narrow` does this for a question.

## Reproducing test

`TestN78_AlreadyListedKeepsTheHost` (`internal/ui/listednotice_test.go`)
fails at the brief commit, in each of its seven cases. The first:

```
80 columns: status bar
 " INSERT  TTTT(64 of them) (home…", want
 " INSERT  TTTT(37 of them)… (home.example) is already listed"
```

It lists a server with the case's title and address, runs `/add-server`
with that address, checks that no sign-in ran, and compares the whole
status bar at the case's width: long titles, no room for a title, a long
host at 80 and 44 columns, and an untitled server with a long host or a
long path. The builder may tighten it, never weaken it.

## Intended behavior

The room is what the bar gives a notice today: its width less the badge,
one cell, and the pause with its separator. The words are
` is already listed` (18 cells).

- **F1** A notice that fits the room shows as today, whole:
  `<title> (<host>) is already listed`, or `<address> is already listed`
  for a server with no title that shows.
- **F2** Where it does not fit, the title gives way first. It is cut at
  its end with `…` to the cells that the whole host, its parentheses and
  the words leave.
- **F3** Where fewer than 8 cells (`minTitle`) are left for the title, it
  is left out, with the parentheses: `<host> is already listed`. At 44
  columns (35 cells of room in INSERT)
  `Home Lab (home.example) is already listed` takes 41 cells, so it shows
  as `home.example is already listed`.
- **F4** Only a host that does not fit beside the words alone is cut, and
  from its left: `…attacker.net is already listed`. It keeps at least 8
  cells; in less room than that and the words take, the bar cuts the end
  of the words, as it cuts any notice.
- **F5** An untitled server is named as in the header (`server.nameIn`):
  its host and path where they fit beside the words, else its host alone,
  under F4.
- **F6** The notice is fitted each time the bar is drawn: a resize, or a
  pause that starts or ends, while it shows fits it again. It keeps
  naming the server as it was when the notice was said.
- **F7** The title and the host reach the screen only through `sanitize`,
  at every width, and the address's query never shows.
- **F8** Nothing else changes: other notices are cut from their end as
  before; the key hint still gives way to a notice; who types is not
  shown beside a notice that is not whole; and beside an open question
  the notice shows whole or not at all.

## Code

- `internal/ui/view.go`: `nameWithHost`, or what replaces it, for a given
  room (F2 to F5).
- `internal/ui/mute.go`, `internal/ui/statusbar.go`: a notice that can be
  made narrower, fitted in `fitStatus` (F6). How is the builder's choice.
- `internal/ui/signin.go`: the notice of `addServerLine`.
- Tests: the reproducing test. `TestAddServerAlreadyListedHostileHost`
  calls `nameWithHost` and may follow a changed signature, checking no
  less. The other `TestAddServerAlreadyListed...` tests and
  `listed.golden` stay as they are.
- NOTES.md, N78: the paragraph that says the notice is cut from its end,
  the Tests list with its closing remark, and the Tracker row.
- docs/DESIGN.md (the `/add-server` paragraph) and docs/GUIDE.md (where it
  quotes the notice): a narrow terminal shows the host alone.
- docs/BACKLOG.md: the Bugs entry goes, in the fix's commit.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestN78_AlreadyListedKeepsTheHost` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | A notice exactly as wide as the room shows whole; in one cell less the title is cut and the host stays whole | F1, F2 | test |
| C3 | The title shows with 8 cells left for it and is left out, with its parentheses, with 7 | F3 | test |
| C4 | A host exactly as wide as its room is whole; in one cell less it is cut from the left; in a room too small for 8 cells of it and the words, the words are cut | F4 | test |
| C5 | An untitled server: host and path where they fit, else the host alone | F5 | test |
| C6 | One notice, drawn at 100, 44 and 100 columns again, and with a pause on and off, is fitted each time; a title the server changes while it shows does not change it | F6 | test |
| C7 | A hostile title (controls, ESC, bidi overrides, wide characters) and a hostile address, drawn at widths that reach F2, F3 and F4: nothing unsafe and no query in the bar, and the bar is never wider than the terminal | F7 | test |
| C8 | Another long notice is still cut from its end; who types does not show beside a narrowed notice; a narrowed notice does not show beside a question | F8 | test |
| C9 | Goldens of the screen after `/add-server` to a listed server with a 64-cell title at 80 columns, and to Home Lab at 44 | F2, F3 | golden |
| C10 | N78's text, Tests list and Tracker row name the new behavior and the test | Reproducing test | notes N78 |
| C11 | docs/DESIGN.md and docs/GUIDE.md say what a narrow terminal shows, and the Bugs entry is gone from docs/BACKLOG.md | Code | design |
| C12 | `make handcheck HC=handcheck/m2.3f.hc` passes unchanged: the other `/add-server` messages are as before | F8 | hc m2.3f.hc |
| C13 | By hand in rex against a local aprond started with a 64-letter `--title`: after the UI is up, type `/add-server` and the address it was started with, press Enter, and read the status bar at 80 columns (title cut, host and port whole); within the notice's time, or after running the line again, narrow the pane to 44 columns (host and port alone) | F2, F3, F6 | by-hand |

## Out of scope

- Other messages that name a server (sign-in results, `marked read`, the
  bar's own server name): they stay as they are.
- Two servers on one host under different paths read alike where only the
  host shows, as in the header (N78).
- A new `handcheck/*.hc` check: the scenario language can type neither the
  hand-check server's address, whose port is new on every run, nor a
  resize. An address listed by `servers-entry` has no account, so
  `/add-server` signs in to it instead of showing this notice.

## Stop and ask

- If a test outside this notice's own must change what it expects.
- If fitting the notice when it is drawn changes how any other notice
  looks.
