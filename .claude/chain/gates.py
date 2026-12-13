#!/usr/bin/env python3
"""Run the slice-build workflow's gates (docs/CHAIN.md, agent 2) and report them.

Usage:
  gates.py --worktree DIR --base REV --out DIR
  gates.py --worktree DIR --check-env [--brief FILE --base REV]
  gates.py --worktree DIR --base REV --out DIR --on-base CHECK[,CHECK] --scratch DIR [--deadline SECONDS]

Runs, in the worktree at HEAD, the checks of the pr-ready skill (steps 1
and 2.1), each against --base, not against main:

  handcheck   make handcheck HC=<f> for each handcheck/*.hc that base...HEAD
              adds or changes; skipped when there is none. Needs the aprond
              checkout handcheck.conf names (server-repo) and a rex
              terminal (REX_BLOCK set and not empty, as the runner reads
              it); a missing one is a fail, never a skip, marked "env". A scenario name other than letters,
              digits, ".", "_" and "-" is a fail (HC= reaches a shell recipe).
  make check  make check
  linux vet   GOOS=linux go vet ./...
  conform     the Makefile conform target's test, when base...HEAD changes a
              path of its SIGNIN_PATHS; skipped when it changes none.
  cover       go test -cover ./..., the coverage of each package.

A skip is allowed only for handcheck and conform, and only when nothing
they cover changed. First, if base...HEAD changes a protected path
(docs/CHAIN.md, Safety; the push gate's rule), it runs nothing: the
branch's Makefile and tests are not run before that stop.

A protected path the worktree has but git ignores (a go.work, a
GNUmakefile, vendor/) is a stop too. make runs as `make -f Makefile` (it
would read a GNUmakefile first), and every command with GOWORK=off and
GOFLAGS=-mod=readonly (no workspace or vendor/ build), and with
PYTHONPYCACHEPREFIX in --out, so no git-ignored __pycache__ stands in
for a .py. Afterwards HEAD must not have moved and
the tree must be clean (`go mod tidy` in make check may rewrite go.mod):
either is a fail of the check "unchanged".

Each command's output goes to --out/gates-<name>.log. The full report
goes to --out/gates.json. stdout gets a short one, for the runner that
relays it: the verdict, the failed checks, and each check's name, status,
result counts and number of changed paths, and "env", the checks that
failed on the environment and not on the branch (the workflow stops at
once on one, since no fix round can change it), but no output of the
branch's commands, which could tell the runner what to report. Exit status: 0 all
passed or skipped as allowed; 1 a check failed; 3 a protected path
changed; 2 a usage error. It writes nothing in the worktree itself.
Standard library only.

--check-env checks only what the gates need outside the worktree, for
the workflow's preflight: the aprond checkout, and a rex terminal when
the run may need a hand check, that is when the brief (--brief) has an
item with `hc` evidence (a first run: the branch has no .hc yet) or
base...HEAD adds or changes a handcheck/*.hc (a rerun). The first is
on the safe side: an item whose scenario base already has, unchanged,
asks for rex though the gate would skip it. Without --brief and --base
(both or neither) it checks the aprond checkout only, for a workflow
script older than this tool. Exit 0 printing SERVER=<the checkout's
absolute path>, 1 with why, 2 a usage error (e.g. a brief it can't
read, a bad base).

--on-base runs the named checks again on base, after they failed on the
branch: in a scratch worktree at --scratch (under the run's out),
detached at base, its submodule cloned from a local copy (the gate
worktree's own or the repository's, fix_lane.submodules: the network
only when neither exists or holds the commit),
GIT_* cleared, removed
afterwards. A check red there too is not the branch's to fix: the
workflow stops ("fix on main first"; or, when origin/main passes
already, the planner rebases) instead of starting a fixer. Only
make check, linux vet, conform (its test, whatever changed) and cover
can run again; a scenario is the branch's, base has none. Same report
and stdout as above, with base for head; exit 0 base passes them all, 1
base fails one, 2 a usage error, 4 the --deadline (default 540 seconds,
under its runner's 10 minutes) came first: the running check's process
group is killed, it and the rest are `timeout` (timed_out), and the
scratch worktree is still removed. The submodule clone counts against
the deadline too: past it, the clone is killed, every check is a
`timeout`, not run, and the report says submodule: timeout.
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

HERE = os.path.dirname(os.path.abspath(__file__))
CLAUDE = os.path.dirname(HERE)

NAMES = ["handcheck", "make check", "linux vet", "conform", "cover"]
SKIPPABLE = ("handcheck", "conform")
ON_BASE = ("make check", "linux vet", "conform", "cover")
REV = re.compile(r"^[0-9A-Za-z][0-9A-Za-z._/~^-]*$")
FAILURE_TAIL = 40  # lines of a failing command's output kept in the report
HC_NAME = re.compile(r"^handcheck/[A-Za-z0-9._-]+\.hc$")
MAKE = ["make", "-f", "Makefile"]
USAGE = "usage: gates.py --worktree DIR --base REV --out DIR"
USAGE_ENV = "usage: gates.py --worktree DIR --check-env [--brief FILE --base REV]"
USAGE_BASE = "usage: gates.py --worktree DIR --base REV --out DIR --on-base CHECK[,CHECK] --scratch DIR [--deadline SECONDS]"
CONFORM_TEST = ["go", "test", "-count=1", "-v", "-tags", "conformance", "-run", "TestConformance",
                "./cmd/apron-conform-adapter"]


def _load(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


push_gate = _load("push_gate", os.path.join(CLAUDE, "hooks", "push-gate.py"))
check_brief = _load("check_brief", os.path.join(CLAUDE, "skills", "slice-brief", "check_brief.py"))
fix_lane = _load("fix_lane", os.path.join(HERE, "fix_lane.py"))


class UsageError(Exception):
    pass


def clean_env():
    """The environment without GIT_*: a linked worktree's caller may set them."""
    return {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}


