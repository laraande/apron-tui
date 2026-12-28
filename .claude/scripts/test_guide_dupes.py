"""Tests for guide_dupes.py. Run by `make hooktest`."""

import contextlib
import io
import os
import sys
import tempfile
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import guide_dupes  # noqa: E402

RULE = "A product PR gets a code review and a security review against the Security rules."
REWORD = "Every product PR gets one code review and one security review against the Security rules."
OTHER = "The hand-check runner opens its window in rex and closes it with make handcheck-close."


class Units(unittest.TestCase):
    def test_paragraph_lines_join_and_split_on_sentence_end(self):
        text = "First line of a\nsentence goes on. Second one!\n\nThird?"
        got = guide_dupes.units(text)
        self.assertEqual(
            got,
            [(1, "First line of a sentence goes on."), (2, "Second one!"), (4, "Third?")],
        )

    def test_each_sentence_gets_the_line_it_starts_on(self):
        text = "One sentence here. Two\nstarts on line one. Three\n\nx.\nFour starts here.\n"
        got = guide_dupes.units(text)
        self.assertEqual([n for n, _ in got], [1, 1, 2, 4, 5])

    def test_wrapped_line_starting_with_hash_number_is_prose(self):
        text = "A rule from\n#400 goes on.\n## Heading\n"
        self.assertEqual(guide_dupes.units(text), [(1, "A rule from #400 goes on.")])

    def test_front_matter_and_html_comments_are_skipped(self):
        text = "---\nname: x\ndescription: a long one.\n---\n<!-- a\nhidden. -->\nprose.\n"
        self.assertEqual(guide_dupes.units(text), [(7, "prose.")])

    def test_list_items_and_table_cells_are_their_own_units(self):
        text = "- one item\n  wraps here\n- two\n\n| a cell | b cell |\n"
        got = [s for _, s in guide_dupes.units(text)]
        self.assertEqual(got, ["one item wraps here", "two", "a cell", "b cell"])

    def test_fenced_code_and_headings_are_skipped(self):
        text = "# Title\n\n```sh\nmake check. go test.\n```\nprose.\n"
        self.assertEqual(guide_dupes.units(text), [(6, "prose.")])

    def test_js_reads_string_and_template_literals(self):
        text = (
            "// don't read comments.\n"
            "const a = 'Run `go test` first. It\\'s a rule.\\nNext line.' + X\n"
            'const b = "Double quoted one."\n'
            "const c = `line one.\nline two.`;\n"
        )
        self.assertEqual(
            guide_dupes.units(text, js=True),
            [
                (2, "Run `go test` first."),
                (2, "It's a rule."),
                (2, "Next line."),
                (3, "Double quoted one."),
                (4, "line one."),
                (5, "line two."),
            ],
        )

    def test_js_reads_the_real_workflow_prompts(self):
        root = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
        with open(os.path.join(root, ".claude/workflows/brief-to-pr.js"), encoding="utf-8") as f:
            got = [s for _, s in guide_dupes.units(f.read(), js=True)]
        self.assertTrue(any("Triage by kind and impact" in s for s in got))


class Words(unittest.TestCase):
    def test_markdown_marks_stopwords_and_plurals_dropped(self):
        self.assertEqual(
            guide_dupes.words("The **reviews** of `pr-ready` and its class"),
            frozenset({"review", "pr-ready", "class"}),
        )


class Groups(unittest.TestCase):
    def test_copy_and_reword_across_files_group(self):
        gs = guide_dupes.groups({"a.md": RULE, "b.md": RULE, "c.md": REWORD, "d.md": OTHER})
        self.assertEqual(len(gs), 1)
        self.assertEqual([p for p, _, _ in gs[0]], ["a.md", "b.md", "c.md"])

    def test_same_file_repeat_not_reported(self):
        self.assertEqual(guide_dupes.groups({"a.md": RULE + "\n\n" + RULE}), [])

    def test_short_sentences_left_out(self):
        self.assertEqual(guide_dupes.groups({"a.md": "Run make check.", "b.md": "Run make check."}), [])

    def test_threshold_one_takes_only_same_words(self):
        gs = guide_dupes.groups({"a.md": RULE, "b.md": RULE, "c.md": REWORD}, threshold=1.0)
        self.assertEqual([p for p, _, _ in gs[0]], ["a.md", "b.md"])

    def test_widest_group_first(self):
        docs = {"a.md": RULE + "\n\n" + OTHER, "b.md": OTHER, "c.md": RULE, "d.md": RULE}
        gs = guide_dupes.groups(docs)
        self.assertEqual([p for p, _, _ in gs[0]], ["a.md", "c.md", "d.md"])


class Main(unittest.TestCase):
    def run_main(self, argv):
        out, err = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            code = guide_dupes.main(argv)
        return code, out.getvalue(), err.getvalue()

    def test_reads_guides_under_root_and_cleans_output(self):
        with tempfile.TemporaryDirectory() as d:
            os.makedirs(os.path.join(d, ".claude/skills/x"))
            with open(os.path.join(d, "CLAUDE.md"), "w") as f:
                f.write(RULE.replace("Security rules", "Security\x1b[31m rules"))
            with open(os.path.join(d, ".claude/skills/x/SKILL.md"), "w") as f:
                f.write(RULE)
            os.makedirs(os.path.join(d, "docs"))
            os.makedirs(os.path.join(d, "docs/backlog/bugs"))
            for rec in ("NOTES.md", "docs/PLAN.md", "docs/backlog/bugs/a.md"):
                with open(os.path.join(d, rec), "w") as f:
                    f.write(RULE)  # a record, not a guide
            with open(os.path.join(d, "README.md"), "w") as f:
                f.write(REWORD)
            code, out, _ = self.run_main(["--root", d])
        self.assertEqual(code, 0)
        self.assertIn(".claude/skills/x/SKILL.md:1:", out)
        self.assertIn("CLAUDE.md:1:", out)
        self.assertIn("README.md:1:", out)
        for rec in ("NOTES.md", "PLAN.md", "a.md"):
            self.assertNotIn(rec, out)
        self.assertNotIn("\x1b", out)
        self.assertIn("1 groups in 3 files", out)

    def test_unreadable_file_exits_2(self):
        with tempfile.TemporaryDirectory() as d:
            code, _, err = self.run_main(["--root", d, "missing.md"])
        self.assertEqual(code, 2)
        self.assertIn("cannot read missing.md", err)

    def test_bad_threshold_refused(self):
        with self.assertRaises(SystemExit):
            with contextlib.redirect_stderr(io.StringIO()):
                guide_dupes.main(["--threshold", "0"])

    def test_root_with_no_guides_exits_2(self):
        with tempfile.TemporaryDirectory() as d:
            code, _, err = self.run_main(["--root", d])
        self.assertEqual(code, 2)
        self.assertIn("no guides under", err)

    def test_root_with_glob_characters_is_read(self):
        with tempfile.TemporaryDirectory() as t:
            d = os.path.join(t, "a[1]")
            os.makedirs(d)
            for name in ("CLAUDE.md", "README.md"):
                with open(os.path.join(d, name), "w") as f:
                    f.write(RULE)
            code, out, _ = self.run_main(["--root", d])
        self.assertEqual(code, 0)
        self.assertIn("1 groups in 2 files", out)

    def test_negative_limit_refused(self):
        with self.assertRaises(SystemExit):
            with contextlib.redirect_stderr(io.StringIO()):
                guide_dupes.main(["--limit", "-1"])


if __name__ == "__main__":
    unittest.main()
