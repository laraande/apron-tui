package render

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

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
	case p == asDrawn(dest):
		return linkURL
	}
	return linkLabel
}

// asDrawn is raw, a link's destination, as running text draws it: what the
// label of a link is drawn as when it is written as its destination is.
func asDrawn(raw string) string { return kept(textSpans(raw, attrLink, Options{})) }

// rehost is spans, the drawing of the URL l, which is only shown, with the
// hosts its kept text names in ASCII, as l.Text() has them
// (sanitize.LinkHosts; design §9.3). What the view shows as removed from a
// part that changes comes right after it; the ◌ before a mark of that part is
// left out, the mark being gone.
func rehost(spans []span, l sanitize.Link) []span {
	parts := sanitize.LinkHosts(l, kept(spans))
	if len(parts) == 0 {
		return spans
	}
	out := make([]span, 0, len(spans)+2*len(parts))
	var held []span // removed from the part, to come after it
	at := 0         // the kept text before this span
	for _, s := range spans {
		if s.attr&attrShown != 0 {
			switch {
			case len(parts) == 0 || at < parts[0].From || at == 0:
				out = append(out, s)
			case s.text != dottedCircle:
				held = append(held, s)
			}
			continue
		}
		end, from := at+len(s.text), at
		for len(parts) > 0 && parts[0].From < end {
			p := parts[0]
			if p.From > from {
				out = append(out, span{s.text[from-at : p.From-at], s.attr})
			}
			if p.From >= at { // it starts in this span
				out = append(out, span{p.ASCII.String(), s.attr})
			}
			if p.To > end {
				from = end
				break
			}
			out, held, parts = append(out, held...), nil, parts[1:]
			from = p.To
		}
		if from < end {
			out = append(out, span{s.text[from-at:], s.attr})
		}
		at = end
	}
	return append(out, held...)
}

