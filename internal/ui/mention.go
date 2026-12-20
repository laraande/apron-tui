package ui

import (
	"strings"
	"unicode"

	"github.com/laraande/apron-tui/internal/client"
)

// Mentions in the input (slice M3.3a1, docs/briefs/M3.3a1.md,
// docs/DESIGN.md §8.8, decision 8). One scan of the text as it is sent
// gives both the list that goes in body.mentions and the runs the input
// draws in the mention style, so what is highlighted is what is sent.

// runSpan is a run of runes of a text: from the @ to the end of its ID.
type runSpan struct{ from, to int }

// isIDRune is a rune of an ID (§A.3, §3.5.5). N148: an ID with any other
// rune is never a token.
func isIDRune(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '.' || r == '+' || r == '@' || r == ':' || r == '-'
}

// isIDEdge is a rune an ID starts and ends with: a letter, a digit or _
// (§A.3).
func isIDEdge(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_'
}

// urlEnd is where a URL that starts at i ends, or -1 when none starts
// there: http:// or https:// with its ASCII case ignored, up to the next
// whitespace or '>' (B5).
func urlEnd(rs []rune, i int) int {
	n := 0
	for _, p := range []string{"https://", "http://"} {
		if hasPrefixFold(rs[i:], p) {
			n = len(p)
			break
		}
	}
	if n == 0 {
		return -1
	}
	j := i + n
	for j < len(rs) && !unicode.IsSpace(rs[j]) && rs[j] != '>' {
		j++
	}
	return j
}

func hasPrefixFold(rs []rune, p string) bool {
	if len(rs) < len(p) {
		return false
	}
	for k := range len(p) {
		r := rs[k]
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		if r != rune(p[k]) {
			return false
		}
	}
	return true
}

// urlRanges are the URLs of rs: each starts where http:// or https:// does,
// after any character, and a later one inside an earlier is not another
// (B5). It is linear in rs.
func urlRanges(rs []rune) [][2]int {
	var out [][2]int
	for i := 0; i < len(rs); {
		if e := urlEnd(rs, i); e > i {
			out = append(out, [2]int{i, e})
			i = e
			continue
		}
		i++
	}
	return out
}

// scanTokens finds the @<id> tokens of text by the rule of §A.3
// (§3.5.5; B3, B4, B5): an @ not preceded by an ASCII letter or digit,
// not followed by &, not inside a URL; its ID is the longest run of
// [A-Za-z0-9_.+@:-] after it that ends where a URL starts, shortened from
// its end until it ends with a letter, a digit or _, and none when it does
// not start with one. visit gets each token's ID and its runSpan in runes
// (the @ included). It is linear in the text. N166: a code span or block is
// not skipped. It adds to *steps (when not nil) one for each rune it moves
// over, for the tests that bound its work.
func scanTokens(rs []rune, visit func(id string, at runSpan), steps *int) {
	step := func() {
		if steps != nil {
			*steps++
		}
	}
	urls := urlRanges(rs)
	k := 0
	// The run of ID runes after an @ ends where the next URL starts (limit)
	// and is shortened to its last edge rune: both are the same for every
	// @ inside the run, so they are found once (runEnd, trimmed) and the
	// run is not walked again for each of them.
	runEnd, trimmed := -1, 0
	for i := 0; i < len(rs); {
		step()
		for k < len(urls) && urls[k][1] <= i {
			k++
		}
		limit := len(rs)
		if k < len(urls) {
			if urls[k][0] == i {
				i = urls[k][1]
				continue
			}
			limit = urls[k][0]
		}
		// N147: an @ after a non-ASCII letter is a mention (only an ASCII
		// letter or digit before it is not). N21: an @ followed by & starts
		// no token (a role is sent as text, never a mention).
		if rs[i] != '@' || i > 0 && asciiAlnum(rs[i-1]) || i+1 < len(rs) && rs[i+1] == '&' {
			i++
			continue
		}
		if i >= runEnd {
			j := i + 1
			for j < limit && isIDRune(rs[j]) {
				j++
				step()
			}
			runEnd, trimmed = j, j
			for trimmed > i+1 && !isIDEdge(rs[trimmed-1]) {
				trimmed--
				step()
			}
		}
		// N148: an inner @ is part of the run (`alice+@bob` is one run, and
		// its inner @bob is no token), and an ID with a rune outside A.3's
		// set is never a token. An @ that starts no token (no edge follows
		// it, or none ends the run) is passed over one rune at a time, so a
		// later @ in the run may start one (`@.@bob`, `@-@bob`, `x_@bob`).
		if trimmed <= i+1 || !isIDEdge(rs[i+1]) {
			i++
			continue
		}
		visit(string(rs[i+1:trimmed]), runSpan{i, trimmed})
		i = trimmed
	}
}

// mentionsOf scans rs and keeps the tokens whose ID is a member (every
// token when member is nil: a command carries them all, B6, N167): ids is
// each ID once, in the order of its first token (B3), and spans every kept
// token.
func mentionsOf(rs []rune, member func(id string) bool) (ids []string, spans []runSpan) {
	return scanMentions(rs, member, true, nil)
}

