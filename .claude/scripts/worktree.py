#!/usr/bin/env python3
"""Make a worktree of this repository, with its submodules, without the
network; say which session works in one; remove a branch's worktree once
its pull request has merged.

Usage:
  worktree.py add <branch> <dir>       a new branch from origin/main, no upstream, locked
  worktree.py scratch <dir> <rev>      a detached checkout of <rev>
  worktree.py claim <dir>              lock a worktree for this session, which goes on with its work
  worktree.py release <dir>            unlock it, when this session ends
  worktree.py locks                    each linked worktree, and who holds it
  worktree.py done <branch>            remove the branch's worktree and the branch
  worktree.py prune [--list]           offer each branch worktree done would remove, a gone session's lock aside

Run it from any checkout of the repository (the main one or a worktree);
a relative <dir> is taken from the current directory. Fetch first
(`git fetch origin`): `add` starts from origin/main as this checkout has it.

Each submodule is cloned from the repository's own copy
(<common git dir>/modules/<name>), so no credentials or URL rules are
needed; only a commit that copy lacks comes from the configured URL
(fix_lane.submodules). Then each clone's `origin` is set to the URL in
.gitmodules, so `git submodule update --remote` in the new worktree
still reaches GitHub. The shared config is never written.

`add` locks the new worktree (`git worktree lock`, the reason naming
the Claude Code session, CLAUDE_CODE_SESSION_ID, when there is one), so
no `done`, `prune` or `git worktree prune` removes it while its session
works there; the handoff skill unlocks it (`release`) when
the session ends, merged or not (the checks below still keep a worktree
whose PR is open or that holds work). `scratch` doesn't lock.

A later session that goes on in the worktree (pr-ready after a handoff)
takes the lock with `claim`, so that `locks`, which the session skills
read, shows the worktree as taken. `claim` and `release` leave a lock
alone, and exit 1, when another running session holds it, or when they
can't tell. A session that ends without handoff leaves its lock: `claim`
takes it over and `release` clears it once that session is gone,
`locks` names it, and `prune` offers the worktree for removal when it
passes every other check (maintain.py lists it).

Whether a session is gone is read from Claude Code's own records,
sessions/<pid>.json in its config folder (CLAUDE_CONFIG_DIR, or
~/.claude): running when one names the session's id and its process
exists, else gone. After /clear the record holds the new session's id,
so the old one is gone. The format is Claude Code's, not documented: when
a record can't be read, or they show no running session, or not this
one, nothing is known: no lock is taken over, and prune keeps the
worktree. A session on another machine, or under another config folder,
has no record here: it reads as gone, its lock can be taken over, and
`prune` offers its worktree. A session that crashed reads as
running while another process has its process id. A lock without a
session's id (made by hand) is a person's to clear.

Prints the new worktree's path. On a failure after the worktree was made
it is removed again (and, for add, its branch); what can't be removed is
named on stderr.

`done` and `prune` run from the main checkout, never a linked worktree
(whose copy of this script is a branch's) or a submodule, and `done`
never with a copy of this script inside the worktree it removes. A branch's worktree is
removed only when every check passes (`check`):
  - the newest pull request from this repository with the branch as its
    head has merged, asked of GitHub (`gh pr list`) at the time; when gh
    fails (no auth, a GH_TOKEN without access, no network) the check
    fails with gh's error;
  - the local branch tip is that PR's head commit, or GitHub says it is
    an earlier commit of it (`gh pr update-branch` adds a merge of main
    there only), so nothing is unpushed;
  - the tree and each submodule have no changes, untracked files counted
    (and a submodule at a commit other than the one recorded);
  - the worktree is not locked (a locked one is not probed at all: no
    gh, no `git status`). `prune`, which asks first, lets a lock pass
    whose session is gone, and its question names that session; `done`
    doesn't ask, so it refuses that lock too.
Every `git status` runs with --no-optional-locks, so it never takes the
index lock of a tree another session works in. Ignored files are listed
before the remove: `--force`, which the submodule makes git need,
deletes them. Then the local branch is deleted.
`done` doesn't move the main checkout's `main`, since it can't tell
whether another session works there: it prints the `git -C <main
checkout> pull --ff-only` line when that checkout is on `main` and clean,
otherwise why not. A step that fails after the remove is named on stderr
with what is left. `prune` looks only at worktrees with a branch (never a
detached scratch checkout, nor the main checkout), offers each that
passes for removal, asking on the terminal (the question names the
ignored files it deletes; no terminal: nothing is removed), checks it
again after a yes (keeping it if anything changed, its ignored files
and its lock included, or if its session runs again; no `claim` comes
between the last look and the remove), and lists the others with why it
kept them; `--list` only lists (`maintain.py` shows the same, from `survey`). gh runs without
GH_TOKEN, on the keyring's sign-in, wherever it is called from.

Exit 1 when git refuses (a branch or directory that exists, a branch
already on origin, a rev that is no commit) or a check fails, or a step
after a remove fails; 2 on a usage error. Standard library only.
"""

