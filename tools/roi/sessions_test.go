package main

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// Lines longer than the reader's buffer come whole, and a last line
// without a newline is not lost.
func TestEachLine(t *testing.T) {
	long := strings.Repeat("x", 3<<20)
	src := "a\n" + long + "\n\nb"
	var got []string
	if err := eachLine(strings.NewReader(src), func(l []byte) bool {
		got = append(got, strings.TrimSuffix(string(l), "\n"))
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 || got[0] != "a" || got[1] != long || got[2] != "" || got[3] != "b" {
		t.Fatalf("%d lines", len(got))
	}
	n := 0
	if err := eachLine(strings.NewReader(src), func([]byte) bool { n++; return false }); err != nil || n != 1 {
		t.Errorf("stop: %d lines, %v", n, err)
	}
}

func decode(t *testing.T, line string) *entry {
	t.Helper()
	e := &entry{}
	if err := json.Unmarshal([]byte(line), e); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestPrompt(t *testing.T) {
	for _, c := range []struct {
		line string
		want bool
	}{
		{`{"type":"user","message":{"content":"hello"}}`, true},
		{`{"type":"user","message":{"content":[{"type":"text","text":"hi"},{"type":"image"}]}}`, true},
		{`{"type":"user","message":{"content":"<command-name>/pr-ready</command-name>"}}`, true},
		{`{"type":"user","message":{"content":[{"type":"tool_result","content":"x"},{"type":"text","text":"hi"}]}}`, false},
		{`{"type":"user","isMeta":true,"message":{"content":"hello"}}`, false},
		{`{"type":"user","isSidechain":true,"message":{"content":"hello"}}`, false},
		{`{"type":"assistant","message":{"content":"hello"}}`, false},
		{`{"type":"user","message":{"content":"<command-name>/clear</command-name>"}}`, false},
		{`{"type":"user","message":{"content":"<local-command-stdout>x"}}`, false},
		// A ! command: what the user typed counts, its output doesn't.
		{`{"type":"user","message":{"content":"<bash-input>make approve</bash-input>"}}`, true},
		{`{"type":"user","message":{"content":"<bash-stdout>ok</bash-stdout><bash-stderr></bash-stderr>"}}`, false},
		{`{"type":"user","message":{"content":"<bash-stderr>x</bash-stderr>"}}`, false},
		{`{"type":"user","message":{"content":"<task-notification>x"}}`, false},
		{`{"type":"user","message":{"content":"<system-reminder>x"}}`, false},
		{`{"type":"user","message":{"content":"Caveat: x"}}`, false},
		{`{"type":"user","message":{"content":"[Request interrupted by user]"}}`, false},
		{`{"type":"user","message":{"content":"Claude hasn't heard from you"}}`, false},
		{`{"type":"user","message":{"content":""}}`, false},
		{`{"type":"user","message":{"content":[]}}`, false},
		{`{"type":"user","message":{"content":42}}`, false},
		{`{"type":"user","message":{}}`, false},
	} {
		if _, got := prompt(decode(t, c.line)); got != c.want {
			t.Errorf("%s: %v, want %v", c.line, got, c.want)
		}
	}
}

// A message's blocks are lines of their own, each with the message's
// usage: it is counted once.
func TestCoster(t *testing.T) {
	c := &coster{seen: map[string]bool{}}
	for _, l := range []string{
		`{"type":"assistant","message":{"id":"m1","usage":{"input_tokens":10,"cache_creation_input_tokens":100,"cache_read_input_tokens":1000,"output_tokens":1}}}`,
		`{"type":"assistant","message":{"id":"m1","usage":{"input_tokens":10,"cache_creation_input_tokens":100,"cache_read_input_tokens":1000,"output_tokens":1}}}`,
		`{"type":"assistant","message":{"usage":{"input_tokens":2}}}`,
		`{"type":"assistant","message":{"usage":{"input_tokens":2}}}`,
		`{"type":"assistant","message":{"id":"m2"}}`,
		`{"type":"user","message":{"id":"m3","usage":{"input_tokens":1000}}}`,
	} {
		c.add(decode(t, l))
	}
	if want := 10 + 125 + 100 + 5 + 2 + 2.0; c.units != want {
		t.Errorf("units %v, want %v", c.units, want)
	}
}

func TestMatcher(t *testing.T) {
	m := newMatcher([]string{"m2/sidebar", "m2/sidebar-fix", "a-", "fix/x"})
	counts := make([]int, 4)
	m.count([]byte(`on m2/sidebar-fix and m2/sidebar, "a-b a-" fix/x`), counts)
	m.count([]byte(`m2/sidebar`), counts)
	if want := []int{3, 1, 2, 1}; !slices.Equal(counts, want) {
		t.Errorf("counts %v, want %v", counts, want)
	}
	newMatcher(nil).count([]byte("anything"), nil) // no names: nothing to do
}

func TestSessionKind(t *testing.T) {
	kinds := [][]Kind{{Product}, {Tooling}, {Docs}, {Product, Tooling}}
	for _, c := range []struct {
		counts []int
		want   Kind
	}{
		{[]int{0, 0, 0, 0}, Docs},
		{[]int{1, 0, 0, 0}, Product},
		{[]int{1, 2, 0, 0}, Tooling},
		{[]int{2, 2, 0, 0}, Product}, // a tie: product
		{[]int{0, 3, 3, 0}, Tooling}, // a tie: tooling before docs
		{[]int{0, 0, 1, 0}, Docs},
		{[]int{0, 1, 0, 1}, Tooling}, // a branch of two pull requests counts for both
		{[]int{0, 0, 3, 2}, Docs},
	} {
		if got := sessionKind(c.counts, kinds); got != c.want {
			t.Errorf("%v: %d, want %d", c.counts, got, c.want)
		}
	}
}

func TestReadSession(t *testing.T) {
	m := newMatcher([]string{"m2/sidebar", "fix/hooks-x"})
	all := func(time.Time) bool { return true }
	s, counts, err := readSession("testdata/projects/-home-me-apron-tui/s1.jsonl", m, all)
	if err != nil {
		t.Fatal(err)
	}
	// msg_1 (100 + 1.25×1000 + 0.1×10000 + 5×10) and msg_2 (1); the
	// subagents: msg_1 again, in its own file (5×100), and msg_9 (1000).
	if s.Units != 3901 || s.Prompts != 2 || !s.Start.Equal(time.Date(2026, 12, 10, 18, 0, 0, 0, time.UTC)) {
		t.Errorf("session %+v", s)
	}
	if !slices.Equal(counts, []int{2, 0}) {
		t.Errorf("counts %v", counts)
	}
	none := func(time.Time) bool { return false }
	if s, _, err := readSession("testdata/projects/-home-me-apron-tui/s1.jsonl", m, none); s != nil || err != nil {
		t.Errorf("not kept: %v %v", s, err)
	}
	if _, _, err := readSession("testdata/none.jsonl", m, all); err == nil {
		t.Error("missing file: no error")
	}
}

// A transcript without any timestamp is no session.
func TestReadSessionNoStart(t *testing.T) {
	dir := t.TempDir()
	f := dir + "/s.jsonl"
	if err := os.WriteFile(f, []byte(`{"type":"user","message":{"content":"hi"}}`+"\n"+`{"timestamp":"yesterday"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, _, err := readSession(f, newMatcher(nil), func(time.Time) bool { return true })
	if s != nil || err != nil {
		t.Errorf("%v %v", s, err)
	}
}
