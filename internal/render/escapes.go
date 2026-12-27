package render

// The escape pass of markdown (design §9.1): the sequences taken out of the
// source before the parse, and put back where text is drawn.

import (
	"maps"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/yuin/goldmark/util"
)

// held is the private-use runes that stand in for a lone \r (cr) and a NUL
// (nul) while goldmark parses markdown with Options.Placeholders; 0 for
// none.
type held struct{ cr, nul rune }

// hold readies markdown s for goldmark with o.Placeholders: \r\n becomes
// \n, and each lone \r and each NUL becomes a private-use rune that s
// holds neither as itself nor as a character reference, kept in the o it
// returns. goldmark would trim a lone \r as white space at a line's start
// or end, and unescape turns a NUL into U+FFFD; a stand-in passes as text,
// and o.restore swaps it back before sanitize.BlockShown shows it as its
// placeholder (B3). A rune is always free for each: the text s was made
// from is at most twice MaxMarkdownBytes (its \r\n kept, markEscapes), too
// short to hold all 6400 private-use runes, and markEscapes adds one.
func hold(s string, o Options) (string, Options) {
	lone := strings.Contains(strings.ReplaceAll(s, "\r\n", ""), "\r")
	if !lone && strings.IndexByte(s, 0) < 0 {
		return strings.ReplaceAll(s, "\r\n", "\n"), o
	}
	used := usedRunes(s)
	if o.esc != nil {
		// The escape sequences markEscapes took out are put back before
		// the stand-ins are (restore), so a stand-in is no character they
		// hold either.
		for _, q := range o.esc.seqs {
			maps.Copy(used, usedRunes(q))
		}
	}
	free := func() rune {
		for c := rune(0xE000); c <= 0xF8FF; c++ {
			if !used[c] {
				used[c] = true
				return c
			}
		}
		return 0
	}
	if lone {
		o.held.cr = free()
	}
	if strings.IndexByte(s, 0) >= 0 {
		o.held.nul = free()
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\r' && i+1 < len(s) && s[i+1] == '\n':
			b.WriteByte('\n')
			i++
		case c == '\r' && o.held.cr != 0:
			b.WriteRune(o.held.cr)
		case c == 0 && o.held.nul != 0:
			b.WriteRune(o.held.nul)
		default:
			b.WriteByte(c)
		}
	}
	return b.String(), o
}

// usedRunes is the runes s holds as themselves or as a character reference
// (unescape's references, which reference reads in at most 34 bytes).
func usedRunes(s string) map[rune]bool {
	used := map[rune]bool{}
	for i, c := range s {
		used[c] = true
		if c == '&' {
			if d, n := referenceAt(s, i); n > 0 {
				for _, u := range d {
					used[u] = true
				}
			}
		}
	}
	return used
}

// escMarks is the escape sequences that markEscapes took out of a markdown
// source: seqs[i] is the bytes of each one, with its control references
// read as their characters and every other byte as written (controlView),
// written in the source as the rune r, the decimal i, and r again (one
// number per distinct sequence as written in the source).
type escMarks struct {
	r    rune
	seqs []string
}

// closed is what is put back for the marker of sequence n where text is
// drawn: the sequence itself, or, for one that is open where it ends (a
// lone ESC, a control string with no terminator, a CSI or an nF escape with
// no final byte), a whole one that sanitize draws as the same one ␛.
// Markdown can draw what ended an open one in the source as something else:
// a line end in code as a space, `&#10;` in code or a URL as written; and
// the \r of a `&#13;` ends a string here (F5), but none in sanitize. Put
// back open, the sequence would then take in the text after it (design
// §9.1). The stand-in is an OSC that holds r and n, so no sequence of the
// source is equal to it, and source finds the bytes it stands for.
func (em *escMarks) closed(n int) string {
	q := em.seqs[n]
	// `~` goes on or ends every open sequence.
	if sanitize.EscapeLen(q+"~", 0) == len(q) {
		return q
	}
	return "\x1b]" + string(em.r) + strconv.Itoa(n) + closedEnd
}

// closedEnd ends the stand-ins of closed and ended.
const closedEnd = "\x07"

