package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// validRun is a run.json the lists accept.
func validRun(pr int, head, started, by string, failed int) []byte {
	r := runRecord{Version: 1, Repository: "https://github.com/Owner/repo", PullRequest: pr, Head: head,
		Runner:    runnerRecord{Name: "mac", Isolation: "none", Commit: strings.Repeat("a", 40), OnMain: true},
		Server:    serverRecord{Repository: "https://github.com/srv/aprond", Commit: strings.Repeat("b", 40)},
		Started:   started,
		Scenarios: []scenarioRecord{{Path: "handcheck/x.hc", Passed: 3, Failed: failed, Checks: []checkRecord{{Label: "<b>x</b>", Result: "pass"}}}},
		Again:     "make handcheck PR=" + strconv.Itoa(pr), PublishedBy: by}
	b, _ := json.MarshalIndent(r, "", "  ")
	return b
}

// pagesRemote is a bare repository standing for GitHub, whose gh-pages
// has other tools' pages and one earlier run of pull request 5, beside a
// run folder with a bad run.json.
func pagesRemote(t *testing.T) string {
	t.Helper()
	bare := filepath.Join(t.TempDir(), "remote.git")
	pubGit(t, filepath.Dir(bare), "init", "-q", "--bare", "-b", "main", bare)
	seed := t.TempDir()
	write(t, seed, "mockups/index.html", "mockups\n")
	write(t, seed, "index.html", "journal\n")
	mustMkdirAll(t, filepath.Join(seed, "handcheck/pr-5/0123456789ab/20261201-100000-mac"), 0o755)
	mustWriteFile(t, filepath.Join(seed, "handcheck/pr-5/0123456789ab/20261201-100000-mac/run.json"),
		validRun(5, "0123456789ab"+strings.Repeat("c", 28), "2026-12-01T10:00:00-08:00", "someone", 1), 0o644)
	write(t, seed, "handcheck/pr-5/0123456789ab/20261202-100000-mac/run.json", `{"version":1,"evil":"<script>"}`)
	pubGit(t, seed, "init", "-q", "-b", "gh-pages")
	pubGit(t, seed, "add", ".")
	pubGit(t, seed, "commit", "-q", "-m", "site")
	pubGit(t, seed, "push", "-q", bare, "gh-pages")
	return bare
}

// remoteTree lists the remote gh-pages' files.
func remoteTree(t *testing.T, bare string) string {
	return pubGit(t, bare, "ls-tree", "-r", "--name-only", "gh-pages")
}

func remoteFile(t *testing.T, bare, p string) string {
	return pubGit(t, bare, "show", "gh-pages:"+p)
}

func TestPushRunPublishesAndBuildsTheLists(t *testing.T) {
	f := newPubFixture(t)
	bare := pagesRemote(t)
	pubGit(t, f.o.checkout, "remote", "set-url", "origin", bare)
	files := map[string][]byte{"index.html": []byte("page"), "run.json": validRun(7, "36a11a11b205"+strings.Repeat("d", 28), "2026-12-05T11:31:12-08:00", "me", 0), "log.txt": []byte("log")}
	if err := pushRun(f.o.checkout, "origin", 7, "36a11a11b205/20261205-113112-mac", files); err != nil {
		t.Fatal(err)
	}
	tree := remoteTree(t, bare)
	for _, want := range []string{"mockups/index.html", "index.html", "handcheck/index.html", "handcheck/pr-7/index.html",
		"handcheck/pr-7/36a11a11b205/20261205-113112-mac/run.json", "handcheck/pr-5/0123456789ab/20261201-100000-mac/run.json"} {
		if !strings.Contains("\n"+tree+"\n", "\n"+want+"\n") {
			t.Errorf("gh-pages lacks %s:\n%s", want, tree)
		}
	}
	if remoteFile(t, bare, "index.html") != "journal" || remoteFile(t, bare, "mockups/index.html") != "mockups" {
		t.Error("another tool's page changed")
	}
	all := remoteFile(t, bare, "handcheck/index.html")
	for _, want := range []string{`<a href="pr-7/">#7</a>`, `<a href="pr-5/">#5</a>`, "https://github.com/Owner/repo/pull/7", "Content-Security-Policy"} {
		if !strings.Contains(all, want) {
			t.Errorf("handcheck/index.html lacks %q:\n%s", want, all)
		}
	}
	if strings.Index(all, `href="pr-7/"`) > strings.Index(all, `href="pr-5/"`) {
		t.Errorf("the newest run's pull request is not first:\n%s", all)
	}
	pr7 := remoteFile(t, bare, "handcheck/pr-7/index.html")
	if !strings.Contains(pr7, `<a href="36a11a11b205/20261205-113112-mac/">page</a>`) || !strings.Contains(pr7, "@me") {
		t.Errorf("pr-7 list:\n%s", pr7)
	}
	if strings.Contains(all, "evil") || strings.Contains(all, "<script") {
		t.Error("a bad run.json reached the list")
	}

	// The same run again: never replaced.
	err := pushRun(f.o.checkout, "origin", 7, "36a11a11b205/20261205-113112-mac", files)
	if err == nil || !strings.Contains(err.Error(), "already published") {
		t.Errorf("second push: %v", err)
	}
	if wt := pubGit(t, f.o.checkout, "worktree", "list"); strings.Count(wt, "\n") != 0 {
		t.Errorf("worktrees left behind:\n%s", wt)
	}
}

