"""Tests for .claude/hooks/session_title.py, which copies the rex tab's name to the Claude Code session.

Run by `make check` (make hooktest). The pure cases call title_output
and valid_label; the script cases run the real hook with a fake `rex`
first on PATH.
"""

import io
import json
import os
import stat
import subprocess
import sys
import tempfile
import unittest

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
printf '{"label":"fix-lower-bound","windows":[]}'""")
        r = self.run_hook(json.dumps(prompt()))
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(json.loads(r.stdout)["hookSpecificOutput"]["sessionTitle"], "fix-lower-bound")

    def test_outside_rex_prints_nothing(self):
        self.fake_rex("echo should-not-run >&2; exit 1")
        env = dict(self.env)
        del env["REX_BLOCK"]
        r = self.run_hook(json.dumps(prompt()), env)
        self.assertEqual((r.returncode, r.stdout, r.stderr), (0, "", ""))

    def test_rex_failing_or_odd_prints_nothing(self):
        for body in ("exit 1", "echo not json", "echo '[1]'", 'echo \'{"label": 5}\''):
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
        self.fake_rex("""printf '{"label":"fix-x"}'""")
        for stdin in ("", "not json", "[]"):
            r = self.run_hook(stdin)
            self.assertEqual((r.returncode, r.stdout), (0, ""), stdin)


if __name__ == "__main__":
    unittest.main()
