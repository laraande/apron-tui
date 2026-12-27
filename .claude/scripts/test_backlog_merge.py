"""docs/BACKLOG.md merges by entry (backlog_merge.py, .gitattributes
merge=backlog). The union driver it replaces kept both sides' lines:
a rebase brought back an entry main had removed (#232), and a merge of
main left a removed entry's heading with no body (#244). Each shape is
pinned here, through real git rebases and merges."""

import os
import shlex
import subprocess
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.abspath(os.path.join(HERE, "..", ".."))
SCRIPT = os.path.join(HERE, "backlog_merge.py")
sys.path.insert(0, HERE)
import backlog_merge  # noqa: E402


def env():
    # Without GIT_* (a rebase --exec exports GIT_DIR) and without the
    # user's config (signing, hooks), so the test repo stands alone.
    e = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
    e.update(GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM="1",
             GIT_AUTHOR_NAME="t", GIT_AUTHOR_EMAIL="t@example.invalid",
             GIT_COMMITTER_NAME="t", GIT_COMMITTER_EMAIL="t@example.invalid")
    return e


def run(cwd, *args):
    return subprocess.run(list(args), cwd=cwd, env=env(), capture_output=True, text=True)


def git(cwd, *args):
    r = run(cwd, "git", *args)
    if r.returncode != 0:
        raise AssertionError("git %s: %s%s" % (" ".join(args), r.stdout, r.stderr))
    return r.stdout


def entry(title, body=None):
    return "### %s\n\n- **Kind:** chore\n- **Done when:** %s\n\n" % (title, body or title.lower())


def doc(any_time, bugs=""):
    """A small BACKLOG: entries under "Any time", then a Bugs section."""
    text = "# Backlog\n\nIntro.\n\n## Any time\n\nSection intro.\n\n" + "".join(any_time) + "## Bugs\n\n" + "".join(bugs)
    return text.rstrip("\n") + "\n"


A, B, C = entry("A"), entry("B"), entry("C")
BASE = doc([A, B])


class Repo:
    """A repository with main at `base` and a branch `br`; the driver set
    up as `make merge-drivers` does, unless driver=False."""

    def __init__(self, d, base, driver=True):
        self.d = d
        git(d, "init", "-q", "-b", "main")
        os.makedirs(os.path.join(d, "docs"))
        os.makedirs(os.path.join(d, ".claude", "scripts"))
        with open(os.path.join(REPO, ".gitattributes"), encoding="utf-8") as f:
            self.write(".gitattributes", f.read())
        with open(SCRIPT, encoding="utf-8") as f:
            self.write(".claude/scripts/backlog_merge.py", f.read())
        if driver:
            r = run(d, sys.executable, "-I", "-B", ".claude/scripts/backlog_merge.py", "install")
            if r.returncode != 0:
                raise AssertionError(r.stdout + r.stderr)
        self.write("docs/BACKLOG.md", base)
        git(d, "add", ".")
        git(d, "commit", "-q", "-m", "base")
        git(d, "branch", "br")

    def write(self, path, text):
        with open(os.path.join(self.d, path), "w", encoding="utf-8") as f:
            f.write(text)

    def read(self):
        with open(os.path.join(self.d, "docs", "BACKLOG.md"), encoding="utf-8") as f:
            return f.read()

    def commit(self, branch, text):
        git(self.d, "switch", "-q", branch)
        self.write("docs/BACKLOG.md", text)
        git(self.d, "commit", "-q", "-am", branch)

    def rebase(self):
        """Rebase br onto main; returns git's result."""
        git(self.d, "switch", "-q", "br")
        return run(self.d, "git", "rebase", "main")

    def merge(self):
        """Merge main into br; returns git's result."""
        git(self.d, "switch", "-q", "br")
        return run(self.d, "git", "merge", "--no-edit", "main")


def both_ways(test):
    """Run test(repo, result) after a rebase and, in a fresh repo, after
    a merge of main: both must come out the same."""
    def wrapped(self):
        for how in ("rebase", "merge"):
            with self.subTest(how=how), tempfile.TemporaryDirectory() as d:
                test(self, d, how)
    return wrapped


