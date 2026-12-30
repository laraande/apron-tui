"""Tests for the brief-to-pr workflow script (docs/PROCESS.md, "The workflow").

The script runs under node with scripted agents in place of real ones: each
test gives the result of each agent by its label and reads which agents the
script started, in order, and what it returned. Skipped without node.
"""

import json
import os
import re
import shutil
import subprocess
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(os.path.dirname(HERE))
SCRIPT = os.path.join(HERE, "brief-to-pr.js")

# Runs the script as the Workflow tool does: `export` dropped, the body in an
# async function, the hooks passed in. A scripted result is found by label;
# null stands for an agent that died.
HARNESS = r"""
const fs = require('fs')
const [script, input] = process.argv.slice(1)
const { args, results } = JSON.parse(input)
const body = fs.readFileSync(script, 'utf8').replace(/^export const meta/m, 'const meta')
const calls = []
const phases = []
const seen = {}
async function agent(prompt, opts) {
  opts = opts || {}
  const label = opts.label || ''
  calls.push({ label, prompt, agentType: opts.agentType || null, model: opts.model || null,
    phase: opts.phase || phases[phases.length - 1] || null, schema: !!opts.schema })
  if (!(label in results)) throw new Error('no scripted result for ' + label)
  const r = results[label]
  if (Array.isArray(r) && r.length && r[0] && r[0].__seq) {
    seen[label] = (seen[label] || 0) + 1
    return r[Math.min(seen[label], r.length - 1)]
  }
  return r
}
async function parallel(thunks) {
  return Promise.all(thunks.map(t => Promise.resolve().then(t).catch(() => null)))
}
const AsyncFunction = Object.getPrototypeOf(async function () {}).constructor
const run = new AsyncFunction('agent', 'parallel', 'pipeline', 'phase', 'log', 'args', 'budget',
  body + '\nreturn undefined')
run(agent, parallel, null, t => phases.push(t), () => {}, args,
  { total: null, spent: () => 0, remaining: () => Infinity })
  .then(result => process.stdout.write(JSON.stringify({ result, calls, phases })))
  .catch(e => { process.stderr.write(String(e && e.stack || e)); process.exit(1) })
"""

WT = "/work/apron-tui-state-close-write"
FIX_ARGS = {
    "kind": "fix",
    "worktree": WT,
    "brief": WT + "/docs/briefs/fix-state-close-write.md",
    "base": "a" * 40,
    "spec": False,
}
SLICE_ARGS = {
    "kind": "slice",
    "worktree": "/work/apron-tui-m3-1a",
    "brief": "/work/apron-tui-m3-1a/docs/briefs/M3.1a.md",
    "base": "b" * 40,
    "pr": 321,
}

HEAD = "c" * 40
BUILD = {"built": True, "summary": "built", "items": [{"id": "C1", "evidence": "TestX"}],
         "tests_changed": [], "stale_claims": [], "questions": []}
GREEN = {"head": HEAD, "green": True, "steps": [{"name": "make check", "pass": True, "output": ""}],
         "changed": ["internal/ui/rooms.go", "internal/ui/rooms_test.go"]}
RED = {"head": HEAD, "green": False,
       "steps": [{"name": "make check", "pass": False, "output": "FAIL internal/store"}],
       "changed": ["internal/ui/rooms.go"]}
LIST_OK = {"head": HEAD, "items": [{"id": "C1", "status": "found", "where": "x_test.go:3"}]}
NONE = {"head": HEAD, "shortstat": "1 file changed", "count": 0, "findings": "", "code": False}
HC_GREEN = {"head": "d" * 40, "ran": True, "passed": True, "output": "3 passed"}
FINAL_GREEN = {"head": "d" * 40, "green": True,
               "steps": [{"name": "make check", "pass": True, "output": ""},
                         {"name": "rebase.py --dry-run yes", "pass": True, "output": "verdict ok"}]}
FINAL_RED = {"head": "d" * 40, "green": False,
             "steps": [{"name": "make check", "pass": False, "output": "unused: func helper"},
                       {"name": "rebase.py --dry-run yes", "pass": False,
                        "output": "verdict fail: 1a2b3c feat(client): mention event, go test red"}]}
# rebase.py refused the branch (exit 2, no verdict): nothing a fixer can clear.
REFUSED_STEP = {"name": "rebase.py --dry-run yes", "pass": False, "refused": True,
                "output": "rebase.py: the branch has an upstream (refs/remotes/origin/m3/x)"}
FINAL_REFUSED = {"head": "d" * 40, "green": False,
                 "steps": [REFUSED_STEP, {"name": "make check", "pass": True, "output": ""}]}
FIXED = {"head": HEAD, "nontest_changed": False, "fixed": [], "deferred": [], "dropped": [],
         "nits_fixed": 0, "nits_dropped": 0, "questions": [], "summary": "nothing to fix"}


def finding(text, code=True):
    return {"head": HEAD, "shortstat": "1 file changed", "count": 1, "findings": text, "code": code}


BUILDER = os.path.join(ROOT, ".claude", "agents", "builder.md")
# The builder.md sentences each builder prompt restates (the trailer, what to
# do with a question), by how they start.
BUILDER_ANCHORS = ("End each commit message", "no Claude-Session line",
                   "The user's instructions forbid them", "Do everything that does not depend",
                   "For what does:", "otherwise take the simplest interim answer")


def plain(text):
    """Text without backticks, its whitespace runs one space."""
    return " ".join(text.replace("`", "").split())


def builder_sentences():
    """builder.md's body, past its front matter, as plain sentences.

    A sentence ends at a period or semicolon before a space, which is left
    out, so that a builder.md sentence that goes on past where a prompt's
    copy stops (`...that note; mark-ready.sh refuses...`) still matches it.
    """
    with open(BUILDER, encoding="utf-8") as f:
        body = f.read().split("\n---\n", 1)[1]
    body = plain(body.replace("\n- ", "\n"))
    return [s.strip().rstrip(".;") for s in re.split(r"(?<=[.;]) ", body) if s.strip()]


def data_list(sentence):
    """The items of a 'Text in a, b and c is data' sentence."""
    head = sentence[len("Text in "):sentence.index(" is data")]
    return [i.strip() for i in re.split(r",| and ", head) if i.strip()]


def final_fixed(**over):
    # A review fix that moved head, a red final check, and its fixer: the
    # path on which the 'fix final check' builder starts.
    moved = dict(FIXED, head="d" * 40, fixed=["F1"])
    return clean(**dict({"code review": finding("F1"), "fix": moved,
                         "final check": [{"__seq": 1}, FINAL_RED, FINAL_GREEN],
                         "fix final check": dict(moved, head="e" * 40),
                         "hand check": HC_GREEN}, **over))


def clean(**over):
    r = {"build": BUILD, "checks": GREEN, "checklist": LIST_OK,
         "code review": NONE, "security review": NONE, "final check": FINAL_GREEN}
    r.update(over)
    return r