def run(argv, cwd, env=None, timeout=None):
    """Run a command; return (exit status, output). Replaced in the tests.
    Past timeout (seconds), its process group is killed: status None."""
    e = clean_env()
    for k in ("PYTHONPYCACHEPREFIX", "GOWORK", "GOFLAGS"):
        e.pop(k, None)
    e.update(env or {})
    # Its own process group: at the deadline the test binaries go too, not only make.
    p = subprocess.Popen(argv, cwd=cwd, env=e, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, start_new_session=True)
    try:
        out, _ = p.communicate(timeout=timeout)
    except subprocess.TimeoutExpired:
        try:
            os.killpg(p.pid, signal.SIGKILL)
        except (ProcessLookupError, PermissionError):
            pass  # it ended between the timeout and the kill
        out, _ = p.communicate()
        return None, out.decode("utf-8", "replace")
    return p.returncode, out.decode("utf-8", "replace")


def git(worktree, *args):
    code, out = run(["git", "-C", worktree] + list(args), worktree)
    if code != 0:
        raise UsageError("git %s: %s" % (args[0], out.strip()))
    return out


def changed(worktree, base, paths=None):
    """The paths base...HEAD changes (optionally only under paths)."""
    args = ["diff", "-z", "--name-only", "--no-renames", "%s...HEAD" % base]
    if paths:
        args += ["--"] + list(paths)
    return [p for p in git(worktree, *args).split("\0") if p]


def signin_paths(worktree):
    """SIGNIN_PATHS from the Makefile (the conform target's paths)."""
    with open(os.path.join(worktree, "Makefile"), encoding="utf-8") as f:
        for line in f:
            m = re.match(r"^SIGNIN_PATHS\s*:?=\s*(.*)$", line)
            if m and m.group(1).split():
                return m.group(1).split()
    raise UsageError("the Makefile has no SIGNIN_PATHS")


