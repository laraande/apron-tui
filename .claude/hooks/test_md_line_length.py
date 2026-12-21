"""Tests for .claude/hooks/md_line_length.py, the line-length check of added .md lines.

Run by `make check` (make hooktest). The pure cases call long_lines and
skipped_path; the repo cases build a scratch git repo with a base on
origin/main and a branch, then run the real script on it.
"""

import os
import subprocess
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)

import md_line_length as m  # noqa: E402

SCRIPT = os.path.join(HERE, "md_line_length.py")
LONG = "word " * 17 + "x"  # 86 columns of prose


def lines(*rows):
    return "".join(r + "\n" for r in rows)


def every(text):
    return set(range(1, text.count("\n") + 2))


class LongLinesTest(unittest.TestCase):
    def check(self, text, added=None):
        return m.long_lines(text, every(text) if added is None else added)

    def test_prose_over_80_is_reported(self):
        self.assertEqual(self.check(lines("short", LONG)), [(2, len(LONG))])

    def test_80_columns_is_the_limit(self):
        self.assertEqual(self.check(lines("a" * 80)), [])
        self.assertEqual(self.check(lines("a" * 81)), [(1, 81)])

    def test_only_added_lines_count(self):
        text = lines(LONG, "short", LONG)
        self.assertEqual(self.check(text, {2, 3}), [(3, len(LONG))])
        self.assertEqual(self.check(text, set()), [])

    def test_a_list_item_or_quote_counts(self):
        self.assertEqual(len(self.check(lines("- " + LONG, "  " + LONG, "> " + LONG))), 3)

    def test_table_rows_are_skipped(self):
        self.assertEqual(self.check(lines("| a | b |", "|---|---|", "| " + LONG + " | b |", "  | " + LONG)), [])

    def test_fenced_code_is_skipped(self):
        text = lines("```sh", LONG, "```", LONG)
        self.assertEqual(self.check(text), [(4, len(LONG))])

    def test_tilde_and_longer_fences(self):
        # A ``` line inside a ```` fence or a ~~~ fence does not close it.
        text = lines("````", "```", LONG, "````", "~~~", "```", LONG, "~~~", LONG)
        self.assertEqual(self.check(text), [(9, len(LONG))])

    def test_a_closing_fence_has_no_info_string(self):
        text = lines("```", "```go", LONG, "```", LONG)
        self.assertEqual(self.check(text), [(5, len(LONG))])

    def test_an_indented_fence_in_a_list(self):
        text = lines("- step:", "", "    ```sh", "    " + LONG, "    ```", LONG)
        self.assertEqual(self.check(text), [(6, len(LONG))])

    def test_an_unclosed_fence_runs_to_the_end(self):
        self.assertEqual(self.check(lines("```", LONG, LONG)), [])

    def test_a_fence_opened_before_the_added_lines(self):
        # Only line 3 is added, but line 1's fence is still open there.
        self.assertEqual(self.check(lines("```", "x", LONG, "```"), {3}), [])

    def test_headings_are_skipped(self):
        self.assertEqual(self.check(lines("# " + LONG, "### " + LONG, "   ## " + LONG)), [])

    def test_hash_without_a_space_is_not_a_heading(self):
        self.assertEqual(len(self.check(lines("#" + LONG, "#1234 " + LONG))), 2)

    def test_url_lines_are_skipped(self):
        text = lines("see https://example.com/" + "a" * 80, "and <http://example.com/x> " + LONG,
                     "[link](https://example.com) " + LONG)
        self.assertEqual(self.check(text), [])

    def test_a_relative_link_is_not_a_url(self):
        self.assertEqual(len(self.check(lines("[x](docs/DESIGN.md) " + LONG))), 1)

    def test_front_matter_is_skipped(self):
        text = lines("---", "name: x", "description: " + LONG, "---", "", LONG)
        self.assertEqual(self.check(text), [(6, len(LONG))])

    def test_a_rule_later_in_the_file_is_not_front_matter(self):
        text = lines("text", "---", LONG, "---")
        self.assertEqual(self.check(text), [(3, len(LONG))])

    def test_wide_runes_count_two_columns(self):
        self.assertEqual(self.check(lines("界" * 40)), [])
        self.assertEqual(self.check(lines("界" * 40 + "a")), [(1, 81)])

    def test_combining_marks_count_zero(self):
        self.assertEqual(self.check(lines("é" * 80)), [])

    def test_crlf_and_no_final_newline(self):
        self.assertEqual(self.check("a\r\n" + "b" * 80 + "\r\n" + "c" * 81), [(3, 81)])

    def test_lines_count_as_git_counts_them(self):
        # Only \n ends a line for git's hunk numbers: a form feed, U+2028
        # or a lone \r inside a line doesn't start a new one.
        text = lines("a\fb", "c\u2028d", "e\rf", LONG)
        self.assertEqual(self.check(text, {4}), [(4, len(LONG))])


