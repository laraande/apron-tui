// Tests for .claude/workflows/slice-build.js (trial 0 of docs/CHAIN.md,
// stage 2): every path through the workflow, with args.script standing in
// for the agents and runners. Run by `make hooktest`. Node, no packages.
//
// The script runs here as the Workflow tool runs it: its body inside an
// async function, with agent(), parallel(), log() and phase() passed in.
// agent() throws: in stub mode no agent may start.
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
const pre = ok('BRANCH=m2/x\nBASE=' + B + '\nTOOLS=' + B + '\n' + input(H) + '\nPINNED=ok\n')
const prep = ok(input(H2))
const val = (verdict, items = [], extra = {}) => 'notes\n```json\n' + JSON.stringify(Object.assign({ verdict, items, by_hand: [{ id: 'C9', what: 'look' }], protected: [] }, extra)) + '\n```'
const miss = [{ id: 'C2', status: 'missing', missing_kinds: ['test'], finding: 'no test', looked: 'x' }]
const rev = (findings = [], got = true) => ({ skill_result_received: got, reviewed_head: 'h', findings })
// The code and security reviews answer in text, ending with a json block.
const revText = (findings = [], got = true) => 'The review found ' + findings.length + '.\n```json\n' + JSON.stringify(rev(findings, got)) + '\n```'
const F = (sev, file = 'internal/ui/a.go') => ({ severity: sev, file, line: 1, summary: 's' })
const fixed = id => ({ id, outcome: 'fixed', test: 'TestX', proof: 'FAIL', fixup: 'abc' })
// check_validation.py check as a runner relays it: it decodes the report the
// command carries as base64 and prints the verdict and statuses it checked.
const reportOf = command => {
  const m = /report\.txt' ([A-Za-z0-9+\/=]+) && /.exec(command)
  if (!m) throw new Error('no base64 report in: ' + command)
  const text = Buffer.from(m[1], 'base64').toString('utf8')
  return JSON.parse(/```json\n([\s\S]*)\n```/.exec(text)[1])
}
const chk = ({ command }) => {
  const r = reportOf(command)
  return ok(JSON.stringify({ verdict: r.verdict, items: (r.items || []).map(x => [x.id, x.status]) }))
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
  ['check fails', { from: 'gates' }, S({ 'check v1': [fail('quote not on its line')] }), { status: 'stopped', stage: 'Validate', reason: /quote not/ }],
  ['brief changed after pin (prepare in the fold)', { from: 'gates' }, S({ fold: [{ exit_code: 2, stdout: 'abc x\n---\n', stderr: 'a brief changed after --brief-commit' }] }), { status: 'stopped', stage: 'Fold', reason: /brief changed/ }],
  ['fold prints no prepare output', { from: 'gates' }, S({ fold: [ok('abc feat: x')] }), { status: 'stopped', stage: 'Fold', reason: /no prepare output/ }],
  ['preflight refuses', { from: 'gates' }, S({ preflight: [{ exit_code: 3, stdout: '', stderr: 'the worktree has uncommitted changes' }] }), { status: 'stopped', stage: 'Preflight' }],
  ['builder needs a decision', {}, S({ 'builder 1': [{ status: 'needs_decision', commits: [], decision: 'which key?' }] }), { status: 'stopped', stage: 'Build', reason: /which key/ }],
  ['builder never done', {}, S({ 'builder 1': [{ status: 'more', commits: [] }], 'builder 2': [{ status: 'more', commits: [] }], 'builder 3': [{ status: 'more', commits: [] }] }), { status: 'stopped', stage: 'Build' }],
  ['code review result never came', { from: 'gates' }, S({ 'code review': [revText([], false)] }), { status: 'stopped', stage: 'Review', reason: /never came back/ }],
  ['security finding not fixed', { from: 'gates' }, S({ 'security review': [revText([F('high')])], 'fixer reviews': [{ results: [{ id: 'S1', outcome: 'not_a_bug', why: 'w' }] }] }), { status: 'stopped', stage: 'Fix', reason: /security/ }],
  ['fixer needs a decision', { from: 'gates' }, S({ 'code review': [revText([F('important')])], 'fixer reviews': [{ results: [{ id: 'C1', outcome: 'needs_decision', why: 'ux' }] }] }), { status: 'stopped', stage: 'Fix' }],
  ['fixer skips a finding', { from: 'gates' }, S({ 'code review': [revText([F('important'), F('nit')])], 'fixer reviews': [{ results: [fixed('C1')] }] }), { status: 'stopped', reason: /no result for finding C2/ }],
  ['docs-only evidence fixed without a test', { from: 'gates' }, S({ 'validator v1': [val('missing', [{ id: 'C27', status: 'missing', missing_kinds: ['design'], finding: 'no DESIGN text' }])], 'fixer evidence': [{ results: [{ id: 'C27', outcome: 'fixed', fixup: 'abc' }] }], 'prepare v1b': [prep], 'validator v1b': [val('pass')], 'check v1b': [chk] }), { status: 'green' }],
  ['test evidence fixed without a test', { from: 'gates' }, S({ 'validator v1': [val('missing', [{ id: 'C24', status: 'missing', missing_kinds: ['test', 'notes'], finding: 'no test' }])], 'fixer evidence': [{ results: [{ id: 'C24', outcome: 'fixed', fixup: 'abc' }] }] }), { status: 'stopped', reason: /C24 fixed without a test/ }],
  ['fixed without proof', { from: 'gates' }, S({ 'code review': [revText([F('important')])], 'fixer reviews': [{ results: [{ id: 'C1', outcome: 'fixed', fixup: 'a' }] }] }), { status: 'stopped', reason: /without a test/ }],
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
  ['a gate fixed without a test, with its proof', { from: 'gates' }, S({ 'gates pre': [gates(['make check'])], 'fixer gates': [{ results: [{ id: 'G1', outcome: 'fixed', proof: 'gofmt only', fixup: 'a' }] }],
    'gates pre again': [gates()], 'prepare v1': [prep] }), { status: 'green' }],
  ['a gate fixed without a proof', { from: 'gates' }, S({ 'gates pre': [gates(['make check'])], 'fixer gates': [{ results: [{ id: 'G1', outcome: 'fixed', fixup: 'a' }] }] }), { status: 'stopped', reason: /G1 fixed without a proof/ }],
  ['check reports another verdict than the validator', { from: 'gates' }, S({ 'check v1': [ok('{"verdict":"pass","items":[["C1","evidenced"]]}')] }), { status: 'stopped', stage: 'Validate', reason: /another report/ }],
  ['check prints nothing', { from: 'gates' }, S({ 'check v1': [ok()] }), { status: 'stopped', stage: 'Validate', reason: /another report/ }],
  ['preflight prints no tools commit', { from: 'gates' }, S({ preflight: [ok('BRANCH=m2/x\nBASE=' + B + '\n' + input(H) + '\nPINNED=ok\n')] }), { status: 'stopped', stage: 'Preflight', reason: /TOOLS/ }],
  ['a report too long for one argument', { from: 'gates' }, S({ 'validator v1': [val('pass', [{ id: 'C1', status: 'evidenced', evidence: [{ quote: 'x'.repeat(70000) }] }])] }), { status: 'stopped', stage: 'Validate', reason: /over 60000 characters/ }],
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
// fresh from the preflight's tools commit each time, the validator's report
// only as base64.
{
  const cmds = []
  const rec = (label, result) => g => { cmds.push([label, g.command]); return typeof result === 'function' ? result(g) : result }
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
      continue
    }
    const m = /\{ mkdir '(\/s\/out\/tools-[0-9]+)' && git archive ([0-9a-f]{40}) [^;]*; \} \|\| exit 3; /.exec(c)
    if (!m) { probs.push(label + ': no fresh tools'); continue }
    if (m[2] !== B) probs.push(label + ': tools from ' + m[2])
    if (dirs.has(m[1])) probs.push(label + ': tools dir reused ' + m[1])
    dirs.add(m[1])
    if (!c.includes(m[1] + '/.claude/chain/')) probs.push(label + ': runs a script outside its fresh copy')
  }
  if (!cmds.some(([l, c]) => l === 'check v1' && reportOf(c).items[0].evidence[0].quote.endsWith("'x' é … 👀"))) probs.push('check v1: the report did not round-trip')
  if (probs.length) { bad++; console.log('FAIL runner commands', probs.join('; ')) } else console.log('ok   runner commands', cmds.length)
}
// Seeing what a run is doing: the agents that work for long get the trace
// paragraph, the others don't; the builder's summary and item map, and each
// step's outcome, reach the log.
{
  const prompts = {}
  const logs = []
  const rec = (label, result) => g => { prompts[label] = g.prompt; return result }
  const script = S({
    'builder 1': [rec('builder 1', { status: 'done', commits: ['abcdef1234'], summary: 'the sidebar badge', items: [{ id: 'C1', commits: ['abcdef1234', '1234567aa'] }] })],
    'code review': [rec('code review', revText([F('important')]))], 'security review': [rec('security review', revText())],
    'spec review': [rec('spec review', rev())], 'validator v1': [rec('validator v1', val('pass'))],
    'fixer reviews': [rec('fixer reviews', { results: [fixed('C1')] })], 're-check': [rec('re-check', rev())],
  })
  const r = await Script(Object.assign({}, base, { script }), () => { throw new Error('agent() called') }, async th => Promise.all(th.map(t => t().catch(() => null))), m => logs.push(m), () => {})
  const probs = []
  if (r.status !== 'green') probs.push('status ' + r.status + ': ' + r.reason)
  const traceCmd = l => "'" + l + "' <kind> <item> '<text>' >> '/s/out/trace.log'"
  for (const l of ['builder 1', 'fixer reviews', 're-check']) {
    if (!(prompts[l] || '').includes(traceCmd(l))) probs.push(l + ': no trace command with its label')
  }
  for (const l of ['code review', 'security review', 'spec review', 'validator v1']) {
    if ((prompts[l] || '').includes('trace.log')) probs.push(l + ': has the trace paragraph')
  }
  if (!(prompts['fixer reviews'] || '').includes('`git worktree add` under /s/out/scratch/')) probs.push('fixer: scratch worktree not under out')
  // What a fixer may write outside the worktree is said once, the same way
  // everywhere in its prompt: trace.log and its scratch worktrees.
  const fp = prompts['fixer reviews'] || ''
  if (!fp.includes('trace.log, and your scratch worktrees under /s/out/scratch/, are the only things outside the worktree you may write')) probs.push('fixer: scratch not allowed where trace.log is')
  if (fp.includes('the one file outside the worktree')) probs.push('fixer: told trace.log is the one file outside')
  if (!fp.includes('git -c protocol.file.allow=always submodule update --init')) probs.push('fixer: no submodule step for the scratch worktree')
  if (!/backups?[^.]*under \/s\/out\/scratch\//.test(fp)) probs.push('fixer: backups not under scratch')
  if (!(prompts['builder 1'] || '').includes('the one file outside the worktree you may write')) probs.push('builder: trace.log not the one file outside')
  const want = ['builder 1: done, 1 commits: the sidebar badge', 'builder 1 items: C1 abcdef1+1234567',
    'fixer reviews given: C1', 'fixer reviews: C1 fixed abc', 'reviews: code 1, security 0, spec 0 (C1 important)',
    're-check: 0 findings', 'fold: 2 commits, head ddddddd']
  for (const w of want) if (!logs.includes(w)) probs.push('no log line: ' + w)
  if (!logs.some(l => /^gates pre at ccccccc: pass \(handcheck pass, make check pass/.test(l))) probs.push('no gates log line')
  if (!logs.some(l => /^validator v1 at c{7}: pass, 0 items$/.test(l))) probs.push('no validator log line')
  if (JSON.stringify(r.builder[0].items) !== JSON.stringify([{ id: 'C1', commits: ['abcdef1234', '1234567aa'] }])) probs.push('report.builder has no items')
  if (probs.length) { bad++; console.log('FAIL trace and logs', probs.join('; '), '\n', logs.join('\n ')) } else console.log('ok   trace and logs', logs.length)
}
process.exit(bad ? 1 : 0)
