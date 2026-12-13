package main

import (
	"testing"
	"time"
)

func TestOutcome(t *testing.T) {
	for _, c := range []struct {
		name, src string
		want      Outcome
	}{
		{"green", "## Outcome\n\nGreen, 9.2 min.\n", Green},
		{"green in bold", "## Outcome\n\n**Green.** Run 2.\n", Green},
		{"green lower case", "## Outcome\n\ngreen\n", Green},
		{"numbered heading", "# R\n\n## 1. Outcome\n\n**Green.**\n", Green},
		{"decision", "## Outcome\n\nStopped at Fix: needs a decision on S2.\n", Decision},
		{"decision across lines", "## Outcome\n\nStopped at Fix: needs a\ndecision on S2.\n", Decision},
		{"needs_decision", "## Outcome\n\nStopped at Build, builder 1 `needs_decision`: x.\n", Decision},
		{"needs the user", "## Outcome\n\nStopped: it needs the user's OK.\n", Decision},
		{"decision in bold", "## Outcome\n\n**Stopped at Fix: Needs a Decision** (C1).\n", Decision},
		{"chain", "## Outcome\n\nStopped at Review: the result never came back.\n", Chain},
		{"only the first paragraph", "## Outcome\n\nStopped at Fold.\n\nIt needs a decision later.\n", Chain},
		{"a heading ends it", "## Outcome\n## Timeline\n\nGreen.\n", Chain},
		{"green later in the text", "## Outcome\n\nStopped; never green.\n", Chain},
		{"no section", "# R\n\nGreen.\n", Chain},
		{"another section's green", "## Summary\n\nGreen.\n\n## Outcome\n\nStopped at Fix.\n", Chain},
		{"CRLF", "## Outcome\r\n\r\nGreen.\r\n", Green},
	} {
		if got := outcome(c.src); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

func TestReadRetros(t *testing.T) {
	rs, err := readRetros("testdata/runs")
	if err != nil {
		t.Fatal(err)
	}
	type r struct {
		day string
		o   Outcome
	}
	var got []r
	for _, x := range rs {
		got = append(got, r{x.Day.Format(time.DateOnly), x.Outcome})
	}
	// Sorted by name; the -2 retro is left out, and -014 (a run id, not
	// a second retro) is not.
	want := []r{{"2026-12-09", Green}, {"2026-12-10", Green}, {"2026-12-10", Decision}, {"2026-12-11", Chain}, {"2026-12-12", Chain}}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: got %v, want %v", i, got[i], want[i])
		}
	}
	if _, err := readRetros("testdata/none"); err == nil {
		t.Error("missing directory: no error")
	}
}
