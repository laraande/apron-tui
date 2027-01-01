# tools

Repo tooling: programs that help build, check or publish this project but
are not part of apron-tui.

- `pages-index`: the front pages of the GitHub Pages site (run by
  `.github/workflows/pages.yml`): the project journal, from GitHub's pull
  requests and workflow runs and the notes in `docs/journal` (the front
  page links the site's reports first, then has the two lanes of
  `docs/PLAN.md` side by side, with what each builds now and next, today, a line for each
  of the last days that opens, and a line a month for the older ones; a
  page a month under `journal/` keeps every day in full); the plan,
  from `docs/PLAN.md` (what is in progress, next and done, a line an
  increment that opens); the tech tree (`tech-tree/`), the same plan as a
  map of what a user can do and what each part needs: its states, slices
  and pull requests come from `docs/PLAN.md`, and what the plan lacks (a
  short name, the benefit, the icon, the lane, the prerequisites) from
  `techtree.json`, whose tests fail when an increment or slice has no
  node there; the backlog (`backlog.html`): what `docs/BACKLOG.md`
  and `docs/backlog/` hold by section and kind, what waits on a decision, the
  counts of `docs/TOOLING.md`, and the trend, from the counts the tool keeps
  each day on the site under `data/backlog/` (11 to 23 December 2026 are in
  `backlog-history.json`); the list of every mockup in `docs/mockups`; and on
  `main`, the repo's health page (`health.html`, from the numbers
  `repo-health` measures each day, kept on the site under `data/health/`) with
  a page for each review in `docs/health`, and the tooling ROI page
  (`roi.html`, from the days' numbers `roi` measures, kept on the site under
  `data/roi/`). Each page but the site's own front page (a preview's has one)
  has a breadcrumb trail, and the site's copy of each mockup gets one as a bar
  after `<body>`; the files in `docs/mockups` are left as they are.

- `handcheck`: plays a hand-check scenario (`handcheck/README.md`): it
  builds the client and a pinned server, starts the server empty, sets up
  accounts, rooms and messages, runs the client in rex panes, and checks
  what they show; `try` leaves the client running, set up, for a person
  to use. The project file `handcheck/handcheck.conf` holds what
  is specific to apron-tui and aprond.

- `roi`: measures, day by day, what the work cost and delivered (merged
  pull requests and changed lines by kind, Claude Code sessions' cost
  units and prompts by kind, chain run outcomes) and writes each day's
  numbers as JSON, with no text from its inputs, for the tooling ROI
  page. Its inputs, the session transcripts and the chain's retros, are
  only on the maintainer's machine: `make roi` runs it there, with the
  repository's paths and title rules in `.github/roi-kinds.json`, and
  `.github/scripts/roi-push.sh` puts the days on the site.

- `repo-health`: measures a checkout the way `docs/health/README.md`
  says (lines by type, tests per line, clones and complexity) and writes
  one day's numbers as JSON, for the health page
  (`.github/scripts/health-measure.sh` runs it).

A tool may move to a module of its own and serve other projects, so:

- it imports only the standard library, in its code and in its tests;
- nothing outside `tools/` imports it, and it imports nothing from this
  module;
- anything specific to apron-tui (the repository name, file paths) is
  meant to be a flag or an input file, not a constant (an aim: the
  breadcrumbs of `tools/handcheck` and `tools/pages-index` still
  hard-code the name, docs/TOOLING.md "`apron-tui` hard-coded in
  `tools/`").

`internal/archtest` (`TestToolsStandalone`) enforces the first two rules;
see also `docs/DESIGN.md` §2.
