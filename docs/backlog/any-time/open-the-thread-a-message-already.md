# Open the thread a message already has

- **Kind:** feature
- **What:** `t` on a message that a thread was already started from makes
  another thread; nothing opens the first one.
- **Why later:** nothing in the protocol names a message's thread (NOTES
  N12): it takes reading what the threads' first posts reply to.
- **Done when:** `t` on such a message opens its thread, or offers it,
  with a test.
