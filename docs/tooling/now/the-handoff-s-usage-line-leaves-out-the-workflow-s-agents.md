# The handoff's usage line leaves out the workflow's agents

`handoff`, step 3, records what the `session-usage` skill counts, which skips
the agents of a `brief-to-pr` run, the builder among them. Hits: 1 (#754: the
two handoffs recorded 23M tokens, the records hold 40M), so the trend cannot
compare the cost of slices. Fix sketch: the skill, which is outside this
repository, also reads `subagents/workflows/*/agent-*.jsonl`; step 3 then
records the total with and without the run. Size: S.
