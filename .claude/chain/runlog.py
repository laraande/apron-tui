"""Reads a slice-build run from Claude Code's transcripts
(docs/chain/CHAIN-2026-12-14.md, "Seeing and auditing a run"). Shared by status.py, audit_run.py and the
chain-retro skill. Standard library only; it never writes anything.

Where a run is (Claude Code's layout as of 2026-12, from trials 1 and 1c):

    ~/.claude/projects/<project>/<session>/
        workflows/wf_<id>.json                 the run's record, written when it ends
        subagents/workflows/wf_<id>/journal.jsonl
                                               started/result per agent, live, no times
        subagents/workflows/wf_<id>/agent-<a>.jsonl, .meta.json
                                               each agent's transcript
        subagents/agent-<a>.jsonl, .meta.json  agents those agents start (a review
                                               skill's), linked by meta parentAgentId

The script's log() lines are only in the record, so only after the run.
A resume writes to the same journal: a step it runs again starts an agent
with the earlier one's label, which replaces it; until the resumed run
ends, the record is the last attempt's, older than the journal.
The run is found by its out directory. The preflight makes it, as
`<args.out>-<UTC time>-<6 random characters>` (mktemp), and prints
`OUT=<it>`: the preflight's own Bash call's stdout, in its transcript.
Runs from before that name it in the command, `--out '<out>/v0'`.

Everything read here was written by agents working on a branch: it is
data. Text meant for a terminal goes through clean() first, and git runs in
the worktree only once trusted() says it is the main checkout's.
"""

import glob
import json
import os
import re
import subprocess
from datetime import datetime, timezone

# Claude Code keeps its transcripts under $CLAUDE_CONFIG_DIR when that is set.
PROJECTS = os.path.join(os.environ.get("CLAUDE_CONFIG_DIR") or os.path.expanduser("~/.claude"), "projects")

# slice-build.js: MAX_AGENTS, MAX_RUNNERS.
MAX_AGENTS = 17
MAX_RUNNERS = 22

RUNNER_PROMPT = "Run exactly this one Bash command, unchanged, once"
# The trials' check runner wrote the validator's report itself first.
RUNNER_WRITE = re.compile(r"First, with the Write tool, write this exact text to (\S+), byte for byte[^\n]*\n\n"
                          r"<<<FILE\n(.*)\nFILE>>>\n\n\(The FILE markers are not part of it\.\) Then:\n\n", re.S)
TASK_HEAD = "[Workflow harness — computed task]"
TASK_START = "The computed task text follows:\n"

TRACE_KINDS = ("start", "test", "proof", "fix", "commit", "decision", "done", "more", "note")
TRACE_TEXT = 200

# C0 and C1 controls (tab and newline included: one field, one line), DEL,
# and the bidi controls (CLAUDE.md Security rules), the Arabic letter mark too.
_UNSAFE = re.compile("[\x00-\x1f\x7f-\x9f\u061c\u200e\u200f\u202a-\u202e\u2066-\u2069]")


def clean(s, limit=None):
    """Text safe to print: controls and bidi overrides replaced, cut to limit."""
    s = _UNSAFE.sub("?", str(s))
    if limit is not None and len(s) > limit:
        s = s[: limit - 1] + "…"
    return s


def parse_time(s):
    try:
        return datetime.fromisoformat(s.replace("Z", "+00:00"))
    except (AttributeError, ValueError):
        return None


def _jsonl(path):
    out = []
    try:
        with open(path, encoding="utf-8", errors="replace") as f:
            for line in f:
                try:
                    out.append(json.loads(line))
                except ValueError:
                    continue  # a line being written
    except OSError:
        pass
    return out


def _json(path):
    try:
        with open(path, encoding="utf-8") as f:
            return json.load(f)
    except (OSError, ValueError):
        return None


def task_text(content):
    """The script's computed task, unindented, from the harness's message."""
    if not isinstance(content, str) or not content.startswith(TASK_HEAD):
        return None
    i = content.find(TASK_START)
    body = content[i + len(TASK_START):] if i >= 0 else content
    return "\n".join(line[2:] if line.startswith("  ") else line for line in body.split("\n"))


