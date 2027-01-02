"""Tests for maintain.py. Run by `make hooktest`."""

import contextlib
import io
import json
import os
import subprocess
import sys
import tempfile
import unittest
import unittest.mock
from datetime import datetime, timezone

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import maintain  # noqa: E402

NOW = datetime(2026, 12, 11, 12, 0, tzinfo=timezone.utc)
DAY = 86400

COUPLED = """# comment
CLAUDE.md full
.claude/*	full
docs/PLAN.md   go test ./tools/pages-index
docs/review/*  python3 -I -B -m unittest discover -s .claude/scripts -p test_nits.py
"""

BACKLOG = """# Backlog

Intro.

## Bugs

### `tail --save` writes over an account file it cannot read

- **What goes wrong:** it writes.
- **Fix:** refuse. Fix lane.

### `tail --save` refuses to replace a guest

- **Kind:** bug
- **What goes wrong:** it refuses.
- **Fix:** the user decides whether `tail --save` follows `login` here. If so, a test.

## Before the first release

### Name the binary (the user decides)

- **Kind:** chore
- **What:** `apron-tui` is long to type.
- **Candidates:** smock, pinny.
- **Why later, and a decision:** decide before the first release, since folders move.

### Release workflow

- **What:** a workflow.
- **Done when:** it runs.

## Any time

### Clickable URLs (the user decides)

- **What:** a long URL wraps.
- **Proposal:** OSC 8.
"""

TOOLING = """# Tooling backlog

Rules.

## Now

### Close the gaps the chain left (M2.5c)

What hurt: no hook checks a builder's diff.
Evidence: pull request #305; hits: 6 slices for the PLAN
rows; #244 also left its lines open.
Fix sketch: a hook.
Size: M.

### The thin \x1b[31mworkflow

What hurt: reruns.
Evidence: the review; hits: not recorded as a count in the review.
Fix sketch: a small workflow. Size of the change: unknown.
Size: L.

### No size here

What hurt: something.

## Parked

Each line: title; why parked; what un-parks it.

### The chain

#### A chain for each slice (the user decides)

Stage 3; un-parks if revived.

#### A timeline

Shows runs; un-parks with the chain.

### Other

#### One way to push a claim

Hit once; un-parks on a failure.
"""

PLAN = """# Plan

## Increments

| Inc | Scope | What the user can try | Status |
|---|---|---|---|
| **M2.3** | sign-in | sign in | done |
| **M2.9** | one PR | try it | in review; #70 |

## Now: M2.5, tooling

| Slice | Scope | \u00a712 criteria | Status | PR |
|---|---|---|---|---|
| **a** docs | the docs | none | done | #306 |
| **b** remove \x1b[31mit | scripts | none | in review | #307 |
| **c** gaps | hooks, see #1 | none | in review; brief `docs/briefs/x.md` | #308 |
| **d** two parts | a workflow | none | in review | #309, #310 |
| **e** move | folders | none | in progress (`chore/x`) | #311 |
| **f** later | more | none | planned | |

## Done

### M2.4: history

| Slice | Scope | \u00a712 criteria | Status | PR |
|---|---|---|---|---|
| **g** mouse | wheel | item 29 | in review; closes item 29 | #296 |
"""


COVERAGE = """### M3

1. Rows.
2. Mentions.

### M4

6. Unknown kinds.
6a. `/upload`.
7. No fetch.
"""


def plan_text(*sections, coverage=""):
    """A PLAN of (heading, [(slice, criteria, status, PR)]) sections; a heading "# x" is a ### one."""
    out = ["# Plan", ""]
    for heading, rows in sections:
        out += ["##" + ("" if heading.startswith("#") else " ") + heading, ""]
        if rows:
            out += ["| Slice | Scope | \u00a712 criteria | Status | PR |", "|---|---|---|---|---|"]
            out += ["| %s | scope | %s | %s | %s |" % r for r in rows] + [""]
    return "\n".join(out + ["## Design coverage", "", coverage])


def pr(number, title="feat(x): a change", draft=False, files=("internal/x.go",), add=10, rm=2,
       mergeable="MERGEABLE", checks=None, body="", head=None, state="CLEAN", accepted=None):
    return {
        "baseRefName": "main", "autoMergeRequest": {"enabledAt": accepted} if accepted else None,
        "number": number, "title": title, "isDraft": draft, "mergeable": mergeable, "mergeStateStatus": state,
        "files": [{"path": p} for p in files], "additions": add, "deletions": rm,
        "statusCheckRollup": [{"__typename": "CheckRun", "status": "COMPLETED", "conclusion": "SUCCESS"}]
        if checks is None else checks,
        "body": body, "headRefName": head or "fix/b%d" % number,
    }


