package render

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Priorities of goldmark's raw HTML parsers in DefaultBlockParsers and
// DefaultInlineParsers. They are left out, so `<b>` is ordinary text
// (§3.5.2 "Clients MUST disable raw HTML"; design §10.1).
// TestNoRawHTML fails if goldmark renumbers them.
const (
	htmlBlockPriority  = 900
	rawHTMLPriority    = 400
	maxNesting         = 16 // block quotes and lists deeper than this add no prefix
	replySourceLimit   = 1024
	replyRenderedWidth = 1024
)

var md = newMarkdown()

func newMarkdown() goldmark.Markdown {
	var blocks, inlines []util.PrioritizedValue
	for _, p := range parser.DefaultBlockParsers() {
		if p.Priority != htmlBlockPriority {
			blocks = append(blocks, p)
		}
	}
	for _, p := range parser.DefaultInlineParsers() {
		if p.Priority != rawHTMLPriority {
			inlines = append(inlines, p)
		}
	}
	p := parser.NewParser(
		parser.WithBlockParsers(blocks...),
		parser.WithInlineParsers(inlines...),
		parser.WithParagraphTransformers(parser.DefaultParagraphTransformers()...),
	)
	// GFM tables and strikethrough (design §10.1; §3.5.2 "MAY render common
	// extensions"). Linkify makes a bare URL a link, so it is drawn as
	// sanitize.URL gives it (punycode host), like any other URL (design §9.3).
	return goldmark.New(
		goldmark.WithParser(p),
		goldmark.WithExtensions(extension.Table, extension.Strikethrough, extension.NewLinkify(
			extension.WithLinkifyURLRegexp(bareURL),
			extension.WithLinkifyWWWRegexp(bareWWW),
		)),
	)
}

// goldmark's own linkify patterns accept only ASCII hosts, so a bare
// https://exаmple.com with a Cyrillic а stayed text and was drawn as
// written. These take any non-space run; sanitize.URL decides what it is,
// and shows a non-ASCII host as punycode (design §9.3). The linkify parser
// drops trailing punctuation itself.
var (
	bareURL = regexp.MustCompile(`^(?:https?|ftp)://[^\s<>"'` + "`" + `]+`)
	bareWWW = regexp.MustCompile(`^www\.[^\s<>"'` + "`" + `]+`)
)

type mdRenderer struct {
	src   []byte
	g     *glyphs
	width int
}

// markdown renders CommonMark text in o.Width cells; the first line starts
// with first and every other line with rest.
func markdown(src string, o Options, first, rest []span) []Line {
	r := &mdRenderer{src: []byte(src), g: o.glyphs(), width: o.width()}
	doc := md.Parser().Parse(text.NewReader(r.src))
	lines := r.blocks(doc, first, rest, false, 0)
	if len(lines) == 0 {
		return []Line{blank(first, r.width)}
	}
	return lines
}

// blocks renders the block children of n. Blocks are separated by a blank
// line, except in a tight list.
func (r *mdRenderer) blocks(n ast.Node, first, rest []span, tight bool, depth int) []Line {
	var out []Line
	pre := first
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		// A link reference definition is not drawn (design §9.3).
		if c.Kind() == ast.KindLinkReferenceDefinition {
			continue
		}
		if len(out) > 0 && !tight {
			out = append(out, blank(rest, r.width))
		}
		out = append(out, r.block(c, pre, rest, depth)...)
		pre = rest
	}
	return out
}