class RepoSetupTest(unittest.TestCase):
    def test_repo_sets_backlog_driver(self):
        out = git(REPO, "check-attr", "merge", "--", "docs/BACKLOG.md")
        self.assertEqual(out.strip(), "docs/BACKLOG.md: merge: backlog")

    def test_makefile_worktree_sets_up_driver(self):
        with open(os.path.join(REPO, "Makefile"), encoding="utf-8") as f:
            text = f.read()
        self.assertIn("\nmerge-drivers:\n\tpython3 -I -B .claude/scripts/backlog_merge.py install\n", text)
        # After the usage check, so a bad call writes no config.
        self.assertIn("\nworktree:\n\t$(if $(WT_BRANCH),,$(error usage: make worktree BRANCH=<type>/<slug> [DIR=<dir>]))\n"
                      "\tpython3 -I -B .claude/scripts/backlog_merge.py install\n", text)

    def test_install_sets_driver_config(self):
        with tempfile.TemporaryDirectory() as d:
            Repo(d, BASE)
            # The main checkout's copy, by absolute path, quoted for the
            # shell git runs it with.
            script = os.path.join(os.path.realpath(d), ".claude", "scripts", "backlog_merge.py")
            self.assertEqual(git(d, "config", "merge.backlog.driver").strip(),
                             'f=%s; if [ -f "$f" ]; then python3 -I -B "$f" driver %%O %%A %%B %%L %%S %%X %%Y; '
                             'else git merge-file --marker-size %%L -L %%X -L %%S -L %%Y -- %%A %%O %%B; fi'
                             % shlex.quote(script))
            # A second install changes nothing and does not fail.
            r = run(d, sys.executable, "-I", "-B", ".claude/scripts/backlog_merge.py", "install")
            self.assertEqual(r.returncode, 0, r.stderr)


