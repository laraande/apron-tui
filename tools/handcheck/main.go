// Command handcheck plays a hand-check scenario: it builds the client and
// a pinned server, starts the server with nothing in it, sets up accounts,
// rooms and messages, runs the client in panes of a rex window, and checks
// what each pane shows. It prints PASS or FAIL for each check, and on a
// failure the screen it saw, and writes a report page with the screen
// each check was judged on.
//
//	handcheck [-pr N | -ref BRANCH] [-client DIR] [-step] [-timeout 5s] [-size 100x30] [-window hc-<branch>] <scenario.hc>
//	handcheck try -pr N [-client DIR] [-timeout 5s] [setup.hc]
//	handcheck close [-client DIR] [-pr N] [-window LABEL]
//
// The scenario language and the project file are described in
// handcheck/README.md of the project that uses it; the project file,
// handcheck.conf, says how to build and run its client and server. Every
// run starts from an empty server and empty client files, kept in the
// user's cache directory under handcheck/runs/<window> until the next run
// in that window or until the window is closed; the panes stay open so
// the last screens can be read.
package main

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func main() {
	err := run(os.Args[1:], os.Stdin, os.Stdout)
	if errors.Is(err, errFailed) {
		os.Exit(1)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "handcheck:", err)
		os.Exit(2)
	}
}

var errFailed = errors.New("a check failed")

