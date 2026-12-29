# chore/show-version: the help (F1) ends with this build's version, which
# the filter finds. Each check is a checkbox of the PR's "Try it by hand".
# With PR=<n> the runner builds from an archive of the commit, where Go
# finds no commit to record: the version is "dev" alone. Without it, it
# builds in the checkout, and the commit and its day follow.

me    email me@hc.test

check "F1, then /version: the About group shows the version"
  start
  see   "#General"
  key   f1
  see   "HELP" in bold
  type  "/version"
  see   "About" in bold
  see   "Version  dev"
  key   enter
  see   "/ change"