def server_repo(worktree):
    """The aprond checkout handcheck.conf's server-repo names, as an absolute path."""
    conf = os.path.join(worktree, "handcheck", "handcheck.conf")
    with open(conf, encoding="utf-8") as f:
        for line in f:
            parts = line.split(None, 1)
            if len(parts) == 2 and parts[0] == "server-repo":
                return os.path.normpath(os.path.join(os.path.dirname(conf), parts[1].strip()))
    raise UsageError("handcheck.conf has no server-repo")


def tail(text, lines=FAILURE_TAIL):
    return "\n".join(text.rstrip("\n").split("\n")[-lines:])


def check(name, status, result, changed_paths=(), failure="", env=False):
    """A check's report. env: it failed on the environment (no aprond
    checkout, no rex terminal), which no change to the branch fixes."""
    return {"name": name, "status": status, "result": result, "changed": list(changed_paths), "failure": failure, "env": env}


def rex_terminal():
    """Whether this runs in a rex terminal: REX_BLOCK set and not empty,
    as tools/handcheck reads it."""
    return bool(os.environ.get("REX_BLOCK", ""))


def scenarios(worktree, base):
    """The handcheck/*.hc files base...HEAD adds or changes, that HEAD has."""
    return [p for p in changed(worktree, base, ["handcheck/"]) if p.endswith(".hc") and os.path.isfile(os.path.join(worktree, p))]


def hc_items(brief):
    """The ids of the brief's checklist items with `hc` evidence."""
    try:
        with open(brief, encoding="utf-8") as f:
            parts = check_brief.parse(f.read())
    except (OSError, UnicodeDecodeError) as e:
        raise UsageError("--brief: %s" % e)
    col = check_brief.CHECKLIST_HEADER.index("Evidence")
    return [it["cells"][0] for it in parts["items"]
            if len(it["cells"]) > col and "hc" in check_brief.evidence_kinds(it["cells"][col])]


def check_env(worktree, brief=None, base=None):
    """--check-env: (exit status, the problem or SERVER= line). Without a
    brief and base, the aprond checkout only."""
    if base is not None and not REV.match(base):
        raise UsageError("not a revision: %r" % base)
    repo = server_repo(worktree)
    if not os.path.isdir(repo):
        return 1, "no aprond checkout at %s (server-repo in handcheck/handcheck.conf); clone apron-server-go there" % repo
    if brief is None:
        return 0, "SERVER=%s" % repo
    items = hc_items(brief)
    hc = scenarios(worktree, base)
    if (items or hc) and not rex_terminal():
        why = []
        if items:
            why.append("the brief's %s %s hc evidence" % (", ".join(items), "has" if len(items) == 1 else "have"))
        if hc:
            why.append("the branch adds or changes %s" % ", ".join(hc))
        return 1, ("no rex terminal (REX_BLOCK is not set): this run needs a hand check (%s); "
                   "start it from a planner session in a rex terminal (docs/CHAIN.md, \"Starting the workflow\")" % "; ".join(why))
    return 0, "SERVER=%s" % repo  # the path the builder may read (slice-build.js)


def logged(out, name, text):
    with open(os.path.join(out, "gates-%s.log" % name.replace(" ", "-")), "a", encoding="utf-8") as f:
        f.write(text)