func TestPushRunRetriesALostRace(t *testing.T) {
	f := newPubFixture(t)
	bare := pagesRemote(t)
	pubGit(t, f.o.checkout, "remote", "set-url", "origin", bare)
	t.Cleanup(func() { beforePush = func(int) {} })
	other := t.TempDir()
	beforePush = func(attempt int) {
		if attempt != 1 {
			return
		}
		// Another run publishes first.
		pubGit(t, other, "clone", "-q", "-b", "gh-pages", bare, ".")
		mustMkdirAll(t, filepath.Join(other, "handcheck/pr-8/feedfeedfeed/20261205-120000-mac"), 0o755)
		mustWriteFile(t, filepath.Join(other, "handcheck/pr-8/feedfeedfeed/20261205-120000-mac/run.json"),
			validRun(8, "feedfeedfeed"+strings.Repeat("e", 28), "2026-12-05T12:00:00-08:00", "other", 0), 0o644)
		pubGit(t, other, "add", ".")
		pubGit(t, other, "commit", "-q", "-m", "other run")
		pubGit(t, other, "push", "-q", "origin", "gh-pages")
	}
	files := map[string][]byte{"index.html": []byte("page"), "run.json": validRun(7, "36a11a11b205"+strings.Repeat("d", 28), "2026-12-05T11:31:12-08:00", "me", 0), "log.txt": []byte("log")}
	if err := pushRun(f.o.checkout, "origin", 7, "36a11a11b205/20261205-113112-mac", files); err != nil {
		t.Fatal(err)
	}
	all := remoteFile(t, bare, "handcheck/index.html")
	if !strings.Contains(all, "#7") || !strings.Contains(all, "#8") {
		t.Errorf("a run lost its entry:\n%s", all)
	}
}

func TestPushRunRefusesOddNames(t *testing.T) {
	for _, tc := range []struct{ dir, file string }{
		{"../x/20261205-113112-mac", "index.html"},
		{"36a11a11b205/20261205-113112-pi", "index.html"},
		{"36a11a11b205/20261205-113112-mac", "../../index.html"},
		{"36a11a11b205/20261205-113112-mac", ".nojekyll"},
	} {
		if err := pushRun(t.TempDir(), "origin", 7, tc.dir, map[string][]byte{tc.file: nil}); err == nil || !strings.Contains(err.Error(), "refusing") {
			t.Errorf("%s %s: %v", tc.dir, tc.file, err)
		}
	}
}