import contextlib
import fcntl
import json
import os
import re
import shlex
import subprocess
import sys
from datetime import datetime, timezone

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import fix_lane  # noqa: E402
import printsafe  # noqa: E402

USAGE = ("usage: worktree.py add <branch> <dir> | worktree.py scratch <dir> <rev> | "
         "worktree.py claim <dir> | worktree.py release <dir> | worktree.py locks | "
         "worktree.py done <branch> | worktree.py prune [--list]")
HOLDER = re.compile(r"in use by Claude Code session ([A-Za-z0-9_-]+) since ")  # lock_reason's
SHOWN = 5  # paths named per kind in a reason


class UsageError(Exception):
    pass


class Refused(Exception):
    pass


def git(cwd, *args, check=True):
    r = subprocess.run(["git", "-C", cwd, *args], capture_output=True, text=True, env=fix_lane.env())
    if check and r.returncode != 0:
        raise Refused("git %s: %s" % (args[0], (r.stderr or r.stdout).strip()))
    return r


def gh(here, *args):
    """gh's stdout, run in `here` without GH_TOKEN; Refused with gh's own
    error when it fails."""
    try:
        env = {k: v for k, v in fix_lane.env().items() if k != "GH_TOKEN"}  # the keyring's sign-in, as make roi
        r = subprocess.run(["gh", *args], cwd=here, capture_output=True, text=True, env=env, timeout=60)
    except (OSError, subprocess.TimeoutExpired) as e:
        raise Refused("gh %s: %s" % (args[0], e))
    if r.returncode != 0:
        raise Refused("gh %s: %s" % (args[0], (r.stderr or r.stdout).strip() or "exit %d" % r.returncode))
    return r.stdout


def ask(question):
    """The user's answer on the terminal, or None when there is none."""
    if not sys.stdin.isatty():
        return None
    try:
        return input(question)
    except EOFError:
        return None


def reset_origins(wt):
    """Point each submodule clone's origin at its .gitmodules URL, in the
    clone only (git submodule sync would write the shared config)."""
    out = git(wt, "config", "-z", "-f", ".gitmodules", "--get-regexp", r"^submodule\..*\.path$", check=False).stdout
    for entry in out.split("\0"):  # -z: "submodule.<name>.path\n<path>\0"
        key, _, path = entry.partition("\n")
        if not key:
            continue
        name = key[len("submodule."):-len(".path")]
        url = git(wt, "config", "-f", ".gitmodules", "--get", "submodule.%s.url" % name, check=False).stdout.strip()
        clone = os.path.join(wt, path)
        if url and os.path.exists(os.path.join(clone, ".git")):
            git(clone, "remote", "set-url", "origin", url)


