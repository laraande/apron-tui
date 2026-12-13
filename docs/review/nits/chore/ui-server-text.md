# Nits: chore/ui-server-text

- 1 fixed [exception-not-named-with-rule]: servertext.go's header said one cut "wherever it is shown", leaving out a server's error with no request
- 2 fixed [doc-generalizes-over-list-some]: serverText's "200 characters, the last of them an ellipsis" held for `…` only; ASCII's `...` made 202
- 3 fixed [user-doc-keeps-claim-change]: DESIGN's history-row `<why>` didn't say the server's message is cut at 200
- 4 fixed [moved-code-keeps-bare-block]: fuzzServerText's body sat in a bare `{ }` block left from the fuzz closure
- 5 dropped [cut-text-meets-caller-punctuation]: with ASCII glyphs a cut error with no wait reads `xxx.... Nothing changed.`
