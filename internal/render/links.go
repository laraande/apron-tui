package render

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// link is `text <url>`, or the URL once when the text equals it (design
// §9.3). dest has its escapes and references resolved.
func link(text []span, dest string, a attr, o Options) []span {
	if dest == "" {
		return text
	}
	dest = o.restoreDest(dest)
	l := sanitize.URL(dest)
	switch linkForm(kept(text), l, dest) {
	case linkURL:
		return o.url(l, dest, a)
	case linkBracket:
		return o.bracketURL(l, dest, a)
	}
	return append(append(text, span{" ", a}), o.bracketURL(l, dest, a)...)
}

// How link draws a link: its label then `<url>`, the URL alone, or
// `<url>` alone.
const (
	linkLabel = iota
	linkURL
	linkBracket
)

// linkForm is how link draws a link whose label is drawn as label, to the
// URL dest (o.restoreDest applied), l being sanitize.URL(dest): the URL alone
// when the label is the URL, `<url>` alone when the label is empty.
func linkForm(label string, l sanitize.Link, dest string) int {
	p := strings.TrimRight(label, " ")
	switch {
	case p == l.Text().String() || p == sanitize.Block(dest).String():
		return linkURL
	case p == "":
		return linkBracket
	}
	return linkLabel
}

// kept is the text of spans as the pane draws it: without a warning that
// textSpans drew in a link's label, which is not part of the label, and
// with o.Placeholders without what the view adds to show what sanitize
// removed, a placeholder where sanitize.Block leaves ␛ read as ␛. So a
// link whose text equals its URL is drawn once in the view as in the pane.
func kept(spans []span) string {
	var b strings.Builder
	for _, s := range spans {
		switch {
		case s.attr&attrWarn != 0:
		case s.attr&attrEsc != 0:
			b.WriteString(escMark)
		case s.attr&attrShown == 0:
			b.WriteString(s.text)
		}
	}
	return b.String()
}

// escMark is the ␛ that sanitize.Block leaves where it removed an escape
// sequence.
const escMark = "\u241B"

// bracketURL is `<url>`, with a warning after it for a suspicious URL. l
// is sanitize.URL(raw).
func (o Options) bracketURL(l sanitize.Link, raw string, a attr) []span {
	out := append([]span{{"<", a | attrMark}}, o.urlText(l, raw, a)...)
	out = append(out, span{">", a | attrMark})
	return append(out, warning(l, a)...)
}

// url is a URL drawn once, as sanitize.URL gives it. l is
// sanitize.URL(raw).
func (o Options) url(l sanitize.Link, raw string, a attr) []span {
	return append(o.urlText(l, raw, a), warning(l, a)...)
}

// urlText is the URL l, sanitize.URL(raw), as sanitize.URL gives it. With
// o.Placeholders, a URL that sanitize.URL can give only as text (it cannot
// open it: it does not parse, or its host has no ASCII form) is raw drawn
// by o.line, so that what the sanitizer removes from it shows, its kept
// text sanitize.URL's (the view overlay; slice M2.4f2, brief
// docs/briefs/M2.4f2.md, B3). A URL
// it can open, or marks Suspicious, whose host has a character the
// sanitizer removes (the host's IDNA mapping drops some of them silently,
// U+FEFF) is drawn as sanitize.URL gives it, its host as punycode as in
// the pane (design §9.3), with the placeholders of what was removed from
// the host right after the host (hostHoles); as plain text, not in the URL
// style, since what is drawn is not what would open. The rest of such a
// URL is printable ASCII, every other byte percent-encoded: it has nothing
// removed to show.
func (o Options) urlText(l sanitize.Link, raw string, a attr) []span {
	if o.links != nil {
		*o.links = append(*o.links, Found{Link: l}) // every URL drawn comes here (Links)
	}
	if o.Placeholders && !l.CanOpen() && !l.Suspicious() {
		return o.line(raw, urlAttr(l, a))
	}
	text := l.Text().String()
	if o.Placeholders {
		if holes := o.hostHoles(raw, a&^attrLink); len(holes) > 0 {
			at := hostEnd(text, l.Host().String())
			out := []span{{text[:at], a &^ attrLink}}
			out = append(out, holes...)
			if at < len(text) {
				out = append(out, span{text[at:], a &^ attrLink})
			}
			return out
		}
	}
	return []span{{text, urlAttr(l, a)}}
}

