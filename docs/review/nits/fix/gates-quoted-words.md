# Nits: fix/gates-quoted-words

- 1 fixed [exception-not-named-with-rule]: push-gate's docstring list of commands it can't split left out a $'...' that decodes to a NUL or past Unicode
- 2 fixed [refusal-path-untested]: the gates' fallbacks for input that isn't JSON had no case with a quoted or escaped word
- 3 dropped [sentinel-equals-real-value]: in zsh's \C and \M, a real blank (\M- ) is taken for the NUL marker of the look; the look only gets wider
- 4 fixed [doc-states-shell-reading-untested]: ansi_c_unit said zsh's \C-X is the control character of X, while zsh keeps the meta bit (\C-\M-a is 0x81)
- 5 fixed [doc-generalizes-over-list-some]: ANSI_C_LETTERS' comment said one-letter escapes, while it also holds \, ', " and ?
