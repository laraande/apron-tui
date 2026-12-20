package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Publishing a run's copy to this repository's Pages (docs/HANDCHECK.md,
// "What a report is tied to"): the run goes to
// handcheck/pr-<n>/<commit>/<time>-<runner>/ on gh-pages, and the lists
// handcheck/pr-<n>/ and handcheck/ are built again from every run.json
// there. The push is the developer's own, with git's credentials; only
// handcheck/ is ever changed, and a published run is never replaced.

const pagesBranch = "gh-pages"

var (
	repoURLRE  = regexp.MustCompile(`^https://github\.com/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	loginRE    = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,37}[A-Za-z0-9])?$`)
	hex64      = regexp.MustCompile(`^[0-9a-f]{64}$`)
	againRE    = regexp.MustCompile(`^make handcheck PR=[1-9][0-9]{0,6}$`)
	runDirRE   = regexp.MustCompile(`^[0-9a-f]{12}/[0-9]{8}-[0-9]{6}-(mac)$`)
	pageNameRE = regexp.MustCompile(`^(index\.html|run\.json|log\.txt|[0-9]{1,3}-[a-z0-9._-]{1,80}\.html)$`)
	runners    = map[string]bool{"mac": true}
	results    = map[string]bool{"pass": true, "fail": true, "notrun": true}
)

// readRun reads a run.json strictly: every field of its kind, no other
// field, the values from fixed lists or shapes. Its text fields (labels,
// paths, errors) are text from a pull request, never shown on the lists.
func readRun(b []byte) (*runRecord, error) {
	if len(b) > 1<<20 {
		return nil, errors.New("run.json is over 1 MiB")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	var r runRecord
	if err := d.Decode(&r); err != nil {
		return nil, fmt.Errorf("run.json: %w", err)
	}
	if d.More() {
		return nil, errors.New("run.json: more than one value")
	}
	bad := func(what string) (*runRecord, error) { return nil, fmt.Errorf("run.json: bad %s", what) }
	switch {
	case r.Version != 1:
		return bad("version")
	case !repoURLRE.MatchString(r.Repository):
		return bad("repository")
	case r.PullRequest < 1 || r.PullRequest > 9999999:
		return bad("pull_request")
	case !hex40.MatchString(r.Head):
		return bad("head")
	case !runners[r.Runner.Name] || r.Runner.Isolation != "none" && r.Runner.Isolation != "container":
		return bad("runner")
	case !hex40.MatchString(r.Runner.Commit):
		return bad("runner commit")
	case r.Server.Repository != "" && !repoURLRE.MatchString(r.Server.Repository) || !hex40.MatchString(r.Server.Commit):
		return bad("server")
	case !againRE.MatchString(r.Again) || r.Again != "make handcheck PR="+strconv.Itoa(r.PullRequest):
		return bad("again")
	case r.PublishedBy != "" && !loginRE.MatchString(r.PublishedBy):
		return bad("published_by")
	case r.Redacted.Secrets < 0 || r.Redacted.Paths < 0 || len(r.Scenarios) == 0 || len(r.Scenarios) > 1000:
		return bad("counts")
	}
	if _, err := time.Parse(time.RFC3339, r.Started); err != nil {
		return bad("started")
	}
	for _, sc := range r.Scenarios {
		if sc.SHA256 != "" && !hex64.MatchString(sc.SHA256) || sc.Passed < 0 || sc.Failed < 0 || sc.NotRun < 0 || len(sc.Checks) > 10000 {
			return bad("scenario")
		}
		for _, c := range sc.Checks {
			if !results[c.Result] {
				return bad("result")
			}
		}
	}
	return &r, nil
}

// totals are a run's results, summed over its scenarios (one that could
// not run counts as failed).
func (r *runRecord) totals() (passed, failed, notRun int) {
	for _, sc := range r.Scenarios {
		passed, failed, notRun = passed+sc.Passed, failed+sc.Failed, notRun+sc.NotRun
		if sc.Error != "" {
			failed++
		}
	}
	return
}

// checkOwnRun is the publish step's check of the run.json it is about to
// publish against its own inputs: the pull request, the commit built and
// this runner's name.
func checkOwnRun(b []byte, pr int, head, runner, login string) error {
	r, err := readRun(b)
	if err != nil {
		return err
	}
	if r.PullRequest != pr || r.Head != head || r.Runner.Name != runner || r.PublishedBy != login {
		return errors.New("run.json does not match the run being published")
	}
	return nil
}

// ghLogin is the GitHub login gh is signed in as. Tests replace it.
var ghLogin = func() (string, error) {
	cmd := exec.Command("gh", "api", "user", "--jq", ".login")
	cmd.Env = cleanGitEnv(os.Environ())
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("gh api user: %w", err)
	}
	l := strings.TrimSpace(string(out))
	if !loginRE.MatchString(l) {
		return "", fmt.Errorf("gh api user: %q is not a login", l)
	}
	return l, nil
}

// pageServed reports the HTTP status of a URL. Tests replace it.
var pageServed = func(url string) (int, error) {
	c := &http.Client{Timeout: 20 * time.Second}
	resp, err := c.Get(url)
	if err != nil {
		return 0, err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20)) // only the status matters
	resp.Body.Close()
	return resp.StatusCode, nil
}

