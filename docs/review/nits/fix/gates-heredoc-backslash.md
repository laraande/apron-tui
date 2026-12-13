# Nits: fix/gates-heredoc-backslash

- 1 fixed [doc-says-new-behavior-works]: strip_heredocs said it joins "as sh does" while its <<- reading followed zsh; push-gate's comment left out the '...' exception
- 2 dropped [case-fix-newly-reaches-test]: pr-gate now refuses (as unparsed) a `gh pr create --draft` whose '...' body has a backslash at a line's end, untested