func (r *mdRenderer) block(n ast.Node, first, rest []span, depth int) []Line {
	switch n := n.(type) {
	case *ast.Paragraph, *ast.TextBlock:
		return wrap(r.inlines(n, 0), r.width, first, rest, wordWrap)
	case *ast.Heading:
		runs := []span{{strings.Repeat("#", n.Level) + " ", attrMark | attrHeading}}
		runs = append(runs, r.inlines(n, attrHeading)...)
		return wrap(runs, r.width, first, rest, wordWrap)
	case *ast.ThematicBreak:
		pre := fitPrefix(first, r.width)
		count := (r.width - spansWidth(pre)) / spansWidth([]span{{r.g.rule, 0}})
		return []Line{{spans: append(clone(pre), span{strings.Repeat(r.g.rule, count), attrMark})}}
	case *ast.FencedCodeBlock:
		fence := "```"
		var info string
		if n.Info != nil {
			info = sanitize.Line(string(n.Info.Value(r.src))).String()
		}
		out := wrap([]span{{fence + info, attrMark | attrCode}}, r.width, first, rest, charWrap)
		out = append(out, r.codeLines(n, "", rest)...)
		return append(out, wrap([]span{{fence, attrMark | attrCode}}, r.width, rest, rest, charWrap)...)
	case *ast.CodeBlock:
		// An indented code block keeps its indent: it has no fence to show.
		lines := r.codeLines(n, "    ", rest)
		if len(lines) > 0 {
			lines[0] = relead(lines[0], rest, first, r.width)
		}
		return lines
	case *ast.Blockquote:
		f, rs := first, rest
		if depth < maxNesting {
			q := span{r.g.quote, attrMark}
			f, rs = with(first, q), with(rest, q)
		}
		return r.blocks(n, f, rs, false, depth+1)
	case *ast.List:
		return r.list(n, first, rest, depth)
	case *east.Table:
		return r.table(n, first, rest)
	default:
		if n.HasChildren() && n.Type() == ast.TypeBlock && n.FirstChild().Type() == ast.TypeBlock {
			return r.blocks(n, first, rest, false, depth+1)
		}
		// Raw lines of a block this renderer does not know, as text.
		return wrap([]span{{r.rawLines(n), 0}}, r.width, first, rest, wordWrap)
	}
}

func (r *mdRenderer) codeLines(n ast.Node, indent string, rest []span) []Line {
	var out []Line
	lines := n.Lines()
	for i := 0; i < lines.Len(); i++ {
		seg := lines.At(i)
		line := strings.TrimSuffix(string(seg.Value(r.src)), "\n")
		line = strings.TrimSuffix(line, "\r")
		// A tab that the parser split keeps its remaining columns as padding.
		line = strings.Repeat(" ", seg.Padding) + line
		t := sanitize.Block(line).String()
		out = append(out, wrap([]span{{indent + t, attrCode}}, r.width, rest, rest, charWrap)...)
	}
	return out
}

func (r *mdRenderer) rawLines(n ast.Node) string {
	var b strings.Builder
	lines := n.Lines()
	for i := 0; i < lines.Len(); i++ {
		seg := lines.At(i)
		b.Write(seg.Value(r.src))
	}
	return sanitize.Block(strings.TrimRight(b.String(), "\n")).String()
}

func (r *mdRenderer) list(n *ast.List, first, rest []span, depth int) []Line {
	var out []Line
	pre := first
	num := n.Start
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if c != n.FirstChild() && !n.IsTight {
			out = append(out, blank(rest, r.width))
		}
		marker := r.g.bullet
		if n.IsOrdered() {
			marker = strconv.Itoa(num) + string(n.Marker) + " "
			num++
		}
		f, rs := pre, rest
		if depth < maxNesting {
			f = with(pre, span{marker, attrMark})
			rs = with(rest, span{strings.Repeat(" ", utf8.RuneCountInString(marker)), 0})
		}
		if !c.HasChildren() {
			out = append(out, blank(f, r.width))
		} else {
			out = append(out, r.blocks(c, f, rs, n.IsTight, depth+1)...)
		}
		pre = rest
	}
	return out
}

