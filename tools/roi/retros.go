package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Outcome is how a chain run ended, as its retro says.
type Outcome int

const (
	Green    Outcome = iota
	Decision         // stopped for the user's decision
	Chain            // stopped by the chain itself
)

var (
	retroName  = regexp.MustCompile(`^([0-9]{4}-[0-9]{2}-[0-9]{2})-.+\.md$`)
	againName  = regexp.MustCompile(`^(.+)-[0-9]+\.md$`)
	outcomeH2  = regexp.MustCompile(`^##\s+(?:[0-9]+\.\s*)?Outcome\b`)
	anyHeading = regexp.MustCompile(`^#{1,6}\s`)
)

// outcome reads the outcome of retro src: the first paragraph after its
// "## Outcome" heading (or "## 1. Outcome"), without markdown's *. It
// starts with "Green": green; it says the run needs a decision or the
// user: decision; anything else, a retro without the section too: chain.
func outcome(src string) Outcome {
	var para []string
	in := false
	for _, line := range strings.Split(src, "\n") {
		line = strings.TrimRight(line, "\r")
		if !in {
			in = outcomeH2.MatchString(line)
			continue
		}
		if anyHeading.MatchString(line) {
			break
		}
		if strings.TrimSpace(line) == "" {
			if len(para) > 0 {
				break
			}
			continue
		}
		para = append(para, strings.TrimSpace(line))
	}
	p := strings.ToLower(strings.ReplaceAll(strings.Join(para, " "), "*", ""))
	switch {
	case strings.HasPrefix(strings.TrimSpace(p), "green"):
		return Green
	case strings.Contains(p, "needs a decision"), strings.Contains(p, "needs_decision"), strings.Contains(p, "needs the user"):
		return Decision
	default:
		return Chain
	}
}

// Retro is one chain run's retro: its day and outcome.
type Retro struct {
	Day     time.Time // midnight UTC of the day in its name
	Outcome Outcome
}

// readRetros reads the retros in dir: the *.md files named
// <YYYY-MM-DD>-<row>-<run id>.md. A second retro of a run, named with -2,
// -3, ... after the first one's name, is left out: the name without its
// last -<n> is a retro there too.
func readRetros(dir string) ([]Retro, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, e := range entries {
		names[e.Name()] = e.Type().IsRegular()
	}
	var out []Retro
	for _, e := range entries {
		m := retroName.FindStringSubmatch(e.Name())
		if m == nil || !e.Type().IsRegular() {
			continue
		}
		if a := againName.FindStringSubmatch(e.Name()); a != nil && names[a[1]+".md"] {
			continue
		}
		day, err := time.Parse(time.DateOnly, m[1])
		if err != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		out = append(out, Retro{Day: day, Outcome: outcome(string(b))})
	}
	return out, nil
}
