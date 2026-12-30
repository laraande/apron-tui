#!/usr/bin/env python3
"""The planner's rebase of a slice or fix branch onto main (docs/PROCESS.md,
"Rebasing a branch").

Usage:
  rebase.py --worktree DIR --scratch DIR [--onto REV] [--no-fetch yes]
            [--accept-changed yes] [--dry-run yes] [--pushed-brief yes]

Only the planner runs it, by hand: once in pr-ready, before the PR
opens, and before a build only when the builder can't go on against
its base (a check red on base that main has fixed); never an agent,
except a --dry-run yes, which moves no branch: the brief-to-pr
workflow's final check runs one onto the branch's own base after the
review fixes, with --no-fetch yes for a fix and --pushed-brief yes
(which fetches origin) for a slice (docs/PROCESS.md, "The workflow"). A branch with an
upstream, or on origin (pushed: a claim, a draft or an open PR), is
refused: once pushed, merge main in, and only when it is its turn, or it
conflicts and its draft is about to be made ready (CONTRIBUTING.md).

The one exception, with --pushed-brief yes: a slice claimed as a draft
PR (pushed without -u), whose origin head, fetched fresh, holds only
the branch's leading pre-build commits: each changes docs/PLAN.md,
docs/BACKLOG.md or an entry of it, tools/pages-index/techtree.json (the
tech tree's data, whose tests need new slice rows in it) or slice briefs and nothing
else, and none is a merge or a fixup!, squash! or amend! commit.
Merging main in can't get past
a conflict in one of those: the fold must still rewrite the commits origin holds
(M2.4e3). The rebase runs as below, and once it has moved the branch,
the JSON's push is the command that puts the rebased counterparts of
origin's commits there with --force-with-lease (built commits stay
local). rebase.py never pushes: the planner runs the push right after
the rebase, without asking when the rebase is clean (docs/PROCESS.md,
"Rebasing a branch", says what that is: not only verdict ok), else on
the user's go; a declined or rejected push is undone as below, before
anything else is committed. Refused:
a fix branch (it stays unpushed until pr-ready, fix-brief); origin
holding a built commit, a merge, a fixup or a commit HEAD doesn't
have; --no-fetch; and a rebase whose counterparts of origin's commits
are not all pre-build (a fixup the fold squashed into one brought
other files) or that drops or merges one (main made the same change),
since which commit stands for origin's head is then unclear.

Everything happens in a scratch worktree at --scratch (a path that must
not exist yet), detached at HEAD, with git rerere on (a conflict resolved
by hand once, with rerere on, is replayed):

1. The fold: `git rebase --autosquash <old base>`, where the old base is
   the merge base of HEAD and --onto (default origin/main, fetched first
   unless --no-fetch yes). Every fixup goes into its commit.
2. The rebase: the folded commits onto --onto.
3. Each file's changes, the branch's own lines added and removed (git diff
   -U0, without line numbers), must be the same after step 2 as after step
   1. A file whose changes differ (a conflict rerere resolved, or main
   changed the same lines) is "changed": the branch is not moved unless
   --accept-changed yes.
4. `go test ./...` on every rebased commit, oldest first; the first red
   one stops it. A docs-only commit (.github/scripts/docs-only.sh, the
   rebased commit's own) gets the tests CI's docs job runs instead:
   internal/archtest and those docs-coupled.txt names for its files. Not
   the last commit, nor one whose parent is neither --onto (taken as
   green, never tested) nor a commit that just passed: those get every
   test, as does a commit for which docs-only.sh fails. In a batch (a fix brief with a heading per bug,
   fix_lane.py) each commit after the brief's is tested as fix_lane.py
   move will leave it, without the red tests of the bugs fixed later;
   commits it can't split so (a bug whose BACKLOG entry none of them
   removes) are a fail.
5. A fix branch (a commit adds docs/briefs/fix-<slug>.md) whose brief
   commit still carries the reproducing test: each test the brief names
   must still fail at the rebased brief commit (fix_lane.py's red rule),
   or the verdict is not_red (main fixed it, or changed what the test
   needs). The JSON gives brief_commit, the rebased commit of the last
   brief change in the unbroken run of brief commits (a PLAN row edit
   may come before the brief's first commit; the run ends at the first
   commit that changes no brief, and a brief change after it runs go
   test like any commit): what fix_lane.py move takes as --brief-commit.
   A fix brief changed after the run that changes the reproducing test
   (the tests it names, or a `*_test.go` or `testdata/` file) is
   refused: replay that change onto the brief commits.

A conflict rerere can't resolve stops it at once. rerere replays only a
resolution recorded at the same conflict, so the JSON's by_hand holds the
commands that meet this script's conflicts (steps 1 and 2 apart: one
autosquash onto --onto can meet others): the planner runs them, resolves, and
runs this script again (docs/PROCESS.md, "Rebasing a branch", also for what
rerere can't record, such as a file one side deleted). A dry run
leaves by_hand out: the workflow's agents run it, and never rebase.

Only when all of that passes is the branch moved (`git reset --keep`, the
worktree being clean), unless --dry-run yes. Then the worktree's submodules
follow it, each from the repository's own copy, or the scratch worktree's,
where one holds the commit, else from its URL. When that fails the branch
stays moved and the JSON is printed all the same: submodules says why, and
stderr has the command to run once the URL can be reached.

The review mark (refs/chain/reviewed/<branch>, a ref only the archived
slice-build workflow wrote: docs/chain/CHAIN-2026-12-14.md,
"Triage, questions and the review mark") carries over when `git range-diff` shows
every patch the same after step 2 as after step 1, and the commits up to
the mark replay cleanly onto the new first commit: the new mark is that
replay. Any difference leaves the old mark. A branch with no such ref
(every branch built without that workflow) gives mark "none".

Prints one JSON object: verdict (ok, conflict, changed, fail, not_red), applied,
old_base, old_head, onto, new_head, commits (short SHA, subject, go_test,
and for one step 4 tested, tests: docs when it ran only those, else all),
changed (files), rerere (files rerere resolved), range_diff (same,
differs), mark (carried, none, or kept: why), submodules (null unless the
run moved the branch: updated, or failed: why), brief_commit and red (a
fix: each test's verdict, or "moved" once the fold moved it), with
--pushed-brief yes remote_head (null when origin has no such branch)
and push (null unless the run moved the branch and origin holds some
of its commits), and on a conflict its step and files and, unless
--dry-run yes, by_hand (rebase: the two commands, in order; continue:
after each stop; forget: with a file added, at a stop, drops its recorded
resolution; abort: ends a rebase stopped partway; set_back: puts the branch
back, after both rebases or an abort). On a fail, the failing commit's go
test output tail. Undo an applied rebase with `git reset --keep
<old_head>`, then `git submodule update --init`: the reset leaves the
submodules where the rebase put them, and the worktree dirty.

Exit 0 ok (also when only the submodules failed), 1 conflict, changed, fail
or not_red, 2 a usage error or a command that could not run. Standard
library only.
"""

