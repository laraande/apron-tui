package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

// Which scenarios a run plays, when none is named: those a pull request,
// or the current checkout, adds or changes against the base branch. So a
// pull request's hand check is one command, with nothing to switch.

var prRE = regexp.MustCompile(`^[1-9][0-9]{0,6}$`)

// git runs git in dir, with no inherited repository variables.
func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = cleanGitEnv(os.Environ())
	out, err := cmd.Output()
	if err != nil {
		msg := err.Error()
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			msg = strings.TrimSpace(string(ee.Stderr))
		}
		return "", fmt.Errorf("git %s: %s", strings.Join(args[:min(2, len(args))], " "), msg)
	}
	return strings.TrimSpace(string(out)), nil
}

// scenarioFiles keeps the .hc files of a NUL-separated list of paths
// (git's -z: names as they are), in the scenarios' folder.
func scenarioFiles(paths string, folder string) []string {
	folder = path.Clean(filepath.ToSlash(folder))
	var out []string
	seen := map[string]bool{}
	for _, p := range strings.Split(paths, "\x00") {
		if strings.HasSuffix(p, ".hc") && strings.HasPrefix(p, folder+"/") && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

// fetchPR fetches pull request n's head and the base branch into refs of
// the runner's own (refs/handcheck/...), touching no branch, and returns
// the two refs.
func fetchPR(checkout, remote, base string, n string) (head, baseRef string, err error) {
	if !prRE.MatchString(n) {
		return "", "", fmt.Errorf("-pr %q: not a pull request number", n)
	}
	if !refRE.MatchString(remote) || !refRE.MatchString(base) || strings.Contains(base, "..") {
		return "", "", fmt.Errorf("-remote %q or -base %q: not a name", remote, base)
	}
	head, baseRef = "refs/handcheck/pr-"+n, "refs/handcheck/base"
	if _, err := git(checkout, "fetch", "--quiet", "--no-tags", "--end-of-options", remote,
		"+refs/pull/"+n+"/head:"+head, "+refs/heads/"+base+":"+baseRef); err != nil {
		return "", "", fmt.Errorf("fetching pull request %s from %s: %w", n, remote, err)
	}
	return head, baseRef, nil
}

// prChangesRunner reports whether a pull request changes the runner
// (tools/handcheck, its tests aside), against the base it is checked
// against.
func prChangesRunner(checkout, head, baseRef string) bool {
	changed, err := git(checkout, "diff", "--name-only", baseRef+"..."+head, "--",
		"tools/handcheck", ":(exclude)tools/handcheck/*_test.go", ":(exclude)tools/handcheck/testdata")
	return err == nil && changed != ""
}

// runnerBehind lists, newest first as "<short id> <subject>", the
// commits on baseRef that change the runner (tools/handcheck, its tests
// aside) and that from (a revision in dir's repository) doesn't have.
// The runner is the checkout make runs in, so on a checkout behind main a
// scenario that uses a step main's runner learned since fails to parse;
// none listed means from has every runner change baseRef has (it may have
// more of its own). Subjects come from the remote: they are made safe to
// print (screenSafe).
func runnerBehind(dir, from, baseRef string) ([]string, error) {
	out, err := git(dir, "-c", "log.showSignature=false", "log", "-z", "--no-color", "--format=%h %s", from+".."+baseRef, "--",
		":(top)tools/handcheck", ":(top,exclude)tools/handcheck/*_test.go", ":(top,exclude)tools/handcheck/testdata")
	if err != nil {
		return nil, err
	}
	var commits []string
	for _, c := range strings.Split(out, "\x00") {
		if c = strings.TrimSpace(screenSafe(c)); c != "" {
			commits = append(commits, c)
		}
	}
	return commits, nil
}

// screenSafe drops what could act on the terminal from a line read from
// the remote: control characters (C0, C1, ESC) and bidi controls.
func screenSafe(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r), r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069,
			r == 0x200E, r == 0x200F, r == 0x061C:
			return -1
		}
		return r
	}, s)
}

// behind is what behindNotice says: the runner's commits it lacks
// (runnerBehind), where it is, the remote branch it is behind, and for a
// pull request's run, its number, whether this runner is the pull
// request's own (RUNNER=pr), and whether the pull request's runner lacks
// some of them too.
type behind struct {
	commits      []string
	runnerDir    string
	remote, base string
	pr           string
	prRunner     bool
	prBehind     bool
	lastFetched  bool // the ref is the local remote-tracking one, not fetched by this run
}

