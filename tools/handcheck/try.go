package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// tryLabel names the rex window of a pull request's try: its own, so a
// hand-check run in the branch's window never replaces it.
func tryLabel(pr string) string { return "try-pr" + pr }

// trySetup is the scenario a try uses with none named, in the scenarios
// folder; a pull request that needs another state adds a try-*.hc.
const trySetup = "try.hc"

// tryCmd is `handcheck try -pr N [setup.hc]` (make try PR=<n>): it builds
// pull request N at its head, plays a setup scenario, and leaves the
// client running in the window try-pr<N> for a person to use, its pane
// filling the window when it is the only one. Nothing is judged for a
// report or published. The setup is the one named, else the try-*.hc the
// pull request adds or changes, else its try.hc if it changes that, else
// the checkout's try.hc; the commands
// and paths come from the checkout's handcheck.conf, as in a -pr run,
// wherever the setup is. Another try of the same pull request replaces
// the window's panes; `handcheck close -window try-pr<N>` (make try-close
// PR=<n>) ends it.
func tryCmd(args []string, stdin io.Reader, stdout io.Writer) error {
	fs := flag.NewFlagSet("handcheck try", flag.ContinueOnError)
	client := fs.String("client", ".", "the checkout whose repository has the pull request, and whose handcheck.conf is used")
	pr := fs.String("pr", "", "the pull request to try, built at its head")
	timeout := fs.Duration("timeout", 5*time.Second, "how long a check in the setup waits for the screen")
	session := fs.String("session", "", "the rex session, or the full ID of a block in it (default $REX_BLOCK: this terminal's)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *pr == "" {
		return errors.New("try: give the pull request (make try PR=<n>)")
	}
	if fs.NArg() > 1 {
		return errors.New("try takes one setup scenario")
	}
	*session = sessionOr(*session)
	if *session == "" {
		return errors.New("no rex session: REX_BLOCK is not set; run it in a rex terminal, or pass -session")
	}
	checkout, err := filepath.Abs(*client)
	if err != nil {
		return err
	}
	const folder = "handcheck"
	head, baseRef, err := fetchPR(checkout, "origin", "main", *pr)
	if err != nil {
		return err
	}
	// The pull request's scenarios folder, read before anything starts and
	// then not needed: a folder of this try's own, since a hand-check run
	// of the same pull request may go on beside it.
	tmp, err := os.MkdirTemp("", "handcheck-try-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	dir := filepath.Join(tmp, "pr")
	changed, err := prScenarios(checkout, head, baseRef, folder, dir)
	if err != nil {
		return err
	}
	if len(changed) == 0 { // prScenarios wrote nothing
		if err := extractFolder(checkout, head, folder, dir); err != nil {
			return err
		}
	}
	local := filepath.Join(checkout, folder)
	script, scenarios := filepath.Join(local, trySetup), local
	if fs.NArg() == 1 {
		script = fs.Arg(0)
	} else {
		var setups, def []string
		for _, p := range changed {
			switch name := filepath.Base(p); {
			case strings.HasPrefix(name, "try-"):
				setups = append(setups, p)
			case name == trySetup:
				def = append(def, p)
			}
		}
		if len(setups) == 0 {
			setups = def // the default, as the pull request's interface needs it
		}
		if len(setups) > 1 {
			var names []string
			for _, p := range setups {
				names = append(names, screenSafe(filepath.Base(p)))
			}
			return fmt.Errorf("pull request %s has %d setups (%s): name one, from a checkout that has it, such as the pull request's worktree (make try PR=%[1]s HC=<file>)", *pr, len(names), strings.Join(names, ", "))
		}
		if len(setups) == 1 {
			script, scenarios = setups[0], filepath.Join(dir, folder)
		}
	}
	steps, _, err := parseScenario(script, scenarios)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(steps, func(s step) bool { return s.cmd == "start" }) {
		return fmt.Errorf("%s never starts the app: it needs a `start` step", script)
	}
	c, err := prConf(filepath.Join(local, "handcheck.conf"), filepath.Join(dir, folder, "handcheck.conf"))
	if err != nil {
		return err
	}
	window := tryLabel(*pr)
	r := newRunner(options{ref: head, timeout: *timeout, cols: 100, rows: 30, session: *session, window: window}, c, stdin, stdout)
	defer r.closeActors()
	failed := func() {
		fmt.Fprintf(stdout, "\nThe setup failed: the %s window is left as it was then.\nClose it with make try-close PR=%s.\n", window, *pr)
	}
	if err := r.prepare(checkout, steps); err != nil {
		if r.serverBlock != "" {
			failed()
		}
		return err
	}
	files, err := sampleFiles(r.dir)
	if err != nil {
		return err
	}
	for _, res := range r.play(steps) {
		if res.err != nil {
			failed()
			return errFailed
		}
	}
	for name, b := range r.panes {
		if done, how, err := r.rex.exited(b); err != nil {
			return err
		} else if done {
			fmt.Fprintf(stdout, "\nThe app in pane %s has ended (%s).\n", name, orOK(how))
			failed()
			return errFailed
		}
	}
	if len(r.panes) == 1 {
		for _, b := range r.panes {
			if err := r.rex.zoom(b); err != nil {
				fmt.Fprintln(stdout, "handcheck: the app's pane does not fill its window:", err) // it runs all the same
			}
		}
	}
	fmt.Fprintf(stdout, "\nReady to try: pull request %s at %s runs in the %s window.\nFiles to send: %s\nWhen you are done: make try-close PR=%[1]s\n", *pr, r.commit[:12], window, files)
	return nil
}

// sampleFiles puts a text file and a picture in the run's files folder,
// to send or drop in a try, and returns the folder. They go with the run
// folder when its window is closed.
func sampleFiles(runDir string) (string, error) {
	dir := filepath.Join(runDir, "files")
	if err := os.Mkdir(dir, 0o700); err != nil {
		return "", err
	}
	pic, err := pictureFile()
	if err != nil {
		return "", err
	}
	for name, data := range map[string][]byte{"picture.png": pic, "notes.txt": []byte("A few notes, to send as a file.\n")} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			return "", err
		}
	}
	return dir, nil
}
