# The site does not show the two lanes

The front page's "Now" shows one increment, so the other lane's slice and both
lanes' order are only in PLAN.md, "Two lanes"; the second lane stood empty
twice, 9.4 hours in all, by 2026-12-30 (2 hits; #794). Fix: `pages-index` draws
each lane (done, in progress, next, "nothing dealt yet") from that list, in a
fixed form that a test reads. Size: M.
