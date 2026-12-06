package main

import (
	"path"
	"regexp"
	"strings"
	"testing"
)

var crumbHref = regexp.MustCompile(`<a href="([^"]*)">([^<]*)</a>`)

// crumbTargets follows each crumb's href from page (a path on the site) and
// returns where each lands, by name.
func crumbTargets(t *testing.T, page string, html string) map[string]string {
	t.Helper()
	i := strings.Index(html, `<nav class="crumbs"`)
	if i < 0 {
		t.Fatalf("%s has no breadcrumb", page)
	}
	nav := html[i : i+strings.Index(html[i:], "</nav>")]
	out := map[string]string{}
	for _, m := range crumbHref.FindAllStringSubmatch(nav, -1) {
		out[m[2]] = path.Clean(path.Join(path.Dir(page), m[1])) + "/"
	}
	return out
}

func TestCrumbsLeadBackToTheSite(t *testing.T) {
	f := newPubFixture(t)
	bare := pagesRemote(t)
	pubGit(t, f.o.checkout, "remote", "set-url", "origin", bare)
	files := map[string][]byte{"index.html": []byte("page"), "run.json": validRun(7, "36a11a11b205"+strings.Repeat("d", 28), "2026-12-05T11:31:12-08:00", "me", 0)}
	if err := pushRun(f.o.checkout, "origin", 7, "36a11a11b205/20261205-113112-mac", files); err != nil {
		t.Fatal(err)
	}
	// The site is served from /site/: the journal is /site/.
	for page, want := range map[string]map[string]string{
		"/site/handcheck/index.html":      {"apron-tui": "/site/"},
		"/site/handcheck/pr-7/index.html": {"apron-tui": "/site/", "Hand checks": "/site/handcheck/"},
	} {
		got := crumbTargets(t, page, remoteFile(t, bare, strings.TrimPrefix(page, "/site/")))
		for name, to := range want {
			if got[name] != to {
				t.Errorf("%s: %q goes to %q, want %q", page, name, got[name], to)
			}
		}
	}
}

func TestRunPageCrumbs(t *testing.T) {
	run := "/site/handcheck/pr-7/36a11a11b205/20261205-113112-mac/"
	got := crumbTargets(t, run+"index.html", string(crumbsHTML(runCrumbs("7", "36a11a11b205", ""))))
	want := map[string]string{"apron-tui": "/site/", "Hand checks": "/site/handcheck/", "#7": "/site/handcheck/pr-7/"}
	for name, to := range want {
		if got[name] != to {
			t.Errorf("%q goes to %q, want %q", name, got[name], to)
		}
	}
	if _, linked := got["run at 36a11a11b205"]; linked {
		t.Error("the page links itself")
	}
	// A scenario's page of several: the run's index is a step back.
	got = crumbTargets(t, run+"1-a.html", string(crumbsHTML(runCrumbs("7", "36a11a11b205", "handcheck/a.hc"))))
	if got["run at 36a11a11b205"] != run {
		t.Errorf("the run's index: %q", got["run at 36a11a11b205"])
	}
}

func TestPublishedPageHasCrumbs(t *testing.T) {
	f, _, _ := publishFixture(t)
	var out strings.Builder
	p := preparePublish(f.o, []*report{f.rep}, nil, &out)
	if p == nil || len(p.reasons) > 0 {
		t.Fatalf("not publishable:\n%s", out.String())
	}
	page := string(p.files["index.html"])
	if !strings.Contains(page, `<a href="../../../../">apron-tui</a>`) || !strings.Contains(page, `<a href="../../">#7</a>`) {
		t.Errorf("the run's page lacks its breadcrumb")
	}
}

func TestRunPageCrumbsAboveTheTitle(t *testing.T) {
	f, _, _ := publishFixture(t)
	var out strings.Builder
	p := preparePublish(f.o, []*report{f.rep}, nil, &out)
	page := string(p.files["index.html"])
	nav, h1 := strings.Index(page, `<nav class="crumbs"`), strings.Index(page, "<h1>")
	if nav < 0 || h1 < 0 || nav > h1 {
		t.Errorf("the breadcrumb is not above the title (nav %d, h1 %d)", nav, h1)
	}
}
