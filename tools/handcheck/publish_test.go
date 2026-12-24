package main

import (
	"encoding/json"
	"errors"
	"html"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// pubGit runs git in dir for a test.
func pubGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@x.test", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = cleanGitEnv(os.Environ())
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// pubFixture is a runner checkout on main with a GitHub origin, a server
// repository with its commit on origin/main, the GitHub and go stubs, and
// a report of a passing run whose screens, frames and log hold a sign-in
// code, a token and the home directory.
type pubFixture struct {
	o    pubOptions
	rep  *report
	home string
}

func newPubFixture(t *testing.T) *pubFixture {
	t.Helper()
	checkout := t.TempDir()
	for _, f := range []string{"tools/handcheck/main.go", "handcheck/handcheck.conf", "Makefile", "go.mod", "go.sum"} {
		write(t, checkout, f, "x\n")
	}
	pubGit(t, checkout, "init", "-q", "-b", "main")
	pubGit(t, checkout, "add", ".")
	pubGit(t, checkout, "commit", "-q", "-m", "base")
	pubGit(t, checkout, "remote", "add", "origin", "git@github.com:Owner/repo.git")
	// The publish step commits on gh-pages as the developer: CI has no
	// identity of its own.
	pubGit(t, checkout, "config", "user.name", "t")
	pubGit(t, checkout, "config", "user.email", "t@x.test")
	pubGit(t, checkout, "config", "commit.gpgsign", "false")
	pubGit(t, checkout, "update-ref", "refs/handcheck/base", "HEAD")

	srv := t.TempDir()
	write(t, srv, "main.go", "x\n")
	pubGit(t, srv, "init", "-q", "-b", "main")
	pubGit(t, srv, "add", ".")
	pubGit(t, srv, "commit", "-q", "-m", "s")
	pubGit(t, srv, "remote", "add", "origin", "https://github.com/srv/aprond")
	pubGit(t, srv, "update-ref", "refs/remotes/origin/main", "HEAD")
	srvCommit := pubGit(t, srv, "rev-parse", "HEAD")

	origInfo, origGo, origUser, origName, origHosts, origHost := repoInfo, goPaths, userName, runnerName, privateHostsFile, hostName
	t.Cleanup(func() {
		repoInfo, goPaths, userName, runnerName, privateHostsFile, hostName = origInfo, origGo, origUser, origName, origHosts, origHost
	})
	hosts := filepath.Join(t.TempDir(), "private-hosts")
	if err := os.WriteFile(hosts, []byte("# mine\nchat.secret-host.example.net\n10.1.2.3\nwss://Chat2.Secret.example.org./ws # as servers.toml has it\n[10.0.0.5]:443\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	privateHostsFile = func() string { return hosts }
	runnerName = func() string { return "mac" } // on any system the tests run on
	repoInfo = func(string) (bool, bool, error) { return false, true, nil }
	goPaths = func() (string, string) { return "/gomod/cache", "/goroot" }
	userName = func() string { return "someuser" }

	home, _ := os.UserHomeDir()
	prDir := filepath.Join(t.TempDir(), "pr", "7")
	script := filepath.Join(prDir, "handcheck", "x.hc")
	write(t, prDir, "handcheck/x.hc", "check \"a\"\n  see \"hi\" # bob@corp.dev.test\n")
	reportDir := t.TempDir()
	rec := newRecorder()
	rec.frames = []frame{{ID: 1, Check: 1, Seq: 1, Pos: "x.hc:2", Step: "start", Pane: "1",
		raw: map[string]string{"1": "token tok-SECRET-1234 at " + home + "/apron"}}}
	rep := &report{
		Scenario: script, Commit: "36a11a11b205677b4922403e3914253b41a15721", Path: filepath.Join(reportDir, "index.html"),
		Started: "2026-12-05 11:31:12 PST", Passed: 1,
		Checks: []checkReport{{Label: "setup", Status: "pass"}, {Label: "a", Status: "pass", Steps: []shot{
			{Pos: script + ":2", Step: `see "hi"`, Pane: "1", FrameID: 1, raw: "code 880393 in " + home + "/x"},
		}}},
		Log:        "INFO email sign-in code to=me@hc.test code=880393 link=\"https://x/?t=tok-SECRET-1234\"\nupload_dir=" + home + "/up\nsome code=12345 not a sign-in\n",
		start:      time.Date(2026, 12, 5, 11, 31, 12, 0, time.UTC),
		serverRepo: srv, serverCommit: srvCommit,
		codeMatch:    [2]string{"email sign-in code", "code="},
		scenarioText: "check \"a\"\n  see \"hi\" # bob@corp.dev.test\n",
		secrets:      []string{"880393", "tok-SECRET-1234"},
		rec:          rec,
	}
	rep.relPath = "handcheck/x.hc"
	return &pubFixture{
		o:    pubOptions{pr: "7", remote: "origin", base: "main", runner: checkout, checkout: checkout, baseRef: "refs/handcheck/base", prDir: prDir},
		rep:  rep,
		home: home,
	}
}

func TestPublishCopyIsRedactedAndPublishable(t *testing.T) {
	f := newPubFixture(t)
	p, err := buildPublish(f.o, []*report{f.rep}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.reasons) > 0 {
		t.Fatalf("reasons: %q", p.reasons)
	}
	if got := sortedKeys(p.files); strings.Join(got, " ") != "index.html log.txt run.json" {
		t.Fatalf("files %v", got)
	}
	for name, b := range p.files {
		for _, bad := range []string{"880393", "tok-SECRET-1234", f.home, f.o.prDir} {
			if strings.Contains(string(b), bad) {
				t.Errorf("%s still holds %q", name, bad)
			}
		}
	}
	page := string(p.files["index.html"])
	for _, want := range []string{
		`<meta http-equiv="Content-Security-Policy"`,
		`Published hand check of <b>pull request #7</b> at <code>36a11a11b205</code>`,
		`, on main)`, "Redacted: 2 sign-in codes and tokens, 1 path",
		`<a href="log.txt">`, "code … in ~/x", "token … at ~/apron", "handcheck/x.hc:2",
		"client from pull request 7 at 36a11a11b205",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if strings.Contains(page, "Server log</summary>") {
		t.Error("the page holds the log; it is log.txt")
	}
	log := string(p.files["log.txt"])
	if !strings.Contains(log, `code=… link="…"`) || !strings.Contains(log, "upload_dir=~/up") || !strings.Contains(log, "code=12345 not") {
		t.Errorf("log.txt:\n%s", log)
	}
	var rec runRecord
	if err := json.Unmarshal(p.files["run.json"], &rec); err != nil {
		t.Fatal(err)
	}
	if rec.Repository != "https://github.com/Owner/repo" || rec.PullRequest != 7 || rec.Head != f.rep.Commit ||
		rec.Runner.Name != "mac" || !rec.Runner.OnMain || rec.Server.Repository != "https://github.com/srv/aprond" ||
		rec.Scenarios[0].Path != "handcheck/x.hc" || rec.Redacted.Secrets != 2 || rec.Redacted.Paths != 1 ||
		rec.Again != "make handcheck PR=7" || rec.Started != "2026-12-05T11:31:12Z" {
		t.Errorf("run.json: %+v", rec)
	}
	if p.url != "https://owner.github.io/repo/handcheck/pr-7/36a11a11b205/20261205-113112-mac/" {
		t.Errorf("url %s", p.url)
	}
}

func TestPublishRefusesWhatCantBeRepeated(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		change     func(f *pubFixture)
	}{
		{"named scenarios", "the scenarios were named", func(f *pubFixture) { f.o.prDir = "" }},
		{"step", "-step", func(f *pubFixture) { f.o.stepMode = true }},
		{"pause", "has a pause step", func(f *pubFixture) { f.rep.paused = true }},
		{"dirty runner", "the runner checkout has changes", func(f *pubFixture) {
			write(t, f.o.checkout, "tools/handcheck/main.go", "changed\n")
		}},
		{"runner off main", "not on origin/main", func(f *pubFixture) {
			write(t, f.o.checkout, "other", "x\n")
			pubGit(t, f.o.checkout, "add", "other")
			pubGit(t, f.o.checkout, "commit", "-q", "-m", "branch")
		}},
		{"fork", "is a fork", func(f *pubFixture) {
			repoInfo = func(slug string) (bool, bool, error) { return slug == "Owner/repo", true, nil }
		}},
		{"private server", "is not public", func(f *pubFixture) {
			repoInfo = func(slug string) (bool, bool, error) { return false, slug != "srv/aprond", nil }
		}},
		{"server commit off main", "is not on its origin/main", func(f *pubFixture) {
			write(t, f.rep.serverRepo, "y", "y\n")
			pubGit(t, f.rep.serverRepo, "add", "y")
			pubGit(t, f.rep.serverRepo, "commit", "-q", "-m", "local")
			f.rep.serverCommit = pubGit(t, f.rep.serverRepo, "rev-parse", "HEAD")
		}},
		{"flags", "-size, -timeout changed from the default", func(f *pubFixture) { f.o.changed = []string{"-size", "-timeout"} }},
		{"base not main", "-base is feature, not main", func(f *pubFixture) { f.o.base = "feature" }},
		{"runner elsewhere", "the runner checkout has changes", func(f *pubFixture) {
			// -client names a clean clone; the runner is the dirty one.
			dirty := t.TempDir()
			pubGit(t, dirty, "clone", "-q", f.o.checkout, ".")
			write(t, dirty, "tools/handcheck/main.go", "changed\n")
			pubGit(t, dirty, "update-ref", "refs/handcheck/base", "HEAD")
			f.o.runner = dirty
		}},
		{"no runner here", "only the Mac's runner publishes for now", func(f *pubFixture) {
			runnerName = func() string { return "" }
		}},
		{"not github", "not a GitHub repository", func(f *pubFixture) {
			pubGit(t, f.o.checkout, "remote", "set-url", "origin", "https://gitlab.example.com/o/r")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPubFixture(t)
			tc.change(f)
			p, err := buildPublish(f.o, []*report{f.rep}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(strings.Join(p.reasons, "\n"), tc.want) {
				t.Errorf("reasons %q lack %q", p.reasons, tc.want)
			}
		})
	}
}

// The runner's commit must read as a SHA-1 commit id. When git answers
// with something else (a SHA-256 repository's 64 digits), or fails, the
// error says what it got: never a wrapped nil (%!w(<nil>)).
func TestPublishRunnerCommitErrorIsReadable(t *testing.T) {
	for _, tc := range []struct {
		name   string
		runner func(t *testing.T) (dir, want string)
	}{
		{"sha256 repository", func(t *testing.T) (string, string) {
			dir := t.TempDir()
			cmd := exec.Command("git", "-C", dir, "init", "-q", "--object-format=sha256")
			cmd.Env = cleanGitEnv(os.Environ())
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Skipf("this git makes no SHA-256 repository (git 2.29 or later does): %v\n%s", err, out)
			}
			pubGit(t, dir, "commit", "-q", "--allow-empty", "-m", "c")
			return dir, `printed "` + pubGit(t, dir, "rev-parse", "HEAD") + `": the runner reads only SHA-1 commit ids`
		}},
		{"not a repository", func(t *testing.T) (string, string) {
			// A folder that doesn't exist: git -C fails there whatever
			// repository holds the temporary folder.
			return filepath.Join(t.TempDir(), "missing"), "git rev-parse --verify:"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPubFixture(t)
			var want string
			f.o.runner, want = tc.runner(t)
			p, err := buildPublish(f.o, []*report{f.rep}, nil)
			if err == nil {
				t.Fatalf("no error; reasons %q", p.reasons)
			}
			if msg := err.Error(); strings.Contains(msg, "%!") || !strings.HasPrefix(msg, "the runner's commit: ") || !strings.Contains(msg, want) {
				t.Errorf("error %q, want the runner's commit and %q", msg, want)
			}
		})
	}
}

func TestPublishRefusesWhatTheRedactionLeft(t *testing.T) {
	for _, tc := range []struct {
		name, raw, want string
	}{
		// A code drawn in two colours is two runs: each is redacted alone.
		{"split secret", `88<span style="color: rgb(1, 2, 3)">0393</span>`, "a sign-in code or token is still in a screen of handcheck/x.hc"},
		{"user name", "hello SomeUser", "your user name is still in"},
		{"private host", "chat.secret-\u200bhost.example.net", "a host from"},
		{"private host wrapped", "chat.secret-host.exa   \nmple.net", "a host from"},
		{"private address in hex", "at 0x0a.1.2.3", "a host from"},
		{"private address as a number", "at 167838211", "a host from"},
		{"private host from a URL entry", "server chat2.secret.example.org ok", "a host from"},
		{"private host with a bidi mark", "chat2.secret\u200e.example.org", "a host from"},
		{"private host with fullwidth dots", "chat2\uff0esecret\u3002example.org", "a host from"},
		{"private address from a port entry", "peer 10.0.0.5 connected", "a host from"},
		{"private address mapped in hex", "peer ::ffff:a00:5 connected", "a host from"},
		{"private address in hex with a port", "dial 0x0a.0.0.5:8080 failed", "a host from"},
		{"second address", "from 127.0.0.1 192.0.2.44", "names a host that is not loopback"},
		{"address ending a sentence", "connected to 192.0.2.44.", "names a host that is not loopback"},
		{"wrapped URL", "see wss://   \nevil.example.io/ws", "evil.example.io"},
		{"other host cut at a row's end", "see https://evil.exa   \nmple.io/x", "evil.example.io"},
		{"backslash user info", `go https://evil.example.io\@good.example.com`, "evil.example.io"},
		{"private address mapped", "at [::ffff:10.1.2.3]", "a host from"},
		{"other host", "see https://evil.example.io/x", "names a host that is not loopback"},
		{"other address", "from 192.0.2.44", "names a host that is not loopback"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPubFixture(t)
			f.rep.Checks[1].Steps[0].raw = tc.raw
			p, err := buildPublish(f.o, []*report{f.rep}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(strings.Join(p.reasons, "\n"), tc.want) {
				t.Errorf("reasons %q lack %q", p.reasons, tc.want)
			}
		})
	}
}

// An allowed host cut inside it at a row's end is read by its joined
// host, on the publish path too.
func TestPublishAllowedHostCutAtRowEnd(t *testing.T) {
	f := newPubFixture(t)
	f.rep.Checks[1].Steps[0].raw = "see https://chat.exa   \nmple.com/x"
	p, err := buildPublish(f.o, []*report{f.rep}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.reasons) > 0 {
		t.Errorf("reasons %q, want none", p.reasons)
	}
}

// A report may show the Apron links the client writes (spec A.4) to a
// server a report may name. In any other form their host refuses the
// report, since the server or a token in it may not be read.
func TestPublishApronLinks(t *testing.T) {
	const unread = "holds an Apron link"
	for _, tc := range []struct {
		name, raw, want string // want "" is publishable
	}{
		{"room", "https://link.apron.chat/#server=ws://127.0.0.1:53692/ws&amp;room=general", ""},
		{"server only", "https://link.apron.chat/#server=ws://localhost:8080/ws", ""},
		{"message, then a row of text", "https://link.apron.chat/#server=wss://chat.example/ws&amp;room=a%20b&amp;message=17\n(copied)", ""},
		{"cut in its host", "https://link.apr   \non.chat/#server=ws://127.0.0.1:1/ws&amp;room=general", ""},
		{"cut before the server's host, indented", "https://link.apron.chat/#server=ws:\n    //127.0.0.1:1/ws", ""},
		{"another server", "https://link.apron.chat/#server=wss://evil.example.io/ws", "in the scenario: evil.example.io"},
		{"private server", "https://link.apron.chat/#server=wss://chat2.secret.example.org/ws", "a host from"},
		{"another server, cut and indented", "https://link.apron.chat/#server=wss:\n    //evil.example.io/ws", unread},
		{"another server beside a border", "https://link.apron.chat/#server=wss: │\n│ //evil.example.io/ws", unread},
		{"encoded server", "https://link.apron.chat/#server=wss%3A%2F%2Fevil.example.io%2Fws", unread},
		{"encoded private server", "https://link.apron.chat/#server=wss%3A%2F%2Fchat2%2Esecret%2Eexample%2Eorg/ws", unread},
		{"server without a scheme", "https://link.apron.chat/#server=evil.example.io/ws", unread},
		{"second server", "https://link.apron.chat/#server=ws://127.0.0.1/ws&amp;server=evil.example.io", unread},
		{"a sign-in's state", "https://link.apron.chat/#server=ws://127.0.0.1/ws&amp;state=q8Rz", unread},
		{"no server", "https://link.apron.chat/#room=general", unread},
		{"host alone", "https://link.apron.chat", unread},
		{"token", "https://link.apron.chat/#server=ws://127.0.0.1:1/ws&amp;token=inv_Qm7x", unread},
		{"token after the room", "https://link.apron.chat/#server=ws://127.0.0.1:1/ws&amp;room=a&amp;token=inv_Qm7x", unread},
		{"token on the next row, indented", "https://link.apron.chat/#server=ws://127.0.0.1:1/ws\n    &amp;token=inv_Qm7x", unread},
		{"token on the next row, beside other text", "https://link.apron.chat/#server=ws://127.0.0.1:1/ws\n #design │ &amp;token=inv_Qm7x", unread},
		{"one good link, one not", "https://link.apron.chat/#server=ws://127.0.0.1:1/ws https://link.apron.chat/#server=evil.example.io", unread},
		{"parent domain", "https://apron.chat/", "in the scenario: apron.chat"},
		{"host under it", "https://x.link.apron.chat/", "in the scenario: x.link.apron.chat"},
		{"host it starts", "https://link.apron.chat.evil.io/", "in the scenario: link.apron.chat.evil.io"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := hostRules{private: []string{"chat2.secret.example.org"}}
			got := strings.Join(h.problems("a screen", html.UnescapeString(tc.raw)), "\n")
			if tc.want == "" && got != "" || !strings.Contains(got, tc.want) {
				t.Errorf("problems %q, want %q", got, tc.want)
			}
		})
	}
}

// The same through the publish path: the page's text and the screens'.
func TestPublishApronLinkInAReport(t *testing.T) {
	const link = "https://link.apron.chat/#server=ws://127.0.0.1:53692/ws&amp;room=general"
	for raw, want := range map[string]string{link: "", link + "&amp;token=inv_Qm7x": "holds an Apron link"} {
		f := newPubFixture(t)
		f.rep.Checks[1].Steps[0].raw = raw
		p, err := buildPublish(f.o, []*report{f.rep}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(p.reasons, "\n"); want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%s: reasons %q, want %q", raw, p.reasons, want)
		}
	}
}

func TestPublishSeveralScenarios(t *testing.T) {
	f := newPubFixture(t)
	two := *f.rep
	two.relPath, two.Failed, two.Passed = "handcheck/Two Words.hc", 1, 0
	p, err := buildPublish(f.o, []*report{f.rep, &two}, []scenarioErr{{"handcheck/broken.hc", "parse error in " + f.home}})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(sortedKeys(p.files), " "); got != "1-x.html 2-two-words.html index.html log.txt run.json" {
		t.Fatalf("files %s", got)
	}
	idx := string(p.files["index.html"])
	if !strings.Contains(idx, `<a href="2-two-words.html">handcheck/Two Words.hc</a>`) || !strings.Contains(idx, "handcheck/broken.hc could not run: parse error in ~") {
		t.Errorf("index:\n%s", idx)
	}
	if !strings.Contains(string(p.files["1-x.html"]), `<a href="2-two-words.html">`) {
		t.Error("a scenario's page does not link the other")
	}
	if !strings.Contains(string(p.files["log.txt"]), "=== handcheck/Two Words.hc\n") {
		t.Error("log.txt does not name each scenario's log")
	}
}

func TestPreparePublishWritesTheCopy(t *testing.T) {
	f := newPubFixture(t)
	var out strings.Builder
	preparePublish(f.o, []*report{f.rep}, nil, &out)
	dir := filepath.Join(filepath.Dir(f.rep.Path), "publish")
	if !strings.Contains(out.String(), "publishable: "+dir) || !strings.Contains(out.String(), "would go to https://owner.github.io/") ||
		!strings.Contains(out.String(), "private hosts: 4 from ") {
		t.Errorf("printed:\n%s", out.String())
	}
	for _, n := range []string{"index.html", "log.txt", "run.json"} {
		fi, err := os.Stat(filepath.Join(dir, n))
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", n, err, fi)
		}
	}
	out.Reset()
	f.o.stepMode = true
	preparePublish(f.o, []*report{f.rep}, nil, &out)
	if !strings.Contains(out.String(), "not publishable") || !strings.Contains(out.String(), "kept here: "+dir) {
		t.Errorf("printed:\n%s", out.String())
	}
}

func TestScrubberText(t *testing.T) {
	home, _ := os.UserHomeDir()
	o := pubOptions{checkout: filepath.Join(home, "src", "repo"), prDir: "/cache/pr/7"}
	origGo := goPaths
	t.Cleanup(func() { goPaths = origGo })
	goPaths = func() (string, string) { return filepath.Join(home, "go", "pkg", "mod"), "/usr/local/go" }
	s := newScrubber(o, []*report{{secrets: []string{"abcd1234", "xy"}}})
	for in, want := range map[string]string{
		home + "/src/repo/x.go":             "$CHECKOUT/x.go",
		home + "/go/pkg/mod/a@v1/b.go":      "$GOMODCACHE/a@v1/b.go",
		home + "/notes":                     "~/notes",
		"/cache/pr/7/handcheck/a.hc:3":      "handcheck/a.hc:3",
		"/var/folders/ab/cd12/T/go-build1":  "$TMPDIR/go-build1",
		"code abcd1234 xy":                  "code … xy",
		"abcd/cache/pr/7/1234":              "…", // joined by a path's removal
		"/usr/local/go/src/runtime/proc.go": "$GOROOT/src/runtime/proc.go",
	} {
		if got := s.text(in); got != want {
			t.Errorf("text(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGithubSlug(t *testing.T) {
	for in, want := range map[string]string{
		"git@github.com:o/r.git":         "o/r",
		"https://github.com/o/r":         "o/r",
		"https://tok@github.com/o/r.git": "o/r",
		"ssh://git@github.com/o/r":       "o/r",
		"https://gitlab.com/o/r":         "",
		"https://github.com.evil/o/r":    "",
	} {
		if got := githubSlug(in); got != want {
			t.Errorf("%s: %q", in, got)
		}
	}
}

func FuzzScrubberText(f *testing.F) {
	for _, s := range []string{"code 88039312 here", "a/p/r/7/b", "88/p/r/7/039312", "/var/folders/x/y/T/z"} {
		f.Add(s)
	}
	origGo := goPaths
	defer func() { goPaths = origGo }()
	goPaths = func() (string, string) { return "", "" }
	s := newScrubber(pubOptions{prDir: "/p/r/7"}, []*report{{secrets: []string{"88039312"}}})
	f.Fuzz(func(t *testing.T, in string) {
		if out := s.text(in); strings.Contains(out, "88039312") {
			t.Errorf("text(%q) = %q keeps the secret", in, out)
		}
	})
}

func FuzzLeaks(f *testing.F) {
	for _, s := range []string{"a\nb", "Some\u200bUser", "x  \ny", "&amp;"} {
		f.Add(s)
	}
	s := &scrubber{user: "someuser", hosts: []string{"a-host.local", "a-host"}, home: "/home/someuser", secrets: []string{"88039312"}}
	f.Fuzz(func(t *testing.T, in string) {
		s.leaks("x.html", in) // must not panic
	})
}

func TestRunnerKeepsTheTokensItIsGiven(t *testing.T) {
	r := &runner{}
	a := &actor{name: "me", secret: r.addSecret}
	if _, err := a.signedIn([]byte(`{"you":{"user_id":"u1"},"token":"tok-123456"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.signedIn([]byte(`{"you":{"user_id":"u1"},"token":"tok-123456"}`)); err != nil {
		t.Fatal(err)
	}
	r.addSecret("")
	if strings.Join(r.secrets, ",") != "tok-123456" {
		t.Errorf("secrets %q", r.secrets)
	}
}

func TestScrubberHostNameInFullAndShort(t *testing.T) {
	s := &scrubber{hosts: []string{"build-box.local", "build-box"}, hitSecrets: map[string]bool{}, hitPaths: map[string]bool{}}
	if got := s.text("me@Build-Box.local:~ % me@build-box ~ %"); got != "me@HOST:~ % me@HOST ~ %" {
		t.Errorf("text: %q", got)
	}
	if l := s.leaks("log.txt", "prompt build-box\n"); len(l) != 1 || !strings.Contains(l[0], "machine's name") {
		t.Errorf("leaks: %q", l)
	}
	// Only as a whole name: another word that holds it is left alone.
	if got := s.text("build-boxes, rebuild-box2, /build-box/"); got != "build-boxes, rebuild-box2, /HOST/" {
		t.Errorf("text: %q", got)
	}
	if l := s.leaks("log.txt", "build-boxes and xbuild-box\n"); len(l) != 0 {
		t.Errorf("leaks: %q", l)
	}
}

// A full name wrapped at a row's end is not found whole on either row, so
// only its short name becomes HOST and the domain stays on the screen:
// the joined rows read HOST and then the domain, which is refused.
func TestScrubberHostDomainWrapped(t *testing.T) {
	s := &scrubber{hosts: []string{"build-box.corp-secret.net", "build-box"}, hitSecrets: map[string]bool{}, hitPaths: map[string]bool{}}
	s.redraw(`<div style="white-space: pre;">[build-box.corp-  `+"\n"+`secret.net] ~ %</div>`, "a screen of x.hc")
	if len(s.screens) != 1 || !strings.Contains(s.screens[0].text, "HOST.corp-") {
		t.Fatalf("screens: %q", s.screens)
	}
	if l := s.leaks(s.screens[0].where, s.screens[0].text); len(l) != 1 || !strings.Contains(l[0], "machine's name") {
		t.Errorf("leaks of the wrapped name: %q", l)
	}
	// Cut anywhere in the domain, in any case, or after the dot, and at a
	// row's end with a tab and \r\n.
	for _, in := range []string{"HOST.corp-secret.\nnet", "HOST.Corp-\nSecret.NET ~", "HOST.\ncorp-secret.net", "HOST.corp-\t\r\nsecret.net"} {
		if l := s.leaks("log.txt", in); len(l) != 1 || !strings.Contains(l[0], "machine's name") {
			t.Errorf("leaks(%q): %q", in, l)
		}
	}
	// The placeholder with another domain, even one that starts the same,
	// nothing after the dot, or the domain without the placeholder before
	// it is no leak of the name.
	for _, in := range []string{"[HOST.corp-other] ~ %", "HOST.corp-secret.network", "HOST.lan", "at HOST. Next", "see corp-secret.net", "XHOST.corp-secret.net"} {
		if l := s.leaks("log.txt", in); len(l) != 0 {
			t.Errorf("leaks(%q): %q", in, l)
		}
	}
}

// A domain cut short or split after the placeholder still names the
// machine: HOST. followed by a leading part of the domain is refused,
// on each screen on its own, in each shape: cut with … or at the pane's
// edge, its halves with a pane border, a sidebar column or an indent
// between them once the rows are joined, or on two screens.
func TestScrubberHostDomainCut(t *testing.T) {
	s := &scrubber{hosts: []string{"build-box.corp-secret.net", "build-box"}, hitSecrets: map[string]bool{}, hitPaths: map[string]bool{}}
	for _, in := range []string{
		"me@HOST.corp-sec… ~ %",                          // cut with …
		"me@HOST.CORP-Sec… ~ %",                          // in any case
		"[me@HOST.corp-sec\nnext row",                    // cut at the pane's edge
		"[HOST.corp-  │ room\n│ secret.net] ~ %",         // a pane border between
		"│ #general  HOST.corp-\n│ #random   secret.net", // a sidebar column
		"[HOST.corp-\n    secret.net] ~ %",               // the next row's indent
		"[HOST.corp-\nother] ~ %",                        // the rest elsewhere
		"HOST.corp-secret.",                              // up to the last label
		"HOST.c",                                         // one letter of it
		"me@HOST.corp-sec... ~ %",                        // cut with three dots
		"HOST.corp-secret...",                            // up to the last label, three dots
		"at HOST.corp-sec. Next",                         // a full stop after it
	} {
		if l := s.leaks("log.txt", in); !namesMachine(l) {
			t.Errorf("leaks(%q): %q", in, l)
		}
	}
	// Two screens: the first ends with the first half, the second starts
	// with the rest; the first is refused on its own.
	s.redraw(`<div style="white-space: pre;">[build-box.corp-</div>`, "screen 1 of x.hc")
	s.redraw(`<div style="white-space: pre;">secret.net] ~ %</div>`, "screen 2 of x.hc")
	if len(s.screens) != 2 {
		t.Fatalf("screens: %q", s.screens)
	}
	if l := s.leaks(s.screens[0].where, s.screens[0].text); !namesMachine(l) {
		t.Errorf("leaks of %q: %q", s.screens[0].text, l)
	}
}

// A domain cut short after a short name the redaction leaves (a stock
// one, or one under 3 characters) is refused too, in any case; a part
// that is a generic domain on its own (HOST.home, for a domain that
// starts with home.) says nothing private and is no leak of the name
// (the address check may refuse it on its own).
func TestScrubberHostDomainCutHostsVary(t *testing.T) {
	for _, c := range []struct {
		hosts     []string
		cut, kept string
	}{
		{[]string{"mac.corp-secret.net"}, "me Mac.corp-sec… ~ %", "me Mac.corp-other ~ %"},
		{[]string{"ab.corp-secret.net"}, "me AB.corp-sec... ~ %", "see ab.lan"},
		{[]string{"build-box.home.example.com", "build-box"}, "HOST.home.exa…", "ws://HOST.home:8080"},
	} {
		s := &scrubber{hosts: c.hosts, hitSecrets: map[string]bool{}, hitPaths: map[string]bool{}}
		if l := s.leaks("log.txt", c.cut); !namesMachine(l) {
			t.Errorf("hosts %q: leaks(%q): %q", c.hosts, c.cut, l)
		}
		if l := s.leaks("log.txt", c.kept); namesMachine(l) {
			t.Errorf("hosts %q: leaks(%q): %q", c.hosts, c.kept, l)
		}
	}
}

// namesMachine: one of leaks is the refusal of this machine's name (an
// address check may refuse the same text too).
func namesMachine(leaks []string) bool {
	return slices.ContainsFunc(leaks, func(l string) bool { return strings.Contains(l, "machine's name") })
}

// A wrapped full name is refused whatever the order of hosts, and when
// hosts holds no short name (a stock one, or one under 3 characters): the
// short name then stays on the screen, and the joined rows hold the full
// name, while the placeholder before the domain is no leak of it.
func TestScrubberHostDomainWrappedHostsVary(t *testing.T) {
	for _, c := range []struct {
		hosts         []string
		wrapped, kept string
	}{
		{[]string{"build-box", "build-box.corp-secret.net"}, "HOST.corp-\nsecret.net", "HOST.lan"},
		{[]string{"mac.corp-secret.net"}, "me Mac.corp-\nsecret.net", "HOST.corp-secret.net"},
		{[]string{"ab.corp-secret.net"}, "me ab.corp-\nsecret.net", "HOST.corp-secret.net"},
	} {
		s := &scrubber{hosts: c.hosts, hitSecrets: map[string]bool{}, hitPaths: map[string]bool{}}
		if l := s.leaks("log.txt", c.wrapped); len(l) != 1 || !strings.Contains(l[0], "machine's name") {
			t.Errorf("hosts %q: leaks(%q): %q", c.hosts, c.wrapped, l)
		}
		if l := s.leaks("log.txt", c.kept); len(l) != 0 {
			t.Errorf("hosts %q: leaks(%q): %q", c.hosts, c.kept, l)
		}
	}
}

// A full name in a generic domain (macOS's name.local, a router's
// name.lan) says nothing private after the placeholder: wrapped, it is no
// leak of the machine's name.
func TestScrubberHostGenericDomainWrapped(t *testing.T) {
	for _, d := range []string{"local", "lan", "home", "localdomain", "internal", "home.arpa"} {
		s := &scrubber{hosts: []string{"build-box." + d, "build-box"}, hitSecrets: map[string]bool{}, hitPaths: map[string]bool{}}
		if l := s.leaks("log.txt", "[HOST."+d[:2]+"\n"+d[2:]+"] ~ %"); len(l) != 0 {
			t.Errorf("leaks of build-box.%s wrapped: %q", d, l)
		}
	}
	// Only a domain that is wholly generic: one that ends in a generic
	// name, or holds one, can be private and is refused.
	for _, d := range []string{"corp.local", "lan.corp-secret.net"} {
		s := &scrubber{hosts: []string{"build-box." + d, "build-box"}, hitSecrets: map[string]bool{}, hitPaths: map[string]bool{}}
		if l := s.leaks("log.txt", "[HOST."+d[:2]+"\n"+d[2:]+"] ~ %"); len(l) != 1 || !strings.Contains(l[0], "machine's name") {
			t.Errorf("leaks of build-box.%s wrapped: %q", d, l)
		}
	}
}

func TestHostNames(t *testing.T) {
	orig := hostName
	t.Cleanup(func() { hostName = orig })
	for _, c := range []struct {
		host string
		want string
	}{
		{"build-box.local", "build-box.local build-box"},
		{"Build-Box.local.", "build-box.local build-box"},
		{"build-box", "build-box"},
		{"Mac.localdomain", "mac.localdomain"}, // the first label is a stock name
		{"MacBook-Pro.local", "macbook-pro.local"},
		{"raspberrypi", ""},
		{"localhost.localdomain", ""},
		{"pi5.lan", "pi5.lan pi5"},
		{"box", "box"},
		{"ab.c", "ab.c"}, // a first label under 3 characters
		{"ab", ""},
		{"", ""},
	} {
		hostName = func() (string, error) { return c.host, nil }
		if got := strings.Join(hostNames(), " "); got != c.want {
			t.Errorf("hostNames(%q) = %q, want %q", c.host, got, c.want)
		}
	}
	hostName = func() (string, error) { return "", errors.New("no name") }
	if got := hostNames(); got != nil {
		t.Errorf("on an error: %q", got)
	}
}

func TestHostIndex(t *testing.T) {
	for _, c := range []struct {
		s, h string
		want int
	}{
		{"me@build-box:~", "build-box", 3},
		{"build-box", "build-box", 0},
		{"/build-box/x", "build-box", 1},
		{"build-box.lan", "build-box", 0},
		{"build-boxes", "build-box", -1},
		{"build-box2", "build-box", -1},
		{"my-build-box", "build-box", -1},
		{"ébuild-box", "build-box", -1},
		{"build-boxes build-box", "build-box", 12},
		{"x", "", -1},
	} {
		if got := hostIndex(c.s, c.h, 0); got != c.want {
			t.Errorf("hostIndex(%q, %q) = %d, want %d", c.s, c.h, got, c.want)
		}
	}
}

// A stock host name's first label ("mac" of Mac.localdomain, as macOS
// names itself on some networks) is no private name: a report that says
// "macOS" or "the Mac's runner" is still publishable, and is not changed.
func TestPublishStockHostName(t *testing.T) {
	f := newPubFixture(t)
	hostName = func() (string, error) { return "Mac.localdomain", nil }
	f.rep.Checks[1].Steps[0].raw = "macOS 27, the Mac's runner\nme@Mac.localdomain ~ %"
	f.rep.Log += "INFO on macOS (the Mac's runner)\n"
	p, err := buildPublish(f.o, []*report{f.rep}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.reasons) > 0 {
		t.Fatalf("reasons: %q", p.reasons)
	}
	if log := string(p.files["log.txt"]); !strings.Contains(log, "on macOS (the Mac's runner)") {
		t.Errorf("log.txt: %s", log)
	}
	for name, b := range p.files {
		if strings.Contains(strings.ToLower(string(b)), "mac.localdomain") || strings.Contains(string(b), "HOSTOS") {
			t.Errorf("%s: %s", name, b)
		}
	}
}

func TestPublishUserNamedLikeTheOwner(t *testing.T) {
	f := newPubFixture(t)
	userName = func() string { return "owner" } // origin is github.com:Owner/repo
	p, err := buildPublish(f.o, []*report{f.rep}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.reasons) > 0 {
		t.Fatalf("reasons: %q", p.reasons)
	}
	f.rep.Checks[1].Steps[0].raw = "owner@box %"
	if p, _ = buildPublish(f.o, []*report{f.rep}, nil); !strings.Contains(strings.Join(p.reasons, "\n"), "your user name is still in") {
		t.Errorf("reasons: %q", p.reasons)
	}
}

func TestPublishOneScenarioRanOneBroke(t *testing.T) {
	f := newPubFixture(t)
	p, err := buildPublish(f.o, []*report{f.rep}, []scenarioErr{{"handcheck/b.hc", "parse error"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(sortedKeys(p.files), " "); got != "1-x.html index.html log.txt run.json" {
		t.Fatalf("files %s", got)
	}
	if !strings.Contains(string(p.files["index.html"]), "handcheck/b.hc could not run") {
		t.Error("the index does not show the scenario that could not run")
	}
}

func TestScrubberLogReadsTheFieldAsFindCodeDoes(t *testing.T) {
	s := &scrubber{hitSecrets: map[string]bool{}, hitPaths: map[string]bool{}}
	for _, field := range []string{"code=", "code"} {
		got := s.log("INFO sign-in code to=a@b.test code=880393 next=1\nINFO sign-in code code=\"ab cd\" x\nother code=5\n", [2]string{"sign-in code", field})
		if want := "INFO sign-in code to=a@b.test code=… next=1\nINFO sign-in code code=… x\nother code=5\n"; got != want {
			t.Errorf("%s: %q", field, got)
		}
	}
	if !s.hitSecrets["880393"] || !s.hitSecrets["ab cd"] || len(s.hitSecrets) != 2 {
		t.Errorf("hits %v", s.hitSecrets)
	}
}

func TestReplacePathOnlyWhereItEnds(t *testing.T) {
	for in, want := range map[string]string{
		"/x/repo/a /x/repo-old/b /x/repo":   "$C/a /x/repo-old/b $C",
		"(/x/repo) /x/repo:3 /x/repository": "($C) $C:3 /x/repository",
	} {
		if got, _ := replacePath(in, "/x/repo", "$C"); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestLogKeepsEachScenariosShare(t *testing.T) {
	f := newPubFixture(t)
	two := *f.rep
	two.relPath = "handcheck/two.hc"
	f.rep.Log = strings.Repeat("first line\n", 100000) // ~1.1 MB
	two.Log = strings.Repeat("second line\n", 100000)  // ~1.2 MB
	p, err := buildPublish(f.o, []*report{f.rep, &two}, nil)
	if err != nil {
		t.Fatal(err)
	}
	log := string(p.files["log.txt"])
	if len(log) > 1<<20+1024 || !strings.HasPrefix(log, "=== handcheck/x.hc\nfirst line\n") || !strings.Contains(log, "=== handcheck/two.hc\nsecond line\n") {
		t.Errorf("log.txt: %d bytes, starts %q", len(log), log[:40])
	}
}

func TestPublishAllowsLoopbackExamplesAndTheScenariosHosts(t *testing.T) {
	f := newPubFixture(t)
	f.rep.Checks[1].Steps[0].raw = "(https://www.example.com) panic at $GOMODCACHE/github.com/coder/websocket@v1.8.12/conn.go:12 0.0.0.0:4000 ws://127.0.0.1:4000/ws me@hc.test bob@corp.dev.test http://localhost/ https://www.example.com [::1] 127.0.0.1"
	p, err := buildPublish(f.o, []*report{f.rep}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.reasons) > 0 {
		t.Errorf("reasons: %q", p.reasons)
	}
}

func TestParseAnyIP(t *testing.T) {
	want := netip.MustParseAddr("10.1.2.3")
	for _, s := range []string{"10.1.2.3", "012.1.2.3", "0xa.1.2.3", "10.1.515", "10.66051", "167838211", "::ffff:10.1.2.3", "::ffff:a01:203"} {
		if a, ok := parseAnyIP(s); !ok || a != want {
			t.Errorf("%s: %v %v", s, a, ok)
		}
	}
	for _, s := range []string{"10.1.2.256", "1.2.3.4.5", "dead", "", "10..2.3"} {
		if a, ok := parseAnyIP(s); ok && a == want {
			t.Errorf("%s parsed as %v", s, a)
		}
	}
}

func TestHostsIn(t *testing.T) {
	got := strings.Join(hostsIn("ws://u:p@Chat.Example.com:443/ws mail a@b.Test 10.0.0.1:80 [::1] http://[fe80::1]/ version 1.2.3 handcheck.conf"), " ")
	if got != "chat.example.com fe80::1 b.test 10.0.0.1" {
		t.Errorf("hosts %q", got)
	}
	// A backtick ends a host, as a comment's code span or fence puts one
	// after it.
	if got := strings.Join(hostsIn("see `https://Evil.example.io` and\nhttps://chat.example.com````"), " "); got != "evil.example.io chat.example.com" {
		t.Errorf("hosts %q", got)
	}
}

func FuzzHosts(f *testing.F) {
	for _, s := range []string{"ws://127.0.0.1/", "a@b.test", "0x0a.1.2.3", "[::ffff:10.1.2.3]", "x://[", "1.2.3.4", "4294967295"} {
		f.Add(s)
	}
	s := &scrubber{private: []string{"secret.host"}, privateIPs: []netip.Addr{netip.MustParseAddr("10.1.2.3")}, allowed: map[string]bool{}}
	f.Fuzz(func(t *testing.T, in string) {
		s.leaks("x.html", in) // must not panic
		for _, h := range hostsIn(in) {
			if h == "" {
				t.Errorf("hostsIn(%q) has an empty host", in)
			}
		}
		parseAnyIP(in)
	})
}

func TestPublishRefusesAnUnreadableHostsList(t *testing.T) {
	f := newPubFixture(t)
	dir := t.TempDir() // a folder where the file should be
	privateHostsFile = func() string { return dir }
	p, err := buildPublish(f.o, []*report{f.rep}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(p.reasons, "\n"), "could not be read") {
		t.Errorf("reasons: %q", p.reasons)
	}
}

func TestPublishRefusesAPrivateRepository(t *testing.T) {
	f := newPubFixture(t)
	repoInfo = func(slug string) (bool, bool, error) { return false, slug != "Owner/repo", nil }
	p, err := buildPublish(f.o, []*report{f.rep}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(p.reasons, "\n"), "Owner/repo is not public") {
		t.Errorf("reasons: %q", p.reasons)
	}
}

func TestBareHost(t *testing.T) {
	for in, want := range map[string]string{
		"wss://u@chat.x.org:443/ws?a": "chat.x.org",
		"chat.x.org:443":              "chat.x.org",
		"[fe80::1]:443":               "fe80::1",
		"chat.x.org.":                 "chat.x.org",
		"10.1.2.3":                    "10.1.2.3",
		"::1":                         "::1",
	} {
		if got := bareHost(in); got != want {
			t.Errorf("%s: %q", in, got)
		}
	}
}

// An escape just before the name (a colour, %-encoding, a JSON or C
// escape) ends in a letter or digit, but doesn't make the name part of a
// longer word: it is redacted, and refused if it stays.
func TestHostNameAfterAnEscape(t *testing.T) {
	s := &scrubber{hosts: []string{"build-box.lan", "build-box"}, hitSecrets: map[string]bool{}, hitPaths: map[string]bool{}}
	for _, in := range []string{"\x1b[32mbuild-box", "\x1b[1;32mBuild-Box", "https%3A%2F%2Fbuild-box%3A80", "x\\nbuild-box", "\\u0040build-box", "\x1b[0mbuild-box.lan",
		"\x1b[38;2;255;255;255mbuild-box", "\x1b[38:5:196mbuild-box", "\x1b[>4;1mbuild-box", "\x1b[5 qbuild-box",
		"\x1b7build-box", "\x1b(Bbuild-box"} {
		if got := s.text(in); strings.Contains(strings.ToLower(got), "build-box") {
			t.Errorf("text(%q) = %q", in, got)
		}
		if l := s.leaks("log.txt", in); len(l) != 1 {
			t.Errorf("leaks(%q): %q", in, l)
		}
	}
}

// Text whose case-folded copy has other byte offsets (one character
// grows, another shrinks, or invalid UTF-8) still has the name redacted,
// in any case.
func TestReplaceHostFoldUnevenFold(t *testing.T) {
	for _, in := range []string{
		"Ⱥ ẞ me@Build-Box ~ %",  // 2→3 and 3→2 bytes
		"K me@Build-Box ~ %",    // the Kelvin sign: 3→1 bytes
		"\xff me@Build-Box ~ %", // invalid UTF-8
	} {
		got := replaceHostFold(in, "build-box", "HOST")
		if strings.Contains(strings.ToLower(got), "build-box") || !strings.Contains(got, "me@HOST ~ %") {
			t.Errorf("replaceHostFold(%q) = %q", in, got)
		}
	}
}

// A machine named with a common word: the HOST placeholder is no leak of
// a machine named host, and a refusal for a name that is a plain word
// says so.
func TestScrubberHostNamedWithACommonWord(t *testing.T) {
	s := &scrubber{hosts: []string{"host.lan", "host"}, hitSecrets: map[string]bool{}, hitPaths: map[string]bool{}}
	out := s.text("me@host.lan ~ % me@Host ~ % (HOST)")
	if out != "me@HOST ~ % me@HOST ~ % (HOST)" {
		t.Errorf("text: %q", out)
	}
	if l := s.leaks("log.txt", out); len(l) != 0 {
		t.Errorf("leaks of the placeholder: %q", l)
	}
	// The name itself is still a leak.
	for _, in := range []string{"prompt host\n", "prompt Host\n"} {
		if l := s.leaks("log.txt", in); len(l) != 1 || !strings.Contains(l[0], "machine's name") {
			t.Errorf("leaks(%q): %q", in, l)
		}
	}
	// The full name in capitals reads as the placeholder and a generic
	// domain, no leak of the machine's name: the check for hosts not in
	// the scenario refuses it instead.
	if l := s.leaks("log.txt", "me@HOST.lan\n"); len(l) != 1 || !strings.Contains(l[0], "names a host") {
		t.Errorf("leaks(HOST.lan): %q", l)
	}
	s.hosts = []string{"myhost"}
	if l := s.leaks("log.txt", "label myHOST\n"); len(l) != 1 {
		t.Errorf("leaks(myHOST): %q", l)
	}
	// A plain word gets the hint; a name with a digit or a - doesn't.
	for _, c := range []struct {
		host, text string
		hint       bool
	}{
		{"server", "the server said\n", true},
		{"dev", "type /dev/null\n", true},
		{"build-box", "prompt build-box\n", false},
		{"pi5", "prompt pi5\n", false},
	} {
		s.hosts = []string{c.host}
		l := s.leaks("log.txt", c.text)
		if len(l) != 1 || strings.Contains(l[0], "plain word") != c.hint || strings.Contains(l[0], c.host) {
			t.Errorf("leaks(%q) for %q: %q", c.text, c.host, l)
		}
	}
}

// The HOST placeholder is skipped only where the joined text holds it as
// a whole name: a real name in capitals split at a row end or by a
// zero-width character next to HOST is still found, a placeholder split
// at a row end is still skipped, and skipping it joins nothing.
func TestHostLeakJoinsBeforeSkippingPlaceholder(t *testing.T) {
	for _, c := range []struct {
		text  string
		hosts []string
		want  string
	}{
		{"prompt MY\nHOST ~ %", []string{"myhost"}, "myhost"},
		{"prompt MY\u200bHOST ~ %", []string{"myhost"}, "myhost"},
		{"prompt MY\t\r\nHOST ~ %", []string{"myhost"}, "myhost"}, // tab and \r at the row's end
		{"prompt HOST\nBOX ~ %", []string{"hostbox"}, "hostbox"},
		{"prompt HOST\n-1 ~ %", []string{"host-1"}, "host-1"},
		{"prompt me@HO\nST ~ %", []string{"host"}, ""},
		{"prompt me@HO\u200bST ~ %", []string{"host"}, ""},
		{"a row ending my HOST\nbox and more", []string{"mybox"}, ""},
		{"\x1b[32mHOST\x1b[0m %2FHOST\\nHOST", []string{"host"}, ""},
	} {
		if got := hostLeak(c.text, c.hosts); got != c.want {
			t.Errorf("hostLeak(%q, %q) = %q, want %q", c.text, c.hosts, got, c.want)
		}
	}
}

// A page is unescaped before the check: an escaped placeholder is skipped
// and an escaped name is found.
func TestScrubberLeaksHTMLPlaceholder(t *testing.T) {
	s := &scrubber{hosts: []string{"host"}, hitSecrets: map[string]bool{}, hitPaths: map[string]bool{}}
	if l := s.leaks("index.html", "<pre>me@&#72;OST ~ %</pre>"); len(l) != 0 {
		t.Errorf("leaks of an escaped placeholder: %q", l)
	}
	if l := s.leaks("index.html", "<pre>me@&#104;ost ~ %</pre>"); len(l) != 1 {
		t.Errorf("leaks of an escaped name: %q", l)
	}
}

// hasIP finds an address followed by a colon, as a dial error writes it
// (dial tcp 10.0.0.5:443: connect: ...), with or without a port, in any
// spelling; and still an IPv6 address that ends in ::.
func TestHasIPBeforeAColon(t *testing.T) {
	ips := []netip.Addr{netip.MustParseAddr("10.0.0.5"), netip.MustParseAddr("fe80::")}
	for _, s := range []string{
		"dial tcp 10.0.0.5:443: connect: connection refused",
		"dial 10.0.0.5: refused",
		"dial 0x0a.0.0.5:8080: refused",
		"peer fe80:: left",
		"peer fe80::: left",
	} {
		if !hasIP(s, ips) {
			t.Errorf("hasIP(%q) = false", s)
		}
	}
	for _, s := range []string{"dial 10.0.0.6: refused", "fe80::1: up"} {
		if hasIP(s, ips) {
			t.Errorf("hasIP(%q) = true", s)
		}
	}
}
