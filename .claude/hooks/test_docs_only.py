"""Tests for .github/scripts/docs-only.sh and mark-ready.sh's docs fast path.

Run by `make check` (make hooktest). Each case builds a scratch git repo
with a base commit and a branch, then runs the real script (with the
real docs-coupled.txt) on it. The mark-ready cases put fake `make` and
`go` first on PATH and check which of them it ran.
"""

import json
import os
import re
import shlex
import shutil
import stat
import subprocess
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(os.path.dirname(HERE))
SCRIPTS = os.path.join(REPO, ".github", "scripts")
DOCS_ONLY = os.path.join(SCRIPTS, "docs-only.sh")
MARK_READY = os.path.join(HERE, "mark-ready.sh")


def read(path):
    with open(path) as f:
        return f.read()


def clean_env():
    # A git hook or rebase --exec exports GIT_DIR and friends; without
    # clearing them the scratch repo's commands would hit the real one.
    env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
    env["GIT_CONFIG_GLOBAL"] = os.devnull
    env["GIT_CONFIG_NOSYSTEM"] = "1"
    return env


class Repo:
    def __init__(self, root, files):
        self.root = root
        self.env = clean_env()
        self.git("init", "-q", "-b", "main")
        self.write(files)
        self.commit("base")
        self.base = self.rev("HEAD")
        self.git("switch", "-q", "-c", "work")

    def git(self, *args):
        return subprocess.run(
            ["git", "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", *args],
            cwd=self.root, env=self.env, check=True, capture_output=True, text=True,
        ).stdout

    def rev(self, ref):
        return self.git("rev-parse", ref).strip()

    def write(self, files):
        for path, body in files.items():
            full = os.path.join(self.root, path)
            os.makedirs(os.path.dirname(full), exist_ok=True)
            with open(full, "w") as f:
                f.write(body)

    def commit(self, msg):
        self.git("add", "-A")
        self.git("commit", "-q", "--allow-empty", "-m", msg)

    def change(self, files=(), remove=(), rename=()):
        self.write({p: "changed %s\n" % p for p in files})
        for p in remove:
            self.git("rm", "-q", p)
        for old, new in rename:
            self.git("mv", old, new)
        self.commit("change")


BASE_FILES = {
    "main.go": "package main\n",
    "a.go": "package main\n",
    "NOTES.md": "notes\n",
    "README.md": "readme\n",
    "CLAUDE.md": "claude\n",
    "docs/DESIGN.md": "design\n",
    "docs/TERMINALS.md": "terminals\n",
    "docs/chain/nits.md": "nits\n",
}


class DocsOnlyTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.repo = Repo(self.tmp.name, BASE_FILES)

    def run_(self, *args):
        return subprocess.run([DOCS_ONLY, *args], cwd=self.repo.root, env=self.repo.env, capture_output=True, text=True)

    def classify(self):
        r = self.run_(self.repo.base, "HEAD")
        self.assertEqual(r.returncode, 0, r.stderr)
        return r.stdout.strip()

    def assertDocsOnly(self, want, **change):
        self.repo.change(**change)
        self.assertEqual(self.classify(), "true" if want else "false", change)

    def assertRuns(self, commands, **change):
        """The change is docs-only, and runs these test commands (in order)."""
        self.repo.change(**change)
        self.assertEqual(self.classify().split("\n"), ["true", *commands], change)

    def test_docs_only_changes(self):
        self.assertDocsOnly(True, files=["docs/DESIGN.md", "docs/new.md", "docs/sub/x.md"], remove=["NOTES.md"])

    def test_lookalikes_of_coupled_paths_are_docs(self):
        # The patterns are whole paths: README.md is the top one only.
        self.assertDocsOnly(True, files=["docs/README.md", "tools/README.md", "docs/chainx/a.md",
                                         "docs/health.md", "docs/TERMINALS.md.md", "notestdata/a.md"])

    def test_code_and_mixed_changes_are_not(self):
        self.assertDocsOnly(False, files=["docs/DESIGN.md", "main.go"])

    def test_non_md_docs_are_not(self):
        for path in ("docs/mockups/x.html", "docs/x.MD", "docs/x.mdx", "docs/md", "protocol"):
            with self.subTest(path=path):
                self.setUp()
                self.assertDocsOnly(False, files=[path])

    def test_claude_instructions_are_not(self):
        for path in ("CLAUDE.md", "internal/ui/CLAUDE.md", ".claude/skills/x/SKILL.md", ".claude/a.md"):
            with self.subTest(path=path):
                self.setUp()
                self.assertDocsOnly(False, files=[path])

    def test_full_ci_docs_are_not(self):
        # README.md, and the rules the guides give agents, keep the full CI.
        for path in ("README.md", "CONTRIBUTING.md", "MAINTAINING.md",
                     "testdata/a.md", "tools/repo-health/testdata/notes.md", "internal/ui/testdata/x/y.md",
                     # Test data under a planning folder: the `full` line comes first.
                     "docs/chain/testdata/a.md", "docs/review/testdata/a.md"):
            with self.subTest(path=path):
                self.setUp()
                self.assertDocsOnly(False, files=[path])

    def test_planning_files_run_the_tests_that_read_them(self):
        cmds = list_commands()
        for path, pattern in (("docs/PLAN.md", "docs/PLAN.md"), ("docs/TERMINALS.md", "docs/TERMINALS.md"),
                              ("docs/BACKLOG.md", "docs/BACKLOG.md"), ("docs/backlog/bugs/x.md", "docs/backlog/*"),
                              ("docs/tooling/parked/other/x.md", "docs/tooling/*"),
                              ("docs/health/2026-12-04-m2.2.md", "docs/health/*"), ("docs/journal/x.md", "docs/journal/*"),
                              ("docs/chain/nits.md", "docs/chain/*"), ("docs/chain/proposals.md", "docs/chain/*"),
                              ("docs/review/STANDARDS.md", "docs/review/*"), ("docs/review/nits/fix/x.md", "docs/review/*"),
                              ("docs/review/patterns/a.md", "docs/review/*")):
            with self.subTest(path=path):
                self.setUp()
                self.assertNotIn(cmds[pattern], ("", "full"))
                self.assertRuns([cmds[pattern]], files=[path, "docs/DESIGN.md"])

    def test_deleting_a_planning_file_runs_its_tests(self):
        self.assertRuns([list_commands()["docs/TERMINALS.md"]], remove=["docs/TERMINALS.md"])

    def test_deleting_a_full_ci_doc_is_not(self):
        self.assertDocsOnly(False, remove=["README.md"])

    def test_rename_counts_both_sides(self):
        # Without --no-renames, a.go -> a.md would list only a.md.
        self.assertDocsOnly(False, rename=[("a.go", "docs/a.md")])
        self.setUp()
        self.assertDocsOnly(False, rename=[("docs/DESIGN.md", "docs/DESIGN.go")])
        self.setUp()
        self.assertDocsOnly(True, rename=[("docs/DESIGN.md", "docs/OLD.md")])

    def test_control_characters_in_a_name_are_not(self):
        self.assertDocsOnly(False, files=["docs/a\nb.md"])

    def test_no_change_is_not(self):
        self.assertDocsOnly(False)

    def test_only_the_branchs_own_changes_count(self):
        # main moves on with code after the branch point: BASE...HEAD
        # diffs from the merge base, so the branch is still docs-only.
        self.repo.change(files=["docs/DESIGN.md"])
        self.repo.git("switch", "-q", "main")
        self.repo.change(files=["main.go"])
        main = self.repo.rev("HEAD")
        self.repo.git("switch", "-q", "work")
        r = self.run_(main, "HEAD")
        self.assertEqual((r.returncode, r.stdout), (0, "true\n"), r.stderr)

    def test_errors_exit_2(self):
        for args in ((), ("HEAD",), ("a", "b", "c"), ("no-such-ref", "HEAD")):
            with self.subTest(args=args):
                r = self.run_(*args)
                self.assertEqual(r.returncode, 2, r.stdout)
                self.assertEqual(r.stdout, "")
                self.assertIn("docs-only.sh", r.stderr)

    def with_list(self, text):
        """docs-only.sh in a folder of its own (outside the repo), next to this docs-coupled.txt."""
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        d = tmp.name
        shutil.copy(DOCS_ONLY, d)
        with open(os.path.join(d, "docs-coupled.txt"), "w") as f:
            f.write(text)
        return os.path.join(d, "docs-only.sh")

    def classify_with(self, text, files):
        script = self.with_list(text)
        self.repo.write({p: "x %s\n" % p for p in files})
        self.repo.commit("change")
        r = subprocess.run([script, self.repo.base, "HEAD"], cwd=self.repo.root, env=self.repo.env,
                           capture_output=True, text=True)
        self.assertEqual(r.returncode, 0, r.stderr)
        return r.stdout.splitlines()

    LIST = ("# comment\n\n  FULL.md   full\nnocmd.md\na/x.md full\na/*  cmd-a\n"
            "b/*\tcmd b 'two words'  \nc/*  cmd-a\n")

    def test_commands_once_each_in_file_order(self):
        self.assertEqual(self.classify_with(self.LIST, ["b/z.md", "c/y.md", "a/w.md", "other.md"]),
                         ["true", "cmd-a", "cmd b 'two words'"])

    def test_a_doc_no_line_lists_runs_nothing_more(self):
        self.assertEqual(self.classify_with(self.LIST, ["other.md"]), ["true"])

    def test_full_or_no_command_runs_the_full_ci(self):
        for files in (["FULL.md"], ["nocmd.md"], ["a/w.md", "FULL.md"], ["a/w.md", "main.go"]):
            with self.subTest(files=files):
                self.setUp()
                self.assertEqual(self.classify_with(self.LIST, files), ["false"])

    def test_the_first_matching_line_wins(self):
        # a/x.md is `full` above `a/*`.
        self.assertEqual(self.classify_with(self.LIST, ["a/x.md"]), ["false"])

    def test_missing_pattern_file_exits_2(self):
        d = os.path.join(self.tmp.name, "bin")
        os.mkdir(d)
        shutil.copy(DOCS_ONLY, d)
        self.repo.change(files=["docs/DESIGN.md"])
        r = subprocess.run([os.path.join(d, "docs-only.sh"), self.repo.base, "HEAD"],
                           cwd=self.repo.root, env=self.repo.env, capture_output=True, text=True)
        self.assertEqual((r.returncode, r.stdout), (2, ""))
        self.assertIn("docs-coupled.txt", r.stderr)


