"""Tests for proposals.py. Run by `make hooktest`."""

import contextlib
import io
import os
import re
import subprocess
import sys
import tempfile
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import proposals  # noqa: E402

GOOD = """# Chain proposals

| # | Proposal | Where | Runs | Count | Status |
|---|---|---|---|---|---|
| R1 | Scratch worktrees | `audit_run.py` | wf_077ac3cc-e6b | 1 | applied #146 |
| R2 | Every state at the brief | `slice-brief` | wf_1b902401-ce0, wf_077ac3cc-e6b, wf_735380e1-0a2 | 3 | open |
| R3 | Validator test names | slice-build.js | wf_077ac3cc-e6b, wf_735380e1-0a2 | 2 | declined 2026-12-10: the check catches it |
| R4 | Retry a failed check | slice-build.js | wf_4e964f51-a54 | 1 | open |
| R5 | Fix nits in a batch | slice-build.js | wf_735380e1-0a2, wf_1b902401-ce0, wf_4e964f51-a54 | 3 | open |

## Swept

- 2026-12-10: 2026-12-10-M2.3e-wf_4e964f51-a54, 2026-12-10-M2.3f-wf_077ac3cc-e6b
- 2026-12-11: 2026-12-10-M2.3f-wf_1b902401-ce0, 2026-12-10-M2.3f-wf_735380e1-0a2
"""

RETROS = ["2026-12-09-M2.3d2-wf_6b4f9bdf-60e", "2026-12-10-M2.3e-wf_4e964f51-a54", "2026-12-10-M2.3f-wf_077ac3cc-e6b",
          "2026-12-10-M2.3f-wf_1b902401-ce0", "2026-12-10-M2.3f-wf_735380e1-0a2"]


class ProposalsTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.ledger = os.path.join(self.tmp.name, "proposals.md")
        self.runs = os.path.join(self.tmp.name, "runs")
        os.makedirs(self.runs)

    def tearDown(self):
        self.tmp.cleanup()

    def write(self, text):
        with open(self.ledger, "w") as f:
            f.write(text)

    def add_retros(self, *names):
        for n in names:
            open(os.path.join(self.runs, n + ".md"), "w").close()

    def run_(self, *argv):
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            code = proposals.main(list(argv))
        return code, out.getvalue()

    def test_good_ledger_checks(self):
        self.write(GOOD)
        self.assertEqual(self.run_("check", "--ledger", self.ledger), (0, ""))

    def test_open_ranked_by_count_then_id(self):
        self.write(GOOD)
        code, out = self.run_("open", "--ledger", self.ledger)
        self.assertEqual(code, 0)
        self.assertEqual([line.split()[0] for line in out.splitlines()], ["R2", "R5", "R4"])
        self.assertNotIn("R3", out)  # declined
        self.assertNotIn("R1", out)  # applied

    def test_check_finds_each_problem(self):
        bad = GOOD.replace("| 1 | applied #146 |", "| 2 | applied #146 |", 1)  # count
        bad = bad.replace("| 1 | open |", "| 1 | maybe |", 1)  # status
        bad = bad.replace("| R5 |", "| R2 |", 1)  # id twice
        bad = bad.replace("wf_4e964f51-a54 | 1", "wf_99 | 1", 1)  # a run no swept retro names
        bad = bad.replace("- 2026-12-11: ", "- yesterday: ", 1)
        self.write(bad)
        code, out = self.run_("check", "--ledger", self.ledger)
        self.assertEqual(code, 1)
        for want in ("Count 2, but 1 runs", "status 'maybe'", "id R2 is used twice", "run wf_99 is in no swept retro",
                     "a Swept line is"):
            self.assertIn(want, out)

    def test_check_refuses_odd_rows(self):
        self.write(GOOD.replace("| R4 | Retry a failed check | slice-build.js | wf_4e964f51-a54 | 1 | open |",
                                "| X4 | | slice-build.js | 4e964f51, wf_4e964f51-a54 | 2 | open |\n| R6 | a | b |"))
        code, out = self.run_("check", "--ledger", self.ledger)
        self.assertEqual(code, 1)
        for want in ("id 'X4' is not R<n>", "no proposal", "Runs must be run ids", "3 cells, not 6"):
            self.assertIn(want, out)
        self.write(GOOD.replace("| # | Proposal |", "| Id | Proposal |").replace("## Swept", "## Done"))
        _, out = self.run_("check", "--ledger", self.ledger)
        self.assertIn("header is not", out)
        self.assertIn("no `## Swept` section", out)

    def test_escaped_pipe_and_second_retro(self):
        text = GOOD.replace("| Retry a failed check |", "| Retry `go test \\| tail` |")
        text = text.replace("2026-12-10-M2.3f-wf_735380e1-0a2\n", "2026-12-10-M2.3f-wf_735380e1-0a2, 2026-12-10-M2.3f-wf_735380e1-0a2-2\n")
        self.write(text)
        self.assertEqual(self.run_("check", "--ledger", self.ledger), (0, ""))
        self.assertIn("go test | tail", self.run_("open", "--ledger", self.ledger)[1])
        self.write(GOOD.replace("wf_735380e1-0a2 | 3", "wf_735380e1-0a2-2 | 3"))
        self.assertIn("Runs must be run ids", self.run_("check", "--ledger", self.ledger)[1])

    def test_a_row_from_a_nit_pattern(self):
        row = "| R6 | Lint the § cites | archtest | patterns/wrong-cite | 4 | open |\n"
        self.write(GOOD.replace("\n## Swept", row + "\n## Swept"))
        self.assertEqual(self.run_("check", "--ledger", self.ledger), (0, ""))
        out = self.run_("open", "--ledger", self.ledger, "--review", os.path.join(self.tmp.name, "none"))[1]
        self.assertEqual([line.split()[0] for line in out.splitlines()], ["R6", "R2", "R5", "R4"])
        for bad, want in (("patterns/wrong-cite | x", "Count 'x' is not a number"),
                          ("patterns/wrong-cite, wf_077ac3cc-e6b | 2", "Runs must be run ids"),
                          ("patterns/Wrong_Cite | 4", "Runs must be run ids"),
                          ("T1 | 4", "Runs must be run ids")):  # the old T-number form is gone
            self.write(GOOD.replace("\n## Swept", row.replace("patterns/wrong-cite | 4", bad) + "\n## Swept"))
            self.assertIn(want, self.run_("check", "--ledger", self.ledger)[1])

    def test_open_ranks_a_pattern_row_by_its_live_count(self):
        # A pattern row's Count is the count when it was proposed; later sightings
        # don't edit this ledger, so `open` reads them from docs/review/.
        row = "| R6 | Lint the § cites | archtest | patterns/wrong-cite | 1 | open |\n"
        self.write(GOOD.replace("\n## Swept", row + "\n## Swept"))
        review = os.path.join(self.tmp.name, "review")
        os.makedirs(os.path.join(review, "patterns"))
        with open(os.path.join(review, "patterns", "wrong-cite.md"), "w") as f:
            f.write("# Wrong cite\n\n- Prevented by: x\n- Status: R6\n- Seen before the move: #1, #2, #3, #4, #5\n")
        out = self.run_("open", "--ledger", self.ledger, "--review", review)[1]
        lines = out.splitlines()
        self.assertEqual(lines[0].split()[:2], ["R6", "5"])
        self.assertIn("(1 when proposed)", lines[0])

    def test_open_refuses_a_bad_ledger(self):
        self.write(GOOD.replace("| 3 | open |", "| 9 | open |", 1))
        self.assertEqual(self.run_("open", "--ledger", self.ledger)[0], 1)

    def test_status_counts_retros_since_the_last_sweep(self):
        self.add_retros(*RETROS)
        self.write(GOOD)
        code, out = self.run_("status", "--ledger", self.ledger, "--runs", self.runs)
        self.assertEqual(code, 0)
        self.assertTrue(out.startswith("1 retro of 1 run since the last sweep (a sweep every 5 runs)"), out)
        self.assertIn(RETROS[0], out)  # never swept
        self.assertNotIn("sweep due", out)
        self.add_retros("2026-12-12-M2.3g-wf_aaaa-1", "2026-12-12-M2.3g-wf_bbbb-2", "2026-12-13-M2.3g-wf_cccc-3")
        _, out = self.run_("status", "--ledger", self.ledger, "--runs", self.runs)
        self.assertTrue(out.startswith("4 retros"), out)
        self.assertNotIn("sweep due", out)
        self.add_retros("2026-12-13-M2.3g-wf_cccc-3-2")  # a second retro of a run: no 5th run
        _, out = self.run_("status", "--ledger", self.ledger, "--runs", self.runs)
        self.assertTrue(out.startswith("5 retros of 4 runs"), out)
        self.assertNotIn("sweep due", out)
        self.add_retros("2026-12-13-M2.3g-wf_dddd-4")  # the 5th
        _, out = self.run_("status", "--ledger", self.ledger, "--runs", self.runs)
        self.assertIn("sweep due (no skill sweeps now", out)

    def test_status_without_a_ledger_counts_every_retro(self):
        self.add_retros(*RETROS)
        open(os.path.join(self.runs, "notes.txt"), "w").close()
        code, out = self.run_("status", "--ledger", self.ledger, "--runs", self.runs)
        self.assertEqual(code, 0)
        self.assertTrue(out.startswith("5 retros of 5 runs since the last sweep (no ledger yet)"), out)
        self.assertIn("sweep due", out)
        self.assertNotIn("notes", out)
        self.assertEqual(self.run_("check", "--ledger", self.ledger)[0], 1)

    def test_status_with_no_runs_directory(self):
        _, out = self.run_("status", "--ledger", self.ledger, "--runs", os.path.join(self.tmp.name, "none"))
        self.assertTrue(out.startswith("0 retros"), out)

    def test_printed_text_is_cleaned(self):
        self.write(GOOD.replace("Retry a failed check", "Retry \x1b]52;c;eA==\x07 \u202e"))
        _, out = self.run_("open", "--ledger", self.ledger)
        self.assertNotIn("\x1b", out)
        self.assertNotIn("\u202e", out)

    def test_default_ledger_is_the_checkouts_whatever_the_cwd(self):
        repo = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
        want = os.path.join(repo, "docs", "chain", "proposals.md")
        self.assertEqual(proposals.LEDGER, want)
        cwd = os.getcwd()
        os.chdir(self.tmp.name)  # no docs/chain here: a cwd-relative default would miss
        try:
            code, out = self.run_("check")
            self.assertNotIn("no ledger", out)
            self.assertEqual(code, 0, out)
            _, out = self.run_("status", "--runs", self.runs)
            self.assertNotIn("no ledger yet", out)
        finally:
            os.chdir(cwd)

    def test_checked_in_ledger_checks(self):
        self.assertEqual(self.run_("check", "--ledger", proposals.LEDGER), (0, ""))


