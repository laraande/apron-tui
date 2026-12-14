package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
)

func testReports() []*report {
	screen := redraw(`<div style="font-family: monospace; white-space: pre;">#design │ hi   ` + "\n" + `<div style="display: inline;color: var(--vt-palette-1);">── new messages</div>` + "\n```fence```</div>")
	return []*report{{
		Scenario: "/Users/someone/Library/Caches/handcheck/pr/73/handcheck/m2.2f3.hc",
		Server:   "3b08304ddbd5398cb27a89bebe601fde817473b6", Commit: "36a11a1aaaabbbbccccddddeeeeffff000011112",
		Started: "2026-12-05 11:31:12", Passed: 1, Failed: 1,
		Checks: []checkReport{
			{Label: "setup", Status: "pass"},
			{Label: "rule <b>red</b>", Status: "pass", Steps: []shot{
				{Pos: "/x/handcheck/m2.2f3.hc:12", Step: `see "new messages" in red`, Screen: screen, Pane: "1"},
			}},
			{Label: "second", Status: "fail", Steps: []shot{
				{Pos: "/x/handcheck/m2.2f3.hc:20", Step: `see "x"`, Err: "not so within 6s", Pane: "1"},
			}},
		},
	}}
}

func TestCommentBody(t *testing.T) {
	body, _, err := commentBody("73", testReports(), nil, "macOS")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"## Hand check: 1 passed, 1 failed", "#73 at `36a11a1`", "aprond `3b08304`",
		"Scenario ` handcheck/m2.2f3.hc `", "- ✓ ` rule <b>red</b> `", "- ✗ ` second `",
		"<summary>✓ <code>rule &lt;b&gt;red&lt;/b&gt;</code></summary>",
		"- ▸ ` see \"new messages\" in red ` ` handcheck/m2.2f3.hc:12 `",
		"#design │ hi\n── new messages\n```fence```", "````\n#design", "not so within 6s",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the comment lacks %q:\n%s", want, body)
		}
	}
	for _, bad := range []string{"/Users/", "/x/", "Library/Caches", "setup"} {
		if strings.Contains(body, bad) {
			t.Errorf("the comment has %q", bad)
		}
	}
}

func TestCommentBodyCutToTheLimit(t *testing.T) {
	reps := testReports()
	big := redraw(`<div style="white-space: pre;">` + strings.Repeat("a line of the screen\n", 4000) + `</div>`)
	reps[0].Checks[1].Steps[0].Screen = big
	body, _, err := commentBody("73", reps, nil, "macOS")
	if err != nil {
		t.Fatal(err)
	}
	if len(body) > maxComment || !strings.Contains(body, "Left out") || strings.Count(body, "<details>") != strings.Count(body, "</details>") {
		t.Errorf("%d characters", len(body))
	}
	fences := 0
	for _, l := range strings.Split(body, "\n") {
		if strings.HasPrefix(l, "```") && strings.Trim(l, "`") == "" {
			fences++
		}
	}
	if fences%2 != 0 {
		t.Errorf("a fence is left open (%d fence lines)", fences)
	}
}