// hostHoles is what the sanitizer removes from the host of the URL raw,
// as o.block shows it, without the kept text: nil when it removes nothing.
func (o Options) hostHoles(raw string, a attr) []span {
	u, err := url.Parse(raw)
	if err != nil {
		return nil
	}
	var out []span
	for _, s := range o.block(u.Hostname(), a) {
		if s.attr&attrHole != 0 {
			out = append(out, s)
		}
	}
	return out
}

// hostEnd is where the host name ends in text, a URL as sanitize.URL gives
// it whose host (with its port, if any) is host: before the port. It is
// the end of text if the host is not found where it should be.
func hostEnd(text, host string) int {
	i := strings.Index(text, "://")
	if i < 0 {
		return len(text)
	}
	i += len("://")
	end := len(text)
	if e := strings.IndexAny(text[i:], "/?#"); e >= 0 {
		end = i + e
	}
	if at := strings.LastIndexByte(text[i:end], '@'); at >= 0 {
		i += at + 1
	}
	if !strings.HasPrefix(text[i:], host) {
		return len(text)
	}
	name := host
	if c := strings.LastIndexByte(host, ':'); c >= 0 && !strings.HasSuffix(host, "]") {
		name = host[:c]
	}
	return i + len(name)
}

// line is raw text on one line made safe by sanitize.Line, in one span;
// with o.Placeholders, as sanitize.LineShown shows it (shown): Line's
// text uncut, with what Line removes shown, a ZWJ or ZWNJ it drops at the
// end too.
func (o Options) line(raw string, a attr) []span {
	if !o.Placeholders {
		return []span{{sanitize.Line(o.expand(raw)).String(), a}}
	}
	return shown(sanitize.LineShownAs(o.restore(raw), o.ASCII, o.source), a, false, 0)
}

func urlAttr(l sanitize.Link, a attr) attr {
	ua := a &^ attrLink
	if l.CanOpen() {
		ua |= attrURL
	}
	return ua
}

func warning(l sanitize.Link, a attr) []span {
	if !l.Suspicious() {
		return nil
	}
	return []span{{" ", a &^ attrLink}, {"[suspicious link]", (a &^ attrLink) | attrWarn}}
}

// textURL finds a URL in running text: plain text, and markdown text that
// goldmark's linkify did not take (it starts only after a space, `*`, `_`,
// `~` or `(`). Each match is drawn as sanitize.URL gives it, so a look-alike
// host shows as punycode in every format (design §9.3); with
// o.Placeholders, with the placeholders of what was removed added (urlText).
var textURL = regexp.MustCompile(`\b(?:` + urlScheme + `|www\.)` + urlRest)

// The parts of textURL that pasteURL shares: how a URL starts, and what
// runs to its end.
const (
	urlScheme = `(?:https?|ftp)://`
	urlRest   = `[^\s<>"'` + "`" + `]+`
)

// pasteURL is textURL for text that is pasted elsewhere (pasteURLs): another
// program also takes a scheme in capitals, or right after a letter, as a
// URL's start, and goldmark's linkify a www. right after a _, which is then
// in the match.
var pasteURL = regexp.MustCompile(`(?i)(?:` + urlScheme + `|(?:\b|_)www\.)` + urlRest)

// pasteURLs is where the URLs of text are, by pasteURL and trimURL, as
// [from, to).
func pasteURLs(text string) [][2]int {
	var out [][2]int
	for _, m := range pasteURL.FindAllStringIndex(text, -1) {
		from := m[0]
		if text[from] == '_' {
			from++ // before the URL
		}
		out = append(out, [2]int{from, from + trimURL(text[from:m[1]])})
	}
	return out
}

// urlMatch is a match of textURL, raw[from:to]. glued is one right after an
// escape sequence whose last byte is a letter, a digit or _ (a CSI's final
// byte): it is drawn as a URL, so its host shows, but as text, not openable
// (TestMarkdownEscapeURLs).
type urlMatch struct {
	from, to int
	glued    bool
}

