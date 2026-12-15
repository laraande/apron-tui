#!/usr/bin/env python3
"""What a slice-build run is doing (docs/chain/CHAIN-2026-12-14.md, "Seeing and auditing
a run"), for the watcher and for you in any terminal. Read only.

    status.py [<out>] [--run wf_<id>] [--trace N] [--json] [--projects DIR]

<out> is the run's out directory (the workflow's `out` argument); with
neither it nor --run, the newest slice-build run. Exit 0, or 2 if no run
matches.
"""

import argparse
import json
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import runlog  # noqa: E402


def _ago(seconds):
    s = int(max(seconds, 0))
    if s < 60:
        return "%ds" % s
    if s < 3600:
        return "%dm" % (s // 60)
    return "%dh%02dm" % (s // 3600, s % 3600 // 60)


def collect(run, trace_n=10, now=None):
    now = now or runlog.now()
    t0, t1 = run.times()
    agents, runners = run.counts()
    running = []
    for a in run.running():
        running.append({"label": a.label, "phase": a.phase, "for": (now - a.t0).total_seconds() if a.t0 else None,
                        "last": (now - a.t1).total_seconds() if a.t1 else None})
    if running:
        step = running[0]["phase"]
    elif run.finished:
        res = run.result or {}
        step = "ended: %s%s" % (res.get("status", "?"), " at " + str(res.get("stage")) if res.get("status") == "stopped" else "")
    else:
        step = "between steps"  # an agent just returned, or the run died without a record
    s = {
        "run": run.id, "row": run.row, "out": run.out, "worktree": run.worktree,
        "started": t0.isoformat() if t0 else None, "last_activity": t1.isoformat() if t1 else None,
        "step": step, "running": running,
        "done": [a.label for a in run.agents if a.done and not a.superseded],
        "agents": agents, "max_agents": runlog.MAX_AGENTS, "runners": runners, "max_runners": runlog.MAX_RUNNERS,
        "trace": run.trace()[-trace_n:] if trace_n else [],
        "commits": None, "dirty": None, "trusted": None, "resumes": run.resumes,
    }
    if run.finished and run.result:
        s["reason"] = runlog.clean(run.result.get("reason", ""), 300)
    if run.worktree and run.brief_commit and os.path.isdir(run.worktree):
        s["trusted"] = runlog.trusted(run)
    if s["trusted"]:
        log = runlog.git(run.worktree, "log", "--format=%h %s", run.brief_commit + "..HEAD")
        if log is not None:
            s["commits"] = [runlog.clean(x, 100) for x in log.splitlines()]
        st = runlog.git(run.worktree, "status", "--porcelain")
        if st is not None:
            s["dirty"] = [runlog.clean(x, 100) for x in st.splitlines()]
    return s


def _clock(t):
    """A time as local HH:MM, or ? (a trace line may give year 1)."""
    try:
        return t.astimezone().strftime("%H:%M") if t else "?"
    except (OverflowError, ValueError, OSError):
        return "?"


def render(s, now=None):
    now = now or runlog.now()
    started = runlog.parse_time(s["started"]) if s["started"] else None
    out = ["run     %s  %s  started %s (%s ago)%s" % (s["run"], s["row"] or "?", _clock(started),
                                                      _ago((now - started).total_seconds()) if started else "?",
                                                      ", resumed %d" % s["resumes"] if s.get("resumes") else ""),
           "out     %s" % s["out"]]
    if s["running"]:
        for r in s["running"]:
            out.append('step    %s: "%s" running %s, last activity %s ago' % (
                r["phase"], runlog.clean(r["label"], 40), _ago(r["for"] or 0), _ago(r["last"] or 0)))
    else:
        out.append("step    " + s["step"])
    if s.get("reason"):
        out.append("reason  " + s["reason"])
    out.append("agents  %d/%d   runners %d/%d   done: %s" % (s["agents"], s["max_agents"], s["runners"],
                                                         s["max_runners"], ", ".join(runlog.clean(x, 40) for x in s["done"]) or "-"))
    out.append("trace   (last %d)" % len(s["trace"]) if s["trace"] else "trace   (none yet)")
    for t in s["trace"]:
        tm = runlog.parse_time(t["time"])
        out.append("  %s %-14s %-8s %-4s %s" % (_clock(tm) if tm else "  ?  ", t["label"], t["kind"], t["item"], t["text"]))
    if s.get("trusted") is False:
        out.append("commits (worktree not trusted: its .git is not the main checkout's repository)")
    elif s["commits"] is None:
        out.append("commits (worktree not readable)")
    else:
        out.append("commits since the brief: %d%s" % (len(s["commits"]), "  (last: %s)" % s["commits"][0] if s["commits"] else ""))
    if s["dirty"]:
        out.append("dirty   " + ("\n        ".join(s["dirty"][:10])) + ("\n        … %d more" % (len(s["dirty"]) - 10) if len(s["dirty"]) > 10 else ""))
    elif s["dirty"] is not None:
        out.append("dirty   none")
    return "\n".join(out)


def main(argv=None):
    ap = argparse.ArgumentParser(description="What a slice-build run is doing.")
    ap.add_argument("out", nargs="?", help="the run's out directory (default: the newest run)")
    ap.add_argument("--run", help="a run id, wf_...")
    ap.add_argument("--trace", type=int, default=10, help="trace lines to show (default 10)")
    ap.add_argument("--json", action="store_true")
    ap.add_argument("--projects", default=runlog.PROJECTS, help=argparse.SUPPRESS)
    a = ap.parse_args(argv)
    run = runlog.find_run(out=a.out, run_id=a.run, projects=a.projects)
    if run is None:
        print("status: no slice-build run found" + (" with out " + runlog.clean(a.out) if a.out else ""), file=sys.stderr)
        return 2
    s = collect(run, a.trace)
    print(json.dumps(s, indent=1) if a.json else render(s))
    return 0


if __name__ == "__main__":
    sys.exit(main())