import json
import os
import re
import shlex
import shutil
import subprocess
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import entries  # noqa: E402
import fix_lane  # noqa: E402
import fold  # noqa: E402
import worktree  # noqa: E402

PLAN = "docs/PLAN.md"
SUBMODULE_TIMEOUT = 120.0  # seconds, for the moved worktree's submodules
BACKLOG = "docs/BACKLOG.md"
TECHTREE = "tools/pages-index/techtree.json"
FIX_BRIEF = re.compile(r"^docs/briefs/fix-[a-z0-9]+(?:-[a-z0-9]+)*\.md$")
BRIEF = re.compile(r"^docs/briefs/[^/]+\.md$")


def brief_tests(text):
    """The reproducing tests a fix brief names, as check_brief.py reads them."""
    return fix_lane.check_brief().parse(text)["tests"]


REV = fix_lane.REV
# When a pushed branch takes main in (CONTRIBUTING.md, "Pull requests and CI").
MERGE_WHEN = "only when it is its turn (next_pr.py), or it conflicts and its draft is about to be made ready"
TAIL = 40
DOCS_ONLY = os.path.join(".github", "scripts", "docs-only.sh")  # in the scratch worktree
# rebase.updateRefs off: the user's config must not move other branches
# from the scratch worktree, a dry run included.
RERERE = ["-c", "rerere.enabled=true", "-c", "rerere.autoUpdate=true", "-c", "core.editor=true", "-c", "rebase.updateRefs=false"]
# A numbered range-diff line: "1:  abc1234 = 1:  def5678 subject", or with
# !, < or > (and -: for a commit on one side only).
RANGE_LINE = re.compile(r"^\s*(?:\d+|-):\s+\S+\s+([=!<>])\s")
# What git rerere says when it replays a recorded resolution.
RERERE_SAID = re.compile(r"^(?:Resolved|Staged) '(.+)' using previous resolution\.$", re.M)


