# fix-already-listed-host: "already listed" names the server by its title only

Agreed: 2026-12-15
Kind: fix

## Symptom

`/add-server` with the address of a server already in the list says
`<title> is already listed` in the status bar (`addServer`, the last
line of the already-listed branch, `internal/ui/signin.go`). A title is
the server's to choose, and two servers can carry the same one: the
message then does not say which of them the address belongs to. Spec
3.1 says a client should show the server's address with its title; the
header and the sidebar already do (N78, `server.name`, `server.host`,
`internal/ui/view.go`).

Found in the reviews of `/add-server` (pull request #149), and kept in
docs/BACKLOG.md, Bugs. Severity: low. The message only says that nothing
was added.

## Reproducing test

`TestAddServerAlreadyListedNamesHost` (`internal/ui/addserver_test.go`)
fails at the brief commit:

```
addserver_test.go:351: notice &{text:{s:Home Lab is already listed} ...}, want Home Lab (home.example) is already listed
```

It types `/add-server wss://home.example` in a shell that lists Home
Lab at that address, and expects the notice's text and the status bar
at 100 columns to hold `Home Lab (home.example) is already listed`, with
no sign-in run. The builder may tighten it, never weaken it.

## Intended behavior

- **F1** A listed server with a title that shows: the notice is
  `<title> (<host>) is already listed`. `<host>` is the host of the
  server's stored address, with its port when that is not the default,
  without the scheme and without the path: what `server.host` returns,
  as the header shows it beside a title.
- **F2** A listed server without a title that shows (none, or one of
  only controls): the notice stays `<address> is already listed`, the
  address as `server.name` gives it (host and path). The host is not
  written twice.
- **F3** The host reaches the screen only through `sanitize`
  (`cutLeft` with `maxHost`, as `server.nameIn` draws it). The title is
  drawn as today (`server.name`). A notice wider than the status bar is
  cut as the bar cuts any notice.
- **F4** Nothing else about the already-listed case changes: no row is
  added, no sign-in runs, the view moves to the server's first room, and
  the line leaves the input and goes to its history.

## Code

- `internal/ui/signin.go`: the already-listed notice of `addServer`
  (F1 to F3). A small method on `server` in `internal/ui/view.go` for
  the name with its host is the builder's choice.
- Tests: the reproducing test. The tests that pin the old text change
  to the new one: `TestAddServerAlreadyListed`,
  `TestAddServerOtherStates` and the `listed title` case of
  `TestAddServerSanitizes` (`internal/ui/addserver_test.go`), and the
  golden `internal/ui/testdata/TestAddServerGolden/listed.golden`.
- docs/BACKLOG.md: the Bugs entry `"Already listed" names the server by
  its title only` is removed in the fix's commit.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestAddServerAlreadyListedNamesHost` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | A titled listed server: `<title> (<host>) is already listed`, in each connection state `TestAddServerOtherStates` covers; a port that is not the default shows in the host | F1 | test |
| C3 | An untitled listed server, and one whose title is only controls: `<address> is already listed`, the host once; each case set up so that `/add-server` reaches the already-listed notice | F2 | test |
| C4 | A hostile title (controls, ESC, bidi overrides) beside the host, and the host itself, reach the status bar only through sanitize | F3 | test |
| C5 | The golden `listed.golden` shows the new message at 100 columns | F1 | golden |
| C6 | No row added, no sign-in, the view at the server's first room, the line in the room's input history: as before the fix | F4 | test |
| C7 | By hand in rex against a local aprond, after the UI is up and its first room shows: type `/add-server` and the address the UI was started with, press Enter, and read the status bar: the server's title, its host and port in parentheses, `is already listed` | F1 | by-hand |
| C8 | The Bugs entry is gone from docs/BACKLOG.md | Code | test |
| C9 | `make handcheck HC=handcheck/m2.3f.hc` passes unchanged: the other `/add-server` messages are as before | F4 | hc m2.3f.hc |

## Out of scope

- The other follow-ups of `/add-server` in docs/BACKLOG.md.
- Any other message that names a server (sign-in results, `not
  connected`): they stay as they are.
- A new `handcheck/*.hc` check of the message: the scenario language
  cannot type the hand-check server's address, whose port is new on
  every run (the header of `handcheck/m2.3f.hc`), so C7 is by hand and
  C9 runs the existing scenario.

## Stop and ask

- If the new text does not fit the status bar at 80 columns beside the
  mode and the key hints for a title and host of ordinary length, and
  something has to give: which part is cut is the user's choice.
- If a test outside `internal/ui/addserver_test.go` pins the old text
  for a reason other than this message.