def list_commands():
    """The real docs-coupled.txt: pattern -> command (the rest of its line)."""
    out = {}
    for line in read(os.path.join(SCRIPTS, "docs-coupled.txt")).splitlines():
        line = line.strip()
        if line and not line.startswith("#"):
            pat, *cmd = re.split(r"\s+", line, maxsplit=1)
            out.setdefault(pat, cmd[0] if cmd else "")
    return out


def step_run(workflow, marker):
    """The run: block of the workflow's step whose first line is marker, dedented."""
    lines = read(os.path.join(REPO, ".github", "workflows", workflow)).splitlines()
    at = next(i for i, l in enumerate(lines) if l.strip() == marker)
    run = next(i for i in range(at, len(lines)) if lines[i].strip() == "run: |")
    indent = len(lines[run]) - len(lines[run].lstrip()) + 2
    block = []
    for l in lines[run + 1:]:
        if l.strip() and len(l) - len(l.lstrip()) < indent:
            break
        block.append(l[indent:])
    return "\n".join(block) + "\n"


def changes_job(workflow):
    """The text of a workflow's changes job, up to the next job."""
    text = read(os.path.join(REPO, ".github", "workflows", workflow))
    m = re.search(r"^  changes:\n(?:(?:    .*)?\n)+", text, re.M)
    return m.group(0)


def workflow_jobs(workflow):
    """Each job of a workflow: its name and its lines, up to the next job."""
    return split_jobs(read(os.path.join(REPO, ".github", "workflows", workflow)))


def split_jobs(text):
    parts = re.split(r"^  ([\w-]+):[ \t]*(?:#.*)?\n", text[text.index("\njobs:\n"):], flags=re.M)
    return dict(zip(parts[1::2], parts[2::2]))


def parse_outputs(text):
    """A $GITHUB_OUTPUT file: name=value lines and name<<DELIM blocks."""
    out, lines = {}, text.split("\n")
    i = 0
    while i < len(lines):
        line = lines[i]
        i += 1
        if "<<" in line and ("=" not in line or line.index("<<") < line.index("=")):
            name, delim = line.split("<<", 1)
            body = []
            while lines[i] != delim:
                body.append(lines[i])
                i += 1
            i += 1
            out[name] = "\n".join(body)
        elif "=" in line:
            name, value = line.split("=", 1)
            out[name] = value
    return out


def classify_step(workflow):
    return step_run(workflow, "- id: classify")


class JobTimeLimitTest(unittest.TestCase):
    """Every job a required check waits for has a time limit.

    Without one, a job whose runner hangs holds up its pull request for
    GitHub's 6 hours.
    """

    def limits(self, job):
        """The minutes a job's timeout-minutes can give: one number, or both of a single condition's.

        Empty for a job without one, or with one written in any other form.
        """
        m = re.search(r"^    timeout-minutes: (.*?)[ \t]*(?:[ \t]#.*)?$", job, re.M)
        if m is None:
            return []
        if m.group(1).isdecimal():
            return [int(m.group(1))]
        m = re.fullmatch(r"\$\{\{ [^&|]* && (\d+) \|\| (\d+) \}\}", m.group(1))
        return [int(n) for n in m.groups()] if m else []

    def test_every_job_has_a_limit(self):
        for workflow, gate in (("ci.yml", "ci-ok"), ("codeql.yml", "codeql-ok")):
            jobs = workflow_jobs(workflow)
            self.assertIn(gate, jobs)
            for name, job in jobs.items():
                with self.subTest(workflow=workflow, job=name):
                    limits = self.limits(job)
                    self.assertTrue(limits, "no timeout-minutes, or one that limits() cannot read")
                    self.assertLessEqual(max(limits), 60)

    def test_go_stops_a_hung_test_first(self):
        # Go's own limit prints where the test hung; the job's prints nothing.
        # It starts with each package's tests, so the job needs time for what
        # comes before. The docs job's commands use Go's default, 10 minutes.
        jobs = workflow_jobs("ci.yml")
        go = int(re.search(r"^        run: go test .*-timeout=(\d+)m ", jobs["test"], re.M).group(1))
        self.assertGreaterEqual(min(self.limits(jobs["test"]), default=0), go + 10)
        # With -race (not on a pull request: the second limit), racetest.py
        # runs two or more go test commands at a time, and a part may start only
        # after the ones before it were stopped at their limit. Only the Linux
        # jobs: the macOS one runs every part, and its rounds fill the limit.
        m = re.search(r"^        parts: .* \|\| fromJSON\('(\[.*\])'\) \}\}$", jobs["test"], re.M)
        rounds = (max(len(p.split()) for p in json.loads(m.group(1))) + 1) // 2
        self.assertIn("timeout-minutes: ${{ github.event_name == 'pull_request' && ", jobs["test"])
        race = int(re.search(r'"-timeout=(\d+)m"', read(os.path.join(REPO, ".claude", "scripts", "racetest.py"))).group(1))
        self.assertGreaterEqual(self.limits(jobs["test"])[1], rounds * race + 10)
        self.assertGreaterEqual(min(self.limits(jobs["docs"]), default=0), 10 + 5)

    def test_reading_a_limit(self):
        for value, want in (
            ("15", [15]),
            ("15 # a cold cache is slow", [15]),
            ("${{ github.event_name == 'push' && 30 || 45 }}", [30, 45]),
            ("${{ a == 'x' && 360 || a == 'y' && 25 || 45 }}", []),  # not half read
            ("${{ matrix.limit }}", []),
        ):
            with self.subTest(value=value):
                self.assertEqual(self.limits(f"    timeout-minutes: {value}\n"), want)
        self.assertEqual(self.limits("    runs-on: ubuntu-latest\n"), [])

    def test_a_commented_job_is_a_job_of_its_own(self):
        jobs = split_jobs("\njobs:\n  build:\n    timeout-minutes: 10\n  e2e: # slow\n    steps:\n")
        self.assertEqual(jobs, {"build": "    timeout-minutes: 10\n", "e2e": "    steps:\n"})