// table draws a GFM table with columns that fit the width. A table with
// more columns than fit two cells each is drawn as one line per row, its
// cells separated by the column separator.
func (r *mdRenderer) table(n *east.Table, first, rest []span) []Line {
	var rows [][][]span
	header := -1
	for row := n.FirstChild(); row != nil; row = row.NextSibling() {
		a := attr(0)
		if _, ok := row.(*east.TableHeader); ok {
			a = attrBold
			header = len(rows)
		}
		var cells [][]span
		for cell := row.FirstChild(); cell != nil; cell = cell.NextSibling() {
			// Tabs are expanded before the cell is measured.
			cells = append(cells, expandTabs(r.inlines(cell, a)))
		}
		rows = append(rows, cells)
	}
	cols := 0
	for _, row := range rows {
		cols = max(cols, len(row))
	}
	if cols == 0 {
		return nil
	}
	sepW := spansWidth([]span{{r.g.tableSep, 0}})
	avail := r.width - spansWidth(fitPrefix(rest, r.width))
	widths := make([]int, cols)
	for _, row := range rows {
		for i, cell := range row {
			widths[i] = max(widths[i], spansWidth(cell))
		}
	}
	room := avail - sepW*(cols-1)
	if room < 2*cols {
		var out []Line
		pre := first
		for _, row := range rows {
			// goldmark pads every row to the header's columns; the empty
			// cells at the end are not drawn, so the output stays in
			// proportion to the input.
			for len(row) > 0 && spansWidth(row[len(row)-1]) == 0 {
				row = row[:len(row)-1]
			}
			var runs []span
			for i, cell := range row {
				if i > 0 {
					runs = append(runs, span{r.g.tableSep, attrMark})
				}
				runs = append(runs, cell...)
			}
			out = append(out, wrap(runs, r.width, pre, rest, wordWrap)...)
			pre = rest
		}
		return out
	}
	fitColumns(widths, room)

	var out []Line
	pre := first
	for ri, row := range rows {
		cellLines := make([][]Line, cols)
		height := 1
		for i := range cols {
			var cell []span
			if i < len(row) {
				cell = row[i]
			}
			cellLines[i] = wrap(cell, widths[i], nil, nil, wordWrap)
			height = max(height, len(cellLines[i]))
		}
		for k := range height {
			spans := clone(fitPrefix(pre, r.width))
			for i := range cols {
				if i > 0 {
					spans = append(spans, span{r.g.tableSep, attrMark})
				}
				var l Line
				if k < len(cellLines[i]) {
					l = cellLines[i][k]
				}
				spans = append(spans, l.spans...)
				if pad := widths[i] - l.Width(); pad > 0 && i < cols-1 {
					spans = append(spans, span{strings.Repeat(" ", pad), 0})
				}
			}
			out = append(out, Line{spans: spans})
			pre = rest
		}
		if ri == header {
			spans := clone(fitPrefix(rest, r.width))
			for i, w := range widths {
				if i > 0 {
					spans = append(spans, span{r.g.tableCross, attrMark})
				}
				spans = append(spans, span{strings.Repeat(r.g.tableRule, w), attrMark})
			}
			out = append(out, Line{spans: spans})
		}
	}
	return out
}

// fitColumns shrinks column widths to fit room cells in total, each column
// at least 2 cells: the narrow ones keep their width, the rest share what is
// left.
func fitColumns(widths []int, room int) {
	for i := range widths {
		widths[i] = max(widths[i], 2)
	}
	for {
		total := 0
		for _, w := range widths {
			total += w
		}
		if total <= room {
			return
		}
		// Shrink the widest column by one cell, until it fits. Columns are
		// few and room is a terminal width, so this loop is short.
		wi := 0
		for i, w := range widths {
			if w > widths[wi] {
				wi = i
			}
		}
		widths[wi]--
	}
}

// inlines renders the inline children of n as runs, each with a added.
// Adjacent text nodes are sanitized as one string, so a sequence that the
// parser split (`&#27;[2J` is two nodes) is removed whole, as it would be
// from the source.
func (r *mdRenderer) inlines(n ast.Node, a attr) []span {
	var out []span
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			out = append(out, textSpans(text.String(), a)...)
			text.Reset()
		}
	}
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		t, ok := c.(*ast.Text)
		if !ok {
			flush()
			out = append(out, r.inline(c, a)...)
			continue
		}
		v := t.Segment.Value(r.src)
		if t.IsRaw() {
			text.Write(v)
		} else {
			text.WriteString(unescape(v))
		}
		// §3.5.2: a soft line break is a hard break.
		if t.SoftLineBreak() || t.HardLineBreak() {
			flush()
			out = append(out, span{"\n", a})
		}
	}
	flush()
	return out
}

