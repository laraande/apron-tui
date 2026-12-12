# tools

Repo tooling: programs that help build, check or publish this project but
are not part of apron-tui.

- `pages-index`: the front pages of the GitHub Pages site (run by
  `.github/workflows/pages.yml`): the project journal, from GitHub's pull
  requests and workflow runs and the notes in `docs/journal` (the front
  page has the last week in full, and a page a month under `journal/`
  keeps every day in full); the plan,
  from `docs/PLAN.md`; the list of every mockup in `docs/mockups`; and
  on `main`, the repo's health page (`health.html`, from the numbers
  `repo-health` measures each day, kept on the site under
  `data/health/`) with a page for each review in `docs/health`.
  Each page has a breadcrumb trail, and the site's copy of each mockup
  gets one as a bar after `<body>`; the files in `docs/mockups` are left
  as they are.

- `handcheck`: plays a hand-check scenario (`handcheck/README.md`): it
  builds the client and a pinned server, starts the server empty, sets up
  accounts, rooms and messages, runs the client in rex panes, and checks
  what they show. The project file `handcheck/handcheck.conf` holds what
  is specific to apron-tui and aprond.

- `repo-health`: measures a checkout the way `docs/health/README.md`
  says (lines by type, tests per line, clones and complexity) and writes
  one day's numbers as JSON, for the health page
  (`.github/scripts/health-measure.sh` runs it).

A tool may move to a module of its own and serve other projects, so:

- it imports only the standard library, in its code and in its tests;
- nothing outside `tools/` imports it, and it imports nothing from this
  module;
- anything specific to apron-tui (the repository name, file paths) is a
  flag or an input file, not a constant.

`internal/archtest` (`TestToolsStandalone`) enforces the first two rules;
see also `docs/DESIGN.md` §2.
