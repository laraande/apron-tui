package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// A review is docs/health/YYYY-MM-DD-<milestone>.md (docs/health/README.md):
//
//	# Title
//	- **Commit:** … (a list about the review)
//
//	## A section
//	Paragraphs, "- " lists (a "**Label:**" item is a field) and | tables |.
//
//	## Recommendations
//	### 1. A recommendation
//	- **What:** … - **Why:** … - **Risk:** … - **When:** …
//	- **Decision:** open | accepted … | ignored: <reason>
type Review struct {
	File, Name string // the file, and its page's name: the file without .md
	Date       time.Time
	Title      string
	About      []Item // the list under the title
	Sections   []Section
	Recs       []Rec
	Open       int // recommendations not decided yet
	Accepted   int
	Ignored    int
}

// Section is a "## " part of a review: blocks, or the recommendations.
type Section struct {
	Heading string
	Blocks  []RBlock
	Recs    bool // the place of the recommendations
}

// RBlock is a paragraph, a list or a table.
type RBlock struct {
	Text  string
	Items []Item
	Table *Table
}

// Item is a list item; a "**Label:** text" item has its label apart.
type Item struct{ Label, Text string }

// Table is a markdown table: the header, the rows, and which columns are
// right-aligned ("---:").
type Table struct {
	Head  []string
	Rows  [][]string
	Right []bool
}

// Rec is a recommendation: its number and title, its fields but the
// decision, and the decision: State open, accepted or ignored, with what
// followed it (the reason, or where it went).
type Rec struct {
	Num    int
	Title  string
	Fields []Item
	State  string
	Note   string
	Raw    string // its text as written, to find the functions it names
}

var (
	reviewName = regexp.MustCompile(`^([0-9]{4}-[0-9]{2}-[0-9]{2})-[a-z0-9][a-z0-9.-]*\.md$`)
	recHead    = regexp.MustCompile(`^### ([0-9]+)\. (.+)$`)
	fieldItem  = regexp.MustCompile(`^\*\*([^*]+):\*\* ?(.*)$`)
	decision   = regexp.MustCompile(`^(open|accepted|ignored)\b[:,]? ?(.*)$`)
)

// maxReview bounds a review's size.
const maxReview = 64 << 10