class PureTest(unittest.TestCase):
    def setUp(self):
        self.pats = maintain.coupled_patterns(COUPLED)

    def test_coupled_patterns_skip_comments_and_blanks(self):
        self.assertEqual(self.pats, ["CLAUDE.md", ".claude/*", "docs/PLAN.md", "docs/review/*"])

    def test_docs_only_mirrors_docs_only_sh(self):
        self.assertTrue(maintain.docs_only(["docs/DESIGN.md", "README-x.md"], self.pats))
        self.assertFalse(maintain.docs_only(["docs/DESIGN.md", "internal/x.go"], self.pats))
        self.assertFalse(maintain.docs_only([".claude/skills/a/SKILL.md"], self.pats))  # `*` matches `/`
        self.assertFalse(maintain.docs_only(["docs/PLAN.md"], self.pats))
        self.assertFalse(maintain.docs_only([], self.pats))

    def test_ci_state(self):
        ok = {"__typename": "CheckRun", "name": "a", "status": "COMPLETED", "conclusion": "SUCCESS"}
        skip = {"__typename": "CheckRun", "name": "b", "status": "COMPLETED", "conclusion": "SKIPPED"}
        bad = {"__typename": "CheckRun", "name": "c", "status": "COMPLETED", "conclusion": "FAILURE"}
        run = {"__typename": "CheckRun", "name": "d", "status": "IN_PROGRESS", "conclusion": ""}
        ctx_pending = {"__typename": "StatusContext", "context": "e", "state": "PENDING"}
        ctx_ok = {"__typename": "StatusContext", "context": "f", "state": "SUCCESS"}
        self.assertEqual(maintain.ci_state([ok, skip, ctx_ok]), "green")
        self.assertEqual(maintain.ci_state([ok, bad, run]), "red")
        self.assertEqual(maintain.ci_state([ok, run]), "running")
        self.assertEqual(maintain.ci_state([ok, ctx_pending]), "running")
        self.assertEqual(maintain.ci_state([]), "no checks")

    def test_backlog_pr_by_title_or_files(self):
        self.assertTrue(maintain.is_backlog_pr(pr(1, title="docs(backlog): a bug entry", files=("docs/BACKLOG.md", "docs/review/nits/x.md"))))
        self.assertTrue(maintain.is_backlog_pr(pr(2, title="docs: an entry", files=("docs/BACKLOG.md",))))
        self.assertTrue(maintain.is_backlog_pr(pr(4, files=("docs/backlog/bugs/a.md", "docs/BACKLOG.md"))))
        self.assertFalse(maintain.is_backlog_pr(pr(3, files=("docs/BACKLOG.md", "internal/x.go"))))
        self.assertFalse(maintain.is_backlog_pr(pr(5, files=("docs/backlog/bugs/a.md", "docs/tooling/now/b.md"))))
        self.assertFalse(maintain.is_backlog_pr(pr(6, files=())))

    def test_merge_order_docs_only_then_small_and_skips_drafts_and_backlog(self):
        prs = [
            pr(10, add=500, rm=100),
            pr(11, files=("docs/DESIGN.md",), add=300, rm=0),
            pr(12, add=5, rm=1),
            pr(13, draft=True, add=1, rm=0),
            pr(14, title="docs(backlog): entry", files=("docs/BACKLOG.md",), add=10, rm=0),
            pr(15, files=("docs/TERMINALS.md",), add=20, rm=0),
        ]
        self.assertEqual([p["number"] for p in maintain.merge_order(prs, self.pats)], [15, 11, 12, 10])

    def test_deferred_items(self):
        body = """## Summary

text

## Deferred

- **C1** (bug): `tail --save` writes over an account file it cannot read. It is in
  docs/BACKLOG.md under Bugs ("`tail --save` writes over an account file it cannot read").
- **gates.py** still uses the configured URL. A small follow-up.

🤖 Generated with [Claude Code](https://claude.com/claude-code)
"""
        items = maintain.deferred_items(body)
        self.assertEqual(len(items), 2)
        self.assertIn("under Bugs", items[0])  # continuation lines join the item
        self.assertTrue(items[1].startswith("**gates.py**"))

    def test_deferred_none_and_missing(self):
        self.assertEqual(maintain.deferred_items("## Deferred\n\nNone.\n\n## Other\n- x\n"), [])
        self.assertEqual(maintain.deferred_items("## Summary\n- x\n"), None)

    def test_deferred_prose_and_numbered_items_are_items(self):
        body = ("## Deferred\n\nNone from the reviews. Out of scope: R17.\n\nOne audit flag stays.\n\n"
                "1. C1 (bug): a thing\n   that wraps.\n2) C2: another\n")
        self.assertEqual(maintain.deferred_items(body), [
            "None from the reviews. Out of scope: R17.", "One audit flag stays.",
            "C1 (bug): a thing that wraps.", "C2: another"])
        self.assertEqual(maintain.deferred_items("## Deferred\n\nNone\n"), [])

    def test_deferred_stops_at_next_heading(self):
        self.assertEqual(maintain.deferred_items("## Deferred\n\n- a\n\n## Notes\n\n- b\n"), ["a"])

    def test_entry_for_finds_the_longest_title_named(self):
        titles = maintain.backlog_titles(BACKLOG)
        item = 'C1: ... under Bugs ("`tail --save` writes over an account file it cannot read").'
        self.assertEqual(maintain.entry_for(item, titles), "`tail --save` writes over an account file it cannot read")
        # backticks dropped on one side still match
        self.assertEqual(maintain.entry_for("see Release workflow", titles), "Release workflow")
        self.assertEqual(maintain.entry_for("see tail --save refuses to replace a guest", titles),
                         "`tail --save` refuses to replace a guest")
        self.assertIsNone(maintain.entry_for("a small follow-up", titles))

    def test_decides_lists_title_and_fix_entries_with_their_question(self):
        got = maintain.decides(BACKLOG)
        self.assertEqual([(s, t, k) for s, t, k, _ in got], [
            ("Bugs", "`tail --save` refuses to replace a guest", "bug"),
            ("Before the first release", "Name the binary (the user decides)", "chore"),
            ("Any time", "Clickable URLs (the user decides)", None),  # no Kind: None, never a guess
        ])
        self.assertEqual([k for k, _ in got[0][3]], ["Fix"])
        self.assertTrue(got[0][3][0][1].startswith("the user decides whether"))
        self.assertEqual(got[1][3], [("What", "`apron-tui` is long to type."),
                                     ("Why later, and a decision", "decide before the first release, since folders move.")])
        self.assertEqual(got[2][3], [("What", "a long URL wraps.")])

    def test_last_push_from_activity(self):
        events = [
            {"ref": "refs/heads/chore/a", "timestamp": "2026-12-10T00:00:00Z", "activity_type": "push"},
            {"ref": "refs/heads/chore/a", "timestamp": "2026-12-01T00:00:00Z", "activity_type": "branch_creation"},
            {"ref": "refs/heads/chore/b", "timestamp": "2026-12-09T00:00:00Z", "activity_type": "branch_deletion"},
            {"ref": "refs/tags/v1", "timestamp": "2026-12-09T00:00:00Z", "activity_type": "push"},
        ]
        got = maintain.last_push(events)
        self.assertEqual(got, {"chore/a": datetime(2026, 12, 10, tzinfo=timezone.utc)})

    def test_stale(self):
        t = NOW.timestamp()
        branches = [
            ("main", t - 30 * DAY), ("gh-pages", t - 30 * DAY),
            ("chore/fresh", t - 1 * DAY),                # pushed yesterday
            ("chore/claim", t - 30 * DAY),               # tip is main's old commit; the activity says 5 days
            ("fix/draft", t - 4 * DAY),                  # draft PR, no push for 4 days
            ("fix/open", t - 9 * DAY),                   # an open, ready PR: list 1's, not stale
            ("fix/dropped", t - 8 * DAY),                # newest PR closed: a dropped claim
            ("docs/nopr", t - 3 * DAY - 60),             # just past three days, no PR
            ("chore/claim2", t - 7 * DAY),               # an open draft and a newer merged PR: the open one counts
        ]
        prs = [
            {"number": 5, "headRefName": "fix/draft", "state": "OPEN", "isDraft": True},
            {"number": 6, "headRefName": "fix/open", "state": "OPEN", "isDraft": False},
            {"number": 7, "headRefName": "fix/dropped", "state": "CLOSED", "isDraft": True},
            {"number": 9, "headRefName": "fix/dropped", "state": "CLOSED", "isDraft": True},
            {"number": 3, "headRefName": "chore/claim2", "state": "OPEN", "isDraft": True},
            {"number": 8, "headRefName": "chore/claim2", "state": "MERGED", "isDraft": False},
        ]
        prs.append({"number": 10, "headRefName": "fix/dropped", "state": "OPEN", "isDraft": False,
                    "isCrossRepository": True})  # a fork's PR with our branch's name
        pushes = {"chore/claim": datetime(2026, 12, 6, 12, 0, tzinfo=timezone.utc)}
        got = maintain.stale(branches, prs, pushes, NOW, 3)
        self.assertEqual([(b, d, what) for b, d, what, _ in got], [
            ("fix/dropped", 8, "closed #9"),
            ("chore/claim2", 7, "draft #3"),
            ("chore/claim", 5, "no PR"),
            ("fix/draft", 4, "draft #5"),
            ("docs/nopr", 3, "no PR"),
        ])
        self.assertEqual([src for _, _, _, src in got], ["commit", "commit", "push", "commit", "commit"])