func run(args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) > 0 && args[0] == "publish" {
		return publishLater(args[1:], stdin, stdout)
	}
	if len(args) > 0 && args[0] == "close" {
		return closeCmd(args[1:], stdout)
	}
	if len(args) > 0 && args[0] == "stale" {
		return staleCmd(args[1:], stdin, stdout)
	}
	if len(args) > 0 && args[0] == "try" {
		return tryCmd(args[1:], stdin, stdout)
	}
	if len(args) > 0 && args[0] == "with-pr-runner" {
		return withPRRunner(args[1:], stdin, stdout)
	}
	fs := flag.NewFlagSet("handcheck", flag.ContinueOnError)
	client := fs.String("client", ".", "the checkout (or repository, with -ref or -pr) to build the client from")
	ref := fs.String("ref", "", "build the client at this branch, tag or commit of -client's repository, as committed")
	pr := fs.String("pr", "", "a pull request: fetch its head (into refs/handcheck/), build the client there, and play the scenarios it adds or changes")
	remote := fs.String("remote", "origin", "the remote of -pr, and of -base")
	baseBranch := fs.String("base", "main", "the branch that scenarios are changed against")
	folder := fs.String("scenarios", "handcheck", "the folder of scenarios, in the repository")
	comment := fs.String("comment", "ask", "after a -pr run, post the report as a comment on the pull request: ask (only at a terminal), yes or no")
	publish := fs.String("publish", "ask", "after a -pr run that can be published, publish its report to Pages and post the comment with its link: ask (only at a terminal), yes or no")
	stepMode := fs.Bool("step", false, "stop before each step until Enter is pressed")
	timeout := fs.Duration("timeout", 5*time.Second, "how long a check waits for the screen")
	size := fs.String("size", "100x30", "the client panes' size, COLUMNSxROWS")
	window := fs.String("window", "", "the label of the rex window to use (default hc-<slug> of the checkout's branch; on main or a detached HEAD, hc-pr<N> with -pr, else handcheck)")
	session := fs.String("session", "", "the rex session, or the full ID of a block in it, block:<uuid> (default $REX_BLOCK: this terminal's)")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "usage: handcheck [flags] [scenario.hc...]\n\nWith no scenario: those the pull request (-pr) or this checkout adds or changes.")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	// A -window label no run directory can take stops the run here,
	// before it fetches, builds or closes anything; the default label is
	// checked once it is known, below.
	if *window != "" {
		if err := checkRunLabel(*window); err != nil {
			return err
		}
	}
	z, ok := parseSize(*size)
	if !ok || z.cols < 20 || z.rows < 5 {
		return fmt.Errorf("-size %q: want COLUMNSxROWS, 20x5 to 999x999, such as 100x30 (a scenario's `size` step takes a smaller one)", *size)
	}
	cols, rows := z.cols, z.rows
	*session = sessionOr(*session)
	if *session == "" {
		return fmt.Errorf("no rex session: REX_BLOCK is not set; run it in a rex terminal, or pass -session")
	}
	if *pr != "" && *ref != "" {
		return fmt.Errorf("-pr and -ref: give one")
	}
	if *comment != "ask" && *comment != "yes" && *comment != "no" {
		return fmt.Errorf("-comment %q: ask, yes or no", *comment)
	}
	if *publish != "ask" && *publish != "yes" && *publish != "no" {
		return fmt.Errorf("-publish %q: ask, yes or no", *publish)
	}
	checkout, err := filepath.Abs(*client)
	if err != nil {
		return err
	}
	scripts := fs.Args()
	prCopy := "" // the pull request's copy of the scenarios folder
	prDir := ""  // where that copy is: the folder holding it
	baseRef := ""
	changesRunner := false // the pull request changes tools/handcheck
	what := "this checkout"
	if *pr != "" {
		head, bref, err := fetchPR(checkout, *remote, *baseBranch, *pr)
		if err != nil {
			return err
		}
		baseRef = bref
		*ref, what = head, "pull request "+*pr
		changesRunner = prChangesRunner(checkout, head, baseRef)
		if len(scripts) == 0 {
			base, err := handcheckBase()
			if err != nil {
				return err
			}
			dir := filepath.Join(base, "pr", *pr)
			if scripts, err = prScenarios(checkout, head, baseRef, *folder, dir); err != nil {
				return err
			}
			prCopy = filepath.Join(dir, filepath.FromSlash(*folder))
			prDir = dir
		}
	} else if len(scripts) == 0 {
		if scripts, err = localScenarios(checkout, *remote, *baseBranch, *folder); err != nil {
			return err
		}
	}
	if len(scripts) == 0 {
		return fmt.Errorf("%s adds or changes no %s/*.hc against %s: name a scenario (make handcheck HC=%s/<name>.hc)", what, *folder, *baseBranch, *folder)
	}
	// The runner is the checkout make runs in: say so before parsing if
	// main has runner changes it lacks (a scenario may use one). Against
	// the base just fetched for a pull request, else the remote-tracking
	// ref the scenarios were found against; no ref, no notice.
	behindRef, lastFetched := baseRef, false
	if behindRef == "" && refRE.MatchString(*remote) && refRE.MatchString(*baseBranch) && !strings.Contains(*baseBranch, "..") {
		behindRef, lastFetched = "refs/remotes/"+*remote+"/"+*baseBranch, true
	}
	if runnerDir, err := os.Getwd(); err == nil && behindRef != "" {
		if commits, err := runnerBehind(runnerDir, "HEAD", behindRef); err == nil && len(commits) > 0 {
			n := behind{commits: commits, runnerDir: runnerDir, remote: *remote, base: *baseBranch, pr: *pr, lastFetched: lastFetched}
			if *pr != "" {
				// With RUNNER=pr this runner is the pull request's head.
				self, err1 := git(runnerDir, "rev-parse", "HEAD")
				prHead, err2 := git(runnerDir, "rev-parse", *ref+"^{commit}")
				n.prRunner = err1 == nil && err2 == nil && self == prHead
				prCommits, err := runnerBehind(runnerDir, *ref, behindRef)
				n.prBehind = err != nil || len(prCommits) > 0
			}
			fmt.Fprint(stdout, behindNotice(n))
		}
	}
	if *window == "" {
		*window = windowLabel(checkoutBranch(checkout), *pr)
	}
	if err := checkRunLabel(*window); err != nil {
		return err
	}
	o := options{checkout: checkout, ref: *ref, stepMode: *stepMode, prDir: prDir,
		timeout: *timeout, cols: cols, rows: rows, session: *session, window: *window}
	o.scenarios = filepath.Join(checkout, filepath.FromSlash(*folder))
	if prCopy != "" {
		o.scenarios = prCopy
		o.conf = func(string) (*conf, error) {
			return prConf(filepath.Join(checkout, filepath.FromSlash(*folder), "handcheck.conf"), filepath.Join(prCopy, "handcheck.conf"))
		}
	}
	var reps []*report
	var broken []scenarioErr // scenarios that could not run
	o.reports = &reps
	// After a pull request's run: the copy it would publish, and its
	// report as a comment there, if wanted.
	offer := func(err error) error {
		if *pr == "" || (len(reps) == 0 && len(broken) == 0) {
			return err
		}
		// The runner is the code running now: `go run ./tools/handcheck`
		// from its checkout, which -client need not be.
		runnerDir, _ := os.Getwd()
		var changed []string // flags that change what the run draws or checks
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "size" || f.Name == "timeout" || f.Name == "scenarios" {
				if f.Value.String() != f.DefValue {
					changed = append(changed, "-"+f.Name)
				}
			}
		})
		po := pubOptions{pr: *pr, remote: *remote, base: *baseBranch, runner: runnerDir, checkout: checkout,
			baseRef: baseRef, prDir: prDir, stepMode: *stepMode, changed: changed}
		p := preparePublish(po, reps, broken, stdout)
		// Where this pull request's runs are published, to check the
		// links its comment lists.
		site := ""
		if n, err := strconv.Atoi(*pr); err == nil {
			if slug := githubSlug(remoteURLOf(checkout, *remote, false)); slug != "" {
				site = prSite("https://github.com/"+slug, n)
			}
		}
		handled, posted, perr := offerPublish(*publish, *comment, po, p, stdin, stdout)
		// Published and posted, every check passed: nobody needs the
		// window now.
		closeIfPublished(posted, err == nil, &rexDriver{r: newRexer(), session: *session, window: *window}, os.Getenv("REX_BLOCK"), stdout)
		if perr != nil {
			if !handled && *comment == "yes" {
				// Not publishable, and the text-only comment asked for.
				if cerr := offerComment(*comment, *pr, site, reps, broken, stdin, stdout); cerr != nil {
					fmt.Fprintln(stdout, "handcheck:", cerr)
				}
			}
			if err != nil {
				fmt.Fprintln(stdout, "handcheck:", perr)
				return err // a failed check stays the exit status
			}
			return perr
		}
		if handled {
			return err
		}
		return commentOutcome(err, offerComment(*comment, *pr, site, reps, broken, stdin, stdout), stdout)
	}
	if len(scripts) == 1 {
		err := runnerHint(runOne(o, scripts[0], stdin, stdout), *pr, checkout, changesRunner)
		if err == nil || errors.Is(err, errFailed) {
			fmt.Fprintf(stdout, "The %s window keeps the panes as they ended; the server runs there until the next run there,\nor until make handcheck-close WINDOW=%[1]s closes them (a passing run closes it itself once its report is published and its comment posted).\n", *window)
			return offer(err)
		}
		return err // it did not run: nothing to report
	}
	// Every scenario runs, whatever the one before did; the panes are the
	// last one's.
	var lines []string
	bad := 0
	for i, script := range scripts {
		fmt.Fprintf(stdout, "\n=== %s (%d of %d)\n", script, i+1, len(scripts))
		err := runOne(o, script, stdin, stdout)
		switch {
		case err == nil:
			lines = append(lines, "✓ "+script)
		case errors.Is(err, errFailed):
			bad++
			lines = append(lines, "✗ "+script+": a check failed")
		default:
			bad++
			fmt.Fprintln(stdout, "handcheck:", runnerHint(err, *pr, checkout, changesRunner))
			lines = append(lines, "✗ "+script+": "+err.Error())
			broken = append(broken, scenarioErr{script, err.Error()})
		}
	}
	fmt.Fprintf(stdout, "\n%d scenarios:\n  %s\nThe %s window keeps the last one's panes; its server runs there until the next run there,\nor until make handcheck-close WINDOW=%[3]s closes them (a passing run closes it itself once its report is published and its comment posted).\n", len(scripts), strings.Join(lines, "\n  "), *window)
	if bad > 0 {
		return offer(errFailed)
	}
	return offer(nil)
}

