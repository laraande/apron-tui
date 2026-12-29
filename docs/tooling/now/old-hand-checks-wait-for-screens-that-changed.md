# Old hand checks wait for screens that have changed

Nobody plays a merged slice's scenario again unless a PR changes what it
covers, so some no longer pass: m2.3a.hc waits for `commands come with M3`,
m3.9a.hc for a Preferences row now below the fold, both for the old badges
`INSERT` and `SELECT`, and m2.4b.hc stopped at a read-state step. Hits: 1
(M4.1a2's run, #742). Fix sketch: play every scenario once at a milestone
boundary, and repair or delete those that fail. Size: S.
