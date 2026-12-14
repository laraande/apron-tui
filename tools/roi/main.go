// Command roi measures, day by day, what the project's work cost and what
// it delivered, for the "Tooling ROI" page of the GitHub Pages site
// (tools/pages-index draws roi.html from the days the site keeps in
// data/roi). Its inputs exist only on the maintainer's machine (Claude
// Code's session transcripts and the chain's run retros), so it runs
// there: `make roi` runs it and .github/scripts/roi-push.sh puts its
// files on the site. It is repo tooling, not part of apron-tui.
//
//	roi -projects <dir> -match <substr> -runs <dir> -prs <file> [-files <dir>]
//	    -kinds <file> -since <YYYY-MM-DD> [-until <YYYY-MM-DD>]
//	    [-zone <IANA name>] -out <dir>
//
// It writes <out>/<YYYY-MM-DD>.json for every day from -since to -until
// (default today), days in -zone (default UTC); a day without any data
// gets a file of zeros. The files hold only the date and numbers, never
// any text read from the inputs (titles, branch names, prompts, paths):
// they are published.
//
// The inputs:
//
//   - -prs: `gh pr list --state all --limit 1000 --json
//     number,title,createdAt,mergedAt,state,headRefName,changedFiles,files`.
//     A merged pull request counts on the day it merged. gh lists at most
//     100 of a pull request's files: one with more counts on its whole
//     list from -files when that is longer (GitHub lists at most 3000),
//     or else on those 100. Any pull request still counted on fewer files
//     than changedFiles is named on stderr.
//   - -files (optional): a directory holding <number>.json for a pull
//     request whose gh list is cut (fewer files than changedFiles), as
//     .github/scripts/roi-files.sh writes it: `gh api --paginate
//     repos/{owner}/{repo}/pulls/<number>/files`, each page a JSON array
//     of {filename, additions, deletions}. GitHub lists at most 3000
//     files, so a bigger pull request stays short even with its list.
//   - -kinds: the repository's paths and title rules (Kinds; this
//     repository's is .github/roi-kinds.json). A changed file's area is
//     product code or product tests (a _test.go file, or under a testdata
//     directory) in the product's trees, tooling, or docs (everything
//     else). A pull request is product work when it changes product lines
//     and they are at least its tooling lines, or, with fewer, its title
//     has a product type and scope ("fix(ui): …", any one scope of a comma
//     list) or a product prefix ("M1 …"); a title alone, with no product
//     lines, is not enough. Otherwise tooling when its tooling lines are
//     at least its docs lines; otherwise docs.
//   - -projects and -match: the sessions are the *.jsonl files directly in
//     each directory of -projects whose name contains -match. A session
//     counts on the day of its first timestamp. Its kind: each pull
//     request's branch name that holds a "/" or "-" is counted where it
//     occurs in the transcript's text, the counts are summed by that pull
//     request's kind, and the biggest sum wins (a tie goes to product, then
//     tooling); a session naming no branch is docs. Its cost units are
//     input + 1.25 × cache creation + 0.1 × cache read + 5 × output
//     tokens, over its transcript and its subagents'
//     (<session id>/subagents/**/*.jsonl), each assistant message once (by
//     its id, within a file). Its prompts are the user lines that are not
//     meta, not a subagent's (isSidechain) and not tool results, without
//     a /clear, a local command's output, the harness's notices (text
//     starting <local-command, <task-notification, <system-reminder or
//     Caveat:) and interruptions ("interrupted by user", "hasn't heard
//     from you").
//   - -runs: the chain's retros, <YYYY-MM-DD>-<row>-<run id>.md, on the
//     day in the name; a second retro of a run (the first one's name with
//     -2, -3, ...) is left out. The outcome is the first paragraph after
//     "## Outcome" (or "## 1. Outcome"): green when it starts with
//     "Green", decision when it says "needs a decision", "needs_decision"
//     or "needs the user", and otherwise chain (the chain stopped itself).
//
// A day's file:
//
//	{
//	  "date": "2026-12-10",
//	  "prs": {"product": 3, "tooling": 2, "docs": 1},   merged pull requests by kind
//	  "tooling_fix_prs": 1,                             tooling ones whose title is a fix ("fix(…): …")
//	  "lines": {"product_code": 410, "product_test": 900, "tooling": 120, "docs": 40},
//	                                                    changed lines (additions + deletions) of
//	                                                    the merged pull requests, by area
//	  "cost": {"product": 41000000, "tooling": 9000000, "docs": 0},
//	                                                    cost units of the day's sessions, by kind,
//	                                                    rounded to a whole unit
//	  "prompts": {"product": 30, "tooling": 12, "docs": 0},
//	  "sessions": {"product": 4, "tooling": 2, "docs": 0},
//	  "chain": {"green": 1, "decision": 2, "chain": 3}   chain runs by outcome
//	}
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func main() {
	if err := run(os.Args[1:], time.Now()); err != nil {
		fmt.Fprintln(os.Stderr, "roi:", err)
		os.Exit(1)
	}
}

