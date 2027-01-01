// Command pages-index writes the front pages of the GitHub Pages site
// (published by .github/workflows/pages.yml): index.html, links to
// the site's reports, what each lane of docs/PLAN.md builds now and next
// (from its "Two lanes" and the open pull requests), and the project journal, today first and then the
// days before it, a line each that opens, built from GitHub's
// pull requests and workflow runs and the notes in docs/journal, with a
// page per month in journal/ that has each of its days in full; and
// plan.html, every increment of docs/PLAN.md with its status, pull
// requests and mockups; and tech-tree/index.html, the same plan as a
// map of capabilities and what each needs (techtree.json); and backlog.html, what docs/BACKLOG.md and
// docs/TOOLING.md hold, counted, with the trend of the days' counts, which
// the site keeps in data/backlog; and mockups/index.html, the list of every mockup,
// when there are any, with the ones open pull requests propose; and on
// main, health.html, the repo's health from the days' numbers the site
// keeps in data/health and the reviews of -health (docs/health), with a
// page per review in health/; and on main, roi.html, the tooling ROI
// scorecard and charts, from the days' numbers that tools/roi measures on
// the maintainer's machine and `make roi` adds to the site's data/roi
// (no data, no page); and on main, a link to the hand checks
// that tools/handcheck publishes under handcheck/, when there are some.
// Every page but the site's front page has a breadcrumb trail, and the site's copy of each mockup gets
// one as a bar after <body> (the files in docs/mockups are left as they
// are). It is repo tooling, not part of apron-tui.
//
//	pages-index -site <dir> -plan <PLAN.md> [-prs <file>] [-runs <file>] [-jobs <file>] [-notes <dir>] [-health <dir>] [-backlog <BACKLOG.md> [-tooling <TOOLING.md>]] [-zone <name>]
//	pages-index -site <dir> -plan <PLAN.md> -preview <n> [-ref <branch>] [the same]
//
// Without -preview it writes the pages above in <dir>, with the mockups of <dir>/mockups and the
// previews under <dir>/pr-preview: what each open pull request's preview
// changes in the mockups, from its mockup-changes.json (its pull request's
// files, written by the workflow), or for a preview without one, its
// mockups that <dir>/mockups lacks or differs from. A closed pull
// request's leftover preview proposes nothing, when -prs lists them. With -preview n it writes them in
// <dir>/pr-preview/pr-n for that pull request's plan, backlog, notes and mockups;
// -ref (default main) is the branch that the plan page's brief links and
// the backlog page's links point at.
// The JSON files are GitHub's, cut down by .github/scripts/pages-publish.sh:
// -prs the pull requests ([{"number":1,"title":"…","state":"open","draft":false,"fork":false,"created_at":"…","merged_at":null,"body":"…"}]),
// -runs the workflow runs, -jobs the jobs of failed runs by run id.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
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

