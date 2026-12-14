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
	var plain strings.Builder
	for _, s := range text {
		// A warning that textSpans drew in the label is not part of it.
		if s.attr&attrWarn == 0 {
			plain.WriteString(s.text)
		}
	}
	p := strings.TrimRight(plain.String(), " ")
	if p == l.Text().String() || p == sanitize.Block(dest).String() {
		return o.url(l, dest, a)
	}
	if p == "" {
		return o.bracketURL(l, dest, a)
	}
	return append(append(text, span{" ", a}), o.bracketURL(l, dest, a)...)
}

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
// (the view overlay; slice M2.4f2, brief docs/briefs/M2.4f2.md, B3). So is
// a URL it can open, or marks Suspicious, whose host has a character the
// sanitizer removes: the host's IDNA mapping drops some of them silently
// (U+FEFF), so its ASCII form hides them. That one is drawn as plain text,
// not in the URL style, as a URL that cannot be opened is. The rest of such
// a URL is printable ASCII, every other byte percent-encoded: it has
// nothing removed to show.
func (o Options) urlText(l sanitize.Link, raw string, a attr) []span {
	if o.Placeholders && !l.CanOpen() && !l.Suspicious() {
		return o.line(raw, urlAttr(l, a))
	}
	if o.Placeholders && hostRemoves(raw) {
		return o.line(raw, a&^attrLink)
	}
	return []span{{l.Text().String(), urlAttr(l, a)}}
}

// hostRemoves reports whether the host of the URL raw has a character the
// sanitizer removes, one sanitize.BlockShown shows as a placeholder.
func hostRemoves(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	for _, p := range sanitize.BlockShown(u.Hostname(), false) {
		if p.Hole {
			return true
		}
	}
	return false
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
// o.Placeholders, as sanitize.BlockShown shows it, each placeholder in a
// span of its own in reverse video (attrHole).
func (o Options) block(raw string, a attr) []span {
	if !o.Placeholders {
		return []span{{sanitize.Block(raw).String(), a}}
	}
	var out []span
	for _, p := range sanitize.BlockShown(o.restore(raw), o.ASCII) {
		pa := a
		if p.Hole {
			pa |= attrHole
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
