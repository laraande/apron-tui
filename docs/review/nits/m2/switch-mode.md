# Nits: m2/switch-mode

- 1 fixed [user-doc-simpler-than-rule]: the README's sidebar cursor line, simpler than B2 (slice-build run C6)
- 2 fixed [code-path-left-after-helper-absorbs]: two placement paths left after the selection helper took the choice (slice-build run C7)
- 3 fixed [user-doc-keeps-claim-change]: DESIGN 8.6 "entering selection mode selects the newest message", though a room opened in selection selects its first unread
- 4 fixed [regression-test-comment-names-case]: TestCursorKeys' k message wanted a move its room has no message for; the move is checked in TestSwitchSelectsFirstUnreadOrBottom
- 5 fixed [test-twin-checks-less]: TestN99_SwitchInSelectionSelectsEditedMention checked the selection, not the read state
- 6 fixed [test-pins-notes-answer-unnamed]: TestSwitchLateSelectsEditedMention pinned N99, renamed TestN99_ and in the Tracker
- 7 fixed [doc-comment-updated-behavior-change]: settle's late-block "B2: also with posts of yours unsent" comment, reworded
