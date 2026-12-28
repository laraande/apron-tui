# An edit keeps the characters it did not change

- **Kind:** enhancement
- **What:** `e` loads a message's text through `sanitize.Load`, which
  removes escape sequences, control and bidi characters and other
  hidden characters, and a changed save sends the whole input (spec
  4.4). So a save drops hidden characters the user never touched,
  with the `hidden characters removed` note (N177, #539). The user
  decided on 2026-12-21 that a client should not change a character
  the user did not edit: a tab or hidden character another client
  sent stays unless the user's edit removes it.
- **Proposal:** rebuild the save from the original text. At load,
  keep where each removed piece sat in the original. At save, compare
  the loaded draft with the edited one, character by character, and
  build the text to send from the original: unchanged stretches keep
  their original bytes, hidden pieces included; changed stretches take
  the user's text. A removed piece goes when the text on both sides of
  it was deleted, and stays otherwise. Only the load and the save
  change; the input still holds and draws only sanitized text, so
  nothing unsafe reaches the screen. The note then goes, or says the
  message holds hidden characters. First check what apron-web does on
  an edit (its textarea likely keeps them): N177 is revisited, and the
  answer follows the web client.
- **Why later:** #539 fixed what a user sees (tabs, the stray `␛` and
  `◌`); this keeps what they can't see, and has its own decision in
  NOTES.md.
- **Done when:** a changed save of a message with hidden characters
  sends them back where the user didn't edit, and leaves out the ones
  inside a deleted range; N177's answer and Tracker row are updated;
  a property test (an edit of an unchanged stretch keeps its original
  bytes) and a fuzz test of the rebuild pass.
