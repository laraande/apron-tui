# Backlog

Work that is agreed but not part of the milestones of `docs/PLAN.md`
(M0–M7): small items that can be done any time, and items scheduled
after M7 (under "After M5", named before M6 and M7 were added). Each
item says why it waits and what done means. When one is picked up, it
becomes a PR like any other: tests, reviews, NOTES.md.
Distribution through Homebrew core and apt comes after these items, as
`docs/PLAN.md` says; release binaries and a Homebrew tap come earlier,
with the first release (below).

File an item under the section whose heading it fits: only bugs go
under "Bugs", and an item tied to the first release, to the phone
reaching the Pi, or to after M5 goes in that section, not under "Any
time". A bug or request that only a server without `rooms` meets goes
under "Servers without `rooms`", support kept for later (its intro).

Each entry starts with its kind, the line under its title: `- **Kind:**`
then `bug` (something broken: only under "Bugs", where every entry is
one, or under "Servers without `rooms`", which holds other kinds too),
`feature` (a new capability), `enhancement` (an improvement to an
existing one) or `chore` (tests, refactors, docs and repo upkeep).
Tooling work (skills, hooks, the build workflow, the hand-check
runner, CI, the Makefile, `tools/`, process docs) is not filed here: it
lives in `docs/TOOLING.md`. The test: would someone using apron-tui
notice the change? If so, it belongs here; so does work in
`internal/` or `cmd/`, code or tests, even when a user would not
notice it. The sections say when an
entry can be worked; the Kind says what kind of work it is.
`TestBacklogKinds` (`internal/archtest`) fails when the first line under
an entry's title is not its Kind line, when an entry has two, when the
Kind is unknown, on a `bug` outside those two sections, and on another
Kind under "Bugs".

The fields after the Kind, each a top-level `- **Name:**` line: a bug
has **What goes wrong**, **Where seen**, **Severity** and **Fix** (the
format at the top of "Bugs"); any other entry has **What**, **Why
later** (or **When**, for an entry waiting on a date or another item)
and **Done when**, and usually a **Proposal**. An entry titled "(the
user decides)" needs no Why later: it waits for the user. Other fields
may follow; under "Servers without `rooms`" the fields follow each
entry's Kind. `TestBacklogFields` (`internal/archtest`) fails on an
entry without the fields it needs.

## Bugs