// ended is sequence n, or, for a control string with no terminator, the
// string with r, n and a terminator after its own bytes: closed for a
// destination that sanitize.URL gives only as text (restoreDest). Those
// bytes stay, so it is no more a URL that opens than it was without them.
func (em *escMarks) ended(n int) string {
	q := em.seqs[n]
	if sanitize.StringIntro(q, 0) == 0 || sanitize.EscapeLen(q+"~", 0) == len(q) {
		return q
	}
	return q + string(em.r) + strconv.Itoa(n) + closedEnd
}

// source is the source's bytes of a sequence that restore or restoreDest
// put back: what the view overlay shows for the stand-in of closed or
// ended, the only ones that hold r. Any other sequence is itself.
func (o Options) source(seq string) string {
	if o.esc == nil {
		return seq
	}
	_, num, ok := strings.Cut(seq, string(o.esc.r))
	if !ok {
		return seq
	}
	n, err := strconv.Atoi(strings.TrimSuffix(num, closedEnd))
	if err != nil || n < 0 || n >= len(o.esc.seqs) {
		return seq
	}
	return o.esc.seqs[n]
}

// markEscapes readies markdown s for goldmark: each escape sequence of s
// (escapeSpans: sanitize.EscapeRanges of controlView's view, mapped back to
// s) becomes a marker of plain characters that markdown can neither start,
// end nor split an element in (F1): a private-use rune that s holds
// neither as itself nor as a character reference, the sequence's number,
// and the rune again. Text drawn from the parse has the sequences put back
// (Options.restore, an open one as escMarks.closed has it), so they are
// drawn as plain text draws them: one ␛, nothing inside styled. s with its
// line ends normalized is at most MaxMarkdownBytes (bodyText); s itself is
// at most twice that, with Options.Placeholders, which keeps each \r\n.
// Even 16 KiB is too short to hold all 6400 private-use runes (3 bytes
// each), so one is always free. It runs before hold, which picks its stand-ins
// clear of the sequences' characters too. A marker is at most 10 bytes
// (two 3-byte runes and a number below 8192), so the parsed source is at
// most ten times s (design §9.10).
func markEscapes(s string, o Options) (string, Options) {
	escs := escapeSpans(s)
	if len(escs) == 0 {
		return s, o
	}
	used := usedRunes(s)
	var m rune
	for c := rune(0xE000); c <= 0xF8FF; c++ {
		if !used[c] {
			m = c
			break
		}
	}
	if m == 0 {
		return s, o
	}
	em := &escMarks{r: m}
	// One number per distinct sequence as written in s, so that two copies
	// of a sequence are one marker: a link label that holds one still
	// matches its reference definition's (CommonMark 4.7), and copies
	// spelled differently (`&#x1b;`, `&#X1B;`, a raw ESC) do not.
	num := map[string]int{}
	var b strings.Builder
	b.Grow(len(s))
	at := 0
	for _, e := range escs {
		src := s[e.from:e.to]
		i, ok := num[src]
		if !ok {
			i = len(em.seqs)
			num[src] = i
			em.seqs = append(em.seqs, e.seq)
		}
		b.WriteString(s[at:e.from])
		b.WriteRune(m)
		b.WriteString(strconv.Itoa(i))
		b.WriteRune(m)
		at = e.to
	}
	b.WriteString(s[at:])
	o.esc = em
	return b.String(), o
}

// escSpan is one escape sequence of a markdown source: s[from:to], and
// its bytes in controlView's view.
type escSpan struct {
	from, to int
	seq      string
}

