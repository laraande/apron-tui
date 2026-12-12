# Nits: chore/path-archtest-docs-pass

- 1 fixed [static-scan-readers-recognizes-some]: TestDocPathsExist saw only ``` fences, so ~~~ and nested fences flipped its state
- 2 dropped [static-scan-readers-recognizes-some]: backticks paired per line, so a span wrapped across lines mispairs the rest of the line
- 3 fixed [planned-mark-never-cleared]: a *(planned)* mark on a path that now exists passed silently
- 4 fixed [user-doc-simpler-than-rule]: docs/health/README.md gave the `## Docs` section without saying the site refuses `###` in it
- 5 fixed [test-relies-machine-runs]: untracked files counted as existing, so a local run passed what CI's checkout fails
- 6 fixed [relaxed-safeguard-names-no-catch]: the docs pass dropped every missing path, though the archtest sees only backticked ones under a top-level folder
- 7 fixed [case-fix-newly-reaches-test]: the stricter fence close could leave a fence open and hide the rest of a doc, with no report and no test
- 8 fixed [doc-generalizes-over-list-some]: docs/health/README.md listed only some of the paths the archtest skips
