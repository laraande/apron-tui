# Text reactions, once the extension is final

- **Kind:** enhancement
- **What:** `ext:text_reactions` (a draft) makes a reaction such as
  `[Accept]` a label. apron-tui shows it as written, with its brackets.
- **Proposal:** draw the text without the brackets, on one line and cut
  when long, told apart from the brackets that mark your own reactions
  (DESIGN §8.5). They are other entries than an emoji of the same look.
- **When:** the extension is no longer a draft upstream. Found in the
  review of the spec's extensions (2026-12-28).
- **Done when:** goldens show one of yours and one of another's; a text
  that breaks the extension's rules is shown as written.
