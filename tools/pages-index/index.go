package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// mockupName is docs/mockups/<id><slice>-<words>.html: m2.2a-render.html
// for slice a of M2.2, m3.x-commands.html for M3.x, m2.1d2-limits.html for
// slice d of M2.1 (the digits after a slice letter name its part), or for
// its sub-slice d2 when the increment has a row for it.
var mockupName = regexp.MustCompile(`^m([0-9]+(?:\.(?:[0-9]+|x))?)(([a-z]?)[0-9]*)-[A-Za-z0-9._-]*\.html$`)

// place finds the increment that mockup page name belongs to, and its
// slice: the one whose letter and digits match the name's (a sub-slice
// row, d4), else the one with the name's letter; nil for neither.
func place(p *Plan, name string) (*Increment, *Slice) {
	m := mockupName.FindStringSubmatch(name)
	if m == nil {
		return nil, nil
	}
	var inc *Increment
	for _, i := range p.Increments {
		if i.ID == "M"+m[1] {
			inc = i
		}
	}
	if inc == nil || m[3] == "" {
		return inc, nil
	}
	var slice *Slice
	for _, s := range inc.Slices {
		if s.Letter == m[2] {
			return inc, s
		}
		if s.Letter == m[3] {
			slice = s
		}
	}
	return inc, slice
}

// attachMockups links each mockup page in names to its increment or slice;
// the pages that match none are returned.
func attachMockups(p *Plan, names []string) (loose []string) {
	sort.Strings(names)
	for _, name := range names {
		switch inc, s := place(p, name); {
		case inc == nil:
			loose = append(loose, name)
		case s == nil:
			inc.Mockups = append(inc.Mockups, name)
		default:
			s.Mockups = append(s.Mockups, name)
		}
	}
	return loose
}

// Mockup is a row of the mockups list: the page, and the increment or
// slice it belongs to (ID M2.2 or M2.2a, the slice's Name, the Status and
// pull requests of either). A page that belongs to none has no ID.
type Mockup struct {
	File, ID, Name, Status string
	PRs                    []int
}

// mockupList lists the mockups attachMockups placed, in the plan's
// order, then the loose ones.
func mockupList(p *Plan, loose []string) []Mockup {
	var out []Mockup
	for _, inc := range p.Increments {
		var prs []int
		for _, pr := range inc.PRs {
			prs = append(prs, pr.Num)
		}
		for _, f := range inc.Mockups {
			out = append(out, Mockup{File: f, ID: inc.ID, Status: inc.Status, PRs: prs})
		}
		for _, s := range inc.Slices {
			for _, f := range s.Mockups {
				out = append(out, Mockup{File: f, ID: inc.ID + s.Letter, Name: s.Name, Status: s.Status, PRs: s.PRs})
			}
		}
	}
	for _, f := range loose {
		out = append(out, Mockup{File: f})
	}
	return out
}

// Preview is an open pull request's preview on the site. Path is its
// index, or its mockups for a preview published before indexes existed.
type Preview struct {
	Num         int
	Title, Path string
	Draft       bool
	Mockups     []Link // the mockups it proposes (main's pages only)
}

// Link is a mockup page an open pull request proposes: Kind as in
// Proposed, Path from the site's root (none for a removal).
type Link struct{ Name, Kind, Path string }

// linkProposed gives each preview in pv the mockup pages it adds, edits or
// removes, from rows: not supporting files, and not the rows of a preview
// without a list of changes, which may be its base's or main's.
func linkProposed(pv []Preview, rows []Proposed) {
	for i := range pv {
		for _, r := range rows {
			if r.PR.Num != pv[i].Num || r.Support || r.Guess {
				continue
			}
			l := Link{Name: strings.TrimSuffix(r.File, ".html"), Kind: r.Kind, Path: r.Path}
			if r.Kind == "removes" {
				l.Path = ""
			}
			pv[i].Mockups = append(pv[i].Mockups, l)
		}
	}
}

var previewDir = regexp.MustCompile(`^pr-([0-9]+)$`)

