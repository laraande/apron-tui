"""Tests for check_validation.py. Run by `make check` (make hooktest)."""

import contextlib
import copy
import hashlib
import io
import json
import os
import re
import subprocess
import sys
import tempfile
import unittest

# git here runs on the tests' own scratch repositories. A GIT_DIR (and the
# like) inherited from the caller, as `git rebase --exec` sets in a linked
# worktree, would point every command at the caller's repository instead.
for _k in [k for k in os.environ if k.startswith("GIT_")]:
    del os.environ[_k]

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import check_validation as cv  # noqa: E402
import test_runlog  # noqa: E402

REPO = os.path.dirname(os.path.dirname(HERE))
AGENT = os.path.join(REPO, ".claude", "agents", "validator.md")

CHECKLIST = {
    "fields": {"Agreed": "2026-12-09", "Mockup": "none"},
    "items": [
        {"id": "C1", "kinds": ["test", "hc"], "evidence": "test TestX; hc m9.hc"},
        {"id": "C2", "kinds": ["test", "by-hand"], "evidence": "test; by-hand cancel"},
        {"id": "C3", "kinds": ["plan"], "evidence": "plan"},
        {"id": "C4", "kinds": ["by-hand"], "evidence": "by-hand sign in"},
    ]
}

FILES = {
    "internal/ui/x_test.go": "package ui\n\nfunc TestX(t *testing.T) {\n\tif got != want {\n\t\tt.Errorf(\"draft = %q\", got)\n\t}\n}\n" +
    "\nfunc TestY(t *testing.T) {\n\tt.Errorf(\"outbox = %q\", got)\n}\n",
    "handcheck/m9.hc": "check \"it shows\"\n  start\n  see   \"Signing in\"\n",
    "docs/PLAN.md": "| **M9.9a** x | y | z | in review | #1 |\n",
    "handcheck/other.hc": "check \"other\"\n  start\n  see   \"Signing in\"\n",
    "internal/ui/x.go": "package ui\n\nfunc x() {\n\tif got != want {\n\t\tt.Errorf(\"draft = %q\", got)\n\t}\n}\n",
}

REPORT = {
    "brief": "docs/briefs/M9.9a.md", "agreed": "2026-12-09",
    "base": "aaaa111", "head": "<set by setUp>",
    "verdict": "pass",
    "protected": [],
    "items": [
        {"id": "C1", "status": "evidenced", "evidence": [
            {"kind": "test", "ref": "TestX", "where": "internal/ui/x_test.go:5",
             "quote": "t.Errorf(\"draft = %q\", got)", "in_diff": True},
            {"kind": "hc", "ref": "it shows", "where": "handcheck/m9.hc:3",
             "quote": "see   \"Signing in\"", "in_diff": True}]},
        {"id": "C2", "status": "evidenced", "evidence": [
            {"kind": "test", "ref": "TestX", "where": "internal/ui/x_test.go:4",
             "quote": "if got != want {", "in_diff": True}]},
        {"id": "C3", "status": "evidenced", "evidence": [
            {"kind": "plan", "ref": "M9.9a", "where": "docs/PLAN.md:1",
             "quote": "| in review | #1 |", "in_diff": True}]},
        {"id": "C4", "status": "by-hand", "evidence": []},
    ],
    "by_hand": [{"id": "C2", "what": "cancel"}, {"id": "C4", "what": "sign in"}],
}


def sh(cwd, *args):
    subprocess.run(args, cwd=cwd, check=True, capture_output=True)


class CheckTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        root = self.tmp.name
        self.wt = os.path.join(root, "wt")
        sh(root, "git", "init", "-q", "-b", "main", self.wt)
        for k, v in (("user.name", "t"), ("user.email", "t@example.com"), ("commit.gpgsign", "false")):
            sh(self.wt, "git", "config", k, v)
        for rel, text in FILES.items():
            self.write(rel, text)
        sh(self.wt, "git", "add", ".")
        sh(self.wt, "git", "commit", "-q", "-m", "head")
        head = subprocess.run(["git", "-C", self.wt, "rev-parse", "HEAD"], check=True,
                              capture_output=True, text=True).stdout.strip()
        self.inp = {"worktree": self.wt, "base": "aaaa1111" + "0" * 32, "head": head,
                    "brief": os.path.join(root, "docs", "briefs", "M9.9a.md"),
                    "checklist": os.path.join(root, "checklist.json"),
                    "files": os.path.join(root, "files.txt")}
        with open(self.inp["checklist"], "w") as f:
            json.dump(CHECKLIST, f)
        self.files("A\tinternal/ui/x_test.go\nA\thandcheck/m9.hc\nM\tdocs/PLAN.md\n")
        self.report = copy.deepcopy(REPORT)
        self.report["head"] = head[:12]

    def write(self, rel, text):
        os.makedirs(os.path.dirname(os.path.join(self.wt, rel)), exist_ok=True)
        with open(os.path.join(self.wt, rel), "w") as f:
            f.write(text)

    def tearDown(self):
        self.tmp.cleanup()

    def files(self, text):
        with open(self.inp["files"], "w") as f:
            f.write(text)

    def problems(self, report):
        return cv.check(self.inp, report)

    def test_passes_a_good_report(self):
        self.assertEqual(self.problems(self.report), [])

    def test_main_prints_what_it_checked(self):
        # The workflow compares these with the report it acts on.
        inp = os.path.join(self.tmp.name, "input.json")
        with open(inp, "w") as f:
            json.dump(self.inp, f)
        rep = os.path.join(self.tmp.name, "report.txt")
        with open(rep, "w") as f:
            f.write("```json\n%s\n```\n" % json.dumps(self.report))
        with contextlib.redirect_stdout(io.StringIO()) as out:
            self.assertEqual(cv.main(["check_validation.py", "check", "--input", inp, rep]), 0)
        with open(rep) as f:
            text = f.read()
        self.assertEqual(json.loads(out.getvalue()), {
            "verdict": self.report["verdict"], "items": [[x["id"], x["status"]] for x in self.report["items"]],
            "sha256": cv.sha256(text), "report_sha256": cv.sha256(json.dumps(self.report) + "\n")})

    def test_block_is_the_last_fence_that_starts_a_line(self):
        # The workflow compares a sha256 of the block it parsed with this one
        # (slice-build.js, lastBlock): a fence in mid-line is not a block.
        rep = json.dumps(REPORT)
        text = "Report:\n```json\n%s\n```\nNote: the brief says ```json\n{\"x\": 1}\n```\n" % rep
        self.assertEqual(cv.block(text), rep + "\n")
        self.assertEqual(cv.block(rep), rep)

    def test_check_exits_2_on_what_is_not_the_reports_fault(self):
        # Exit 1 sends the report back to the validator: only for its problems.
        inp, made = self.journal([("validator v1", "notes \ud800\n```json\n{}\n```\n")])
        self.assertEqual(self.main_journal(inp, made, "validator v1")[0], 2)
        with open(inp, "w") as f:
            f.write("not json")
        rep = os.path.join(self.tmp.name, "r.txt")
        with open(rep, "w") as f:
            f.write(json.dumps(self.report))
        with contextlib.redirect_stderr(io.StringIO()):
            self.assertEqual(cv.main(["check_validation.py", "check", "--input", inp, rep]), 2)

    def journal(self, answers, made="/s/out-20261210T034400Z-Ab3x9Z"):
        """A run whose journal holds these (label, answer) results."""
        projects = os.path.join(self.tmp.name, "projects")
        f = test_runlog.Fake(projects, out="/s/out", wt=self.wt)
        f.made_preflight("/s/out", made)
        for label, answer in answers:
            f.agent(label, "Validate", "{}", result=answer)
        inp = os.path.join(self.tmp.name, "input.json")
        with open(inp, "w") as fh:
            json.dump(self.inp, fh)
        old = cv.runlog.PROJECTS
        cv.runlog.PROJECTS = projects
        self.addCleanup(setattr, cv.runlog, "PROJECTS", old)
        return inp, made

    def main_journal(self, inp, made, label):
        save = os.path.join(self.tmp.name, "saved.txt")
        with contextlib.redirect_stdout(io.StringIO()) as out, contextlib.redirect_stderr(io.StringIO()) as err:
            code = cv.main(["check_validation.py", "check", "--input", inp, "--run-out", made, "--label", label, "--save", save])
        return code, out.getvalue(), err.getvalue(), save

    def test_check_reads_the_answer_from_the_journal(self):
        # M2.3e runs 7-9: a runner retyping the answer changed it. check
        # reads it from the run's journal, saves it, and prints its sha256.
        answer = "All found. 👀\n```json\n%s\n```\n" % json.dumps(self.report, ensure_ascii=False)
        inp, made = self.journal([("validator v1", "an earlier answer"), ("validator v1", answer)])
        code, out, err, save = self.main_journal(inp, made, "validator v1")
        self.assertEqual(code, 0, err)
        self.assertEqual(json.loads(out)["sha256"], hashlib.sha256(answer.encode("utf-8")).hexdigest())
        with open(save, encoding="utf-8") as f:
            self.assertEqual(f.read(), answer)

    def test_check_without_the_answer_exits_2(self):
        inp, made = self.journal([("validator v1", "x")])
        for out_, label in ((made, "validator v1 retry"), ("/s/out-20261210T034400Z-zzzzzz", "validator v1")):
            with self.subTest(label=label, out=out_):
                code, _, err, _ = self.main_journal(inp, out_, label)
                self.assertEqual(code, 2)
                self.assertIn("check_validation: ", err)

    def test_check_refuses_an_answer_that_is_not_text(self):
        inp, made = self.journal([("validator v1", {"verdict": "pass"})])
        self.assertEqual(self.main_journal(inp, made, "validator v1")[0], 2)

    def test_sha256_is_of_the_utf8_bytes(self):
        self.assertEqual(cv.sha256("abc"), "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad")
        self.assertEqual(cv.sha256("é"), hashlib.sha256("é".encode("utf-8")).hexdigest())

    def test_extracts_the_last_json_block(self):
        text = "Notes.\n```json\n{\"x\": 1}\n```\nmore\n```json\n%s\n```\n" % json.dumps(REPORT)
        self.assertEqual(cv.extract(text), REPORT)
        self.assertEqual(cv.extract(json.dumps(REPORT)), REPORT)

    def test_refuses_a_quote_not_on_its_line(self):
        r = copy.deepcopy(self.report)
        r["items"][0]["evidence"][0]["quote"] = "t.Errorf(\"outbox changed\")"
        self.assertTrue(any("C1: evidence 1: " in p and "quote" in p for p in self.problems(r)))

    def test_allows_a_quote_three_lines_off(self):
        r = copy.deepcopy(self.report)
        r["items"][0]["evidence"][0]["where"] = "internal/ui/x_test.go:2"
        self.assertEqual(self.problems(r), [])
        r["items"][0]["evidence"][0]["where"] = "internal/ui/x_test.go:1"
        self.assertNotEqual(self.problems(r), [])

    def test_misplaced_quote_names_where_it_is(self):
        # R81 (M2.4b wf_f3471f56-0bd): v2 and its retry cited the wrong file
        # for C22 twice; the problem now says where the quote really is, in
        # the cited file or another file the diff changes, for the retry.
        r = copy.deepcopy(self.report)
        e = r["items"][0]["evidence"][0]
        e["where"] = "internal/ui/x_test.go:1"
        self.assertIn("it is at internal/ui/x_test.go:5", " ".join(self.problems(r)))
        # In another changed file (x.go, added to the diff here), not the cited one.
        self.files("A\tinternal/ui/x_test.go\nA\thandcheck/m9.hc\nM\tdocs/PLAN.md\nA\tinternal/ui/x.go\n")
        e["quote"] = "func x() {"
        e["where"] = "internal/ui/x_test.go:3"
        self.assertIn("it is at internal/ui/x.go:3", " ".join(self.problems(r)))
        # Cited in a file that isn't at head: still found in the diff.
        e["where"] = "internal/ui/gone.go:3"
        self.assertIn("it is at internal/ui/x.go:3", " ".join(self.problems(r)))
        # Nowhere: said so. A file the diff doesn't change isn't searched.
        e["quote"] = "Signing in\""
        e["where"] = "internal/ui/x_test.go:3"
        p = " ".join(self.problems(r))
        self.assertIn("it is at handcheck/m9.hc:3", p)
        self.assertNotIn("other.hc", p)
        e["quote"] = "nowhere at all, this line"
        self.assertIn("in no file the diff changes", " ".join(self.problems(r)))

    def test_refuses_where_outside_the_worktree(self):
        for where in ("../wt/internal/ui/x_test.go:5", "/etc/passwd:1", "nofile.go:1", "x_test.go"):
            r = copy.deepcopy(self.report)
            r["items"][0]["evidence"][0]["where"] = where
            self.assertTrue(any("C1: evidence 1" in p for p in self.problems(r)), where)

    def test_evidenced_needs_every_kind(self):
        r = copy.deepcopy(self.report)
        del r["items"][0]["evidence"][1]
        self.assertIn("C1: evidenced, but no valid evidence of kind ['hc']", self.problems(r))

    def test_missing_needs_kinds_and_a_finding(self):
        r = copy.deepcopy(self.report)
        r["verdict"] = "missing"
        r["items"][0] = {"id": "C1", "status": "missing", "missing_kinds": ["hc"],
                         "evidence": [r["items"][0]["evidence"][0]], "finding": "no check"}
        self.assertEqual(self.problems(r), [])
        # Evidence that covers part of the item stays, its kind missing.
        r["items"][0]["missing_kinds"] = ["test", "hc"]
        self.assertEqual(self.problems(r), [])
        r["items"][0]["missing_kinds"] = ["test"]
        self.assertIn("C1: no evidence of ['hc'], but missing_kinds is ['test']", self.problems(r))
        r["items"][0]["missing_kinds"] = ["golden"]
        self.assertTrue(any("missing_kinds ['golden']" in p for p in self.problems(r)))
        r["items"][0]["missing_kinds"] = ["hc"]
        del r["items"][0]["finding"]
        self.assertIn("C1: missing, with no finding", self.problems(r))

    def test_verdict_follows_items_and_paths(self):
        r = copy.deepcopy(self.report)
        r["items"][2] = {"id": "C3", "status": "missing", "missing_kinds": ["plan"], "finding": "x", "evidence": []}
        self.assertTrue(any("verdict is 'pass'" in p for p in self.problems(r)))
        r["verdict"] = "missing"
        self.assertEqual(self.problems(r), [])

    def test_protected_paths_are_computed_again(self):
        self.files("A\tinternal/ui/x_test.go\nA\thandcheck/m9.hc\nM\tdocs/PLAN.md\nM\tMakefile\nD\t.claude/keep.json\nM\tdocs/CLAUDE.md\n")
        self.assertTrue(any("protected is []" in p for p in self.problems(self.report)))
        r = copy.deepcopy(self.report)
        r["protected"] = [".claude/keep.json", "Makefile", "docs/CLAUDE.md"]
        self.assertIn("verdict is 'pass'; from the items and paths it is 'stop'", self.problems(r))
        r["verdict"] = "stop"
        self.assertEqual(self.problems(r), [])

    def test_items_once_in_order(self):
        r = copy.deepcopy(self.report)
        r["items"] = [r["items"][1], r["items"][0]] + r["items"][2:]
        self.assertTrue(any(p.startswith("items are ['C2', 'C1'") for p in self.problems(r)))
        r = copy.deepcopy(self.report)
        r["items"] = r["items"][:3]
        self.assertTrue(any(p.startswith("items are") for p in self.problems(r)))

    def test_by_hand_items(self):
        r = copy.deepcopy(self.report)
        r["by_hand"] = [{"id": "C4", "what": "x"}]
        self.assertTrue(any(p.startswith("by_hand is ['C4']") for p in self.problems(r)))
        r = copy.deepcopy(self.report)
        r["items"][3]["status"] = "evidenced"
        self.assertIn("C4: evidenced, but its only kind is by-hand", self.problems(r))
        r = copy.deepcopy(self.report)
        r["items"][1] = {"id": "C2", "status": "by-hand", "evidence": []}
        self.assertIn("C2: by-hand, but the item also needs ['test']", self.problems(r))

    def test_in_diff_matches_the_files(self):
        r = copy.deepcopy(self.report)
        r["items"][0]["evidence"][0]["in_diff"] = False
        self.assertTrue(any("C1: evidence 1: in_diff is False" in p for p in self.problems(r)))

    def test_reads_evidence_at_head(self):
        # An untracked file, or an edit not committed, is not evidence.
        self.write("internal/ui/y_test.go", "package ui\n\tt.Errorf(\"outbox changed\")\n")
        r = copy.deepcopy(self.report)
        r["items"][0]["evidence"][0].update(where="internal/ui/y_test.go:2", quote="t.Errorf(\"outbox changed\")")
        self.assertTrue(any("C1: evidence 1" in p for p in self.problems(r)))
        self.write("internal/ui/x_test.go", FILES["internal/ui/x_test.go"].replace("draft = %q", "edited = %q"))
        self.assertEqual(self.problems(self.report), [])
        r = copy.deepcopy(self.report)
        r["items"][0]["evidence"][0]["quote"] = "t.Errorf(\"edited = %q\", got)"
        self.assertTrue(any("C1: evidence 1" in p and "quote" in p for p in self.problems(r)))

    def test_refuses_a_short_quote(self):
        for q in (")", "t", "if", "got"):
            r = copy.deepcopy(self.report)
            r["items"][0]["evidence"][0]["quote"] = q
            self.assertTrue(any("C1: evidence 1" in p and "quote" in p for p in self.problems(r)), q)
        # The whole of a short line is enough.
        r = copy.deepcopy(self.report)
        r["items"][0]["evidence"][0].update(where="internal/ui/x_test.go:6", quote="}")
        self.assertEqual(self.problems(r), [])

    def test_evidence_is_in_its_kind_of_file(self):
        for n, where, quote in ((0, "internal/ui/x.go:5", "t.Errorf(\"draft = %q\", got)"),
                                (1, "internal/ui/x_test.go:5", "t.Errorf(\"draft = %q\", got)")):
            r = copy.deepcopy(self.report)
            r["items"][0]["evidence"][n].update(where=where, quote=quote, in_diff=where.endswith("_test.go"))
            self.assertTrue(any(("C1: evidence %d" % (n + 1)) in p and "file" in p for p in self.problems(r)), where)
        r = copy.deepcopy(self.report)
        r["items"][2]["evidence"][0].update(where="handcheck/m9.hc:3", quote="see   \"Signing in\"")
        self.assertTrue(any("C3: evidence 1" in p and "file" in p for p in self.problems(r)))

    def test_evidence_is_the_one_named(self):
        r = copy.deepcopy(self.report)
        r["items"][0]["evidence"][0]["ref"] = "TestY"
        self.assertTrue(any("C1: evidence 1" in p and "TestX" in p for p in self.problems(r)))
        r["items"][0]["evidence"][0]["ref"] = "TestX/case"
        self.assertEqual(self.problems(r), [])
        r["items"][0]["evidence"][0]["ref"] = "TestXY"
        self.assertTrue(any("C1: evidence 1" in p and "TestX" in p for p in self.problems(r)))
        r = copy.deepcopy(self.report)
        r["items"][0]["evidence"][1]["where"] = "handcheck/other.hc:3"
        self.files("A\tinternal/ui/x_test.go\nA\thandcheck/other.hc\nM\tdocs/PLAN.md\n")
        self.assertTrue(any("C1: evidence 2" in p and "m9.hc" in p for p in self.problems(r)))

    def test_every_named_test_is_cited(self):
        # M2.4a3: an item naming two tests ("test TestA; test TestB") took
        # only the first, so the validator's right answer failed and its
        # retry cited the first test twice, which passed.
        cl = copy.deepcopy(CHECKLIST)
        cl["items"][0].update(kinds=["test", "test", "hc"], evidence="test TestX; test TestY; hc m9.hc")
        with open(self.inp["checklist"], "w") as f:
            json.dump(cl, f)
        y = {"kind": "test", "ref": "TestY", "where": "internal/ui/x_test.go:10",
             "quote": "t.Errorf(\"outbox = %q\", got)", "in_diff": True}
        r = copy.deepcopy(self.report)
        r["items"][0]["evidence"].insert(1, y)
        self.assertEqual(self.problems(r), [])
        # The first test cited twice leaves the second uncited.
        r = copy.deepcopy(self.report)
        r["items"][0]["evidence"].insert(1, copy.deepcopy(r["items"][0]["evidence"][0]))
        self.assertIn("C1: evidenced, but no valid evidence of test TestY", self.problems(r))
        # A ref that is neither is refused, naming both.
        r = copy.deepcopy(self.report)
        r["items"][0]["evidence"].insert(1, dict(y, ref="TestZ"))
        self.assertTrue(any("C1: evidence 2" in p and "TestX" in p and "TestY" in p for p in self.problems(r)))
        # Missing: the uncited test's kind goes in missing_kinds.
        r = copy.deepcopy(self.report)
        r["items"][0].update(status="missing", missing_kinds=["test"], finding="TestY not written")
        r["verdict"] = "fail"
        self.assertEqual([p for p in self.problems(r) if p.startswith("C1")], [])

    def test_a_section_after_another_kind_is_no_name(self):
        # M2.4a3's C16, `design §6.4`: only test, notes and hc names are refs.
        cl = copy.deepcopy(CHECKLIST)
        cl["items"][0].update(kinds=["test", "hc", "design"], evidence="test TestX; hc m9.hc; design §6.4")
        cl["items"][2].update(evidence="plan the a3 row")
        with open(self.inp["checklist"], "w") as f:
            json.dump(cl, f)
        self.files("A\tinternal/ui/x_test.go\nA\thandcheck/m9.hc\nM\tdocs/PLAN.md\nM\tdocs/DESIGN.md\n")
        self.write("docs/DESIGN.md", "## 6.4\n\nThe load ahead asks within one pane height.\n")
        sh(self.wt, "git", "add", ".")
        sh(self.wt, "git", "commit", "-q", "-m", "design")
        head = subprocess.run(["git", "-C", self.wt, "rev-parse", "HEAD"], check=True,
                              capture_output=True, text=True).stdout.strip()
        self.inp["head"] = head
        r = copy.deepcopy(self.report)
        r["head"] = head[:12]
        r["items"][0]["evidence"].append({"kind": "design", "ref": "§6.4", "where": "docs/DESIGN.md:3",
                                          "quote": "The load ahead asks within one pane height.",
                                          "in_diff": True})
        self.assertEqual(self.problems(r), [])

    def test_one_entry_cites_one_name(self):
        # A prefix and a name it covers: one entry is credited to one name.
        cl = copy.deepcopy(CHECKLIST)
        cl["items"][0].update(kinds=["test", "test", "hc"], evidence="test TestX*; test TestX; hc m9.hc")
        with open(self.inp["checklist"], "w") as f:
            json.dump(cl, f)
        self.assertIn("C1: evidenced, but no valid evidence of test TestX*", self.problems(self.report))
        y = {"kind": "test", "ref": "TestY", "where": "internal/ui/x_test.go:10",
             "quote": "t.Errorf(\"outbox = %q\", got)", "in_diff": True}
        r = copy.deepcopy(self.report)
        r["items"][0]["evidence"].insert(1, dict(y, ref="TestXY"))
        self.assertEqual([p for p in self.problems(r) if p.startswith("C1")], [])

    def test_prose_after_a_kind_is_no_name(self):
        self.assertEqual(cv.names("test TestX; test that a cancel keeps the draft", "test"), ["TestX"])
        self.assertEqual(cv.names("notes N79; notes the Tracker row", "notes"), ["N79"])
        self.assertEqual(cv.names("hc m9.hc; hc the scenario", "hc"), ["m9.hc"])
        self.assertEqual(cv.names("test FuzzX; test TestX/case; test `TestY*`", "test"),
                         ["FuzzX", "TestX/case", "TestY*"])

    def test_names_forms(self):
        self.assertEqual(cv.names("test TestA; test `TestB`; hc m9.hc", "test"), ["TestA", "TestB"])
        self.assertEqual(cv.names("test; by-hand x", "test"), [])

    def test_named_forms(self):
        self.assertEqual(cv.named("test `TestA`, more", "test"), "TestA")
        self.assertEqual(cv.named("test; hc handcheck/m9.hc", "hc"), "m9.hc")
        self.assertIsNone(cv.named("test; by-hand cancel a sign-in", "test"))

    def test_dot_slash_where_says_why(self):
        r = copy.deepcopy(self.report)
        r["items"][0]["evidence"][0]["where"] = "./internal/ui/x_test.go:5"
        self.assertTrue(any("relative to the worktree" in p for p in self.problems(r)))

    def test_named_prefix(self):
        self.assertTrue(cv.names_match("TestN79_*", "TestN79_keeps"))
        self.assertFalse(cv.names_match("TestN79_*", "TestN7_x"))
        self.assertTrue(cv.names_match("TestX", "TestX/sub"))
        self.assertFalse(cv.names_match("TestX", "TestXY"))

    def test_plan_readme_design_change_in_the_diff(self):
        self.files("A\tinternal/ui/x_test.go\nA\thandcheck/m9.hc\n")
        r = copy.deepcopy(self.report)
        r["items"][2]["evidence"][0]["in_diff"] = False
        self.assertTrue(any("C3: evidence 1" in p and "changed" in p for p in self.problems(r)))

    def test_header_matches_the_input(self):
        for k, v in (("head", None), ("head", "b"), ("base", "zzzzzzz"), ("brief", "docs/briefs/M1.1a.md"),
                     ("agreed", "pending")):
            r = copy.deepcopy(self.report)
            if v is None:
                del r[k]
            else:
                r[k] = v
            self.assertTrue(any(p.startswith(k) for p in self.problems(r)), (k, v))
        r = copy.deepcopy(self.report)
        r["by_hand"].insert(1, "x")
        self.assertTrue(any(p.startswith("by_hand") for p in self.problems(r)))
        for bh in (["C2", "C4"], [{"id": "C2"}, {"id": "C4", "what": "x"}],
                   [{"id": "C2", "what": 5}, {"id": "C4", "what": "x"}]):
            r = copy.deepcopy(self.report)
            r["by_hand"] = bh
            self.assertTrue(any(p.startswith("by_hand") for p in self.problems(r)), bh)
        r = copy.deepcopy(self.report)
        r["head"] = r["head"].upper()
        self.assertEqual(self.problems(r), [])

    def test_kind_not_of_the_item(self):
        r = copy.deepcopy(self.report)
        r["items"][2]["evidence"][0]["kind"] = "test"
        self.assertTrue(any("C3: evidence 1 has kind 'test'" in p for p in self.problems(r)))

    def test_base_and_head_match_the_input(self):
        r = copy.deepcopy(self.report)
        r["head"] = "cccc"
        self.assertTrue(any(p.startswith("head 'cccc'") for p in self.problems(r)))

    def test_garbage_is_refused_not_a_crash(self):
        for r in ([], {"items": "x"}, {"items": [1, None]}, {"items": [{"id": "C1", "evidence": [1]}]},
                  {"items": [{"id": ["C1"]}]}, {"protected": [1, "a"]},
                  {"items": [{"id": "C1", "status": "missing", "missing_kinds": [{}], "finding": "x"}]},
                  {"items": [{"id": "C1", "status": "evidenced", "evidence": [{"kind": "test", "where": 5}]}]},
                  {"head": ["x"], "brief": 1, "agreed": None}):
            self.assertNotEqual(self.problems(r), [], r)


