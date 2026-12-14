# Nits: fix/handcheck-host-domain

- 1 fixed [leak-check-refuses-public-part]: `HOST.home` was refused when the private domain starts with `home.`, though `home` is a generic domain
- 2 fixed [user-doc-simpler-than-rule]: the README said the domain after `HOST` is refused whole or in any leading part, without the name split at its dot that is still published
- 3 fixed [backlog-entry-not-at-section-end]: the split-at-the-dot bug was written over the fixed entry mid-section, not added at the end of Bugs
- 4 fixed [user-doc-keeps-claim-change]: the README didn't say a stock short name's cut domain is refused, nor that a generic first label alone is allowed
- 5 dropped [leak-check-refuses-public-part]: a cut of a generic first label (`HOST.hom…`) is still refused, as one letter is; documented in domainCut's comment
- 6 dropped [leak-check-refuses-public-part]: a short name under 3 characters ending a sentence at a row's end (`Pi.` then `E`) can refuse plain text; rare, documented in domainCut's comment
