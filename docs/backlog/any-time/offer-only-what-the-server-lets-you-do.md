# Offer only what the server lets you do

- **Kind:** enhancement
- **What:** `ext:permissions` says in `you` whether you may write, add
  members, and move or delete others' messages. apron-tui does not read
  it: a guest who may only read is offered the input and learns of it
  from an error, and a moderator cannot delete another's message (`d`
  is for your own; N175). The menu's move is offered on anyone's message
  already.
- **Proposal:** where the server lists the extension: with `write:
  false` say so in place of the input's hint, still taking commands, and
  offer no reaction, join, leave or room change either (the `write` row
  of `ext:limits`); without `add_members` offer to add users only to the
  private rooms you are in;
  offer `d` on others' messages with `delete_any`, asking first and
  naming the author; offer the move on others' only with `move_any`. Without
  the extension nothing changes.
- **Why later:** found in the review of the spec's extensions
  (2026-12-28); the server's `denied` already refuses what is not
  allowed. No server we use is known to list it.
- **Done when:** tests show each permission on, off and absent, and a
  change of it while signed in; N175 and docs/GUIDE.md say the new rule.
