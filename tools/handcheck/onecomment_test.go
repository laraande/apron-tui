package main

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// TestMain keeps every test off GitHub: no comments yet, signed in as
// "tester", and editing is a test's to allow. It names the machine too,
// so that no test depends on the name of the one it runs on, and points
// the private-hosts file at none, so that no test reads the user's, and
// the runner's cache directory at a temporary one, so that no test
// removes a run directory of the user's (TestCloseRunRemovesItsRunDir).
func TestMain(m *testing.M) {
	testBase := filepath.Join(os.TempDir(), "handcheck-test-"+strconv.Itoa(os.Getpid()), "cache")
	handcheckBase = func() (string, error) { return testBase, nil }
	hostName = func() (string, error) { return "hc-testhost.lan", nil }
	noHosts := filepath.Join(os.TempDir(), "handcheck-test-"+strconv.Itoa(os.Getpid()), "private-hosts")
	privateHostsFile = func() string { return noHosts }
	listComments = func(string) ([]ghComment, error) { return nil, nil }
	editComment = func(int64, string) (string, error) { return "", errors.New("editComment not expected") }
	ghLogin = func() (string, error) { return "tester", nil }
	os.Exit(m.Run())
}

// fakeGitHub keeps a pull request's comments, as gh would.
type fakeGitHub struct {
	comments []ghComment
	posts    int
	edits    int
}