// escapeSpans is the escape sequences of markdown s (F1), in one pass:
// each starts where markdown sees a raw ESC or C1 introducer, or a numeric
// reference to one that no backslash escapes, and ends where
// sanitize.EscapeLen ends it in controlView's view of s, where a \r read
// from a reference (`&#13;`) is a line end as a \n is: a control string with
// no terminator ends at the first of either. A raw \r is none: it is a \n
// here already in the pane (normalizeEOL), and Options.Placeholders shows a
// lone one as part of the string. "\n" below is any such line end.
// N173: control references are read wherever markdown sees them, in a
// code span, a code block, an autolink or a bare URL too, where goldmark
// would keep them as written; but a backslash outside every sequence keeps
// the reference after it as written, as unescape reads it (`\&#27;` starts
// no sequence, and an escaped reference on a later line ends no control
// string before it). Every backslash inside a sequence, the one that ends
// it (ST, a CSI's or an nF escape's final byte) too, is part of it and
// escapes nothing: markdown never sees it, as the sequence becomes one
// marker. So the backslash rule pairs backslashes afresh after each
// sequence, and a reference after a backslash is read when it lies inside
// the sequence, or right after one that ends with that backslash.
// A control string whose first terminator, read so, is such an escaped
// reference, past a \n, with no terminator after its start once escaped
// references are left unread, is cut at that \n, as it would end with the
// reference unread; it stays cut only if the scan then meets the
// reference with its backslash escaping it. Should a later sequence take
// in that backslash or the reference (a C1 OSC on the next line that the
// reference ends, a CSI whose final byte is the backslash), the reference
// is read, and the cut string ends at it instead, as it would in the raw
// form, so that no reference counts as escaped for one string and read for
// another. A cut depends only on the reference it would end at: an escaped
// terminator further on that a later sequence reads leaves it standing,
// which shows the cut string's later lines where the raw form hides them,
// as an escaped reference on a later line with no sequence after it does
// (design §9.1). A `\&#13;` or `\&#10;` follows the same rules: inside a
// string its backslash is the string's, so a string with no terminator ends
// there, but unread it is no line end to cut a string at. With no control
// reference read, these are sanitize.EscapeRanges of s.
func escapeSpans(s string) []escSpan {
	out, _ := scanEscapes(s)
	return out
}

// EscapeRuneRanges are the escape sequences that a message body of text s
// draws as one ␛ each (markEscapes), as ranges [from, to) of s's runes, in
// order and apart; none when the body is not parsed as markdown, which
// parseAsMarkdown decides (N75): a sequence spelled with references is
// drawn as written there. A raw ESC or C1 sequence is still drawn as one ␛
// (sanitize.Block) and gets no range, so s must hold none in such a body:
// the input's text never does (N177). The composer mentions no one from
// inside a range (N202).
func EscapeRuneRanges(s string, isMarkdown bool) [][2]int {
	out, _ := escapeRuneRanges(s, isMarkdown)
	return out
}

// escapeRuneRanges is EscapeRuneRanges, and the runes of s it read to turn
// bytes into runes, for the work bound (escapeSpans has its own).
func escapeRuneRanges(s string, isMarkdown bool) (out [][2]int, steps int) {
	n := normalizeEOL(s)
	if !parseAsMarkdown(n, isMarkdown) {
		return nil, 0
	}
	escs := escapeSpans(n)
	if len(escs) == 0 {
		return nil, 0
	}
	// runeAt is the rune of s at byte b of n; b only grows from one call to
	// the next, so s is read once in all.
	at, i, ri := 0, 0, 0 // byte at of n is byte i, rune ri, of s
	runeAt := func(b int) int {
		for at < b && i < len(s) {
			r, w := utf8.DecodeRuneInString(s[i:])
			i += w
			ri++
			steps++
			if r != '\r' || i == len(s) || s[i] != '\n' { // \r\n is one byte of n
				at += w
			}
		}
		return ri
	}
	out = make([][2]int, len(escs))
	for k, e := range escs {
		from := runeAt(e.from)
		out[k] = [2]int{from, runeAt(e.to)}
	}
	return out, steps
}

// escCut is a control string escapeSpans cut at a \n: out[at] is the cut
// string, full the string ended at the escaped reference at s[ref].
type escCut struct {
	at, ref int
	full    escSpan
}

