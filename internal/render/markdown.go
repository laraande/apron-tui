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
	inlines = append(inlines, util.Prioritized(newLinkify(), linkifyPriority))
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
		goldmark.WithExtensions(extension.Table, extension.Strikethrough),
	)
}

// linkifyPriority is the priority extension.Linkify gives its parser.
const linkifyPriority = 999

// linkify is goldmark's linkify parser, with a URL it found ended as one in
// plain text is (trimURL) where that drops a closing quote or bracket outside
// ASCII, or a `…`, which linkify leaves on it (design §9.3).
type linkify struct{ parser.InlineParser }

func newLinkify() parser.InlineParser {
	return linkify{extension.NewLinkifyParser(
		extension.WithLinkifyURLRegexp(bareURL),
		// How a URL may start before bareURL decides: goldmark's own
		// list has a scheme in lower case only.
		extension.WithLinkifyAllowedProtocols([]string{"h", "H", "f", "F"}),
		extension.WithLinkifyWWWRegexp(bareWWW),
	)}
}

// optionsKey is the parser context's key for the Options of the text parsed.
var optionsKey = parser.NewContextKey()

// Parse makes a shortened URL's autolink again, and sets the reader back to
// its end, so what was dropped is parsed as the markdown it is. A URL that runs
// into an escape sequence is no URL (markedAutoLink) and stays whole.
func (p linkify) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	line, pos := block.Position()
	n := p.InlineParser.Parse(parent, block, pc)
	al, ok := n.(*ast.AutoLink)
	if !ok || al.AutoLinkType != ast.AutoLinkURL {
		return n
	}
	src := block.Source()
	label := al.Label(src)
	if o, ok := pc.Get(optionsKey).(Options); ok && o.hasMark(string(label)) {
		return n
	}
	end := trimEnd(string(label), true)
	// What it drops in ASCII alone, linkify has its own rule for.
	if !bytes.ContainsFunc(label[end:], func(r rune) bool { return r >= utf8.RuneSelf }) {
		return n
	}
	from := cap(src) - cap(label) // label is src[from:from+len(label)]
	short := ast.NewAutoLink(al.AutoLinkType, ast.NewTextSegment(text.NewSegment(from, from+end)))
	short.Protocol = al.Protocol
	if end < len("www.") {
		short.Protocol = nil // `www` alone, as in plain text
	}
	block.SetPosition(line, pos)
	block.Advance(from + end - pos.Start)
	return short
}

// goldmark's own linkify patterns accept only ASCII hosts, so a bare
// https://exаmple.com with a Cyrillic а stayed text and was drawn as
// written. These take any non-space run; sanitize.URL decides what it is,
// and shows a non-ASCII host as punycode (design §9.3). The linkify parser
// drops trailing ASCII punctuation itself; linkify, above, the closing marks
// outside ASCII.
var (
	bareURL = regexp.MustCompile(`^` + urlScheme + urlRest)
	bareWWW = regexp.MustCompile(`^www\.` + urlRest)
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
	r := &mdRenderer{src: []byte(src), g: o.glyphs(), width: o.width(), o: o}
	pc := parser.NewContext()
	pc.Set(optionsKey, o)
	doc := md.Parser().Parse(text.NewReader(r.src), parser.WithContext(pc))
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
		return wrap(r.o.relabel(r.inlines(n, 0)), r.width, first, rest, wordWrap)
	case *ast.Heading:
		r.prev = "" // the "# " mark comes first
		runs := []span{{strings.Repeat("#", n.Level) + " ", attrMark | attrHeading}}
		runs = append(runs, r.o.relabel(r.inlines(n, attrHeading))...)
		return wrap(runs, r.width, first, rest, wordWrap)
	case *ast.ThematicBreak:
		pre := fitPrefix(first, r.width)
		count := (r.width - spansWidth(pre)) / spansWidth([]span{{r.g.rule, 0}})
		if r.width == noWrap {
			count = 3 // the copy's rule (M3.10a1, B5)
		}
		return []Line{{spans: append(clone(pre), span{strings.Repeat(r.g.rule, count), attrMark})}}
	case *ast.FencedCodeBlock:
		if r.width == noWrap {
			// The copy has no fence lines (M3.10a1, B3): the block's first
			// line takes their prefix, a list's marker.
			if lines := r.codeLines(n, "", first, rest); len(lines) > 0 {
				return lines
			}
			return []Line{blank(first, r.width)}
		}
		fence := "```"
		runs := []span{{fence, attrMark | attrCode}}
		if n.Info != nil {
			// The info string is body text: with o.Placeholders what the
			// sanitizer removes from it shows too (B3).
			runs = append(runs, r.o.line(string(n.Info.Value(r.src)), attrMark|attrCode)...)
		}
		out := wrap(runs, r.width, first, rest, charWrap)
		out = append(out, r.codeLines(n, "", rest, rest)...)
		return append(out, wrap([]span{{fence, attrMark | attrCode}}, r.width, rest, rest, charWrap)...)
	case *ast.CodeBlock:
		// An indented code block keeps its indent: it has no fence to show.
		lines := r.codeLines(n, "    ", rest, rest)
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

// codeLines are the lines of code block n behind indent, the first of them
// behind the prefix first and every other behind rest.
func (r *mdRenderer) codeLines(n ast.Node, indent string, first, rest []span) []Line {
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
		r.o.codeLinks(line, attrCode)
		runs := append([]span{{indent, attrCode}}, r.o.block(line, attrCode)...)
		out = append(out, wrap(runs, r.width, first, rest, charWrap)...)
		first = rest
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
	rows, header := r.tableCells(n)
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
	if room < 2*cols || r.width == noWrap { // the copy too (M3.10a1, B4)
		return r.tableRows(rows, first, rest)
	}
	fitColumns(widths, room)
	return r.tableGrid(rows, header, widths, first, rest)
}

// tableCells renders the cells of each row of n, and says which row is the
// header (-1: none).
func (r *mdRenderer) tableCells(n *east.Table) (rows [][][]span, header int) {
	header = -1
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
			cells = append(cells, expandTabs(r.o.relabel(r.inlines(cell, a))))
		}
		rows = append(rows, cells)
	}
	return rows, header
}

