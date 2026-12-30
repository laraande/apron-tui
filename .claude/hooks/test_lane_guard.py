"""Tests for lane-guard.py. Run by `make hooktest`."""

import json
import os
import subprocess
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
HOOK = os.path.join(HERE, "lane-guard.py")
ENV = {k: v for k, v in os.environ.items() if not k.startswith("GIT_") and k != "CLAUDE_PROJECT_DIR"}
ENV.update(GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_SYSTEM=os.devnull)


def git(d, *args):
    subprocess.run(("git", "-C", d, "-c", "user.name=t", "-c", "user.email=t@example.invalid",
                    "-c", "commit.gpgsign=false") + args, check=True, capture_output=True, env=ENV)


class LaneGuardTest(unittest.TestCase):
    """The hook over a real repository: main, two branch worktrees and a detached one."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.root = os.path.realpath(self.tmp.name)
        self.main = self.repo("repo")
        self.a, self.b = os.path.join(self.root, "wt a"), os.path.join(self.root, "wt-b")
        self.scratch = os.path.join(self.root, "scratch")
        git(self.main, "worktree", "add", "-q", "-b", "feat/a", self.a)
        git(self.main, "worktree", "add", "-q", "-b", "feat/b", self.b)
        git(self.main, "worktree", "add", "-q", "--detach", self.scratch)

    def tearDown(self):
        self.tmp.cleanup()

    def repo(self, name):
        d = os.path.join(self.root, name)
        os.makedirs(d)
        git(d, "init", "-q", "-b", "main")
        with open(os.path.join(d, "x.txt"), "w", encoding="utf-8") as f:
            f.write("x\n")
        git(d, "add", "-A")
        git(d, "commit", "-q", "-m", "base")
        return d

    def run_hook(self, event, tool, inp, session="s1", cwd=None, raw=None, env=None, **more):
        """The reason the hook asks with, or None when it lets the call through."""
        data = {"hook_event_name": event, "cwd": cwd or self.main, "tool_name": tool, "tool_input": inp,
                "tool_use_id": "toolu_1"}
        if session is not None:
            data["session_id"] = session
        data.update(more)
        r = subprocess.run([sys.executable, "-I", "-B", HOOK], input=raw if raw is not None else json.dumps(data),
                           capture_output=True, encoding="utf-8", env=dict(env or ENV, CLAUDE_PROJECT_DIR=self.main),
                           cwd=self.root)
        self.assertEqual((r.returncode, r.stderr), (0, ""))
        if not r.stdout:
            return None
        out = json.loads(r.stdout)["hookSpecificOutput"]
        self.assertEqual((out["hookEventName"], out["permissionDecision"]), ("PreToolUse", "ask"))
        return out["permissionDecisionReason"]

    def ran(self, command, event="PostToolUse", after=None, **kw):
        """A Bash call that is let through and runs; after is the cwd it leaves."""
        why = self.bash(command, **kw)
        self.bash(command, event, **dict(kw, cwd=after or kw.get("cwd")))
        return why

    def edit(self, top, event="PreToolUse", tool="Edit", rel="x.txt", **kw):
        key = "notebook_path" if tool == "NotebookEdit" else "file_path"
        return self.run_hook(event, tool, {key: os.path.join(top, rel)}, **kw)

    def bash(self, command, event="PreToolUse", **kw):
        return self.run_hook(event, "Bash", {"command": command}, **kw)

    def bind(self, top, **kw):
        self.assertIsNone(self.edit(top, **kw))
        self.assertIsNone(self.edit(top, "PostToolUse", **kw))

    def test_an_edit_in_another_worktree_asks_and_names_both(self):
        self.bind(self.a)
        for tool in ("Edit", "Write", "NotebookEdit"):
            why = self.edit(self.b, tool=tool)
            self.assertIn("wt-b (feat/b)", why)
            self.assertIn("wt a (feat/a)", why)
        self.assertIsNotNone(self.edit(self.b, tool="Write", rel="new/dir/y.txt"))
        self.assertIsNone(self.edit(self.a, tool="Write", rel="new/dir/y.txt"))

    def test_a_call_that_did_not_run_binds_nothing(self):
        self.assertIsNone(self.edit(self.a))
        self.assertIsNone(self.edit(self.b))

    def test_a_call_the_user_let_through_is_not_asked_again(self):
        self.bind(self.a)
        self.assertIsNotNone(self.edit(self.b))
        self.edit(self.b, "PostToolUse")
        self.assertIsNone(self.edit(self.b))
        self.assertIsNone(self.edit(self.a))

    def test_each_session_has_its_own_lane_and_its_agents_share_it(self):
        self.bind(self.a)
        self.bind(self.b, session="s2")
        self.assertIsNotNone(self.edit(self.a, session="s2"))
        self.assertIsNotNone(self.edit(self.b, agent_id="x1", agent_type="builder"))

    def test_commits_and_pushes_elsewhere_ask(self):
        self.bind(self.a)
        for cmd in ("git -C %s commit -m x", "git -C %s push", "cd %s && git push origin feat/b",
                    "true; (cd %s; git commit --amend)", "sh -c 'cd %s && git commit -m x'",
                    "git -c a.b=c -C %s commit -F - <<'EOF'\ntext\nEOF"):
            self.assertIn("feat/b", self.bash(cmd % self.b) or "", cmd)
        self.assertIsNotNone(self.bash("git commit -m x", cwd=self.b))
        self.assertIsNotNone(self.bash("git -C ../wt-b commit -m x", cwd=self.a))

    def test_a_subshell_leaves_the_folder_as_it_was(self):
        self.bind(self.a)
        for cmd in ("(cd %s && git status); git commit -m x", "git status; (cd %s; ls)\ngit push",
                    "cd %s && git status && cd - && git commit -m x", "pushd %s; popd; git commit -m x"):
            self.assertIsNone(self.bash(cmd % self.b, cwd=self.a), cmd)
        for cmd in ("(cd %s && git commit -m x); git push", "(cd / && ls); cd %s && git push",
                    "cd %s && (cd / && ls) && git push"):
            self.assertIn("feat/b", self.bash(cmd % self.b, cwd=self.a) or "", cmd)

    def test_a_cd_that_carries_over_binds_the_folder_of_the_commit(self):
        self.ran("git commit -m x && cd %s" % self.b, cwd=self.a, after=self.b)
        self.assertIsNone(self.edit(self.a))
        self.assertIsNotNone(self.edit(self.b))

    def test_a_command_that_fails_after_its_commit_binds_too(self):
        self.bind(self.a)
        self.assertIsNotNone(self.ran("git -C %s commit -m x && false" % self.b, "PostToolUseFailure"))
        self.assertIsNone(self.edit(self.b))

    def test_a_worktree_this_session_made_is_not_asked_about(self):
        self.bind(self.a)
        git(self.main, "worktree", "lock", "--reason", "in use by session s1 since today", self.b)
        self.assertIsNone(self.edit(self.b))
        self.bind(self.a, session="s2")
        self.assertIsNotNone(self.edit(self.b, session="s2"))

    def test_a_second_worktree_this_session_claimed_still_asks(self):
        self.bind(self.a)
        git(self.main, "worktree", "lock", "--reason",
            "in use by Claude Code session s1 since today (worktree.py claim); unlock once it is gone", self.b)
        self.assertIsNotNone(self.edit(self.b))

    def test_other_commands_and_the_own_worktree_pass(self):
        self.bind(self.a)
        for cmd in ("git -C %s status" % self.b, "git -C %s log --grep commit" % self.b, "ls %s" % self.b,
                    "echo git -C %s commit" % self.b, "git -C '%s' commit -m x" % self.a,
                    'git -C "$WT" commit -m x', "git fetch origin"):
            self.assertIsNone(self.bash(cmd), cmd)

    def test_a_commit_binds_too(self):
        self.assertIsNone(self.ran("git -C %s commit -m x" % self.b))
        self.assertIsNotNone(self.edit(self.a))

    def test_one_command_over_two_worktrees_asks(self):
        self.assertIsNotNone(self.bash("git -C '%s' push; git -C %s push" % (self.a, self.b)))

    def test_main_detached_and_other_repositories_are_no_lane(self):
        other = self.repo("other")
        git(other, "switch", "-q", "-c", "feat/z")
        free = (self.main, self.scratch, other, self.root)
        for top in free:
            self.bind(top)
        self.bind(self.a)
        for top in free:
            self.assertIsNone(self.edit(top), top)
        self.assertFalse(os.path.exists(os.path.join(other, ".git", "lane-guard")))

    def test_a_removed_worktree_frees_the_session(self):
        self.bind(self.a)
        git(self.main, "worktree", "remove", self.a)
        self.assertIsNone(self.edit(self.b))

    def test_a_link_is_judged_by_where_it_lands(self):
        self.bind(self.a)
        link = os.path.join(self.root, "link")
        os.symlink(self.b, link)
        self.assertIsNotNone(self.edit(link))

    def test_what_it_cannot_judge_passes(self):
        self.bind(self.a)
        self.assertIsNone(self.run_hook("PreToolUse", "Edit", {}, raw="not json"))
        self.assertIsNone(self.run_hook("PreToolUse", "Edit", {}, raw="[]"))
        self.assertIsNone(self.edit(self.b, session=None))
        self.assertIsNone(self.edit(self.b, session="../x"))
        self.assertIsNone(self.run_hook("PreToolUse", "Edit", {"file_path": 3}))
        self.assertIsNone(self.bash("git -C %s commit -m 'open" % self.b))
        self.assertIsNone(self.edit(self.b, env=dict(ENV, PATH=self.root)))

    def wired(self, event):
        """(matcher, command) of each of the hook's entries for an event."""
        with open(os.path.join(HERE, "..", "settings.json"), encoding="utf-8") as f:
            hooks = json.load(f)["hooks"]
        return [(h["matcher"], c["command"]) for h in hooks[event] for c in h["hooks"] if "lane-guard.py" in c["command"]]

    def test_it_is_wired_for_edits_and_bash(self):
        for event, matcher in (("PreToolUse", "Edit|Write|NotebookEdit|Bash"),
                               ("PostToolUse", "Edit|Write|NotebookEdit|Bash"), ("PostToolUseFailure", "Bash")):
            self.assertEqual([m for m, _ in self.wired(event)], [matcher], event)

    def test_a_project_folder_without_the_hook_blocks_nothing(self):
        for event in ("PreToolUse", "PostToolUse", "PostToolUseFailure"):
            for _, command in self.wired(event):
                r = subprocess.run(["sh", "-c", command], input="{}", capture_output=True, encoding="utf-8",
                                   env=dict(ENV, CLAUDE_PROJECT_DIR=self.main))
                self.assertEqual((r.returncode, r.stdout, r.stderr), (0, "", ""), event)


if __name__ == "__main__":
    unittest.main()