def make(here, form, a, b):
    """Make the worktree, fill its submodules, and return its path."""
    if form == "add":
        branch, wt = a, b
        if not branch or branch.startswith("-") or \
                git(here, "check-ref-format", "--branch", branch, check=False).returncode != 0:
            raise UsageError("not a branch name: %r" % branch)
        if git(here, "show-ref", "--verify", "--quiet", "refs/heads/" + branch, check=False).returncode == 0:
            raise Refused("branch %s exists" % branch)
        if git(here, "show-ref", "--verify", "--quiet", "refs/remotes/origin/" + branch, check=False).returncode == 0:
            # claimed elsewhere: a new branch from origin/main would diverge from it.
            # A branch deleted on GitHub (merged) stays here until a prune.
            raise Refused("branch %s exists on origin; if it was deleted there, "
                          "run git fetch --prune origin and try again" % branch)
        start = ["--no-track", "-b", branch]
        rev = "origin/main"
    else:
        wt, rev = a, b
        if not rev or rev.startswith("-"):
            raise UsageError("not a rev: %r" % rev)
        sha = git(here, "rev-parse", "--verify", "--quiet", rev + "^{commit}", check=False).stdout.strip()
        if not sha:
            raise Refused("not a commit: %s" % rev)
        start, rev = ["--detach"], sha
    wt = os.path.abspath(wt)
    if os.path.lexists(wt):
        raise Refused("%s exists" % wt)
    git(here, "worktree", "add", "-q", *start, "--", wt, rev)
    try:
        fix_lane.submodules(wt)
        reset_origins(wt)
        if form == "add":
            git(here, "worktree", "lock", "--reason", lock_reason("add", session_id()), wt)
    except BaseException:
        left = []
        if git(here, "worktree", "remove", "--force", wt, check=False).returncode != 0:
            left.append(wt)
        if form == "add" and git(here, "branch", "-D", branch, check=False).returncode != 0:
            left.append("branch " + branch)
        if left:
            print("worktree.py: could not remove %s; remove it by hand" % " and ".join(left), file=sys.stderr)
        raise
    return wt


def session_id():
    return os.environ.get("CLAUDE_CODE_SESSION_ID", "")


def lock_reason(how, sid):
    """The lock's text; `how` is the command that made it, which
    lane-guard.py reads (made_by)."""
    when = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%MZ")
    who = "Claude Code session %s" % sid if sid else "a session with no Claude Code session id"
    return "in use by %s since %s (worktree.py %s); unlock once it is gone" % (who, when, how)


def alive(pid):
    try:
        os.kill(pid, 0)
    except (OSError, OverflowError):  # another user's process too: these records are all this user's
        return False
    return True


def session_records():
    """({session id: its name} of the running Claude Code sessions, whether
    each record could be read), from Claude Code's records. One that can't
    be read counts unless the process its file is named after has ended."""
    folder = os.path.join(os.environ.get("CLAUDE_CONFIG_DIR") or os.path.expanduser("~/.claude"), "sessions")
    got, complete = {}, True
    try:
        names = os.listdir(folder)
    except OSError:
        return got, False
    for name in names:
        if not name.endswith(".json"):
            continue
        try:
            with open(os.path.join(folder, name), encoding="utf-8") as f:
                rec = json.load(f)
            sid, pid = rec["sessionId"], rec["pid"]
            if not isinstance(sid, str) or type(pid) is not int or pid <= 0:
                raise ValueError("not a session's record")
        except (OSError, ValueError, KeyError, TypeError):
            stem = name[:-len(".json")]
            if not re.fullmatch(r"[1-9][0-9]*", stem) or alive(int(stem)):
                complete = False
            continue
        if alive(pid):
            got[sid] = str(rec.get("name") or "")
    return got, complete


def running_sessions():
    """session_records' sessions; None when the records can't tell: one
    can't be read, none is running by them, or this session is missing."""
    got, complete = session_records()
    me = session_id()
    return got if complete and got and (not me or me in got) else None


def lock_state(entry):
    """Who holds an entry of worktrees: (state, words for a message). The
    state is None (not locked), "mine", "live" (another running session),
    "gone" (its session ended) or "unknown"."""
    if not entry["locked"]:
        return None, "not locked"
    m = HOLDER.match(entry["locked"])
    if not m:
        return "unknown", "locked, by whom is not known: %s" % printsafe.clean(entry["locked"], 200)
    sid = m.group(1)
    if sid == session_id():
        return "mine", "held by this session"
    running = running_sessions()
    if running is None:
        return "unknown", "locked by session %s; whether it still runs is not known" % sid
    if sid in running:
        return "live", "held by a running session, %s (session %s)" % (printsafe.clean(running[sid], 60) or "no name", sid)
    return "gone", "locked by session %s, which is gone" % sid