// waitServed waits for Pages to serve url (its deploy takes a minute or
// two), up to max.
func waitServed(url string, max, every time.Duration) error {
	end := time.Now().Add(max)
	for {
		code, err := pageServed(url)
		if err == nil && code == http.StatusOK {
			return nil
		}
		if time.Now().After(end) {
			if err != nil {
				return fmt.Errorf("%s is not served after %s: %w", url, max, err)
			}
			return fmt.Errorf("%s is not served after %s (HTTP %d)", url, max, code)
		}
		time.Sleep(every)
	}
}

// beforePush runs in each attempt just before the push. Tests use it to
// lose a race.
var beforePush = func(attempt int) {}

// pushRun publishes files as handcheck/pr-<pr>/<runDir>/ on the remote's
// gh-pages, from a worktree of its own in the runner's checkout, and
// rebuilds the two lists. A push that loses a race fetches the tip and
// tries again, so runs published together keep each other's entries.
func pushRun(checkout, remote string, pr int, runDir string, files map[string][]byte) error {
	if !runDirRE.MatchString(runDir) {
		return fmt.Errorf("refusing the run folder %q", runDir)
	}
	for name := range files {
		if !pageNameRE.MatchString(name) {
			return fmt.Errorf("refusing the file name %q", name)
		}
	}
	dest := path.Join("handcheck", "pr-"+strconv.Itoa(pr), runDir)
	ref := "refs/handcheck/" + pagesBranch
	var last error
	for attempt := 1; attempt <= 5; attempt++ {
		if attempt > 1 {
			time.Sleep(time.Duration(attempt) * time.Second)
		}
		done, err := pushAttempt(checkout, remote, ref, dest, pr, files, attempt)
		if done || err == nil {
			return err
		}
		last = err
	}
	return fmt.Errorf("could not push %s: %w", pagesBranch, last)
}

// pushAttempt is one try. done: the error is final (no retry helps).
func pushAttempt(checkout, remote, ref, dest string, pr int, files map[string][]byte, attempt int) (done bool, err error) {
	if _, err := git(checkout, "fetch", "--quiet", "--no-tags", "--end-of-options", remote, "+refs/heads/"+pagesBranch+":"+ref); err != nil {
		return true, fmt.Errorf("fetching %s from %s: %w", pagesBranch, remote, err)
	}
	// Only regular files: a link checked out anywhere (a "HandCheck" link
	// is handcheck/ on the Mac) would make the writes below land outside
	// the worktree.
	tree, err := git(checkout, "ls-tree", "-r", "-z", "--end-of-options", ref)
	if err != nil {
		return true, err
	}
	for _, e := range strings.Split(tree, "\x00") {
		if e != "" && !strings.HasPrefix(e, "100644 blob ") && !strings.HasPrefix(e, "100755 blob ") {
			_, name, _ := strings.Cut(e, "\t")
			return true, fmt.Errorf("%s on %s is not a regular file; refusing to publish", name, pagesBranch)
		}
	}
	tmp, err := os.MkdirTemp("", "handcheck-pages-")
	if err != nil {
		return true, err
	}
	site := filepath.Join(tmp, "site")
	defer func() {
		// Best effort: the worktree may already be gone.
		_, _ = git(checkout, "worktree", "remove", "--force", site)
		os.RemoveAll(tmp)
		_, _ = git(checkout, "worktree", "prune")
	}()
	if _, err := git(checkout, "worktree", "add", "--quiet", "--detach", site, ref); err != nil {
		return true, err
	}
	dir := filepath.Join(site, filepath.FromSlash(dest))
	if _, err := os.Lstat(dir); err == nil {
		return true, fmt.Errorf("%s is already published; a published run is never replaced", dest)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return true, err
	}
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			return true, err
		}
	}
	if err := writeLists(site, pr); err != nil {
		return true, err
	}
	if _, err := git(site, "add", "--all", "--", "handcheck"); err != nil {
		return true, err
	}
	// Only handcheck/ changes: the rest of the site is other tools'.
	changed, err := git(site, "diff", "--cached", "--name-only", "-z")
	if err != nil {
		return true, err
	}
	for _, f := range strings.Split(changed, "\x00") {
		if f != "" && !strings.HasPrefix(f, "handcheck/") {
			return true, fmt.Errorf("refusing to change %s on %s", f, pagesBranch)
		}
	}
	if _, err := git(site, "commit", "--quiet", "--no-verify", "-m", "handcheck: publish "+dest); err != nil {
		return true, err
	}
	beforePush(attempt)
	if err := gitPush(site, remote); err != nil {
		if strings.Contains(err.Error(), "fetch first") || strings.Contains(err.Error(), "non-fast-forward") {
			return false, err // another push landed first: fetch and try again
		}
		return true, err
	}
	return true, nil
}

