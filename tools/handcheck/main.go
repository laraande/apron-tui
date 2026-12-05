// Command handcheck plays a hand-check scenario: it builds the client and
// a pinned server, starts the server with nothing in it, sets up accounts,
// rooms and messages, runs the client in panes of a rex window, and checks
// what each pane shows. It prints PASS or FAIL for each check, and on a
// failure the screen it saw.
//
//	handcheck [-client DIR] [-step] [-timeout 5s] [-size 100x30] [-window handcheck] <scenario.hc>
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
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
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
	client := fs.String("client", ".", "the checkout to build the client from")
	stepMode := fs.Bool("step", false, "stop before each step until Enter is pressed")
	timeout := fs.Duration("timeout", 5*time.Second, "how long a check waits for the screen")
	size := fs.String("size", "100x30", "the client panes' size, COLUMNSxROWS")
	window := fs.String("window", "handcheck", "the label of the rex window to use")
	session := fs.String("session", os.Getenv("REX_SESSION"), "the rex session (default $REX_SESSION)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: handcheck [flags] <scenario.hc>")
	}
	var cols, rows int
	if _, err := fmt.Sscanf(*size, "%dx%d", &cols, &rows); err != nil || cols < 20 || rows < 5 {
		return fmt.Errorf("-size %q: want COLUMNSxROWS, such as 100x30", *size)
	}
	if *session == "" {
		return fmt.Errorf("no rex session: run it in rex, or pass -session")
	}
	script := fs.Arg(0)
	steps, err := parseFile(script)
	if err != nil {
		return err
	}
	cpath, err := findConf(script)
	if err != nil {
		return err
	}
	c, err := readConf(cpath)
	if err != nil {
		return err
	}
	checkout, err := filepath.Abs(*client)
	if err != nil {
		return err
	}
	r := &runner{
		c: c, rex: &rexDriver{r: rexCLI{}, session: *session, window: *window},
		out: stdout, in: bufio.NewReader(stdin), stepMode: *stepMode,
		timeout: *timeout, cols: cols, rows: rows,
		panes: map[string]string{}, actors: map[string]*actor{},
		rooms: map[string]string{}, members: map[string]map[string]bool{},
	}
	defer r.closeActors()
	if err := r.prepare(checkout, steps); err != nil {
		return err
	}
	results := r.play(steps)
	return summary(stdout, results, *window)
}

func summary(w io.Writer, results []result, window string) error {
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
	fmt.Fprintf(w, "\nThe %s window keeps the panes as they ended; the server is still running there until the next run.\n", window)
	if fail > 0 {
		return errFailed
	}
	return nil
}
