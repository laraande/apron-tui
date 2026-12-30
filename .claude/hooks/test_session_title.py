"""Tests for .claude/hooks/session_title.py, which copies the rex tab's name to the Claude Code session.

Run by `make check` (make hooktest). The pure cases call title_output,
valid_label and name_from_prompt; the script cases run the real hook
with a fake `rex` (and `gh`) first on PATH.
"""

import io
import json
import os
import stat
import subprocess
import sys
import tempfile
import unittest
import unittest.mock

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)

import session_title as m  # noqa: E402

SCRIPT = os.path.join(HERE, "session_title.py")


def prompt(title=None, event="UserPromptSubmit"):
    d = {"hook_event_name": event, "session_id": "s", "prompt": "hi"}
    if title is not None:
        d["session_title"] = title
    return d


class ValidLabelTest(unittest.TestCase):
    def test_each_kind_is_taken(self):
        for label in ("slice-m31d4-joined", "fix-missing-after-position",
                      "tools-session-names", "docs-backlog-divider", "tools-session-names-pr412"):
            self.assertTrue(m.valid_label(label), label)

    def test_rex_generated_and_user_names_are_not(self):
        for label in ("Window aa9e87a1", "hc-pr407", "eager-prairie", "Tools-x", "tools", "tools-", "tools--x", "tools-x-",
                      "slice-m3.1d4", "fix-a b", "fix-x\x1b[2J", "", None, 7):
            self.assertFalse(m.valid_label(label), repr(label))

    def test_idle_names_are_taken(self):
        for label in ("idle", "idle-slice", "idle-fix", "idle-tools", "idle-docs"):
            self.assertTrue(m.valid_label(label), label)

    def test_other_idle_forms_are_not(self):
        for label in ("idle-", "idle-x", "idle-tools-session-names", "idle-idle", "Idle", "idle-Tools"):
            self.assertFalse(m.valid_label(label), label)

    def test_at_most_64_characters(self):
        self.assertTrue(m.valid_label("tools-" + "a" * 58))
        self.assertFalse(m.valid_label("tools-" + "a" * 59))


class TitleOutputTest(unittest.TestCase):
    def test_sets_the_title_from_the_label(self):
        self.assertEqual(m.title_output(prompt(), "tools-session-names"),
                         {"hookSpecificOutput": {"hookEventName": "UserPromptSubmit",
                                                 "sessionTitle": "tools-session-names"}})

    def test_replaces_an_older_label(self):
        out = m.title_output(prompt("tools-session-names"), "tools-session-names-pr412")
        self.assertEqual(out["hookSpecificOutput"]["sessionTitle"], "tools-session-names-pr412")

    def test_an_idle_name_replaces_a_session_name(self):
        out = m.title_output(prompt("tools-session-names-pr412"), "idle-tools")
        self.assertEqual(out["hookSpecificOutput"]["sessionTitle"], "idle-tools")

    def test_a_session_name_replaces_an_idle_name(self):
        out = m.title_output(prompt("idle-tools"), "fix-missing-after-position")
        self.assertEqual(out["hookSpecificOutput"]["sessionTitle"], "fix-missing-after-position")

    def test_plain_idle_is_replaced(self):
        for label in ("idle-tools", "fix-x"):
            out = m.title_output(prompt("idle"), label)
            self.assertEqual(out["hookSpecificOutput"]["sessionTitle"], label)

    def test_same_idle_title_is_left(self):
        self.assertIsNone(m.title_output(prompt("idle-docs"), "idle-docs"))

    def test_an_idle_name_keeps_the_users_title(self):
        self.assertIsNone(m.title_output(prompt("debug the gate"), "idle"))

    def test_same_title_is_left(self):
        self.assertIsNone(m.title_output(prompt("fix-x"), "fix-x"))

    def test_a_label_out_of_format_keeps_the_users_title(self):
        self.assertIsNone(m.title_output(prompt("my own name"), "Window aa9e87a1"))
        self.assertIsNone(m.title_output(prompt(), None))

    def test_a_users_rename_is_kept_under_a_session_name(self):
        self.assertIsNone(m.title_output(prompt("debug the gate"), "tools-session-names"))

    def test_session_start_names_its_event(self):
        out = m.title_output(prompt(event="SessionStart"), "slice-m31d5-switcher")
        self.assertEqual(out["hookSpecificOutput"]["hookEventName"], "SessionStart")

    def test_other_events_get_nothing(self):
        self.assertIsNone(m.title_output(prompt(event="PreToolUse"), "fix-x"))
        self.assertIsNone(m.title_output({}, "fix-x"))


