# tools

Repo tooling: programs that help build, check or publish this project but
are not part of apron-tui.

- `pages-index`: the index page of the GitHub Pages site, from
  `docs/PLAN.md` (run by `.github/workflows/pages.yml`).

A tool may move to a module of its own and serve other projects, so:

- it imports only the standard library, in its code and in its tests;
- nothing outside `tools/` imports it, and it imports nothing from this
  module;
- anything specific to apron-tui (the repository name, file paths) is a
  flag or an input file, not a constant.

`internal/archtest` (`TestToolsStandalone`) enforces the first two rules;
see also `docs/DESIGN.md` §2.
