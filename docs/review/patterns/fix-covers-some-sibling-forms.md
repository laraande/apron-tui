# A fix covers some forms of a command and not its siblings (cd and pushd under a wrapper, not popd or pushd -n)

- Prevented by: a review line: a fix to one form of a command is checked against each sibling form the code handles nearby
- Status: open