class PrepareTest(unittest.TestCase):
    # Commits: a (base: PLAN.md, .claude/keep.json), the brief, b (a move).
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.wt = os.path.join(self.tmp.name, "wt")
        os.makedirs(os.path.join(self.wt, ".claude"))
        os.makedirs(os.path.join(self.wt, "docs", "briefs"))
        sh(self.tmp.name, "git", "init", "-q", "-b", "main", self.wt)
        for k, v in (("user.name", "t"), ("user.email", "t@example.com"), ("commit.gpgsign", "false")):
            sh(self.wt, "git", "config", k, v)
        with open(os.path.join(self.wt, ".claude", "keep.json"), "w") as f:
            f.write("{}\n")
        with open(os.path.join(REPO, "docs", "PLAN.md")) as f:
            self.write("docs/PLAN.md", f.read())
        sh(self.wt, "git", "add", ".")
        sh(self.wt, "git", "commit", "-q", "-m", "a")
        with open(os.path.join(REPO, "docs", "briefs", "M2.3d2.md")) as f:
            self.write("docs/briefs/M2.3d2.md", f.read())
        sh(self.wt, "git", "add", ".")
        sh(self.wt, "git", "commit", "-q", "-m", "brief")
        sh(self.wt, "git", "mv", ".claude/keep.json", "keep.json")
        sh(self.wt, "git", "commit", "-q", "-m", "b")
        self.brief = os.path.join(self.wt, "docs", "briefs", "M2.3d2.md")

    def write(self, rel, text):
        path = os.path.join(self.wt, rel)
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, "w", encoding="utf-8") as f:
            f.write(text)

    def commit(self, rel, text):
        self.write(rel, text)
        sh(self.wt, "git", "add", ".")
        sh(self.wt, "git", "commit", "-q", "-m", rel)

    def prepare(self, base="HEAD~2", head="HEAD", pin="HEAD~1", brief=None, draft=True):
        return cv.prepare(brief or self.brief, base, head, self.wt, os.path.join(self.tmp.name, "out"), pin,
                          draft=draft)

    def tearDown(self):
        self.tmp.cleanup()

    def test_writes_the_input(self):
        out = os.path.join(self.tmp.name, "out")
        inp = self.prepare()
        self.assertEqual(inp["mockup"], "none")
        with open(inp["files"]) as f:
            self.assertEqual(f.read(), "D\t.claude/keep.json\nA\tdocs/briefs/M2.3d2.md\nA\tkeep.json\n")
        self.assertEqual(inp["brief_commit"], subprocess.run(
            ["git", "-C", self.wt, "rev-parse", "HEAD~1"], capture_output=True, text=True).stdout.strip())
        with open(inp["checklist"]) as f:
            self.assertEqual(json.load(f)["row"], "M2.3d2")
        with open(os.path.join(out, "input.json")) as f:
            self.assertEqual(json.load(f), inp)
        with open(inp["diff"]) as f:
            self.assertIn("keep.json", f.read())
        # What the reviews must match: --no-renames, so the move is two files.
        self.assertRegex(inp["shortstat"], r"^3 files changed, \d+ insertions?\(\+\), 1 deletion\(-\)$")

    def test_the_mockup_is_read_at_the_pin(self):
        # Rebuild: a, the mockup, the brief naming it, then a change to the mockup.
        sh(self.wt, "git", "reset", "-q", "--hard", "HEAD~2")
        self.commit("docs/mockups/m2.3x.html", "<p>agreed</p>\n")
        with open(os.path.join(REPO, "docs", "briefs", "M2.3d2.md")) as f:
            text = f.read().replace("Mockup: none", "Mockup: `docs/mockups/m2.3x.html`", 1)
        self.commit("docs/briefs/M2.3d2.md", text)
        self.commit("docs/mockups/m2.3x.html", "<p>changed to match the build</p>\n")
        inp = self.prepare(base="HEAD~3")
        self.assertTrue(inp["mockup"].startswith(os.path.join(self.tmp.name, "out", "pinned")), inp["mockup"])
        with open(inp["mockup"]) as f:
            self.assertEqual(f.read(), "<p>agreed</p>\n")

    def test_paths_are_not_quoted(self):
        os.makedirs(os.path.join(self.wt, ".github", "workflows"))
        with open(os.path.join(self.wt, ".github", "workflows", "\u00e9.yml"), "w") as f:
            f.write("x\n")
        sh(self.wt, "git", "add", ".")
        sh(self.wt, "git", "commit", "-q", "-m", "c")
        inp = self.prepare(base="HEAD~3", pin="HEAD~2")
        with open(inp["files"], encoding="utf-8") as f:
            self.assertIn("A\t.github/workflows/\u00e9.yml\n", f.read())

    def test_refuses_a_path_with_a_newline(self):
        with open(os.path.join(self.wt, "a\nb"), "w") as f:
            f.write("x\n")
        sh(self.wt, "git", "add", ".")
        sh(self.wt, "git", "commit", "-q", "-m", "c")
        with self.assertRaisesRegex(cv.UsageError, "tab or newline"):
            self.prepare(base="HEAD~3", pin="HEAD~2")

    def test_refuses_a_path_not_utf8(self):
        # Through the index: a Mac filesystem refuses the name.
        blob = subprocess.run(["git", "-C", self.wt, "hash-object", "-w", "--stdin"], input=b"x\n",
                              check=True, capture_output=True).stdout.strip()
        subprocess.run([b"git", b"-C", os.fsencode(self.wt), b"update-index", b"--add", b"--cacheinfo",
                        b"100644," + blob + b",bad\xff.go"], check=True, capture_output=True)
        sh(self.wt, "git", "commit", "-q", "-m", "c")
        with self.assertRaises(cv.UsageError):
            self.prepare(base="HEAD~3", pin="HEAD~2")

    def test_mockup_path(self):
        os.makedirs(os.path.join(self.wt, "docs", "mockups"))
        with open(os.path.join(self.wt, "docs", "mockups", "m.html"), "w") as f:
            f.write("x\n")
        self.assertEqual(cv.mockup_path(self.wt, "none"), "none")
        self.assertEqual(cv.mockup_path(self.wt, "docs/mockups/m.html"),
                         os.path.join(self.wt, "docs", "mockups", "m.html"))
        for bad in ("../../.ssh/config", "/etc/passwd", "docs/mockups/../../x.html", "docs/x.html",
                    "docs/mockups/missing.html"):
            with self.assertRaises(cv.UsageError, msg=bad):
                cv.mockup_path(self.wt, bad)

    def test_refuses_a_pending_brief_without_draft(self):
        with open(self.brief) as f:
            if "Agreed: pending" not in f.read():
                self.skipTest("the trial brief is agreed now")
        with self.assertRaises(cv.UsageError):
            self.prepare(draft=False)

    def test_refuses_a_worktree_not_at_head(self):
        with self.assertRaisesRegex(cv.UsageError, "not at HEAD~1"):
            self.prepare(head="HEAD~1")

    def test_refuses_an_option_for_a_revision(self):
        with self.assertRaisesRegex(cv.UsageError, "not a revision"):
            self.prepare(base="--output=/tmp/x")
        with self.assertRaisesRegex(cv.UsageError, "not a revision"):
            self.prepare(pin="--output=/tmp/x")

    def test_pin_refuses_a_brief_changed_after_it(self):
        with open(self.brief) as f:
            text = f.read()
        self.commit("docs/briefs/M2.3d2.md", text.replace("| C1 |", "| C1 |", 1) + "\n")
        with self.assertRaisesRegex(cv.UsageError, "a brief changed after --brief-commit"):
            self.prepare(base="HEAD~3", pin="HEAD~2")

    def test_pin_accepts_a_brief_change_commit(self):
        # After a needs-decision stop, the brief changes in a commit of its own
        # and that commit is the new briefCommit (docs/CHAIN.md, Safety).
        # It goes right after the brief (slice-brief, step 4).
        with open(self.brief) as f:
            text = f.read()
        sh(self.wt, "git", "reset", "-q", "--hard", "HEAD~1")
        self.commit("docs/briefs/M2.3d2.md", text + "\n")
        self.prepare(base="HEAD~2", pin="HEAD")
        # On top of a builder's commit it would vouch for that commit too.
        sh(self.wt, "git", "reset", "-q", "--hard", "HEAD~1")
        self.commit("x.txt", "x\n")
        self.commit("docs/briefs/M2.3d2.md", text + "\n")
        with self.assertRaisesRegex(cv.UsageError, "commit .* changes more than the brief: x.txt"):
            self.prepare(base="HEAD~3", pin="HEAD")

    def test_pin_refuses_a_brief_commit_that_changes_more(self):
        # The user agrees the brief by its commit's SHA, and prepare() also
        # reads PLAN and the mockup at the pin: a commit from the brief's
        # first through the pin that changes anything else slips it in.
        with open(self.brief) as f:
            text = f.read()
        sh(self.wt, "git", "reset", "-q", "--hard", "HEAD~1")
        self.write("docs/mockups/m2.3x.html", "<p>slipped in</p>\n")
        self.commit("docs/briefs/M2.3d2.md", text + "\n")
        with self.assertRaisesRegex(cv.UsageError, "changes more than the brief: docs/mockups/m2.3x.html$"):
            self.prepare(base="HEAD~2", pin="HEAD")
        # The first brief commit too.
        sh(self.wt, "git", "reset", "-q", "--hard", "HEAD~2")
        self.write("docs/PLAN.md", "changed\n")
        self.commit("docs/briefs/M2.3d2.md", text)
        with self.assertRaisesRegex(cv.UsageError, "changes more than the brief: docs/PLAN.md$"):
            self.prepare(base="HEAD~1", pin="HEAD")

    FIX_BRIEF = ("# fix-a: a fix\n\nAgreed: 2026-12-10\nKind: fix\n\n## Symptom\n\nIt breaks.\n\n"
                 "## Reproducing test\n\n`TestA` fails.\n\n## Intended behavior\n\n- **F1** It works.\n\n"
                 "## Code\n\n- `x.go`\n\n## Checklist\n\n| # | Item | Source | Evidence |\n|---|---|---|---|\n"
                 "| C1 | `TestA` fails at the brief commit, passes at HEAD | Reproducing test; F1 | test |\n\n"
                 "## Out of scope\n\n- More.\n\n## Stop and ask\n\n- Anything else.\n")

    def test_pin_lets_a_fix_brief_commit_carry_its_red_test(self):
        # A fix's reproducing test is committed red with its brief.
        sh(self.wt, "git", "reset", "-q", "--hard", "HEAD~2")
        self.write("pkg/a_test.go", "package pkg\n")
        self.write("pkg/testdata/case.txt", "x\n")
        self.commit("docs/briefs/fix-a.md", self.FIX_BRIEF)
        self.commit("pkg/a.go", "package pkg\n")
        inp = self.prepare(base="HEAD~2", pin="HEAD~1", brief=os.path.join(self.wt, "docs/briefs/fix-a.md"), draft=False)
        with open(inp["checklist"]) as f:
            b = json.load(f)
        self.assertEqual((b["kind"], b["tests"]), ("fix", ["TestA"]))

    def test_pin_refuses_more_than_the_red_test_in_a_fix_brief_commit(self):
        root = subprocess.run(["git", "-C", self.wt, "rev-parse", "HEAD~2"], capture_output=True, text=True, check=True).stdout.strip()
        for extra in ("pkg/a.go", "tools/handcheck/x_test.go", ".claude/chain/x_test.go", "docs/PLAN.md"):
            sh(self.wt, "git", "reset", "-q", "--hard", root)
            self.write("pkg/a_test.go", "package pkg\n")
            self.write(extra, "package x\n")
            self.commit("docs/briefs/fix-a.md", self.FIX_BRIEF)
            with self.assertRaisesRegex(cv.UsageError, "changes more than the brief and its reproducing test .*: %s$" % re.escape(extra)):
                self.prepare(base="HEAD~1", pin="HEAD", brief=os.path.join(self.wt, "docs/briefs/fix-a.md"), draft=False)
        # A slice brief's commit may carry no test.
        sh(self.wt, "git", "reset", "-q", "--hard", root)
        with open(os.path.join(REPO, "docs", "briefs", "M2.3d2.md")) as f:
            text = f.read()
        self.write("pkg/a_test.go", "package pkg\n")
        self.commit("docs/briefs/M2.3d2.md", text)
        with self.assertRaisesRegex(cv.UsageError, "changes more than the brief: pkg/a_test.go$"):
            self.prepare(base="HEAD~1", pin="HEAD")

    def test_pin_allows_a_merge_before_the_brief(self):
        # A draft mockup PR that merged main in, then its brief: main's
        # commits and the merge come before the brief's first commit.
        sh(self.wt, "git", "reset", "-q", "--hard", "HEAD~2")
        base = self.rev("HEAD")
        self.commit("docs/mockups/m2.3x.html", "<p>agreed</p>\n")
        sh(self.wt, "git", "switch", "-q", "-c", "side", base)
        self.commit("m.txt", "m\n")
        sh(self.wt, "git", "switch", "-q", "main")
        sh(self.wt, "git", "merge", "-q", "--no-edit", "side")
        with open(os.path.join(REPO, "docs", "briefs", "M2.3d2.md")) as f:
            self.commit("docs/briefs/M2.3d2.md", f.read())
        self.prepare(base=base, pin="HEAD")

    def test_pin_names_a_merge_after_the_brief(self):
        # Code review: main merged in between the brief and its change. The
        # merge brings other files; pin says it's a merge, and main's own
        # commits (not on the first-parent line) aren't named as brief commits.
        with open(self.brief) as f:
            text = f.read()
        sh(self.wt, "git", "reset", "-q", "--hard", "HEAD~1")
        brief = self.rev("HEAD")
        sh(self.wt, "git", "switch", "-q", "-c", "side", "HEAD~1")
        self.commit("m.txt", "m\n")
        sh(self.wt, "git", "switch", "-q", "main")
        sh(self.wt, "git", "merge", "-q", "--no-edit", "side")
        self.commit("docs/briefs/M2.3d2.md", text + "\n")
        with self.assertRaisesRegex(cv.UsageError, "^the merge [0-9a-f]{12} comes between the brief's first commit and the pin"):
            self.prepare(base=self.rev(brief + "~1"), pin="HEAD")

    def test_pin_allows_commits_before_the_brief(self):
        # A draft mockup PR gets its code later: its mockup commits come
        # before the brief's first commit.
        sh(self.wt, "git", "reset", "-q", "--hard", "HEAD~2")
        self.commit("docs/mockups/m2.3x.html", "<p>agreed</p>\n")
        with open(os.path.join(REPO, "docs", "briefs", "M2.3d2.md")) as f:
            self.commit("docs/briefs/M2.3d2.md", f.read())
        self.prepare(base="HEAD~2", pin="HEAD")

    def rev(self, r):
        return subprocess.run(["git", "rev-parse", r], cwd=self.wt, check=True, capture_output=True, text=True).stdout.strip()

    def test_brief_change_after_the_last_brief_commit_survives_the_fold(self):
        # The slice-brief skill's procedure: the change goes right after the
        # last commit that changes the brief, the builder's commits replayed
        # onto it, so the fold's autosquash (fixups of later commits) keeps
        # its SHA. On top of the builder's commits, the fold would rewrite it.
        base = self.rev("HEAD~2")
        self.commit("x.txt", "x\n")
        last = subprocess.run(["git", "log", "-1", "--format=%H", base + "..HEAD", "--", "docs/briefs/M2.3d2.md"],
                              cwd=self.wt, check=True, capture_output=True, text=True).stdout.strip()
        self.assertEqual(last, self.rev("HEAD~2"))
        with open(self.brief) as f:
            text = f.read()
        sh(self.wt, "git", "switch", "-q", "--detach", last)
        self.commit("docs/briefs/M2.3d2.md", text + "\n")
        pin = self.rev("HEAD")
        sh(self.wt, "git", "rebase", "-q", "--onto", pin, last, "main")
        self.commit("y.txt", "y\n")
        self.write("x.txt", "x2\n")
        sh(self.wt, "git", "commit", "-q", "-a", "--fixup=HEAD~1")
        sh(self.wt, "git", "rebase", "-q", "--autosquash", base)
        self.assertEqual(self.rev("HEAD~3"), pin)
        self.prepare(base=base, pin=pin)
        # The other way: the change on top, then a fixup of an earlier commit.
        self.commit("docs/briefs/M2.3d2.md", text + "\n\n")
        on_top = self.rev("HEAD")
        self.write("x.txt", "x3\n")
        sh(self.wt, "git", "commit", "-q", "-a", "--fixup=HEAD~2")
        sh(self.wt, "git", "rebase", "-q", "--autosquash", base)
        with self.assertRaisesRegex(cv.UsageError, "not a commit of the branch|not an ancestor"):
            self.prepare(base=base, pin=on_top)

    def test_pin_refuses_another_brief_after_it(self):
        self.commit("docs/Briefs/M1.1a.md", "x\n")
        with self.assertRaisesRegex(cv.UsageError, "a brief changed after"):
            self.prepare(base="HEAD~3", pin="HEAD~2")

    def test_pin_refuses_another_brief_before_it(self):
        sh(self.wt, "git", "reset", "-q", "--hard", "HEAD~2")
        self.commit("docs/briefs/M1.1a.md", "x\n")
        with open(os.path.join(REPO, "docs", "briefs", "M2.3d2.md")) as f:
            self.commit("docs/briefs/M2.3d2.md", f.read())
        with self.assertRaisesRegex(cv.UsageError, "another brief before"):
            self.prepare(base="HEAD~2", head="HEAD", pin="HEAD")

    def test_pin_refuses_an_uncommitted_brief_edit(self):
        self.write("docs/briefs/M2.3d2.md", "edited\n")
        with self.assertRaisesRegex(cv.UsageError, "uncommitted changes under docs/briefs"):
            self.prepare()
        sh(self.wt, "git", "checkout", "--", "docs/briefs/M2.3d2.md")
        self.write("docs/briefs/M9.9z.md", "new\n")
        with self.assertRaisesRegex(cv.UsageError, "uncommitted changes under docs/briefs"):
            self.prepare()

    def test_pin_must_be_on_the_branch(self):
        for base, pin, why in (("HEAD~2", "HEAD~2", "not a commit of the branch after base"),
                               ("HEAD~1", "HEAD~2", "not a commit of the branch after base")):
            with self.assertRaisesRegex(cv.UsageError, why, msg=(base, pin)):
                self.prepare(base=base, pin=pin)
        sh(self.wt, "git", "switch", "-q", "-c", "side", "HEAD~1")
        self.commit("side.txt", "x\n")
        side = subprocess.run(["git", "-C", self.wt, "rev-parse", "HEAD"], capture_output=True, text=True).stdout.strip()
        sh(self.wt, "git", "switch", "-q", "main")
        with self.assertRaisesRegex(cv.UsageError, "not an ancestor of head"):
            self.prepare(pin=side)

    def test_pin_says_base_moved_in_plain_words(self):
        # main moved after the branch was cut: base and the brief commit
        # have diverged (wf_06fc09b9-684).
        sh(self.wt, "git", "switch", "-q", "-c", "later-main", "HEAD~2")
        self.commit("other.txt", "merged meanwhile\n")
        moved = subprocess.run(["git", "-C", self.wt, "rev-parse", "HEAD"], capture_output=True, text=True).stdout.strip()
        sh(self.wt, "git", "switch", "-q", "main")
        with self.assertRaisesRegex(cv.UsageError, "^base moved: %s is not an ancestor of the brief commit .*: pass the "
                                    "branch's own base \\(git merge-base origin/main <brief commit>\\) instead; or the brief commit is another branch's$" % moved[:12]):
            self.prepare(base=moved)

    def test_pin_brief_must_be_in_the_worktree(self):
        with self.assertRaisesRegex(cv.UsageError, "in the worktree"):
            self.prepare(brief=os.path.join(REPO, "docs", "briefs", "M2.3d2.md"))
        with self.assertRaisesRegex(cv.UsageError, "in the worktree"):
            self.prepare(brief=os.path.join(self.wt, "docs", "PLAN.md"))

    def test_pin_checks_the_brief_against_plan_at_the_pin(self):
        # A builder that drops the row's criteria from PLAN after the pin
        # doesn't change what the brief is checked against.
        with open(os.path.join(self.wt, "docs", "PLAN.md")) as f:
            plan = f.read()
        # M2.3d2's rows, under Done since M2.3 was done: its parent's slice
        # row and its own PR row. Without both, PLAN has no row for it.
        rows = {"| **M2.3d** sign-in |": "| **M2.3x** sign-in |", "| #129 | M2.3d2 |": "| #129 | M2.3x2 |"}
        for row, other in rows.items():
            self.assertIn(row, plan, "the test needs this row of M2.3d2 in docs/PLAN.md")
            plan = plan.replace(row, other)
        self.commit("docs/PLAN.md", plan)
        self.prepare(base="HEAD~3", pin="HEAD~2")
        # And a brief agreed against a PLAN without its row is refused.
        sh(self.wt, "git", "reset", "-q", "--hard", "HEAD~3")
        self.commit("docs/PLAN.md", plan)
        with open(os.path.join(REPO, "docs", "briefs", "M2.3d2.md")) as f:
            self.commit("docs/briefs/M2.3d2.md", f.read())
        with self.assertRaisesRegex(cv.UsageError, r"no row for M2\.3d2 in docs/PLAN\.md at --brief-commit"):
            self.prepare(base="HEAD~2", head="HEAD", pin="HEAD")

    def test_usage(self):
        r = subprocess.run([sys.executable, "-I", "-B", os.path.join(HERE, "check_validation.py")],
                           capture_output=True, text=True)
        self.assertEqual(r.returncode, 2)
        self.assertIn("prepare", r.stderr)