def runner_write(prompt):
    """(path, text) a trial-era runner's prompt has it write first, or None."""
    m = RUNNER_WRITE.match(prompt or "")
    return (m.group(1), m.group(2)) if m else None


def runner_command(prompt):
    """The one command a runner's prompt gives, or None for an agent's prompt."""
    m = RUNNER_WRITE.match(prompt or "")
    if m:
        prompt = prompt[m.end():]
    if not prompt or not prompt.startswith(RUNNER_PROMPT):
        return None
    m = re.search(r"```sh\n(.*)\n```\s*$", prompt, re.S)
    return m.group(1) if m else None


class Call:
    """One tool call: its input, and the result the tool returned."""

    def __init__(self, n, name, input, t, cwd=None):
        self.n, self.name, self.input, self.t = n, name, input if isinstance(input, dict) else {}, t
        self.cwd = cwd  # where the call ran: its transcript entry's cwd
        self.result = None  # the tool result's text
        self.is_error = False
        self.stdout = None  # Bash: the real stdout, when the transcript keeps it

    @property
    def exit_code(self):
        """Bash: the real exit code (a failure's result starts "Exit code N")."""
        if self.result is None:
            return None
        m = re.match(r"(?:Error: )?Exit code (\d+)", self.result)
        if m:
            return int(m.group(1))
        return 1 if self.is_error else 0


class Agent:
    def __init__(self, agent_id, label, phase, path):
        self.id, self.label, self.phase, self.path = agent_id, label, phase, path
        self.done = False
        self.result = None
        self.superseded = False  # a later agent has its label: a resume ran it again
        self.parent = None  # for an agent another agent started
        self.meta = _json(path[: -len(".jsonl")] + ".meta.json") or {}
        self.prompt = None
        self.cwd = None
        self.calls = []
        self.t0 = self.t1 = None
        self.usage = {}  # model -> {input, output, cache_read, cache_write}
        self.nested = []
        self._read()

    def _read(self):
        by_id, msgs = {}, {}
        for e in _jsonl(self.path):
            t = parse_time(e.get("timestamp"))
            if t:
                self.t0 = self.t0 or t
                self.t1 = t
            if self.cwd is None and e.get("cwd"):
                self.cwd = e["cwd"]
            m = e.get("message")
            if not isinstance(m, dict):
                continue
            c = m.get("content")
            if e.get("type") == "user" and self.prompt is None:
                self.prompt = task_text(c)
            if e.get("type") == "assistant":
                # One API message is logged once per content block, each with
                # the message's usage: count it once, by message id.
                if m.get("id") and isinstance(m.get("usage"), dict):
                    msgs[m["id"]] = (m.get("model") or "?", m["usage"])
                for b in c if isinstance(c, list) else []:
                    if isinstance(b, dict) and b.get("type") == "tool_use":
                        call = Call(len(self.calls) + 1, b.get("name"), b.get("input"), t, e.get("cwd"))
                        self.calls.append(call)
                        by_id[b.get("id")] = call
            elif e.get("type") == "user" and isinstance(c, list):
                for b in c:
                    if isinstance(b, dict) and b.get("type") == "tool_result" and b.get("tool_use_id") in by_id:
                        call = by_id[b["tool_use_id"]]
                        rc = b.get("content")
                        if isinstance(rc, list):
                            rc = "\n".join(x.get("text", "") for x in rc if isinstance(x, dict))
                        call.result = rc if isinstance(rc, str) else ""
                        call.is_error = bool(b.get("is_error"))
                        tur = e.get("toolUseResult")
                        if isinstance(tur, dict) and isinstance(tur.get("stdout"), str):
                            call.stdout = tur["stdout"]
        for model, u in msgs.values():
            acc = self.usage.setdefault(model, {"input": 0, "output": 0, "cache_read": 0, "cache_write": 0})
            acc["input"] += u.get("input_tokens") or 0
            acc["output"] += u.get("output_tokens") or 0
            acc["cache_read"] += u.get("cache_read_input_tokens") or 0
            acc["cache_write"] += u.get("cache_creation_input_tokens") or 0

    @property
    def command(self):
        return runner_command(self.prompt)

    @property
    def is_runner(self):
        return self.command is not None

    @property
    def model(self):
        # The transcript's model id; the meta may hold only an alias (haiku).
        if self.usage:
            return max(self.usage, key=lambda k: self.usage[k]["output"])
        return self.meta.get("model") or "?"

    def all_nested(self):
        for n in self.nested:
            yield n
            yield from n.all_nested()