class UsageError(Exception):
    pass


class Conflict(Exception):
    def __init__(self, step, files):
        super().__init__(step)
        self.step = step
        self.files = files


def git(wt, *args, check=True):
    return fix_lane.git(wt, *args, check=check)


def run_git(wt, *args):
    return subprocess.run(["git", "-C", wt] + list(args), capture_output=True, text=True, env=fix_lane.env())


def rebase(scratch, step, args, resolved):
    """git rebase in scratch with rerere; continues past what rerere resolved.
    Raises Conflict with the unresolved files."""
    r = run_git(scratch, *RERERE, "rebase", *args)
    for _ in range(1000):
        resolved.update(RERERE_SAID.findall(r.stdout + r.stderr))
        if r.returncode == 0:
            return
        if not os.path.isdir(git(scratch, "rev-parse", "--git-path", "rebase-merge").strip()) and \
                not os.path.isdir(git(scratch, "rev-parse", "--git-path", "rebase-apply").strip()):
            raise fix_lane.Refused("git rebase: %s" % (r.stderr.strip() or r.stdout.strip()))
        unmerged = git(scratch, "diff", "--name-only", "--diff-filter=U").split()
        if unmerged:
            run_git(scratch, "rebase", "--abort")
            raise Conflict(step, unmerged)
        # A commit rerere's resolution (in this round) left empty: --continue
        # would refuse it. Any other stop with nothing staged is not ours to skip.
        empty = run_git(scratch, "diff", "--cached", "--quiet", "HEAD").returncode == 0
        if empty and not RERERE_SAID.search(r.stdout + r.stderr):
            run_git(scratch, "rebase", "--abort")
            raise fix_lane.Refused("git rebase stopped with nothing to commit: %s" % (r.stderr.strip() or r.stdout.strip()))
        r = run_git(scratch, *RERERE, "rebase", "--skip" if empty else "--continue")
    raise fix_lane.Refused("git rebase: does not end")


def by_hand(wt, old_base, onto, head):
    """The commands that meet, in the worktree, the conflicts do() meets in
    its scratch worktree: rerere then holds their resolutions for the next
    run. The same options as rebase()'s, so --continue records too, except
    for a commit the resolution leaves empty, which it drops unrecorded: so
    `git rerere` first. The worktree in full: `git -C .`, pasted in another
    folder, would rebase and reset that checkout."""
    wt = os.path.abspath(wt)

    def cmd(*args):
        return shlex.join(["git", "-C", wt] + list(args))
    return {"rebase": [cmd(*RERERE, "rebase", "--autosquash", old_base),
                       cmd(*RERERE, "rebase", "--onto", onto, old_base)],
            "continue": cmd(*RERERE, "rerere") + " && " + cmd(*RERERE, "rebase", "--continue"),
            "forget": cmd(*RERERE, "rerere", "forget"),
            "abort": cmd("rebase", "--abort"),
            "set_back": cmd("reset", "--keep", head)}


def changes(wt, a, b):
    """{file: the lines it adds and removes from a to b, without positions}.
    A binary file's entry is also its new blob; a mode change, its new mode.
    Paths come from git's -z list (a path may hold spaces)."""
    out = {}
    names = [n for n in git(wt, "diff", "--name-only", "-z", "--no-renames", a, b).split("\0") if n]
    for name in names:
        lines, header, blob = [], True, "blob ?"
        for line in git(wt, "diff", "-U0", "--no-color", "--no-renames", "--no-ext-diff", "--full-index", a, b,
                        "--", ":(literal)" + name).splitlines():
            if line.startswith("@@"):
                header = False
            elif header:
                if line.startswith(("new mode ", "new file mode ", "deleted file mode ")):
                    lines.append(line)
                elif line.startswith("index "):
                    blob = "blob " + line.split()[1].split("..")[1]
                elif line.startswith("Binary files "):
                    lines.append(blob)
            elif line[:1] in "+-":
                lines.append(line)
        out[name] = lines
    return out


