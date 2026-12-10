#!/usr/bin/env python3
"""Everything about one slice-build run as one JSON object: its arguments,
result and log lines (once it has ended), each agent's times, model,
tokens and trace lines, the cost and time per model and per phase, and
the audit's flags. The chain-retro skill reads it; so can a timeline view.
Read only.

    run_data.py [<out>] [--run wf_<id>] [--projects DIR]

Exit 0, or 2 if no run matches.
"""

import argparse
import json
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import audit_run  # noqa: E402
import runlog  # noqa: E402


def _iso(t):
    return t.isoformat() if t else None


def _agent(a):
    return {"id": a.id, "label": runlog.clean(a.label, 60), "phase": a.phase, "runner": a.is_runner,
            "model": a.model, "done": a.done, "superseded": a.superseded, "t0": _iso(a.t0), "t1": _iso(a.t1),
            "seconds": (a.t1 - a.t0).total_seconds() if a.t0 and a.t1 else None,
            "tool_calls": len(a.calls), "usage": a.usage,
            "nested": [_agent(n) for n in a.nested]}


def collect(run):
    t0, t1 = run.times()
    trace = run.trace()
    agents = [_agent(a) for a in run.agents]
    for a in agents:
        a["trace"] = [t for t in trace if t["label"] == a["label"]]
    res = run.result
    return {
        "run": run.id, "row": run.row, "out": run.out, "worktree": run.worktree, "brief_commit": run.brief_commit,
        "started": _iso(t0), "ended": _iso(t1) if run.finished else None,
        "wall_seconds": (t1 - t0).total_seconds() if t0 and t1 else None,
        "result": {k: (runlog.clean(v, 2000) if isinstance(v, str) else v)
                   for k, v in res.items() if k in ("status", "stage", "reason", "agents", "runners", "by_hand", "builder")} if res else None,
        "logs": [runlog.clean(x, 2000) for x in run.logs],
        "counts": dict(zip(("agents", "runners"), run.counts()), resumes=run.resumes),
        "caps": {"agents": runlog.MAX_AGENTS, "runners": runlog.MAX_RUNNERS},
        "agents": agents,
        "costs": runlog.costs(run),
        "audit": audit_run.Audit(run).all(),
        "trace_unmatched": [t for t in trace if not any(t["label"] == a["label"] for a in agents)],
    }


def main(argv=None):
    ap = argparse.ArgumentParser(description="One slice-build run as JSON.")
    ap.add_argument("out", nargs="?", help="the run's out directory (default: the newest run)")
    ap.add_argument("--run", help="a run id, wf_...")
    ap.add_argument("--projects", default=runlog.PROJECTS, help=argparse.SUPPRESS)
    a = ap.parse_args(argv)
    run = runlog.find_run(out=a.out, run_id=a.run, projects=a.projects)
    if run is None:
        print("run_data: no slice-build run found", file=sys.stderr)
        return 2
    print(json.dumps(collect(run), indent=1))
    return 0


if __name__ == "__main__":
    sys.exit(main())
