# fix-debug-quoted-secret: the debug log keeps a secret quoted in a string

Agreed: 2026-12-22
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "`--debug` logs a secret that a
server quotes inside a string". Found by the code review of
fix-m2-review-tests (2026-12-22, #573); not seen in use. Severity:
medium (the user's call, 2026-12-22, with all four forms in one fix): a
token that still works can stay in `debug.log`, against the rule that
`--debug` logs redact tokens. It needs `--debug` and a server that quotes
the secret, and the file has mode 0600.

`Redact` (`internal/debuglog/redact.go`) redacts by key in the frame's own
JSON, but inside a string value it has only the pattern `secretParam`:
`token=`, `code=`, `state=` or `code_verifier=`, at a word boundary, up to
a `&`, `#`, `"` or white space. Four forms pass it:

- JSON quoted in a string: `bad params {"token":"..."}`;
- a longer name: `access_token=...` (no word boundary before `token`);
- a percent-encoded `=`: `token%3D...`;
- a quoted value: `code="..."` (the value ends at its opening quote, so
  the line reads `code=[redacted]"..."`).

So a server that answers a bad `auth` with an error whose message quotes
the request puts the token in the log, in the `recv` frame and again in
any diagnostic that carries the message. All lines go through `Redact`
(`Log.Frame`, `lineWriter.Write`, `Log.header`), so the fix is in one
place. `Handler`'s comment (`internal/debuglog/log.go`) says such a
diagnostic cannot leak a secret, which is not true today.

## Reproducing test

`TestLogHidesQuotedSecrets` (`internal/debuglog/log_test.go`) and
`TestRedactLeakFindsLeaks` (`internal/debuglog/redactcheck_test.go`) fail
at the brief commit:

```
log_test.go:136: secret in log: {... "message":"bad query access_token=SECRET-2 (request a1)"}}}
redactcheck_test.go: Redact(["token%253dMADE-UP"]) = ["token%253dMADE-UP"], <nil>; want ["token%253d[redacted]"]
```

The first writes an error reply and a diagnostic for each of the four
forms and searches the log. The second has a new row in `redactCases` for
each form and its edges (a cut-short value, an escaped quote, JSON quoted
twice, an object, a number). The brief commit also widens `redactLeak`,
the check the fuzz test uses: it now works out from the input where each
secret starts and ends, with its own scanner, and wants exactly
`[redacted]` there and every other character unchanged. FuzzRedact's
seeds from the new rows therefore fail at the brief commit too.

The tests were seen to pass with a throwaway `Redact` that follows F1 to
F5, and 3 million fuzz runs found no difference. The builder may tighten
them, never weaken them.

## Intended behavior

In every string value that `Redact` copies:

- **F1** A secret's name is `token`, `code`, `state`, `code_verifier`,
  `credential` or `write_url`, in any case, also as the end of a longer
  name (`access_token`, `accessToken`, `exit_code`). `credential` and
  `write_url` are new inside strings; by key they are secrets already.
- **F2** A value follows the name and one of:
  - `=`;
  - `=` percent-encoded once or more: `%3D`, `%253D`, in any case;
  - the name's closing quote (`"` or `'`, with any backslashes before
    it), then a `:` with or without white space around it, as in JSON.
- **F3** The value is replaced by `[redacted]`; everything else in the
  string, the quotes too, stays as it was:
  - in quotes (`"` or `'`): up to the closing quote, where a backslash
    escapes the character after it; the quotes may hold white space;
  - not in quotes, after `=` or its encoded form: up to `&`, `#`, `"` or
    white space, as today;
  - not in quotes, after `:`: up to `,`, `}`, `]` or white space.
- **F4** Where the end is not clear, the rest of the string is redacted:
  no closing quote (cut short), an opening quote with backslashes before
  it (JSON quoted twice), or a value that starts with `{` or `[`.
- **F5** The search goes on after each value, so every secret of a string
  is found, in one pass over it. A name with no value after it (`the
  token "A"`, `state: B`) is left alone.
- **F6** More is redacted than is secret, on purpose: `exit_code=1` in a
  chat message, and the number in a quoted `{"error":{"code":-32001}}`,
  become `[redacted]`. The code of a real error frame is kept, as today.
- **F7** The comments of `Redact` and `Handler` and docs/DESIGN.md §9.6
  name the forms that are covered, and say that a secret quoted in
  another form is not found. `Handler`'s no longer says "cannot leak".

## Code

- `internal/debuglog/redact.go`: `secretParam` and the string case of
  `copyValue` (F1 to F6); `Redact`'s comment (F7).
- `internal/debuglog/log.go`: `Handler`'s comment (F7).
- `docs/DESIGN.md` §9.6, "in every string value" (F7).
- `docs/BACKLOG.md`: the entry is removed.
- Tests: the reproducing tests. The other tests of the package stay as
  they are and pass.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestLogHidesQuotedSecrets` and `TestRedactLeakFindsLeaks` fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test |
| C2 | Each name of F1 is redacted inside a string, alone and as the end of a longer name, in any case | F1 | test |
| C3 | Each separator of F2 is found: `=`, `%3D`, `%253d`, and a colon after `"`, `'` and `\"`, with and without white space | F2 | test |
| C4 | Each end of F3 is kept with the text after it, an escaped quote does not end a value, and `=` values end where they did before | F3 | test |
| C5 | Each unclear end of F4 redacts the rest of the string | F4 | test |
| C6 | Two secrets of different forms in one string are both redacted; a name with no value changes nothing | F5 | test |
| C7 | A real error frame keeps its numeric code; the same frame quoted in a string does not | F6 | test |
| C8 | Hostile data: `FuzzRedact` runs 30 seconds with `-fuzzminimizetime 10x` and finds nothing | F3, F5 | test |
| C9 | docs/DESIGN.md §9.6 and the comments of `Redact` and `Handler` name the covered forms and claim no more | F7 | design |
| C10 | By hand, against a local aprond: with `apron-tui tail --debug` running, post one message holding the four forms with made-up secrets; then `grep` its `debug.log` (tail prints the path) for the secrets: no match, and the message's line shows `[redacted]` four times | F3 | by-hand |

No `hc` item: nothing the UI shows changes.

## Out of scope

- Other ways to quote a secret: percent-encoded JSON
  (`%22token%22%3A%22...`), `token: ...` without quotes, `Bearer ...`, a
  token alone. F7 says they are not found.
- Member names in a frame that hold a secret, and new names redacted by
  key (`access_token` as a frame's own member): the by-key rule stays.
- Logs already written: they are not rewritten.

## Stop and ask

- If a test other than those named here has to change what it expects.
- If a diagnostic of the client's own loses a value it means to show
  because of F1 (a string with `..._state=` or `..._code=`): name it.
