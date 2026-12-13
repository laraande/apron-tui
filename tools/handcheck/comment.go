package main

import (
	"bufio"
	"errors"
	"fmt"
	"html"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A pull request's run can leave its report on the pull request, as a
// comment: the results, and the screens each check was judged on, as text.
// It is public, so it holds no paths and no server log.

// maxComment keeps a comment under GitHub's limit (65536 characters).
const maxComment = 60000

// isTerminal reports whether stdin is a terminal, to ask at: a character
// device other than the null device. Tests replace it.
var isTerminal = func() bool {
	fi, err := os.Stdin.Stat()
	if err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	null, err := os.Stat(os.DevNull)
	return err == nil && !os.SameFile(fi, null)
}

// postComment posts body as a comment on pull request n. Tests replace it.
var postComment = func(n, body string) (string, error) {
	cmd := exec.Command("gh", "pr", "comment", n, "--body-file", "-")
	cmd.Stdin = strings.NewReader(body)
	cmd.Env = cleanGitEnv(os.Environ())
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("gh pr comment: %w: %s", err, strings.TrimSpace(string(out)))
	}
	// gh prints the comment's URL (and, in some versions, hints).
	for _, l := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(l, "https://") {
			return strings.TrimSpace(l), nil
		}
	}
	return "", nil
}

// runnerInfo describes what ran the check, for the comment. Tests replace it.
var runnerInfo = func(checkout string) string {
	parts := []string{runtime.GOOS + " " + runtime.GOARCH, "Go " + strings.TrimPrefix(runtime.Version(), "go")}
	if out, err := git(checkout, "rev-parse", "--short=7", "HEAD"); err == nil {
		tool := "`tools/handcheck` at `" + out + "`"
		if st, err := git(checkout, "status", "--porcelain", "--", "tools/handcheck", "handcheck"); err == nil && st != "" {
			tool += " (with local changes)"
		}
		parts = append([]string{tool}, parts...)
	}
	if out, err := exec.Command("rex", "version").Output(); err == nil {
		if l := strings.SplitN(strings.TrimSpace(string(out)), "\n", 2)[0]; l != "" {
			parts = append(parts, span(strings.ReplaceAll(scrubText(l), "|", "/")))
		}
	}
	return strings.Join(parts, ", ")
}

// scenarioErr is a scenario that could not run, for the comment.
type scenarioErr struct{ name, err string }

// errNotPosted: COMMENT=yes, and the comment was not posted.
var errNotPosted = errors.New("the comment was not posted")

// commentOutcome is a run's result after its comment: a failed check
// stays a failed check (exit 1); a run that passed but whose comment was
// not posted under COMMENT=yes is an error; any other trouble with the
// comment is only printed.
func commentOutcome(runErr, commentErr error, out io.Writer) error {
	if commentErr == nil {
		return runErr
	}
	if runErr == nil && errors.Is(commentErr, errNotPosted) {
		return commentErr
	}
	fmt.Fprintln(out, "handcheck: the comment:", commentErr)
	return runErr
}

// offerComment asks (or is told) whether to post the run's report on
// pull request n, and posts it. With mode yes, a comment that is not
// posted is an error.
func offerComment(mode, n, site string, reps []*report, broken []scenarioErr, stdin io.Reader, out io.Writer) error {
	if mode == "no" {
		return nil
	}
	checkout, _ := os.Getwd()
	body, runText, err := commentBody(n, reps, broken, runnerInfo(checkout))
	if err != nil {
		return err
	}
	// The comment beside the first report, to read before answering (as
	// it is, if it is refused below: the file stays on this machine).
	if len(reps) > 0 && reps[0].Path != "" {
		cp := filepath.Join(filepath.Dir(reps[0].Path), "comment.md")
		if err := os.WriteFile(cp, []byte(body), 0o600); err == nil {
			fmt.Fprintln(out, "comment: file://"+cp)
		}
	}
	if err := checkPublic(runText, newHostRules(reps)); err != nil {
		if mode == "yes" {
			return fmt.Errorf("%w: %w", errNotPosted, err)
		}
		return err
	}
	if mode == "ask" {
		if !isTerminal() {
			return nil
		}
		fmt.Fprintf(out, "\nPost this report as a comment on pull request %s? [y/N] ", n)
		line, _ := bufio.NewReader(stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			return nil
		}
	}
	url, edited, err := postRun(n, body, reportEntry(reps, broken), site)
	if err != nil {
		if mode == "yes" {
			return fmt.Errorf("%w: %w", errNotPosted, err)
		}
		return err
	}
	fmt.Fprintln(out, posted(url, edited))
	return nil
}