def patch_id(wt, c):
    p = subprocess.run(["git", "-C", wt, "show", "--no-color", "--no-ext-diff", "--format=", c], capture_output=True, env=fix_lane.env())
    r = subprocess.run(["git", "-C", wt, "patch-id", "--stable"], input=p.stdout, capture_output=True, env=fix_lane.env())
    return (r.stdout.split() or [b""])[0]


def doc_tests(scratch, c):
    """The commands CI's docs job runs for commit c alone, or None when c is
    not docs-only or docs-only.sh can't say. The script and its list are
    c's own, as rebased: the branch's old ones may not fit the tests there."""
    try:
        p = subprocess.run([os.path.join(scratch, DOCS_ONLY), c + "^", c], cwd=scratch, capture_output=True, text=True, env=fix_lane.env())
    except OSError:
        return None
    lines = p.stdout.splitlines()
    if p.returncode != 0 or lines[:1] != ["true"]:
        return None
    # -count=1: archtest lists its files with git ls-files, which the test
    # cache does not track (mark-ready.sh runs it so too).
    return [["go", "test", "-count=1", "./internal/archtest"]] + [["sh", "-c", line] for line in lines[1:]]


def go_test(scratch, commits, wt, onto):
    """The tests of each commit, oldest first; returns (rows, failure or None).
    A docs-only commit gets doc_tests, unless it is the last or its parent
    is neither onto nor a commit that passed here; any other, go test ./...
    wt's own copy of a submodule may alone hold the commit its branch moved it to."""
    own = git(wt, "rev-parse", "--absolute-git-dir").strip()
    rows = [{"sha": c[:12], "subject": git(scratch, "log", "-1", "--no-show-signature", "--format=%s", c).strip(),
             "go_test": "not run"} for c in commits]
    good = git(scratch, "rev-parse", onto).strip()
    for i, c in enumerate(commits):
        git(scratch, "checkout", "-q", "--detach", c)
        fix_lane.submodules(scratch, also=[own])
        light = i < len(commits) - 1 and git(scratch, "rev-parse", c + "^").strip() == good
        docs = doc_tests(scratch, c) if light else None
        rows[i]["tests"] = "docs" if docs else "all"
        for cmd in docs or [["go", "test", "./..."]]:
            p = subprocess.run(cmd, cwd=scratch, capture_output=True, text=True, stdin=subprocess.DEVNULL, env=fold.go_env())
            rows[i]["go_test"] = "pass" if p.returncode == 0 else "fail"
            if p.returncode != 0:
                return rows, "\n".join((p.stdout + p.stderr).strip().splitlines()[-TAIL:])
        good = c
    return rows, None


def update_submodules(wt, scratch):
    """The moved worktree's submodules at the commits it now pins:
    "updated", or "failed: why", since the branch has moved by then and
    the caller's JSON must still be printed. The scratch worktree's own
    copy may be the only one with a commit go_test had to fetch. A fetch
    that hangs (a key agent nobody answers) is stopped at SUBMODULE_TIMEOUT."""
    try:
        try:
            fix_lane.submodules(wt, also=[git(scratch, "rev-parse", "--absolute-git-dir").strip()],
                                timeout=SUBMODULE_TIMEOUT)
        finally:
            worktree.reset_origins(wt)
    except (fix_lane.Refused, worktree.Refused, OSError) as e:
        print("rebase.py: the branch was moved, but not its submodules: %s\nonce their URL can be reached, run: "
              "git -C %s submodule update --init" % (e, shlex.quote(os.path.abspath(wt))), file=sys.stderr)
        return "failed: %s" % e
    return "updated"


