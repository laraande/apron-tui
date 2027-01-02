package ui

import (
	"slices"
	"strings"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/render"
)

// Mentions in the input (slice M3.3a1, docs/briefs/M3.3a1.md,
// docs/DESIGN.md §8.8, decision 8). One scan of the text as it is sent
// gives both the list that goes in body.mentions and the runs the input
// draws in the mention style, so what is highlighted is what is sent.

// runSpan is a run of runes of a text: from the @ to the end of its ID.
type runSpan struct{ from, to int }

// The token scan is the render package's (render.ScanTokens): the input
// and the message text read a token by one function.

func isIDRune(r rune) bool { return render.IsIDRune(r) }

func isIDEdge(r rune) bool { return render.IsIDEdge(r) }

// urlRanges are the URLs of rs (render.URLRanges).
func urlRanges(rs []rune) [][2]int { return render.URLRanges(rs) }

// scanTokens finds the @<id> tokens of text by the rule of §A.3 (render.
// ScanTokens); visit gets each token's ID and its runSpan in runes (the @
// included). It adds to *steps (when not nil) one for each rune it moves
// over, for the tests that bound its work.
func scanTokens(rs []rune, visit func(id string, at runSpan), steps *int) {
	render.ScanTokens(rs, func(id string, from, to int) { visit(id, runSpan{from, to}) }, steps)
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
	return scanOutside(rs, nil, member, wantIDs, steps)
}