// listedRun is one published run, read back from gh-pages for the lists.
type listedRun struct {
	Dir, Time, Commit, Runner, PublishedBy string
	Passed, Failed, NotRun                 int
	started                                time.Time
	repo                                   string
}

func (l listedRun) Status() string {
	switch {
	case l.Failed > 0:
		return "fail"
	case l.NotRun > 0:
		return "notrun"
	}
	return "pass"
}

// readRuns reads the runs of one pull request on the site; a run whose
// run.json is missing, unreadable or doesn't match its folder is left
// out (the lists treat the site's files as untrusted).
func readRuns(site string, pr int) []listedRun {
	base := filepath.Join(site, "handcheck", "pr-"+strconv.Itoa(pr))
	var out []listedRun
	commits, _ := os.ReadDir(base)
	for _, c := range commits {
		if !c.IsDir() {
			continue
		}
		runs, _ := os.ReadDir(filepath.Join(base, c.Name()))
		for _, d := range runs {
			if !d.IsDir() {
				continue
			}
			dir := c.Name() + "/" + d.Name()
			if !runDirRE.MatchString(dir) {
				continue
			}
			b, err := readRegular(filepath.Join(base, c.Name(), d.Name(), "run.json"))
			if err != nil {
				continue
			}
			r, err := readRun(b)
			if err != nil || r.PullRequest != pr || r.Head[:12] != c.Name() || !strings.HasSuffix(d.Name(), "-"+r.Runner.Name) {
				continue
			}
			t, _ := time.Parse(time.RFC3339, r.Started)
			p, f, n := r.totals()
			out = append(out, listedRun{Dir: dir + "/", Time: t.Format("2006-01-02 15:04 -07:00"), Commit: c.Name(),
				Runner: r.Runner.Name, PublishedBy: r.PublishedBy, Passed: p, Failed: f, NotRun: n, started: t, repo: r.Repository})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].started.After(out[j].started) })
	return out
}

// readRegular reads a regular file (never through a link) of up to 1 MiB.
func readRegular(p string) ([]byte, error) {
	fi, err := os.Lstat(p)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > 1<<20 {
		return nil, fmt.Errorf("%s: not a regular file of up to 1 MiB", p)
	}
	return os.ReadFile(p)
}

var prDirRE = regexp.MustCompile(`^pr-([1-9][0-9]{0,6})$`)

