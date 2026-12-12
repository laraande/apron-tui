# Nits: fix/thread-edit-unread

- 1 fixed [field-splits-comment-from-fields]: the marks field sat between readsListed's comment and the joined field it describes
- 2 fixed [regression-test-comment-names-case]: TestN96_JoinedThreadWatermarkFromRecord's comment said it covered the joined branch's mark, which it no longer reaches
- 3 fixed [doc-comment-updated-behavior-change]: markRoom's comment, DESIGN 4.5 and N96 still said a room with no record starts at 0
- 4 fixed [tracker-row-departs-from-format]: the N127 Tracker row's title was a question
- 5 fixed [tracker-row-departs-from-format]: the N127 Tracker row's test names lacked spaces after commas
- 6 fixed [code-comment-uses-prose-spec-ref]: new code comments wrote "spec 3.4" instead of §3.4