// commentBody is the comment for a run: a table of what was tested, each
// check's result, and each check's steps with the screens they were
// judged on, folded. Everything from the pull request (labels, steps,
// screens, errors) is made inert; local paths are replaced. Folded
// blocks that would pass GitHub's limit are left out whole, and named.
func commentBody(n string, reps []*report, broken []scenarioErr, runner string) (body, runText string, err error) {
	// runText is all the run supplied (labels, steps, names, screens,
	// errors, the runner line) as it is posted, for checkPublic: the
	// comment's own words ("Runner", "passed") never count as the user's
	// name, and the quoting adds only characters that aren't letters.
	// Text shown inside HTML (htmlCode) is recorded before it is escaped,
	// so that the address check never reads a host running into an
	// escape (chat.example.com&gt).
	var rt strings.Builder
	rec := func(s string) string { rt.WriteString(s); rt.WriteByte('\n'); return s }
	if len(reps) == 0 && len(broken) == 0 {
		return "", "", errors.New("no report")
	}
	passed, failed, notRun := 0, len(broken), 0
	for _, r := range reps {
		passed, failed, notRun = passed+r.Passed, failed+r.Failed, notRun+r.NotRun
	}
	var b strings.Builder
	fmt.Fprintf(&b, "## Hand check: %d passed, %d failed", passed, failed)
	if notRun > 0 {
		fmt.Fprintf(&b, ", %d not run", notRun)
	}
	b.WriteString("\n\n| | |\n|---|---|\n")
	var first *report
	if len(reps) > 0 {
		first = reps[0]
	}
	if first != nil && first.Commit != "" {
		fmt.Fprintf(&b, "| Tested | #%s at `%s`, the client built from that commit |\n", n, short(first.Commit))
	}
	if first != nil {
		fmt.Fprintf(&b, "| Server | aprond `%s`, empty, on 127.0.0.1 |\n", short(first.Server))
	}
	fmt.Fprintf(&b, "| Runner | %s |\n", rec(runner)) // runnerInfo scrubs and quotes what it reads
	if first != nil {
		fmt.Fprintf(&b, "| When | %s |\n", first.Started)
	}
	b.WriteString("\n")
	// The list of checks has a budget too: labels are capped, and past
	// half the limit the rest are counted, not listed.
	listed, unlisted := func() bool { return b.Len() < maxComment/2 }, 0
	var blocks []string // folded, one per check
	var blockNames []string
	for _, r := range reps {
		if listed() {
			fmt.Fprintf(&b, "Scenario %s\n\n", rec(span(scenarioName(r.Scenario))))
		}
		for _, c := range r.Checks {
			if c.Label == "setup" && c.Status == "pass" {
				continue
			}
			if listed() {
				fmt.Fprintf(&b, "- %s %s\n", mark(c.Status), rec(span(c.Label)))
			} else {
				unlisted++
			}
			var d strings.Builder
			fmt.Fprintf(&d, "<details><summary>%s %s</summary>\n\n", mark(c.Status), htmlCode(rec(c.Label)))
			for _, st := range c.Steps {
				// A marker first: a line that starts with a code span of three
				// backticks could open a code block.
				fmt.Fprintf(&d, "- ▸ %s %s\n", rec(span(st.Step)), rec(span(scenarioName(st.Pos))))
				if st.Err != "" {
					fmt.Fprintf(&d, "\n%s\n\n", rec(fence(scrubText(st.Err))))
				}
				if st.Screen != "" {
					fmt.Fprintf(&d, "\n%s\n\n", rec(fence(scrubText(screenText(string(st.Screen))))))
				}
			}
			d.WriteString("\n</details>\n")
			blocks = append(blocks, d.String())
			blockNames = append(blockNames, rec(span(c.Label)))
		}
		b.WriteString("\n")
	}
	for _, e := range broken {
		name := scenarioName(e.name)
		if listed() {
			fmt.Fprintf(&b, "- ✗ %s could not run\n", rec(span(name)))
		} else {
			unlisted++
		}
		blocks = append(blocks, fmt.Sprintf("<details><summary>✗ %s could not run</summary>\n\n%s\n\n</details>\n", htmlCode(rec(name)), rec(fence(scrubText(e.err)))))
		blockNames = append(blockNames, rec(span(name)))
	}
	if unlisted > 0 {
		fmt.Fprintf(&b, "- and %d more\n", unlisted)
	}
	b.WriteString("\nColors (such as a red rule) are checked on rex's styled capture; the screens below are text.\n\n")
	var left []string
	for i, blk := range blocks {
		if b.Len()+len(blk)+2000 > maxComment {
			left = append(left, blockNames[i])
			continue
		}
		b.WriteString(blk)
	}
	if len(left) > 0 {
		b.WriteString("\nLeft out, to stay within GitHub's limit (the full report is on the machine that ran it): ")
		n := 0
		for _, l := range left {
			if b.Len()+len(l)+100 > maxComment {
				break
			}
			if n > 0 {
				b.WriteString(", ")
			}
			b.WriteString(l)
			n++
		}
		if n < len(left) {
			fmt.Fprintf(&b, " and %d more", len(left)-n)
		}
		b.WriteString(".\n")
	}
	return b.String(), rt.String(), nil
}

