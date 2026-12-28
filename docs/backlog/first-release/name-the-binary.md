# Name the binary (the user decides)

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