// behindNotice says the runner lacks the runner commits remote/base has,
// before any scenario is parsed, and how to get them: a pull on main, a
// rebase for a branch, or, when the pull request's own runner has them,
// RUNNER=pr. It shows the first five commits and counts the rest.
func behindNotice(n behind) string {
	var b strings.Builder
	noun, verb := "commits", "change"
	if len(n.commits) == 1 {
		noun, verb = "commit", "changes"
	}
	which := "this runner (tools/handcheck in " + n.runnerDir + ")"
	if n.prRunner {
		which = "pull request " + n.pr + "'s runner"
	}
	fmt.Fprintf(&b, "handcheck: %s is behind %s/%s", which, n.remote, n.base)
	if n.lastFetched {
		fmt.Fprintf(&b, " (as last fetched: git fetch %s %s)", n.remote, n.base)
	}
	fmt.Fprintf(&b, ":\n%d %s there %s it:\n", len(n.commits), noun, verb)
	const shown = 5
	for i, c := range n.commits {
		if i == shown {
			fmt.Fprintf(&b, "  ... and %d more\n", len(n.commits)-shown)
			break
		}
		fmt.Fprintf(&b, "  %s\n", c)
	}
	b.WriteString("A scenario that uses a step it doesn't know yet fails to parse.\n")
	rebase := fmt.Sprintf("a rebase onto %s/%s (the planner rebases slice and fix branches)", n.remote, n.base)
	switch {
	case n.prRunner:
		fmt.Fprintf(&b, "The pull request's branch needs them: %s.\n", rebase)
	default:
		fmt.Fprintf(&b, "Update it first: git -C %s pull on main; on a branch, %s.\n", n.runnerDir, rebase)
		if n.pr != "" && !n.prBehind {
			fmt.Fprintf(&b, "Or run the pull request's own runner, which has them: make handcheck PR=%s RUNNER=pr.\n", n.pr)
		} else if n.pr != "" {
			b.WriteString("The pull request's own runner (RUNNER=pr) lacks some of them too: its branch needs them.\n")
		}
	}
	return b.String()
}

// runnerHint explains an unknown command in a pull request's scenario
// when the pull request changes the runner: the scenario needs the
// runner it adds, which this checkout (the runner) doesn't have yet.
// The runner always comes from the checkout make runs in, never from
// the pull request (docs/HANDCHECK.md), so the hint says how to run the
// pull request's own runner, and that such a run can't be published.
func runnerHint(err error, pr, checkout string, changesRunner bool) error {
	if !errors.Is(err, errUnknownCommand) || !changesRunner {
		return err
	}
	return fmt.Errorf(`%w

Pull request %s changes the runner (tools/handcheck), and its scenario
uses a command this checkout's runner doesn't have yet. Run it with the
pull request's own runner (from a worktree of it, removed afterwards):

  cd %s && make handcheck PR=%s RUNNER=pr

Such a run can't be published: its runner is the code under review. Or
run it from here once the pull request is merged`, err, pr, checkout, pr)
}

// prScenarios writes the scenarios folder as pull request head has it
// into dir, and returns the scenarios the pull request adds or changes,
// as paths in dir.
func prScenarios(checkout, head, baseRef, folder, dir string) ([]string, error) {
	changed, err := git(checkout, "diff", "-z", "--name-only", "--diff-filter=AMR", baseRef+"..."+head, "--", folder)
	if err != nil {
		return nil, err
	}
	names := scenarioFiles(changed, folder)
	if len(names) == 0 {
		return nil, nil
	}
	if err := extractFolder(checkout, head, folder, dir); err != nil {
		return nil, err
	}
	var out []string
	for _, n := range names {
		out = append(out, filepath.Join(dir, filepath.FromSlash(n)))
	}
	return out, nil
}

// extractFolder writes the folder as commit head has it into dir, which
// it empties first.
func extractFolder(checkout, head, folder, dir string) error {
	os.RemoveAll(dir)
	cmd := exec.Command("git", "-C", checkout, "archive", "--format=tar", head, "--", folder)
	cmd.Env = cleanGitEnv(os.Environ())
	tarball, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	uerr := untar(tarball, dir)
	// Read what untar left (all of it, when it refused an entry): git
	// blocks on a full pipe, and Wait would wait for it forever.
	_, _ = io.Copy(io.Discard, tarball) // only drains the pipe; untar's error is reported
	if err := cmd.Wait(); err != nil && uerr == nil {
		return fmt.Errorf("git archive %s: %w", head, err)
	}
	return uerr
}

// localScenarios is the scenarios the checkout adds or changes against
// remote/base: committed, uncommitted and new files alike.
func localScenarios(checkout, remote, base, folder string) ([]string, error) {
	if !refRE.MatchString(remote) || !refRE.MatchString(base) || strings.Contains(base, "..") {
		return nil, fmt.Errorf("-remote %q or -base %q: not a name", remote, base)
	}
	mb, err := git(checkout, "merge-base", "HEAD", "refs/remotes/"+remote+"/"+base)
	if err != nil {
		return nil, fmt.Errorf("%w (run git fetch %s %s, or name a scenario)", err, remote, base)
	}
	changed, err := git(checkout, "diff", "-z", "--name-only", "--diff-filter=AMR", mb, "--", folder)
	if err != nil {
		return nil, err
	}
	untracked, err := git(checkout, "ls-files", "-z", "--others", "--exclude-standard", "--", folder)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, n := range scenarioFiles(changed+"\x00"+untracked, folder) {
		out = append(out, filepath.Join(checkout, filepath.FromSlash(n)))
	}
	return out, nil
}

// prConf is the project file for a pull request's scenarios: this
// checkout's (local), whose commands and paths are trusted, with only the
// server commit taken from the pull request's copy (pr), if it has one.
// A pull request's commands are not run from its project file: it could
// point the client at the user's own files.
func prConf(local, pr string) (*conf, error) {
	c, err := readConf(local)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(pr)
	if os.IsNotExist(err) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(string(b), "\n") {
		words, err := tokenize(line)
		if err != nil || len(words) == 0 || words[0] != "server-commit" {
			continue
		}
		if len(words) != 2 || !commitRE.MatchString(words[1]) {
			return nil, fmt.Errorf("%s: server-commit %q: not a commit hash", pr, strings.Join(words[1:], " "))
		}
		c.vals["server-commit"] = []string{words[1]}
	}
	return c, nil
}