// previews lists site/pr-preview/pr-<n>, with the title and draft flag of
// the pull requests in open.
func previews(site string, open map[int]ghPR) ([]Preview, error) {
	entries, err := os.ReadDir(filepath.Join(site, "pr-preview"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Preview
	for _, e := range entries {
		m := previewDir.FindStringSubmatch(e.Name())
		if m == nil || !e.IsDir() {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		path := "pr-preview/" + e.Name() + "/"
		if _, err := os.Stat(filepath.Join(site, path, "index.html")); err != nil {
			path += "mockups/"
		}
		out = append(out, Preview{Num: n, Title: open[n].Title, Draft: open[n].Draft, Path: path})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Num > out[j].Num })
	return out, nil
}

// Proposed is a row of the site's list of proposed mockups: a file an
// open pull request adds to docs/mockups, or a merged one it changes or
// removes. A merged mockup is a record of what was chosen and a new design
// goes in a new file, so a change or removal is flagged, to be noticed.
// ID and Name come from main's plan, as for a merged mockup. Path is the
// file's page from the site's root: the preview's copy, or main's for a
// removal. Support marks a file that is not a mockup page (a stylesheet,
// an image).
type Proposed struct {
	File, ID, Name string
	PR             Preview
	Kind           string // "new", "edits" (a merged mockup), "removes" (one)
	Path           string
	Support        bool
	Guess          bool // from comparing a preview with main: see compareWithMain
}

// mockupChanges is the name of a preview's list of its pull request's
// changes to docs/mockups, next to its mockups/: GitHub's pull request
// files, written by .github/workflows/pages.yml.
const mockupChanges = "mockup-changes.json"

type fileChange struct {
	Filename         string `json:"filename"`
	Status           string `json:"status"`
	PreviousFilename string `json:"previous_filename"`
}

// mockupFile is the path in docs/mockups of repository file name, or ""
// for a file outside it or a path that is not plain.
func mockupFile(name string) string {
	rel, ok := strings.CutPrefix(name, "docs/mockups/")
	if !ok || rel == "" || rel == "." || rel == ".." || path.Clean(rel) != rel ||
		strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "../") {
		return ""
	}
	return rel
}

// proposedMockups lists what each preview in pv proposes for the mockups,
// newest pull request first, by file within one. A preview's
// mockup-changes.json says what its pull request changes; a preview
// published before those lists existed is compared with main's mockups
// (site/mockups) instead.
func proposedMockups(site string, p *Plan, pv []Preview) ([]Proposed, error) {
	var out []Proposed
	for _, pr := range pv {
		rows, err := previewChanges(site, pr)
		if err != nil {
			return nil, err
		}
		for i := range rows {
			r := &rows[i]
			r.PR = pr
			r.Support = !strings.HasSuffix(r.File, ".html") || strings.Contains(r.File, "/")
			if r.Support {
				continue
			}
			if inc, s := place(p, r.File); s != nil {
				r.ID, r.Name = inc.ID+s.Letter, s.Name
			} else if inc != nil {
				r.ID = inc.ID
			}
		}
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].File < rows[j].File })
		out = append(out, rows...)
	}
	return out, nil
}

// previewChanges lists the rows of one preview, without PR, ID or Name.
func previewChanges(site string, pr Preview) ([]Proposed, error) {
	dir := fmt.Sprintf("pr-preview/pr-%d", pr.Num)
	onMain := func(f string) (bool, error) {
		_, err := os.Stat(filepath.Join(site, "mockups", filepath.FromSlash(f)))
		if os.IsNotExist(err) {
			return false, nil
		}
		return err == nil, err
	}
	b, err := os.ReadFile(filepath.Join(site, dir, mockupChanges))
	if os.IsNotExist(err) {
		return compareWithMain(site, dir)
	}
	if err != nil {
		return nil, err
	}
	var changes []fileChange
	if err := json.Unmarshal(b, &changes); err != nil {
		// One preview must not stop the site's build: its mockups are
		// compared with main's instead.
		fmt.Fprintf(os.Stderr, "::warning::%s/%s: %v\n", dir, mockupChanges, err)
		return compareWithMain(site, dir)
	}
	same := func(f string) (bool, error) {
		a, err := os.ReadFile(filepath.Join(site, dir, "mockups", filepath.FromSlash(f)))
		if os.IsNotExist(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		b, err := os.ReadFile(filepath.Join(site, "mockups", filepath.FromSlash(f)))
		// The site's bars differ (a preview's trail goes through it).
		return err == nil && bytes.Equal(stripBar(a), stripBar(b)), err
	}
	var out []Proposed
	for _, c := range changes {
		if old := mockupFile(c.PreviousFilename); old != "" && old != mockupsIndex && c.Status == "renamed" {
			if ok, err := onMain(old); err != nil {
				return nil, err
			} else if ok {
				out = append(out, Proposed{File: old, Kind: "removes", Path: urlPath("mockups/" + old)})
			}
		}
		f := mockupFile(c.Filename)
		if f == "" || f == mockupsIndex {
			continue
		}
		merged, err := onMain(f)
		if err != nil {
			return nil, err
		}
		row := Proposed{File: f, Kind: "new", Path: urlPath(dir + "/mockups/" + f)}
		switch {
		case c.Status == "removed" && merged:
			row.Kind, row.Path = "removes", urlPath("mockups/"+f)
		case c.Status == "removed":
			continue // a file of its base branch, not on main
		case merged:
			// A file the list says it adds can reach main first: a
			// stacked pull request's base merged since it was published.
			if eq, err := same(f); err != nil {
				return nil, err
			} else if eq {
				continue
			}
			row.Kind = "edits"
		}
		out = append(out, row)
	}
	return out, nil
}

// compareWithMain lists the mockup pages of the preview in dir that main's
// mockups lack (new) or differ from (edits). It cannot tell the pull
// request's changes from its base's, or from main's since the preview
// was published.
func compareWithMain(site, dir string) ([]Proposed, error) {
	rel := dir + "/mockups"
	names, err := htmlFiles(filepath.Join(site, rel))
	if err != nil {
		return nil, err
	}
	var out []Proposed
	for _, name := range names {
		b, err := os.ReadFile(filepath.Join(site, rel, name))
		if err != nil {
			return nil, err
		}
		kind := "new"
		switch old, err := os.ReadFile(filepath.Join(site, "mockups", name)); {
		case err == nil && bytes.Equal(stripBar(old), stripBar(b)):
			continue
		case err == nil:
			kind = "edits"
		case !os.IsNotExist(err):
			return nil, err
		}
		out = append(out, Proposed{File: name, Kind: kind, Path: urlPath(rel + "/" + name), Guess: true})
	}
	return out, nil
}

// urlPath escapes each segment of the site path p for a link: a name
// with "#" or "?" is a file, not a fragment or query.
func urlPath(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		parts[i] = url.PathEscape(s)
	}
	return strings.Join(parts, "/")
}