// loadReviews reads the reviews of dir, newest first. A file that does not
// parse is left out with a warning: one review must not stop the site's
// build (TestRealReviews holds main's to the format).
func loadReviews(dir string) ([]*Review, error) {
	if dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []*Review
	for i := len(entries) - 1; i >= 0; i-- { // ReadDir sorts by name: the dates
		e := entries[i]
		if !reviewName.MatchString(e.Name()) || !e.Type().IsRegular() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		r, err := parseReview(e.Name(), string(b))
		if err != nil {
			fmt.Fprintf(os.Stderr, "::warning::docs/health/%s: %v\n", e.Name(), err)
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

// parseReview reads the review called name.
func parseReview(name, src string) (*Review, error) {
	m := reviewName.FindStringSubmatch(name)
	if m == nil {
		return nil, fmt.Errorf("the name must be YYYY-MM-DD-<milestone>.md, in lower case")
	}
	date, err := time.Parse(time.DateOnly, m[1])
	if err != nil {
		return nil, err
	}
	if len(src) > maxReview {
		return nil, fmt.Errorf("longer than %d bytes", maxReview)
	}
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	if !strings.HasPrefix(lines[0], "# ") || strings.TrimSpace(lines[0][2:]) == "" {
		return nil, fmt.Errorf("the first line must be \"# <title>\"")
	}
	r := &Review{File: name, Name: strings.TrimSuffix(name, ".md"), Date: date, Title: strings.TrimSpace(lines[0][2:])}

	var (
		sec   *Section // nil before the first "## "
		rec   *Rec
		cur   *RBlock // the paragraph, list or table being read
		about = true  // the list right under the title
	)
	flush := func() error {
		if cur == nil {
			return nil
		}
		b := *cur
		cur = nil
		switch {
		case rec != nil:
			if b.Items == nil {
				return fmt.Errorf("recommendation %d: only a list of fields", rec.Num)
			}
			for _, it := range b.Items {
				if it.Label == "" {
					return fmt.Errorf("recommendation %d: %q is not a **Field:**", rec.Num, it.Text)
				}
				if it.Label == "Decision" {
					d := decision.FindStringSubmatch(it.Text)
					if d == nil {
						return fmt.Errorf("recommendation %d: the decision must be open, accepted or ignored: %q", rec.Num, it.Text)
					}
					rec.State, rec.Note = d[1], d[2]
					continue
				}
				rec.Fields = append(rec.Fields, it)
			}
		case sec == nil && about && b.Items != nil:
			r.About = b.Items
		case sec == nil:
			return fmt.Errorf("text before the first \"## \" heading")
		default:
			sec.Blocks = append(sec.Blocks, b)
		}
		about = false
		return nil
	}
	endRec := func() error {
		if rec == nil {
			return nil
		}
		if rec.State == "" {
			return fmt.Errorf("recommendation %d has no **Decision:**", rec.Num)
		}
		r.Recs = append(r.Recs, *rec)
		rec = nil
		return nil
	}
	for i, line := range lines[1:] {
		t := strings.TrimSpace(line)
		var err error
		switch {
		case t == "":
			err = flush()
		case strings.HasPrefix(line, "### "):
			hm := recHead.FindStringSubmatch(line)
			if hm == nil || sec == nil || !sec.Recs {
				return nil, fmt.Errorf("line %d: \"### <n>. <title>\" only under \"## Recommendations\"", i+2)
			}
			if err = flush(); err == nil {
				err = endRec()
			}
			n, _ := strconv.Atoi(hm[1])
			rec = &Rec{Num: n, Title: strings.TrimSpace(hm[2])}
		case strings.HasPrefix(line, "## "):
			if err = flush(); err == nil {
				err = endRec()
			}
			h := strings.TrimSpace(line[3:])
			r.Sections = append(r.Sections, Section{Heading: h, Recs: strings.EqualFold(h, "Recommendations")})
			sec = &r.Sections[len(r.Sections)-1]
		case strings.HasPrefix(line, "#"):
			return nil, fmt.Errorf("line %d: only \"## \" and \"### \" headings after the title", i+2)
		case strings.HasPrefix(t, "|"):
			if cur == nil || cur.Table == nil {
				if err = flush(); err != nil {
					break
				}
				cur = &RBlock{Table: &Table{}}
			}
			err = addRow(cur.Table, t)
		case strings.HasPrefix(t, "- "):
			if cur == nil || cur.Items == nil {
				if err = flush(); err != nil {
					break
				}
				cur = &RBlock{Items: []Item{}}
			}
			it := Item{Text: strings.TrimSpace(t[2:])}
			if f := fieldItem.FindStringSubmatch(it.Text); f != nil {
				it = Item{Label: f[1], Text: f[2]}
			}
			cur.Items = append(cur.Items, it)
			if rec != nil {
				rec.Raw += " " + it.Text
			}
		case cur != nil && cur.Items != nil && (line[0] == ' ' || line[0] == '\t'):
			// An indented line continues the item above.
			last := &cur.Items[len(cur.Items)-1]
			last.Text = strings.TrimSpace(last.Text + " " + t)
			if rec != nil {
				rec.Raw += " " + t
			}
		default:
			if cur == nil || cur.Text == "" {
				if err = flush(); err != nil {
					break
				}
				cur = &RBlock{Text: t}
			} else {
				cur.Text += " " + t
			}
		}
		if err != nil {
			return nil, err
		}
	}
	if err := flush(); err != nil {
		return nil, err
	}
	if err := endRec(); err != nil {
		return nil, err
	}
	for _, rc := range r.Recs {
		switch rc.State {
		case "open":
			r.Open++
		case "accepted":
			r.Accepted++
		case "ignored":
			r.Ignored++
		}
	}
	return r, nil
}

var separator = regexp.MustCompile(`^:?-{3,}:?$`)

// addRow adds the table line t (it starts with "|") to tb: the header,
// the separator, which sets the alignment, or a row.
func addRow(tb *Table, t string) error {
	cells := strings.Split(strings.Trim(t, "|"), "|")
	for i := range cells {
		cells[i] = strings.TrimSpace(cells[i])
	}
	switch {
	case tb.Head == nil:
		tb.Head = cells
	case tb.Right == nil:
		if len(cells) != len(tb.Head) {
			return fmt.Errorf("a table's separator must have a cell per column")
		}
		tb.Right = make([]bool, len(cells))
		for i, c := range cells {
			if !separator.MatchString(c) {
				return fmt.Errorf("the line after a table's header must be its separator: %q", t)
			}
			tb.Right[i] = strings.HasSuffix(c, ":")
		}
	default:
		if len(cells) != len(tb.Head) {
			return fmt.Errorf("a table row needs %d cells: %q", len(tb.Head), t)
		}
		tb.Rows = append(tb.Rows, cells)
	}
	return nil
}