def carry_mark(wt, scratch, branch, old_base, old_head, onto, new_head):
    """The review mark replayed onto the rebased branch, or (None, why)."""
    ref = "refs/chain/reviewed/" + branch
    mark = git(wt, "rev-parse", "-q", "--verify", ref + "^{commit}", check=False).strip()
    if not mark:
        return None, "none"
    # Not necessarily on the branch: the fold writes the head the reviews
    # saw, before its autosquash. The preflight's rules: base below the
    # mark, and the same first commit (the brief's, or a PLAN row edit's
    # before it) after it.
    if run_git(wt, "merge-base", "--is-ancestor", old_base, mark).returncode != 0:
        return None, "kept: the mark is not on this branch since its base"
    old = git(wt, "rev-list", "--reverse", "%s..%s" % (old_base, mark)).split()
    new_first = git(wt, "rev-list", "--reverse", "%s..%s" % (onto, new_head)).split()[:1]
    if not old or not new_first or old[0] != git(wt, "rev-list", "--reverse", "%s..%s" % (old_base, old_head)).split()[0]:
        return None, "kept: the mark's first commit is not the branch's"
    if patch_id(wt, old[0]) != patch_id(wt, new_first[0]):
        return None, "kept: the branch's first commit changed"
    git(scratch, "checkout", "-q", "--detach", new_first[0])
    if len(old) > 1:
        r = run_git(scratch, "-c", "commit.gpgsign=false", "-c", "core.editor=true", "cherry-pick", "--allow-empty",
                    "--keep-redundant-commits", "%s..%s" % (old[0], mark))
        if r.returncode != 0:
            run_git(scratch, "cherry-pick", "--abort")
            return None, "kept: the commits up to the mark don't replay onto the new base"
    return git(scratch, "rev-parse", "HEAD").strip(), "carried"


def names_in(wt, commit):
    return [n for n in git(wt, "diff-tree", "--no-commit-id", "--name-only", "-r", "-z", "--no-renames", "--root",
                           commit).split("\0") if n]


def pre_build(wt, commit):
    """Whether a commit is one the planner makes before a slice's build:
    it changes docs/PLAN.md, docs/BACKLOG.md or its entries (the claim
    may rename or decide one the slice takes; any BACKLOG-only commit counts),
    the tech tree's data (its tests need new slice rows in it) or slice
    briefs and nothing else. Not a merge,
    not an empty commit, and not a fix brief (whose commit carries code,
    its red test)."""
    if len(git(wt, "rev-list", "--parents", "-n", "1", commit).split()) > 2:
        return False
    names = names_in(wt, commit)
    return bool(names) and all(n in (PLAN, TECHTREE) or entries.owns(BACKLOG, n) or (BRIEF.match(n) and not FIX_BRIEF.match(n)) for n in names)


def leading_pre_build(wt, commits):
    """The commits before the first one that is not pre_build."""
    for i, c in enumerate(commits):
        if not pre_build(wt, c):
            return commits[:i]
    return list(commits)


def pushed_part(wt, branch, head, onto):
    """With --pushed-brief yes: origin's head of the branch, fetched fresh,
    and how many of the branch's commits it holds. Refused on a fix branch,
    and unless they are all of the branch's leading pre-build commits
    (pre_build), none of them a fixup: the draft PR's claim, nothing built.
    (None, 0) when origin has no such branch; (head, 0) when it holds none
    of the branch's commits (a claim pushed before the first commit)."""
    remote = "refs/remotes/origin/" + branch
    if not git(wt, "ls-remote", "--heads", "origin", "refs/heads/" + branch).strip():
        return None, 0
    git(wt, "fetch", "-q", "origin", "+refs/heads/%s:%s" % (branch, remote))
    r = git(wt, "rev-parse", "--verify", remote + "^{commit}").strip()
    if run_git(wt, "merge-base", "--is-ancestor", r, head).returncode != 0:
        raise fix_lane.Refused("origin's %s (%s) is not on this branch: it holds commits HEAD doesn't; "
                               "rebase by hand" % (branch, r[:12]))
    base = git(wt, "merge-base", head, onto).strip()
    if any(FIX_BRIEF.match(n) for c in git(wt, "rev-list", "%s..%s" % (base, head)).split() for n in names_in(wt, c)):
        raise fix_lane.Refused("a fix branch stays unpushed until its fold (fix-brief): --pushed-brief yes is for "
                               "a slice's draft PR claim; rebase by hand")
    public = git(wt, "rev-list", "--reverse", "--topo-order", "%s..%s" % (base, r)).split()
    if git(wt, "rev-list", "--merges", "%s..%s" % (base, r)).strip():
        raise fix_lane.Refused("origin's %s holds a merge: merge main in %s"
                               % (branch, MERGE_WHEN))
    for c in public:
        if re.match(r"(fixup|squash|amend)! ", git(wt, "log", "-1", "--no-show-signature", "--format=%s", c)):
            raise fix_lane.Refused("origin's %s holds a fixup (%s): the fold would squash a pushed commit away; "
                                   "rebase by hand" % (branch, c[:12]))
    pre = leading_pre_build(wt, git(wt, "rev-list", "--reverse", "%s..%s" % (base, head)).split())
    if len(public) > len(pre):
        raise fix_lane.Refused("origin's %s holds a built commit (%s), not only the claim (PLAN, BACKLOG, techtree.json and brief edits): "
                               "merge main in %s" % (branch, public[len(pre)][:12], MERGE_WHEN))
    return r, len(public)


