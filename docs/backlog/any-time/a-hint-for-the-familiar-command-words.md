# A hint for the familiar command words

- **Kind:** enhancement
- **What:** when a typed command is another client's word for one of
  ours, or the one-word-per-object form the M3.2 mockup set beside it
  (`/part` for `/leave`, `/room create` for `/create`), say which word
  works here instead of sending it to the server as a command that may
  not exist.
- **Why later:** the names chosen for M3.2 (DESIGN §8.15, the familiar
  chat words) are expected to change as the user learns more; a hint
  list made now would change with them. N116's namespace rule decides
  which words could be caught without hiding a server's own command.
- **Proposal:** a short table of other words beside the command table,
  checked only when the server lists no command of that name.
- **Done when:** each listed word gives a one-line hint naming the
  command, the draft kept; a server command of that name still runs;
  tests for both.
