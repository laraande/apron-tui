# Sign-in conformance tests

The Apron spec ships a test driver, `protocol/tests/conformance/conform_client.py`,
that checks how a client signs in. apron-tui runs it through a small adapter,
`cmd/apron-conform-adapter`. This page says what the tests check, when to run
them, how to read the results, and what to do when one fails.

## What it is

The driver pretends to be two Apron servers (A and B) and their sign-in pages.
It walks the client through normal sign-ins and through hostile ones, such as
a redirect with the wrong `state`, a sign-in page link that is `javascript:`,
or a connection dropped in the middle of a sign-in. It checks every frame the
client sends against the spec's rules and its JSON schema.

The driver cannot type into apron-tui, so it talks to an **adapter**, a
program that turns its commands into what a user would do:

| Driver command | What the adapter does |
|---|---|
| `reset` | Stops apron-tui and empties its config and state folders (the adapter's own temporary ones, never yours) |
| `connect` | Runs `apron-tui tail <server>` with the stored account. With none stored, it opens a connection that sends no sign-in, as the UI's welcome screen will |
| `sign_in` | Runs `apron-tui login --no-browser --replace [--guest] <server>` |
| (login prints its link) | Reports the link to the driver as the URL to open |
| `redirect` | Hands the browser's final URL to `login`: loads it in login's loopback listener, or with `--paste`, writes it to login's stdin as a paste |
| (login fails) | Reports that the sign-in stopped |

The adapter runs the **real `apron-tui` binary**. It has no sign-in code of its
own, so a pass means `login` and `tail` themselves follow the spec. A failure
is almost always in apron-tui, not in the adapter.

## When to run it

Run both modes and report the result in the PR description when a change
touches sign-in:

- `internal/auth` (addresses, the sign-in URL, the redirect, the listener,
  the paste parser, the token store)
- sign-in in `internal/client` (auth, token handling, `Bare`)
- `login`, `tail`, or the sign-in flow in `cmd/apron-tui`
  (`login.go`, `signin.go`, `schemes.go`, `tail.go`)
- `cmd/apron-conform-adapter`
- the `protocol` submodule, after `git submodule update --remote protocol`
  (the driver may have new tests)

CI does not run it yet (docs/BACKLOG.md, "Sign-in conformance in CI").

## How to run it

It needs [uv](https://docs.astral.sh/uv/), which installs the driver's Python
packages on the first run. Run from the repository root.

```sh
# Both modes, as a Go test that fails on any unexpected result (about 75 s):
go test -tags conformance ./cmd/apron-conform-adapter

# One mode, with the driver's own report:
uv run protocol/tests/conformance/conform_client.py \
  --adapter "go run ./cmd/apron-conform-adapter"           # redirect through the listener
uv run protocol/tests/conformance/conform_client.py \
  --adapter "go run ./cmd/apron-conform-adapter --paste"   # redirect pasted, as from a phone

# One test, showing every frame and apron-tui's own output:
uv run protocol/tests/conformance/conform_client.py -v --only 'external.A4.*' \
  --adapter "go run ./cmd/apron-conform-adapter"
```

Other driver options: `--list` lists the tests; `--json PATH` writes a
report; `--listen HOST:PORT` moves the servers when 38765–38767 are taken.
The adapter's own flags: `--paste`; `--bin PATH`, which drives an `apron-tui`
you built yourself (for example with `-race`) instead of building one; and
`--rp-id`.

## Reading the results

The driver prints one line per test: **PASS**; **FAIL**, a rule apron-tui
breaks; **WARN**, a "should" it does not follow; **SKIP**, with the reason;
**MANUAL**, a rule a person checks. Indented **note** lines add detail and never
fail a run. The last line counts them.

The expected result, in both modes, is:

```text
13 pass, 0 fail, 0 warn, 3 skip, 1 manual
```

| Test | Spec | What it checks | Expected |
|---|---|---|---|
| `token.shape.latest` | 3.2.1 | After the server replaces the token, the next sign-in uses the new one | PASS |
| `token.A1.per-server` | 3.2.1 | Server A's token never goes to server B, or B's to A | PASS |
| `external.shape.query-kept` | 4.12.1 | The sign-in URL keeps the server's own query, and adds ours | PASS |
| `external.A3.pkce` | 4.12.2 | PKCE with S256 and a strong verifier | PASS |
| `external.A4.state` | 4.12.2 | A `state` on every sign-in, a new one each time | PASS |
| `external.A3.own-client-id` | 4.12.2 | Our own `client_id`, not one the server's URL carries | PASS |
| `external.A1.resource` | 4.12.2 | `resource` is the server we connected to, even when the page is elsewhere | PASS |
| `external.A4.wrong-state` | 4.12.2 | A redirect with another `state` redeems nothing | PASS |
| `external.shape.declined` | 4.12.2 | After the user declines, nothing is sent and the sign-in stops | PASS |
| `external.shape.reconnect` | 4.12.2 | After a drop in the middle of a sign-in, it reconnects and redeems | PASS |
| `external.A2.url-scheme` | 4.12.1 | A sign-in page link that is not `https` or loopback `http` is never opened | PASS |
| `webauthn.A1.rp-id` | 4.10 | No passkey ceremony for the wrong site; the passkey page is used instead | PASS |
| `core.shape.schema` | 1 | Every frame we send matches the spec's schema | PASS |
| `external.A1.iss` | ext:oauth | For clients that redeem at a token endpoint | SKIP: apron-tui redeems on the connection |
| `email.A1.link-server`, `email.A1.link-no-server` | 4.11.2 | Email sign-in links | SKIP: apron-tui has no email sign-in |
| `external.A2.webview` | 4.12.2 | The page opens in a real browser, not an embedded one | MANUAL: apron-tui prints the link for your own browser, so it holds by design |

The `A1`–`A5` in a test ID is the kind of attacker the rule guards against;
`shape` means plain behavior.

Notes you will see, and what they mean:

- "the client did not reconnect by itself; the adapter connected it again"
  (twice, under `token.shape.latest`): `tail` does not reconnect after a drop
  until M2.1. The driver connects it again. Expected until then.
- "the client resumed its session on A with A's token" (under
  `token.A1.per-server`): required. Without it, the leak check had nothing to
  catch, and the Go test fails.
- "waited up to 4.0 s after the redirect …" and "the adapter reported that
  the client stopped …": how long the driver waited for a frame that should
  not come, and that `login` ended. Expected.

## When a test fails

1. Run that test alone with `-v` (above). The log shows each frame in order:
   `frame` is what apron-tui sent, `sent` what the driver answered, `login:` and
   `tail:` lines are apron-tui's own output, and `adapter` lines are the
   adapter's events.
2. Find the rule. The FAIL line names the spec section; the test itself is in
   `conform_client.py` under its ID (search for `@test("<id>"`).
3. Decide where the fault is:
   - **apron-tui breaks the rule.** Fix it with a failing unit test first
     (CLAUDE.md, "Testing standard"), then run the conformance tests again.
   - **The spec changed** (after a submodule update). Follow the spec, and
     note the change in NOTES.md.
   - **The spec or the driver is unclear.** Add a NOTES.md entry with the
     interim choice and a `TestNxx_` test, as for any spec question.
     N58 is one: how the adapter reads the driver's instructions.
   - **The adapter is wrong.** Rare, since it only starts apron-tui and
     passes text through. Its tests are in `cmd/apron-conform-adapter`.
4. A SKIP or MANUAL that the table does not list is a failure too: the Go test
   reports it. A test that newly passes where the table says SKIP means the
   table is out of date. Update this page and docs/DESIGN.md section 11
   together.

## How the adapter works (for whoever changes it)

- `cmd/apron-conform-adapter/main.go` builds `apron-tui` (unless `--bin`),
  makes a temporary folder, and runs the adapter. Stdout belongs to the
  driver; logs go to stderr, which the driver shows with `-v`.
- `adapter.go` carries out one command at a time. Each `apron-tui` run gets
  its own `HOME`, `XDG_CONFIG_HOME`, and `XDG_STATE_HOME` under that folder,
  and none of your environment, such as `APRON_TOKEN` or `SSH_CONNECTION`.
- The reply to `redirect` goes out **before** the URL reaches `login`. The
  driver only counts what the client sends after the reply, and `login`
  redeems within milliseconds (N58).
- `ready` declares an RP ID (`localhost`) although apron-tui runs no passkey
  ceremony at all. Without one, `webauthn.A1.rp-id` would skip, and the
  passkey page would go unchecked (N58).
- `connect` gives a running `login` up to 3 s to finish storing its account
  before it stops it, as a user waits for `login` to end.
- Everything the adapter writes goes through `internal/out` and
  `internal/sanitize`, like every command under `cmd/` (the archtest checks
  this).
- Unit tests use the test binary as a stand-in for `apron-tui`
  (`TestMain`, `FAKE_APRON_TUI`). `conform_test.go` (build tag
  `conformance`) runs the real driver and holds the expected result. Change
  it together with the table above.
