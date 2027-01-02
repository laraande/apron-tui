package render

import (
	"strings"
	"unicode/utf8"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// MaxMarkdownBytes is the longest text that is parsed as markdown; a longer
// one is shown as plain text, as written (N75). goldmark parses some shapes in
// time that grows with the square of their size: 256 KiB of `*a_` takes over
// a minute, 8 KiB about 20 ms on a Mac (a few times that on the Pi). A
// message is at most 256 KiB, so one hostile message could otherwise hold a
// core for minutes.
const MaxMarkdownBytes = 8 << 10

// Message is what the body of a message row needs. The strings are raw
// server data; render sanitizes them.
type Message struct {
	Text string
	// Markdown is true for body.format "markdown" (§3.5). Any other format,
	// "plain" or one this client does not know (N76), is shown as written,
	// and so is markdown longer than MaxMarkdownBytes (N75).
	Markdown bool
	// Reply is the target of reply_to, or nil for a message that is not a
	// reply (§3.5.4).
	Reply *Reply
	// Deleted is a tombstone (§4.4): "message deleted" in place of the
	// text, without the quote and the reactions.
	Deleted bool
	// Edited puts "(edited)" at the end of the text (design §8.5, N7).
	Edited bool
	// Notice draws the text in the notice style (A.1, design §8.5).
	Notice bool
	// Mentions is what the text's mentions need (slice M3.3a3); nil for a
	// message that lists none and whose text holds no look-alike. An
	// `@&role` is drawn as one whatever it holds.
	Mentions *Mentions
	// Link gives the label drawn in place of the address of a link in the
	// text; nil for no labels. Only Body asks it (M3.10f).
	Link LinkLabel
	// Labels name the embeds that are not drawn, one line each, as
	// `[append]` (§3.5.2: a labelled fallback).
	Labels []sanitize.Safe
	// Cards are the other embeds, shared files (§4.8.4) among them, in the
	// embeds' order, drawn after the text among the Labels (M3.12a, B7;
	// M4.6a, B2).
	Cards []Card
}

// Reply is the target of a reply, for its one-line quote.
type Reply struct {
	// Unavailable is a target that is missing or deleted: the quote says
	// "message unavailable" (§3.5.4).
	Unavailable bool
	// Author is the target's author as the pane shows names:
	// sanitize.Name(name, user_id), with the look-alike marking of design
	// §4.3.
	Author sanitize.Safe
	// Text and Markdown are the target's body.
	Text     string
	Markdown bool
	// Link is Message.Link for the links of the target's text, in Body's
	// quote and ReplyFirstLine; TitleLine keeps the address (M3.10f).
	Link LinkLabel
}

// Body renders the body of a message: the reply quote, if any, then the
// text, the embeds' labels and cards, and "(edited)", each line behind
// the gutter (design §8.5, §9.2). The header row with author and time is the
// pane's, and so are the reactions (Reactions), which change more often than
// the text.
func Body(m Message, o Options) []Line {
	if !o.Placeholders {
		o.men = newMentionCtx(m.Mentions)
		o.labels = newLabels(m.Link)
	} else {
		o.Addresses = nil
	}
	return body(m, o, []span{{o.glyphs().gutter, attrGutter}})
}

// View renders a message's body as Body does, but without the gutter:
// each line from column 0, wrapped at o.Width, so that the terminal's own
// selection takes the text alone (the view overlay, design §8.6; slice
// M2.4f2, brief docs/briefs/M2.4f2.md, B1). The reply quote keeps its ↪
// in the first column, as text in the reply style (not a gutter span). It
// is meant for o.Placeholders, and then draws a link's address where Body
// draws a label (Message.Link).
func View(m Message, o Options) []Line {
	lines := body(m, o, nil)
	if m.Reply != nil && !m.Deleted && len(lines) > 0 && len(lines[0].spans) > 0 {
		lines[0].spans[0].attr &^= attrGutter
	}
	return lines
}

// noWrap is the width CopyText renders at: at it no line is wrapped, a
// table is one line per row, a thematic break is three rule glyphs and a
// code block has no fence lines.
const noWrap = 1 << 30

// CopyText is the text of m as `y` copies it (docs/DESIGN.md §9.3; slice
// M3.10a1, brief docs/briefs/M3.10a1.md, B1 to B5): the text as Body draws
// it, without the gutter, the reply quote, the labels, the cards and
// "(edited)", only the text's own line breaks, and without the fence lines
// of a code block or the backticks of a code span. A mention is `@<user_id>` alone,
// whatever m.Mentions holds. Spaces at a line's end and blank lines before
// and after the text are left out, and so is the ␛ that stands for a
// removed escape sequence; a ␛ the text writes itself stays
// (Options.markEsc), and a link has its address where the pane draws a
// label (Message.Link). Such backticks and ␛ stay where leaving them out would
// join the text into a URL (copyLine). It is "" for a tombstone. It never
// pads, lays out columns or draws a rule to a width, so it stays in
// proportion to the text. Only o.ASCII matters.
func CopyText(m Message, o Options) string {
	if m.Deleted {
		return ""
	}
	o = Options{Width: noWrap, ASCII: o.ASCII, markEsc: true}
	var lines []string
	for _, l := range bodyText(m.Text, m.Markdown, o, nil) {
		lines = append(lines, strings.TrimRight(copyLine(l.spans), " "))
	}
	from, to := 0, len(lines)
	for from < to && lines[from] == "" {
		from++
	}
	for to > from && lines[to-1] == "" {
		to--
	}
	return strings.Join(lines[from:to], "\n")
}

// Found is one entry of Links: a URL, or the room_id of a `#room_id` drawn
// as a room, with no Link then.
type Found struct {
	sanitize.Link
	Room string
}

// Links is the links of m's text as `o` lists them (docs/DESIGN.md §9.3;
// slice M3.10a2, brief docs/briefs/M3.10a2.md, B2 to B4): each URL the
// pane draws, once, in the order drawn, and those in code spans and code
// blocks, found as in running text. Two are the same when their Text() is:
// the one that opens is kept, else the one written that way
// (sanitize.Supersedes).
// Each `#room_id` the pane draws as a room (m.Mentions.Room; slice M3.10d,
// docs/briefs/M3.10d.md, B8) is listed too, once, in the order drawn among
// the URLs; none in code.
// The reply quote's and a tombstone's are not listed. The text is searched
// once, so the work is linear in it.
func Links(m Message) []Found {
	return links(m, false)
}

// links is Links, without the URLs in code when noCode (for its tests).
func links(m Message, noCode bool) []Found {
	if m.Deleted {
		return nil
	}
	var drawn []Found
	o := Options{Width: noWrap, links: &drawn, noCodeLinks: noCode}
	if m.Mentions != nil {
		o.men = newMentionCtx(m.Mentions) // as Body, so the same rooms
	}
	bodyText(m.Text, m.Markdown, o, nil)
	var out []Found
	at, rooms := map[string]int{}, map[string]bool{}
	for _, f := range drawn {
		if f.Room != "" {
			if !rooms[f.Room] {
				rooms[f.Room] = true
				out = append(out, f)
			}
			continue
		}
		t := f.Text().String()
		if strings.TrimSpace(t) == "" {
			continue
		}
		if i, ok := at[t]; !ok {
			at[t] = len(out)
			out = append(out, f)
		} else if sanitize.Supersedes(f.Link, out[i].Link) {
			out[i] = f
		}
	}
	return out
}

// codeLinks lists the URLs of raw, the text of a code span or a code
// block's line, by the rule for running text (textSpans); a is the code's
// attribute. The pane draws code as written, so this draws nothing.
func (o Options) codeLinks(raw string, a attr) {
	if o.links != nil && !o.noCodeLinks {
		o.men = nil // a `#room_id` in code is no room
		textSpans(raw, a, o)
	}
}

// copyLine is the text of spans, a line rendered for CopyText, without our
// marks in it: a code span's backticks (attrTick) and the ␛ of removed
// escape sequences (attrEsc). A mark stays where the line without it would
// hold a URL (pasteURLs) that runs across it, a code span's two backticks
// together: otherwise a look-alike host that the pane draws broken would be
// copied whole (B3, B5). Should the line with those marks hold a URL that
// runs across another mark, all of the line's marks stay. So no URL of the
// copy runs across a mark that was left out, and the work is linear.
func copyLine(spans []span) string {
	kept := map[int]bool{}
	text, across := joinMarks(spans, func(id int) bool { return kept[id] })
	if len(across) == 0 {
		return text
	}
	for _, id := range across {
		kept[id] = true
	}
	if text, across = joinMarks(spans, func(id int) bool { return kept[id] }); len(across) > 0 {
		text, _ = joinMarks(spans, func(int) bool { return true })
	}
	return text
}

// joinMarks is the text of spans with only the marks that keep takes, and
// the marks left out that a URL of that text runs across. A mark is known
// by a number, the same for a code span's two backticks: spans of code
// don't nest, and none crosses a line of CopyText, so a line's backticks
// come in pairs.
func joinMarks(spans []span, keep func(id int) bool) (string, []int) {
	type mark struct{ at, id int }
	var (
		b        strings.Builder
		out      []mark
		ids      int
		tick     int
		tickOpen bool
	)
	for _, s := range spans {
		if s.attr&(attrTick|attrEsc) == 0 {
			b.WriteString(s.text)
			continue
		}
		// Two marks side by side may be one span.
		for _, r := range s.text {
			id := ids
			if s.attr&attrTick != 0 && tickOpen {
				id, tickOpen = tick, false
			} else {
				ids++
				if s.attr&attrTick != 0 {
					tick, tickOpen = id, true
				}
			}
			if keep(id) {
				b.WriteRune(r)
			} else {
				out = append(out, mark{b.Len(), id})
			}
		}
	}
	text := b.String()
	if len(out) == 0 {
		return text, nil
	}
	var across []int
	for _, u := range pasteURLs(text) {
		for len(out) > 0 && out[0].at <= u[0] {
			out = out[1:]
		}
		for len(out) > 0 && out[0].at < u[1] {
			across = append(across, out[0].id)
			out = out[1:]
		}
	}
	return text, across
}

// body is Body's lines with gutter (none for View) before each line.
func body(m Message, o Options, gutter []span) []Line {
	if m.Deleted {
		return tombstone(o, gutter)
	}
	var out []Line
	if m.Reply != nil {
		out = append(out, replyLine(*m.Reply, o))
	}
	text := bodyText(m.Text, m.Markdown, o, gutter)
	if len(m.Cards) > 0 && strings.TrimSpace(m.Text) == "" {
		text = nil // a file shared without text starts with its card
	}
	cards := m.Cards
	var spans []CardSpan
	for i := 0; i <= len(m.Labels); i++ {
		for len(cards) > 0 && (cards[0].After <= i || i == len(m.Labels)) {
			start := len(out) + len(text)
			rows, s := cardLines(cards[0], o, gutter)
			text = append(text, rows...)
			s.Start, s.End = start, len(out)+len(text)
			spans = append(spans, s)
			cards = cards[1:]
		}
		if i < len(m.Labels) {
			text = append(text, wrap([]span{{"[" + m.Labels[i].String() + "]", attrMark}}, o.width(), gutter, gutter, wordWrap)...)
		}
	}
	if m.Notice {
		text = asNotice(text)
	}
	if m.Edited {
		text = addEdited(text, o, gutter)
	}
	if o.Cards != nil {
		*o.Cards = spans
	}
	return append(out, text...)
}

// Markdown renders CommonMark text with no gutter, each line at most
// o.Width cells (less than 8 counts as 8), by the rules of Body's text:
// sanitized, no raw HTML (a tag shows as its text), a soft line break as
// a hard break, and text over MaxMarkdownBytes shown as written. It is
// for text that is not a message, such as the server's description
// (docs/DESIGN.md §8.13, slice M2.4e3): nothing can pass for a message
// row there, so it needs no gutter. It returns nil when no line it
// renders has text (empty text, spaces, a link reference definition, a
// thematic break).
func Markdown(s string, o Options) []Line {
	lines := bodyText(s, true, o, nil)
	g := o.glyphs()
	for _, l := range lines {
		if hasText(l, g) {
			return lines
		}
	}
	return nil
}

// bodyText renders a body's text behind prefix: markdown up to
// MaxMarkdownBytes, otherwise as written, with its URLs drawn as
// sanitize.URL gives them (with o.Placeholders, with the placeholders of
// what was removed from them added: urlText).
//
// With o.Placeholders only \r\n is a line end: a lone \r shows as its
// placeholder (B3). Plain text keeps its \r\n for sanitize.BlockShown,
// which takes it as a line end, so that a lone \r just before it is not
// taken for part of it. Whether it is markdown is decided from the
// normalized text either way, so the view draws it as the pane does (B1).
func bodyText(s string, isMarkdown bool, o Options, prefix []span) []Line {
	n := normalizeEOL(s)
	if !o.Placeholders {
		s = n
	}
	if parseAsMarkdown(n, isMarkdown) {
		s, o = markEscapes(s, o)
		if o.Placeholders {
			s, o = hold(s, o)
		}
		o.refCR = true
		return markdown(s, o, prefix, prefix)
	}
	return wrap(o.relabel(textSpans(s, 0, o)), o.width(), prefix, prefix, wordWrap)
}

// normalizeEOL turns \r\n and a lone \r into \n (CommonMark 2.1: each ends
// a line).
func normalizeEOL(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

// maxTableCells bounds the cells a table may have before it is parsed:
// goldmark pads every row to the header's columns, so 8 KiB of `|\n` rows
// under a 1300-column header made 4 million cells and 470 MB.
const maxTableCells = 1 << 14

// parseAsMarkdown reports whether text with normalized line endings is
// parsed as markdown: it is markdown, at most MaxMarkdownBytes long, and
// the tables it could hold stay under maxTableCells (N75). The bound counts
// the most '|' on any line times the number of lines, which is at least the
// cells of any table in the text.
func parseAsMarkdown(s string, isMarkdown bool) bool {
	if !isMarkdown || len(s) > MaxMarkdownBytes {
		return false
	}
	pipes, lines := 0, 1
	for line := range strings.SplitSeq(s, "\n") {
		pipes = max(pipes, strings.Count(line, "|"))
		lines++
	}
	return (pipes+1)*lines <= maxTableCells
}

// replyLine is `↪ author: first line of the target`, cut to the width, in
// the reply style. The ↪ takes the gutter column, which content cannot
// reach, so a reply line written in a message's text (behind the gutter)
// cannot pass for this one (design §9.2, S-M3).
func replyLine(r Reply, o Options) Line {
	g := o.glyphs()
	spans := []span{{g.reply, attrGutter | attrReply}}
	if r.Unavailable {
		spans = append(spans, span{"message unavailable", attrReply})
		return cut(Line{spans: spans}, o.width(), g.ellipsis)
	}
	o.Addresses = nil // a quote's addresses are no links (M3.10l, B2)
	spans = append(spans, span{r.Author.String() + ": ", attrReply})
	if o.Placeholders {
		o.labels = nil // the view keeps the address
	} else if r.Link != nil {
		// The quote's own lookup: the message's is asked about the text's
		// links alone (M3.10m, B5).
		o.labels = newLabels(r.Link)
	}
	first, more := firstLine(r, o)
	for _, s := range first.spans {
		spans = append(spans, span{s.text, attrReply})
	}
	if more {
		spans = append(spans, span{g.ellipsis, attrReply})
	}
	return cut(Line{spans: spans}, o.width(), g.ellipsis)
}

// firstLine is the first line of the target that has text, rendered without
// a prefix as the target's own row would draw it, and whether the target has
// more.
func firstLine(r Reply, o Options) (Line, bool) {
	lines, more := targetLines(r, o)
	g := o.glyphs()
	for i, l := range lines {
		if hasText(l, g) {
			for _, rest := range lines[i+1:] {
				more = more || hasText(rest, g)
			}
			return l, more
		}
	}
	return Line{}, more
}

// targetLines are the target's lines, rendered without a prefix as the
// target's own row would draw them, and whether its text was cut. Only the
// first replySourceLimit bytes are rendered.
func targetLines(r Reply, o Options) ([]Line, bool) {
	whole := normalizeEOL(r.Text)
	src := whole
	more := false
	if len(src) > replySourceLimit {
		i := replySourceLimit
		for i > 0 && !utf8.RuneStart(src[i]) {
			i--
		}
		src, more = src[:i], true
	}
	// The target's row decides markdown by the whole text's length.
	isMarkdown := parseAsMarkdown(whole, r.Markdown)
	wide := Options{Width: replyRenderedWidth, ASCII: o.ASCII, NoColor: o.NoColor}
	if !more {
		// Of a text that was cut no link has a label: one cut short could
		// be named as another room (M3.10f, B11).
		wide.labels = o.labels
	}
	return bodyText(src, isMarkdown, wide, nil), more
}

// TitleLine is the first line of r's target that has text, as the quote line
// draws it but without the marks the renderer adds for markdown (#,
// bullets, quote bars, backticks, fences with their language; a mark that
// separates, such as a table's, becomes a space) and without an ellipsis
// for more text, through sanitize.IdentWhole: a line of only marks is
// skipped. Nor does it hold the warning after a suspicious link, or the ␛
// and ◌ that sanitizing adds (N177's rule for text that goes back into the
// input), but a message that writes ␛ or ◌ itself keeps each of that
// character. It is what a thread's title starts as (slice M3.7a2, B2), ""
// for a target with no text; a plain string, not Safe, as sanitize.Load's
// is: the input draws it. Only o.ASCII and o.NoColor matter.
func TitleLine(r Reply, o Options) string {
	if r.Unavailable {
		return ""
	}
	var added []string // each with its replacement, ""
	for _, c := range []string{"␛", "◌"} {
		if !strings.Contains(r.Text, c) {
			added = append(added, c, "")
		}
	}
	drop := strings.NewReplacer(added...)
	lines, _ := targetLines(r, o)
	for _, l := range lines {
		t := ""
		for _, s := range l.spans {
			switch {
			case s.attr&attrWarn != 0:
				t = strings.TrimSuffix(t, " ") // the space warning puts before it
			case s.attr&attrMark == 0:
				t += s.text
			case strings.HasPrefix(s.text, " "):
				t += " "
			}
		}
		// Again after IdentWhole, which puts a ◌ before a mark at the start.
		if t = drop.Replace(sanitize.IdentWhole(drop.Replace(t)).String()); t != "" {
			return t
		}
	}
	return ""
}

// ReplyFirstLine is the first line of r's target that has text, as the
// quote line draws it (markdown marks as drawn, one line, an ellipsis when
// the target has more), without the author, the glyph or a cut to a width:
// the reply bar's quote (M3.4a1, B6). Only o.ASCII and o.NoColor matter.
// Its text is made of Safe text and this package's glyphs.
func ReplyFirstLine(r Reply, o Options) string {
	if r.Unavailable {
		return ""
	}
	o.labels = newLabels(r.Link)
	l, more := firstLine(r, o)
	if more {
		return l.Text() + o.glyphs().ellipsis
	}
	return l.Text()
}

// hasText reports a line with something other than spaces and a thematic
// break (a span of our rule glyph); text that happens to be made of the
// glyph counts.
func hasText(l Line, g *glyphs) bool {
	for _, s := range l.spans {
		if s.attr == attrMark && strings.Trim(s.text, g.rule) == "" {
			continue
		}
		if strings.TrimSpace(s.text) != "" {
			return true
		}
	}
	return false
}

// cut shortens a line to width cells, ending it in ellipsis when it was cut.
func cut(l Line, width int, ellipsis string) Line {
	if l.Width() <= width {
		return l
	}
	ew := spansWidth([]span{{ellipsis, 0}})
	var sb strings.Builder
	for _, s := range l.spans {
		sb.WriteString(s.text)
	}
	cl := clusters(sb.String(), l.spans)
	s := sb.String()
	w, n := 0, 0
	for n < len(cl) && w+cl[n].width <= width-ew {
		w += cl[n].width
		n++
	}
	out := emit(s, cl[:n], nil, charWrap)
	a := attr(0)
	if n > 0 {
		a = cl[n-1].attr
	}
	out.spans = append(out.spans, span{ellipsis, a})
	return out
}
