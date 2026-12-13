# Nits: fix/handcheck-comment-hosts

- 1 fixed [exception-not-named-with-rule]: docs/HANDCHECK.md's list of hosts a report may hold left out github.com, all loopback and 0.0.0.0; the README left out 0.0.0.0
- 2 fixed [user-doc-simpler-than-rule]: the README said the comment is not posted while the private-hosts file can't be read, but a missing file posts
- 3 dropped [case-fix-newly-reaches-test]: no test of writeManifest's comment_refused set by a host; the copy and the comment carry the same run text, so the publish check refuses first
