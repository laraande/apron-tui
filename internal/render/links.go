package render

import (
	"regexp"
	"strings"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// link is `text <url>`, or the URL once when the text equals it (design
// §9.3). dest has its escapes and references resolved.
func link(text []span, dest string, a attr) []span {
	if dest == "" {
		return text
	}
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
		return url(l, a)
	}
	if p == "" {
		return bracketURL(l, a)
	}
	return append(append(text, span{" ", a}), bracketURL(l, a)...)
}

// bracketURL is `<url>`, with a warning after it for a suspicious URL.
func bracketURL(l sanitize.Link, a attr) []span {
	out := []span{{"<", a | attrMark}, {l.Text().String(), urlAttr(l, a)}, {">", a | attrMark}}
	return append(out, warning(l, a)...)
}

// url is a URL drawn once, as sanitize.URL gives it.
func url(l sanitize.Link, a attr) []span {
	return append([]span{{l.Text().String(), urlAttr(l, a)}}, warning(l, a)...)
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
// host shows as punycode in every format (design §9.3).
var textURL = regexp.MustCompile(`\b(?:(?:https?|ftp)://|www\.)[^\s<>"'` + "`" + `]+`)

// textSpans sanitizes raw text and draws each URL in it as sanitize.URL gives
// it. The work is linear in the length of raw.
func textSpans(raw string, a attr) []span {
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
			out = append(out, span{sanitize.Block(raw[last:m[0]]).String(), a})
		}
		u := raw[m[0]:end]
		if strings.HasPrefix(u, "www.") {
			u = "http://" + u
		}
		out = append(out, url(sanitize.URL(u), a)...)
		last = end
	}
	if last < len(raw) {
		out = append(out, span{sanitize.Block(raw[last:]).String(), a})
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