// mockupsIndex is the list of the mockups this tool writes in their
// directory; it is not a mockup.
const mockupsIndex = "index.html"

// htmlFiles lists the mockup pages of dir: its .html files but
// mockupsIndex. A missing dir has none.
func htmlFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".html") && e.Name() != mockupsIndex {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

// inline draws a PLAN.md cell: `code` spans and **bold**, everything
// else as text. html/template escapes the text parts.
func inline(s string) template.HTML { return inlineLinked(s, "") }

// briefFile is a code span that is a slice brief's path; briefPath finds
// one in text, after a start or a character no path holds, so that a
// longer path or a URL ending in one is not linked.
var (
	briefFile = regexp.MustCompile(`^docs/briefs/[A-Za-z0-9._-]+\.md$`)
	briefPath = regexp.MustCompile(`(^|[^A-Za-z0-9._/-])(docs/briefs/[A-Za-z0-9._-]+\.md)`)
)

// blobBase is the start of a link to a file of repo at the branch ref on
// GitHub, each of ref's parts escaped for a URL path.
func blobBase(repo, ref string) string {
	parts := strings.Split(ref, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return "https://github.com/" + repo + "/blob/" + strings.Join(parts, "/") + "/"
}

// inlineLinked draws a cell as inline does and, when base (blobBase) is
// set, makes each brief's path (a code span that is one, or one in the
// text) a link to the file under base.
func inlineLinked(s, base string) template.HTML {
	link := func(path, label string) string {
		if base == "" {
			return label
		}
		href := template.HTMLEscapeString(base + path)
		return `<a href="` + href + `">` + label + "</a>"
	}
	var b strings.Builder
	parts := strings.Split(s, "`")
	for i, part := range parts {
		esc := template.HTMLEscapeString(part)
		switch {
		case i%2 == 1 && i < len(parts)-1:
			code := "<code>" + esc + "</code>"
			if briefFile.MatchString(part) {
				code = link(part, code)
			}
			b.WriteString(code)
		case i%2 == 1:
			b.WriteString("`" + esc) // an unclosed backtick is text
		default:
			// A path holds no character the escape changes.
			esc = briefPath.ReplaceAllStringFunc(esc, func(m string) string {
				sub := briefPath.FindStringSubmatch(m)
				return sub[1] + link(sub[2], sub[2])
			})
			bold := strings.Split(esc, "**")
			for j, x := range bold {
				if j%2 == 1 && j < len(bold)-1 {
					b.WriteString("<b>" + x + "</b>")
				} else {
					if j%2 == 1 {
						b.WriteString("**")
					}
					b.WriteString(x)
				}
			}
		}
	}
	return template.HTML(b.String()) // #nosec G203 -- every part above is escaped
}

// detailLines is a slice's detail as the plan page's short list: split
// at each "; " outside a code span (a backtick with no closing one is
// text, as inline draws it), empty parts dropped, each part drawn by
// inlineLinked with base.
func detailLines(base, s string) []template.HTML {
	var out []template.HTML
	add := func(part string) {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, inlineLinked(part, base))
		}
	}
	code, start := false, 0
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '`' && (code || strings.IndexByte(s[i+1:], '`') >= 0):
			code = !code
		case !code && strings.HasPrefix(s[i:], "; "):
			add(s[start:i])
			start = i + 2
			i++
		}
	}
	add(s[start:])
	return out
}

