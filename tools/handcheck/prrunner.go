package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
)

// withPRRunner is `handcheck with-pr-runner <n> <flags and scenarios>`
// (make handcheck PR=<n> RUNNER=pr): it runs pull request n's own runner
// instead of this checkout's, for a pull request that adds a scenario
// command and uses it. The runner runs from a worktree of the pull
// request beside this checkout, which is removed when it ends, however it
// ends. Such a run can't be published: its runner is the code under
// review (the pull request's runner refuses it, not being on main).
func withPRRunner(args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 {
		return errors.New("with-pr-runner: give the pull request's number (make handcheck PR=<n> RUNNER=pr)")
	}
	n, rest := args[0], args[1:]
	remote, base := flagValue(rest, "remote", "origin"), flagValue(rest, "base", "main")
	checkout, err := os.Getwd()
	if err != nil {
		return err
	}
	head, _, err := fetchPR(checkout, remote, base, n)
	if err != nil {
		return err
	}
	wt := prWorktree(checkout, n)
	if _, err := os.Lstat(wt); err == nil {
		return fmt.Errorf("%s is in the way (left by an earlier run?): remove it with\n  git -C %s worktree remove --force %s", wt, checkout, wt)
	}
	// Signals are caught before the worktree exists and until it is gone.
	// Ctrl-C, and closing the pane (SIGHUP), reach the pull request's
	// runner too (the same process group): it stops, and then the
	// worktree is removed. A SIGTERM to this process alone waits for the
	// runner to end. Caught, not ignored, so the runner started below
	// still stops on them.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sig) // after the removal below (defers run last first)
	if _, err := git(checkout, "worktree", "add", "--quiet", "--detach", wt, head); err != nil {
		return err
	}
	defer func() {
		if _, err := git(checkout, "worktree", "remove", "--force", wt); err != nil {
			fmt.Fprintf(stdout, "handcheck: the worktree %s was not removed: %v\n", wt, err)
			return
		}
		fmt.Fprintf(stdout, "removed the worktree %s\n", wt)
	}()
	// The worktree is detached, so the runner there can't name the
	// window by a branch: it gets the one this checkout names, which
	// make handcheck-close here closes.
	if flagValue(rest, "window", "") == "" {
		rest = append([]string{"-window", windowLabel(checkoutBranch(checkout), n)}, rest...)
	}
	fmt.Fprintf(stdout, "running pull request %s's own runner, from %s (removed afterwards); such a run can't be published\n", n, wt)
	return runChild(wt, rest, stdin, stdout)
}

// prWorktree is where the pull request's runner is checked out: beside
// the checkout, so handcheck.conf's ../apron-server-go is found there too.
func prWorktree(checkout, n string) string {
	return filepath.Join(filepath.Dir(checkout), filepath.Base(checkout)+"-pr"+n)
}

// flagValue finds -name v or -name=v (or with --) in args, else def.
func flagValue(args []string, name, def string) string {
	for i, a := range args {
		if !strings.HasPrefix(a, "-") {
			continue // a scenario, or a flag's value
		}
		a = strings.TrimPrefix(strings.TrimPrefix(a, "-"), "-")
		if a == name && i+1 < len(args) {
			return args[i+1]
		}
		if v, ok := strings.CutPrefix(a, name+"="); ok {
			return v
		}
	}
	return def
}

// runChild builds the runner in dir and runs it with args. Tests
// replace it. Built, not `go run`: go run exits 1 for any failure, and
// the runner's own status tells a failed check (1) from an error (2).
var runChild = func(dir string, args []string, stdin io.Reader, stdout io.Writer) error {
	tmp, err := os.MkdirTemp("", "handcheck-runner-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	bin := filepath.Join(tmp, "handcheck")
	build := exec.Command("go", "build", "-trimpath", "-o", bin, "./tools/handcheck")
	build.Dir, build.Stdout, build.Stderr = dir, stdout, os.Stderr
	if err := build.Run(); err != nil {
		return fmt.Errorf("building the pull request's runner: %w", err)
	}
	cmd := exec.Command(bin, args...)
	cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = dir, stdin, stdout, os.Stderr
	return childErr(cmd.Run())
}

// childErr maps the runner's exit to this one's: a failed check stays a
// failed check (status 1); anything else is an error.
func childErr(err error) error {
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == 1 {
		return errFailed
	}
	if err != nil {
		return fmt.Errorf("the pull request's runner: %w", err)
	}
	return nil
}