// branchName reports whether s can be the branch -ref takes: parts
// joined by "/", none of them empty, "." or "..", and no control
// character (git refuses each). Its other characters are escaped in the
// links (blobBase), so any branch git allows builds its preview.
func branchName(s string) bool {
	for _, part := range strings.Split(s, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return !strings.ContainsFunc(s, unicode.IsControl)
}

func run(args []string) error {
	fs := flag.NewFlagSet("pages-index", flag.ContinueOnError)
	fs.SetOutput(io.Discard) // errors come back to report
	site := fs.String("site", "", "the site directory (a gh-pages checkout)")
	planFile := fs.String("plan", "", "docs/PLAN.md")
	prsFile := fs.String("prs", "", "JSON of the pull requests")
	runsFile := fs.String("runs", "", "JSON of the workflow runs")
	jobsFile := fs.String("jobs", "", "JSON of the failed runs' jobs, by run id")
	notesDir := fs.String("notes", "", "the journal notes (docs/journal)")
	healthReviews := fs.String("health", "", "the repo health reviews (docs/health)")
	backlogFile := fs.String("backlog", "", "docs/BACKLOG.md, for the backlog page")
	toolingFile := fs.String("tooling", "", "docs/TOOLING.md, for its counts on the backlog page")
	nowFlag := fs.String("now", "", "the time to build for (RFC 3339; default now)")
	// The journal's days run midnight to midnight here: the project's
	// working day. GitHub's times are UTC, where an evening's work in the
	// Americas lands on the next day.
	zone := fs.String("zone", "UTC", "the time zone of the journal's days (IANA name)")
	preview := fs.Int("preview", 0, "write the index of this pull request's preview")
	repo := fs.String("repo", os.Getenv("GITHUB_REPOSITORY"), "owner/name, for the repository and pull request links")
	// A preview's plan names its pull request's new brief, which is on
	// main only after the merge.
	ref := fs.String("ref", "main", "the branch the plan page's brief links and the backlog page's links point at (a preview's: its pull request's branch)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *site == "" || *planFile == "" || fs.NArg() != 0 {
		return fmt.Errorf("usage: pages-index -site <dir> -plan <PLAN.md> [-prs <file>] [-runs <file>] [-jobs <file>] [-notes <dir>] [-backlog <BACKLOG.md> [-tooling <TOOLING.md>]] [-preview <n> [-ref <branch>]]")
	}
	if !repoName.MatchString(*repo) {
		return fmt.Errorf("-repo %q is not owner/name", *repo)
	}
	if !branchName(*ref) {
		return fmt.Errorf("-ref %q is not a branch name", *ref)
	}
	src, err := os.ReadFile(*planFile)
	if err != nil {
		return err
	}
	plan, err := ParsePlan(string(src))
	if err != nil {
		return fmt.Errorf("%s: %w", *planFile, err)
	}
	for _, w := range plan.Warnings {
		fmt.Fprintf(os.Stderr, "::warning::%s: %s\n", *planFile, w)
	}
	now := time.Now()
	if *nowFlag != "" {
		if now, err = time.Parse(time.RFC3339, *nowFlag); err != nil {
			return fmt.Errorf("-now: %w", err)
		}
	}
	loc, err := time.LoadLocation(*zone)
	if err != nil {
		return fmt.Errorf("-zone: %w", err)
	}
	var data Data
	if err := readJSON(*prsFile, &data.PRs); err != nil {
		return err
	}
	if err := readJSON(*runsFile, &data.Runs); err != nil {
		return err
	}
	if err := readJSON(*jobsFile, &data.Jobs); err != nil {
		return err
	}
	if data.Notes, err = loadNotes(*notesDir, loc); err != nil {
		return err
	}
	plan.track(data.PRs)
	pg := Page{Repo: *repo, Preview: *preview, Ref: *ref, Plan: plan, Journal: buildJournal(now, loc, plan, data), Zone: loc.String()}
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
	if err := addBars(filepath.Join(dir, "mockups"), *preview, plan, names); err != nil {
		return err
	}
	pg.Loose = attachMockups(plan, names)
	pg.Mockups = mockupList(plan, pg.Loose)
	if *preview == 0 {
		open := map[int]ghPR{}
		for _, p := range data.PRs {
			if p.State == "" || p.State == "open" {
				open[p.Number] = p
			}
		}
		if pg.Previews, err = previews(*site, open); err != nil {
			return err
		}
		// A closed pull request's preview stays when its removal did
		// not run: it is not listed, and its mockups are not proposed.
		// Without the list of pull requests (its fetch failed), every
		// preview counts.
		pv := pg.Previews
		if len(data.PRs) > 0 {
			pv = nil
			for _, p := range pg.Previews {
				if _, ok := open[p.Num]; ok {
					pv = append(pv, p)
				}
			}
		}
		if pg.Proposed, err = proposedMockups(*site, plan, pv); err != nil {
			return err
		}
		pg.Previews = pv
		linkProposed(pg.Previews, pg.Proposed)
		// The health page is main's: the days' numbers the site keeps,
		// and the reviews.
		days, err := loadSnapshots(*site)
		if err != nil {
			return err
		}
		reviews, err := loadReviews(*healthReviews)
		if err != nil {
			return err
		}
		pg.Health = buildHealth(days, reviews)
		// The tooling ROI page: the days' numbers `make roi` adds to the
		// site from the maintainer's machine.
		roiDays, err := loadRoi(*site)
		if err != nil {
			return err
		}
		pg.Roi = buildRoi(roiDays)
		pg.HandChecks = hasHandChecks(*site)
	}
	type file struct {
		page, out string
		review    *Review
		month     *Month
	}
	files := []file{{page: "journal", out: "index.html"}, {page: "plan", out: "plan.html"}}
	// The tech tree, unless the plan names something techtree.json does
	// not: the tests on the real plan catch that before a merge, and here
	// it costs this page only.
	if err := os.RemoveAll(filepath.Join(dir, "tech-tree")); err != nil {
		return err
	}
	tech, err := loadTech(techData)
	if err != nil {
		return err
	}
	if pg.Tree, err = buildTree(plan, tech); err != nil {
		fmt.Fprintf(os.Stderr, "::warning::no tech tree page: %s\n", strings.ReplaceAll(err.Error(), "\n", "; "))
	} else {
		files = append(files, file{page: "techtree", out: filepath.Join("tech-tree", "index.html")})
	}
	// The backlog, likewise: a file whose form changed costs this page only.
	if err := os.RemoveAll(filepath.Join(dir, "backlog.html")); err != nil {
		return err
	}
	if pg.Backlog, err = loadBacklog(*backlogFile, *toolingFile); err != nil {
		fmt.Fprintf(os.Stderr, "::warning::no backlog page: %s\n", err)
	}
	if pg.Backlog != nil {
		today := now.In(loc)
		if *preview == 0 { // a preview shows its counts, and keeps none
			if err := saveBacklogDay(*site, pg.Backlog.day(today.Format(time.DateOnly))); err != nil {
				return err
			}
		}
		days, err := loadBacklogDays(*site, backlogHistory)
		if err != nil {
			return err
		}
		pg.Backlog.addTrend(days, today)
		files = append(files, file{page: "backlog", out: "backlog.html"})
	}
	if len(pg.Mockups) > 0 || len(pg.Proposed) > 0 {
		files = append(files, file{page: "mockups", out: filepath.Join("mockups", mockupsIndex)})
	}
	// The month pages are written whole each time, so a day that leaves
	// the data (a pull request deleted, a note removed) leaves its page.
	if err := os.RemoveAll(filepath.Join(dir, "journal")); err != nil {
		return err
	}
	for _, mo := range pg.Journal.Archive {
		files = append(files, file{page: "month", out: filepath.Join("journal", mo.File+".html"), month: mo})
	}
	if *preview == 0 {
		// The health pages are main's docs/health and the site's numbers
		// as they are now: a review renamed or removed takes its page with
		// it, and with neither there is no health page. The tooling ROI
		// page, likewise, is the site's data/roi as it is now.
		for _, p := range []string{"health", "health.html", "roi.html"} {
			if err := os.RemoveAll(filepath.Join(dir, p)); err != nil {
				return err
			}
		}
	}
	if pg.Health != nil {
		files = append(files, file{page: "health", out: "health.html"})
		for _, r := range pg.Health.Reviews {
			files = append(files, file{page: "review", out: filepath.Join("health", r.Name+".html"), review: r})
		}
	}
	if pg.Roi != nil {
		files = append(files, file{page: "roi", out: "roi.html"})
	}
	for _, f := range files {
		pg.Review, pg.Month = f.review, f.month
		out, err := render(f.page, pg)
		if err != nil {
			return err
		}
		// mockups/ may be missing: main has none, a pull request proposes one.
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, f.out)), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, f.out), out, 0o644); err != nil {
			return err
		}
	}
	return nil
}