// statusClass maps a status to the page's badge style.
func statusClass(s string) string {
	switch strings.ToLower(s) {
	case "done":
		return "done"
	case "now", "in progress", "in review":
		return "now"
	default:
		return "later"
	}
}

//go:embed *.tmpl
var tmplFS embed.FS

// pages are the site's pages and the mockups' bar; the functions that need the repository
// are set for each render.
var pages = template.Must(template.New("").Funcs(funcs("", "")).ParseFS(tmplFS, "*.tmpl"))

// funcs are the templates' functions for repo, with the plan page's brief
// links on its branch ref (main when empty).
func funcs(repo, ref string) template.FuncMap {
	if ref == "" {
		ref = "main"
	}
	return template.FuncMap{
		"inline":      inline,
		"inc":         func(i int) int { return i + 1 },
		"detail":      func(s string) []template.HTML { return detailLines(blobBase(repo, ref), s) },
		"thousands":   thousands,
		"reviewLabel": reviewLabel,
		"class":       statusClass,
		"title":       func(s string) string { return strings.ToUpper(s[:1]) + s[1:] },
		"join":        joinAnd,
		"dur":         duration,
		"byjobs":      byJobs,
		"prurl":       func(n int) string { return fmt.Sprintf("https://github.com/%s/pull/%d", repo, n) },
		"docurl":      func(path string) string { return blobBase(repo, ref) + path },
		"runurl":      func(id int64) string { return fmt.Sprintf("https://github.com/%s/actions/runs/%d", repo, id) },
	}
}

// duration writes d to the minute: "6 min", "2 h 5 min", "3 d 4 h".
func duration(d time.Duration) string {
	m := int(d.Round(time.Minute) / time.Minute)
	switch {
	case m == 0 && d > 0:
		return "under 1 min"
	case m < 60:
		return fmt.Sprintf("%d min", m)
	case m < 24*60:
		return fmt.Sprintf("%d h %d min", m/60, m%60)
	default:
		return fmt.Sprintf("%d d %d h", m/(24*60), m%(24*60)/60)
	}
}

// Page is what the templates draw.
type Page struct {
	Repo     string
	Preview  int    // the pull request this page previews; 0 for main
	Ref      string // the branch the plan page's brief links and the backlog page's links point at; main when empty
	Plan     *Plan
	Tree     *Tree    // the tech tree; nil when the plan and techtree.json do not fit
	Backlog  *Backlog // nil without docs/BACKLOG.md
	Journal  *Journal
	Zone     string // where the journal's days start
	Loose    []string
	Mockups  []Mockup // every mockup, for mockups/index.html
	Previews []Preview
	Proposed []Proposed // main's pages only
	Crumbs   []Crumb    // the trail of the page being drawn
	Health   *Health    // main's pages only, when there are numbers or reviews
	Roi      *Roi       // main's pages only, when the site has tooling ROI numbers
	Review   *Review    // the review page being drawn
	Month    *Month     // the journal's month page being drawn
	// HandChecks: the site has the hand checks that tools/handcheck
	// publishes under handcheck/; main's pages only.
	HandChecks bool
}

func (p Page) PRURL(n int) string { return fmt.Sprintf("https://github.com/%s/pull/%d", p.Repo, n) }

// reviewLabel names review r in a trail and a list: its title without
// "Repo health review: ".
func reviewLabel(r *Review) string {
	if r == nil {
		return ""
	}
	return strings.TrimPrefix(r.Title, "Repo health review: ")
}

// render draws page name ("journal", "plan", "techtree", "backlog", "mockups", "health", "roi",
// "review" or "month") of p.
func render(name string, p Page) ([]byte, error) {
	p.Crumbs = trail(p.Preview, name, "")
	switch name {
	case "review":
		p.Crumbs = trail(p.Preview, name, reviewLabel(p.Review))
	case "month":
		p.Crumbs = trail(p.Preview, name, p.Month.Name)
	}
	t, err := pages.Clone()
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if err := t.Funcs(funcs(p.Repo, p.Ref)).ExecuteTemplate(&b, name+".html.tmpl", p); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// hasHandChecks reports whether the site has the hand checks' list,
// handcheck/index.html (tools/handcheck writes it), as a regular file.
// The journal links it without a count: the list itself says which runs
// it accepts.
func hasHandChecks(site string) bool {
	fi, err := os.Lstat(filepath.Join(site, "handcheck", "index.html"))
	return err == nil && fi.Mode().IsRegular()
}
