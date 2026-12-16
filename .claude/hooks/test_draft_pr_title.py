"""Every draft PR a doc opens with --fill takes its title from the last commit.

Run by `make check` (make hooktest). `gh pr create --fill` titles a PR of
more than one commit from the branch name (`chore/remove chain
machinery`), not a Conventional Commits subject (pull requests #307 and
#308). `--title` overrides the title --fill sets, so each such command in
the skills and the guides also passes the last commit's subject.
docs/TOOLING.md and docs/review/ describe the problem and are skipped.
"""

import os
import re
import subprocess
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(os.path.dirname(HERE))
TITLE = '--title "$(git log -1 --format=%s)"'
SKIP = ("docs/TOOLING.md", "docs/review/", "protocol/")

FENCE = re.compile(r"^\s*(```|~~~)")
INLINE = re.compile(r"`([^`]+)`")


def commands(text):
    """Each `gh pr create` command in a markdown text, whitespace collapsed:
    a line of a fenced block, or an inline code span (which may wrap)."""
    found, prose, fenced = [], [], False
    for line in text.split("\n"):
        if FENCE.match(line):
            fenced = not fenced
            continue
        if fenced:
            found.append(line)
        else:
            prose.append(line)
    found += INLINE.findall("\n".join(prose))
    out = []
    for cmd in found:
        cmd = " ".join(cmd.split())
        if "gh pr create" in cmd:
            out.append(cmd)
    return out


def markdown_files():
    names = subprocess.run(
        ["git", "-C", REPO, "ls-files", "-z", "--", "*.md"],
        check=True, capture_output=True, text=True,
    ).stdout.split("\0")
    return [n for n in names if n and not n.startswith(SKIP)]


class DraftTitle(unittest.TestCase):
    def test_commands_finds_fenced_and_wrapped_inline(self):
        text = (
            "open it (`gh pr create\n  --draft --fill`) now\n"
            "```sh\ngh pr create --draft --fill   # here\n```\n"
            "`gh pr edit --title t` and `--fill` alone\n"
        )
        self.assertEqual(commands(text), [
            "gh pr create --draft --fill # here",
            "gh pr create --draft --fill",
        ])

    def test_fill_drafts_take_the_last_commit_subject(self):
        seen, bad = 0, []
        for name in markdown_files():
            with open(os.path.join(REPO, name), encoding="utf-8") as f:
                for cmd in commands(f.read()):
                    if "--fill" not in cmd:
                        continue
                    seen += 1
                    if TITLE not in cmd:
                        bad.append("%s: %s" % (name, cmd))
        self.assertGreater(seen, 0, "no --fill command found: the scan is broken")
        self.assertEqual(bad, [], "--fill without %s" % TITLE)


if __name__ == "__main__":
    unittest.main()