def unlock_line(path):
    return "git worktree unlock %s" % printsafe.clean(shlex.quote(path))


@contextlib.contextmanager
def one_at_a_time(here):
    """Holds off another claim, release or prune's remove, which would change
    a lock between this one's look at it and its unlock or remove."""
    common = git(here, "rev-parse", "--path-format=absolute", "--git-common-dir").stdout.rstrip("\n")
    with open(os.path.join(common, "worktree-claim.lock"), "w") as f:
        fcntl.flock(f, fcntl.LOCK_EX)
        yield


def linked_entry(here, path):
    """The linked worktree at `path`, as worktrees gives it."""
    want = os.path.realpath(path)
    for e in worktrees(here):
        if os.path.realpath(e["path"]) == want and not e["main"]:
            return e
    raise Refused("%s is not the folder of a linked worktree" % printsafe.clean(path))


def held(entry, words):
    return Refused("%s: %s. Leave it alone; if the user says nobody works there, they can run: %s"
                   % (printsafe.clean(entry["path"]), words, unlock_line(entry["path"])))


def claim(here, path):
    if not HOLDER.match(lock_reason("claim", session_id())):
        raise Refused("no Claude Code session id (CLAUDE_CODE_SESSION_ID) to claim %s for" % printsafe.clean(path))
    e = linked_entry(here, path)
    shown = printsafe.clean(e["path"])
    state, words = lock_state(e)
    if state in ("live", "unknown"):
        raise held(e, words)
    if not os.path.isdir(e["path"]):
        raise Refused("%s: its folder is gone; `worktree.py release` and then `git worktree prune` clear the entry" % shown)
    if state == "gone":
        git(here, "worktree", "unlock", e["path"])
        print("took over %s: it was %s" % (shown, words))
    if state != "mine":  # git refuses when `add` or a person locked it meanwhile
        git(here, "worktree", "lock", "--reason", lock_reason("claim", session_id()), e["path"])
    print("%s: held by this session" % shown)
    if session_id() not in session_records()[0]:
        print("but Claude Code's records don't show this session as running, so another one may read its lock as gone "
              "and take it over: tell the user")
    return 0


def release(here, path):
    e = linked_entry(here, path)
    state, words = lock_state(e)
    if state in ("live", "unknown"):
        raise held(e, words)
    if state:
        git(here, "worktree", "unlock", e["path"])
    print("%s: %s" % (printsafe.clean(e["path"]), "unlocked; it was " + words if state else words))
    return 0


def locks(here):
    for e in worktrees(here):
        if e["main"] or e["bare"]:
            continue
        state, words = lock_state(e)
        if state == "gone":
            words += " (to clear it: %s)" % unlock_line(e["path"])
        print("%s (%s): %s" % (printsafe.clean(e["path"]), printsafe.clean(e["branch"] or "detached"), words))
    return 0


def worktrees(here):
    """`git worktree list --porcelain -z`, as dicts: path, head, branch
    (short name, or None when detached), locked (reason or None), main
    (the first entry), and bare."""
    out = git(here, "worktree", "list", "--porcelain", "-z").stdout
    got, cur = [], None
    for field in out.split("\0"):
        if not field:  # an empty field ends an entry
            cur = None
            continue
        key, _, val = field.partition(" ")
        if key == "worktree":
            cur = {"path": val, "head": None, "branch": None, "locked": None, "main": not got, "bare": False}
            got.append(cur)
        elif cur is None:
            continue
        elif key == "HEAD":
            cur["head"] = val
        elif key == "branch":
            cur["branch"] = val[len("refs/heads/"):] if val.startswith("refs/heads/") else val
        elif key == "locked":
            cur["locked"] = val or "no reason given"
        elif key == "bare":
            cur["bare"] = True
    return got


