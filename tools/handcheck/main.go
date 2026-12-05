// Command handcheck plays a hand-check scenario: it builds the client and
// a pinned server, starts the server with nothing in it, sets up accounts,
// rooms and messages, runs the client in panes of a rex window, and checks
// what each pane shows. It prints PASS or FAIL for each check, and on a
// failure the screen it saw, and writes a report page with the screen
// each check was judged on.
//
//	handcheck [-pr N | -ref BRANCH] [-client DIR] [-step] [-timeout 5s] [-size 100x30] [-window handcheck] <scenario.hc>
//
// The scenario language and the project file are described in
// handcheck/README.md of the project that uses it; the project file,
// handcheck.conf, says how to build and run its client and server. Every
// run starts from an empty server and empty client files, kept in the
// user's cache directory under handcheck/run until the next run; the
// panes stay open so the last screens can be read.
package main

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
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
	fs := flag.NewFlagSet("handcheck", flag.ContinueOnError)
	client := fs.String("client", ".", "the checkout (or repository, with -ref or -pr) to build the client from")
	ref := fs.String("ref", "", "build the client at this branch, tag or commit of -client's repository, as committed")
	pr := fs.String("pr", "", "a pull request: fetch its head (into refs/handcheck/), build the client there, and play the scenarios it adds or changes")
	remote := fs.String("remote", "origin", "the remote of -pr, and of -base")
	baseBranch := fs.String("base", "main", "the branch that scenarios are changed against")
	folder := fs.String("scenarios", "handcheck", "the folder of scenarios, in the repository")
	stepMode := fs.Bool("step", false, "stop before each step until Enter is pressed")
	timeout := fs.Duration("timeout", 5*time.Second, "how long a check waits for the screen")
	size := fs.String("size", "100x30", "the client panes' size, COLUMNSxROWS")
	window := fs.String("window", "handcheck", "the label of the rex window to use")
	session := fs.String("session", os.Getenv("REX_SESSION"), "the rex session (default $REX_SESSION)")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "usage: handcheck [flags] [scenario.hc...]\n\nWith no scenario: those the pull request (-pr) or this checkout adds or changes.")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	var cols, rows int
	if _, err := fmt.Sscanf(*size, "%dx%d", &cols, &rows); err != nil || cols < 20 || rows < 5 {
		return fmt.Errorf("-size %q: want COLUMNSxROWS, such as 100x30", *size)
	}
	if *session == "" {
		return fmt.Errorf("no rex session: run it in rex, or pass -session")
	}
	if *pr != "" && *ref != "" {
		return fmt.Errorf("-pr and -ref: give one")
	}
	checkout, err := filepath.Abs(*client)
	if err != nil {
		return err
	}
	scripts := fs.Args()
	prCopy := "" // the pull request's copy of the scenarios folder
	what := "this checkout"
	if *pr != "" {
		head, baseRef, err := fetchPR(checkout, *remote, *baseBranch, *pr)
		if err != nil {
			return err
		}
		*ref, what = head, "pull request "+*pr
		if len(scripts) == 0 {
			cache, err := os.UserCacheDir()
			if err != nil {
				return err
			}
			dir := filepath.Join(cache, "handcheck", "pr", *pr)
			if scripts, err = prScenarios(checkout, head, baseRef, *folder, dir); err != nil {
				return err
			}
			prCopy = filepath.Join(dir, filepath.FromSlash(*folder))
		}
	} else if len(scripts) == 0 {
		if scripts, err = localScenarios(checkout, *remote, *baseBranch, *folder); err != nil {
			return err
		}
	}
	if len(scripts) == 0 {
		return fmt.Errorf("%s adds or changes no %s/*.hc against %s: name a scenario (make handcheck HC=%s/<name>.hc)", what, *folder, *baseBranch, *folder)
	}
	o := options{checkout: checkout, ref: *ref, stepMode: *stepMode,
		timeout: *timeout, cols: cols, rows: rows, session: *session, window: *window}
	if prCopy != "" {
		o.conf = func(string) (*conf, error) {
			return prConf(filepath.Join(checkout, filepath.FromSlash(*folder), "handcheck.conf"), filepath.Join(prCopy, "handcheck.conf"))
		}
	}
	if len(scripts) == 1 {
		err := runOne(o, scripts[0], stdin, stdout)
		if err == nil || errors.Is(err, errFailed) {
			fmt.Fprintf(stdout, "The %s window keeps the panes as they ended; the server runs there until the next run.\n", *window)
		}
		return err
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
			fmt.Fprintln(stdout, "handcheck:", err)
			lines = append(lines, "✗ "+script+": "+err.Error())
		}
	}
	fmt.Fprintf(stdout, "\n%d scenarios:\n  %s\nThe %s window keeps the last one's panes; its server runs there until the next run.\n", len(scripts), strings.Join(lines, "\n  "), *window)
	if bad > 0 {
		return errFailed
	}
	return nil
}

type options struct {
	checkout, ref   string
	conf            func(script string) (*conf, error) // the project file; nil: the one beside the scenario
	stepMode        bool
	timeout         time.Duration
	cols, rows      int
	session, window string
}

// runOne plays one scenario and writes its report.
func runOne(o options, script string, stdin io.Reader, stdout io.Writer) error {
	steps, err := parseFile(script)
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
	r := &runner{
		c: c, rex: &rexDriver{r: rexCLI{}, session: o.session, window: o.window},
		out: stdout, in: bufio.NewReader(stdin), stepMode: o.stepMode, ref: o.ref,
		timeout: o.timeout, cols: o.cols, rows: o.rows,
		panes: map[string]string{}, actors: map[string]*actor{},
		rooms: map[string]string{}, members: map[string]map[string]bool{},
	}
	defer r.closeActors()
	if err := r.prepare(o.checkout, steps); err != nil {
		return err
	}
	started := time.Now()
	results := r.play(steps)
	rep := report{
		Scenario: script, Client: r.clientDesc, Server: c.vals["server-commit"][0],
		Started: started.Format("2006-01-02 15:04:05"), Checks: r.checks,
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
	if p, err := writeReport(filepath.Join(r.base, "reports"), rep); err != nil {
		fmt.Fprintln(stdout, "handcheck: the report:", err)
	} else {
		fmt.Fprintln(stdout, "\nreport: file://"+p)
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
