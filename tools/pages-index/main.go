// Command pages-index writes the index page of the GitHub Pages site
// (docs/PLAN.md and docs/mockups, published by .github/workflows/pages.yml):
// every increment with its status, pull requests and mockups, and the open
// pull requests' previews. It is repo tooling, not part of apron-tui.
//
//	pages-index -site <dir> -plan <PLAN.md> [-prs <open.json>]
//	pages-index -site <dir> -plan <PLAN.md> -preview <n>
//
// Without -preview it writes <dir>/index.html, with the mockups of
// <dir>/mockups and the previews under <dir>/pr-preview. With -preview n it
// writes <dir>/pr-preview/pr-n/index.html for that pull request's plan and
// mockups. -prs is the JSON of open pull requests ([{"number":1,"title":"…"}]),
// for the previews' titles.
package main

import (
	"encoding/json/v2"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
)

func main() {
	os.Exit(report(run(os.Args[1:]), os.Stderr))
}

// report writes err, if any, and gives the exit code.
func report(err error, stderr io.Writer) int {
	if err == nil {
		return 0
	}
	fmt.Fprintln(stderr, "pages-index:", err)
	return 1
}

var repoName = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

func run(args []string) error {
	fs := flag.NewFlagSet("pages-index", flag.ContinueOnError)
	fs.SetOutput(io.Discard) // errors come back to report
	site := fs.String("site", "", "the site directory (a gh-pages checkout)")
	planFile := fs.String("plan", "", "docs/PLAN.md")
	prsFile := fs.String("prs", "", "JSON of the open pull requests, for the previews' titles")
	preview := fs.Int("preview", 0, "write the index of this pull request's preview")
	repo := fs.String("repo", os.Getenv("GITHUB_REPOSITORY"), "owner/name, for the pull request links")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *site == "" || *planFile == "" || fs.NArg() != 0 {
		return fmt.Errorf("usage: pages-index -site <dir> -plan <PLAN.md> [-prs <file>] [-preview <n>]")
	}
	if !repoName.MatchString(*repo) {
		return fmt.Errorf("-repo %q is not owner/name", *repo)
	}
	src, err := os.ReadFile(*planFile)
	if err != nil {
		return err
	}
	plan, err := ParsePlan(string(src))
	if err != nil {
		return fmt.Errorf("%s: %w", *planFile, err)
	}
	pg := Page{Repo: *repo, Preview: *preview, Plan: plan}
	dir := *site
	if *preview > 0 {
		dir = filepath.Join(*site, "pr-preview", fmt.Sprintf("pr-%d", *preview))
	} else if *preview < 0 {
		return fmt.Errorf("-preview %d", *preview)
	}
	names, err := htmlFiles(filepath.Join(dir, "mockups"))
	if err != nil {
		return err
	}
	pg.Loose = attachMockups(plan, names)
	if *preview == 0 {
		titles := map[int]string{}
		if *prsFile != "" {
			b, err := os.ReadFile(*prsFile)
			if err != nil {
				return err
			}
			var prs []struct {
				Number int    `json:"number"`
				Title  string `json:"title"`
			}
			if err := json.Unmarshal(b, &prs); err != nil {
				return fmt.Errorf("%s: %w", *prsFile, err)
			}
			for _, p := range prs {
				titles[p.Number] = p.Title
			}
		}
		if pg.Previews, err = previews(*site, titles); err != nil {
			return err
		}
	}
	out, err := render(pg)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "index.html"), out, 0o644)
}