def linked(here):
    """Whether `here` is in a linked worktree (its git dir is not the common
    one) or in a submodule."""
    r = git(here, "rev-parse", "--path-format=absolute", "--absolute-git-dir", "--git-common-dir")
    own, common = (os.path.realpath(x) for x in r.stdout.split("\n")[:2])
    if own != common:
        return True
    # a submodule's clone has its own git dir: inside one is no main checkout either
    return bool(git(here, "rev-parse", "--show-superproject-working-tree").stdout.strip())


def changes(tree, sub=""):
    """(changed, ignored) paths in `tree` and, recursively, in each of its
    submodules that is checked out; paths from `git status -z`, each
    prefixed with the submodule's path."""
    out = git(tree, "--no-optional-locks", "status", "--porcelain=v1", "-z", "--ignored=matching", "--untracked-files=all",
              "--ignore-submodules=none").stdout
    changed, ignored = [], []
    fields = out.split("\0")
    i = 0
    while i < len(fields):
        f = fields[i]
        i += 1
        if len(f) < 4:
            continue
        xy, path = f[:2], os.path.join(sub, f[3:])
        if "R" in xy or "C" in xy:  # -z: a rename's source follows as its own field
            i += 1
        (ignored if xy == "!!" else changed).append(path)
    mods = git(tree, "config", "-z", "-f", ".gitmodules", "--get-regexp", r"^submodule\..*\.path$", check=False).stdout
    for entry in mods.split("\0"):
        _, _, path = entry.partition("\n")
        if path and os.path.exists(os.path.join(tree, path, ".git")):
            c, ig = changes(os.path.join(tree, path), os.path.join(sub, path))
            changed += c
            ignored += ig
    return changed, ignored


def _some(paths):
    more = len(paths) - SHOWN
    return ", ".join(printsafe.clean(p) for p in paths[:SHOWN]) + (" and %d more" % more if more > 0 else "")


def pushed(here, tip, head):
    """The PR's head commit holds the local tip: it is that commit, or
    GitHub's comparison says the head is only ahead of it."""
    if not tip or not head:
        return False
    if tip == head:
        return True
    try:
        return gh(here, "api", "repos/{owner}/{repo}/compare/%s...%s" % (tip, head), "--jq", ".status").strip() == "ahead"
    except Refused:  # GitHub doesn't have the tip, or gives no answer
        return False


def check(here, entry, held_by, gone_passes=False):
    """Why `entry` (from worktrees) can't be removed, as a list of reasons
    (empty: it can), its ignored files, and the merged PR's number.
    `held_by` is its lock_state. With `gone_passes` the lock of a session
    that is gone is no reason by itself; it is named after the others when
    there are any."""
    reasons, ignored, pr = [], [], None
    branch, path = entry["branch"], entry["path"]
    lock, words = held_by
    if entry["locked"] and not (gone_passes and lock == "gone"):
        # its session may be working there: the lock decides, nothing is probed
        more = ""
        if lock == "gone":
            more = " (%s: %s)" % (words, unlock_line(path))
        elif lock == "unknown":
            more = " (not known whether its holder still works there%s; if nobody does: %s)" % (
                ", which takes a running Claude Code session to tell" if HOLDER.match(entry["locked"]) else "",
                unlock_line(path))
        return ["locked: %s%s" % (printsafe.clean(entry["locked"]), more)], [], None
    if not os.path.isdir(path):
        return ["its folder is gone; to clear the entry: %sgit worktree prune"
                % (unlock_line(path) + " and then " if entry["locked"] else "")], [], None
    try:
        changed, ignored = changes(entry["path"])
        if changed:
            reasons.append("changes not committed: %s" % _some(changed))
    except Refused as e:
        reasons.append(str(e))
    try:
        prs = json.loads(gh(here, "pr", "list", "--state", "all", "--head=" + branch, "--limit", "50",
                            "--json", "number,state,headRefOid,isCrossRepository"))
        ours = [p for p in prs if isinstance(p, dict) and not p.get("isCrossRepository")
                and isinstance(p.get("number"), int)]
        if not ours:
            reasons.append("no pull request has %s as its head" % printsafe.clean(branch))
        else:
            newest = max(ours, key=lambda p: p["number"])
            state = str(newest.get("state", "")).lower()
            if state != "merged":
                reasons.append("its pull request #%d is %s" % (newest["number"], state or "of no known state"))
            elif not pushed(here, entry["head"], newest.get("headRefOid")):
                reasons.append("the branch tip %s is not in #%d (head %s): commits not pushed, or GitHub did not say"
                               % ((entry["head"] or "?")[:12], newest["number"], str(newest.get("headRefOid"))[:12]))
            else:
                pr = newest["number"]
    except Refused as e:
        reasons.append(str(e))
    except ValueError as e:
        reasons.append("gh pr list: not JSON (%s)" % e)
    if reasons and lock == "gone":
        reasons.append("also %s (to clear that lock: %s)" % (words, unlock_line(entry["path"])))
    return reasons, ignored, pr


