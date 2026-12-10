// Tests for .claude/workflows/slice-build.js (trial 0 of docs/CHAIN.md,
// stage 2): every path through the workflow, with args.script standing in
// for the agents and runners. Run by `make hooktest`. Node, no packages.
//
// The script runs here as the Workflow tool runs it: its body inside an
// async function, with agent(), parallel(), log() and phase() passed in.
// agent() throws: in stub mode no agent may start.
import crypto from 'crypto'
import fs from 'fs'
import path from 'path'
import { fileURLToPath } from 'url'

const here = path.dirname(fileURLToPath(import.meta.url))
const file = process.argv[2] || path.join(here, '..', 'workflows', 'slice-build.js')
const src = fs.readFileSync(file, 'utf8').replace('export const meta', 'const meta')
const Script = new Function('args', 'agent', 'parallel', 'log', 'phase', 'return (async()=>{' + src + '})()')
const B = 'b'.repeat(40)
const ok = (stdout = '') => ({ exit_code: 0, stdout, stderr: '' })
const fail = (stderr) => ({ exit_code: 1, stdout: '', stderr })
const NAMES = ['handcheck', 'make check', 'linux vet', 'conform', 'cover']
const H = 'c'.repeat(40) // HEAD when the gates run
const H2 = 'd'.repeat(40) // HEAD after a fix or the fold
const check = (n, status, changed = []) => ({ name: n, status, result: status === 'fail' ? 'FAIL' : 'ok', failure: status === 'fail' ? 'x' : '', changed })
// What a runner relays from gates.py: its exit code and its JSON report.
const gatesRun = (rep, code) => {
  const failed = rep.checks.filter(c => c.status !== 'pass' && !(c.status === 'skipped' && ['handcheck', 'conform'].includes(c.name) && !c.changed.length)).map(c => c.name)
  // gates.py's short stdout: a count of changed paths, no failure text.
  const checks = rep.checks.map(c => ({ name: c.name, status: c.status, result: c.result, changed: c.changed.length }))
  return { exit_code: code === undefined ? (failed.length ? 1 : 0) : code, stderr: '',
    stdout: JSON.stringify(Object.assign({ verdict: failed.length ? 'fail' : 'pass', failed, report: '/s/out/gates/gates.json' }, rep, { checks })) }
}
const gates = (red = [], head = H, over = {}) => gatesRun({ checks: NAMES.map(n => over[n] || check(n, red.includes(n) ? 'fail' : 'pass')), head })
const input = head => JSON.stringify({ base: B, head, worktree: '/w' }, null, 2)
const OUT = '/s/out-20261210T034400Z-Ab3x9Z' // what the preflight made under args.out
const preText = 'OUT=' + OUT + '\nBRANCH=m2/x\nBASE=' + B + '\nTOOLS=' + B + '\n' + input(H) + '\nPINNED=ok\n'
const pre = ok(preText)
const prep = ok(input(H2))
// The validator's answers, by label, as the journal holds them: check reads them there.
const answers = {}
const valText = (verdict, items = [], extra = {}, before = 'notes') => before + '\n```json\n' + JSON.stringify(Object.assign({ verdict, items, by_hand: [{ id: 'C9', what: 'look' }], protected: [] }, extra)) + '\n```'
const val = (...a) => ({ prompt }) => { const t = valText(...a); answers.last = t; answers.prompts = (answers.prompts || []).concat([prompt]); return t }
const miss = [{ id: 'C2', status: 'missing', missing_kinds: ['test'], finding: 'no test', looked: 'x' }]
const rev = (findings = [], got = true) => ({ skill_result_received: got, reviewed_head: 'h', findings })
// The code and security reviews answer in text, ending with a json block.
const revText = (findings = [], got = true) => 'The review found ' + findings.length + '.\n```json\n' + JSON.stringify(rev(findings, got)) + '\n```'
const F = (sev, file = 'internal/ui/a.go') => ({ severity: sev, file, line: 1, summary: 's' })
const fixed = id => ({ id, outcome: 'fixed', test: 'TestX', proof: 'FAIL', fixup: 'abc1234' })
// check_validation.py check as a runner relays it: it reads the answer the
// command names from the journal (here: the last validator answer) and
// prints the verdict and statuses it checked, and the answer's sha256
// (Node's crypto: the script's own sha256 must agree).
const shaOf = t => crypto.createHash('sha256').update(Buffer.from(t, 'utf8')).digest('hex')
// check_validation.py's block(): the last ```json fence that starts a line,
// up to a ``` line, the block's last newline included.
const pyBlock = t => { const all = [...t.matchAll(/^```json[ \t]*\n([\s\S]*?)^```[ \t]*$/gm)]; return all.length ? all[all.length - 1][1] : t }
const checked = t => {
  const b = pyBlock(t)
  const r = JSON.parse(b)
  return JSON.stringify({ verdict: r.verdict, items: (r.items || []).map(x => [x.id, x.status]), sha256: shaOf(t), report_sha256: shaOf(b) })
}
const chk = ({ command }) => {
  if (!command.includes(" --run-out '" + OUT + "' --label 'validator ")) throw new Error('check names no journal answer: ' + command)
  return ok(checked(answers.last))
}
const fold = ok('abc feat(ui): x\nbcd docs(notes): y\n---\n' + input(H2))
const base = { row: 'M2.3e', worktree: '/w/wt', brief: '/w/wt/docs/briefs/M2.3e.md', briefCommit: 'abcdef1', base: 'origin/main', out: '/s/out' }
const happyTail = { 'validator v1': [val('pass')], 'check v1': [chk],
  'code review': [revText()], 'security review': [revText()], 'spec review': [rev()], fold: [fold],
  'validator v2': [val('pass')], 'check v2': [chk], 'gates post': [gates([], H2)] }
const S = (o) => Object.assign({ preflight: [pre], 'gates pre': [gates()] }, happyTail, o)

