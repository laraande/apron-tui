# fix-conform-redirect-after-login: two replies to a late redirect

Agreed: 2026-12-19
Kind: fix

## Symptom

Fixes the `docs/BACKLOG.md` Bugs entry "The conformance adapter answers
a redirect after its login ended", found by the M2 code review
(2026-12-15, `cmd`) by reading the code. Severity low: the test driver
only; the conformance suite does not send that order today.

Once a `login` run has ended (it signed in, or failed), its process
stays in `a.login` (`cmd/apron-conform-adapter/adapter.go`), so
`redirect` finds it and replies `done`; the handover that runs after
the reply (N58) then fails, and the adapter emits an `error` event for
the same command. The driver gets two replies to one `redirect`.

Both redirect modes do it, not only `--paste` as the entry says:

- `--paste`: `error: pasting the redirect: write |1: file already
  closed` (the stdin pipe of the ended process).
- the listener: `error: loading the redirect: ... connection refused`
  (login's loopback listener is gone).

## Reproducing test

`TestRedirect_AfterLoginEnded` (`cmd/apron-conform-adapter/adapter_test.go`)
fails at the brief commit:

```
adapter_test.go:591: reply map[event:done id:d3], want the error that no sign-in is waiting
adapter_test.go:597: a second reply to the redirect: map[event:error message:pasting the redirect: write |1: file already closed]
```

and the same for the listener subtest, with `loading the redirect`.

It runs both modes (`paste=true`, `paste=false`). The fake apron-tui
gets a `signedin` mode in which `login` prints one line and exits 0.
After `connect` and `sign_in`, the test waits on the login process's
`done` channel, so the `redirect` meets a login that has ended, not one
still running. It sends a redirect to `127.0.0.1:1` (closed: a load
fails at once), wants one reply, the `error` of F1, then sends another
command and wants no event between the two replies (any event of a
handover would come before the later reply). The builder may tighten
it, never weaken it.

## Intended behavior

- **F1** A `redirect` with a URL, when the last `login` has ended
  (whether it succeeded or failed), replies once, with today's text for
  no login at all, and hands nothing over:

  ```json
  {"event":"error","message":"no sign-in is waiting for a redirect","id":"..."}
  ```

- **F2** A `redirect` while `login` runs is as today: `done` first,
  then the handover (N58).
- **F3** A `redirect` with a `null` URL is as today: `done`, nothing
  handed over, whatever the login's state.
- **F4** A `sign_in` after an ended login starts a new one, and a
  `redirect` then reaches the new login.

## Code

- `cmd/apron-conform-adapter/adapter.go`: `redirect` treats a login
  whose process has ended like no login (how it knows, such as `done`
  closed or the slot cleared in `watch`, is the builder's choice; a
  cleared slot must keep `stop`, `settle` and `stopAll` right).
- Tests: the reproducing test and its `signedin` fake mode; others
  unchanged.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestRedirect_AfterLoginEnded` fails at the brief commit and passes at HEAD, not weakened | Reproducing test | test |
| C2 | A login that ended with an error (the fake's `decline` mode, after its `stopped` event) gets the F1 reply too, in both modes | F1 | test |
| C3 | TestRedirect_Paste, TestRedirect_Listener and TestN58_DoneBeforeHandover (N58: `done` before the handover) pass unchanged | F2 | test |
| C4 | A `null` redirect after the login ended replies `done` and emits nothing more | F3 | test |
| C5 | After an ended login, a new `sign_in` and a `redirect` with `--paste` paste the URL into the new login | F4 | test |
| C6 | `go test -count=1 -v -tags conformance -run TestConformance ./cmd/apron-conform-adapter` passes, both modes, with the counts of docs/CONFORMANCE.md | F2 | test |

## Out of scope

- A login that ends between the check and the handover still gives
  `done` and then an error event: the handover runs after `done` by
  N58, so that race stays. Not fixed here.
- Any change to `conform_client.py` (under `protocol/`) or to what the
  adapter declares in `ready`.

## Stop and ask

- If the fix needs any change to the reply's words or to a mode other
  than the two above, return the question.