class DriverTest(unittest.TestCase):
    def test_main_checkout_without_the_script_conflicts_with_markers(self):
        # The driver set up while the main checkout has no copy of the
        # script (before it reached main, or on an old branch): git's own
        # line merge, which stops with markers, never a conflict that
        # silently keeps one side.
        with tempfile.TemporaryDirectory() as d:
            r = Repo(d, BASE)
            r.commit("br", doc([A, B, entry("Branch")]))
            r.commit("main", doc([A, B, entry("Main")]))
            git(d, "rm", "-q", ".claude/scripts/backlog_merge.py")
            git(d, "commit", "-q", "-m", "no script")
            wt = os.path.join(d, "wt")
            git(d, "worktree", "add", "-q", wt, "br")
            res = run(wt, "git", "rebase", "main")
            self.assertNotEqual(res.returncode, 0, res.stdout)
            with open(os.path.join(wt, "docs", "BACKLOG.md"), encoding="utf-8") as f:
                text = f.read()
            self.assertIn("<<<<<<<", text)
            self.assertIn("### Main", text)
            self.assertIn("### Branch", text)

    def test_range_cherry_pick_orders_as_a_rebase(self):
        # rebase.py replays the review mark with a range cherry-pick onto
        # the rebased base: git's "ours" is main's side there, as at a
        # rebase, so the branch's entry must come last there too.
        with tempfile.TemporaryDirectory() as d:
            r = Repo(d, BASE)
            r.commit("br", doc([A, B, entry("Branch")]))
            r.commit("main", doc([A, B, entry("Main")]))
            git(d, "switch", "-q", "--detach", "main")
            res = run(d, "git", "cherry-pick", "main..br")
            self.assertEqual(res.returncode, 0, res.stdout + res.stderr)
            self.assertEqual(r.read(), doc([A, B, entry("Main"), entry("Branch")]))

    def test_rebase_in_a_worktree_runs_the_main_checkouts_driver(self):
        # A branch that changes its own copy of the driver: a rebase of it
        # in a linked worktree (a path with a space) must not run that
        # copy, only the main checkout's.
        with tempfile.TemporaryDirectory() as d:
            r = Repo(d, BASE)
            git(d, "switch", "-q", "br")
            mark = os.path.join(d, "ran")
            r.write(".claude/scripts/backlog_merge.py",
                    "import sys\nopen(%r, 'w').close()\nsys.exit(1)\n" % mark)
            git(d, "commit", "-q", "-am", "branch driver")
            r.commit("br", doc([A, B, entry("Branch")]))
            r.commit("main", doc([A, B, entry("Main")]))
            wt = os.path.join(d, "a worktree")
            git(d, "worktree", "add", "-q", wt, "br")
            res = run(wt, "git", "rebase", "main")
            self.assertEqual(res.returncode, 0, res.stdout + res.stderr)
            self.assertFalse(os.path.exists(mark), "the branch's driver ran")
            with open(os.path.join(wt, "docs", "BACKLOG.md"), encoding="utf-8") as f:
                self.assertEqual(f.read(), doc([A, B, entry("Main"), entry("Branch")]))

    @both_ways
    def test_two_appends_merge_whole(self, d, how):
        r = Repo(d, BASE)
        r.commit("br", doc([A, B, entry("Branch")]))
        r.commit("main", doc([A, B, entry("Main")]))
        res = getattr(r, how)()
        self.assertEqual(res.returncode, 0, res.stdout + res.stderr)
        # Both whole, the blank line between them kept, the branch's last.
        self.assertEqual(r.read(), doc([A, B, entry("Main"), entry("Branch")]))

    @both_ways
    def test_244_removed_entry_replaced_on_main(self, d, how):
        # main removes the last Bug and puts another in its place; the
        # branch appends its own Bug there. The union kept X's heading.
        x, y, z = entry("X"), entry("Y"), entry("Z")
        r = Repo(d, doc([A], [B, x]))
        r.commit("br", doc([A], [B, x, z]))
        r.commit("main", doc([A], [B, y]))
        res = getattr(r, how)()
        self.assertEqual(res.returncode, 0, res.stdout + res.stderr)
        self.assertEqual(r.read(), doc([A], [B, y, z]))

    @both_ways
    def test_232_removals_on_both_sides_stay_removed(self, d, how):
        # Each side removes a neighbouring entry; the union brought both back.
        r = Repo(d, doc([A, B, C]))
        r.commit("br", doc([A, C, entry("Branch")]))
        r.commit("main", doc([A, B]))
        res = getattr(r, how)()
        self.assertEqual(res.returncode, 0, res.stdout + res.stderr)
        self.assertEqual(r.read(), doc([A, entry("Branch")]))

    @both_ways
    def test_669_entry_renamed_on_main_keeps_its_place(self, d, how):
        # main renames an entry in place; the branch appends its own. The
        # renamed one went to the end of the section.
        r = Repo(d, doc([A, B, C]))
        r.commit("br", doc([A, B, C, entry("Branch")]))
        r.commit("main", doc([A, entry("B, renamed"), C]))
        res = getattr(r, how)()
        self.assertEqual(res.returncode, 0, res.stdout + res.stderr)
        self.assertEqual(r.read(), doc([A, entry("B, renamed"), C, entry("Branch")]))

    @both_ways
    def test_entry_renamed_on_the_branch_keeps_its_place(self, d, how):
        # The other side of it, for the last entry of the section too:
        # main's new entry goes after the renamed one.
        r = Repo(d, doc([A, B, C]))
        r.commit("br", doc([entry("A, renamed"), B, entry("C, renamed")]))
        r.commit("main", doc([A, B, C, entry("Main")]))
        res = getattr(r, how)()
        self.assertEqual(res.returncode, 0, res.stdout + res.stderr)
        self.assertEqual(r.read(), doc([entry("A, renamed"), B, entry("C, renamed"), entry("Main")]))

    @both_ways
    def test_edit_on_main_survives_an_append(self, d, how):
        r = Repo(d, BASE)
        r.commit("br", doc([A, B, entry("Branch")]))
        r.commit("main", doc([A, entry("B", "edited on main")]))
        res = getattr(r, how)()
        self.assertEqual(res.returncode, 0, res.stdout + res.stderr)
        self.assertEqual(r.read(), doc([A, entry("B", "edited on main"), entry("Branch")]))

    @both_ways
    def test_both_edit_one_entry_conflicts(self, d, how):
        r = Repo(d, BASE)
        r.commit("br", doc([A, entry("B", "branch")]))
        r.commit("main", doc([A, entry("B", "main")]))
        res = getattr(r, how)()
        self.assertNotEqual(res.returncode, 0, res.stdout)
        # git's own labels, not "ours" and "theirs" (at a rebase, ours is main).
        self.assertIn("<<<<<<< HEAD\n", r.read())
        self.assertNotIn(">>>>>>> theirs\n", r.read())

    @both_ways
    def test_no_driver_set_up_conflicts(self, d, how):
        # .gitattributes names a driver this clone has not set up: git
        # falls back to its own merge, which stops on the two appends.
        r = Repo(d, BASE, driver=False)
        r.commit("br", doc([A, B, entry("Branch")]))
        r.commit("main", doc([A, B, entry("Main")]))
        res = getattr(r, how)()
        self.assertNotEqual(res.returncode, 0, res.stdout)
        self.assertIn("<<<<<<<", r.read())