def do(wt, scratch, onto, fetch=True, accept_changed=False, dry_run=False, pushed_brief=False):
    if os.path.lexists(scratch):
        raise UsageError("%s exists" % scratch)
    if not REV.match(onto):
        raise UsageError("not a revision: %s" % onto)
    if git(wt, "status", "--porcelain").strip():
        raise fix_lane.Refused("the worktree has uncommitted changes")
    branch = git(wt, "branch", "--show-current").strip()
    if branch in ("", "main"):
        raise fix_lane.Refused("not on a slice or fix branch: %r" % branch)
    pushed = ("the branch was pushed (claimed, or its PR open): merge main in " + MERGE_WHEN + " "
              "(git merge origin/main)")
    pushed_hint = ("; if origin holds only its claim (PLAN, BACKLOG, techtree.json and brief edits; a slice claimed as a draft PR, nothing "
                   "built pushed), --pushed-brief yes")
    if pushed_brief and not fetch:
        raise UsageError("--pushed-brief yes asks origin fresh: not with --no-fetch")
    # An upstream of main (a worktree added from origin/main without
    # --no-track) is not the branch pushed; any other upstream is.
    u = run_git(wt, "rev-parse", "-q", "--verify", "--symbolic-full-name", "@{u}")
    if u.returncode == 0 and u.stdout.strip() not in ("refs/remotes/origin/main", "refs/heads/main"):
        raise fix_lane.Refused("the branch has an upstream (%s): %s; a slice's claim pushed with -u by mistake: "
                               "git branch --unset-upstream, then --pushed-brief yes" % (u.stdout.strip(), pushed))
    # Without a fetch, the remote-tracking ref is all there is to go on (it
    # may be stale: `git fetch --prune` drops one GitHub deleted).
    if not fetch and run_git(wt, "rev-parse", "-q", "--verify", "refs/remotes/origin/" + branch).returncode == 0:
        raise fix_lane.Refused(pushed + "; if it was deleted on origin, git fetch --prune first")
    if fetch:
        git(wt, "fetch", "-q", "origin", "main")
        # An upstream unset (as the slice-build preflight asks) doesn't unpush it.
        if not pushed_brief and git(wt, "ls-remote", "--heads", "origin", "refs/heads/" + branch).strip():
            raise fix_lane.Refused(pushed + pushed_hint)
    onto = git(wt, "rev-parse", "--verify", onto + "^{commit}").strip()
    head = git(wt, "rev-parse", "HEAD").strip()
    old_base = git(wt, "merge-base", head, onto).strip()
    remote_head, n_public = pushed_part(wt, branch, head, onto) if pushed_brief else (None, 0)
    out = {"verdict": "ok", "applied": False, "old_base": old_base, "old_head": head, "onto": onto, "new_head": None,
           "commits": [], "changed": [], "rerere": [], "range_diff": None, "mark": None, "submodules": None}
    if pushed_brief:
        out.update(remote_head=remote_head, push=None)
    os.makedirs(os.path.dirname(os.path.abspath(scratch)), exist_ok=True)
    git(wt, "worktree", "add", "-q", "--detach", scratch, head)
    resolved = set()
    try:
        try:
            rebase(scratch, "fold", ["--autosquash", old_base], resolved)
            folded = git(scratch, "rev-parse", "HEAD").strip()
            # The fold keeps HEAD's tree unless a resolution (rerere's)
            # changed it: those files count as changed too.
            in_fold = [n for n in git(scratch, "diff", "--name-only", "-z", "--no-renames", head, folded).split("\0") if n]
            rebase(scratch, "rebase", ["--onto", onto, old_base], resolved)
        except Conflict as c:
            out.update(verdict="conflict", step=c.step, files=c.files, rerere=sorted(resolved))
            if not dry_run:
                out["by_hand"] = by_hand(wt, old_base, onto, head)
            return out
        new = git(scratch, "rev-parse", "HEAD").strip()
        out["new_head"] = new
        out["rerere"] = sorted(resolved)
        before, after = changes(scratch, old_base, folded), changes(scratch, onto, new)
        out["changed"] = sorted({f for f in set(before) | set(after) if before.get(f) != after.get(f)} | set(in_fold))
        rd = git(scratch, "range-diff", "--no-color", "%s..%s" % (old_base, folded), "%s..%s" % (onto, new))
        marks = [m.group(1) for m in map(RANGE_LINE.match, rd.splitlines()) if m]
        out["range_diff"] = "same" if marks and all(m == "=" for m in marks) else "differs"
        commits = git(scratch, "rev-list", "--reverse", "%s..%s" % (onto, new)).split()
        push = None
        if n_public:
            # The pushed commits' rebased counterparts, by position: only
            # while the fold and the rebase kept each of them pre-build (a
            # fixup squashed into one may bring code) and kept every one
            # of them, in order (one main already made is dropped, and
            # the position means nothing). A later commit main made may
            # go: a BACKLOG-only commit after the claim is pre-build too.
            def subjects(cs):
                return [git(scratch, "log", "-1", "--format=%s", c).strip() for c in cs]
            pushed = git(scratch, "rev-list", "--reverse", "%s..%s" % (old_base, folded)).split()[:n_public]
            if subjects(commits[:n_public]) != subjects(pushed):
                raise fix_lane.Refused("the rebase dropped or merged a pushed pre-build commit (main made the same "
                                       "change?): which commit stands for origin's head is unclear; rebase by hand")
            if len(commits) < n_public or not all(pre_build(scratch, c) for c in commits[:n_public]):
                raise fix_lane.Refused("after the fold, origin's commits are not only the claim (PLAN, BACKLOG, techtree.json and brief edits) "
                                       "(a fixup brought other files into one): rebase by hand")
            push = "git push --force-with-lease=%s:%s origin %s:%s" % (
                shlex.quote("refs/heads/" + branch), remote_head, commits[n_public - 1], shlex.quote("refs/heads/" + branch))
        # The pin, what fix_lane.py move takes as --brief-commit: the last
        # of the unbroken run of commits that change a brief, from the
        # first one (a PLAN row edit may come before it, in a commit of its
        # own). The run ends at the first commit that changes no brief: a
        # brief change after it (a correction after the build, #430) is
        # not the pin, and runs go test like any commit.
        def changed(c):
            return git(scratch, "diff-tree", "--no-commit-id", "--name-only", "-r", "--no-renames", c).split()
        touch = [c for c in commits if any(BRIEF.match(f) for f in changed(c))]
        late = []
        if touch:
            i = commits.index(touch[0])
            n = next((k for k, c in enumerate(touch) if c != commits[i + k]), len(touch))
            touch, late = touch[:n], touch[n:]
        out["brief_commit"] = touch[-1] if touch else None
        # A fix whose brief commits still carry its reproducing test: they
        # (from the one that adds the fix brief through the pin) are red on
        # purpose (fix_lane.py red, at the pin), every later one passes.
        first = touch[0] if touch else None
        briefs = [f for f in git(scratch, "diff", "--name-only", "--no-renames", "--diff-filter=A",
                                 first + "^", first).split() if FIX_BRIEF.match(f)] if first else []
        carried = bool(briefs) and fix_lane.carries_test(scratch, first + "^", touch[-1])
        # A fix brief changed after the run must not change its reproducing
        # test: the red check runs the tests the pin's brief names, at the
        # pin, so a changed test would never be seen red. Such a change is
        # replayed onto the brief commits (slice-brief, step 4) instead.
        if carried:
            named = brief_tests(git(scratch, "show", "%s:%s" % (touch[-1], briefs[0])))
            for c in late:
                files = changed(c)
                if any(f.endswith("_test.go") or "testdata/" in f for f in files) or (
                        briefs[0] in files and brief_tests(git(scratch, "show", "%s:%s" % (c, briefs[0]))) != named):
                    raise fix_lane.Refused("%s changes the reproducing test after the build: replay it onto the brief "
                                           "commits (slice-brief, step 4)" % c[:12])
        if briefs and not carried:
            out["red"] = "moved"
        red_range = commits[commits.index(first):commits.index(touch[-1]) + 1] if carried else []
        tested = [c for c in commits if c not in red_range]
        as_tested = tested
        built = carried and commits[-1] != touch[-1]
        if built and fix_lane.check_brief().parse(git(scratch, "show", "%s:%s" % (touch[-1], briefs[0])))["bugs"]:
            try:
                moved, _ = fix_lane.split(scratch, onto, commits, touch[-1], briefs[0], sign=False)
            except fix_lane.BatchRefused as e:
                # The branch's to mend, so a verdict and not exit 2.
                out.update(verdict="fail", go_test=str(e))
                return out
            as_tested = [m for m, c in zip(moved, commits) if c not in red_range]
        out["commits"], failure = go_test(scratch, as_tested, wt, onto)
        for row, c in zip(out["commits"], tested):
            row["sha"] = c[:12]
        if failure is not None:
            out.update(verdict="fail", go_test=failure)
            return out
        if carried:
            pin = touch[-1]
            text = git(scratch, "show", "%s:%s" % (pin, briefs[0]))
            tests = brief_tests(text)
            if not tests:
                raise fix_lane.Refused("%s names no reproducing test" % briefs[0])
            git(scratch, "checkout", "-q", "--detach", pin)
            v, bad, tail = fix_lane.red_at(scratch, onto, pin, tests, fix_lane.check_brief().parse(text)["bugs"])
            out["red"] = {t: fix_lane.HOW[v[t]] for t in tests}
            for i, c in enumerate(red_range):
                out["commits"].insert(commits.index(first) + i, {
                    "sha": c[:12], "subject": git(scratch, "log", "-1", "--no-show-signature", "--format=%s", c).strip(),
                    "go_test": "red" if bad is None else "not red"})
            if bad is not None:
                out.update(verdict="not_red", go_test=tail)
                return out
        if out["changed"] and not accept_changed:
            out["verdict"] = "changed"
            return out
        mark, why = (None, "kept: range-diff differs") if out["range_diff"] != "same" else \
            carry_mark(wt, scratch, branch, old_base, head, onto, new)
        out["mark"] = why
        if dry_run:
            return out
        if git(wt, "rev-parse", "HEAD").strip() != head or git(wt, "status", "--porcelain").strip():
            raise fix_lane.Refused("the worktree moved while the rebase ran")
        git(wt, "reset", "-q", "--keep", new)
        out["applied"] = True
        if pushed_brief:
            out["push"] = push  # only now: an unapplied run's commits are not the branch's
        if mark:
            git(wt, "update-ref", "refs/chain/reviewed/" + branch, mark)
            out["mark"] = "carried " + mark[:12]
        out["submodules"] = update_submodules(wt, scratch)  # last: it may need the network
        return out
    finally:
        git(wt, "worktree", "remove", "--force", scratch, check=False)
        shutil.rmtree(scratch, ignore_errors=True)
        git(wt, "worktree", "prune", check=False)