// scanEscapes is escapeSpans, and the bytes it read and steps it took,
// which stay linear in len(s) (design §9.10): each control string's end is
// found with cursors that only move on as the strings' starts do, and a
// cut string's reference resolves when the scan reaches it.
func scanEscapes(s string) ([]escSpan, int) {
	view, offs, escd := controlView(s, true)
	work := len(s)
	if offs == nil {
		var out []escSpan
		for _, e := range sanitize.EscapeRanges(s) {
			out = append(out, escSpan{e[0], e[1], s[e[0]:e[1]]})
		}
		return out, work
	}
	var (
		out  []escSpan
		cuts []escCut // in order of offset, so the last one's ref comes first
		all  = newViewCursor(view, s, offs)
		un   *unreadView // made when first needed
	)
	v := 0 // the view's byte at s[i]: offs is in order, so it only moves on
	for i := 0; ; work++ {
		if len(cuts) > 0 {
			c := cuts[len(cuts)-1]
			if i == c.ref-1 {
				// The scan meets the backslash, which escapes the reference:
				// the cuts at it stand.
				for len(cuts) > 0 && cuts[len(cuts)-1].ref == c.ref {
					cuts = cuts[:len(cuts)-1]
				}
			} else if i >= c.ref {
				// A sequence took in the backslash or the reference, so it is
				// read: the first string cut at it ends at it.
				j := len(cuts) - 1
				for j > 0 && cuts[j-1].ref == c.ref {
					j--
				}
				c = cuts[j]
				cuts = cuts[:j]
				out = append(out[:c.at], c.full)
				i = c.full.to
				v = sort.SearchInts(offs, i)
				continue
			}
		}
		if i >= len(s) {
			break
		}
		if backslashEscape(s, i) {
			i += 2
			continue
		}
		if c := s[i]; c != 0x1b && c != 0xc2 && c != '&' {
			i++
			continue
		}
		for offs[v] < i {
			v++
			work++
		}
		if offs[v] != i {
			i++
			continue
		}
		k := sanitize.StringIntro(view, v)
		if k == 0 {
			n := sanitize.EscapeLen(view, v)
			if n == 0 {
				i++
				continue
			}
			work += n
			to := offs[v+n]
			out = append(out, escSpan{i, to, view[v : v+n]})
			i = to
			continue
		}
		end, t := all.stringEnd(v + k)
		sp := escSpan{i, offs[end], view[v:end]}
		if b := offs[v+k]; t >= 0 && isEscaped(escd, offs[t]) {
			if un == nil {
				un = newUnreadView(s)
				work += len(s)
			}
			if un.endsAtNewline(b, offs[t]) {
				cuts = append(cuts, escCut{len(out), offs[t], sp})
				nl := all.newline(v + k)
				sp = escSpan{i, offs[nl], view[v:nl]}
			}
		}
		out = append(out, sp)
		i = sp.to
	}
	work += all.work
	if un != nil {
		work += un.nl.work
	}
	return out, work
}

// isEscaped reports whether a backslash escapes the reference at s[i]
// (escd: controlView's offsets of such references, in order).
func isEscaped(escd []int, i int) bool {
	j := sort.SearchInts(escd, i)
	return j < len(escd) && escd[j] == i
}

// unreadView is controlView's view of a markdown source with
// backslash-escaped references unread, for the ends of control strings in
// it.
type unreadView struct {
	offs     []int // the view's offsets in the source, nil when it is the source
	lastTerm int   // the source offset of the view's last terminator, or -1
	nl       viewCursor
}

func newUnreadView(s string) *unreadView {
	view, offs, _ := controlView(s, false)
	u := &unreadView{offs: offs, lastTerm: -1, nl: newViewCursor(view, s, offs)}
	for j := len(view) - 1; j >= 0; j-- {
		if sanitize.TermLen(view, j) >= 0 {
			u.lastTerm = u.src(j)
			break
		}
	}
	return u
}

// src is the source offset of the view's byte j.
func (u *unreadView) src(j int) int {
	if u.offs == nil {
		return j
	}
	return u.offs[j]
}

// endsAtNewline reports whether a control string whose body starts at
// source offset b ends in the view before source offset t, the start of
// its terminator with every reference read: with no terminator from b on
// (sanitize.StringLen), at a line end (viewCursor.newline) before t.
func (u *unreadView) endsAtNewline(b, t int) bool {
	if u.lastTerm >= b {
		return false
	}
	j := b
	if u.offs != nil {
		j = sort.SearchInts(u.offs, b)
	}
	j = u.nl.newline(j)
	return j < len(u.nl.s) && u.src(j) < t
}

