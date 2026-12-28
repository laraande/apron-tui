#!/usr/bin/env python3
"""The red-test rule of the fix lane (docs/PROCESS.md, "Fixes").

Usage:
  fix_lane.py red --input DIR/input.json --scratch DIR [--moved-ok yes]
  fix_lane.py move --worktree DIR --base REV --brief-commit REV --brief docs/briefs/fix-<slug>.md

A fix's reproducing test is committed red with its brief (the brief
commit), so the run can prove it fails before the fix; at the fold it
moves into the fix's commit, so that every commit of the PR passes `go
test`.

red (the removed slice-build chain's preflight ran it, on an input its
check_validation.py prepared; nothing writes that input now): checks out
the brief commit of a prepared input in a scratch worktree under --scratch, runs
the brief's reproducing tests there (the `TestX` names of its Reproducing
test section, from checklist.json), and requires each to fail, or its
package not to build (a test of an API the fix adds; only the package
that holds it counts). Prints one `RED <test>: <how>` line per test and
`RED=ok`, and removes the scratch worktree. Exit 1 when a test passes or
doesn't run. With --moved-ok yes (a resume after the fold), a brief
commit that carries no test any more (move ran) prints `RED=moved`: the
earlier run proved it red.

move (the fold, after autosquash): rewrites the commits from base through
the brief commit without the test files they add (each set back to base),
and keeps every later commit's tree as it is: the test lands in the first
commit after the brief commit (the builder's fix commit) and HEAD's tree
does not change. A batch (a brief whose Reproducing test section has a
`### Bug <n>: "<BACKLOG title>"` heading per bug) has one fix commit per
bug: each bug's test files land in the commit that removes that bug's
BACKLOG entry, a file under docs/backlog/ (when none does, the first that changes it: one
closed in part), and every commit before it has them as base does. A file
belongs to the bug whose test it declares, else to the one whose part of
the brief names it or, failing that, its nearest folder, else it goes with
the first bug fixed. Then moves the branch to the new head. Prints the new
brief commit's SHA. A branch with nothing to move (already moved) is left
as is, and its brief commit printed. Exit 1 when the branch can't be
rewritten (a merge, no commit after the brief, a commit before it; in a
batch a file two bugs share, a bug whose entry BACKLOG doesn't have or no
commit removes, or one commit for two bugs).

Exit 2 on a usage error. Standard library only.
"""

import importlib.util
import json
import os
import re
import shutil
import signal
import subprocess
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import entries  # noqa: E402

REV = re.compile(r"^[0-9A-Za-z][0-9A-Za-z._/~^-]*$")
TEST = re.compile(r"^Test[A-Z0-9_]\w*$")
ZERO = "0" * 40
BACKLOG = "docs/BACKLOG.md"
# go test's own limit for one package's tests, builds not counted: a
# reproducing test may be red because it hangs.
RED_TIMEOUT = "120s"

# Holds a submodule's commit in its clone while submodules() updates it.
PIN_REF = "refs/fix-lane/pin"


class UsageError(Exception):
    pass


class Refused(Exception):
    pass


class BatchRefused(Refused):
    """The brief or the commits of a batch can't be told apart by bug: the
    branch's to mend, unlike a git command that failed."""


class TimedOut(Refused):
    """submodules passed its timeout."""


def env():
    """The environment without GIT_* (memory: rebase --exec sets GIT_DIR)."""
    return {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}


