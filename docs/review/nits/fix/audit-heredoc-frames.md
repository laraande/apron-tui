# Nits: fix/audit-heredoc-frames

- 1 fixed [exception-not-named-with-rule]: `_strip_heredocs`'s list of forms not read as the shells read them lacked the three bash 3.2 scan gaps
- 2 fixed [user-doc-keeps-claim-change]: the gates' heredoc BACKLOG entry still said bash 3.2 ends a body only at `EOF)`
- 3 fixed [exception-not-named-with-rule]: re-check: the docstring's list still lacked the main scan's `;#` comment and `"$((` forms
- 4 fixed [doc-generalizes-over-list-some]: re-check: the new BACKLOG entry's lead (bash 3.2, a heredoc, closes earlier) didn't fit its `"$((` item
