# A status message in your own words

- **Kind:** feature
- **What:** a status you type, such as "In a meeting until 3", next to
  the chosen status. Asked about on the M2.2h5 mockup (the user,
  2026-12-06).
- **Proposal:** the protocol has no field for it: a chosen status is
  `online`, `""`, or a value the server lists in `server.status` (spec
  4.5.1), and a server-defined value is a fixed word, not your text. It
  would be an extension on the user object, `me {ext: {...}}` (spec
  4.13), which only a server that defines it would keep and show to
  others. So: propose it upstream first (with the user's approval of the
  text, as every upstream question), then show it where the status is
  shown (the server's heading, M2.2h5; the member list, M4) and set it
  beside the status menu, through `sanitize`.
- **Why later:** no server offers it, aprond included, and an extension
  only this client understands is shown to nobody else.
- **Done when:** a server keeps it; it is set here and seen in the web
  client, and set there and seen here.