def survey(here):
    """Each worktree with a branch but the main checkout, with check's
    verdict, where the lock of a session that is gone passes: dicts of path,
    branch, head, reasons, ignored, pr, locked (the lock's text or None), and
    lock and holder (lock_state's state and words). Reads only."""
    got = []
    for e in worktrees(here):
        if e["main"] or e["bare"] or not e["branch"]:
            continue
        state, words = lock_state(e)
        reasons, ignored, pr = check(here, e, (state, words), gone_passes=True)
        got.append({"path": e["path"], "branch": e["branch"], "head": e["head"], "reasons": reasons, "ignored": ignored, "pr": pr,
                    "locked": e["locked"], "lock": state, "holder": words})
    return got


def need_main_checkout(here):
    if linked(here):
        raise Refused("run this from the main checkout, not a linked worktree or a submodule "
                      "(a worktree's copy of worktree.py is a branch's)")


def remove(here, item):
    """Remove a checked worktree and its branch, with its lock if it has one
    (prune: of a session that is gone); return the problems after the remove
    (empty: all done). Refused when the remove itself fails."""
    shown, branch = printsafe.clean(item["path"]), printsafe.clean(item["branch"])
    if item["ignored"]:
        print("ignored files in %s, deleted with it: %s" % (shown, _some(item["ignored"])))
    force = ["--force"] * (2 if item.get("locked") else 1)  # git removes a locked one only with two
    git(here, "worktree", "remove", *force, item["path"])
    r = git(here, "branch", "-D", item["branch"], check=False)
    if r.returncode != 0:
        return ["removed %s, but branch %s is left (git branch -D: %s); delete it by hand"
                % (shown, branch, (r.stderr or r.stdout).strip())]
    print("removed %s and branch %s (#%d merged)" % (shown, branch, item["pr"]))
    return []


def pull_line(here):
    main_wt = worktrees(here)[0]["path"]
    on = git(main_wt, "branch", "--show-current").stdout.strip()
    if on != "main":
        return "no pull line: the main checkout %s is on %s, not main" % (main_wt, on or "a detached HEAD")
    if git(main_wt, "--no-optional-locks", "status", "--porcelain", "-z", "--untracked-files=all").stdout:
        return "no pull line: the main checkout %s has changes" % main_wt
    return "to move main forward, if no other session works there: git -C %s pull --ff-only" % main_wt


def done(here, branch):
    need_main_checkout(here)
    entry = next((e for e in worktrees(here) if e["branch"] == branch), None)
    if entry is None:
        raise Refused("no worktree has branch %s" % branch)
    if entry["main"]:
        raise Refused("%s is the main checkout's branch; done removes linked worktrees only" % branch)
    wt = os.path.realpath(entry["path"])
    me = os.path.realpath(__file__)
    if me == wt or me.startswith(wt + os.sep):
        raise Refused("this copy of worktree.py is inside %s: run the main checkout's own copy" % wt)
    reasons, ignored, pr = check(here, entry, lock_state(entry))
    if reasons:
        raise Refused("kept %s:\n  " % entry["path"] + "\n  ".join(reasons))
    left = remove(here, {"path": entry["path"], "branch": branch, "ignored": ignored, "pr": pr})
    if left:
        for p in left:
            print("worktree.py: %s" % p, file=sys.stderr)
        return 1
    print(pull_line(here))
    return 0


