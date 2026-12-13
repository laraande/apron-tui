"""Tests for maintain.py. Run by `make hooktest`."""

import contextlib
import io
import json
import os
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
docs/review/*  python3 -I -B -m unittest discover -s .claude/chain -p test_nits.py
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

PATTERN_DUE = """# A user doc keeps a claim the change made false

- T-number: T40
- Prevented by: a pr-ready line
- Status: open
- Seen before the move: #178, #186, #190
"""

PATTERN_TWO = """# Two sightings only

- T-number: T41
- Prevented by: a lint
- Status: open
- Seen before the move: #1, #2
"""

PATTERN_ADOPTED = """# Adopted at three

- T-number: T42
- Prevented by: a check
- Status: adopted 2026-12-10: archtest
- Seen before the move: #1, #2, #3
"""

PROPOSALS = """# Chain proposals

| # | Proposal | Where | Runs | Count | Status |
|---|---|---|---|---|---|
| R1 | Applied one | `a.py` | wf_077ac3cc-e6b | 1 | applied #146 |
| R2 | Open once | `b.py` | wf_077ac3cc-e6b | 1 | open |
| R3 | Open twice | `c.py` | wf_077ac3cc-e6b, wf_4e964f51-a54 | 2 | open |

## Swept

- 2026-12-10: 2026-12-10-M2.3f-wf_077ac3cc-e6b, 2026-12-10-M2.3e-wf_4e964f51-a54
"""


def pr(number, title="feat(x): a change", draft=False, files=("internal/x.go",), add=10, rm=2,
       mergeable="MERGEABLE", checks=None, body="", head=None):
    return {
        "number": number, "title": title, "isDraft": draft, "mergeable": mergeable,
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
        ok = {"__typename": "CheckRun", "status": "COMPLETED", "conclusion": "SUCCESS"}
        skip = {"__typename": "CheckRun", "status": "COMPLETED", "conclusion": "SKIPPED"}
        bad = {"__typename": "CheckRun", "status": "COMPLETED", "conclusion": "FAILURE"}
        run = {"__typename": "CheckRun", "status": "IN_PROGRESS", "conclusion": ""}
        ctx_pending = {"__typename": "StatusContext", "state": "PENDING"}
        ctx_ok = {"__typename": "StatusContext", "state": "SUCCESS"}
        self.assertEqual(maintain.ci_state([ok, skip, ctx_ok]), "green")
        self.assertEqual(maintain.ci_state([ok, bad, run]), "red")
        self.assertEqual(maintain.ci_state([ok, run]), "running")
        self.assertEqual(maintain.ci_state([ok, ctx_pending]), "running")
        self.assertEqual(maintain.ci_state([]), "no checks")

    def test_backlog_pr_by_title_or_files(self):
        self.assertTrue(maintain.is_backlog_pr(pr(1, title="docs(backlog): a bug entry", files=("docs/BACKLOG.md", "docs/review/nits/x.md"))))
        self.assertTrue(maintain.is_backlog_pr(pr(2, title="docs: an entry", files=("docs/BACKLOG.md",))))
        self.assertFalse(maintain.is_backlog_pr(pr(3, files=("docs/BACKLOG.md", "internal/x.go"))))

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
        put("docs/chain/proposals.md", PROPOSALS)
        put(".github/scripts/docs-coupled.txt", COUPLED)
        put("docs/review/patterns/user-doc-keeps-claim-change.md", PATTERN_DUE)
        put("docs/review/patterns/two-sightings-only.md", PATTERN_TWO)
        put("docs/review/patterns/adopted-at-three.md", PATTERN_ADOPTED)
        put("docs/review/STANDARDS.md", "# Standards\n")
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
        self.shows = {}  # git show argument -> its output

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
        if argv[:2] == ["gh", "api"]:
            ref = argv[2].split("ref=refs/heads/")[1].split("&")[0] if "ref=" in argv[2] else None
            return json.dumps(self.activity.get(ref, []))
        if argv[:2] == ["git", "for-each-ref"]:
            return self.refs
        if argv[:2] == ["git", "show"]:
            return self.shows.get(argv[2])  # none by default: main's titles only
        raise AssertionError("unexpected call %r" % argv)

    def report(self):
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            code = maintain.report(self.fake, self.snap, NOW, 3)
        return code, out.getvalue()

    def test_five_lists(self):
        code, out = self.report()
        self.assertEqual(code, 0)
        for head in ("1. Ready to merge", "2. Backlog PRs", "3. Waiting on your decision",
                     "4. Due patterns and open proposals", "5. Stale"):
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
        three = out.split("3. Waiting on your decision")[1].split("4. Due")[0]
        self.assertIn("Name the binary (the user decides) (Before the first release, chore)", three)
        self.assertIn("Clickable URLs (the user decides) (Any time, no kind)", three)
        four = out.split("4. Due patterns and open proposals")[1].split("5. Stale")[0]
        self.assertIn("T40 user-doc-keeps-claim-change", four)
        self.assertNotIn("T41", four)
        self.assertNotIn("T42", four)
        self.assertLess(four.index("R3"), four.index("R2"))
        self.assertNotIn("R1 ", four)
        five = out.split("5. Stale")[1]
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
            self.assertIn(argv[:3], (["gh", "pr", "list"], ["gh", "api", argv[2]],
                                     ["git", "for-each-ref", argv[2]], ["git", "show", argv[2]]))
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

    def test_worktrees_failing_is_incomplete(self):
        for got in (None, [{"path": "/w/a", "branch": "chore/a", "reasons": ["gh pr: HTTP 401"], "pr": None,
                            "ignored": []}]):
            out = io.StringIO()
            with contextlib.redirect_stdout(out):
                code = maintain.report(self.fake, self.snap, NOW, 3, lambda: got)
            self.assertEqual(code, 1)
            self.assertIn("incomplete", out.getvalue().split("6. Worktrees")[1])

    def test_main_passes_the_survey_of_this_repository(self):
        with unittest.mock.patch.object(maintain.worktree, "survey", return_value=[]) as s:
            self.assertEqual(maintain._worktrees(), [])
        s.assert_called_once_with(maintain.REPO)
        with unittest.mock.patch.object(maintain.worktree, "survey", side_effect=maintain.worktree.Refused("x")):
            self.assertIsNone(maintain._worktrees())

    def test_entry_in_an_open_backlog_pr_is_found(self):
        self.open_prs[0]["body"] = "## Deferred\n\n- C1: Sidebar flickers, in a backlog PR.\n"
        self.shows["refs/remotes/origin/fix/b22:docs/BACKLOG.md"] = "## Bugs\n\n### Sidebar flickers\n"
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
        self.assertNotIn("refs/remotes/origin/m2/sidebar:docs/BACKLOG.md",
                         [a[2] for a in self.calls if a[:2] == ["git", "show"]])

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
        self.assertIn("T40", out)


if __name__ == "__main__":
    unittest.main()
