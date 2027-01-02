# Hand-check scenarios

Each pull request's "Try it by hand" can come with a scenario here, a
short script that `tools/handcheck` plays in rex: it builds apron-tui and
aprond (at the commit in `handcheck.conf`), starts the server with
nothing in it, sets up accounts, rooms and messages, runs apron-tui in
panes of a rex window of its own (below), and checks what each pane
shows. It prints PASS or FAIL per check, and the link to a report.

```sh
# inside rex, from any checkout of this repository
make handcheck PR=73     # pull request 73: built at its head, its scenarios
make handcheck           # this checkout as it is, with the scenarios it adds or changes
make handcheck PR=73 HC=handcheck/m2.2f3.hc    # a scenario of this checkout instead
make handcheck HCFLAGS=-step                   # stop before each step, until Enter
make handcheck-close     # when done: close the run's window, stop its server (PR=73 too)
make try PR=73           # pull request 73, set up and running, to use yourself (below)
go run ./tools/handcheck stale   # the hc-* and try-pr* windows whose pull requests merged or closed
```

`PR=` builds and runs the pull request's code as you, at once: use it
for pull requests you would check out and run anyway. The commands and
paths come from this checkout's `handcheck.conf`; from the pull
request's, only `server-commit` is taken.

`PR=` fetches the pull request's head into `refs/handcheck/pr-N` (no
branch is switched or changed, and no worktree is made), builds the
client at it as committed, and plays the scenarios the pull request adds
or changes under `handcheck/`, as it has them. Without `PR=`, the client
is this checkout's files as they are, and the scenarios are the ones it
adds or changes against `origin/main` (fetch it first), committed or
not. With several scenarios, each runs, and a list at the end says which
passed.

After a `PR=` run, the runner writes the report as a comment
(`comment.md`, beside the report) and asks whether to post it on the pull
request, default no; `COMMENT=yes` or `COMMENT=no` answers up front, and
with no terminal it never posts unless told to. The comment holds the
commits tested, each check's result, and the screens each check was
judged on, as text: no paths and no server log (it is public). It is not
posted if it still names your user or this machine, or a host the
published copy may not name (below: one from the private-hosts file, or
one other than loopback, `0.0.0.0` or `::`, the example domains,
`github.com`, `link.apron.chat` in a link to one of these, and the
scenario's), nor while a private-hosts file that exists can't be read.

Each runner keeps one comment per pull request: the first run posts it,
and later runs (and publishing) edit it, with the latest run's report on
top and a line for each earlier run (its commit, result and published
page, or "not published": that report stays in the comment's edit
history; the oldest are left out past 20, or to stay within GitHub's
size limit). The runner finds its comment by a hidden first line naming
it (`<!-- handcheck:mac -->` on a Mac, `handcheck:local` elsewhere) among
the ones the signed-in `gh` user wrote; if it can't read the pull
request's comments, it posts nothing. A run not built at a commit isn't
listed: it posts a comment of its own, as before.

After a `PR=` run the runner also renders what it would publish to this
repository's Pages, into `publish/` beside the report: the run's page
(the report with its recording, and a header saying what was tested, by
which runner, what was redacted and how to repeat it), `run.json` (the
commits, the runner and the results) and `log.txt` (the server's log).
Before it says `publishable:` and where the copy would go, it:

- replaces every sign-in code and token the run handled (the one in the
  write address of a shared file or a terminal embed too) with `…`, and the
  home directory, this checkout, the cache, the temporary folders, the
  module cache and `GOROOT` with `~`, `$CHECKOUT`, `$CACHE`, `$TMPDIR`,
  `$GOMODCACHE` and `$GOROOT`, and this machine's name (unless it is a
  stock one such as `Mac.localdomain`'s `mac`) with `HOST`, in the
  screens, the frames, the log and `run.json`;
- refuses a copy that still holds your user name, this machine's name
  (not counting its `HOST` placeholder, but counting the domain after
  it, or after a stock short name left in place, whole or any leading
  part of it, left when a full name wrapped at a row's end or was cut
  short, unless that part is a generic domain on its own such as
  `local` or `home`; a name split right at its dot, with something between
  `HOST` and `.domain`, is not caught yet (docs/TOOLING.md), so list a
  private domain in `private-hosts` below; a name that is a plain word,
  such as `dev`, can be refused for the word itself: the reason says
  so, and renaming the machine gets past it), the home directory or a
  secret; a host from
  `~/.config/handcheck/private-hosts` (one host or address per line, `#`
  comments; a URL or `host:port` counts as its host; you fill it in,
  with any server address that must stay private), in any spelling (a
  file that exists but can't be read refuses every copy; with
  `XDG_CONFIG_HOME` set it is `$XDG_CONFIG_HOME/handcheck/private-hosts`,
  and the `publishable:` lines say which file was read); or, in a URL, an email address or an IPv4
  address, a host other than loopback, `0.0.0.0` or `::`, the example
  and `.test` domains, `github.com`, `link.apron.chat` (in a link the
  client writes to one of these, without a token) and the hosts the
  scenario names;
- refuses a run that can't be repeated: scenarios named with `HC=` (they
  come from this checkout, not the pull request), `-step` or a `pause`
  step, `-size`, `-timeout` or `-scenarios` changed or `-base` other than
  `main`, changes in the runner's `tools/handcheck`, `handcheck.conf`,
  `Makefile`, `go.mod` or `go.sum` (the runner is the checkout you run
  `make` in, whatever `-client` names), a runner at a commit not on
  `origin/main`, a runner that is not a Mac (for now), a fork's pull
  request, or an aprond commit not on its public repository's `main`.

A refused run prints why, one line each, and keeps the copy for you to
read. Both programs are built with `-trimpath`, so no local path is in a
stack trace.

A publishable run then asks `Publish this report to Pages and post the
comment on pull request <n>? [y/N]`, default no, in place of the
comment's question (`PUBLISH=yes` or `PUBLISH=no` answers up front; with
no terminal it publishes only with `PUBLISH=yes`; after a no,
`COMMENT=yes` still posts the text-only comment). A yes:

