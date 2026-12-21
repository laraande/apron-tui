package render

import (
	"bytes"
	"maps"
	"regexp"
	"sort"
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
	o     Options
	// prev is the last cluster of the server's text drawn just before the
	// next inline, on the same line, or "" where a glyph of ours, a line
	// start or a line end comes before it. A mark or joiner that starts
	// the next piece joins prev instead of getting a U+25CC (design §9.1
	// step 6; S-L8): see Options.blockAfter.
	prev string
}

// markdown renders CommonMark text in o.Width cells; the first line starts
// with first and every other line with rest.
func markdown(src string, o Options, first, rest []span) []Line {
	if !o.Placeholders { // which show a sequence's own bytes, and all after it
		o.esc = o.esc.closed()
	}
	r := &mdRenderer{src: []byte(src), g: o.glyphs(), width: o.width(), o: o}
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
		r.prev = ""
		return wrap(r.inlines(n, 0), r.width, first, rest, wordWrap)
	case *ast.Heading:
		r.prev = "" // the "# " mark comes first
		runs := []span{{strings.Repeat("#", n.Level) + " ", attrMark | attrHeading}}
		runs = append(runs, r.inlines(n, attrHeading)...)
		return wrap(runs, r.width, first, rest, wordWrap)
	case *ast.ThematicBreak:
		pre := fitPrefix(first, r.width)
		count := (r.width - spansWidth(pre)) / spansWidth([]span{{r.g.rule, 0}})
		return []Line{{spans: append(clone(pre), span{strings.Repeat(r.g.rule, count), attrMark})}}
	case *ast.FencedCodeBlock:
		fence := "```"
		runs := []span{{fence, attrMark | attrCode}}
		if n.Info != nil {
			// The info string is body text: with o.Placeholders what the
			// sanitizer removes from it shows too (B3).
			runs = append(runs, r.o.line(string(n.Info.Value(r.src)), attrMark|attrCode)...)
		}
		out := wrap(runs, r.width, first, rest, charWrap)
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
		return wrap(r.rawLines(n), r.width, first, rest, wordWrap)
	}
}

func (r *mdRenderer) codeLines(n ast.Node, indent string, rest []span) []Line {
	var out []Line
	lines := n.Lines()
	for i := 0; i < lines.Len(); i++ {
		seg := lines.At(i)
		line := strings.TrimSuffix(string(seg.Value(r.src)), "\n")
		if !r.o.Placeholders {
			line = strings.TrimSuffix(line, "\r")
		}
		// A tab that the parser split keeps its remaining columns as padding.
		line = strings.Repeat(" ", seg.Padding) + line
		runs := append([]span{{indent, attrCode}}, r.o.block(line, attrCode)...)
		out = append(out, wrap(runs, r.width, rest, rest, charWrap)...)
	}
	return out
}

func (r *mdRenderer) rawLines(n ast.Node) []span {
	var b strings.Builder
	lines := n.Lines()
	for i := 0; i < lines.Len(); i++ {
		seg := lines.At(i)
		b.Write(seg.Value(r.src))
	}
	return r.o.block(strings.TrimRight(b.String(), "\n"), 0)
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
			r.prev = ""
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
	var first, last ast.Node // the run's text nodes
	flush := func() {
		if text.Len() > 0 {
			var sp []span
			before, after := r.around(first, last)
			sp, r.prev = textSpansNear(text.String(), a, r.o, r.prev, before, after)
			out = append(out, sp...)
			text.Reset()
		}
		first = nil
	}
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		// A URL autolink that holds an escape is no URL (F3): its text
		// joins the run, so its mentions are read with the whole run, as
		// plain text reads them (an ID runs on through the `.` or `_`
		// that linkify cut off the URL).
		if al, ok := c.(*ast.AutoLink); ok && al.AutoLinkType != ast.AutoLinkEmail {
			if lt, ok := r.markedAutoLink(al); ok {
				if first == nil {
					first = c
				}
				last = c
				text.WriteString(lt)
				continue
			}
		}
		t, ok := c.(*ast.Text)
		if !ok {
			flush()
			out = append(out, r.inline(c, a)...)
			continue
		}
		if first == nil {
			first = c
		}
		last = c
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
			r.prev = "" // a mark never joins across a line end
		}
	}
	flush()
	return out
}

