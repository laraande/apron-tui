# Nits: chore/preflight-approved-args

- 1 fixed [two-parts-compute-same-path]: approve.py and slice-build.js each compute canonical(), and check compared with == (true equal to 1)
- 2 fixed [copied-code-drops-fix]: approve-gate.sh copied push-gate.sh's read loop without its cat branch
- 3 fixed [refusal-path-untested]: no test for a failing or missing approve-gate.py, zsh -c and dash -c, check with no out directory
- 4 fixed [user-doc-simpler-than-rule]: CHAIN.md said the hook refuses any write to the approved file, and a changed command can't pass
- 5 fixed [recovery-step-taken-condition-broader]: the rerun's glob matched any out directory under the prefix
- 6 fixed [confirmation-shows-after-acting]: pending printed no sha256 to compare before make approve
- 7 fixed [step-fails-after-side-effect]: the approval was taken before the preflight's other checks, so any stop used it up
- 8 fixed [guide-states-planned-behavior-current]: CHAIN.md's stage 3 needs no approval, which the new check refuses
- 9 fixed [audit-check-misreads-shell-builtin]: the gate refused echo make approve and git commit -m approve
- 10 fixed [check-runs-before-parts-written]: CHAIN.md said any earlier stop keeps the approval, but the workflow's stops on the printed lines come after it
- 11 dropped [refusal-path-untested]: no workflow case pins a rerun without --again when the first run printed no OUT
- 12 dropped [broad-guard-refuses-harmless-call]: a shell reading stdin anywhere refuses the whole call when another part mentions make approve
