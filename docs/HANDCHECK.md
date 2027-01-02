# Hand-check reports: publishing and independent runs

Status: PRs 1 and 2 below are built (#77, #79, #81, #83), and PR 3's
`include` check (#243); the rest of PR 3 on is still a proposal, so the
checks this page gives as "PR 3, not yet built" are not in the runner.
Builds on the hand-check runner (`tools/handcheck`, `make handcheck
PR=<n>`, from #74), which writes a report page in the local cache, and
on #75, which offers to post the results on the pull request as a
comment (text only). Scenarios, checks, steps and the
runner's flags are described in handcheck/README.md.

## The goal

A hand check today is a run on the developer's Mac, with a report page in
the local cache (one per scenario, the newest 20 kept); with #75,
if the developer says yes, also a comment on the pull request with the
results and the screens as text. The end state:

- every pull request run that can be repeated can leave a **published
  report** (from the Mac when the developer says yes; from the Pi always),
  tied to the pull request and to the exact commit it tested;
- the pull request shows the result where reviewers look: a comment with
  the totals and a link to the full report (what else it holds is open
  question 3);
- the report has a **recording**: every screen of the run, frame by
  frame, to step through, so you can see what happened without watching
  the panes;
- the report holds **everything needed to run it again**: what was tested,
  with which tools, where, by whom, and the command;
- runs come from the developer **and from runners the pull request's
  author does not control**: an agent that re-checks open pull requests
  periodically in a clean environment, so a pass doesn't depend on the
  author's machine or setup. A pass means the pull request's own
  scenarios pass; whether they test the change is the reviewer's call.
  (This guards against mistakes, not against a hostile author: code under
  test can always recognize the test.)

How other tools do it: the full report is hosted (Playwright's HTML
report, Allure), and the pull request gets a summary, images and a link
(Chromatic, Percy, Argos; VHS for recorded terminal sessions). GitHub
strips styles from comments and has no API to attach files, so a styled
report can't live in the comment itself.

## What a report is tied to

A pull request moves: a pass is only true of the commit it ran on. So a
report belongs to the pull request's **head commit**: the commit that was
built (the hash the build used, not the head read again afterwards). The
pull request shows it in up to three places:

1. **A comment** (first): the totals, the commit tested, each check's
   result, and a link to the run's page on Pages; perhaps the screens each
   check was judged on as SVG images, or the recording (open question 3).
   It is posted only when the developer says yes, and only once the run's
   page is served (the runner waits for its URL to answer 200), so its
   link (and any images) work when it appears. One comment per pull
   request and runner, edited on each run: the latest run on top, the
   earlier ones a line each (handcheck/README.md). The
   Pi's runner posts no comment (its App can't); its check run links the
   page.
2. **A page per run** on GitHub Pages (one page covering every scenario of
   the run, a section each), and a list per pull request:

   ```
   handcheck/                                the runs of every pull request
   handcheck/pr-73/                          pull request 73's runs: commit, runner, time, result
   handcheck/pr-73/<sha12>/<time>-<runner>/  one run: index.html, run.json, log.txt
                                             (and screens/*.svg, if the comment shows screens)
   ```

   These live at the top of this repository's `gh-pages` branch, which
   Pages serves (classic build, root folder). `pages-publish.sh` and
   `tools/pages-index` own `mockups/`, `pr-preview/`, `data/` (with
   `roi-push.sh`, which writes `data/roi/`), `health/`, `journal/` and the front
   pages (`index.html`, `plan.html`, `tech-tree/`, `backlog.html`,
   `health.html`, `roi.html`), and no run deletes a top-level folder it
   doesn't own, so `handcheck/` stays when the pull request closes (a
   folder under `pr-preview/pr-<n>/` would be deleted with the preview).
   A merged pull request keeps the record of how it was checked. Every
   published run is kept.
3. **A check run** (later, with the GitHub App), one per runner:
   `handcheck (mac)` or `handcheck (pi)`, linking to the page. Only Apps
   can create check runs, only the App that created one can update it,
   and the pull request shows which App created each (a commit status, by
   contrast, can be posted under any name by anyone with
   `statuses: write`, and a newer one replaces the old in the pull
   request's view). A new push has no check from a runner until that
   runner checks it again, so an old pass never reads as current. The
   conclusions:
   - `success`: every check passed;
   - `neutral`: the pull request has no hand-check scenarios;
   - `failure`: a check failed (after one retry, below), or the pull
     request's code doesn't build (titled "doesn't build");
   - `timed_out`: the run passed its time limit;
   - `cancelled`: the runner was stopped, or a new push superseded the
     run;
   - `action_required`: the runner could not run it (rex, the container),
     with a reason from a fixed list;
   - status `in_progress` (no conclusion yet) while a run is under way.

   Never `neutral` or `skipped` for "couldn't run": a required check
   counts them as passing. The summary gives the totals (counts only,
   never text from the pull request); the check run's text carries the
   full sha256 of the published `run.json` (the bytes after the publish
   step adds the publisher), and the title its first 6 hex digits
   (`4 passed, 0 failed · run 3f2a9c`), so the page can be checked against
   the check. (A ruleset could require the check from that App; we don't:
   independent runs are informational, see below.)

## The recording

The runner already captures the panes after steps and while it waits for
something to appear. It keeps every capture that differs from the one
before as a **frame**, with its time since the start and the step it
belongs to (`key ctrl+k`, `see "new messages"`, with the scenario line),
and also captures once after every step that sends input, starts
apron-tui or sets a pane's size. Frames are rex's own
screens, already drawn, so nothing has to emulate a terminal again and
the client's raw output is never replayed.

The report page shows them in a **frame stepper**: the panes side by
side as the report draws them, a frame at a time, with the step and the
time beside it; previous and next, the first and last frame, and a jump
to each check's frames; where it opens is in handcheck/README.md, the
home of what the built runner does. The stepper is plain HTML and CSS
(a radio button per frame, visually hidden but kept for keyboard stepping,
`:checked` showing its frame, a radio group per scenario), so it works
with script off. One small inline script adds **playback**, as a chess
site replays a game: play moves to the next frame about once a second
(at half, normal or double speed) from the frame shown, and pause leaves
you on the frame it stopped at, to step on from there; it also adds
`Home` and `End`. The page allows that script by its SHA-256 hash in the
Content Security Policy, and no other (chosen 2026-12-05, with the
mockup).

Limits, so a long run stays a usable page:

- a frame identical to the one before is dropped; every other frame is
  kept, up to 600 frames and 8 MiB per scenario, and 16 MiB for the whole
  page. Past the cap, every
  step's last frame is kept and the frames in between are thinned evenly,
  and the page says how many were left out;
- their text is escaped as the report's screens are; the redaction a
  published page needs (exact values, paths) comes with publishing, for
  frames and screens alike.

Timing is as fine as the captures: a step, and the changes seen while
waiting. Not every repaint the client makes is seen, and `type` shows
its text in one jump.

The same frames can later make an **animated SVG** (each frame a group,
shown in turn by SMIL `<set>` elements: no script and no CSS), which
plays in a GitHub comment, as terminal recordings made with termtosvg or
svg-term do. Whether the comment shows it is open question 3; it would
be a thinned cut, kept under the size limit of GitHub's image proxy,
not the full recording.

## Screens as images

If the comment shows screens (open question 3): GitHub shows images in a
comment only from a URL, and has no API to upload one, so each screen a
check was judged on is published as an SVG beside the run's page
(`screens/<check number>-<step number>.svg`), and the comment embeds those
URLs. GitHub fetches comment images through its image proxy (camo), which
caches them for a while: a screen pruned or deleted from Pages can still
show in the comment for some time (camo URLs can be purged), and after
that an old comment's images break.

The SVG is drawn by the runner from the same parsed runs (`parseRuns`) the
report uses: a `<rect>` per background run, a `<text>` per run placed at
its column (wide characters take two) with a `textLength` that keeps it
to its cells, a monospace `font-family`, and the palette's colors as fill
values. It carries no script, no `foreignObject`, no links, no external
references and no CSS beyond fill and font attributes; every character of
screen text is escaped, and a test parses every SVG the runner emits and
refuses any element or attribute outside that list. The animated
recording adds `<g>` and `<set>`, with `attributeName` only
`visibility`, `to` only `visible` or `hidden`, and `begin` and `dur` only
time values; the test checks those values too. In the comment the SVG
is shown as an image (`<img>`), which never runs script or loads
anything; only opening the file itself would, on the Pages origin,
which can't send a Content Security Policy header. Hence the list.

## What a run records: run.json

Each run writes `run.json` next to its page (the page shows the same
fields at the top). The full set comes with pull request 3; pull request
2 records the commits, the runner and the results.

| Group | Fields |
|---|---|
| What was tested | repository URL, pull request number, head commit, the merge base it was compared against; each scenario's path and sha256 |
| With what | the runner's commit (`tools/handcheck`) and its repository URL; the sha256 of the runner checkout's `handcheck.conf`, and the `server-commit` the pull request's copy named, if any; aprond's commit and repository URL; for the client and aprond binaries, `go version -m` (Go version, `CGO_ENABLED`, `GOARCH`, flags, tags); `GOTOOLCHAIN`, `GOFLAGS`, `GOEXPERIMENT`; rex's version (`rex version`, and only the `version:` and `api:` lines of `rex server status`); the container image digest, if any |
| Where | the runner name (`mac`, `pi`) and isolation (`none`, `container`); OS and architecture; pane size, timeout and flags; the panes' terminal settings (`TERM`, `COLORTERM`, `NO_COLOR`, `CLICOLOR_FORCE`, `RUNEWIDTH_EASTASIAN`, `LANG`, `LC_ALL`); whether a rex app was attached to the session during the run |
| When | start and end times; whether this was a retry, and the first run's failed checks |
| Result | each check: label, PASS/FAIL/not run, the failed step's line and error; totals |
| Again | the command that repeats it |

The **publish step adds who published it**: on the Mac, the GitHub login
`gh` is signed in as (the comment's author; the push uses git's own
credentials, which should be the same account); with the App, the App's
name (`GET /app`, with its key). The run itself holds no token. The
user-name and host-name checks below run before the publisher is added.
The publish step takes the pull request number, the commit, the runner
name and the check name from its
own inputs, never from `run.json`, and refuses a `run.json` whose values
differ.

Versions come from the binaries (`go version -m`), not from the tools in
use at publish time: builds are cached per commit and package, and a
cached binary may come from an older Go. The terminal settings change what
the screens show, so `client-env` sets them to fixed values and `run.json`
records them. rex can only be recorded, not pinned: old preview builds
can't be reinstalled.

aprond is built at the pull request's `server-commit` if its copy of
`handcheck.conf` names one (checked to be on the server's `main`, from
pull request 3),
otherwise at the runner checkout's.

### Repeating a run

`AT=<sha>` builds a pull request at a given commit, and `BASE=<sha>`
compares against a given merge base (after a merge, main contains the
head, and comparing against main would find no scenarios). The "Again"
command spells out everything:

```sh
git clone <runner repo> && git -C <runner repo> checkout <runner commit>
# beside it: ../apron-server-go from <aprond repo URL>, with <aprond commit> fetched
make handcheck PR=73 AT=<head sha> BASE=<merge base>
```

A run **is published only if it can be repeated** that way:

- it is a `PR=` run (not a run of the local working tree, not `-ref`),
  and `-remote` resolves to this repository (a fork's `origin` would name
  the fork's pull request 73);
- no `-step` and no `pause` step (a person could press keys in the panes);
- the runner checkout is clean in `tools/handcheck`,
  `handcheck/handcheck.conf`, the `Makefile`, `go.mod` and `go.sum`, and
  its HEAD is on `main` (an ancestor of `origin/main`);
- aprond's commit is on its public repository;
- the scenarios come from the pull request.

Other runs still write their reports, only not to Pages. Until the third
pull request below adds `AT=` and `BASE=`, a published run records its
commits and the plain `make handcheck PR=<n>` command, and says that
repeating it at that commit needs them.

## Untrusted input

A pull request supplies more than the client's code. Its scenarios are
read by the runner (and an `include` names files), its `server` steps
(but `server restart`) add flags to aprond's command line, its
`servers-entry` steps add addresses to the client's server list, it
chooses aprond's commit, and its client runs (the login commands too).
So:

- **A published run's runner comes from `main`**, never from the pull
  request's tree: the pull request's code is only what the runner builds
  and runs. Publishing refuses a runner at a commit not on `origin/main`.
  A local run uses the runner of the checkout it starts from, and
  `make handcheck PR=<n> RUNNER=pr` runs the pull request's own runner
  on purpose; neither can be published.
- **`include` stays inside the scenarios folder** (`handcheck/`,
  subfolders included): the path, joined to the including file's folder,
  must pass `filepath.IsLocal` (an absolute path is refused), and it and
  the scenario itself are opened through an `os.Root` on the scenarios
  folder, so a symlink can't lead out. A symlink that stays inside must
  be relative, and a pull request's run of its own scenarios unpacks them
  without symlinks, so there its includes must name real files. A
  path that would leave is refused before it is read, so a parse error
  never quotes a file outside the scenarios folder. A scenario named on
  the command line from outside the folder is the user's own: its folder
  is the root.
- **`servers-entry` writes only the run's server list**: the file is
  `handcheck.conf`'s `servers-file`, which must start `{config}/` (the
  run's own config folder) and is the runner checkout's, never the pull
  request's; it is opened through an `os.Root` on that folder, so a
  symlink there can't lead out. The address is written as one TOML
  string: control characters and bytes other than UTF-8 are refused.
- **`server` steps can't change where aprond listens** (PR 3, not yet
  built): `--addr` in a scenario is refused.
- **The pull request's `server-commit` must be on the server
  repository's `main`** (an ancestor of it), not any commit that happens
  to be fetched (PR 3, not yet built; today only publishing checks it).
- **The client runs with a clean environment** (PR 3, not yet built):
  the login commands get
  only `PATH`, `HOME` (the run's), the `client-env` values and the fixed
  terminal settings, not the runner's own environment.
- **Text from the pull request is inert wherever it is published**: in the
  comment (no mentions, references, links, images or markup: #75
  does this), on the page (escaped), in the SVGs (escaped).
- On the unattended runner, **the whole run is contained**: see below.

On the developer's Mac the pull request's code runs unsandboxed, as the
developer, with the keychain and `gh`: run only pull requests whose code
you have read.

## Publishing safely

Pages is public, like the repository. Before a report leaves the machine:

- **Exact values first**: the runner knows every sign-in code and token
  it handled (the one in the write address of a shared file or a
  terminal embed too), and replaces each with `…` everywhere: log,
  screens, error text (a failed
  login's error includes the client's output) and `run.json`. aprond's
  log also writes a sign-in link that carries a token, and the uploads
  folder with the home path.
- **Paths**: both binaries are built with `-trimpath`. The home directory
  becomes `~`, the checkout `$CHECKOUT`, the cache `$CACHE`, the temporary
  directory `$TMPDIR` (`/var/folders`, `/private/var`), and the module cache
  and `GOROOT`, in every field, the log and the screens (on the text before
  it is drawn, with wrapped rows joined). Scenario paths are published
  relative to the repository. The host name is not recorded, only the
  runner name. The host name becomes `HOST`, in full and before its first
  dot (as a prompt shows it), in any case, wherever it stands as a whole
  name (an escape just before it, such as a colour or `%2F`, doesn't
  join it to a word). Publishing, and posting the comment, is refused if
  the local user name or the host name, as a whole name, is still in the
  report, read without zero-width characters and also with wrapped rows
  joined; the `HOST` placeholder itself doesn't count (a machine named
  `host` would find itself in it), but a name split next to it does (`MY`,
  then `HOST` on the next row, for a machine named `myhost`), and so does
  the whole domain after it when the full name wrapped at a row's end and
  only its short name was replaced (`HOST.corp-`, then `secret.net` on
  the next row, for `build-box.corp-secret.net`). A domain cut short
  (`HOST.corp-sec…`) isn't found, and a domain that is only a generic
  name (`local` or `lan`, say, but not `corp.local`) isn't refused as the
  machine's name. A host name
  that is a plain word (letters only, such as `server` or `dev`) can be in
  a report as an ordinary word, which the check can't tell from the name:
  the refusal then says so, and renaming the machine gets past it. A stock
  name (`Mac.localdomain`'s `mac`, `raspberrypi`, `localhost`) or one
  under 3 characters is no private name and is left as it is; so is a
  longer word that holds the name: "macOS" stays "macOS".
- **Addresses**: a hand check is set up to talk only to aprond on
  loopback, but a scenario can point the client elsewhere (a
  `servers-entry` address, or one typed into the UI), and on the Pi the
  run has no other network; the check is a backstop. A report may hold
  loopback addresses (`127.0.0.1`, `::1`),
  `0.0.0.0` and `::`, `localhost`, `github.com`, `link.apron.chat` (in
  an Apron link as the client writes it, to a server a report may name;
  one with a token, or in another form, refuses the report), the example
  and test domains of RFC 2606, and hosts that the scenario text names
  (already public in the pull request). Publishing, and posting the
  comment, is refused for any other host in a URL, an email address or
  an IPv4 address, and for any host on a list in a local file outside
  the repository (where a server address that must stay private can
  live), compared after normalizing (case, zero-width characters,
  wrapped rows, other spellings of an IP address, a port or a colon
  after one); a list file that exists but can't be read refuses both.
  A host cut at a row's end (`https://chat.exa`, then `mple.com`; an
  email address too, `admin@chat.scenario-h`, then `ost.net`) is read by
  its joined host only, unless the cut is next to a dot (the host ends
  with one, hyphens after it aside, or the joined host goes on with
  one), the host holds a character other than the letters a to z,
  digits, dots and hyphens (`*`, `_`, `é`), or an email domain is cut
  right after a hyphen or with a dot past where its address would end:
  then the cut part is read too, on the safe side (an email address cut
  next to a dot has no cut part a host can be read from, when that part
  has no dot of its own). A row's end is spaces or tabs, then a line
  break (`\r\n` too). Only the joined host at the same place counts. The
  text can't tell such a cut from a whole host that ends a row when the
  next row starts with host characters (`secret.net`, then
  `x.example.com`): that host is read by its joined host only and can
  pass, so an address that must never be published belongs in the list
  file, which is searched in every form. An address in markdown
  emphasis (`_admin@chat.example.com_`, `**https://chat.example.com**`)
  is read without the marks.
- **The server log**: kept in full locally; published as `log.txt` (up to
  1 MiB) with sign-in codes and tokens replaced by `…`.
- **Screens** show whatever the pull request's client draws, so the
  redaction above applies to them too. The real guarantee is structural:
  nothing private is readable where the client runs (on the Pi: a neutral
  `HOME`, a user of its own, no home directory mounted, never the Pi's own
  apron-tui config or state).
- **The publish step renders the pages itself**, with the runner from
  `main`, from `run.json`, the log and the raw captures (the judged
  screens and the recording's frames), and publishes only the
  `index.html`, `log.txt` and any SVGs it made and `run.json`, nothing
  else from the run's directory. It refuses a `run.json` that fails strict
  validation (numbers, 40-hex commits, the result values, the runner name
  from a fixed list). Every page carries a Content Security Policy as the
  first element of its `<head>` (a `<meta http-equiv>`: Pages can't send
  headers): `default-src 'none'; script-src 'sha256-…'; style-src
  'unsafe-inline'; img-src 'self'; base-uri 'none'; form-action 'none'`,
  where the hash is the recording's playback script's, fixed in the
  runner on `main`: no other script runs, so text from the pull request
  can never become one. Text from the pull request
  (scenario labels, screen text) is escaped, as the report already does;
  only the screen drawing (`redraw`, and the SVG) emits markup, and URLs
  are built only from numbers and hashes. The Pages origin is shared with
  the mockups, the journal and every other page of the account, so a
  report must never carry markup of its own; the list pages treat the
  `run.json` files already on `gh-pages` as untrusted too.
- **Once published, always published**: `gh-pages` keeps its history, and
  GitHub's image proxy caches any screens the comment shows for a while,
  so a leak stays after the page is deleted. A person is asked before a
  report leaves the Mac; `PUBLISH=yes` skips the question and relies on
  the automatic checks alone, as the unattended runner does.
- **Remote URLs**: the push uses a credential helper, never a token in a
  URL; any user info in a URL recorded in `run.json` is removed.

On the Mac, publishing works like the comment in #75: after a `PR=` run
the runner renders what it would publish into the run's folder, shows its
path, and asks first, default no (handcheck/README.md gives the
question and its `PUBLISH=` answers). This question replaces the
comment's; `COMMENT=yes` still posts the text-only comment without
publishing (for a run that can't be repeated, say). `handcheck publish
<run dir>` publishes a run read earlier. The push goes to `gh-pages`
itself, retrying a push that loses a race and building `handcheck/` and
`handcheck/pr-<n>/` again from the fetched tip on each attempt, so runs
that publish together keep each other's entries. (`pages-publish.sh`
accepts only `mockups` or `pr-preview/pr-<n>/mockups`, so it can't be
reused as it is.)

## Who can publish, and why it counts

- **First, the developer's own credentials**: the Mac pushes to
  `gh-pages` with the developer's git credentials and posts the comment
  with `gh`, as the developer. The page and the comment are as
  trustworthy as the developer's word: nothing yet tells a reader which
  machine ran it.
- **Then a GitHub App per runner** (`handcheck-mac`, `handcheck-pi`), each
  installed on this repository only, with `Checks: write`, `Contents:
  write`, `Pull requests: read` and `Metadata: read`, and no Workflows
  permission (so it can't change `.github/workflows`). A reader, or a
  ruleset, trusts `handcheck (pi)` only from the Pi's App: the Mac's App
  could create a check named `handcheck (pi)`, but the pull request shows
  it as handcheck-mac's, and a reader ignores it. Each machine holds its
  own App's private key, which mints one-hour installation tokens; a key
  can be revoked alone. On the Mac the pull request's code runs as the
  developer and can reach the key: that is why you run only pull requests
  you have read. The key is never inside the Pi's container.
- `Contents: write` **can't be limited to one branch or path**: the App
  could push to every branch but `main` (the ruleset requires a pull
  request there), open pull requests' branches included, create and
  delete branches and tags, publish releases, rewrite any page on
  `gh-pages` (the journal and mockups too), and merge any open pull
  request whose required checks pass (`main`'s ruleset requires 0
  approvals). A ruleset restricting creation, update and deletion of
  every branch except `main` and `gh-pages`, and of tags, with only the
  repository admin as bypass (Dependabot needs a bypass too),
  keeps the pushes to `gh-pages`; merging and
  a leaked key's power over the whole site remain. Open question 1 asks
  how to narrow it further.
- **The check run is the record; the page is not.** Only the App can
  create or update its check runs. A `gh-pages` commit's author is free
  text, git doesn't record who pushed, and the Pages workflow also pushes
  there with `GITHUB_TOKEN`, so the page proves nothing by itself: the
  check run's sha256 of `run.json` ties it to the check.

## The independent runner

The Raspberry Pi is the primary target, so its runs also check
`linux/arm64` at the Pi's speed. It is also the user's everyday machine,
with apron-tui's tokens in `~/.local/state`, SSH keys, other rex sessions
and the home network. So on the Pi:

- **The whole run happens in a container**: the runner (which parses the
  pull request's scenarios), aprond (whose commit and flags the pull
  request chooses), the builds and every run of the client (the login
  commands too). It holds no token, mounts none of the user's files, has
  no writable cache shared with anything outside it (a binary in a shared
  cache would be run again later), builds with `GOTOOLCHAIN=local` and
  `CGO_ENABLED=0`, and has limits on CPU, memory, processes, disk and
  wall-clock time. It has network for the build phase only (Go modules,
  not the home network) and only its own loopback while the client runs.
- **rex is a way out**: a pane that can reach a rex server can open panes
  that run outside the container, or capture other panes, the Pi's own
  apron-tui session among them, and draw them on its screen to be
  published. So the hand check has a rex server of its own, run as a user
  of its own, and the container sees no rex socket and can't reach any rex
  server's port.
- **Only the publish step, outside, holds the Pi App's private key**, as
  a separate process (or user) that never runs code from the pull
  request, and it treats everything the container wrote as untrusted.

The steps:

- **First:** the developer runs `make handcheck PR=<n>`, reads the report,
  and answers yes to publish it and post the comment (pull request 2
  below).
- **Next:** the runner on the Pi checks one pull request by hand in the
  container (pull request 5a), then on its own (pull request 5b): every so
  often it lists open pull requests, picks those whose head commit has no
  `handcheck (pi)` check created by the Pi's App, or one still in progress
  past the time limit (which it first ends as `timed_out`), marks the
  check in progress, and checks and publishes each. It always ends the
  check it started (when it couldn't run it too). It skips pull requests
  from forks (`head.repo` differs from the repository). Which others it
  runs is open question 2; until it is decided, it runs none on its own.
- **Maybe later:** a self-hosted GitHub Actions runner on the Pi, started
  by a `handcheck` label. A fork's pull request supplies its own workflow
  file, so our workflow's triggers can't keep it off the runner: this
  needs "Require approval for all external contributors", an ephemeral
  (just-in-time) runner, and the same container. GitHub advises against
  self-hosted runners on public repositories.

Independent runs are informational: the user merges pull requests, and a
failing `handcheck (pi)` is a reason to look, not a lock.

## Pull requests

1. **The recording** (done, #77): frames kept as the runner captures them, and
   the frame stepper on the local report page, with the caps; a mockup
   of the stepper first. Nothing is published, so nothing is redacted
   yet.
2. **Publishing from the Mac** (done: 2a #79, 2a′ #81, 2b #83): the run's page with its recording and a
   small `run.json` (the commits, the runner, the results) published to
   `handcheck/pr-<n>/…` on this repository's `gh-pages` with the
   developer's git credentials; the per-pull-request list; the comment
   from #75 with a link to the page (and what open question 3 decides);
   the prompt (`PUBLISH=`); redaction (screens, frames, log, `run.json`),
   the address check and the
   "can it be repeated" check; the publish step rendering its own pages
   with the Content Security Policy; `-trimpath` builds. Starts with a
   mockup of the run page, the list page and the comment. Its own hand
   check can't be published (its runner isn't on `main` yet): it stops
   before pushing.
   Split in two (agreed 2026-12-05, past the ~800-line limit):
   - 2a, **rendering what would be published**: after a `PR=` run, the
     publishable copy (run page, `run.json`, `log.txt`) rendered into the
     run's folder with the redaction, the address check against
     `~/.config/handcheck/private-hosts`, the "can it be repeated" check
     and `-trimpath` builds; nothing leaves the Mac;
   - 2b, **publishing it**: the prompt (`PUBLISH=`), the push to
     `gh-pages`, the two lists, and the comment with the link.
   The mockup: `docs/mockups/handcheck-publish.html`. 2a came to over
   800 lines, so its address check is a pull request of its own, 2a′
   (#79 was 2a), which must land before 2b: the private-hosts list, and the hosts in
   URLs, email addresses and IPv4 addresses (any other word is checked
   only against the list). In 2a, a run with several scenarios gets a
   page each (`1-<name>.html`, ...) and an `index.html` listing them, as
   one page holds one recording of up to 16 MiB; the runner's name is
   `mac` on macOS, and other systems don't publish yet. In 2b, the copy
   that passed the checks gets a `publish.json` beside it (each file's
   sha256, the URL, the comment), and only a copy that still matches it
   is published, by a run or by `handcheck publish <run dir>`; who
   published it is stamped into `run.json` and the page after the
   question.
3. **Run metadata**: the full `run.json` (versions from `go version -m`,
   terminal settings fixed in `client-env`); `AT=<sha>` and `BASE=<sha>`;
   `-report DIR` (write the report where another machine can read it);
   `--addr` refused in `server`
   steps, the pull request's `server-commit` required on the server's
   `main`, a clean environment for the client; the retry of a failed run.
4. **The GitHub Apps and the check run**, after open question 1 is decided
   for the Apps: the Apps (created by the user), how each runner gets its
   token, the check run and its conclusions, and the rulesets. `tools/`
   uses only the standard library, so the check run and the push go
   through `net/http` or the `gh` and `git` commands.
5. **The Pi runner**, after open question 2 is decided:
   - 5a: one pull request checked by hand in the container, with its own
     rex server, no token, and no network while the client runs; a hand
     check on the Pi of that itself;
   - 5b: the loop that picks pull requests, and the Pi App's key on the Pi.

A later step could show the latest results in the project journal
(`tools/pages-index`).

## Decisions

- **Where reports live, from the Mac**: this repository's `gh-pages`,
  pushed with the developer's own credentials.
- **The recording comes first**: a frame stepper on the report page,
  before anything is published.
- **The runner's identity, later**: a GitHub App per runner.
- **Retention**: every published run is kept. The site's size is the
  tip's: Pages has a 1 GB limit, and a run adds its page with the
  recordings (up to 16 MiB), any screens, and up to 1 MiB of log, so if
  the site nears it, old runs' recordings, screens and logs are pruned
  from the tip (their `run.json` and list entries kept, the page reduced
  to its results; comments with images then show broken ones), and the
  history is squashed to shrink the repository.
- **Flaky checks**: a failed run's failed scenarios are run again once; a
  failure is published only if the retry fails too, and a pass after a
  retry records the first run's failed checks in `run.json`.
- **Not planned**: approved screen baselines (dropped from docs/TOOLING.md
  at the end of M3, with no hit).

## Open questions

1. **Who holds write access, once the Apps publish**:
   - this repository's `gh-pages`, with the App's `Contents: write` kept to
     it by rulesets (as above, merging stays possible);
   - a repository of their own, with its own Pages (the App's write access
     stays there; the Pages origin is still the account's);
   - or the Pi's App holds only `Checks: write` and hands `run.json` and
     the captures to a trusted workflow that renders and publishes them,
     so no contents key is on the Pi at all.
2. **Which pull requests the unattended runner runs**: only the
   repository owner's (`user.login`), those a maintainer approved, or any
   open one from this repository (only once the container holds)? An
   approval should name a commit: a label stays through later pushes, so
   it would approve them too (a review whose `commit_id` is the head, or
   a label removed after each run). Never from forks. Until decided, it
   runs none on its own.
3. **What the comment holds** besides the totals and the link to the
   report: nothing more (a summary and the link), the screens each check
   was judged on as SVG images, or the recording as an animated SVG.
   Decided once the stepper and the published page exist. **Decided
   (2026-12-05)**: the totals, each check and the link, with the screens
   each check was judged on as text, folded, as #75's comment has them;
   no SVGs.