// textURLs is the matches of textURL in raw outside its escape sequences:
// sanitize removes each whole (one ␛), and what it held is not drawn. A URL
// that runs into a sequence is no URL; the text after a sequence is
// searched afresh, so a URL there is found whatever came before the
// sequence (design §9.1). Each byte is searched once.
func textURLs(raw string) []urlMatch {
	var out []urlMatch
	from := 0
	find := func(to int, last bool) {
		for _, m := range textURL.FindAllStringIndex(raw[from:to], -1) {
			if last || from+m[1] < to {
				glued := m[0] == 0 && from > 0 && isASCIIIDChar(raw[from-1])
				out = append(out, urlMatch{from + m[0], from + m[1], glued})
			}
		}
	}
	for _, e := range sanitize.EscapeRanges(raw) {
		find(e[0], false)
		from = e[1]
	}
	find(len(raw), true)
	return out
}

// textSpans sanitizes raw text (o.block) and draws each URL in it as
// sanitize.URL gives it. The work is linear in the length of raw.
func textSpans(raw string, a attr, o Options) []span {
	out, _ := textSpansAfter(raw, a, o, "")
	return out
}

// textSpansAfter is textSpans for text that follows prev, the last cluster
// of the server's text just before it (see Options.blockAfter); it also
// returns the prev for the text after.
func textSpansAfter(raw string, a attr, o Options, prev string) ([]span, string) {
	return textSpansNear(raw, a, o, prev, 0, 0)
}

// textSpansNear is textSpansAfter for text drawn between the characters
// before and after (0 for none), which the mentions in it are read with
// (M3.3a3 B2: markdown emphasis draws its text next to its neighbors').
func textSpansNear(raw string, a attr, o Options, prev string, before, after rune) ([]span, string) {
	raw = o.restore(raw)
	marks := o.men.find(raw, before, after) // M3.3a3: mentions and roles, never inside a URL
	var out []span
	last := 0
	for _, m := range textURLs(raw) {
		if raw[m.from] == 'w' && !wwwStart(raw, m.from, a) {
			continue
		}
		end := m.from + trimURL(raw[m.from:m.to])
		if end <= m.from {
			continue
		}
		if m.from > last {
			var sp []span
			sp, _ = o.segment(prev, raw, last, m.from, a, marks)
			out = append(out, sp...)
		}
		prev = ""
		u := raw[m.from:end]
		if strings.HasPrefix(u, "www.") {
			u = "http://" + u
		}
		sp := o.url(sanitize.URL(u), u, a)
		if m.glued {
			for i := range sp {
				sp[i].attr &^= attrURL
			}
		}
		out = append(out, sp...)
		last = end
	}
	if last < len(raw) {
		var sp []span
		sp, prev = o.segment(prev, raw, last, len(raw), a, marks)
		out = append(out, sp...)
	}
	return out, prev
}

// blockAfter is block for raw that follows prev, the last cluster of the
// server's text just before it in the same line, drawn in another span (a
// style edge): a mark or joiner at the start of raw joins prev and gets no
// U+25CC, and the marks on a base count across the edge (design §9.1 step
// 6, S-L8). prev is sanitized text, put before raw for sanitize and cut
// off the result. If the result does not start with prev, raw is made safe
// alone. It returns the prev for the text after: "" unless the spans end in
// plain server text that is not the ␛ Block leaves (S-M3).
func (o Options) blockAfter(prev, raw string, a attr) ([]span, string) {
	if prev == "" {
		sp := o.block(raw, a)
		return sp, tailCluster(sp, "")
	}
	var sp []span
	if !o.Placeholders {
		if s := sanitize.Block(prev + o.expand(raw)).String(); strings.HasPrefix(s, prev) {
			sp = o.drawn(prev+o.expand(raw), s, a, len(prev))
		}
	} else if ps := sanitize.BlockShownAs(prev+o.restore(raw), o.ASCII, o.source); len(ps) > 0 &&
		!ps[0].Hole && !ps[0].Removed && strings.HasPrefix(ps[0].Text.String(), prev) {
		sp = shown(ps, a, true, len(prev))
	}
	if sp == nil {
		sp = o.block(raw, a)
		prev = ""
	}
	return sp, tailCluster(sp, prev)
}