// dottedCircle is the ◌ that sanitize gives a mark as its base.
const dottedCircle = "\u25CC"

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
// is sanitize.URL(raw). It is never a link's text, also where an image in one
// draws it (M3.10l, B1).
func (o Options) bracketURL(l sanitize.Link, raw string, a attr) []span {
	out := append([]span{{"<", a | attrMark}}, o.urlText(l, raw, a&^attrLink)...)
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
// by o.line, so that what the sanitizer removes from it shows, its host
// changed as sanitize.URL changes it (rehost), its kept text sanitize.URL's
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
	if o.links != nil {
		*o.links = append(*o.links, Found{Link: l}) // every URL drawn comes here (Links)
	}
	if a&attrLink == 0 || o.noTarget { // the text of a link to elsewhere is no terminal link (M3.10l, B1)
		a |= o.address(l)
	}
	if o.labels.has(l) {
		// The address stays in the span until relabel: what reads and
		// measures a link's drawing does so with the address (B5).
		return []span{{l.Text().String(), a&^attrLink | attrURL | attrLabel}}
	}
	if o.Placeholders && !l.CanOpen() && !l.Suspicious() {
		return rehost(o.line(raw, urlAttr(l, a)), l)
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

// address numbers the drawn address l in o.Addresses, as the attribute its
// spans add; 0 without them.
func (o Options) address(l sanitize.Link) attr {
	if o.Addresses == nil {
		return 0
	}
	*o.Addresses = append(*o.Addresses, &l)
	return attr(len(*o.Addresses)) << addrShift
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
// `~` or `(`). Each match is drawn as sanitize.RunURL gives it, so a
// look-alike host shows as punycode in every format (design §9.3); with
// o.Placeholders, with the placeholders of what was removed added (urlText).
var textURL = regexp.MustCompile(`\b(?:` + urlScheme + `|www\.)` + urlRest)

// textWWW finds a `www.` in any case: one in capitals starts no URL, but names
// a host (textURLs).
var textWWW = regexp.MustCompile(`\b[wW]{3}\.`)

// textApron finds what may be an Apron link's `apron:` form in running text
// (apronRanges).
var textApron = regexp.MustCompile(`[aA][pP][rR][oO][nN]:\?` + urlRest)

// apronRanges is where the `apron:` links of text are: as sanitize.CutApron
// reads one, where nothing before it makes it the end of another address or
// word (web+apron:?, x-apron:?, /apron:?). They stay as written, their server
// too (design §9.3).
func apronRanges(text string) [][]int {
	var out [][]int
	for _, m := range textApron.FindAllStringIndex(text, -1) {
		r, _ := utf8.DecodeLastRuneInString(text[:m[0]])
		in := m[0] > 0 && (unicode.In(r, unicode.L, unicode.M, unicode.N) || strings.ContainsRune("_+-.:/\\?#=&@%", r))
		if _, ok := sanitize.CutApron(text[m[0]:m[1]]); ok && !in {
			out = append(out, m)
		}
	}
	return out
}

// The parts of textURL that pasteURL and bareURL share: how a URL starts, in
// any case (no (?i), by which ſ would be an s), and what runs to its end: a
// form feed too, which sanitize removes as it does a BEL.
const (
	urlScheme = `(?:[hH][tT][tT][pP][sS]?|[fF][tT][pP])://`
	urlRest   = `[^\t\n\r <>"'` + "`" + `]+`
)

// pasteURL is textURL for text that is pasted elsewhere (pasteURLs): another
// program also takes a www. in capitals, or a scheme right after a letter, as
// a URL's start, and goldmark's linkify a www. right after a _, which is then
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

// urlMatch is a URL in running text, raw[from:to], or with host, text there
// to draw as host: the ASCII form of a look-alike host that is part of no URL.
// glued is a URL right after an escape sequence whose last byte is a letter, a
// digit or _ (a CSI's final byte): it is drawn as a URL, so its host shows, but
// without the URL style and with no label (TestMarkdownEscapeURLs). `o` lists
// and opens it as any other, so it is a terminal link too (M3.10l, B1).
type urlMatch struct {
	from, to int
	host     string
	glued    bool
}

// textURLs is the URLs of raw (textURL) outside its escape sequences, and the
// look-alike hosts outside the URLs (sanitize.Hosts), in order and apart.
// sanitize removes each sequence whole (one ␛), and what it held is not drawn.
// A URL that runs into a sequence is no URL, but its hosts are found as a
// URL's, up to it; the text after a sequence is searched afresh, so a URL
// there is found whatever came before the sequence (design §9.1). a is the
// text's attribute (wwwStart). The work is linear in raw.
func textURLs(raw string, a attr) []urlMatch {
	var out []urlMatch
	run := func(from, to int, last bool) {
		text := raw[:to]
		aprons := apronRanges(text[from:])
		base := from
		hosts := func(lo, hi int, in sanitize.HostsIn) {
			for _, h := range sanitize.Hosts(text[lo:hi], in) {
				for len(aprons) > 0 && base+aprons[0][1] <= lo+h.From {
					aprons = aprons[1:]
				}
				if len(aprons) == 0 || base+aprons[0][0] > lo+h.From {
					out = append(out, urlMatch{from: lo + h.From, to: lo + h.To, host: h.ASCII.String()})
				}
			}
		}
		// between finds the hosts of text[lo:hi], which holds no URL.
		between := func(lo, hi int) {
			in, at := sanitize.Run, lo
			for _, w := range textWWW.FindAllStringIndex(text[lo:hi], -1) {
				if i := lo + w[0]; text[i:i+len("www")] != "www" && wwwStart(raw, i, a) {
					hosts(at, i, in)
					in, at = sanitize.WWWInRun, i
				}
			}
			hosts(at, hi, in)
		}
		done := from // the hosts before it are found
		for _, m := range textURL.FindAllStringIndex(text[from:], -1) {
			lo, hi := base+m[0], base+m[1]
			if raw[lo] == 'w' && !wwwStart(raw, lo, a) {
				continue
			}
			isURL := last || hi < to
			if isURL {
				hi = lo + trimURL(raw[lo:hi])
			}
			if hi <= lo {
				continue
			}
			between(done, lo)
			if isURL {
				out = append(out, urlMatch{from: lo, to: hi, glued: lo == base && base > 0 && isASCIIIDChar(raw[base-1])})
			} else {
				hosts(lo, hi, sanitize.URLInRun)
			}
			done = hi
		}
		between(done, to)
	}
	from := 0
	for _, e := range sanitize.EscapeRanges(raw) {
		run(from, e[0], false)
		from = e[1]
	}
	run(from, len(raw), true)
	return out
}

// textSpans sanitizes raw text (o.block) and draws each URL in it as
// sanitize.RunURL gives it, and each look-alike host outside them in ASCII
// (textURLs). The work is linear in the length of raw.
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
	raw = o.expand(raw)
	found := raw // what the URLs are found in, as long as raw
	if o.refCR {
		// Before unhold a \r is a reference's (&#13;): no line end, but a
		// character that is removed, as \x0e is.
		found = strings.ReplaceAll(raw, "\r", "\x0e")
	}
	raw, found = o.unhold(raw), o.unhold(found)
	marks := o.men.find(raw, before, after) // M3.3a3: mentions and roles, never inside a URL
	var out []span
	last := 0
	for _, m := range textURLs(found, a) {
		if m.from > last {
			// A mention that runs into a URL, or a host that changes, is
			// plain text (segment): the ID it named is not what is drawn.
			var sp []span
			sp, _ = o.segment(prev, raw, last, m.from, a, marks)
			out = append(out, sp...)
		}
		last = m.to
		if m.host != "" {
			sp := []span{{m.host, a}}
			prev = tailCluster(sp, "")
			out = append(append(out, sp...), o.removedFrom(raw[m.from:m.to], a)...)
			continue
		}
		prev = ""
		u := raw[m.from:m.to]
		if strings.HasPrefix(u, "www.") {
			u = "http://" + u
		}
		uo := o
		if m.glued {
			uo.labels = nil // drawn as text: no label either (B2)
		}
		sp := uo.url(sanitize.RunURL(u), u, a)
		if m.glued {
			for i := range sp {
				sp[i].attr &^= attrURL
			}
		}
		out = append(out, sp...)
	}
	if last < len(raw) {
		var sp []span
		sp, prev = o.segment(prev, raw, last, len(raw), a, marks)
		out = append(out, sp...)
	}
	return out, prev
}

// removedFrom is what the view shows as removed from raw, part of a host
// drawn in ASCII; nil without o.Placeholders. The ◌ before a mark is left out,
// the mark being gone.
func (o Options) removedFrom(raw string, a attr) []span {
	if !o.Placeholders {
		return nil
	}
	var out []span
	for _, s := range o.block(raw, a) {
		if s.attr&attrShown != 0 && s.text != dottedCircle {
			out = append(out, s)
		}
	}
	return out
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
// (me@www.example.com, /var/www.old) it is text, and no scheme is added. The
// view's text still has its \r, which the pane reads as a line end.
func wwwStart(raw string, i int, a attr) bool {
	if a&attrLink != 0 {
		return false
	}
	if i == 0 {
		return true
	}
	return strings.ContainsRune(" \t\n\r(*~", rune(raw[i-1]))
}

// closingMarks are the marks a URL in running text does not end in, each with
// the marks that open it (design §9.3): `)` and `]`, and outside ASCII the
// quotes and brackets listed there and the `…`, which nothing opens. A mark may
// open one quote and close another: `“` closes a German one, `«` an inward one.
var closingMarks = map[rune]string{
	')': "(", ']': "[",
	'\u201d': "\u201c\u201e", '\u2019': "\u2018\u201a",
	'\u201c': "\u201e", '\u2018': "\u201a",
	'\u00bb': "\u00ab", '\u00ab': "\u00bb",
	'\u203a': "\u2039", '\u2039': "\u203a",
	'\u301e': "\u301d", '\u301f': "\u301d",
	'\uff09': "\uff08", '\uff3d': "\uff3b", '\uff5d': "\uff5b", '\uff63': "\uff62",
	'\u3009': "\u3008", '\u300b': "\u300a", '\u300d': "\u300c", '\u300f': "\u300e", '\u3011': "\u3010",
	'\u3015': "\u3014", '\u3017': "\u3016", '\u3019': "\u3018", '\u301b': "\u301a",
	'\u2026': "",
}

// closingQuotes are the quotes among closingMarks. Swedish and Finnish open and
// close with the same one (`”Heroes”`).
const closingQuotes = "\u201d\u2019\u201c\u2018\u00bb\u00ab\u203a\u2039\u301e\u301f"

// noBreakSpaces are the spaces French puts inside its quotes.
const noBreakSpaces = "\u00a0\u202f"

// trimURL is the length of u without the trailing punctuation that ends a
// sentence or closes a quote, and without a closing bracket or quote
// (closingMarks) that has no opening one in u, as GFM's autolink extension
// does for `)`; a quote also stays while u, as trimmed so far, holds an even
// number of it and none of its opening marks. The no-break spaces right before
// a mark outside ASCII that is dropped go with it (design §9.3). The marks are
// counted once, so the work is linear.
func trimURL(u string) int { return trimEnd(u, false) }

// trimEnd is trimURL; with refs, for a URL in markdown's source, a character
// reference at the end is not cut in two: a named one (`&amp;`) goes whole and
// a numeric one stays, as linkify has them.
func trimEnd(u string, refs bool) int {
	var count map[rune]int // of the punctuation in u[:n], once it is needed
	n := len(u)
	for n > 0 {
		r, size := utf8.DecodeLastRuneInString(u[:n])
		switch r {
		case '?', '!', '.', ',', ':', '*', '_', '~', '\'', '"':
		case ';':
			if !refs {
				break
			}
			// The longest reference has 33 bytes; looking no further back
			// keeps the work linear.
			from := max(0, n-34)
			amp := strings.LastIndexByte(u[from:n], '&')
			if amp < 0 {
				break
			}
			ref := u[from+amp : n]
			if _, l := reference([]byte(ref)); l != len(ref) {
				break // no reference, only the `;` goes
			}
			if ref[1] == '#' {
				return n
			}
			size = len(ref)
		default:
			openers, ok := closingMarks[r]
			if !ok {
				return n
			}
			if openers == "" {
				break
			}
			if count == nil {
				count = map[rune]int{}
				for _, c := range u[:n] {
					if unicode.IsPunct(c) {
						count[c]++
					}
				}
			}
			opens := 0
			for _, c := range openers {
				opens += count[c]
			}
			if count[r] <= opens {
				return n
			}
			if opens == 0 && count[r]%2 == 0 && strings.ContainsRune(closingQuotes, r) {
				return n // pairs of the same quote
			}
		}
		if count != nil {
			count[r]--
		}
		n -= size
		if _, ok := closingMarks[r]; ok && r >= utf8.RuneSelf {
			n = len(strings.TrimRight(u[:n], noBreakSpaces))
		}
	}
	return n
}
