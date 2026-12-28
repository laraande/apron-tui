package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Backlog is what the backlog page draws: docs/BACKLOG.md and its entries
// as they are now, the counts of docs/TOOLING.md, and how the counts moved.
type Backlog struct {
	Sections []*BacklogSection
	Total    int
	Bugs     int
	Decide   []*Entry // the entries that wait for the user, in the page's order
	Tooling  *Tooling // nil without docs/TOOLING.md

	Date  string // the day of the counts
	Since string // the day the changes are counted from; empty without one
	Tiles []Tile
	Trend string // the change in a sentence; empty without Since
}

// BacklogSection is a "## " section that has entries.
type BacklogSection struct {
	Name    string // without a part in parentheses at its end
	Entries []*Entry
}

// Entry is an entry of docs/BACKLOG.md: a file of its own in the folder
// its section names.
type Entry struct {
	Title    string // without userDecides
	Path     string // its file, from docs/; empty when it is in no file of its own
	Kind     string
	Severity string // a bug's: the first word, "low"
	Reason   string // the first sentence after it
	Decide   bool   // it waits for the user
}

// File is e's file from the repository's root, or the backlog's own when
// it has none.
func (e *Entry) File() string {
	if e.Path == "" {
		return "docs/BACKLOG.md"
	}
	return "docs/" + e.Path
}

// userDecides ends the title of an entry that waits for the user.
const userDecides = " (the user decides)"

// Tooling is the counts of docs/TOOLING.md.
type Tooling struct {
	Now    []*Entry // title and path only
	Parked int
}

// entriesLine is the line of a section, or of a group in one, that names
// the folder of its entries, relative to the file.
var entriesLine = regexp.MustCompile(`^Entries: \[([a-z0-9/-]+)/\]\(([a-z0-9/-]+)/\)$`)

// readEntries returns the backlog file with the entries of each folder
// it names in that line's place, the title of each ("# " on its file's
// first line) a heading one level below its section's; and each entry's
// path from the file's folder, by title. .claude/scripts/entries.py
// reads the same form for the scripts, and TestEntryFiles
// (internal/archtest) holds it, unique titles included.
func readEntries(file string) (text string, paths map[string]string, err error) {
	src, err := os.ReadFile(file)
	if err != nil {
		return "", nil, err
	}
	var out strings.Builder
	paths = map[string]string{}
	level, fenced := 2, false
	for line := range strings.Lines(string(src)) {
		if strings.HasPrefix(line, "```") {
			fenced = !fenced
		}
		if l, _ := headingLine(line); l > 0 && !fenced {
			level = l
		}
		m := entriesLine.FindStringSubmatch(strings.TrimRight(line, "\n"))
		if m == nil || fenced || m[1] != m[2] {
			out.WriteString(line)
			continue
		}
		dir := filepath.Join(filepath.Dir(file), filepath.FromSlash(m[1]))
		files, err := os.ReadDir(dir) // sorted; git keeps no empty folder
		if err != nil && !os.IsNotExist(err) {
			return "", nil, err
		}
		for _, f := range files {
			if !f.Type().IsRegular() || !strings.HasSuffix(f.Name(), ".md") {
				continue
			}
			src, err := os.ReadFile(filepath.Join(dir, f.Name()))
			if err != nil {
				return "", nil, err
			}
			entry := strings.Trim(string(src), "\n")
			title, _, _ := strings.Cut(entry, "\n")
			paths[strings.TrimSpace(strings.TrimPrefix(title, "#"))] = m[1] + "/" + f.Name()
			out.WriteString(strings.Repeat("#", level) + entry + "\n\n")
		}
	}
	return out.String(), paths, nil
}

// errFence is a file whose last ``` fence never closes: what follows it
// would be left out of the counts.
var errFence = errors.New("a ``` fence is left open")