class SnapshotTest(unittest.TestCase):
    def test_a_revision_from_before_the_entry_files(self):
        env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
        with tempfile.TemporaryDirectory() as repo, tempfile.TemporaryDirectory() as snap, \
                unittest.mock.patch.object(maintain, "REPO", repo), unittest.mock.patch.dict(os.environ, env, clear=True):
            def git(*args):
                subprocess.run(("git", "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false",
                                "-C", repo) + args, check=True, capture_output=True)
            git("init", "-q")
            os.mkdir(os.path.join(repo, "docs"))
            for name in ("PLAN.md", "other.md"):
                with open(os.path.join(repo, "docs", name), "w", encoding="utf-8") as f:
                    f.write("x\n")
            git("add", "-A")
            git("commit", "-q", "-m", "x")
            self.assertTrue(maintain.snapshot("HEAD", snap))
            self.assertEqual(os.listdir(os.path.join(snap, "docs")), ["PLAN.md"])
            self.assertFalse(maintain.snapshot("no-such-rev", snap))


class ReportTest(unittest.TestCase):
    """report() over a fake gh and git, and a snapshot folder."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        snap = self.tmp.name
        self.snap = snap

        def put(rel, text):
            path = os.path.join(snap, rel)
            os.makedirs(os.path.dirname(path), exist_ok=True)
            with open(path, "w", encoding="utf-8") as f:
                f.write(text)

        put("docs/BACKLOG.md", BACKLOG)
        put("docs/TOOLING.md", TOOLING)
        put("docs/PLAN.md", PLAN)
        put(".github/scripts/docs-coupled.txt", COUPLED)
        self.put = put
        t = NOW.timestamp()
        deferred = ("## Deferred\n\n- C1: `tail --save` writes over an account file it cannot read, in BACKLOG.\n"
                    "- C2: \x1b]52;c;evil\x07a follow-up\n\n🤖 Generated\n")
        self.open_prs = [
            pr(20, title="feat(ui): sidebar \x1b[31m(M2.2c)", add=400, rm=20, body=deferred,
               mergeable="CONFLICTING", head="m2/sidebar"),
            pr(21, title="docs(design): a fix", files=("docs/DESIGN.md",), add=3, rm=3, body="## Deferred\n\nNone.\n"),
            pr(22, title="docs(backlog): a new bug", files=("docs/BACKLOG.md",), add=12, rm=0),
            pr(23, title="chore(x): wip", draft=True, head="chore/wip"),
        ]
        self.all_prs = [{"number": p["number"], "headRefName": p["headRefName"], "state": "OPEN",
                         "isDraft": p["isDraft"]} for p in self.open_prs]
        self.refs = "\n".join("%s\x00%d" % (b, t - d * DAY) for b, d in [
            ("main", 0), ("m2/sidebar", 1), ("fix/b21", 1), ("fix/b22", 1), ("chore/wip", 6)])
        self.calls = []
        self.fail = set()
        self.activity = {}  # branch -> its activity events
        self.titles = {}  # a branch's ref -> git grep's title lines
        # gh pr view <n> --json state, by number
        self.states = {"70": "OPEN", "307": "MERGED", "308": "OPEN", "309": "MERGED", "310": "OPEN",
                       "296": "MERGED"}

    def tearDown(self):
        self.tmp.cleanup()

    def fake(self, argv):
        self.calls.append(argv)
        key = " ".join(argv[:3])
        for f in self.fail:
            if f in key:
                return None
        if argv[:3] == ["gh", "pr", "list"] and "open" in argv:
            return json.dumps(self.open_prs)
        if argv[:3] == ["gh", "pr", "list"]:
            return json.dumps(self.all_prs)
        if argv[:3] == ["gh", "pr", "view"]:
            return json.dumps({"state": self.states[argv[3]]}) if argv[3] in self.states else None
        if argv[:2] == ["gh", "api"]:
            ref = argv[2].split("ref=refs/heads/")[1].split("&")[0] if "ref=" in argv[2] else None
            return json.dumps(self.activity.get(ref, []))
        if argv[:2] == ["git", "for-each-ref"]:
            return self.refs
        if argv[:2] == ["git", "grep"]:
            return self.titles.get(argv[argv.index("--") - 1])  # none by default: main's titles only
        raise AssertionError("unexpected call %r" % argv)

    def report(self):
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            code = maintain.report(self.fake, self.snap, NOW, 3)
        return code, out.getvalue()

    def test_a_pr_behind_main_says_so(self):
        # #658, #659: each green, red together. The ruleset refuses a PR behind main.
        self.open_prs[1]["mergeStateStatus"] = "BEHIND"
        self.open_prs.append(pr(24, add=5, rm=0))
        _, out = self.report()
        one = out.split("1. Ready to merge")[1].split("2. Backlog PRs")[0]
        self.assertIn("behind main", one.split("#21")[1].split("#24")[0])
        self.assertIn("merges cleanly", one.split("#24")[1].split("#20")[0])
        self.assertIn("conflicts with main", one.split("#20")[1])
        fields = next(a[a.index("--json") + 1] for a in self.calls if a[:3] == ["gh", "pr", "list"] and "open" in a)
        self.assertIn("mergeStateStatus", fields.split(","))

    def test_the_queue_of_accepted_prs(self):
        red = [{"__typename": "CheckRun", "status": "COMPLETED", "conclusion": "FAILURE"}]
        self.open_prs = [pr(31, state="BEHIND", accepted="2026-12-28T20:02:00Z"),
                         pr(32, state="BEHIND", accepted="2026-12-28T20:03:00Z"),
                         pr(33, state="BEHIND"),
                         pr(34, state="DIRTY", mergeable="CONFLICTING", accepted="2026-12-28T20:01:00Z"),
                         pr(35, state="DIRTY", mergeable="CONFLICTING", accepted="2026-12-28T20:04:00Z"),
                         pr(36, state="DIRTY", mergeable="CONFLICTING"),
                         pr(37, state="BLOCKED", checks=red, accepted="2026-12-28T20:00:00Z"),
                         pr(38, title="docs(backlog): x", files=("docs/BACKLOG.md",), state="BEHIND")]
        _, out = self.report()
        line = {n: out.split("#%d " % n)[1].split("\n   #")[0].split("deferred")[0] for n in range(31, 39)}
        self.assertIn("behind main, accepted: next to merge", line[31])
        self.assertIn("behind main, accepted: waits its turn", line[32])
        self.assertIn("behind main: updated once you accept it", line[33])
        self.assertIn("conflicts with main, accepted: its session's turn to fix it", line[34])
        self.assertIn("conflicts with main, accepted: waits its turn", line[35])
        self.assertIn("conflicts with main: its session fixes it once no accepted PR waits", line[36])
        self.assertIn("accepted, but not in the queue: ci is red", line[37])
        self.assertIn("behind main: updated once you accept it", line[38])

    def test_an_accepted_pr_waiting_for_ci_is_next(self):
        self.open_prs = [pr(31, state="BLOCKED", accepted="2026-12-28T20:02:00Z")]
        _, out = self.report()
        self.assertIn("known once ci is green, accepted: next to merge", out)
        fields = next(a[a.index("--json") + 1] for a in self.calls if a[:3] == ["gh", "pr", "list"] and "open" in a)
        self.assertLessEqual({"autoMergeRequest", "baseRefName"}, set(fields.split(",")))

    def test_blocked_says_behind_is_not_known(self):
        # GitHub answers BLOCKED, not BEHIND, while the checks run or fail.
        self.open_prs[1]["mergeStateStatus"] = "BLOCKED"
        _, out = self.report()
        line = out.split("1. Ready to merge")[1].split("#21")[1].split("#20")[0]
        self.assertIn("behind main or not: known once ci is green", line)
        self.assertNotIn("merges cleanly", line)

    def test_a_backlog_pr_behind_main_says_so(self):
        self.open_prs.append(pr(25, title="docs(backlog): old", files=("docs/BACKLOG.md",), state="BEHIND"))
        self.open_prs.append(pr(26, title="docs(backlog): wip", files=("docs/BACKLOG.md",), state="BEHIND", draft=True))
        _, out = self.report()
        two = out.split("2. Backlog PRs")[1].split("3. Waiting")[0]
        self.assertIn("behind main", two.split("#25")[1].split("#26")[0])
        self.assertNotIn("behind main", two.split("#26")[1])
        self.assertIn(", draft", two.split("#26")[1])

    def test_the_lists(self):
        code, out = self.report()
        self.assertEqual(code, 0)
        for head in ("1. Ready to merge", "2. Backlog PRs", "3. Waiting on your decision",
                     "4. Tooling backlog", "5. Stale", "7. PLAN rows"):
            self.assertIn(head, out)
        one = out.split("1. Ready to merge")[1].split("2. Backlog PRs")[0]
        self.assertLess(one.index("#21"), one.index("#20"))  # docs-only first
        self.assertNotIn("#22", one)
        self.assertNotIn("#23", one)
        self.assertIn("conflicts", one)
        self.assertIn('C1: entry "`tail --save` writes over an account file it cannot read"', one)
        self.assertIn("C2", one)
        self.assertIn("no entry found", one)
        self.assertIn("#22", out.split("2. Backlog PRs")[1].split("3. Waiting")[0])
        three = out.split("3. Waiting on your decision")[1].split("4. Tooling backlog")[0]
        self.assertIn("Name the binary (the user decides) (Before the first release, chore)", three)
        self.assertIn("Clickable URLs (the user decides) (Any time, no kind)", three)
        self.assertNotIn("patterns", out)
        self.assertNotIn("proposals", out)
        five = out.split("5. Stale")[1].split("7. PLAN rows")[0]
        self.assertIn("chore/wip", five)
        self.assertIn("draft #23", five)
        self.assertNotIn("m2/sidebar", five)

    def test_server_text_is_cleaned(self):
        _, out = self.report()
        self.assertNotIn("\x1b", out)
        self.assertNotIn("\x07", out)

    def test_read_only_calls(self):
        self.report()
        for argv in self.calls:
            self.assertIn(argv[:3], (["gh", "pr", "list"], ["gh", "pr", "view"], ["gh", "api", argv[2]],
                                     ["git", "for-each-ref", argv[2]], ["git", "grep", "-h"]))
            if argv[:2] == ["gh", "api"]:
                self.assertNotIn("-X", argv)
                self.assertNotIn("--method", argv)
                self.assertNotIn("-f", argv)

    def test_branch_name_never_an_option(self):
        self.open_prs[0]["headRefName"] = "--output=/tmp/x"
        self.report()
        self.assertFalse(any(a.startswith("refs/remotes/origin/--") for argv in self.calls for a in argv))

    def test_activity_is_asked_per_old_branch(self):
        # GitHub's activity ignores `page`, and 100 events cover hours: a claim pushed
        # a day ago on main's old tip must come from its own branch's activity.
        self.activity["chore/wip"] = [{"ref": "refs/heads/chore/wip", "activity_type": "push",
                                       "timestamp": "2026-12-10T12:00:00Z"}]
        _, out = self.report()
        self.assertNotIn("chore/wip", out.split("5. Stale")[1])
        asked = [a[2] for a in self.calls if a[:2] == ["gh", "api"]]
        self.assertEqual(len(asked), 1)  # only the branch old by its commit
        self.assertIn("ref=refs/heads/chore/wip", asked[0])

    def test_activity_failure_is_incomplete(self):
        self.fail = {"gh api"}
        code, out = self.report()
        self.assertEqual(code, 1)
        self.assertIn("incomplete", out.split("5. Stale")[1])
        self.refs += "\nchore/old2\x00%d" % (NOW.timestamp() - 9 * DAY)
        self.calls = []
        self.report()
        self.assertEqual(len([a for a in self.calls if a[:2] == ["gh", "api"]]), 1)  # stops at the first failure

    def test_worktrees_prune_would_offer(self):
        got = [{"path": "/w/apron-tui-a", "branch": "chore/a", "reasons": [], "pr": 5, "ignored": []},
               {"path": "/w/apron-tui-b", "branch": "fix/b", "reasons": ["its pull request #6 is open"], "pr": None,
                "ignored": []},
               {"path": "/w/apron-tui-\x1b[31mc", "branch": "chore/c", "reasons": [], "pr": 7, "ignored": []}]
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            code = maintain.report(self.fake, self.snap, NOW, 3, lambda: got)
        six = out.getvalue().split("6. Worktrees")[1]
        self.assertEqual(code, 0)
        self.assertIn("/w/apron-tui-a: chore/a, #5 merged", six)
        self.assertNotIn("apron-tui-b", six)
        self.assertIn("1 other branch worktree(s) kept", six)
        self.assertNotIn("\x1b", six)

    def test_a_lock_whose_session_is_gone_is_listed(self):
        got = [{"path": "/w/it's a", "branch": "chore/a", "reasons": ["locked: x"], "pr": None, "ignored": [], "lock": "gone"},
               {"path": "/w/b", "branch": "fix/b", "reasons": ["locked: y"], "pr": None, "ignored": [], "lock": "live"}]
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            code = maintain.report(self.fake, self.snap, NOW, 3, lambda: got)
        six = out.getvalue().split("6. Worktrees")[1].split("7. PLAN")[0]
        self.assertEqual(code, 0)
        self.assertIn("/w/it's a: chore/a, locked by a session that is gone", six)
        self.assertNotIn("none", six)
        self.assertNotIn("/w/b", six)
        self.assertIn("1 other branch worktree(s) kept", six)

    def test_a_gone_sessions_worktree_prune_would_offer_is_listed_once(self):
        got = [{"path": "/w/a", "branch": "chore/a", "reasons": [], "pr": 7, "ignored": [], "lock": "gone"},
               {"path": "/w/b", "branch": "fix/b", "reasons": ["gh pr: HTTP 401", "also locked"], "pr": None,
                "ignored": [], "lock": "gone"},
               {"path": "/w/c", "branch": "fix/c", "reasons": ["locked: y"], "pr": None, "ignored": [], "lock": "live"}]
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            maintain.report(self.fake, self.snap, NOW, 3, lambda: got)
        six = out.getvalue().split("6. Worktrees")[1].split("7. PLAN")[0]
        self.assertIn("/w/a: chore/a, #7 merged, locked by a session that is gone", six)
        self.assertEqual(six.count("/w/a"), 1)
        self.assertEqual(six.count("/w/b"), 1)
        self.assertIn("1 other branch worktree(s) kept", six)

    def test_worktrees_failing_is_incomplete(self):
        for got in (None, [{"path": "/w/a", "branch": "chore/a", "reasons": ["gh pr: HTTP 401"], "pr": None,
                            "ignored": []}]):
            out = io.StringIO()
            with contextlib.redirect_stdout(out):
                code = maintain.report(self.fake, self.snap, NOW, 3, lambda: got)
            self.assertEqual(code, 1)
            self.assertIn("incomplete", out.getvalue().split("6. Worktrees")[1])

    def test_handcheck_windows_of_merged_prs(self):
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            code = maintain.report(self.fake, self.snap, NOW, 3, None,
                                   lambda: ("lines", ["hc-compose: #376 merged", "hc-\x1b[31mx: #9 closed"]))
        eight = out.getvalue().split("8. Hand-check windows")[1]
        self.assertEqual(code, 0)
        self.assertIn("   hc-compose: #376 merged", eight)
        self.assertIn("hc-", eight.splitlines()[2])
        self.assertNotIn("\x1b", eight)
        self.assertIn("make worktree-prune", eight.splitlines()[0])

    def test_handcheck_windows_failing_is_incomplete_skipped_is_not(self):
        for got, code_want, line in ((("failed", "gh pr list: HTTP 401"), 1, "incomplete: gh pr list: HTTP 401"),
                                     (("skipped", "not in a rex terminal"), 0, "not looked at: not in a rex terminal")):
            out = io.StringIO()
            with contextlib.redirect_stdout(out):
                code = maintain.report(self.fake, self.snap, NOW, 3, None, lambda: got)
            self.assertEqual(code, code_want)
            self.assertIn(line, out.getvalue().split("8. Hand-check windows")[1])

    def test_no_windows_list_when_not_given(self):
        _, out = self.report()
        self.assertNotIn("8. Hand-check windows", out)

    def test_windows_runs_handcheck_stale_only_in_rex(self):
        with unittest.mock.patch.dict(os.environ, {"REX_BLOCK": ""}):
            self.assertEqual(maintain._windows()[0], "skipped")
        ran = []

        def fake_run(argv, **kw):
            ran.append((argv, kw.get("env", {}).get("GH_TOKEN")))
            return subprocess.CompletedProcess(argv, 0, "hc-a: #5 merged\n\n", "")
        with unittest.mock.patch.dict(os.environ, {"REX_BLOCK": "block:x", "GH_TOKEN": "t"}), \
                unittest.mock.patch.object(maintain.subprocess, "run", fake_run):
            self.assertEqual(maintain._windows(), ("lines", ["hc-a: #5 merged"]))
        self.assertEqual(ran, [(["go", "run", "./tools/handcheck", "stale"], None)])

        def failing(argv, **kw):
            # as go run prints it: the program's error, then its own exit line
            return subprocess.CompletedProcess(argv, 1, "", "handcheck: gh pr list: HTTP 401\nexit status 1\n")
        with unittest.mock.patch.dict(os.environ, {"REX_BLOCK": "block:x"}), \
                unittest.mock.patch.object(maintain.subprocess, "run", failing):
            self.assertEqual(maintain._windows(), ("failed", "handcheck: gh pr list: HTTP 401"))

        def silent(argv, **kw):
            return subprocess.CompletedProcess(argv, 3, "", "")
        with unittest.mock.patch.dict(os.environ, {"REX_BLOCK": "block:x"}), \
                unittest.mock.patch.object(maintain.subprocess, "run", silent):
            self.assertEqual(maintain._windows(), ("failed", "handcheck stale: exit 3"))

        def no_go(argv, **kw):
            raise FileNotFoundError("go")
        with unittest.mock.patch.dict(os.environ, {"REX_BLOCK": "block:x"}), \
                unittest.mock.patch.object(maintain.subprocess, "run", no_go):
            self.assertEqual(maintain._windows()[0], "failed")
            self.assertIn("handcheck stale:", maintain._windows()[1])

    def test_main_passes_the_survey_of_this_repository(self):
        with unittest.mock.patch.object(maintain.worktree, "survey", return_value=[]) as s:
            self.assertEqual(maintain._worktrees(), [])
        s.assert_called_once_with(maintain.REPO)
        with unittest.mock.patch.object(maintain.worktree, "survey", side_effect=maintain.worktree.Refused("x")):
            self.assertIsNone(maintain._worktrees())

    def test_entry_in_an_open_backlog_pr_is_found(self):
        self.open_prs[0]["body"] = "## Deferred\n\n- C1: Sidebar flickers, in a backlog PR.\n"
        self.titles["refs/remotes/origin/fix/b22"] = "# Sidebar flickers\n"
        _, out = self.report()
        self.assertIn('C1: entry "Sidebar flickers"', out)

    def test_none_paragraph_is_a_note(self):
        self.open_prs[0]["body"] = "## Deferred\n\nNone from the reviews. Out of scope: R17.\n"
        _, out = self.report()
        self.assertIn("note: None from the reviews", out)
        self.assertNotIn("no entry found", out)

    def test_fork_pr_branch_is_not_read(self):
        self.open_prs[0]["isCrossRepository"] = True
        self.report()
        self.assertNotIn("refs/remotes/origin/m2/sidebar", [w for a in self.calls for w in a])

    def test_a_list_at_its_limit_says_so(self):
        self.open_prs = [pr(100 + i, head="fix/n%d" % i) for i in range(maintain.OPEN_LIMIT)]
        _, out = self.report()
        self.assertIn("may be more", out.split("2. Backlog PRs")[0])

    def test_run_replaces_bad_utf8(self):
        out = maintain._run([sys.executable, "-c", "import sys; sys.stdout.buffer.write(b'caf\\xe9')"])
        self.assertEqual(out, "caf\ufffd")

    def test_gh_failure_says_which_lists_are_incomplete(self):
        self.fail = {"gh pr list"}
        code, out = self.report()
        self.assertEqual(code, 1)
        self.assertIn("incomplete", out)
        self.assertIn("Name the binary", out)  # lists 3 and 4 still print
        self.assertIn("Close the gaps", out)

    def four(self):
        code, out = self.report()
        return code, out.split("4. Tooling backlog")[1].split("5. Stale")[0]

    def test_tooling_now_entries_with_size_and_hits(self):
        code, four = self.four()
        self.assertEqual(code, 0)
        self.assertIn("Close the gaps the chain left (M2.5c) [M; hits: 6 slices for the PLAN rows]", four)
        self.assertIn("workflow [L; hits: not recorded as a count in the review]", four)
        self.assertIn("No size here [no size; hits: none recorded]", four)
        self.assertNotIn("\x1b", four)
        self.assertIn("Now: 3 of at most 5", four)
        self.assertIn("Parked: 3", four)

    def test_tooling_now_past_five_says_so(self):
        more = "".join("### Extra %d\n\nSize: S.\n\n" % i for i in range(3))
        self.put("docs/TOOLING.md", TOOLING.replace("## Parked", more + "## Parked"))
        self.assertIn("Now: 6 of at most 5: over its limit", self.four()[1])

    def test_entries_in_files_of_their_own_count(self):
        self.put("docs/TOOLING.md", "# T\n\n## Now\n\nEntries: [tooling/now/](tooling/now/)\n\n## Parked\n\n"
                 "### Other\n\nEntries: [tooling/parked/other/](tooling/parked/other/)\n")
        self.put("docs/tooling/now/a.md", "# A hook is red\n\nWhat hurt: x. Hits: 2. Fix\nsketch: y. Size: S.\n")
        self.put("docs/tooling/parked/other/b.md", "# B\n\nNo hit.\n")
        self.put("docs/tooling/parked/other/c.md", "# C\n")
        code, four = self.four()
        self.assertEqual(code, 0)
        self.assertIn("A hook is red [S; hits: 2]", four)
        self.assertIn("Now: 1 of at most 5", four)
        self.assertIn("Parked: 2", four)

    def test_tooling_missing_is_incomplete(self):
        os.remove(os.path.join(self.snap, "docs/TOOLING.md"))
        code, four = self.four()
        self.assertEqual(code, 1)
        self.assertIn("incomplete", four)

    def test_a_deferred_item_may_name_a_tooling_entry(self):
        self.open_prs[0]["body"] = "## Deferred\n\n- C1: No size here, in the tooling backlog.\n"
        _, out = self.report()
        self.assertIn('C1: entry "No size here"', out)

    def test_a_deferred_item_may_name_a_known_gap_row(self):
        for name in ("DESIGN §9.10", "DESIGN 9.10", "DESIGN.md, §9.10", "design section 9.10", "DESIGN D§9.10"):
            with self.subTest(name=name):
                self.open_prs[0]["body"] = "## Deferred\n\n- C2: panel work per draw, a known gap in %s.\n" % name
                _, out = self.report()
                self.assertIn("C2: known gap, DESIGN §9.10", out)
                self.assertNotIn("no entry found", out)

    def test_another_design_section_is_no_known_gap(self):
        self.open_prs[0]["body"] = "## Deferred\n\n- C3: see DESIGN 9.1.\n"
        _, out = self.report()
        self.assertIn("C3: no entry found", out)

    def test_plan_rows_in_review_with_every_pr_merged(self):
        code, out = self.report()
        seven = out.split("7. PLAN rows")[1]
        self.assertEqual(code, 0)
        self.assertIn("Now: M2.5, tooling, b remove", seven)
        self.assertIn("#307 merged", seven)
        self.assertIn("M2.4: history, g mouse: #296 merged", seven)
        self.assertNotIn("\x1b", seven)
        for other in ("M2.9", "c gaps", "d two parts", "e move", "f later", "a docs"):
            self.assertNotIn(other, seven)
        asked = sorted(a[3] for a in self.calls if a[:3] == ["gh", "pr", "view"])
        self.assertEqual(asked, ["296", "307", "308", "309", "310", "70"])  # only rows in review; #1 is no PR cell

    def test_plan_rows_none(self):
        self.states.update({"307": "OPEN", "296": "CLOSED"})
        self.assertIn("none", self.report()[1].split("7. PLAN rows")[1])

    def test_plan_pr_state_failing_is_incomplete(self):
        del self.states["308"]
        code, out = self.report()
        self.assertEqual(code, 1)
        seven = out.split("7. PLAN rows")[1]
        self.assertIn("incomplete: gh pr view failed for #308", seven)
        self.assertIn("#307 merged", seven)

    def test_plan_command_exits_1_on_a_merged_row(self):
        with open(os.path.join(self.snap, "docs/PLAN.md"), encoding="utf-8") as f:
            text = f.read()
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            code, failed = maintain.plan_rows(self.fake, text)
        self.assertEqual((code, failed), (1, False))
        self.assertIn("set it to `done`", out.getvalue())
        self.states.update({"307": "OPEN", "296": "OPEN"})
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(maintain.plan_rows(self.fake, text), (0, False))

    def test_in_review_rows(self):
        rows = maintain.in_review(PLAN)
        self.assertEqual([(r[1][:5], r[2]) for r in rows], [
            ("M2.9", ["70"]), ("b rem", ["307"]), ("c gap", ["308"]), ("d two", ["309", "310"]), ("g mou", ["296"])])
        # An escaped pipe stays in its cell; a row in review with no PR number is skipped.
        t = "## X\n\n| Slice | Status | PR |\n|---|---|---|\n| **a** x \\| y | in review | #5 |\n| **b** | in review | |\n"
        self.assertEqual([(r[1], r[2]) for r in maintain.in_review(t)], [("a x \\| y", ["5"])])

    def plan(self, text, **states):
        """plan_rows' code and output over `text`, with pull requests' states by number ("n5")."""
        self.states = {k[1:]: v for k, v in states.items()}
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            code, failed = maintain.plan_rows(self.fake, text)
        return code, failed, out.getvalue()

    def test_plan_lists_a_finished_increment(self):
        # M4.1 stayed "Now" after its last slice, #776.
        text = plan_text(("Now: M4.1, the input", [("**a** x", "none of its own", "done", "#4"),
                                                   ("**b** y", "none of its own", "in review", "#5")]))
        code, _, out = self.plan(text, n5="MERGED")
        self.assertEqual(code, 1)
        # The row above may say that a part is not built yet, so the move waits for it.
        self.assertIn('Now: M4.1, the input: every slice is done once the rows above are: then move it to "Done"', out)
        # Also once its last row says done.
        code, _, out = self.plan(text.replace("in review", "done"))
        self.assertEqual(code, 1)
        self.assertIn('Now: M4.1, the input: every slice is done: move it to "Done"', out)

    def test_plan_reads_a_milestone_without_increments(self):
        # M5 to M7 have no minor number.
        for now, slice_cell in (("Now: M5, pipe", "**a** x"), ("Planned: M5, pipe", "**M5a** x")):
            with self.subTest(heading=now):
                text = plan_text((now, [(slice_cell, "item 1", "done", "#5")]), coverage="### M5\n\n1. Pipes.\n")
                code, _, out = self.plan(text)
                self.assertEqual(code, 1)
                self.assertIn(now + ": every slice is done", out)
                self.assertIn("M5a: no #5 at item 1 of M5", out)
        self.assertEqual(self.plan(plan_text(("Now: M4.4, y", [("**a** x", "none", "planned", "")]),
                                             ("Planned: M5, z", [("**M5a** x", "none", "done", "#5")])))[0], 0)

    def test_plan_a_row_that_is_no_slice_keeps_its_increment_open(self):
        done = ("**a** x", "none", "done", "#4")
        for row in (("**(fix)** w", "none", "in progress", ""), ("**b** `x | y`", "none", "done", "#5")):
            with self.subTest(row=row[0]):
                self.assertEqual(self.plan(plan_text(("Now: M4.1, x", [done, row]))), (0, False, "   none\n"))
        out = self.plan(plan_text(("Now: M4.1, x", [done, ("**(fix)** w", "item 7", "done", "#5")]), coverage=COVERAGE))[2]
        self.assertIn("every slice is done", out)
        self.assertNotIn("no #5", out)

    def test_plan_an_unfinished_increment_is_not_listed(self):
        for status, pr_cell, states in (("in review", "#5", {"n5": "OPEN"}), ("in review", "", {}),
                                        ("in progress (`m4/b`)", "#5", {"n5": "MERGED"}), ("planned", "", {}),
                                        ("deferred", "", {})):
            with self.subTest(status=status, pr=pr_cell):
                text = plan_text(("Now: M4.1, x", [("**a** x", "none", "done", "#4"), ("**b** y", "none", status, pr_cell)]))
                self.assertEqual(self.plan(text, **states), (0, False, "   none\n"))

    def test_plan_a_finished_planned_increment_waits_for_the_one_before(self):
        # docs/PLAN.md, "Two lanes": M4.3's rows stay under "Planned" until M4.2 is done.
        planned = ("Planned: M4.3, pictures", [("**M4.3a** x", "none", "done", "#4")])
        now = ("Now: M4.2, files", [("**a** x", "none", "planned", "")])
        self.assertEqual(self.plan(plan_text(now, planned))[0], 0)
        for first in (("Now: M4.2, files", [("**a** x", "none", "done", "#3")]),
                      ("Now: M4.4, members", [("**a** x", "none", "planned", "")]),
                      ("Now: M4.x, more", [("**a** x", "none", "planned", "")]),
                      ("Other", [])):
            with self.subTest(now=first[0]):
                code, _, out = self.plan(plan_text(first, planned))
                self.assertEqual(code, 1)
                self.assertIn("Planned: M4.3, pictures: every slice is done", out)
        # M4.10 comes after M4.3, whatever their text order.
        self.assertEqual(self.plan(plan_text(now, ("Planned: M4.10, z", planned[1])))[0], 0)
        self.assertEqual(self.plan(plan_text(("Now: M4.10, z", now[1]), planned))[0], 1)

    def test_plan_lists_a_merged_slices_open_coverage_line(self):
        # #757 to #792 left their "Design coverage" lines open.
        rows = [("**a1** x", "item 7 (the write), [S-M7]; M3's item 2 (a mark)", "done", "#57"),
                ("**a2** y", "the rest of item 6a", "in review", "#63"),
                ("**b** z", "item 7", "planned", "")]
        text = plan_text(("Now: M4.2, files", rows), coverage=COVERAGE)
        code, _, out = self.plan(text, n63="MERGED")
        self.assertEqual(code, 1)
        for want in ("M4.2a1: no #57 at item 7 of M4", "M4.2a1: no #57 at item 2 of M3", "M4.2a2: no #63 at item 6a of M4"):
            self.assertIn(want, out)
        self.assertNotIn("M4.2b", out)
        closed = (COVERAGE.replace("2. Mentions.", "2. Mentions.\n   Done #57.").replace("7. No fetch.", "7. No fetch (#57).")
                  .replace("6a. `/upload`.", "6a. `/upload`. (M4.2a2, done,\n    #63)"))
        out = self.plan(plan_text(("Now: M4.2, files", rows), coverage=closed), n63="MERGED")[2]
        self.assertNotIn("no #", out)
        # An open pull request's line may still be open; #570 is not #57.
        self.assertNotIn("#63 at", self.plan(text, n63="OPEN")[2])
        self.assertIn("no #57 at item 7", self.plan(text.replace("No fetch.", "No fetch, #570."), n63="OPEN")[2])

    def test_plan_coverage_of_a_done_increment(self):
        text = plan_text(("Done", []), ("# M4.1: the input", [("**a** x", "item 7", "done", "#57")]), coverage=COVERAGE)
        self.assertIn("M4.1a: no #57 at item 7 of M4", self.plan(text)[2])

    def test_plan_coverage_only_of_what_a_slice_closes(self):
        for criteria in ("none of its own; extends item 7", "none of its own; builds the list of item 7",
                         "extends item 7", "changes M3's item 2: a picture opens", "widens item 7's rule", "item 7 by hand: the phone", "item 99", "none of its own"):
            with self.subTest(criteria=criteria):
                text = plan_text(("Now: M4.2, files", [("**a** x", criteria, "done", "#57"), ("**b** y", "none", "planned", "")]),
                                 coverage=COVERAGE)
                self.assertEqual(self.plan(text), (0, False, "   none\n"))

    def test_plan_unread_state_is_not_finished(self):
        text = plan_text(("Now: M4.1, x", [("**a** x", "item 7", "in review", "#5")]), coverage=COVERAGE)
        code, failed, out = self.plan(text)
        self.assertEqual((code, failed), (0, True))
        self.assertNotIn("every slice", out)
        self.assertNotIn("no #5", out)

    def test_plan_cleans_what_it_prints(self):
        text = plan_text(("Now: M4.1, \x1b[31mx", [("**a** x", "none", "done", "#5")]))
        self.assertNotIn("\x1b", self.plan(text)[2])


if __name__ == "__main__":
    unittest.main()
