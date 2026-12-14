# A doc or comment states how a shell reads a form without running it in that shell (zsh "reads `$$'` as `$` and a `$'...'` quote", where zsh 5.9 reads the pid)

- Prevented by: a hooktest case that runs the form in bash and zsh when the doc names their reading
- Status: adopted 2026-12-14: STANDARDS.md (Scripts and hooks)
