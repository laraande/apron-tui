# A hand-check `post` step can't send markdown

It posts plain text, so a scenario that checks rendered markdown sees the
asterisks; run wf_073e4024-075 (#418) failed its first hand check on it, and
its fixer typed the message in the composer instead (hits: 1). Parked: Now is
full; un-parks on a second hit, with a markdown option for `post`.