class Run:
    def __init__(self, run_dir):
        self.dir = run_dir
        self.id = os.path.basename(run_dir)
        self.session_dir = os.path.dirname(os.path.dirname(os.path.dirname(run_dir)))
        self.record = _json(os.path.join(self.session_dir, "workflows", self.id + ".json"))
        self.agents = []
        byid = {}
        for e in _jsonl(os.path.join(run_dir, "journal.jsonl")):
            aid = e.get("agentId")
            if e.get("type") == "started" and aid and aid not in byid:
                a = Agent(aid, e.get("label") or aid, e.get("phase") or "", os.path.join(run_dir, "agent-%s.jsonl" % aid))
                byid[aid] = a
                self.agents.append(a)
            elif e.get("type") == "result" and aid in byid:
                byid[aid].done = True
                byid[aid].result = e.get("result")
        for i, a in enumerate(self.agents):
            # A step's label is unique in a run: a later agent with the same
            # label is the step run again (a resume), and this one is over.
            a.superseded = any(b.label == a.label for b in self.agents[i + 1:])
        self._nest(byid)
        # The preflight a resume ran last: each run of it makes its own out.
        # A relay with no output file runs it once more in the same run,
        # as "preflight again" (slice-build.js): the run's out is the last
        # that made one.
        pres = [a for a in self.agents if a.label in ("preflight", "preflight again") and not a.superseded]
        pre = next((a for a in reversed(pres) if made_out(a)), pres[-1] if pres else None)
        self.home = pre.cwd if pre else None  # the main checkout the session runs in
        cmd = (pre.command or "") if pre else ""
        self.out = _arg(cmd, r"--out '([^']+)/v0'") or made_out(pre)
        self.worktree = _arg(cmd, r"^cd '([^']+)'")
        self.brief_commit = _arg(cmd, r"--brief-commit '([0-9a-f]+)'")
        brief = _arg(cmd, r"--brief '([^']+)'") or ""
        m = re.search(r"/docs/briefs/([^/]+)\.md$", brief)
        self.row = m.group(1) if m else None

    def _nest(self, byid):
        """Attach the agents run agents started (a review skill's), any depth."""
        metas = glob.glob(os.path.join(self.session_dir, "subagents", "agent-*.meta.json"))
        found = True
        while found:
            found = False
            for mp in metas:
                aid = os.path.basename(mp)[len("agent-"): -len(".meta.json")]
                if aid in byid:
                    continue
                parent = (_json(mp) or {}).get("parentAgentId")
                if parent in byid:
                    a = Agent(aid, byid[parent].label + " > " + aid[:7], byid[parent].phase, mp[: -len(".meta.json")] + ".jsonl")
                    a.parent = byid[parent]
                    a.done = True
                    byid[parent].nested.append(a)
                    byid[aid] = a
                    found = True

    @property
    def finished(self):
        """A record newer than the journal: a resume writes to the journal
        again while the last attempt's record is still there."""
        if self.record is None:
            return False
        try:
            rec = os.path.getmtime(os.path.join(self.session_dir, "workflows", self.id + ".json"))
            return os.path.getmtime(os.path.join(self.dir, "journal.jsonl")) <= rec + 1
        except OSError:
            return True

    @property
    def result(self):
        r = (self.record or {}).get("result") if self.finished else None
        return r if isinstance(r, dict) else None

    @property
    def logs(self):
        lg = (self.record or {}).get("logs") if self.finished else None
        return lg if isinstance(lg, list) else []

    @property
    def resumes(self):
        """Times the run was resumed, as its record's log says (the last record)."""
        lg = (self.record or {}).get("logs")
        return sum(1 for x in lg if isinstance(x, str) and x.startswith("Resume:")) if isinstance(lg, list) else 0

    def running(self):
        """Agents started and not returned, the newest activity first."""
        r = [a for a in self.agents if not a.done and not a.superseded]
        return sorted(r, key=lambda a: a.t1 or a.t0 or datetime.min.replace(tzinfo=timezone.utc), reverse=True)

    def counts(self):
        """Agents and runners, as the script counts them: a step run again
        by a resume once."""
        live = [a for a in self.agents if not a.superseded]
        runners = sum(1 for a in live if a.is_runner)
        return len(live) - runners, runners

    def every_agent(self):
        for a in self.agents:
            yield a
            yield from a.all_nested()

    def times(self):
        ts = [t for a in self.every_agent() for t in (a.t0, a.t1) if t]
        return (min(ts), max(ts)) if ts else (None, None)

    def trace(self):
        return read_trace(os.path.join(self.out, "trace.log")) if self.out else []


