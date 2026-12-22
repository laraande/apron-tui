# fix-debug-longer-member-name: the debug log keeps a secret under a longer name

Agreed: 2026-12-22
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "`--debug` keeps a secret under a
longer member name". Found by the code review of fix-debug-quoted-secret
(2026-12-22, #576), by reading the code; not seen in use. Severity:
medium: a token that still works can stay in `debug.log`, against the rule
that `--debug` logs redact tokens. It needs `--debug` and a server that
sends the secret under a name of its own, and the file has mode 0600.

`copyMember` (`internal/debuglog/redact.go`) redacts a member of a frame
only when its name is exactly one of `secretKeys`, or `code`. So
`{"error":{"data":{"access_token":"..."}}}` leaves the token in the log, as
do `accessToken`, `Token` and `codeVerifier`. Inside a string the same
names are found since #576 (`secretParam`): in any case, in camel case, and
as the end of a longer name.

Two names of the client's own end in a secret's name: `conn_state` and
`close_code`, on the `connection ended` line (`internal/client/loop.go`,
`internal/client/bare.go`). They are attributes of a diagnostic, so members
of the log line itself; they are never in a frame. A search of the client
and of the spec found no other name, sent or logged, that the wider rule
takes and that is worth reading.

## Reproducing test

`TestLogHidesLongerMemberNames` (`internal/debuglog/log_test.go`) and
`TestRedactLeakFindsLeaks` (`internal/debuglog/redactcheck_test.go`) fail
at the brief commit:

```
log_test.go:163: secret in log: {... "error":{"code":-32602,"data":{"access_token":"SECRET-DATA"}}}}
redactcheck_test.go:452: Redact({"accessToken":"MADE-UP"}) = {"accessToken":"MADE-UP"}, <nil>; want {"accessToken":"[redacted]"}
```

The first logs each name in an error's data, at the top of a frame and
inside a diagnostic's value, then a real `connection ended` line, and
searches the log. It also wants the errors' numeric `code`, `conn_state`
and `close_code` of the client's own line kept. The second has new rows in
`redactCases` for each name and for the limits of the rule.

The brief commit also widens `redactLeak`, the check the fuzz test uses:
its list `leakNames` is gone, and `leakMemberName` matches a member by
`leakParams`, the list it uses inside strings. FuzzRedact's seeds from the
new rows therefore fail at the brief commit too.

The tests were seen to pass with a throwaway fix that follows F1 to F4, as
did every other test of the repo, and 8 million fuzz runs found nothing.
The builder may tighten them, never weaken them.

## Intended behavior

- **F1** A member's value becomes `"[redacted]"`, whatever its kind, when
  its name is `token`, `code`, `state`, `code_verifier`, `codeVerifier`,
  `credential`, `write_url` or `writeUrl`, or ends in one, in any case, at
  any depth. The names of two words are also found with a hyphen:
  `code-verifier`, `write-url`. These are the names of the rule inside
  strings, from one list in the code, so that the two cannot drift apart;
  the hyphen forms are found there too.
- **F2** A number under exactly `code`, directly inside an object under
  exactly `error`, is kept, as today. `Code`, `auth_code` and a `code`
  under `last_error` are not that and are redacted.
- **F3** `conn_state` and `close_code` are kept only as members of the
  client's own log line, at its top level. In a frame, or deeper in a
  diagnostic, they are redacted like any other longer name.
- **F4** A name that only holds a secret's name, and does not end in it,
  is left alone: `token_type`, `tokens`, `state_id`.
- **F5** More is redacted than is secret, on purpose, with no list of
  exceptions (the user's decision, 2026-12-22, for #576): `exit_code` or
  `unicode` as a server's member name loses its value.
- **F6** docs/DESIGN.md §9.6 and the comments of `Redact`, `Handler` and
  `secretKeys` (or what replaces it) say this rule. §9.6 no longer says
  that the key is matched exactly, and says why `conn_state` and
  `close_code` stay readable. The two `--debug` rows of docs/COMMANDS.md
  stay true ("under another name") and are not changed.

## Code

- `internal/debuglog/redact.go`: `secretKeys`, `secretParam`, `copyMember`
  (F1, F2, F4); how a log line is told from a frame (F3); comments (F6).
- `internal/debuglog/log.go`: `lineWriter.Write` (F3); `Handler`'s comment.
- `docs/DESIGN.md` §9.6: the bullets "by key, at any depth" and "both
  rules, by key and by name inside text" (F6).
- `docs/BACKLOG.md`: the entry is removed.
- Tests: the reproducing tests. The other tests of the package, and those
  of `internal/client` that read `conn_state` and `close_code`, stay as
  they are and pass.
- `internal/client` is not changed: its comment on `conn_state`
  (`loop.go`) stays true.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestLogHidesLongerMemberNames` and `TestRedactLeakFindsLeaks` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | Each name of F1 is redacted as a member, alone, ending a longer name, in another case, in camel case, with a hyphen (`code-verifier`, `write-url`; inside a string too) and written with an escape; string, number, object and array values all go | F1 | test |
| C3 | The names of the member rule and of the rule inside strings come from one list in the code | F1 | design |
| C4 | A numeric `code` directly in `error` is kept; `Code`, `auth_code` and a `code` under `last_error` are redacted | F2 | test |
| C5 | `conn_state` and `close_code` are kept on the client's own line, and redacted in a frame and inside a diagnostic's value | F3 | test |
| C6 | `token_type`, `tokens` and `state_id` keep their values | F4 | test |
| C7 | Hostile data: `FuzzRedact` runs 30 seconds with `-fuzzminimizetime 10x` and finds nothing | F1, F2 | test |
| C8 | docs/DESIGN.md §9.6 and the comments named in F6 say the rule and claim no more | F5, F6 | design |
| C9 | By hand, against a local aprond: run `apron-tui tail --debug` in one pane, and once it is up stop aprond in the other; then `grep 'connection ended'` its `debug.log` (tail prints the path): `conn_state` is readable, and so is `close_code` if the line has one | F3 | by-hand |

No `hc` item: nothing the UI shows changes.

## Out of scope

- `url`, `avatar` and `ext` under a longer name or in another case
  (`image_url`, `Url`): those rules stay exact.
- Names that end in something else: `access_tokens`, `token_value`,
  `password`.
- A secret in a member's name, and logs already written.

## Stop and ask

- If a test other than those named here has to change what it expects.
- If another value that the client logs on purpose is lost because of F1:
  name it, and add no exception for it.