// writeLists writes handcheck/pr-<pr>/index.html and handcheck/index.html
// from the runs on the site.
func writeLists(site string, pr int) error {
	runs := readRuns(site, pr)
	var b bytes.Buffer
	if err := prListPage.Execute(&b, map[string]any{"PR": pr, "Runs": runs, "Crumbs": crumbsHTML(prListCrumbs(strconv.Itoa(pr)))}); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(site, "handcheck", "pr-"+strconv.Itoa(pr), "index.html"), b.Bytes(), 0o644); err != nil {
		return err
	}
	type prRow struct {
		PR     int
		Latest listedRun
		Runs   int
		GitHub string
	}
	var rows []prRow
	entries, _ := os.ReadDir(filepath.Join(site, "handcheck"))
	for _, e := range entries {
		m := prDirRE.FindStringSubmatch(e.Name())
		if m == nil || !e.IsDir() {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		rs := readRuns(site, n)
		if len(rs) == 0 {
			continue
		}
		row := prRow{PR: n, Latest: rs[0], Runs: len(rs)}
		if repoURLRE.MatchString(rs[0].repo) {
			row.GitHub = rs[0].repo + "/pull/" + strconv.Itoa(n)
		}
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Latest.started.After(rows[j].Latest.started) })
	b.Reset()
	if err := allListPage.Execute(&b, map[string]any{"Rows": rows, "Crumbs": crumbsHTML(allListCrumbs())}); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(site, "handcheck", "index.html"), b.Bytes(), 0o644)
}

// listPolicy: the lists run no script and load nothing.
const listPolicy = `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'">`

const listStyle = `<style>body{font:15px/1.45 system-ui,sans-serif;margin:24px;color:#222}
table{border-collapse:collapse;font-size:14px}th,td{border-bottom:1px solid #ddd;padding:5px 14px 5px 0;text-align:left}
code{font-size:13px}.pass{color:#1a7f37}.fail{color:#cf222e}.notrun{color:#9a6700}.meta{color:#555;font-size:13px}` + crumbsCSS + `</style>`

var prListPage = template.Must(template.New("prlist").Parse(`<!DOCTYPE html>
<html lang="en"><head>` + listPolicy + `<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>hand checks of pull request #{{.PR}}</title>` + listStyle + `</head><body>
{{.Crumbs}}
<h1>Hand checks of pull request #{{.PR}}</h1>
<p class="meta">Newest first. Each run is tied to the commit it built: a later push is not checked until someone runs it again. <a href="../">All pull requests</a></p>
<table><tr><th>Run</th><th>Commit</th><th>Runner</th><th>Published by</th><th>Result</th><th></th></tr>
{{range .Runs}}<tr><td>{{.Time}}</td><td><code>{{.Commit}}</code></td><td>{{.Runner}}</td><td>{{if .PublishedBy}}@{{.PublishedBy}}{{end}}</td><td class="{{.Status}}">{{if eq .Status "pass"}}✓{{else}}✗{{end}} {{.Passed}} passed{{if .Failed}}, {{.Failed}} failed{{end}}{{if .NotRun}}, {{.NotRun}} not run{{end}}</td><td><a href="{{.Dir}}">page</a> · <a href="{{.Dir}}run.json">run.json</a></td></tr>
{{end}}</table>
</body></html>
`))

var allListPage = template.Must(template.New("alllist").Parse(`<!DOCTYPE html>
<html lang="en"><head>` + listPolicy + `<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>hand checks</title>` + listStyle + `</head><body>
{{.Crumbs}}
<h1>Hand checks</h1>
<p class="meta">One row per pull request, the latest published run first.</p>
<table><tr><th>Pull request</th><th>Latest run</th><th>Commit</th><th>Result</th><th>Runs</th></tr>
{{range .Rows}}<tr><td><a href="pr-{{.PR}}/">#{{.PR}}</a>{{if .GitHub}} <span class="meta">(<a href="{{.GitHub}}">on GitHub</a>)</span>{{end}}</td><td>{{.Latest.Time}} · {{.Latest.Runner}}</td><td><code>{{.Latest.Commit}}</code></td><td class="{{.Latest.Status}}">{{if eq .Latest.Status "pass"}}✓{{else}}✗{{end}} {{.Latest.Passed}} passed{{if .Latest.Failed}}, {{.Latest.Failed}} failed{{end}}{{if .Latest.NotRun}}, {{.Latest.NotRun}} not run{{end}}</td><td>{{.Runs}}</td></tr>
{{end}}</table>
</body></html>
`))

// withLink adds the published page's link to a comment, under its table:
// the URL is built only from numbers, hashes and the repository's name.
func withLink(body, url, runSHA string) string {
	line := fmt.Sprintf("**[The full report, with the recording](%s)** · `run.json` sha256 `%s…`\n", url, runSHA[:12])
	i := strings.Index(body, "|---|---|\n")
	if i < 0 {
		return body + "\n" + line
	}
	j := strings.Index(body[i:], "\n\n")
	if j < 0 {
		return body + "\n" + line
	}
	at := i + j + 2
	return body[:at] + line + "\n" + body[at:]
}