// ByKind is a number for each kind.
type ByKind struct {
	Product int64 `json:"product"`
	Tooling int64 `json:"tooling"`
	Docs    int64 `json:"docs"`
}

func (b *ByKind) add(k Kind, n int64) {
	switch k {
	case Product:
		b.Product += n
	case Tooling:
		b.Tooling += n
	default:
		b.Docs += n
	}
}

// Lines is the changed lines by area.
type Lines struct {
	ProductCode int `json:"product_code"`
	ProductTest int `json:"product_test"`
	Tooling     int `json:"tooling"`
	Docs        int `json:"docs"`
}

// Outcomes is the chain runs by outcome.
type Outcomes struct {
	Green    int `json:"green"`
	Decision int `json:"decision"`
	Chain    int `json:"chain"`
}

// Day is one day's file.
type Day struct {
	Date          string   `json:"date"`
	PRs           ByKind   `json:"prs"`
	ToolingFixPRs int      `json:"tooling_fix_prs"`
	Lines         Lines    `json:"lines"`
	Cost          ByKind   `json:"cost"`
	Prompts       ByKind   `json:"prompts"`
	Sessions      ByKind   `json:"sessions"`
	Chain         Outcomes `json:"chain"`
	units         [3]float64
}

// maxDays bounds the range: a typo in -since should not write years of
// files.
const maxDays = 400

// warnings gets what the maintainer should know about the numbers; it is
// never published.
var warnings io.Writer = os.Stderr

// fixTitle is a fix's title: the type fix, with a scope, a ! or a colon
// next ("fix(hooks): …", "fix!: …"), not a word such as "fixtures".
var fixTitle = regexp.MustCompile(`^fix[(!:]`)