// maxLabel caps a piece of text from the pull request shown inline.
const maxLabel = 200

// clean drops control characters and bidi controls (U+202A–U+202E,
// U+2066–U+2069, and the marks U+200E, U+200F, U+061C) from text from the pull request. With lines, \r\n and
// \r become \n and tabs stay; without, line breaks and tabs become spaces.
func clean(s string, lines bool) string {
	if lines {
		s = strings.ReplaceAll(s, "\r\n", "\n")
	}
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\r' || r == '\n':
			if lines {
				return '\n'
			}
			return ' '
		case r == '\t':
			if lines {
				return r
			}
			return ' '
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == 0x2028 || r == 0x2029,
			r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069,
			r == 0x200e || r == 0x200f || r == 0x061c:
			return -1
		}
		return r
	}, s)
}

// inline is text from the pull request for one line: cleaned, capped, and
// with a zero-width space after @ and # (a backstop against mentions and
// references: GitHub decodes entities before it looks for those).
func inline(s string) string {
	s = clean(s, false)
	if r := []rune(s); len(r) > maxLabel {
		s = string(r[:maxLabel]) + "…"
	}
	s = strings.ReplaceAll(s, "@", "@\u200b")
	return strings.ReplaceAll(s, "#", "#\u200b")
}

// span quotes text from the pull request as a markdown code span, where
// GitHub makes no links, autolinks, references or markup.
func span(s string) string {
	s = inline(s)
	longest, run := 0, 0
	for _, r := range s {
		if r == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	f := strings.Repeat("`", longest+1)
	return f + " " + s + " " + f
}

// htmlCode quotes text from the pull request inside an HTML block (such as
// <summary>), where markdown is not read: escaped, in <code>.
func htmlCode(s string) string {
	return "<code>" + html.EscapeString(inline(s)) + "</code>"
}

func mark(status string) string {
	switch status {
	case "pass":
		return "✓"
	case "fail":
		return "✗"
	}
	return "–"
}

func short(commit string) string {
	if len(commit) > 7 {
		return commit[:7]
	}
	return commit
}

// scenarioName is a scenario path (or "path:line") shortened to its
// folder and name: never a local path.
func scenarioName(p string) string {
	dir, name := filepath.Split(p)
	return filepath.Base(filepath.Clean(dir)) + "/" + name
}

// screenText is the text of a re-drawn screen.
func screenText(h string) string {
	var b strings.Builder
	for _, r := range parseRuns(h) {
		b.WriteString(r.text)
	}
	lines := strings.Split(strings.TrimRight(b.String(), "\n"), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return strings.Join(lines, "\n")
}

// fence puts text in a code block whose fence no line of it can close.
// The text is cleaned first (see clean).
func fence(text string) string {
	text = clean(text, true)
	f := "```"
	for strings.Contains(text, f) {
		f += "`"
	}
	return f + "\n" + text + "\n" + f
}

// localNames are the paths a public comment must not show, with what
// replaces each: the home directory, the temporary directory.
func localNames() [][2]string {
	var l [][2]string
	if home, err := os.UserHomeDir(); err == nil && len(home) > 1 {
		l = append(l, [2]string{home, "~"})
	}
	if tmp := filepath.Clean(os.TempDir()); len(tmp) > 1 {
		l = append(l, [2]string{"/private" + tmp, "$TMPDIR"}, [2]string{tmp, "$TMPDIR"})
	}
	return l
}

// scrubText replaces local paths and this machine's names (hostNames) in
// text (before it is cut or escaped).
func scrubText(s string) string {
	for _, r := range localNames() {
		s = strings.ReplaceAll(s, r[0], r[1])
	}
	for _, h := range hostNames() {
		s = replaceHostFold(s, h, "HOST")
	}
	return s
}

// hostName is this machine's name. Tests replace it, so that none
// depends on the machine it runs on.
var hostName = os.Hostname

// userName is the local user's name. Tests replace it.
var userName = func() string {
	if u, err := user.Current(); err == nil {
		return u.Username
	}
	return ""
}

// hasWord reports whether w occurs in s with no letter on either side: a
// home path (/home/w/) or w followed by digits (w2) counts, a longer word
// (handcheck) doesn't.
func hasWord(s, w string) bool {
	word := unicode.IsLetter
	for i := 0; ; {
		j := strings.Index(s[i:], w)
		if j < 0 {
			return false
		}
		start, end := i+j, i+j+len(w)
		before, _ := utf8.DecodeLastRuneInString(s[:start])
		after, _ := utf8.DecodeRuneInString(s[end:])
		if (start == 0 || !word(before)) && (end == len(s) || !word(after)) {
			return true
		}
		i = start + 1
	}
}

// checkPublic refuses a comment whose text from the run still names the
// user (as a word, in any case), this machine (as a whole name, in any
// case, but not in the HOST placeholder: hostLeak), or a host the address
// check refuses (hosts: one not in the scenarios, or from the
// private-hosts file), and one when the private-hosts file can't be read.
// As leaks does for the published copy, it reads the text as forms does:
// without zero-width characters, and also with rows joined, which joins
// each item of the comment to the next too.
func checkPublic(runText string, hosts hostRules) error {
	if u := userName(); len(u) >= 3 {
		for _, f := range forms(runText) {
			if hasWord(f, strings.ToLower(u)) {
				return fmt.Errorf("the comment still names the user %q; not posted (comment.md, on this machine, shows where)", u)
			}
		}
	}
	if h := hostLeak(runText, hostNames()); h != "" {
		return fmt.Errorf("the comment still names this machine (%q)%s; not posted (comment.md, on this machine, shows where)", h, plainWordHint(h))
	}
	if hosts.privateErr != nil {
		return fmt.Errorf("%s could not be read, so the hosts in it can't be checked; not posted: %w", privateHostsFile(), hosts.privateErr)
	}
	if p := hosts.problems("the comment", runText); len(p) > 0 {
		return fmt.Errorf("%s; not posted (comment.md, on this machine, shows where)", strings.Join(p, "; "))
	}
	return nil
}