- shows the comment first (`comment.md`, beside the report);
- adds the GitHub login `gh` is signed in as (`gh api user`) to
  `run.json` and the page as who published it (the push itself uses
  git's credentials, which should be the same account);
- pushes the copy to `handcheck/pr-<n>/<commit>/<time>-mac/` on this
  repository's `gh-pages` (the remote's push URL must be this
  repository) with your git credentials, from a worktree of
  its own (your checkout is not touched), and builds the lists
  `handcheck/pr-<n>/` (each run, newest first) and `handcheck/` (each pull
  request) again from the `run.json` files there; a push that loses a
  race fetches and tries again, and a published run is never replaced;
- waits for Pages to serve the page (up to 5 minutes), then posts the
  comment with its link and the start of `run.json`'s sha256. If the page
  isn't served in time or the comment fails, the run stays published, and
  `handcheck publish <run dir>` posts the comment later;
- once the copy is pushed and the comment posted, and only if every
  check passed, closes the run's window, every pane in it (by-hand
  ones too), and removes its run folder, as `make handcheck-close`
  does, so its server stops: do any by-hand checks before answering
  yes. A failed check keeps the window, so its panes and server log
  can be looked into, and so does any run whose comment was not posted
  in this run (a no, `PUBLISH=no`, `COMMENT=no`, no terminal to ask
  on, a run that can't be published, a refused comment, a failed push
  or comment); a close that fails is printed, and the run stays
  published. `handcheck publish <run dir>` takes the report's folder
  (`reports/<name>`), never the window's run folder (`runs/<window>`)
  that the close removes, and closes no window.

