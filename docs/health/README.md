# Repo health

How big the code is, where it repeats itself, and where it is hard to
follow, so that a refactor is chosen on purpose instead of drifting in.

Proposed (docs/mockups/health.html, under review): the numbers will be
measured every night on main and shown on the site's health page with a
trend; until that is built, they are measured when a review is done.

- **A review** is done when you ask for one, and at least at each move
  between milestones (M2 → M3 and so on). It is one file here,
  `YYYY-MM-DD-<milestone>.md`, written through a pull request like a
  mockup.
- **A recommendation** is not backlog work. Each has a `Decision:` line:
  - `open`: not decided yet;
  - `accepted`: it becomes a docs/BACKLOG.md item or a row in
    docs/PLAN.md, linked here;
  - `ignored: <reason>`.

The next review carries over every open recommendation with its number,
updated, unless it is done or no longer applies; it says which it dropped
and why. Accepted and ignored ones are not repeated.

## The numbers

Measured on an export of main (`git archive`), `protocol/` left out.

**Lines.** A Go file counts its code lines: lines that are not blank and do
not start with `//` (block comments count as code). Any other file counts
its raw lines (`wc -l`). Each file gets exactly one type, the first rule
that matches:

1. **Test data:** a path with a `testdata/` folder in it, or a `.golden`
   file.
2. **Tooling Go:** `.go` files under `tools/`.
3. **Integration and conformance tests:** `.go` files with
   `//go:build integration` or `//go:build conformance`.
4. **Test infrastructure:** `.go` files under `internal/testutil/` and
   `internal/archtest/`.
5. **Unit tests:** other `_test.go` files.
6. **Production Go:** other `.go` files (`cmd/`, `internal/`).
7. **Website:** files under `docs/mockups/`, and `.tmpl` files.
8. **CI:** files under `.github/`.
9. **Docs:** other `.md` files.

Other files (`go.mod`, `go.sum`, `LICENSE`, dotfiles) are not counted.

**Also measured, on production Go files only:**

- tests per production line, per package (unit tests ÷ production, in the
  same folder);
- clone groups: `dupl -t 60` (and `-t 100`);
- the number of functions and their average cyclomatic complexity:
  `gocyclo -avg`;
- functions over cognitive complexity 40: `gocognit -over 40`;
- the biggest files, in raw lines.

The tool versions are pinned:

- `github.com/mibk/dupl@v1.0.0`
- `github.com/fzipp/gocyclo/cmd/gocyclo@v0.6.0`
- `github.com/uudashr/gocognit/cmd/gocognit@v1.2.0`

With these rules and versions the numbers come out the same on every run.
The nightly job, when built, will implement exactly these rules.

## Running a review

Ask Claude Code to "run the repo health review". It uses the
`repo-health` agent (`.claude/agents/repo-health.md`), which:

1. measures the numbers above on main, and the change since the newest
   dated review file here;
2. reads the code for what the tools miss: the same job written twice in
   different shapes, files and packages that are hard to follow, and
   whether each complex function is complex because the spec is or could be
   split up;
3. carries over the newest review's open recommendations, as above;
4. writes the next file here, with a verdict and at most 6 ranked
   recommendations, each with what, why, risk, when and `Decision: open`.

Its claims are checked against the code before the file goes into a pull
request. The recommendations are a reviewer's judgment and will vary a
little between runs; the numbers won't.