type options struct {
	checkout, ref   string
	conf            func(script string) (*conf, error) // the project file; nil: the one beside the scenario
	stepMode        bool
	timeout         time.Duration
	cols, rows      int
	session, window string
	reports         *[]*report // each scenario's report is added here
	prDir           string     // the folder holding the pull request's copy of the scenarios ("": none)
	scenarios       string     // the scenarios folder on disk, the root of includes ("": the scenario's own folder)
}

// newRunner is a runner with nothing set up yet.
func newRunner(o options, c *conf, stdin io.Reader, stdout io.Writer) *runner {
	return &runner{
		c: c, rex: &rexDriver{r: newRexer(), session: o.session, window: o.window},
		out: stdout, in: bufio.NewReader(stdin), stepMode: o.stepMode, ref: o.ref,
		timeout: o.timeout, cols: o.cols, rows: o.rows, inputWait: inputWait,
		panes: map[string]string{}, actors: map[string]*actor{},
		rooms: map[string]string{}, members: map[string]map[string]bool{},
	}
}

// runOne plays one scenario and writes its report.
func runOne(o options, script string, stdin io.Reader, stdout io.Writer) error {
	steps, data, err := parseScenario(script, o.scenarios)
	if err != nil {
		return err
	}
	load := o.conf
	if load == nil {
		load = func(script string) (*conf, error) {
			p, err := findConf(script)
			if err != nil {
				return nil, err
			}
			return readConf(p)
		}
	}
	c, err := load(script)
	if err != nil {
		return err
	}
	r := newRunner(o, c, stdin, stdout)
	defer r.closeActors()
	if err := r.prepare(o.checkout, steps); err != nil {
		return err
	}
	started := time.Now()
	results := r.play(steps)
	rep := report{
		Scenario: script, Client: r.clientDesc, Server: c.vals["server-commit"][0], Commit: r.commit,
		Started: started.Format("2006-01-02 15:04:05 MST"), Checks: r.checks,
	}
	if b, err := os.ReadFile(r.logPath); err == nil {
		if len(b) > 1<<20 {
			b = b[len(b)-(1<<20):]
			if i := bytes.IndexByte(b, '\n'); i >= 0 {
				b = b[i+1:] // whole lines only
			}
		}
		rep.Log = string(b)
	}
	rep.Rec = r.rec.view(r.checks, pageBudget(rep))
	for _, c := range r.checks[1:] {
		switch c.Status {
		case "pass":
			rep.Passed++
		case "fail":
			rep.Failed++
		default:
			rep.NotRun++
		}
	}
	if r.checks[0].Status == "fail" {
		rep.Failed++
	}
	r.forPublish(&rep, o, script, data, steps, started)
	if p, err := writeReport(filepath.Join(r.base, "reports"), rep); err != nil {
		fmt.Fprintln(stdout, "handcheck: the report:", err)
	} else {
		rep.Path = p
		fmt.Fprintln(stdout, "\nreport: file://"+p)
	}
	if o.reports != nil {
		*o.reports = append(*o.reports, &rep)
	}
	return summary(stdout, results)
}

