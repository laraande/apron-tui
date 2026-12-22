# Journal notes

The project journal is the front page of the Pages site
(https://laraande.github.io/apron-tui/). Most of it is generated from
GitHub: the pull requests opened and merged each day, which of them the
plan had, what their reviews found, and the CI runs. These notes add what
GitHub does not record: decisions made in conversation, hand checks, what
comes next.

Anyone on the project can add a note, through a pull request like any
other change. Its day's entry on the site has it (folded, under its
title), and the day's month page (`journal/2026-12.html`) keeps it once
the day leaves the front page.

## A note

One file per note: `docs/journal/YYYY-MM-DD-<slug>.md`, dated with the
day it belongs to (days run midnight to midnight, US Pacific time), the
slug in lower case, words joined by `-`.

```markdown
# A short title
by <your GitHub login>

Paragraphs. `code` and **bold** are drawn; other markdown shows as
written.

## Decisions
- Each item here is listed under the day's Decisions, not in the note.

## Next
- Any other "## " heading starts a section.
```

- The first line is the title; the `by` line is optional.
- Headings after the title are `## ` only.
- A list item may run on to indented lines below it.
- At most 16 KiB; a longer text belongs in `docs/`.

`go test ./tools/pages-index` checks every note here (`TestRealNotes`).

## What goes in a note

The site is public, like the repository. Write a note as you would a pull
request description: name people by their GitHub login only, and leave
out private details, such as the address of a server that is not the
project's own, or links to private documents or chat sessions.