// proseLines calls f with each line of src that is not in a ``` fence.
func proseLines(src string, f func(line string)) error {
	fenced := false
	for line := range strings.SplitSeq(src, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced
			continue
		}
		if !fenced {
			f(line)
		}
	}
	if fenced {
		return errFence
	}
	return nil
}

// headingLine is a heading line's level and text; level 0 is any other line.
func headingLine(line string) (level int, text string) {
	level = len(line) - len(strings.TrimLeft(line, "#"))
	if level == 0 || !strings.HasPrefix(line[level:], " ") {
		return 0, ""
	}
	return level, strings.TrimSpace(line[level:])
}

// ParseBacklog reads docs/BACKLOG.md's text and paths (readEntries): an
// entry is a "### " heading. The entries' form is held by
// internal/archtest (TestBacklogKinds, TestBacklogFields); an entry
// without a Kind is kept, and counted as one. A file with no entries is
// an error: its form changed.
func ParseBacklog(src string, paths map[string]string) (*Backlog, error) {
	b := &Backlog{}
	var sec *BacklogSection
	var e *Entry
	var severity []string // the lines of the entry's Severity field
	inSeverity := false
	end := func() {
		if e != nil {
			e.Severity, e.Reason = splitSeverity(strings.Join(severity, " "))
		}
		e, severity, inSeverity = nil, nil, false
	}
	err := proseLines(src, func(line string) {
		level, h := headingLine(line)
		switch level {
		case 0:
		case 2:
			end()
			sec = &BacklogSection{Name: h}
			if i := strings.LastIndex(h, " ("); i > 0 && strings.HasSuffix(h, ")") {
				sec.Name = h[:i]
			}
			b.Sections = append(b.Sections, sec)
			return
		case 3:
			end()
			if sec == nil {
				return
			}
			e = &Entry{Path: paths[h]}
			e.Title, e.Decide = strings.CutSuffix(h, userDecides)
			sec.Entries = append(sec.Entries, e)
			return
		default:
			return
		}
		if e == nil {
			return
		}
		if v, ok := strings.CutPrefix(line, "- **Kind:** "); ok && e.Kind == "" {
			e.Kind = strings.TrimSpace(v)
		}
		if v, ok := strings.CutPrefix(line, "- **Severity:** "); ok {
			severity, inSeverity = []string{strings.TrimSpace(v)}, true
			return
		}
		if inSeverity && strings.HasPrefix(line, "  ") {
			severity = append(severity, strings.TrimSpace(line))
			return
		}
		inSeverity = false
	})
	if err != nil {
		return nil, err
	}
	end()
	b.Sections = slices.DeleteFunc(b.Sections, func(s *BacklogSection) bool { return len(s.Entries) == 0 })
	for _, s := range b.Sections {
		for _, e := range s.Entries {
			b.Total++
			if e.Kind == "bug" {
				b.Bugs++
			}
			if e.Decide {
				b.Decide = append(b.Decide, e)
			}
		}
	}
	if b.Total == 0 {
		return nil, fmt.Errorf("no entries")
	}
	return b, nil
}

// splitSeverity splits a Severity field, "low (the user, 2026-12-20):
// needs a hostile sender. More.", into its first word and the first
// sentence after the colon.
func splitSeverity(s string) (level, reason string) {
	head, rest, _ := strings.Cut(s, ": ")
	if f := strings.Fields(head); len(f) > 0 {
		level = strings.ToLower(strings.Trim(f[0], ".,;:"))
	}
	reason, _, _ = strings.Cut(rest, ". ")
	return level, strings.TrimSuffix(reason, ".")
}

// ParseTooling reads docs/TOOLING.md's text and paths (readEntries): an
// entry is a "### " heading under Now, and a "#### " one, in a group,
// under Parked.
func ParseTooling(src string, paths map[string]string) (*Tooling, error) {
	t := &Tooling{}
	section := ""
	found := 0
	err := proseLines(src, func(line string) {
		level, h := headingLine(line)
		switch {
		case level == 2:
			section = h
			if h == "Now" || h == "Parked" {
				found++
			}
		case level == 3 && section == "Now":
			t.Now = append(t.Now, &Entry{Title: h, Path: paths[h]})
		case level == 4 && section == "Parked":
			t.Parked++
		}
	})
	if err != nil {
		return nil, err
	}
	if found != 2 {
		return nil, fmt.Errorf("no Now and Parked sections")
	}
	return t, nil
}