def submodules(checkout, also=(), timeout=None):
    """git submodule update --init in a checkout, from the
    repository's own copy of each submodule (<common git dir>/modules/<name>)
    where it has one: the shared config may point the submodule at GitHub
    over SSH, which fails when the agent refuses (memory, 2026-12-10).
    also: more git dirs whose modules/<name> may hold a copy (a linked
    worktree's own, where a submodule bumped there has its commit); the
    first copy that holds the commit the checkout needs is used, else the
    first that exists. A local copy without the commit needed falls back
    to the configured URL.
    A clone the checkout already has (a branch's worktree, rebase.py) is
    given the commit from that copy first: git fetches a missing one from
    the clone's own origin, not from the URL set here.
    The clone keeps the local copy as origin: fine for a scratch checkout;
    worktree.py and rebase.py, which also call it for branch worktrees,
    point origin back at the .gitmodules URL afterwards
    (worktree.reset_origins).
    timeout (seconds, the caller's time left: fold.py
    rehearse; rebase.py): the fetch into a clone already there and the two
    `submodule update` runs, the ones that copy objects, share it; each
    runs in its own process group, killed with it once the time is up,
    and TimedOut is raised (an interrupt, which no longer reaches that
    group, kills it too and is raised as it is). The other git commands
    copy nothing. Without it these run in this process group, as before
    (worktree.py: an SSH passphrase prompt needs the terminal)."""
    end = None if timeout is None else time.monotonic() + timeout
    common = os.path.abspath(os.path.join(checkout, git(checkout, "rev-parse", "--git-common-dir").strip()))
    urls, local_ones, given = [], [], []
    # -z: "submodule.<name>.path\n<path>\0", a name may hold spaces
    for entry in git(checkout, "config", "-z", "-f", ".gitmodules", "--get-regexp", r"^submodule\..*\.path$", check=False).split("\0"):
        key, _, path = entry.partition("\n")
        if not key:
            continue
        name = key[len("submodule."):-len(".path")]
        copies = [d for d in [os.path.join(g, "modules", name) for g in list(also) + [common]] if os.path.isdir(d)]
        if not copies:
            continue
        # The commit the checkout pins: ls-tree prints "<mode> commit <sha>\t<path>".
        pin = git(checkout, "ls-tree", "HEAD", "--", path, check=False).split()
        sha = pin[2] if len(pin) > 2 and pin[1] == "commit" else ""
        has = [d for d in copies if sha and subprocess.run(["git", "-C", d, "cat-file", "-e", sha + "^{commit}"],
                                                           capture_output=True, env=env()).returncode == 0]
        local = (has or copies)[0]
        urls += ["-c", "submodule.%s.url=%s" % (name, local)]
        local_ones.append((name, path))
        clone = os.path.join(checkout, path)
        if has and os.path.exists(os.path.join(clone, ".git")):
            given.append((clone, local, sha))
    try:
        for clone, local, sha in given:
            # Under a ref: git also fetches a commit that no ref reaches.
            # A failure is left to the updates, which ask the URL.
            update(clone, ["fetch", "-q", "--no-tags", "--no-recurse-submodules", local, "+%s:%s" % (sha, PIN_REF)], end)
        update_twice(checkout, urls, local_ones, end)
    finally:
        for clone, _, _ in given:  # after a success its HEAD keeps the commit
            git(clone, "update-ref", "-d", PIN_REF, check=False)


def update_twice(checkout, urls, local_ones, end):
    """submodules()' update: from the local copies (urls, the -c options
    that name them), then, when that fails, from the configured URLs."""
    if urls and update(checkout, [*urls, "submodule", "update", "-q", "--init"], end)[0] == 0:
        return
    # The failed try left clones whose origin is the local copy: point
    # each at the configured URL, in the clone only (git submodule sync
    # would write the shared config every worktree reads).
    for name, path in local_ones:
        clone = os.path.join(checkout, path)
        if not os.path.exists(os.path.join(clone, ".git")):
            continue
        url = git(checkout, "config", "--get", "submodule.%s.url" % name, check=False).strip() or \
            git(checkout, "config", "-f", ".gitmodules", "--get", "submodule.%s.url" % name, check=False).strip()
        if url:
            git(clone, "remote", "set-url", "origin", url)
    code, out = update(checkout, ["submodule", "update", "-q", "--init"], end)
    if code != 0:
        raise Refused("git submodule: %s" % out.strip())