// viewCursor finds the next control string terminator and the next line end
// in a view (controlView) at or after an index. Each remembers its last
// answer, so queries at indexes that only grow read the view once in all.
type viewCursor struct {
	s              string
	src            string // the view's source, and the view's offsets in it, nil when the view is src
	offs           []int
	termFrom, term int // s[termFrom:term] holds no terminator; s[term] is one, or term is len(s); term < 0 before the first query
	nlFrom, nl     int // the same for a line end
	work           int // the bytes read
}

func newViewCursor(view, src string, offs []int) viewCursor {
	return viewCursor{s: view, src: src, offs: offs, term: -1, nl: -1}
}

// stringEnd is where a control string whose body starts at the view's
// byte b ends (sanitize.StringLen, but for the line ends of newline), and
// the index of its terminator, or -1 when it ends at a line end or the end
// of the view.
func (c *viewCursor) stringEnd(b int) (end, t int) {
	if c.term < 0 || b < c.termFrom || b > c.term {
		c.termFrom, c.term = b, b
		for c.term < len(c.s) && sanitize.TermLen(c.s, c.term) < 0 {
			c.term++
		}
		c.work += c.term - b + 1
	}
	if c.term < len(c.s) {
		return c.term + sanitize.TermLen(c.s, c.term), c.term
	}
	return c.newline(b), -1
}

// newline is the index of the first line end at or after the view's byte i,
// or len of the view: a \n, or a \r read from a reference (F5), whose source
// byte is the reference's `&`. A raw \r is no line end (escapeSpans).
func (c *viewCursor) newline(i int) int {
	if c.nl < 0 || i < c.nlFrom || i > c.nl {
		c.nlFrom, c.nl = i, i
		for c.nl < len(c.s) && c.s[c.nl] != '\n' &&
			(c.s[c.nl] != '\r' || c.offs == nil || c.src[c.offs[c.nl]] != '&') {
			c.nl++
		}
		c.work += c.nl - i + 1
	}
	return c.nl
}

// controlView is s with each numeric character reference to a C0
// control, DEL or a C1 control read as that character (F1), and for each
// byte of the view (and one past its end) the offset in s it starts at.
// With escaped false, a reference after an odd run of backslashes, which
// escapes it outside a sequence, stays as written; with it true, it is
// read too, and escd is the offsets in s of those references, in order;
// escapeSpans decides where a backslash escapes a reference. Any other
// reference, and every named one (`&Tab;`, `&NewLine;`), stays as written.
// With none read, the view is s and the offsets are nil.
func controlView(s string, escaped bool) (view string, offs, escd []int) {
	if !strings.Contains(s, "&#") {
		return s, nil, nil
	}
	var b strings.Builder
	at := 0 // s[:at] is copied to b, and its offsets to offs
	for i := strings.Index(s, "&#"); i >= 0; {
		d, k := referenceAt(s, i)
		r, w := utf8.DecodeRuneInString(d)
		odd := false
		if k > 0 {
			for j := i - 1; j >= at && s[j] == '\\'; j-- {
				odd = !odd
			}
		}
		if k == 0 || w != len(d) || !(r < 0x20 || (r >= 0x7f && r <= 0x9f)) || (odd && !escaped) {
			j := strings.Index(s[i+1:], "&#")
			if j < 0 {
				break
			}
			i += 1 + j
			continue
		}
		if odd {
			escd = append(escd, i)
		}
		if offs == nil {
			b.Grow(len(s))
			offs = make([]int, 0, len(s)+1)
		}
		for j := at; j < i; j++ {
			offs = append(offs, j)
		}
		b.WriteString(s[at:i])
		for j := 0; j < w; j++ {
			offs = append(offs, i)
		}
		b.WriteString(d)
		at = i + k
		j := strings.Index(s[at:], "&#")
		if j < 0 {
			break
		}
		i = at + j
	}
	if offs == nil {
		return s, nil, nil
	}
	for j := at; j < len(s); j++ {
		offs = append(offs, j)
	}
	b.WriteString(s[at:])
	offs = append(offs, len(s))
	return b.String(), offs, escd
}

