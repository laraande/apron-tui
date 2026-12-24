package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Crumb is one step of a page's breadcrumb trail: the site's root (the
// journal), a pull request's preview, the plan or the mockups list, and
// a mockup. Href is relative to the page, so a trail works on the site
// and in a preview alike; the last crumb, the page itself, has none.
type Crumb struct{ Name, Href string }

// trail is the breadcrumb trail of a page: page is "journal", "plan",
// "techtree", "backlog", "mockups" (the list), "health", "roi", or "mockup", "review" or "month" (a
// month of the journal, journal/2026-12.html), whose name is name. In the preview
// of pull request n (preview > 0) the trail goes through that preview's
// pages: apron-tui › PR #n preview › Mockups › M2.2c sidebar.
func trail(preview int, page, name string) []Crumb {
	up := "./" // from the page to its journal: the site's root, or the preview's
	if page == "techtree" || page == "mockups" || page == "mockup" || page == "review" || page == "month" {
		up = "../"
	}
	root := up
	if preview > 0 {
		root = strings.TrimPrefix(up, "./") + "../../"
	}
	c := []Crumb{{"apron-tui", root}}
	if preview > 0 {
		c = append(c, Crumb{fmt.Sprintf("PR #%d preview", preview), up})
	}
	switch page {
	case "plan":
		c = append(c, Crumb{Name: "Plan"})
	case "techtree":
		c = append(c, Crumb{Name: "Tech tree"})
	case "backlog":
		c = append(c, Crumb{Name: "Backlog"})
	case "mockups":
		c = append(c, Crumb{Name: "Mockups"})
	case "mockup":
		c = append(c, Crumb{"Mockups", "./"}, Crumb{Name: name})
	case "health":
		c = append(c, Crumb{Name: "Health"})
	case "roi":
		c = append(c, Crumb{Name: "Tooling ROI"})
	case "review":
		c = append(c, Crumb{"Health", "../health.html"}, Crumb{Name: name})
	case "month":
		c = append(c, Crumb{Name: name})
	}
	c[len(c)-1].Href = ""
	return c
}

// mockupTitle names mockup page name in a trail: its increment or slice
// in p (M2.2c sidebar, M2.2), or the file's name without .html.
func mockupTitle(p *Plan, name string) string {
	switch inc, s := place(p, name); {
	case s != nil:
		return inc.ID + s.Letter + " " + s.Name
	case inc != nil:
		return inc.ID
	}
	return strings.TrimSuffix(name, ".html")
}

// The bar the site adds to its copy of each mockup, between these
// markers, right after <body>. The files in docs/mockups never have it:
// a merged mockup stays as it was chosen.
const (
	barStart = "<!--pages-index:crumbs-->"
	barEnd   = "<!--/pages-index:crumbs-->"
	barOpen  = "<style>#pages-index-crumbs " // how the "bar" template starts
)

var (
	// A <body> tag; a quoted attribute value may hold a ">".
	bodyTag = regexp.MustCompile(`(?i)<body(?:\s(?:[^>"']|"[^"]*"|'[^']*')*)?>`)
	// What may come before it and hold a "<body>" that is not the tag.
	notTags = regexp.MustCompile(`(?is)<!--.*?-->|<script\b.*?</script\s*>|<style\b.*?</style\s*>`)
)

// bodyEnd is the offset just past page b's <body> tag, skipping comments,
// scripts and styles before it; -1 for a page without one. Each part of b
// is searched about once.
func bodyEnd(b []byte) int {
	t := bodyTag.FindIndex(b)
	if t == nil {
		return -1
	}
	pos := 0
	for {
		n := notTags.FindIndex(b[pos:])
		if n == nil || pos+n[0] > t[0] {
			return t[1]
		}
		pos += n[1]
		if pos > t[0] { // that <body> was in it: look past it
			next := bodyTag.FindIndex(b[pos:])
			if next == nil {
				return -1
			}
			t = []int{pos + next[0], pos + next[1]}
		}
	}
}

// stripBar gives page b without the site's bar: the mockup as committed.
// It is the inverse of addBars: a marked block is the bar only where
// addBars would have put it, after the <body> tag of the page without it.
// Markers anywhere else are the mockup's own and stay, so they cannot
// hide an edit from the comparisons.
func stripBar(b []byte) []byte {
	start, end := []byte(barStart), []byte(barEnd)
	for off := 0; ; {
		i := bytes.Index(b[off:], start)
		if i < 0 {
			return b
		}
		i += off
		j := bytes.Index(b[i:], end)
		if j < 0 {
			return b
		}
		// Only a block that looks like the bar is tried: it opens as
		// renderBar's do, and holds no other start marker (a mockup's own
		// unclosed one would take in the bar after it).
		if inner := b[i+len(start) : i+j]; bytes.HasPrefix(inner, []byte(barOpen)) && !bytes.Contains(inner, start) {
			c := append(b[:i:i], b[i+j+len(end):]...)
			if bodyEnd(c) == i {
				return c
			}
		}
		off = i + len(start)
	}
}

// addBars puts the breadcrumb bar in each mockup page of dir (names), in
// place of the one an earlier run added. A page without a <body> tag is
// left as it is, with a warning.
func addBars(dir string, preview int, p *Plan, names []string) error {
	for _, name := range names {
		file := filepath.Join(dir, name)
		b, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		b = stripBar(b)
		e := bodyEnd(b)
		if e < 0 {
			fmt.Fprintf(os.Stderr, "::warning::%s: no <body> tag, so no breadcrumb bar\n", name)
			continue
		}
		nav, err := renderBar(trail(preview, "mockup", mockupTitle(p, name)))
		if err != nil {
			return err
		}
		out := make([]byte, 0, len(b)+len(nav))
		out = append(out, b[:e]...)
		out = append(out, nav...)
		out = append(out, b[e:]...)
		if err := os.WriteFile(file, out, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// renderBar draws the bar of trail c, between the markers.
func renderBar(c []Crumb) ([]byte, error) {
	t, err := pages.Clone() // html/template cannot clone a set that has run
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	b.WriteString(barStart)
	if err := t.ExecuteTemplate(&b, "bar", c); err != nil {
		return nil, err
	}
	b.WriteString(barEnd)
	return b.Bytes(), nil
}
