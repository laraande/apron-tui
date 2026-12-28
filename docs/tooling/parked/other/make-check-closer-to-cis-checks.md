# `make check` closer to CI's checks

Found by the 2026-12-11 docs review. Hit once (#623: goldens in local time;
`make check` now runs the race tests in UTC); un-parks when another branch
passes `make check` and fails CI.
