package main

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// mockupName is docs/mockups/<id><slice>-<words>.html: m2.2a-render.html
// for slice a of M2.2, m3.x-commands.html for M3.x, m2.1d2-limits.html for
// slice d of M2.1 (the digits after a slice letter name its part).
var mockupName = regexp.MustCompile(`^m([0-9]+(?:\.(?:[0-9]+|x))?)([a-z]?)[0-9]*-[A-Za-z0-9._-]*\.html$`)

// attachMockups links each mockup page in names to its increment or slice;
// the pages that match none are returned.
func attachMockups(p *Plan, names []string) (loose []string) {
	sort.Strings(names)
	for _, name := range names {
		m := mockupName.FindStringSubmatch(name)
		var inc *Increment
		if m != nil {
			for _, i := range p.Increments {
				if i.ID == "M"+m[1] {
					inc = i
				}
			}
		}
		switch {
		case inc == nil:
			loose = append(loose, name)
		case m[2] == "":
			inc.Mockups = append(inc.Mockups, name)
		default:
			found := false
			for _, s := range inc.Slices {
				if s.Letter == m[2] {
					s.Mockups = append(s.Mockups, name)
					found = true
				}
			}
			if !found {
				inc.Mockups = append(inc.Mockups, name)
			}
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
}

var previewDir = regexp.MustCompile(`^pr-([0-9]+)$`)

// previews lists site/pr-preview/pr-<n>, with titles where titles has them.
func previews(site string, titles map[int]string) ([]Preview, error) {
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
		out = append(out, Preview{Num: n, Title: titles[n], Path: path})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Num > out[j].Num })
	return out, nil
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
func inline(s string) template.HTML {
	var b strings.Builder
	parts := strings.Split(s, "`")
	for i, part := range parts {
		esc := template.HTMLEscapeString(part)
		switch {
		case i%2 == 1 && i < len(parts)-1:
			b.WriteString("<code>" + esc + "</code>")
		case i%2 == 1:
			b.WriteString("`" + esc) // an unclosed backtick is text
		default:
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

// pages are the site's two pages; the functions that need the repository
// are set for each render.
var pages = template.Must(template.New("").Funcs(funcs("")).ParseFS(tmplFS, "*.tmpl"))

func funcs(repo string) template.FuncMap {
	return template.FuncMap{
		"inline": inline,
		"class":  statusClass,
		"dur":    duration,
		"byjobs": byJobs,
		"prurl":  func(n int) string { return fmt.Sprintf("https://github.com/%s/pull/%d", repo, n) },
		"runurl": func(id int64) string { return fmt.Sprintf("https://github.com/%s/actions/runs/%d", repo, id) },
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
	Preview  int // the pull request this page previews; 0 for main
	Plan     *Plan
	Journal  *Journal
	Zone     string // where the journal's days start
	Loose    []string
	Mockups  []Mockup // every mockup, for mockups/index.html
	Previews []Preview
}

func (p Page) PRURL(n int) string { return fmt.Sprintf("https://github.com/%s/pull/%d", p.Repo, n) }

// render draws page name ("journal", "plan" or "mockups") of p.
func render(name string, p Page) ([]byte, error) {
	t, err := pages.Clone()
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if err := t.Funcs(funcs(p.Repo)).ExecuteTemplate(&b, name+".html.tmpl", p); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
