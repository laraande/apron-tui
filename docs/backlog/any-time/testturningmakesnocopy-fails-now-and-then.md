# `TestTurningMakesNoCopy` fails now and then

- **Kind:** chore
- **What:** the test (`internal/preview`) says that turning a picture
  allocates at most 4096 bytes. On 2026-12-30 it measured 5680 in one CI
  run of #787 (Linux arm64, without `-race`), which changed nothing in
  that package; a rerun passed.
- **Likely cause (not confirmed):** `allocated` reads
  `runtime.MemStats.TotalAlloc`, which counts the whole process, so
  anything another goroutine allocates in the meantime counts too, such
  as a test server of an earlier test that is still finishing.
- **Proposal:** measure again before failing, and take the least of a few
  tries, as #638 did for `TestURLHostRunMemory`. The limit stays: a copy
  of the test's picture is about 3 MB. The other tests that use
  `allocated` need it only if their limit is as tight.
- **Why later:** seen once, and a rerun passes.
- **Done when:** the test passes many runs in a row beside the package's
  other tests, and still fails when `upright` copies the picture.