// errNotPublished: PUBLISH=yes, and the run was not published.
var errNotPublished = errors.New("the report was not published")

// servedWait is how long publishing waits for Pages to serve the page
// before the comment links it. Tests shorten it.
var servedWait, servedEvery = 5 * time.Minute, 10 * time.Second

// manifestName is the file beside a run's publish/ folder that says the
// copy passed every check: written only then, with each file's sha256,
// so a copy changed since (or one that was refused) is never published.
const manifestName = "publish.json"

type pubManifest struct {
	PR      int               `json:"pull_request"`
	Head    string            `json:"head"`
	RunDir  string            `json:"run_dir"` // under handcheck/pr-<n>/
	URL     string            `json:"url"`
	Files   map[string]string `json:"files"` // name → sha256
	Comment string            `json:"comment"`
	// CommentRefused: why the comment may not be posted ("": it may).
	CommentRefused string `json:"comment_refused,omitempty"`
	Pushed         bool   `json:"pushed,omitempty"` // on gh-pages, stamped with who published it
	Posted         string `json:"posted,omitempty"` // the comment's URL, once posted
}

func sha256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// writeManifest writes publish.json for a publishable copy, with the
// comment that will carry its link.
func (p *publication) writeManifest(o pubOptions) error {
	m := pubManifest{PR: p.rec.PullRequest, Head: p.rec.Head, RunDir: p.runDir, URL: p.url, Files: map[string]string{}}
	for n, b := range p.files {
		m.Files[n] = sha256Hex(b)
	}
	body, runText, err := commentBody(o.pr, p.reps, p.broken, runnerInfo(o.runner))
	if err != nil {
		return err
	}
	m.Comment = body
	if err := checkPublic(runText, p.s.hostRules); err != nil {
		m.CommentRefused = err.Error()
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(filepath.Dir(p.dir), manifestName), append(b, '\n'), 0o600)
}

// readCopy reads a publishable copy back: publish.json beside dir, and
// exactly the files it lists, unchanged.
func readCopy(dir string) (*pubManifest, map[string][]byte, error) {
	b, err := readRegular(filepath.Join(filepath.Dir(dir), manifestName))
	if err != nil {
		return nil, nil, fmt.Errorf("%s has no %s beside it: it was not publishable, or is not a run's publish folder", dir, manifestName)
	}
	var m pubManifest
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&m); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", manifestName, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	files := map[string][]byte{}
	for _, e := range entries {
		want, ok := m.Files[e.Name()]
		if !ok {
			return nil, nil, fmt.Errorf("%s: %s was not in the copy that was checked", dir, e.Name())
		}
		f, err := readRegular(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, nil, err
		}
		if sha256Hex(f) != want {
			return nil, nil, fmt.Errorf("%s changed since it was checked", e.Name())
		}
		files[e.Name()] = f
	}
	if len(files) != len(m.Files) {
		return nil, nil, fmt.Errorf("%s: a file of the checked copy is missing", dir)
	}
	return &m, files, nil
}

// publishedMark is where a page and the index say who published them.
const publishedMark = `<span id="handcheck-published-by"></span>`

// stampPublisher adds who publishes a copy: published_by in run.json, and
// a line on each page. The login is checked against loginRE, so it is
// safe in HTML as it is.
func stampPublisher(files map[string][]byte, login string) error {
	if !loginRE.MatchString(login) {
		return fmt.Errorf("%q is not a GitHub login", login)
	}
	r, err := readRun(files["run.json"])
	if err != nil {
		return err
	}
	r.PublishedBy = login
	j, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	files["run.json"] = append(j, '\n')
	for n, b := range files {
		if !strings.HasSuffix(n, ".html") {
			continue
		}
		if bytes.Count(b, []byte(publishedMark)) != 1 {
			return fmt.Errorf("%s: no place for who published it", n)
		}
		files[n] = bytes.Replace(b, []byte(publishedMark),
			[]byte(`<span id="handcheck-published-by">Published by <b>@`+login+`</b> · </span>`), 1)
	}
	return nil
}