The lists are on the site at `handcheck/`
(https://laraande.github.io/apron-tui/handcheck/), linked from the
journal's front page (once the Pages workflow next runs), and every
published page has a breadcrumb back: apron-tui › Hand checks › #88 ›
run at 57fd22052cbe.

`go run ./tools/handcheck publish <run dir>` publishes a copy rendered
earlier (the run dir is the report's folder, the one holding `publish/`),
with the same question. Only a copy that passed the checks, unchanged
since (its files' sha256 are in `publish.json` beside it), is published.

Publishing needs nothing beyond what you push and comment with: git
credentials that can push to this repository (no ruleset covers `gh-pages` today)
and a signed-in `gh` that can comment on pull requests. A verifier that
runs on its own machine with its own credentials (a GitHub App per
runner, and the permissions it needs) is planned in docs/HANDCHECK.md,
"Who can publish, and why it counts".

The runner (`tools/handcheck`) is always this checkout's, never the
pull request's: the pull request is the code under test. A pull request
that adds a scenario command and uses it can't run with it until it
merges; the runner says so. `make handcheck PR=<n> RUNNER=pr` runs the
pull request's own runner instead, from a worktree of the pull request
beside this checkout (`<checkout>-pr<n>`), which is removed when the run
ends, Ctrl-C and a closed pane included. Such a run can't be published.
If a run is killed outright, the next one says how to remove the
worktree it left.

The runner's checkout can also be behind `main`: a scenario that uses a
step `main`'s runner learned since then fails to parse. Before it parses
a scenario, the runner looks for commits on `origin/main` that change
`tools/handcheck` (its tests aside) and that its checkout lacks: the
base it fetched for a `PR=` run, else the `origin/main` you last
fetched (`git fetch origin main` refreshes it). If it finds any, it
lists the first five, counts the rest, and says to update first:
`git pull` on main, or rebase a branch onto `origin/main` (the planner
rebases slice and fix branches: docs/PROCESS.md, "Rebasing a branch").
For a `PR=` run it offers `RUNNER=pr` only when the pull request's
runner has those commits; run with `RUNNER=pr` and behind, it says the
pull request's branch needs them. Then it runs anyway.

It needs `../apron-server-go` beside this repository with the commit named
in `handcheck.conf`, and rex 0.1.0-preview.23 or later: run it in a rex
terminal, which sets `REX_BLOCK` (the runner uses that terminal's
session; `-session` picks another). `go run ./tools/handcheck -help` lists the
flags (`-timeout`, `-size`, `-window`, `-client`, `-ref`, ...).

## Trying a pull request yourself

`make try PR=73`, in a rex terminal, builds pull request 73 at its head
and leaves it running in a window of its own, `try-pr73`, for you to use:
an empty local server with people, rooms and messages set up, and
apron-tui filling the window (with a second pane of it, both stay in
view). It doesn't take the rex app's focus. It writes no report and
publishes nothing. Like `make handcheck PR=73`, it runs the pull
request's code as you.

What it starts from is a scenario, its setup, whose steps play before the
window is yours. It is the first of:

1. the one you name, `HC=<file>`, which may be anywhere on disk;
2. the `handcheck/try-*.hc` that the pull request adds or changes, for a
   change that needs more than a room with messages (with more than one,
   name it);
3. `handcheck/try.hc`, the pull request's if it changes it, else this
   checkout's: two rooms beside `#General`, one open, one unread.

A setup needs a `start`. Give its other people accounts (`user sam email
sam@hc.test id sam`): a guest leaves every room once the setup has
played. It is a scenario like any other, so `make handcheck` plays it
too when the pull request adds it. The commands and paths come from this
checkout's `handcheck.conf`, wherever the setup is. If a step fails, the
window stays as it was then.

It also makes a folder with a text file and a picture to send, and prints
where. `make try-close PR=73` closes the window, stops its server and
removes its files. `make try` again starts over. Once the pull request
has merged or closed, `handcheck stale` lists its window too, and `make
worktree-prune` offers to close it.

## Judging a run: the report, not the panes

Don't open the run's window while a run is going: a rex app that
shows a pane takes over its size and sends it focus, and apron-tui marks
rooms read by focus, so watching changes what is checked. Read the
report instead. At the end the runner prints `report: file://…`, a page
(in `~/Library/Caches/handcheck/reports/`, the newest 20 kept) with each
check, its steps, the screen each `see`, `see-not`, `seen` and `row` was
judged on, in its colors, the screen of any step in a pane that failed,
and the server's log. Open the window after the run to look at the panes
as they ended.

At the top of the page is the run's **recording**: the client panes,
side by side, after each step that sends input, starts apron-tui or sets
a pane's size, and at each change seen while a check waits, a frame at a
time. A `seen` that held on an earlier screen shows it again, with the
time of that screen. Step through it with the buttons, the
step list beside it, or (after a click on a frame) the arrow keys; ▶
plays it a frame a second from the frame shown (0.5×, 1×, 2×), and pause
leaves you there; `Home` and `End` go to the ends. ◆ marks a frame a
check was judged on, and each check links to its frames. A run with a
failed check opens at the first failed check's last frame. A scenario
keeps up to 600 frames and 8 MiB of them; past that, each step keeps its
last frame, the frames between are thinned, and the page says how many
were left out. The page runs no script but the playback (its Content
Security Policy allows only that one), and works without it.

## What a run starts from

Every run starts from nothing: aprond with `--store memory` on a free
port of 127.0.0.1, and empty config and state folders for apron-tui in
its window's run folder in the user cache directory
(`~/Library/Caches/handcheck/runs/<window>` on macOS), replaced by the
next run in that window and removed by `make handcheck-close`,
`make try-close`, `stale -close` or a passing run whose report is
published and its comment posted (above), and by nothing else: a window
closed another way (`rex window close`, the rex app) leaves its folder.
Each window label has its own, so runs of parallel sessions in windows
of their own leave each other's files alone; two runs in windows of one
label (or of labels that differ only in case, on macOS) share one.
Before anything runs apron-tui (`login` too), the runner checks that
`client-env` places both its config and its state there, and that every
variable of it points into that folder, so apron-tui never reads your
own config, accounts or servers. aprond makes a `#General` room of its
own, and keeps shared files in the run folder (`state/aprond-uploads`).

The window is the branch's: `hc-<slug>`, the slug being the checked-out
branch's name after its last `/`, lower-cased, with each run of
characters other than a-z and 0-9 made one `-` (`fix/foo-bar` →
`hc-foo-bar`, `chore/Odd_Name.v2` → `hc-odd-name-v2`), so sessions
working in parallel, each in its own worktree, get one each unless
their branches end in the same slug (`m2/sidebar` and `design/sidebar`).
On `main` or a detached HEAD it is `hc-pr<n>` for `PR=<n>`, else
`handcheck`; `-window` names another, made of letters, digits, `.`,
`_` and `-`, not starting with `.`, `_` or `-` (it names the run
folder too). `RUNNER=pr` uses the window of
the checkout it is run from. The runner makes the window when it is
not there, and prints its name at the end. It keeps the panes as they
ended, and the server runs on until the next run in that window, so
the last screens can be read.
The next run closes the panes the runner made (labeled `hc …`) and
leaves any others alone. Each window's server runs until then, so
close a window when you are done with it: `make handcheck-close`, with
the run's `PR=` (or `WINDOW=<label>` for a window named otherwise),
closes the window and every pane in it, which stops the server (`rex
window close` alone leaves the programs running). A run whose checks
all passed and whose report is published and its comment posted closes
its window that way itself.

A session that ends before that leaves its window open.
`go run ./tools/handcheck stale` lists this rex session's `hc-*`
and `try-pr*` windows whose pull requests have all merged or closed: those whose
branch names the window (`hc-<slug>`) or whose number does
(`hc-pr<N>` and `try-pr<N>`, a fork's pull request too), among the newest 300. A
window is kept when an open pull request names it, when none does, or
when a local branch names it that no merged or closed pull request
came from (`chore/reused`, after `fix/reused` merged).
`make worktree-prune`, in a rex
terminal, then asks for each whether to close it (as
`make handcheck-close` does), and `/maintain` lists them (its list 8).

## The scenario language

One step per line; `#` at the start of a word starts a comment; "double
quotes" group words, and inside them `\"` and `\\` are a quote and a
backslash, and `\n`, `\r` and `\t` a line feed, a carriage return and a
tab.
Steps run in order. `check "LABEL"` starts a check: the steps after it,
up to the next check, make it PASS or FAIL. Steps before the first check
are setup. The first failure stops the run: later checks build on the
earlier ones, so a check that must not depend on others goes in its own
scenario.

| Step | What it does |
|---|---|
| `include PATH` | the steps of another file, relative to this one (shared starting points); it must stay inside this folder (a scenario named from elsewhere: inside its own folder); name a real file, since a pull request's run of its own scenarios drops symlinks (otherwise a relative one inside the folder is followed) |
| `server ARGS...` | more aprond flags, such as `server --title "Demo" --disable-guests` |
| `server restart` | presses Ctrl-C in the server's pane, which starts aprond again on the same address with nothing in it, and waits for it to listen: apron-tui keeps its stored token, which the new server refuses, so the account is signed out. The runner forgets the users, rooms and `me` it set up before: later `me`, `user` and `room` steps set them up again (each email address once per server). Every `server` flag line applies to both servers, and a scenario can't set `--store` or `--upload.dir`. The log keeps both servers' lines. Ctrl-C in the server's pane by hand restarts the server too, but the runner keeps its users, rooms and `me`, so later steps that use them fail |
| `me email ADDRESS` | the client's account: signs in by email (the runner reads the code from aprond's log) and stores it with `apron-tui login --token-stdin`; the same user on every start. The runner stays signed in as `me` too, so `post me`, `share me`, `embed me`, `read me`, `cursor me`, `typing me` and `room … by me` act as you on another client |
| `me guest [NAME]` | the client's account as a guest: a new user on every start, so no step can name `me` (`with me`, `mention me`, `post me`, `share me`, `embed me`, `read me`, `cursor me`, `typing me`, `by me`) |
| *(no `me`)* | first run: no servers, the welcome screen (unless a `servers-entry` step lists one) |
| `user NAME guest [DISPLAY] [id ID]`, `user NAME email ADDRESS [id ID]` | another user, who posts from the runner. `id ID` asks aprond for that `user_id`, so a scenario can type `@ID`; the step fails when aprond gives another (taken, or not one it accepts), and a scenario that asks for one id twice (case apart; once per server) is refused before anything starts. Only a last pair `id ID` is the request: `user x guest id` names the display "id". Without it aprond picks one (`guest_<n>`, `user_<n>`) |
| `room TITLE by USER [with NAME...] [say TEXT]` | USER makes the room, adds the names (`me` too), and posts TEXT. USER may be `me` (after `me email`): the room is made by your account. Without `with`, the room is one you have not joined, unless USER is `me` |
| `post USER ROOM TEXT [link ROOM TEXT] [mention NAME...]` | USER posts in the room (joining it first if needed), mentioning the names (`me` too) in `body.mentions`. `post me ROOM TEXT` posts as you from the runner's own connection (after `me email`): your own message, sent from another client. With `link ROOM2 TEXT2` the text ends in an Apron link to the newest message in ROOM2, a room of the scenario, that says exactly TEXT2 now, after any edit (among its last 100 records, where joins, reactions and edits count; anyone's, `me` too): `post bob design "see" link ops "deploy at noon"` posts `see https://link.apron.chat/#room=…&message=…`, and with `""` for TEXT the link alone. USER doesn't join ROOM2. The message must have reached the server: one typed in apron-tui may still be on its way when `see` finds it, so post the one to link to with `post`. The link names no server, so a report with a screen that shows its address, not just its label, can't be published (see `publishable:` above), unless the scenario itself spells out a link to `link.apron.chat` |
| `share USER ROOM TITLE [type TYPE]`, `share USER ROOM TITLE picture`, `share USER ROOM TITLE pending` | USER shares a file in the room (joining it first if needed), in a message without text: the runner writes the file to the server, which then sends the message again with the file's address. TITLE is the file's name (`""` for none); a file named `pending` or `picture` needs another word after it, such as `type text/plain`, since `share USER ROOM picture` is refused as a missing TITLE. `type TYPE` is its media type, such as `video/mp4`: aprond names it to clients (in `og`) only for a video, an audio file or a PNG, JPEG, GIF or WebP image (it serves a type a browser could run, such as HTML, SVG or CSS, as plain text), and never a description, since it drops the `og` a client sends. With or without a type the content is a line of text, so an image type gives a file named as a picture that no client can read. `picture` writes a real one, a PNG of 320 by 192 pixels in four plain areas: red and green above, blue and yellow below; aprond names it and its size in `og.image`. `pending` leaves the file unwritten, still uploading; aprond removes the embed after 5 minutes, which leaves an empty message. `share me ROOM TITLE` (after `me email`) is you sharing it from another client |
| `embed USER ROOM KIND TITLE [url ADDRESS]` | USER posts a message with one embed of that kind, such as `iframe`, `poll` or `terminal`, and no text (joining the room first if needed). TITLE is its title (`""` for none), ADDRESS its `url`: `embed bob ops iframe "Build 12" url https://ci.example/12`. KIND goes out as written, and aprond keeps the title and address of a kind it doesn't know. There is no way to give an `og`, since aprond drops the one a client sends. A `terminal` takes no `url`, which is the server's to give: it gets an `og` from aprond (its title, or `Terminal` without one, and a description) and stays waiting for its output, since nothing writes any; aprond removes the embed after 5 minutes, which leaves an empty message. `upload` is refused (use `share`), and so is `append`, as nothing here writes its text. `embed me ROOM …` (after `me email`) is you posting it from another client |
| `read USER ROOM [to TEXT]` | USER reads the room to its newest message, or to the newest one that says exactly TEXT now, after any edit (among its last 100 records, as for `post … link`). `read me ROOM` is you reading it in another client, such as the web client (after `me email`): apron-tui gets your read position from the server |
| `cursor USER ROOM at TEXT`, `cursor USER ROOM none` | the last read position of USER's own that the server sent the runner's connection for ROOM is the newest message saying exactly TEXT now, after any edit (among its last 100 records, as for `post … link`), or none came; it must still hold a second later. `cursor me ROOM …` (after `me email`) is what your other client learns of what you read in apron-tui; a `read me ROOM` step counts too, since the server sends it back |
| `typing USER ROOM [SECONDS]` | USER is typing in the room for SECONDS (a whole number; 8 without it), or stops with `0`. It is sent once and not refreshed, and USER doesn't join the room. The server answers nothing, so only a `see` or `seen` after it shows that it arrived; a `see-not` passes too when the server dropped it, so it proves something only after a `see` or `seen` has shown the typing (it stopped, or ran out). `typing me ROOM` (after `me email`) is you typing in another client; if apron-tui rightly shows nothing, the runner can't tell whether it arrived |
| `servers-entry ADDRESS` | adds a `[[server]]` with `address = ADDRESS`, as written, to the end of apron-tui's `servers.toml` in the run's config folder: before `me`, it comes before the account's own address (login keeps it, adds its own after); a running apron-tui reads it at its next `start`. For an entry apron-tui refuses, such as `servers-entry "https://x.example/ws?key=s"`; no control characters |
| `start`, `start half-blocks` | starts apron-tui in a pane (a pane whose apron-tui has exited is replaced). `half-blocks` is for the image previews (docs/GUIDE.md): it starts apron-tui with `TERM_PROGRAM`, `LC_TERMINAL` and `TMUX` empty and `STY` set, as inside GNU screen, where pictures are always half-blocks, so that in rex it draws them with half-block characters (`▀`), which a check and the report can show, not with kitty graphics, which they can't; it holds for that start only |
| `size COLUMNSxROWS` | sets the pane's size, such as `size 44x4` (each 1 to 999), for a screen that is short or narrow: at once when apron-tui runs in it, and for each later `start` of the pane, until another `size`. The other panes, and a scenario without the step, have the run's `-size` (100x30), unless a rex app that shows the window owns their size, which nothing checks. It fails when the pane doesn't get that size: a rex app that shows the run's window owns it (above). The report lists the step, and a run with it can be published, unlike one with another `-size` |
| `quit` | presses the quit keys and waits for apron-tui to exit; fails if it had exited already, or exits with an error |
| `key KEY...` | presses keys: rex names such as `ctrl+k`, `enter`, `esc`, `up`, `g`. A capital letter A to Z alone is typed as one: `L` is `shift+l`. With a modifier the case doesn't count: `ctrl+K` is `ctrl+k` |
| `type TEXT` | types text as it is, in one write: `type "a\nb\n"` is what a terminal without bracketed paste sends for a paste |
| `see TEXT` | the pane shows TEXT on one row: text that wraps at the pane's width never matches |
| `see TEXT above OTHER` | both shown, a line with TEXT above a line with OTHER |
| `see TEXT in COLOR` | TEXT shown in red, green, yellow, blue, magenta, cyan, or `reverse` or `bold` (from rex's HTML capture). For a picture drawn with half-blocks, `see "▀▀▀▀" in red` finds a red area at least four cells wide; the color is that of a cell's upper half |
| `see-not TEXT` | the pane does not show TEXT on one row, and still does not a second later |
| `seen TEXT` | a screen of the pane showed TEXT on one row, though it may not any more: the one the check began with, or one captured since; else waits for it, as `see`. For a text a later step may clear, such as a status-bar notice, which ends at the next key. A text left from the check before counts, as with `see`; one from before the pane's last `start` or `size` doesn't. The runner captures the first change after each `start`, `size`, `quit`, `key` and `type`, and a pane's changes while a check waits on it, not every screen: use `seen` where the text comes more than once, else `see` with no key before it |
| `row TEXT has MARK`, `row TEXT lacks MARK` | the line holding TEXT, up to the next `│`, has or lacks MARK: a sidebar row without the pane beside it |
| `status TEXT`, `status none` | the terminal holds apron-tui's program status record (OSC 7501, id `unread`, as `rex block call program_status` shows it): done, from apron-tui, saying TEXT; or none (waits to be sure, as `see-not`) |
| `pause` | waits for Enter, to look at the panes |

`start`, `size`, `quit`, `key`, `type`, `see`, `see-not`, `seen`, `row` and
`status` act on pane 1; add `on 2` (up to 4) for another apron-tui: `start on 2`
opens it below the one before. A check waits for the screen up to the
timeout (and a second more), so scenarios need no sleeps.

An email sign-in (`me email`, `user NAME email`) that aprond refuses as
rate-limited, as it does a second email to one address within 30 s, is
asked again: the runner says so, waits the time aprond gives
(`retry_after`, 30 s when it gives none) and tries up to 3 times in all.
A wait over a minute (aprond's hourly limit) fails at once. For a
message of your own from another client, use `post me` rather than a
second sign-in to your address. A scenario whose `me email` and
`user NAME email` lines use one address twice (case apart, includes
too) is refused when it is read, before anything starts.

## Writing one for a pull request

Name it after the increment (`m2.2f3.hc`), say which PR it is for at the
top, and give each checkbox of "Try it by hand" its own `check`, labeled
as the checkbox says it. Check what you would look at: the text that
proves it, its color or the row's mark. What still needs eyes (a layout
on the phone, how something feels) stays a checkbox without a scenario.

## Playing every scenario

Without `HC=`, a run plays only the scenarios the pull request or the
checkout adds or changes, so an old one can stop passing unseen when the
screens it waits for change. At each milestone boundary (MAINTAINING.md)
all of them are played, from an up-to-date checkout of `main`, in a shell
that sets neither `$VISUAL` nor `$EDITOR` (some scenarios type into vi,
the default editor):

```sh
make handcheck HC='handcheck/*.hc'
```

It goes on to the next scenario after a failure and lists at the end
which passed; it takes about ten minutes. Keep the output: a failed check
of what the pane shows prints the screen there, and only the newest 20
reports stay (a full run pushes out the older ones, those of other
sessions too).

Play a failed scenario again on its own before changing it. Then find out
why it fails. If apron-tui is wrong, the scenario stays as it is and the
bug goes to `docs/BACKLOG.md`. If the screens changed on purpose, repair
the scenario to check the same thing on today's screens, and play it to
its end: the checks after the failed one had not run.

## `handcheck.conf`

How the runner builds and runs apron-tui and aprond: the packages, the
commands that store an account, the quit keys, where apron-tui's
`servers.toml` is (`servers-file`, inside `{config}`, the run's own
config folder), the server's repository, commit, flags and WebSocket
path, and the log line that carries an email sign-in code. Change
`server-commit` in a commit of its own, and say why
(such as the last commit with v10 behavior).