class MergeTest(unittest.TestCase):
    """backlog_merge.merge(base, ours, theirs, ours_last) directly."""

    def test_clean_three_way(self):
        got = backlog_merge.merge(BASE, doc([A, B, entry("O")]), doc([entry("A", "t"), B]), ours_last=True)
        self.assertEqual(got, doc([entry("A", "t"), B, entry("O")]))

    def test_ours_last_false_puts_theirs_last(self):
        got = backlog_merge.merge(BASE, doc([A, B, entry("O")]), doc([A, B, entry("T")]), ours_last=False)
        self.assertEqual(got, doc([A, B, entry("O"), entry("T")]))

    def test_same_change_on_both_sides(self):
        same = doc([A, entry("B", "same"), C])
        self.assertEqual(backlog_merge.merge(BASE, same, same, ours_last=True), same)

    def test_new_entry_goes_to_its_own_section(self):
        got = backlog_merge.merge(BASE, doc([A, B], [entry("Bug")]), doc([A, B, C]), ours_last=True)
        self.assertEqual(got, doc([A, B, C], [entry("Bug")]))

    def test_same_rename_on_both_sides(self):
        got = backlog_merge.merge(doc([A, B, C]), doc([A, entry("B2"), C, entry("O")]),
                                  doc([A, entry("B2"), C, entry("T")]), ours_last=True)
        self.assertEqual(got, doc([A, entry("B2"), C, entry("T"), entry("O")]))

    def test_one_removed_and_two_added_is_no_rename(self):
        got = backlog_merge.merge(doc([A, B, C]), doc([A, B, C, entry("O")]),
                                  doc([A, entry("X"), entry("Y"), C]), ours_last=True)
        self.assertEqual(got, doc([A, C, entry("X"), entry("Y"), entry("O")]))

    def test_removed_and_added_at_two_places_is_no_rename(self):
        got = backlog_merge.merge(doc([A, B, C]), doc([A, B, C, entry("O")]),
                                  doc([A, C, entry("X")]), ours_last=True)
        self.assertEqual(got, doc([A, C, entry("X"), entry("O")]))

    def test_new_section(self):
        extra = doc([A, B]) + "\n## After M5\n\n" + entry("Later").rstrip("\n") + "\n"
        got = backlog_merge.merge(BASE, extra, doc([A, B, C]), ours_last=True)
        self.assertEqual(got, doc([A, B, C]) + "\n## After M5\n\n" + entry("Later").rstrip("\n") + "\n")

    def test_section_intro_edit(self):
        theirs = BASE.replace("Section intro.", "Section intro, edited.")
        got = backlog_merge.merge(BASE, doc([A, B, C]), theirs, ours_last=True)
        self.assertEqual(got, doc([A, B, C]).replace("Section intro.", "Section intro, edited."))

    def test_fenced_heading_is_body(self):
        fenced = "### F\n\n- **Kind:** chore\n\n```text\n### not an entry\n```\n\n"
        got = backlog_merge.merge(doc([A, fenced]), doc([A, fenced, entry("O")]), doc([entry("A", "t"), fenced]), ours_last=True)
        self.assertEqual(got, doc([entry("A", "t"), fenced, entry("O")]))

    def test_blank_line_kept_before_every_heading(self):
        # The shape of #244's merge of main: an earlier union merge had
        # left A with no blank line before B on base and on the branch;
        # main put it back and removed B. Blocks compare without their
        # trailing blank lines, so main's fix is no change, and removing
        # B must not leave A against C.
        tight = A.rstrip("\n") + "\n"
        got = backlog_merge.merge(doc([tight, B, C]), doc([tight, B, C, entry("O")]), doc([A, C]), ours_last=True)
        self.assertEqual(got, doc([A, C, entry("O")]))

    def test_conflicts(self):
        for name, ours, theirs in [
            ("both edit", doc([entry("A", "o"), B]), doc([entry("A", "t"), B])),
            ("edit and remove", doc([entry("A", "o"), B]), doc([B])),
            ("remove and edit", doc([B]), doc([entry("A", "t"), B])),
            ("edit and rename", doc([entry("A", "o"), B]), doc([entry("A2"), B])),
            ("rename and edit", doc([entry("A2"), B]), doc([entry("A", "t"), B])),
            # Taken as a new entry, the renamed one would come back.
            ("rename and remove", doc([entry("A2"), B]), doc([B])),
            ("remove and rename", doc([B]), doc([entry("A2"), B])),
            ("two renames of one entry", doc([entry("A2"), B]), doc([entry("A3"), B])),
            ("both add one title", doc([A, B, entry("N", "o")]), doc([A, B, entry("N", "t")])),
            ("reorder", doc([B, A]), doc([A, B, C])),
            ("duplicate title", doc([A, B, A]), BASE),
            ("entry into a removed section", doc([A, B], [entry("Bug")]),
             "# Backlog\n\nIntro.\n\n## Any time\n\nSection intro.\n\n" + (A + B).rstrip("\n") + "\n"),
        ]:
            with self.subTest(name):
                self.assertIsNone(backlog_merge.merge(BASE, ours, theirs, ours_last=True))


