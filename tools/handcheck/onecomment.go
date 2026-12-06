package main

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// A runner keeps one comment per pull request and edits it on each run:
// the latest run's report on top, the earlier runs as a line each. The
// comment is the signed-in user's, found by a hidden marker naming the
// runner; the earlier runs are kept in it as data (base64 JSON in an
// HTML comment) and drawn again from that data, never copied as text.

// maxEarlier caps the earlier runs a comment lists; maxBody is GitHub's
// limit on a comment (65536 characters), less a margin: the oldest runs
// are left out to stay under it.
const (
	maxEarlier = 20
	maxBody    = 65000
)

// runEntry is one run in a comment's list.
type runEntry struct {
	Commit  string `json:"commit"`  // 12 hex digits
	Started string `json:"started"` // RFC 3339, as run.json has it
	Passed  int    `json:"passed"`
	Failed  int    `json:"failed"`
	NotRun  int    `json:"not_run"`
	URL     string `json:"url,omitempty"` // the published page, if it was published
}

var (
	entryCommit = regexp.MustCompile(`^[0-9a-f]{12}$`)
	entryURL    = regexp.MustCompile(`^https://[a-z0-9-]{1,39}\.github\.io/[A-Za-z0-9._-]{1,100}/handcheck/pr-[1-9][0-9]{0,6}/[0-9a-f]{12}/[0-9]{8}-[0-9]{6}-[a-z]{1,10}/$`)
	runsData    = regexp.MustCompile(`(?m)^<!-- handcheck-runs:([A-Za-z0-9_-]*) -->$`)
)

// prSite is where pull request pr's published runs are, on the Pages of
// repository (https://github.com/owner/name; "": unknown).
func prSite(repository string, pr int) string {
	if repository == "" || repository == "https://github.com/" {
		return ""
	}
	return strings.TrimSuffix(pagesURL(repository, pr, ""), "/") // ends …/pr-7/: never …/pr-70/
}

// validFor: valid, and its page (if any) one of site's.
func (e runEntry) validFor(site string) bool {
	return e.valid() && (e.URL == "" || site != "" && strings.HasPrefix(e.URL, site))
}

func (e runEntry) valid() bool {
	ok := func(n int) bool { return n >= 0 && n < 100000 }
	return entryCommit.MatchString(e.Commit) && validTime(e.Started) &&
		ok(e.Passed) && ok(e.Failed) && ok(e.NotRun) && (e.URL == "" || entryURL.MatchString(e.URL))
}

func validTime(s string) bool {
	_, err := time.Parse(time.RFC3339, s)
	return err == nil && len(s) <= 40
}

// line draws an earlier run: from its checked fields only.
func (e runEntry) line() string {
	res := fmt.Sprintf("%s %d passed", map[bool]string{true: "✓", false: "✗"}[e.Failed == 0 && e.NotRun == 0], e.Passed)
	if e.Failed > 0 {
		res += fmt.Sprintf(", %d failed", e.Failed)
	}
	if e.NotRun > 0 {
		res += fmt.Sprintf(", %d not run", e.NotRun)
	}
	where := "not published: its report is in this comment's edit history"
	if e.URL != "" {
		where = "[the report](" + e.URL + ")"
	}
	t, _ := time.Parse(time.RFC3339, e.Started)
	return fmt.Sprintf("- `%s` · %s · %s · %s\n", e.Commit, t.Format("2006-01-02 15:04 -07:00"), res, where)
}

// commentMarker is the first line of a runner's comment.
func commentMarker() string {
	name := runnerName()
	if name == "" {
		name = "local"
	}
	return "<!-- handcheck:" + name + " -->"
}

// earlierRuns reads the runs a comment lists, newest first. What can't be
// read, isn't valid, or links outside site is left out.
func earlierRuns(body, site string) []runEntry {
	m := runsData.FindStringSubmatch(strings.ReplaceAll(body, "\r\n", "\n"))
	if m == nil {
		return nil
	}
	b, err := base64.RawURLEncoding.DecodeString(m[1])
	if err != nil {
		return nil
	}
	var all []runEntry
	if json.Unmarshal(b, &all) != nil {
		return nil
	}
	var out []runEntry
	for _, e := range all {
		if e.validFor(site) {
			out = append(out, e)
		}
	}
	return out
}

// oneComment is the runner's comment for a run: the marker, the runs as
// data, the run's report, and the earlier runs. The same run listed
// before (posted, then published) is replaced, not listed twice.
func oneComment(report string, run runEntry, before []runEntry) string {
	runs := []runEntry{run}
	for _, e := range before {
		if e.Commit == run.Commit && e.Started == run.Started {
			continue
		}
		if len(runs) > maxEarlier {
			break
		}
		runs = append(runs, e)
	}
	for {
		body := drawComment(report, runs)
		if utf8.RuneCountInString(body) <= maxBody || len(runs) == 1 {
			return body
		}
		runs = runs[:len(runs)-1]
	}
}

