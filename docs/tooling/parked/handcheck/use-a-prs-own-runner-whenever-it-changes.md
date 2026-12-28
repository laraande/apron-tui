# Use a PR's own runner whenever it changes the runner

`RUNNER=pr` exists, but is suggested only when a scenario fails on a command
the runner lacks; a change to an existing command still runs on the old
runner. No hit; un-parks when a runner change passes with the old runner.
