# Two passes over the same markup read it differently (a splitter takes a lone backtick as a code span, the renderer as text)

- Prevented by: one tokenizer shared by both passes, or a test that feeds each markup case to both
- Status: open