func summary(w io.Writer, results []result) error {
	pass, fail, skipped := 0, 0, 0
	for _, res := range results {
		switch {
		case !res.ran:
			skipped++
		case res.err != nil:
			fail++
		case res.label != "setup":
			pass++
		}
	}
	fmt.Fprintf(w, "\n%d passed, %d failed, %d not run.", pass, fail, skipped)
	for _, res := range results {
		if !res.ran {
			fmt.Fprintf(w, "\n  not run: %s", res.label)
		}
	}
	fmt.Fprintln(w)
	if fail > 0 {
		return errFailed
	}
	return nil
}

// pageBudget is what the rest of the page leaves the recording of its cap.
func pageBudget(rep report) int {
	budget := maxPageBytes - len(template.HTMLEscapeString(rep.Log)) - 64<<10
	for _, c := range rep.Checks {
		for _, st := range c.Steps {
			budget -= len(st.Screen)
		}
	}
	return budget
}

// inputWait is how long a step that sends input waits for the screen to
// change before the recording takes its frame.
const inputWait = 500 * time.Millisecond

// closeIfPublished closes the run's window and removes its run
// directory, as `handcheck close` does (closeRun), when posted and
// passed: the report is on Pages and its comment on the pull request,
// after a yes to the publish question or PUBLISH=yes, and every check
// passed. A failed check keeps the window, so its panes and the server
// log can be looked into. A run whose comment was not posted in this
// call (a no, PUBLISH=no, COMMENT=no, no terminal to ask on, a run that
// can't be published, a refused comment, a failed push, local save or
// comment) keeps it too, and its server with it. `handcheck publish
// <run dir>`, the comment's retry, takes the report's folder
// (reports/<name>) and reads nothing else, never the run directory
// (runs/<window>). A close
// that fails is printed, never an error: the run is published.
func closeIfPublished(posted, passed bool, d *rexDriver, self string, out io.Writer) {
	if !posted {
		return
	}
	if !passed {
		fmt.Fprintf(out, "The %s window stays open: a check failed. Close it with make handcheck-close WINDOW=%[1]s when you are done.\n", d.window)
		return
	}
	n, err := closeRun(d, self)
	if err != nil {
		fmt.Fprintf(out, "handcheck: published and posted, but the %s window was not closed: %v; close it with make handcheck-close WINDOW=%[1]s\n", d.window, err)
		return
	}
	if n == 0 {
		fmt.Fprintf(out, "No %s window was left to close; its run folder is removed: the report is published and its comment posted.\n", d.window)
		return
	}
	fmt.Fprintf(out, "Closed the %s window's %s: the report is published and its comment posted.\n", d.window, plural(n, "pane", "panes"))
}