def update(checkout, args, end):
    """Run git -c protocol.file.allow=always <args> in checkout; return (exit
    status, stderr or else stdout). end (time.monotonic(), or None): the
    command runs in its own process group, killed past end (TimedOut is
    raised) or on any other exception, an interrupt, which is raised
    again. Without end it shares the caller's group, which a Ctrl-C
    reaches whole; on an exception git alone is killed and waited for
    (not its output, which its children may hold open), as subprocess.run
    does."""
    argv = ["git", "-C", checkout, "-c", "protocol.file.allow=always"] + list(args)
    left = None if end is None else end - time.monotonic()
    if left is not None and left <= 0:
        raise TimedOut("git submodule: past the deadline, not run")
    # errors="replace": git's messages may not be UTF-8; a problem line, never a traceback.
    p = subprocess.Popen(argv, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, errors="replace", env=env(),
                         start_new_session=end is not None)
    try:
        out, err = p.communicate(timeout=left)
    except BaseException as e:
        if end is None:
            p.kill()
            p.wait()
            raise
        # A timeout, or an interrupt (Ctrl-C), which reaches only the
        # caller's group: the clone would outlive the scratch checkout.
        try:
            os.killpg(p.pid, signal.SIGKILL)
        except (ProcessLookupError, PermissionError):
            pass  # it ended between the timeout and the kill
        p.communicate()
        if isinstance(e, subprocess.TimeoutExpired):
            raise TimedOut("git submodule: past the deadline, killed")
        raise
    return p.returncode, err or out


def git(wt, *args, extra_env=None, check=True):
    e = env()
    e.update(extra_env or {})
    r = subprocess.run(["git", "-C", wt] + list(args), capture_output=True, text=True, env=e)
    if check and r.returncode != 0:
        raise Refused("git %s: %s" % (args[0], r.stderr.strip() or r.stdout.strip()))
    return r.stdout


# ---- red ------------------------------------------------------------------------

def verdicts(output, tests, pkgs=None):
    """Each test's result in `go test -v` output: fail, build, pass or none.
    A build failure counts only in a package that holds the test (pkgs:
    test -> import paths). A test still running when go test's timeout
    ended its package fails: Go lists it, without a `--- FAIL` line."""
    pkgs = pkgs or {}
    hung = "".join(re.findall(r"(?m)^panic: test timed out after .*\n\s+running tests:\n((?:\t\t.*\n)*)", output))
    out = {}
    for t in tests:
        built = any(re.search(r"(?m)^FAIL\s+%s\s+\[(?:build|setup) failed\]" % re.escape(p), output)
                    for p in pkgs.get(t, []))
        if (re.search(r"(?m)^\s*--- FAIL: %s(?:\s|$)" % re.escape(t), output)
                or re.search(r"(?m)^\t\t%s[/ ]" % re.escape(t), hung)):
            out[t] = "fail"
        elif re.search(r"(?m)^\s*--- PASS: %s(?:\s|$)" % re.escape(t), output):
            out[t] = "pass"
        elif re.search(r"(?m)^\s*--- SKIP: %s(?:\s|$)" % re.escape(t), output):
            out[t] = "skip"
        elif built:
            out[t] = "build"
        else:
            out[t] = "none"
    return out


def packages(wt, tests):
    """The import paths of the packages whose _test.go files declare each test."""
    module = None
    try:
        with open(os.path.join(wt, "go.mod"), encoding="utf-8") as f:
            m = re.search(r"(?m)^module\s+(\S+)", f.read())
            module = m.group(1) if m else None
    except OSError:
        pass
    out = {}
    for t in tests:
        files = git(wt, "grep", "-l", "-E", r"^func %s\(" % t, "--", "*_test.go", check=False).split("\n")
        dirs = sorted({os.path.dirname(f) for f in files if f})
        out[t] = [module + ("/" + d if d else "") for d in dirs] if module else []
    return out


def carries_test(wt, base, pin):
    return any(p and not p.startswith("docs/briefs/")
               for p in git(wt, "diff", "-z", "--name-only", "--no-renames", base, pin).split("\0"))