// Mix is the section's entries by kind, the most first ("21 enhancements,
// 19 features"); of a section with only bugs, by severity.
func (s *BacklogSection) Mix() string {
	onlyBugs := !slices.ContainsFunc(s.Entries, func(e *Entry) bool { return e.Kind != "bug" })
	count := map[string]int{}
	for _, e := range s.Entries {
		switch {
		case onlyBugs && e.Severity == "":
			count["not rated"]++
		case onlyBugs:
			count[e.Severity]++
		case e.Kind == "":
			count["without a kind"]++
		default:
			count[e.Kind]++
		}
	}
	names := make([]string, 0, len(count))
	for n := range count {
		names = append(names, n)
	}
	slices.SortFunc(names, func(a, b string) int {
		if count[a] != count[b] {
			return count[b] - count[a]
		}
		return strings.Compare(a, b)
	})
	if onlyBugs && len(names) == 1 {
		return "all " + names[0]
	}
	for i, n := range names {
		names[i] = fmt.Sprintf("%d %s", count[n], n)
		if !onlyBugs && n != "without a kind" && count[n] != 1 {
			names[i] += "s"
		}
	}
	return strings.Join(names, ", ")
}

// AboveLow counts the bugs rated other than low.
func (b *Backlog) AboveLow() int {
	n := 0
	for _, s := range b.Sections {
		for _, e := range s.Entries {
			if e.Kind == "bug" && e.Severity != "low" {
				n++
			}
		}
	}
	return n
}

// BacklogDay is a day's counts, kept by the site in
// data/backlog/<date>.json.
type BacklogDay struct {
	Date    string         `json:"date"`
	Entries int            `json:"entries"`
	Kinds   map[string]int `json:"kinds"`
}

// backlogDir is where the site keeps the days' counts.
const backlogDir = "data/backlog"

// backlogHistory is days before the site kept them (11 to 23 December
// 2026), counted from git's history of docs/BACKLOG.md.
//
//go:embed backlog-history.json
var backlogHistory []byte

// valid reports whether d is the counts of day date.
func (d BacklogDay) valid(date string) bool {
	if _, err := time.Parse(time.DateOnly, d.Date); err != nil || d.Date != date || d.Entries < 0 {
		return false
	}
	for _, n := range d.Kinds {
		if n < 0 {
			return false
		}
	}
	return true
}

// day is b's counts, as those of date.
func (b *Backlog) day(date string) BacklogDay {
	d := BacklogDay{Date: date, Entries: b.Total, Kinds: map[string]int{}}
	for _, s := range b.Sections {
		for _, e := range s.Entries {
			if e.Kind != "" {
				d.Kinds[e.Kind]++
			}
		}
	}
	return d
}

// loadBacklogDays reads the days of history and of site's data/backlog,
// which wins, oldest first. A file that is not a day's counts is left
// out with a warning.
func loadBacklogDays(site string, history []byte) ([]BacklogDay, error) {
	var old []BacklogDay
	if err := json.Unmarshal(history, &old); err != nil {
		return nil, fmt.Errorf("backlog-history.json: %w", err)
	}
	byDate := map[string]BacklogDay{}
	for _, d := range old {
		byDate[d.Date] = d
	}
	dir := filepath.Join(site, backlogDir)
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	for _, e := range entries {
		m := snapshotName.FindStringSubmatch(e.Name())
		if m == nil || !e.Type().IsRegular() {
			continue
		}
		src, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		var d BacklogDay
		if err := json.Unmarshal(src, &d); err != nil || !d.valid(m[1]) {
			fmt.Fprintf(os.Stderr, "::warning::%s/%s: not a day's counts (%v)\n", backlogDir, e.Name(), err)
			continue
		}
		byDate[d.Date] = d
	}
	days := make([]BacklogDay, 0, len(byDate))
	for _, d := range byDate {
		days = append(days, d)
	}
	slices.SortFunc(days, func(a, b BacklogDay) int { return strings.Compare(a.Date, b.Date) })
	return days, nil
}