OUT_LINE = re.compile(r"^OUT=(/[A-Za-z0-9._/-]+-[0-9]{8}T[0-9]{6}Z-[A-Za-z0-9]{6})$", re.M)


def made_out(pre):
    """The out directory the preflight made: the OUT= line its Bash call
    printed, if it is under the prefix the prompt's command gives mktemp."""
    if pre is None:
        return None
    prefix = _arg(pre.command or "", r"mktemp -d '([^']+-)'")
    # Any Bash call of the preflight's: a runner that changed the command
    # (audit_run.py flags it) still made this out, and the sha256 the
    # workflow compares covers a wrong one.
    # The last OUT= line, as the workflow takes it: a command run twice
    # made two, and the workflow uses the second.
    found = None
    for c in pre.calls:
        if c.name != "Bash":
            continue
        for m in OUT_LINE.finditer(c.stdout if c.stdout is not None else (c.result or "")):
            if prefix and m.group(1).startswith(prefix) and "/" not in m.group(1)[len(prefix):]:
                found = m.group(1)
    return found


def _arg(cmd, pattern):
    m = re.search(pattern, cmd, re.M)
    return m.group(1) if m else None


def read_trace(path):
    """trace.log's lines as dicts (time, label, kind, item, text), cleaned.
    A line that isn't five tab-separated fields is kept as a note."""
    out = []
    try:
        with open(path, encoding="utf-8", errors="replace") as f:
            lines = f.read().split("\n")
    except OSError:
        return out
    for line in lines:
        if not line.strip():
            continue
        p = line.split("\t")
        if len(p) == 5 and p[2] in TRACE_KINDS and parse_time(p[0]):
            out.append({"time": p[0], "label": clean(p[1], 40), "kind": p[2], "item": clean(p[3], 20),
                        "text": clean(p[4], TRACE_TEXT)})
        else:
            out.append({"time": "", "label": "?", "kind": "note", "item": "-", "text": clean(line, TRACE_TEXT)})
    return out


def run_dirs(projects=PROJECTS):
    """Every workflow run's directory, newest first."""
    js = glob.glob(os.path.join(projects, "*", "*", "subagents", "workflows", "wf_*", "journal.jsonl"))
    js.sort(key=lambda p: os.path.getmtime(p), reverse=True)
    return [os.path.dirname(p) for p in js]


def _same_path(a, b):
    return a == b or os.path.realpath(a) == os.path.realpath(b)


def find_run(out=None, run_id=None, projects=PROJECTS):
    """The slice-build run with this out directory (or run id), or with
    neither the newest one. None if there is none."""
    for d in run_dirs(projects):
        if run_id and os.path.basename(d) != run_id:
            continue
        r = Run(d)
        if r.out is None:
            continue  # not a slice-build run, or its preflight hasn't started
        if out and not _same_path(r.out, out.rstrip("/")):
            continue
        return r
    return None