func run(args []string, now time.Time) error {
	fs := flag.NewFlagSet("roi", flag.ContinueOnError)
	fs.SetOutput(io.Discard) // errors come back to main
	projects := fs.String("projects", "", "the Claude Code projects directory (~/.claude/projects)")
	match := fs.String("match", "", "read the project directories whose name contains this")
	runs := fs.String("runs", "", "the directory of the chain's run retros")
	prsFile := fs.String("prs", "", "gh pr list's JSON (number,title,createdAt,mergedAt,state,headRefName,changedFiles,files)")
	filesDir := fs.String("files", "", "the whole file lists of the pull requests gh lists cut (<number>.json, gh api --paginate)")
	kindsFile := fs.String("kinds", "", "the repository's paths and title rules (JSON)")
	since := fs.String("since", "", "the first day (YYYY-MM-DD)")
	until := fs.String("until", "", "the last day (YYYY-MM-DD; default today)")
	zone := fs.String("zone", "UTC", "the time zone of the days (IANA name)")
	out := fs.String("out", "", "the directory to write the days to")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *projects == "" || *match == "" || *runs == "" || *prsFile == "" || *kindsFile == "" || *since == "" || *out == "" || fs.NArg() != 0 {
		return fmt.Errorf("usage: roi -projects <dir> -match <substr> -runs <dir> -prs <file> [-files <dir>] -kinds <file> -since <YYYY-MM-DD> [-until <YYYY-MM-DD>] [-zone <name>] -out <dir>")
	}
	loc, err := time.LoadLocation(*zone)
	if err != nil {
		return fmt.Errorf("-zone: %w", err)
	}
	first, err := time.ParseInLocation(time.DateOnly, *since, loc)
	if err != nil {
		return fmt.Errorf("-since: %w", err)
	}
	last := now.In(loc)
	last = time.Date(last.Year(), last.Month(), last.Day(), 0, 0, 0, 0, loc)
	if *until != "" {
		if last, err = time.ParseInLocation(time.DateOnly, *until, loc); err != nil {
			return fmt.Errorf("-until: %w", err)
		}
	}
	if last.Before(first) || last.Sub(first) > maxDays*24*time.Hour {
		return fmt.Errorf("-since %s to -until %s: not 1 to %d days", *since, last.Format(time.DateOnly), maxDays)
	}
	kinds, err := loadKinds(*kindsFile)
	if err != nil {
		return err
	}
	var prs []PR
	b, err := os.ReadFile(*prsFile)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, &prs); err != nil {
		return fmt.Errorf("%s: %w", *prsFile, err)
	}
	if *filesDir != "" {
		if st, err := os.Stat(*filesDir); err != nil {
			return fmt.Errorf("-files: %w", err)
		} else if !st.IsDir() {
			return fmt.Errorf("-files: %s is not a directory", *filesDir)
		}
	}

	days := map[string]*Day{}
	var order []string
	for d := first; !d.After(last); d = d.AddDate(0, 0, 1) {
		k := d.Format(time.DateOnly)
		days[k] = &Day{Date: k}
		order = append(order, k)
	}
	dayOf := func(t time.Time) *Day { return days[t.In(loc).Format(time.DateOnly)] }

	// The branches' kinds, for the sessions'.
	var names []string
	var branchKinds [][]Kind
	index := map[string]int{}
	for i := range prs {
		pr := &prs[i]
		if *filesDir != "" && pr.ChangedFiles > len(pr.Files) {
			whole, err := readFiles(filepath.Join(*filesDir, strconv.Itoa(pr.Number)+".json"))
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("pull request %d: %w", pr.Number, err)
			}
			// A list no longer than gh's (an empty page, or one fetched
			// after a push dropped files) would count less: keep gh's.
			if err == nil && len(whole) > len(pr.Files) {
				pr.Files = whole
			}
		}
		kind, lines := kinds.Classify(pr)
		if pr.ChangedFiles > len(pr.Files) {
			fmt.Fprintf(warnings, "roi: pull request #%d lists %d of its %d files; its kind and lines count only those\n",
				pr.Number, len(pr.Files), pr.ChangedFiles)
		}
		if h := pr.HeadRefName; strings.ContainsAny(h, "/-") {
			j, ok := index[h]
			if !ok {
				j = len(names)
				index[h] = j
				names = append(names, h)
				branchKinds = append(branchKinds, nil)
			}
			branchKinds[j] = append(branchKinds[j], kind)
		}
		if pr.MergedAt == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339, pr.MergedAt)
		if err != nil {
			return fmt.Errorf("pull request %d: mergedAt: %w", pr.Number, err)
		}
		d := dayOf(t)
		if d == nil {
			continue
		}
		d.PRs.add(kind, 1)
		if kind == Tooling && fixTitle.MatchString(pr.Title) {
			d.ToolingFixPRs++
		}
		d.Lines.ProductCode += lines[ProductCode]
		d.Lines.ProductTest += lines[ProductTest]
		d.Lines.Tooling += lines[ToolingArea]
		d.Lines.Docs += lines[DocsArea]
	}

	m := newMatcher(names)
	files, err := sessionFiles(*projects, *match)
	if err != nil {
		return err
	}
	keep := func(t time.Time) bool { return dayOf(t) != nil }
	for _, f := range files {
		s, counts, err := readSession(f, m, keep)
		if err != nil {
			return err
		}
		if s == nil {
			continue
		}
		d := dayOf(s.Start)
		k := sessionKind(counts, branchKinds)
		d.Sessions.add(k, 1)
		d.Prompts.add(k, int64(s.Prompts))
		d.units[k] += s.Units
	}

	retros, err := readRetros(*runs)
	if err != nil {
		return err
	}
	for _, r := range retros {
		d := days[r.Day.Format(time.DateOnly)]
		if d == nil {
			continue
		}
		switch r.Outcome {
		case Green:
			d.Chain.Green++
		case Decision:
			d.Chain.Decision++
		default:
			d.Chain.Chain++
		}
	}

	if err := os.MkdirAll(*out, 0o755); err != nil {
		return err
	}
	for _, k := range order {
		d := days[k]
		for kind, u := range d.units {
			d.Cost.add(Kind(kind), int64(math.Round(u)))
		}
		b, err := json.MarshalIndent(d, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(*out, k+".json"), append(b, '\n'), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// readFiles reads a pull request's whole file list: what `gh api
// --paginate repos/{owner}/{repo}/pulls/<number>/files` writes, one JSON
// array of files a page, the pages one after another. A file without a
// filename, anything but arrays (null included), or no page at all is an
// error.
func readFiles(file string) ([]File, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []File
	dec := json.NewDecoder(f)
	for pages := 0; ; pages++ {
		var raw json.RawMessage
		if err := dec.Decode(&raw); err == io.EOF {
			if pages == 0 {
				return nil, fmt.Errorf("%s: no page", file)
			}
			return out, nil
		} else if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		if raw[0] != '[' {
			return nil, fmt.Errorf("%s: a page that is not an array", file)
		}
		var page []struct {
			Filename  string `json:"filename"`
			Additions int    `json:"additions"`
			Deletions int    `json:"deletions"`
		}
		if err := json.Unmarshal(raw, &page); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		for _, p := range page {
			if p.Filename == "" {
				return nil, fmt.Errorf("%s: a file without a filename", file)
			}
			out = append(out, File{Path: p.Filename, Additions: p.Additions, Deletions: p.Deletions})
		}
	}
}

// sessionFiles lists the transcripts: the *.jsonl files directly in each
// directory of projects whose name contains match.
func sessionFiles(projects, match string) ([]string, error) {
	dirs, err := os.ReadDir(projects)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, d := range dirs {
		if !d.IsDir() || !strings.Contains(d.Name(), match) {
			continue
		}
		entries, err := os.ReadDir(filepath.Join(projects, d.Name()))
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".jsonl") {
				out = append(out, filepath.Join(projects, d.Name(), e.Name()))
			}
		}
	}
	return out, nil
}
