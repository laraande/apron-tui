# Hand-check windows are fixed one case at a time

When a window opens, goes stale and closes was patched in 5 PRs in two days
(#464, #466, #478, #502, #507; hits: 5). Parked: since #507 (2026-12-20) a
passing run closes its window once its report is published and its comment
posted (a failed run's stays open on purpose); un-parks on the next stale
window, with one design in handcheck/README.md (which run owns which window,
its states, what closes it in each) that the runner and `maintain` follow.