class StateFolderTest(unittest.TestCase):
    """The tools keep their files out of apron-tui's own state folder:
    /upload looks through that folder before it sends a file, and refuses
    every file once it holds more than 10,000 entries."""

    # A folder in the app's state folder, however a tool spells it. A look at
    # the app's own logs and servers is fine; a folder of the tools' own there
    # is not.
    OWN = re.compile(r"""(?:\.local/state|XDG_STATE_HOME\}?)/apron-tui(?:/|["'],\s*["'])"""
                     r"""(?!(?:logs|servers)(?![\w.-]))(?:[\w${<]|\.\w)""")

    def test_each_spelling_of_a_folder_there_is_found(self):
        # In two pieces, so that the scan below does not find this file.
        home, xdg, braces = ("~/.local/state/" + "apron-tui", "$XDG_STATE_HOME/" + "apron-tui", "${XDG_STATE_HOME}/" + "apron-tui")
        for text in (home + "/chain", home + "/chain/runs", home + "/$name", home + "/${name}", home + "/{name}",
                     home + "/<name>", home + "/.scratch", home + "/logs-tools", xdg + "/chain", braces + "/chain",
                     'join("' + home + '", "chain")', "join('" + home + "', 'chain')"):
            self.assertRegex(text, self.OWN)
        for text in (home, home + "/", "`" + home + "/`, on the", "in " + home + "/.", home + "/logs", home + "/logs/<key>/reads.log",
                     home + "/servers/<key>", 'join("' + home + '", "logs")', home + "-tools/runs"):
            self.assertNotRegex(text, self.OWN)

    def test_no_tool_writes_in_the_state_folder_of_the_app(self):
        # The tools, and the guides whose commands people and agents run.
        files = subprocess.run(
            ["git", "-C", proposals.REPO, "ls-files", "-z", "--", ".claude", "tools", ".github", "handcheck", "Makefile",
             "CLAUDE.md", "CONTRIBUTING.md", "MAINTAINING.md", "docs/PROCESS.md", "docs/TOOLING.md", "docs/tooling",
             "docs/health/README.md"],
            check=True, capture_output=True, text=True).stdout.split("\0")
        self.assertIn("Makefile", files)
        found = []
        for name in filter(None, files):
            path = os.path.join(proposals.REPO, name)
            if not os.path.isfile(path):
                continue
            with open(path, encoding="utf-8", errors="replace") as f:
                found += ["%s:%d" % (name, n) for n, line in enumerate(f, 1) if self.OWN.search(line)]
        self.assertEqual(found, [])


if __name__ == "__main__":
    unittest.main()
