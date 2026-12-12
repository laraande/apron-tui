package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Plan is what the index shows from docs/PLAN.md: the increments with
// their status, the PRs that landed each one, the slices of the increment
// in progress, and the other PRs.
type Plan struct {
	Increments []*Increment
	Other      []PR
	// Warnings are the slice Status cells that start with no state: the
	// page still builds, with the cell's start as the state, and the
	// test on the real plan fails on them.
	Warnings []string
}

// Increment is a row of the Increments table.
type Increment struct {
	ID, Scope, Status string
	PRs               []PR
	Slices            []*Slice
	Mockups           []string
}

// Slice is a row of the table under "## Now: <increment>". Its Status
// cell starts with a short state, then "; " and any detail: the page shows
// the state where a status fits and the detail only on the plan page.
type Slice struct {
	Letter, Name, Scope, Status string
	Detail                      string
	PRs                         []int
	Mockups                     []string
}

// PR is a row of a Done table: its number, the increment or slice it
// belongs to (M2.1d2), and what landed. Work that was not in the plan is
// written with its Inc in parentheses, "(fix)" or "(M1.3e follow-up)":
// Unplanned. The rows under "Other work" are unplanned too.
type PR struct {
	Num       int
	Inc, What string
	Unplanned bool
}

var (
	incCell   = regexp.MustCompile(`^\*\*(M[0-9]+(?:\.[0-9x]+)?)\*\*$`)
	prCell    = regexp.MustCompile(`^#([0-9]+)$`)
	prRef     = regexp.MustCompile(`#([0-9]+)`)
	sliceCell = regexp.MustCompile(`^\*\*([a-z])\*\* (.+)$`)
	nowHead   = regexp.MustCompile(`^## Now: (M[0-9]+(?:\.[0-9]+)?)\b`)
	incID     = regexp.MustCompile(`\bM[0-9]+(?:\.[0-9]+)?[a-z]?[0-9]*\b`)
)

// ParsePlan reads PLAN.md. It is strict about the rows it recognizes, so
// that an edit that breaks a table fails the test on the real file rather
// than dropping a row from the page.
func ParsePlan(src string) (*Plan, error) {
	p := &Plan{}
	byID := map[string]*Increment{}
	var section, sub string
	var now, last *Increment // last: the increment of the Done row above
	for n, line := range strings.Split(src, "\n") {
		n++
		switch {
		case strings.HasPrefix(line, "## "):
			section, sub = line, ""
			if m := nowHead.FindStringSubmatch(line); m != nil {
				if now = byID[m[1]]; now == nil {
					return nil, fmt.Errorf("line %d: %q names no increment of the table", n, line)
				}
			}
			continue
		case strings.HasPrefix(line, "### "):
			sub, last = line, nil
			continue
		case !strings.HasPrefix(line, "|"):
			continue
		}
		cells := splitRow(line)
		if len(cells) == 0 || strings.Trim(cells[0], "-: ") == "" {
			continue // the delimiter row
		}
		switch {
		case section == "## Increments":
			m := incCell.FindStringSubmatch(cells[0])
			if m == nil {
				continue // the header
			}
			if len(cells) != 4 {
				return nil, fmt.Errorf("line %d: an increment row has %d cells, want 4", n, len(cells))
			}
			inc := &Increment{ID: m[1], Scope: cells[1], Status: status(cells[3])}
			if byID[inc.ID] != nil {
				return nil, fmt.Errorf("line %d: increment %s twice", n, inc.ID)
			}
			byID[inc.ID] = inc
			p.Increments = append(p.Increments, inc)
		case section == "## Done":
			m := prCell.FindStringSubmatch(cells[0])
			if m == nil {
				continue
			}
			num, _ := strconv.Atoi(m[1])
			if sub == "### Other work" {
				if len(cells) != 2 {
					return nil, fmt.Errorf("line %d: an other-work row has %d cells, want 2", n, len(cells))
				}
				p.Other = append(p.Other, PR{Num: num, What: cells[1], Unplanned: true})
				continue
			}
			if len(cells) != 4 {
				return nil, fmt.Errorf("line %d: a done row has %d cells, want 4", n, len(cells))
			}
			id, unplanned := cells[1], false
			if strings.HasPrefix(id, "(") && strings.HasSuffix(id, ")") {
				// Off the plan: the increment it names, else the row above's.
				id, unplanned = incID.FindString(id), true
			}
			inc := last
			if id != "" || !unplanned {
				inc = owner(p.Increments, id)
			}
			if inc == nil {
				return nil, fmt.Errorf("line %d: %s belongs to no increment of the table", n, cells[1])
			}
			last = inc
			inc.PRs = append(inc.PRs, PR{Num: num, Inc: strings.Trim(cells[1], "()"), What: cells[2], Unplanned: unplanned})
		case now != nil && strings.HasPrefix(section, "## Now:"):
			m := sliceCell.FindStringSubmatch(cells[0])
			if m == nil {
				continue
			}
			if len(cells) != 5 {
				return nil, fmt.Errorf("line %d: a slice row has %d cells, want 5", n, len(cells))
			}
			state, detail, ok := sliceStatus(cells[3])
			if !ok {
				p.Warnings = append(p.Warnings, fmt.Sprintf("line %d: slice %s's status %q: start it with one of %s, then \"; \" and any detail",
					n, m[1], clip(cells[3], 40), strings.Join(sliceStates, ", ")))
				state, detail = clip(state, 20), status(cells[3])
			}
			s := &Slice{Letter: m[1], Name: m[2], Scope: cells[1], Status: state, Detail: detail}
			for _, r := range prRef.FindAllStringSubmatch(cells[4], -1) {
				num, _ := strconv.Atoi(r[1])
				s.PRs = append(s.PRs, num)
			}
			now.Slices = append(now.Slices, s)
		}
	}
	if len(p.Increments) == 0 {
		return nil, fmt.Errorf("no increments: is there a table under \"## Increments\"?")
	}
	return p, nil
}

