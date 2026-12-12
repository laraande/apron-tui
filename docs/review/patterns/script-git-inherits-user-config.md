# A script's git inherits user config that reaches outside its scratch (rebase.updateRefs moving other branches)

- T-number: T26
- Prevented by: a script rule: pass `-c <setting>=false` for each git setting that can move refs or run programs, in every rebase it runs, real or rehearsed
- Status: open
- Seen before the move: #175, #186