GATE = "- name: every job of the path passed"


class GateTest(unittest.TestCase):
    """ci-ok and codeql-ok, the required checks: they pass only when every job of the chosen path passed."""

    def gate(self, workflow, **results):
        r = subprocess.run(["bash", "-e", "-c", step_run(workflow, GATE)], env={**clean_env(), **results},
                           capture_output=True, text=True)
        return r.returncode == 0

    CI_FULL = {"CHANGES": "success", "DOCS": "skipped", "TEST": "success", "LINT": "success",
               "HOOKTEST": "success", "VULNCHECK": "success", "BUILD": "success", "DOCS_ONLY": "false"}
    CI_DOCS = {"CHANGES": "success", "DOCS": "success", "TEST": "skipped", "LINT": "skipped",
               "HOOKTEST": "skipped", "VULNCHECK": "skipped", "BUILD": "skipped", "DOCS_ONLY": "true"}

    def test_gate_covers_every_job(self):
        # A job left out of the gate could fail and the PR still merge.
        for workflow, gate in (("ci.yml", "ci-ok"), ("codeql.yml", "codeql-ok")):
            text = read(os.path.join(REPO, ".github", "workflows", workflow))
            jobs = list(workflow_jobs(workflow))
            body = text[text.index(f"\n  {gate}:\n"):]
            needs = re.search(r"^    needs: \[(.*)\]$", body, re.M).group(1).split(", ")
            jobs.remove(gate)
            self.assertIn("changes", jobs)
            self.assertCountEqual(needs, jobs, workflow)
            run = step_run(workflow, GATE)
            for job in jobs:
                with self.subTest(workflow=workflow, job=job):
                    var = job.upper().replace("-", "_")
                    self.assertRegex(body, rf"(?m)^ +{var}: \$\{{\{{ needs\.{re.escape(job)}\.result \}}\}}$")
                    self.assertIn(f"{job}=${var}", run)

    def test_ci_ok_passes_each_path(self):
        self.assertTrue(self.gate("ci.yml", **self.CI_FULL))
        self.assertTrue(self.gate("ci.yml", **self.CI_DOCS))

    def test_ci_ok_fails_a_job_of_the_path_not_passing(self):
        for path, base in (("full", self.CI_FULL), ("docs", self.CI_DOCS)):
            for job, result in base.items():
                if job == "DOCS_ONLY" or result != "success":
                    continue
                for bad in ("failure", "cancelled", "skipped"):
                    with self.subTest(path=path, job=job, result=bad):
                        self.assertFalse(self.gate("ci.yml", **{**base, job: bad}))

    def test_ci_ok_fails_a_failed_classifier(self):
        # The changes job failed: docs_only is empty, the full jobs ran.
        self.assertFalse(self.gate("ci.yml", **{**self.CI_FULL, "CHANGES": "failure", "DOCS_ONLY": ""}))

    def test_codeql_ok(self):
        full = {"CHANGES": "success", "ANALYZE": "success", "DOCS_ONLY": "false"}
        docs = {"CHANGES": "success", "ANALYZE": "skipped", "DOCS_ONLY": "true"}
        self.assertTrue(self.gate("codeql.yml", **full))
        self.assertTrue(self.gate("codeql.yml", **docs))
        for bad in ("failure", "cancelled", "skipped"):
            with self.subTest(analyze=bad):
                self.assertFalse(self.gate("codeql.yml", **{**full, "ANALYZE": bad}))
                self.assertFalse(self.gate("codeql.yml", **{**full, "ANALYZE": bad, "DOCS_ONLY": ""}))
            with self.subTest(changes=bad):
                self.assertFalse(self.gate("codeql.yml", **{**docs, "CHANGES": bad}))


