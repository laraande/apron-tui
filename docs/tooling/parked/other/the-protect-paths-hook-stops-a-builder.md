# The protect-paths hook stops a builder for a change that is not its own

It reads the whole branch, so a `CLAUDE.md` line the user had agreed,
committed by the main session, blocked the fixer's hand-back twice. Hit once
(#717, 2026-12-28); the way round is to commit such a line after the last fix
round. Un-parks on a second hit.
