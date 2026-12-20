# fix-insecure-signin-wording: the UI's sign-in names `--insecure`

Agreed: 2026-12-19
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "The UI's sign-in names
`--insecure`, a flag the user never typed". Found by the M2 code review
(2026-12-15, `cmd`), by reading the code. Severity: low, the wording
only.

When the user signs in from the UI to a `ws://` address of another
machine, the UI first asks in its status bar (N79,
`insecure connection to <addr>: sign in? y/N`). After a yes,
`uiSignIn.Run` (`cmd/apron-tui/signin_ui.go`) passes that yes to
`loginOutcome` as the `--insecure` flag. `confirmInsecure`
(`cmd/apron-tui/insecure.go`) then prints the flag's line on the
sign-in screen:

```text
login: insecure connection to ws://192.0.2.5/ (--insecure): the token and every message cross the network unencrypted
```

`--insecure` is a development flag the user never typed. The user
answered the question, so the line should not name the flag.

## Reproducing test

`TestN79_UISignInNamesNoFlag` (`cmd/apron-tui/signin_ui_test.go`) fails
at the brief commit:

```
signin_ui_test.go:411: names a flag the user never typed:
    Signing in to ws://192.0.2.5/ · Ctrl+C cancels
    login: insecure connection to ws://192.0.2.5/ (--insecure): the token and every message cross the network unencrypted
```

It stores an account for `ws://192.0.2.5/`, runs the UI's sign-in to it
with the yes (`a.signIn(lan, true)`) and a cancelled context, and reads
the terminal. `confirmInsecure` runs before anything is dialed, so the
cancelled context does not stop it before the line. The test wants no
`--insecure` on the terminal, and F1's line. The builder may tighten
it, never weaken it.

## Intended behavior

- **F1** After the UI's yes, the sign-in screen prints this line in
  place of the flag's line, before anything is dialed:

  ```text
  login: insecure connection to <address>: the token and every message cross the network unencrypted
  ```

  `<address>` is shown as today (`addrLabel`). The sign-in asks nothing
  more and connects with `Insecure` set, as today.
- **F2** The yes reaches `loginOutcome` as a field of `loginEnv`, not as
  a flag in its arguments. The UI's sign-in passes no `--insecure`.
- **F3** `login`, `tail` and `check` from the command line are
  unchanged: `--insecure` still prints its `(--insecure)` line, and
  without it they still ask on the terminal or refuse with no terminal.
- **F4** A `loginEnv` with the field set does nothing different for a
  `wss://` address or a loopback `ws://` address (`auth.IsInsecure` is
  false): no line, not insecure.

## Code

- `cmd/apron-tui/login.go`: a `loginEnv` field for the yes the UI got;
  `loginOutcome` passes it to `confirmInsecure` (F2).
- `cmd/apron-tui/insecure.go`: `confirmInsecure` prints F1's line for
  that yes, and the flag's line only for the flag (F1, F3).
- `cmd/apron-tui/signin_ui.go`: `Run` sets the field, and builds no
  `--insecure` argument (F2).
- A new `handcheck/fix-insecure-signin-wording.hc` (C5).
- NOTES.md: N79's entry and its Tracker row name the new test (C6).
- Tests: the reproducing test. `TestN79_UIConnectAfterYes`,
  `TestN79_LoginAsksBeforeInsecure` and the `check` and `tail` insecure
  tests stay as they are and pass.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestN79_UISignInNamesNoFlag` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | The UI's sign-in after a yes dials with `Insecure` true and asks nothing on the terminal | F1, F2 | test |
| C3 | `login --insecure ws://192.0.2.1/` still prints `(--insecure)`; `login` with no flag still asks, or refuses with no terminal (the existing `TestN79_LoginAsksBeforeInsecure` cases unchanged) | F3 | test |
| C4 | With the field set, a `wss://` and `ws://localhost/` print no insecure line and dial with `Insecure` false, each case reaching `confirmInsecure` | F4 | test |
| C5 | `handcheck/fix-insecure-signin-wording.hc`: type `ws://192.0.2.1/ws` on the welcome screen, Enter, `y` after the question's 500 ms; see F1's line with that address under "Signing in to", see no `--insecure`; Ctrl+C brings the UI back | F1 | hc fix-insecure-signin-wording.hc |
| C6 | N79's entry and its Tracker row name `TestN79_UISignInNamesNoFlag` | Reproducing test | notes N79 |

## Out of scope

- The words of the UI's status-bar question and of the command-line
  lines (DESIGN §5.2 step 1, the N79 entry in DESIGN's UI notes).
- Ctrl+C at `login`'s replace question: its own BACKLOG entry.
- What the sign-in screen prints after the line (the stored-account
  lines in the test's output come from its setup).

## Stop and ask

- If any existing test other than the reproducing one has to change
  what it expects, stop: that is a decision for the user.
- If F1's line cannot come before the dial for the UI's sign-in (some
  step of `loginOutcome` ends it first), stop and say which.