class DocsTestsStepTest(unittest.TestCase):
    """ci.yml's docs job runs each command of the changes job's tests output."""

    STEP = "- name: tests that read the changed docs"

    def run_step(self, tests):
        with tempfile.TemporaryDirectory() as d:
            log = os.path.join(d, "log")
            r = subprocess.run(["bash", "-e", "-c", step_run("ci.yml", self.STEP)], cwd=d,
                               env={**clean_env(), "TESTS": tests.replace("LOG", log)}, capture_output=True, text=True)
            return r.returncode, (read(log).splitlines() if os.path.exists(log) else [])

    def test_runs_each_command(self):
        self.assertEqual(self.run_step("echo 'one two' >> LOG\necho three >> LOG"), (0, ["one two", "three"]))

    def test_a_failing_command_fails_the_step(self):
        code, ran = self.run_step("false\necho after >> LOG")
        self.assertNotEqual(code, 0)
        self.assertEqual(ran, [])

    def test_no_commands(self):
        self.assertEqual(self.run_step(""), (0, []))


class ClassifyStepTest(unittest.TestCase):
    """The changes job's classify step, in ci.yml and codeql.yml, run on scratch repos.

    It takes the classifier and its list from the default branch, never
    from the pull request, and measures from that branch.
    """

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        root = os.path.join(self.tmp.name, "repo")
        os.mkdir(root)
        files = dict(BASE_FILES)
        for name in ("docs-only.sh", "docs-coupled.txt"):
            files[".github/scripts/" + name] = read(os.path.join(SCRIPTS, name))
        self.repo = Repo(root, {})
        self.repo.git("switch", "-q", "main")
        self.repo.write(files)
        os.chmod(os.path.join(root, ".github/scripts/docs-only.sh"), 0o755)
        self.repo.commit("base")
        self.repo.git("update-ref", "refs/remotes/origin/main", "HEAD")
        self.repo.git("switch", "-q", "-C", "work")
        self.temp = os.path.join(self.tmp.name, "runner")
        os.mkdir(self.temp)

    def classify(self, workflow="ci.yml", event="pull_request", outputs=False):
        out = os.path.join(self.tmp.name, "output")
        open(out, "w").close()
        env = {**self.repo.env, "EVENT": event, "DEFAULT_BRANCH": "main", "HEAD_SHA": self.repo.rev("HEAD"),
               "RUNNER_TEMP": self.temp, "GITHUB_OUTPUT": out}
        r = subprocess.run(["bash", "-e", "-c", classify_step(workflow)], cwd=self.repo.root, env=env,
                           capture_output=True, text=True)
        self.assertEqual(r.returncode, 0, r.stderr)
        if outputs:
            return parse_outputs(read(out))
        return re.findall(r"^docs_only=(.*)$", read(out), re.M)

    def test_tests_output(self):
        # main's list gives docs/TERMINALS.md two commands' worth of line.
        self.repo.git("switch", "-q", "main")
        self.repo.write({".github/scripts/docs-coupled.txt":
                         "docs/TERMINALS.md  go test ./internal/ui && echo 'a b'\ndocs/chain/*  make hooktest\n"})
        self.repo.commit("list")
        self.repo.git("update-ref", "refs/remotes/origin/main", "HEAD")
        self.repo.git("switch", "-q", "-C", "work")
        self.repo.change(files=["docs/TERMINALS.md", "docs/chain/nits.md", "docs/DESIGN.md"])
        self.assertEqual(self.classify(outputs=True),
                         {"docs_only": "true", "tests": "go test ./internal/ui && echo 'a b'\nmake hooktest"})
        self.repo.change(files=["main.go"])
        self.assertEqual(self.classify(outputs=True), {"docs_only": "false", "tests": ""})
        self.assertEqual(self.classify(outputs=True, event="push"), {"docs_only": "false", "tests": ""})

    def test_both_workflows_classify_alike(self):
        # The whole changes job (checkout, env, step), not only the script.
        self.assertEqual(changes_job("ci.yml"), changes_job("codeql.yml"))

    def test_docs_only_pull_request(self):
        self.repo.change(files=["docs/DESIGN.md"])
        self.assertEqual(self.classify(), ["true"])
        self.assertEqual(self.classify(event="push"), ["false"])

    def test_code_pull_request(self):
        self.repo.change(files=["main.go"])
        self.assertEqual(self.classify(), ["false"])

    def test_the_pull_requests_own_classifier_is_not_used(self):
        # The pull request makes its classifier say true for anything.
        self.repo.write({".github/scripts/docs-only.sh": "#!/bin/sh\necho true\n", "main.go": "package x\n"})
        self.repo.commit("rigged")
        self.assertEqual(self.classify(), ["false"])

    def test_measured_from_the_default_branch(self):
        # A pull request stacked on a code branch: its own step from the
        # code branch is docs, but from main it carries the code (and a
        # later retarget to main would not run the workflow again).
        self.repo.change(files=["main.go"])
        self.repo.change(files=["docs/DESIGN.md"])
        self.assertEqual(self.classify(), ["false"])

    def test_no_classifier_on_the_default_branch(self):
        self.repo.change(files=["docs/DESIGN.md"])
        self.repo.git("switch", "-q", "main")
        self.repo.git("rm", "-q", "-r", ".github")
        self.repo.commit("drop")
        self.repo.git("update-ref", "refs/remotes/origin/main", "HEAD")
        self.repo.git("switch", "-q", "work")
        self.assertEqual(self.classify(), ["false"])


