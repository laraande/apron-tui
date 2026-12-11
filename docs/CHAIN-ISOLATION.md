# Running the chain in a sealed box

A decision page, 2026-12-11. **Status: decided (2026-12-11).** The
decisions are at the end. Nothing is built yet: the first steps are in
I7.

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
| P1 | No push, no GitHub change, except the slice's own branch and PR | push gate hook, allowlist, audit | no GitHub credential in the box; the porter (below) pushes |
| P2 | Network only for the build (Anthropic API, Go proxy and checksum DB, vuln.go.dev, PyPI) | allowlist, audit | an egress allowlist enforced by the box's network |
| P3 | Writes only in the slice's worktree | audit | the box's disk is thrown away; only the outbox leaves |
| P4 | The real repository and its branches untouched | audit's scratch-worktree checks | the real repository isn't in the box; a fresh clone is |
| P5 | Protected paths unchanged (`.claude/`, `CLAUDE.md`, `docs/chain/`, `Makefile`, `go.mod`, ...) | validator, push gate | the porter checks the final diff (complete, since it's data) |
| P6 | Reviewers only read | audit | reviewers get the clone read-only |
| P7 | No secrets readable: keychain, your GitHub token, apron-tui sign-in tokens in `~/.local/state`, other rex panes | `rex capture` narrowed, convention | none of it is in the box |

## The design: a box and a porter

**The box** is a Linux VM, one per run, destroyed at the end. It holds:

- a **fresh clone** of the repository at the run's base commit, with the
  `protocol` submodule, made from the Mac's copy (no GitHub access
  needed);
- Go, uv, golangci-lint and govulncheck at CI's versions, with Go's
  module and build caches on a cache disk shared between runs (cold
  builds are the main speed cost);
- for the hand check: an `apron-server-go` checkout at the commit in
  `handcheck/handcheck.conf`, and a rex Linux server;
- Claude Code, running the planner and the slice-build workflow. All the
  workflow's agents run inside the planner's process, so the planner
  has to be in the box too.

**One credential has to be inside:** the agents' Claude credential.
Either an `ANTHROPIC_API_KEY` with a spend limit, or a
`CLAUDE_CODE_OAUTH_TOKEN` from `claude setup-token` (one year, on a
subscription plan). That is the box's only secret, and the worst an
agent can do with it is spend.

**Network:** default deny, then an allowlist: the Anthropic API,
`proxy.golang.org`, `sum.golang.org`, `vuln.go.dev`, and PyPI for
`make conform`. No GitHub, no ssh. Claude Code's reference dev container
does this with an iptables script (`init-firewall.sh`), and a VM can do
the same.

**Out of the box** comes one folder, the outbox:

- a **git bundle** of the new commits on top of the base. A bundle
  carries commits and files only: no hooks, no git config, no
  environment;
- the run's reports (journal, gates, validator, reviews, hand-check
  report).

**The porter** is a small script on the Mac, standard library only, run
by the launcher after the box ends. It:

1. checks the bundle: every commit descends from the base, there is one
   branch with the expected name, and size and commit-count limits hold;
2. checks the final diff against the base: no protected path changed,
   no submodule pointer moved, no file mode or symlink oddities;
3. fetches the bundle into the real repository as the slice's branch,
   then pushes it under the chain's own GitHub identity (the Safety
   item in CHAIN.md), through the push gate, and opens the PR from the
   run's PR text;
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
   and the push gate today. It holds whatever the agents typed.
2. **The box, still on a worktree.** Run the planner in a VM with no
   GitHub credential and the egress allowlist, with only the slice's
   worktree shared in. The porter pushes. This closes P1, P2 and P7.
3. **Fresh clone and bundle.** Stop sharing the worktree: a clone goes
   in, a bundle comes out. This closes P3, P4 and P6 completely.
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
| I4 | Which Claude credential goes in the box? | An API key with a monthly spend limit, used only by the box, so its use shows up on its own and it can be revoked alone. | **Decided at the trial.** The trial VM uses a `claude setup-token` token; the long-term credential is picked once the trial shows what a run costs. |
| I5 | The hand check: in the box, or on the Mac after the porter? | In the box, with rex's Linux server. If the trial shows rex can't run there, on the Mac after the porter, against the bundle's commit. | **In the box, with the Mac fallback, as recommended.** |
| I6 | The audit's BACKLOG entries | Keep "cd through a wrapper" (plain, easy by accident). Decline `env -S` glued and `export "$N=x"`, pointing here. | **All ten `audit_run` entries sorted by I1's rule.** Kept: the `rebase --whitespace fix` false flag, backslash-newline, `cd` through a wrapper, git subcommands that run a command. Declined, and taken out of the BACKLOG: zsh short-form conditions (and a glued `{`), `time -o`, git config in a file an agent wrote, `env -S` glued, `export "$N=x"`, `GIT_TRACE=<path>`. The box closes them by what agents can reach. |
| I7 | First step | Staged path step 1 (result checks), as a tooling PR, while a trial VM is set up by hand. | **As recommended:** step 1 is the next tools PR; the trial VM is set up by hand alongside, and also answers I4. |

## Unknowns to check before building

- Does the Workflow tool and its agents run in a headless or unattended
  Claude Code in a Linux VM, with the same models?
- Does rex's Linux server run in the VM, and can the Mac's rex app reach
  it for the `planner` and `handcheck` windows?
- The cache disk: can a run poison the Go cache the next run reads?
  (Proposed: the module cache is checked by `go.sum`; the build cache
  is per-run, or verified with `go clean -cache` on a schedule.)
- Lima, OrbStack or UTM: which gives a scriptable start, stop and
  destroy, a firewall, and arm64 at near-native speed.
- The chain's GitHub identity (CHAIN.md, Safety) is a prerequisite for
  the porter. Decide it first, or let the porter use your token until
  then.
