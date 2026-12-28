"""Tests for check_brief.py. Run by `make check` (make hooktest)."""

import contextlib
import io
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import check_brief  # noqa: E402

REPO = os.path.dirname(os.path.dirname(os.path.dirname(HERE)))

PLAN = """# plan

## Done

### M2.2: the read-only UI

| PR | Slice | What landed | §12 criteria closed |
|---|---|---|---|
| #60 | M2.2d2 | The message pane | [S-M11] hostile data |

| Slice | Scope | §12 criteria | Status | PR |
|---|---|---|---|---|
| **M2.2c** sidebar | Rooms | [UX-19] counts; [UX-4] switcher golden | done | #57 |
| **M2.2d** pane | In three PRs, d1 d2 d3 | [S-M11] hostile data (d2); [UX-4] selection golden (d3) | done | #61, #60, #66 |
| **M2.2d4** cursor | The sidebar cursor | none (a new feature) | done | #67 |

## Now: M2.9, input

Agreed after the review of
#117, which found it.

| Slice | Scope | §12 criteria | Status | PR |
|---|---|---|---|---|
| **a** input | Typing; the S-L3 rule (scope, not a criterion) | [UX-7] the growing input; [V-UX-8] `Alt+k`; by hand: the phone keyboard | done | #1 |
| **d** sign-in | Sign-in \\| more | [S-M11] both parts. **d1**: [V-UX-1] half (`TestX`). **d2**: [UX-1] Enter; the rest of [V-UX-1]; N79 in the UI | done | #2 |
| **e** history | Ctrl+R | [UX-12] the popup; decision 1 | next | |
| **f** add a server | A command | none of its own (builds on d2's [UX-1], [V-UX-11], N79) | after e | |
"""

GOOD = """# M2.9e: input history

Agreed: 2026-12-10
Mockup: none

## Scope

Ctrl+R searches what was sent in this run (DESIGN §8.3).

## Decisions

- **B1** Ctrl+R works in input mode only (user, 2026-12-10).

## Out of scope

- History kept across runs (DESIGN §4.6: memory only).

## Code

- `internal/ui`: the history and the popup.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | Ctrl+R opens the popup | UX-12; decision 1; B1 | test TestHistorySearch; golden TestHistoryGolden/open |
| C2 | Seen in rex, against ws://localhost:8080/ws and wss://chat.example/ws | row | hc m2.9e.hc |
| C3 | The PLAN row is done | row | plan |

## Stop and ask

- Anything on screen the decisions don't settle.
"""


