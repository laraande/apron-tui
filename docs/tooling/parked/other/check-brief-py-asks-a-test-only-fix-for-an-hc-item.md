# `check_brief.py` asks a test-only fix for an `hc` item

Its rule fires on `internal/ui` anywhere in the Code section, also for a
`_test.go` file whose fix changes nothing on screen. Hit once
(fix-pastetap-race-flake, 2026-12-20: the brief named the test file without
its folder to pass). Un-parks on a second hit.
