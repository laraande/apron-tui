# The rex ask rule stops commands that only mention rex

`Bash(rex *-*S*)` in `.claude/settings.json` is there to ask before `rex -S`
reaches another machine, but any later dash and capital S match it. It stopped
a long command whose inline file only said "rex" in its text. Hits: 1 (writing
M4.1e4's brief, #751). Fix sketch: `Bash(rex -S*)` and `Bash(rex * -S*)` in its
place, the `--server` rule kept; try each form of `-S`, since one bundled
behind another flag gets past these. Size: S.