// around is the drawn characters just before the text nodes first to last
// and just after them, 0 for none, across the inline nodes around them
// (M3.3a3 B2): `@bob**by**` is drawn `@bobby`, and its mentions are read
// as the drawn text has them. Our own marks count as drawn (a code span's
// tick, a strikethrough's ~~, the bracket of a link's URL).
func (r *mdRenderer) around(first, last ast.Node) (before, after rune) {
	if first == nil {
		return 0, 0
	}
	before = r.beside(first, true)
	if t, ok := last.(*ast.Text); ok && (t.SoftLineBreak() || t.HardLineBreak()) {
		return before, '\n'
	}
	return before, r.beside(last, false)
}

// beside is the drawn character before n (back) or after it, 0 for none:
// its siblings' edges, then its inline parent's, up to the block.
func (r *mdRenderer) beside(n ast.Node, back bool) rune {
	for {
		s := n.NextSibling()
		if back {
			s = n.PreviousSibling()
		}
		for ; s != nil; s = sibling(s, back) {
			if c, ok := r.edge(s, back); ok {
				return c
			}
		}
		p := n.Parent()
		if p == nil || p.Type() != ast.TypeInline {
			return 0
		}
		switch p := p.(type) {
		case *east.Strikethrough:
			return '~'
		case *ast.Image:
			return ' '
		case *ast.Link:
			if !back && len(p.Destination) > 0 {
				return ' '
			}
		}
		n = p
	}
}

func sibling(n ast.Node, back bool) ast.Node {
	if back {
		return n.PreviousSibling()
	}
	return n.NextSibling()
}

// edge is the last drawn character of n (last) or its first, and whether
// it draws any.
func (r *mdRenderer) edge(n ast.Node, last bool) (rune, bool) {
	ends := func(s string) (rune, bool) {
		if s == "" {
			return 0, false
		}
		var c rune
		if last {
			c, _ = utf8.DecodeLastRuneInString(s)
		} else {
			c, _ = utf8.DecodeRuneInString(s)
		}
		if r.o.esc != nil && c == r.o.esc.r {
			c = 0x1b // a marker is drawn as its escape sequence is
		}
		return c, true
	}
	switch n := n.(type) {
	case *ast.Text:
		brk := n.SoftLineBreak() || n.HardLineBreak()
		if last && brk {
			return '\n', true
		}
		v := n.Segment.Value(r.src)
		s := string(v)
		if !n.IsRaw() {
			s = unescape(v)
		}
		if c, ok := ends(s); ok {
			return c, true
		}
		if brk {
			return '\n', true
		}
		return 0, false
	case *ast.String:
		return ends(string(n.Value))
	case *ast.CodeSpan:
		return '`', true
	case *east.Strikethrough:
		return '~', true
	case *ast.Image:
		return ' ', true
	case *ast.AutoLink:
		if t, ok := r.markedAutoLink(n); ok {
			return ends(t)
		}
		return ends(string(n.Label(r.src)))
	case *ast.Link:
		if len(n.Destination) > 0 {
			// What link() draws (linkForm): the label then `<url>`, the URL
			// alone when the label is the URL, `<url>` for an empty label.
			// The label's own first character is its children's.
			label := sanitize.Block(r.o.expand(r.label(n))).String()
			dest := r.o.restore(unescape(n.Destination))
			if last || linkForm(label, sanitize.URL(dest), dest) != linkLabel {
				var b strings.Builder
				for _, sp := range link([]span{{label, 0}}, unescape(n.Destination), 0, r.o) {
					b.WriteString(sp.text)
				}
				return ends(b.String())
			}
		}
	}
	c := n.FirstChild()
	if last {
		c = n.LastChild()
	}
	for ; c != nil; c = sibling(c, last) {
		if x, ok := r.edge(c, last); ok {
			return x, true
		}
	}
	return 0, false
}

