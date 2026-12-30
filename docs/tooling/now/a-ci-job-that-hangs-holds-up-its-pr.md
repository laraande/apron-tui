# A CI job that hangs holds up its pull request

A job in `ci.yml` has no `timeout-minutes`, so one whose runner hangs stays
"in progress" for up to GitHub's 6 hours, and an accepted pull request waits.
Evidence: #770 (2026-12-30): the arm64 tests passed in 2 minutes, then the
job hung in checkout's cleanup for over 35; a cancel and a force-cancel took
minutes to work. 1 hit. Fix: `timeout-minutes` on each job, well above its
usual time (the race tests on main take about 20 minutes). Size: S.