def gate_handcheck(worktree, base, out, env):
    hc = scenarios(worktree, base)
    if not hc:
        return check("handcheck", "skipped", "no handcheck/*.hc added or changed against base")
    odd = [p for p in hc if not HC_NAME.match(p)]
    if odd:
        return check("handcheck", "fail", "%d scenario name(s) not [A-Za-z0-9._-]+.hc" % len(odd), hc,
                     "rename: %s" % ", ".join(repr(p) for p in odd))
    repo = server_repo(worktree)
    if not os.path.isdir(repo):
        return check("handcheck", "fail", "the aprond checkout handcheck.conf names is missing", hc,
                     "no directory %s (server-repo in handcheck/handcheck.conf); clone apron-server-go there" % repo, env=True)
    if not rex_terminal():
        return check("handcheck", "fail", "no rex terminal: REX_BLOCK is not set", hc,
                     "make handcheck runs its scenarios in rex panes: start the run from a rex terminal", env=True)
    results, failures = [], []
    for f in hc:
        code, text = run(MAKE + ["handcheck", "HC=" + f], worktree, env)
        logged(out, "handcheck", "$ make -f Makefile handcheck HC=%s\n%s\n" % (f, text))
        counts = re.findall(r"\d+ passed, \d+ failed(?:, \d+ not run)?", text)
        results.append("%s: %s" % (f, counts[-1] if counts else ("exit %d" % code)))
        if code != 0:
            failures.append("%s:\n%s" % (f, tail(text)))
    return check("handcheck", "fail" if failures else "pass", "; ".join(results), hc, "\n\n".join(failures))


def gate_command(name, argv, worktree, out, env, timeout=None):
    code, text = run(argv, worktree, env, timeout) if timeout is not None else run(argv, worktree, env)
    logged(out, name, text)
    if code is None:
        return check(name, "timeout", "past the deadline", (), tail(text))
    if code != 0:
        return check(name, "fail", "exit %d" % code, (), tail(text))
    return check(name, "pass", "ok")


def gate_conform(worktree, base, out, env):
    paths = changed(worktree, base, signin_paths(worktree))
    if not paths:
        return check("conform", "skipped", "no sign-in path changed against base")
    code, text = run(CONFORM_TEST, worktree, env)
    logged(out, "conform", text)
    # Each mode is a subtest (=== RUN TestConformance/<mode>); its result line follows.
    lines, mode = [], None
    for line in text.split("\n"):
        m = re.match(r"^=== RUN\s+TestConformance/([A-Za-z0-9_-]+)", line)
        if m:
            mode = m.group(1)
        m = re.search(r"\d+ pass, \d+ fail(?:, \d+ [a-z]+)*", line)
        if m:
            lines.append("%s: %s" % (mode, m.group(0).strip()) if mode else m.group(0).strip())
    result = "; ".join(lines) if lines else ("exit %d" % code)
    if code != 0:
        return check("conform", "fail", result, paths, tail(text))
    return check("conform", "pass", result, paths)


def gate_cover(worktree, out, env):
    code, text = run(["go", "test", "-cover", "./..."], worktree, env)
    logged(out, "cover", text)
    coverage = []
    for line in text.split("\n"):
        m = re.match(r"^(?:ok\s+)?\s*(\S+)\s+.*?coverage: ([0-9.]+% of statements|\[no statements\])", line)
        if m:
            pct = m.group(2)
            coverage.append({"pkg": m.group(1), "pct": "no statements" if pct.startswith("[") else pct.split()[0]})
    if code != 0:
        return check("cover", "fail", "exit %d" % code, (), tail(text)), coverage
    return check("cover", "pass", "%d packages" % len(coverage)), coverage