def main(argv):
    opts = {}
    it = iter(argv[1:])
    for k in it:
        if k not in ("--worktree", "--scratch", "--onto", "--no-fetch", "--accept-changed", "--dry-run",
                     "--pushed-brief") or k in opts:
            print("rebase.py: unknown or repeated option %s" % k, file=sys.stderr)
            print(__doc__, file=sys.stderr)
            return 2
        v = next(it, None)
        if v is None:
            print("rebase.py: %s needs a value" % k, file=sys.stderr)
            return 2
        opts[k] = v
    if any(k not in opts for k in ("--worktree", "--scratch")):
        print("rebase.py: --worktree and --scratch are required", file=sys.stderr)
        return 2
    for k in ("--no-fetch", "--accept-changed", "--dry-run", "--pushed-brief"):
        if opts.get(k, "yes") != "yes":
            print("rebase.py: %s takes yes" % k, file=sys.stderr)
            return 2
    try:
        out = do(opts["--worktree"], opts["--scratch"], opts.get("--onto", "origin/main"), "--no-fetch" not in opts,
                 "--accept-changed" in opts, "--dry-run" in opts, "--pushed-brief" in opts)
    except (UsageError, fix_lane.UsageError, fix_lane.Refused) as e:
        print("rebase.py: %s" % e, file=sys.stderr)
        return 2
    print(json.dumps(out, indent=1))
    return 0 if out["verdict"] == "ok" else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv))
