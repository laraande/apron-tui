# Nits: chore/worktree-script

- 1 fixed [user-doc-keeps-claim-change]: bug-report said make worktree makes ../apron-tui-<slug> for docs/backlog-<slug>
- 2 fixed [step-fails-after-side-effect]: a cleanup that failed after an error left the worktree or branch and said nothing
- 3 fixed [create-checks-local-name-only]: add made a new branch over one that existed only on origin
- 4 fixed [recipe-reads-shell-environment]: make worktree took DIR from an export in the shell
- 5 fixed [doc-comment-updated-behavior-change]: fix_lane.submodules() still said it was for scratch checkouts only
