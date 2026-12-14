package render

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// attr is a set of text attributes. The theme maps each set to one style.
type attr uint16

const (
	attrBold    attr = 1 << iota // strong, heading text
	attrItalic                   // emphasis
	attrStrike                   // ~~strikethrough~~
	attrCode                     // code span, code block
	attrLink                     // the text of a link
	attrURL                      // a URL as sanitize.URL draws it
	attrMark                     // our glyphs inside content: bullets, │, fences, `, #, < >
	attrGutter                   // the gutter
	attrReply                    // the reply quote line
	attrWarn                     // [suspicious link]
	attrHeading                  // heading text
	attrNotice                   // a notice's text (design §8.5)
	attrHole                     // a placeholder for what sanitize removed (Options.Placeholders)
	attrShown                    // shown, not kept: a placeholder, an escape's rest, an added ◌ (Options.Placeholders)
	attrEsc                      // a placeholder where sanitize.Block leaves ␛ (Options.Placeholders)
)

// span is a run of text with one set of attributes. Its text is either
// sanitize.Safe text or one of this package's own glyphs; nothing else
// builds one.
type span struct {
	text string
	attr attr
}

// Line is one row of rendered text, at most the width it was rendered for.
// Only this package builds one, from sanitize.Safe text and its own glyphs.
type Line struct {
	spans []span
}

// Width is the line's display width in cells, from the client's own width
// table (sanitize.StringWidth, the table sanitize.Fit uses).
func (l Line) Width() int {
	w := 0
	for _, s := range l.spans {
		w += sanitize.StringWidth(s.text)
	}
	return w
}

// Text is the line as drawn, without styles. It includes the gutter and the
// markers; the copy path (`y`, M3) will drop those.
func (l Line) Text() string {
	var b strings.Builder
	for _, s := range l.spans {
		b.WriteString(s.text)
	}
	return b.String()
}

// Styled is the line with our own SGR sequences. With o.NoColor it uses
// attributes (bold, faint, italic, underline, strikethrough) but no color.
func (l Line) Styled(o Options) string {
	var b strings.Builder
	for _, s := range l.spans {
		if s.attr == 0 {
			b.WriteString(s.text)
			continue
		}
		b.WriteString(styleFor(s.attr, o.NoColor).Styled(s.text))
	}
	return b.String()
}

// The theme uses the terminal's own palette (the 16 basic colors), so it
// follows the user's light or dark scheme. Styles are built per span with
// x/ansi, which writes one SGR sequence before a span and a reset after it.
func styleFor(a attr, noColor bool) ansi.Style {
	var st ansi.Style
	if a&(attrBold|attrHeading|attrWarn) != 0 && a&attrMark == 0 {
		st = st.Bold()
	}
	if a&(attrMark|attrGutter|attrReply) != 0 {
		st = st.Faint()
	}
	if a&(attrItalic|attrReply|attrNotice) != 0 {
		st = st.Italic(true)
	}
	if a&attrStrike != 0 {
		st = st.Strikethrough(true)
	}
	if a&attrHole != 0 {
		// A placeholder is told from the same text typed in a message,
		// with or without color (the view overlay, design §8.6).
		st = st.Reverse(true)
	}
	if a&attrLink != 0 || noColor && a&attrURL != 0 {
		// Without color a URL is underlined, so it still shows (design §8.1).
		st = st.Underline(true)
	}
	if noColor {
		return st
	}
	switch {
	case a&attrWarn != 0:
		st = st.ForegroundColor(ansi.Red)
	case a&attrNotice != 0 && a&(attrMark|attrURL|attrCode) == 0:
		st = st.ForegroundColor(ansi.Cyan)
	case a&attrURL != 0:
		st = st.ForegroundColor(ansi.Blue)
	case a&attrCode != 0:
		st = st.ForegroundColor(ansi.Yellow)
	case a&attrHeading != 0:
		st = st.ForegroundColor(ansi.Magenta)
	}
	return st
}
