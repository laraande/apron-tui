# Nits: fix/audit-backslash-newline

- 1 fixed [case-fix-newly-reaches-test]: the joiner's test left out a heredoc opening line that ends in a backslash, a continuation in a $(...) body, and a backslash at the end of input
- 2 fixed [doc-generalizes-over-list-some]: segments() said every other newline ends a command, and _join_lines() that a backslash continues nothing in comments and heredoc bodies, which the join's order made untrue
- 3 fixed [case-fix-newly-reaches-test]: no test cut a heredoc operator after a long prefix, a "EOF" body that joins nothing, or an unquoted <<- body that joins
- 4 fixed [regression-test-comment-names-case]: the long-input test's comment said under a second while it asserted under 5 s
- 5 dropped [test-asserts-wall-clock]: the long-input test asserts 5 s on 20000 lines; it takes 0.4 s, and the quadratic scan it guards against took minutes
- 6 fixed [doc-generalizes-over-list-some]: the join's comment said one scan in all, while each join still copies the line (1.8 s at 100000 lines)
- 7 dropped [hostile-input-superlinear-cost]: `cat <<` and thousands of continued blank lines rescan up to 4096 characters per join (1.8 s per 4000 lines); the audit still finishes