// backslashEscape reports whether s[i] is a backslash that escapes the
// byte after it (CommonMark 2.4): the one rule unescape and escapeSpans
// share.
func backslashEscape[T ~string | ~[]byte](s T, i int) bool {
	return s[i] == '\\' && i+1 < len(s) && util.IsPunct(s[i+1])
}

// referenceAt is reference at s[i], read from a window of s no longer
// than any reference.
func referenceAt(s string, i int) (string, int) {
	return reference([]byte(s[i:min(len(s), i+40)]))
}

// expand puts the escape sequences back where markEscapes put markers, one
// that is open where it ends as a whole one (escMarks.closed).
func (o Options) expand(s string) string {
	return o.putBack(s, func(n int, _ string) string { return o.esc.closed(n) })
}

// putBack is s with each marker of markEscapes replaced by what seq gives
// for its number and the text after it.
func (o Options) putBack(s string, seq func(n int, after string) string) string {
	if o.esc == nil || !strings.ContainsRune(s, o.esc.r) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	mk := string(o.esc.r)
	for {
		i := strings.Index(s, mk)
		if i < 0 {
			break
		}
		b.WriteString(s[:i])
		rest := s[i+len(mk):]
		j := strings.Index(rest, mk)
		n, err := 0, error(nil)
		if j >= 0 {
			n, err = strconv.Atoi(rest[:j])
		}
		if j < 0 || err != nil || n < 0 || n >= len(o.esc.seqs) {
			b.WriteString(mk)
			s = rest
			continue
		}
		s = rest[j+len(mk):]
		b.WriteString(seq(n, s))
	}
	b.WriteString(s)
	return b.String()
}

// hasMark reports whether s holds a marker of markEscapes, or hold's stand-in
// for a \r, which ends a line in the pane.
func (o Options) hasMark(s string) bool {
	return o.esc != nil && strings.ContainsRune(s, o.esc.r) ||
		o.held.cr != 0 && strings.ContainsRune(s, o.held.cr)
}

// restore is s, text to draw, with the escape sequences put back (expand)
// and the stand-ins of hold swapped back for the \r and NUL they stand
// for; with none, s is returned as it is.
func (o Options) restore(s string) string { return o.unhold(o.expand(s)) }

// restoreDest is restore for a link's or image's destination, which
// sanitize.URL reads: each sequence has the source's own bytes, so that the
// URL drawn and opened is the one written. What ended an open one still
// does, as unescape reads a destination's references, but for the line end
// of a `&#13;` or `&#10;` (F5): a \r ends no string in sanitize, and a \n
// ends none that has a terminator, of a later sequence too, after it. So
// where the URL is only text, a string before one is put back with an end
// of its own (ended). No line end in s is a raw one: a destination holds
// no raw \n, and a raw \r is a \n in the pane, and a stand-in of hold with
// Options.Placeholders.
func (o Options) restoreDest(s string) string {
	atEOL := func(after string) bool {
		return strings.HasPrefix(after, "\r") || strings.HasPrefix(after, "\n")
	}
	cut := false
	dest := o.unhold(o.putBack(s, func(n int, after string) string {
		cut = cut || atEOL(after)
		return o.esc.seqs[n]
	}))
	if !cut {
		return dest
	}
	// net/url takes a control character in a fragment, so one can open: it
	// is drawn percent-encoded, nothing removed from it.
	if l := sanitize.URL(dest); l.CanOpen() || l.Suspicious() {
		return dest
	}
	return o.unhold(o.putBack(s, func(n int, after string) string {
		if atEOL(after) {
			return o.esc.ended(n)
		}
		return o.esc.seqs[n]
	}))
}

// unhold swaps the stand-ins of hold back.
func (o Options) unhold(s string) string {
	if o.held.cr != 0 {
		s = strings.ReplaceAll(s, string(o.held.cr), "\r")
	}
	if o.held.nul != 0 {
		s = strings.ReplaceAll(s, string(o.held.nul), "\x00")
	}
	return s
}
