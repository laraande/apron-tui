# An invite link in `/add-server`

- **Kind:** enhancement
- **What:** `/add-server` refuses a pasted invite link
  (`https://link.apron.chat/#server=…&token=…`, `apron:?server=…`) as
  "not an address". The web client takes one, and asks before it signs
  in. The links view (`o`) only copies a link with a token (slice
  M3.10a3), so today the server's address has to be picked out of it by
  hand, and the invite itself can't be used. Left by #149's reviews;
  its own entry since M3.10a3 (the user, 2026-12-23).
- **Proposal:** `/add-server` reads the link's first `server` as the
  address, and its `token` as an invite or a sign-in token (spec A.4,
  4.11.2, B.3), after a new question that names the server, for `wss://`
  too (NOTES N116; today only `ws://` to another machine asks). The token
  is never shown, logged or kept in the input history.
- **Why later:** it changes the sign-in, not the links view; it waits to
  be picked.
- **Done when:** a pasted invite link asks, then signs in on a yes and
  does nothing on a no; one with no `token` asks too, then acts as its
  address; one
  whose `server` is no address is refused with the reason; a test checks
  that the token is in no log, notice or history; docs/COMMANDS.md says
  so.
