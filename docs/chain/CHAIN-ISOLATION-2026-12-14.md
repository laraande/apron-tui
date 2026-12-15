# Running the chain in a sealed box

> **Archive, not current.** This page is the design for sealing the
> slice-build chain in a box, as it stood when the chain was parked on
> 2026-12-14 (the last commit with it in use: 6b4d73f5). Nothing here
> describes how work is done now: see `docs/PROCESS.md`.

A decision page, 2026-12-11. **Status: decided (2026-12-11).** The
decisions are at the end. Staged path step 1, the result check, is
built (`.claude/chain/result_check.py`); steps 2 and 3 wait for the
trial.

## Why

The run audit (`.claude/chain/audit_run.py`) reads every command the
chain's agents ran and flags pushes, network use, writes outside the
worktree, and git aimed at the real repository. It reads the text of
each command without running it, and the shell has endless ways to
write the same thing: variables, quoting, braces, wrappers, scripts. Each
audit fix closes one spelling, and its review finds more. The
`env "$N=vim" git push` fix (#183) closed one and found three.
CHAIN.md already lists what it can't see at all: what a script or
`make` does, or a command held in a variable.

So the audit is a good **tripwire** for honest mistakes in plain
commands. That is what happened in the 31 runs so far: a stray
checkout, a write in the wrong place. It can't be a **boundary** against
an agent that hides what it does. This page proposes getting that
boundary from what the agents can *reach*, and from checking what
they *produced*. A diff can be checked completely, a shell line can't.

## The properties we want

| # | Property | Today's guard | Guard in the box |
|---|---|---|---|
| P1 | No push, no GitHub change, except the slice's own branch and PR | push gate hook (always: no push to `main`, no merge, no branch deletion; its branch-name, force-push and result-check rules only while `APRON_CHAIN=1`, which only the stage 3 launcher sets, not built), the planner's own result check before publishing, audit (the chain's allowlist is stage 3, not built) | no GitHub credential in the box; the porter (below) pushes |
| P2 | Connections only to the hosts the build needs (Anthropic API, Go proxy and checksum DB, vuln.go.dev, PyPI) | audit (the chain's allowlist is stage 3, not built) | an egress allowlist enforced by the box's network. It limits the hosts, not where data goes: see Network |
| P3 | Writes only in the slice's worktree | audit | the box's disk is thrown away; only the outbox leaves |
| P4 | The real repository and its branches untouched | audit's scratch-worktree checks | the real repository isn't in the box; a fresh clone is |
| P5 | Protected paths unchanged (the push gate's list, CHAIN.md "Safety"; `docs/briefs/` too) | validator, the planner's result check before publishing (the push gate's check only while `APRON_CHAIN=1`, stage 3) | the porter checks the final diff (complete, since it's data) |
| P6 | Reviewers only read | audit | still the audit, as a report: all the agents run in one process in the box, so the box can't make one of them read-only. The porter checks the result, whoever wrote it |
| P7 | No secrets readable: keychain, your GitHub token, apron-tui sign-in tokens in `~/.local/state`, other rex panes | convention only (`rex capture` is allowed in every pane; narrowing it is a stage 3 Safety item, not built) | none of it is in the box. This covers the agents, not the code they write: any step that builds or runs the branch on the Mac (pr-ready's checks, I5's fallback) runs untrusted code |

## The design: a box and a porter

**The box** is a Linux VM, one per run, destroyed at the end. It holds:

- a **fresh clone** of the repository at the run's base commit, with the
  `protocol` submodule, made from the Mac's copy (no GitHub access
  needed);
- Go, uv with its Python, golangci-lint and govulncheck at CI's
  versions, in the image. Go's module cache is on a cache disk shared
  between runs and mounted read-only: it is filled outside any run, since
  go doesn't recheck files already in the cache against `go.sum` (only
  `go mod verify` does), so one run could plant code the next one
  builds. The build cache is per run;
- for the hand check: an `apron-server-go` checkout at the commit in
  `handcheck/handcheck.conf`, copied in from the Mac like the clone, and
  a rex Linux server;
- Claude Code, running the planner and the slice-build workflow. All the
  workflow's agents run inside the planner's process, so the planner
  has to be in the box too.

**One credential has to be inside:** the agents' Claude credential.
Either an `ANTHROPIC_API_KEY` with a spend limit, or a
`CLAUDE_CODE_OAUTH_TOKEN` from `claude setup-token` (one year, on a
subscription plan). That is the box's only secret. Assume it can leave
the box (see Network), so it has to be one that is cheap to lose:
limited in spend, used by nothing else, and revoked or rotated on any
doubt. The trial's token (I4) is revoked after the trial, and kept out
of logs and the outbox.

**Network:** default deny, then an allowlist: the Anthropic API,
`proxy.golang.org`, `sum.golang.org`, `vuln.go.dev`, and PyPI
(`pypi.org`, `files.pythonhosted.org`) for `make conform`. No GitHub,
no ssh. Claude Code's reference dev container does this with an
iptables script (`init-firewall.sh`), and a VM can do the same.

The allowlist limits which hosts the box connects to, not where data
goes. The Go proxy fetches a module path from any host on request
(`proxy.golang.org/<host>/<data>/@v/list`), and the Anthropic API has
server-side web fetch and search tools. So data can leave through an
allowed host. With the module cache filled before the run,
`GOPROXY=off` closes the Go route during it.

**Out of the box** comes one folder, the outbox:

- a **git bundle** of the new commits on top of the base. A bundle
  carries commits and files only: no hooks, no git config, no
  environment;
- the run's reports (journal, gates, validator, reviews, hand-check
  report). Agents wrote them, so they are untrusted input: the porter
  rechecks what it relies on, and CI reruns the checks.

**The porter** is a small script on the Mac, standard library only, run
by the launcher after the box ends. It:

1. checks the bundle: every commit descends from the base, there is one
   branch with the expected name, and size and commit-count limits hold;
2. checks the final diff against the base: no protected path changed
   (the push gate's list, and `docs/briefs/`), no submodule pointer or
   `.gitmodules` change, and no symlink, gitlink or mode change. Files
   that act after a checkout or in a build without being protected
   (`.gitattributes`, `lint/go.mod`, `lint/go.sum`, `.envrc`) are
   refused or flagged for a person;
3. fetches the bundle into the real repository as the slice's branch,
   then pushes it under the chain's own GitHub identity (the Safety
   item in CHAIN.md), or under your token until that identity exists
   (Unknowns), through the push gate, and opens the PR from the run's
   PR text;
4. watches CI. On a red check it starts a new box with the branch, and
   the planner there fixes it, as today.

So pushing and opening the PR move from the planner to the porter: the
only step that holds a GitHub credential, and one that runs no agent.

**The audit stays, as a report.** It still reads the box's transcripts
and shows the retro what the agents did ("the builder ran `git
checkout` three times"). Its flags become findings about the chain's
rules, not a defence. Audit gaps reached only by exotic spellings are
no longer fixed.

## The options

| | A. Bash sandbox on the Mac | B. Container on the Mac | C. VM on the Mac | D. VM on the Linux box | E. Cloud session |
|---|---|---|---|---|---|
| What it is | Claude Code's `sandbox` settings: Seatbelt around each Bash command | Docker, OrbStack or Apple's `container`, run on a Linux VM | Lima, OrbStack or UTM: a full Linux arm64 VM | the same, on the home Linux box | claude.ai/code |
| P1 push | partly: the keychain and env vars aren't covered; `sandbox.credentials` masks named env vars | yes | yes | yes | its GitHub App can push |
| P2 network | Bash only: a domain allowlist through a proxy | yes, with a firewall | yes | yes | its own rules |
| P3, P4 real repo | Bash only. **Write and Edit aren't held by the sandbox** (permission rules instead), nor are MCP servers or hooks. Reads cover the whole machine by default | yes | yes | yes | yes |
| P7 secrets | no: keychain, env, `~/.claude.json` readable | yes | yes | yes | yes |
| Hand check | poor: needs the rex socket (rex panes run outside the sandbox), cache writes, and a local port | needs rex in the container | rex Linux server, untried | the same | untried (CHAIN.md, Cloud) |
| Effort | small: settings | medium | medium | medium; also where the code ships | large (CHAIN.md, Cloud: not planned) |
| Speed | as today | near-native, shared cache | near-native, shared cache | the box's speed | unknown |

Notes:

- **A** is worth turning on for interactive sessions anyway, but it
  can't be the chain's boundary: it wraps shell commands only, and the
  Mac's secrets stay readable.
- **B and C** are the same boundary on a Mac, since containers run in a
  Linux VM there. C is simpler to reason about (a whole machine, its
  own kernel), and it runs rex's Linux server the way the Pi does.
- **D** puts agents on the box that holds your real apron-tui setup and
  tokens, so it has to be a VM there, not a container sharing that
  kernel. It frees the Mac, and the BACKLOG's isolated hand-check
  runners would use the same VM image.

## Staged path

1. **Result checks first (small, worth it alone).** Make the checks on
   the final diff (P5, descends from base) one script the push gate
   calls before every chain push. Most of it exists in the validator
   and the push gate today. While the agents run on the Mac with your
   token, it checks only the pushes the push gate sees: honest
   mistakes, not a push hidden in a script or a declined spelling
   (CHAIN.md, Safety: hooks are advisory once code runs). It becomes
   complete in step 2, when the porter, which holds the only GitHub
   credential, runs it.
   **Built:** `.claude/chain/result_check.py` (CHAIN.md, Safety, "The
   result check"). Decided with the user (2026-12-11): limits of 25
   commits, 5,000 changed lines and 1 MiB a file, binary files only
   under `testdata/`; files that act on checkout are refused, not
   reported, and stay off the protected list (Dependabot bumps
   `lint/go.mod`); the brief pin runs when publishing and in the
   porter, not in the push gate, which doesn't know the agreed commit;
   only `m<N>/` and `fix/` branches, under the same name on GitHub.
   The porter adds the check that the branch is the run's row.
2. **The box, with a shared clone.** Run the planner in a VM with no
   GitHub credential and the egress allowlist, with a standalone clone
   of the slice's branch shared in. A linked worktree can't be shared
   alone: its `.git` points into the real repository, which would then
   be in the box. The porter fetches from the clone and pushes. This
   closes P1, P2 (as far as the allowlist goes) and P7.
3. **Fresh clone and bundle.** Stop sharing: a clone goes in, a bundle
   comes out. This closes P3 and P4. P6 stays the audit's (see the
   table).

The audit stops being hardened now, not after step 3 (I1): its
exotic-spelling BACKLOG entries are declined (I6), and the plain ones
stay.

Steps 2 and 3 need a trial first: one dry-run slice in the VM, the hand
check included, before the chain depends on it. The trial also measures
what a run costs, which picks the box's credential (I4).

## Decisions

Each decided by the user on 2026-12-11, against the recommendation
shown.

| # | Question | Recommendation | Decision |
|---|---|---|---|
| I1 | Is the audit a tripwire, not a boundary, from now on? | Yes. Write it into CHAIN.md; fix an audit gap only when a real run hits it, or when it's a plain-looking command. | **Yes, as recommended.** CHAIN.md ("Seeing and auditing a run") says so. |
| I2 | Which box: A, B, C, D or E? | **C**, a Linux arm64 VM on the Mac, for the chain. A as well for interactive sessions, as a cheap extra. | **C, plus A for interactive sessions, as recommended.** |
| I3 | Where does it run? | The Mac first (C). Move to D later if the Mac should be free; the image is the same. | **The Mac first, as recommended.** |
| I4 | Which Claude credential goes in the box? | An API key with a monthly spend limit, used only by the box, so its use shows up on its own and it can be revoked alone. | **Decided at the trial.** The trial VM uses a `claude setup-token` token, revoked after the trial; the long-term credential is picked once the trial shows what a run costs. The credential can leave the box (Network), which weighs for a spend-limited key. |
| I5 | The hand check: in the box, or on the Mac after the porter? | In the box, with rex's Linux server. If the trial shows rex can't run there, on the Mac after the porter, against the bundle's commit. | **In the box, with the Mac fallback, as recommended.** The fallback runs code the agents wrote on the Mac, outside the box (P7): only after the porter's checks and a look at the diff by a person. |
| I6 | The audit's BACKLOG entries | Keep "cd through a wrapper" (plain, easy by accident). Decline `env -S` glued and `export "$N=x"`, pointing here. | **All ten `audit_run` entries sorted by I1's rule.** Kept: the `rebase --whitespace fix` false flag, backslash-newline, `cd` through a wrapper, git subcommands that run a command. Declined, and taken out of the BACKLOG: zsh short-form conditions (and a glued `{`), `time -o`, git config in a file an agent wrote, `env -S` glued, `export "$N=x"`, `GIT_TRACE=<path>`. Two were rated medium: git config in a file (a review can do it under `<out>/scratch/review/`) and `GIT_TRACE=<path>` (appends to any file, protected ones too). The box closes them by what agents can reach; until then they are an accepted risk, and CHAIN.md lists them. If steps 2 and 3 are dropped, they go back into the BACKLOG. New audit entries go in only for a gap a real run hit, or a plain-looking command. |
| I7 | First step | Staged path step 1 (result checks), as a tooling PR, while a trial VM is set up by hand. | **As recommended, after phase 1:** step 1 is the next tools PR once CONTRIBUTING.md's phase 1 tooling PRs have landed (decided 2026-12-11; phase 1 adds `docs/review/` to the protected paths the check reads). The trial VM is set up by hand alongside, and also answers I4. |

## Unknowns to check before building

- Does the Workflow tool and its agents run in a headless or unattended
  Claude Code in a Linux VM, with the same models?
- Does rex's Linux server run in the VM, and can the Mac's rex app reach
  it for the `planner` and `handcheck` windows?
- The cache disk: how to fill the read-only module cache before a run
  (a pre-run step outside the box, then `go mod verify`), and whether a
  cold per-run build cache is fast enough.
- Lima, OrbStack or UTM: which gives a scriptable start, stop and
  destroy, a firewall, and arm64 at near-native speed.
- The chain's GitHub identity (CHAIN.md, Safety) is a prerequisite for
  the porter. Decide it first, or let the porter use your token until
  then.