class FakeRepo:
    """What name_from_prompt asks of git and GitHub, scripted: prs maps a number to (branch, state[, title])."""

    def __init__(self, branches=(), product=(), prs=None, offline=False):
        self.branches, self.product, self.offline = set(branches), set(product), offline
        self.prs = {n: (p[0], (n, p[1], p[2] if len(p) > 2 else "")) for n, p in (prs or {}).items()}

    def exists(self, branch):
        return branch in self.branches

    def product_code(self, branch):
        return (branch in self.product) if branch in self.branches else None

    def pr_of(self, branch):
        return None if self.offline else next((pr for b, pr in self.prs.values() if b == branch), (None, "NONE", ""))

    def branch_of(self, number):
        return self.prs.get(number)


class FixRowIDTest(unittest.TestCase):
    def test_dots_in_a_slice_row_id_go(self):
        self.assertEqual(m.fix_row_id("slice-m3.12c3-preview-tap-pr725"), "slice-m312c3-preview-tap-pr725")
        self.assertEqual(m.fix_row_id("slice-M3.6a1-x"), "slice-m36a1-x")
        self.assertEqual(m.fix_row_id("slice-M312c3-x"), "slice-m312c3-x")

    def test_other_labels_are_left(self):
        for label in ("slice-m312c3-x", "slice-m3-x", "tools-go-1.27", "Window aa9e87a1", "my m3.12 notes", None, 7):
            self.assertEqual(m.fix_row_id(label), label)


class FreeTabTest(unittest.TestCase):
    def test_idle_and_rex_generated_names_are_free(self):
        for label in ("idle", "idle-tools", "Window aa9e87a1"):
            self.assertTrue(m.free_tab(label), label)

    def test_names_of_work_and_the_users_are_not(self):
        for label in ("tools-x", "hc-pr407", "main-shell", "Window shopping", "", None):
            self.assertFalse(m.free_tab(label), repr(label))


class NameForBranchTest(unittest.TestCase):
    def test_the_kind_of_each_branch(self):
        repo = FakeRepo(["fix/a", "fix/b", "chore/c", "chore/d", "refactor/e"], ["fix/a", "chore/d", "refactor/e"])
        for branch, want in (("fix/a", "fix-a"), ("fix/b", "tools-b"), ("chore/c", "tools-c"), ("chore/d", "fix-d"),
                             ("refactor/e", "fix-e"), ("docs/f", "docs-f"), ("design/g", "docs-g")):
            self.assertEqual(m.name_for_branch(branch, repo), want, branch)

    def test_a_slice_needs_its_row_id(self):
        self.assertEqual(m.name_for_branch("m3/preview-tap", FakeRepo(), row="m312c3"), "slice-m312c3-preview-tap")
        self.assertIsNone(m.name_for_branch("m3/preview-tap", FakeRepo()))

    def test_a_new_fix_branch_is_tooling_in_a_tooling_tab(self):
        self.assertEqual(m.name_for_branch("fix/a", FakeRepo(), tooling=True), "tools-a")
        self.assertEqual(m.name_for_branch("fix/a", FakeRepo(["fix/a"], ["fix/a"]), tooling=True), "fix-a")

    def test_a_branch_with_no_commits_goes_by_its_type(self):
        repo = FakeRepo()
        for branch, want in (("fix/a", "fix-a"), ("feat/a", "fix-a"), ("chore/a", "tools-a"), ("ci/a", "tools-a")):
            self.assertEqual(m.name_for_branch(branch, repo), want, branch)

    def test_a_dot_becomes_a_hyphen_and_a_long_name_is_cut_before_the_number(self):
        self.assertEqual(m.name_for_branch("chore/go-1.27.5", FakeRepo()), "tools-go-1-27-5")
        got = m.name_for_branch("chore/" + "a" * 80, FakeRepo(), number=1234)
        self.assertEqual(len(got), 64)
        self.assertTrue(got.endswith("-pr1234"))


