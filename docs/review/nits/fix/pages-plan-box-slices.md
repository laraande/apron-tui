# Nits: fix/pages-plan-box-slices

- 1 fixed [markup-spacing-only-from-css]: the slice states had no space between them without the styles
- 2 fixed [case-fix-newly-reaches-test]: no test for an increment in progress without slices
- 3 dropped [fallback-takes-meaningful-style]: a status that fails to parse is drawn muted; the test on the real plan already fails on it
