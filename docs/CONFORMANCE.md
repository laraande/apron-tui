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
| `connect` | Runs `apron-tui tail <server>` with the stored account. With none stored, the adapter itself opens a connection with `internal/client`'s `Bare` and holds it, sending no sign-in (only pings, if the server asks for them), as the UI's welcome screen will |
| `sign_in` | Runs `apron-tui login --no-browser --replace [--guest] <server>` |
| (login prints its link) | Reports the link to the driver as the URL to open |
| `redirect` | Hands the browser's final URL to `login`: loads it in login's loopback listener, or with `--paste`, writes it to login's stdin as a paste |
| (login fails) | Reports that the sign-in stopped |
| (tail ends on its own) | Reports an error with tail's last line, such as after a dropped connection |
| `type_code`, `open_link` | Answers with an error: apron-tui has no email sign-in |

The adapter runs the **real `apron-tui` binary** for every sign-in. It has no
sign-in code of its own, so a pass means `login` and `tail` themselves follow
the spec. A failure is almost always in apron-tui, not in the adapter. The one
connection the adapter opens itself (the welcome-screen stand-in) sends no
sign-in, but its frames, if any, still count for `core.shape.schema`.

## When to run it

CI runs both modes on every pull request that touches anything sign-in
depends on (the `Conformance` workflow, `.github/workflows/conformance.yml`),
and the PR shows a failing check on any unexpected result (it is not a
required check, so it does not block the merge button). Pull requests that
touch none of those paths start no runner for it; a change to the workflow
itself runs it too. The workflow's second job, `browser`, is another test: the
passkey sign-in in a real Chrome (CONTRIBUTING.md). Run the workflow
by hand from the Actions tab (`workflow_dispatch`) for any branch.

Run it locally too, before every PR that touches those paths (CLAUDE.md): a
failure found here costs 75 s instead of a red PR. `make conform` checks the paths
for you; by hand:

```sh
git diff --name-only main...HEAD -- cmd internal/addr internal/auth internal/client internal/proto internal/store internal/persist internal/config internal/sanitize internal/render internal/out internal/debuglog internal/notify internal/safeopen internal/signin internal/preview internal/safeget protocol go.mod go.sum
```

If it lists any file, run both modes and give each mode's result line in the
PR description. The list is written three times: `SIGNIN_PATHS` in the
Makefile, the `paths` filter in `conformance.yml`, and here (the command above
and the bullets below). `TestSigninPathsInSync` (`internal/archtest`) fails
when they differ, and `TestSigninPathsCoverSignin` when sign-in imports a
package of this module that the list leaves out. Why each path is
on the list:

- `cmd`: `login`'s flags and set-up and `tail` in `cmd/apron-tui`
  (`login.go`, `tail.go`), and the adapter itself.
- `internal/addr`: the normalized server address and the loopback test.
- `internal/auth`: the origin, the sign-in URL, the redirect, the listener,
  the paste parser, the token store.
- `internal/client`: the connection, `auth`, tokens, `Bare`.
- `internal/proto`: every frame the driver checks against the schema.
- `internal/store`: the record store `internal/client` keeps for the
  connection `tail` holds.
- `internal/persist`: where the token store writes.
- `internal/config`: the config and state folders the adapter points at.
- `internal/sanitize`, `internal/render`, `internal/out`: the sign-in
  link's checks, the link line the adapter reads from `login`, and the
  server's welcome, rendered as markdown on the sign-in screen.
- `internal/debuglog`, `internal/notify`: `login` and `tail` open the
  `--debug` frame log, and the sign-in flow copies its link with OSC 52.
- `internal/safeopen`: the bounded, regular-file open that `internal/persist`
  and `internal/config` read the token store and config through.
- `internal/signin`: the sign-in flow: the link, the redirect or its paste,
  the finish, storing the account.
- `internal/preview`, `internal/safeget`: `internal/client` imports the
  first, and through it the second, for picture previews. No sign-in step
  uses them, but `TestSigninPathsCoverSignin` counts all that
  `internal/client` imports, directly or not.
- `protocol`: the driver itself, after `git submodule update --remote protocol`
  (it may have new tests).
- `go.mod`, `go.sum`: the WebSocket library and the rest of the dependencies.

## How to run it

It needs [uv](https://docs.astral.sh/uv/), which installs the driver's Python
packages on the first run. Run from the repository root.

```sh
# Both modes, as a Go test that fails on any unexpected result (about 75 s):
go test -count=1 -v -tags conformance -run TestConformance ./cmd/apron-conform-adapter

# One mode, with the driver's own report:
uv run protocol/tests/conformance/conform_client.py \
  --adapter "go run ./cmd/apron-conform-adapter"           # redirect through the listener
uv run protocol/tests/conformance/conform_client.py \
  --adapter "go run ./cmd/apron-conform-adapter --paste"   # redirect pasted, as from a phone

# One test, showing every frame and apron-tui's own output:
uv run protocol/tests/conformance/conform_client.py -v --only 'external.A4.*' \
  --adapter "go run ./cmd/apron-conform-adapter"
```

Use the Go test's flags as written:

- `-count=1`: Go caches test results, and the cache does not see changes to
  `apron-tui` (built separately) or to the driver. Without it, a rerun after
  editing the sign-in or updating the submodule can print a cached `ok` without
  running anything.
- `-v`: the driver's report, with its `13 pass, …` line, is shown only with
  `-v`. A PR quotes that line for each mode (`listener` and `paste`).
- Without uv the test fails with "needs uv"; it does not skip.

Other driver options: `--list` lists the tests; `--json PATH` writes a
report; `--listen HOST:PORT` moves the servers when 38765–38767 are taken.
The Go test (and so `make conform`) passes `--listen` with three free
ports in a row on 127.0.0.1, for each mode, picked by chance from
20000–32767. By default the kernel hands out ports above those (from 32768
on Linux, from 49152 on macOS), so a program that asks for any free port,
as the servers in the tests of `go test ./...` do, doesn't take one before
the driver binds it. Two runs at once, or a test that binds one of these
ports by number, rarely clash. When a port is taken all the same, the
driver stops with "address already in use" before its
`servers:` line, and the test runs that mode once more on new ports,
logging the first run's output. The `uv run` forms above still use
38765–38767 unless given `--listen`.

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
| `external.A1.iss` | ext:oauth | For clients that redeem at a token endpoint | SKIP (the driver: "the client redeems on the connection, and need not read issuer") |
| `email.A1.link-server`, `email.A1.link-no-server` | 4.11.2 | Email sign-in links | SKIP (the driver: "the adapter cannot drive email"; apron-tui has no email sign-in) |
| `external.A2.webview` | 4.12.2 | The page opens in a real browser, not an embedded one | MANUAL (a person checks; apron-tui prints the link for your own browser, so it holds by design) |

The `A1`–`A5` in a test ID is the kind of attacker the rule guards against;
`shape` means plain behavior.

Notes you will see, and what they mean:

- `token.shape.latest` drops the connection twice; `tail` reconnects by
  itself (`tail: reconnecting in …`), and so does the adapter's held
  connection. A note "the client did not reconnect by itself" is a failure:
  the Go test fails on it. Look at the adapter's stderr (`-v`) for why the
  reconnect did not come within 10 s.
- "redeemed on a new connection to A" (under `external.shape.reconnect`): the
  code went out once, on the new connection. Expected.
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
  and none of your environment except `PATH` and `TMPDIR`: in particular no
  `APRON_TOKEN` or `SSH_CONNECTION`, and never your stored accounts.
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
