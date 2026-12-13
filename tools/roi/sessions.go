package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// eachLine calls f with each line of r, without its length bounded: a
// transcript line can be many megabytes. The slice is reused after f
// returns. f returns false to stop.
func eachLine(r io.Reader, f func([]byte) bool) error {
	br := bufio.NewReaderSize(r, 1<<20)
	var long []byte
	for {
		chunk, err := br.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			long = append(long, chunk...)
			continue
		}
		line := chunk
		if len(long) > 0 {
			long = append(long, chunk...)
			line = long
		}
		if len(line) > 0 && !f(line) {
			return nil
		}
		long = long[:0]
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// usage is an assistant message's token counts.
type usage struct {
	Input         float64 `json:"input_tokens"`
	CacheCreation float64 `json:"cache_creation_input_tokens"`
	CacheRead     float64 `json:"cache_read_input_tokens"`
	Output        float64 `json:"output_tokens"`
}

// units gives the cost units of u: the tokens weighted by their price
// relative to an input token.
func (u usage) units() float64 {
	return u.Input + 1.25*u.CacheCreation + 0.1*u.CacheRead + 5*u.Output
}

// entry is the part of a transcript line that is read.
type entry struct {
	Type        string `json:"type"`
	Timestamp   string `json:"timestamp"`
	IsMeta      bool   `json:"isMeta"`
	IsSidechain bool   `json:"isSidechain"`
	Message     struct {
		ID      string          `json:"id"`
		Content json.RawMessage `json:"content"`
		Usage   *usage          `json:"usage"`
	} `json:"message"`
}

var (
	quotedAssistant = []byte(`"assistant"`)
	quotedUser      = []byte(`"user"`)
	quotedTimestamp = []byte(`"timestamp"`)
)

// coster sums the cost units of a transcript's assistant messages, each
// message once: a message's content blocks are written as lines of their
// own, each with the message's usage.
type coster struct {
	seen  map[string]bool
	units float64
}

func (c *coster) add(e *entry) {
	if e.Type != "assistant" || e.Message.Usage == nil {
		return
	}
	if id := e.Message.ID; id != "" {
		if c.seen[id] {
			return
		}
		c.seen[id] = true
	}
	c.units += e.Message.Usage.units()
}

// Session is what one transcript adds to its day.
type Session struct {
	Start   time.Time
	Units   float64 // the main transcript's and its subagents'
	Prompts int
}

// skipPrefixes and skipContains mark a user line that is not a prompt the
// user typed: a /clear, a local command's output (a ! command's too: its
// <bash-input> line counts as one prompt), a notice the harness sends,
// an interruption.
var (
	skipPrefixes = []string{"<command-name>/clear", "<local-command", "<bash-stdout", "<bash-stderr", "<task-notification", "<system-reminder", "Caveat:"}
	skipContains = []string{"interrupted by user", "hasn't heard from you"}
)

// prompt gives the text of a user line that is a prompt, and whether it is
// one: not meta, not a subagent's, and not a tool result.
func prompt(e *entry) (string, bool) {
	if e.Type != "user" || e.IsMeta || e.IsSidechain || len(e.Message.Content) == 0 {
		return "", false
	}
	var text string
	if err := json.Unmarshal(e.Message.Content, &text); err != nil {
		var items []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if err := json.Unmarshal(e.Message.Content, &items); err != nil {
			return "", false
		}
		var parts []string
		for _, it := range items {
			if it.Type == "tool_result" {
				return "", false
			}
			if it.Type == "text" {
				parts = append(parts, it.Text)
			}
		}
		text = strings.Join(parts, " ")
	}
	if text == "" {
		return "", false
	}
	for _, p := range skipPrefixes {
		if strings.HasPrefix(text, p) {
			return "", false
		}
	}
	for _, s := range skipContains {
		if strings.Contains(text, s) {
			return "", false
		}
	}
	return text, true
}

// readSession reads transcript file: its first timestamp, its prompts,
// its cost with its subagents' (<id>/subagents/**/*.jsonl beside it), and
// the branch names it mentions. keep says whether a session starting then
// is wanted; one that is not is read no further and comes back nil.
func readSession(file string, branches *matcher, keep func(time.Time) bool) (*Session, []int, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	s := &Session{}
	c := &coster{seen: map[string]bool{}}
	counts := make([]int, len(branches.names))
	started, dropped := false, false
	err = eachLine(f, func(line []byte) bool {
		var e entry
		decoded := false
		if !started {
			if !bytes.Contains(line, quotedTimestamp) {
				branches.count(line, counts)
				return true
			}
			if json.Unmarshal(line, &e) != nil || e.Timestamp == "" {
				branches.count(line, counts)
				return true
			}
			decoded = true
			t, err := time.Parse(time.RFC3339Nano, e.Timestamp)
			if err != nil {
				branches.count(line, counts)
				return true
			}
			if !keep(t) {
				dropped = true
				return false
			}
			s.Start, started = t, true
		}
		branches.count(line, counts)
		if !bytes.Contains(line, quotedAssistant) && !bytes.Contains(line, quotedUser) {
			return true
		}
		if !decoded && json.Unmarshal(line, &e) != nil {
			return true
		}
		c.add(&e)
		if _, ok := prompt(&e); ok {
			s.Prompts++
		}
		return true
	})
	if err != nil {
		return nil, nil, err
	}
	if dropped || !started {
		return nil, nil, nil
	}
	s.Units = c.units
	sub := filepath.Join(strings.TrimSuffix(file, ".jsonl"), "subagents")
	err = filepath.WalkDir(sub, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == sub && os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if !d.Type().IsRegular() || !strings.HasSuffix(p, ".jsonl") {
			return nil
		}
		u, err := transcriptUnits(p)
		s.Units += u
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	return s, counts, nil
}

// transcriptUnits gives the cost units of a subagent's transcript.
func transcriptUnits(file string) (float64, error) {
	f, err := os.Open(file)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	c := &coster{seen: map[string]bool{}}
	err = eachLine(f, func(line []byte) bool {
		if !bytes.Contains(line, quotedAssistant) {
			return true
		}
		var e entry
		if json.Unmarshal(line, &e) == nil {
			c.add(&e)
		}
		return true
	})
	return c.units, err
}

// matcher counts the places each of a set of names occurs in text. The
// names are found by their first three bytes, through a table of their
// first two, so a line is read about once whatever the number of names.
type matcher struct {
	names  []string
	pair   [1 << 16]bool
	triple map[string][]int
	short  []int // names under three bytes, counted one by one
}

func newMatcher(names []string) *matcher {
	m := &matcher{names: names, triple: map[string][]int{}}
	for i, n := range names {
		if len(n) < 3 {
			m.short = append(m.short, i)
			continue
		}
		m.pair[int(n[0])<<8|int(n[1])] = true
		m.triple[n[:3]] = append(m.triple[n[:3]], i)
	}
	return m
}

// count adds the occurrences of each name in line to counts (by index).
func (m *matcher) count(line []byte, counts []int) {
	for _, i := range m.short {
		counts[i] += bytes.Count(line, []byte(m.names[i]))
	}
	if len(m.triple) == 0 {
		return
	}
	for i := 0; i+3 <= len(line); i++ {
		if !m.pair[int(line[i])<<8|int(line[i+1])] {
			continue
		}
		for _, n := range m.triple[string(line[i:i+3])] {
			if bytes.HasPrefix(line[i:], []byte(m.names[n])) {
				counts[n]++
			}
		}
	}
}

// sessionKind gives the kind whose pull requests' branches the session
// names most often: kinds[i] lists the kinds of the pull requests with
// branch i. A tie goes to product, then tooling; no branch at all, docs.
func sessionKind(counts []int, kinds [][]Kind) Kind {
	var sum [3]int
	for i, n := range counts {
		for _, k := range kinds[i] {
			sum[k] += n
		}
	}
	best := Docs
	for _, k := range []Kind{Docs, Tooling, Product} {
		if sum[k] > 0 && sum[k] >= sum[best] {
			best = k
		}
	}
	return best
}
