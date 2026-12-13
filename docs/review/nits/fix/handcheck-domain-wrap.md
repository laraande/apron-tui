# Nits: fix/handcheck-domain-wrap

- 1 fixed [check-depends-on-list-order]: hostLeak took hosts[0] and hosts[1] as the full and short name; fullHost finds them by value
- 2 fixed [user-doc-simpler-than-rule]: the guides said "the domain after it", true only of the whole domain
- 3 fixed [case-fix-newly-reaches-test]: no test of a wrapped name with hosts unpaired (a stock or short short name) or in another order
- 4 fixed [summary-line-contradicts-detail-below]: the comment-check BACKLOG entry's Severity said only COMMENT=yes; the default ask posts too
- 5 fixed [case-fix-newly-reaches-test]: no test that a domain ending in or holding a generic name is still refused
- 6 fixed [user-doc-simpler-than-rule]: HANDCHECK.md said a generic domain "is no leak", true only of the machine-name check and only of a wholly generic domain