class SkippedPathTest(unittest.TestCase):
    def test_skipped(self):
        for p in ("protocol/PROTOCOL.md", "protocol/tests/x.md", "docs/review/nits/m2-x.md",
                  "docs/review/patterns/a-b.md", "docs/review/STANDARDS.md", "docs/chain/proposals.md", "README"):
            self.assertTrue(m.skipped_path(p), p)

    def test_checked(self):
        for p in ("README.md", "docs/protocol/x.md", ".claude/skills/a/SKILL.md", "docs/review/nits.md",
                  "docs/chain/x/proposals.md", "docs/review/README.md"):
            self.assertFalse(m.skipped_path(p), p)


def clean_env():
    env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
    env["GIT_CONFIG_GLOBAL"] = os.devnull
    env["GIT_CONFIG_NOSYSTEM"] = "1"
    return env


class ScriptTest(unittest.TestCase):
    """The script on a scratch repo: added lines since the merge base with origin/main."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = self.tmp.name
        self.env = clean_env()
        self.git("init", "-q", "-b", "main")
        self.write({"old.md": lines("intro", LONG, "end"), "move.md": lines(*["line %d" % i for i in range(20)] + [LONG]),
                    "protocol/P.md": "p\n", "code.go": "package x\n"})
        self.commit("base")
        self.git("update-ref", "refs/remotes/origin/main", "HEAD")
        self.git("switch", "-q", "-c", "work")

    def git(self, *args):
        return subprocess.run(
            ["git", "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", *args],
            cwd=self.root, env=self.env, check=True, capture_output=True, text=True,
        ).stdout

    def write(self, files):
        for path, body in files.items():
            full = os.path.join(self.root, path)
            os.makedirs(os.path.dirname(full), exist_ok=True)
            with open(full, "w") as f:
                f.write(body)

    def commit(self, msg):
        self.git("add", "-A")
        self.git("commit", "-q", "--allow-empty", "-m", msg)

    def run_(self, *args):
        return subprocess.run([sys.executable, "-I", "-B", SCRIPT, *args], cwd=self.root, env=self.env,
                              capture_output=True, text=True)

    def assertReports(self, want):
        r = self.run_("origin/main")
        self.assertEqual(r.returncode, 1 if want else 0, r.stdout + r.stderr)
        self.assertEqual(r.stdout.splitlines(), want)
        return r

    def test_no_change_passes(self):
        self.assertReports([])

    def test_an_added_long_line_fails(self):
        self.write({"old.md": lines("intro", LONG, "end", "more " + LONG)})
        self.commit("add")
        r = self.assertReports(["old.md:4: %d columns" % (len(LONG) + 5)])
        self.assertIn("80", r.stderr)

    def test_an_unchanged_long_line_passes(self):
        self.write({"old.md": lines("intro changed", LONG, "end")})
        self.commit("edit")
        self.assertReports([])

    def test_a_new_file_counts_every_line(self):
        self.write({"docs/new.md": lines("# " + LONG, LONG)})
        self.commit("new")
        self.assertReports(["docs/new.md:2: %d columns" % len(LONG)])

    def test_a_path_with_a_space(self):
        self.write({"my docs/a b.md": lines(LONG)})
        self.commit("new")
        self.assertReports(["my docs/a b.md:1: %d columns" % len(LONG)])

    def test_skipped_paths_and_other_files(self):
        self.write({"protocol/P.md": lines(LONG), "docs/review/nits/x.md": lines(LONG), "notes.txt": lines(LONG),
                    "code.go": "// " + LONG + "\n"})
        self.commit("skipped")
        self.assertReports([])

    def test_a_history_entry_without_a_link_passes(self):
        # An entry written before its PR has a number has no URL yet.
        kinds = ("New feature", "Changed", "Removed", "Improved", "Fixed")
        self.write({"HISTORY.md": lines(*("- **%s:** %s" % (k, LONG) for k in kinds))})
        self.commit("entries")
        self.assertReports([])

    def test_other_history_lines_count(self):
        # Only entry lines are exempt: not prose, a plain or nested item,
        # or a bold item that names none of the five kinds.
        rows = [LONG, "- " + LONG, "  - **Fixed:** " + LONG, "- **bold** " + LONG, "- **Note:** " + LONG]
        self.write({"HISTORY.md": lines(*rows)})
        self.commit("prose")
        self.assertReports(["HISTORY.md:%d: %d columns" % (i, len(r)) for i, r in enumerate(rows, 1)])

    def test_an_entry_line_in_another_file_counts(self):
        row = "- **Fixed:** " + LONG
        self.write({"NOTES.md": lines(row), "docs/HISTORY.md": lines(row)})
        self.commit("not the history")
        self.assertReports(["NOTES.md:1: %d columns" % len(row), "docs/HISTORY.md:1: %d columns" % len(row)])

    def test_a_renamed_file_counts_only_its_edits(self):
        self.git("mv", "move.md", "moved.md")
        with open(os.path.join(self.root, "moved.md"), "a") as f:
            f.write(LONG + " new\n")
        self.commit("move")
        self.assertReports(["moved.md:22: %d columns" % (len(LONG) + 4)])

    def test_deleted_and_mode_only_changes_pass(self):
        self.git("rm", "-q", "old.md")
        os.chmod(os.path.join(self.root, "move.md"), 0o755)
        self.commit("drop")
        self.assertReports([])

    def test_uncommitted_edits_count(self):
        self.write({"old.md": lines("intro", LONG, "end", LONG)})
        self.assertReports(["old.md:4: %d columns" % len(LONG)])

    def test_only_the_branchs_own_changes_count(self):
        # main moves on with a long line after the branch point.
        self.git("switch", "-q", "main")
        self.write({"main.md": lines(LONG)})
        self.commit("main")
        self.git("update-ref", "refs/remotes/origin/main", "HEAD")
        self.git("switch", "-q", "work")
        self.assertReports([])

    def test_a_path_git_would_read_as_a_pattern(self):
        # As a pattern, [ab].md would also match a.md, whose added line 2
        # would count as [ab].md's unchanged long line 2; :x.md would be magic.
        self.write({"a.md": lines("short"), "[ab].md": lines("short", LONG), ":x.md": lines("short")})
        self.commit("base files")
        self.git("update-ref", "refs/remotes/origin/main", "HEAD")
        self.write({"a.md": lines("short", "more"), "[ab].md": lines("short", LONG, "more"),
                    ":x.md": lines("short", LONG)})
        self.commit("edit")
        self.assertReports([":x.md:2: %d columns" % len(LONG)])

    def test_a_binary_md_change_passes(self):
        with open(os.path.join(self.root, "bin.md"), "wb") as f:
            f.write(b"\0" + LONG.encode() + b"\n")
        self.commit("binary")
        self.assertReports([])

    def test_a_missing_base_exits_2(self):
        r = self.run_("origin/nope")
        self.assertEqual(r.returncode, 2, r.stderr)
        self.assertIn("git merge-base origin/nope failed", r.stderr)

    def test_usage_exits_2(self):
        self.assertEqual(self.run_().returncode, 2)
        self.assertEqual(self.run_("a", "b").returncode, 2)


if __name__ == "__main__":
    unittest.main()