class NameFromPromptTest(unittest.TestCase):
    def name(self, text, **repo):
        return m.name_from_prompt(text, FakeRepo(**repo))

    def test_the_rename_a_handoff_prompt_asks_for_wins(self):
        self.assertEqual(self.name("Key review.\nFirst: rex window rename docs-key-review, then make worktree "
                                   "BRANCH=design/keys"), "docs-key-review")

    def test_a_worktree_line_names_a_branch_that_does_not_exist_yet(self):
        text = "/slice-brief M3.12c3\n\nM3.12e2 is merged (#710).\nmake worktree BRANCH=m3/preview-tap\nRead"
        self.assertEqual(self.name(text), "slice-m312c3-preview-tap")
        self.assertEqual(self.name("M3.12c3 next: make worktree BRANCH=m3/preview-tap"), "slice-m312c3-preview-tap")
        self.assertEqual(self.name("make worktree BRANCH=docs/keys. #731 also edits it"), "docs-keys")

    def test_a_slices_row_is_the_prs_own_or_the_only_one(self):
        prs = {725: ("m3/tap", "OPEN", "feat(ui): a tap (M3.12c3)"), 9: ("m3/old", "OPEN")}
        repo = dict(branches=["m3/tap", "m3/old"], prs=prs)
        self.assertEqual(self.name("M3.12e2 is merged. Go on with m3/tap", **repo), "slice-m312c3-tap-pr725")
        self.assertEqual(self.name("/pr-ready PR #725, branch m3/tap", **repo), "slice-m312c3-tap-pr725")
        self.assertEqual(self.name("M3.6a1: go on with m3/old", **repo), "slice-m36a1-old-pr9")
        for text in ("M3.12e2 is merged, now M3.6a1: m3/old", "go on with m3/old", "/slice-brief After M3.12e2: M3.12c3",
                     "M3.12e2 is merged. Next: M3.12c3. make worktree BRANCH=m3/new"):
            self.assertIsNone(self.name(text, **repo), text)

    def test_two_candidates_name_nothing(self):
        prs = {731: ("chore/a", "OPEN"), 732: ("fix/b", "OPEN")}
        for text in ("Do not touch chore/a. Work on fix/b (#732).", "work on fix/b, later make worktree BRANCH=docs/c",
                     "make worktree BRANCH=docs/c or make worktree BRANCH=docs/d",
                     "rex window rename docs-c, or rex window rename docs-d"):
            self.assertIsNone(self.name(text, branches=["chore/a", "fix/b"], prs=prs), text)

    def test_pr_ready_reads_its_first_line_before_the_rest(self):
        prs = {731: ("chore/a", "OPEN"), 732: ("fix/b", "OPEN")}
        repo = dict(branches=["chore/a", "fix/b"], prs=prs)
        self.assertEqual(self.name("/pr-ready PR #732, branch fix/b\nchore/a (#731) also edits it", **repo), "tools-b-pr732")
        self.assertEqual(self.name("/pr-ready\nbranch fix/b", **repo), "tools-b-pr732")
        self.assertEqual(self.name("/pr-ready the tab names (#732)\n#731 also edits it", **repo), "tools-b-pr732")

    def test_a_pr_only_mentioned_names_nothing(self):
        prs = {731: ("chore/a", "OPEN")}
        for text in ("Start fix/new-thing (not made yet). #731 also edits it", "Wait until #731 merges, then write the docs",
                     "#731: rebase it on fix/new-thing"):
            self.assertIsNone(self.name(text, prs=prs), text)

    def test_branches_that_are_gone_dont_count(self):
        self.assertEqual(self.name("fix/x and fix/y are merged; read docs/a.json. Go on with fix/z", branches=["fix/z"]), "tools-z")

    def test_a_question_names_nothing(self):
        prs = {732: ("fix/b", "OPEN")}
        for text in ("PR #732: did it pass?", "is fix/b done?", "is `rex window rename docs-x` right?"):
            self.assertIsNone(self.name(text, branches=["fix/b"], prs=prs), text)

    def test_text_that_is_not_the_users_names_nothing(self):
        for start in ("<task-notification>\n", "[SYSTEM NOTIFICATION]\n", "Another Claude session sent a message:\n",
                      "This session is being continued from a previous conversation.\n"):
            self.assertIsNone(self.name(start + "fix/b is open", branches=["fix/b"]), start)

    def test_other_commands_name_nothing(self):
        for text in ("/handoff fix/b", "/bug-report the divider, see fix/b", "/code-review fix/b"):
            self.assertIsNone(self.name(text, branches=["fix/b"]), text)

    def test_gh_failing_names_nothing(self):
        self.assertIsNone(self.name("go on with fix/b", branches=["fix/b"], offline=True))

    def test_a_branch_with_its_open_pr(self):
        text = ('<pasted_content id="efc7">\n/pr-ready PR #726, branch chore/pane-size, worktree ../apron-tui-pane-size '
                "(#713 is merged)")
        self.assertEqual(self.name(text, branches=["chore/pane-size"], prs={726: ("chore/pane-size", "OPEN")}),
                         "tools-pane-size-pr726")

    def test_a_branch_whose_pr_is_merged_or_closed_names_nothing(self):
        for state in ("MERGED", "CLOSED"):
            self.assertIsNone(self.name("did fix/a go in?", branches=["fix/a"], prs={7: ("fix/a", state)}))

    def test_a_path_or_an_unknown_branch_is_no_branch(self):
        for text in ("read docs/review and docs/briefs/x.md", "see fix/unknown", "a/fix/a", "fix/a/b", "fix/a.md",
                     "docs/a-b/README.md", "BRANCH=fix/a-b_c", "fix/a-B"):
            self.assertIsNone(self.name(text, branches=["fix/a", "docs/a"]), text)

    def test_a_branch_at_the_end_of_a_sentence(self):
        self.assertEqual(self.name("go on with fix/a.", branches=["fix/a"], product=["fix/a"]), "fix-a")

    def test_a_pr_alone_gives_its_branch(self):
        prs = {723: ("docs/shared", "OPEN")}
        for text in ("https://github.com/laraande/apron-tui/pull/723 - resolve the conflict", "/pr-ready #723", "PR #723: go on"):
            self.assertEqual(self.name(text, prs=prs), "docs-shared-pr723", text)

    def test_several_prs_a_merged_one_or_another_repos_name_nothing(self):
        prs = {1: ("docs/a", "OPEN"), 2: ("docs/b", "OPEN"), 3: ("docs/c", "MERGED")}
        for text in ("#1 and #2: compare", "#3: go on", "https://github.com/shazow/apron/pull/1"):
            self.assertIsNone(self.name(text, prs=prs), text)

    def test_a_slice_row_before_it_has_a_branch(self):
        self.assertEqual(self.name("/slice-brief M3.12e2, the picture's size"), "slice-m312e2")

    def test_an_item_title_after_a_session_skill(self):
        self.assertEqual(self.name("/tools-session One file per entry for docs/BACKLOG.md and more\nAgreed"),
                         "tools-one-file-per-entry-for")
        self.assertEqual(self.name('/fix-session "Pictures in rex are forced to kitty"'), "fix-pictures-in-rex-are-forced")

    def test_an_item_that_names_a_branch(self):
        self.assertEqual(self.name("/tools-session resume fix/b (#732)", branches=["fix/b"], prs={732: ("fix/b", "OPEN")}),
                         "tools-b-pr732")
        self.assertEqual(self.name("/tools-session Rebase\n\nLater make worktree BRANCH=chore/o"), "tools-rebase")

    def test_a_skill_with_no_item_or_a_list_number_names_nothing(self):
        for text in ("/tools-session", "/tools-session 2", "/fix-session 1, 3", "/fix-brief docs/briefs/fix-wrap.md", "/fix-session\n", "/handoff", "/maintain now"):
            self.assertIsNone(self.name(text), text)

    def test_plain_text_names_nothing(self):
        for text in ("Are there any chores to work on?", "yes", "", "M3.12 went well"):
            self.assertIsNone(self.name(text), text)

    def test_what_is_named_is_always_a_valid_label(self):
        for text in ("/tools-session \x1b]0;x\x07 ; rm -rf $(x) `y`", "rex window rename 'x; y'", "rex window rename hc-pr1",
                     "rex window rename docs-entries-<slug>",
                     "BRANCH=fix/$(x)", "BRANCH=--help", "/fix-session \u202e\u00e9\u00e9", "/tools-session " + "a" * 200):
            got = self.name(text)
            self.assertTrue(got is None or m.valid_label(got), (text, got))