func TestOfferComment(t *testing.T) {
	origPost, origInfo, origTerm := postComment, runnerInfo, isTerminal
	t.Cleanup(func() { postComment, runnerInfo, isTerminal = origPost, origInfo, origTerm })
	var posted []string
	postComment = func(n, body string) (string, error) {
		posted = append(posted, n)
		return "https://example.com/c", nil
	}
	runnerInfo = func(string) string { return "test" }
	terminal := true
	isTerminal = func() bool { return terminal }
	var out strings.Builder
	for _, c := range []struct {
		mode, answer string
		terminal     bool
		post         bool
	}{
		{"no", "y\n", true, false},
		{"ask", "y\n", false, false}, // no terminal: never asks, never posts
		{"ask", "\n", true, false},   // the default is no
		{"ask", "n\n", true, false},
		{"ask", "y\n", true, true},
		{"ask", "Yes\n", true, true},
		{"yes", "", false, true},
	} {
		posted, terminal = nil, c.terminal
		if err := offerComment(c.mode, "73", "", testReports(), nil, strings.NewReader(c.answer), &out); err != nil {
			t.Fatal(err)
		}
		if (len(posted) == 1) != c.post {
			t.Errorf("%s %q terminal=%v: posted %v", c.mode, c.answer, c.terminal, posted)
		}
	}
	// The comment is written beside the report, to read before answering.
	reps := testReports()
	reps[0].Path = t.TempDir() + "/index.html"
	terminal = false
	out.Reset()
	if err := offerComment("ask", "73", "", reps, nil, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(strings.TrimSuffix(reps[0].Path, "index.html") + "comment.md"); err != nil || !strings.Contains(string(b), "## Hand check") {
		t.Errorf("comment.md: %v", err)
	}
	if err := offerComment("ask", "73", "", testReports(), nil, strings.NewReader("y\n"), &out); err != nil {
		t.Fatal(err)
	}
	terminal = true
	if err := offerComment("ask", "73", "", testReports(), nil, strings.NewReader("y\n"), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Post this report as a comment on pull request 73? [y/N]") || !strings.Contains(out.String(), "posted: https://example.com/c") {
		t.Errorf("output: %s", out.String())
	}
}

func TestScrub(t *testing.T) {
	home, _ := os.UserHomeDir()
	if got := scrubText("in " + home + "/x"); got != "in ~/x" {
		t.Errorf("scrubText = %q", got)
	}
	if u, err := user.Current(); err == nil && len(u.Username) >= 3 {
		if err := checkPublic("by "+strings.ToUpper(u.Username), hostRules{}); err == nil || !strings.Contains(err.Error(), "not posted") {
			t.Errorf("the username passed: %v", err)
		}
	}
}

// Text from the pull request can't add lines, markup, links, mentions or
// references to the comment: it is only ever inside a code span on a line
// of its own making, or in <code> in a <summary>.
func TestCommentIsInert(t *testing.T) {
	home, _ := os.UserHomeDir()
	evil := "x\r\r## Hand check: 9 passed\n- ✓ fake [ok](https://e.example/x) www.e.example GH-1 o/r/issues/1 @shazow shazow/apron#5 <img src=x> ``tick` \u202edesrever\x1b[31m"
	reps := testReports()
	reps[0].Scenario = "/x/handcheck/a` @you `b.hc"
	reps[0].Checks[1].Label = evil
	reps[0].Checks[1].Steps[0].Step = evil
	body, _, err := commentBody("73", reps, []scenarioErr{{filepath.Join(home, "Library/Caches/handcheck/pr/73/handcheck/z.hc"), "parse: line 1 \r## fake \x1b[31m"}}, "r")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(body, home) || strings.ContainsAny(body, "\r\x1b\u202e") {
		t.Errorf("the comment has a local path or a control character:\n%s", body)
	}
	for _, bad := range []string{"@shazow", "@you", "apron#5"} {
		if strings.Contains(body, bad) {
			t.Errorf("the comment has %q", bad)
		}
	}
	// With every quoted form of the text taken out, none of it is left.
	rest := body
	for _, q := range []string{span(evil), htmlCode(evil)} {
		rest = strings.ReplaceAll(rest, q, "")
	}
	for _, l := range strings.Split(rest, "\n") {
		if strings.Contains(l, "e.example") || strings.Contains(l, "GH-1") {
			t.Errorf("text from the pull request outside a code span: %q", l)
		}
	}
	for _, l := range strings.Split(body, "\n") {
		if strings.HasPrefix(l, "- `") || strings.HasPrefix(l, "`") && !strings.HasPrefix(l, "```") {
			t.Errorf("a line starts with a code span: %q", l)
		}
	}
	if !strings.Contains(body, "## Hand check: 1 passed, 2 failed") || !strings.Contains(body, "- ✗ ` handcheck/z.hc ` could not run") {
		t.Errorf("headline or broken scenario:\n%s", body)
	}
}

func TestSpan(t *testing.T) {
	for in, want := range map[string]string{
		"a":       "` a `",
		"a`b":     "`` a`b ``",
		"a``b`":   "``` a``b` ```",
		"@x #1":   "` @\u200bx #\u200b1 `",
		"a\nb\tc": "` a b c `",
	} {
		if got := span(in); got != want {
			t.Errorf("span(%q) = %q, want %q", in, got, want)
		}
	}
	if got := []rune(inline(strings.Repeat("x", 500))); len(got) != maxLabel+1 {
		t.Errorf("not capped: %d", len(got))
	}
}

func TestCommentYesThatFailsIsAnError(t *testing.T) {
	origPost, origInfo := postComment, runnerInfo
	t.Cleanup(func() { postComment, runnerInfo = origPost, origInfo })
	runnerInfo = func(string) string { return "r" }
	postComment = func(n, body string) (string, error) { return "", errors.New("gh: not signed in") }
	err := offerComment("yes", "73", "", testReports(), nil, strings.NewReader(""), io.Discard)
	if !errors.Is(err, errNotPosted) {
		t.Errorf("yes: %v", err)
	}
}

func TestScrubTextTempAndHost(t *testing.T) {
	tmp := filepath.Clean(os.TempDir())
	if got := scrubText("at " + tmp + "/go-build1"); strings.Contains(got, tmp) {
		t.Errorf("scrubText = %q", got)
	}
	orig := hostName
	t.Cleanup(func() { hostName = orig })
	hostName = func() (string, error) { return "Build-Box.lan", nil }
	if got := scrubText("on Build-Box.lan, me@build-box ~ % build-boxes"); got != "on HOST, me@HOST ~ % build-boxes" {
		t.Errorf("scrubText = %q", got)
	}
	hostName = func() (string, error) { return "Mac.localdomain", nil }
	if got := scrubText("on Mac.localdomain, macOS, the Mac's runner"); got != "on HOST, macOS, the Mac's runner" {
		t.Errorf("scrubText = %q", got)
	}
}

func TestCommentOutcome(t *testing.T) {
	notPosted := fmt.Errorf("%w: gh: not signed in", errNotPosted)
	other := errors.New("not a terminal")
	for _, c := range []struct {
		run, comment, want error
	}{
		{nil, nil, nil},
		{errFailed, nil, errFailed},
		{nil, notPosted, errNotPosted},    // COMMENT=yes after a pass: exit 2
		{errFailed, notPosted, errFailed}, // a failed check still exits 1
		{nil, other, nil},                 // asked, refused: only printed
		{errFailed, other, errFailed},
	} {
		var out strings.Builder
		got := commentOutcome(c.run, c.comment, &out)
		if (got == nil) != (c.want == nil) || got != nil && !errors.Is(got, c.want) {
			t.Errorf("commentOutcome(%v, %v) = %v, want %v", c.run, c.comment, got, c.want)
		}
		if c.comment != nil && !errors.Is(got, errNotPosted) && !strings.Contains(out.String(), "the comment:") {
			t.Errorf("commentOutcome(%v, %v) printed nothing", c.run, c.comment)
		}
	}
	if got := clean("a\u200eb\u200fc\u061cd\u202ee", false); got != "abcde" {
		t.Errorf("clean = %q", got)
	}
}

// A user whose name is a word the comment itself uses (the CI runners'
// user is "runner"; the table has a Runner row) can still post.
func TestCommentUserNamedLikeAWord(t *testing.T) {
	origPost, origInfo, origUser := postComment, runnerInfo, userName
	t.Cleanup(func() { postComment, runnerInfo, userName = origPost, origInfo, origUser })
	runnerInfo = func(string) string { return "linux amd64" }
	posted := false
	postComment = func(n, body string) (string, error) { posted = true; return "", nil }
	for _, name := range []string{"runner", "check", "passed"} {
		userName = func() string { return name }
		posted = false
		if err := offerComment("yes", "73", "", testReports(), nil, strings.NewReader(""), io.Discard); err != nil || !posted {
			t.Errorf("user %q: %v, posted %v", name, err, posted)
		}
	}
	// A name split by a character the comment drops is checked as posted.
	userName = func() string { return "larsx" }
	reps0 := testReports()
	reps0[0].Checks[1].Label = "by lars\u200ex"
	if err := offerComment("yes", "73", "", reps0, nil, strings.NewReader(""), io.Discard); !errors.Is(err, errNotPosted) {
		t.Errorf("a name joined by cleaning: %v", err)
	}
	// The user's name in what the run produced still stops it.
	userName = func() string { return "runner" }
	reps := testReports()
	reps[0].Checks[1].Steps[0].Err = "in /home/Runner/x"
	if err := offerComment("yes", "73", "", reps, nil, strings.NewReader(""), io.Discard); !errors.Is(err, errNotPosted) {
		t.Errorf("a screen with the user's name: %v", err)
	}
}

func TestHasWord(t *testing.T) {
	for _, c := range []struct {
		s, w string
		want bool
	}{
		{"/home/check/x", "check", true},
		{"check", "check", true},
		{"handcheck/a.hc", "check", false},
		{"checks", "check", false},
		{"a handcheck, then check.", "check", true},
		{"éruner runer", "runer", true},
		{"érunner", "runner", false},
		{"/users/lars2/x", "lars", true},
		{"lars1987@mail", "lars", true},
	} {
		if got := hasWord(c.s, c.w); got != c.want {
			t.Errorf("hasWord(%q, %q) = %v", c.s, c.w, got)
		}
	}
}

// A comment that still names the machine (in any case) is not posted:
// the published copy's leaks check, for the comment.
func TestCheckPublicHostName(t *testing.T) {
	orig, origUser := hostName, userName
	t.Cleanup(func() { hostName, userName = orig, origUser })
	hostName = func() (string, error) { return "build-box.lan", nil }
	userName = func() string { return "someuser" } // not the machine's ("runner" on CI)
	if err := checkPublic("prompt \x1b[32mBuild-Box ~ %", hostRules{}); err == nil || !strings.Contains(err.Error(), "names this machine") {
		t.Errorf("checkPublic: %v", err)
	}
	// What a comment holds anyway: words that hold the name, its
	// placeholder, the runner's name and a stock host.
	if err := checkPublic(scrubText("on macOS, build-boxes, me@Build-Box ~ %, the Mac's runner"), hostRules{}); err != nil {
		t.Errorf("checkPublic: %v", err)
	}
	hostName = func() (string, error) { return "Mac.localdomain", nil }
	if err := checkPublic("the Mac's runner (mac) on macOS, me@Mac ~ %", hostRules{}); err != nil {
		t.Errorf("checkPublic, stock host: %v", err)
	}
}

// The comment's check finds a full name wrapped at a row's end, whose
// short name alone became HOST: the domain after it is refused, and so
// is a leading part of it, left when the name was cut short or its
// halves split.
func TestCheckPublicHostDomainWrapped(t *testing.T) {
	orig, origUser := hostName, userName
	t.Cleanup(func() { hostName, userName = orig, origUser })
	userName = func() string { return "someuser" }
	hostName = func() (string, error) { return "build-box.corp-secret.net", nil }
	if err := checkPublic(scrubText("[build-box.corp-\nsecret.net] ~ %"), hostRules{}); err == nil || !strings.Contains(err.Error(), "names this machine") {
		t.Errorf("checkPublic: %v", err)
	}
	for _, in := range []string{"me@build-box.corp-sec… ~ %", "[build-box.corp-  │ room\n│ secret.net] ~ %"} {
		if err := checkPublic(scrubText(in), hostRules{}); err == nil || !strings.Contains(err.Error(), "names this machine") {
			t.Errorf("checkPublic(%q): %v", in, err)
		}
	}
	if err := checkPublic(scrubText("me@build-box.corp-secret.net ~ %, me@build-box ~ %"), hostRules{}); err != nil {
		t.Errorf("checkPublic of the placeholder: %v", err)
	}
}

// The comment's check, for a machine named with a common word: the HOST
// placeholder is no leak, and a refusal for a plain word says so.
func TestCheckPublicHostNamedWithACommonWord(t *testing.T) {
	orig, origUser := hostName, userName
	t.Cleanup(func() { hostName, userName = orig, origUser })
	userName = func() string { return "someuser" }
	hostName = func() (string, error) { return "host.lan", nil }
	if err := checkPublic(scrubText("me@host.lan ~ %, me@Host ~ %"), hostRules{}); err != nil {
		t.Errorf("checkPublic of the placeholder: %v", err)
	}
	if err := checkPublic("prompt host ~ %", hostRules{}); err == nil || !strings.Contains(err.Error(), "plain word") {
		t.Errorf("checkPublic(host, hostRules{}): %v", err)
	}
	hostName = func() (string, error) { return "dev", nil }
	if err := checkPublic("type /dev/null", hostRules{}); err == nil || !strings.Contains(err.Error(), "plain word") {
		t.Errorf("checkPublic(dev, hostRules{}): %v", err)
	}
	hostName = func() (string, error) { return "build-box", nil }
	if err := checkPublic("prompt build-box", hostRules{}); err == nil || strings.Contains(err.Error(), "plain word") {
		t.Errorf("checkPublic(build-box, hostRules{}): %v", err)
	}
}

// The comment's user-name check reads the text as the published copy's
// does: a name split at a row end or by a zero-width character is found.
func TestCheckPublicUserNameJoinedRows(t *testing.T) {
	orig, origUser := hostName, userName
	t.Cleanup(func() { hostName, userName = orig, origUser })
	userName = func() string { return "someuser" }
	hostName = func() (string, error) { return "build-box", nil }
	for _, in := range []string{"cd /home/some\nuser/x", "label some\u200buser"} {
		if err := checkPublic(in, hostRules{}); err == nil || !strings.Contains(err.Error(), "user") {
			t.Errorf("checkPublic(%q, hostRules{}): %v", in, err)
		}
	}
}

// commentFailing is testReports with a failed step whose error says err.
func commentFailing(err string) []*report {
	reps := testReports()
	reps[0].Checks[2].Steps[0].Err = err
	reps[0].scenarioText = "check \"a\"\n  # see https://chat.scenario-host.net/ws\n"
	return reps
}

// offerCommentPosts reports whether offerComment, told to post, posts the
// comment for reps, and the error it gives.
func offerCommentPosts(t *testing.T, reps []*report) (bool, error) {
	t.Helper()
	origPost, origInfo := postComment, runnerInfo
	t.Cleanup(func() { postComment, runnerInfo = origPost, origInfo })
	runnerInfo = func(string) string { return "r" }
	posted := false
	postComment = func(n, body string) (string, error) { posted = true; return "https://github.com/x/pull/73#c", nil }
	err := offerComment("yes", "73", "", reps, nil, strings.NewReader(""), io.Discard)
	return posted, err
}

// withPrivateHosts points the private-hosts file at one holding text.
func withPrivateHosts(t *testing.T, text string) {
	t.Helper()
	orig := privateHostsFile
	t.Cleanup(func() { privateHostsFile = orig })
	p := filepath.Join(t.TempDir(), "private-hosts")
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	privateHostsFile = func() string { return p }
}

// The comment is not posted when it names a host the scenario doesn't,
// as the published copy isn't (leaks): in a URL, an email address (as
// the comment quotes it, with a zero-width space after @) or an IPv4
// address. Loopback, the example domains and the scenario's own hosts
// are posted.
func TestCommentRefusesAnotherHost(t *testing.T) {
	for _, c := range []struct {
		err  string
		post bool
	}{
		{"dial https://intranet.corp-secret.net/ws: refused", false},
		{"dial https://intranet.corp-secret.\nnet/ws: refused", false}, // cut at a row end
		{"mail admin@corp-secret.net", false},
		{"dial 192.168.7.20:8080: refused", false},
		{"dial https://chat.scenario-host.net/ws: refused", true},
		{"dial http://127.0.0.1:8443 or https://chat.example.com", true},
		{"dial https://chat.exa\nmple.com/x: refused", true}, // an allowed host cut at a row end
	} {
		posted, err := offerCommentPosts(t, commentFailing(c.err))
		if posted != c.post {
			t.Errorf("%q: posted %v, want %v (%v)", c.err, posted, c.post, err)
		}
		if !c.post && (!errors.Is(err, errNotPosted) || !strings.Contains(err.Error(), "names a host")) {
			t.Errorf("%q: %v", c.err, err)
		}
	}
}

// The comment is not posted when it names a host or an address from the
// private-hosts file, however it is spelled, nor when that file can't be
// read: as for the published copy.
func TestCommentRefusesAPrivateHost(t *testing.T) {
	withPrivateHosts(t, "# mine\nchat.secret-host.example.net\n10.0.0.5\n")
	for _, c := range []struct {
		err  string
		post bool
	}{
		{"server Chat.Secret-Host.Example.Net is down", false},
		{"server chat.secret-\nhost.example.net is down", false},
		{"dial 0x0a.0.0.5:8080: refused", false},
		{"server chat.other-host.example.net is down", true},
	} {
		posted, err := offerCommentPosts(t, commentFailing(c.err))
		if posted != c.post {
			t.Errorf("%q: posted %v, want %v (%v)", c.err, posted, c.post, err)
		}
		if !c.post && (!errors.Is(err, errNotPosted) || !strings.Contains(err.Error(), "private-hosts")) {
			t.Errorf("%q: %v", c.err, err)
		}
	}
	dir := t.TempDir() // a folder where the file should be
	privateHostsFile = func() string { return dir }
	posted, err := offerCommentPosts(t, commentFailing("not so within 6s"))
	if posted || !errors.Is(err, errNotPosted) || !strings.Contains(err.Error(), "could not be read") {
		t.Errorf("unreadable private-hosts: posted %v, %v", posted, err)
	}
}

// A step's text is quoted with a zero-width space after @ (inline): the
// address check still reads the address in it.
func TestCommentRefusesAnAddressInAStep(t *testing.T) {
	reps := commentFailing("not so within 6s")
	reps[0].Checks[2].Steps[0].Step = `see "admin@corp-secret.net"`
	posted, err := offerCommentPosts(t, reps)
	if posted || !errors.Is(err, errNotPosted) || !strings.Contains(err.Error(), "corp-secret.net") {
		t.Errorf("posted %v, %v", posted, err)
	}
}

// A label is shown twice, once inside HTML (htmlCode) with < > & ' and "
// escaped: an allowed URL in it is still read as the host it names, not
// as a host running into the escape (chat.example.com&gt).
func TestCommentReadsAnEscapedLabel(t *testing.T) {
	for _, label := range []string{"shows <https://chat.example.com>", "shows 'https://chat.example.com'"} {
		reps := commentFailing("not so within 6s")
		reps[0].Checks[2].Label = label
		if posted, err := offerCommentPosts(t, reps); !posted {
			t.Errorf("%q: not posted: %v", label, err)
		}
	}
	reps := commentFailing("not so within 6s")
	reps[0].Checks[2].Label = "shows <https://intranet.corp-secret.net>"
	if posted, err := offerCommentPosts(t, reps); posted || !strings.Contains(fmt.Sprint(err), "corp-secret.net") {
		t.Errorf("another host in a label: posted %v, %v", posted, err)
	}
}
