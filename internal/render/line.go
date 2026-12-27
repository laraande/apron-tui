package render

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// attr is a set of text attributes. The theme maps each set to one style.
type attr uint64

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
	attrEsc                      // a placeholder where sanitize.Block leaves ␛ (Options.Placeholders), or that ␛ (Options.markEsc)
	attrMention                  // a mention: @<user_id> of body.mentions (slice M3.3a3)
	attrYou                      // with attrMention: a mention of you
	attrRole                     // an @&role token
	attrAlike                    // our [≈] mark before a look-alike ID
	attrName                     // our (Name) after a mention
	attrRoom                     // a `#room_id` that names a room (slice M3.10b)
	attrTick                     // our ` around a code span, in CopyText's render alone
	attrLabel                    // with attrURL: an address that a label replaces (relabel)
	attrTitle                    // with attrRoom: a `#room_id` that its title replaces (relabel)
	attrJoined                   // with an address: other text stands against it (markJoined)
)

// Above its attributes an attr holds which drawn address its text is: the
// address's number in the render's Addresses, from 1, 0 for none.
// Two addresses side by side so have two attrs, and emit keeps them apart.
const addrShift = 32

func (a attr) address() int { return int(a >> addrShift) }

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

// Addresses are the drawn addresses of a render, by number: what Body fills
// for Options.Addresses, for the pane's terminal links (M3.10l).
type Addresses []*sanitize.Link

// Of is the drawn address a span of that render is part of: the whole of
// it, or the piece on the span's line. It is the same pointer on every
// piece of one drawn address, and another for the same address drawn again.
// It is nil for none, and for an address with other text against it that
// reads as part of it, another address among it (B4, B11).
func (a Addresses) Of(s Style) *sanitize.Link {
	n := s.a.address()
	if n == 0 || n > len(a) || s.a&attrJoined != 0 {
		return nil
	}
	return a[n-1]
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
// markers; the copy path (`y`) takes its text from CopyText (slice M3.10a1).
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
	if a&(attrBold|attrHeading|attrWarn|attrMention) != 0 && a&attrMark == 0 {
		st = st.Bold()
	}
	if a&(attrMark|attrGutter|attrReply|attrRole|attrName) != 0 {
		st = st.Faint()
	}
	if a&(attrItalic|attrReply|attrNotice|attrRole) != 0 {
		st = st.Italic(true)
	}
	if a&attrStrike != 0 {
		st = st.Strikethrough(true)
	}
	if a&attrHole != 0 || a&attrYou != 0 {
		// A placeholder is told from the same text typed in a message,
		// with or without color (the view overlay, design §8.6).
		st = st.Reverse(true)
	}
	if a&attrLink != 0 || noColor && a&(attrURL|attrTitle) != 0 {
		// Without color a URL is underlined, so it still shows (design §8.1),
		// and so is a room's title, which may be several words.
		st = st.Underline(true)
	}
	if noColor {
		return st
	}
	switch {
	case a&attrYou != 0 || a&attrAlike != 0:
		// Yours is yellow reverse video, the mark yellow (the mockup's style A).
		st = st.ForegroundColor(ansi.Yellow)
	case a&attrMention != 0:
		st = st.ForegroundColor(ansi.Cyan)
	case a&attrRole != 0:
		st = st.ForegroundColor(ansi.Magenta)
	case a&attrName != 0:
	case a&attrRoom != 0:
		st = st.ForegroundColor(ansi.Cyan)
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
