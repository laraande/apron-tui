package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
)

// A run's window stays open after the run, with its server, until
// someone closes it (make handcheck-close). A session that ends before
// that leaves it behind; `handcheck stale` finds such windows by their
// pull requests, and make worktree-prune offers to close each.

// prState is a pull request as `gh pr list` gives it.
type prState struct {
	Number int    `json:"number"`
	Head   string `json:"headRefName"`
	State  string `json:"state"`
	Cross  bool   `json:"isCrossRepository"`
}

// staleWindow is a hand-check window whose pull requests have all
// merged or closed: PR is the newest of them, State its state.
type staleWindow struct {
	Label string
	PR    int
	State string
}

// prLimit is how many pull requests, the newest first, stale reads: a
// window of an older one is not found.
const prLimit = 300

// staleWindows picks, from the window labels given, in their order, the
// hand-check windows whose pull requests have all merged or closed. A
// window's pull requests are those of this repository whose branch names
// it (hc-<slug>, windowLabel) and those, a fork's too, whose number does
// (hc-pr<N>, a run on main or a detached HEAD, and try-pr<N>, a try). A
// window is kept when an
// open pull request names it, when none does (a branch with no pull
// request yet, a -window of someone's own), or when a local branch
// (branches) names it that is no merged or closed pull request's branch:
// a new branch whose name ends as an older merged one's did
// (chore/reused after fix/reused) may be running in it.
func staleWindows(labels []string, prs []prState, branches []string) []staleWindow {
	named := map[string][]prState{}
	for _, p := range prs {
		if l := windowLabel(p.Head, ""); !p.Cross && l != "handcheck" {
			named[l] = append(named[l], p)
		}
		pl := windowLabel("", strconv.Itoa(p.Number))
		named[pl] = append(named[pl], p)
		named[tryLabel(strconv.Itoa(p.Number))] = append(named[tryLabel(strconv.Itoa(p.Number))], p)
	}
	var got []staleWindow
	for _, l := range labels {
		ps := named[l]
		if len(ps) == 0 {
			continue
		}
		open := false
		newest := ps[0]
		heads := map[string]bool{}
		for _, p := range ps {
			open = open || strings.EqualFold(p.State, "open")
			if p.Number > newest.Number {
				newest = p
			}
			if !p.Cross {
				heads[p.Head] = true
			}
		}
		for _, b := range branches {
			if windowLabel(b, "") == l && !heads[b] {
				open = true
			}
		}
		if !open {
			got = append(got, staleWindow{Label: l, PR: newest.Number, State: strings.ToLower(newest.State)})
		}
	}
	return got
}

// listBranches is this repository's local branches, from git. Tests
// replace it.
var listBranches = func() ([]string, error) {
	cmd := exec.Command("git", "for-each-ref", "--format=%(refname:short)", "refs/heads/")
	cmd.Env = cleanGitEnv(os.Environ())
	out, err := cmd.Output()
	if err != nil {
		msg := err.Error()
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			msg = strings.TrimSpace(string(ee.Stderr))
		}
		return nil, fmt.Errorf("git for-each-ref: %s", msg)
	}
	return strings.Fields(string(out)), nil
}

// listPRs is the repository's newest pull requests, of any state, from
// gh, run without GH_TOKEN so it uses the keyring's sign-in (as make
// worktree-prune). Tests replace it.
var listPRs = func() ([]prState, error) {
	cmd := exec.Command("gh", "pr", "list", "--state", "all", "--limit", strconv.Itoa(prLimit),
		"--json", "number,headRefName,state,isCrossRepository")
	var env []string
	for _, e := range cleanGitEnv(os.Environ()) {
		if !strings.HasPrefix(e, "GH_TOKEN=") {
			env = append(env, e)
		}
	}
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		msg := err.Error()
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			msg = strings.TrimSpace(string(ee.Stderr))
		}
		return nil, fmt.Errorf("gh pr list: %s", msg)
	}
	var prs []prState
	if err := json.Unmarshal(out, &prs); err != nil {
		return nil, fmt.Errorf("gh pr list: %w", err)
	}
	return prs, nil
}