// tableRows draws one line per row, wrapped as text is, with the column
// separator between its cells.
func (r *mdRenderer) tableRows(rows [][][]span, first, rest []span) []Line {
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

// tableGrid draws the rows in columns of the given widths, each cell
// wrapped in its own, with a rule under the header row.
func (r *mdRenderer) tableGrid(rows [][][]span, header int, widths []int, first, rest []span) []Line {
	cols := len(widths)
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
			label := r.label(n)
			dest := r.o.restoreDest(unescape(n.Destination))
			if last || linkForm(label, sanitize.URL(dest), dest) != linkLabel {
				var b strings.Builder
				measure := r.o
				measure.links = nil // only measured: it lists no link
				for _, sp := range link([]span{{label, 0}}, unescape(n.Destination), 0, measure) {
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

// label is a link's label as inline draws it (kept), with its text nodes, code
// spans and strikethroughs: what edge compares with the URL, as link() does
// with the drawn label. Mentions in it are left out, which add nothing to what
// is kept and are read by edge.
func (r *mdRenderer) label(n ast.Node) string {
	o := r.o
	o.links, o.men = nil, nil
	var b, run strings.Builder
	prev := ""
	flush := func() {
		if run.Len() > 0 {
			var sp []span
			sp, prev = textSpansAfter(run.String(), attrLink, o, prev)
			b.WriteString(kept(sp))
			run.Reset()
		}
	}
	mark := func(s string) {
		flush()
		b.WriteString(s)
		prev = ""
	}
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if c == n {
			return ast.WalkContinue, nil
		}
		switch c := c.(type) {
		case *east.Strikethrough:
			mark("~~") // before its children and after them
		case *ast.Emphasis:
			flush() // its text is drawn on its own
		case *ast.CodeSpan:
			if entering {
				// The ticks and the code, as inline draws them (link() keeps
				// both in the label it compares with the URL).
				mark("`" + kept(o.block(codeText(c, r.src), attrCode)) + "`")
			}
			return ast.WalkSkipChildren, nil
		case *ast.Text:
			if !entering {
				break
			}
			v := c.Segment.Value(r.src)
			if c.IsRaw() {
				run.Write(v)
			} else {
				run.WriteString(unescape(v))
			}
			if c.SoftLineBreak() || c.HardLineBreak() {
				mark("\n") // §3.5.2, as inlines draws it
			}
		case *ast.String:
			if entering {
				flush()
				var sp []span
				sp, prev = o.blockAfter(prev, string(c.Value), attrLink)
				b.WriteString(kept(sp))
			}
		}
		return ast.WalkContinue, nil
	})
	flush()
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
		if r.width == noWrap {
			tick.attr |= attrTick // CopyText leaves it out (M3.10a1, B3)
		}
		code := codeText(n, r.src)
		r.o.codeLinks(code, a|attrCode)
		return append(append([]span{tick}, r.o.block(code, a|attrCode)...), tick)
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
		var listed, drawn int
		if r.o.links != nil {
			listed = len(*r.o.links)
		}
		written := r.o.men.written()
		if written != nil {
			drawn = len(*written)
		}
		text := r.inlines(n, a|attrLink)
		if len(n.Destination) > 0 {
			r.prev = "" // the URL or its bracket follows
		}
		dest := unescape(n.Destination)
		if (r.o.links != nil || written != nil) && dest != "" {
			// A label that link() leaves out is not drawn, nor its URLs and
			// `#room_id` tokens.
			d := r.o.restoreDest(dest)
			l := sanitize.URL(d)
			if linkForm(kept(text), l, d) == linkURL {
				if r.o.links != nil {
					// But for one with the text of the destination that comes
					// before it (Links), such as one that opens.
					in := (*r.o.links)[listed:]
					*r.o.links = (*r.o.links)[:listed]
					for _, x := range in {
						if x.Room == "" && x.Text() == l.Text() && sanitize.Supersedes(x.Link, l) {
							*r.o.links = append(*r.o.links, x)
							break
						}
					}
				}
				if written != nil {
					*written = (*written)[:drawn]
				}
			}
		}
		return link(text, dest, a, r.o)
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
		return r.o.url(sanitize.RunURL(u), u, a)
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
		dest := r.o.restoreDest(unescape(n.Destination))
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
// text it is, with the brackets of an angle-bracket autolink; so it does one
// that runs over a \r in the view (hasMark), which ends the URL. edge reads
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
