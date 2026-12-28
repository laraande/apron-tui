# Hand-check windows are fixed one case at a time

When a window opens, goes stale and closes was patched in 5 PRs in two days
(#464, #466, #478, #502, #507; hits: 5). Parked 2026-12-21 to make room in
Now; un-parks on the next stale window, with one design in handcheck/README.md
(which run owns which window, its states, what closes it in each) that the
runner and `maintain` follow.