class CheckTest(unittest.TestCase):
    """`backlog_merge.py check [<merge commit>]`: after a merge of main,
    the branch's BACKLOG changes against main are its own, no more."""

    def merged(self, d, resolved=None):
        """br appends Z, main removes B and appends Y; main merged into
        br, then the file set to `resolved` (a hand resolution) if given."""
        r = Repo(d, doc([A, B]))
        r.commit("br", doc([A, B, entry("Z")]))
        r.commit("main", doc([A, entry("Y")]))
        res = r.merge()
        self.assertEqual(res.returncode, 0, res.stdout + res.stderr)
        if resolved is not None:
            r.write("docs/BACKLOG.md", resolved)
            git(d, "commit", "-q", "--amend", "-a", "--no-edit")
        return r

    def check(self, d, *args):
        return run(d, sys.executable, "-I", "-B", SCRIPT, "check", *args)

    def test_good_merge_passes(self):
        with tempfile.TemporaryDirectory() as d:
            self.merged(d)
            res = self.check(d)
            self.assertEqual(res.returncode, 0, res.stdout + res.stderr)

    def test_removed_entry_back_fails(self):
        with tempfile.TemporaryDirectory() as d:
            self.merged(d, doc([A, B, entry("Y"), entry("Z")]))
            res = self.check(d, "HEAD")
            self.assertEqual(res.returncode, 1)
            self.assertIn('"B"', res.stdout)

    def test_heading_without_body_fails(self):
        with tempfile.TemporaryDirectory() as d:
            self.merged(d, doc([A, "### B\n", entry("Y"), entry("Z")]))
            res = self.check(d)
            self.assertEqual(res.returncode, 1)
            self.assertIn('"B"', res.stdout)

    def test_lost_branch_entry_fails(self):
        with tempfile.TemporaryDirectory() as d:
            self.merged(d, doc([A, entry("Y")]))
            res = self.check(d)
            self.assertEqual(res.returncode, 1)
            self.assertIn('"Z"', res.stdout)

    def test_both_sides_edit_one_entry_asks_for_a_read(self):
        # Edits on separate lines of one entry: git merges them with no
        # conflict, both kept. That is no lost change: check says to
        # read the entry, not that the branch's change is gone.
        long_a = "### A\n\n- **Kind:** chore\n- one\n- two\n- three\n- **Done when:** a\n\n"
        with tempfile.TemporaryDirectory() as d:
            r = Repo(d, doc([long_a, B]))
            r.commit("br", doc([long_a.replace("chore", "bug"), B]))
            r.commit("main", doc([long_a.replace("Done when:** a", "Done when:** a, edited"), B]))
            res = r.merge()
            self.assertEqual(res.returncode, 0, res.stdout + res.stderr)
            self.assertIn("bug", r.read())
            self.assertIn("a, edited", r.read())
            res = self.check(d)
            self.assertEqual(res.returncode, 1)
            self.assertIn('"A": the branch and main both changed it', res.stdout)
            self.assertNotIn("has not kept", res.stdout)

    def order(self, base, branch, main, resolved):
        """check's result for a merge of main resolved by hand."""
        with tempfile.TemporaryDirectory() as d:
            r = Repo(d, base)
            r.commit("br", branch)
            r.commit("main", main)
            r.merge()
            r.write("docs/BACKLOG.md", resolved)
            git(d, "add", ".")
            # A conflict leaves the merge uncommitted.
            git(d, "commit", "-q", *(["--no-edit"] if os.path.exists(os.path.join(d, ".git", "MERGE_HEAD"))
                                     else ["--amend", "--no-edit"]))
            return self.check(d)

    def test_669_order_not_mains_fails(self):
        b2 = entry("B, renamed")
        res = self.order(doc([A, B, C]), doc([A, B, C, entry("Z")]), doc([A, b2, C, entry("D")]),
                         doc([A, C, entry("D"), b2, entry("Z")]))
        self.assertEqual(res.returncode, 1, res.stdout + res.stderr)
        self.assertEqual(res.stdout, 'docs/BACKLOG.md: "B, renamed": not in main\'s place, which is after "A"\n')

    def test_entry_renamed_on_one_side_and_edited_on_the_other_asks_for_a_read(self):
        # git merge-file keeps both changes: the lines must not ask to
        # undo one of them.
        b2, edited = entry("B2"), entry("B", "edited")
        for name, branch, main in [("branch renames", b2, edited), ("main renames", edited, b2)]:
            with self.subTest(name):
                res = self.order(doc([A, B, C]), doc([A, branch, C]), doc([A, main, C]),
                                 doc([A, entry("B2", "edited"), C]))
                self.assertEqual(res.returncode, 1, res.stdout + res.stderr)
                self.assertIn('"B2": the branch and main both changed it; read the merged entry', res.stdout)
                self.assertNotIn("did not change it", res.stdout)
                self.assertNotIn("has not kept", res.stdout)

    def test_order_the_branch_changed_passes(self):
        # The branch moved C to the front itself, and main added D.
        d = entry("D")
        res = self.order(doc([A, B, C]), doc([C, A, B]), doc([A, B, C, d]), doc([C, A, B, d]))
        self.assertEqual((res.returncode, res.stdout), (0, ""), res.stderr)

    def test_entry_both_sides_added_passes_in_either_order(self):
        # The branch's own new entry has no place of main's to keep.
        n, m = entry("N"), entry("M")
        res = self.order(BASE, doc([A, B, n]), doc([A, B, n, m]), doc([A, B, m, n]))
        self.assertEqual((res.returncode, res.stdout), (0, ""), res.stderr)

    def test_not_a_merge_is_a_usage_error(self):
        with tempfile.TemporaryDirectory() as d:
            Repo(d, BASE)
            res = self.check(d)
            self.assertEqual(res.returncode, 2)
            self.assertIn("not a merge", res.stderr)


if __name__ == "__main__":
    unittest.main()
