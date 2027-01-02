# A name or title can hold characters that some fonts draw as nothing

- **Kind:** bug
- **What goes wrong:** names and titles are shown without invisible characters
  and with one blank at most between words, but a few characters that are
  symbols to Unicode and may be drawn empty stay: U+1D159 (a null notehead)
  and U+13441 and U+13442 (Egyptian blanks). `Bank`, a blank, U+1D159, a blank
  and `bank.example` may then show a wide gap, which on the card of an embed
  stands before the host.
- **Where seen:** the re-check of M4.6a (#842), 2027-01-02, by reading; on
  `main` before it, for every name and title. How a terminal draws them is not
  checked. Not seen in use.
- **Severity:** low: it takes a title made for it, and on a card the title is
  bold and the host is not. Filed by the user's choice, 2027-01-02.
- **Fix:** look at the three in the terminals of `docs/TERMINALS.md` first. If
  one draws them empty, `sanitize.Ident` takes them as the blank it takes
  U+2800 for (`blankRune`, `internal/sanitize/sanitize.go`), and so does the
  key that compares names (`key.go`), with their tests. Look for others of the
  kind. Route: `fix-brief`.
