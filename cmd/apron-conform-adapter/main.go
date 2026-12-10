// Command apron-conform-adapter drives apron-tui for the sign-in
// conformance driver, protocol/tests/conformance/conform_client.py
// (docs/DESIGN.md §11). It is a test tool, and is not shipped.
//
// The adapter runs the apron-tui binary as a user would, with config and
// state directories of its own: connect runs tail with the stored account,
// sign_in runs login, and the link that login prints is the driver's
// open_url. A redirect goes to login as a browser would hand it over, to
// its loopback listener, or with --paste pasted on its stdin. See
// adapter.go for the mapping of each command.
//
// Run from the repository root:
//
//	uv run protocol/tests/conformance/conform_client.py \
//	  --adapter "go run ./cmd/apron-conform-adapter"
package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/sanitize"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

const usage = `usage: apron-conform-adapter [flags]

Speaks the JSON lines of conform_client.py on stdin and stdout, and drives
apron-tui to carry out each command. Logs go to stderr.

flags:
`

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	e := out.New(stderr) // stdout is the driver's alone
	fs := flag.NewFlagSet("apron-conform-adapter", flag.ContinueOnError)
	fs.SetOutput(e.Writer())
	fs.Usage = func() {
		_, _ = io.WriteString(e.Writer(), usage) // usage text: nothing to do if it fails
		fs.PrintDefaults()
	}
	bin := fs.String("bin", "", "the apron-tui binary to drive (default: build ./cmd/apron-tui into a temporary directory)")
	paste := fs.Bool("paste", false, "paste each redirect on login's stdin, as a user does, instead of loading it in login's loopback listener")
	rpID := fs.String("rp-id", "localhost", "the RP ID to declare in ready, which enables webauthn.A1.rp-id; \"\" declares none")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fs.Usage()
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	root, err := os.MkdirTemp("", "apron-conform-")
	if err != nil {
		e.Printf("apron-conform-adapter: %s", sanitize.Line(err.Error()))
		return 1
	}
	defer os.RemoveAll(root)

	if *bin == "" {
		// stdout is the driver's: go build writes only to stderr.
		*bin = filepath.Join(root, "apron-tui")
		cmd := exec.CommandContext(ctx, "go", "build", "-o", *bin, "github.com/laraande/apron-tui/cmd/apron-tui")
		cmd.Stdout, cmd.Stderr = e.Writer(), e.Writer()
		if err := cmd.Run(); err != nil {
			e.Printf("apron-conform-adapter: building apron-tui: %s", sanitize.Line(err.Error()))
			return 1
		}
	}

	a, err := newAdapter(config{bin: *bin, root: root, paste: *paste, rpID: *rpID, out: stdout, log: stderr})
	if err != nil {
		e.Printf("apron-conform-adapter: %s", sanitize.Line(err.Error()))
		return 1
	}
	return a.serve(ctx, stdin)
}
