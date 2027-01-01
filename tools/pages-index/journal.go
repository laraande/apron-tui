package main

import (
	"cmp"
	"encoding/json/v2"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // -zone without the runner's zone files
	"unicode/utf8"
)

// The GitHub data, as .github/scripts/pages-publish.sh writes it with jq.

// ghPR is a pull request of pulls?state=all.
type ghPR struct {
	Number    int        `json:"number"`
	Title     string     `json:"title"`
	State     string     `json:"state"`
	CreatedAt time.Time  `json:"created_at"`
	MergedAt  *time.Time `json:"merged_at"`
	Body      string     `json:"body"`
	Draft     bool       `json:"draft"`
	Fork      bool       `json:"fork"` // its branch is in another repository
}

// ghRun is a workflow run of actions/runs. PR is the run's pull request,
// 0 for a push, the nightly run or one started by hand.
type ghRun struct {
	ID         int64     `json:"id"`
	Attempt    int       `json:"run_attempt"`
	Name       string    `json:"name"`
	Event      string    `json:"event"`
	Branch     string    `json:"head_branch"`
	PR         int       `json:"pr"`
	Status     string    `json:"status"`
	Conclusion string    `json:"conclusion"`
	CreatedAt  time.Time `json:"created_at"`
	StartedAt  time.Time `json:"run_started_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// ghJob is a job of a failed run (the script fetches only those).
type ghJob struct {
	Name       string `json:"name"`
	Conclusion string `json:"conclusion"`
}

// Data is what the journal is built from; every part may be empty.
type Data struct {
	PRs   []ghPR
	Runs  []ghRun
	Jobs  map[string][]ghJob // by "<run id>-<attempt>"
	Notes []*Note
}

// readJSON decodes file into v; an empty name leaves v as it is.
func readJSON(file string, v any) error {
	if file == "" {
		return nil
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	return nil
}

// Journal is the front page: today, the days before it.
type Journal struct {
	Today  *Day
	Recent []*Day   // the last days with activity before today, newest first
	Months []*Month // older days, one line each
	Now    *Increment
	// Archive is every month with a day to show, newest first: each has
	// its own page (journal/2026-12.html) with all its days in full.
	Archive []*Month
}

// RecentDays is how many days before today are shown as summaries.
const RecentDays = 7

// Month is a month's days, newest first. Its page is journal/<File>.html;
// Newer and Older are the months with pages around it, if any.
type Month struct {
	Name         string // "December 2026"
	File         string // "2026-12"
	Days         []*Day
	Newer, Older *Month
}

// monthFile names the page of the month of t: "2026-12".
func monthFile(t time.Time) string { return t.Format("2006-01") }

// Anchor is the day's id on its month's page: "2026-12-03".
func (d *Day) Anchor() string { return d.Date.Format(time.DateOnly) }

// Href is the day on its month's page, from the journal's front page.
func (d *Day) Href() string { return "journal/" + monthFile(d.Date) + ".html#" + d.Anchor() }

// byMonth groups days, newest first, into months, newest first.
func byMonth(days []*Day) []*Month {
	var out []*Month
	for _, d := range days {
		f := monthFile(d.Date)
		if n := len(out); n == 0 || out[n-1].File != f {
			out = append(out, &Month{Name: d.Date.Format("January 2006"), File: f})
		}
		mo := out[len(out)-1]
		mo.Days = append(mo.Days, d)
	}
	return out
}

// Day is one Pacific day of the project.
type Day struct {
	Date      time.Time
	Merged    []DayPR
	Opened    []DayPR // opened that day and not merged that day
	Fixes     []DayPR
	Reviews   []PRReviews
	CI        []*Workflow
	Notes     []*Note
	Decisions []Decision
	Planned   int           // merged pull requests the plan has as planned
	MergeMed  time.Duration // open to merge, of the merged ones
	MergeMax  time.Duration
	MaxNum    int
	active    bool // a run that was not a scheduled one that passed
}

// Quiet reports a day with nothing to show: no pull request, no note,
// and no run but scheduled ones that passed.
func (d *Day) Quiet() bool {
	return len(d.Merged)+len(d.Opened)+len(d.Notes) == 0 && !d.active
}

// MainCI is the CI workflow's summary, or nil.
func (d *Day) MainCI() *Workflow {
	for _, w := range d.CI {
		if w.Name == "CI" {
			return w
		}
	}
	return nil
}

type DayPR struct {
	Num       int
	Title     string // in full
	What      string // the title without its type(scope): prefix
	Inc       string // the plan's increment or slice, if planned
	Unplanned bool
	Fix       bool // the title's type is fix
}

type PRReviews struct {
	Num   int
	Lines []string
}

type Decision struct {
	Text string
	Note *Note
}

// Workflow sums up a day's runs of one workflow.
type Workflow struct {
	Name                     string
	Runs                     int
	Passed, Cancelled, Going int
	Failed                   []RunNote // a job failed
	JobCancelled             []RunNote // failed with no failed job: a job was cancelled (GitHub gave up waiting for a runner, or a timeout)
	Median                   time.Duration
	times                    []time.Duration
}

// RunNote is a failed run: the jobs that failed (or were cancelled) and
// where it ran.
type RunNote struct {
	ID    int64
	Jobs  string
	Where string
	PR    int
}

var prType = regexp.MustCompile(`^([a-z]+)(\([^)]*\))?!?: `)

// buildJournal groups data by day in loc; now picks today.
func buildJournal(now time.Time, loc *time.Location, plan *Plan, d Data) *Journal {
	days := map[string]*Day{}
	day := func(t time.Time) *Day {
		t = t.In(loc)
		k := t.Format(time.DateOnly)
		if days[k] == nil {
			y, m, dd := t.Date()
			days[k] = &Day{Date: time.Date(y, m, dd, 0, 0, 0, 0, loc)}
		}
		return days[k]
	}
	inPlan := planned(plan)
	for _, p := range d.PRs {
		dp := DayPR{Num: p.Number, Title: p.Title, What: p.Title, Unplanned: true}
		m := prType.FindStringSubmatch(p.Title)
		if m != nil {
			dp.What = p.Title[len(m[0]):]
			dp.Fix = m[1] == "fix"
		}
		if pr, ok := inPlan[p.Number]; ok && !pr.Unplanned {
			dp.Inc, dp.Unplanned = pr.Inc, false
			// The increment is shown on its own: "render (M2.2a)" → "render".
			dp.What = strings.TrimSuffix(dp.What, " ("+pr.Inc+")")
		}
		merged := p.MergedAt != nil
		if !merged || day(*p.MergedAt) != day(p.CreatedAt) {
			o := day(p.CreatedAt)
			o.Opened = append(o.Opened, dp)
		}
		if !merged {
			continue
		}
		md := day(*p.MergedAt)
		md.Merged = append(md.Merged, dp)
		if !dp.Unplanned {
			md.Planned++
		}
		if dp.Fix {
			md.Fixes = append(md.Fixes, dp)
		}
		if r := reviewLines(p.Body); len(r) > 0 {
			md.Reviews = append(md.Reviews, PRReviews{p.Number, r})
		}
		if open := p.MergedAt.Sub(p.CreatedAt); open > md.MergeMax {
			md.MergeMax, md.MaxNum = open, p.Number
		}
	}
	for _, r := range d.Runs {
		addRun(day(r.CreatedAt), r, d.Jobs[fmt.Sprintf("%d-%d", r.ID, r.Attempt)])
	}
	for _, n := range d.Notes {
		nd := day(n.Date)
		nd.Notes = append(nd.Notes, n)
		for _, x := range n.Decisions {
			nd.Decisions = append(nd.Decisions, Decision{x, n})
		}
	}

	j := &Journal{Today: day(now), Now: current(plan)}
	var before []*Day
	for _, dd := range days {
		dd.finish(d.PRs)
		if dd != j.Today && !dd.Quiet() {
			before = append(before, dd)
		}
	}
	slices.SortFunc(before, func(a, b *Day) int { return b.Date.Compare(a.Date) })
	if len(before) > RecentDays {
		j.Recent = before[:RecentDays]
		j.Months = byMonth(before[RecentDays:])
	} else {
		j.Recent = before
	}
	all := before
	if !j.Today.Quiet() {
		// A note may be dated after today: sort, so that byMonth sees
		// each month's days together.
		all = append([]*Day{j.Today}, before...)
		slices.SortFunc(all, func(a, b *Day) int { return b.Date.Compare(a.Date) })
	}
	j.Archive = byMonth(all)
	for i, mo := range j.Archive {
		if i > 0 {
			mo.Newer = j.Archive[i-1]
		}
		if i+1 < len(j.Archive) {
			mo.Older = j.Archive[i+1]
		}
	}
	return j
}

// planned maps each pull request of the plan to its row, also a slice's
// whose table is still under "## Planned:": a second lane builds those
// before their increment is the current one.
func planned(p *Plan) map[int]PR {
	out := map[int]PR{}
	if p == nil {
		return out
	}
	for _, inc := range p.Increments {
		for _, list := range [][]*Slice{inc.Planned, inc.Slices} {
			for _, s := range list {
				for _, n := range s.PRs {
					out[n] = PR{Num: n, Inc: inc.ID + s.Letter}
				}
			}
		}
		for _, pr := range inc.PRs {
			out[pr.Num] = pr // the Done table's row is the more exact
		}
	}
	for _, pr := range p.Other {
		out[pr.Num] = pr
	}
	return out
}

// current is the increment in progress, if any.
func current(p *Plan) *Increment {
	if p == nil {
		return nil
	}
	for _, inc := range p.Increments {
		if statusClass(inc.Status) == "now" {
			return inc
		}
	}
	return nil
}

// addRun counts r in its workflow; jobs are its jobs if it failed.
func addRun(d *Day, r ghRun, jobs []ghJob) {
	if r.Conclusion == "skipped" {
		return
	}
	if r.Event != "schedule" || r.Conclusion != "success" {
		d.active = true
	}
	i := slices.IndexFunc(d.CI, func(w *Workflow) bool { return w.Name == r.Name })
	if i < 0 {
		d.CI = append(d.CI, &Workflow{Name: r.Name})
		i = len(d.CI) - 1
	}
	w := d.CI[i]
	w.Runs++
	where := r.Branch
	if r.PR > 0 {
		where = fmt.Sprintf("#%d", r.PR)
	}
	switch {
	case r.Status != "completed":
		w.Going++
	case r.Conclusion == "success":
		w.Passed++
		if t := r.UpdatedAt.Sub(r.StartedAt); t > 0 {
			w.times = append(w.times, t)
		}
	case r.Conclusion == "cancelled":
		w.Cancelled++
	default: // failure, timed_out, startup_failure, action_required
		var failed, cancelled []string
		for _, j := range jobs {
			switch j.Conclusion {
			case "failure", "timed_out":
				failed = append(failed, j.Name)
			case "cancelled":
				cancelled = append(cancelled, j.Name)
			}
		}
		n := RunNote{ID: r.ID, Where: where, PR: r.PR}
		switch {
		case len(failed) > 0:
			n.Jobs = strings.Join(failed, ", ")
			w.Failed = append(w.Failed, n)
		case len(cancelled) > 0:
			n.Jobs = strings.Join(cancelled, ", ")
			w.JobCancelled = append(w.JobCancelled, n)
		default:
			n.Jobs = r.Conclusion
			w.Failed = append(w.Failed, n)
		}
	}
}

// finish sorts a day's lists and works out its medians.
func (d *Day) finish(prs []ghPR) {
	byNum := func(a, b DayPR) int { return a.Num - b.Num }
	slices.SortFunc(d.Merged, byNum)
	slices.SortFunc(d.Opened, byNum)
	slices.SortFunc(d.Fixes, byNum)
	slices.SortFunc(d.Reviews, func(a, b PRReviews) int { return a.Num - b.Num })
	slices.SortFunc(d.Notes, func(a, b *Note) int { return cmp.Compare(a.File, b.File) })
	var open []time.Duration
	for _, p := range prs {
		if p.MergedAt != nil && slices.ContainsFunc(d.Merged, func(m DayPR) bool { return m.Num == p.Number }) {
			open = append(open, p.MergedAt.Sub(p.CreatedAt))
		}
	}
	d.MergeMed = median(open)
	// CI first, then by name.
	slices.SortFunc(d.CI, func(a, b *Workflow) int {
		if (a.Name == "CI") != (b.Name == "CI") {
			if a.Name == "CI" {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.Name, b.Name)
	})
	for _, w := range d.CI {
		w.Median = median(w.times)
	}
}

// RunGroup is the failed runs of one set of jobs.
type RunGroup struct {
	Jobs string
	Runs []RunNote
}

// byJobs groups runs by their jobs, in order of first appearance.
func byJobs(runs []RunNote) []RunGroup {
	var out []RunGroup
	for _, r := range runs {
		i := slices.IndexFunc(out, func(g RunGroup) bool { return g.Jobs == r.Jobs })
		if i < 0 {
			out = append(out, RunGroup{Jobs: r.Jobs})
			i = len(out) - 1
		}
		out[i].Runs = append(out[i].Runs, r)
	}
	return out
}

func median(ts []time.Duration) time.Duration {
	if len(ts) == 0 {
		return 0
	}
	s := slices.Clone(ts)
	slices.Sort(s)
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}

var (
	heading     = regexp.MustCompile(`^#{1,6}(\s|$)`)
	reviewsHead = regexp.MustCompile(`^#{2,3}\s+Reviews\s*$`)
)

// maxReviewLine bounds one line of a pull request's Reviews summary.
const maxReviewLine = 240

// reviewLines gives the first sentence of each review in a pull request
// description's Reviews section: its top-level lines that open with a bold
// label (**Code review** …).
func reviewLines(body string) []string {
	var out []string
	in := false
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimRight(line, "\r")
		if heading.MatchString(line) {
			in = reviewsHead.MatchString(line)
			continue
		}
		l := strings.TrimPrefix(line, "- ")
		if !in || !strings.HasPrefix(l, "**") {
			continue
		}
		out = append(out, firstSentence(l))
	}
	return out
}

// firstSentence cuts s after its first ". " past the bold label and
// outside `code`, or at maxReviewLine bytes on a rune boundary with an
// ellipsis.
func firstSentence(s string) string {
	start := 0
	if i := strings.Index(s[min(2, len(s)):], "**"); i >= 0 {
		start = i + 4
	}
	code := false
	for i := start; i+1 < len(s); i++ {
		switch {
		case s[i] == '`':
			code = !code
		case !code && s[i] == '.' && s[i+1] == ' ':
			s = s[:i+1]
		}
	}
	if len(s) <= maxReviewLine {
		return s
	}
	cut := maxReviewLine
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}