func (g *fakeGitHub) install(t *testing.T) {
	origList, origEdit, origPost, origLogin, origRunner := listComments, editComment, postComment, ghLogin, runnerName
	t.Cleanup(func() {
		listComments, editComment, postComment, ghLogin, runnerName = origList, origEdit, origPost, origLogin, origRunner
	})
	ghLogin = func() (string, error) { return "me", nil }
	runnerName = func() string { return "mac" }
	listComments = func(string) ([]ghComment, error) { return append([]ghComment(nil), g.comments...), nil }
	postComment = func(n, body string) (string, error) {
		g.posts++
		id := int64(100 + len(g.comments))
		g.comments = append(g.comments, ghComment{ID: id, Login: "me", Body: body})
		return "https://github.com/o/r/pull/7#issuecomment-" + itoa(id), nil
	}
	editComment = func(id int64, body string) (string, error) {
		g.edits++
		for i := range g.comments {
			if g.comments[i].ID == id {
				g.comments[i].Body = body
				return "https://github.com/o/r/pull/7#issuecomment-" + itoa(id), nil
			}
		}
		return "", errors.New("no such comment")
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

const site = "https://laraande.github.io/apron-tui/handcheck/pr-7/"

const pageURL = "https://laraande.github.io/apron-tui/handcheck/pr-7/36a11a11b205/20261205-113112-mac/"

func entry(commit, started string, passed, failed int, url string) runEntry {
	return runEntry{Commit: commit, Started: started, Passed: passed, Failed: failed, URL: url}
}

func TestSecondRunEditsTheComment(t *testing.T) {
	g := &fakeGitHub{}
	g.install(t)
	first := entry("36a11a11b205", "2026-12-05T11:31:12-08:00", 5, 0, pageURL)
	if _, edited, err := postRun("7", "## Hand check: 5 passed, 0 failed\n", first, site); err != nil || edited {
		t.Fatalf("first run: edited %v, %v", edited, err)
	}
	second := entry("4b22aa00ffee", "2026-12-06T09:00:00-08:00", 4, 1, "")
	url, edited, err := postRun("7", "## Hand check: 4 passed, 1 failed\n", second, site)
	if err != nil || !edited || !strings.HasSuffix(url, "issuecomment-100") {
		t.Fatalf("second run: %q edited %v, %v", url, edited, err)
	}
	if g.posts != 1 || g.edits != 1 || len(g.comments) != 1 {
		t.Fatalf("posts %d, edits %d, comments %d", g.posts, g.edits, len(g.comments))
	}
	body := g.comments[0].Body
	for _, want := range []string{
		"<!-- handcheck:mac -->\n",
		"## Hand check: 4 passed, 1 failed",
		"### Earlier runs",
		"- `36a11a11b205` · 2026-12-05 11:31 -08:00 · ✓ 5 passed · [the report](" + pageURL + ")",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the comment lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "5 passed, 0 failed\n") {
		t.Error("the first run's report is still in the comment")
	}
	// A third run lists both, newest first; an unpublished one says so.
	third := entry("5c33bb11aaaa", "2026-12-07T10:00:00-08:00", 5, 0, "")
	if _, _, err := postRun("7", "## third\n", third, site); err != nil {
		t.Fatal(err)
	}
	body = g.comments[0].Body
	i, j := strings.Index(body, "`4b22aa00ffee`"), strings.Index(body, "`36a11a11b205`")
	if i < 0 || j < 0 || i > j {
		t.Errorf("earlier runs not newest first:\n%s", body)
	}
	if !strings.Contains(body, "`4b22aa00ffee` · 2026-12-06 09:00 -08:00 · ✗ 4 passed, 1 failed · not published") {
		t.Errorf("the unpublished run's line:\n%s", body)
	}
}

func TestPublishingAPostedRunReplacesItsLine(t *testing.T) {
	g := &fakeGitHub{}
	g.install(t)
	run := entry("36a11a11b205", "2026-12-05T11:31:12-08:00", 5, 0, "")
	if _, _, err := postRun("7", "## posted\n", run, site); err != nil {
		t.Fatal(err)
	}
	run.URL = pageURL
	if _, _, err := postRun("7", "## published\n", run, site); err != nil {
		t.Fatal(err)
	}
	if body := g.comments[0].Body; strings.Contains(body, "Earlier runs") {
		t.Errorf("the same run is listed twice:\n%s", body)
	}
}

func TestOnlyOwnMarkedComment(t *testing.T) {
	g := &fakeGitHub{comments: []ghComment{
		{ID: 1, Login: "someone-else", Body: "<!-- handcheck:mac -->\nnot mine"},
		{ID: 2, Login: "me", Body: "a comment of mine, unmarked"},
		{ID: 3, Login: "me", Body: "<!-- handcheck:pi -->\nanother runner's"},
		{ID: 4, Login: "me", Body: "quoted: <!-- handcheck:mac -->\n"},
	}}
	g.install(t)
	if _, edited, err := postRun("7", "## r\n", entry("36a11a11b205", "2026-12-05T11:31:12-08:00", 1, 0, ""), site); err != nil || edited {
		t.Fatalf("edited %v, %v", edited, err)
	}
	if g.posts != 1 {
		t.Errorf("posts %d", g.posts)
	}
	for _, c := range g.comments[:4] {
		if strings.Contains(c.Body, "## r") {
			t.Errorf("comment %d was edited", c.ID)
		}
	}
}

func TestUnreadableCommentsPostNothing(t *testing.T) {
	g := &fakeGitHub{}
	g.install(t)
	listComments = func(string) ([]ghComment, error) { return nil, errors.New("gh: offline") }
	if _, _, err := postRun("7", "## r\n", entry("36a11a11b205", "2026-12-05T11:31:12-08:00", 1, 0, ""), site); err == nil || g.posts != 0 {
		t.Errorf("posted %d, err %v", g.posts, err)
	}
}

// The earlier runs come from the comment's data, checked, never as text:
// a comment edited to carry markup or odd links keeps none of it.
func TestEarlierRunsAreChecked(t *testing.T) {
	data := func(js string) string {
		return "<!-- handcheck:mac -->\n<!-- handcheck-runs:" + base64.RawURLEncoding.EncodeToString([]byte(js)) + " -->\n"
	}
	for name, js := range map[string]string{
		"html commit": `[{"commit":"<img src=x>","started":"2026-12-05T11:31:12-08:00"}]`,
		"other site":  `[{"commit":"36a11a11b205","started":"2026-12-05T11:31:12-08:00","url":"https://evil.example/x"}]`,
		"link markup": `[{"commit":"36a11a11b205","started":"2026-12-05T11:31:12-08:00","url":"` + pageURL + `) [x](https://evil.example"}]`,
		"odd time":    `[{"commit":"36a11a11b205","started":"<b>now</b>"}]`,
		"negative":    `[{"commit":"36a11a11b205","started":"2026-12-05T11:31:12-08:00","passed":-1}]`,
	} {
		if got := earlierRuns(data(js), site); len(got) != 0 {
			t.Errorf("%s: kept %+v", name, got)
		}
	}
	if got := earlierRuns(data(`[{"commit":"36a11a11b205","started":"2026-12-05T11:31:12-08:00","passed":3,"url":"`+pageURL+`"}]`), site); len(got) != 1 {
		t.Errorf("a good entry dropped")
	}
	if earlierRuns("<!-- handcheck-runs:!!! -->", site) != nil {
		t.Error("bad base64 read")
	}
}

func TestEarlierRunsCapped(t *testing.T) {
	var before []runEntry
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 50; i++ {
		before = append(before, entry("36a11a11b205", start.Add(time.Duration(i)*time.Hour).Format(time.RFC3339), 1, 0, ""))
	}
	body := oneComment("## r\n", entry("4b22aa00ffee", "2026-12-07T10:00:00Z", 1, 0, ""), before)
	if n := len(earlierRuns(body, site)); n != maxEarlier+1 {
		t.Errorf("%d runs kept, want %d", n, maxEarlier+1)
	}
	if n := strings.Count(body, "\n- `36a11a11b205`"); n != maxEarlier {
		t.Errorf("%d earlier lines, want %d", n, maxEarlier)
	}
}

func TestRunWithoutCommitPostsAlone(t *testing.T) {
	g := &fakeGitHub{comments: []ghComment{{ID: 9, Login: "me", Body: "<!-- handcheck:mac -->\nold"}}}
	g.install(t)
	if _, edited, err := postRun("7", "## r\n", runEntry{Started: "2026-12-05T11:31:12-08:00"}, site); err != nil || edited || g.posts != 1 {
		t.Errorf("edited %v, posts %d, %v", edited, g.posts, err)
	}
}

func TestOtherSitesLinkDropped(t *testing.T) {
	other := "https://someone.github.io/apron-tui/handcheck/pr-7/36a11a11b205/20261205-113112-mac/"
	body := oneComment("## r\n", entry("4b22aa00ffee", "2026-12-07T10:00:00Z", 1, 0, ""),
		[]runEntry{entry("36a11a11b205", "2026-12-05T11:31:12-08:00", 1, 0, other)})
	if got := earlierRuns(body, site); len(got) != 1 {
		t.Errorf("kept %+v", got)
	}
	if got := earlierRuns(body, ""); len(got) != 1 {
		t.Errorf("unknown site: kept %+v (only runs without a page)", got)
	}
	g := &fakeGitHub{}
	g.install(t)
	pr70 := "https://laraande.github.io/apron-tui/handcheck/pr-70/36a11a11b205/20261205-113112-mac/"
	if len(earlierRuns(oneComment("## r\n", entry("4b22aa00ffee", "2026-12-07T10:00:00Z", 1, 0, ""),
		[]runEntry{entry("36a11a11b205", "2026-12-05T11:31:12-08:00", 1, 0, pr70)}), site)) != 1 {
		t.Error("pull request 70's page kept on 7's comment")
	}
	if prSite("https://github.com/laraande/apron-tui", 7) != site {
		t.Errorf("prSite: %q", prSite("https://github.com/laraande/apron-tui", 7))
	}
	// The run itself, linking elsewhere: listed, unlinked, in the
	// runner's comment (never a second one).
	if _, _, err := postRun("7", "## r\n", entry("36a11a11b205", "2026-12-05T11:31:12-08:00", 1, 0, other), site); err != nil {
		t.Fatal(err)
	}
	if runs := earlierRuns(g.comments[0].Body, site); len(runs) != 1 || runs[0].URL != "" {
		t.Errorf("runs %+v", runs)
	}
	if !strings.HasPrefix(g.comments[0].Body, "<!-- handcheck:mac -->\n") {
		t.Error("posted without the marker")
	}
}

func TestCRLFCommentStillFound(t *testing.T) {
	g := &fakeGitHub{}
	g.install(t)
	if _, _, err := postRun("7", "## one\n", entry("36a11a11b205", "2026-12-05T11:31:12-08:00", 1, 0, pageURL), site); err != nil {
		t.Fatal(err)
	}
	g.comments[0].Body = strings.ReplaceAll(g.comments[0].Body, "\n", "\r\n")
	if _, edited, err := postRun("7", "## two\n", entry("4b22aa00ffee", "2026-12-06T09:00:00-08:00", 1, 0, ""), site); err != nil || !edited || g.posts != 1 {
		t.Fatalf("edited %v, posts %d, %v", edited, g.posts, err)
	}
	if !strings.Contains(g.comments[0].Body, "`36a11a11b205`") {
		t.Error("the earlier run was lost")
	}
}

func TestCommentStaysUnderGitHubsLimit(t *testing.T) {
	report := strings.Repeat("x", maxComment+200) + "\n" // a report at its cap, with the link line
	var before []runEntry
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < maxEarlier; i++ {
		before = append(before, entry("36a11a11b205", start.Add(time.Duration(i)*time.Hour).Format(time.RFC3339), 1, 0, pageURL))
	}
	body := oneComment(report, entry("4b22aa00ffee", "2026-12-07T10:00:00Z", 1, 0, pageURL), before)
	if n := utf8.RuneCountInString(body); n > maxBody {
		t.Errorf("%d characters", n)
	}
	if n := len(earlierRuns(body, site)); n < 2 {
		t.Errorf("only %d runs kept", n)
	}
}

// The same run, posted and then published, gets the same summary both
// ways, so its line is replaced, not doubled.
func TestEntriesMatchAcrossPaths(t *testing.T) {
	f, _, _ := publishFixture(t)
	var out strings.Builder
	p := preparePublish(f.o, []*report{f.rep}, nil, &out)
	if p == nil || len(p.reasons) > 0 {
		t.Fatalf("not publishable:\n%s", out.String())
	}
	rec, err := readRun(p.files["run.json"])
	if err != nil {
		t.Fatal(err)
	}
	a, b := reportEntry([]*report{f.rep}, nil), recordEntry(rec, "")
	if a != b || !a.valid() {
		t.Errorf("posted %+v, published %+v", a, b)
	}
}