def gates(worktree, base, out):
    """Run the gates; return the report object."""
    if not REV.match(base):
        raise UsageError("not a revision: %r" % base)
    worktree = os.path.realpath(worktree)
    os.makedirs(out, exist_ok=True)
    head = git(worktree, "rev-parse", "HEAD").strip()
    base_sha = git(worktree, "rev-parse", "--verify", base + "^{commit}").strip()
    protected = sorted(p for p in changed(worktree, base_sha) if push_gate.is_protected(p))
    # A git-ignored go.work, GNUmakefile or vendor/ steers the build without
    # showing in the diff or git status (.gitignore isn't protected). Cached
    # bytecode is left out: PYTHONPYCACHEPREFIX below makes Python ignore it.
    ignored = git(worktree, "ls-files", "-z", "-o", "-i", "--exclude-standard").split("\0")
    protected += sorted(p for p in ignored if p and push_gate.is_protected(p) and "__pycache__" not in p.split("/"))
    report = {"head": head, "base": base_sha, "protected": protected, "checks": [], "coverage": []}
    if protected:
        report["verdict"] = "stop"
        return report
    # GOWORK=off, -mod=readonly: no workspace, no vendor/ (both skip go.sum's check).
    env = {"PYTHONPYCACHEPREFIX": os.path.join(out, "pycache"), "GOWORK": "off", "GOFLAGS": "-mod=readonly"}
    report["checks"].append(gate_handcheck(worktree, base_sha, out, env))
    report["checks"].append(gate_command("make check", MAKE + ["check"], worktree, out, env))
    report["checks"].append(gate_command("linux vet", ["go", "vet", "./..."], worktree, out, dict(env, GOOS="linux")))
    report["checks"].append(gate_conform(worktree, base_sha, out, env))
    cover, report["coverage"] = gate_cover(worktree, out, env)
    report["checks"].append(cover)
    after = git(worktree, "rev-parse", "HEAD").strip()
    if after != head:
        report["checks"].append(check("unchanged", "fail", "HEAD moved while the gates ran: %s to %s" % (head[:12], after[:12])))
    dirty = [line[3:] for line in git(worktree, "status", "--porcelain").splitlines() if line.strip()]
    if dirty:
        report["checks"].append(check("unchanged", "fail", "the gates left changes in the worktree: " + ", ".join(dirty[:10]),
                                      dirty))
    report["failed"] = failed(report["checks"])
    report["env"] = [c["name"] for c in report["checks"] if c.get("env")]
    report["verdict"] = "fail" if report["failed"] else "pass"
    return report


def on_base(worktree, base, out, scratch, names, deadline=540.0):
    """Run the named checks again in a scratch worktree at base; return the report object.
    deadline (seconds) stops it before its runner's own timeout would kill
    it before the cleanup: a check still running is killed, and it and the
    checks not yet run are a timeout. The submodule step counts against it
    too: past it, its clone is killed and every check is a timeout, not run."""
    end = time.monotonic() + deadline
    if not REV.match(base):
        raise UsageError("not a revision: %r" % base)
    if not names or len(set(names)) != len(names) or any(n not in ON_BASE for n in names):
        raise UsageError("--on-base: one or more of %s, each once" % ", ".join(ON_BASE))
    if os.path.lexists(scratch):
        raise UsageError("%s exists" % scratch)
    worktree = os.path.realpath(worktree)
    os.makedirs(out, exist_ok=True)
    base_sha = git(worktree, "rev-parse", "--verify", base + "^{commit}").strip()
    os.makedirs(os.path.dirname(scratch), exist_ok=True)
    git(worktree, "worktree", "add", "-q", "--detach", scratch, base_sha)
    report = {"head": base_sha, "base": base_sha, "protected": [], "checks": [], "coverage": []}
    try:
        # From the repository's own copy of each submodule, not the
        # configured URL (GitHub over SSH, which fails when the agent
        # refuses: M2.4e1 retro, proposal 3), as worktree.py does.
        try:
            # The gate worktree's own copy too: a submodule bumped on its
            # branch or main may have the commit there and not in the main
            # checkout's copy.
            fix_lane.submodules(scratch, also=[git(worktree, "rev-parse", "--absolute-git-dir").strip()],
                                timeout=end - time.monotonic())
            ready = True
        except fix_lane.TimedOut:
            ready = False
            report["submodule"] = "timeout"
        except fix_lane.Refused as e:
            raise UsageError(str(e))
        env = {"PYTHONPYCACHEPREFIX": os.path.join(out, "pycache"), "GOWORK": "off", "GOFLAGS": "-mod=readonly"}
        argv = {"make check": MAKE + ["check"], "linux vet": ["go", "vet", "./..."], "conform": CONFORM_TEST,
                "cover": ["go", "test", "-cover", "./..."]}
        for name in names:
            if not ready:
                report["checks"].append(check(name, "timeout", "not run: the submodule step passed the deadline"))
                continue
            left = end - time.monotonic()
            if left <= 0:
                report["checks"].append(check(name, "timeout", "not run: past the deadline"))
                continue
            report["checks"].append(gate_command(name, argv[name], scratch, out, dict(env, GOOS="linux") if name == "linux vet" else env, left))
    finally:
        run(["git", "-C", worktree, "worktree", "remove", "--force", scratch], worktree)
        shutil.rmtree(scratch, ignore_errors=True)
        run(["git", "-C", worktree, "worktree", "prune"], worktree)
    report["timed_out"] = [c["name"] for c in report["checks"] if c["status"] == "timeout"]
    report["failed"] = [c["name"] for c in report["checks"] if c["status"] == "fail"]
    report["verdict"] = "fail" if report["failed"] else "timeout" if report["timed_out"] else "pass"
    return report


