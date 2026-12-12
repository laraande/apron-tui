# A test compares two lists item by item without checking their lengths (a parser that drops a line passes)

- Prevented by: a test rule: compare whole slices (`slices.Equal`, `reflect.DeepEqual`) or check the lengths first
- Status: open