// sessionOr is the -session flag, or this terminal's block: Rex sets
// REX_BLOCK in each terminal (not REX_SESSION, since its 0.1.0-preview.23),
// and a block's full ID names the session that holds it.
func sessionOr(flag string) string {
	if flag != "" {
		return flag
	}
	return os.Getenv("REX_BLOCK")
}

// publishLater is `handcheck publish <run dir>`: it publishes the copy a
// run rendered and checked earlier (its publish/ folder), asking first
// as a run does.
func publishLater(args []string, stdin io.Reader, stdout io.Writer) error {
	fs := flag.NewFlagSet("handcheck publish", flag.ContinueOnError)
	remote := fs.String("remote", "origin", "the remote whose gh-pages to publish to")
	comment := fs.String("comment", "ask", "post the comment with the link: ask (with the question), yes or no")
	publish := fs.String("publish", "ask", "ask (only at a terminal) or yes")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "usage: handcheck publish [flags] <run dir>\n\nPublishes the copy a -pr run rendered into <run dir>/publish/ (the run dir is the report's folder).")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return errors.New("handcheck publish: give one run dir")
	}
	if *comment != "ask" && *comment != "yes" && *comment != "no" {
		return fmt.Errorf("-comment %q: ask, yes or no", *comment)
	}
	if *publish != "ask" && *publish != "yes" {
		return fmt.Errorf("-publish %q: ask or yes", *publish)
	}
	if *publish == "ask" && !isTerminal() {
		return errors.New("handcheck publish: no terminal to ask at; pass -publish yes")
	}
	dir := fs.Arg(0)
	if filepath.Base(filepath.Clean(dir)) != "publish" {
		dir = filepath.Join(dir, "publish")
	}
	checkout, err := os.Getwd()
	if err != nil {
		return err
	}
	_, _, err = publishCopy(*publish, *comment, checkout, *remote, dir, stdin, stdout)
	return err
}
