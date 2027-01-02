package render

// Options says how to render.
type Options struct {
	// Width is the number of cells of each line, the gutter included. Less
	// than minWidth is treated as minWidth, so the gutter always fits (the UI
	// draws nothing narrower than 30 columns, design §8.1).
	Width int
	// ASCII replaces our own glyphs with ASCII (design §8.1: `ascii = true`,
	// or a non-UTF-8 locale), and the placeholders' brackets (<U+202E>).
	// Content is not changed.
	ASCII bool
	// NoColor draws with attributes but without color (NO_COLOR, or a
	// terminal without color). Every cue that has a color also has a glyph,
	// so nothing is lost (design §8.1).
	NoColor bool
	// Placeholders shows what sanitize removes from the text, as
	// sanitize.BlockShown shows it, each placeholder in reverse video, and
	// a lone \r as one rather than a line end (the view overlay, design
	// §8.6; slice M2.4f2, brief docs/briefs/M2.4f2.md, B3, B4), also in a
	// fenced code block's info string and in a URL drawn as text. The reply
	// quote, the cards and the embeds' labels do not show them.
	Placeholders bool
	// Addresses, when not nil, takes each URL Body draws, but for one that is
	// the text of a link with a target, and Addresses.Of then tells which of
	// them a span of the lines is (M3.10l). Never with Placeholders, and never for the reply
	// quote.
	Addresses *Addresses
	// Cards, when not nil, takes each card's rows in the lines Body
	// returns (M3.12c2), and the cells of its preview hint, which a tap is
	// tested against (M3.12c3).
	Cards *[]CardSpan
	// noTarget: the text drawn is that of a link with no destination, which
	// draws nothing else, so its URLs go to Addresses too.
	noTarget bool
	// held is what stands in for a lone \r and a NUL in markdown with
	// Placeholders (hold, escapes.go).
	held held
	// refCR: the text is markdown's, where a \r that hold did not replace
	// comes from a reference (textSpansNear).
	refCR bool
	// esc is the escape sequences that stand as markers in markdown
	// (markEscapes, escapes.go).
	esc *escMarks
	// markEsc puts each ␛ that sanitize.Block leaves for a removed escape
	// sequence in a span of its own, marked attrEsc, so that CopyText can
	// leave it out (slice M3.10a1); the text drawn is the same. Without
	// Placeholders only.
	markEsc bool
	// men is the mentions of the message drawn (Body sets it; View, the
	// reply quote and Markdown draw none, B6).
	men *mentionCtx
	// labels are the labels drawn in place of addresses (Body, the reply
	// quote and ReplyFirstLine set it; nothing else does).
	labels *labels
	// links, when not nil, takes each URL drawn, as sanitize.URL gives it,
	// and each `#room_id` drawn as a room, in the order drawn (Links).
	// noCodeLinks leaves out the URLs in code, for Links' tests.
	links       *[]Found
	noCodeLinks bool
}

// minWidth is the narrowest width rendered: the gutter and minContent.
const minWidth = 8

func (o Options) width() int { return max(o.Width, minWidth) }

// glyphs are this package's own marks. Content cannot draw any of them in
// the gutter column, since every line of a message starts with the gutter.
type glyphs struct {
	gutter     string // every line of a message (S-M3)
	reply      string // in the gutter column of the reply quote line (design §9.2)
	linked     string // in the gutter column of a linked message's quote (M3.10m)
	quote      string // a markdown block quote
	bullet     string
	rule       string // repeated across a thematic break
	tableSep   string // between table cells
	tableRule  string // under a table header
	tableCross string // where the header rule meets a column separator
	ellipsis   string // a reply quote cut to its line
	alike      string // before a look-alike ID (design §4.3, V-S-3)
	file       string // before a file card's title (design §8.10)
	card       string // before the title of any other embed's card (M4.6a, B4)
	cardSep    string // between a card's title and its media type
	uploading  string // on the card of a file with no address yet
}

var unicodeGlyphs = glyphs{
	gutter:     "▏ ",
	reply:      "↪ ",
	linked:     "↗ ",
	quote:      "│ ",
	bullet:     "• ",
	rule:       "─",
	tableSep:   " │ ",
	tableRule:  "─",
	tableCross: "─┼─",
	ellipsis:   "…",
	alike:      "[≈]",
	file:       "▤ ",
	card:       "▤ ",
	cardSep:    " · ",
	uploading:  "uploading…",
}

// In ASCII mode the gutter is ':' and a block quote is '>', so the two stay
// apart without color. The reply line's '>' is in the gutter column, where a
// block quote never is.
var asciiGlyphs = glyphs{
	gutter:     ": ",
	reply:      "> ",
	linked:     "^ ",
	quote:      "> ",
	bullet:     "* ",
	rule:       "-",
	tableSep:   " | ",
	tableRule:  "-",
	tableCross: "-+-",
	ellipsis:   "...",
	alike:      "[~=]",
	file:       "[file] ",
	card:       "[card] ",
	cardSep:    " - ",
	uploading:  "uploading...",
}

func (o Options) glyphs() *glyphs {
	if o.ASCII {
		return &asciiGlyphs
	}
	return &unicodeGlyphs
}
