# `make handcheck` finds no server from a worktree inside the main checkout

`make worktree`, run in a worktree the desktop app made, puts the new one
beside it, so inside the main checkout's folder. `server-repo` in
`handcheck.conf` is relative (to a folder beside the repository), so
there `make handcheck` stops with `... has no commit ... (fetch it there
first)`, though the folder it names does not exist. Evidence: #843, got
round with a copy of the config that had the full path (1 hit). Fix:
`worktree.py` places a new worktree beside the main checkout, whichever
one it runs in; and the runner says so when the server's folder is
missing. Size S.