// newRexer is the rex command line. Tests replace it.
var newRexer = func() rexer { return rexCLI{} }

// windowLabels is every window's label in the session, in rex's order.
func (d *rexDriver) windowLabels() ([]string, error) {
	out, err := d.r.run("window", "list", "-s", d.session, "--json")
	if err != nil {
		return nil, err
	}
	var l struct {
		Session string `json:"session_id"`
		Windows []struct {
			Label string `json:"label"`
		} `json:"windows"`
	}
	if err := json.Unmarshal(out, &l); err != nil {
		return nil, fmt.Errorf("rex window list: %w", err)
	}
	if l.Session != "" {
		d.session = l.Session
	}
	var got []string
	for _, w := range l.Windows {
		got = append(got, w.Label)
	}
	return got, nil
}

// staleCmd is `handcheck stale`: it lists this rex session's hand-check
// windows whose pull requests have all merged or closed (staleWindows),
// one line each, and changes nothing. With -close it asks, for each, on
// the terminal, and closes those said yes to as `handcheck close` does
// (every block in the window but this terminal's, which stops their
// programs, and the window's run directory); with no terminal to ask on, it keeps them all. A gh, git or
// rex failure is an error, never an empty list; a window that fails to
// close is named, and the others are still asked about.
func staleCmd(args []string, stdin io.Reader, stdout io.Writer) error {
	fs := flag.NewFlagSet("handcheck stale", flag.ContinueOnError)
	closeThem := fs.Bool("close", false, "ask, for each window listed, whether to close it")
	session := fs.String("session", "", "the rex session, or the full ID of a block in it (default $REX_BLOCK: this terminal's)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("stale takes no arguments, only flags")
	}
	*session = sessionOr(*session)
	if *session == "" {
		return fmt.Errorf("no rex session: REX_BLOCK is not set; run it in a rex terminal, or pass -session")
	}
	d := &rexDriver{r: newRexer(), session: *session}
	labels, err := d.windowLabels()
	if err != nil {
		return err
	}
	prs, err := listPRs()
	if err != nil {
		return err
	}
	branches, err := listBranches()
	if err != nil {
		return err
	}
	stale := staleWindows(labels, prs, branches)
	sort.SliceStable(stale, func(i, j int) bool { return stale[i].PR < stale[j].PR })
	if len(stale) == 0 {
		fmt.Fprintln(stdout, "No hand-check window of a merged or closed pull request.")
		return nil
	}
	if !*closeThem {
		for _, w := range stale {
			fmt.Fprintf(stdout, "%s: #%d %s\n", w.Label, w.PR, w.State)
		}
		return nil
	}
	self := os.Getenv("REX_BLOCK")
	in := bufio.NewReader(stdin)
	var failed []string
	for _, w := range stale {
		if !isTerminal() {
			fmt.Fprintf(stdout, "no terminal to ask on: kept %s (#%d %s)\n", w.Label, w.PR, w.State)
			continue
		}
		fmt.Fprintf(stdout, "close the %s window (#%d %s)? [y/N] ", w.Label, w.PR, w.State)
		answer, _ := in.ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
			fmt.Fprintf(stdout, "kept %s: you said no\n", w.Label)
			continue
		}
		wd := &rexDriver{r: d.r, session: d.session, window: w.Label}
		n, err := closeRun(wd, self)
		switch {
		case err != nil:
			fmt.Fprintf(stdout, "could not close %s: %v\n", w.Label, err)
			failed = append(failed, w.Label)
		case n == 0:
			fmt.Fprintf(stdout, "No %s window, or nothing in it to close.\n", w.Label)
		default:
			fmt.Fprintf(stdout, "Closed the %s window's %d panes.\n", w.Label, n)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("could not close: %s", strings.Join(failed, ", "))
	}
	return nil
}