class MarkReadyTest(unittest.TestCase):
    """mark-ready.sh runs archtest alone on a docs-only branch, make check otherwise.

    archtest runs with -count=1: it lists the files it scans with git
    ls-files, which the test cache does not track.
    """

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        root = os.path.join(self.tmp.name, "repo")
        os.mkdir(root)
        files = dict(BASE_FILES)
        for name in ("docs-only.sh", "docs-coupled.txt"):
            files[".github/scripts/" + name] = read(os.path.join(SCRIPTS, name))
        files[".claude/hooks/mark-ready.sh"] = read(MARK_READY)
        files[".claude/hooks/md_line_length.py"] = read(os.path.join(HERE, "md_line_length.py"))
        files[".claude/hooks/commit_trailers.py"] = read(os.path.join(HERE, "commit_trailers.py"))
        files[".claude/hooks/history_weeks.py"] = read(os.path.join(HERE, "history_weeks.py"))
        for name in ("notes_numbers.py", "printsafe.py"):
            files[".claude/scripts/" + name] = read(os.path.join(HERE, "..", "scripts", name))
        self.repo = Repo(root, {})
        self.repo.git("switch", "-q", "main")
        self.repo.write(files)
        for p in (".github/scripts/docs-only.sh", ".claude/hooks/mark-ready.sh"):
            os.chmod(os.path.join(root, p), 0o755)
        self.repo.commit("base")
        self.repo.git("update-ref", "refs/remotes/origin/main", "HEAD")
        self.repo.git("switch", "-q", "-C", "work")
        # Fake make and go: log each call; go fails when FAIL_GO is set.
        self.bin = os.path.join(self.tmp.name, "bin")
        os.mkdir(self.bin)
        self.log = os.path.join(self.tmp.name, "log")
        for tool in ("make", "go"):
            path = os.path.join(self.bin, tool)
            with open(path, "w") as f:
                f.write('#!/bin/sh\necho "%s GOOS=${GOOS:-} $*" >> "%s"\n'
                        '[ -z "${FAIL_GO:-}" ] || [ %s != go ] || exit 1\n' % (tool, self.log, tool))
            os.chmod(path, os.stat(path).st_mode | stat.S_IXUSR)
        self.repo.env["PATH"] = self.bin + os.pathsep + self.repo.env["PATH"]

    def mark(self, **env):
        r = subprocess.run([os.path.join(self.repo.root, ".claude", "hooks", "mark-ready.sh")],
                           cwd=self.repo.root, env={**self.repo.env, **env}, capture_output=True, text=True)
        calls = read(self.log).splitlines() if os.path.exists(self.log) else []
        marker = os.path.join(self.repo.root, ".git", "claude-pr-ready")
        marked = read(marker).strip() if os.path.exists(marker) else None
        return r, calls, marked

    def test_docs_only_branch_runs_archtest_only(self):
        self.repo.change(files=["docs/DESIGN.md"])
        r, calls, marked = self.mark()
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(calls, ["go GOOS= test -count=1 ./internal/archtest"])
        self.assertEqual(marked, self.repo.rev("HEAD"))
        self.assertIn("docs-only", r.stdout)

    def use_list(self, text):
        self.repo.write({".github/scripts/docs-coupled.txt": text})
        self.repo.commit("list")
        self.repo.git("update-ref", "refs/remotes/origin/main", "HEAD")

    def test_planning_branch_runs_archtest_and_its_tests(self):
        self.use_list("docs/PLAN.md  go test ./tools/x\ndocs/chain/*  make hooktest\nREADME.md full\n")
        self.repo.change(files=["docs/PLAN.md", "docs/chain/nits.md"])
        r, calls, marked = self.mark()
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(calls, ["go GOOS= test -count=1 ./internal/archtest", "go GOOS= test ./tools/x", "make GOOS= hooktest"])
        self.assertEqual(marked, self.repo.rev("HEAD"))
        self.assertIn("go test ./tools/x", r.stdout)

    def test_failing_planning_test_marks_nothing(self):
        self.use_list("docs/PLAN.md  make hooktest && go test ./tools/x\n")
        self.repo.change(files=["docs/PLAN.md"])
        r, calls, marked = self.mark(FAIL_GO="1")
        self.assertNotEqual(r.returncode, 0)
        self.assertEqual(calls, ["go GOOS= test -count=1 ./internal/archtest"])
        self.assertIsNone(marked)
        os.remove(self.log)
        # archtest passes, the list's own go test fails
        with open(os.path.join(self.bin, "go"), "w") as f:
            f.write('#!/bin/sh\necho "go $*" >> "%s"\n[ "$3" = ./internal/archtest ]\n' % self.log)
        r, calls, marked = self.mark()
        self.assertNotEqual(r.returncode, 0)
        self.assertEqual(calls, ["go test -count=1 ./internal/archtest", "make GOOS= hooktest", "go test ./tools/x"])
        self.assertIsNone(marked)

    def test_other_branch_runs_make_check(self):
        self.repo.change(files=["docs/DESIGN.md", "main.go"])
        r, calls, marked = self.mark()
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(calls[0], "make GOOS= check")
        self.assertFalse([c for c in calls if "./internal/archtest" in c], calls)
        if os.uname().sysname == "Darwin":
            self.assertEqual(calls[1:], ["go GOOS=linux vet ./..."])
        self.assertEqual(marked, self.repo.rev("HEAD"))

    def log_path(self):
        return subprocess.run(["git", "rev-parse", "--path-format=absolute", "--git-path", "claude-mark-ready.log"],
                              cwd=self.repo.root, env=self.repo.env, capture_output=True, text=True,
                              check=True).stdout.strip()

    def fail_make(self, output, code=2, err=""):
        # A make that prints err on stderr, then output on stdout, then
        # exits with code (unittest writes its FAIL: lines to stderr).
        for name, text in (("make.out", output), ("make.err", err)):
            with open(os.path.join(self.bin, name), "w") as f:
                f.write(text)
        with open(os.path.join(self.bin, "make"), "w") as f:
            f.write("#!/bin/sh\nd=%s\ncat \"$d/make.err\" >&2\ncat \"$d/make.out\"\nexit %d\n"
                    % (shlex.quote(self.bin), code))

    def head_line(self):
        return "mark-ready: make check on %s\n" % self.repo.rev("HEAD")

    def test_red_make_check_names_the_failed_tests_last_and_keeps_its_log(self):
        # The flaky hooktest entry (docs/TOOLING.md): a reader that keeps only
        # the tail of the long output lost unittest's FAIL line.
        err = ("======================================================================\n"
               "FAIL: test_x (test_pr_gate.GateTest.test_x)\n"
               "AssertionError: 0 != 1\n"
               "ERROR: test_y (test_rebase.RebaseTest.test_y)\n")
        out = ("--- FAIL: TestZ (0.00s)\n"
               "    --- FAIL: TestZ/case_a (0.00s)\n"
               "        got \"a\x00b\"\n"
               "FAIL\tgithub.com/x/y/internal/client\t0.1s\n"
               "FAIL\tgithub.com/x/y/internal/ui [build failed]\n"
               "panic: test timed out after 10m0s\n"
               + "".join("filler %d\n" % i for i in range(500)))
        self.fail_make(out, err=err)
        self.repo.change(files=["main.go"])
        r, _, marked = self.mark()
        self.assertNotEqual(r.returncode, 0)
        self.assertIsNone(marked)
        self.assertIn("filler 499", r.stdout)  # still shown as it runs
        self.assertIn("FAIL: test_x", r.stdout)  # stderr joins the shown output
        log = self.log_path()
        self.assertEqual(read(log), self.head_line() + err + out)
        tail = r.stderr.splitlines()[-8:]
        self.assertEqual(tail, ["mark-ready: make check failed (exit 2); its output is in " + log,
                                "FAIL: test_x (test_pr_gate.GateTest.test_x)",
                                "ERROR: test_y (test_rebase.RebaseTest.test_y)",
                                "--- FAIL: TestZ (0.00s)",
                                "    --- FAIL: TestZ/case_a (0.00s)",
                                "FAIL\tgithub.com/x/y/internal/client\t0.1s",
                                "FAIL\tgithub.com/x/y/internal/ui [build failed]",
                                "panic: test timed out after 10m0s"])
        self.assertEqual([f for f in os.listdir(os.path.dirname(log)) if ".rc." in f], [])

    def test_red_make_check_without_a_failed_test_says_so(self):
        self.fail_make("gofmt needed:\nmain.go\n", code=1)
        self.repo.change(files=["main.go"])
        r, _, marked = self.mark()
        self.assertNotEqual(r.returncode, 0)
        self.assertIsNone(marked)
        self.assertEqual(r.stderr.splitlines()[-1],
                         "mark-ready: no failed test named in it; read the log")

    def test_green_make_check_keeps_its_log(self):
        self.fail_make("ok\n", code=0)
        self.repo.change(files=["main.go"])
        r, _, marked = self.mark()
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(marked, self.repo.rev("HEAD"))
        self.assertIn("ok\n", r.stdout)
        log = self.log_path()
        self.assertEqual(read(log), self.head_line() + "ok\n")
        self.assertEqual([f for f in os.listdir(os.path.dirname(log)) if ".rc." in f], [])

    def test_classifier_error_runs_make_check(self):
        # No docs-coupled.txt: docs-only.sh exits 2, so mark-ready falls back.
        self.repo.change(files=["docs/DESIGN.md"], remove=[".github/scripts/docs-coupled.txt"])
        r, calls, _ = self.mark()
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(calls[0], "make GOOS= check")

    def test_history_entry_in_the_wrong_week_marks_nothing(self):
        # Both paths: a docs-only branch, then one with code.
        self.repo.write({"HISTORY.md": "## Week of 2026-12-22\n"})
        self.repo.commit("history")
        for files in ([], ["main.go"]):
            if files:
                self.repo.change(files=files)
            r, calls, marked = self.mark()
            self.assertNotEqual(r.returncode, 0)
            self.assertIn("HISTORY.md:1: ", r.stdout)
            self.assertEqual(calls, [])
            self.assertIsNone(marked)

    def test_no_origin_main_marks_nothing(self):
        # The line-length check needs the base to know the added lines.
        self.repo.change(files=["docs/DESIGN.md"])
        self.repo.git("update-ref", "-d", "refs/remotes/origin/main")
        r, calls, marked = self.mark()
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("is origin/main a ref?", r.stderr)
        self.assertEqual(calls, [])
        self.assertIsNone(marked)

    def test_a_notes_number_on_two_entries_marks_nothing_on_either_path(self):
        text = "### N1. One\n\n### N1. Another\n"
        for files in ({"NOTES.md": text}, {"NOTES.md": text, "main.go": "package x\n"}):
            with self.subTest(files=sorted(files)):
                self.repo.git("reset", "-q", "--hard", "origin/main")
                self.repo.write(files)
                self.repo.commit("notes")
                r, calls, marked = self.mark()
                self.assertNotEqual(r.returncode, 0)
                self.assertIn("N1 is on two entries", r.stderr)
                self.assertEqual(calls, [])
                self.assertIsNone(marked)

    def test_a_long_added_md_line_marks_nothing_on_either_path(self):
        long = "word " * 20 + "\n"
        for files in ({"docs/DESIGN.md": long}, {"docs/DESIGN.md": long, "main.go": "package x\n"}):
            with self.subTest(files=sorted(files)):
                self.repo.git("reset", "-q", "--hard", "origin/main")
                if os.path.exists(self.log):
                    os.remove(self.log)
                self.repo.write(files)
                self.repo.commit("long")
                r, calls, marked = self.mark()
                self.assertNotEqual(r.returncode, 0)
                self.assertIn("docs/DESIGN.md:1: 100 columns", r.stdout)
                self.assertEqual(calls, [])
                self.assertIsNone(marked)

    def test_a_session_link_in_a_commit_marks_nothing_on_either_path(self):
        # The user's instructions forbid a session link or a Claude
        # co-author line in a commit message.
        lines = ("Claude-Session: https://claude.ai/code/session_01",
                 "Co-Authored-By: Claude Sonnet 5.5 <noreply@anthropic.com>")
        trees = ({"docs/DESIGN.md": "x\n"}, {"docs/DESIGN.md": "x\n", "main.go": "package x\n"})
        for files, line in [(f, ln) for f in trees for ln in lines]:
            with self.subTest(files=sorted(files), line=line):
                self.repo.git("reset", "-q", "--hard", "origin/main")
                if os.path.exists(self.log):
                    os.remove(self.log)
                self.repo.write(files)
                self.repo.commit("fix: x\n\n" + line)
                r, calls, marked = self.mark()
                self.assertNotEqual(r.returncode, 0)
                self.assertIn(line, r.stdout)
                self.assertEqual(calls, [])
                self.assertIsNone(marked)

    def test_failing_archtest_marks_nothing(self):
        self.repo.change(files=["docs/DESIGN.md"])
        r, _, marked = self.mark(FAIL_GO="1")
        self.assertNotEqual(r.returncode, 0)
        self.assertIsNone(marked)


class MakeCheckTest(unittest.TestCase):
    """make check runs archtest uncached, as a cached pass can miss a new file,
    and the -race tests with racetest.py."""

    def recipe(self, target):
        lines, inside = [], False
        for line in read(os.path.join(REPO, "Makefile")).splitlines():
            if inside:
                if not line.startswith("\t"):
                    break
                lines.append(line[1:])
            elif line == target + ":":
                inside = True
        self.assertTrue(lines, "no %s target in the Makefile" % target)
        return lines

    def test_check_runs_archtest_uncached(self):
        self.assertIn("go test -count=1 ./internal/archtest", self.recipe("check"))

    def test_check_runs_the_race_tests(self):
        # In UTC, with a -timeout of its own: test_racetest.py checks both.
        self.assertIn("python3 -I -B .claude/scripts/racetest.py", self.recipe("check"))


if __name__ == "__main__":
    unittest.main()
