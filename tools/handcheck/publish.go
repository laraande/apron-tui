package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

// After a pull request's run, the runner renders what it would publish to
// Pages (docs/HANDCHECK.md, "Publishing safely"): the run's page, run.json
// and log.txt, redacted, into the first report's folder under publish/.
// It says what it redacted and where the copy would go, or why the run
// can't be published. Nothing leaves this machine here: pushing it, and
// the comment's link, come in a later pull request.

// pubOptions is what the publish step knows of the run, from its own
// flags and the checkout, never from what the run wrote.
type pubOptions struct {
	pr       string
	remote   string
	base     string // -base: the branch the base ref was fetched from
	runner   string // the runner's checkout: where it runs from
	checkout string // the client's repository (-client)
	baseRef  string // the base branch as just fetched (refs/handcheck/base)
	prDir    string // the pull request's copy of the repository's scenarios ("": the scenarios were named)
	stepMode bool
	changed  []string // flags given other values than their defaults, that change the run
}

// forPublish keeps on the report what the publish step needs to draw it
// again, redacted, and to say what was tested. data is the scenario as
// parseScenario read it through the scenarios folder's root, not read
// again from disk.
func (r *runner) forPublish(rep *report, o options, script string, data []byte, steps []step, started time.Time) {
	rep.start = started
	rep.relPath = filepath.ToSlash(filepath.Base(script))
	for _, base := range []string{o.prDir, o.checkout} {
		if base == "" {
			continue
		}
		abs, _ := filepath.Abs(script)
		if rel, err := filepath.Rel(base, abs); err == nil && filepath.IsLocal(rel) {
			rep.relPath = filepath.ToSlash(rel)
			break
		}
	}
	h := sha256.Sum256(data)
	rep.sha256, rep.scenarioText = hex.EncodeToString(h[:]), string(data)
	for _, s := range steps {
		rep.paused = rep.paused || s.cmd == "pause"
	}
	rep.serverRepo = r.serverRepo
	rep.serverCommit = r.c.vals["server-commit"][0]
	if full, err := resolve(r.serverRepo, rep.serverCommit); err == nil {
		rep.serverCommit = full
	}
	rep.codeMatch = [2]string{r.c.vals["code-match"][0], r.c.vals["code-match"][1]}
	rep.secrets = r.secrets
	rep.rec = r.rec
}

// runRecord is run.json: what was tested, with what, and the results.
// Pull request 2 records this much; pull request 3 adds the versions.
type runRecord struct {
	Version     int              `json:"version"`
	Repository  string           `json:"repository"`
	PullRequest int              `json:"pull_request"`
	Head        string           `json:"head"`
	Runner      runnerRecord     `json:"runner"`
	Server      serverRecord     `json:"server"`
	Started     string           `json:"started"`
	Scenarios   []scenarioRecord `json:"scenarios"`
	Redacted    redactedRecord   `json:"redacted"`
	Again       string           `json:"again"`
	PublishedBy string           `json:"published_by,omitempty"` // the GitHub login, added by the publish step
}

type runnerRecord struct {
	Name      string `json:"name"`
	Isolation string `json:"isolation"`
	Commit    string `json:"commit"`
	OnMain    bool   `json:"on_main"`
}

type serverRecord struct {
	Repository string `json:"repository"`
	Commit     string `json:"commit"`
}

type scenarioRecord struct {
	Path   string        `json:"path"`
	SHA256 string        `json:"sha256,omitempty"`
	Checks []checkRecord `json:"checks,omitempty"`
	Passed int           `json:"passed"`
	Failed int           `json:"failed"`
	NotRun int           `json:"not_run"`
	Error  string        `json:"error,omitempty"` // it could not run
}

type checkRecord struct {
	Label  string `json:"label"`
	Result string `json:"result"` // pass, fail, notrun
	Step   string `json:"step,omitempty"`
	Error  string `json:"error,omitempty"`
}

type redactedRecord struct {
	Secrets int `json:"secrets"`
	Paths   int `json:"paths"`
}

// pubHeader is what a published page says about itself, above the report.
type pubHeader struct {
	PR, Head, Runner, RunnerCommit, Server string
	OnMain                                 bool
	Redacted                               string
	Again                                  string
	Others                                 []pubLink     // the run's other scenario pages, if any
	Crumbs                                 template.HTML // the way back to the site
}

