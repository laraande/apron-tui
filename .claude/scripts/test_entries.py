"""Tests for entries.py. Run by `make hooktest`."""

import os
import shutil
import subprocess
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import entries  # noqa: E402

HEAD = """# Backlog

Rules, with an `Entries:` mention.

```
Entries: [backlog/no/](backlog/no/)
## not a heading
```

## Bugs

Intro.

Entries: [backlog/bugs/](backlog/bugs/)

## Parked

### Other

Entries: [backlog/other/](backlog/other/)
"""
FILES = {
    "docs/BACKLOG.md": HEAD,
    "docs/backlog/bugs/b.md": "# B `x`\n\n- **Kind:** bug\n\n```\n# a comment\n```\n",
    "docs/backlog/bugs/a.md": "# A\n",
    "docs/backlog/bugs/notes.txt": "no entry\n",
    "docs/backlog/bugs/deeper/c.md": "# C\n",
    "docs/backlog/other/d.md": "# D\n\nd\n",
}
WHOLE = HEAD.replace("Entries: [backlog/bugs/](backlog/bugs/)", "### A\n\n### B `x`\n\n- **Kind:** bug\n\n```\n# a comment\n```").replace(
    "Entries: [backlog/other/](backlog/other/)", "#### D\n\nd")


class EntriesTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = tmp.name
        self.git("init", "-q", "-b", "main")

    def git(self, *args):
        env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
        return subprocess.run(("git", "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false",
                               "-C", self.root) + args, check=True, capture_output=True, encoding="utf-8", env=env).stdout

    def put(self, files):
        for rel, text in files.items():
            path = os.path.join(self.root, rel)
            os.makedirs(os.path.dirname(path), exist_ok=True)
            with open(path, "w", encoding="utf-8") as f:
                f.write(text)

    def commit(self):
        self.git("add", "-A")
        self.git("commit", "-q", "-m", "x")

    def tree(self):
        return entries.tree_text(os.path.join(self.root, "docs", "BACKLOG.md"))

    def rev(self, rev="HEAD"):
        return entries.rev_text(self.git, rev, "docs/BACKLOG.md")

    def test_each_folder_goes_under_its_heading(self):
        self.put(FILES)
        self.assertEqual(self.tree(), WHOLE)
        self.commit()
        self.assertEqual(self.rev(), WHOLE)

    def test_a_folder_with_no_entries(self):
        self.put({"docs/BACKLOG.md": "## Bugs\n\nIntro.\n\nEntries: [backlog/bugs/](backlog/bugs/)\n\n## Later\n"})
        self.assertEqual(self.tree(), "## Bugs\n\nIntro.\n\n## Later\n")
        self.commit()
        self.assertEqual(self.rev(), self.tree())

    def test_a_file_from_before_the_split_is_as_it_was(self):
        old = "# Backlog\n\n## Bugs\n\n### A\n\n- **Kind:** bug\n"
        self.put({"docs/BACKLOG.md": old})
        self.commit()
        self.put(FILES)
        self.commit()
        self.assertEqual(self.rev("HEAD~1"), old)

    def test_two_branches_that_add_and_close_entries_merge(self):
        # The point of the split: the same section, with no merge driver.
        self.put(FILES)
        self.commit()
        self.git("switch", "-q", "-c", "side")
        os.remove(os.path.join(self.root, "docs/backlog/bugs/a.md"))
        self.put({"docs/backlog/bugs/side.md": "# Side\n"})
        self.commit()
        self.git("switch", "-q", "main")
        self.put({"docs/backlog/bugs/main.md": "# Main\n"})
        self.commit()
        self.git("merge", "-q", "--no-edit", "side")
        self.assertEqual([line for line in self.tree().splitlines() if line.startswith("### ")],
                         ["### B `x`", "### Main", "### Side", "### Other"])

    def test_the_only_entry_of_a_folder_moves_while_another_is_added(self):
        # Without .gitkeep git takes the folder for a renamed one: a conflict.
        self.put({"docs/BACKLOG.md": HEAD, "docs/backlog/bugs/.gitkeep": "", "docs/backlog/other/.gitkeep": "",
                  "docs/backlog/bugs/a.md": "# A\n\nSome text that is the same after the move.\n"})
        self.commit()
        self.git("switch", "-q", "-c", "side")
        self.git("mv", "docs/backlog/bugs/a.md", "docs/backlog/other/a.md")
        self.commit()
        self.git("switch", "-q", "main")
        self.put({"docs/backlog/bugs/main.md": "# Main\n"})
        self.commit()
        self.git("merge", "-q", "--no-edit", "side")
        self.assertEqual([line for line in self.tree().splitlines() if line.startswith("###")],
                         ["### Main", "### Other", "#### A"])

    def test_owns(self):
        for path, want in (("docs/BACKLOG.md", True), ("docs/backlog/bugs/a.md", True), ("docs/backlog/bugs/a.txt", False),
                           ("docs/backlogs/a.md", False), ("docs/TOOLING.md", False), ("docs/tooling/now/a.md", False)):
            self.assertEqual(entries.owns("docs/BACKLOG.md", path), want, path)

    def test_cli(self):
        # A copy of the script, over files of the test's own: the script reads the checkout it is in.
        script = os.path.join(self.root, ".claude", "scripts", "entries.py")
        os.makedirs(os.path.dirname(script))
        shutil.copy(os.path.join(HERE, "entries.py"), script)
        self.put(FILES)
        self.put({"docs/TOOLING.md": "# Tooling\n\n## Now\n\nEntries: [tooling/now/](tooling/now/)\n", "docs/tooling/now/x.md": "# X\n"})
        self.commit()
        whole = {"backlog": WHOLE, "tooling": "# Tooling\n\n## Now\n\n### X\n"}

        def run(*args):
            return subprocess.run([sys.executable, "-I", "-B", script] + list(args),
                                  capture_output=True, encoding="utf-8")
        for name, text in whole.items():
            for args in ((name,), (name, "--rev", "HEAD")):
                r = run(*args)
                self.assertEqual((r.returncode, r.stderr, r.stdout), (0, "", text), args)
        for args in ((), ("plan",), ("backlog", "--rev"), ("backlog", "--rev", "--all"), ("backlog", "--rev", "no-such-rev")):
            r = run(*args)
            self.assertEqual((r.returncode, r.stdout), (2, ""), args)
            self.assertNotEqual(r.stderr, "", args)


if __name__ == "__main__":
    unittest.main()
