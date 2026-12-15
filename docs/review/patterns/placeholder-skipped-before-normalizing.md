# A redaction placeholder is skipped before the text is normalized, so the skip glues or splits names the normalized search would read (`HOST` replaced by a space that the row join then drops)

- Prevented by: a script rule: a checker skips its own placeholders in each normalized form, after the last normalizing step
- Status: declined 2026-12-14: not pursued (2026-12-14 review)
