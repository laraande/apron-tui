"""Every `gh pr create --fill` in the guides also names the PR's title.

Run by `make check` (make hooktest). `gh pr create --fill` (or `-f`,
`--fill-verbose`) titles a PR of more than one commit from the branch
name (`chore/remove chain machinery`), not a Conventional Commits
subject (pull request #307). `--title` overrides the title --fill sets,
so each such command also passes `--title` (or `-t`); `--fill-first`,
which titles the PR from its first commit, needs none.

Scanned: the Markdown files whose change always runs the full CI checks,
hooktest included (`full` in .github/scripts/docs-coupled.txt): those
under `.claude/`, each CLAUDE.md, CONTRIBUTING.md, MAINTAINING.md,
docs/PROCESS.md and README.md. Other docs (records, the backlogs,
briefs) take CI's docs fast path, which runs no hooktest, so a check of
them here could turn main red after a green PR; they describe commands
rather than give them.
"""

import os
import re
import subprocess
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(os.path.dirname(HERE))
SCANNED_FILES = (
    "CLAUDE.md", "CONTRIBUTING.md", "MAINTAINING.md", "docs/PROCESS.md",
    "README.md",
)
FILL = {"-f", "--fill", "--fill-verbose"}

FENCE = re.compile(r"^\s*(```|~~~)")
INLINE = re.compile(r"`([^`]+)`")


def commands(text):
    """Each `gh pr create` command in a markdown text, whitespace collapsed:
    a line of a fenced block (joined with the next when it ends in a
    backslash), or an inline code span (which may wrap)."""
    found, prose, fenced, cont = [], [], False, ""
    for line in text.split("\n"):
        if FENCE.match(line):
            fenced = not fenced
            continue
        if fenced:
            if line.rstrip().endswith("\\"):
                cont += line.rstrip()[:-1] + " "
                continue
            found.append(cont + line)
            cont = ""
        else:
            prose.append(line)
    found += INLINE.findall("\n".join(prose))
    out = []
    for cmd in found:
        cmd = " ".join(cmd.split())
        if "gh pr create" in cmd:
            out.append(cmd)
    return out


def fills(cmd):
    """Whether a command has a fill flag that titles the PR."""
    return any(w in FILL for w in cmd.split())


def titled(cmd):
    """Whether a command names the PR's title."""
    return any(w in ("--title", "-t") or w.startswith("--title=")
               for w in cmd.split())


def scanned(name):
    return (name in SCANNED_FILES or name.startswith(".claude/")
            or name.endswith("/CLAUDE.md"))


def markdown_files():
    names = subprocess.run(
        ["git", "-C", REPO, "ls-files", "-z", "--", "*.md"],
        check=True, capture_output=True, text=True,
    ).stdout.split("\0")
    return [n for n in names if n and scanned(n)]


class DraftTitle(unittest.TestCase):
    def test_commands_finds_fenced_and_wrapped_inline(self):
        text = (
            "open it (`gh pr create\n  --draft --fill`) now\n"
            "```sh\ngh pr create --draft --fill   # here\n"
            "gh pr create --draft --fill \\\n  --title x\n```\n"
            "`gh pr edit --title t` and `--fill` alone\n"
        )
        self.assertEqual(commands(text), [
            "gh pr create --draft --fill # here",
            "gh pr create --draft --fill --title x",
            "gh pr create --draft --fill",
        ])

    def test_fill_and_title_flags(self):
        for cmd, want in [
            ("gh pr create --draft --fill", True),
            ("gh pr create -d -f", True),
            ("gh pr create --fill-verbose", True),
            ("gh pr create --fill-first", False),
            ("gh pr create --draft", False),
            ('gh pr create --fill --title "$(git log -1 --format=%s)"', False),
            ("gh pr create -f -t x", False),
            ("gh pr create --fill --title='<type>: x'", False),
        ]:
            self.assertEqual(fills(cmd) and not titled(cmd), want, cmd)

    def test_scanned_paths(self):
        for name, want in [
            ("CONTRIBUTING.md", True),
            ("docs/PROCESS.md", True),
            (".claude/skills/tools-session/SKILL.md", True),
            ("internal/ui/CLAUDE.md", True),
            ("docs/TOOLING.md", False),
            ("docs/BACKLOG.md", False),
            ("docs/journal/2026-12-14.md", False),
        ]:
            self.assertEqual(scanned(name), want, name)

    def test_fill_commands_name_the_title(self):
        seen, bad = 0, []
        for name in markdown_files():
            path = os.path.join(REPO, name)
            if not os.path.exists(path):  # deleted, not yet staged
                continue
            with open(path, encoding="utf-8") as f:
                for cmd in commands(f.read()):
                    if not fills(cmd):
                        continue
                    seen += 1
                    if not titled(cmd):
                        bad.append("%s: %s" % (name, cmd))
        self.assertGreater(seen, 0, "no --fill command found: the scan is broken")
        self.assertEqual(bad, [], "--fill without --title")


if __name__ == "__main__":
    unittest.main()