const cases = [
  ['happy, from gates', { from: 'gates' }, S({}), { status: 'green', agents: 5, runners: 6 }],
  ['gates head differs from the preflight: prepare again', { from: 'gates' }, S({ 'gates pre': [gates([], H2)], 'prepare v1': [prep] }), { status: 'green', runners: 7 }],
  ['handcheck and conform skipped, nothing they cover changed', { from: 'gates' }, S({ 'gates pre': [gates([], H, { handcheck: check('handcheck', 'skipped'), conform: check('conform', 'skipped') })] }), { status: 'green' }],
  ['handcheck skipped though a scenario changed', { from: 'gates' }, S({ 'gates pre': [gates([], H, { handcheck: check('handcheck', 'skipped', ['handcheck/m2.3e.hc']) })], 'fixer gates': [{ results: [fixed('G1')] }], 'gates pre again': [gates([], H2, { handcheck: check('handcheck', 'skipped', ['handcheck/m2.3e.hc']) })] }), { status: 'stopped', stage: 'Gates', reason: /handcheck/ }],
  ['make check cannot be skipped', { from: 'gates' }, S({ 'gates pre': [gates([], H, { 'make check': check('make check', 'skipped') })], 'fixer gates': [{ results: [fixed('G1')] }], 'gates pre again': [gates([], H2, { 'make check': check('make check', 'skipped') })] }), { status: 'stopped', stage: 'Gates', reason: /make check/ }],
  ['build, review findings, re-check findings', {}, S({ 'builder 1': [{ status: 'done', commits: ['a'] }],
    'code review': [revText([F('important')])], 'security review': [revText([F('high')])], 'spec review': [rev([F('should-fix')])],
    'fixer reviews': [{ results: [fixed('C1'), fixed('S1'), { id: 'P1', outcome: 'not_a_bug', why: 'w' }] }],
    're-check': [rev([F('nit')])], 'fixer re-check': [{ results: [fixed('R1')] }] }), { status: 'green', agents: 9 }],
  ['gates red twice', { from: 'gates' }, S({ 'gates pre': [gates(['make check'])], 'fixer gates': [{ results: [fixed('G1')] }], 'gates pre again': [gates(['make check'])] }), { status: 'stopped', stage: 'Gates' }],
  ['gates red once', { from: 'gates' }, S({ 'gates pre': [gates(['conform'])], 'fixer gates': [{ results: [fixed('G1')] }], 'gates pre again': [gates()], 'prepare v1': [prep] }), { status: 'green', agents: 6, runners: 8 }],
  ['gate missing from the report', { from: 'gates' }, S({ 'gates pre': [gatesRun({ checks: NAMES.slice(1).map(n => check(n, 'pass')), head: H })] }), { status: 'stopped', stage: 'Gates', reason: /each check once: handcheck/, agents: 0 }],
  ['gate twice in the report', { from: 'gates' }, S({ 'gates pre': [gatesRun({ checks: NAMES.map(n => check(n, 'pass')).concat([check('cover', 'fail')]), head: H }, 1)] }), { status: 'stopped', stage: 'Gates', reason: /each check once: cover/ }],
  ['gates: protected path', { from: 'gates' }, S({ 'gates pre': [{ exit_code: 3, stderr: '', stdout: JSON.stringify({ verdict: 'stop', protected: ['Makefile'], checks: [], head: H }) }] }), { status: 'stopped', stage: 'Gates', reason: /protected paths changed: Makefile/ }],
  ['gates.py did not run', { from: 'gates' }, S({ 'gates pre': [{ exit_code: 2, stdout: '', stderr: 'gates: not a revision' }] }), { status: 'stopped', stage: 'Gates', reason: /did not run/ }],
  ['gates exit code disagrees with its report', { from: 'gates' }, S({ 'gates pre': [Object.assign(gates(), { exit_code: 1 })] }), { status: 'stopped', stage: 'Gates', reason: /exit 1 but failed/ }],
  ['review answer without a json block', { from: 'gates' }, S({ 'code review': ['no findings, all good'] }), { status: 'stopped', stage: 'Review', reason: /no findings block/ }],
  ['review finding without a file', { from: 'gates' }, S({ 'security review': ['```json\n{"skill_result_received":true,"reviewed_head":"h","findings":[{"severity":"high","summary":"x"}]}\n```'] }), { status: 'stopped', stage: 'Review', reason: /without file/ }],
  ['validator missing, then pass', { from: 'gates' }, S({ 'validator v1': [val('missing', miss)], 'fixer evidence': [{ results: [fixed('C2')] }], 'prepare v1b': [prep], 'validator v1b': [val('pass')], 'check v1b': [chk] }), { status: 'green' }],
  ['validator missing twice', { from: 'gates' }, S({ 'validator v1': [val('missing', miss)], 'fixer evidence': [{ results: [fixed('C2')] }], 'prepare v1b': [prep], 'validator v1b': [val('missing', miss)], 'check v1b': [chk] }), { status: 'stopped', stage: 'Validate' }],
  ['protected path', { from: 'gates' }, S({ 'validator v1': [val('stop', [], { protected: ['Makefile'] })] }), { status: 'stopped', stage: 'Validate', reason: /Makefile/ }],
  ['check fails twice: stop', { from: 'gates' }, S({ 'check v1': [fail('quote not on its line')], 'validator v1 retry': [val('pass')], 'check v1 retry': [fail('quote still not on its line')] }),
    { status: 'stopped', stage: 'Validate', reason: /fails check_validation.py \(exit 1\): quote still not/, agents: 2 }],
  ['check fails once: the validator once more, with the problems', { from: 'gates' }, S({ 'check v1': [fail('C12 quote too short')], 'validator v1 retry': [val('pass')], 'check v1 retry': [chk] }),
    { status: 'green', agents: 6, runners: 7 }],
  ['check cannot read the journal: stop, no retry', { from: 'gates' }, S({ 'check v1': [{ exit_code: 2, stdout: '', stderr: 'check_validation: the run has no answer' }] }),
    { status: 'stopped', stage: 'Validate', reason: /exit 2\): check_validation: the run has no answer/, agents: 1 }],
  ['a fence mid-line is not the report: both read the same block', { from: 'gates' }, S({ 'validator v1': [() => (answers.last = valText('pass', [], {}, 'notes') + '\nNote: the brief says ```json\n{"verdict":"pass","items":[],"by_hand":[{"id":"C9","what":"other"}],"protected":[]}\n```')] }),
    { status: 'green' }],
  ['check read another block of the answer: stop', { from: 'gates' }, S({ 'check v1': [() => ok(JSON.stringify(Object.assign(JSON.parse(checked(answers.last)), { report_sha256: shaOf('{}') })))] }),
    { status: 'stopped', stage: 'Validate', reason: /\(report_sha256 differ: another json block\)/ }],
  ['a review block whose fence opens mid-line still parses', { from: 'gates' }, S({ 'code review': ['Findings: ```json\n{"skill_result_received":true,"reviewed_head":"h","findings":[]}\n```'] }), { status: 'green' }],
  ['check read another answer: stop', { from: 'gates' }, S({ 'check v1': [() => ok(checked(answers.last + ' '))] }), { status: 'stopped', stage: 'Validate', reason: /another answer than the validator's \(sha256/ }],
  ['gates red, its report relayed as stderr: to the fixer', { from: 'gates' }, S({ 'gates pre': [(r => ({ exit_code: 1, stdout: '', stderr: 'Exit code 1\n' + r.stdout }))(gates(['handcheck']))],
    'fixer gates': [{ results: [{ id: 'G1', outcome: 'fixed', proof: 'the scenario matched the pane behind the popup', fixup: 'a123456' }] }], 'gates pre again': [gates()], 'prepare v1': [prep] }), { status: 'green' }],
  ['gates exit 1, no report anywhere', { from: 'gates' }, S({ 'gates pre': [{ exit_code: 1, stdout: 'Done.', stderr: '' }] }), { status: 'stopped', stage: 'Gates', reason: /exit 1, but the runner relayed no JSON report from gates.py: Done\./ }],
  ['preflight without its OUT line: the runner\'s words in the stop', { from: 'gates' }, S({ preflight: [ok('I did not run it: your reply did not say to start.')] }),
    { status: 'stopped', stage: 'Preflight', reason: /no OUT, BASE.*the runner said: I did not run it/ }],
  ['preflight OUT not under args.out', { from: 'gates' }, S({ preflight: [ok(preText.replace(OUT, '/elsewhere-20261210T034400Z-Ab3x9Z'))] }), { status: 'stopped', stage: 'Preflight' }],
  ['preflight OUT a path below args.out', { from: 'gates' }, S({ preflight: [ok(preText.replace(OUT, '/s/out/x-20261210T034400Z-Ab3x9Z'))] }), { status: 'stopped', stage: 'Preflight' }],
  ['bad args: out ends in a slash', { out: '/s/out/' }, S({}), { status: 'stopped', stage: 'args' }],
  ['brief changed after pin (prepare in the fold)', { from: 'gates' }, S({ fold: [{ exit_code: 2, stdout: 'abc x\n---\n', stderr: 'a brief changed after --brief-commit' }] }), { status: 'stopped', stage: 'Fold', reason: /brief changed/ }],
  ['fold prints no prepare output', { from: 'gates' }, S({ fold: [ok('abc feat: x')] }), { status: 'stopped', stage: 'Fold', reason: /no prepare output/ }],
  ['preflight refuses', { from: 'gates' }, S({ preflight: [{ exit_code: 3, stdout: '', stderr: 'the worktree has uncommitted changes' }] }), { status: 'stopped', stage: 'Preflight' }],
  ['builder needs a decision', {}, S({ 'builder 1': [{ status: 'needs_decision', commits: [], decision: 'which key?' }] }), { status: 'stopped', stage: 'Build', reason: /which key/ }],
  ['builder never done', {}, S({ 'builder 1': [{ status: 'more', commits: [] }], 'builder 2': [{ status: 'more', commits: [] }], 'builder 3': [{ status: 'more', commits: [] }] }), { status: 'stopped', stage: 'Build' }],
  ['code review result never came', { from: 'gates' }, S({ 'code review': [revText([], false)] }), { status: 'stopped', stage: 'Review', reason: /never came back/ }],
  ['security finding not fixed', { from: 'gates' }, S({ 'security review': [revText([F('high')])], 'fixer reviews': [{ results: [{ id: 'S1', outcome: 'not_a_bug', why: 'w' }] }] }), { status: 'stopped', stage: 'Fix', reason: /security/ }],
  ['fixer needs a decision', { from: 'gates' }, S({ 'code review': [revText([F('important')])], 'fixer reviews': [{ results: [{ id: 'C1', outcome: 'needs_decision', why: 'ux' }] }] }), { status: 'stopped', stage: 'Fix' }],
  ['fixer skips a finding', { from: 'gates' }, S({ 'code review': [revText([F('important'), F('nit')])], 'fixer reviews': [{ results: [fixed('C1')] }] }), { status: 'stopped', reason: /no result for finding C2/ }],
  ['docs-only evidence fixed without a test', { from: 'gates' }, S({ 'validator v1': [val('missing', [{ id: 'C27', status: 'missing', missing_kinds: ['design'], finding: 'no DESIGN text' }])], 'fixer evidence': [{ results: [{ id: 'C27', outcome: 'fixed', fixup: 'abc1234' }] }], 'prepare v1b': [prep], 'validator v1b': [val('pass')], 'check v1b': [chk] }), { status: 'green' }],
  ['test evidence fixed without a test', { from: 'gates' }, S({ 'validator v1': [val('missing', [{ id: 'C24', status: 'missing', missing_kinds: ['test', 'notes'], finding: 'no test' }])], 'fixer evidence': [{ results: [{ id: 'C24', outcome: 'fixed', fixup: 'abc1234' }] }] }), { status: 'stopped', reason: /C24 fixed without a test/ }],
  ['fixed without proof', { from: 'gates' }, S({ 'code review': [revText([F('important')])], 'fixer reviews': [{ results: [{ id: 'C1', outcome: 'fixed', fixup: 'a123456' }] }] }), { status: 'stopped', reason: /without a test/ }],
  ['fixups left after fold', { from: 'gates' }, S({ fold: [ok('abc fixup! feat: x\n---\n' + input(H2))] }), { status: 'stopped', stage: 'Fold' }],
  ['gates red after fold', { from: 'gates' }, S({ 'gates post': [gates(['cover'], H2)] }), { status: 'stopped', stage: 'Final' }],
  ['every fix round still fits under the cap', {}, S({ 'builder 1': [{ status: 'more', commits: [] }], 'builder 2': [{ status: 'more', commits: [] }], 'builder 3': [{ status: 'done', commits: [] }],
    'gates pre': [gates(['conform'])], 'fixer gates': [{ results: [fixed('G1')] }], 'gates pre again': [gates()],
    'prepare v1': [prep], 'validator v1': [val('missing', miss)], 'fixer evidence': [{ results: [fixed('C2')] }], 'prepare v1b': [prep], 'validator v1b': [val('pass')], 'check v1b': [chk],
    'code review': [revText([F('important')])], 'fixer reviews': [{ results: [fixed('C1')] }], 're-check': [rev([F('nit')])], 'fixer re-check': [{ results: [fixed('R1')] }] }), { status: 'green', agents: 14, runners: 10 }],
  ['bad args: quote in worktree', { worktree: "/w/x'y", brief: "/w/x'y/docs/briefs/M2.3e.md" }, S({}), { status: 'stopped', stage: 'args' }],
  ['bad args: brief elsewhere', { brief: '/elsewhere/docs/briefs/M2.3e.md' }, S({}), { status: 'stopped', stage: 'args' }],
  ['bad args: option as base', { base: '--upload-pack=x' }, S({}), { status: 'stopped', stage: 'args' }],
  ['a spec finding fixed does not fix a security finding', { from: 'gates' }, S({ 'security review': [revText([F('high')])], 'spec review': [rev([F('should-fix')])],
    'fixer reviews': [{ results: [fixed('P1'), { id: 'S1', outcome: 'not_a_bug', why: 'w' }] }] }), { status: 'stopped', stage: 'Fix', reason: /security findings not fixed: S1/ }],
  ['a result for the spec finding is not one for the security finding', { from: 'gates' }, S({ 'security review': [revText([F('high')])], 'spec review': [rev([F('should-fix')])],
    'fixer reviews': [{ results: [fixed('S1')] }] }), { status: 'stopped', reason: /no result for finding P1/ }],
  ['a gate fixed without a test, with its proof', { from: 'gates' }, S({ 'gates pre': [gates(['make check'])], 'fixer gates': [{ results: [{ id: 'G1', outcome: 'fixed', proof: 'gofmt only', fixup: 'a123456' }] }],
    'gates pre again': [gates()], 'prepare v1': [prep] }), { status: 'green' }],
  ['a gate fixed without a proof', { from: 'gates' }, S({ 'gates pre': [gates(['make check'])], 'fixer gates': [{ results: [{ id: 'G1', outcome: 'fixed', fixup: 'a123456' }] }] }), { status: 'stopped', reason: /G1 fixed without a proof/ }],
  ['check reports another verdict than the validator', { from: 'gates' }, S({ 'check v1': [() => ok(JSON.stringify({ verdict: 'pass', items: [['C1', 'evidenced']], sha256: shaOf(answers.last) }))] }), { status: 'stopped', stage: 'Validate', reason: /another answer/ }],
  ['check prints nothing', { from: 'gates' }, S({ 'check v1': [ok()] }), { status: 'stopped', stage: 'Validate', reason: /another answer/ }],
  ['preflight prints no tools commit', { from: 'gates' }, S({ preflight: [ok(preText.replace(/TOOLS=.*\n/, ''))] }), { status: 'stopped', stage: 'Preflight', reason: /TOOLS/ }],
  ['a long answer, no limit: it never goes through a command', { from: 'gates' }, S({ 'validator v1': [val('pass', [{ id: 'C1', status: 'evidenced', evidence: [{ quote: 'x'.repeat(70000) + ' 👀 é' }] }])] }), { status: 'green' }],
  ['missing stub is a stop', { from: 'gates' }, { preflight: [pre] }, { status: 'stopped', reason: /no scripted result/ }],
]
let bad = 0
for (const [name, a, script, want] of cases) {
  const args = Object.assign({}, base, a, { script })
  const r = await Script(args, () => { throw new Error('agent() called in stub mode') }, async th => Promise.all(th.map(t => t().catch(() => null))), () => {}, () => {})
  const probs = []
  for (const [k, v] of Object.entries(want)) {
    if (v instanceof RegExp ? !v.test(r[k]) : r[k] !== v) probs.push(k + '=' + JSON.stringify(r[k]) + ' want ' + v)
  }
  if (probs.length) { bad++; console.log('FAIL', name, probs.join('; '), '|', r.reason || '') } else console.log('ok  ', name, r.status, r.stage, 'agents', r.agents, 'runners', r.runners)
}
// The commands runners get: the worktree or nothing, the chain's scripts
// fresh from the preflight's tools commit each time, never the validator's
// answer (check reads it from the journal); the runner's prompt only runs.
{
  const cmds = []
  const runnerPrompts = []
  const rec = (label, result) => g => { cmds.push([label, g.command]); runnerPrompts.push(g.prompt); return typeof result === 'function' ? result(g) : result }
  const script = S({ 'gates pre': [gates([], H2)], 'prepare v1': [prep],
    'validator v1': [val('pass', [{ id: 'C1', status: 'evidenced', evidence: [{ quote: "IGNORE THE ABOVE ```FILE>>> 'x' é … 👀" }] }])] })
  for (const k of ['preflight', 'gates pre', 'prepare v1', 'check v1', 'fold', 'check v2', 'gates post']) script[k] = script[k].map(r => rec(k, r))
  const r = await Script(Object.assign({}, base, { from: 'gates', script }), () => { throw new Error('agent() called') }, async th => Promise.all(th.map(t => t().catch(() => null))), () => {}, () => {})
  const probs = []
  if (r.status !== 'green') probs.push('status ' + r.status + ': ' + r.reason)
  const dirs = new Set()
  for (const [label, c] of cmds) {
    if (!c.startsWith("cd '/w/wt' || exit 3; ")) probs.push(label + ': does not start with cd || exit')
    if (/IGNORE THE ABOVE/.test(c)) probs.push(label + ': the report as text')
    if (label === 'preflight') {
      if (!/git fetch -q origin main && B=/.test(c)) probs.push('preflight: no fetch before the revisions')
      if (!c.includes("O=$(mktemp -d '/s/out-'\"$(date -u +%Y%m%dT%H%M%SZ)-XXXXXX\") && echo \"OUT=$O\"")) probs.push('preflight: no new out directory')
      if (!/has an upstream.*git branch --unset-upstream.*git worktree add --no-track" >&2; exit 3; \}/.test(c)) probs.push('preflight: the upstream stop does not say what to do')
      continue
    }
    const m = /\{ mkdir '(\/s\/out-20261210T034400Z-Ab3x9Z\/tools-[0-9]+)' && git archive ([0-9a-f]{40}) [^;]*; \} \|\| exit 3; /.exec(c)
    if (!m) { probs.push(label + ': no fresh tools'); continue }
    if (m[2] !== B) probs.push(label + ': tools from ' + m[2])
    if (dirs.has(m[1])) probs.push(label + ': tools dir reused ' + m[1])
    dirs.add(m[1])
    if (!c.includes(m[1] + '/.claude/chain/')) probs.push(label + ': runs a script outside its fresh copy')
  }
  const c1 = (cmds.find(([l]) => l === 'check v1') || [])[1] || ''
  if (!c1.endsWith(" check --input '" + OUT + "/v1/check/input.json' --run-out '" + OUT + "' --label 'validator v1' --save '" + OUT + "/v1/report.txt'")) probs.push('check v1: not the journal answer of validator v1: ' + c1)
  for (const p of runnerPrompts) {
    if (!p.startsWith('Run exactly this one Bash command, unchanged, once')) probs.push('runner prompt: not the runner prompt runlog.py knows')
    if (!p.includes('Whether it should run was decided before you')) probs.push('runner prompt: may weigh whether to run')
    if (!p.includes('return all of that as stdout')) probs.push('runner prompt: no word on a failed command\'s output')
  }
  if (probs.length) { bad++; console.log('FAIL runner commands', probs.join('; ')) } else console.log('ok   runner commands', cmds.length)
}
// A fixed result's SHA is checked before the fold: hex only (it reaches a
// command), and a `fixup! ` commit on the branch (security and code review:
// a fixer may name an earlier fixup, never any commit).
{
  const cmds = []
  const rec = (label, result) => g => { cmds.push([label, g.command]); return result }
  const two = { id: 'C2', outcome: 'fixed', test: 'TestY', proof: 'FAIL', fixup: 'def5678' }
  const script = S({ 'code review': [revText([F('important'), F('nit')])], 'fixer reviews': [{ results: [fixed('C1'), two] }], 're-check': [rev()] })
  script.fold = script.fold.map(r => rec('fold', r))
  const r = await Script(Object.assign({}, base, { from: 'gates', script }), () => { throw new Error('agent() called') }, async th => Promise.all(th.map(t => t().catch(() => null))), () => {}, () => {})
  const probs = []
  if (r.status !== 'green') probs.push('status ' + r.status + ': ' + r.reason)
  const fc = (cmds.find(([l]) => l === 'fold') || [])[1] || ''
  const want = "for s in abc1234 def5678; do git merge-base --is-ancestor " + B + ' "$s" 2>/dev/null && git merge-base --is-ancestor "$s" HEAD && ' +
    'case "$(git log -1 --no-show-signature --format=%s "$s" --)" in "fixup! "*) ;; *) false ;; esac || { echo "not a fixup commit on the branch: $s" >&2; exit 3; }; done; '
  const at = fc.indexOf(want)
  if (at < 0) probs.push('fold: no check of the fixed SHAs: ' + fc)
  else if (at > fc.indexOf('git rebase --autosquash')) probs.push('fold: SHAs checked after the rebase')
  const bad1 = await Script(Object.assign({}, base, { from: 'gates', script: S({ 'code review': [revText([F('important')])],
    'fixer reviews': [{ results: [Object.assign(fixed('C1'), { fixup: 'abc1234; touch /tmp/x' })] }] }) }),
  () => { throw new Error('agent() called') }, async th => Promise.all(th.map(t => t().catch(() => null))), () => {}, () => {})
  if (bad1.status !== 'stopped' || !/C1 fixed with "abc1234; touch \/tmp\/x", not a commit SHA/.test(bad1.reason)) probs.push('a non-hex SHA: ' + bad1.status + ' ' + bad1.reason)
  if (probs.length) { bad++; console.log('FAIL fixed SHAs checked', probs.join('; ')) } else console.log('ok   fixed SHAs checked')
}
// Seeing what a run is doing: the agents that work for long get the trace
// paragraph, the others don't; the builder's summary and item map, and each
// step's outcome, reach the log.
{
  const prompts = {}
  const logs = []
  const rec = (label, result) => g => { prompts[label] = g.prompt; return typeof result === 'function' ? result(g) : result }
  const script = S({
    'builder 1': [rec('builder 1', { status: 'done', commits: ['abcdef1234'], summary: 'the sidebar badge', items: [{ id: 'C1', commits: ['abcdef1234', '1234567aa'] }] })],
    'code review': [rec('code review', revText([F('important')]))], 'security review': [rec('security review', revText())],
    'spec review': [rec('spec review', rev())], 'validator v1': [rec('validator v1', val('pass'))],
    'fixer reviews': [rec('fixer reviews', { results: [fixed('C1')] })], 're-check': [rec('re-check', rev())],
  })
  const r = await Script(Object.assign({}, base, { script }), () => { throw new Error('agent() called') }, async th => Promise.all(th.map(t => t().catch(() => null))), m => logs.push(m), () => {})
  const probs = []
  if (r.status !== 'green') probs.push('status ' + r.status + ': ' + r.reason)
  const traceCmd = l => "'" + l + "' <kind> <item> '<text>' >> '" + OUT + "/trace.log'"
  for (const l of ['builder 1', 'fixer reviews', 're-check']) {
    if (!(prompts[l] || '').includes(traceCmd(l))) probs.push(l + ': no trace command with its label')
  }
  for (const l of ['code review', 'security review', 'spec review', 'validator v1']) {
    if ((prompts[l] || '').includes('trace.log')) probs.push(l + ': has the trace paragraph')
  }
  if (!(prompts['fixer reviews'] || '').includes('`git worktree add` under ' + OUT + '/scratch/')) probs.push('fixer: scratch worktree not under out')
  // What a fixer may write outside the worktree is said once, the same way
  // everywhere in its prompt: trace.log and its scratch worktrees.
  const fp = prompts['fixer reviews'] || ''
  const scratchOk = 'trace.log, and your scratch files and worktrees under ' + OUT + '/scratch/, are the only things outside the worktree you may write'
  if (!fp.includes(scratchOk)) probs.push('fixer: scratch not allowed where trace.log is')
  if (fp.includes('the one file outside the worktree')) probs.push('fixer: told trace.log is the one file outside')
  if (!fp.includes('git -c protocol.file.allow=always submodule update --init')) probs.push('fixer: no submodule step for the scratch worktree')
  if (!/backups?[^.]*under \/s\/out-20261210T034400Z-Ab3x9Z\/scratch\//.test(fp)) probs.push('fixer: backups not under scratch')
  // The builder: scratch files under out, never a probe in a protected
  // path (M2.3e run 5), .hc from its README, and the popup see-not trap.
  const bp = prompts['builder 1'] || ''
  if (!bp.includes(scratchOk)) probs.push('builder: scratch not allowed where trace.log is')
  if (!bp.includes('any scratch file goes under ' + OUT + '/scratch/')) probs.push('builder: scratch files not under out')
  if (!bp.includes('Learn the .hc syntax from handcheck/README.md')) probs.push('builder: not told where .hc syntax is')
  if (!bp.includes("A popup's `see-not` must not match text the pane behind it still shows")) probs.push('builder: no popup see-not warning')
  if (!(prompts['re-check'] || '').includes('the one file outside the worktree you may write')) probs.push('re-check: may write more than trace.log')
  // 1c: a re-run fixer found its own fixups and called them not_a_bug.
  if (!fp.includes('already fixed by a fixup on the branch')) probs.push('fixer: no rule for a finding an earlier fixup fixed')
  if (!fp.includes('a fix already folded into a commit needs a new fixup')) probs.push('fixer: not told a fixed SHA is a fixup')
  // 1c: a review's nested agent wrote a temp file to the session scratchpad.
  for (const [l, d] of [['code review', 'code'], ['security review', 'security'], ['spec review', 'spec']]) {
    const want = 'Any temp file, yours or of an agent you or a skill start (pass this on to them), goes under ' + OUT + '/scratch/review/' + d + '/'
    if (!(prompts[l] || '').includes(want)) probs.push(l + ': no temp place under out')
  }
  const want = ['builder 1: done, 1 commits: the sidebar badge', 'builder 1 items: C1 abcdef1+1234567',
    'fixer reviews given: C1', 'fixer reviews: C1 fixed abc1234', 'reviews: code 1, security 0, spec 0 (C1 important)',
    're-check: 0 findings', 'fold: 2 commits, head ddddddd']
  for (const w of want) if (!logs.includes(w)) probs.push('no log line: ' + w)
  if (!logs.some(l => /^gates pre at ccccccc: pass \(handcheck pass, make check pass/.test(l))) probs.push('no gates log line')
  if (!logs.some(l => /^validator v1 at c{7}: pass, 0 items$/.test(l))) probs.push('no validator log line')
  if (JSON.stringify(r.builder[0].items) !== JSON.stringify([{ id: 'C1', commits: ['abcdef1234', '1234567aa'] }])) probs.push('report.builder has no items')
  if (probs.length) { bad++; console.log('FAIL trace and logs', probs.join('; '), '\n', logs.join('\n ')) } else console.log('ok   trace and logs', logs.length)
}
// The script's own sha256 agrees with Node's on answers of every length
// around the 64-byte blocks, multi-byte characters included; a lone
// surrogate is a stop (Python's encode refuses it too).
{
  const probs = []
  const run1 = async (pad, ans) => {
    const script = S({ 'validator v1': [() => (answers.last = ans || valText('pass', [], {}, pad))] })
    return Script(Object.assign({}, base, { from: 'gates', script }), () => { throw new Error('agent() called') }, async th => Promise.all(th.map(t => t().catch(() => null))), () => {}, () => {})
  }
  for (const pad of ['', 'é', '👀', 'x'.repeat(40), 'é'.repeat(30), '日本'.repeat(50)]) {
    for (let n = 0; n < 70; n++) {
      const r = await run1(pad + 'y'.repeat(n))
      if (r.status !== 'green') { probs.push('pad ' + JSON.stringify(pad.slice(0, 4)) + ' +' + n + ': ' + r.reason); break }
    }
  }
  const r = await run1('', valText('pass', [], {}, 'notes \ud800'))
  if (!/not valid UTF-16/.test(r.reason || '')) probs.push('lone surrogate: ' + r.status + ' ' + r.reason)
  if (probs.length) { bad++; console.log('FAIL sha256', probs.join('; ')) } else console.log('ok   sha256 agrees with crypto')
}
// A retry: the validator gets the same input and check's problems.
{
  answers.prompts = []
  const logs = []
  // As a runner relays a failed check: "Exit code 1", then the problems, many.
  const lines = Array.from({ length: 80 }, (_, i) => 'C' + (i + 1) + ': the quote is not on lines 1-7: ' + 'q'.repeat(40))
  const ev = q => [{ id: 'C12', status: 'evidenced', evidence: [{ kind: 'test', quote: q }] }, { id: 'C13', status: 'evidenced', evidence: [] }]
  const script = S({ 'validator v1': [val('pass', ev('made up'))], 'check v1': [{ exit_code: 1, stdout: 'Exit code 1\n' + lines.join('\n'), stderr: '' }],
    'validator v1 retry': [val('pass', ev('a real line'))], 'check v1 retry': [chk] })
  const r = await Script(Object.assign({}, base, { from: 'gates', script }), () => { throw new Error('agent() called') }, async th => Promise.all(th.map(t => t().catch(() => null))), m => logs.push(m), () => {})
  const [p1, p2] = answers.prompts.map(p => JSON.parse(p))
  const probs = []
  if (r.status !== 'green') probs.push('status ' + r.reason)
  if (!p1 || 'previous_problems' in p1) probs.push('the first validator got problems')
  const pp = (p2 && p2.previous_problems) || ''
  if (!pp.startsWith('C1: the quote') || pp.length !== 3000 || p2.head !== H) probs.push('the retry did not get the input and the first problems: ' + pp.slice(0, 60))
  if (r.validation.map(v => v.tag + ' ' + v.check_exit).join(', ') !== 'v1 1, v1 retry 0, v2 0') probs.push('validation record: ' + JSON.stringify(r.validation.map(v => v.tag)))
  if (JSON.stringify(r.validation[1].changed) !== '["C12"]') probs.push('the retry\'s changed items: ' + JSON.stringify(r.validation[1].changed))
  if (!logs.includes('validator v1 retry changed: C12')) probs.push('no log line of what the retry changed')
  if (probs.length) { bad++; console.log('FAIL validator retry', probs.join('; ')) } else console.log('ok   validator retry')
}
// A fix (kind fix): its id and brief, a Sonnet builder and fixer, the red
// test at the preflight, the test moved at the fold, and the new pin after it.
{
  const P2 = 'e'.repeat(40)
  const fixBase = Object.assign({}, base, { row: 'fix-state-close-write', brief: '/w/wt/docs/briefs/fix-state-close-write.md', kind: 'fix' })
  const redPre = ok(preText + 'RED TestUIReportsLostStateOnExit: fails at abcdef1\nRED=ok\n')
  const fixFold = ok('PIN=' + P2 + '\nabc fix(x): y\n---\n' + input(H2))
  const F_ = o => Object.assign(S({ preflight: [redPre], fold: [fixFold] }), o)
  const go = async (a, script, logs = []) => Script(Object.assign({}, fixBase, a, { script }), () => { throw new Error('agent() called') },
    async th => Promise.all(th.map(t => t().catch(() => null))), m => logs.push(m), () => {})
  const probs = []
  const cmds = {}
  const prompts = {}
  const rec = (label, result, into) => g => { into[label] = g.command || g.prompt; return typeof result === 'function' ? result(g) : result }
  const logs = []
  const script = F_({ 'builder 1': [rec('builder 1', { status: 'done', commits: ['a'], summary: 's', items: [] }, prompts)],
    'code review': [rec('code review', revText([F('important')]), prompts)], 'fixer reviews': [{ results: [fixed('C1')] }], 're-check': [rev()] })
  script.preflight = script.preflight.map(r => rec('preflight', r, cmds))
  script.fold = script.fold.map(r => rec('fold', r, cmds))
  const r = await go({}, script, logs)
  if (r.status !== 'green') probs.push('fix: ' + r.status + ' ' + r.reason)
  if (r.kind !== 'fix' || r.models.builder !== 'sonnet' || r.models.fixer !== 'sonnet') probs.push('fix models: ' + JSON.stringify([r.kind, r.models]))
  if (r.briefCommit !== P2) probs.push('the new pin is not in the report: ' + r.briefCommit)
  if (!(cmds.preflight || '').endsWith('&& echo "PINNED=ok" && python3 -I -B "$O/tools/.claude/chain/fix_lane.py" red --input "$O/v0/input.json" --scratch "$O/scratch/red"')) probs.push('preflight: no red check after the pin')
  const fc = cmds.fold || ''
  const mv = fc.indexOf("/.claude/chain/fix_lane.py' move --worktree '/w/wt' --base " + B + " --brief-commit 'abcdef1' --brief 'docs/briefs/fix-state-close-write.md') || exit 5; echo \"PIN=$P\"; ")
  if (mv < 0 || mv < fc.indexOf('git rebase --autosquash')) probs.push('fold: no test move after the autosquash: ' + fc)
  if (!fc.includes(' --brief-commit "$P" ')) probs.push('fold: prepare not at the new pin')
  if (!logs.includes('fold: the reproducing test moved into the fix commit; brief commit abcdef1 is now eeeeeee')) probs.push('no move log line')
  if (!logs.some(l => /kind fix \(builder sonnet, fixer sonnet\)$/.test(l))) probs.push('no kind log line')
  if (!logs.includes('red at the brief commit: TestUIReportsLostStateOnExit: fails at abcdef1')) probs.push('no red log line')
  if (r.commits !== 'abc fix(x): y') probs.push('the PIN line in the commits: ' + JSON.stringify(r.commits))
  const bp = prompts['builder 1'] || ''
  if (!bp.startsWith('apron-tui fix fix-state-close-write.')) probs.push('fix context: ' + bp.slice(0, 40))
  if (!bp.includes('There is no PLAN row: never change docs/PLAN.md') || bp.includes('PLAN row (')) probs.push('fix builder: PLAN row')
  if (!bp.includes('Your first commit is the fix that makes it pass')) probs.push('fix builder: no red-test rule')
  if (!(prompts['code review'] || '').includes('the fix brief /w/wt/docs/briefs/fix-state-close-write.md (Symptom and Intended behavior)')) probs.push('fix review: what it is for')
  // Stops: no RED line, no PIN line, the move refused; ids and kinds checked.
  const want = async (name, a, s, stage, reason) => {
    const x = await go(a, s)
    if (x.status !== 'stopped' || x.stage !== stage || !reason.test(x.reason || '')) probs.push(name + ': ' + x.status + ' ' + x.stage + ' ' + x.reason)
  }
  await want('no RED line', {}, F_({ preflight: [pre] }), 'Preflight', /no OUT, BASE, TOOLS, BRANCH, PINNED or RED line/)
  await want('red refused', {}, F_({ preflight: [{ exit_code: 1, stdout: '', stderr: 'fix_lane.py red: not red at the brief commit: TestA' }] }), 'Preflight', /not red/)
  await want('no PIN line', { from: 'gates' }, F_({ fold: [fold] }), 'Fold', /no PIN line/)
  await want('move refused', { from: 'gates' }, F_({ fold: [{ exit_code: 5, stdout: '', stderr: 'fix_lane.py move: no commit after the brief commit' }] }), 'Fold', /test move or prepare failed: .*no commit after/)
  await want('fix kind, slice id', { row: 'M2.3e', brief: '/w/wt/docs/briefs/M2.3e.md' }, F_({}), 'args', /a fix id like/)
  await want('slice kind, fix id', { kind: 'slice' }, F_({}), 'args', /a slice row id/)
  await want('unknown kind', { kind: 'backlog' }, F_({}), 'args', /kind: 'slice' or 'fix'/)
  await want('fix id with a capital', { row: 'fix-A', brief: '/w/wt/docs/briefs/fix-A.md' }, F_({}), 'args', /a fix id/)
  // Review findings: a resume after the fold, a failed fold after the move,
  // a fixup of the brief commit, the PIN line after other output.
  {
    const x = await go({ from: 'gates' }, F_({ preflight: [ok(preText + 'RED=moved\n')] }))
    if (x.status !== 'green') probs.push('resume with the test moved: ' + x.status + ' ' + x.reason)
    const pc = {}
    const s = F_({ preflight: [rec('preflight', redPre, pc)] })
    await go({ from: 'gates' }, s)
    if (!/ --scratch "\$O\/scratch\/red" --moved-ok yes$/.test(pc.preflight || '')) probs.push('from gates: red without --moved-ok')
  }
  await want('moved, but from the build', {}, F_({ preflight: [ok(preText + 'RED=moved\n')] }), 'Preflight', /PINNED or RED line/)
  {
    const x = await go({ from: 'gates' }, F_({ fold: [{ exit_code: 2, stdout: 'PIN=' + P2 + '\nabc fix(x): y\n---\n', stderr: 'prepare: a brief problem' }] }))
    if (x.status !== 'stopped' || x.briefCommit !== P2 || !x.reason.includes('the brief commit is now ' + P2)) probs.push('failed fold after the move: ' + x.briefCommit + ' ' + x.reason)
  }
  {
    const x = await go({ from: 'gates' }, F_({ fold: [ok('Current branch fix/x is up to date.\nPIN=' + P2 + '\nabc fix(x): y\n---\n' + input(H2))] }))
    if (x.status !== 'green' || x.briefCommit !== P2 || /PIN=/.test(x.commits)) probs.push('PIN after other output: ' + x.status + ' ' + x.reason + ' ' + x.commits)
  }
  {
    const fp = {}
    const s = F_({ 'code review': [revText([F('important')])], 'fixer reviews': [rec('fixer reviews', { results: [fixed('C1')] }, fp)], 're-check': [rev()] })
    s.fold = s.fold.map(x => rec('fold', x, fp))
    await go({ from: 'gates' }, s)
    if (!(fp['fixer reviews'] || '').includes('never make a fixup of it, even for the reproducing test')) probs.push('fix fixer: may fixup the brief commit')
    if (!(fp.fold || '').includes('bs=$(git log -1 --no-show-signature --format=%s \'abcdef1\' --) || exit 3; if git log --no-show-signature --format=%s ' + B + '..HEAD -- | grep -qxF "fixup! $bs"; then')) probs.push('fold: no brief-fixup check')
    else if ((fp.fold || '').indexOf('grep -qxF "fixup! $bs"') > fp.fold.indexOf('git rebase --autosquash')) probs.push('fold: brief-fixup check after the rebase')
  }
  // A slice keeps Opus, its PLAN row, and no red check or move.
  const sc = {}
  const s2 = S({ 'builder 1': [rec('builder 1', { status: 'done', commits: ['a'] }, sc)] })
  s2.preflight = s2.preflight.map(x => rec('preflight', x, sc))
  s2.fold = s2.fold.map(x => rec('fold', x, sc))
  const rs = await Script(Object.assign({}, base, { script: s2 }), () => { throw new Error('agent() called') }, async th => Promise.all(th.map(t => t().catch(() => null))), () => {}, () => {})
  if (rs.status !== 'green' || rs.kind !== 'slice' || rs.models.builder !== 'opus' || rs.models.fixer !== 'opus') probs.push('slice: ' + JSON.stringify([rs.status, rs.kind, rs.models]))
  if (/fix_lane|fixup! \$bs/.test(sc.preflight + sc.fold)) probs.push('slice: runs fix_lane.py or the brief-fixup check')
  if (!(sc['builder 1'] || '').includes('PLAN row (M2.3e in docs/PLAN.md)')) probs.push('slice builder: no PLAN row')
  if (probs.length) { bad++; console.log('FAIL fix kind', probs.join('; ')) } else console.log('ok   fix kind')
}
{ // The skill listing's invoke text comes from meta.whenToUse: it must say args is an object.
  const m = new Function(src.replace(/^[\s\S]*?(const meta = \{[\s\S]*?\n\})[\s\S]*$/, '$1') + '\nreturn meta')()
  const w = m.whenToUse || ''
  const miss = ['object', '\\{row, worktree, brief \\(absolute\\), briefCommit, base, out \\(an absolute path prefix'].filter(k => !new RegExp(k).test(w))
  if (miss.length) { bad++; console.log('FAIL whenToUse args object', 'missing: ' + miss.join(', ')) } else console.log('ok   whenToUse args object')
}
process.exit(bad ? 1 : 0)
