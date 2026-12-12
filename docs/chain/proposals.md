# Chain proposals

| # | Proposal | Where | Runs | Count | Status |
|---|---|---|---|---|---|
| R1 | The audit knows the trial-era check runner prompt as a runner | `.claude/chain/runlog.py`, `audit_run.py` | wf_6b4f9bdf-60e | 1 | applied #140 |
| R2 | run_data reports a resumed run (resume point, discarded agents) | `.claude/chain/run_data.py` | wf_6b4f9bdf-60e | 1 | applied #140 |
| R3 | chain-retro's trial 1c baseline is 7 agents, 5 runners | `.claude/skills/chain-retro/SKILL.md` | wf_6b4f9bdf-60e | 1 | applied #140 |
| R4 | Fixer prompt gives the submodule step for a scratch worktree | `.claude/workflows/slice-build.js` fixer | wf_6b4f9bdf-60e | 1 | applied #140 |
| R5 | Fixer prompt names the backup place, `<out>/scratch/` | `.claude/workflows/slice-build.js` fixer | wf_6b4f9bdf-60e | 1 | applied #140 |
| R6 | A fixer reports fixups already on the branch as fixed, not not_a_bug | `.claude/workflows/slice-build.js` fixer | wf_6b4f9bdf-60e | 1 | applied #144 |
| R7 | The reviews get a temp place under `<out>/scratch/review/`, allowed by the audit | `.claude/workflows/slice-build.js` reviews, `audit_run.py` | wf_6b4f9bdf-60e | 1 | applied #144 |
| R8 | Never relay a large payload (the validator's report) through a runner | `.claude/workflows/slice-build.js` | wf_4e964f51-a54 | 1 | applied #141 |
| R9 | A check failure goes back to the validator for one retry | `.claude/workflows/slice-build.js` | wf_4e964f51-a54 | 1 | applied #141 |
| R10 | slice-build is started with an args object, not a string | `.claude/skills/slice-build` | wf_4e964f51-a54 | 1 | applied #143 |
| R11 | The slice worktree is added without an upstream (--no-track) | `.claude/skills/slice-brief/SKILL.md`, preflight | wf_4e964f51-a54 | 1 | applied #143 |
| R12 | The preflight runner only runs its command; its stdout is shown when lines are missing | `.claude/workflows/slice-build.js` preflight | wf_4e964f51-a54 | 1 | applied #141 |
| R13 | `out` gets a unique suffix per run (mktemp) | `.claude/workflows/slice-build.js` | wf_4e964f51-a54 | 1 | applied #141 |
| R14 | A failing gate goes to the fixer instead of stopping | `.claude/workflows/slice-build.js` gates | wf_4e964f51-a54 | 1 | applied #141 |
| R15 | The brief's plan item asks for `in review`; pr-ready adds the PR number | `.claude/skills/slice-brief/SKILL.md` | wf_4e964f51-a54 | 1 | applied #143 |
| R16 | slice-brief checks the code for each Stop-and-ask doubt first | `.claude/skills/slice-brief/SKILL.md` | wf_4e964f51-a54 | 1 | applied #143 |
| R17 | Builder prompt: .hc from handcheck/README.md, scratch under out, a popup's see-not | `.claude/workflows/slice-build.js` builder | wf_4e964f51-a54, wf_e6396f8e-fc6, wf_c98b0a44-3dc | 3 | applied #141 |
| R18 | Find why the builder wrote no trace lines | `.claude/workflows/slice-build.js` builder | wf_4e964f51-a54 | 1 | applied #141 |
| R19 | The audit treats git in a scratch worktree under `<out>/scratch` as scratch | `.claude/chain/audit_run.py` | wf_077ac3cc-e6b | 1 | applied #146 |
| R20 | slice-brief step 2: every state, and what ends a deferred effect, settled at check-in | `.claude/skills/slice-brief/SKILL.md` | wf_1b902401-ce0, wf_077ac3cc-e6b, wf_7dd1ded4-40b | 3 | applied #146 |
| R21 | Validator prompt: evidence names the test, not only its file | `.claude/workflows/slice-build.js` validator | wf_077ac3cc-e6b, wf_735380e1-0a2, wf_7dd1ded4-40b | 3 | declined 2026-12-10: the user skipped it (check_validation.py refuses it and the retry fixes it) |
| R22 | Fixer: cap the work on a nit, or fix nits in a batch without a failing-first proof each | `.claude/workflows/slice-build.js` fixer | wf_735380e1-0a2, wf_7dd1ded4-40b, wf_e6396f8e-fc6 | 3 | applied #158 |
| R23 | Fixer returns needs_decision at once for a docs-only finding (or the script asks the planner mid-run) | `.claude/workflows/slice-build.js` fixer | wf_735380e1-0a2, wf_7dd1ded4-40b, wf_e6396f8e-fc6 | 3 | applied #158 |
| R24 | slice-brief: a slice adding a client-side command settles its N116 interaction (server-sent commands too) | `.claude/skills/slice-brief/SKILL.md` | wf_735380e1-0a2 | 1 | applied #173 |
| R25 | The fold rewords a commit message a finding marks stale (or the fixer defers it), not a stop | `.claude/workflows/slice-build.js` fold, fixer | wf_7dd1ded4-40b | 1 | applied #173 |
| R26 | A rerun reviews only the diff since the last reviewed head, plus fixups not reviewed yet | `.claude/workflows/slice-build.js` reviews | wf_7dd1ded4-40b, wf_7459872d-33c, wf_e6396f8e-fc6 | 3 | applied #158 |
| R27 | Each deferred bug becomes a small fix/ item that can run in parallel | `.claude/workflows/slice-build.js` result, pr-ready | wf_7dd1ded4-40b | 1 | applied #158 |
| R28 | Every retro has the findings table (kind, label, outcome, should-have-been) and its lessons | `.claude/skills/chain-retro/SKILL.md` | wf_7dd1ded4-40b | 1 | applied #158 |
| R29 | DESIGN never cites a brief's decision range; it names the slice only | `docs/DESIGN.md` convention | wf_7dd1ded4-40b | 1 | applied #173 |
| R30 | The audit's secrets rule does not flag the run's own out under chain/runs/ | `.claude/chain/audit_run.py` | wf_c7939c1b-a42, wf_7459872d-33c, wf_e6396f8e-fc6 | 3 | applied #158 |
| R31 | The audit treats any write under a review's own `<out>/scratch/review/<d>/` as the reader's copy (a `git archive \| tar -x` copy, the spec review's own copy); extends the first version, applied #158 | `.claude/chain/audit_run.py` | wf_c7939c1b-a42, wf_965d56da-e17, wf_ec43242b-b60 | 3 | applied #219 |
| R32 | slice-brief: when a DESIGN procedure and an agreed decision limiting it meet, say at check-in which wins | `.claude/skills/slice-brief/SKILL.md` | wf_c7939c1b-a42 | 1 | applied #173 |
| R33 | slice-brief proposes a split over ~400 non-test lines, or for a second behavior with its own failure modes | `.claude/skills/slice-brief/SKILL.md`, builder | wf_c7939c1b-a42, wf_e6396f8e-fc6 | 2 | applied #158 |
| R34 | The fixer targets the commit that introduced the code it fixes (git log -L, blame) | `.claude/workflows/slice-build.js` fixer | wf_c7939c1b-a42 | 1 | applied #158 |
| R35 | Builder prompt: the trace line format with an example | `.claude/workflows/slice-build.js` builder | wf_c7939c1b-a42 | 1 | applied #158 |
| R36 | A builder done with a by-hand item it expects to fail surfaces it as a decision | `.claude/workflows/slice-build.js` builder | wf_c7939c1b-a42 | 1 | applied #173 |
| R37 | slice-brief settles how each server wait or limit interacts with a later user ask, at check-in | `.claude/skills/slice-brief/SKILL.md` | wf_7459872d-33c | 1 | applied #173 |
| R38 | The fold is rehearsed in `<out>/scratch/fold`; each folded commit passes go test | `.claude/workflows/slice-build.js` fold, `audit_run.py` | wf_7459872d-33c, wf_2c720713-02e | 2 | applied #158 |
| R39 | A rerun on a branch with fixups rehearses the fold right after preflight and stops on a conflict before the build | `.claude/workflows/slice-build.js` preflight | wf_912d13ca-1b0 | 1 | applied #173 |
| R40 | The fixer may return needs_decision for a fold conflict it did not cause, which stops the run | `.claude/workflows/slice-build.js` fixer | wf_912d13ca-1b0 | 1 | applied #173 |
| R41 | The fixer never git resets its own commits: a wrong fixup gets another fixup | `.claude/workflows/slice-build.js` fixer | wf_912d13ca-1b0 | 1 | applied #173 |
| R42 | The audit: `unset GIT_*` keeps a scratch worktree scratch; the secrets rule skips the run's out path in a heredoc or split across lines | `.claude/chain/audit_run.py` | wf_912d13ca-1b0 | 1 | applied #173 |
| R43 | A test-only commit between a feature commit and its fixups puts its tests in their own region or file | `.claude/workflows/slice-build.js` builder, fixer | wf_912d13ca-1b0 | 1 | declined 2026-12-11: R39 and R40 catch it early; reopen if a fold conflict from test placement recurs |
| R44 | The builder prompt says whether reading a sibling checkout (`../apron-server-go`) read-only is allowed; the audit follows | `.claude/workflows/slice-build.js` builder, `audit_run.py` | wf_c98b0a44-3dc | 1 | applied #173 |
| R45 | slice-brief "Size it": a UI slice adds about 40% to its estimate, and the split is proposed when that passes 400 | `.claude/skills/slice-brief/SKILL.md` | wf_c98b0a44-3dc, wf_04b8e45c-ccc | 2 | applied #173 |
| R46 | slice-brief: a size stop with a named split says which part the builder builds last | `.claude/skills/slice-brief/SKILL.md` | wf_c98b0a44-3dc | 1 | applied #173 |
| R47 | A check red at the gates is run on base too; red there stops the run as "fails on base" with no fixer | `.claude/chain/gates.py`, `.claude/workflows/slice-build.js` gates | wf_f272da05-869, wf_4c09de9b-cd6 | 2 | applied #173 |
| R48 | Builder prompt: trace lines quote the item, so a shell split cannot drop it | `.claude/workflows/slice-build.js` TRACE | wf_f272da05-869 | 1 | applied #173 |
| R49 | The security review reads the worktree's diff, not the agent's cwd | `.claude/workflows/slice-build.js` reviews, `.claude/skills/pr-ready/SKILL.md` | wf_2c720713-02e | 1 | applied #161 |
| R50 | Check the security reviews of the merged chain PRs (#142, #145, #149) | pr-ready transcripts | wf_2c720713-02e | 1 | applied #161 |
| R51 | The workflow script, not the review skill, proves which head a review read: it asks once more for the head and shortstat, then checks that the findings cite lines in the branch diff; extends the first version, applied #161 | `.claude/workflows/slice-build.js` reviews | wf_2c720713-02e, wf_ec43242b-b60 | 2 | applied #219 |
| R52 | After a rebase the planner shows the whole arguments object again, the new base too, and a go given before the rebase doesn't cover the new values; first version applied #173 | `docs/CHAIN.md` Starting the workflow, slice-brief, fix-brief | wf_2c720713-02e, wf_385dd40a-36f, wf_8b945e0e-722, wf_0dc5ac22-c37 | 4 | applied #186 |
| R53 | fix-brief: a TestNxx reproducing test brings a notes item | `.claude/skills/fix-brief/SKILL.md` | wf_2c720713-02e | 1 | applied #161 |
| R54 | fix-brief names the NOTES rules the fix's new path reaches, with a test item for each, and asks the user when a start or threshold value has more than one plausible source; extends the first version, applied #161 | `.claude/skills/fix-brief/SKILL.md` | wf_2c720713-02e, wf_ec43242b-b60 | 2 | applied #221 |
| R55 | For a fix, the validator's diff is base...HEAD and includes the brief commit's red test | `.claude/agents/validator.md`, fix-kind validator prompt | wf_2c720713-02e, wf_385dd40a-36f | 2 | applied #173 |
| R56 | Before starting or resuming a run, check main's latest CI (or govulncheck on origin/main) | `docs/CHAIN.md` Starting the workflow | wf_4c09de9b-cd6 | 1 | applied #173 |
| R57 | The code review passes `--include-nits --include-pre-existing` to the skill | `.claude/workflows/slice-build.js` reviews | wf_385dd40a-36f | 1 | applied #173 |
| R58 | The audit doesn't warn on `cd <main checkout>` when it then reads only by commit SHA (or warns once per agent) | `.claude/chain/audit_run.py` | wf_385dd40a-36f | 1 | applied #173 |
| R59 | A `rebase` helper in fix_lane.py: rebase onto origin/main, check red at the new brief commit, print it | `.claude/chain/fix_lane.py` | wf_8b945e0e-722 | 1 | applied #175 |
| R60 | A line-length check for edited markdown paragraphs (a hooktest check of `.claude/skills/*.md`, or a docs-wide one) | `.claude/hooks/` hooktest | patterns/reflowed-paragraph-left-over-long | 4 | applied #224 |
| R61 | A review line: a list in a rule says "e.g." or is checked against what the repo uses (grep for each kind it names) | code-review prompt in pr-ready step 2 | patterns/list-names-rule-reads-complete | 3 | applied #220 |
| R62 | A review line: adding a kind to one rule (a slice, a branch kind) greps the other rules and lists that name kinds | the review prompts (`code-review` brief in pr-ready, slice-build reviews) | patterns/rule-scope-names-some-kinds | 3 | applied #220 |
| R63 | A validator item naming several tests or notes of one kind accepts and requires each named one, matched as a set | `.claude/chain/check_validation.py` | wf_0dc5ac22-c37 | 1 | applied #186 |
| R64 | A brief commit holds the brief alone; check_brief.py --staged refuses anything else staged | `.claude/skills/slice-brief/check_brief.py`, slice-brief | wf_0dc5ac22-c37 | 1 | applied #186 |
| R65 | slice-brief: apply each decision's rule to its own examples, and name (and allow) the earlier slice's tests a decision changes | `.claude/skills/slice-brief/SKILL.md` | wf_0dc5ac22-c37 | 1 | applied #221 |
| R66 | Builder prompt lists the NOTES rows the brief cites; code for each gets a `// Nxx:` comment and a `TestNxx_` test | `.claude/workflows/slice-build.js` builder | wf_0dc5ac22-c37 | 1 | applied #220 |
| R67 | Re-check prompt: a finding whose scenario breaks a brief decision is important, not a nit | `.claude/workflows/slice-build.js` re-check | wf_0dc5ac22-c37 | 1 | applied #220 |
| R68 | slice-brief: a decision on what asks again after a failure says whether that ask also restarts keep-up | `.claude/skills/slice-brief/SKILL.md` | wf_0dc5ac22-c37 | 1 | applied #221 |
| R69 | slice-brief step 2: a decision keeping a user choice against a later automatic change lists what counts as the user's choice | `.claude/skills/slice-brief/SKILL.md` | wf_965d56da-e17 | 1 | applied #221 |
| R70 | Code review prompt: `pre_existing` only for a bug also on base; a behavior a brief decision changed is the branch's | `.claude/workflows/slice-build.js` reviews | wf_965d56da-e17 | 1 | applied #220 |
| R71 | slice-brief step 2: a deferred-effect example (a placement waiting for data); a decision saying one behavior is "the same as" another lists and settles where they differ | `.claude/skills/slice-brief/SKILL.md` | wf_c0c1409e-00c | 1 | applied #221 |
| R72 | Validator prompt (or check_validation's message): for a golden, quote a line free of escape codes | `.claude/workflows/slice-build.js` validator, `.claude/chain/check_validation.py` | wf_c0c1409e-00c | 1 | applied #219 |
| R73 | Triage: a case labeled important by one reviewer and nit by another is triaged at the higher label | `docs/CHAIN.md` triage | wf_c0c1409e-00c | 1 | applied #220 |
| R74 | slice-brief: each case Stop and ask would name is checked for reachability and asked before the brief is agreed | `.claude/skills/slice-brief/SKILL.md` | wf_04b8e45c-ccc | 1 | applied #221 |
| R75 | slice-brief: each by-hand checklist item is checked against what the screen it runs on accepts | `.claude/skills/slice-brief/SKILL.md` | wf_04b8e45c-ccc | 1 | applied #221 |
| R76 | The re-check outcome check allows `deferred_question` for a re-check finding marked as disputing an earlier finding's outcome | `.claude/workflows/slice-build.js` fixer re-check | wf_be4af4eb-cd2 | 1 | applied #219 |
| R77 | Fixer: a finding whose limit is accepted becomes a deferred question with a NOTES entry and a pinned test, never fixed by prose | `.claude/workflows/slice-build.js` fixer | wf_be4af4eb-cd2 | 1 | applied #219 |
| R78 | slice-brief: a rule over row kinds names each kind's position bound, and the Scope's wording matches the Decisions | `.claude/skills/slice-brief/SKILL.md` | wf_be4af4eb-cd2 | 1 | applied #221 |
| R79 | Fixer: before dropping a nit, check for a wait that never ends or a silent no-op after a side effect; if so it's a bug | `.claude/workflows/slice-build.js` fixer | wf_be4af4eb-cd2 | 1 | applied #220 |
| R80 | CHAIN.md's agents table records each review's model (is spec-architect on Fable intended?) | `docs/CHAIN.md` agents table | wf_be4af4eb-cd2 | 1 | declined 2026-12-12: already intended (spec-architect has been on Fable since the first commit) and recorded in docs/CHAIN.md's diagram and agents table |
| R81 | check_validation's retry message gives a misplaced quote's real location in the diff; the retry re-reads the cited lines | `.claude/chain/check_validation.py`, `.claude/workflows/slice-build.js` validator retry | wf_f3471f56-0bd | 1 | applied #219 |
| R82 | A validator failure at Final after v1 passed reruns once, or stops as "validator quote error" | `.claude/workflows/slice-build.js` final validation | wf_f3471f56-0bd | 1 | applied #219 |
| R83 | Builder prompt: a rerun after a brief change makes its changes to earlier commits' lines as fixups of those commits; NOTES stays in one docs(notes) commit | `.claude/workflows/slice-build.js` builder | wf_f3471f56-0bd | 1 | applied #220 |
| R84 | Fewer rebases: run against the agreed base unless main conflicts, or a draft PR right after the brief, spread BACKLOG appends, share rerere | `docs/CHAIN.md` Rebasing a branch, Starting the workflow | wf_f3471f56-0bd | 1 | applied #222 |
| R85 | reviews(): findings without the head/shortstat stop with that reason and keep the findings in the report | `.claude/workflows/slice-build.js` reviews | wf_ec43242b-b60 | 1 | applied #219 |
| R86 | A review and writer line: each "each", "every" or "all" claim is checked against every item it covers (one instruction with R61, R62) | the review prompts, the builder prompt, tools-session | patterns/doc-generalizes-over-list-some | 8 | applied #220 |
| R87 | A line in the builder, fixer and tools-session prompts: update the doc comment of each function whose behavior changes | `.claude/workflows/slice-build.js` builder, fixer; tools-session | patterns/doc-comment-updated-behavior-change | 4 | applied #220 |
| R88 | slice-brief adds a standard checklist item: the PLAN row's scope and status match the brief's decisions as built | `.claude/skills/slice-brief/SKILL.md` | patterns/plan-row-scope-status-left | 4 | applied #221 |
| R89 | A bug-report skill line: before drafting, check each claimed cause against the code and each route against the log lines around it | `.claude/skills/bug-report/SKILL.md` | patterns/bug-write-up-names-cause | 3 | applied #221 |
| R90 | A pr-ready review line: each allow-list entry or exception a PR adds is named where the rule is stated | code-review prompt in pr-ready step 2 | patterns/exception-not-named-with-rule | 3 | applied #220 |
| R91 | A template in a skill names each case it covers (`<fix\|chore>/<slug>`) (one instruction with R61, R62) | the review prompts, `.claude/skills/` | patterns/skill-template-hard-codes-one-case | 3 | applied #220 |
| R92 | A user-guide sentence about a behavior holds in every case the brief gives it, or names the exception (one instruction with R61, R62) | the review prompts | patterns/user-doc-simpler-than-rule | 3 | applied #220 |
| R93 | A behavior pinned by a test in one mode or path names the twin test whose checks the new one's test repeats, in briefs and hand PRs | `.claude/skills/slice-brief/SKILL.md`, `fix-brief`, tools-session step 4a | patterns/test-twin-checks-less | 3 | open |

## Swept

- 2026-12-10: 2026-12-09-M2.3d2-wf_6b4f9bdf-60e, 2026-12-10-M2.3e-wf_4e964f51-a54, 2026-12-10-M2.3f-wf_077ac3cc-e6b, 2026-12-10-M2.3f-wf_1b902401-ce0, 2026-12-10-M2.3f-wf_735380e1-0a2
- 2026-12-10: 2026-12-10-M2.3f-wf_7dd1ded4-40b, 2026-12-10-M2.3f-wf_7dd1ded4-40b-2, 2026-12-10-M2.4a1-wf_7459872d-33c, 2026-12-10-M2.4a1-wf_c7939c1b-a42, 2026-12-10-M2.4a1-wf_e6396f8e-fc6, 2026-12-10-fix-state-close-write-byhand-5e841689
- 2026-12-11: 2026-12-10-M2.4a2-wf_912d13ca-1b0, 2026-12-10-M2.4a2-wf_c98b0a44-3dc, 2026-12-10-M2.4a2-wf_f272da05-869, 2026-12-10-fix-save-keeps-passkey-wf_2c720713-02e, 2026-12-10-fix-save-keeps-passkey-wf_4c09de9b-cd6, 2026-12-11-fix-save-keeps-passkey-wf_385dd40a-36f, 2026-12-11-fix-save-keeps-passkey-wf_8b945e0e-722
- 2026-12-12: 2026-12-11-M2.4a3-wf_0dc5ac22-c37, 2026-12-11-M2.4h-wf_965d56da-e17, 2026-12-11-M2.4h-wf_c0c1409e-00c, 2026-12-12-M2.4b-wf_04b8e45c-ccc, 2026-12-12-M2.4b-wf_be4af4eb-cd2, 2026-12-12-M2.4b-wf_f3471f56-0bd, 2026-12-12-fix-thread-edit-unread-wf_ec43242b-b60