// pagesURL is where a run is served: built from the repository in its
// run.json, the pull request and the run's folder only.
func pagesURL(repository string, pr int, runDir string) string {
	owner, repo, _ := strings.Cut(strings.TrimPrefix(repository, "https://github.com/"), "/")
	return fmt.Sprintf("https://%s.github.io/%s/handcheck/pr-%d/%s/", strings.ToLower(owner), repo, pr, runDir)
}

// offerPublish asks whether to publish a run's copy to Pages and post the
// comment with its link (PUBLISH=ask, at a terminal only), and does so.
// handled: the question took the comment's place, so the comment's own
// question is not asked. A run that can't be published, PUBLISH=no, no
// terminal, or a no with COMMENT=yes leave the comment to offerComment.
// posted: after a yes (asked, or PUBLISH=yes), the copy was pushed and
// the comment with its link posted, both in this call; the run then
// closes its window (closeIfPublished).
func offerPublish(mode, commentMode string, o pubOptions, p *publication, stdin io.Reader, out io.Writer) (handled, posted bool, err error) {
	if mode == "no" {
		return false, false, nil
	}
	if p == nil || len(p.reasons) > 0 {
		if mode == "yes" {
			return false, false, fmt.Errorf("%w: the run is not publishable (above)", errNotPublished)
		}
		return false, false, nil
	}
	if mode == "ask" && !isTerminal() {
		return false, false, nil
	}
	return publishCopy(mode, commentMode, o.runner, o.remote, p.dir, stdin, out)
}

