# Nits: fix/audit-backslash-newline

- 1 fixed [case-fix-newly-reaches-test]: the joiner's test left out a heredoc opening line that ends in a backslash, a continuation in a $(...) body, and a backslash at the end of input
- 2 fixed [doc-generalizes-over-list-some]: segments() said every other newline ends a command, and _join_lines() that a backslash continues nothing in comments and heredoc bodies, which the join's order made untrue
