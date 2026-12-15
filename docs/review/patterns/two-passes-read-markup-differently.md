# Two passes over the same markup read it differently (a splitter takes a lone backtick as a code span, the renderer as text)

- Prevented by: one tokenizer shared by both passes, or a test that feeds each markup case to both
- Status: declined 2026-12-14: not pursued (2026-12-14 review)