// label is the text of a link's label, as inline draws its text nodes, code
// spans and strikethroughs: what edge compares with the URL, as link() does
// with the drawn label.
func (r *mdRenderer) label(n ast.Node) string {
	var b strings.Builder
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if c == n {
			return ast.WalkContinue, nil
		}
		if !entering {
			// What inline draws after a strikethrough's children.
			if _, ok := c.(*east.Strikethrough); ok {
				b.WriteString("~~")
			}
			return ast.WalkContinue, nil
		}
		switch c := c.(type) {
		case *east.Strikethrough:
			b.WriteString("~~")
		case *ast.CodeSpan:
			// The ticks and the code, as inline draws them (link() keeps
			// both in the label it compares with the URL).
			b.WriteString("`" + codeText(c, r.src) + "`")
			return ast.WalkSkipChildren, nil
		case *ast.Text:
			v := c.Segment.Value(r.src)
			if c.IsRaw() {
				b.Write(v)
			} else {
				b.WriteString(unescape(v))
			}
		case *ast.String:
			b.Write(c.Value)
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}

// codeText is the text of the code span n, each line end in it a space
// (CommonMark 6.1).
func codeText(n *ast.CodeSpan, src []byte) string {
	var b strings.Builder
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if t, ok := c.(*ast.Text); ok {
			b.Write(t.Segment.Value(src))
		} else if s, ok := c.(*ast.String); ok {
			b.Write(s.Value)
		}
	}
	return strings.ReplaceAll(b.String(), "\n", " ")
}

// closed is em with each sequence that is open where it ends (a lone ESC, a
// control string with no terminator, a CSI or an nF escape with no final
// byte) as a whole one, which sanitize draws as the same one ␛. Markdown
// can draw what ended an open one in the source as something else: a line
// end in code as a space, `&#10;` in code or a URL as written. Put back
// open, the sequence would then take in the text after it (design §9.1).
func (em *escMarks) closed() *escMarks {
	if em == nil {
		return nil
	}
	seqs := make([]string, len(em.seqs))
	for i, q := range em.seqs {
		// `~` goes on or ends every open sequence.
		if sanitize.EscapeLen(q+"~", 0) != len(q) {
			q = "\x1b[m"
		}
		seqs[i] = q
	}
	return &escMarks{r: em.r, seqs: seqs}
}

func (r *mdRenderer) inline(n ast.Node, a attr) []span {
	switch n := n.(type) {
	case *ast.String:
		var sp []span
		sp, r.prev = r.o.blockAfter(r.prev, string(n.Value), a)
		return sp
	case *ast.CodeSpan:
		r.prev = "" // our tick comes before and after the code
		defer func() { r.prev = "" }()
		tick := span{"`", a | attrMark | attrCode}
		return append(append([]span{tick}, r.o.block(codeText(n, r.src), a|attrCode)...), tick)
	case *ast.Emphasis:
		if n.Level >= 2 {
			return r.inlines(n, a|attrBold)
		}
		return r.inlines(n, a|attrItalic)
	case *east.Strikethrough:
		mark := span{"~~", a | attrMark}
		r.prev = ""
		defer func() { r.prev = "" }()
		return append(append([]span{mark}, r.inlines(n, a|attrStrike)...), mark)
	case *ast.Link:
		text := r.inlines(n, a|attrLink)
		if len(n.Destination) > 0 {
			r.prev = "" // the URL or its bracket follows
		}
		return link(text, unescape(n.Destination), a, r.o)
	case *ast.AutoLink:
		if n.AutoLinkType == ast.AutoLinkEmail {
			var sp []span
			sp, r.prev = r.o.blockAfter(r.prev, string(n.Label(r.src)), a)
			return sp
		}
		r.prev = ""
		// One that holds a marker never comes here: inlines writes its
		// text into the text run (markedAutoLink).
		u := r.o.restore(string(n.URL(r.src)))
		return r.o.url(sanitize.URL(u), u, a)
	case *ast.Image:
		r.prev = ""
		defer func() { r.prev = "" }()
		alt := []span{{"[image: ", a | attrMark}}
		alt = append(alt, r.inlines(n, a)...)
		alt = append(alt, span{"]", a | attrMark})
		if len(n.Destination) == 0 {
			return alt
		}
		// goldmark keeps a destination's escapes and references; its HTML
		// writer resolves them, so this does too (CommonMark 6.1, 6.2).
		dest := r.o.restore(unescape(n.Destination))
		return append(append(alt, span{" ", a}), r.o.bracketURL(sanitize.URL(dest), dest, a)...)
	default:
		if n.HasChildren() {
			return r.inlines(n, a)
		}
		return nil
	}
}