def red(input_path, scratch, moved_ok=False):
    with open(input_path, encoding="utf-8") as f:
        inp = json.load(f)
    with open(inp["checklist"], encoding="utf-8") as f:
        brief = json.load(f)
    if brief.get("kind") != "fix":
        raise UsageError("the brief is not a fix brief (kind %r)" % brief.get("kind"))
    tests = brief.get("tests") or []
    if not tests or not all(TEST.match(t) for t in tests):
        raise UsageError("the brief names no reproducing test: %r" % tests)
    wt, pin = inp["worktree"], inp["brief_commit"]
    if not carries_test(wt, inp["base"], pin):
        if moved_ok:
            # Moved, not missing: each test is on the branch at HEAD.
            gone = [t for t in tests if not git(wt, "grep", "-l", "-E", r"^func %s\(" % t, "HEAD", "--", "*_test.go", check=False).strip()]
            if gone:
                raise Refused("the brief commit carries no test, and HEAD has no %s" % ", ".join(gone))
            print("RED=moved")
            return
        raise Refused("the brief commit %s carries no test: the reproducing test is committed red with the brief" % pin[:12])
    if os.path.exists(scratch):
        raise UsageError("%s exists" % scratch)
    os.makedirs(os.path.dirname(scratch), exist_ok=True)
    git(wt, "worktree", "add", "-q", "--detach", scratch, pin)
    try:
        v, bad, tail = red_at(scratch, inp["base"], pin, tests, brief.get("bugs"))
    finally:
        git(wt, "worktree", "remove", "--force", scratch, check=False)
        shutil.rmtree(scratch, ignore_errors=True)
    for t in tests:
        print("RED %s: %s at %s" % (t, HOW[v[t]], pin[:12]))
    if bad is not None:
        raise Refused("not red at the brief commit: %s\n%s" % (", ".join(bad) or "go test passed", tail))
    print("RED=ok")


HOW = {"fail": "fails", "build": "its package does not build", "pass": "PASSES", "skip": "is SKIPPED", "none": "did not run"}


def red_in(checkout, tests):
    """Runs the reproducing tests in a checkout as it is. Returns (verdicts, the tests not red or None
    when all are, the output's tail): red is each failing (one that hangs
    past RED_TIMEOUT too), or its package not building."""
    submodules(checkout)
    pkgs = packages(checkout, tests)
    # A test may print any bytes.
    r = subprocess.run(["go", "test", "-count=1", "-v", "-timeout", RED_TIMEOUT, "-run", "^(%s)$" % "|".join(tests), "./..."],
                       cwd=checkout, capture_output=True, text=True, encoding="utf-8", errors="replace", env=env())
    output = r.stdout + r.stderr
    v = verdicts(output, tests, pkgs)
    bad = [t for t in tests if v[t] not in ("fail", "build")]
    return v, (bad if bad or r.returncode == 0 else None), "\n".join(output.strip().splitlines()[-20:])


def red_at(checkout, base, pin, tests, bugs):
    """red_in for a brief commit pin checked out in a scratch checkout (also
    rebase.py's, at a rebased brief commit, and check_brief.py --staged's,
    at the commit about to be made). A batch's bugs run one at a time, with
    the other bugs' files as base has them: one test that doesn't build
    would make every test of its package count as red. Resets the
    checkout to pin after each."""
    if not bugs:
        return red_in(checkout, tests)
    files = bug_files(checkout, base, pin, bugs)
    v, bad, tails = {}, [], []
    for g in bugs:
        for p, n in files.items():
            if n in (None, g["n"]):
                continue
            if git(checkout, "ls-tree", base, "--", p).strip():
                git(checkout, "checkout", "-q", base, "--", p)
            elif os.path.lexists(os.path.join(checkout, p)):
                os.remove(os.path.join(checkout, p))
        got, not_red, tail = red_in(checkout, g["tests"])
        git(checkout, "reset", "-q", "--hard", pin)
        v.update(got)
        if not_red is not None:
            bad += not_red
            tails.append(tail)
    return v, (bad if tails else None), "\n".join(tails)