func drawComment(report string, runs []runEntry) string {
	data, _ := json.Marshal(runs)
	var b strings.Builder
	b.WriteString(commentMarker() + "\n")
	b.WriteString("<!-- handcheck-runs:" + base64.RawURLEncoding.EncodeToString(data) + " -->\n")
	b.WriteString(report)
	if len(runs) > 1 {
		b.WriteString("\n### Earlier runs\n\n")
		for _, e := range runs[1:] {
			b.WriteString(e.line())
		}
	}
	return b.String()
}

// ghComment is a comment as findComments reads it.
type ghComment struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
	Body  string `json:"body"`
}

// listComments lists pull request n's comments. Tests replace it.
var listComments = func(n string) ([]ghComment, error) {
	cmd := exec.Command("gh", "api", "--paginate", "repos/{owner}/{repo}/issues/"+n+"/comments",
		"--jq", ".[] | {id, login: .user.login, body}")
	cmd.Env = cleanGitEnv(os.Environ())
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("gh api (the pull request's comments): %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	var cs []ghComment
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 1<<16), 1<<22)
	for sc.Scan() {
		var c ghComment
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			return nil, fmt.Errorf("gh api (the pull request's comments): %v", err)
		}
		cs = append(cs, c)
	}
	return cs, sc.Err()
}

// editComment replaces comment id's body. Tests replace it.
var editComment = func(id int64, body string) (string, error) {
	in, err := json.Marshal(map[string]string{"body": body})
	if err != nil {
		return "", err
	}
	cmd := exec.Command("gh", "api", "-X", "PATCH", "repos/{owner}/{repo}/issues/comments/"+strconv.FormatInt(id, 10),
		"--input", "-", "--jq", ".html_url")
	cmd.Stdin = bytes.NewReader(in)
	cmd.Env = cleanGitEnv(os.Environ())
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("gh api (edit the comment): %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), nil
}

// ownComment is the newest comment on pull request n that the signed-in
// user wrote and that starts with this runner's marker (nil: none).
func ownComment(n string) (*ghComment, error) {
	login, err := ghLogin()
	if err != nil {
		return nil, err
	}
	cs, err := listComments(n)
	if err != nil {
		return nil, err
	}
	var found *ghComment
	for i := range cs {
		c := &cs[i]
		// A comment saved from the web may have \r\n line ends.
		if strings.EqualFold(c.Login, login) && strings.HasPrefix(strings.ReplaceAll(c.Body, "\r\n", "\n"), commentMarker()+"\n") && (found == nil || c.ID > found.ID) {
			found = c
		}
	}
	return found, nil
}

// postRun leaves a run's report on pull request n: it edits the runner's
// comment, or posts it if there is none. If the comments can't be read,
// nothing is posted (a second comment is what this avoids). site is where
// the pull request's runs are published (prSite); links elsewhere are
// dropped.
func postRun(n, report string, run runEntry, site string) (url string, edited bool, err error) {
	if run.valid() && !run.validFor(site) {
		run.URL = "" // a page this pull request's site doesn't hold isn't linked
	}
	if !run.valid() {
		// Not a run to list (no commit): a comment of its own, as before.
		url, err := postComment(n, report)
		return url, false, err
	}
	c, err := ownComment(n)
	if err != nil {
		return "", false, err
	}
	if c == nil {
		url, err := postComment(n, oneComment(report, run, nil))
		return url, false, err
	}
	url, err = editComment(c.ID, oneComment(report, run, earlierRuns(c.Body, site)))
	return url, true, err
}

// reportEntry is a run's summary, from its reports.
func reportEntry(reps []*report, broken []scenarioErr) runEntry {
	e := runEntry{Failed: len(broken)}
	for _, r := range reps {
		e.Passed, e.Failed, e.NotRun = e.Passed+r.Passed, e.Failed+r.Failed, e.NotRun+r.NotRun
	}
	if len(reps) > 0 {
		e.Commit, e.Started = short12(reps[0].Commit), reps[0].start.Format(time.RFC3339)
	}
	return e
}

// recordEntry is a published run's summary, from its run.json.
func recordEntry(rec *runRecord, url string) runEntry {
	e := runEntry{Commit: short12(rec.Head), Started: rec.Started, URL: url}
	for _, s := range rec.Scenarios {
		e.Passed, e.Failed, e.NotRun = e.Passed+s.Passed, e.Failed+s.Failed, e.NotRun+s.NotRun
		if s.Error != "" {
			e.Failed++
		}
	}
	return e
}

func short12(commit string) string {
	if len(commit) < 12 {
		return commit
	}
	return commit[:12]
}

// posted says what postRun did.
func posted(url string, edited bool) string {
	if edited {
		return "edited: " + url
	}
	return "posted: " + url
}