// markedAutoLink is the text of a URL autolink that holds a marker, and
// whether it holds one (F3): a URL that holds an escape sequence is no
// URL, as in plain text, so inlines writes it into the text run as the
// text it is, with the brackets of an angle-bracket autolink. edge reads
// its ends from the same text.
func (r *mdRenderer) markedAutoLink(n *ast.AutoLink) (string, bool) {
	label := n.Label(r.src)
	if !r.o.hasMark(string(label)) {
		return "", false
	}
	// The label is r.src[off:off+len(label)] (goldmark's segment); a URL
	// that linkify found never starts after a `<` (its triggers are a
	// space, a line's start, `*`, `_`, `~` and `(`), so a `<` before it is
	// an angle-bracket autolink's.
	off := cap(r.src) - cap(label)
	if len(label) > 0 && off > 0 && off+len(label) < len(r.src) && &r.src[off] == &label[0] &&
		r.src[off-1] == '<' && r.src[off+len(label)] == '>' {
		return "<" + string(label) + ">", true
	}
	return string(label), true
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
		case backslashEscape(v, i):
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
// placeholder (B3). s is at most MaxMarkdownBytes, too short to hold all
// 6400 private-use runes, so one is always free.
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

// markEscapes readies markdown s for goldmark: each escape sequence of s
// (escapeSpans: sanitize.EscapeRanges of controlView's view, mapped back to
// s) becomes a marker of plain characters that markdown can neither start,
// end nor split an element in (F1): a private-use rune that s holds
// neither as itself nor as a character reference, the sequence's number,
// and the rune again. Text drawn from the parse has the sequences put back
// (Options.restore), so they are drawn as plain text draws them: one ␛,
// nothing inside styled. s with its line ends normalized is at most
// MaxMarkdownBytes (bodyText); s itself is at most twice that, with
// Options.Placeholders, which keeps each \r\n.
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
// sanitize.EscapeLen ends it in controlView's view of s.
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
// (design §9.1). With no control reference read, these are
// sanitize.EscapeRanges of s.
func escapeSpans(s string) []escSpan {
	out, _ := scanEscapes(s)
	return out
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
		all  = newViewCursor(view)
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
	u := &unreadView{offs: offs, lastTerm: -1, nl: newViewCursor(view)}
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
// (sanitize.StringLen), at a \n before t.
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

// viewCursor finds the next control string terminator and the next \n in
// a view at or after an index. Each remembers its last answer, so queries
// at indexes that only grow read the view once in all.
type viewCursor struct {
	s              string
	termFrom, term int // s[termFrom:term] holds no terminator; s[term] is one, or term is len(s); term < 0 before the first query
	nlFrom, nl     int // the same for \n
	work           int // the bytes read
}

func newViewCursor(s string) viewCursor {
	return viewCursor{s: s, term: -1, nl: -1}
}

// stringEnd is where a control string whose body starts at the view's
// byte b ends (sanitize.StringLen), and the index of its terminator, or -1
// when it ends at a \n or the end of the view.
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

// newline is the index of the first \n at or after the view's byte i, or
// len of the view.
func (c *viewCursor) newline(i int) int {
	if c.nl < 0 || i < c.nlFrom || i > c.nl {
		c.nlFrom, c.nl = i, len(c.s)
		if k := strings.IndexByte(c.s[i:], '\n'); k >= 0 {
			c.nl = i + k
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

// expand puts the escape sequences back where markEscapes put markers.
func (o Options) expand(s string) string {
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
		b.WriteString(o.esc.seqs[n])
		s = rest[j+len(mk):]
	}
	b.WriteString(s)
	return b.String()
}

// hasMark reports whether s holds a marker of markEscapes.
func (o Options) hasMark(s string) bool {
	return o.esc != nil && strings.ContainsRune(s, o.esc.r)
}

// restore swaps the stand-ins of hold back for the \r and NUL they stand
// for; with none, s is returned as it is.
func (o Options) restore(s string) string {
	s = o.expand(s)
	if o.held.cr != 0 {
		s = strings.ReplaceAll(s, string(o.held.cr), "\r")
	}
	if o.held.nul != 0 {
		s = strings.ReplaceAll(s, string(o.held.nul), "\x00")
	}
	return s
}
