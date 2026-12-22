"""Tests for protect-paths.py. Run by `make hooktest`."""

import json
import os
import subprocess
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
HOOK = os.path.join(HERE, "protect-paths.py")
ENV = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
ENV.update(GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_SYSTEM=os.devnull)


def git(d, *args):
    subprocess.run(("git", "-C", d, "-c", "user.name=t", "-c", "user.email=t@example.invalid",
                    "-c", "commit.gpgsign=false", "-c", "protocol.file.allow=always") + args,
                   check=True, capture_output=True, env=ENV)


def put(d, rel, text="x\n"):
    path = os.path.join(d, rel)
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w", encoding="utf-8") as f:
        f.write(text)
    return path


class ProtectPathsTest(unittest.TestCase):
    """The hook over a real checkout: a branch one commit past origin/main."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.repo = os.path.realpath(os.path.join(self.tmp.name, "repo"))
        os.makedirs(self.repo)
        git(self.repo, "init", "-q", "-b", "main")
        put(self.repo, "internal/ui/a.go")
        put(self.repo, "Makefile")
        put(self.repo, "docs/PROCESS.md")
        put(self.repo, ".claude/settings.json", "{}\n")
        git(self.repo, "add", "-A")
        git(self.repo, "commit", "-q", "-m", "base")
        git(self.repo, "update-ref", "refs/remotes/origin/main", "HEAD")
        git(self.repo, "switch", "-q", "-c", "m3/slice")
        put(self.repo, "internal/ui/b.go")
        git(self.repo, "add", "-A")
        git(self.repo, "commit", "-q", "-m", "slice work")

    def tearDown(self):
        self.tmp.cleanup()

    def run_hook(self, event, tool=None, inp=None, agent="builder", cwd=None, raw=None, env=None, **more):
        data = {"hook_event_name": event, "cwd": cwd or self.repo}
        if agent:
            data["agent_type"] = agent
        if tool:
            data["tool_name"], data["tool_input"] = tool, inp or {}
        data.update(more)
        r = subprocess.run([sys.executable, "-I", "-B", HOOK], input=raw if raw is not None else json.dumps(data),
                           capture_output=True, encoding="utf-8", env=env or ENV, cwd=self.tmp.name)
        return r.returncode, r.stderr

    def edit(self, rel, tool="Write", **kw):
        key = "notebook_path" if tool == "NotebookEdit" else "file_path"
        return self.run_hook("PreToolUse", tool, {key: os.path.join(self.repo, rel)}, **kw)

    def test_a_builders_edit_of_a_protected_path_is_refused(self):
        for rel in ("Makefile", ".claude/settings.json", ".claude/hooks/new.py", "CLAUDE.md", "internal/ui/CLAUDE.md",
                    "go.mod", "tools/x/main.go", ".github/workflows/ci.yml", "docs/review/STANDARDS.md",
                    "CONTRIBUTING.md", "docs/PROCESS.md", ".Claude/x", "handcheck/handcheck.conf"):
            for tool in ("Edit", "Write", "NotebookEdit"):
                code, err = self.edit(rel, tool)
                self.assertEqual(code, 2, (rel, tool))
                self.assertIn("protected path", err)

    def test_a_builders_other_edits_pass(self):
        for rel in ("internal/ui/a.go", "internal/new/pkg/x.go", "docs/PLAN.md", "handcheck/slice.hc", "README.md",
                    "docs/briefs/M3.1a.md"):
            self.assertEqual(self.edit(rel)[0], 0, rel)

    def test_only_the_builder_agent_is_checked(self):
        for agent in (None, "general-purpose", "Builder", "spec-architect"):
            self.assertEqual(self.edit("Makefile", agent=agent)[0], 0, agent)
            put(self.repo, "Makefile", "changed\n")
            self.assertEqual(self.run_hook("PostToolUse", "Bash", {"command": "true"}, agent=agent)[0], 0, agent)
            self.assertEqual(self.run_hook("SubagentStop", agent=agent)[0], 0, agent)

    def test_a_relative_path_is_read_from_the_cwd(self):
        self.assertEqual(self.run_hook("PreToolUse", "Edit", {"file_path": "Makefile"})[0], 2)
        self.assertEqual(self.run_hook("PreToolUse", "Edit", {"file_path": "internal/ui/a.go"})[0], 0)

    def test_a_link_to_a_protected_path_is_refused(self):
        os.symlink(os.path.join(self.repo, "Makefile"), os.path.join(self.repo, "internal", "mk"))
        self.assertEqual(self.edit("internal/mk")[0], 2)
        os.symlink(os.path.join(self.repo, ".claude"), os.path.join(self.repo, "internal", "dot"))
        self.assertEqual(self.edit("internal/dot/new.json")[0], 2)

    def test_a_file_outside_any_checkout_passes(self):
        path = os.path.join(self.tmp.name, "scratch", "Makefile")
        self.assertEqual(self.run_hook("PreToolUse", "Write", {"file_path": path})[0], 0)

    def test_a_file_inside_a_submodule_is_refused(self):
        spec = os.path.join(self.tmp.name, "spec")
        os.makedirs(spec)
        git(spec, "init", "-q", "-b", "main")
        put(spec, "PROTOCOL.md")
        git(spec, "add", "-A")
        git(spec, "commit", "-q", "-m", "spec")
        git(self.repo, "submodule", "add", "-q", spec, "protocol")
        code, err = self.edit("protocol/PROTOCOL.md")
        self.assertEqual(code, 2)
        self.assertIn("submodule", err)

    def state_refused(self, names):
        for event, tool, inp in (("PostToolUse", "Bash", {"command": "true"}),
                                 ("PostToolUse", "Edit", {"file_path": os.path.join(self.repo, "internal/ui/a.go")}),
                                 ("SubagentStop", None, None)):
            code, err = self.run_hook(event, tool, inp)
            self.assertEqual(code, 2, event)
            for n in names:
                self.assertIn(n, err)

    def test_a_clean_slice_branch_passes_after_a_call_and_at_the_stop(self):
        put(self.repo, "internal/ui/c.go")  # untracked slice work
        self.assertEqual(self.run_hook("PostToolUse", "Bash", {"command": "true"})[0], 0)
        self.assertEqual(self.run_hook("SubagentStop")[0], 0)

    def test_an_unstaged_protected_change_is_found(self):
        put(self.repo, "Makefile", "changed\n")
        self.state_refused(["Makefile"])

    def test_an_untracked_protected_file_is_found(self):
        put(self.repo, ".claude/hooks/new.py")
        self.state_refused([".claude/hooks/new.py"])

    def test_a_staged_protected_change_is_found(self):
        put(self.repo, "docs/PROCESS.md", "changed\n")
        git(self.repo, "add", "-A")
        self.state_refused(["docs/PROCESS.md"])

    def test_a_committed_protected_change_is_found(self):
        put(self.repo, "Makefile", "changed\n")
        git(self.repo, "commit", "-q", "-am", "oops")
        self.state_refused(["Makefile"])

    def test_a_protected_file_renamed_away_is_found_under_its_old_name(self):
        git(self.repo, "mv", "Makefile", "build.mk")
        git(self.repo, "commit", "-q", "-m", "moved")
        self.state_refused(["Makefile"])

    def test_a_protected_change_undone_passes(self):
        put(self.repo, "Makefile", "changed\n")
        git(self.repo, "commit", "-q", "-am", "oops")
        git(self.repo, "revert", "--no-edit", "HEAD")
        self.assertEqual(self.run_hook("SubagentStop")[0], 0)

    def test_the_post_edit_read_is_of_the_edited_files_checkout(self):
        put(self.repo, "Makefile", "changed\n")
        inp = {"file_path": os.path.join(self.repo, "internal/ui/a.go")}
        self.assertEqual(self.run_hook("PostToolUse", "Edit", inp, cwd=self.tmp.name)[0], 2)
        self.assertEqual(self.run_hook("PostToolUse", "Bash", {"command": "true"}, cwd=self.tmp.name)[0], 0)

    def worktree(self):
        """The planner's shape: the checkout at the cwd on main, the builder's
        branch in a linked worktree it reaches by absolute paths."""
        wt = os.path.join(os.path.dirname(self.repo), "wt")
        git(self.repo, "switch", "-q", "main")
        git(self.repo, "worktree", "add", "-q", "-b", "m3/wt", wt, "main")
        return wt

    def test_bash_and_the_stop_read_the_worktree_the_builder_edited_in(self):
        wt = self.worktree()
        edit = {"file_path": os.path.join(wt, "internal/ui/a.go")}
        self.assertEqual(self.run_hook("PostToolUse", "Edit", edit, agent_id="a1")[0], 0)
        put(wt, "Makefile", "changed\n")  # as a Bash call with `git -C <worktree>` would
        for event, tool in (("PostToolUse", "Bash"), ("PostToolUseFailure", "Bash"), ("SubagentStop", None)):
            code, err = self.run_hook(event, tool, {"command": "true"} if tool else None, agent_id="a1")
            self.assertEqual(code, 2, event)
            self.assertIn("Makefile", err)
            self.assertIn(wt, err)
            # another builder, which edited nothing there, is not told of it
            self.assertEqual(self.run_hook(event, tool, {"command": "true"} if tool else None, agent_id="a2")[0],
                             0, event)

    def bash(self, command, event="PostToolUse", agent_id="a1", **kw):
        return self.run_hook(event, "Bash", {"command": command}, agent_id=agent_id, **kw)

    def test_a_bash_write_in_a_named_worktree_is_found_before_any_edit(self):
        wt = self.worktree()
        put(wt, "Makefile", "changed\n")
        for i, command in enumerate(("cd %s && make x", "git -C %s status", "sed -i '' s/a/b/ %s/Makefile",
                                     'WT="%s"; echo x > $WT/Makefile', "cat <%s/Makefile;true", "make -C%s")):
            for event in ("PostToolUse", "PostToolUseFailure"):
                code, err = self.bash(command % wt, event, agent_id="b%d-%s" % (i, event))
                self.assertEqual(code, 2, (command, event))
                self.assertIn("Makefile", err)
                self.assertIn(wt, err)

    def test_a_worktree_named_once_is_read_after_later_calls_and_at_the_stop(self):
        wt = self.worktree()
        self.assertEqual(self.bash("git -C %s status" % wt)[0], 0)
        put(wt, "Makefile", "changed\n")
        self.assertEqual(self.bash("true")[0], 2)
        self.assertEqual(self.run_hook("SubagentStop", agent_id="a1")[0], 2)
        self.assertEqual(self.bash("true", agent_id="a2")[0], 0)

    def test_each_worktree_a_command_names_is_read(self):
        wt = self.worktree()
        other = wt + "2"
        git(self.repo, "worktree", "add", "-q", "-b", "m3/other", other, "main")
        put(other, "Makefile", "changed\n")
        code, err = self.bash("diff %s/Makefile %s/Makefile" % (wt, other))
        self.assertEqual(code, 2)
        self.assertIn(other, err)
        self.assertNotIn(wt + " ", err)

    def test_every_changed_checkout_is_reported_in_one_message(self):
        wt = self.worktree()
        other = wt + "2"
        git(self.repo, "worktree", "add", "-q", "-b", "m3/other", other, "main")
        put(other, "Makefile", "a tooling branch's own\n")
        self.assertEqual(self.bash("cat %s/Makefile" % other)[0], 2)
        put(wt, "docs/PROCESS.md", "changed\n")
        for code, err in (self.bash("cd %s && true" % wt), self.run_hook("SubagentStop", agent_id="a1")):
            self.assertEqual(code, 2)
            self.assertIn(other + " changes a protected path (Makefile)", err)
            self.assertIn(wt + " changes a protected path (docs/PROCESS.md)", err)

    def test_naming_a_worktree_keeps_the_read_of_the_cwds_checkout(self):
        wt = self.worktree()
        git(self.repo, "switch", "-q", "m3/slice")
        put(self.repo, "Makefile", "changed\n")
        for code, err in (self.bash("ls %s" % wt), self.run_hook("SubagentStop", agent_id="a1")):
            self.assertEqual(code, 2)
            self.assertIn(self.repo, err)

    def test_a_worktree_git_cannot_read_hides_no_other(self):
        wt = self.worktree()
        broken = wt + "-broken"
        git(self.repo, "worktree", "add", "-q", "-b", "m3/broken", broken, "main")
        self.assertEqual(self.bash("ls %s" % broken)[0], 0)
        os.remove(os.path.join(broken, ".git"))
        put(wt, "Makefile", "changed\n")
        self.assertEqual(self.bash("ls %s" % wt)[0], 2)
        self.assertEqual(self.run_hook("SubagentStop", agent_id="a1")[0], 2)

    def test_a_noted_checkout_later_on_main_is_not_read(self):
        self.worktree()
        git(self.repo, "switch", "-q", "m3/slice")
        self.assertEqual(self.bash("cat %s/Makefile" % self.repo)[0], 0)
        git(self.repo, "switch", "-q", "main")
        put(self.repo, "Makefile", "the maintainer's own edit\n")
        self.assertEqual(self.bash("true")[0], 0)
        self.assertEqual(self.run_hook("SubagentStop", agent_id="a1")[0], 0)

    def test_a_named_worktree_is_read_when_it_cannot_be_noted(self):
        wt = self.worktree()
        put(wt, "Makefile", "changed\n")
        self.assertEqual(self.bash("ls %s" % wt, agent_id=None)[0], 2)
        put(self.repo, ".git/protect-paths", "a file, not a folder\n")
        self.assertEqual(self.bash("ls %s" % wt)[0], 2)

    def test_a_worktree_with_a_space_in_its_path_is_named(self):
        wt = self.worktree() + " two"
        git(self.repo, "worktree", "add", "-q", "-b", "m3/space", wt, "main")
        put(wt, "Makefile", "changed\n")
        code, err = self.bash('cd "%s" && true' % wt)
        self.assertEqual(code, 2)
        self.assertIn(wt, err)

    def test_a_path_that_only_starts_like_a_worktrees_names_none(self):
        wt = self.worktree()
        put(wt, "Makefile", "changed\n")
        for tail in ("2", "-more", "_x", ".bak/Makefile", "@old/x", "+x", "~"):
            self.assertEqual(self.bash("ls " + wt + tail)[0], 0, tail)

    def test_a_path_that_only_ends_like_a_worktrees_names_none(self):
        wt = self.worktree()
        put(wt, "Makefile", "changed\n")
        for head in ("/backup", "~", "/a-", "/a."):
            self.assertEqual(self.bash("ls " + head + wt + "/x")[0], 0, head)

    def test_a_longer_named_worktree_is_not_taken_for_the_shorter(self):
        wt = self.worktree()
        longer = wt + "-more"
        git(self.repo, "worktree", "add", "-q", "-b", "m3/more", longer, "main")
        put(wt, "Makefile", "changed\n")
        self.assertEqual(self.bash("cd %s && true" % longer)[0], 0)

    def test_a_worktree_inside_another_is_the_one_named(self):
        outer = self.worktree()
        inner = os.path.join(outer, ".wt", "in")
        git(self.repo, "worktree", "add", "-q", "-b", "m3/in", inner, "main")
        put(outer, "Makefile", "someone else's\n")
        with open(os.path.join(self.repo, ".git", "info", "exclude"), "a", encoding="utf-8") as f:
            f.write(".wt/\n")
        self.assertEqual(self.bash("cd %s && true" % inner)[0], 0)

    def test_a_named_checkout_on_main_is_not_the_builders(self):
        self.worktree()
        put(self.repo, "Makefile", "the maintainer's own edit\n")
        self.assertEqual(self.bash("cat %s/Makefile" % self.repo)[0], 0)
        self.assertEqual(self.run_hook("SubagentStop", agent_id="a1")[0], 0)

    def test_a_named_worktree_whose_folder_is_gone_is_skipped(self):
        wt = self.worktree()
        os.rename(wt, wt + ".moved")
        self.assertEqual(self.bash("ls %s" % wt)[0], 0)
        self.assertFalse(os.path.exists(os.path.join(self.repo, ".git", "protect-paths")))

    def test_a_bash_input_with_no_command_text_names_nothing(self):
        self.worktree()
        for inp in ({}, {"command": None}, {"command": 7}):
            self.assertEqual(self.run_hook("PostToolUse", "Bash", inp, agent_id="a1")[0], 0, inp)

    def test_the_message_says_to_leave_a_change_someone_else_made(self):
        wt = self.worktree()
        put(wt, "Makefile", "changed\n")
        self.assertIn("you did not make", self.bash("cat %s/Makefile" % wt)[1])
        self.assertIn("you did not make", self.run_hook("SubagentStop", agent_id="a1")[1])

    def test_a_noted_worktree_that_is_gone_is_skipped(self):
        wt = self.worktree()
        edit = {"file_path": os.path.join(wt, "internal/ui/a.go")}
        self.assertEqual(self.run_hook("PostToolUse", "Edit", edit, agent_id="a1")[0], 0)
        git(self.repo, "worktree", "remove", "--force", wt)
        self.assertEqual(self.run_hook("SubagentStop", agent_id="a1")[0], 0)

    def test_an_agent_id_that_is_no_file_name_notes_nothing(self):
        wt = self.worktree()
        edit = {"file_path": os.path.join(wt, "internal/ui/a.go")}
        for bad in ("../x", "a/b", "", 7):
            self.assertEqual(self.run_hook("PostToolUse", "Edit", edit, agent_id=bad)[0], 0, bad)
        self.assertFalse(os.path.exists(os.path.join(self.repo, ".git", "protect-paths")))
        self.assertFalse(os.path.exists(os.path.join(self.repo, ".git", "x")))

    def test_the_cwd_checkout_on_main_is_not_the_builders(self):
        self.worktree()
        put(self.repo, "Makefile", "the maintainer's own edit\n")
        self.assertEqual(self.run_hook("PostToolUse", "Bash", {"command": "true"}, agent_id="a1")[0], 0)
        self.assertEqual(self.run_hook("SubagentStop", agent_id="a1")[0], 0)

    def test_a_failed_bash_call_is_followed_by_the_read(self):
        put(self.repo, "Makefile", "changed\n")
        self.assertEqual(self.run_hook("PostToolUseFailure", "Bash", {"command": "false"})[0], 2)

    def test_the_undo_step_covers_a_new_file(self):
        put(self.repo, ".claude/hooks/new.py")
        _, err = self.run_hook("PostToolUse", "Bash", {"command": "true"})
        self.assertIn("delete a new file", err)

    def test_git_failing_refuses_a_builders_edit_and_passes_the_rest(self):
        env = dict(ENV, PATH=os.path.join(self.tmp.name, "no-git-here"))
        code, err = self.edit("Makefile", env=env)
        self.assertEqual(code, 2)
        self.assertIn("could not check", err)
        self.assertEqual(self.edit("internal/ui/a.go", env=env)[0], 2)
        self.assertEqual(self.edit("Makefile", env=env, agent=None)[0], 0)
        self.assertEqual(self.run_hook("PostToolUse", "Bash", {"command": "true"}, env=env)[0], 0)
        self.assertEqual(self.run_hook("SubagentStop", env=env)[0], 0)

    def test_an_edit_inside_the_git_folder_is_refused(self):
        os.makedirs(os.path.join(self.repo, ".git", "hooks"), exist_ok=True)
        self.assertEqual(self.edit(".git/hooks/pre-commit")[0], 2)
        self.assertEqual(self.edit(".git/config")[0], 2)

    def test_a_second_stop_passes(self):
        put(self.repo, "Makefile", "changed\n")
        self.assertEqual(self.run_hook("SubagentStop", stop_hook_active=True)[0], 0)

    def test_no_origin_main_reads_the_working_tree_only(self):
        git(self.repo, "update-ref", "-d", "refs/remotes/origin/main")
        self.assertEqual(self.run_hook("SubagentStop")[0], 0)
        put(self.repo, "Makefile", "changed\n")
        self.assertEqual(self.run_hook("SubagentStop")[0], 2)

    def test_a_path_with_control_characters_is_printed_clean(self):
        put(self.repo, ".claude/a\x1b[31mb")
        _, err = self.run_hook("SubagentStop")
        self.assertNotIn("\x1b", err)

    def test_unreadable_input_refuses_only_a_builders_edit(self):
        raw = '{"hook_event_name": "PreToolUse", "agent_type": "builder", "tool_name": "Write", "tool_input": {'
        self.assertEqual(self.run_hook("PreToolUse", raw=raw)[0], 2)
        self.assertEqual(self.run_hook("PreToolUse", raw='{"tool_name": "Write", ')[0], 0)
        self.assertEqual(self.run_hook("PreToolUse", raw="[1]")[0], 0)

    def test_an_edit_it_cannot_judge_is_refused(self):
        code, err = self.run_hook("PreToolUse", "Write", {"file_path": "a\x00b"})
        self.assertEqual(code, 2)
        self.assertIn("could not check", err)

    def test_settings_wire_the_hook_for_each_event(self):
        with open(os.path.join(HERE, "..", "settings.json"), encoding="utf-8") as f:
            hooks = json.load(f)["hooks"]
        want = {"PreToolUse": "Edit|Write|NotebookEdit", "PostToolUse": "Edit|Write|NotebookEdit|Bash",
                "PostToolUseFailure": "Edit|Write|NotebookEdit|Bash", "SubagentStop": "builder"}
        for event, matcher in want.items():
            mine = [h for h in hooks.get(event, []) if any("protect-paths.py" in c.get("command", "")
                                                           for c in h["hooks"])]
            self.assertEqual([h.get("matcher") for h in mine], [matcher], event)

    def test_the_builder_agent_is_defined_under_the_name_the_hook_reads(self):
        with open(os.path.join(HERE, "..", "agents", "builder.md"), encoding="utf-8") as f:
            head = f.read().split("---")[1]
        self.assertIn("\nname: builder\n", head)
        self.assertIn("\nmodel: sonnet\n", head)
        # an agent the builder started would not be a `builder` to the hook
        self.assertIn("\ndisallowedTools: Agent\n", head)


if __name__ == "__main__":
    unittest.main()
