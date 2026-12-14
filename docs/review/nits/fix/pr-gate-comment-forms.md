# Nits: fix/pr-gate-comment-forms

- 1 fixed [pointer-record-lacks-case]: glued_hash's docstring sent the case-pattern ) to a BACKLOG entry that described only the heredoc form
- 2 fixed [case-fix-newly-reaches-test]: no test of a group inside arithmetic, or of a $(( closed by a lone )
- 3 fixed [regression-test-comment-names-case]: the hook test said each case runs gh in both shells and was missed on main; $(( (1)#2 )) runs it in neither and was refused, and $((#x)) runs it in zsh only
- 4 fixed [regression-test-comment-names-case]: (( ##a )) was marked zsh-only, though bash 3.2 runs the gh after it too
- 5 fixed [fix-covers-some-sibling-forms]: the narrowed refusal of a ' in "${...}" left out a ${...} in arithmetic, where bash and zsh also part
- 6 dropped [broad-guard-refuses-harmless-call]: x=$((echo 'hi') | wc -l) is refused as unparsed, since the ' comes before the lone ) that makes the $(( a $(
- 7 dropped [reflowed-paragraph-left-over-long]: a short line left mid-paragraph in the new BACKLOG entry on lines read on their own