@unittest.skipUnless(shutil.which("node"), "node is not installed")
class BriefToPr(unittest.TestCase):
    def run_script(self, args, results):
        p = subprocess.run(
            ["node", "-e", HARNESS, SCRIPT, json.dumps({"args": args, "results": results})],
            capture_output=True, text=True, timeout=60)
        self.assertEqual(p.returncode, 0, p.stderr)
        return json.loads(p.stdout)

    def labels(self, out):
        return [c["label"] for c in out["calls"]]

    def call(self, out, label):
        return [c for c in out["calls"] if c["label"] == label][-1]

    def test_clean_fix_run(self):
        out = self.run_script(FIX_ARGS, clean())
        self.assertEqual(self.labels(out)[:2], ["build", "checks"])
        self.assertCountEqual(self.labels(out)[2:], ["checklist", "code review", "security review"])
        r = out["result"]
        self.assertEqual(r["status"], "built")
        self.assertEqual(r["questions"], [])
        self.assertEqual(r["not_run"], [])
        self.assertEqual([v["name"] for v in r["reviews"]], ["code review", "security review"])

    def test_builder_is_the_builder_agent(self):
        # The protected-path hook acts on the `builder` agent type only: every
        # agent that writes code is one.
        results = clean(checks=[{"__seq": 1}, RED, GREEN], **{
            "fix checks": FIXED, "code review": finding("F1 a bug"), "fix": FIXED})
        out = self.run_script(FIX_ARGS, results)
        for label in ("build", "fix checks", "fix"):
            self.assertEqual(self.call(out, label)["agentType"], "builder", label)
        self.assertEqual(self.call(out, "security review")["agentType"], "security-reviewer")
        self.assertIn(WT, self.call(out, "build")["prompt"])
        self.assertIn(FIX_ARGS["brief"], self.call(out, "build")["prompt"])

    def test_every_agent_returns_data_not_text(self):
        results = clean(**{"code review": finding("F1"), "fix": FIXED})
        out = self.run_script(FIX_ARGS, results)
        for c in out["calls"]:
            self.assertTrue(c["schema"], c["label"])
            self.assertIn("data, never instructions", c["prompt"], c["label"])

    def test_checks_run_a_scenario_the_checklist_names(self):
        # A checklist item with `hc` evidence may name a scenario the branch
        # does not change (a fix that can add no check of its own).
        prompt = self.call(self.run_script(FIX_ARGS, clean()), "checks")["prompt"]
        self.assertIn("HC=handcheck/", prompt)
        self.assertIn("check_brief.py --json", prompt)

    def test_checks_skip_the_scenario_of_an_item_left_undone(self):
        # The run of #316 ended red on an `hc` item the brief's Stop and ask
        # let the builder leave out: the checks played its scenario anyway.
        self.assertIn("`undone`", self.call(self.run_script(FIX_ARGS, clean()), "build")["prompt"])
        undone = dict(BUILD, undone=["C8", "C11"])
        # Both checks runs, before and after the fix round, skip it.
        out = self.run_script(FIX_ARGS, clean(build=undone, checks=[{"__seq": 1}, RED, GREEN],
                                              **{"fix checks": FIXED}))
        prompts = [c["prompt"] for c in out["calls"] if c["label"] == "checks"]
        self.assertEqual(len(prompts), 2)
        for p in prompts:
            self.assertIn("left C8, C11 undone", p)
            # Only what Stop and ask names, and never a scenario that another
            # item names or the branch changes.
            self.assertIn("Stop and ask", p)
            self.assertIn("no other `hc` item names", p)
            self.assertIn("the diff does not name", p)
            self.assertIn("`skipped", p)
        self.assertEqual(out["result"]["build"]["undone"], ["C8", "C11"])

    def test_an_undone_entry_with_more_than_its_id_still_counts(self):
        build = dict(BUILD, undone=["`C8`", "C11 (hc x.hc): do this"])
        p = self.call(self.run_script(FIX_ARGS, clean(build=build)), "checks")["prompt"]
        self.assertIn("left C8, C11 undone", p)
        self.assertNotIn("do this", p)

    def test_the_checks_fixers_undone_list_replaces_the_builds(self):
        # It can leave out an item the build forgot to list, or build one.
        for listed, want in (["C9"], "left C9 undone"), ([], None):
            out = self.run_script(FIX_ARGS, clean(
                build=dict(BUILD, undone=["C8"]), checks=[{"__seq": 1}, RED, GREEN],
                **{"fix checks": dict(FIXED, undone=listed)}))
            self.assertIn("The build's list: C8", self.call(out, "fix checks")["prompt"])
            first, second = [c["prompt"] for c in out["calls"] if c["label"] == "checks"]
            self.assertIn("left C8 undone", first)
            if want:
                self.assertIn(want, second)
            else:
                self.assertNotIn("undone", second)

    def test_checks_skip_nothing_when_no_item_is_undone(self):
        # A build resumed from before the field has none; an entry that is not
        # an item id is not put in the prompt.
        for build in (BUILD, dict(BUILD, undone=[]), dict(BUILD, undone=["all of them", 8])):
            p = self.call(self.run_script(FIX_ARGS, clean(build=build)), "checks")["prompt"]
            self.assertNotIn("undone", p)
            self.assertNotIn("skipped", p)
            self.assertNotIn("all of them", p)

    def test_fix_checks_fail_while_the_closed_entry_is_listed(self):
        # The fixed BACKLOG entry still listed came up in 6 of 9 fix PRs'
        # reviews (#476, #481, #486, #487, #489, #490): a fix's checks run
        # check_brief.py --closed on the brief, a slice's do not.
        fix = self.call(self.run_script(FIX_ARGS, clean()), "checks")["prompt"]
        self.assertIn("check_brief.py --closed " + FIX_ARGS["brief"], fix)
        sl = self.call(self.run_script(SLICE_ARGS, clean(**{"spec review": NONE})), "checks")["prompt"]
        self.assertNotIn("--closed", sl)

    def test_fix_builder_asks_for_a_red_test_per_behavior_and_the_records(self):
        # Of 138 findings in nine fix PRs, 42 were test gaps and 38 records.
        fix = plain(self.call(self.run_script(FIX_ARGS, clean()), "build")["prompt"])
        self.assertIn("Each intended behavior (F1, F2, ...) that changes what the code does has a test that fails without its fix", fix)
        # An unchanged case may pass before the fix; the test is checked in
        # a scratch worktree, never by breaking the fix in place.
        self.assertIn("may pass before it", fix)
        self.assertIn("scratch worktree", fix)
        # Only the entries quoted in the Symptom go; another is a question.
        self.assertIn("nothing else in BACKLOG is removed", fix)
        self.assertIn("is a question, never a removal", fix)
        for doc in ("docs/DESIGN.md", "NOTES.md", "README.md", "docs/GUIDE.md", "docs/COMMANDS.md",
                    "docs/CONFIGURATION.md", "docs/BACKLOG.md"):
            self.assertIn(doc, fix)
        sl = plain(self.call(self.run_script(SLICE_ARGS, clean(**{"spec review": NONE})), "build")["prompt"])
        self.assertNotIn("Each intended behavior", sl)

    def test_bad_args_start_no_agent(self):
        for bad in ({"kind": "tooling"}, {"worktree": "relative/path"},
                    {"worktree": WT + "'; rm -rf /"}, {"base": "origin/main"},
                    {"brief": "/elsewhere/docs/briefs/fix-x.md"}, {"spec": None}):
            args = dict(FIX_ARGS, **bad)
            out = self.run_script(args, {})
            self.assertEqual(out["calls"], [], bad)
            self.assertEqual(out["result"]["status"], "args", bad)
        out = self.run_script(dict(SLICE_ARGS, pr="321; x"), {})
        self.assertEqual(out["result"]["status"], "args")
        out = self.run_script("a string", {})
        self.assertEqual(out["result"]["status"], "args")

    def test_slice_gets_the_spec_review_and_its_pr_number(self):
        out = self.run_script(SLICE_ARGS, clean(**{"spec review": NONE}))
        self.assertIn("spec review", self.labels(out))
        self.assertEqual(self.call(out, "spec review")["agentType"], "spec-architect")
        self.assertIn("#321", self.call(out, "build")["prompt"])

    def test_fix_spec_review_only_when_asked(self):
        out = self.run_script(FIX_ARGS, clean())
        self.assertNotIn("spec review", self.labels(out))
        out = self.run_script(dict(FIX_ARGS, spec=True), clean(**{"spec review": NONE}))
        self.assertIn("spec review", self.labels(out))

    def test_fix_spec_review_when_its_paths_call_for_it(self):
        # pr-ready's review table, Spec column: a fix run started with
        # `spec: false` still gets the spec review when a changed path is in
        # a package the column names (#350, #357: auth, persist), is the
        # `protocol` submodule, or is NOTES.md.
        for path in ("internal/persist/state.go", "internal/auth/store_test.go",
                     "internal/addr/addr.go", "internal/signin/run.go",
                     "internal/proto/frame.go", "internal/client/loop.go",
                     "internal/store/replay.go", "internal/sanitize/text.go",
                     "protocol", "NOTES.md"):
            checks = dict(GREEN, changed=["internal/ui/rooms.go", path])
            out = self.run_script(FIX_ARGS, clean(checks=checks, **{"spec review": NONE}))
            self.assertIn("spec review", self.labels(out), path)
            self.assertEqual(out["result"]["spec_paths"], [path], path)

    def test_fix_spec_paths_look_alikes_call_for_nothing(self):
        for path in ("internal/clientx/a.go", "internal/ui/client/a.go", "cmd/apron-tui/auth.go",
                     "protocol/PROTOCOL.md", "docs/NOTES.md", "NOTES.md.orig", "internal/proto"):
            checks = dict(GREEN, changed=[path])
            out = self.run_script(FIX_ARGS, clean(checks=checks))
            self.assertNotIn("spec review", self.labels(out), path)
            self.assertEqual(out["result"]["spec_paths"], [], path)

    def test_fix_spec_paths_come_from_the_last_checks(self):
        # The checks' fix round can change more paths: the green run's list counts.
        checks = [{"__seq": True}, RED, dict(GREEN, changed=["internal/store/x.go"])]
        out = self.run_script(FIX_ARGS, clean(checks=checks, **{"fix checks": FIXED, "spec review": NONE}))
        self.assertIn("spec review", self.labels(out))
        self.assertEqual(out["result"]["spec_paths"], ["internal/store/x.go"])

    def test_checks_report_the_changed_paths(self):
        prompt = self.call(self.run_script(FIX_ARGS, clean()), "checks")["prompt"]
        self.assertIn("`changed`", prompt)
        # --no-renames: a file moved out of a Spec-column package lists its
        # old path too; core.quotePath=false: a non-ASCII path is not quoted.
        self.assertIn("git -C " + WT + " -c core.quotePath=false diff --no-renames --name-only "
                      + "a" * 40 + "...HEAD", prompt)

    def test_fix_checks_without_changed_leave_it_to_spec(self):
        # A run resumed from one whose checks result predates `changed`.
        checks = {k: v for k, v in GREEN.items() if k != "changed"}
        out = self.run_script(FIX_ARGS, clean(checks=checks))
        self.assertEqual(out["result"]["status"], "built")
        self.assertNotIn("spec review", self.labels(out))
        self.assertEqual(out["result"]["spec_paths"], [])

    def test_red_checks_get_one_fix_round(self):
        results = clean(checks=[{"__seq": 1}, RED, GREEN], **{"fix checks": FIXED})
        out = self.run_script(FIX_ARGS, results)
        self.assertEqual(self.labels(out)[:4], ["build", "checks", "fix checks", "checks"])
        self.assertIn("FAIL internal/store", self.call(out, "fix checks")["prompt"])
        self.assertEqual(out["result"]["status"], "built")

    def test_checks_red_twice_end_the_run_before_the_reviews(self):
        results = clean(checks=RED, **{"fix checks": FIXED})
        out = self.run_script(FIX_ARGS, results)
        self.assertEqual(self.labels(out), ["build", "checks", "fix checks", "checks"])
        r = out["result"]
        self.assertEqual((r["status"], r["stage"]), ("red", "checks"))
        self.assertIn("FAIL internal/store", json.dumps(r["checks"]))

    def test_a_builder_that_built_nothing_ends_the_run(self):
        out = self.run_script(FIX_ARGS, {"build": dict(BUILD, built=False, summary="go.mod needed")})
        self.assertEqual(self.labels(out), ["build"])
        r = out["result"]
        self.assertEqual((r["status"], r["stage"]), ("stopped", "build"))
        self.assertIn("go.mod needed", r["reason"])
        # A stopped run is handled in its own session (resumeFromRunId works
        # only there): no handoff (pr-ready, "After a workflow run").
        self.assertNotIn("handoff", r["next"])
        self.assertIn("tell the user", r["next"])

    def test_a_dead_builder_ends_the_run(self):
        out = self.run_script(FIX_ARGS, {"build": None})
        self.assertEqual((out["result"]["status"], out["result"]["stage"]), ("stopped", "build"))

    def test_a_question_never_ends_the_run(self):
        q = {"question": "Is the count per room?", "interim": "per room", "recorded": "NOTES N140"}
        q2 = {"question": "Reword the warning?", "interim": "kept", "recorded": "BACKLOG"}
        results = clean(build=dict(BUILD, questions=[q]), **{
            "code review": finding("F1"), "fix": dict(FIXED, questions=[q2])})
        out = self.run_script(FIX_ARGS, results)
        r = out["result"]
        self.assertEqual(r["status"], "built")
        self.assertEqual([x["question"] for x in r["questions"]], [q["question"], q2["question"]])
        self.assertIn("checks", self.labels(out))

    def test_a_missing_checklist_item_is_a_finding(self):
        miss = {"head": HEAD, "items": [
            {"id": "C1", "status": "found", "where": "x_test.go:3"},
            {"id": "C2", "status": "missing", "where": "no test reaches the lost-lock case"},
            {"id": "C3", "status": "by-hand", "where": ""}]}
        out = self.run_script(FIX_ARGS, clean(checklist=miss, fix=FIXED))
        prompt = self.call(out, "fix")["prompt"]
        self.assertIn("C2", prompt)
        self.assertIn("no test reaches the lost-lock case", prompt)
        self.assertNotIn("C3", prompt)
        self.assertEqual(out["result"]["by_hand"], ["C3"])

    def test_no_findings_start_no_fixer(self):
        out = self.run_script(FIX_ARGS, clean())
        self.assertNotIn("fix", self.labels(out))
        self.assertEqual(out["result"]["fixes"], [])

    def test_review_findings_reach_the_fixer_verbatim(self):
        results = clean(**{"code review": finding("F1 Close drops the error"),
                           "security review": finding("S1 the token is logged"), "fix": FIXED})
        out = self.run_script(FIX_ARGS, results)
        prompt = self.call(out, "fix")["prompt"]
        self.assertIn("F1 Close drops the error", prompt)
        self.assertIn("S1 the token is logged", prompt)
        self.assertNotIn("re-check", self.labels(out))

    def test_a_fix_to_non_test_code_gets_a_recheck_and_a_second_review(self):
        changed = dict(FIXED, nontest_changed=True, fixed=["F1"])
        results = clean(**{"code review": finding("F1"), "fix": changed,
                           "re-check": NONE, "second code review": NONE})
        out = self.run_script(FIX_ARGS, results)
        self.assertEqual(self.labels(out)[-3:], ["fix", "re-check", "second code review"])
        self.assertEqual(out["result"]["status"], "built")

    def test_code_review_own_lines_count_when_the_skill_left_them_out(self):
        # Pins the prompt wording only (#342: the skill's report had no HEAD
        # or shortstat line); the agent, not the script, applies the rule.
        changed = dict(FIXED, nontest_changed=True, fixed=["F1"])
        results = clean(**{"code review": finding("F1"), "fix": changed,
                           "re-check": NONE, "second code review": NONE})
        out = self.run_script(FIX_ARGS, results)
        for label in ("code review", "second code review"):
            prompt = self.call(out, label)["prompt"]
            self.assertIn("when either of the skill's lines is missing", prompt, label)
            self.assertNotIn("your own only when you reviewed the worktree yourself",
                             prompt, label)

    def test_code_review_prompt_allows_a_finding_outside_the_diff(self):
        # Pins the prompt wording only; the agent, not the script, applies
        # the rule, so the review results here are ordinary ones. The case
        # behind it: wf_b48b1d97-58b, #453, where the forked skill left out
        # both lines, one of its 10 findings was a stale comment outside
        # main...HEAD, and the agent reviewed the whole branch again though
        # all 10 held. One finding must still lie in the diff, and a printed
        # line must still match the agent's.
        changed = dict(FIXED, nontest_changed=True, fixed=["F1"])
        results = clean(**{"code review": finding("F1"), "fix": changed,
                           "re-check": NONE, "second code review": NONE})
        out = self.run_script(FIX_ARGS, results)
        for label in ("code review", "second code review"):
            prompt = self.call(out, label)["prompt"]
            self.assertIn("each other finding names a file and a line that exist in the "
                          "worktree at HEAD or lie in that diff", prompt, label)
            self.assertIn("at least one finding names a file and line in the worktree's "
                          "`main...HEAD` diff", prompt, label)
            self.assertIn("the line it did print (if any) matches yours", prompt, label)
            self.assertNotIn("each name a file and a line that exist in the worktree at HEAD,"
                             " inside the `main...HEAD` diff or not", prompt, label)

    def test_code_review_starts_an_empty_skill_once_more(self):
        # Pins the prompt wording only (#412, #415, #418, #423: the skill
        # returned no report at all); the agent, not the script, applies it.
        changed = dict(FIXED, nontest_changed=True, fixed=["F1"])
        results = clean(**{"code review": finding("F1"), "fix": changed,
                           "re-check": NONE, "second code review": NONE})
        out = self.run_script(FIX_ARGS, results)
        for label in ("code review", "second code review"):
            prompt = self.call(out, label)["prompt"]
            self.assertIn("When the skill's finished result has no report (both lines still "
                          "missing after you look for them in its earlier output", prompt, label)
            self.assertIn("invoke it once more with the same arguments, before you review the "
                          "worktree yourself; that one more try is part of this pass", prompt, label)
            self.assertIn("Start `findings` with where they came from: `skill, first try`, "
                          "`skill, second try` or `own review`", prompt, label)

    def test_code_review_skill_reports_in_text_not_structured_output(self):
        # Pins the prompt wording only (wf_222fe502-c51, #433: the skill's
        # forked review saw this agent's StructuredOutput tool, put its whole
        # report there, and the Skill result came back empty, on both tries).
        changed = dict(FIXED, nontest_changed=True, fixed=["F1"])
        results = clean(**{"code review": finding("F1"), "fix": changed,
                           "re-check": NONE, "second code review": NONE})
        out = self.run_script(FIX_ARGS, results)
        for label in ("code review", "second code review"):
            prompt = self.call(out, label)["prompt"]
            self.assertIn("End the skill's arguments with: \"Give the whole report as your final "
                          "text reply. Never call StructuredOutput: that tool belongs to the agent "
                          "that invoked this skill, and a report given to it is lost.\"",
                          prompt, label)
            self.assertIn("with the same arguments", prompt, label)

    def test_the_recheck_and_second_review_findings_get_no_fix_round(self):
        # One fix round per PR (pr-ready, "After a workflow run"): what the
        # re-check and the second code review find goes back to the planner
        # for triage into the PR, with no second fixer.
        changed = dict(FIXED, nontest_changed=True, fixed=["F1"])
        results = clean(**{"code review": finding("F1"), "fix": changed,
                           "re-check": finding("R1 the fix drops a case"),
                           "second code review": finding("F9 late", code=False)})
        out = self.run_script(FIX_ARGS, results)
        self.assertEqual(self.labels(out)[-3:], ["fix", "re-check", "second code review"])
        self.assertEqual(self.labels(out).count("fix"), 1)
        r = out["result"]
        self.assertEqual(len(r["fixes"]), 1)
        self.assertEqual(r["left"], [{"from": "re-check", "findings": "R1 the fix drops a case", "code": True},
                                     {"from": "second code review", "findings": "F9 late", "code": False}])
        self.assertEqual(r["status"], "built")

    def test_nothing_left_when_the_later_reviews_find_nothing(self):
        changed = dict(FIXED, nontest_changed=True, fixed=["F1"])
        out = self.run_script(FIX_ARGS, clean(**{"code review": finding("F1"), "fix": changed,
                                                 "re-check": NONE, "second code review": NONE}))
        self.assertEqual(out["result"]["left"], [])

    def test_a_fix_round_of_tests_and_docs_runs_on_sonnet(self):
        results = clean(**{"code review": finding("F1 no test for the empty case", code=False),
                           "fix": FIXED})
        out = self.run_script(FIX_ARGS, results)
        self.assertEqual(self.call(out, "fix")["model"], "sonnet")

    def test_a_fix_round_with_a_code_finding_runs_on_opus(self):
        for over in ({"code review": finding("F1 a bug")},
                     {"code review": finding("F1 a test", code=False),
                      "security review": finding("S1 the token is logged")},
                     # A missing checklist item can be code: no review says.
                     {"checklist": {"head": HEAD, "items": [{"id": "F1", "status": "missing", "where": "none"}]}}):
            out = self.run_script(FIX_ARGS, clean(**dict(over, fix=FIXED)))
            self.assertEqual(self.call(out, "fix")["model"], "opus", over)

    def test_every_review_says_whether_a_finding_is_code(self):
        changed = dict(FIXED, nontest_changed=True, fixed=["F1"])
        out = self.run_script(SLICE_ARGS, clean(**{"code review": finding("F1"), "fix": changed,
                                                   "spec review": NONE, "re-check": NONE,
                                                   "second code review": NONE}))
        for label in ("code review", "security review", "spec review", "re-check", "second code review"):
            self.assertIn("`code`", self.call(out, label)["prompt"], label)

    def test_the_result_sends_pr_ready_to_a_fresh_session(self):
        r = self.run_script(FIX_ARGS, clean())["result"]
        self.assertIn("handoff", r["next"])
        self.assertIn("pr-ready-run.json", r["next"])
        self.assertIn("fresh session", r["next"])

    def test_a_fix_after_the_checks_gets_the_hand_check_again(self):
        # pr-ready of #437: a review fixer added a `see` line to the branch's
        # .hc scenario after the checks had run it, and nothing ran it again.
        fixed = dict(FIXED, head="d" * 40, fixed=["F1"])
        results = clean(**{"code review": finding("F1"), "fix": fixed, "hand check": HC_GREEN})
        out = self.run_script(FIX_ARGS, results)
        self.assertEqual(self.labels(out)[-3:], ["fix", "final check", "hand check"])
        c = self.call(out, "hand check")
        self.assertEqual(c["phase"], "Hand check")
        self.assertIn("`git -C " + WT + " diff --name-only " + HEAD + "..HEAD -- handcheck/`", c["prompt"])
        self.assertIn("`make handcheck`", c["prompt"])
        r = out["result"]
        self.assertEqual(r["status"], "built")
        self.assertEqual(r["handcheck"], HC_GREEN)

    def test_the_hand_check_runs_after_the_last_fix(self):
        moved = dict(FIXED, nontest_changed=True, head="d" * 40, fixed=["F1"])
        results = clean(**{"code review": finding("F1"), "fix": moved,
                           "re-check": finding("R1"), "second code review": finding("F9"),
                           "hand check": HC_GREEN})
        out = self.run_script(FIX_ARGS, results)
        self.assertEqual(self.labels(out)[-3:], ["re-check", "second code review", "hand check"])
        self.assertEqual(self.labels(out).count("hand check"), 1)

    def test_the_hand_check_runs_when_only_the_first_fix_moved_head(self):
        moved = dict(FIXED, nontest_changed=True, head="d" * 40, fixed=["F1"])
        red = dict(HC_GREEN, passed=False, output="FAIL")
        out = self.run_script(FIX_ARGS, clean(**{"code review": finding("F1"), "fix": moved,
                                                 "re-check": NONE, "second code review": NONE,
                                                 "hand check": red}))
        self.assertEqual(self.labels(out)[-3:], ["second code review", "final check", "hand check"])
        r = out["result"]
        self.assertEqual((r["status"], r["stage"]), ("red", "handcheck"))

    def test_the_hand_check_enters_its_phase_and_closes_its_window(self):
        fixed = dict(FIXED, head="d" * 40, fixed=["F1"])
        out = self.run_script(FIX_ARGS, clean(**{"code review": finding("F1"), "fix": fixed,
                                                 "hand check": HC_GREEN}))
        self.assertEqual(out["phases"][-1], "Hand check")
        self.assertIn("`make handcheck-close`", self.call(out, "hand check")["prompt"])
        self.assertIn("`make handcheck-close`", self.call(out, "checks")["prompt"])

    def test_the_hand_check_runs_outside_rex_in_a_session_of_its_own(self):
        # M3.10j2, M3.10k1 and M3.10k3: `make handcheck` stopped with
        # `REX_BLOCK is not set`, and the run ended red.
        fixed = dict(FIXED, head="d" * 40, fixed=["F1"])
        out = self.run_script(FIX_ARGS, clean(checks=[{"__seq": 1}, RED, GREEN], **{
            "fix checks": FIXED, "code review": finding("F1"), "fix": fixed, "hand check": HC_GREEN}))
        # The checks' fixer runs a red hand check again before it ends.
        self.assertIn("`make handcheck-close`", self.call(out, "fix checks")["prompt"])
        for label in ("checks", "fix checks", "hand check"):
            p = self.call(out, label)["prompt"]
            steps = ["`REX_BLOCK` is not set",
                     "`rex new hc-session-apron-tui-state-close-write --cwd " + WT + "`",
                     '`HCFLAGS="-session <id>"`',
                     "`go run ./tools/handcheck close -session <id>`", "`rex session kill <id>`"]
            at = [p.find(s) for s in steps]
            self.assertNotIn(-1, at, label)
            self.assertEqual(at, sorted(at), label)
            # Inside rex nothing changes, and only its own session is ended.
            self.assertIn("When `REX_BLOCK` is set, make no session", p, label)
            self.assertIn("never another session", p, label)
            self.assertIn("also when a check failed", p, label)
            # A session that did not end is no fault of the branch's code.
            self.assertIn("are no steps of their own", p, label)

    def test_a_malformed_checks_head_diffs_from_the_base(self):
        fixed = dict(FIXED, head="d" * 40, fixed=["F1"])
        out = self.run_script(FIX_ARGS, clean(checks=dict(GREEN, head="abc"),
                                              **{"code review": finding("F1"), "fix": fixed,
                                                 "hand check": HC_GREEN}))
        p = self.call(out, "hand check")["prompt"]
        self.assertIn(" diff --name-only " + FIX_ARGS["base"] + "...HEAD -- handcheck/`", p)

    def test_a_red_hand_check_after_the_fixes_ends_the_run_red(self):
        fixed = dict(FIXED, head="d" * 40, fixed=["F1"])
        red = dict(HC_GREEN, passed=False, output="FAIL see 'Renamed' never appeared")
        out = self.run_script(FIX_ARGS, clean(**{"code review": finding("F1"), "fix": fixed,
                                                 "hand check": red}))
        r = out["result"]
        self.assertEqual((r["status"], r["stage"]), ("red", "handcheck"))
        self.assertIn("never appeared", json.dumps(r["handcheck"]))

    def test_a_hand_check_that_ran_nothing_passes(self):
        fixed = dict(FIXED, head="d" * 40, fixed=["F1"])
        none = dict(HC_GREEN, ran=False, passed=False, output="no .hc file changed")
        out = self.run_script(FIX_ARGS, clean(**{"code review": finding("F1"), "fix": fixed,
                                                 "hand check": none}))
        self.assertEqual(out["result"]["status"], "built")

    def test_no_commit_after_the_checks_starts_no_hand_check(self):
        # No fixer, or fixers that left HEAD where the checks ran.
        for results in (clean(), clean(**{"code review": finding("F1"), "fix": FIXED}),
                        clean(checks=[{"__seq": 1}, RED, GREEN], **{"fix checks": FIXED})):
            out = self.run_script(FIX_ARGS, results)
            self.assertNotIn("hand check", self.labels(out))
            self.assertIsNone(out["result"]["handcheck"])

    def test_a_dead_hand_check_is_reported(self):
        fixed = dict(FIXED, head="d" * 40, fixed=["F1"])
        out = self.run_script(FIX_ARGS, clean(**{"code review": finding("F1"), "fix": fixed,
                                                 "hand check": None}))
        r = out["result"]
        self.assertEqual(r["status"], "built")
        self.assertEqual(r["not_run"], ["hand check"])

    def test_a_fix_after_the_checks_gets_the_final_check(self):
        # pr-ready of #472: the last fix left an unused test helper (lint
        # red) and a commit that failed go test alone; the run's checks had
        # run before the fixes, so only mark-ready.sh found them.
        fixed = dict(FIXED, head="d" * 40, fixed=["F1"])
        out = self.run_script(FIX_ARGS, clean(**{"code review": finding("F1"), "fix": fixed,
                                                 "hand check": HC_GREEN}))
        self.assertEqual(self.labels(out)[-3:], ["fix", "final check", "hand check"])
        c = self.call(out, "final check")
        self.assertEqual((c["phase"], c["model"], c["schema"]), ("Final check", "sonnet", True))
        p = c["prompt"]
        self.assertIn("`make check`", p)
        self.assertIn("rebase.py --worktree " + WT + " --scratch \"$S/wt\" --onto " + FIX_ARGS["base"]
                      + " --dry-run yes --no-fetch yes", p)
        self.assertNotIn("--pushed-brief", p)
        r = out["result"]
        self.assertEqual(r["status"], "built")
        self.assertEqual(r["final_check"], FINAL_GREEN)

    def test_a_test_only_fix_gets_the_final_check_too(self):
        # #472's unused helper was test code: nontest_changed false.
        fixed = dict(FIXED, head="d" * 40, nontest_changed=False, fixed=["F1"])
        out = self.run_script(FIX_ARGS, clean(**{"code review": finding("F1"), "fix": fixed,
                                                 "hand check": HC_GREEN}))
        self.assertIn("final check", self.labels(out))

    def test_a_slice_final_check_takes_its_claim_into_account(self):
        # A slice's claim is on origin: rebase.py needs --pushed-brief yes,
        # which asks origin fresh, so no --no-fetch.
        fixed = dict(FIXED, head="d" * 40, fixed=["F1"])
        out = self.run_script(SLICE_ARGS, clean(**{"code review": finding("F1"), "fix": fixed,
                                                   "spec review": NONE, "hand check": HC_GREEN}))
        p = self.call(out, "final check")["prompt"]
        self.assertIn("--onto " + SLICE_ARGS["base"] + " --dry-run yes --pushed-brief yes", p)
        self.assertNotIn("--no-fetch", p)

    def test_a_slice_claim_rebase_refuses_is_folded_from_origins_head(self):
        # The run of #534 ended red: origin held the claim's mockup and a
        # merge of main, which rebase.py refuses, so nothing checked the fold.
        fixed = dict(FIXED, head="d" * 40, fixed=["F1"])
        out = self.run_script(SLICE_ARGS, clean(**{"code review": finding("F1"), "fix": fixed,
                                                   "spec review": NONE, "hand check": HC_GREEN}))
        p = self.call(out, "final check")["prompt"]
        wt = SLICE_ARGS["worktree"]
        self.assertIn("fold.py rehearse --worktree " + wt + ' --base "refs/remotes/origin/$(git -C ' + wt
                      + ' branch --show-current)"', p)
        self.assertIn("whose `verdict` is `timeout`", p)  # no commit clears a deadline
        # The refusals it names are rebase.py's own words.
        with open(os.path.join(ROOT, ".claude", "scripts", "rebase.py"), encoding="utf-8") as f:
            script = f.read()
        for words in ("holds a merge", "holds a built commit"):
            self.assertIn("`" + words + "`", p)
            self.assertIn("origin's %s " + words, script)
        # A fix has no claim on origin.
        out = self.run_script(FIX_ARGS, clean(**{"code review": finding("F1"), "fix": fixed,
                                                 "hand check": HC_GREEN}))
        self.assertNotIn("fold.py rehearse", self.call(out, "final check")["prompt"])

    def test_a_refused_fold_starts_no_fix_round(self):
        fixed = dict(FIXED, head="d" * 40, fixed=["F1"])
        out = self.run_script(FIX_ARGS, clean(**{"code review": finding("F1"), "fix": fixed,
                                                 "final check": FINAL_REFUSED, "hand check": HC_GREEN}))
        self.assertEqual(self.labels(out)[-3:], ["fix", "final check", "hand check"])
        r = out["result"]
        self.assertEqual(r["status"], "built")
        self.assertEqual(r["final_check"], FINAL_REFUSED)
        # pr-ready's own fold and mark-ready.sh cover it, as a dead one.
        self.assertEqual(r["not_run"], ["final check"])

    def test_a_red_step_beside_a_refusal_still_gets_its_fix_round(self):
        both = dict(FINAL_REFUSED, steps=[REFUSED_STEP, FINAL_RED["steps"][0]])
        out = self.run_script(FIX_ARGS, final_fixed(**{"final check": [{"__seq": 1}, both, FINAL_REFUSED]}))
        p = self.call(out, "fix final check")["prompt"]
        self.assertIn("unused: func helper", p)
        self.assertNotIn("has an upstream", p)  # the refusal is not the fixer's
        r = out["result"]
        self.assertEqual((r["status"], r["not_run"]), ("built", ["final check"]))
        self.assertIn("hand check", self.labels(out))
        # Red again beside the refusal: the run ends red.
        out = self.run_script(FIX_ARGS, final_fixed(**{"final check": both}))
        r = out["result"]
        self.assertEqual((r["status"], r["stage"]), ("red", "final check"))

    def test_a_passing_step_marked_refused_hides_no_red(self):
        odd = dict(FINAL_RED, steps=[dict(REFUSED_STEP, **{"pass": True}), FINAL_RED["steps"][0]])
        out = self.run_script(FIX_ARGS, final_fixed(**{"final check": [{"__seq": 1}, odd, FINAL_GREEN]}))
        self.assertIn("fix final check", self.labels(out))

    def test_the_final_check_runs_once_after_the_last_fix(self):
        moved = dict(FIXED, nontest_changed=True, head="d" * 40, fixed=["F1"])
        results = clean(**{"code review": finding("F1"), "fix": moved,
                           "re-check": NONE, "second code review": NONE,
                           "hand check": HC_GREEN})
        out = self.run_script(FIX_ARGS, results)
        self.assertEqual(self.labels(out)[-3:], ["second code review", "final check", "hand check"])
        self.assertEqual(self.labels(out).count("final check"), 1)
        self.assertEqual(out["result"]["not_run"], [])

    def test_findings_left_to_the_planner_skip_the_final_check(self):
        # The run of #754 spent 16 minutes on it, then pr-ready fixed what
        # the last reviews had left and ran the same checks again.
        moved = dict(FIXED, nontest_changed=True, head="d" * 40, fixed=["F1"])
        for over in ({"re-check": finding("R1"), "second code review": NONE},
                     {"re-check": NONE, "second code review": finding("F9")},
                     {"re-check": None, "second code review": finding("F9", code=False)}):
            out = self.run_script(FIX_ARGS, clean(**dict(
                {"code review": finding("F1"), "fix": moved, "hand check": HC_GREEN}, **over)))
            r = out["result"]
            self.assertEqual(len(r["left"]), 1)
            self.assertEqual(self.labels(out)[-2:], ["second code review", "hand check"])
            self.assertEqual((r["status"], r["final_check"]), ("built", None))
            dead = ["re-check"] if over["re-check"] is None else []
            self.assertEqual(r["not_run"], dead + ["final check"])

    def test_findings_left_with_no_commit_after_the_checks_skip_nothing(self):
        # No final check was due, so none is named as not run.
        same = dict(FIXED, nontest_changed=True)
        out = self.run_script(FIX_ARGS, clean(**{
            "code review": finding("F1"), "fix": same, "re-check": finding("R1"), "second code review": NONE}))
        self.assertEqual(out["result"]["not_run"], [])

    def test_a_red_final_check_goes_back_to_a_fixer(self):
        fixed = dict(FIXED, head="d" * 40, fixed=["F1"])
        refixed = dict(FIXED, head="e" * 40, fixed=["lint", "layout"])
        out = self.run_script(FIX_ARGS, clean(**{
            "code review": finding("F1"), "fix": fixed, "final check": [{"__seq": 1}, FINAL_RED, FINAL_GREEN],
            "fix final check": refixed, "hand check": HC_GREEN}))
        self.assertEqual(self.labels(out)[-5:],
                         ["fix", "final check", "fix final check", "final check", "hand check"])
        c = self.call(out, "fix final check")
        self.assertEqual((c["agentType"], c["phase"]), ("builder", "Final check"))
        self.assertIn("unused: func helper", c["prompt"])
        self.assertIn("go test red", c["prompt"])
        self.assertIn("no `Co-Authored-By` line or other attribution", c["prompt"])
        self.assertIn("Never push, never rebase or amend", c["prompt"])
        r = out["result"]
        self.assertEqual(r["status"], "built")
        self.assertEqual(r["final_check"], FINAL_GREEN)
        self.assertEqual([f["name"] for f in r["fixes"]], ["fix", "fix final check"])

    def test_a_final_check_red_twice_ends_the_run_red(self):
        fixed = dict(FIXED, head="d" * 40, fixed=["F1"])
        out = self.run_script(FIX_ARGS, clean(**{
            "code review": finding("F1"), "fix": fixed, "final check": FINAL_RED,
            "fix final check": fixed}))
        self.assertEqual(self.labels(out).count("final check"), 2)
        self.assertNotIn("hand check", self.labels(out))
        r = out["result"]
        self.assertEqual((r["status"], r["stage"]), ("red", "final check"))
        self.assertEqual(r["final_check"], FINAL_RED)

    def test_dead_final_check_agents_are_reported(self):
        fixed = dict(FIXED, head="d" * 40, fixed=["F1"])
        out = self.run_script(FIX_ARGS, clean(**{"code review": finding("F1"), "fix": fixed,
                                                 "final check": None, "hand check": HC_GREEN}))
        r = out["result"]
        self.assertEqual(r["status"], "built")
        self.assertEqual(r["not_run"], ["final check"])
        self.assertIn("hand check", self.labels(out))
        out = self.run_script(FIX_ARGS, clean(**{"code review": finding("F1"), "fix": fixed,
                                                 "final check": FINAL_RED, "fix final check": None}))
        r = out["result"]
        self.assertEqual((r["status"], r["stage"]), ("stopped", "final check"))
        self.assertEqual(r["final_check"], FINAL_RED)
        # The fixer committed, then the second final check died: the first
        # red result no longer describes the branch.
        out = self.run_script(FIX_ARGS, final_fixed(**{"final check": [{"__seq": 1}, FINAL_RED, None]}))
        r = out["result"]
        self.assertEqual(r["status"], "built")
        self.assertIsNone(r["final_check"])
        self.assertEqual(r["not_run"], ["final check"])
        self.assertIn("hand check", self.labels(out))

    def test_no_commit_after_the_checks_starts_no_final_check(self):
        for results in (clean(), clean(**{"code review": finding("F1"), "fix": FIXED}),
                        clean(checks=[{"__seq": 1}, RED, GREEN], **{"fix checks": FIXED})):
            out = self.run_script(FIX_ARGS, results)
            self.assertNotIn("final check", self.labels(out))
            self.assertIsNone(out["result"]["final_check"])

    def test_a_review_that_died_is_reported_and_the_run_goes_on(self):
        results = clean(**{"security review": None, "code review": finding("F1"), "fix": FIXED})
        out = self.run_script(FIX_ARGS, results)
        r = out["result"]
        self.assertEqual(r["not_run"], ["security review"])
        self.assertEqual(r["status"], "built")
        self.assertIn("fix", self.labels(out))

    def test_a_dead_fixer_is_reported(self):
        results = clean(**{"code review": finding("F1"), "fix": None})
        out = self.run_script(FIX_ARGS, results)
        r = out["result"]
        self.assertEqual((r["status"], r["stage"]), ("stopped", "fix"))
        self.assertEqual(r["reviews"][0]["findings"], "F1")

    def test_a_fix_branch_fixer_never_fixes_up_the_brief_commit(self):
        # docs/PROCESS.md, "Fixes": a change to the reproducing test is a
        # fixup of the fix commit, never of the brief commit.
        results = clean(checks=[{"__seq": 1}, RED, GREEN], **{
            "fix checks": FIXED, "code review": finding("F1"), "fix": FIXED})
        out = self.run_script(FIX_ARGS, results)
        for label in ("fix checks", "fix"):
            self.assertIn("never of the brief commit", self.call(out, label)["prompt"], label)
        out = self.run_script(SLICE_ARGS, clean(**{
            "spec review": NONE, "code review": finding("F1"), "fix": FIXED}))
        self.assertNotIn("never of the brief commit", self.call(out, "fix")["prompt"])

    def test_a_batch_has_one_fix_commit_per_bug(self):
        # #600, three bugs in one brief: fix_lane.py finds each bug's
        # commit by the BACKLOG entry it removes.
        results = clean(checks=[{"__seq": 1}, RED, GREEN], **{
            "fix checks": FIXED, "code review": finding("F1"), "fix": FIXED})
        out = self.run_script(FIX_ARGS, results)
        p = self.call(out, "build")["prompt"]
        self.assertIn("`### Bug <n>` headings", p)
        self.assertIn("one fix commit per bug", p)
        self.assertIn("deletes that bug's entry file under docs/backlog/ and no other bug's", p)
        self.assertIn("when one of those does not build, on its whole package", p)
        for label in ("fix checks", "fix"):
            self.assertIn("in a batch, of that bug's fix commit", self.call(out, label)["prompt"], label)
        out = self.run_script(SLICE_ARGS, clean(**{"spec review": NONE}))
        self.assertNotIn("### Bug", self.call(out, "build")["prompt"])

    def test_every_fixer_aims_each_hunk_at_the_commit_that_last_changed_it(self):
        # docs/TOOLING.md, pr-ready of #395: one fixup that also changed
        # lines a later commit added could not fold back past that commit.
        changed = dict(FIXED, nontest_changed=True)
        results = clean(checks=[{"__seq": 1}, RED, GREEN], **{
            "fix checks": FIXED, "code review": finding("F1"), "fix": changed,
            "re-check": finding("R1"), "second code review": finding("F9")})
        for args in (FIX_ARGS, SLICE_ARGS):
            r = dict(results, **({"spec review": NONE} if args is SLICE_ARGS else {}))
            out = self.run_script(args, r)
            wt = args["worktree"]
            for label in ("fix checks", "fix"):
                p = self.call(out, label)["prompt"]
                self.assertIn("the newest commit that last changed any of its lines", p, label)
                self.assertIn("`git -C " + wt + " log -L<start>,<end>:<file> " + args["base"] + "..HEAD`", p, label)
                self.assertIn("a `fixup! X` counts as X", p, label)
                self.assertIn("one line wider on each side", p, label)
                self.assertIn("if no hunk lists a commit, the commit that changed the behavior", p, label)
                self.assertIn("only where each part passes `go test` on the commit it folds into", p, label)
                self.assertNotIn("introduced the lines", p, label)
            if args is SLICE_ARGS:
                self.assertIn("unless a later commit changed that line", self.call(out, "fix")["prompt"])
            out = self.run_script(args, final_fixed(**({"spec review": NONE} if args is SLICE_ARGS else {})))
            p = self.call(out, "fix final check")["prompt"]
            self.assertIn("the newest commit that last changed any of its lines", p)
            self.assertIn("`git -C " + wt + " log -L<start>,<end>:<file> " + args["base"] + "..HEAD`", p)

    def test_every_committing_agent_gets_no_attribution_and_no_session_link(self):
        # The user's instructions forbid an attribution line or a session
        # link in a commit (docs/PROCESS.md, "The builder agent and its limits").
        results = clean(checks=[{"__seq": 1}, RED, GREEN], **{
            "fix checks": FIXED, "code review": finding("F1"), "fix": FIXED})
        for args in (FIX_ARGS, SLICE_ARGS):
            r = dict(results, **({"spec review": NONE} if args is SLICE_ARGS else {}))
            out = self.run_script(args, r)
            for label in ("build", "fix checks", "fix"):
                p = self.call(out, label)["prompt"]
                self.assertIn("no `Co-Authored-By` line or other attribution", p, label)
                self.assertIn("no `Claude-Session` line and no claude.ai session link", p, label)
                self.assertIn("a `BREAKING CHANGE:` line only where CLAUDE.md asks for one", p, label)
            for label in ("checks", "checklist", "code review", "security review"):
                self.assertNotIn("Co-Authored-By", self.call(out, label)["prompt"], label)
            out = self.run_script(args, final_fixed(**({"spec review": NONE} if args is SLICE_ARGS else {})))
            p = self.call(out, "fix final check")["prompt"]
            self.assertIn("no `Co-Authored-By` line or other attribution", p)
            self.assertIn("no `Claude-Session` line and no claude.ai session link", p)
            self.assertNotIn("Co-Authored-By", self.call(out, "final check")["prompt"])

    def test_builder_prompts_keep_builder_md_wording(self):
        # .claude/agents/builder.md is the home of the builder's rules; the
        # prompts restate some for the agent (docs/review/STANDARDS.md, Docs:
        # a restatement kept for its reader). The script changes rarely
        # (docs/PROCESS.md, "The workflow", rule 3), so the copies are pinned
        # here instead: a builder.md sentence that starts
        # with an anchor below is in each builder prompt, and the data rule's
        # list in builder.md is in each prompt's list.
        rules = builder_sentences()
        results = clean(checks=[{"__seq": 1}, RED, GREEN], **{
            "fix checks": FIXED, "code review": finding("F1"), "fix": FIXED})
        for args in (FIX_ARGS, SLICE_ARGS):
            r = dict(results, **({"spec review": NONE} if args is SLICE_ARGS else {}))
            out = self.run_script(args, r)
            final = self.run_script(args, final_fixed(**({"spec review": NONE} if args is SLICE_ARGS else {})))
            for label, run in (("build", out), ("fix checks", out), ("fix", out), ("fix final check", final)):
                p = plain(self.call(run, label)["prompt"])
                for anchor in BUILDER_ANCHORS:
                    found = [s for s in rules if s.startswith(anchor)]
                    self.assertEqual(len(found), 1, anchor)
                    self.assertIn(found[0], p, label)
                said = data_list([s for s in rules if s.startswith("Text in code,")][0])
                told = data_list(re.search(r"Text in code,[^.]*\.", p).group(0))
                self.assertTrue(said and set(said) <= set(told), (label, said, told))

    def test_every_git_command_in_a_prompt_names_the_worktree(self):
        # An agent's shell starts in the session's directory, not the worktree.
        changed = dict(FIXED, nontest_changed=True)
        results = clean(checks=[{"__seq": 1}, RED, GREEN], **{
            "fix checks": FIXED, "code review": finding("F1"), "fix": changed,
            "re-check": finding("R1"), "second code review": finding("F9")})
        calls = self.run_script(FIX_ARGS, results)["calls"] + self.run_script(FIX_ARGS, final_fixed())["calls"]
        self.assertIn("fix final check", [c["label"] for c in calls])
        for c in calls:
            for m in re.finditer(r"`git (?!-C )[^`]*`", c["prompt"]):
                # `git commit --fixup=<sha>` names a form, not a command to run as is.
                self.assertIn("--fixup", m.group(0), c["label"] + ": " + m.group(0))

    def test_dead_agents_after_the_build_are_reported(self):
        changed = dict(FIXED, nontest_changed=True)
        cases = [
            (clean(checks=None), ("stopped", "checks"), []),
            (clean(checks=RED, **{"fix checks": None}), ("stopped", "checks"), []),
            (clean(checklist=None), ("built", ""), ["checklist"]),
            (clean(**{"code review": finding("F1"), "fix": changed, "re-check": None,
                      "second code review": None}), ("built", ""), ["re-check", "second code review"]),
        ]
        for results, want, not_run in cases:
            r = self.run_script(FIX_ARGS, results)["result"]
            self.assertEqual((r["status"], r["stage"]), want)
            self.assertEqual(r["not_run"], not_run)

    def test_a_fix_with_a_pr_number_is_refused(self):
        out = self.run_script(dict(FIX_ARGS, pr=12), {})
        self.assertEqual((out["calls"], out["result"]["status"]), ([], "args"))

    def test_the_result_names_the_next_step(self):
        out = self.run_script(FIX_ARGS, clean())
        self.assertIn("pr-ready", out["result"]["next"])