# ---- move -----------------------------------------------------------------------

def check_brief():
    """The check_brief.py module, loaded where a brief or BACKLOG is read
    (it loads this file for its --staged checks)."""
    path = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "skills", "slice-brief", "check_brief.py")
    spec = importlib.util.spec_from_file_location("check_brief", path)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


def red_files(wt, base, pin):
    """The files outside docs/briefs/ that differ from base at the brief commit."""
    return sorted(p for p in git(wt, "diff", "-z", "--name-only", "--no-renames", base, pin).split("\0")
                  if p and not p.startswith("docs/briefs/"))


def bug_files(wt, base, pin, bugs):
    """Which bug of a batch (check_brief.py's bugs) each red file at the
    brief commit belongs to: the one whose test it declares, else the one
    whose part of the brief names it or, failing that, its nearest folder,
    else None (a helper no bug names). Refused for a file two bugs share."""
    out = {}
    for p in red_files(wt, base, pin):
        # A file the brief commit deletes has no text there.
        text = git(wt, "show", "%s:%s" % (pin, p), check=False) if p.endswith("_test.go") else ""
        own = [g["n"] for g in bugs if any(re.search(r"(?m)^func %s\(" % re.escape(t), text) for t in g["tests"])]
        what = "holds the tests of"
        if not own:
            near = {g["n"]: max((len(q) for q in g["paths"] if p == q or p.startswith(q + "/")), default=0) for g in bugs}
            own = [n for n, size in near.items() if size and size == max(near.values())]
            what = "is named under"
        if len(own) > 1:
            raise BatchRefused("%s %s bugs %s: each bug of a batch has its red tests in files of its own"
                          % (p, what, " and ".join(map(str, own))))
        out[p] = own[0] if own else None
    return out


def backlog_at(wt, commit):
    """The whole text of the backlog at a commit (entries.py); "" without one."""
    return entries.rev_text(lambda *args: git(wt, *args, check=False), commit, BACKLOG)


def bug_entries(wt, commit, bugs):
    """The text of each bug's BACKLOG entry at a commit (its lines),
    by the bug's number. Refused for a bug whose entry isn't there."""
    listed = dict(check_brief().backlog_entries(backlog_at(wt, commit)))
    for g in bugs:
        if g["title"] not in listed:
            raise BatchRefused("bug %d: docs/BACKLOG.md has no entry \"%s\" at the brief commit: a wrong title, or main closed or "
                               "renamed it; the planner corrects the brief, or takes the bug out of it" % (g["n"], g["title"]))
    return {g["n"]: listed[g["title"]] for g in bugs}


def bug_commits(wt, pin, later, bugs):
    """The commit of later (the ones after the brief commit, oldest first)
    that fixes each bug, by the bug's number: the first that removes its
    BACKLOG entry, else the first that changes it (one closed in part; an
    earlier bug's commit may reword an entry that a later one removes).
    Refused when a bug has none, or two bugs have the same one."""
    was = bug_entries(wt, pin, bugs)
    cb = check_brief()
    removed, changed = {}, {}
    for c in later:
        if not any(entries.owns(BACKLOG, p) for p in
                   git(wt, "diff-tree", "-z", "--no-commit-id", "--name-only", "-r", "--no-renames", c).split("\0")):
            continue
        listed = dict(cb.backlog_entries(backlog_at(wt, c)))
        for g in bugs:
            if g["title"] not in listed:
                removed.setdefault(g["n"], c)
            elif listed[g["title"]] != was[g["n"]]:
                changed.setdefault(g["n"], c)
    out = {**changed, **removed}
    for g in bugs:
        if g["n"] not in out:
            raise BatchRefused("bug %d: no commit after the brief commit removes or changes its BACKLOG entry \"%s\"; "
                               "each bug's fix commit does that" % (g["n"], g["title"]))
        same = [n for n in sorted(out) if out[n] == out[g["n"]]]
        if len(same) > 1:
            raise BatchRefused("bugs %s: commit %s removes or changes the BACKLOG entry of each; "
                               "each bug has a fix commit of its own, which removes its own entry"
                               % (" and ".join(map(str, same)), out[g["n"]][:12]))
    return out