def differs(here, item):
    """Why a worktree of survey is no longer as the question showed it, or
    "": its entry, its lock, its commit, or its session, running again."""
    entry = next((e for e in worktrees(here) if e["path"] == item["path"] and e["branch"] == item["branch"]), None)
    if entry is None:
        return "no longer a worktree"
    state, words = lock_state(entry)
    if entry["locked"] != item["locked"] or state not in (None, "gone"):
        return "its lock changed since the question: %s" % words
    if entry["head"] != item["head"]:
        return "its commit changed since the question"
    return ""


def remove_again_checked(here, item):
    """Remove a worktree the user said yes to, checked again: its tree or
    its lock may have changed while the question waited. GitHub is asked
    first, since its answer can take a while; what a session could have
    changed meanwhile is read after it, the lock last. Returns whether a
    step failed."""
    def again():
        changed, ignored = changes(item["path"])
        if changed:
            return "changes not committed: %s" % _some(changed)
        if set(ignored) != set(item["ignored"]):
            return "ignored files changed since the question: %s" % _some(ignored)
        return differs(here, item)

    shown = printsafe.clean(item["path"])
    why = differs(here, item) or "; ".join(check(here, item, (item["lock"], item["holder"]), gone_passes=True)[0])
    left = []
    if not why:
        with one_at_a_time(here):  # no claim may take the lock between this check and the remove
            try:
                why = again()
                left = [] if why else remove(here, item)
            except Refused as e:
                left = ["could not remove %s: %s" % (shown, e)]
    if why:
        print("kept %s (%s): %s" % (shown, printsafe.clean(item["branch"]), why))
    for p in left:
        print("worktree.py: %s" % p, file=sys.stderr)
    return bool(left)


def prune(here, list_only):
    need_main_checkout(here)
    failed = False
    for item in survey(here):
        shown, branch = printsafe.clean(item["path"]), printsafe.clean(item["branch"])
        if item["reasons"]:
            print("kept %s (%s): %s" % (shown, branch, "; ".join(item["reasons"])))
            continue
        what = "%s (%s, #%d merged)" % (shown, branch, item["pr"])
        if item["locked"]:
            what += "; " + item["holder"]
        if list_only:
            print("would offer %s" % what)
            continue
        if item["ignored"]:
            what += "; deletes its ignored files: %s" % _some(item["ignored"])
        answer = ask("remove %s? [y/N] " % what)
        if answer is None:
            print("no terminal to ask on: kept %s" % shown)
        elif answer.strip().lower() in ("y", "yes"):
            failed = remove_again_checked(here, item) or failed
        else:
            print("kept %s: you said no" % shown)
    return 1 if failed else 0


def main(argv):
    try:
        if argv[:1] == ["done"]:
            if len(argv) != 2 or not argv[1] or argv[1].startswith("-"):
                raise UsageError("expected done <branch>")
            return done(os.getcwd(), argv[1])
        if argv[:1] == ["prune"]:
            if argv[1:] not in ([], ["--list"]):
                raise UsageError("expected prune [--list]")
            return prune(os.getcwd(), argv[1:] == ["--list"])
        if argv[:1] in (["claim"], ["release"]):
            if len(argv) != 2 or not argv[1] or argv[1].startswith("-"):
                raise UsageError("expected %s <dir>" % argv[0])
            with one_at_a_time(os.getcwd()):
                return (claim if argv[0] == "claim" else release)(os.getcwd(), argv[1])
        if argv[:1] == ["locks"]:
            if argv[1:]:
                raise UsageError("expected locks")
            return locks(os.getcwd())
        if len(argv) != 3 or argv[0] not in ("add", "scratch"):
            raise UsageError("expected add <branch> <dir>, scratch <dir> <rev>, claim <dir>, release <dir>, locks, done <branch> or prune [--list]")
        print(make(os.getcwd(), *argv))
        return 0
    except UsageError as e:
        print("worktree.py: %s\n%s" % (e, USAGE), file=sys.stderr)
        return 2
    except (Refused, fix_lane.Refused) as e:  # fix_lane.submodules' git
        print("worktree.py: %s" % e, file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