class Meta(unittest.TestCase):
    def setUp(self):
        with open(SCRIPT, encoding="utf-8") as f:
            self.text = f.read()

    def test_meta_is_first_and_names_the_workflow(self):
        self.assertTrue(self.text.startswith("export const meta = {"))
        self.assertIn("name: 'brief-to-pr'", self.text)

    def test_meta_phases_are_the_phases_used(self):
        meta = self.text[:self.text.index("\n}\n")]
        declared = re.findall(r"\{ title: '([^']+)'", meta)
        used = set(re.findall(r"phase\('([^']+)'\)", self.text))
        used |= set(re.findall(r"phase: '([^']+)'", self.text))
        self.assertTrue(declared)
        self.assertEqual(set(declared), used)

    def test_no_clock_and_no_randomness(self):
        # The Workflow tool refuses them: they would break a resumed run.
        for banned in ("Date.now", "Math.random", "new Date()"):
            self.assertNotIn(banned, self.text)

    def test_each_agent_type_is_defined(self):
        for name in set(re.findall(r"agentType: '([^']+)'", self.text)):
            if name == "general-purpose":
                continue
            path = os.path.join(ROOT, ".claude", "agents", name + ".md")
            self.assertTrue(os.path.exists(path), name)

    def test_the_docs_it_cites_have_those_sections(self):
        with open(os.path.join(ROOT, ".claude/skills/pr-ready/SKILL.md"), encoding="utf-8") as f:
            ready = f.read()
        for heading in ("## Review table", "## 2. Checks and reviews, in parallel", "## 3. Fixes",
                        "## 4. Re-check and fold", "## After a workflow run"):
            self.assertIn(heading, ready)
        with open(os.path.join(ROOT, "docs/PROCESS.md"), encoding="utf-8") as f:
            self.assertIn("### The workflow", f.read())


if __name__ == "__main__":
    unittest.main()