func TestReadRunIsStrict(t *testing.T) {
	good := validRun(7, strings.Repeat("d", 40), "2026-12-05T11:31:12-08:00", "me", 0)
	if _, err := readRun(good); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(m map[string]any){
		"unknown field": func(m map[string]any) { m["x"] = 1 },
		"version":       func(m map[string]any) { m["version"] = 2 },
		"repository":    func(m map[string]any) { m["repository"] = "javascript:alert(1)" },
		"head":          func(m map[string]any) { m["head"] = "HEAD" },
		"runner":        func(m map[string]any) { m["runner"].(map[string]any)["name"] = "pi" },
		"again":         func(m map[string]any) { m["again"] = "rm -rf /" },
		"login":         func(m map[string]any) { m["published_by"] = "a b" },
		"started":       func(m map[string]any) { m["started"] = "yesterday" },
		"result": func(m map[string]any) {
			m["scenarios"].([]any)[0].(map[string]any)["checks"].([]any)[0].(map[string]any)["result"] = "<b>"
		},
	} {
		var m map[string]any
		if err := json.Unmarshal(good, &m); err != nil {
			t.Fatal(err)
		}
		mutate(m)
		b, _ := json.Marshal(m)
		if _, err := readRun(b); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestWithLink(t *testing.T) {
	body := "## Hand check: 1 passed, 0 failed\n\n| | |\n|---|---|\n| Tested | x |\n\nScenario `a`\n"
	got := withLink(body, "https://o.github.io/r/handcheck/pr-7/a/b/", strings.Repeat("f", 64))
	want := "## Hand check: 1 passed, 0 failed\n\n| | |\n|---|---|\n| Tested | x |\n\n**[The full report, with the recording](https://o.github.io/r/handcheck/pr-7/a/b/)** · `run.json` sha256 `ffffffffffff…`\n\nScenario `a`\n"
	if got != want {
		t.Errorf("got\n%s", got)
	}
}

// publishFixture is a publishable run whose remote is a local bare
// repository standing for GitHub, with gh, Pages and the comment stubbed.
func publishFixture(t *testing.T) (*pubFixture, string, *string) {
	f := newPubFixture(t)
	bare := pagesRemote(t)
	pubGit(t, f.o.checkout, "remote", "set-url", "origin", bare)
	origURL, origLogin, origServed, origPost, origTerm, origInfo := remoteURLOf, ghLogin, pageServed, postComment, isTerminal, runnerInfo
	origWait, origEvery := servedWait, servedEvery
	t.Cleanup(func() {
		remoteURLOf, ghLogin, pageServed, postComment, isTerminal, runnerInfo = origURL, origLogin, origServed, origPost, origTerm, origInfo
		servedWait, servedEvery = origWait, origEvery
	})
	remoteURLOf = func(string, string, bool) string { return "git@github.com:Owner/repo.git" }
	ghLogin = func() (string, error) { return "Pub-Lisher", nil }
	served := 0
	pageServed = func(string) (int, error) {
		served++
		if served < 2 {
			return 404, nil
		}
		return 200, nil
	}
	servedWait, servedEvery = time.Second, time.Millisecond
	runnerInfo = func(string) string { return "test" }
	posted := new(string)
	postComment = func(n, body string) (string, error) { *posted = body; return "https://github.com/x/pull/7#c", nil }
	f.rep.Path = filepath.Join(t.TempDir(), "index.html")
	return f, bare, posted
}

func TestOfferPublish(t *testing.T) {
	f, bare, posted := publishFixture(t)
	var out strings.Builder
	p := preparePublish(f.o, []*report{f.rep}, nil, &out)
	if p == nil || len(p.reasons) > 0 {
		t.Fatalf("not publishable:\n%s", out.String())
	}
	handled, _, err := offerPublish("yes", "ask", f.o, p, strings.NewReader(""), &out)
	if !handled || err != nil {
		t.Fatalf("%v %v\n%s", handled, err, out.String())
	}
	dest := "handcheck/pr-7/36a11a11b205/20261205-113112-mac/"
	run := remoteFile(t, bare, dest+"run.json")
	if !strings.Contains(run, `"published_by": "Pub-Lisher"`) {
		t.Errorf("run.json:\n%s", run)
	}
	if !strings.Contains(remoteFile(t, bare, dest+"index.html"), "Published by <b>@Pub-Lisher</b>") {
		t.Error("the page does not say who published it")
	}
	if !strings.Contains(*posted, "(https://owner.github.io/repo/"+dest+")") || !strings.Contains(*posted, "## Hand check: 1 passed") {
		t.Errorf("comment:\n%s", *posted)
	}
	local, _ := os.ReadFile(filepath.Join(p.dir, "run.json"))
	if string(local) != run+"\n" && string(local) != run {
		t.Error("the local copy is not what was published")
	}
	if !strings.Contains(out.String(), "pushed:") || !strings.Contains(out.String(), "served") {
		t.Errorf("printed:\n%s", out.String())
	}
}

func TestOfferPublishAsks(t *testing.T) {
	for _, tc := range []struct {
		name, mode, comment, answer string
		terminal, handled, pushed   bool
	}{
		{"no", "no", "ask", "", true, false, false},
		{"ask, no terminal", "ask", "ask", "", false, false, false},
		{"ask, declined", "ask", "ask", "n\n", true, true, false},
		{"ask, declined, COMMENT=yes", "ask", "yes", "\n", true, false, false},
		{"ask, yes", "ask", "ask", "y\n", true, true, true},
		{"yes, COMMENT=no", "yes", "no", "", false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, bare, posted := publishFixture(t)
			isTerminal = func() bool { return tc.terminal }
			var out strings.Builder
			p := preparePublish(f.o, []*report{f.rep}, nil, &out)
			handled, _, err := offerPublish(tc.mode, tc.comment, f.o, p, strings.NewReader(tc.answer), &out)
			if err != nil || handled != tc.handled {
				t.Fatalf("handled %v, err %v\n%s", handled, err, out.String())
			}
			pushed := strings.Contains(remoteTree(t, bare), "handcheck/pr-7/")
			if pushed != tc.pushed {
				t.Errorf("pushed: %v", pushed)
			}
			if (*posted != "") != (tc.pushed && tc.comment != "no") {
				t.Errorf("posted: %q", *posted)
			}
		})
	}
}

func TestOfferPublishYesThatCantIsAnError(t *testing.T) {
	f, _, _ := publishFixture(t)
	f.o.stepMode = true // not publishable
	var out strings.Builder
	p := preparePublish(f.o, []*report{f.rep}, nil, &out)
	if _, _, err := offerPublish("yes", "ask", f.o, p, strings.NewReader(""), &out); !errors.Is(err, errNotPublished) {
		t.Errorf("err %v", err)
	}
	// A page that never comes up: published, no comment, an error under
	// yes; publishing it again posts the comment.
	f, bare, posted := publishFixture(t)
	pageServed = func(string) (int, error) { return 404, nil }
	p = preparePublish(f.o, []*report{f.rep}, nil, &out)
	if _, _, err := offerPublish("yes", "yes", f.o, p, strings.NewReader(""), &out); !errors.Is(err, errNotPosted) || *posted != "" ||
		!strings.Contains(err.Error(), "handcheck publish") {
		t.Errorf("err %v, posted %q", err, *posted)
	}
	if !strings.Contains(remoteTree(t, bare), "handcheck/pr-7/") {
		t.Fatal("not pushed")
	}
	pageServed = func(string) (int, error) { return 200, nil }
	if _, _, err := publishCopy("yes", "ask", f.o.runner, "origin", p.dir, strings.NewReader(""), &out); err != nil || !strings.Contains(*posted, "The full report") {
		t.Fatalf("comment later: %v, posted %q", err, *posted)
	}
	_, _, err := publishCopy("yes", "ask", f.o.runner, "origin", p.dir, strings.NewReader(""), &out)
	if err == nil || !strings.Contains(err.Error(), "comment posted") {
		t.Errorf("a third time: %v", err)
	}
}

func FuzzReadRun(f *testing.F) {
	f.Add(validRun(7, strings.Repeat("d", 40), "2026-12-05T11:31:12-08:00", "me", 0))
	f.Add([]byte(`{"version":1}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		r, err := readRun(b)
		if err == nil && (!repoURLRE.MatchString(r.Repository) || !hex40.MatchString(r.Head) || !runners[r.Runner.Name]) {
			t.Errorf("accepted %q", b)
		}
	})
}

func TestPublishLater(t *testing.T) {
	f, bare, posted := publishFixture(t)
	var out strings.Builder
	p := preparePublish(f.o, []*report{f.rep}, nil, &out)
	if p == nil || len(p.reasons) > 0 {
		t.Fatalf("not publishable:\n%s", out.String())
	}
	t.Chdir(f.o.runner)
	// The run dir (the report's folder) or its publish/ folder.
	if err := run([]string{"publish", "-publish", "yes", filepath.Dir(p.dir)}, strings.NewReader(""), &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if !strings.Contains(remoteTree(t, bare), "handcheck/pr-7/36a11a11b205/") || !strings.Contains(*posted, "The full report") {
		t.Errorf("not published:\n%s", out.String())
	}
	// Again: never replaced.
	err := run([]string{"publish", "-publish", "yes", p.dir}, strings.NewReader(""), &out)
	if !errors.Is(err, errNotPublished) || !strings.Contains(err.Error(), "already published") {
		t.Errorf("again: %v", err)
	}
}

func TestPublishLaterRefusesAnUncheckedCopy(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(t *testing.T, p *publication)
		want   string
	}{
		{"changed", func(t *testing.T, p *publication) {
			mustWriteFile(t, filepath.Join(p.dir, "log.txt"), []byte("edited"), 0o600)
		}, "changed since"},
		{"added", func(t *testing.T, p *publication) {
			mustWriteFile(t, filepath.Join(p.dir, "x.html"), []byte("x"), 0o600)
		}, "was not in the copy"},
		{"missing", func(t *testing.T, p *publication) { os.Remove(filepath.Join(p.dir, "log.txt")) }, "missing"},
		{"refused run", func(t *testing.T, p *publication) { os.Remove(filepath.Join(filepath.Dir(p.dir), manifestName)) }, "not publishable"},
		{"manifest edited", func(t *testing.T, p *publication) {
			mp := filepath.Join(filepath.Dir(p.dir), manifestName)
			b, _ := os.ReadFile(mp)
			mustWriteFile(t, mp, []byte(strings.Replace(string(b), "/handcheck/pr-7/", "/handcheck/pr-8/", 1)), 0o600)
		}, "does not match"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, bare, posted := publishFixture(t)
			var out strings.Builder
			p := preparePublish(f.o, []*report{f.rep}, nil, &out)
			tc.change(t, p)
			_, _, err := publishCopy("yes", "ask", f.o.runner, "origin", p.dir, strings.NewReader(""), &out)
			if !errors.Is(err, errNotPublished) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err %v, want %q", err, tc.want)
			}
			if strings.Contains(remoteTree(t, bare), "handcheck/pr-7/") || *posted != "" {
				t.Error("published anyway")
			}
		})
	}
}

func TestRefusedRunHasNoManifest(t *testing.T) {
	f, _, _ := publishFixture(t)
	f.o.stepMode = true
	var out strings.Builder
	p := preparePublish(f.o, []*report{f.rep}, nil, &out)
	if _, err := os.Stat(filepath.Join(filepath.Dir(p.dir), manifestName)); err == nil {
		t.Error("a refused run has a publish.json")
	}
}

func TestStampPublisher(t *testing.T) {
	files := map[string][]byte{"run.json": validRun(7, strings.Repeat("d", 40), "2026-12-05T11:31:12-08:00", "", 0),
		"index.html": []byte("<p>" + publishedMark + "x</p>")}
	if err := stampPublisher(files, "<b>"); err == nil {
		t.Error("accepted a login that is not one")
	}
	if err := stampPublisher(files, "me"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(files["index.html"]), "Published by <b>@me</b>") || !strings.Contains(string(files["run.json"]), `"published_by": "me"`) {
		t.Errorf("%s", files["index.html"])
	}
	if err := stampPublisher(map[string][]byte{"run.json": files["run.json"], "a.html": []byte("none")}, "me"); err == nil {
		t.Error("a page without its mark was stamped")
	}
}

func TestPushRunRefusesALinkOnPages(t *testing.T) {
	f := newPubFixture(t)
	bare := pagesRemote(t)
	pubGit(t, f.o.checkout, "remote", "set-url", "origin", bare)
	victim := filepath.Join(t.TempDir(), "victim")
	mustWriteFile(t, victim, []byte("keep"), 0o600)
	seed := t.TempDir()
	pubGit(t, seed, "clone", "-q", "-b", "gh-pages", bare, ".")
	for _, link := range []string{filepath.Join(seed, "handcheck", "index.html"), filepath.Join(seed, "mockups", "elsewhere")} {
		if err := os.Symlink(victim, link); err != nil {
			t.Fatal(err)
		}
	}
	pubGit(t, seed, "add", ".")
	pubGit(t, seed, "commit", "-q", "-m", "planted")
	pubGit(t, seed, "push", "-q", "origin", "gh-pages")
	files := map[string][]byte{"index.html": []byte("page"), "run.json": validRun(7, "36a11a11b205"+strings.Repeat("d", 28), "2026-12-05T11:31:12-08:00", "me", 0)}
	err := pushRun(f.o.checkout, "origin", 7, "36a11a11b205/20261205-113112-mac", files)
	if err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("err %v", err)
	}
	if b, _ := os.ReadFile(victim); string(b) != "keep" {
		t.Error("the link was written through")
	}
}

func TestPublishRefusesAnotherRemote(t *testing.T) {
	f, bare, _ := publishFixture(t)
	var out strings.Builder
	p := preparePublish(f.o, []*report{f.rep}, nil, &out)
	remoteURLOf = func(string, string, bool) string { return "git@github.com:Someone/else.git" }
	_, _, err := publishCopy("yes", "no", f.o.runner, "origin", p.dir, strings.NewReader(""), &out)
	if !errors.Is(err, errNotPublished) || !strings.Contains(err.Error(), "does not push") || strings.Contains(remoteTree(t, bare), "pr-7") {
		t.Errorf("err %v", err)
	}
}

func TestPublishShowsTheCommentFirst(t *testing.T) {
	f, _, _ := publishFixture(t)
	isTerminal = func() bool { return true }
	var out strings.Builder
	p := preparePublish(f.o, []*report{f.rep}, nil, &out)
	out.Reset()
	if _, _, err := offerPublish("ask", "ask", f.o, p, strings.NewReader("n\n"), &out); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	c, q := strings.Index(got, "comment: file://"), strings.Index(got, "Publish this report")
	if c < 0 || q < 0 || c > q {
		t.Errorf("the comment is not shown before the question:\n%s", got)
	}
	b, _ := os.ReadFile(filepath.Join(filepath.Dir(p.dir), "comment.md"))
	if !strings.Contains(string(b), "## Hand check") {
		t.Errorf("comment.md: %q", b)
	}
}

func TestUnpublishableNamesAreRefusedEarly(t *testing.T) {
	f, _, _ := publishFixture(t)
	r2 := *f.rep
	r2.relPath = "handcheck/\u65e5\u672c.hc" // no letter of [a-z0-9] left for its page name
	var out strings.Builder
	p := preparePublish(f.o, []*report{f.rep, &r2}, nil, &out)
	if p == nil || !strings.Contains(strings.Join(p.reasons, "\n"), "page name") {
		t.Errorf("publishable:\n%s", out.String())
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(p.dir), manifestName)); err == nil {
		t.Error("a publish.json for a copy the push refuses")
	}
}

func TestPushFailsAtOnceWhenNotARace(t *testing.T) {
	f := newPubFixture(t)
	bare := pagesRemote(t)
	pubGit(t, f.o.checkout, "remote", "set-url", "origin", bare)
	pubGit(t, f.o.checkout, "remote", "set-url", "--push", "origin", filepath.Join(t.TempDir(), "missing.git"))
	start := time.Now()
	err := pushRun(f.o.checkout, "origin", 7, "36a11a11b205/20261205-113112-mac",
		map[string][]byte{"run.json": validRun(7, "36a11a11b205"+strings.Repeat("d", 28), "2026-12-05T11:31:12-08:00", "me", 0)})
	if err == nil || time.Since(start) > 3*time.Second {
		t.Errorf("err %v after %s", err, time.Since(start))
	}
}

func TestListShowsNotRun(t *testing.T) {
	if (listedRun{Passed: 2, NotRun: 1}).Status() != "notrun" || (listedRun{Passed: 2}).Status() != "pass" {
		t.Error("status")
	}
}
