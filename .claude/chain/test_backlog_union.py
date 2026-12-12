"""docs/BACKLOG.md merges with git's union driver (.gitattributes, R84 c):
two branches that each append an entry at the end of the same section
rebase onto each other without a conflict, as M2.4b's twice did not.
The whole merged file is pinned, its one known flaw included."""

import os
import shutil
import subprocess
import tempfile
import unittest

REPO = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))


def env():
    # Without GIT_* (a rebase --exec exports GIT_DIR) and without the
    # user's config (signing, hooks), so the test repo stands alone.
    e = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
    e.update(GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM="1",
             GIT_AUTHOR_NAME="t", GIT_AUTHOR_EMAIL="t@example.invalid",
             GIT_COMMITTER_NAME="t", GIT_COMMITTER_EMAIL="t@example.invalid")
    return e


def git(cwd, *args):
    return subprocess.run(["git"] + list(args), cwd=cwd, env=env(), check=True,
                          capture_output=True, text=True).stdout


BASE = """# Backlog

## Any time (small, independent of the milestones)

### First entry

- **Kind:** chore
- **Done when:** first

## Bugs
"""


def entry(title):
    return "### %s\n\n- **Kind:** chore\n- **Done when:** %s\n\n" % (title, title.lower())


def appended(*titles):
    # Each entry goes at the end of the first section, before "## Bugs".
    return BASE.replace("## Bugs", "".join(entry(t) for t in titles) + "## Bugs")


class BacklogUnionTest(unittest.TestCase):
    def test_repo_sets_union_for_backlog(self):
        out = git(REPO, "check-attr", "merge", "--", "docs/BACKLOG.md")
        self.assertEqual(out.strip(), "docs/BACKLOG.md: merge: union")

    def test_two_appends_rebase_without_conflict(self):
        with tempfile.TemporaryDirectory() as d:
            git(d, "init", "-q", "-b", "main")
            os.makedirs(os.path.join(d, "docs"))
            shutil.copy(os.path.join(REPO, ".gitattributes"), os.path.join(d, ".gitattributes"))
            path = os.path.join(d, "docs", "BACKLOG.md")

            def write(text):
                with open(path, "w", encoding="utf-8") as f:
                    f.write(text)

            write(BASE)
            git(d, "add", ".")
            git(d, "commit", "-q", "-m", "base")
            git(d, "switch", "-q", "-c", "slice")
            write(appended("Slice"))
            git(d, "commit", "-q", "-am", "slice appends")
            git(d, "switch", "-q", "main")
            write(appended("Main"))
            git(d, "commit", "-q", "-am", "main appends")

            r = subprocess.run(["git", "rebase", "main", "slice"], cwd=d, env=env(),
                               capture_output=True, text=True)
            self.assertEqual(r.returncode, 0, r.stdout + r.stderr)
            with open(path, encoding="utf-8") as f:
                got = f.read()
            # Both entries whole, main's first. The blank line between them
            # is lost: it is common to both sides, so git keeps it once
            # (docs/CHAIN.md, "Rebasing a branch"). The page renders the
            # same; this pins the known shape.
            want = appended("Main", "Slice").replace(
                "- **Done when:** main\n\n### Slice", "- **Done when:** main\n### Slice")
            self.assertEqual(got, want)


if __name__ == "__main__":
    unittest.main()