func (r *mdRenderer) inline(n ast.Node, a attr) []span {
	switch n := n.(type) {
	case *ast.String:
		return []span{{sanitize.Block(string(n.Value)).String(), a}}
	case *ast.CodeSpan:
		var b strings.Builder
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			if t, ok := c.(*ast.Text); ok {
				b.Write(t.Segment.Value(r.src))
			} else if s, ok := c.(*ast.String); ok {
				b.Write(s.Value)
			}
		}
		tick := span{"`", a | attrMark | attrCode}
		// CommonMark 6.1: a line ending inside a code span is a space.
		code := strings.ReplaceAll(b.String(), "\n", " ")
		return []span{tick, {sanitize.Block(code).String(), a | attrCode}, tick}
	case *ast.Emphasis:
		if n.Level >= 2 {
			return r.inlines(n, a|attrBold)
		}
		return r.inlines(n, a|attrItalic)
	case *east.Strikethrough:
		mark := span{"~~", a | attrMark}
		return append(append([]span{mark}, r.inlines(n, a|attrStrike)...), mark)
	case *ast.Link:
		return link(r.inlines(n, a|attrLink), unescape(n.Destination), a)
	case *ast.AutoLink:
		if n.AutoLinkType == ast.AutoLinkEmail {
			return []span{{sanitize.Block(string(n.Label(r.src))).String(), a}}
		}
		return url(sanitize.URL(string(n.URL(r.src))), a)
	case *ast.Image:
		alt := []span{{"[image: ", a | attrMark}}
		alt = append(alt, r.inlines(n, a)...)
		alt = append(alt, span{"]", a | attrMark})
		if len(n.Destination) == 0 {
			return alt
		}
		// goldmark keeps a destination's escapes and references; its HTML
		// writer resolves them, so this does too (CommonMark 6.1, 6.2).
		return append(append(alt, span{" ", a}), bracketURL(sanitize.URL(unescape(n.Destination)), a)...)
	default:
		if n.HasChildren() {
			return r.inlines(n, a)
		}
		return nil
	}
}

// unescape resolves backslash escapes and entity and numeric character
// references in a text node or a link destination in one pass from the left, as goldmark's HTML
// writer does (so `\&amp;` stays `&amp;`). The result goes through
// sanitize.Block next, so a reference to ESC is removed there (design §9.1).
func unescape(v []byte) string {
	var b strings.Builder
	b.Grow(len(v))
	for i := 0; i < len(v); i++ {
		c := v[i]
		switch {
		case c == '\\' && i+1 < len(v) && util.IsPunct(v[i+1]):
			b.WriteByte(v[i+1])
			i++
		case c == 0:
			b.WriteString("\uFFFD")
		case c == '&':
			if s, n := reference(v[i:]); n > 0 {
				b.WriteString(s)
				i += n - 1
				continue
			}
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// reference decodes the character reference at the start of v (`&#27;`,
// `&#x1b;`, `&amp;`), with the length it takes; 0 when there is none.
// A code point that is 0, a surrogate, or above U+10FFFF is U+FFFD
// (CommonMark 6.2).
func reference(v []byte) (string, int) {
	// The longest entity name has 31 bytes; looking no further keeps a text
	// full of '&' linear.
	end := bytes.IndexByte(v[:min(len(v), 34)], ';')
	if end < 2 {
		return "", 0
	}
	body := string(v[1:end])
	if body[0] != '#' {
		if e, ok := util.LookUpHTML5EntityByName(body); ok && isAlnum(body) {
			return string(e.Characters), end + 1
		}
		return "", 0
	}
	digits, base, maxLen := body[1:], 10, 7
	if digits != "" && (digits[0] == 'x' || digits[0] == 'X') {
		digits, base, maxLen = digits[1:], 16, 6
	}
	if digits == "" || len(digits) > maxLen {
		return "", 0
	}
	n, err := strconv.ParseUint(digits, base, 32)
	if err != nil {
		return "", 0
	}
	r := utf8.RuneError
	if n != 0 && n <= utf8.MaxRune && utf8.ValidRune(rune(n)) {
		r = rune(n)
	}
	return string(r), end + 1
}

func isAlnum(s string) bool {
	for i := 0; i < len(s); i++ {
		if !util.IsAlphaNumeric(s[i]) {
			return false
		}
	}
	return true
}

// blank is an empty line: the prefix without its trailing spaces.
func blank(rest []span, width int) Line {
	p := clone(fitPrefix(rest, width))
	for len(p) > 0 {
		last := &p[len(p)-1]
		last.text = strings.TrimRight(last.text, " ")
		if last.text != "" {
			break
		}
		p = p[:len(p)-1]
	}
	return Line{spans: p}
}

// relead replaces the prefix of a line rendered with prefix old by prefix
// first.
func relead(l Line, old, first []span, width int) Line {
	n := len(fitPrefix(old, width))
	return Line{spans: append(clone(fitPrefix(first, width)), l.spans[n:]...)}
}

func with(p []span, s span) []span { return append(clone(p), s) }

func clone(p []span) []span { return append([]span(nil), p...) }
