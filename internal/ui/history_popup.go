package ui

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// The input history's popup (docs/DESIGN.md §8.3, UX-12; slice M2.3e,
// the brief's decisions B6–B9): Ctrl+R in the input opens it, a mode on
// the stack (HISTORY), over the current room's history, as a shell's
// reverse search. It is the switcher's box (switcher.go) with rows of
// its own: the query first, then the texts that hold it, newest first.
// Enter puts the chosen text in the input, replacing the draft, and
// never sends; Esc closes and leaves the draft as it was.

const histLabel = "history " // the query line's title (B6)

// histMatch is one text of the list: the line that holds the match, its
// number among the text's lines, how many lines the text has, and the
// runes of the line the query matched, widened to whole grapheme
// clusters.
type histMatch struct {
	text     string
	line     string
	at, of   int
	from, to int
}

// findFold finds q in s as a substring, case ignored rune by rune; it
// returns the runes of s it spans, or -1.
func findFold(s, q []rune) int {
	for i := 0; i+len(q) <= len(s); i++ {
		j := 0
		for j < len(q) && unicode.ToLower(s[i+j]) == q[j] {
			j++
		}
		if j == len(q) {
			return i
		}
	}
	return -1
}

// wholeClusters widens the runes from–to of s to the grapheme clusters
// that hold them, so the mark never splits one (a ZWJ sequence, a letter
// and its combining mark).
func wholeClusters(s string, from, to int) (int, int) {
	start, end, at := from, to, 0
	sanitize.Clusters(s, func(c string, _ int) bool {
		n := utf8.RuneCountInString(c)
		if at <= from && from < at+n {
			start = at
		}
		if at < to && to < at+n {
			end = at + n
		}
		at += n
		return at < to
	})
	return start, end
}

// histCache is the popup's list as last worked out: for the room's key
// (ok false while the user_id is not known), the query and the history's
// change count; total is the room's number of texts.
type histCache struct {
	valid bool
	key   histKey
	ok    bool
	query string
	gen   uint64
	total int
	ms    []histMatch
}

// histMatches is the current room's history for the query, newest first
// (B7): with no query every text, on its first line. It is worked out
// once for a room, query and state of the history, not at each frame or
// key (a frame asks for it more than once).
func (m *Shell) histMatches() []histMatch { return m.histView().ms }

// histView is histMatches and the room's number of texts, from the cache
// while the room, the query and the history are as they were.
func (m *Shell) histView() *histCache {
	k, ok := m.histKeyOf(m.cur)
	c := &m.histCache
	if c.valid && c.key == k && c.ok == ok && c.query == string(m.histQuery) && c.gen == m.history.gen {
		return c
	}
	all := m.historyHere()
	*c = histCache{valid: true, key: k, ok: ok, query: string(m.histQuery), gen: m.history.gen,
		total: len(all), ms: matchHistory(all, m.histQuery)}
	m.histComputes++
	return c
}

// matchHistory is the texts of all, newest first, that hold query.
func matchHistory(all []string, query []rune) []histMatch {
	q := append([]rune(nil), query...)
	for i, r := range q {
		q[i] = unicode.ToLower(r)
	}
	var out []histMatch
	for _, text := range all {
		lines := strings.Split(text, "\n")
		for n, l := range lines {
			rs := []rune(l)
			at := findFold(rs, q)
			if at < 0 {
				continue
			}
			from, to := wholeClusters(l, at, at+len(q))
			out = append(out, histMatch{text: text, line: l, at: n, of: len(lines), from: from, to: to})
			break
		}
	}
	return out
}

// openHistory pushes the popup with an empty query (B6).
func (m *Shell) openHistory() {
	m.push(modeHistory)
	m.histQuery, m.histSel = nil, 0
}

// historyKey handles a key while the popup is open (B8). Ctrl+C,
// Ctrl+L and Ctrl+T work as anywhere: Ctrl+C
// quits, asking when the outbox is not empty. Ctrl+O closes the popup,
// the draft as it was, and opens the switcher in its place, as helpKey.
func (m *Shell) historyKey(msg tea.KeyPressMsg, k string) tea.Cmd {
	switch k {
	case "esc":
		m.pop() // Esc rule 1: the draft stays as it was
		return nil
	case "enter":
		if ms := m.histMatches(); len(ms) > 0 {
			m.pop()
			m.useHistory(ms[min(m.histSel, len(ms)-1)].text)
		}
		return nil
	case "down", "ctrl+n", "ctrl+r":
		// Ctrl+R: the next older match, as a shell's.
		m.histSel = min(m.histSel+1, max(len(m.histMatches())-1, 0))
		return nil
	case "up", "ctrl+p":
		m.histSel = max(m.histSel-1, 0)
		return nil
	case "backspace", "ctrl+h":
		if n := len(m.histQuery); n > 0 {
			m.histQuery = m.histQuery[:n-1]
		}
		m.histSel = 0
		return nil
	}
	switch a := lookupAnywhere(k); a {
	case actQuit, actRedraw, actReconnect:
		cmd, _ := m.do(a, k, msg)
		return cmd
	case actSwitcher:
		// As helpKey: the popup closes, the draft as it was, and the
		// switcher takes its place. Through do, so that it ends the
		// /add-server follow as Ctrl+O from the input does (B8).
		m.pop()
		cmd, _ := m.do(a, k, msg)
		return cmd
	}
	if msg.Text != "" && msg.Mod&^(tea.ModShift|tea.ModCapsLock|tea.ModNumLock) == 0 {
		m.addHistQuery(msg.Text)
	}
	return nil
}