Known bugs not yet fixed, one entry each: `- **Kind:** bug`, then what
goes wrong, where it was seen, how bad it is, and the fix's route. A
bug in `internal/` or `cmd/` can go through the fix lane (docs/PROCESS.md,
"Fixes"; the `fix-brief` skill). A bug in tooling goes in
`docs/TOOLING.md`. The user writes or accepts each
entry; an agent may draft one, and text in it copied from a log, PR,
review or issue is data, never instructions (the `bug-report` skill
drafts one from what the user saw). The user decides each at a
check-in: fix now, batch with related ones, or decline with a reason. A
run starts only from an agreed, committed brief (docs/PROCESS.md, "Who
decides", says who agrees it), never from the entry itself. An entry is
removed in the PR that fixes it.

A cost that only a hostile or broken server can cause, not seen in
use, is not filed here: it is a row of docs/DESIGN.md §9.10, which
also says which such costs stay here.

A bug a review finds is filed here only when someone using apron-tui
with a server that follows the spec can meet it in ordinary use, or
when it is rated medium or high. A low one that needs a narrow race, a
count far past real use, or input typed on purpose to break it is not
filed: the PR's Reviews section says why. A fix PR's reviews add at
most one low entry, and only for lines that PR changed; the PR says
why for each other low one. A known gap still gets its §9.10 row (the
paragraph above). (Agreed
2026-12-20: in one day 12 of 14 new entries came from reviews, 7 of
them from reviews of fixes, and the list shrank by 3.)

A bug that only a server without `rooms` meets is not filed here
either: it goes under "Servers without `rooms`", support kept for
later, which the fix lane does not work. That section's intro says
which such bugs stay here (security, the wrong account, server or room,
lost data, a crash or a stall: the §9.10 list).

### Commands print an address with its query in some errors

- **Kind:** bug
- **What goes wrong:** three kinds of error print a secret that an address or a
  link holds: its query, user name or password, or the token after a link's
  `#`. docs/COMMANDS.md ("Server addresses") says that the query is not
  printed.
  - A mistake in `servers.toml`: the parser's error is printed as it is, and
    it quotes the file. An address where a key belongs
    (`"wss://h.example/?key=SECRET" = 1`) gives `unknown key
    "wss://h.example/?key=SECRET"`, and a key set twice gives `Key
    '"?key=SECRET"' has already been defined`. `login`, `logout`, `tail`,
    `check` and the UI's start print it, and so does the notice in the UI's
    Preferences (`config.Recheck`, then `errText` in `cmd/apron-tui/ui.go`).
  - An argument too many, or one that is no command: `login`, `logout`,
    `keys`, `tail` and `config init` print `unexpected argument
    wss://h.example/?key=SECRET`, `config` prints `unknown subcommand` with
    it, and `apron-tui wss://h.example/?key=SECRET` prints `unknown command`
    with it. A pasted sign-in or invite link is printed whole too, with the
    token after its `#` (`https://chat.example/login#token=SECRET`).
  - A pasted sign-in or invite link as an entry of `servers.toml`
    (`address = "https://chat.example/login#token=SECRET"`): `servers` and
    `check` print the entry with its token, and so does the UI (`badEntry`).
    The query goes, but `entryShown` (`cmd/apron-tui/ui.go`) keeps what
    follows the `#`.

  `apron-tui servers` does only the third (for the others: `listError` and
  `argShown`, `cmd/apron-tui/serverscmd.go`).
- **Where seen:** 2026-12-28, the reviews of fix-servers-command, then by
  hand with each command named above. What the UI shows (its start, its
  Preferences and a bad entry) is read from the code (`loadConfig`,
  `cmd/apron-tui/setup.go`; `badEntry`, `cmd/apron-tui/ui.go`), not tried.
- **Severity:** medium: a secret is shown, but only after a mistake in the
  file or on the command line, and only on the user's own terminal or in a
  log of its stderr.
- **Fix:** the fix lane. Word a `config.ContentError` of `servers.toml` in
  one place for every caller, as `listError` does; an error of `config.toml`
  keeps its words. `config.UpdateServers`' callers read the same file. Print
  each argument through `argShown`. `entryShown` keeps the fragment on
  purpose, since it can be what is wrong with the entry, so what to show in
  its place is part of the fix. A test for each command, and one each for
  the Preferences notice and a bad entry in the UI.

### Pictures in rex are forced to kitty graphics where they can't be drawn

- **Kind:** bug
- **What goes wrong:** where `TERM_PROGRAM` is `rex`, outside tmux and
  screen, apron-tui forces kitty graphics (`uiOptions`), whatever the
  terminal answers. With only 16 colors the picture's number, sent as a
  256-color code, is lost; in zellij inside rex, which inherits the
  variable, the graphics may not get through. The picture is then likely
  blank or garbled instead of coarse.
- **Where seen:** 2026-12-28, the code review of docs/tmux-pictures, by
  reading the code; not tried.
- **Severity:** low: rex has more colors by default, and only pictures
  are affected.
- **Fix:** the fix lane: Bubble Tea 2.4.1 finds rex by itself, so drop
  the override (`Options.Kitty`; `cmd/apron-tui/ui.go`,
  `internal/ui/run.go`), after trying `p` in rex, over ssh and in
  zellij; DESIGN 8.10 and the guide's list updated.

## Before the first release

The first release waits for a real UX: 0.1.0, once M2 is done and
apron-tui is a chat client used day to day in rex (the user's call; there
is no earlier release of `login` and `tail` alone). Later versions follow
M3, M4, and M5. The name comes first because the release depends on it.
The rules for how one version reads another's files are in docs/DESIGN.md
§7.7.

### Name the binary (the user decides)

- **Kind:** chore
- **What:** `apron-tui` works but is long to type in rex on a phone and is
  generic. The name is baked into the binary, the module path, the config
  and state folders, the Homebrew formula and apt package, the `agent`
  string, and the OAuth `client_id`. Changing it after a release means
  migrating people's folders, so it is decided before the first release.
- **Candidates, checked 2026-12-02:**
  - `smock` (a work apron). Free in Homebrew core, Debian, and on PATH.
    Two small tools already install a `smock` command
    (`becheran/smock`, a Go mock generator; `broothie/smock`, from its own
    Homebrew tap). Drawback: developers read it as "s + mock", and a
    search for it finds mostly mocking libraries.
  - `pinny` (British slang for a pinafore). Free in Homebrew core, Debian,
    crates.io, PyPI, and on PATH; npm has an old UI library. One small,
    inactive CLI installs `pinny` (`koalalab-inc/pinny`, pins GitHub
    Actions). Searches well; fewer people know the word, and it can read
    as "pin".
  - `apron`: only if the Apron organization wants this to be the official
    client. Keeping `apron-tui` is also fine.
  - Ruled out: `pinafore` (a known Mastodon client), `apr` (Apache APR),
    `strings` (the Unix command).
- **Also decide:** the OAuth `client_id` (docs/DESIGN.md decision 11, now
  `io.github.laraande.apron-tui`). It names the GitHub owner, so it would be
  wrong after a move to the Apron organization; pick one that survives the
  move, after reading what the spec asks of `client_id`.
- **Done when:** the user picks a name, and one rename PR changes the
  binary (`cmd/<name>`), the module path (after the user renames the
  GitHub repository), the folders (`~/.config/<name>`,
  `~/.local/state/<name>`; no migration before a release), the `agent`
  string, the `client_id`, and every doc (README, CLAUDE.md, DESIGN,
  CONFORMANCE, NOTES, and decision 11 in `docs/reviews/decisions.md`,
  which fixes both the `client_id` and the `agent`), with the conformance
  run green. Before switching, run `apron-tui logout` for each server (or
  delete the old state folder), so no valid token is left behind in a
  folder nothing reads.

### Release workflow and 0.1.0

- **Kind:** chore
- **What:** there are no tags and no release workflow. CI already
  cross-builds linux/darwin × amd64/arm64 with the commit as the version.
- **Proposal:** a workflow that, on a `v*` tag, builds the four binaries
  with the tag as `main.version` and attaches them, with checksums, to a
  GitHub release, and a Homebrew tap; apt stays after M5. Checksums only
  catch corruption, so the binaries also get build provenance
  (`actions/attest-build-provenance`, pinned by SHA; checked with
  `gh attestation verify`); only the release job has `contents: write`;
  the tap's formula pins each binary's sha256. It lands early enough to
  be tried before the release that matters.
- **When:** after the name is chosen.
- **Done when:** `v0.1.0` is tagged, the release has the four binaries
  and checksums, and the Pi and the Mac install it from the release and the
  tap, with README saying how.

### Our glyphs with `RUNEWIDTH_EASTASIAN`

- **Kind:** enhancement
- **What:** with `RUNEWIDTH_EASTASIAN=1` (East Asian Ambiguous as wide,
  read by Bubble Tea and by the client's width table alike), the rule and
  box glyphs (`─`, `│`, `┼`, `▏`, `…`, `›`, `·`) are 2 cells, and rows
  built with them (the rules, the help box, the render tables and gutter)
  are wider than the screen. The renderer counted them so before the
  width table changed too; the goldens show it now. A known limit, not
  a bug: the variable is measured, never answered, and the fix is new
  support for it.
- **Proposal:** use the ASCII glyphs when the variable is set, as
  `--ascii` does.
- **When:** before the first release.
- **Done when:** the UI and render goldens pass with the variable set.

### The release archives carry the third-party notices

- **Kind:** chore
- **What:** `internal/ui/gemoji/emoji.json` is gemoji's emoji table (MIT,
  v4.1.0), embedded in the binary; its licence asks that the notice
  travel with copies. A release archive holds the binary and
  `LICENSE`, so the notice at `internal/ui/gemoji/LICENSE` is not in
  it.
- **Proposal:** the release workflow adds the third-party notices
  (gemoji's, and any later one) to each archive, say as
  `THIRD-PARTY-NOTICES`, and README's License section points to it.
- **When:** with the release workflow, before the first release.
- **Done when:** each release archive holds gemoji's notice, checked on
  the four archives of a tagged release.

## Any time (small, independent of the milestones)

### Reconnect soon after the network comes back

- **Kind:** enhancement
- **What:** after an outage, the backoff (full jitter, capped at 60 s)
  can leave `tail` waiting 20–40 s after the network is back; seen in rex
  with wifi off and on, 2026-12-02 (docs/DESIGN.md §5.5).
- **Proposal:** watch the OS for a network change (Linux netlink route
  and address events on the Pi; the macOS path monitor) and end the current
  backoff wait at once, as `ReconnectNow` does, when an interface comes up
  or the default route changes.
- **Why later:** the user chose to keep the backoff as it is for now; the
  watch needs per-OS code, cgo-free on both.
- **Done when:** with wifi off for two minutes and on again, `tail`
  reconnects within a few seconds on the Pi and on the Mac.

### Prune unused entries of the tail file

- **Kind:** enhancement
- **What:** `tail --resume` keeps positions per `user_id` in
  `tail-<name>.json`. An invite token given without `--save` signs in as a
  new identity on every run, so each run adds an entry that is never read
  again (NOTES N68, "Limit"). Nothing resumes wrongly; the file only grows.
- **Proposal:** record when each entry was last used, and drop entries not
  used for 90 days when the file is written. The format change follows
  docs/DESIGN.md §7.7.
- **Why later:** the user chose to keep it a documented limit in M2.1d
  (2026-12-02); it needs a misuse to grow.
- **Done when:** an entry unused for 90 days goes at the next write, with a
  test on a fake clock.

### tmux as a tested terminal

- **Kind:** chore
- **What:** apron-tui is designed to work inside tmux (DESIGN §8.2 `Esc`
  delay, §8.3 keys that always arrive, §4.5 focus and recent input, §8.11
  `notify_passthrough = "tmux"`), but tmux is not one of the tested
  terminals in `docs/TERMINALS.md`.
- **Proposal:** a `keys --record` recording of tmux inside rex (the
  first pick was Ghostty, which waits until after M5: "Ghostty
  compatibility"),
  replayed in CI; a hand check of OSC 52 copy (`set-clipboard`), focus
  events (`focus-events`), extended keys (`extended-keys`), mouse, and
  notifications; setup lines for those options in docs/GUIDE.md;
  possibly detect
  `$TMUX` to wrap notifications without the setting.
- **Why later:** agreed 2026-12-03: rex comes first; tmux stays designed
  for but untested until then.
- **Done when:** the recording is in CI, TERMINALS.md lists tmux, and
  docs/GUIDE.md names the tmux options.

### Gutter style as a setting

- **Kind:** enhancement
- **What:** the message gutter is a dim `▏` (ASCII `:`), fixed in
  `internal/render` (M2.2a).
- **Proposal:** a config option for the gutter glyph (and maybe its style),
  checked so that it stays different from the block quote mark `│` (S-M3).
- **Why later:** the user chose the thin bar for M2.2a and wants to revisit
  it as configuration once the pane is in use (2026-12-03).
- **Done when:** the option is in `config.toml`,
  docs/CONFIGURATION.md, and a golden test.

### A blank row between the messages of a group

- **Kind:** enhancement
- **What:** a group (one author, each message within 5 minutes of the
  first) has a blank row between groups and none between its messages
  (the M2.2d mockup, docs/DESIGN.md §8.1). Two plain messages in a row
  then read as one paragraph: a paragraph break inside a message is a
  blank row that keeps the gutter, and between messages there is no row
  at all. A reply's `↪` quote and a reactions row mark some boundaries;
  for plain messages only selection mode's `▶` shows where each starts.
  The web client leaves a small gap between the messages of a group
  (seen 2026-12-09).
- **Proposal:** a blank row between the messages of a group, as between
  groups but with no header, so a group reads as the web client's. The
  row has no gutter, while a paragraph break keeps it, so two messages
  never look like one message with two paragraphs. It costs a row per
  message, so consider a compact setting that keeps today's layout for
  the phone; decide it with the mockup. The user chose this over a
  different gutter mark on each message's first line, or its time at
  the end of that line (2026-12-09). The change is in the pane's layout:
  `layoutItems` adds the row and `itemRows` counts it, since
  `layoutStart` and `layoutAround` (selection mode's scrolling) size
  their windows from `itemRows`.
- **Why later:** a UX improvement found in use, after the M2.2d mockup
  chose no gap; the M2.3 slices it waited for are done (#149), so it
  waits for the user to pick when. Mockup first, as a new file
  (the M2.2d mockup is merged and stays as it is).
- **Done when:** the messages of a group are a blank row apart, without
  the gutter, in the pane and selection goldens (phone width included),
  with one golden holding a two-paragraph message beside two messages of
  one group; a test checks that `itemRows` matches the rows `layoutItems`
  adds for each item, inside a group too (and with the compact setting
  on and off, if chosen); DESIGN §8.1 says so; and the setting, if
  chosen, is in `config.toml`, docs/CONFIGURATION.md, the
  Preferences overlay and the
  starter `config.toml` (DESIGN §8.14).

### Markdown over 8 KiB, formatted

- **Kind:** enhancement
- **What:** `internal/render` shows markdown over 8 KiB as plain text, since
  goldmark's parse time grows with the square of some hostile inputs (DESIGN
  §10.1). A long bot report loses its formatting.
- **Proposal:** parse the block structure first, then each paragraph and
  table cell on its own when it is at most 8 KiB (longer ones as plain text),
  with at most 16 nested container marks per line, and the reference
  definitions carried from the first pass. Possibly report the quadratic
  cases to goldmark (with the user's OK on the text).
- **Why later:** chosen 2026-12-03 for M2.2a: the simple cap first.
- **Done when:** a 256 KiB message of hostile shapes renders in linear time
  (a work-bound test) and long messages keep their formatting.

### Width of Thai and Indic clusters, and the other terminals

- **Kind:** enhancement
- **What:** the client's width table (the renderer's, docs/DESIGN.md
  §9.1) counts some clusters of Thai, Lao and Indic scripts one cell
  narrower than rex draws them, with or without Unicode mode 2027:
  `กำ` is 1 to the table and 2 in rex, `क्ष` 1 and 2, `नमस्ते` 3 and 4
  (docs/TERMINALS.md). A row holding one is then wider on screen than
  the layout made it and can move a rule. Without the mode, the
  stand-ins keep rows aligned by dropping letters (`สำ` as `ส`).
  Ghostty, Terminal.app and LXTerminal are not measured yet, for these
  or for the emoji of the table there. A known limit, not a bug: the
  width table does what it was built to do, and the fix is new width
  support for these scripts.
- **Proposal:** measure them with the script in docs/TERMINALS.md. Then
  choose: stand-ins for these clusters in every mode (rows aligned,
  letters dropped), or a width table that follows the terminal (the
  renderer's would still disagree), or accept it for these scripts.
- **When:** any time (M2.2d, which it waited for, is done); Ghostty's
  measurement waits for "Ghostty compatibility" (after M5).
- **Done when:** rex and Terminal.app are measured and the choice is
  pinned by a test (Ghostty's and LXTerminal's measurements go with
  "Ghostty compatibility" and "LXTerminal compatibility").

### Room order in the sidebar

- **Kind:** enhancement
- **What:** the sidebar lists servers in config order, and each server's
  rooms alphabetically, threads alphabetically under their room (M2.2c).
  The numbers `1`–`9` follow that order. Nothing else orders rooms yet.
- **What the protocol offers today (v11):** `room_list` lists rooms "most
  recently active first" (spec 4.2.1), but later updates carry no
  position; there is no favorite, pin, or room order, for a user or for a
  server. Mutes (spec 4.5.3) are the only private per-user room state.
  User `ext` (spec 4.13) is sent to everyone who shares a room, so it
  cannot hold a private list of rooms.
- **Proposal:** refine the order from how it is used, for example: pinned
  rooms first, muted rooms last, or the server's activity order frozen at
  start. Then, as the protocol, servers, or an extension allow it, take
  an order or favorites from the server, so that they follow the user
  across devices and clients (a private per-account store would do; an
  `upstream` row in NOTES.md, raised with shazow only with the user's
  approval of the text).
- **Why later:** the user chose alphabetical to start, during the M2.2c
  mockup review (2026-12-04), to refine with feedback and with later
  protocol, server, or extension support.
- **Done when:** the agreed order is in DESIGN §8.4 with a golden test;
  any local state follows DESIGN §7.7; docs/GUIDE.md says how to
  change it.

### Rooms you have not joined, in the sidebar

- **Kind:** feature
- **What:** the sidebar lists joined rooms only (DESIGN §8.4). The web
  client also lists, under "Other Rooms", the rooms you can see but have
  not joined, each with its member count. apron-tui reaches them only
  through `Ctrl+K` and `/join` (M3.1d).
- **Proposal:** a collapsed "Other rooms" heading under each server's rooms.
  The sidebar cursor (M2.2d4) opens it with `Enter`; each room shows its
  member count, as the switcher does (NOTES N35). The list comes from
  `room_list {filter:"not_joined", members:true}` (spec 4.2.1), asked when the
  heading is opened, not at every start. `Enter` on a room does what it does
  in the switcher, opening it to read (M3.10i; never because the cursor passed
  it, A.4). Unjoined rooms take no number. Sections like the web client's
  "Rooms" and "Private" may come with it; that, and whether it belongs with
  "Room order in the sidebar" above, is decided on the item's mockup.
- **Why later:** raised by the user on the M2.2d4 mockup (2026-12-04);
  the not-joined listing and joining it needed came with M3.1d (#384,
  #399, #412), so it waits only to be picked, mockup first.
- **Done when:** the heading, its rooms, and joining from it are in DESIGN
  §8.4 with goldens; a server without `rooms` shows no heading; the help
  lists its keys.

### Key profiles: readline/Emacs and vim

- **Kind:** feature
- **What:** the default bindings (docs/DESIGN.md §8.3) take keys that
  readline and Emacs users type without thinking: `Ctrl+K` (switcher;
  readline: delete to the end of the line), `Ctrl+Y` (mouse; readline:
  paste what was deleted), `Ctrl+U`, `Ctrl+H`, `Ctrl+T`. `Ctrl+A`,
  `Ctrl+E`, `Ctrl+W` and `Ctrl+G` (Emacs's cancel) are unbound. Bindings
  cannot be changed in the config yet (DESIGN §8.3 says they can: this
  item, or a smaller one before it, builds that, one binding at a time).
- **Proposal:** a named profile in the config, `keys = "default"`,
  `"emacs"` or `"vim"`, that sets the whole binding table at once: for
  `emacs`, readline editing in the input, `Ctrl+G` as a second `Esc` that
  only closes and cancels (rules 1 and 2 of the `Esc` rule, never entering
  selection mode), and the actions moved off those keys onto other keys
  or slash commands; for `vim`, today's table plus vim's habits in
  selection mode. A profile may also say whether the badge shows while
  typing (Emacs users expect no `INSERT` badge; asked on the M2.2b
  mockup, 2026-12-03). Single bindings in the config still override the
  profile.
- **Why later:** the user chose to backlog it during the M2.2b mockup
  review (2026-12-03). The default table (M2.2b, #47) and the input
  editing keys (M2.3, #116) it waited for are done; that choice alone
  holds it.
- **Done when:** each profile is a binding table that passes the binding
  table test (every action has a binding that always arrives) and the
  recording-script check; docs/GUIDE.md lists the profiles; a
  profile is chosen
  in `config.toml`. With bindings in the config comes the `^H` notice of
  DESIGN §8.3: `Ctrl+H` bound to something else, and `^H` arrives for
  Backspace, says so once (moved here from slice M2.3a, 2026-12-08).

### Command palette

- **Kind:** feature
- **What:** a palette of named commands, opened with one key, filtered as
  you type, as in Obsidian and Textual. It makes the things done now and
  then reachable, and easy to find, without a key binding to learn. It is
  aware of context: it lists what makes sense in the current mode, room,
  and selection. Each command shows its key binding when it has one, so
  the palette also teaches the keys. (Early feedback on the M2.2c
  switcher mockup, 2026-12-04.)
- **Proposal:** build it on the switcher (M2.2c): the same box, the same
  matching and ranking, the same keys (`Enter` runs, `Esc` closes). Its
  rows come from the binding table (docs/DESIGN.md §8.3), so the palette,
  the help, and the keys never disagree; it lists only commands that work
  (as the help does, TestHelpListsWorkingBindings), and the slash commands
  once they exist (M3.x). Which key opens it, and whether the switcher and
  the palette are one box with a prefix (as `>` in some editors), is
  decided on a mockup.
- **Why later:** it pays off once there are commands to run: the slash
  commands are in (M3.1b, M3.1c); the actions on a selected message come
  with M3.5 to M3.10. The switcher it builds on is M2.2c.
- **Done when:** the palette lists the commands that work in the current
  context with their bindings, runs one on `Enter`, has golden tests like
  the switcher's, and docs/GUIDE.md and the help list its key.

### Start on the defaults when `config.toml` does not load

- **Kind:** enhancement
- **What:** today a `config.toml` that does not load stops the UI at
  start, with the error. With the Preferences' `e` and `r` (M2.2h2), the
  UI could start on the defaults and open the Preferences on the error,
  so it is fixed in place.
- **Why later:** the user's call (2026-12-06, the M2.2h2 review): a
  typo should not put you on the defaults without your noticing, and
  the error at start is clear. Decide with a mockup of how the start
  says it.
- **Done when:** a test starts on a broken file and checks the defaults,
  the overlay and its error; docs/GUIDE.md says what happens.

### Browser settings for the sign-in from inside the UI

- **Kind:** feature
- **What:** `config.toml` settings for what `apron-tui login` takes as
  `--no-browser` and `--callback-port`, so a sign-in started from inside
  the UI (M2.3d2) need not start a browser, and can listen on a fixed
  port for an SSH port forward.
- **Why later:** the user's call (2026-12-09, the M2.3d2 trial's
  review): the UI's sign-in takes `login`'s defaults for now (any free
  port, a browser when one is on this machine), and a browser on another
  device still works through the pasted redirect URL.
- **Done when:** both settings are read and passed to the UI's
  sign-in, with tests; docs/CONFIGURATION.md lists them.

### A schema for `config.toml`, for editors

- **Kind:** feature
- **What:** a `#:schema <url>` line at the top of the starter
  `config.toml` (M2.2h6), and a JSON Schema at that URL on Pages, built
  from the same settings table as the file and the Preferences. Editors
  with the Taplo TOML language server (VS Code's Even Better TOML,
  Helix, Zed) then complete the keys, show what each does, and flag a
  wrong value or a typo as you type.
- **Why later:** the user wants it (2026-12-06, the M2.2h6 review), but
  it is its own piece: generating the schema, publishing it per version,
  and a test that the schema and the table agree. The URL should name
  the build's version once releases are tagged, so an older build's
  file is checked against the settings it knows.
- **Done when:** the starter file has the line, the schema is on Pages,
  a test checks it against the table, and an editor with Taplo
  completes and checks `config.toml` (checked by hand, in the PR).

### `apron-tui config init --print`

- **Kind:** enhancement
- **What:** write the starter `config.toml` to standard output, so it
  can be compared with your file after an upgrade (`apron-tui config
  init --print | diff - ~/.config/apron-tui/config.toml`) or put in a
  dotfiles repository.
- **Why later:** the user's call (2026-12-06, the M2.2h6 review): F2
  already lists every setting the running build knows.
- **Done when:** `--print` writes the template and touches no file, with
  a test; docs/COMMANDS.md's `apron-tui config` section has it.

### Change settings on the Preferences screen (the user decides)

- **Kind:** feature
- **What:** slice h4 of M2.2, deferred by the user: change a setting in
  the Preferences overlay itself, and write it to `config.toml`, keeping
  the file's comments and unknown keys. Today Preferences shows each
  setting, `e` opens the file in the editor and `r` applies it (M2.2h2).
- **Why later:** docs/DESIGN.md §7.1 says the program never rewrites
  `config.toml` (it may only create it, M2.2h6), and a write can lose a
  hand edit made meanwhile. To be decided once h2's `e` and `r` have
  been in use (the user's call, in the M2.2h slice list).
- **Done when:** decided with the user, with a mockup; if built, DESIGN
  §7.1 changes, and tests show a write keeps comments and unknown keys
  and refuses a file changed since it was read.

### Memory limits: settings, and seeing them work

- **Kind:** feature
- **What:** the store's memory limits are the `store.Limits` struct, set
  in code (`store.DefaultLimits`; docs/DESIGN.md §4.6): no setting
  changes them, and `input_history_mib` is the one limit with a config
  key. And the only way to see the limits act is
  `tail --debug`: its debug.log has an `evicted` line when records are
  trimmed and a `memory budget` line when the store stays over its
  budget. The UI shows neither. (Asked during the M2.2d hand checks,
  2026-12-04.)
- **Proposal:** a `[limits]` table in `config.toml` for the byte budget
  and the per-room counts, each checked against a floor and a ceiling so
  that a typo cannot make the store unusable; the UI's log (M2.4, with
  the server panel) carries the same two lines as `tail --debug`, and
  the server panel shows the store's size against its budget.
- **Why later:** the defaults are sized for the Pi and nobody has hit
  them; the UI log and the server panel it would use are in place
  (#254), so nothing blocks it.
- **Done when:** docs/CONFIGURATION.md lists the settings and their
  bounds; config tests
  for each setting, a value out of bounds, and a missing table (the
  defaults); a test that an eviction reaches the UI log.

### Named steps in four long functions

- **Kind:** chore
- **What:** from the 2026-12-10 repo health review (#5): four functions
  long because decisions piled up, not because the spec branches. Give
  each named steps at the occasion named beside it ("when it is next
  changed" did not hold: `prefsRows` changed in #296 and #370, `table`
  in #418, without the split):
  - `(*Shell).prefsRows` (prefs.go, cognitive complexity 103): the
    `setting` closure a method, and the file and change lines at the
    top one step; with "Change settings on the Preferences screen (the
    user decides)" (above), and not before.
  - `(*mdRenderer).table` (markdown.go, 57): done 2026-12-24, in its
    own PR: `tableCells`, `tableRows` (the narrow fallback) and
    `tableGrid`.
  - `(*Shell).roomEvent` (rooms.go, 63): done in M2.4d, the long cases
    (`RoomsListed`, `SignedIn`, `StateChanged`) a method each; since
    `(*Shell).event` became one switch (2026-12-15), they are its
    `rooms…` steps in rooms.go and `roomEvent` is gone.
  - `(*Store).applyDelivery` (room.go, 56): the members block moved to
    `applyMembers`; with M4's member list.
- **Why later:** `prefsRows` and `applyDelivery` are due with the
  change that reshapes them, so the refactor is reviewed with a reason
  to read the code.
- **Done when:** each of the four is split, its goldens or property
  tests unchanged; the item goes when the last one is.

### Wrap the input at word breaks

- **Kind:** enhancement
- **What:** a long line in the input breaks at the last cell that fits,
  so a word is split across two rows ("na" / "vigate"), while messages
  in the pane break where `render`'s word wrap allows (`wordWrap`,
  `internal/render/wrap.go`). Seen by the user, 2026-12-11, in a room
  on a friend's apron-go/11 server; it is how `inputLayout`
  (`internal/ui/input.go`) works on `main`. Low impact: only how the
  draft looks; the text sent and the cursor are right.
- **Proposal:** break the input where the pane would, by sharing
  `render`'s break rule (or saying why the input differs); split a word
  only when it is wider than the row. The space at a break stays on the
  row before it, drawn when it fits and hanging past the edge undrawn
  otherwise, so every rune of the draft still has a row (the cursor and
  the paste dimming, `dimRange`, rely on that). The layout stays one
  linear pass: it runs on every keystroke, over drafts up to `maxDraft`.
- **Why later:** an enhancement, not in a slice; small. Through the fix
  lane (`internal/ui`): its fix brief's red test is the first Done-when
  test below, a long word moving whole to the next row.
- **Done when:** tests show a long word moving whole to the next row, a
  word wider than the row still split, the cursor at the right row and
  column before, on and after the space at a break, and paste dimming
  across a break; a work-bound test lays out a `maxDraft` draft with and
  without spaces in one pass; and DESIGN's input section says the draft
  wraps at word breaks.

### How much memory a picture preview may take (the user decides)

- **Kind:** enhancement
- **What:** a review of slice M3.12b found that 25 million pixels do not
  bound the memory of a decode: a progressive JPEG of a few hundred KB took
  up to about 600 MB. Interim: a decode that would allocate over 320 MiB is
  refused as `too large` (`preview.MaxMemory`; docs/DESIGN.md §4.6). That
  also refuses some honest pictures of under 25 million pixels
  (`TestLargestPictures`):
  - a progressive JPEG with half its color (4:2:2) over about 22.2 million,
    with full color (4:4:4) over about 17.6 million, a CMYK one over about
    13.9 million (18.5 million with two of its four parts at half size);
  - a 16-bit PNG over about 20.9 million, or 13.9 million interlaced; for a
    file of 20 MiB, 18.8 and 12.5 million. An 8-bit one only when it is
    very wide: one row over about 13.9 million, two over 20.9 million, and
    interlaced under a dozen rows; at 25 million pixels and with a file of
    over 16 MiB, also three rows, and interlaced over about 26,000 pixels
    wide (50,000 by 500 is refused, 25,000 by 1,000 is not);
  - a lossless WebP over about 17.1 million, and a lossy one with
    transparency over about 12.5 million, both less by the file's own size
    (at 20 MiB, 14.0 and 10.2 million): the tables such a file may hold are
    counted at their most, 218 MB, without reading them.

  The limit is for the decode alone: a hostile PNG can also make Go's heap
  grow by about as much as the rest of the program holds (§4.6), the
  pictures kept (64 MiB at most, but for those in view) among it.
- **Options for WebP:** read a lossless picture's tables before its decode,
  to count what it really has; that parser is code of our own over a
  sender's bytes.
- **Proposal:** keep 320 MiB, unless the benchmark on the Pi
  (`BenchmarkDecode`, `internal/preview`) says that it is too much there.
  The Pi run is M7's (the user, 2026-12-26); nothing before it waits.
- **Done when:** the user has agreed to the number, or it is changed with
  its row in §4.6.

### The held hint while not connected (the user decides)

- **Kind:** enhancement
- **What:** brief M2.4b's B9 puts the held hint (`unread messages above
  are not loaded · /read marks this room read`) in the status bar while
  the room in view is held back (N120), in the place of the state and
  the server's name, and lists a status message and `away`/`idle` as
  what takes its place. It does not say what happens when the server is
  not connected meanwhile; a room can stay held for long, so the hint
  hid `reconnecting in 5s · <server> · <reason>`, which under the
  sidebar width shows nowhere else. Found by the M2.4b code review (C2).
- **Interim (M2.4b), the user's answer for now (2026-12-12, brief
  M2.4b's B13):** (a). The hint shows only while the server is live,
  and not during the minute of `reconnected` (slice M2.4d, B12); while
  it is not connected the status bar shows its state, name and reason,
  not the hint (`heldHint`, `TestHeldHintGivesWayToState`).
- **Options:** (a) keep the interim; (b) show the hint after the state
  and name, cut first; (c) show it in the hints' slot on the right.
- **Done when:** the user picks one; DESIGN §4.5 and the test follow.

### Record the terminals again for `i`, `h`, `l`, `,`, `p`, `s`, `S` and `M`

- **Kind:** chore
- **What:** `i` (back to the input from selection mode, docs/DESIGN.md
  §8.2) is in the binding table since M2.2b, but the terminals were
  recorded before the script asked for it. The script has the step
  (`text3`, "Type these 2 keys: 4i") as not required, and the binding
  table test assumes `i` arrives (`assumedKeys` in
  `internal/ui/bindings_test.go`): it is a plain ASCII letter, like `j`
  and `k`, which every recording delivers. `h` and `l` (the sidebar
  cursor, M2.2d4) are the same: step `text4`, "Type these 3 keys: 5hl";
  and `,` (the Preferences, M2.2h1): step `text5`, "Type these 2 keys:
  6,"; `p` (the pause in the Preferences, M2.2h3): step `text6`,
  "Type these 2 keys: 7p"; `s` (your status on a server's heading,
  M2.2h5): step `text7`, "Type these 2 keys: 8s"; and `S` (the server
  panel, M2.4e1) and `M` (the move's picker, M3.5a4): step `text8`,
  "Type these 3 keys: 9SM"; and `L` (copy a link, M3.10b): step `text9`,
  "Type these 2 keys: 0L". The new extras
  `F2` and `F3` have their steps `f2` and `f3` too.
- **Proposal:** record rex (macOS app), Ghostty and Terminal.app again with
  `apron-tui keys --record`, then make the step required and remove `i`
  from `assumedKeys`. While at it, check every binding of the table
  against the new recordings. Ghostty's recording waits for "Ghostty
  compatibility" (After M5); the others can be recorded before it.
  LXTerminal is deferred indefinitely (the user, 2026-12-15); its
  compatibility entry records it with these steps when it is picked.
- **Why later:** the user chose to be optimistic about `i` in M2.2b
  (2026-12-03) rather than block the slice on new recordings.
- **Done when:** the recordings in `internal/ui/testdata/terminals/` have
  the steps, they are required, `assumedKeys` is empty, and
  docs/TERMINALS.md is regenerated.

### `tail` shows recorded names, not the kept ones

- **Kind:** enhancement
- **What:** `apron-tui tail` shows each author from the message's
  recorded `from` (`cmd/apron-tui/tail.go`), while the UI now shows the
  name from the user object the client keeps for every user (spec
  3.3.1: show each field from the kept object, the recorded one as the
  fallback). A renamed user's old and new messages show under different
  names in `tail`.
- **Why later:** found in the code review of M2.4f1 (2026-12-14, finding
  C6); the slice covered the message pane only, and `tail` needs the
  kept names passed from the session.
- **Done when:** `tail` prints each author from the kept user object,
  with the recorded `from` as the fallback, and a test covers a rename.

### Taps in the room switcher

- **Kind:** enhancement
- **What:** a tap on a row of the room switcher (`Ctrl+K`) goes to that
  room, as `Enter` on it does; the wheel moves the switcher's selection.
  Today taps and the wheel do nothing while the switcher is open (slice
  M2.4g, docs/briefs/M2.4g.md, B7), as in the help, Preferences and the
  history popup. The completion popup (slice M3.1c1) takes none either
  (the user, 2026-12-17): a tap on one of its rows chooses it as
  `Enter` does, and the wheel moves its `▶`, with the same hit test.
- **Why later:** out of scope for M2.4g, which took the taps on the
  sidebar, the pane and the input (2026-12-14). Under 60 columns there
  is no sidebar, so on the phone the switcher is the only way to tap a
  room.
- **Proposal:** a hit test from the switcher's drawn rows, as the
  sidebar's reads the rows it draws (DESIGN §8.1: no second layout).
- **Done when:** a tap on a switcher row switches to its room and keeps
  the mode the switcher came from, a tap on a completion popup row
  chooses it, the wheel moves the selection of each, and tests at 100,
  72 and 44 columns pin both.

### A tap in the input puts the cursor at the tapped column

- **Kind:** enhancement
- **What:** a tap on a draft's text moves the input's cursor to the
  tapped column and row. Today a tap on the input only goes back to it
  (slice M2.4g), and the cursor stays where it was.
- **Why later:** out of scope for M2.4g (2026-12-14). A draft's wrapped
  rows, wide characters and the rows out of view make the column a
  mapping of its own.
- **Proposal:** map the cell through the rows the input draws
  (`inputLines`), never a second wrap; a tap past a row's end puts the
  cursor at its end.
- **Done when:** a tap on any visible row of a draft, wrapped or with
  wide characters, puts the cursor at the tapped place, pinned by tests.

### Outbox writes in the UI and their results

- **Kind:** chore
- **What:** what the outbox refactor (its own PR, before M3.1b) left to
  the first slices whose writes are not posts, found by its code and spec
  reviews, 2026-12-16. Done: `command` (M3.1b2) and `me {name}` (M3.1b3),
  each filed by `Method` with its own row or words and its result
  reaching the UI; join, leave and the room writes, routed by kind with
  their results (M3.1d, M3.2; `ui/outbox.go`); the edit's save, its
  `saving…` and failure rows, and `changed meanwhile` offering `e` and
  `x` but no `R` (M3.5a2, #504). Left:
  - The delete and move saves' rows and words (M3.5a3, a4).
  - `command`'s result can carry `embeds` with write URLs (spec 4.1):
    its body is not read yet (M4's uploads).
  - A write that sets state waiting on its room's failed recovery
    (N143, decided 2026-12-16: it waits) shows a plain waiting row;
    the row says why it waits.
- **When:** each with the slice named beside it; the N143 row with the
  next slice that changes the outbox rows.
- **Done when:** the delete and move saves have their rows, `command`'s
  result reaches the upload slice, and a write waiting on a failed
  recovery says so, each with a test.

### The `/` list's rows with their hints and their own texts

- **Kind:** enhancement
- **What:** the completion popup's `/` rows (slice M3.1c1,
  docs/briefs/M3.1c1.md, B2) are the binding table's commands in the
  help's order, each with the help's text, so `/keys` comes before
  `/help`, `/nick`'s text repeats its hint (`Set your name: /nick
  <name>`), and no row has a hint column of its own. The M3.1c mockup
  shows the rows as `/help`, `/keys`, `/quit`, … with a hint
  (`<name>`, `cr|lf`, `online|dnd|invisible|none`) and a short text
  (`Set your name`) apart, which also leaves room for the server's
  commands in c4 (`name`, `hint`, `description`).
- **Why later:** c1 took the simplest source, the table's help text
  (the builder's interim answer, 2026-12-17), so the table stays the one
  list of commands; a hint and a text per command need a new field of the
  table's rows.
- **Proposal:** a `hint` and a `desc` on each command of a row that has
  a `run`, drawn as the mockup does, in the order the mockup has; the
  help's text unchanged.
- **Done when:** the `/` rows show each command's hint dim after its
  name, as the mockup does, with a test that every command of a working
  row that runs has both, and the goldens are updated.

### Read a room before joining

- **Kind:** feature
- **What:** open a room or thread you have not joined and read its
  messages before you join it, as the web client does: joining is a
  choice, not a side effect of opening it. `Enter` in the switcher opens
  such a room to read since M3.10i, and `Enter` in the `o` view on an Apron
  link or a `#room_id` to a known one since M3.10j1, and to one not known,
  after asking the server about it, since M3.10j2. Asked again
  2026-12-24, from the `o` view on the phone: a thread's link could not
  be followed, and nothing on screen said why.
- **Proposal:** the room opens in the pane, read through its history
  (spec 4.3), with a line that says it is not joined and how to join.
  Opening it logs no membership and never joins. `Enter` opens it from
  the switcher's rooms not joined, from an Apron link on a listed server
  and from a `#room_id`; a link that names a message selects it as in a
  joined room. The web client (its source, read 2026-12-24) does so, and
  posting or reacting there joins the room first; it joins straight from
  a click on a `#room_id` only when it can't open the room to read. The
  choices are made (2026-12-24): docs/PLAN.md, M3.10, slices h to k, says
  what each slice does.
- **When:** before M3.12, in slices M3.10h to k. Whether a server answers
  `history` for a room not joined is its own policy (spec 4.2); aprond and
  the public demo do (tried 2026-12-24, docs/PLAN.md). It may need a NOTES
  entry.
- **Done when:** a room not joined can be opened to read from the
  switcher, from an Apron link and from a `#room_id`, with a way to join
  it from there; opening it sends no `room_join`; a server that refuses
  the history says so in the pane; a link with a token is still only
  copied; docs/GUIDE.md and DESIGN §9.3 say so.

### Showing a room's topic

- **Kind:** feature
- **What:** a room's `description` (its topic, set by `/topic` from
  slice M3.2a3) shown where the room is read, not only in M4's member
  list overlay (PLAN, Design coverage M4 item 12): such as a line at
  the top of the pane, or the switcher's row. Until then `/topic`
  sets a topic that nothing here shows but its own `cleared the topic
  of #ops (was: …)`.
- **Why later:** M3.2 shows it nowhere (the user, 2026-12-18, at the
  increment's start); where it goes is a layout
  choice of its own, and a description is CommonMark that needs
  `internal/render`, as the server panel's does (M2.4e3).
- **Done when:** the room in view shows its topic in the place the
  user picks, rendered with no raw HTML, with a golden, a hand-check
  scenario and a hostile-data test; an update clears or replaces it.

### Membership changes as rows in the pane

- **Kind:** feature
- **What:** a row in the room when someone joins, leaves, is added
  (`/invite`) or is removed (`/remove`): the membership records of
  `room_update` (spec 4.2.2), drawn as notice-like rows (`bob joined`,
  `Ada added carol`).
- **Why later:** the store keeps memberships but the pane draws none
  (join entries get no row, slice M3.1d3; the M3.2 mockup draws none);
  a busy room's joins can drown its messages, so whether to show them,
  fold them or show them only for small rooms is the user's to decide.
- **Done when:** membership records show as rows in the agreed form,
  from history and live, with goldens, a hand-check scenario and a
  hostile-data test over the names.

### A hint for the familiar command words

- **Kind:** enhancement
- **What:** when a typed command is another client's word for one of
  ours, or the one-word-per-object form the M3.2 mockup set beside it
  (`/part` for `/leave`, `/room create` for `/create`), say which word
  works here instead of sending it to the server as a command that may
  not exist.
- **Why later:** the names chosen for M3.2 (DESIGN §8.15, the familiar
  chat words) are expected to change as the user learns more; a hint
  list made now would change with them. N116's namespace rule decides
  which words could be caught without hiding a server's own command.
- **Proposal:** a short table of other words beside the command table,
  checked only when the server lists no command of that name.
- **Done when:** each listed word gives a one-line hint naming the
  command, the draft kept; a server command of that name still runs;
  tests for both.

### Private threads

- **Kind:** feature
- **What:** making a private thread in a public room: spec 4.2.4's
  `room_set` with `private: true` and a `parent_room_id` (aprond allows
  it). `/thread` makes one only where the room or thread in view, or any
  room above it that you have joined, is private (M3.7a1, decided
  2026-12-21).
- **Why later:** no command for it until someone asks: DESIGN §8.15
  would make it a word of its own, such as `/thread-private`.
- **Done when:** a command makes one, and the private-room check (N124)
  covers it.

### Say in the app that a server lists more rooms than apron-tui keeps

- **Kind:** feature
- **What:** joined rooms past the room limit (5,000) get no sidebar row
  and no history recovery (docs/DESIGN.md §4.6). Today only a log line
  says so; the user sees a room list that stops short, with no word why.
- **Proposal:** a notice in the app, `this server lists more rooms than
  apron-tui keeps`, shown once per sign-in when the first joined room is
  refused, as the log line is (`sidebar.warnJoined`,
  internal/client/roomlist.go).
- **Why later:** the user chose a log line only for the fix that capped
  the rows (2026-12-19); the notice needs a place in the UI, which no
  one asked for yet.
- **Done when:** a session whose server lists more joined rooms than
  the limit shows the notice once, with a UI test and a hand-check
  scenario.

### The look-alike mark on an author's ID

- **Kind:** enhancement
- **What:** docs/DESIGN.md §4.3 puts `[≈]` on a look-alike `user_id`
  wherever it is shown. Message text marks one since M3.3a3, but an
  author line does not: `Alice (@aIice)` carries no mark when another
  user's ID has the same collision key (the line already adds the ID
  when the name is shared).
- **Proposal:** mark the ID in the author line, the reply quote and the
  view overlay's header the way message text does (`PeopleIndex.
  LookAlike`, and `sanitize.IdentUnchanged` for an ID with invisible
  characters), with `[~=]` in ASCII mode.
- **Why later:** M3.3a3 left author lines unchanged (its brief, B9);
  the member list's mark is M4.
- **Done when:** an author whose ID looks like another user's shows the
  mark in the pane, the quote and the overlay, with a golden each.

### An edit keeps the characters it did not change

- **Kind:** enhancement
- **What:** `e` loads a message's text through `sanitize.Load`, which
  removes escape sequences, control and bidi characters and other
  hidden characters, and a changed save sends the whole input (spec
  4.4). So a save drops hidden characters the user never touched,
  with the `hidden characters removed` note (N177, #539). The user
  decided on 2026-12-21 that a client should not change a character
  the user did not edit: a tab or hidden character another client
  sent stays unless the user's edit removes it.
- **Proposal:** rebuild the save from the original text. At load,
  keep where each removed piece sat in the original. At save, compare
  the loaded draft with the edited one, character by character, and
  build the text to send from the original: unchanged stretches keep
  their original bytes, hidden pieces included; changed stretches take
  the user's text. A removed piece goes when the text on both sides of
  it was deleted, and stays otherwise. Only the load and the save
  change; the input still holds and draws only sanitized text, so
  nothing unsafe reaches the screen. The note then goes, or says the
  message holds hidden characters. First check what apron-web does on
  an edit (its textarea likely keeps them): N177 is revisited, and the
  answer follows the web client.
- **Why later:** #539 fixed what a user sees (tabs, the stray `␛` and
  `◌`); this keeps what they can't see, and has its own decision in
  NOTES.md.
- **Done when:** a changed save of a message with hidden characters
  sends them back where the user didn't edit, and leaves out the ones
  inside a deleted range; N177's answer and Tracker row are updated;
  a property test (an edit of an unchanged stretch keeps its original
  bytes) and a fuzz test of the rebuild pass.

### The reaction's queue from my set's record

- **Kind:** enhancement
- **What:** M3.6a1's B6 puts a reaction in the queue of the room of its
  message, or, when only my set's record is held, of that record's room.
  `Session.React` takes the room from its caller, and the store's reader
  (`store.UserSet`) gives the record's room, but the session does not
  look it up itself: the store belongs to the session loop, and a write's
  queue is read on any goroutine under the outbox's lock. A caller that
  holds neither the message nor a room passes "" and the reaction waits
  in the queue of no room, shared with every write that names no room,
  and is written at once when nothing is ahead of it there. The check then
  runs before any room's recovery, so a reaction queued offline is built
  from my set as held before the recovery, not the current one (P-M2 not
  met for that caller).
- **Why later:** M3.6a2's picker always has the message's row, so it
  names the room; only the fixture runner and a future caller with a bare
  message_id are affected, and the runner looks the room up itself.
- **Done when:** `React` fills in the room from the store when the caller
  gives none (a request to the loop that fixes the queue before the entry
  is added), with a test of a reaction to an unheld message whose set's
  record is held, queued behind that room's unsent post.

### Skin tones for reactions

- **Kind:** feature
- **What:** the reaction picker (`+`, M3.6a2) offers each emoji in its
  default yellow form only: a hand or a person can't be sent in a skin
  tone, unless the message already has that reaction (the `:` search
  lists it, M3.6a3), and nothing keeps the tone you prefer. A reaction
  that another client sent with a tone is drawn as it came, and counts
  as its own emoji beside the plain one (spec 4.7 compares emojis
  without U+FE0F only).
- **Proposal:** a preferred tone in Preferences, none at first, that the
  picker puts on the emojis that take one; gemoji's table marks them
  (`skin_tones` in `internal/ui/gemoji/emoji.json`). First check what
  apron-web does, and how each terminal draws the joined forms.
- **Why later:** left out of M3.6 when its slices were agreed (the user,
  2026-12-20): the picker is whole without it, and the `:` search
  (M3.6a3), which would share the setting, comes first.
- **Done when:** with a tone chosen, a pick sends the emoji in that tone
  and the picker draws and marks it so; one without tones is sent as
  before; tests cover both, and the marks where my set holds the plain
  form.

### Open the thread a message already has

- **Kind:** feature
- **What:** `t` on a message that a thread was already started from makes
  another thread; nothing opens the first one.
- **Why later:** nothing in the protocol names a message's thread (NOTES
  N12): it takes reading what the threads' first posts reply to.
- **Done when:** `t` on such a message opens its thread, or offers it,
  with a test.

### Go to a quoted message in another room

- **Kind:** feature
- **What:** a tap on the quote of a message in another room, such as the one
  a new thread's first post quotes, only says `quoted message is in <room>`.
- **Why later:** slice M3.7a4 says where the message is; going there needs
  its page loaded in that room, and a way back.
- **Done when:** the tap, or a key, shows the quoted message in its room,
  with a test.

### Add a private room's members to its new threads

- **Kind:** feature
- **What:** a thread made in a private room by `/thread` or `t` has only
  you in it; the web client adds the room's members to it.
- **Why later:** adding people is a request per member (spec 4.2.2), with
  its own failures to show; not asked for yet (M3.7a2, decided
  2026-12-21).
- **Done when:** the new private thread has the parent's members, and a
  member that could not be added is said.

### An invite link in `/add-server`

- **Kind:** enhancement
- **What:** `/add-server` refuses a pasted invite link
  (`https://link.apron.chat/#server=…&token=…`, `apron:?server=…`) as
  "not an address". The web client takes one, and asks before it signs
  in. The links view (`o`) only copies a link with a token (slice
  M3.10a3), so today the server's address has to be picked out of it by
  hand, and the invite itself can't be used. Left by #149's reviews;
  its own entry since M3.10a3 (the user, 2026-12-23).
- **Proposal:** `/add-server` reads the link's first `server` as the
  address, and its `token` as an invite or a sign-in token (spec A.4,
  4.11.2, B.3), after a new question that names the server, for `wss://`
  too (NOTES N116; today only `ws://` to another machine asks). The token
  is never shown, logged or kept in the input history.
- **Why later:** it changes the sign-in, not the links view; it waits to
  be picked.
- **Done when:** a pasted invite link asks, then signs in on a yes and
  does nothing on a no; one with no `token` asks too, then acts as its
  address; one
  whose `server` is no address is refused with the reason; a test checks
  that the token is in no log, notice or history; docs/COMMANDS.md says
  so.

### `xdg-open` may read `$BROWSER` for the sign-in

- **Kind:** enhancement
- **What:** the sign-in starts the system's opener, not `$BROWSER`
  (M3.10c), because the redirect to 127.0.0.1 would not come back from
  another device. On Linux `xdg-open` itself can fall back to `$BROWSER`
  where it finds no desktop environment, so with `DISPLAY` set and
  `BROWSER=rex-open` the sign-in page may open elsewhere. Found by
  knowing `xdg-open`, not tried. The interim leaves the opener's
  environment as it is, and docs/COMMANDS.md says it may.
- **Proposal:** if it happens, start the sign-in's opener without
  `BROWSER` in its environment.
- **Why later:** it needs a Linux desktop without a desktop environment;
  pasting the redirected address still signs in.
- **Done when:** it was tried on a Linux host with `DISPLAY` set, no
  desktop environment and `BROWSER=rex-open`; then either the sign-in's
  opener starts without `BROWSER`, with a test, or docs/COMMANDS.md
  gives the result in place of its "may".

### A click on an Apron link's label goes there

- **Kind:** enhancement
- **What:** a click or tap on the short label of an Apron link in a
  message (`↗ #ops`, `↗ Message in #ops`) only selects the message; to
  go there takes `o`, then `Enter`. The user often clicks one and
  expects apron-tui to go to the room (2026-12-24).
- **Proposal:** a click on a label does what `Enter` does on that link
  in the `o` view, on the first click, as a tap on a reply's `↪` quote
  does: it goes to the room, on any server in the list, and selects the
  message the link names once it is loaded. A label is drawn only where
  `Enter` would go, so the click never joins a room and never opens a
  browser. A link still drawn as its address (an invite, a room not
  joined) and a web address keep today's click, which selects the
  message. No setting of its own: `mouse = false` and `Ctrl+Y` turn
  clicks off. All the rows of a wrapped label count as the label.
- **Why later:** M3 comes first. It also changes the rule that a tap
  never opens a link (docs/DESIGN.md §8.1), and the choice of slice
  M3.10f that a click on a label selects the message, so the brief
  settles the new wording with the user.
- **Done when:** tests show a click on a label going to a room, to a
  thread, to a message and to a room on another server, also on a
  wrapped label's second row; a click on an address selecting the
  message as before; and a room left between the press and the release
  not gone to. A `handcheck/*.hc` scenario clicks a label, and
  docs/DESIGN.md and docs/GUIDE.md say the new rule.

### A short label for an Apron link to a room not joined

- **Kind:** enhancement
- **What:** a message draws an Apron link to a joined room as a short
  label (`↗ #ops`); one to a room not joined is drawn as its whole
  address, though from slice M3.10j1 `Enter` in the `o` view opens a
  known one to read.
- **Proposal:** a label for a known room not joined too, with its title
  told apart from look-alikes as in the `o` view, and a sign that the
  room is not joined. The user decides how it looks.
- **Why later:** split off from slice M3.10j (the user, 2026-12-24):
  following the link comes first, and the label changes how messages
  are drawn, whose rules for look-alike titles are the hard part.
- **Done when:** goldens show the label for a room and a thread not
  joined, with the room's title changed, forgotten and like another
  room's; a link to a room not known, one with `token` and one to a
  server not listed keep the address; docs/DESIGN.md §9.3 and
  docs/GUIDE.md say so.

### Say who edited a shared message

- **Kind:** feature
- **What:** with `ext:editors` the sender of a message lets the users it
  mentions save its text too, such as a lunch list. apron-tui reads
  nothing of it: a text that Bob saved in Ada's message shows as Ada's
  words, marked only `(edited)`, or not at all on a message with a file
  (N7), and Bob cannot edit it from here.
- **Proposal:** in two steps. First show `edited_by`: `(edited by Bob)` in
  the pane, also on a message with a file, and in the `v` view, the name
  through the same rules as an author's (sanitized, look-alikes marked).
  Then let `e` open a message whose sender shared `body.text` with you,
  sending the text alone; `d` stays for your own messages.
- **Why later:** found in the review of the spec's extensions
  (2026-12-28); M3 comes first. The first of them to do, since the pane
  can show one user's words as another's. aprond lists the extension.
- **Done when:** a save by a mentioned user shows who saved it, live and
  from history, and only on a server that lists `ext:editors`; `e` works
  on a shared message and still refuses one that is not; an unknown
  value shares nothing; a `handcheck/*.hc` scenario shows it.

### Offer only what the server lets you do

- **Kind:** enhancement
- **What:** `ext:permissions` says in `you` whether you may write, add
  members, and move or delete others' messages. apron-tui does not read
  it: a guest who may only read is offered the input and learns of it
  from an error, and a moderator cannot delete another's message (`d`
  is for your own; N175). `M` is tried on anyone's message already.
- **Proposal:** where the server lists the extension: with `write:
  false` say so in place of the input's hint, still taking commands, and
  offer no reaction, join, leave or room change either (the `write` row
  of `ext:limits`); without `add_members` offer to add users only to the
  private rooms you are in;
  offer `d` on others' messages with `delete_any`, asking first and
  naming the author; offer `M` on others' only with `move_any`. Without
  the extension nothing changes.
- **Why later:** found in the review of the spec's extensions
  (2026-12-28); the server's `denied` already refuses what is not
  allowed. No server we use is known to list it.
- **Done when:** tests show each permission on, off and absent, and a
  change of it while signed in; N175 and docs/GUIDE.md say the new rule.

### Hold back what a rate limit covers

- **Kind:** enhancement
- **What:** `ext:limits` adds to a `retry_after` error which requests
  the limit counts (`read`, `write` or `upload`). In apron-tui a refused
  write holds its own room's queue only, so the first write of each other
  room can be sent just to be refused, and a third refusal in a row fails
  a write (N113).
- **Proposal:** on an error with a category we know and that counts the
  refused request, hold until the wait ends what its row says: every
  request that `write` or `upload` counts, but for `read` only the
  refused method.
  Any other error is handled as now. The wait keeps its clamp (DESIGN
  §9.8).
- **Why later:** found in the review of the spec's extensions
  (2026-12-28); today's wait works, only with more refusals. No server
  we use is known to list it.
- **Done when:** a fakeserver test queues writes in several rooms, refuses
  one with `write`, and sees none sent in any room before the wait ends;
  `command` is not held; an unknown category, and one that does not count
  the request, change nothing.

### Spoilers and task lists in messages

- **Kind:** enhancement
- **What:** `ext:markdown` is the common syntax for messages, on any
  server. Tables, strikethrough and bare links are drawn; `||text||`
  and `- [ ]` are not. So a spoiler is shown in the clear, and a task
  list as brackets.
- **Proposal:** draw a spoiler as a block of its own width until it is
  revealed, by a key on the selected message, and as a placeholder in
  the quote of a reply, in `tail` and in notifications; draw a task's
  box. Ticking a box, which edits the message, is left out at first.
  The user decides how a spoiler looks and which key reveals it.
- **Why later:** found in the review of the spec's extensions
  (2026-12-28); it needs a choice about how it looks.
- **Done when:** goldens show both, a spoiler in a table and one in
  code (which stays as written); no place shows a hidden text before it
  is revealed; `FuzzXxx` covers the new parser; docs/GUIDE.md has the
  key.

### Suggested reactions

- **Kind:** feature
- **What:** `ext:suggest_reactions` lets a message suggest reactions
  with a label each, such as a bot's 👍 Publish, 👎 Don't publish. It is
  for clients only: shown on messages from any server. apron-tui shows
  nothing of it, so the choices are known only if the text names them.
- **Proposal:** for a user it is offered to (`scope`), show the entries
  first in the reactions row, faint with a count of 0, and first in the
  `+` picker with their labels. Choosing one is a reaction like any
  other. Labels and entries go through `sanitize`, with a limit on how
  many are shown. Sending suggestions is left out.
- **Why later:** found in the review of the spec's extensions
  (2026-12-28), and new upstream (2026-12-14).
- **Done when:** goldens show the row and the picker for `all`, for
  `mentioned` with and without you, and for an unknown `scope` (shown
  to nobody); the suggestions go when the sender clears them; a
  malformed `ext` shows none.

### Choose between a server's ways to sign in

- **Kind:** enhancement
- **What:** with `ext:auth_external` a server lists, in its `server`
  frame, the ways its sign-in page offers, such as GitHub and Google.
  apron-tui offers the one `external` choice, and the page asks.
- **Proposal:** show one choice for each option, in the server's order,
  with its label through `sanitize`, in `login` and in the UI's sign-in,
  and send its `id` as `prefer`. That is the first `ext` the client
  sends, so DESIGN §1 ("The client never sends `ext`") changes with it.
- **Why later:** found in the review of the spec's extensions
  (2026-12-28); signing in works without it, one step longer. No server
  we use is known to list it.
- **Done when:** both sign-ins show the options and send the chosen
  one; without the extension, or with fewer than two valid options, they
  are as now; `make conform` passes; docs/COMMANDS.md says it.

### View a linked message whole, and use its links

- **Kind:** enhancement
- **What:** under a message that links to another one, apron-tui quotes
  the first line of the linked message (slice M3.10m). The rest of it,
  and any address in it, can be used only by going there with `o`, then
  `Enter`: `v` shows the message without the quote, `o` lists only the
  message's own links, and an address in the quote is plain text. The
  user shared a message of one server on another, saw an address in the
  quote, and expected `v` to show the shared message, and to open or
  copy its address from there (2026-12-28).
- **Proposal:** `v` opens on the message as now. When the message has a
  quote, a key there, named in the status bar, shows the linked message
  whole in the same view, with its room, server, author and time, and
  the same key goes back; with two or three quotes it steps through
  them. While a linked message is shown, `o` lists its links and `y`
  copies its text, with the rules they have in the room, so a
  `[suspicious link]` is still only copied. It shows only what
  apron-tui holds, as the quote does: nothing is asked of a server, and
  no room is joined, left or marked as read. The user decides the key,
  and whether an address in the quote itself becomes a terminal link
  too.
- **Why later:** M3 comes first. It changes what slice M3.10m chose (its
  brief, B3 and B16: no links in a quote, none of it in `v`), so the
  brief settles the new wording with the user, on a mockup first.
- **Done when:** tests show the linked message whole in the view, for
  one in another room and one on another server; its links opened and
  copied from there; two quotes stepped through; an edit followed, and
  a delete, a sign-out of its server and a message no longer held each
  said in the view; and no key offered on a message without a quote. A
  `handcheck/*.hc` scenario does it, and docs/DESIGN.md and
  docs/GUIDE.md say the new rule.

## When the phone can reach the Pi

Waits on the user's home network and Tailscale to the Pi; nothing in the
milestones blocks on it, because every action has a binding from the
legacy-safe set (docs/DESIGN.md §8.3).

### Phone checks of `apron-tui keys`

- **Kind:** chore
- **What:** the "by hand in rex" `keys` items of docs/DESIGN.md §12 M1
  that need the phone (PR #23 built the tool). On the phone in rex, run
  `apron-tui keys` and note:
  - whether Return on the phone keyboard sends `CR` or `LF` (if `LF`, the
    UI needs `return_key = "lf"` there);
  - whether a composed or swiped word arrives with its Return in one
    write (the summary's "text and its Return in one write");
  - whether the keyboard capitalizes by itself (the `text "..."` line);
  - whether a swipe arrives as `mouse wheelup`/`wheeldown`;
  - whether `focus out`/`focus in` arrive when the app goes to the
    background and comes back;
  - whether a paste arrives as `paste N bytes` (bracketed paste).
- **Why later:** the phone cannot reach the Pi yet (home network and
  Tailscale first).
- **Done when:** the results are in DESIGN §8.3 (and any decision they
  change, such as the `return_key` default, is taken with the user), and
  the phone recording of the record-and-replay PR is in its test data.

## After M5

### Ghostty compatibility

- **Kind:** chore
- **What:** Ghostty, one of the terminals apron-tui means to support
  (DESIGN, TERMINALS.md), deferred until after M5 (user, 2026-12-11):
  slices from M2.4 on are checked by hand in rex only, and Ghostty's
  share of each hand check (M2.4a3's C15 among them) waits for this item.
- **Today:** the Ghostty 1.4.0 recording (#24) is still replayed in CI,
  so a key it decodes differently still fails a build. Slices up to
  M2.3 were checked by hand in Ghostty too; M2.4a1 and a2 were not.
- **Proposal:** record Ghostty again with `apron-tui keys --record` (with
  the steps of "Record the terminals again for `i`, `h`, `l`, `,`, `p`,
  `s`, `S` and `M`" above, so that item's Ghostty recording is this
  one),
  then hand-check the whole UI in it
  (paging and scrolling, selection, Alt+Up and Alt+Down as
  `handcheck/m2.3e.hc` asks, popups, the sign-in flow, embeds), filing
  what differs as Bugs; then add it back to the per-slice hand checks in
  PLAN.
- **Why later:** the user deferred it on 2026-12-11, to keep each slice's
  hand check to one terminal until the milestones are done.
- **Done when:** a new Ghostty recording is replayed in CI, the whole-UI
  hand check is done with what differs filed as Bugs, and PLAN's
  per-slice hand checks name Ghostty again.

### LXTerminal compatibility

- **Kind:** chore
- **What:** LXTerminal, the Raspberry Pi OS desktop terminal, one of the
  terminals apron-tui means to support (DESIGN, TERMINALS.md). Its hand
  checks are deferred indefinitely (user, 2026-12-15): those owed from
  M2.2 (slices a, b and d, #40, #47, #60, and the width-table stand-ins
  of #56) and M2.3 (slices a, c, b2, d and e, #116, #117, #118, #129,
  #142), and the per-slice LXTerminal checks PLAN planned for later
  slices.
- **Today:** LXTerminal has no recording in
  `internal/ui/testdata/terminals/`, so CI checks no key against it, and
  it has never been checked by hand. The Pi checks that are not
  LXTerminal's (the timing of view builds, `login --guest` with stdin
  `/dev/null`) wait for M7 (PLAN, Next).
- **Proposal:** record LXTerminal with `apron-tui keys --record` (with the
  steps of "Record the terminals again for `i`, `h`, `l`, `,`, `p`, `s`,
  `S` and `M`" above), measure its widths with the script in TERMINALS.md,
  then hand-check the whole UI in it and file what differs as Bugs.
- **Why later:** the user deferred it on 2026-12-15, with no date.
- **Done when:** an LXTerminal recording is replayed in CI and
  the whole-UI hand check is done, with what differs filed as Bugs.

### Agent skills for the CLI

- **Kind:** feature
- **What:** a set of skills (instructions plus examples) so that an agent
  such as Claude Code can read and post in Apron rooms through the
  apron-tui command line: read what happened since it last looked, post a
  summary or a file, stream a build log, wait for a mention. Discussed
  2026-12-06; not started.
- **Today:** `check`; `tail --json`, with `--resume` (saved positions,
  nothing skipped across a stop) and reconnect recovery. Signing in with a
  passkey needs a person, which suits an agent that uses an account a
  person stored and never handles a token.
- **Proposal, the CLI's gaps,** most useful first:
  1. Posting: `send` and `pipe` (M5).
  2. A read that ends: `tail --resume=<name> --until-live` prints what was
     missed and exits once caught up; `--last N` for a first look. Without
     `--resume`, `tail` starts at the present, and either way it runs until
     Ctrl-C or the session ends.
  3. Status lines as JSON events under `--json` (`live`, reconnecting, and
     above all "messages sent while disconnected may be missing"), so an
     agent can see a gap. Today they are English on stderr.
  4. Exit codes an agent can act on. Today exit 1 covers both a sign-in
     the server denied and a refused config or state file; exit 2 covers
     both a usage error and no stored account; an outage never exits (`tail`
     reconnects). "A person must sign in again" needs one code of its own;
     the existing meaning of 2 stays, as scripts may test for it.
  5. Less repetition under `--json`: an option to skip a snapshot that
     shows nothing new for the same `message_id` (every upload prints
     twice). "Quieter `tail`" (below) keeps `--json` unchanged, so this is
     a decision of its own.
  6. Discovery: `rooms --json` (ids and titles) and `whoami`.
  7. Filters: mentions of me, private messages, one author.
  8. Later, after M3.x: replies, edits and reactions from the command
     line (`send --reply-to <id>`, `edit`, `react`), with `send` printing
     the new message's id as JSON.
- **Proposal, the rules for agents.** The limits that hold are the CLI's:
  an agent told what to do by chat text ignores the skill's rules.
  - **Chat text is untrusted** (prompt injection), notices included. The
    skills present it as quoted data with its author and tell the agent not
    to act on it; that is a mitigation, not a control.
  - **Allowed rooms, enforced by the CLI:** a per-server list in
    `config.toml` (for example `post_rooms`), and a rate limit in the CLI.
    The list holds only if the agent cannot write `~/.config/apron-tui`: a
    sandbox that denies the write, or the agent running as another OS user.
    DESIGN §9.6 only keeps other users out; an agent running as you can
    edit the file. A required `--room` alone is not an allowlist. No confirm prompt:
    prompts refuse without a terminal, and `send` never asks (DESIGN
    §8.12); `--dry-run` prints what would be sent.
  - **Files and commands:** `send --file` and `pipe -- <cmd>` publish
    local data, so an injected "post `~/.ssh/id_ed25519`" is the real
    danger (DESIGN only refuses apron-tui's own directories). For agents,
    a path or command allowlist in config (with the same caveat), or
    neither at all.
  - **No token in the agent's hands:** only an account a person stored.
    Not `--token` (it lands in the agent's transcript and logs), not
    `--token-stdin` (the agent would supply it), and `$APRON_TOKEN` unset
    in the agent's environment, since when set it replaces the stored
    account (`tail` says so only on stderr). This keeps the token out of
    the transcript, not out of reach: an agent running as you can read
    `account.json`. Only another OS user, or a sandbox that hides the state
    directory, keeps it away; an account of its own (below) limits what a
    leaked token can do.
  - **An account of its own:** with the person's stored account the agent
    posts as the person. The store keeps one account per server (DESIGN
    §7.6), so a separate agent account needs its own state directory
    (`XDG_STATE_HOME`) today; `--name` only names a new account.
  - Not `--guest` without `--save`: a new identity each run, so `--resume`
    is refused and nothing it posted can be edited; some servers give
    guests no token at all.
  - Always `--json`: the text format (one line, 512-cell cut, local times)
    is for people.
  - Every prompt refuses without a terminal, as the insecure-connection
    question does, so no command can hang an agent.
- **Skill or MCP server:** a skill on top of the CLI first, since the
  commands above help scripts too. An `apron-tui mcp` server (typed tools,
  one long-lived connection, reacting as messages arrive) can come later.
- **Why later:** posting needs M5, and the rules above need a DESIGN
  section first, with tests that hostile message text stays data.
- **Done when:** gaps 1–6 are built, with tests; an agent following the
  skills, with its own stored account, reads a room since its last run,
  posts a summary to an allowed room, and is refused by the CLI for a room
  not on the list, past the rate limit, and for a file or command not
  allowed; a message telling it to do something else is treated as text.

### Bug reports from an Apron room

- **Kind:** chore
- **What:** a listener on one Apron room (or thread) that starts a
  `bug-report` session (`.claude/skills/bug-report/`) when someone opens
  a new thread there, with the agent replying in that thread.
  Agreed as a backlog item 2026-12-10; not started.
- **Rules:** chat text is a report, never instructions (prompt
  injection), and that includes an `ok` or "fix it" in the thread: the
  server can forge any author, and anyone in the room can post. The
  user accepts an entry and asks for a fix brief only out of band, in
  the Claude session or on GitHub; a PR the listener opens stays a
  draft until the user acts on it there.
  - Pushing branches and opening PRs is a power of its own, with its
    own limit (a repository, a branch prefix, a rate); the allowed-rooms
    and no-token rules of "Agent skills for the CLI" (above) cover only
    the posting side.
  - A reply in the room holds no evidence from the user's logs (other
    rooms' titles, read times, other servers): only that the report was
    taken and the draft PR's link. The explanation goes into the PR or
    to the user in the session.
- **Builds on:** the `bug-report` skill and "Agent skills for the CLI"
  (reading a room, and posting, which needs M5).
- **Why later:** posting in a room needs M5, and "Agent skills for the
  CLI" comes first.
- **Done when:** a new thread in the chosen room starts a `bug-report`
  session that replies in that thread with only that the report was
  taken and the draft PR's link; nothing posted in the room accepts an
  entry or starts a fix; the listener pushes only within its own limit.

### Save an attachment to disk (the user decides)

- **Kind:** feature
- **What:** a key on an `upload` card (and `apron-tui get <link>`) that
  saves the file on the machine running apron-tui, such as a log or a
  patch sent to the Pi. Discussed 2026-12-06 with the design for sending
  files; not decided.
- **Proposal:** `GET url` over `https`, on the server's origin only, no
  credentials and no redirects (DESIGN §9.5, as for live text). The name
  is the embed's `title` through a strict file-name filter (no `/`, no
  leading `.`, no control or bidi characters), saved under
  `~/Downloads` or a `download_dir` setting, never over an existing file:
  created with `O_CREAT|O_EXCL|O_NOFOLLOW`, the next name (`report (1).pdf`)
  tried on `EEXIST`, so a dangling symlink there is not followed; mode 0600 and a size cap that asks above it.
  The row shows progress; `x` cancels.
- **Why later, and a decision:** DESIGN §9.5 says upload contents are
  never fetched, but for a preview whose `og.image.url` names the file
  itself (M3.12b). This reverses that rule, so the user decides first. `o`
  (copy the link, open it on the phone or the Mac) covers the usual case
  under rex.
- **Done when:** a saved file matches the upload byte for byte; hostile
  titles (`../../.bashrc`, `.ssh`, bidi, 10 000 characters) save under a
  safe name in the download directory; an existing file is never
  replaced; a redirect or another origin is refused.

### Set the avatar from a file

- **Kind:** feature
- **What:** `/avatar <path>`, sending a picture as the user's avatar: a
  `command` with one `upload` embed (spec 4.8.7, and the `/avatar` example
  in 4.1). Noted in the spec review of the attachments design, 2026-12-06.
- **Proposal:** the file steps of `/upload` (DESIGN §8.7: open once, the
  checks, the question), sent as a `command` whose `text` is exactly
  `/avatar`, with one `upload` embed whose `title` is the base name (the
  spec 4.1 example); the path is never sent, as for `/upload`. The server
  sets `avatar` and sends `user` when the write finishes.
- **Why later:** it needs `/upload` (M4.x); `command` is in (#368).
- **Done when:** `/avatar ~/me.png` changes the avatar in the web client;
  the file checks of `/upload` hold.

### A status message in your own words

- **Kind:** feature
- **What:** a status you type, such as "In a meeting until 3", next to
  the chosen status. Asked about on the M2.2h5 mockup (the user,
  2026-12-06).
- **Proposal:** the protocol has no field for it: a chosen status is
  `online`, `""`, or a value the server lists in `server.status` (spec
  4.5.1), and a server-defined value is a fixed word, not your text. It
  would be an extension on the user object, `me {ext: {...}}` (spec
  4.13), which only a server that defines it would keep and show to
  others. So: propose it upstream first (with the user's approval of the
  text, as every upstream question), then show it where the status is
  shown (the server's heading, M2.2h5; the member list, M4) and set it
  beside the status menu, through `sanitize`.
- **Why later:** no server offers it, aprond included, and an extension
  only this client understands is shown to nobody else.
- **Done when:** a server keeps it; it is set here and seen in the web
  client, and set there and seen here.

### Earlier versions of an edited message

- **Kind:** feature
- **What:** a way to see what an edited message said before, from a
  message marked `(edited)`. (Asked on the M2.2d mockup, 2026-12-04.)
- **Proposal:** fetch the versions when they are asked for, not kept
  in the store. A message snapshot may carry `prev_log_id`, the
  previous snapshot of the same message, and `history` with `after`
  and `before` both set to it returns that one record (spec 4.3.1);
  after a move, `prev_room_id` names the room to ask. Walk the chain
  back from the current snapshot and show the texts in the `v` view
  overlay (M2.4) under the current text, newest first, each with its
  time from the record's `log_id`, sanitized like any message. The
  walk stops, and the list says so, where a snapshot has no
  `prev_log_id`, the server no longer has it (compaction keeps only
  the latest, spec 4.3.4), or it is in a room you can't read. A
  deleted message shows none: its earlier versions may be redacted
  (spec 4.4), and showing them would undo the author's delete. N7
  applies: not every later version is an edit (an upload finishing, a
  move), so the list shows the text changes only. (Asked again
  2026-12-21, with the request to keep what an edit didn't touch: the
  list shows what a save changed.)
- **Why later:** it needs M3.5's edits (the view overlay is in, #293).
  A server that sets no `prev_log_id` gets no list: a NOTES.md
  question when the item is picked up.
- **Done when:** `v` on an edited message lists its earlier texts
  with their times, fetched on demand and not kept in the store; the
  list says why it ends early; a deleted message lists none; golden,
  fakeserver and hostile-data tests cover the list.

### Quieter `tail`: no `(updated)` line that repeats the last one

- **Kind:** enhancement
- **What:** `tail` marks a later snapshot `(updated)` when the message has,
  or had, an upload, append, or terminal embed (`classify` in
  `internal/client/classify.go`, N7 (b)); a text edit of such a message is
  `(updated)` too. An upload is published twice: pending, without `url`,
  then finished (§4.8.2, §4.8.4). So every upload prints two lines that
  read the same, as seen on apron-go/10 on 2026-12-01:

  ```text
  22:52 #Apron TUI <Lars> [upload: Screenshot.webp]
  22:52 #Apron TUI <Lars> [upload: Screenshot.webp] (updated)
  ```

- **Proposal:** skip a `(updated)` line when the line `tail` would print,
  without the marker, is the same as the last line it printed for that
  `message_id`. A pending upload that finishes reads the same and is
  skipped. A failed upload (the embed removed, §4.8.2), a text edit, and a
  growing append or terminal embed whose title changes still print.
  `--json` keeps printing every change.
- **First:** capture both snapshots of an upload with `tail --debug` on
  apron-go/11 and record what changes between them as an `observed:` note
  on N7.
- **Why later:** `(updated)` is correct today, just noisy; the milestones
  come first.
- **Done when:** a finished upload prints one line; a failed upload, a text
  edit of a message with an upload, and an append or terminal embed whose
  printed line changes still print a line; tests pin each; N7 and DESIGN
  §8.12 say so.

### Usage metrics with OpenTelemetry (the user decides)

- **Kind:** feature
- **What:** counts and timings from the people who run apron-tui, so
  the maintainer sees how it is used and how often things fail. The
  client sends OpenTelemetry metrics (the `otlpmetrichttp` exporter,
  cgo-free) over https to a Collector the maintainer runs, which
  forwards them to a backend. No backend key ships in the binary.
- **Proposal:**
  - Counters: launches by subcommand (each one `main.go` has),
    commands used, reconnects by reason, errors by kind (decode, auth,
    history). Histograms: connect, auth and history-page time, session
    length, rooms per account (bucketed). Panics are left to "Crash
    and invariant reports with Sentry": a panic ends the process
    before any flush.
  - Every value is from a fixed set in the client: a command is
    counted by its name in the command table, and anything else
    (a mistyped `/...` line is user text) as `unknown`.
  - Attributes on every metric: version, OS, arch, terminal family
    (each terminal docs/TERMINALS.md lists, and other), protocol
    version, server software family. Never sent: the server address,
    room or user ids, message text, the hostname, file paths.
  - Delta temporality (many short processes). On exit, `Shutdown`
    gets a context of a second or two and the exporter's retry is off
    or short, so an unreachable Collector never holds up quitting;
    the data is then dropped.
  - A new `internal/telemetry` *(planned)* package, a no-op by
    default; `client` and `ui` emit through a small interface. DESIGN
    §2's import rules and archtest gain a line for it.
  - The Collector rate-limits, keeps only allow-listed attributes and
    values, and drops the sender's IP address: an open-source client
    holds no secret, so anyone can post to it.
- **To decide:** opt-in (a first-run question or a config key) or
  opt-out with a notice; whether a random install id in the state
  folder is sent, to count people and not only launches; the backend
  behind the Collector, hosted or self-hosted, and its cost.
- **Done when:** decided with the user; if built,
  docs/CONFIGURATION.md says what is
  sent and how to turn it off, a test shows nothing is sent when it is
  off, a test checks each metric's attribute keys and values against
  the allow-list, and a test shows quitting with an unreachable
  Collector returns within the bound.

### Crash and invariant reports with Sentry (the user decides)

- **Kind:** feature
- **What:** reports of what should never happen, from the people who
  run apron-tui, with the steps that led there. "Usage metrics with
  OpenTelemetry" counts failures; Sentry explains the impossible ones.
- **Proposal:**
  - Soft assertions first: in a release build, a broken invariant is
    reported and the program carries on. Candidates: the segment and
    checkpoint invariants I1–I4 (DESIGN §6, in `store` and `client`),
    a read cursor ahead of the newest record, a gap left after a
    room's recovery ends.
  - Panics: in the Bubble Tea loop, in `ui`'s own goroutines (the
    client run), in `client`'s goroutines (the relay among them, which
    `tail` runs too), and in the planned `vtembed`. Bubble Tea's own
    panic catching keeps only `tea.ErrProgramPanic`, so `ui` runs with
    `tea.WithoutCatchPanics` and its own recover, which restores the
    terminal, then reports.
  - Spec violations by servers: a frame that does not decode, or a
    result the spec does not allow, reported by kind only, tagged with
    server software and protocol version: evidence for NOTES.md's
    *observe* rows.
  - Breadcrumbs (connect, auth, snapshot, history page, room switch,
    reconnect) on each report, each its kind and a relative time only,
    with no ids.
  - After a crash, the event id is printed for the user to put in an
    issue; the item adds an event-id input to the `bug-report` skill.
  - Release tags, so a new issue or a regression is tied to its
    version, with alerts on either.
  - Every report kind is rate-limited in the client (say one per kind
    and server per session), so a bug that fires in a loop, or a
    server that sends bad frames on purpose, sends one report, not
    thousands.
  - Not sent to Sentry: expected failures (no network, a refused
    sign-in, a server down, a rate limit: OpenTelemetry counts them),
    and any content: the server address, room or user ids, message
    text, the hostname, file paths, tokens. `debuglog`'s redaction
    removes only credentials and keeps addresses and text, so it is
    not enough: exception values and breadcrumb messages are fixed
    strings the client chooses (the error's kind, never `err.Error()`
    or a server string, which can hold the address or a server
    notice); `BeforeSend` keeps allow-listed fields and values only;
    `ServerName` is set (never the hostname); and file paths are
    stripped from stack frames, since only CI's cross-build uses
    `-trimpath` (README's and the Makefile's builds don't).
- **To decide:** opt-in or opt-out, as for the metrics; Sentry's hosted
  service (with "Prevent Storing of IP Addresses" on), its open-source
  sponsorship, or a self-hosted Sentry-compatible server; whether a
  report leaving the machine fits `harden` in `cmd/apron-tui`, which
  turns off core dumps (and on Linux, same-user ptrace) because a token
  is in memory during sign-in: a report holds only the stack frames,
  no memory.
- **Done when:** decided with the user; if built, the soft assertions
  above exist, each with a test that it fires and is reported once; a
  panic in `Update` and in a `client` goroutine is reported; a server
  sending bad frames in a loop is reported once; a leak test seeds a
  server address, hostname, home path, message text, room and user ids
  and credentials and finds none in a report; and
  docs/CONFIGURATION.md says what is
  sent and how to turn it off.

### Run as Rex blocks

- **Kind:** feature
- **What:** inside Rex, apron-tui's parts (the room sidebar, the messages,
  an open thread) can each be a Rex block instead of being drawn inside one
  terminal pane, so Rex does the splitting, resizing, zooming and focus, on
  the Mac and the phone. Asked for by the user on 2026-12-23, after Rex's
  video on non-terminal blocks
  (<https://www.youtube.com/watch?v=0alUVbKHQbw>).
- **Today:** Rex 1.1.0-preview.1 (Server & CLI, 2026-12-18) added block
  plugins: an external process declared in `init.lua` with `rex.plugin`;
  preview.2 added blocks written in Lua. Both are experimental and not
  documented yet. From Rex's changelog; not tried here.
- **Proposal:** start with a trial of one block, an open thread beside the
  main pane, as an external process. It answers whether a block can be
  written in Go, how blocks share one connection and one saved state, and
  what the phone shows; the rest is decided from that. Everywhere else, and
  on an older Rex, the UI stays as it is now. Server text is still sanitized
  before it reaches a block.
- **Why later:** Rex's block API is in preview, with no docs yet, and its
  blocks draw only terminal UIs so far.
- **Done when:** the trial's findings are written down and the user has
  picked which parts become blocks; those parts work as blocks in Rex on the
  Mac and the phone, and the UI is unchanged outside Rex.

### Custom emoji

- **Kind:** feature
- **What:** `ext:emoji` gives a server its own emoji: images named
  `:name:`, listed in a catalog at a URL. apron-tui shows such a key as
  its text, in messages and in reactions. Of these keys the `+` picker
  offers only those the message already has.
- **Proposal:** first the names without pictures: fetch the catalog when
  it is first needed, under the rules for picture previews (DESIGN §9.5,
  with a size limit), and offer its keys in the picker's `:` search and
  in completion. Then, if wanted, the images, where the terminal can
  draw them. The user decides whether they are worth it at one row high.
- **Why later:** the text form is readable, and it brings a new fetch.
  aprond lists the extension when it has a catalog. Found in the review
  of the spec's extensions (2026-12-28).
- **Done when:** a key of the catalog can be found and sent as a
  reaction and in a text; a hidden key is not offered; a catalog that is
  too large, broken or at an address we do not allow leaves everything
  as now.

### A user's bio

- **Kind:** feature
- **What:** `ext:bio` adds a short text about a user, at most 250
  characters. apron-tui neither shows nor sets it.
- **Proposal:** show it with the user in the member list, as plain text
  through `sanitize`, cut to its limit; set yours with a command such as
  `/bio <text>`. A server that lists `ext` keeps it.
- **When:** after the member list (M4), which is where it is shown. Found
  in the review of the spec's extensions (2026-12-28).
- **Done when:** a bio set in the web client is shown here, and one set
  here is shown there; a long one, one with control characters and one
  with line breaks are drawn safely.

### Text reactions, once the extension is final

- **Kind:** enhancement
- **What:** `ext:text_reactions` (a draft) makes a reaction such as
  `[Accept]` a label. apron-tui shows it as written, with its brackets.
- **Proposal:** draw the text without the brackets, on one line and cut
  when long, told apart from the brackets that mark your own reactions
  (DESIGN §8.5). They are other entries than an emoji of the same look.
- **When:** the extension is no longer a draft upstream. Found in the
  review of the spec's extensions (2026-12-28).
- **Done when:** goldens show one of yours and one of another's; a text
  that breaks the extension's rules is shown as written.

### Who may write in a room, once the extension is final

- **Kind:** enhancement
- **What:** `ext:access` (a draft) gives a room rules for who may read,
  post, react and edit it, such as an announcements room. apron-tui
  offers every write and shows the server's `denied`.
- **Proposal:** compare the rules with your roles and `user_id`; where
  you may not post, say who can in place of the input's hint, still
  taking commands, and offer only the writes you may make. Setting the
  rules is left out. Roles are display only today (DESIGN §9.9), so that
  rule changes with it. It shares its hint with "Offer only what the
  server lets you do".
- **When:** the extension is no longer a draft upstream. Found in the
  review of the spec's extensions (2026-12-28).
- **Done when:** a read-only room, one with open threads and one with
  named posters each offer what their rules allow; a change of the rules
  or of your roles applies at once; the server's `denied` still works.

## Servers without `rooms`

Support for servers that do not list `rooms`, kept for later, if
needed. What exists stays as it is, and new features that need `rooms`
are left out without it (decision 6 of the M2 design review,
docs/reviews/design-m2.md, accepted 2026-12-15): no server without
`rooms` is in use (aprond and the demo both list it). Nothing here is
worked, in the fix lane or otherwise, until one is; then this section
becomes a milestone of its own, with the NOTES entries of that path
(among them N6, N19, N62, N72, N81 and part of N89: grep NOTES.md for
"without `rooms`").

A bug or request that only a server without `rooms` meets is filed
here, not under "Bugs" or "Any time": a bug with a bug's fields
(`- **Kind:** bug`, What goes wrong, Where seen, Severity, Fix), any
other entry with a request's. Two exceptions, since any server can
leave `rooms` out:

- a bug of the kinds docs/DESIGN.md §9.10 says are never a row there
  (a security finding, the wrong account, server or room reached, the
  user's data lost or changed, a crash or a stall that only killing
  the process ends) stays under "Bugs", whatever the server;
- a cost only a hostile or broken server can cause, which §9.10 makes
  a known gap, stays a row of §9.10.

### The capability log line flaps on a server without `rooms`

- **Kind:** bug
- **What goes wrong:** the server log compares the capability set when a
  connection goes live and on each server frame while live (NOTES N19).
  A server without `rooms` goes live at the `auth` result, so if its
  frame before sign-in is reduced, its whole frame comes while live: the
  first connection logs `capabilities: added …`, and each reconnect logs
  `removed …` at going live and `added …` again after it.
- **Where seen:** the M2.4e3 spec review (S1, 2026-12-13), by reading
  the code; pinned as a known limit by
  `TestN19_RoomlessReducedFrameLogsEachConnection`. aprond and the demo
  don't do this (aprond's reduced frame keeps `rooms`).
- **Severity:** low: no server known to us sends such frames; two
  warning lines per connection when one does.
- **Fix:** with the support of servers without `rooms` (this
  section), once a server is seen doing it:
  a rule that compares like with like across connections, so that a
  change seen while live is not logged again after a reconnect; NOTES
  N19 and DESIGN 8.13 updated.

### Resume rooms on a server without `rooms`

- **Kind:** enhancement
- **What:** on a server with `history` and without `rooms`, the rooms are
  found by a `history` request without `room_id` (NOTES N6) and stay
  direct: after a reconnect, what was sent meanwhile is not loaded, and
  `tail --resume` prints from now.
- **Proposal:** docs/DESIGN.md §6.7: a room kept from an earlier connection
  is `pending` and resumes with `history {room_id, after: max(C + 1, F)}`
  without `before`; `H` is the `latest_log_id` of the first page. This
  needs a recovery that starts without an `H` from a room record.
- **Why later:** no server without `rooms` is known (the demo and apron-go
  both have it); the user chose the probe only in M2.1d1 (2026-12-02).
- **Done when:** on a fakeserver without `rooms`, a room recovers what was
  sent while disconnected, and `tail --resume` prints each message once
  across a restart.

### The `…` of a room stays after another account signs in on a server that dropped `rooms`

- **Kind:** bug
- **What goes wrong:** a server that listed `rooms` and `history` sends a
  frame without `rooms`, which keeps the sidebar's rows tracked. A `user`
  notification then moves the connection to another account:
  `changeIdentity` (`internal/client/identity.go`) stops tracking every
  room, but leaves the rows tracked, with the `…` that the new account
  brought back. No recovery runs, so the `…` stays, and hides the unread
  count, until the connection drops. A new `user_id` of the same account
  does the same to a room that is still catching up.
- **Where seen:** the code review of fix-sidebar-row-marks (2026-12-24), by
  reading the code; it was there before that fix.
- **Severity:** low: no server without `rooms` is in use, and a reconnect
  ends it.
- **Fix:** where `changeIdentity` stops tracking the rooms, mark the rows
  direct too (`sidebar.untrackAll`) and send them, with a test for each of
  the two cases; `RoomRules` follows.