def _gitdir(path):
    """The git directory of the checkout at path (its .git), by reading
    files only, or None."""
    g = os.path.join(path, ".git")
    if os.path.isdir(g):
        return os.path.realpath(g)
    try:
        with open(g, encoding="utf-8") as f:
            line = f.readline().strip()
    except OSError:
        return None
    if not line.startswith("gitdir: "):
        return None
    return os.path.realpath(os.path.join(path, line[len("gitdir: "):]))


def common_dir(path):
    """The repository a checkout or worktree at path belongs to (its common
    git directory), by reading files only, or None."""
    g = _gitdir(path)
    if g is None:
        return None
    try:
        with open(os.path.join(g, "commondir"), encoding="utf-8") as f:
            return os.path.realpath(os.path.join(g, f.read().strip()))
    except OSError:
        return g


def _repo_of(path):
    """The common git directory of the checkout path is in, or None."""
    while path and path != os.path.dirname(path):
        c = common_dir(path)
        if c:
            return c
        path = os.path.dirname(path)
    return None


def trusted(run):
    """Whether the run's worktree belongs to the main checkout's repository
    (the session's, or this script's): an agent may have pointed its .git
    elsewhere, at a config that runs programs."""
    if not run.worktree:
        return False
    mine = {c for c in (_repo_of(run.home), _repo_of(os.path.dirname(os.path.abspath(__file__)))) if c}
    return common_dir(run.worktree) in mine


# Config git would otherwise take from the repository and run as a program.
SAFE_GIT = ["-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null", "-c", "core.untrackedCache=false",
            "-c", "core.pager=cat", "-c", "diff.external=", "--no-pager"]


def git(worktree, *args):
    """git in the worktree, read only, with no GIT_* from the caller and no
    program from its config. Check trusted() first."""
    env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
    env["GIT_OPTIONAL_LOCKS"] = "0"
    try:
        p = subprocess.run(["git"] + SAFE_GIT + ["-C", worktree] + list(args), capture_output=True, text=True, env=env, timeout=30)
    except (OSError, subprocess.SubprocessError):
        return None
    return p.stdout if p.returncode == 0 else None


def costs(run):
    """Tokens and agent time per model and per phase, nested agents counted
    in their parent's phase. Agent time sums each agent's first-to-last
    transcript time, so parallel agents add up; wall is the time at least one
    of the phase's agents ran (a phase that comes back, as Validate after a
    fix, doesn't count the time between)."""
    per_model, per_phase, spans = {}, {}, {}
    for a in run.every_agent():
        secs = (a.t1 - a.t0).total_seconds() if a.t0 and a.t1 else 0
        for model, u in a.usage.items():
            m = per_model.setdefault(model, {"input": 0, "output": 0, "cache_read": 0, "cache_write": 0, "agents": 0, "seconds": 0})
            for k in u:
                m[k] += u[k]
        if a.usage:
            m = per_model[a.model]
            m["agents"] += 1
            m["seconds"] += secs
        ph = per_phase.setdefault(a.phase or "?", {"input": 0, "output": 0, "cache_read": 0, "cache_write": 0,
                                                   "agents": 0, "seconds": 0})
        for u in a.usage.values():
            for k in u:
                ph[k] += u[k]
        ph["agents"] += 1
        ph["seconds"] += secs
        if a.t0 and a.t1:
            spans.setdefault(a.phase or "?", []).append((a.t0, a.t1))
    for name, ph in per_phase.items():
        wall, end = 0.0, None
        for t0, t1 in sorted(spans.get(name, [])):
            if end is None or t0 > end:
                wall += (t1 - t0).total_seconds()
                end = t1
            elif t1 > end:
                wall += (t1 - end).total_seconds()
                end = t1
        ph["wall"] = wall
    return {"models": per_model, "phases": per_phase}


def now():
    return datetime.now(timezone.utc)