// addHistQuery adds typed or pasted text to the query, as the
// switcher's addQuery: its first line, up to maxQuery runes.
func (m *Shell) addHistQuery(s string) {
	s, _, _ = strings.Cut(strings.ReplaceAll(s, "\r", "\n"), "\n")
	m.histQuery = append(m.histQuery, []rune(cleanTyped(s))...)
	m.histQuery = m.histQuery[:min(len(m.histQuery), maxQuery)]
	m.histSel = 0
}

// useHistory puts text in the input in place of the draft, the cursor at
// its end (B8). It is a step, so Ctrl+Z brings the draft back (M4.1d1,
// B3).
func (m *Shell) useHistory(text string) {
	if m.titling() {
		text = recalledTitle(text) // M3.7a2, B5
	}
	recalled := []rune(text)
	recalled = recalled[:min(len(recalled), maxDraft)]
	if !slices.Equal(m.draft, recalled) {
		m.change(undoOwn, 0, len(m.draft), recalled)
		m.picks = nil // M4.4a2, B23: the draft's, back with it at Ctrl+Z
	}
	m.setPos(len(m.draft)) // also where the text was the draft's
	m.inTop = 0
	m.compUntyped()
}

// histGeom is where the popup goes: the switcher's box, sized by the
// room's history, with a row more for the draft's line (B6, B8).
func (m *Shell) histGeom(w, h int) switchGeom {
	extra := 0
	if len(m.draft) > 0 {
		extra = 1
	}
	return popupGeom(w, h, m.histView().total, extra)
}

// historyRows draws the popup's content: the query, a rule (unless
// g.noRule), the list
// rows, scrolled so that the ▶ is in view, and with a draft, the line
// that says Enter replaces it.
func (m *Shell) historyRows(g switchGeom) []line {
	gl := m.glyphs()
	w := g.inner
	q := sanitize.Tail(string(m.histQuery), w-len(histLabel)-1)
	out := []line{line{glyph(histLabel, stBold), sp(q, stPlain)}.fit(w)}
	if !g.noRule {
		out = append(out, line{glyph(strings.Repeat(gl.hrule, w), stFaint)})
	}
	ms := m.histMatches()
	m.histSel = min(m.histSel, max(len(ms)-1, 0))
	first := max(0, m.histSel-g.list+1)
	for i := range g.list {
		var l line
		switch j := first + i; {
		case j < len(ms):
			l = m.historyRow(ms[j], w, j == m.histSel)
		case i == 0 && m.historyLimit() == 0:
			// B14: input_history_mib = 0 keeps nothing.
			l = line{glyph("  input history is off (input_history_mib = 0)", stFaint)}
		case i == 0 && m.histView().total == 0:
			l = line{glyph("  nothing sent yet", stFaint)}
		case i == 0:
			l = line{glyph("  no match", stFaint)}
		}
		out = append(out, l.fit(w))
	}
	if len(m.draft) > 0 {
		out = append(out, line{glyph("Enter replaces your draft", stFaint)}.fit(w))
	}
	return out
}

// historyRow draws one text of the list (B7): the ▶ on the chosen one,
// the line that holds the match after "… " when it is not the first,
// the matched part as the switcher marks a match, and "↵ +N lines" at
// the end when the text has more lines ("↵ +1 line" for one); a row too long is cut as the
// switcher cuts one.
func (m *Shell) historyRow(hm histMatch, w int, chosen bool) line {
	gl := m.glyphs()
	plain, hit := stPlain, stMatch
	if chosen {
		plain, hit = stChosen, stChosenMatch
	}
	mark := "  "
	if chosen {
		mark = gl.sel
	}
	row := line{glyph(mark, plain)}
	if hm.at > 0 {
		row = append(row, glyph(gl.ell+" ", plain))
	}
	rs := []rune(hm.line)
	for _, part := range []struct {
		s  string
		st style
	}{{string(rs[:hm.from]), plain}, {string(rs[hm.from:hm.to]), hit}, {string(rs[hm.to:]), plain}} {
		if part.s != "" {
			row = append(row, sp(sanitize.Line(part.s), part.st))
		}
	}
	var tag line
	if hm.of > 1 {
		more := fmt.Sprintf("+%d lines", hm.of-1)
		if hm.of == 2 {
			more = "+1 line"
		}
		if gl.ret != "" {
			more = gl.ret + " " + more
		}
		st := stFaint
		if chosen {
			st = stChosen
		}
		tag = line{glyph("  ", plain), glyph(more, st)}
	}
	row = row.fit(w - tag.width())
	if chosen {
		row[len(row)-1].st = restyle(row[len(row)-1].st)
	}
	return row.cat(tag)
}

// overlayHistory draws the popup over the shell's lines (all but the
// status bar), and returns the cursor's place: at the end of the query.
func (m *Shell) overlayHistory(out []line, w, h int) *tea.Cursor {
	g := m.histGeom(w, h)
	m.drawPopup(out, w, h, g, m.historyRows(g))
	q := sanitize.Tail(string(m.histQuery), g.inner-len(histLabel)-1)
	return tea.NewCursor(g.col+len(histLabel)+q.Width(), g.row0)
}