// spansOf is mentionsOf for the draw path, which wants the spans alone.
func spansOf(rs []rune, member func(id string) bool) []runSpan {
	_, spans := scanMentions(rs, member, false, nil)
	return spans
}

// scanMentions is mentionsOf, without ids when wantIDs is false, adding the
// work to *steps (when not nil): the runes of the scan and one for each
// token kept.
func scanMentions(rs []rune, member func(id string) bool, wantIDs bool, steps *int) (ids []string, spans []runSpan) {
	var seen map[string]struct{}
	if wantIDs {
		seen = map[string]struct{}{}
	}
	scanTokens(rs, func(id string, at runSpan) {
		if member != nil && !member(id) {
			return
		}
		spans = append(spans, at)
		if steps != nil {
			*steps++
		}
		if !wantIDs {
			return
		}
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			ids = append(ids, id)
		}
	}, steps)
	return ids, spans
}

// memberOf is the test of a room's members of server i (B1, B2): the
// people index as last published; none for a room-less pane.
func (m *Shell) memberOf(i int, room string) func(string) bool {
	if room == "" || i < 0 || i >= len(m.servers) {
		return func(string) bool { return false }
	}
	idx := m.peopleOf(i)
	return func(uid string) bool { return idx.IsMember(room, uid) }
}

// sentMentions is body.mentions of text, the text as it is sent, in room
// of server i (B6): the members' tokens of a message; every token of a line
// sent as a command (N167); none for a line with no room.
func (m *Shell) sentMentions(i int, room, text string, command bool) []string {
	if room == "" {
		return nil
	}
	member := m.memberOf(i, room)
	if command {
		member = nil
	}
	ids, _ := mentionsOf([]rune(text), member)
	return ids
}

// mentionCache is the input's mention spans as last scanned (B8): the
// draft, the room in view and the people index published are what it was
// scanned for. A draw scans nothing; scans counts the scans for the tests.
type mentionCache struct {
	key   mentionKey
	set   bool
	spans []runSpan // a message's tokens: the members', in runes of the draft
	all   []runSpan // a command's tokens: every one (N167)
	// name and f2 are the draft's first two words, so that a draw can ask
	// again whether the line is a local command without scanning it.
	name  string
	f2    []string
	scans int
}

type mentionKey struct {
	draft *rune
	runes int
	ref   roomRef
	idx   *client.PeopleIndex
}

// mentionSpans are the runs of the draft d the input draws as mentions
// (B7): the tokens B3 to B6 would send. d is the draft as shown (a paste
// that waits included); it is scanned again only when it, the room in view
// or the published index changed.
func (m *Shell) mentionSpans(d []rune) []runSpan {
	c := &m.mentions
	if len(d) == 0 || m.welcome {
		return nil
	}
	ref := m.cur
	if m.roomOf(ref) == nil {
		return nil // no room in the pane: nothing is sent (B6)
	}
	var idx *client.PeopleIndex
	if ref.srv >= 0 && ref.srv < len(m.servers) {
		idx = m.peopleOf(ref.srv)
	}
	k := mentionKey{first(d), len(d), ref, idx}
	if !c.set || c.key != k {
		c.scans++
		*c = mentionCache{key: k, set: true, scans: c.scans}
		text, off := d, 0
		if len(d) > 1 && d[0] == '/' && d[1] == '/' {
			text, off = d[1:], 1 // "//x" sends "/x" (B6)
		}
		if off == 0 {
			c.name, c.f2 = commandWords(text)
		}
		c.spans = spansOf(text, m.memberOf(ref.srv, ref.id))
		if c.name != "" {
			c.all = spansOf(text, nil)
		}
		if off > 0 {
			for i := range c.spans {
				c.spans[i].from += off
				c.spans[i].to += off
			}
		}
	}
	if c.name != "" {
		if !m.lineSendsTokens(c.name, c.f2) {
			return nil // a line a local row runs in the client sends none (B6)
		}
		return c.all // a line sent as a command carries every token (N167)
	}
	return c.spans
}

// commandWords are the first word of a draft d that starts with one `/`
// (not `//`) and its first two words; "" and nil for any other draft.
func commandWords(d []rune) (name string, f2 []string) {
	if len(d) == 0 || d[0] != '/' || len(d) > 1 && d[1] == '/' {
		return "", nil
	}
	f := strings.Fields(string(d[:min(len(d), 4096)]))
	if len(f) == 0 {
		return "", nil
	}
	return f[0], f[:min(len(f), 2)]
}

// lineSendsTokens reports whether a line whose command words are name and
// f2 (commandWords; "" for a message) carries its mention tokens (B6): a
// message, or a line sent to the server as a command; not a line a local
// row runs in the client. mentionSpans and the `@` popup's personLine
// (slice M3.3a2, B2) both ask it.
func (m *Shell) lineSendsTokens(name string, f2 []string) bool {
	return name == "" || !keptBack(name) && m.localRow(name, f2) == nil
}
