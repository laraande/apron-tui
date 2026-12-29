"""Tests of the rex ask rules in .claude/settings.json.

`rex capture` and the listings run without a prompt; the ask rules stop
them when -S or --server points rex at another machine. Claude Code does
the matching, so this models it: `*` stands for any text, newlines too,
and everything else for itself, case included.

Accepted: a flag with a quote inside it (`-"S"`, `--"server"`) does not
ask, and a local command whose text holds -S (`-s my-Session`) still does.
"""

import itertools
import json
import os
import re
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))

# The rex commands the allow rules let through.
ALLOWED = ("capture", "block ls", "block capture", "window ls")
# The one-letter flags of those commands that take no value, so that S can
# follow them in one word (-h is left out: rex then only prints its help).
SWITCHES = "vqA"


def rules(kind):
    with open(os.path.join(HERE, "..", "settings.json"), encoding="utf-8") as f:
        found = json.load(f)["permissions"][kind]
    return [r[len("Bash("):-1] for r in found if r.startswith("Bash(rex")]


def matches(kind, command):
    return any(re.fullmatch(".*".join(map(re.escape, r.split("*"))), command, re.DOTALL) for r in rules(kind))


class RexAskRules(unittest.TestCase):
    def test_the_allowed_commands_are_the_ones_tried(self):
        self.assertEqual(sorted(rules("allow")), sorted(["rex %s *" % c for c in ALLOWED] + ["rex --help"]))

    def test_another_machine_asks(self):
        flags = ["-S box", "-Sbox", "-S=box", '"-S" box', "'-S' box", '-S "$HOST"', "--server box", "--server=box"]
        for n in range(1, len(SWITCHES) + 1):
            for bundle in itertools.product(SWITCHES, repeat=n):
                flags += ["-%sS box" % "".join(bundle), "-%sSbox" % "".join(bundle)]
        for flag in flags:
            for command in ALLOWED:
                for line in ("rex %s %s" % (command, flag), "rex %s -b x %s --trim" % (command, flag),
                             "rex %s %s" % (flag, command)):
                    with self.subTest(line):
                        self.assertTrue(matches("ask", line))

    def test_this_machine_does_not_ask(self):
        for line in (
            "rex capture -b block:01a2 --trim",
            "rex block ls -A --json",
            "rex window ls -s SESSION",
            'rex capture -b "$REX_BLOCK"',
            "rex window ls -A -q -s $BASE",
            # A line of an inline file that only mentions rex.
            "rex window - the hand check\nruns in it. See TASKS and the Status row.\n",
            "rex tab: a well-known name, Sidebar first",
        ):
            with self.subTest(line):
                self.assertFalse(matches("ask", line))

    def test_accepted_limits(self):
        for flag in ('-"S" box', '--"server" box'):
            with self.subTest(flag):
                self.assertFalse(matches("ask", "rex capture " + flag))
        self.assertTrue(matches("ask", "rex window ls -s my-Session"))


if __name__ == "__main__":
    unittest.main()