def window(label, pane="block:test"):
    """What `rex window inspect --json` prints of a window with this pane, as far as the hook reads it."""
    return json.dumps({"window_id": "window:1", "label": label, "layers": [{"blocks": [{"block_id": pane}]}]})


class ScriptTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.bin = self.tmp.name
        self.env = {"PATH": self.bin + os.pathsep + "/usr/bin:/bin", "REX_BLOCK": "block:test"}

    def fake_rex(self, body):
        path = os.path.join(self.bin, "rex")
        with open(path, "w") as f:
            f.write("#!/bin/sh\n" + body + "\n")
        os.chmod(path, os.stat(path).st_mode | stat.S_IXUSR)

    def run_hook(self, stdin, env=None):
        return subprocess.run([sys.executable, "-I", "-B", SCRIPT], input=stdin,
                              capture_output=True, text=True, env=env or self.env, timeout=30)

    def test_prints_the_title_from_rex(self):
        self.fake_rex("""[ "$*" = "window inspect --json --autostart=false --timeout 3s" ] || exit 9
printf '%s'""" % window("fix-lower-bound"))
        r = self.run_hook(json.dumps(prompt()))
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(json.loads(r.stdout)["hookSpecificOutput"]["sessionTitle"], "fix-lower-bound")

    def tab(self, label, rename="exit 0", pane="block:test"):
        """A rex whose tab has label, and which logs each rename."""
        self.log = os.path.join(self.bin, "renames")
        self.fake_rex("""case "$2" in
inspect) printf '%s' ;;
rename) echo "$*" >> "%s"; %s ;;
esac""" % (window(label, pane), self.log, rename))

    def renames(self):
        if not os.path.exists(self.log):
            return []
        with open(self.log) as f:
            return f.read().splitlines()

    def ask(self, text, event="UserPromptSubmit"):
        r = self.run_hook(json.dumps(dict(prompt("idle-tools", event), prompt=text)))
        self.assertEqual((r.returncode, r.stderr), (0, ""))
        return json.loads(r.stdout)["hookSpecificOutput"]["sessionTitle"] if r.stdout else None

    def test_the_prompt_names_an_idle_tab_and_the_session_at_once(self):
        self.tab("idle-tools")
        self.assertEqual(self.ask("/tools-session One file per entry"), "tools-one-file-per-entry")
        self.assertEqual(self.renames(), ["window rename window:1 tools-one-file-per-entry --autostart=false --timeout 3s"])

    def test_a_tab_named_for_work_keeps_its_name(self):
        self.tab("fix-other")
        self.assertEqual(self.ask("/tools-session One file per entry"), "fix-other")
        self.assertEqual(self.renames(), [])

    def test_a_tab_that_does_not_hold_the_pane_is_left_alone(self):
        self.tab("idle-tools", pane="block:other")
        self.assertIsNone(self.ask("/tools-session One file per entry"))
        self.tab("fix-other", pane="block:other")
        self.assertIsNone(self.ask("go on"))
        self.assertEqual(self.renames(), [])

    def test_a_rename_that_fails_leaves_the_tabs_name(self):
        self.tab("idle-docs", rename="exit 1")
        self.assertEqual(self.ask("/tools-session One file per entry"), "idle-docs")

    def test_a_row_id_with_a_dot_is_corrected_on_the_tab_too(self):
        self.tab("slice-m3.12c3-tap")
        self.assertEqual(self.ask("go on"), "slice-m312c3-tap")
        self.assertEqual(self.renames(), ["window rename window:1 slice-m312c3-tap --autostart=false --timeout 3s"])

    def test_session_start_takes_no_name_from_a_prompt(self):
        self.tab("idle-docs")
        self.assertEqual(self.ask("/tools-session One file per entry", "SessionStart"), "idle-docs")
        self.assertEqual(self.renames(), [])

    def test_worktree_names_a_free_tab_only(self):
        for label, want in (("idle-tools", 1), ("Window aa9e87a1", 1), ("fix-other", 0), ("main-shell", 0)):
            self.tab(label)
            r = subprocess.run([sys.executable, "-I", "-B", SCRIPT, "worktree", "docs/no-such-branch-here"],
                               capture_output=True, text=True, env=self.env, timeout=30)
            self.assertEqual((r.returncode, r.stdout, r.stderr), (0, "", ""), label)
            self.assertEqual(self.renames(), ["window rename window:1 docs-no-such-branch-here --autostart=false --timeout 3s"] * want)
            if want:
                os.remove(self.log)

    def test_worktree_never_fails(self):
        for body, args in (("exit 1", ["docs/a"]), ("printf '%s'" % window("idle"), ["--help"]), ("exit 1", [])):
            self.fake_rex(body)
            r = subprocess.run([sys.executable, "-I", "-B", SCRIPT, "worktree", *args],
                               capture_output=True, text=True, env=self.env, timeout=30)
            self.assertEqual((r.returncode, r.stdout, r.stderr), (0, "", ""), args)

    def test_outside_rex_prints_nothing(self):
        self.fake_rex("echo should-not-run >&2; exit 1")
        env = dict(self.env)
        del env["REX_BLOCK"]
        r = self.run_hook(json.dumps(prompt()), env)
        self.assertEqual((r.returncode, r.stdout, r.stderr), (0, "", ""))

    def test_rex_failing_or_odd_prints_nothing(self):
        for body in ("exit 1", "echo not json", "echo '[1]'", "printf '%s'" % window(5), "echo '{\"label\":\"fix-x\"}'"):
            self.fake_rex(body)
            r = self.run_hook(json.dumps(prompt()))
            self.assertEqual((r.returncode, r.stdout), (0, ""), body)

    def test_rex_hanging_past_the_timeout_prints_nothing(self):
        # rex ignores its own --timeout and sleeps; the hook gives up at REX_TIMEOUT + 1.
        self.fake_rex("exec sleep 30")
        r = self.run_hook(json.dumps(prompt()))
        self.assertEqual((r.returncode, r.stdout), (0, ""))

    def test_an_unexpected_error_prints_nothing(self):
        def boom(stdin, env):
            raise RuntimeError("boom")
        real, m.main = m.main, boom
        self.addCleanup(setattr, m, "main", real)
        out = io.StringIO()
        m.run(io.StringIO(json.dumps(prompt())), {}, out)
        self.assertEqual(out.getvalue(), "")

    def test_no_rex_on_path_prints_nothing(self):
        r = self.run_hook(json.dumps(prompt()))
        self.assertEqual((r.returncode, r.stdout), (0, ""))

    def test_bad_input_prints_nothing(self):
        self.fake_rex("printf '%s'" % window("fix-x"))
        for stdin in ("", "not json", "[]"):
            r = self.run_hook(stdin)
            self.assertEqual((r.returncode, r.stdout), (0, ""), stdin)


