package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// A note is docs/journal/YYYY-MM-DD-<slug>.md (docs/journal/README.md):
//
//	# Title
//	by <GitHub login>
//
//	Paragraphs, `code`, **bold** and "- " lists.
//
//	## Decisions
//	- each item here is also listed in the day's Decisions row
type Note struct {
	File   string
	Date   time.Time // the day it belongs to, from its name
	Title  string
	Author string
	Blocks []Block
	// Decisions are the items of its "## Decisions" section.
	Decisions []string
}

// Block is a part of a note: a heading, a paragraph or a list. Decision
// marks the "## Decisions" section, which the day's Decisions row shows.
type Block struct {
	Heading  string
	Text     string
	Items    []string
	Decision bool
}

var (
	noteName = regexp.MustCompile(`^([0-9]{4}-[0-9]{2}-[0-9]{2})-[a-z0-9][a-z0-9-]*\.md$`)
	ghLogin  = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)
)

// maxNote bounds a note's size; a longer text belongs in docs/.
const maxNote = 16 << 10

// loadNotes reads the notes of dir, dated in loc; a missing dir has none.
func loadNotes(dir string, loc *time.Location) ([]*Note, error) {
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
	var out []*Note
	for _, e := range entries {
		if e.Name() == "README.md" || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		if !e.Type().IsRegular() {
			return nil, fmt.Errorf("%s: not a regular file", path)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		n, err := parseNote(e.Name(), string(b), loc)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		out = append(out, n)
	}
	return out, nil
}

// parseNote reads a note called name.
func parseNote(name, src string, loc *time.Location) (*Note, error) {
	m := noteName.FindStringSubmatch(name)
	if m == nil {
		return nil, fmt.Errorf("the name must be YYYY-MM-DD-<slug>.md, in lower case")
	}
	date, err := time.ParseInLocation(time.DateOnly, m[1], loc)
	if err != nil {
		return nil, err
	}
	if len(src) > maxNote {
		return nil, fmt.Errorf("longer than %d bytes", maxNote)
	}
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	if !strings.HasPrefix(lines[0], "# ") || strings.TrimSpace(lines[0][2:]) == "" {
		return nil, fmt.Errorf("the first line must be \"# <title>\"")
	}
	n := &Note{File: name, Date: date, Title: strings.TrimSpace(lines[0][2:])}
	lines = lines[1:]
	if len(lines) > 0 && strings.HasPrefix(lines[0], "by ") {
		n.Author = strings.TrimSpace(lines[0][3:])
		if !ghLogin.MatchString(n.Author) {
			return nil, fmt.Errorf("%q is not a GitHub login", n.Author)
		}
		lines = lines[1:]
	}

	var cur *Block // the paragraph or list being read
	section := ""
	flush := func() {
		if cur != nil {
			cur.Decision = strings.EqualFold(section, "Decisions")
			n.Blocks = append(n.Blocks, *cur)
			if cur.Decision {
				n.Decisions = append(n.Decisions, cur.Items...)
			}
			cur = nil
		}
	}
	for _, line := range lines {
		t := strings.TrimSpace(line)
		switch {
		case t == "":
			flush()
		case strings.HasPrefix(line, "## "):
			flush()
			section = strings.TrimSpace(line[3:])
			n.Blocks = append(n.Blocks, Block{Heading: section, Decision: strings.EqualFold(section, "Decisions")})
		case strings.HasPrefix(line, "#"):
			return nil, fmt.Errorf("only \"## \" headings after the title: %q", line)
		case strings.HasPrefix(line, "- "):
			if cur == nil || cur.Items == nil {
				flush()
				cur = &Block{Items: []string{}}
			}
			cur.Items = append(cur.Items, strings.TrimSpace(line[2:]))
		case cur != nil && cur.Items != nil && (line[0] == ' ' || line[0] == '\t'):
			// An indented line continues the item above.
			cur.Items[len(cur.Items)-1] += " " + t
		default:
			if cur == nil || cur.Items != nil {
				flush()
				cur = &Block{Text: t}
			} else {
				cur.Text += " " + t
			}
		}
	}
	flush()
	return n, nil
}