type pubLink struct{ Href, Name, Status string }

// repoInfo says whether a GitHub repository (owner/name) is a fork and
// whether it is public. Tests replace it.
var repoInfo = func(slug string) (fork, public bool, err error) {
	cmd := exec.Command("gh", "repo", "view", slug, "--json", "isFork,visibility")
	cmd.Env = cleanGitEnv(os.Environ())
	out, err := cmd.Output()
	if err != nil {
		return false, false, fmt.Errorf("gh repo view %s: %w", slug, err)
	}
	var v struct {
		IsFork     bool   `json:"isFork"`
		Visibility string `json:"visibility"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return false, false, err
	}
	return v.IsFork, v.Visibility == "PUBLIC", nil
}

// goPaths are the module cache and GOROOT, to replace. Tests replace it.
var goPaths = func() (modCache, goroot string) {
	out, err := exec.Command("go", "env", "GOMODCACHE", "GOROOT").Output()
	if err != nil {
		return "", ""
	}
	l := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(l) != 2 {
		return "", ""
	}
	return strings.TrimSpace(l[0]), strings.TrimSpace(l[1])
}

// remoteURLOf is a remote's URL. Tests replace it (to push to a local
// repository that stands for GitHub).
var remoteURLOf = func(checkout, remote string, push bool) string {
	args := []string{"remote", "get-url"}
	if push {
		args = append(args, "--push")
	}
	u, _ := git(checkout, append(args, "--", remote)...)
	return u
}

// runnerName is the name of this machine's runner, from a fixed list
// ("": none yet). Tests replace it.
var runnerName = func() string {
	if runtime.GOOS == "darwin" {
		return "mac"
	}
	return ""
}

var (
	hex40     = regexp.MustCompile(`^[0-9a-f]{40}$`)
	githubURL = regexp.MustCompile(`^(?:https://(?:[^@/]+@)?github\.com/|ssh://git@github\.com/|git@github\.com:)([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(?:\.git)?/?$`)
	safeName  = regexp.MustCompile(`[^a-z0-9._-]+`)
)

// githubSlug is owner/name of a GitHub remote URL, or "".
func githubSlug(url string) string {
	m := githubURL.FindStringSubmatch(strings.TrimSpace(url))
	if m == nil {
		return ""
	}
	return m[1] + "/" + m[2]
}

// preparePublish renders the publishable copy of a pull request's run and
// checks it. It prints where the copy is and either where it would go or
// why it can't be published. The copy is written either way, for you to
// read; it stays on this machine.
func preparePublish(o pubOptions, reps []*report, broken []scenarioErr, out io.Writer) *publication {
	if len(reps) == 0 || reps[0].Path == "" {
		return nil
	}
	dir := filepath.Join(filepath.Dir(reps[0].Path), "publish")
	p, err := buildPublish(o, reps, broken)
	if err != nil {
		fmt.Fprintln(out, "\nnot publishable:", err)
		return nil
	}
	p.dir = dir
	if err := p.write(dir); err != nil {
		fmt.Fprintln(out, "\nhandcheck: the publishable copy:", err)
		return nil
	}
	names := make([]string, 0, len(p.files))
	for n := range p.files {
		names = append(names, n)
	}
	sort.Strings(names)
	if len(p.reasons) > 0 {
		fmt.Fprintln(out, "\nnot publishable (the report and the comment are still written):")
		for _, r := range p.reasons {
			fmt.Fprintln(out, "  -", r)
		}
		fmt.Fprintf(out, "the copy it would publish, kept here: %s\n", dir)
		return p
	}
	if err := p.writeManifest(o); err != nil {
		fmt.Fprintln(out, "\nhandcheck: the publishable copy:", err)
		return nil
	}
	fmt.Fprintf(out, "\npublishable: %s\n             %s  (redacted: %s)\n             private hosts: %s\n             would go to %s\n",
		dir, strings.Join(names, ", "), p.redactedText(), p.s.privateText(), p.url)
	return p
}

// publication is the copy a run would publish: files by name, and the
// reasons it can't be published (none: it can).
type publication struct {
	files   map[string][]byte
	reasons []string
	url     string
	runDir  string // <commit>/<time>-<runner>, under handcheck/pr-<n>/
	dir     string // where the copy is, on this machine
	s       *scrubber

	// What render draws from.
	reps    []*report
	broken  []scenarioErr
	hdrs    []*pubHeader
	pages   []string // each scenario's page name
	several bool
	rec     runRecord
}

func (p *publication) redactedText() string {
	sec, paths := len(p.s.hitSecrets), len(p.s.hitPaths)
	if sec == 0 && paths == 0 {
		return "nothing"
	}
	return plural(sec, "sign-in code or token", "sign-in codes and tokens") + ", " + plural(paths, "path", "paths")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// write puts the files into dir, replacing what was there.
func (p *publication) write(dir string) error {
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for name, b := range p.files {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// buildPublish renders and checks the copy. An error means there is no
// copy at all (nothing to render); a run that can't be published still
// gets one, with its reasons.
func buildPublish(o pubOptions, reps []*report, broken []scenarioErr) (*publication, error) {
	var reasons []string
	why := func(format string, a ...any) { reasons = append(reasons, fmt.Sprintf(format, a...)) }

	// Can it be repeated?
	first := reps[0]
	head := first.Commit
	if !hex40.MatchString(head) {
		return nil, fmt.Errorf("the client was not built at a commit")
	}
	if o.prDir == "" {
		why("the scenarios were named (HC=), so they come from this checkout, not the pull request: run it without HC=")
	}
	if o.stepMode {
		why("-step: a person could have pressed keys in the panes")
	}
	if len(o.changed) > 0 {
		why("%s changed from the default: `make handcheck PR=%s` would not repeat it", strings.Join(o.changed, ", "), o.pr)
	}
	if o.base != "main" {
		why("-base is %s, not main: the runner and the scenarios must be judged against main", o.base)
	}
	for _, r := range reps {
		if r.paused {
			why("%s has a pause step: a person could have pressed keys in the panes", r.relPath)
		}
	}
	name := runnerName()
	if name == "" {
		why("only the Mac's runner publishes for now (this is %s)", runtime.GOOS)
	}
	runnerCommit, err := git(o.runner, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return nil, fmt.Errorf("the runner's commit: %w", err)
	}
	if !hex40.MatchString(runnerCommit) {
		// A SHA-256 repository prints 64 digits: a commit id, but not
		// one the published record (run.json) can hold.
		return nil, fmt.Errorf("the runner's commit: git rev-parse printed %q: the runner reads only SHA-1 commit ids (40 hex digits)", runnerCommit)
	}
	if st, err := git(o.runner, "status", "--porcelain", "--", "tools/handcheck", "handcheck/handcheck.conf", "Makefile", "go.mod", "go.sum"); err != nil || st != "" {
		why("the runner checkout has changes in tools/handcheck, handcheck.conf, the Makefile, go.mod or go.sum: commit them, or run from a clean checkout of main")
	}
	onMain := false
	if _, err := git(o.runner, "merge-base", "--is-ancestor", runnerCommit, o.baseRef); err == nil && o.base == "main" {
		onMain = true
	} else {
		why("the runner is at a commit not on %s/main (a branch's runner can't be repeated by others)", o.remote)
	}
	remoteURL := remoteURLOf(o.checkout, o.remote, false)
	slug := githubSlug(remoteURL)
	repoURL := ""
	if slug == "" {
		why("-remote %s is not a GitHub repository", o.remote)
	} else {
		repoURL = "https://github.com/" + slug
		if fork, public, err := repoInfo(slug); err != nil {
			why("could not ask GitHub about %s: %v", slug, err)
		} else if fork {
			why("%s is a fork: its pull request %s is not this repository's", slug, o.pr)
		} else if !public {
			why("%s is not public: its scenarios, and the hosts they name, aren't either", slug)
		}
	}
	srvURL, srvCommit := "", first.serverCommit
	if s, _ := git(first.serverRepo, "remote", "get-url", "origin"); githubSlug(s) != "" {
		srvURL = "https://github.com/" + githubSlug(s)
		if _, public, err := repoInfo(githubSlug(s)); err != nil {
			why("could not ask GitHub about %s: %v", githubSlug(s), err)
		} else if !public {
			why("aprond's repository %s is not public", githubSlug(s))
		}
	} else {
		why("aprond's repository has no GitHub origin")
	}
	if _, err := git(first.serverRepo, "merge-base", "--is-ancestor", srvCommit, "refs/remotes/origin/main"); err != nil {
		why("aprond's commit %s is not on its origin/main (fetch it there, or it isn't public)", short(srvCommit))
	}

	// Redact, then render.
	s := newScrubber(o, reps)
	if s.privateErr != nil {
		why("%s could not be read, so the hosts in it can't be checked: %v", privateHostsFile(), s.privateErr)
	}
	if slug != "" {
		s.public = append(s.public, "github.com/"+strings.ToLower(slug), strings.ToLower(strings.Replace(slug, "/", ".github.io/", 1)))
	}
	if srvURL != "" {
		s.public = append(s.public, strings.ToLower(strings.TrimPrefix(srvURL, "https://")))
	}
	rec := runRecord{
		Version: 1, Repository: repoURL, Head: head,
		Runner:  runnerRecord{Name: name, Isolation: "none", Commit: runnerCommit, OnMain: onMain},
		Server:  serverRecord{Repository: srvURL, Commit: srvCommit},
		Started: first.start.Format(time.RFC3339),
		Again:   "make handcheck PR=" + o.pr,
	}
	_, _ = fmt.Sscanf(o.pr, "%d", &rec.PullRequest) // a non-numeric PR leaves 0
	url := ""
	if slug != "" {
		url = pagesURL(repoURL, rec.PullRequest, head[:12]+"/"+first.start.Format("20060102-150405")+"-"+name)
	}
	files := map[string][]byte{}
	pages := make([]string, len(reps))   // each scenario's page name
	several := len(reps)+len(broken) > 1 // a page each, and an index
	if several {
		for i, r := range reps {
			pages[i] = fmt.Sprintf("%d-%s.html", i+1, strings.Trim(safeName.ReplaceAllString(strings.ToLower(strings.TrimSuffix(filepath.Base(r.relPath), ".hc")), "-"), "-"))
		}
	} else {
		pages[0] = "index.html"
	}
	var logs strings.Builder
	share := (1 << 20) / len(reps) // of log.txt's 1 MiB, each scenario's
	for _, r := range reps {
		sr := scenarioRecord{Path: r.relPath, SHA256: r.sha256, Passed: r.Passed, Failed: r.Failed, NotRun: r.NotRun}
		for _, c := range r.Checks {
			if c.Label == "setup" && c.Status == "pass" {
				continue
			}
			cr := checkRecord{Label: s.text(c.Label), Result: c.Status}
			for _, st := range c.Steps {
				if st.Err != "" {
					cr.Step, cr.Error = s.text(st.Pos), s.text(st.Err)
				}
			}
			sr.Checks = append(sr.Checks, cr)
		}
		rec.Scenarios = append(rec.Scenarios, sr)
		if several {
			fmt.Fprintf(&logs, "=== %s\n", r.relPath)
		}
		logs.WriteString(lastLines(s.log(r.Log, r.codeMatch), share))
	}
	for _, b := range broken {
		rec.Scenarios = append(rec.Scenarios, scenarioRecord{Path: s.text(b.name), Error: s.text(b.err)})
	}
	files["log.txt"] = []byte(logs.String())
	hdrs := make([]*pubHeader, len(reps))
	for i := range reps {
		hdrs[i] = &pubHeader{PR: o.pr, Head: head[:12], Runner: name, RunnerCommit: runnerCommit[:12], OnMain: onMain,
			Server: short(srvCommit), Again: rec.Again}
		scenario := ""
		if several {
			scenario = reps[i].relPath
		}
		hdrs[i].Crumbs = crumbsHTML(runCrumbs(o.pr, head[:12], scenario))
		if several {
			for j, q := range reps {
				if j != i {
					hdrs[i].Others = append(hdrs[i].Others, pubLink{Href: pages[j], Name: q.relPath, Status: q.status()})
				}
			}
		}
	}
	p := &publication{files: files, s: s, url: url, reps: reps, broken: broken, hdrs: hdrs, pages: pages, several: several, rec: rec,
		runDir: head[:12] + "/" + first.start.Format("20060102-150405") + "-" + name}
	// Twice: the header says what was redacted, known once every page was.
	for pass := 0; pass < 2; pass++ {
		if err := p.render(); err != nil {
			return nil, err
		}
	}

	// What must not be in it: checked on every file, as published.
	for _, n := range sortedKeys(files) {
		reasons = append(reasons, s.leaks(n, string(files[n]))...)
	}
	for _, t := range s.screens {
		reasons = append(reasons, s.leaks(t.where, t.text)...)
	}
	// What the push takes: names it accepts, and a run.json the lists read.
	for _, n := range sortedKeys(files) {
		if !pageNameRE.MatchString(n) {
			why("the page name %q can't be published: name the scenario with letters, digits, '.', '_' or '-' (up to 80)", n)
		}
	}
	if !runDirRE.MatchString(p.runDir) {
		why("the run's folder %q can't be published", p.runDir)
	}
	if _, err := readRun(files["run.json"]); err != nil {
		why("%v", err)
	}
	p.reasons = dedupe(reasons)
	return p, nil
}

// render draws the pages, the index and run.json into p.files. Who
// publishes it is stamped in later (stampPublisher), after the question.
func (p *publication) render() error {
	s := p.s
	s.screens = nil
	for i, r := range p.reps {
		p.hdrs[i].Redacted = p.redactedText()
		page, err := s.page(r, p.hdrs[i])
		if err != nil {
			return err
		}
		p.files[p.pages[i]] = page
	}
	rec := p.rec
	if p.several {
		var links []pubLink
		for i, r := range p.reps {
			links = append(links, pubLink{Href: p.pages[i], Name: r.relPath, Status: r.status()})
		}
		var b strings.Builder
		if err := runIndex.Execute(&b, map[string]any{"PR": p.hdrs[0].PR, "Head": p.hdrs[0].Head, "Links": links,
			"Broken": rec.Scenarios[len(p.reps):], "Crumbs": crumbsHTML(runCrumbs(p.hdrs[0].PR, p.hdrs[0].Head, ""))}); err != nil {
			return err
		}
		p.files["index.html"] = []byte(b.String())
	}
	rec.Redacted = redactedRecord{Secrets: len(s.hitSecrets), Paths: len(s.hitPaths)}
	j, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	p.files["run.json"] = append(j, '\n')
	return nil
}

func sortedKeys(m map[string][]byte) []string {
	k := make([]string, 0, len(m))
	for n := range m {
		k = append(k, n)
	}
	sort.Strings(k)
	return k
}

func dedupe(l []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range l {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// lastLines is the end of a log, at most n bytes, in whole lines.
func lastLines(l string, n int) string {
	if len(l) <= n {
		return l
	}
	l = l[len(l)-n:]
	if i := strings.IndexByte(l, '\n'); i >= 0 {
		l = l[i+1:]
	}
	return l
}

// status is a report's result in a word, for the run's page.
func (r *report) status() string {
	if r.Failed > 0 {
		return "fail"
	}
	return "pass"
}

var runIndex = template.Must(template.New("index").Parse(`<!DOCTYPE html>
<html lang="en"><head>` + reportPolicy + `<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>hand check #{{.PR}} at {{.Head}}</title>
<style>body{font:15px/1.45 system-ui,sans-serif;margin:24px;color:#222}.pass{color:#1a7f37}.fail{color:#cf222e}` + crumbsCSS + `</style>
</head><body>
{{.Crumbs}}
<h1>Hand check of pull request #{{.PR}} at {{.Head}}</h1>
<ul>{{range .Links}}<li class="{{.Status}}">{{if eq .Status "pass"}}✓{{else}}✗{{end}} <a href="{{.Href}}">{{.Name}}</a></li>
{{end}}{{range .Broken}}<li class="fail">✗ {{.Path}} could not run: {{.Error}}</li>
{{end}}</ul>
<p><span id="handcheck-published-by"></span><a href="run.json">run.json</a> · <a href="log.txt">server log (log.txt)</a> · <a href="../../">all runs of #{{.PR}}</a></p>
</body></html>
`))
