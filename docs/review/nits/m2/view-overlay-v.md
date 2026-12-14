# Nits: m2/view-overlay-v

- 1 fixed [inserted-element-changes-mark-attachment]: a combining mark right after a placeholder attached to its `⟩` (slice-build, C7)
- 2 fixed [two-passes-read-markup-differently]: the view and the pane's body chose markdown or plain text differently (slice-build, C8)
- 3 fixed [shown-variant-misses-sibling-path]: a trailing joiner in a code fence info string was neither dropped nor shown in the view
- 4 fixed [doc-comment-updated-behavior-change]: "every URL is drawn as sanitize.URL gives it" in render's comments, untrue in the view
- 5 fixed [exception-not-named-with-rule]: DESIGN's Esc rule "every overlay shows its exit key in its frame" without the frameless view
- 6 fixed [exception-not-named-with-rule]: README's placeholders sentence without its exceptions (names, the reply quote, embed labels)
- 7 fixed [exception-not-named-with-rule]: DESIGN's View row "nothing opens over it" without the questions that can
