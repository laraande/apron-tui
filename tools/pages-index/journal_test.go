package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func pacific(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func ptr[T any](v T) *T { return &v }

// A day is a Pacific day, in winter and in summer time: GitHub's UTC
// evening belongs to the day before.
func TestDayBoundary(t *testing.T) {
	loc := pacific(t)
	for _, c := range []struct{ utc, day string }{
		{"2026-12-03T07:59:00Z", "2026-12-02"}, // 23:59 PST
		{"2026-12-03T08:00:00Z", "2026-12-03"}, // 00:00 PST
		{"2026-07-01T06:59:00Z", "2026-06-30"}, // 23:59 PDT
		{"2026-07-01T07:00:00Z", "2026-07-01"}, // 00:00 PDT
	} {
		d := Data{PRs: []ghPR{{Number: 1, Title: "x", CreatedAt: at(c.utc), MergedAt: ptr(at(c.utc))}}}
		j := buildJournal(at("2027-01-01T20:00:00Z"), loc, nil, d)
		if len(j.Recent) != 1 || j.Recent[0].Date.Format(time.DateOnly) != c.day {
			t.Errorf("%s: got %+v, want the day %s", c.utc, j.Recent, c.day)
		}
	}
}

// Today is always shown, even with nothing in it; quiet days before it
// are not; after RecentDays days the rest go by month.
func TestJournalTiers(t *testing.T) {
	loc := pacific(t)
	var d Data
	for i := range 10 {
		day := at("2026-11-01T20:00:00Z").AddDate(0, 0, i*4)
		d.Runs = append(d.Runs, ghRun{ID: int64(i), Name: "CI", Status: "completed", Conclusion: "success", CreatedAt: day})
	}
	d.PRs = []ghPR{{Number: 9, Title: "open, only created", CreatedAt: at("2026-08-01T20:00:00Z")}}
	j := buildJournal(at("2026-12-25T20:00:00Z"), loc, nil, d)
	if !j.Today.Quiet() || j.Today.Date.Format(time.DateOnly) != "2026-12-25" {
		t.Errorf("today: %+v", j.Today)
	}
	if len(j.Recent) != RecentDays || j.Recent[0].Date.Format(time.DateOnly) != "2026-12-07" {
		t.Errorf("recent: %d days, first %v", len(j.Recent), j.Recent[0].Date)
	}
	var months []string
	for _, m := range j.Months {
		months = append(months, m.Name+":"+string(rune('0'+len(m.Days))))
	}
	if got := strings.Join(months, " "); got != "November 2026:3 August 2026:1" {
		t.Errorf("months: %s", got)
	}
}

// Every day with something in it has a month page, today too once it is
// not quiet, newest first, each linked to the months around it; the days
// on the front page link to their place on it.
func TestJournalArchive(t *testing.T) {
	loc := pacific(t)
	var d Data
	for i, day := range []string{"2026-10-30T20:00:00Z", "2026-11-02T20:00:00Z", "2026-11-20T20:00:00Z", "2026-12-25T20:00:00Z"} {
		d.Runs = append(d.Runs, ghRun{ID: int64(i), Name: "CI", Event: "push", Status: "completed", Conclusion: "success", CreatedAt: at(day)})
	}
	months := func(j *Journal) string {
		var out []string
		for _, m := range j.Archive {
			s := m.File + ":" + m.Name + ":"
			for _, dd := range m.Days {
				s += dd.Anchor()[8:] + ","
			}
			if m.Newer != nil {
				s += "<" + m.Newer.File
			}
			if m.Older != nil {
				s += ">" + m.Older.File
			}
			out = append(out, s)
		}
		return strings.Join(out, " ")
	}
	j := buildJournal(at("2026-12-25T21:00:00Z"), loc, nil, d)
	if got, want := months(j), "2026-12:December 2026:25,>2026-11 2026-11:November 2026:20,02,<2026-12>2026-10 2026-10:October 2026:30,<2026-11"; got != want {
		t.Errorf("archive with today:\n got %s\nwant %s", got, want)
	}
	// A quiet today has no page of its own.
	j = buildJournal(at("2026-12-26T21:00:00Z"), loc, nil, d)
	if got := j.Archive[0].Days[0].Anchor(); got != "2026-12-25" {
		t.Errorf("first archived day %s, want 2026-12-25", got)
	}
	if got, want := j.Recent[0].Href(), "journal/2026-12.html#2026-12-25"; got != want {
		t.Errorf("Href %s, want %s", got, want)
	}
	// A note dated after today, in the next month, does not split
	// today's month in two.
	ahead := d
	ahead.Notes = []*Note{{Date: time.Date(2027, 1, 1, 0, 0, 0, 0, loc), File: "2027-01-01-plan.md", Title: "Plan"}}
	j = buildJournal(at("2026-12-25T21:00:00Z"), loc, nil, ahead)
	if got, want := months(j), "2027-01:January 2027:01,>2026-12 2026-12:December 2026:25,<2027-01>2026-11 2026-11:November 2026:20,02,<2026-12>2026-10 2026-10:October 2026:30,<2026-11"; got != want {
		t.Errorf("archive with a day after today:\n got %s\nwant %s", got, want)
	}
	// The review's case: today is the 20th, a note on the 1st of the next
	// month; November must stay one page with today on it.
	j = buildJournal(at("2026-11-21T07:00:00Z"), loc, nil, Data{Runs: d.Runs[:3], Notes: []*Note{{Date: time.Date(2026, 12, 1, 0, 0, 0, 0, loc), File: "2026-12-01-plan.md", Title: "Plan"}}})
	if got, want := months(j), "2026-12:December 2026:01,>2026-11 2026-11:November 2026:20,02,<2026-12>2026-10 2026-10:October 2026:30,<2026-11"; got != want {
		t.Errorf("archive split by a day after today:\n got %s\nwant %s", got, want)
	}
	// Nothing at all: no month pages.
	if j := buildJournal(at("2026-12-26T21:00:00Z"), loc, nil, Data{}); len(j.Archive) != 0 {
		t.Errorf("archive of nothing: %d months", len(j.Archive))
	}
}

// Failed runs are split by cause: a failed job, a job cancelled (GitHub
// gave up waiting for a runner), or no jobs on record.
func TestRunCauses(t *testing.T) {
	d := &Day{}
	run := func(id int64, concl string) ghRun {
		return ghRun{ID: id, Name: "CI", Branch: "main", Status: "completed", Conclusion: concl,
			StartedAt: at("2026-12-03T18:00:00Z"), UpdatedAt: at("2026-12-03T18:05:00Z")}
	}
	addRun(d, run(1, "success"), nil)
	addRun(d, run(2, "failure"), []ghJob{{"lint", "failure"}, {"test (macos-latest)", "cancelled"}})
	addRun(d, run(3, "failure"), []ghJob{{"test (ubuntu-latest)", "success"}, {"test (macos-latest)", "cancelled"}})
	addRun(d, run(4, "failure"), nil)
	addRun(d, run(5, "cancelled"), nil)
	addRun(d, run(6, "skipped"), nil)
	addRun(d, ghRun{ID: 7, Name: "CI", Status: "queued", PR: 12}, nil)
	if !d.active {
		t.Error("a day with failed runs is quiet")
	}
	d.finish(nil)
	w := d.MainCI()
	if w.Runs != 6 || w.Passed != 1 || w.Cancelled != 1 || w.Going != 1 || w.Median != 5*time.Minute {
		t.Errorf("counts: %+v", w)
	}
	want := []RunNote{{ID: 2, Jobs: "lint", Where: "main"}, {ID: 4, Jobs: "failure", Where: "main"}}
	if !slices.Equal(w.Failed, want) {
		t.Errorf("failed: %+v", w.Failed)
	}
	if len(w.JobCancelled) != 1 || w.JobCancelled[0].Jobs != "test (macos-latest)" {
		t.Errorf("job cancelled: %+v", w.JobCancelled)
	}
}

// Planned is what the plan lists under an increment or a slice; the rest,
// and the plan's own off-plan rows, are dashed.
func TestPlanned(t *testing.T) {
	src, err := os.ReadFile("testdata/plan.md")
	if err != nil {
		t.Fatal(err)
	}
	p, err := ParsePlan(string(src))
	if err != nil {
		t.Fatal(err)
	}
	merged := at("2026-12-03T18:00:00Z")
	var d Data
	for _, n := range []int{5, 35, 40, 26, 77} {
		d.PRs = append(d.PRs, ghPR{Number: n, Title: "feat(x): y", CreatedAt: merged, MergedAt: &merged})
	}
	j := buildJournal(merged, pacific(t), p, d)
	var got []string
	for _, m := range j.Today.Merged {
		got = append(got, strings.TrimSpace(m.Inc+" "+map[bool]string{true: "off", false: "on"}[m.Unplanned]))
	}
	if want := "M0.1 on|off|off|M2.2a on|off"; strings.Join(got, "|") != want {
		t.Errorf("got %s, want %s", strings.Join(got, "|"), want)
	}
	if j.Today.Planned != 2 || j.Now == nil || j.Now.ID != "M2.2" {
		t.Errorf("planned %d, now %+v", j.Today.Planned, j.Now)
	}
}

// A slice built while its rows are still under "## Planned:" (as in a
// second lane) is in the plan, by its full id. A row with no pull request,
// or one that cannot be read, adds nothing. A row under "## Now:", an
// off-plan Done row and "Other work" each win over a planned row.
func TestPlannedSection(t *testing.T) {
	p, err := ParsePlan("## Increments\n" +
		"| **M4.1** | x | y | in progress |\n| **M4.2** | x | y | next |\n" +
		"## Now: M4.1, x\n| **a** k | s | c | done | #1 |\n" +
		"## Planned: M4.2, x\n| **M4.2a4** p | s | c | done | #2, #3 |\n" +
		"| **M4.2b** q | s | c | planned | |\n| **M4.2c** r | s | c | done | #4, #6 |\n" +
		"| **M4.1b** t | s | c | done | #1 |\n| **M4.2d** u | s | #7 |\n" +
		"## Done\n| #6 | (M4.2 fix) | w | v |\n### Other work\n| #4 | z |\n")
	if err != nil {
		t.Fatal(err)
	}
	merged := at("2026-12-03T18:00:00Z")
	var d Data
	for _, n := range []int{1, 2, 3, 4, 5, 6, 7} {
		d.PRs = append(d.PRs, ghPR{Number: n, Title: "feat(x): y (M4.2a4)", CreatedAt: merged, MergedAt: &merged})
	}
	j := buildJournal(merged, time.UTC, p, d)
	var got []string
	for _, m := range j.Today.Merged {
		got = append(got, fmt.Sprintf("#%d %s %s", m.Num, m.Inc, m.What))
	}
	want := []string{"#1 M4.1a y (M4.2a4)", "#2 M4.2a4 y", "#3 M4.2a4 y", "#4  y (M4.2a4)", "#5  y (M4.2a4)", "#6  y (M4.2a4)", "#7  y (M4.2a4)"}
	if !slices.Equal(got, want) || j.Today.Planned != 3 {
		t.Errorf("planned %d, got\n%q, want\n%q", j.Today.Planned, got, want)
	}
	if j.Now == nil || j.Now.ID != "M4.1" {
		t.Errorf("now %+v", j.Now)
	}
}

// A day whose only runs are scheduled ones that passed is quiet; a
// scheduled run that failed is news.
func TestScheduledRunsQuiet(t *testing.T) {
	sched := func(concl string) ghRun {
		return ghRun{Name: "CI", Event: "schedule", Status: "completed", Conclusion: concl}
	}
	d := &Day{}
	addRun(d, sched("success"), nil)
	if !d.Quiet() || len(d.CI) != 1 {
		t.Errorf("a passing scheduled run: quiet %v, %d workflows", d.Quiet(), len(d.CI))
	}
	addRun(d, sched("failure"), nil)
	if d.Quiet() {
		t.Error("a failed scheduled run left the day quiet")
	}
}

// A re-run keeps its run id: its jobs are looked up by id and attempt.
func TestJobsByAttempt(t *testing.T) {
	r := ghRun{ID: 9, Attempt: 2, Name: "CI", Status: "completed", Conclusion: "failure", CreatedAt: at("2026-12-03T18:00:00Z")}
	d := Data{Runs: []ghRun{r}, Jobs: map[string][]ghJob{"9-1": {{"lint", "failure"}}, "9-2": {{"test", "failure"}}}}
	j := buildJournal(at("2026-12-03T20:00:00Z"), time.UTC, nil, d)
	if f := j.Today.MainCI().Failed; len(f) != 1 || f[0].Jobs != "test" {
		t.Errorf("got %+v", f)
	}
}

func TestFirstSentence(t *testing.T) {
	for in, want := range map[string]string{
		"**Spec review (v10 vs. v11)**: no findings. More.": "**Spec review (v10 vs. v11)**: no findings.",
		"**Code review**: `a. b` fixed. More.":              "**Code review**: `a. b` fixed.",
		"**x**":                                             "**x**",
		"**":                                                "**",
		"**unclosed. label":                                 "**unclosed.",
	} {
		if got := firstSentence(in); got != want {
			t.Errorf("firstSentence(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestReviewLines(t *testing.T) {
	body := "intro\r\n**Not here**\r\n## Reviews\r\n\r\n#45 is not a heading\r\n**Code review** (`high`): 4 nits, all fixed. Detail.\r\n" +
		"- **Security review:** no findings\r\n  - **nested** no\r\nplain\r\n### Reviews\r\n**Spec review:** " +
		strings.Repeat("é", 200) + "\r\n## After\r\n**Gone**"
	got := reviewLines(body)
	if len(got) != 3 || got[0] != "**Code review** (`high`): 4 nits, all fixed." ||
		got[1] != "**Security review:** no findings" || !strings.HasSuffix(got[2], "…") || len(got[2]) > maxReviewLine+len("…") {
		t.Errorf("got %q", got)
	}
}

func TestDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0: "0 min", 6*time.Minute + 20*time.Second: "6 min", 65 * time.Minute: "1 h 5 min",
		27 * time.Hour: "1 d 3 h", 20 * time.Second: "under 1 min",
	} {
		if got := duration(d); got != want {
			t.Errorf("duration(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestParseNote(t *testing.T) {
	loc := pacific(t)
	n, err := parseNote("2026-12-03-pages.md", "# T\nby some-one\n\nA\nb.\n\n## Decisions\n- one\n  more\n- two\nafter \n\n## Next\n- x\n", loc)
	if err != nil {
		t.Fatal(err)
	}
	if n.Title != "T" || n.Author != "some-one" || n.Date.Format(time.DateOnly) != "2026-12-03" ||
		!slices.Equal(n.Decisions, []string{"one more", "two"}) || len(n.Blocks) != 6 || n.Blocks[0].Text != "A b." {
		t.Errorf("got %+v", n)
	}
	for name, c := range map[string][2]string{
		"bad name":   {"pages.md", "# T\n"},
		"upper case": {"2026-12-03-Pages.md", "# T\n"},
		"bad date":   {"2026-13-03-x.md", "# T\n"},
		"no title":   {"2026-12-03-x.md", "T\n"},
		"empty":      {"2026-12-03-x.md", ""},
		"bad login":  {"2026-12-03-x.md", "# T\nby <b>\n"},
		"h3":         {"2026-12-03-x.md", "# T\n### x\n"},
		"too long":   {"2026-12-03-x.md", "# T\n" + strings.Repeat("a", maxNote)},
	} {
		if _, err := parseNote(c[0], c[1], loc); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestLoadNotesErrors(t *testing.T) {
	loc := pacific(t)
	if n, err := loadNotes(filepath.Join(t.TempDir(), "none"), loc); n != nil || err != nil {
		t.Errorf("a missing dir: %v %v", n, err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Notes.md"), []byte("# T\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadNotes(dir, loc); err == nil || !strings.Contains(err.Error(), "Notes.md") {
		t.Errorf("a bad name: %v", err)
	}
}

// The repository's own notes must parse: a broken note fails here, in CI,
// rather than the site's build.
func TestRealNotes(t *testing.T) {
	if _, err := loadNotes("../../docs/journal", pacific(t)); err != nil {
		t.Fatal(err)
	}
}

func FuzzParseNote(f *testing.F) {
	for _, p := range []string{"testdata/journal/2026-12-03-pages.md", "testdata/journal/2026-12-02-recovery.md"} {
		b, err := os.ReadFile(p)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(string(b))
	}
	f.Fuzz(func(t *testing.T, src string) {
		n, err := parseNote("2026-12-03-x.md", src, time.UTC)
		if err != nil {
			return
		}
		d := Data{Notes: []*Note{n}}
		out, err := render("journal", Page{Repo: "a/b", Journal: buildJournal(at("2026-12-03T20:00:00Z"), time.UTC, nil, d)})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(out), "<script") {
			t.Fatalf("unescaped markup in %q", out)
		}
	})
}

func FuzzReviewLines(f *testing.F) {
	f.Add("## Reviews\n**Code review**: fine. More.\n- **x** <script>\n")
	f.Fuzz(func(t *testing.T, body string) {
		for _, l := range reviewLines(body) {
			if !strings.HasPrefix(l, "**") || len(l) > maxReviewLine+len("…") || strings.Contains(l, "\n") {
				t.Fatalf("line %q", l)
			}
			stripped := strings.NewReplacer("<code>", "", "</code>", "", "<b>", "", "</b>", "").Replace(string(inline(l)))
			if strings.ContainsAny(stripped, "<>") {
				t.Fatalf("inline(%q) = %q", l, stripped)
			}
		}
	})
}

// A quiet today has no month page to link to; a day with something in it
// links to its place there.
func TestTodayLink(t *testing.T) {
	loc := pacific(t)
	run := ghRun{ID: 1, Name: "CI", Event: "push", Status: "completed", Conclusion: "success", CreatedAt: at("2026-12-25T20:00:00Z")}
	for _, c := range []struct {
		now  string
		link bool
	}{{"2026-12-25T21:00:00Z", true}, {"2026-12-26T21:00:00Z", false}} {
		j := buildJournal(at(c.now), loc, nil, Data{Runs: []ghRun{run}})
		out, err := render("journal", Page{Repo: "a/b", Journal: j})
		if err != nil {
			t.Fatal(err)
		}
		h := string(out)
		h = h[strings.Index(h, `<h2>Today <small>`):]
		h = h[:strings.Index(h, "</h2>")]
		if got := strings.Contains(h, `href="journal/`+j.Today.Date.Format("2006-01")+`.html#`); got != c.link {
			t.Errorf("%s: today's heading %q, link %v want %v", c.now, h, got, c.link)
		}
	}
}