class RedTestPathTest(unittest.TestCase):
    def test_red_test_path(self):
        for p in ("pkg/a_test.go", "internal/ui/testdata/x.golden", "internal/x/tools/a_test.go"):
            self.assertTrue(cv.red_test_path(p), p)
        # Never in a protected path, in any case (the push gate's list).
        for p in ("pkg/a.go", "tools/handcheck/x_test.go", "Tools/x_test.go", ".Claude/chain/x_test.go",
                  "Docs/Chain/testdata/x", "protocol/x_test.go", "Vendor/a/a_test.go"):
            self.assertFalse(cv.red_test_path(p), p)


class AgentTest(unittest.TestCase):
    def test_agent_names_every_protected_path(self):
        with open(AGENT) as f:
            text = f.read()
        names = sorted(cv.push_gate.PROTECTED_FILES) + list(cv.push_gate.PROTECTED_DIRS) + ["CLAUDE.md", "CLAUDE.local.md"]
        for n in names:
            self.assertIn("`%s`" % n, text, "validator.md does not name the protected path %s" % n)

    def test_agent_is_read_only_on_sonnet(self):
        with open(AGENT) as f:
            head = f.read().split("---")[1]
        self.assertIn("\nmodel: sonnet\n", head)
        self.assertIn("\ntools: Read, Grep, Glob\n", head)


if __name__ == "__main__":
    unittest.main()
