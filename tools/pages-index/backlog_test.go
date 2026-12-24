package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const backlogSample = "# Backlog\n\nIntro.\n\n## Bugs\n\nWords.\n\n" +
	"### The `#` popup <b>\n\n- **Kind:** bug\n- **Severity:** low (the user, 2026-12-20): needs a\n  hostile sender. More.\n- **Fix:** x\n  low: not this\n\n" +
	"### Same\n\n- **Kind:** bug\n- **Severity:** medium\n\n" +
	"## Empty\n\n" +
	"## Any time (small, whenever)\n\n" +
	"### Same\n\n- **Kind:** feature\n\n```\n### Not an entry\n```\n\n" +
	"### Name it (the user decides)\n\n- **Kind:** chore\n\n" +
	"### No kind\n\ntext\n"

func sampleBacklog(t *testing.T) *Backlog {
	t.Helper()
	b, err := ParseBacklog(backlogSample)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseBacklog(t *testing.T) {
	b := sampleBacklog(t)
	if b.Total != 5 || b.Bugs != 2 || b.AboveLow() != 1 || len(b.Sections) != 2 {
		t.Fatalf("backlog %+v", b)
	}
	bugs, any := b.Sections[0], b.Sections[1]
	if e := *bugs.Entries[0]; e != (Entry{Title: "The `#` popup <b>", Anchor: "the--popup-b", Kind: "bug", Severity: "low", Reason: "needs a hostile sender"}) {
		t.Errorf("entry %+v", e)
	}
	if e := bugs.Entries[1]; e.Severity != "medium" || e.Reason != "" || e.Anchor != "same" {
		t.Errorf("entry %+v", e)
	}
	if any.Name != "Any time" || any.Anchor != "any-time-small-whenever" || any.Entries[0].Anchor != "same-1" {
		t.Errorf("section %+v, entry %+v", any, any.Entries[0])
	}
	if len(b.Decide) != 1 || b.Decide[0].Title != "Name it" || b.Decide[0].Anchor != "name-it-the-user-decides" {
		t.Errorf("decide %+v", b.Decide)
	}
	if got := bugs.Mix(); got != "1 low, 1 medium" {
		t.Errorf("bugs %q", got)
	}
	if got := any.Mix(); got != "1 chore, 1 feature, 1 without a kind" {
		t.Errorf("any time %q", got)
	}
	if _, err := ParseBacklog("# Backlog\n\n## Bugs\n"); err == nil {
		t.Error("a backlog with no entries is no error")
	}
	if _, err := ParseBacklog("## Bugs\n\n### One\n\n  ``` starts a line\n\n### Two\n"); err == nil {
		t.Error("a fence left open, which hides the entries after it, is no error")
	}
	// GitHub numbers a repeated anchor over headings of every level.
	b, err := ParseBacklog("## Bugs\n\n### One\n\n#### Notes\n\n### Notes\n")
	if err != nil || b.Total != 2 || b.Sections[0].Entries[1].Anchor != "notes-1" {
		t.Errorf("a deeper heading: %+v %v", b, err)
	}
}

func TestBacklogMix(t *testing.T) {
	s := &BacklogSection{Entries: []*Entry{{Kind: "bug", Severity: "low"}, {Kind: "bug", Severity: "low"}}}
	if got := s.Mix(); got != "all low" {
		t.Errorf("mix %q", got)
	}
	s.Entries = append(s.Entries, &Entry{Kind: "feature"})
	if got := s.Mix(); got != "2 bugs, 1 feature" {
		t.Errorf("mix %q", got)
	}
}

func TestParseTooling(t *testing.T) {
	got, err := ParseTooling("# T\n\n## Now\n\n### Fix `it`\n\n- **not parked**\n\n## Parked\n\n### Runner\n\n- **One.** x\n  - **sub**\n- **Two.**\n\n## Later\n\n- **Three.**\n")
	if err != nil || len(got.Now) != 1 || got.Now[0].Title != "Fix `it`" || got.Now[0].Anchor != "fix-it" || got.Parked != 2 {
		t.Fatalf("tooling %+v %v", got, err)
	}
	if _, err := ParseTooling("# T\n\n## Now\n"); err == nil {
		t.Error("a file without Parked is no error")
	}
	if _, err := ParseTooling("# T\n\n## Now\n\n## Parked\n\n```\n"); err == nil {
		t.Error("a fence left open is no error")
	}
}

// The real files parse, and each entry has a kind, as each bug has a
// severity (internal/archtest holds both). A severity's reason is
// optional: no rule asks for one, and the page leaves it out.
func TestRealBacklog(t *testing.T) {
	b, err := loadBacklog("../../docs/BACKLOG.md", "../../docs/TOOLING.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range b.Sections {
		for _, e := range s.Entries {
			if e.Kind == "" {
				t.Errorf("%q has no kind", e.Title)
			}
			if e.Kind == "bug" && e.Severity == "" {
				t.Errorf("%q has no severity", e.Title)
			}
		}
	}
}

func bday(date string, bugs, rest int) BacklogDay {
	return BacklogDay{Date: date, Entries: bugs + rest, Kinds: map[string]int{"bug": bugs, "feature": rest}}
}

// The change is counted from the newest day at least a week back, else
// from the oldest; the day itself and later ones are not earlier days.
func TestBacklogTrend(t *testing.T) {
	now := time.Date(2026, 12, 24, 4, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name         string
		days         []BacklogDay
		since, trend string
	}{
		{"a week", []BacklogDay{bday("2026-12-10", 9, 9), bday("2026-12-16", 4, 3), bday("2026-12-20", 1, 1), bday("2026-12-24", 7, 7), bday("2026-12-25", 8, 8)},
			"16 Dec", "Since 16 Dec, bugs fell from 4 to 2 and everything else stayed at 3."},
		{"younger", []BacklogDay{bday("2026-12-20", 1, 2), bday("2026-12-22", 5, 5)},
			"20 Dec", "Since 20 Dec, bugs grew from 1 to 2 and everything else grew from 2 to 3."},
		{"first day", nil, "", ""},
	} {
		b := sampleBacklog(t)
		b.addTrend(c.days, now)
		if b.Date != "2026-12-24" || b.Since != c.since || b.Trend != c.trend {
			t.Errorf("%s: %q %q %q", c.name, b.Date, b.Since, b.Trend)
		}
		if len(b.Tiles) != 4 || b.Tiles[0].Value != "5" || (b.Tiles[0].Delta == "") != (c.since == "") {
			t.Errorf("%s: tiles %+v", c.name, b.Tiles)
		}
		if b.Tiles[1].Worse != (c.name == "younger") {
			t.Errorf("%s: bugs tile %+v", c.name, b.Tiles[1])
		}
	}
}

func TestLoadBacklogDays(t *testing.T) {
	site := t.TempDir()
	history := []byte(`[{"date":"2026-12-02","entries":2},{"date":"2026-12-01","entries":1}]`)
	if err := saveBacklogDay(site, bday("2026-12-02", 3, 4)); err != nil {
		t.Fatal(err)
	}
	for name, src := range map[string]string{
		"2026-12-03.json": `{"date":"2026-12-01","entries":1}`, // another day's
		"2026-12-04.json": `{"date":"2026-12-04","entries":-1}`,
		"2026-12-05.json": `{"date":"2026-12-05","entries":1,"kinds":{"bug":-1}}`,
		"2026-12-06.json": `{`,
		"2026-13-01.json": `{"date":"2026-13-01"}`,
		"notes.json":      `{"date":"2026-12-07"}`,
	} {
		if err := os.WriteFile(filepath.Join(site, backlogDir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	days, err := loadBacklogDays(site, history)
	if err != nil || len(days) != 2 || days[0].Entries != 1 || days[1].Entries != 7 {
		t.Fatalf("days %+v %v", days, err)
	}
	// The history the tool ships.
	days, err = loadBacklogDays(t.TempDir(), backlogHistory)
	if err != nil || len(days) == 0 {
		t.Fatalf("history %v %v", days, err)
	}
	for _, d := range days {
		sum := 0
		for _, n := range d.Kinds {
			sum += n
		}
		if !d.valid(d.Date) || sum != d.Entries {
			t.Errorf("history day %+v", d)
		}
	}
}

func read(t *testing.T, file string) string {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// main's run writes the page and keeps the day's counts, in the zone's
// day; a preview writes its own page and keeps nothing; a file whose form
// changed costs only this page, an old copy of it included.
func TestRunBacklog(t *testing.T) {
	site := t.TempDir()
	file := filepath.Join(t.TempDir(), "BACKLOG.md")
	write := func(src string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"-site", site, "-plan", "testdata/plan.md", "-repo", "a/b", "-backlog", file, "-tooling", "../../docs/TOOLING.md",
		"-now", "2026-12-25T04:00:00Z", "-zone", "America/Los_Angeles"}
	write(backlogSample)
	if err := os.MkdirAll(filepath.Join(site, "pr-preview", "pr-7"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := run(append(slices.Clone(args), "-preview", "7", "-ref", "x/y")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(site, "data")); !os.IsNotExist(err) {
		t.Errorf("a preview kept counts: %v", err)
	}
	page := read(t, filepath.Join(site, "pr-preview", "pr-7", "backlog.html"))
	for _, want := range []string{"Preview of", "https://github.com/a/b/blob/x/y/docs/BACKLOG.md#the--popup-b", "The <code>#</code> popup &lt;b&gt;", "Low: needs a hostile sender", "Since 17 Dec"} {
		if !strings.Contains(page, want) {
			t.Errorf("the preview lacks %q", want)
		}
	}
	if err := run(args); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(site, backlogDir, "2026-12-24.json")); got != `{"date":"2026-12-24","entries":5,"kinds":{"bug":2,"chore":1,"feature":1}}`+"\n" {
		t.Errorf("the day's counts: %s", got)
	}
	if !strings.Contains(read(t, filepath.Join(site, "index.html")), `<a href="backlog.html"><span>Backlog</span><b>5</b>`) {
		t.Error("the front page has no backlog link")
	}
	if !strings.Contains(read(t, filepath.Join(site, "plan.html")), `<a href="backlog.html">`) {
		t.Error("the plan page has no backlog link")
	}
	write("nothing\n")
	if err := run(args); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(site, "backlog.html")); !os.IsNotExist(err) {
		t.Errorf("the old page stayed: %v", err)
	}
	if strings.Contains(read(t, filepath.Join(site, "index.html")), "backlog.html") {
		t.Error("the front page links a page that is not there")
	}
}
