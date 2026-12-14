# Nits: m2/view-overlay

- 1 fixed [set-member-read-from-old-source]: your own name counted under the sign-in name while other authors used the kept names (slice-build run 2, C5)
- 2 fixed [list-names-rule-reads-complete]: N85's list of name sources left out room_update's joined members and the auth/me `you` (slice-build run 2, C6)
- 3 fixed [test-pins-notes-answer-unnamed]: the N86 test of your own count not named in the Tracker row (slice-build run 2, R2)
- 4 fixed [doc-comment-updated-behavior-change]: userNotice's doc comment still said profiles are kept by the UI (slice-build run 4, C4)
- 5 fixed [merged-field-null-unpinned]: `"name": null` in a merged user object clears the kept name, unpinned (slice-build run 4, P3)