def failed(checks):
    """The names of the checks that did not pass, a skip counting only where allowed."""
    out = []
    for c in checks:
        if c["status"] == "pass":
            continue
        if c["status"] == "skipped" and c["name"] in SKIPPABLE and not c["changed"]:
            continue
        out.append(c["name"])
    return out


def short(report):
    """What stdout gets: nothing the branch's commands printed (module docstring)."""
    checks = []
    for c in report["checks"]:
        result = c["result"] if c["name"] != "unchanged" else "see the report"
        checks.append({"name": c["name"], "status": c["status"], "result": result[:300], "changed": len(c["changed"])})
    s = {k: report[k] for k in ("head", "base", "protected", "verdict", "failed", "env", "timed_out", "submodule", "report") if k in report}
    s["checks"] = checks
    return s


def main(argv):
    args = argv[1:]
    opts = {}
    try:
        env_only = False
        while args:
            a = args.pop(0)
            if a in ("--worktree", "--base", "--out", "--on-base", "--scratch", "--deadline", "--brief") and a[2:] not in opts and args:
                opts[a[2:]] = args.pop(0)
            elif a == "--check-env":
                env_only = True
            else:
                raise UsageError(USAGE + "\n" + USAGE_ENV + "\n" + USAGE_BASE)
        if env_only:
            if set(opts) not in ({"worktree"}, {"worktree", "brief", "base"}):
                raise UsageError(USAGE_ENV)
            code, line = check_env(os.path.realpath(opts["worktree"]), opts.get("brief"), opts.get("base"))
            print(line, file=sys.stderr if code else sys.stdout)
            return code
        if "brief" in opts:
            raise UsageError(USAGE_ENV)
        out = os.path.abspath(opts.get("out", "."))
        if "on-base" in opts or "scratch" in opts:
            if set(opts) - {"deadline"} != {"worktree", "base", "out", "on-base", "scratch"}:
                raise UsageError(USAGE_BASE)
            try:
                deadline = float(opts.get("deadline", "540"))
            except ValueError:
                deadline = -1
            if not 0 < deadline <= 3600:
                raise UsageError("--deadline: seconds, at most 3600")
            report = on_base(opts["worktree"], opts["base"], out, os.path.abspath(opts["scratch"]),
                             [n.strip() for n in opts["on-base"].split(",")] if opts["on-base"].strip() else [], deadline)
        elif set(opts) != {"worktree", "base", "out"}:
            raise UsageError(USAGE)
        else:
            report = gates(opts["worktree"], opts["base"], out)
    except (UsageError, OSError) as e:
        print("gates: %s" % e, file=sys.stderr)
        return 2
    report["report"] = os.path.join(out, "gates.json")
    with open(report["report"], "w", encoding="utf-8") as f:
        json.dump(report, f, indent=1, ensure_ascii=False)
        f.write("\n")
    json.dump(short(report), sys.stdout, ensure_ascii=False)
    print()
    return {"pass": 0, "fail": 1, "stop": 3, "timeout": 4}[report["verdict"]]


if __name__ == "__main__":
    sys.exit(main(sys.argv))
