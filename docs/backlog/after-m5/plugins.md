# Plugins: programs of your own that apron-tui runs

- **Kind:** feature
- **What:** a way to give apron-tui a program of your own for a job it
  doesn't do itself, without a change to apron-tui.
- **Why later:** one use is known, which is too few to show what a plugin
  needs (the user, 2026-12-31). Each further use that comes up gets a line
  under "Uses so far".
- **Uses so far:**
  - Converting a file before it is sent. HEIC photos (M4.2b4) are
    converted by a tool the system already has, from a short list of names.
    A setting could name another: `heic = "my-converter {in} {out}"`.
- **To settle first:**
  - What a plugin may see. apron-tui holds sign-in tokens and messages: a
    plugin gets only what its job needs, and never a token.
  - Whether settings that name a command are enough, or plugins need a
    format of their own, which then has to stay stable between versions.
  - What a plugin's output may do: it is untrusted, as a server's text is,
    and is sanitized before it is shown.
  - Time and size limits, and what is said when a plugin fails.
- **Done when:** there are enough uses to choose between a setting for each
  job and a plugin format, the choice is in DESIGN, and one use works
  through it on Linux (WSL too) and macOS.
