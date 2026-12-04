package main

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// The output of the pinned tools (docs/health/README.md). A line this does
// not expect is an error: a new version that writes differently must not
// be read as zero.

var (
	// dupl v1.0.0: "found 2 clones:", then one "  file:from,to" per place,
	// and "Found total N clone groups." at the end.
	duplGroup = regexp.MustCompile(`^found [0-9]+ clones:$`)
	duplPlace = regexp.MustCompile(`^\s+(\S+:[0-9]+,[0-9]+)$`)
	duplTotal = regexp.MustCompile(`^Found total ([0-9]+) clone groups\.$`)
	// gocyclo v0.6.0 and gocognit v1.2.0: "<score> <pkg> <func> <file:line:col>".
	funcLine = regexp.MustCompile(`^([0-9]+) (\S+) (\S+) (\S+):([0-9]+):[0-9]+$`)
	// gocyclo -avg ends with "Average: 5.23".
	cycloAvg = regexp.MustCompile(`^Average: ([0-9.]+|NaN)$`)
)

func parseDupl(out string, s *Snapshot) error {
	total := -1
	for _, l := range strings.Split(out, "\n") {
		switch {
		case l == "":
		case duplGroup.MatchString(l):
			s.Clones = append(s.Clones, []string{})
		case duplPlace.MatchString(l) && len(s.Clones) > 0:
			g := &s.Clones[len(s.Clones)-1]
			*g = append(*g, duplPlace.FindStringSubmatch(l)[1])
		case duplTotal.MatchString(l):
			total, _ = strconv.Atoi(duplTotal.FindStringSubmatch(l)[1])
		default:
			return fmt.Errorf("unexpected line %q", l)
		}
	}
	if total != len(s.Clones) {
		return fmt.Errorf("%d clone groups listed, total says %d", len(s.Clones), total)
	}
	for _, g := range s.Clones {
		sort.Strings(g)
	}
	return nil
}

func parseCyclo(out string, s *Snapshot) error {
	avg := false
	for _, l := range strings.Split(out, "\n") {
		switch {
		case l == "":
		case funcLine.MatchString(l):
			s.Funcs++
		case cycloAvg.MatchString(l):
			if v := cycloAvg.FindStringSubmatch(l)[1]; v != "NaN" {
				f, err := strconv.ParseFloat(v, 64)
				if err != nil {
					return err
				}
				s.Cyclo = f
			}
			avg = true
		default:
			return fmt.Errorf("unexpected line %q", l)
		}
	}
	if !avg {
		return fmt.Errorf("no Average line: run gocyclo with -avg")
	}
	return nil
}

func parseCognit(out string, s *Snapshot) error {
	for _, l := range strings.Split(out, "\n") {
		if l == "" {
			continue
		}
		m := funcLine.FindStringSubmatch(l)
		if m == nil {
			return fmt.Errorf("unexpected line %q", l)
		}
		score, _ := strconv.Atoi(m[1])
		s.Hot = append(s.Hot, Hot{Score: score, Pkg: m[2], Func: m[3], At: m[4] + ":" + m[5]})
	}
	sort.Slice(s.Hot, func(i, j int) bool {
		a, b := s.Hot[i], s.Hot[j]
		return a.Score > b.Score || a.Score == b.Score && a.At < b.At
	})
	return nil
}
