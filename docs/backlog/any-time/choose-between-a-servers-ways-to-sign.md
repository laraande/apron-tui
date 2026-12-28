# Choose between a server's ways to sign in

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
