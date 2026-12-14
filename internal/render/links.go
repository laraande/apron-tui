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
	dest = o.restore(dest)
	l := sanitize.URL(dest)
	p := strings.TrimRight(kept(text), " ")
	if p == l.Text().String() || p == sanitize.Block(dest).String() {
		return o.url(l, dest, a)
	}
	if p == "" {
		return o.bracketURL(l, dest, a)
	}
	return append(append(text, span{" ", a}), o.bracketURL(l, dest, a)...)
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
// by o.line, so that what the sanitizer removes from it shows
// (the view overlay; slice M2.4f2, brief docs/briefs/M2.4f2.md, B3). A URL
// it can open, or marks Suspicious, whose host has a character the
// sanitizer removes (the host's IDNA mapping drops some of them silently,
// U+FEFF) is drawn as sanitize.URL gives it, its host as punycode as in
// the pane (design §9.3), with the placeholders of what was removed from
// the host right after the host (hostHoles); as plain text, not in the URL
// style, since what is drawn is not what would open. The rest of such a
// URL is printable ASCII, every other byte percent-encoded: it has nothing
// removed to show.
func (o Options) urlText(l sanitize.Link, raw string, a attr) []span {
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
// with o.Placeholders, as o.block shows it, each line break and tab one
// space as sanitize.Line has them (oneLine).
func (o Options) line(raw string, a attr) []span {
	if !o.Placeholders {
		return []span{{sanitize.Line(raw).String(), a}}
	}
	return o.block(oneLine.Replace(raw), a)
}

// oneLine is what sanitize.Line does to line breaks and tabs, which
// sanitize.URL's text follows: each becomes one space.
var oneLine = strings.NewReplacer("\n", " ", "\t", " ", "\u2028", " ", "\u2029", " ")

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
// host shows as punycode in every format (design §9.3).
var textURL = regexp.MustCompile(`\b(?:(?:https?|ftp)://|www\.)[^\s<>"'` + "`" + `]+`)

// textSpans sanitizes raw text (o.block) and draws each URL in it as
// sanitize.URL gives it. The work is linear in the length of raw.
func textSpans(raw string, a attr, o Options) []span {
	raw = o.restore(raw)
	var out []span
	last := 0
	for _, m := range textURL.FindAllStringIndex(raw, -1) {
		if raw[m[0]] == 'w' && !wwwStart(raw, m[0], a) {
			continue
		}
		end := m[0] + trimURL(raw[m[0]:m[1]])
		if end <= m[0] {
			continue
		}
		if m[0] > last {
			out = append(out, o.block(raw[last:m[0]], a)...)
		}
		u := raw[m[0]:end]
		if strings.HasPrefix(u, "www.") {
			u = "http://" + u
		}
		out = append(out, o.url(sanitize.URL(u), u, a)...)
		last = end
	}
	if last < len(raw) {
		out = append(out, o.block(raw[last:], a)...)
	}
	return out
}

// block is raw text made safe by sanitize.Block, in one span; with
// o.Placeholders, as sanitize.BlockShown shows it (shown).
func (o Options) block(raw string, a attr) []span {
	if !o.Placeholders {
		return []span{{sanitize.Block(raw).String(), a}}
	}
	return shown(sanitize.BlockShown(o.restore(raw), o.ASCII), a, true)
}

// shown is the pieces of sanitize.BlockShown's kind in spans: each
// placeholder in a span of its own in reverse video (attrHole), and every
// piece that is not kept text marked attrShown. With block, the pieces are
// Block's, and the placeholder of an escape sequence, where Block leaves
// ␛, is marked attrEsc.
func shown(ps []sanitize.Piece, a attr, block bool) []span {
	out := make([]span, 0, len(ps))
	for _, p := range ps {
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
		out = append(out, span{p.Text.String(), pa})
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