def split(wt, base, commits, pin, brief, sign=True):
    """The commits (oldest first, from base, none a merge) rewritten so that
    each red test of the brief commit pin arrives with the fix: for a
    brief of one bug in the first commit after pin, for a batch in its
    bug's (bug_files, bug_commits; a file of no bug in the first of
    those). A commit before that one has the file as base has it, and
    every other file as it was, so the last commit's tree is unchanged.
    Moves no ref. sign: sign them when commit.gpgsign is set (False for
    commits that are only tested). Returns (the new commits, [(bug number or None, its
    files, the index of the commit they go to)]); no move to make gives
    the commits as they are and an empty list."""
    at = commits.index(pin)
    moved = red_files(wt, base, pin)
    if not moved:
        return list(commits), []
    if at + 1 >= len(commits):
        raise Refused("no commit after the brief commit to carry the test")
    bugs = check_brief().parse(git(wt, "show", "%s:%s" % (pin, brief)))["bugs"]
    if bugs:
        fixed = {n: commits.index(c) for n, c in bug_commits(wt, pin, commits[at + 1:], bugs).items()}
        first = min(fixed, key=fixed.get)
        groups = {}
        for p, n in bug_files(wt, base, pin, bugs).items():
            groups.setdefault(first if n is None else n, []).append(p)
        moves = [(n, sorted(groups[n]), fixed[n]) for n in sorted(groups)]
    else:
        moves = [(None, moved, at + 1)]
    target = {p: i for _, ps, i in moves for p in ps}
    sign = sign and git(wt, "config", "--bool", "commit.gpgsign", check=False).strip() == "true"
    index = os.path.join(git(wt, "rev-parse", "--absolute-git-dir").strip(), "fix-lane-index")
    at_base = {}
    for p in moved:
        entry = git(wt, "ls-tree", base, "--", p).strip()
        at_base[p] = entry.split("\t", 1)[0].split() if entry else None
    parent = base
    new = []
    try:
        for i, c in enumerate(commits):
            tree = git(wt, "rev-parse", c + "^{tree}").strip()
            early = [p for p in moved if i < target[p]]
            if early:
                ie = {"GIT_INDEX_FILE": index}
                git(wt, "read-tree", tree, extra_env=ie)
                # -z: a path as git gave it, unquoted.
                info = "".join(
                    ("%s %s\t%s\0" % (e[0], e[2], p)) if e else ("0 %s\t%s\0" % (ZERO, p))
                    for p, e in ((p, at_base[p]) for p in early))
                r = subprocess.run(["git", "-C", wt, "update-index", "-z", "--index-info"], input=info, text=True,
                                   capture_output=True, env=dict(env(), **ie))
                if r.returncode != 0:
                    raise Refused("git update-index: " + r.stderr.strip())
                tree = git(wt, "write-tree", extra_env=ie).strip()
            # The author and the message exactly, as bytes, from the commit
            # object (git log may print a signature check first): the
            # message is after the headers (a signature's lines are
            # continuation lines, never blank).
            raw = subprocess.run(["git", "-C", wt, "cat-file", "commit", c], capture_output=True, check=True, env=env()).stdout
            headers, msg = raw.split(b"\n\n", 1)
            am = re.search(rb"(?m)^author (.*) <([^>\n]*)> ([0-9]+ [+-][0-9]{4})$", headers)
            if not am:
                raise Refused("commit %s: no author header" % c[:12])
            name, email, date = (x.decode("utf-8", "surrogateescape") for x in am.groups())
            args = ["commit-tree", tree, "-p", parent] + (["-S"] if sign else [])
            e = dict(env(), GIT_AUTHOR_NAME=name, GIT_AUTHOR_EMAIL=email, GIT_AUTHOR_DATE=date)
            r = subprocess.run(["git", "-C", wt] + args, input=msg, capture_output=True, env=e)
            if r.returncode != 0:
                raise Refused("git commit-tree: " + r.stderr.decode("utf-8", "replace").strip())
            parent = r.stdout.decode().strip()
            new.append(parent)
    finally:
        if os.path.exists(index):
            os.remove(index)
    if git(wt, "rev-parse", parent + "^{tree}").strip() != git(wt, "rev-parse", commits[-1] + "^{tree}").strip():
        raise Refused("the rewritten head's tree differs from HEAD's")
    return new, moves