// saveBacklogDay keeps d in site's data/backlog; the day's last counts
// replace earlier ones.
func saveBacklogDay(site string, d BacklogDay) error {
	src, err := json.Marshal(d)
	if err != nil {
		return err
	}
	dir := filepath.Join(site, backlogDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, d.Date+".json"), append(src, '\n'), 0o644)
}

// backlogWeek is how many days back the changes are counted from.
const backlogWeek = 7

// addTrend sets b's tiles and trend, for its counts on the day now, from
// the earlier days (oldest first): the changes since the newest day at
// least a week back or, without one, the oldest. A day from now on is
// left out.
func (b *Backlog) addTrend(days []BacklogDay, now time.Time) {
	today := b.day(now.Format(time.DateOnly))
	b.Date = today.Date
	days = slices.DeleteFunc(slices.Clone(days), func(d BacklogDay) bool { return d.Date >= today.Date })
	var from *BacklogDay
	week := now.AddDate(0, 0, -backlogWeek).Format(time.DateOnly)
	for i, d := range days {
		if from == nil || d.Date <= week {
			from = &days[i]
		}
	}
	if from != nil {
		t, _ := time.Parse(time.DateOnly, from.Date) // checked when read
		b.Since = shortDay(t)
	}
	shown := append(days, today)
	shown = shown[max(0, len(shown)-trendDays):]
	add := func(name string, worse bool, count func(BacklogDay) int) {
		v := make([]float64, len(shown))
		for i, d := range shown {
			v[i] = float64(count(d))
		}
		t := Tile{Name: name, Value: thousands(count(today)), Points: sparkline(v)}
		if from != nil {
			d := count(today) - count(*from)
			t.Delta, t.Worse = signed(float64(d), false), worse && d > 0
		}
		b.Tiles = append(b.Tiles, t)
	}
	bugs := func(d BacklogDay) int { return d.Kinds["bug"] }
	add("All entries", false, func(d BacklogDay) int { return d.Entries })
	add("Bugs", true, bugs)
	add("Features and enhancements", false, func(d BacklogDay) int { return d.Kinds["feature"] + d.Kinds["enhancement"] })
	add("Chores", false, func(d BacklogDay) int { return d.Kinds["chore"] })
	if from != nil {
		b.Trend = fmt.Sprintf("Since %s, bugs %s and everything else %s.", b.Since,
			moved(bugs(*from), bugs(today)), moved(from.Entries-bugs(*from), today.Entries-bugs(today)))
	}
}

// moved says how a count went from a to b.
func moved(a, b int) string {
	switch {
	case b < a:
		return fmt.Sprintf("fell from %d to %d", a, b)
	case b > a:
		return fmt.Sprintf("grew from %d to %d", a, b)
	}
	return fmt.Sprintf("stayed at %d", a)
}

// loadBacklog reads the page's two files and their entries; no backlogFile is no page, and
// no toolingFile leaves its part out.
func loadBacklog(backlogFile, toolingFile string) (*Backlog, error) {
	if backlogFile == "" {
		return nil, nil
	}
	src, paths, err := readEntries(backlogFile)
	if err != nil {
		return nil, err
	}
	b, err := ParseBacklog(src, paths)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", backlogFile, err)
	}
	if toolingFile == "" {
		return b, nil
	}
	if src, paths, err = readEntries(toolingFile); err != nil {
		return nil, err
	}
	if b.Tooling, err = ParseTooling(src, paths); err != nil {
		return nil, fmt.Errorf("%s: %w", toolingFile, err)
	}
	return b, nil
}