// publishCopy publishes the checked copy in dir (a run's publish/
// folder) and posts the comment with its link: the step that both a run
// and `handcheck publish <dir>` end with. handled is offerPublish's;
// commented is its posted: true only once the comment is posted.
func publishCopy(mode, commentMode, checkout, remote, dir string, stdin io.Reader, out io.Writer) (handled, commented bool, err error) {
	fail := func(err error) (bool, bool, error) {
		if mode == "yes" {
			return true, false, fmt.Errorf("%w: %w", errNotPublished, err)
		}
		fmt.Fprintln(out, "handcheck: not published:", err)
		return true, false, nil
	}
	m, files, err := readCopy(dir)
	if err != nil {
		return fail(err)
	}
	rec, err := readRun(files["run.json"])
	if err != nil {
		return fail(err)
	}
	if m.Posted != "" {
		return fail(fmt.Errorf("%s is already published, and its comment posted (%s); a published run is never replaced", m.URL, m.Posted))
	}
	if rec.PullRequest != m.PR || rec.Head != m.Head || m.RunDir != rec.Head[:12]+"/"+mustTime(rec.Started)+"-"+rec.Runner.Name ||
		m.URL != pagesURL(rec.Repository, m.PR, m.RunDir) || m.Pushed != (rec.PublishedBy != "") {
		return fail(errors.New("run.json does not match the run being published"))
	}
	if m.Pushed && m.CommentRefused != "" {
		return fail(fmt.Errorf("%s is already published, and its comment can't be posted: %s", m.URL, m.CommentRefused))
	}
	if m.Pushed && commentMode == "no" {
		return fail(fmt.Errorf("%s is already published; a published run is never replaced", m.URL))
	}
	// The comment, to read before answering.
	cp := filepath.Join(filepath.Dir(dir), "comment.md")
	if commentMode != "no" && m.CommentRefused == "" {
		note := "\n<!-- After publishing, a line under the table links the page and gives run.json's sha256. -->\n"
		if err := os.WriteFile(cp, []byte(m.Comment+note), 0o600); err == nil {
			fmt.Fprintln(out, "comment: file://"+cp)
		}
	}
	if mode == "ask" {
		q := "Publish this report to Pages and post the comment"
		switch {
		case m.Pushed:
			q = "The report is on Pages already. Post the comment with its link"
		case commentMode == "no" || m.CommentRefused != "":
			q = "Publish this report to Pages (no comment)"
		}
		fmt.Fprintf(out, "\n%s on pull request %d? [y/N] ", q, m.PR)
		line, _ := readLine(stdin)
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			return commentMode != "yes", false, nil
		}
	}
	// saveManifest replaces publish.json whole (a rename), so a later
	// `handcheck publish` reads the old one or the new one.
	saveManifest := func() error {
		b, err := json.MarshalIndent(m, "", "  ")
		if err != nil {
			return err
		}
		mp := filepath.Join(filepath.Dir(dir), manifestName)
		if err := os.WriteFile(mp+".tmp", append(b, '\n'), 0o600); err != nil {
			return err
		}
		return os.Rename(mp+".tmp", mp)
	}
	if !m.Pushed {
		// The push goes where git pushes: its push URL.
		if slug := githubSlug(remoteURLOf(checkout, remote, true)); !strings.EqualFold("https://github.com/"+slug, rec.Repository) {
			return fail(fmt.Errorf("the remote %s does not push to %s, the repository of this run", remote, rec.Repository))
		}
		login, err := ghLogin()
		if err != nil {
			return fail(err)
		}
		if err := stampPublisher(files, login); err != nil {
			return fail(err)
		}
		if err := checkOwnRun(files["run.json"], m.PR, m.Head, runnerName(), login); err != nil {
			return fail(err)
		}
		if err := pushRun(checkout, remote, m.PR, m.RunDir, files); err != nil {
			return fail(err)
		}
		// The local copy is what was published, and its manifest says so.
		var werr error
		for n, b := range files {
			if err := os.WriteFile(filepath.Join(dir, n), b, 0o600); err != nil && werr == nil {
				werr = err
			}
			m.Files[n] = sha256Hex(b)
		}
		m.Pushed = true
		if err := saveManifest(); err != nil && werr == nil {
			werr = err
		}
		fmt.Fprintf(out, "pushed:  %s handcheck/pr-%d/%s/ (and the lists handcheck/, handcheck/pr-%d/)\n", pagesBranch, m.PR, m.RunDir, m.PR)
		if werr != nil {
			return true, false, fmt.Errorf("%w: published, but the local copy was not updated (%w), so it can't post the comment later", errNotPosted, werr)
		}
	}
	// Published: from here on, only the comment can fail.
	notPosted := func(err error) (bool, bool, error) {
		err = fmt.Errorf("%w; post it later with: go run ./tools/handcheck publish %s", err, filepath.Dir(dir))
		if mode == "yes" || commentMode == "yes" {
			return true, false, fmt.Errorf("%w: %w", errNotPosted, err)
		}
		fmt.Fprintln(out, "handcheck: published; the comment was not posted:", err)
		return true, false, nil
	}
	if commentMode == "no" {
		return true, false, nil
	}
	if m.CommentRefused != "" {
		fmt.Fprintln(out, "handcheck: published; the comment was not posted:", m.CommentRefused)
		return true, false, nil
	}
	fmt.Fprintf(out, "waiting for %s …", m.URL)
	if err := waitServed(m.URL, servedWait, servedEvery); err != nil {
		fmt.Fprintln(out)
		return notPosted(err)
	}
	fmt.Fprintln(out, " served")
	url, edited, err := postRun(strconv.Itoa(m.PR), withLink(m.Comment, m.URL, sha256Hex(files["run.json"])), recordEntry(rec, m.URL), prSite(rec.Repository, m.PR))
	if err != nil {
		return notPosted(err)
	}
	m.Posted = url
	if err := saveManifest(); err != nil {
		fmt.Fprintln(out, "handcheck: posted, but", manifestName, "was not updated:", err)
	}
	fmt.Fprintln(out, posted(url, edited))
	return true, true, nil
}

// mustTime is a run's start as its folder names it ("" if it can't be read).
func mustTime(started string) string {
	t, err := time.Parse(time.RFC3339, started)
	if err != nil {
		return ""
	}
	return t.Format("20060102-150405")
}

// readLine reads one line of an answer.
func readLine(r io.Reader) (string, error) {
	var b strings.Builder
	buf := make([]byte, 1)
	for {
		n, err := r.Read(buf)
		if n == 1 {
			if buf[0] == '\n' {
				return b.String(), nil
			}
			b.WriteByte(buf[0])
		}
		if err != nil {
			return b.String(), err
		}
	}
}

// gitPush pushes HEAD to gh-pages, with git's messages in English: a
// lost race is told by them ("fetch first", "non-fast-forward").
func gitPush(site, remote string) error {
	cmd := exec.Command("git", "-C", site, "push", "--quiet", "--end-of-options", remote, "HEAD:refs/heads/"+pagesBranch)
	cmd.Env = append(cleanGitEnv(os.Environ()), "LC_ALL=C")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return fmt.Errorf("git push: %s", msg)
		}
		return fmt.Errorf("git push: %w", err)
	}
	return nil
}