class RepoTest(unittest.TestCase):
    """The real git and gh calls, in a throwaway repository."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.dir = os.path.join(self.tmp.name, "r")
        self.bin = os.path.join(self.tmp.name, "bin")
        os.mkdir(self.bin)
        self.env = {"PATH": self.bin + ":" + os.environ["PATH"], "HOME": self.tmp.name, "GH_TOKEN": "secret"}
        subprocess.run(["git", "init", "-q", "-b", "main", self.dir], check=True, env=self.env)
        self.commit("README")
        self.git("update-ref", "refs/remotes/origin/main", "HEAD")
        self.repo = m.Repo(self.dir, self.env)
        # The hook's own limits (1 and 3 s) are too short beside other test files on a busy machine.
        for name in ("GIT_TIMEOUT", "GH_TIMEOUT"):
            limit = unittest.mock.patch.object(m, name, 60)
            limit.start()
            self.addCleanup(limit.stop)

    def git(self, *a):
        subprocess.run(["git", "-C", self.dir, "-c", "user.name=t", "-c", "user.email=t@t", *a], check=True,
                       capture_output=True, env=self.env)

    def commit(self, path):
        full = os.path.join(self.dir, path)
        os.makedirs(os.path.dirname(full), exist_ok=True)
        with open(full, "w") as f:
            f.write("x")
        self.git("add", "-A")
        self.git("commit", "-qm", "x")

    def fake_gh(self, body):
        path = os.path.join(self.bin, "gh")
        with open(path, "w") as f:
            f.write("#!/bin/sh\n" + body + "\n")
        os.chmod(path, 0o755)

    def test_a_local_or_origin_branch_exists(self):
        self.git("branch", "fix/a")
        self.git("update-ref", "refs/remotes/origin/fix/b", "HEAD")
        self.assertEqual([self.repo.exists(b) for b in ("fix/a", "fix/b", "fix/c")], [True, True, False])

    def test_product_code_reads_the_branchs_own_changes(self):
        for branch, path, want in (("fix/a", "internal/ui/a b.go", True), ("fix/b", ".claude/internal/x", False),
                                   ("fix/c", "cmd/x.go", True), ("fix/d", None, None)):
            self.git("checkout", "-qb", branch, "main")
            if path:
                self.commit(path)
            self.assertEqual(m.Repo(self.dir, self.env).product_code(branch), want, branch)
        self.assertIsNone(self.repo.product_code("fix/none"))

    def test_gh_gives_the_newest_pr_without_the_token(self):
        self.fake_gh("""[ -z "$GH_TOKEN" ] || exit 9