// scanOutside is scanMentions without the tokens whose @ lies in a range of
// hidden (rune ranges, in order and apart); it adds one to *steps for each
// range it passes.
func scanOutside(rs []rune, hidden [][2]int, member func(id string) bool, wantIDs bool, steps *int) (ids []string, spans []runSpan) {
	var seen map[string]struct{}
	if wantIDs {
		seen = map[string]struct{}{}
	}
	h := 0 // the tokens come in order, so the range only moves on
	scanTokens(rs, func(id string, at runSpan) {
		for h < len(hidden) && hidden[h][1] <= at.from {
			h++
			if steps != nil {
				*steps++
			}
		}
		if h < len(hidden) && hidden[h][0] <= at.from {
			return
		}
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

// mentioned is the test of whom the input's text mentions, for the list sent
// and the highlight alike: the room's members (memberOf), and those you
// picked into the text, whatever the index holds (§3.5.5: the composer adds
// whom the user picks; M4.4a2, B23).
func (m *Shell) mentioned(i int, room string) func(string) bool {
	member, picks := m.memberOf(i, room), m.picks
	return func(id string) bool { return slices.Contains(picks, id) || member(id) }
}

// hiddenFrom are the ranges of rs, a message's text, that the pane draws as
// one ␛ each, and from which no one is mentioned (N202). The line ends at
// rs's end are not sent (postDraft, postEdit), so they do not count towards
// what is parsed as markdown.
func hiddenFrom(rs []rune, markdown bool) [][2]int {
	return render.EscapeRuneRanges(strings.TrimRight(string(rs), "\n"), markdown)
}

// draftMarkdown reports whether the draft's message is markdown, which
// decides what an escape hides in it (N202), for the mentions sent and the
// highlight alike: a post always is (postDraft), an edit keeps its
// message's format.
func (m *Shell) draftMarkdown() bool { return !m.editing() || m.editMarkdown() }

// sentMentions is body.mentions of a message's text, the input's or a part of
// it, as it is sent, in room of server i (B6): the tokens of those it
// mentions (mentioned) outside every escape sequence that
// the pane draws as one ␛ (N202; markdown is whether the body's format is
// markdown); none for a line with no room. A token in other text the pane
// leaves out, such as a link's title, counts.
func (m *Shell) sentMentions(i int, room, text string, markdown bool) []string {
	if room == "" {
		return nil
	}
	rs := []rune(text)
	ids, _ := scanOutside(rs, hiddenFrom(rs, markdown), m.mentioned(i, room), true, nil)
	return ids
}

// commandMentions is the mentions of a line sent as a command in room, as
// it is sent: every token, a member's or not, in an escape or not (N167);
// none for a line with no room.
func commandMentions(room, text string) []string {
	if room == "" {
		return nil
	}
	ids, _ := mentionsOf([]rune(text), nil)
	return ids
}

// mentionCache is the input's mention spans as last scanned (B8): the
// draft, those picked into it, the room in view, the people index published,
// and whether it is an edit and markdown are what it was scanned for. A draw scans nothing; scans
// counts the scans for the tests.
type mentionCache struct {
	key   mentionKey
	set   bool
	spans []runSpan // a message's tokens: the shown ones that mention (N202), in runes of the draft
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
	picks int // how many: to one text they are only added (M4.4a2, B23)
	ref   roomRef
	idx   *client.PeopleIndex
	edit  bool // an edit's text is a message's, whatever it starts with (M3.5a2, B9)
	md    bool // the body's format is markdown (N202)
}

// mentionSpans are the runs of the draft d the input draws as mentions
// (B7): the tokens B3 to B6 would send. d is the draft as shown (a paste
// that waits included); it is scanned again only when it, those picked into
// it, the room in view, the published index, or whether it is an edit or markdown changed.
func (m *Shell) mentionSpans(d []rune) []runSpan {
	c := &m.mentions
	if len(d) == 0 || m.welcome || m.titling() { // M3.7a2, B6: a title has no mentions
		return nil
	}
	ref := m.cur
	if m.viewRoom(ref) == nil {
		return nil // no room in the pane: nothing is sent (B6)
	}
	var idx *client.PeopleIndex
	if ref.srv >= 0 && ref.srv < len(m.servers) {
		idx = m.peopleOf(ref.srv)
	}
	edit := m.editing()
	md := m.draftMarkdown()
	k := mentionKey{first(d), len(d), len(m.picks), ref, idx, edit, md}
	if !c.set || c.key != k {
		c.scans++
		*c = mentionCache{key: k, set: true, scans: c.scans}
		text, off := d, 0
		if len(d) > 1 && d[0] == '/' && d[1] == '/' && !edit {
			text, off = d[1:], 1 // "//x" sends "/x" (B6)
		}
		if off == 0 && !edit {
			c.name, c.f2 = commandWords(text)
		}
		if c.name == "/upload" {
			// M4.2a4, B3: the caption is a message's text, the path none.
			c.name = ""
			if at := captionAt(text); at < len(text) {
				caption := text[at:]
				_, c.spans = scanOutside(caption, hiddenFrom(caption, true), m.mentioned(ref.srv, ref.id), false, nil)
				for i := range c.spans {
					c.spans[i].from += at
					c.spans[i].to += at
				}
			}
		} else if c.name != "" {
			c.all = spansOf(text, nil) // N167: a command hides none
		} else {
			_, c.spans = scanOutside(text, hiddenFrom(text, md), m.mentioned(ref.srv, ref.id), false, nil)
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
// (not `//`) and its first two words; "" and nil for any other draft. For a
// line that looks like a path the first word is all of it (pathWordOf).
func commandWords(d []rune) (name string, f2 []string) {
	if len(d) == 0 || d[0] != '/' || len(d) > 1 && d[1] == '/' {
		return "", nil
	}
	text := string(d[:min(len(d), 4096)])
	f := strings.Fields(text)
	name = f[0]
	if looksLikePath(text) {
		name = pathWordOf(text)
	}
	return name, f[:min(len(f), 2)]
}

// lineSendsTokens reports whether a line whose command words are name and
// f2 (commandWords; "" for a message) carries its mention tokens (B6): a
// message, the caption of /upload (slice M4.2a4, B3), or a line sent to
// the server as a command; no other line a local row runs in the client, nor
// one that looks like a path, which is not sent (M4.2b1, B23). mentionSpans
// and the `@` popup's personLine (slice M3.3a2, B2) both ask it.
func (m *Shell) lineSendsTokens(name string, f2 []string) bool {
	return name == "" || name == "/upload" || !looksLikePath(name) && m.localRow(name, f2) == nil
}