// tailCluster is the last cluster of spans when they end in plain server
// text, else "". When the spans add no text it is prev.
func tailCluster(spans []span, prev string) string {
	for i := len(spans) - 1; i >= 0; i-- {
		s := spans[i]
		if s.attr&(attrHole|attrShown|attrEsc|attrMark) != 0 {
			return ""
		}
		if s.text == "" {
			continue
		}
		t := s.text
		if i == 0 {
			t = prev + t // the text may join prev
		}
		last := ""
		sanitize.Clusters(t, func(c string, _ int) bool { last = c; return true })
		if last == escMark || strings.ContainsAny(last, "\n\r") {
			return ""
		}
		return last
	}
	return prev
}

// block is raw text made safe by sanitize.Block, in one span; with
// o.Placeholders, as sanitize.BlockShown shows it (shown).
func (o Options) block(raw string, a attr) []span {
	if !o.Placeholders {
		raw = o.expand(raw)
		return o.drawn(raw, sanitize.Block(raw).String(), a, 0)
	}
	return shown(sanitize.BlockShownAs(o.restore(raw), o.ASCII, o.source), a, true, 0)
}

// drawn is s, sanitize.Block(raw), without its first skip bytes: in one
// span, or with o.markEsc in one for each part between the ␛ that Block
// left where it removed an escape sequence, and one marked attrEsc for each
// of those. A ␛ that raw holds itself is text like any other.
func (o Options) drawn(raw, s string, a attr, skip int) []span {
	if !o.markEsc || !strings.Contains(s[skip:], escMark) {
		return []span{{s[skip:], a}}
	}
	var out []span
	from, at := skip, 0 // s[from:at] is text not in out yet
	for _, p := range sanitize.BlockShown(raw, o.ASCII) {
		switch {
		case p.Esc:
			if at > from {
				out = append(out, span{s[from:at], a})
			}
			at += len(escMark)
			if at > from {
				out = append(out, span{escMark, a | attrEsc})
				from = at
			}
		case !p.Removed && !p.Base:
			at += len(p.Text.String())
		}
	}
	if from < len(s) || len(out) == 0 {
		out = append(out, span{s[from:], a})
	}
	return out
}

// shown is the pieces of sanitize.BlockShown's kind in spans: each
// placeholder in a span of its own in reverse video (attrHole), and every
// piece that is not kept text marked attrShown. With block, the pieces are
// Block's, and the placeholder of an escape sequence, where Block leaves
// ␛, is marked attrEsc.
//
// skip bytes are cut off the start of the first piece (blockAfter's prev).
func shown(ps []sanitize.Piece, a attr, block bool, skip int) []span {
	out := make([]span, 0, len(ps))
	for i, p := range ps {
		pa := a
		if p.Hole {
			pa |= attrHole
		}
		if p.Removed || p.Base {
			pa |= attrShown
		}
		if p.Esc && block {
			pa |= attrEsc
		}
		t := p.Text.String()
		if i == 0 {
			t = t[skip:]
			if t == "" && len(ps) > 1 {
				continue
			}
		}
		out = append(out, span{t, pa})
	}
	return out
}

// wwwStart reports whether a `www.` match at i starts a URL: at the start
// of the text, or after white space or one of ( * ~, as GFM's autolink
// extension has it (its `_` cannot reach here: \b does not match between _
// and w), and not in a link's label, which already has its URL. Elsewhere
// (me@www.example.com, /var/www.old) it is text, and no scheme is added.
func wwwStart(raw string, i int, a attr) bool {
	if a&attrLink != 0 {
		return false
	}
	if i == 0 {
		return true
	}
	return strings.ContainsRune(" \t\n(*~", rune(raw[i-1]))
}

// trimURL is the length of u without the trailing punctuation that ends a
// sentence, and without a closing bracket that has no opening one in u, as
// GFM's autolink extension does. The brackets are counted once, so the work
// is linear.
func trimURL(u string) int {
	opens := map[byte]int{')': strings.Count(u, "("), ']': strings.Count(u, "[")}
	closes := map[byte]int{')': strings.Count(u, ")"), ']': strings.Count(u, "]")}
	n := len(u)
	for n > 0 {
		switch c := u[n-1]; c {
		case '?', '!', '.', ',', ':', '*', '_', '~', ';', '\'', '"':
			n--
		case ')', ']':
			if closes[c] <= opens[c] {
				return n
			}
			closes[c]--
			n--
		default:
			return n
		}
	}
	return n
}
