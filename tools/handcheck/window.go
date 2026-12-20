package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

// windowLabel names the rex window a run uses when -window is not given:
// hc-<slug> for the checkout's branch, the slug being the name's last
// part (after the last "/"), lower-case, with each run of other
// characters than a-z and 0-9 made one "-". So parallel sessions, each
// in its own branch's worktree, never share a window. On main, or with
// no branch (a detached HEAD), it is hc-pr<N> for a -pr run, else
// "handcheck".
func windowLabel(branch, pr string) string {
	if branch != "" && branch != "main" {
		name := branch[strings.LastIndex(branch, "/")+1:]
		var b strings.Builder
		dash := false
		for _, r := range strings.ToLower(name) {
			if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
				if dash && b.Len() > 0 {
					b.WriteByte('-')
				}
				dash = false
				b.WriteRune(r)
			} else {
				dash = true
			}
		}
		if b.Len() > 0 {
			return "hc-" + b.String()
		}
	}
	if pr != "" {
		return "hc-pr" + pr
	}
	return "handcheck"
}

// checkoutBranch is the branch checked out in dir, or "" when HEAD is
// detached or dir is no repository.
func checkoutBranch(dir string) string {
	b, err := git(dir, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return ""
	}
	return b
}

// closeCmd is `handcheck close`: it closes the branch's window (the one
// a run with the same flags would use) and every block in it, so its
// aprond and clients stop, and removes the window's run directory
// (closeRun) with the server log and client state in it. With no branch to name it, the window would
// be the shared "handcheck", which may be another session's: then it
// wants -window (make handcheck-close WINDOW=<label>).
func closeCmd(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("handcheck close", flag.ContinueOnError)
	client := fs.String("client", ".", "the checkout whose branch names the window")
	pr := fs.String("pr", "", "the pull request, for the window's name on main or a detached HEAD")
	window := fs.String("window", "", "the label of the rex window to close (default: as a run picks it)")
	session := fs.String("session", "", "the rex session, or the full ID of a block in it (default $REX_BLOCK: this terminal's)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("close takes no arguments, only flags")
	}
	if *pr != "" && !prRE.MatchString(*pr) {
		return fmt.Errorf("-pr %q: not a pull request number", *pr)
	}
	if *window == "" {
		*window = windowLabel(checkoutBranch(*client), *pr)
		if *window == "handcheck" {
			return fmt.Errorf("no branch to name the window (main or a detached HEAD): the handcheck window may be another session's; name it with make handcheck-close WINDOW=<label>")
		}
	}
	if err := checkRunLabel(*window); err != nil {
		return err
	}
	self := os.Getenv("REX_BLOCK")
	*session = sessionOr(*session)
	if *session == "" {
		return fmt.Errorf("no rex session: REX_BLOCK is not set; run it in a rex terminal, or pass -session")
	}
	d := &rexDriver{r: rexCLI{}, session: *session, window: *window}
	n, err := closeRun(d, self)
	if err != nil {
		return err
	}
	if n == 0 {
		fmt.Fprintf(stdout, "No %s window, or nothing in it to close.\n", *window)
		return nil
	}
	fmt.Fprintf(stdout, "Closed the %s window's %d panes.\n", *window, n)
	return nil
}
