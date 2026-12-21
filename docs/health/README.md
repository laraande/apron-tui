# Repo health

How big the code is, where it repeats itself, and where it is hard to
follow, so that a refactor is chosen on purpose instead of drifting in.

The numbers are measured on main every night and at each publish of the
site, and shown on the site's health page (`health.html`) with a trend over
the last 30 measured days; each review gets a page of its own there.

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

Any other file is not counted: `go.mod`, `go.sum`, `LICENSE`, dotfiles,
and the scripts and scenarios outside `.github/` and `docs/mockups/`
(the Python, shell and JavaScript under `.claude/`, the `handcheck/*.hc`
scenarios, `handcheck.conf`, the Makefile).

**Also measured, on production Go files only:**

- tests per production line, per package (unit tests ÷ production, in the
  same folder);
- clone groups: `dupl -t 60` (a review may also look at `-t 100` by hand);
- the number of functions and their average cyclomatic complexity:
  `gocyclo -avg`;
- functions over cognitive complexity 40: `gocognit -over 40`;
- the biggest files, in raw lines.

The tool versions are pinned:

- `github.com/mibk/dupl@v1.0.0`
- `github.com/fzipp/gocyclo/cmd/gocyclo@v0.6.0`
- `github.com/uudashr/gocognit/cmd/gocognit@v1.2.0`

With these rules and versions the numbers come out the same on every run.
`tools/repo-health` implements these rules, and
`.github/scripts/health-measure.sh <out.json>` runs it with the pinned
tools on an export of a commit, the same on a laptop as in the nightly
job. A change to the rules changes the tool in the same pull request.

## The format of a review

The site draws a review from its markdown, so a review keeps this
shape. `TestRealReviews` (`tools/pages-index`) checks part of it on the
files here: the name, the `# ` title and nothing but a list before
the first `## `, only `## ` and `### ` headings after it and `### `
only under `## Recommendations`, each table's separator and row
widths, at least one recommendation, each a list of `**Field:**`
items with a `**Decision:**` that starts with `open`, `accepted` or
`ignored`, and the recommendations numbered 1 to n. It does not check
what the list about the review holds, the `## Docs` section or the
text after a decision word; a reviewer does.

- `# <title>`, then a list about the review (`- **Commit:** …`);
- `## ` sections of paragraphs, `- ` lists (an indented line continues an
  item) and tables; `**bold**`, `` `code` `` and links in the text;
- a `## Recommendations` section of `### <n>. <title>` entries, each a list
  of `- **Field:** text` items, one of them
  `- **Decision:** open`, `accepted, <where it went>` or
  `ignored: <reason>`.
- a `## Docs` section: the docs pass's findings (below), a `- ` item
  each with no `###` sub-headings (the site takes `###` only under
  `## Recommendations`), or "None found." (the reviews before the docs
  pass, 2026-12-11, have none).

A file that breaks the shape is left off the site with a warning.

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
   recommendations, each with what, why, risk, when and `Decision: open`;
5. runs the docs pass (below) and writes its findings in the file's
   `## Docs` section.

Its claims are checked against the code before the file goes into a pull
request. The recommendations are a reviewer's judgment and will vary a
little between runs; the numbers won't.

## The docs pass

The docs drift from the code, the tooling and the decisions, and each
review looks for it once, the way a backlog refinement would. It reads
the living docs (every tracked `.md` file except the records:
HISTORY.md, docs/journal, docs/chain, docs/review/nits and patterns,
docs/briefs, docs/reviews, the dated reviews here, docs/mockups) for
three kinds of drift:

1. **Stale entries:** each docs/BACKLOG.md entry and docs/PLAN.md row
   against the decisions made since (merged pull requests, NOTES.md,
   the entry's own "(the user decides)"): done, decided but still
   waiting, or still open.
2. **Restated rules:** each rule a guide restates (CONTRIBUTING.md,
   MAINTAINING.md, docs/PROCESS.md, README.md) against its home
   (CLAUDE.md, a skill, docs/review/STANDARDS.md, the BACKLOG intro):
   the same, or drifted.
3. **Claims about tooling:** each thing a doc says a script, hook or CI
   job does, against its code.

A missing path in backticks under a top-level folder
(`internal/store`) is not a finding here: archtest's `TestDocPathsExist`
fails on it in every pull request (a path still to be made is marked
*(planned)* after its closing backtick). The test skips a path written
without backticks (docs/PROCESS.md, Safety), a top-level file
(`NOTES.md`), a path inside a span with a space or a pattern in it (a
command, `<row-id>`), and one in a code block (its doc comment gives
the full list); a missing one of those is a finding.

Each finding gives the doc and line, what drifted, and the fix it
suggests; where a restated rule drifted, the fix is usually a pointer
to its home instead of the copy. The pass changes nothing: you decide
each finding, and the fixes go in one docs pull request.