echo '[{"number":7,"state":"CLOSED","title":"x","isCrossRepository":false},{"number":9,"state":"OPEN","title":"t (M3.6a1)","isCrossRepository":false},
{"number":11,"state":"MERGED","isCrossRepository":true}]'""")
        self.assertEqual(self.repo.pr_of("fix/a"), (9, "OPEN", "t (M3.6a1)"))
        self.fake_gh("""echo '{"headRefName":"fix/a","state":"OPEN","title":"t","isCrossRepository":false}'""")
        self.assertEqual(self.repo.branch_of(9), ("fix/a", (9, "OPEN", "t")))
        self.fake_gh("echo '[]'")
        self.assertEqual(self.repo.pr_of("fix/a"), (None, "NONE", ""))

    def test_a_forks_pr_gives_no_branch(self):
        self.fake_gh("""echo '{"headRefName":"fix/a","state":"OPEN","isCrossRepository":true}'""")
        self.assertIsNone(self.repo.branch_of(9))

    def test_gh_failing_or_odd_gives_nothing(self):
        for body in ("exit 1", "echo not json", "echo 5", "echo '[5]'", "exec sleep 30"):
            self.fake_gh(body)
            self.assertIsNone(self.repo.pr_of("fix/a"), body)
            if "sleep" not in body:
                self.assertIsNone(self.repo.branch_of(9), body)


if __name__ == "__main__":
    unittest.main()