// owner is the increment a Done row's id belongs to: the longest increment
// id it starts with (M2.1d2 → M2.1).
func owner(incs []*Increment, id string) *Increment {
	var best *Increment
	for _, inc := range incs {
		if strings.HasPrefix(id, inc.ID) && (len(id) == len(inc.ID) || !isDigitOrDot(id[len(inc.ID)])) {
			if best == nil || len(inc.ID) > len(best.ID) {
				best = inc
			}
		}
	}
	return best
}

func isDigitOrDot(b byte) bool { return b == '.' || (b >= '0' && b <= '9') }

func status(s string) string { return strings.Trim(s, "* ") }

// sliceStates are the states a slice's Status cell may start with.
var sliceStates = []string{"done", "in review", "in progress", "next", "planned", "open", "deferred"}

// sliceStatus splits a slice's Status cell at its first ";" into the
// state and the detail. A state may carry a note in parentheses, as
// PLAN's "in progress (<branch>)" does: the note starts the detail. ok is
// false if the state is not one of sliceStates; state is then the text
// before the ";", for the page to fall back on.
func sliceStatus(cell string) (state, detail string, ok bool) {
	state, detail, _ = strings.Cut(cell, ";")
	state, detail = status(state), strings.TrimSpace(detail)
	for _, s := range sliceStates {
		if strings.EqualFold(state, s) {
			return state, detail, true
		}
		if len(state) > len(s) && strings.EqualFold(state[:len(s)], s) && strings.HasPrefix(state[len(s):], " (") {
			note := strings.TrimSpace(state[len(s):])
			if detail != "" {
				note += "; " + detail
			}
			return state[:len(s)], note, true
		}
	}
	return state, detail, false
}

// clip is s cut to n runes, for an error message.
func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// splitRow splits a table row as GitHub does: on every | not escaped as
// \|, also inside a code span (GFM 4.10). \\ is an escaped backslash, so
// the | after it splits.
func splitRow(line string) []string {
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(line, "|")
	var cells []string
	var cell strings.Builder
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case c == '\\' && i+1 < len(line) && line[i+1] == '|':
			cell.WriteByte('|')
			i++
			continue
		case c == '\\' && i+1 < len(line) && line[i+1] == '\\':
			cell.WriteString(`\\`)
			i++
			continue
		case c == '|' && i == len(line)-1:
			continue // the closing pipe
		case c == '|':
			cells = append(cells, strings.TrimSpace(cell.String()))
			cell.Reset()
			continue
		}
		cell.WriteByte(c)
	}
	return append(cells, strings.TrimSpace(cell.String()))
}