class Base(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        docs = os.path.join(self.tmp.name, "docs")
        os.makedirs(os.path.join(docs, "briefs"))
        os.makedirs(os.path.join(docs, "mockups"))
        with open(os.path.join(docs, "mockups", "m2.9e-history.html"), "w") as f:
            f.write("<!DOCTYPE html>")
        self.plan = os.path.join(docs, "PLAN.md")
        with open(self.plan, "w") as f:
            f.write(PLAN)
        self.briefs = os.path.join(docs, "briefs")

    def write(self, text, name="M2.9e.md"):
        p = os.path.join(self.briefs, name)
        with open(p, "w") as f:
            f.write(text)
        return p

    def problems(self, text, name="M2.9e.md"):
        problems, _ = check_brief.check(self.write(text, name), self.plan)
        return problems

    def assertProblem(self, text, fragment, name="M2.9e.md"):
        got = self.problems(text, name)
        self.assertTrue(any(fragment in p for p in got), "no problem with %r in %r" % (fragment, got))


class PlanItemTexts(unittest.TestCase):
    """The slice's draft PR (its claim) opens before the build, and the
    builder writes its number in the PLAN row, so the template's plan item
    asks for it, and no copy says it comes after the PR opens."""

    COPIES = [
        os.path.join(HERE, "SKILL.md"),
        os.path.join(REPO, ".claude", "skills", "pr-ready", "SKILL.md"),
        os.path.join(REPO, "docs", "PROCESS.md"),
        os.path.join(REPO, "CONTRIBUTING.md"),
    ]

    def test_template_plan_item_asks_for_the_pr(self):
        with open(os.path.join(HERE, "SKILL.md"), encoding="utf-8") as f:
            rows = [l for l in f if l.startswith("| C") and l.rstrip().endswith("| plan |")]
        self.assertEqual(len(rows), 1, rows)
        self.assertIn("`in review`", rows[0])
        self.assertIn("draft PR's number", rows[0])

    def test_no_copy_says_the_number_comes_later(self):
        later = re.compile(r"PR (doesn't|does not) exist|pr-ready adds its number|"
                           r"PR number\s+in the PLAN row|PR number<br/>in the PLAN row|"
                           r"`docs\(plan\): <row> PR #<n>`", re.S)
        for path in self.COPIES:
            with open(path, encoding="utf-8") as f:
                m = later.search(f.read())
            self.assertIsNone(m, "%s: %r" % (path, m and m.group(0)))

    def test_claim_step_in_the_skill(self):
        """The claim, with its commands: pushed without -u (the preflight
        refuses an upstream), then the draft PR, before the run."""
        with open(os.path.join(HERE, "SKILL.md"), encoding="utf-8") as f:
            text = f.read()
        self.assertIn("git push origin <branch>", text)
        self.assertIn("gh pr create --draft", text)
        self.assertRegex(text, r"without\s+`-u`")


class GoodBrief(Base):
    def test_passes(self):
        self.assertEqual(self.problems(GOOD), [])

    def test_cli_silent_and_json(self):
        p = self.write(GOOD)
        r = subprocess.run([sys.executable, "-I", "-B", os.path.join(HERE, "check_brief.py"), p], capture_output=True, text=True)
        self.assertEqual((r.returncode, r.stdout, r.stderr), (0, "", ""))
        r = subprocess.run([sys.executable, "-I", "-B", os.path.join(HERE, "check_brief.py"), "--json", p], capture_output=True, text=True)
        self.assertEqual(r.returncode, 0, r.stderr)
        b = json.loads(r.stdout)
        self.assertEqual(b["row"], "M2.9e")
        self.assertEqual([i["id"] for i in b["items"]], ["C1", "C2", "C3"])
        self.assertEqual(b["items"][0]["kinds"], ["test", "golden"])
        self.assertEqual(b["decisions"], ["B1"])
        self.assertIn("UX-12", b["plan_criteria"])

    def test_cli_failure_and_usage(self):
        p = self.write(GOOD.replace("| plan |", "| plans |"))
        r = subprocess.run([sys.executable, "-I", "-B", os.path.join(HERE, "check_brief.py"), p], capture_output=True, text=True)
        self.assertEqual(r.returncode, 1)
        self.assertIn("unknown evidence kind 'plans'", r.stderr)
        r = subprocess.run([sys.executable, "-I", "-B", os.path.join(HERE, "check_brief.py")], capture_output=True, text=True)
        self.assertEqual(r.returncode, 2)

    def test_mockup_that_exists(self):
        self.assertEqual(self.problems(GOOD.replace("Mockup: none", "Mockup: docs/mockups/m2.9e-history.html")), [])


class Refusals(Base):
    def test_file_name(self):
        self.assertProblem(GOOD, "the file name must be", name="history.md")

    def test_split_part_with_a_letter(self):
        # M3.1b2 (#368), M3.1c2 (#373), M3.1d2 (#394): the parts of a
        # split slice were named with a letter after the slice's own
        # (b2a, b2b); the refusal names the id and the rule, slice-brief
        # step 1.
        for bad in ("M3.1b2a.md", "M3.1ba.md"):
            self.assertProblem(GOOD, "'%s' has a letter after its slice's letter" % bad[:-3], name=bad)
            self.assertProblem(GOOD, "its PLAN row takes the same id", name=bad)
        # Other wrong names get the plain refusal only: two digits, no
        # .md, a dash, no slice id at all.
        for other in ("M3.1b23.md", "M3.1b2a", "M3.1b2.txt", "M3.1b2-a.md", "history.md"):
            got = self.problems(GOOD, other)
            self.assertTrue(any("the file name must be" in p for p in got), got)
            self.assertFalse(any("split slice" in p for p in got), got)

    def test_title(self):
        self.assertProblem(GOOD.replace("# M2.9e: input history", "# input history"), "the first line must be")

    def test_header_fields(self):
        self.assertProblem(GOOD.replace("Mockup: none\n", ""), "missing the header line 'Mockup")
        self.assertProblem(GOOD.replace("Agreed: 2026-12-10", "Agreed: soon"), "Agreed: must be 'pending' or start with the date")
        self.assertProblem(GOOD.replace("Mockup: none", "Mockup: docs/mockups/m2.9e-gone.html"), "does not exist")
        self.assertProblem(GOOD.replace("Mockup: none", "Mockup: ../secret.html"), "must be 'none' or docs/mockups/")

    def test_pending_only_as_a_draft(self):
        text = GOOD.replace("Agreed: 2026-12-10", "Agreed: pending")
        self.assertProblem(text, "the brief is not agreed yet")
        problems, _ = check_brief.check(self.write(text), self.plan, draft=True)
        self.assertEqual(problems, [])
        r = subprocess.run([sys.executable, "-I", "-B", os.path.join(HERE, "check_brief.py"), "--draft", self.write(text)], capture_output=True, text=True)
        self.assertEqual((r.returncode, r.stderr), (0, ""))

    def test_sections_in_order(self):
        text = GOOD.replace("## Out of scope", "## Later")
        self.assertProblem(text, "the sections must be, in order")

    def test_checklist_columns_and_ids(self):
        self.assertProblem(GOOD.replace("| # | Item | Source | Evidence |", "| # | Item | Evidence |"), "the Checklist must be a table")
        self.assertProblem(GOOD.replace("| C2 |", "| C7 |"), "the id must be C2")
        self.assertProblem(GOOD.replace("| C3 | The PLAN row is done | row | plan |", "| C3 | The PLAN row is done | | plan |"), "the Source is empty")
        self.assertProblem(GOOD.replace("hc m2.9e.hc", ""), "the Evidence is empty")
        self.assertProblem(GOOD.replace("hc m2.9e.hc", "screenshot"), "unknown evidence kind 'screenshot'")

    def test_decision_needs_an_item(self):
        self.assertProblem(GOOD.replace("UX-12; decision 1; B1", "UX-12; decision 1"), "decision B1 is the Source of no checklist item")

    def test_decision_written_another_way(self):
        for bad in ("* **B1** Ctrl+R", "1. **B1** Ctrl+R", "- **B1.** Ctrl+R", "- B1 Ctrl+R"):
            text = GOOD.replace("- **B1** Ctrl+R", bad)
            self.assertProblem(text, "a decision must be written")

    def test_header_lines_only_known_ones(self):
        self.assertProblem(GOOD.replace("Mockup: none\n", "Mockup: none\nNote: hello\n"), "unknown header line 'Note:'")
        self.assertProblem(GOOD.replace("Mockup: none\n", "Mockup: none\nsome prose\n"), "text before the first section")
        self.assertProblem("Agreed: 2026-12-10\n" + GOOD.replace("Agreed: 2026-12-10\n", ""), "text before the first section")
        self.assertProblem(GOOD.replace("Agreed: 2026-12-10", "Agreed: 2026-13-45"), "Agreed: must be")

    def test_hc_needs_a_file(self):
        self.assertProblem(GOOD.replace("hc m2.9e.hc", "hc"), "'hc' needs the scenario file")

    def test_protected_paths(self):
        for path in ("Makefile", ".claude/settings.json", "go.mod", "go.sum", ".github/workflows/ci.yml", "CLAUDE.md", "internal/ui/CLAUDE.md",
                     "handcheck/handcheck.conf", "tools/pages-index/main.go", ".mcp.json", "protocol",
                     "docs/chain/proposals.md"):
            text = GOOD.replace("- `internal/ui`: the history and the popup.", "- `internal/ui`: the history; and `%s`." % path)
            self.assertProblem(text, "names a protected path")
        text = GOOD.replace("| C3 | The PLAN row is done | row | plan |", "| C3 | The PLAN row is done, `go.mod` too | row | plan |")
        self.assertProblem(text, "names a protected path")
        # A mention in prose, a slice's own scenario, the spec, nested tools/ and test names are fine.
        text = GOOD.replace("- `internal/ui`: the history and the popup.",
                            "- `internal/ui`; `handcheck/m2.9e.hc`; `protocol/PROTOCOL.md`;\n"
                            "  `internal/x/tools/a.go`; `MakefileX`; `docs/CHAIN.md`; TestGoMod.\n"
                            "- No new module (go.mod unchanged); the hc rule (CLAUDE.md, Testing standard).")
        self.assertEqual(self.problems(text), [])

    def test_protected_paths_in_any_case(self):
        # The push gate's list (is_protected), so case is ignored: a Mac
        # checkout puts .Claude/x in .claude/, and Claude Code reads claude.md.
        # A folder named alone counts, and so does GNUmakefile.
        for path in (".Claude/x", "makefile", "Docs/Chain/x.md", "Internal/ui/claude.md", "GO.MOD", ".GitHub/workflows/ci.yml",
                     "GNUmakefile", "internal/x/CLAUDE.local.md", "tools", ".claude", "Protocol/", "docs/chain"):
            text = GOOD.replace("- `internal/ui`: the history and the popup.", "- `internal/ui`: the history; and `%s`." % path)
            self.assertProblem(text, "names a protected path")

    def test_headings_in_a_code_block(self):
        for fence in ("```", "~~~"):
            text = GOOD.replace("Ctrl+R searches what was sent in this run (DESIGN §8.3).", "Ctrl+R searches.\n\n%smarkdown\n## Not a section\n%s" % (fence, fence))
            self.assertEqual(self.problems(text), [], fence)

    def test_duplicate_header_line(self):
        self.assertProblem(GOOD.replace("Mockup: none\n", "Mockup: none\nAgreed: pending\n"), "'Agreed:' is there more than once")

    def test_indented_bullet_in_decisions(self):
        text = GOOD.replace("(user, 2026-12-10).\n", "(user, 2026-12-10).\n  - unlike B2, nothing waits.\n", 1)
        self.assertEqual(self.problems(text), [])

    def test_plan_criterion_needs_an_item(self):
        self.assertProblem(GOOD.replace("UX-12; decision 1; B1", "decision 1; B1"), "the PLAN row's criterion UX-12")
        self.assertProblem(GOOD.replace("UX-12; decision 1; B1", "UX-12; B1"), "the PLAN row's criterion decision 1")

    def test_none_of_its_own_requires_no_ids(self):
        text = GOOD.replace("M2.9e", "M2.9f").replace("UX-12; decision 1; B1", "B1")
        self.assertEqual(self.problems(text, name="M2.9f.md"), [])

    def test_plan_item_required(self):
        self.assertProblem(GOOD.replace("| row | plan |", "| row | design |"), "no 'plan' item")

    def test_ui_code_needs_hc(self):
        self.assertProblem(GOOD.replace("hc m2.9e.hc", "test TestRex"), "no item has 'hc' evidence")
        # Without UI code, no .hc is needed.
        text = GOOD.replace("hc m2.9e.hc", "test TestRex").replace("`internal/ui`", "`internal/client`")
        self.assertEqual(self.problems(text), [])

    def test_no_row_in_plan(self):
        self.assertProblem(GOOD.replace("M2.9e", "M2.9z"), "no row for M2.9z", name="M2.9z.md")

    def test_private_data(self):
        self.assertProblem(GOOD + "\nSee https://claude.ai/code/session_0123456789abc\n", "a claude.ai link")
        self.assertProblem(GOOD + "\nsession_01ABCDEFGHJKLMNPQRSTUV\n", "a session id")
        self.assertProblem(GOOD + "\nghp_0123456789abcdefghij\n", "a GitHub token")
        self.assertProblem(GOOD + "\nsk-ant-api03-abcdefgh\n", "an API key")
        self.assertProblem(GOOD + "\nAuthorization: Bearer abcdefghijklmnop0123\n", "a bearer token")
        self.assertProblem(GOOD + "\ntoken: eyJhbGciOiJIUzI1NiJ9abcdef0123\n", "a token")
        self.assertProblem(GOOD + "\nrun --token abcdefghijklmnopqrstuvw0123\n", "a token")
        self.assertProblem(GOOD + "\nSESSION_01ABCDEFGHJKLMNPQRSTUV\n", "a session id")
        self.assertProblem(GOOD + "\nwss://chat.friend.net/ws\n", "a wss:// address that is not an example")
        self.assertProblem(GOOD + "\nWSS://CHAT.FRIEND.NET/ws\n", "a wss:// address that is not an example")
        self.assertProblem(GOOD + "\nhttps://chat.friend.net/oauth\n", "a https:// address that is not an example")
        self.assertProblem(GOOD + "\nhttp://github.com/x\n", "a http:// address that is not an example")
        self.assertProblem(GOOD + "\nws://user:pw@chat.example/ws\n", "a URL with credentials")
        for ok in ("wss://chat.example/ws", "ws://192.0.2.1/ws", "ws://localhost:8080/ws", "ws://[::1]:9/ws", "wss://a.example.org/ws", "ws://<addr>/ws",
                   "https://github.com/shazow/apron", "https://laraande.github.io/apron-tui/", "https://pkg.go.dev/x",
                   "token: TestN24_TokenNeverLogged", "Try it on ws://localhost:8080.", "wss://chat.example, then", "Token TestTokenStoreRefreshesOnExpiry", "the session_identifier field"):
            self.assertEqual(self.problems(GOOD + "\n%s\n" % ok), [], ok)

    def test_mockup_found_from_the_brief_not_the_plan(self):
        text = GOOD.replace("Mockup: none", "Mockup: docs/mockups/m2.9e-history.html")
        other = os.path.join(self.tmp.name, "elsewhere")
        os.makedirs(other)
        plan = os.path.join(other, "PLAN.md")
        with open(plan, "w") as f:
            f.write(PLAN)
        problems, _ = check_brief.check(self.write(text), plan)
        self.assertEqual(problems, [])

    def test_by_hand_required_when_the_row_asks(self):
        text = (GOOD.replace("M2.9e", "M2.9a")
                .replace("UX-12; decision 1; B1", "UX-7; V-UX-8; B1"))
        self.assertProblem(text, "no item has 'by-hand' evidence", name="M2.9a.md")
        text = text.replace("| C3 | The PLAN row is done | row | plan |",
                            "| C3 | The PLAN row is done | row | plan |\n| C4 | Typed on the phone | row | by-hand the phone keyboard |")
        self.assertEqual(self.problems(text, name="M2.9a.md"), [])


class LineLength(Base):
    """The brief's lines get make check's 80-column rule (md_line_length.py)."""

    LONG = "Ctrl+R searches what was sent in this run, and nothing else, which the 80-column rule refuses."

    def test_a_long_line_is_refused(self):
        text = GOOD.replace("Ctrl+R searches what was sent in this run (DESIGN §8.3).", self.LONG)
        self.assertProblem(text, "line 8: 94 columns")

    def test_the_same_exemptions_as_make_check(self):
        long = "x " * 50
        text = GOOD.replace(
            "## Stop and ask\n",
            "## Stop and ask\n\n```sh\n%s\n```\n\nSee https://github.com/%s\n\n| %s |\n\n### %s\n"
            % (long, long, long, long),
        )
        self.assertEqual(self.problems(text), [])

    def test_a_wide_rune_counts_two(self):
        text = GOOD.replace("Ctrl+R searches what was sent in this run (DESIGN §8.3).", "界" * 41)
        self.assertProblem(text, "82 columns")


class StatefulWork(Base):
    """slice-brief's "Stateful work": its example tables pass the checker
    where a brief holds them, with every cell decided, and both skills
    have the draft read for undecided cases before it is agreed."""

    READ = "**The read for undecided cases**"

    def skill(self, name):
        with open(os.path.join(REPO, ".claude", "skills", name, "SKILL.md"), encoding="utf-8") as f:
            return f.read()

    def tables(self):
        text = self.skill("slice-brief")
        self.assertIn("\n### Stateful work\n", text)
        text = text[text.index("\n### Stateful work\n"):]
        start = text.index("```markdown\n") + len("```markdown\n")
        return text[start: text.index("\n```\n", start) + 1]

    def test_the_example_passes_in_a_slice_brief(self):
        text = GOOD.replace("\n## Out of scope\n", "\n" + self.tables() + "\n## Out of scope\n")
        self.assertNotEqual(text, GOOD)
        self.assertEqual(self.problems(text), [])
        _, b = check_brief.check(self.write(text), self.plan)
        self.assertEqual(b["decisions"], ["B1"])

    def test_the_example_passes_in_a_fix_brief(self):
        text = FIX.replace("\n## Code\n", "\n" + self.tables() + "\n## Code\n")
        self.assertNotEqual(text, FIX)
        self.assertEqual(self.problems(text, FixBrief.NAME), [])
        _, b = check_brief.check(self.write(text, FixBrief.NAME), self.plan)
        self.assertEqual(b["behaviors"], ["F1", "F2"])

    def test_every_cell_of_the_example_is_decided(self):
        rows = [r for r in map(check_brief.cells, self.tables().splitlines()) if r and not check_brief.is_rule(r)]
        self.assertGreater(len(rows), 4)
        for row in rows:
            for cell in row[1:]:
                self.assertRegex(cell, r"\w", row)
                self.assertNotRegex(cell.lower(), r"\?|\btbd\b|any other", row)
        # Each outcome is in one of the three forms: a header row's cells
        # and an order's name (the first cell) are not outcomes.
        for row in rows:
            if row[0] in ("State", "Order"):
                continue
            for cell in row[1:]:
                self.assertRegex(cell, r"^as today: .*\(`\w+`\)$|^can't happen: \w|\(B\d+\)$", row)
        cells = " | ".join(c for r in rows for c in r)
        for form in ("as today: ", "can't happen: "):
            self.assertIn(form, cells)

    def test_the_draft_is_read_before_it_is_agreed(self):
        for name in ("slice-brief", "fix-brief"):
            text = self.skill(name)
            draft, read, show = (text.find(s) for s in ("check_brief.py --draft", self.READ, "\n- With every question that is the user's answered"))
            self.assertTrue(0 < draft < read < show, (name, draft, read, show))

    def test_fix_brief_asks_for_the_tables(self):
        self.assertRegex(self.skill("fix-brief"), r'slice-brief,\s+"Stateful\s+work"')


class PlanRows(unittest.TestCase):
    def test_now_table_letter_row(self):
        self.assertIn("UX-12", check_brief.plan_criteria(PLAN, "M2.9e"))

    def test_a_prose_line_starting_with_hash_is_not_a_heading(self):
        # "#117, which found it." sits between ## Now: M2.9 and its table.
        self.assertIsNotNone(check_brief.plan_criteria(PLAN, "M2.9e"))

    def test_sub_slice_takes_the_shared_part_and_its_own(self):
        crit = check_brief.plan_criteria(PLAN, "M2.9d2")
        self.assertEqual(check_brief.required_ids(crit), ["N79", "S-M11", "UX-1", "V-UX-1"])
        self.assertNotIn("TestX", crit)
        crit = check_brief.plan_criteria(PLAN, "M2.9d1")
        self.assertIn("TestX", crit)
        self.assertEqual(check_brief.required_ids(crit), ["S-M11", "V-UX-1"])

    def test_exact_row_then_done_row_then_parent(self):
        self.assertIn("UX-19", check_brief.plan_criteria(PLAN, "M2.2c"))
        self.assertEqual(check_brief.plan_criteria(PLAN, "M2.2d4"), "none (a new feature)")
        self.assertEqual(check_brief.plan_criteria(PLAN, "M2.2d2"), "[S-M11] hostile data")
        # No row of its own and no Done row, no marks: the parent's whole cell.
        self.assertIn("selection golden", check_brief.plan_criteria(PLAN, "M2.2d3"))
        self.assertIsNone(check_brief.plan_criteria(PLAN, "M2.2z"))
        # The parent marks its parts, but not d3: no row.
        self.assertIsNone(check_brief.plan_criteria(PLAN, "M2.9d3"))

    def test_sub_slice_row_under_its_increment(self):
        # A finished increment's table under its Done heading writes a
        # sub-slice with a row of its own as **d4**, not **M2.7d4**.
        plan = ("### M2.7: the UI\n\n| Slice | Scope | §12 criteria | Status | PR |\n|---|---|---|---|---|\n"
                "| **d** pane | p | [UX-1] pane | done | #1 |\n| **d4** cursor | c | [UX-9] cursor | done | #9 |\n\n"
                "| PR | Inc | What landed | §12 criteria closed |\n|---|---|---|---|\n| #9 | M2.7d4 | cursor | other |\n")
        self.assertEqual(check_brief.plan_criteria(plan, "M2.7d4"), "[UX-9] cursor")

    def test_none_of_its_own(self):
        self.assertEqual(check_brief.required_ids(check_brief.plan_criteria(PLAN, "M2.9f")), [])
        self.assertEqual(check_brief.required_ids("none (a new feature)"), [])
        self.assertEqual(check_brief.required_ids("—"), [])

    def test_scope_ids_are_not_criteria(self):
        ids = check_brief.required_ids(check_brief.plan_criteria(PLAN, "M2.9a"))
        self.assertEqual(ids, ["UX-7", "V-UX-8"])

    def test_ids_do_not_match_inside_others(self):
        ids = check_brief.CRITERION.findall("[V-UX-1] and [UX-11]; UX-N-c; P-m8, N79, D1; DESIGN §8.3; I2c page cap; decision 4; (item 13)")
        self.assertEqual(ids, ["V-UX-1", "UX-11", "UX-N-c", "P-m8", "N79", "D1", "I2c", "decision 4", "item 13"])


FIX = """# fix-state-close-write: a lost final state write says nothing

Agreed: 2026-12-10
Kind: fix

## Symptom

On exit `uiState.Close` drops the final write's error.

## Reproducing test

`TestUIReportsLostStateOnExit` (`cmd/apron-tui/ui_test.go`) fails at the
brief commit:

```
ui_test.go:298: code 0, stderr "": want one line; `TestNotThis` in a fence
```

## Intended behavior

- **F1** `uiState.Close` returns the final write's error.
- **F2** The UI prints one stderr line per server whose Close failed.

## Code

- `cmd/apron-tui/state.go`, `cmd/apron-tui/ui.go`.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | `TestUIReportsLostStateOnExit` fails at the brief commit and passes at HEAD | Reproducing test | test |
| C2 | Close returns the write's error | F1 | test TestCloseError |
| C3 | One line per failed server, by hand after the UI is up | F2 | test TestUIReportsLostStateOnExit; by-hand |

## Out of scope

- `tail`'s position file.

## Stop and ask

- Any change outside the Code list.
"""


class FixBrief(Base):
    NAME = "fix-state-close-write.md"

    def fix_problems(self, text, name=NAME):
        return self.problems(text, name)

    def assertFixProblem(self, text, fragment, name=NAME):
        self.assertProblem(text, fragment, name=name)

    def test_passes_without_plan_or_mockup(self):
        self.assertEqual(self.fix_problems(FIX), [])
        # No PLAN row is read: a missing PLAN.md is no problem.
        os.remove(self.plan)
        self.assertEqual(self.fix_problems(FIX), [])

    def test_json(self):
        r = subprocess.run([sys.executable, "-I", "-B", os.path.join(HERE, "check_brief.py"), "--json", self.write(FIX, self.NAME)],
                           capture_output=True, text=True)
        self.assertEqual(r.returncode, 0, r.stderr)
        b = json.loads(r.stdout)
        self.assertEqual((b["row"], b["kind"]), ("fix-state-close-write", "fix"))
        self.assertEqual(b["behaviors"], ["F1", "F2"])
        # Only backticked names in the section, never one in a fence.
        self.assertEqual(b["tests"], ["TestUIReportsLostStateOnExit"])
        self.assertNotIn("plan_criteria", b)

    def test_slice_briefs_say_their_kind(self):
        _, b = check_brief.check(self.write(GOOD), self.plan)
        self.assertEqual((b["kind"], b["tests"], b["behaviors"]), ("slice", [], []))

    def test_file_name(self):
        for bad in ("fix-.md", "fix-Upper.md", "fix-a--b.md", "fix_a.md", "bug-a.md"):
            self.assertFixProblem(FIX, "fix-<slug>.md for a fix", name=bad)

    def test_title(self):
        self.assertFixProblem(FIX.replace("# fix-state-close-write: ", "# "), "'# fix-state-close-write: <what the fix is>'")

    def test_header_fields(self):
        self.assertFixProblem(FIX.replace("Kind: fix\n", ""), "missing the header line 'Kind")
        self.assertFixProblem(FIX.replace("Kind: fix", "Kind: backlog"), "Kind: must be 'fix'")
        # No Mockup: a fix brief has none.
        self.assertFixProblem(FIX.replace("Kind: fix\n", "Kind: fix\nMockup: none\n"), "unknown header line 'Mockup:'")
        self.assertFixProblem(FIX.replace("Kind: fix\n", "Kind: fix\nprose\n"), "text before the first section")

    def test_slice_brief_refuses_kind(self):
        self.assertProblem(GOOD.replace("Mockup: none\n", "Mockup: none\nKind: fix\n"), "unknown header line 'Kind:'")

    def test_sections_in_order(self):
        self.assertFixProblem(FIX.replace("## Symptom", "## Scope"), "## Symptom, ## Reproducing test, ## Intended behavior")
        text = FIX.replace("## Out of scope\n\n- `tail`'s position file.\n\n", "")
        self.assertFixProblem(text, "the sections must be, in order")

    def test_behavior_needs_an_item(self):
        self.assertFixProblem(FIX.replace("| F2 |", "| C1 |"), "intended behavior F2 is the Source of no checklist item")

    def test_behavior_written_another_way(self):
        for bad in ("* **F1** `uiState", "- F1 `uiState", "1. **F1** `uiState"):
            self.assertFixProblem(FIX.replace("- **F1** `uiState", bad), "an intended behavior must be written")

    def test_reproducing_test_named(self):
        text = FIX.replace("`TestUIReportsLostStateOnExit` (`cmd", "The UI test (`cmd")
        self.assertFixProblem(text, "names no test as `TestX`")

    def test_reproducing_test_item(self):
        self.assertFixProblem(FIX.replace("| Reproducing test | test |", "| Reproducing test | notes |"), "no item with Source 'Reproducing test'")
        self.assertFixProblem(FIX.replace("| Reproducing test | test |", "| F1 | test |"), "no item with Source 'Reproducing test'")

    def test_no_plan_item_needed_and_shared_checks(self):
        self.assertNotIn("plan", FIX)
        self.assertFixProblem(FIX.replace("| test TestCloseError |", "| screenshot |"), "unknown evidence kind")
        self.assertFixProblem(FIX.replace("`cmd/apron-tui/state.go`", "`go.mod`"), "names a protected path")
        self.assertFixProblem(FIX + "\nghp_0123456789abcdefghij\n", "a GitHub token")
        self.assertFixProblem(FIX.replace("`cmd/apron-tui/state.go`", "`internal/ui/model.go`"), "no item has 'hc' evidence")
        self.assertFixProblem(FIX + "\n" + "x " * 45 + "\n", "columns, over 80")

    def test_the_fix_brief_skill_template_passes(self):
        with open(os.path.join(REPO, ".claude", "skills", "fix-brief", "SKILL.md"), encoding="utf-8") as f:
            skill = f.read()
        start = skill.index("````markdown\n") + len("````markdown\n")
        template = skill[start: skill.index("\n````\n", start) + 1]
        self.assertEqual(self.fix_problems(template), [])

    def test_pending_only_as_a_draft(self):
        text = FIX.replace("Agreed: 2026-12-10", "Agreed: pending")
        self.assertFixProblem(text, "the brief is not agreed yet")
        problems, _ = check_brief.check(self.write(text, self.NAME), self.plan, draft=True)
        self.assertEqual(problems, [])


BATCH = FIX.replace("On exit `uiState.Close` drops the final write's error.", """Two bugs: "`Close` drops the error" and "A `"quoted"` name
is lost".""").replace("""`TestUIReportsLostStateOnExit` (`cmd/apron-tui/ui_test.go`) fails at the
brief commit:
""", """Each fails at the brief commit.

### Bug 1: "`Close` drops the error"

`TestUIReportsLostStateOnExit` (`cmd/apron-tui/ui_test.go`):
""").replace("""## Intended behavior
""", """### Bug 2: "A `"quoted"` name is lost"

`TestQuoted` (`cmd/apron-tui/name_test.go`, `cmd/apron-tui/testdata/name`).

## Intended behavior
""")


class Batch(Base):
    """A batch: one `### Bug <n>: "<BACKLOG title>"` heading per bug under
    Reproducing test, each with its own tests."""

    NAME = "fix-state-close-write.md"

    def assertBatchProblem(self, text, fragment):
        self.assertProblem(text, fragment, name=self.NAME)

    def test_passes_and_parses(self):
        self.assertEqual(self.problems(BATCH, self.NAME), [])
        b = check_brief.parse(BATCH)
        self.assertEqual([(g["n"], g["title"], g["tests"]) for g in b["bugs"]], [
            (1, "`Close` drops the error", ["TestUIReportsLostStateOnExit"]),
            (2, 'A `"quoted"` name is lost', ["TestQuoted"])])
        self.assertIn("cmd/apron-tui/testdata/name", b["bugs"][1]["paths"])
        self.assertEqual(b["tests"], ["TestUIReportsLostStateOnExit", "TestQuoted"])

    def test_a_brief_for_one_bug_has_no_headings(self):
        self.assertEqual(check_brief.parse(FIX)["bugs"], [])
        other = FIX.replace("`TestUIReportsLostStateOnExit` (`cmd", "### `TestUIReportsLostStateOnExit`\n\n(`cmd")
        self.assertNotEqual(other, FIX)
        self.assertEqual(self.problems(other, self.NAME), [])
        self.assertEqual(check_brief.parse(other)["tests"], ["TestUIReportsLostStateOnExit"])

    def test_two_bugs_with_one_title(self):
        self.assertBatchProblem(BATCH.replace('### Bug 2: "A `"quoted"` name is lost"', '### Bug 2: "`Close` drops the error"'),
                                "two bugs have the same title")

    def test_a_heading_written_another_way(self):
        self.assertBatchProblem(BATCH.replace('### Bug 2: "A `"quoted"` name is lost"', "### Bug 2, names"), "a bug's heading must be")
        self.assertBatchProblem(BATCH.replace("### Bug 2:", "### Bug 3:"), "must be numbered 1, 2")

    def test_a_batch_is_two_to_five_bugs(self):
        one = BATCH[:BATCH.index("### Bug 2:")] + BATCH[BATCH.index("## Intended behavior"):]
        self.assertBatchProblem(one, "a batch has 2 to 5 bugs")
        more = "".join('### Bug %d: "Entry %d"\n\n`TestE%d`\n\n' % (n, n, n) for n in range(3, 7))
        self.assertBatchProblem(BATCH.replace("## Intended behavior", more + "## Intended behavior"), "a batch has 2 to 5 bugs")

    def test_each_bug_has_its_own_tests(self):
        self.assertBatchProblem(BATCH.replace("`TestQuoted` (", "The test ("), "bug 2 names no test")
        self.assertBatchProblem(BATCH.replace("`TestQuoted` (", "`TestUIReportsLostStateOnExit` ("), "is named under bugs 1 and 2")
        self.assertBatchProblem(BATCH.replace("Each fails at", "`TestLoose` fails at"), "`TestLoose` is named before the first bug's heading")

    def test_each_title_is_quoted_in_the_symptom(self):
        self.assertBatchProblem(BATCH.replace('"`Close` drops the error" and', "One and", 1), "bug 1's entry")


BACKLOG = """# Backlog

## Bugs

### `/help` says "This help" where the server answers it

- Severity: low.

### Other

## Chores

### A long word in an outbox row's error can never be read
"""


class Closed(Base):
    """--closed: the BACKLOG entries a fix brief's Symptom names are gone,
    run by the brief-to-pr workflow's checks on the built branch (the fixed
    entry was still listed in 6 of 9 fix PRs' reviews)."""

    NAME = "fix-state-close-write.md"
    NAMES = ('Fixes the BACKLOG Bugs entry "`/help` says\n"This help" where the '
             'server answers it" and the\nChores entry "A long word in an outbox '
             'row\'s error can\nnever be read". Other things are older.')

    def setUp(self):
        super().setUp()
        self.backlog = os.path.join(self.tmp.name, "docs", "BACKLOG.md")
        with open(self.backlog, "w") as f:
            f.write(BACKLOG)

    def brief(self, symptom):
        return self.write(FIX.replace("On exit `uiState.Close` drops the final write's error.", symptom), self.NAME)

    def closed(self, symptom):
        return check_brief.closed_problems(self.brief(symptom), self.backlog)

    def drop(self, title):
        with open(self.backlog) as f:
            text = f.read()
        self.assertIn("### " + title + "\n", text)
        with open(self.backlog, "w") as f:
            f.write(text.replace("### " + title + "\n", ""))

    def test_an_entry_still_listed_is_a_problem(self):
        got = self.closed(self.NAMES)
        self.assertEqual(len(got), 2, got)
        self.assertIn('the Symptom names the BACKLOG entry "`/help` says "This help" where the server answers it"', got[0])
        self.assertIn("still listed", got[0])
        self.assertIn("A long word in an outbox row's error can never be read", got[1])

    def test_an_entry_in_a_file_of_its_own_is_read(self):
        folder = os.path.join(self.tmp.name, "docs", "backlog", "bugs")
        os.makedirs(folder)
        with open(self.backlog, "w") as f:
            f.write("# Backlog\n\n## Bugs\n\nEntries: [backlog/bugs/](backlog/bugs/)\n")
        entry = os.path.join(folder, "help.md")
        with open(entry, "w") as f:
            f.write('# `/help` says "This help" where the server answers it\n\n- **Kind:** bug\n')
        got = self.closed(self.NAMES)
        self.assertEqual(len(got), 1, got)
        self.assertIn("`/help` says", got[0])
        os.remove(entry)
        self.assertEqual(self.closed(self.NAMES), [])

    def test_entries_gone_pass(self):
        self.drop("`/help` says \"This help\" where the server answers it")
        got = self.closed(self.NAMES)
        self.assertEqual(len(got), 1, got)
        self.assertIn("A long word", got[0])
        self.drop("A long word in an outbox row's error can never be read")
        self.assertEqual(self.closed(self.NAMES), [])

    def test_a_title_named_without_quotes_or_outside_the_symptom_is_not_read(self):
        # "Other" is a word of the Symptom, not a quoted title; a title in
        # Out of scope is context, not an entry the fix closes.
        text = FIX.replace("- `tail`'s position file.", '- "A long word in an outbox row\'s error can never be read".')
        p = self.write(text.replace("On exit `uiState.Close` drops the final write's error.", "Other things."), self.NAME)
        self.assertEqual(check_brief.closed_problems(p, self.backlog), [])

    def test_a_quoted_part_of_a_title_is_not_the_title(self):
        # Only the whole title in quotes names the entry: its start does not.
        self.assertEqual(self.closed('The entry "`/help` says "This help" where" is cut short.'), [])

    def test_an_entry_closed_in_part_stays(self):
        # fix-missing-after-position closed one part of an entry and left
        # the rest listed: "(in part)" right after the title says so.
        part = ('Fixes the Chores entry "A long word in an outbox row\'s error\n'
                'can never be read" (in part): its error rows only.')
        self.assertEqual(self.closed(part), [])
        # The marker counts only right after the title, and a second naming
        # of the same title without it still counts.
        self.assertEqual(len(self.closed(part.replace('" (in part)', '" in (in part)'))), 1)
        self.assertEqual(len(self.closed(part + ' Then "A long word in an outbox row\'s error can never be read".')), 1)

    def test_curly_quotes_and_an_unspaced_marker_count(self):
        # A brief written with curly quotes names the entry as well, and
        # "(in part)" right after the closing quote is still the marker: a
        # missed marker would have the fix round remove an open entry.
        curly = 'Fixes \u201cA long word in an outbox row\'s error can never be read\u201d.'
        self.assertEqual(len(self.closed(curly)), 1)
        self.assertEqual(self.closed(curly.replace('\u201d.', '\u201d(in part).')), [])

    def test_a_fix_brief_without_a_symptom_is_refused(self):
        text = FIX.replace("## Symptom", "## Symptoms")
        got = check_brief.closed_problems(self.write(text, self.NAME), self.backlog)
        self.assertEqual(len(got), 1, got)
        self.assertIn("--closed takes a fix brief", got[0])

    def test_cli_usage_errors(self):
        # --closed checks one thing: the brief-check flags with it, and
        # --backlog without it, are usage errors; so is a missing brief.
        script = os.path.join(HERE, "check_brief.py")
        brief = self.brief(self.NAMES)
        for args in (["--closed", "--json"], ["--closed", "--draft"], ["--closed", "--staged"],
                     ["--closed", "--plan", self.backlog], ["--backlog", self.backlog]):
            r = subprocess.run([sys.executable, "-I", "-B", script] + args + [brief], capture_output=True, text=True)
            self.assertEqual(r.returncode, 2, (args, r.stderr))
            self.assertIn("--closed [--backlog", r.stderr)
        r = subprocess.run([sys.executable, "-I", "-B", script, "--closed", brief + ".no"], capture_output=True, text=True)
        self.assertEqual(r.returncode, 2, r.stderr)
        self.assertIn("no such file", r.stderr)

    def test_a_slice_brief_is_refused(self):
        got = check_brief.closed_problems(self.write(GOOD), self.backlog)
        self.assertEqual(len(got), 1, got)
        self.assertIn("--closed takes a fix brief", got[0])

    def test_cli(self):
        cmd = [sys.executable, "-I", "-B", os.path.join(HERE, "check_brief.py"), "--closed"]
        r = subprocess.run(cmd + [self.brief(self.NAMES)], capture_output=True, text=True)
        self.assertEqual(r.returncode, 1, r.stderr)
        self.assertEqual(r.stdout, "")
        self.assertEqual(len(r.stderr.splitlines()), 2, r.stderr)
        self.drop("`/help` says \"This help\" where the server answers it")
        self.drop("A long word in an outbox row's error can never be read")
        r = subprocess.run(cmd + [self.brief(self.NAMES)], capture_output=True, text=True)
        self.assertEqual((r.returncode, r.stdout, r.stderr), (0, "", ""))
        # --backlog names another file; a missing one is a usage error.
        other = os.path.join(self.tmp.name, "B.md")
        with open(other, "w") as f:
            f.write(BACKLOG)
        r = subprocess.run(cmd + ["--backlog", other, self.brief(self.NAMES)], capture_output=True, text=True)
        self.assertEqual(r.returncode, 1, r.stderr)
        r = subprocess.run(cmd + ["--backlog", other + ".no", self.brief(self.NAMES)], capture_output=True, text=True)
        self.assertEqual(r.returncode, 2, r.stderr)
        self.assertIn("no such file", r.stderr)

    def test_the_skill_says_titles_are_quoted(self):
        with open(os.path.join(REPO, ".claude", "skills", "fix-brief", "SKILL.md"), encoding="utf-8") as f:
            skill = " ".join(f.read().split())
        for want in ("check_brief.py --closed", "in double quotes"):
            self.assertTrue(want in skill, "fix-brief/SKILL.md lacks %r" % want)


class WhoDecides(Base):
    """A routine choice does not wait for the user (agreed 2026-12-27): the
    planner takes its recommendation and the PR lists it. The cases that
    are still asked have one home, docs/PROCESS.md, "Who decides"."""

    PLANNER = "Agreed: 2026-12-28 (planner)"

    def text(self, *parts):
        with open(os.path.join(REPO, *parts), encoding="utf-8") as f:
            return " ".join(f.read().split())

    def skill(self, name):
        return self.text(".claude", "skills", name, "SKILL.md")

    def test_the_rule_names_each_case_that_is_asked(self):
        with open(os.path.join(REPO, "docs", "PROCESS.md"), encoding="utf-8") as f:
            text = f.read()
        self.assertIn("\n### Who decides\n", text)
        start = text.index("\n### Who decides\n")
        section = text[start: text.index("\n### ", start + 5)]
        for case in ("No clear pick", "Against an earlier decision", "Security or data", "Scope",
                     "A fix that is not small, or not sure"):
            self.assertIn("- **%s.**" % case, section)

    def test_each_skill_cites_the_rule(self):
        for name in ("slice-brief", "fix-brief", "pr-ready"):
            self.assertIn('"Who decides"', self.skill(name), name)

    def test_no_skill_waits_for_an_ok_on_every_brief(self):
        for name, old in (("slice-brief", "and get their OK. Then set `Agreed:`"),
                          ("fix-brief", "on their OK set `Agreed:`"),
                          ("pr-ready", "scope-down question")):
            self.assertNotIn(old, self.skill(name), name)
        self.assertNotIn("scope-down question", self.text("docs", "PROCESS.md"))

    def test_the_pr_lists_what_was_decided(self):
        self.assertIn("`## Decided for you`", self.skill("pr-ready"))

    def test_a_brief_the_planner_agreed_passes(self):
        slice_brief = GOOD.replace("Agreed: 2026-12-10", self.PLANNER)
        self.assertNotEqual(slice_brief, GOOD)
        self.assertEqual(self.problems(slice_brief), [])
        fix = FIX.replace("Agreed: 2026-12-10", self.PLANNER)
        self.assertNotEqual(fix, FIX)
        self.assertEqual(self.problems(fix, FixBrief.NAME), [])


class BriefChanges(Base):
    """A brief changed after its commit (wf_cad7c54c-df4): the planner
    revised it at a rebase, added a `Revised:` header, and committed it
    unchecked; the preflight stopped on it."""

    def test_a_revised_header_is_refused(self):
        # R107 declined 2026-12-12: the header format stays closed; the
        # check before the commit (R106) catches the line instead.
        self.assertProblem(GOOD.replace("Mockup: none\n", "Mockup: none\nRevised: 2026-12-12 (N119 to N128)\n"),
                           "unknown header line 'Revised:'")

    def test_a_brief_changed_at_a_rebase_is_checked_before_its_commit(self):
        # R106: PROCESS.md's rebase rules and the brief change procedure both
        # run the check before the brief change's commit.
        with open(os.path.join(REPO, "docs", "PROCESS.md"), encoding="utf-8") as f:
            chain = f.read()
        start = chain.index("### Rebasing a branch\n")
        section = chain[start: chain.index("\n## ", start)]
        self.assertIn("check_brief.py --staged", section)
        self.assertRegex(section, r"before\s+its commit")
        with open(os.path.join(HERE, "SKILL.md"), encoding="utf-8") as f:
            skill = f.read()
        start = skill.index("- To change the brief later")
        step = skill[start: skill.index("```sh", start)]  # its words, before the commands
        self.assertIn("at a rebase too", step)
        self.assertIn("check_brief.py --staged", step)
        self.assertRegex(step, r"before\s+its commit")


class Staged(unittest.TestCase):
    """--staged: the brief's commit holds the brief alone (a fix's, its red
    test too). M2.4a3: a brief committed with its PLAN row edit stopped the
    run at prepare, and the planner had to split the commit."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.repo = self.tmp.name
        env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
        self.git = lambda *a: subprocess.run(("git", "-C", self.repo) + a, check=True,
                                             capture_output=True, env=env)
        self.git("init", "-q")
        for rel in ("docs/briefs/M9.9a.md", "docs/briefs/fix-a-b.md", "docs/PLAN.md",
                    "internal/ui/x_test.go", "internal/ui/testdata/x.golden", "internal/ui/x.go"):
            os.makedirs(os.path.join(self.repo, os.path.dirname(rel)), exist_ok=True)
            with open(os.path.join(self.repo, rel), "w") as f:
                f.write("x\n")
        # main as origin has it: the PLAN check reads the lines the
        # branch adds from the merge base with origin/main.
        self.git("add", "docs/PLAN.md")
        self.git("-c", "user.name=t", "-c", "user.email=t@example.com",
                 "-c", "commit.gpgsign=false", "commit", "-q", "-m", "main")
        self.git("update-ref", "refs/remotes/origin/main", "HEAD")
        with open(os.path.join(self.repo, "docs/PLAN.md"), "w") as f:
            f.write("y\n")

    def tearDown(self):
        self.tmp.cleanup()

    def commit_plan(self, text):
        with open(os.path.join(self.repo, "docs/PLAN.md"), "w") as f:
            f.write(text)
        self.git("add", "docs/PLAN.md")
        self.git("-c", "user.name=t", "-c", "user.email=t@example.com",
                 "-c", "commit.gpgsign=false", "commit", "-q", "-m", "docs(plan): row")

    def staged(self, brief, *paths):
        self.git("add", "--", *paths)
        return check_brief.staged_problems(os.path.join(self.repo, brief))

    def test_brief_alone(self):
        self.assertEqual(self.staged("docs/briefs/M9.9a.md", "docs/briefs/M9.9a.md"), [])

    def test_plan_with_the_brief(self):
        got = self.staged("docs/briefs/M9.9a.md", "docs/briefs/M9.9a.md", "docs/PLAN.md")
        self.assertEqual(len(got), 1)
        self.assertIn("docs/PLAN.md", got[0])
        self.assertIn("commit of its own", got[0])

    def test_brief_not_staged(self):
        got = self.staged("docs/briefs/M9.9a.md", "docs/PLAN.md")
        self.assertTrue(any("not staged" in p for p in got), got)

    def test_fix_brief_with_its_red_test(self):
        self.assertEqual(self.staged("docs/briefs/fix-a-b.md", "docs/briefs/fix-a-b.md",
                                     "internal/ui/x_test.go", "internal/ui/testdata/x.golden"), [])
        got = check_brief.staged_problems(os.path.join(self.repo, "docs/briefs/fix-a-b.md"))
        self.assertEqual(got, [])
        self.git("add", "internal/ui/x.go")
        got = check_brief.staged_problems(os.path.join(self.repo, "docs/briefs/fix-a-b.md"))
        self.assertTrue(any("internal/ui/x.go" in p for p in got), got)

    def test_fix_brief_red_test_in_a_protected_path(self):
        # A red test in a protected path or folder is refused.
        os.makedirs(os.path.join(self.repo, "tools/x"), exist_ok=True)
        with open(os.path.join(self.repo, "tools/x/x_test.go"), "w") as f:
            f.write("x\n")
        got = self.staged("docs/briefs/fix-a-b.md", "docs/briefs/fix-a-b.md", "tools/x/x_test.go")
        self.assertTrue(any("tools/x/x_test.go" in p for p in got), got)

    def test_red_test_rule(self):
        for p, want in (("internal/ui/x_test.go", True), ("internal/ui/testdata/a.golden", True),
                        ("tools/x/x_test.go", False), (".github/x_test.go", False),
                        ("docs/chain/testdata/a", False), ("x.go", False), ("internal/ui/x.go", False)):
            self.assertEqual(check_brief.red_test_path(p), want, p)

    def test_slice_brief_with_a_test(self):
        got = self.staged("docs/briefs/M9.9a.md", "docs/briefs/M9.9a.md", "internal/ui/x_test.go")
        self.assertTrue(any("internal/ui/x_test.go" in p for p in got), got)

    def test_a_long_plan_line_the_branch_adds(self):
        # M3.1b1 (#366): the PLAN commit before the brief's left a line of
        # 81 columns, and the run's checks went red on it.
        self.commit_plan("x\n" + "a" * 81 + "\n" + "b" * 80 + "\n")
        got = self.staged("docs/briefs/M9.9a.md", "docs/briefs/M9.9a.md")
        self.assertEqual(len(got), 1, got)
        self.assertIn("docs/PLAN.md:2: 81 columns", got[0])
        # One wording for each state: unpushed, pushed, uncommitted.
        self.assertIn("in the PLAN commit while the branch is unpushed, else in a new "
                      "docs(plan) commit", got[0])

    def test_a_long_plan_line_main_already_has(self):
        self.commit_plan("x\n" + "a" * 81 + "\n")
        self.git("update-ref", "refs/remotes/origin/main", "HEAD")
        self.commit_plan("x\n" + "a" * 81 + "\n" + "| " + "c" * 90 + " |\n")
        self.assertEqual(self.staged("docs/briefs/M9.9a.md", "docs/briefs/M9.9a.md"), [])

    def test_a_long_plan_line_not_yet_committed(self):
        # The working tree counts, as in make check.
        with open(os.path.join(self.repo, "docs/PLAN.md"), "a") as f:
            f.write("a" * 81 + "\n")
        got = self.staged("docs/briefs/M9.9a.md", "docs/briefs/M9.9a.md")
        self.assertTrue(any("docs/PLAN.md:2: 81 columns" in p for p in got), got)

    def test_no_origin_main(self):
        self.git("update-ref", "-d", "refs/remotes/origin/main")
        got = self.staged("docs/briefs/M9.9a.md", "docs/briefs/M9.9a.md")
        self.assertEqual(len(got), 1, got)
        self.assertIn("cannot check the docs/PLAN.md lines the branch adds", got[0])
        self.assertIn("git fetch origin main", got[0])

    def test_the_skill_checks_the_plan_lines_before_the_plan_commit(self):
        with open(os.path.join(HERE, "SKILL.md")) as f:
            skill = f.read()
        step = skill[skill.index("## 4. Check, show, commit"):skill.index("## 5. Build")]
        bullet = step[step.index("- Commit it on the slice's branch"):step.index("- **Claim it**")]
        at = bullet.index("md_line_length.py origin/main")
        # Before the PLAN commit's contents and its rerun after the commit.
        self.assertLess(at, bullet.index("run it again after the commit"))
        self.assertLess(at, bullet.index("Stage the brief alone"))
        self.assertNotIn("may not edit docs/PLAN.md", bullet)

    def test_main_staged(self):
        self.git("add", "docs/briefs/M9.9a.md", "docs/PLAN.md")
        err = io.StringIO()
        with contextlib.redirect_stderr(err):
            rc = check_brief.main(["check_brief.py", "--staged",
                                   os.path.join(self.repo, "docs/briefs/M9.9a.md")])
        self.assertEqual(rc, 1)
        self.assertIn("would also change docs/PLAN.md", err.getvalue())


class StagedRepo(unittest.TestCase):
    """A Go module in a repository of its own, for the --staged checks that
    run go test in a scratch checkout."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.repo = os.path.join(self.tmp.name, "a repo")
        os.makedirs(self.repo)
        self.git("init", "-q")
        self.write("go.mod", "module example.com/x\n\ngo 1.21\n")
        self.write("docs/PLAN.md", "x\n")
        self.git("add", ".")
        self.commit("main")
        self.git("update-ref", "refs/remotes/origin/main", "HEAD")

    def git(self, *a):
        env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
        return subprocess.run(("git", "-C", self.repo) + a, check=True, capture_output=True, text=True, env=env).stdout

    def commit(self, msg):
        self.git("-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "-m", msg)

    def write(self, rel, text):
        p = os.path.join(self.repo, rel)
        os.makedirs(os.path.dirname(p), exist_ok=True)
        with open(p, "w") as f:
            f.write(text)

    def main(self):
        err = io.StringIO()
        with contextlib.redirect_stderr(err):
            rc = check_brief.main(["check_brief.py", "--staged", os.path.join(self.repo, self.NAME)])
        # The scratch checkout is gone, whatever the result.
        self.assertEqual(self.git("worktree", "list", "--porcelain").count("worktree "), 1)
        return rc, err.getvalue()

    def hide_go(self):
        """A PATH without go, until the test ends."""
        bin_dir = os.path.join(self.tmp.name, "bin")
        os.makedirs(bin_dir)
        # What `git submodule`, a shell script, needs: all but go.
        for tool in ("git", "sh", "basename", "sed", "uname"):
            os.symlink(shutil.which(tool), os.path.join(bin_dir, tool))
        self.addCleanup(os.environ.__setitem__, "PATH", os.environ["PATH"])
        os.environ["PATH"] = bin_dir


class StagedRed(StagedRepo):
    """--staged runs the tests a new fix brief names: each must fail at the
    brief's commit. #387 and #415 named a passing test in backticks, and
    rebase.py refused the branch only after the build and the reviews."""

    NAME = "docs/briefs/fix-state-close-write.md"
    BOTH = FIX.replace("`TestUIReportsLostStateOnExit` (`cmd", "`TestUIReportsLostStateOnExit` and `TestOther`\n(`cmd")
    RED = 'package x\n\nimport "testing"\n\nfunc TestUIReportsLostStateOnExit(t *testing.T) { t.Fatal("red") }\n'

    def staged(self, brief, test):
        self.write(self.NAME, brief)
        self.write("x_test.go", test)
        self.git("add", self.NAME, "x_test.go")
        return self.main()

    def test_red(self):
        self.assertEqual(self.staged(FIX, self.RED), (0, ""))

    def test_a_named_test_that_passes(self):
        rc, err = self.staged(self.BOTH, self.RED + "\nfunc TestOther(t *testing.T) {}\n")
        self.assertEqual(rc, 1)
        self.assertIn("`TestOther` PASSES", err)
        self.assertNotIn("`TestUIReportsLostStateOnExit`", err)
        self.assertIn("without backticks", err)

    def test_a_named_test_that_is_skipped(self):
        rc, err = self.staged(self.BOTH, self.RED + '\nfunc TestOther(t *testing.T) { t.Skip("x") }\n')
        self.assertEqual(rc, 1)
        self.assertIn("`TestOther` is SKIPPED", err)

    def test_a_named_test_that_does_not_exist(self):
        rc, err = self.staged(self.BOTH, self.RED)
        self.assertEqual(rc, 1)
        self.assertIn("`TestOther` did not run", err)

    def test_a_package_that_does_not_build_is_red(self):
        # A test of an API the fix adds.
        self.assertEqual(self.staged(FIX, self.RED.replace('t.Fatal("red")', "missing()")), (0, ""))

    def test_the_commit_is_read_not_the_working_tree(self):
        # The red test is written but not staged: the commit would lack it.
        self.write(self.NAME, FIX)
        self.write("x_test.go", self.RED)
        self.git("add", self.NAME)
        rc, err = self.main()
        self.assertEqual(rc, 1)
        self.assertIn("`TestUIReportsLostStateOnExit` did not run (is its file staged?", err)

    def test_go_tests_own_error_is_shown(self):
        # The package exits before any test: only go's output says why.
        rc, err = self.staged(FIX, self.RED.replace('import "testing"', 'import (\n\t"os"\n\t"testing"\n)')
                              + '\nfunc TestMain(m *testing.M) { println("no config"); os.Exit(3) }\n')
        self.assertEqual(rc, 1)
        self.assertIn("`TestUIReportsLostStateOnExit` did not run", err)
        self.assertIn("no config", err)

    def test_a_staged_brief_that_names_no_test(self):
        # Only the working copy, which check() reads, names it.
        self.write(self.NAME, FIX.replace("`TestUIReportsLostStateOnExit`", "TestUIReportsLostStateOnExit"))
        self.write("x_test.go", self.RED)
        self.git("add", self.NAME, "x_test.go")
        self.write(self.NAME, FIX)
        rc, err = self.main()
        self.assertEqual(rc, 1)
        self.assertIn("names no test", err)

    def test_a_later_brief_change_is_not_run(self):
        # Once the brief is in HEAD the fix may be too, and the test passes.
        self.write(self.NAME, FIX)
        self.write("x_test.go", self.RED.replace('t.Fatal("red")', ""))
        self.git("add", ".")
        self.commit("brief and fix")
        self.write(self.NAME, FIX.replace("`tail`'s position file", "`tail`'s file"))
        self.git("add", self.NAME)
        self.assertEqual(self.main(), (0, ""))

    def test_not_run_while_the_brief_has_a_problem(self):
        rc, err = self.staged(self.BOTH.replace("Kind: fix\n", ""), self.RED)
        self.assertEqual(rc, 1)
        self.assertIn("Kind", err)
        self.assertNotIn("did not run", err)

    def test_no_go_is_a_problem_line(self):
        self.write(self.NAME, FIX)
        self.write("x_test.go", self.RED)
        self.git("add", self.NAME, "x_test.go")
        self.hide_go()
        rc, err = self.main()
        self.assertEqual(rc, 1)
        self.assertIn("--staged: cannot run the reproducing tests", err)
        self.assertIn("'go'", err)


class StagedBatch(StagedRepo):
    """--staged for a batch: each bug's red tests in files of their own, and
    each entry in BACKLOG, so that fix_lane.py move can tell them apart."""

    NAME = "docs/briefs/fix-state-close-write.md"
    ONE = StagedRed.RED
    TWO = ONE.replace("TestUIReportsLostStateOnExit", "TestQuoted")

    def setUp(self):
        super().setUp()
        self.write("docs/BACKLOG.md", '## Bugs\n\n### `Close` drops the error\n\n### A `"quoted"` name is lost\n')
        self.git("add", ".")
        self.commit("backlog")
        self.git("update-ref", "refs/remotes/origin/main", "HEAD")
        self.write(self.NAME, BATCH)

    def test_a_file_per_bug(self):
        self.write("one_test.go", self.ONE)
        self.write("two_test.go", self.TWO)
        self.git("add", ".")
        self.assertEqual(self.main(), (0, ""))

    def test_two_bugs_in_one_file(self):
        self.write("one_test.go", self.ONE + '\nfunc TestQuoted(t *testing.T) { t.Fatal("red") }\n')
        self.git("add", ".")
        rc, err = self.main()
        self.assertEqual(rc, 1)
        self.assertIn("one_test.go holds the tests of bugs 1 and 2", err)

    def test_an_entry_backlog_does_not_have(self):
        self.write("one_test.go", self.ONE)
        self.write("two_test.go", self.TWO)
        self.write(self.NAME, BATCH.replace("`Close` drops the error", "`Close` drops an error"))
        self.git("add", ".")
        rc, err = self.main()
        self.assertEqual(rc, 1)
        self.assertIn("docs/BACKLOG.md has no entry", err)


class StagedPlanPaths(StagedRepo):
    """--staged runs archtest's TestDocPathsExist at each PLAN commit the
    branch has not pushed. #535's PLAN commit named a mockup of an unmerged
    PR, #566's its own brief, which the next commit adds: the workflow's
    final check, which tests each commit alone, went red on both after the
    reviews, when the commit was pushed already."""

    NAME = "docs/briefs/M9.9a.md"
    ROW = "| **a** x | in progress (m9/x); brief `docs/briefs/M9.9a.md` | |\n"

    def setUp(self):
        super().setUp()
        with open(os.path.join(REPO, "go.mod"), encoding="utf-8") as f:
            version = re.search(r"(?m)^go .*$", f.read()).group(0)
        self.write("go.mod", "module example.com/x\n\n%s\n" % version)
        for rel in ("CLAUDE.md", "docs/health/README.md", "docs/a.md"):
            self.write(rel, "x\n")
        # The real test, so that its rule and its output are what is read.
        for name in ("docpaths_test.go", "rawcontrols_test.go"):
            with open(os.path.join(REPO, "internal", "archtest", name), encoding="utf-8") as f:
                self.write("internal/archtest/" + name, f.read())
        self.git("add", ".")
        self.commit("main")
        self.git("update-ref", "refs/remotes/origin/main", "HEAD")

    def plan(self, text):
        self.write("docs/PLAN.md", text)
        self.git("add", "docs/PLAN.md")
        self.commit("docs(plan): row")
        return self.git("rev-parse", "--short", "HEAD").strip()

    def problems(self):
        self.write(self.NAME, "x\n")
        self.git("add", self.NAME)
        got = check_brief.plan_path_problems(os.path.join(self.repo, self.NAME))
        self.assertEqual(self.git("worktree", "list", "--porcelain").count("worktree "), 1)
        return got

    def test_the_brief_the_next_commit_adds(self):
        sha = self.plan("x\n" + self.ROW)
        got = self.problems()
        self.assertEqual(len(got), 1, got)
        self.assertIn("commit %s" % sha, got[0])
        self.assertIn("docs/PLAN.md:2: `docs/briefs/M9.9a.md` does not exist", got[0])

    def test_a_mockup_of_an_unmerged_pr(self):
        self.plan("Mockup `docs/mockups/m9.9-x.html`.\n")
        got = self.problems()
        self.assertEqual(len(got), 1, got)
        self.assertIn("docs/PLAN.md:1: `docs/mockups/m9.9-x.html` does not exist", got[0])

    def test_paths_that_exist_or_are_planned(self):
        self.plan("See `docs/a.md` and `docs/mockups/m9.9-x.html` *(planned)*.\n")
        self.assertEqual(self.problems(), [])

    def test_an_earlier_plan_commit(self):
        # Mended by a later commit, it is still red alone.
        sha = self.plan("x\n" + self.ROW)
        self.plan("x\ny\n")
        got = self.problems()
        self.assertEqual(len(got), 1, got)
        self.assertIn("commit %s" % sha, got[0])

    def test_a_backlog_commit(self):
        self.write("docs/BACKLOG.md", "Mockup `docs/mockups/m9.9-x.html`.\n")
        self.git("add", "docs/BACKLOG.md")
        self.commit("docs(backlog): entry")
        got = self.problems()
        self.assertEqual(len(got), 1, got)
        self.assertIn("docs/BACKLOG.md:1: `docs/mockups/m9.9-x.html` does not exist", got[0])

    def test_a_backlog_entry_commit(self):
        self.write("docs/backlog/any-time/x.md", "# X\n\nMockup `docs/mockups/m9.9-x.html`.\n")
        self.git("add", "docs/backlog/any-time/x.md")
        self.commit("docs(backlog): entry")
        got = self.problems()
        self.assertEqual(len(got), 1, got)
        self.assertIn("docs/backlog/any-time/x.md:3: `docs/mockups/m9.9-x.html` does not exist", got[0])

    def test_an_unpushed_merge(self):
        # The merge's own PLAN names a path neither side named.
        start = self.git("rev-parse", "HEAD").strip()
        self.plan("z\n")
        self.git("update-ref", "refs/remotes/origin/main", "HEAD")
        side = self.git("rev-parse", "HEAD").strip()
        self.git("checkout", "-q", "--detach", start)
        self.plan("y\n")
        self.write("docs/PLAN.md", "x\n" + self.ROW)
        self.git("add", "docs/PLAN.md")
        tree = self.git("write-tree").strip()
        merge = self.git("-c", "user.name=t", "-c", "user.email=t@example.com", "commit-tree", tree,
                         "-p", "HEAD", "-p", side, "-m", "merge").strip()
        self.git("reset", "-q", "--hard", merge)
        got = self.problems()
        self.assertEqual(len(got), 1, got)
        self.assertIn("commit %s" % merge[:7], got[0])

    def test_no_origin_main_is_left_to_the_line_check(self):
        self.plan("x\n" + self.ROW)
        self.git("update-ref", "-d", "refs/remotes/origin/main")
        self.assertEqual(self.problems(), [])

    def test_no_go_is_a_problem_line(self):
        self.plan("x\ny\n")
        self.hide_go()
        got = self.problems()
        self.assertEqual(len(got), 1, got)
        self.assertIn("--staged: cannot check the paths docs/PLAN.md and docs/BACKLOG.md and docs/backlog name", got[0])
        self.assertIn("'go'", got[0])

    def test_a_pushed_plan_commit_passes(self):
        # Nothing before the brief's commit can mend it.
        self.plan("x\n" + self.ROW)
        self.git("update-ref", "refs/remotes/origin/m9/x", "HEAD")
        self.assertEqual(self.problems(), [])

    def test_an_uncommitted_plan_edit_is_not_read(self):
        self.write("docs/PLAN.md", "x\n" + self.ROW)
        self.assertEqual(self.problems(), [])

    def test_a_test_that_did_not_run_is_a_problem(self):
        self.git("rm", "-q", "internal/archtest/docpaths_test.go")
        self.commit("test: gone")
        self.plan("x\ny\n")
        got = self.problems()
        self.assertEqual(len(got), 1, got)
        self.assertIn("TestDocPathsExist did not pass", got[0])

    def test_main_staged(self):
        self.plan("x\n" + self.ROW)
        self.write(self.NAME, "x\n")
        self.git("add", self.NAME)
        rc, err = self.main()
        self.assertEqual(rc, 1)
        self.assertIn("docs/PLAN.md:2: `docs/briefs/M9.9a.md` does not exist", err)

    def test_the_skill_keeps_the_briefs_path_out_of_the_plan_commit(self):
        with open(os.path.join(HERE, "SKILL.md"), encoding="utf-8") as f:
            skill = f.read()
        bullet = skill[skill.index("- Commit it on the slice's branch"):skill.index("- **Claim it**")]
        self.assertRegex(bullet, r"names\s+no\s+path\s+its\s+own\s+commit\s+lacks")
        self.assertRegex(bullet, r"leave\s+its\s+path\s+out\s+of\s+the\s+row")


if __name__ == "__main__":
    unittest.main()