def move(wt, base, pin, brief):
    for r in (base, pin):
        if not REV.match(r):
            raise UsageError("not a revision: %r" % r)
    if not re.fullmatch(r"docs/briefs/fix-[a-z0-9-]+\.md", brief):
        raise UsageError("--brief: docs/briefs/fix-<slug>.md")
    if git(wt, "status", "--porcelain").strip():
        raise Refused("the worktree has uncommitted changes")
    branch = git(wt, "symbolic-ref", "-q", "HEAD").strip()
    if not branch.startswith("refs/heads/"):
        raise Refused("not on a branch")
    base = git(wt, "rev-parse", "--verify", base + "^{commit}").strip()
    pin = git(wt, "rev-parse", "--verify", pin + "^{commit}").strip()
    head = git(wt, "rev-parse", "HEAD").strip()
    commits = []
    for line in git(wt, "rev-list", "--reverse", "--parents", "%s..%s" % (base, head)).splitlines():
        c, *parents = line.split()
        if len(parents) != 1:
            raise Refused("the merge %s: a fix branch has none" % c[:12])
        commits.append(c)
    if pin not in commits:
        raise Refused("the brief commit %s is not on the branch after base" % pin[:12])
    at = commits.index(pin)
    upto = commits[: at + 1]
    first = git(wt, "diff-tree", "--root", "--no-commit-id", "--name-only", "-r", "--no-renames", upto[0]).split("\n")
    if brief not in first:
        raise Refused("the branch's first commit %s is not the brief's: a fix branch starts with its brief" % upto[0][:12])
    new, moves = split(wt, base, commits, pin, brief)
    if not moves:
        print("nothing to move: the brief commit carries only the brief", file=sys.stderr)
        print(pin)
        return
    git(wt, "update-ref", "-m", "fix_lane.py move: the reproducing test into the fix commit", branch, new[-1], head)
    if git(wt, "status", "--porcelain").strip():
        raise Refused("the worktree is not clean after the move")
    for n, paths, i in moves:
        print("%smoved %s into %s" % ("" if n is None else "bug %d: " % n, ", ".join(paths), new[i][:12]), file=sys.stderr)
    print(new[at])


def main(argv):
    args = argv[1:]
    if not args or args[0] not in ("red", "move"):
        print(__doc__.strip().splitlines()[2], file=sys.stderr)
        return 2
    cmd, opts, rest = args[0], {}, args[1:]
    while rest:
        k = rest.pop(0)
        if not k.startswith("--") or not rest:
            print("usage: see fix_lane.py's docstring", file=sys.stderr)
            return 2
        opts[k[2:]] = rest.pop(0)
    need = ("input", "scratch") if cmd == "red" else ("worktree", "base", "brief-commit", "brief")
    moved_ok = opts.pop("moved-ok", None) if cmd == "red" else None
    if sorted(opts) != sorted(need) or moved_ok not in (None, "yes"):
        print("%s needs --%s" % (cmd, ", --".join(need)), file=sys.stderr)
        return 2
    try:
        if cmd == "red":
            red(opts["input"], opts["scratch"], moved_ok == "yes")
        else:
            move(opts["worktree"], opts["base"], opts["brief-commit"], opts["brief"])
    except UsageError as e:
        print("fix_lane.py %s: %s" % (cmd, e), file=sys.stderr)
        return 2
    except Refused as e:
        print("fix_lane.py %s: %s" % (cmd, e), file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
