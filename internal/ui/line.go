package ui

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// glyphs are the shell's own marks; ASCII mode replaces them (§8.1).
type glyphs struct {
	vrule, hrule, tee, prompt, sep string
	tl, tr, bl, br                 string // the help box's corners
	// The rooms (slice M2.2c): a private room's lock, a thread's arrow
	// under its room, between a room and its thread, the switcher's
	// chosen row, and a count not yet known.
	lock, thread, sub, sel, ell string
	// The pane (slice M2.2d): the selected message's mark and the
	// newer-messages arrow, which the sidebar's rooms-cut-off rows share
	// with their up arrow (slice M2.2d4); the key hints' arrows.
	mark, down, up string
	left, right    string
	// The unread mark (slice M2.2f1), and the changed mark of a thread
	// that is not open (slice M3.1a).
	dot, changed string
	// A setting a reload changed, in the Preferences (slice M2.2h2).
	applied string
	// A muted room's mark in the sidebar (slice M2.2h3).
	muted string
	// The status in effect in the status menu (slice M2.2h5).
	chosen string
	// The outbox's rows (slice M2.3b2): the gutter of a post that waits
	// and of one that failed, and the dash of `rate limited — …`.
	pend, fail, dash string
	// A text of more lines in the input history (slice M2.3e): "↵ +2
	// lines"; in ASCII "+2 lines".
	ret string
	// The Backspace key in the words about an attached file (slice M4.2b1).
	bksp string
}

var (
	unicodeShell = glyphs{vrule: "│", hrule: "─", tee: "┴", prompt: "› ", sep: " · ", tl: "┌", tr: "┐", bl: "└", br: "┘",
		lock: "\U0001F512 ", thread: " ↳ ", sub: " › ", sel: "▶ ", ell: "…", mark: "▶ ", down: "↓ ", up: "↑ ", left: "←", right: "→", dot: "●", changed: "◦", applied: "✓ ", muted: "\U0001F515 ", chosen: "●", pend: "┆", fail: "✗", dash: " — ", ret: "↵", bksp: "⌫"}
	asciiShell = glyphs{vrule: "|", hrule: "-", tee: "+", prompt: "> ", sep: " - ", tl: "+", tr: "+", bl: "+", br: "+",
		lock: "[p] ", thread: " -> ", sub: " > ", sel: "> ", ell: "...", mark: "* ", down: "v ", up: "^ ", left: "<-", right: "->", dot: "o", changed: "~", applied: "* ", muted: "[m] ", chosen: "*", pend: ".", fail: "!", dash: " - ", bksp: "Backspace"}
)

func (m *Shell) glyphs() glyphs {
	if m.opts.ASCII {
		return asciiShell
	}
	return unicodeShell
}

// style is how a seg is drawn.
type style uint8

const (
	stPlain style = iota
	stBold
	stFaint
	badgeInput  // the WRITE badge
	badgeSelect // the MESSAGES badge
	badgeHelp   // the HELP badge
	badgeSwitch // the SWITCH badge
	badgeRooms  // the ROOMS badge (slice M2.2d4)
	stCurrent   // the current room's row in the sidebar: reverse video
	stMatch     // a letter the switcher's query matched: bold, underlined
	stChosen    // the switcher's row with the ▶: reverse video
	stChosenMatch
	// The message pane (pane.go).
	stAuthor0 // an author's name: bold, in one of five colors (authorStyle)
	stAuthor1
	stAuthor2
	stAuthor3
	stAuthor4
	stNotice  // a notice's sender ID: bold, in the notice color
	stMark    // the selected message's gutter mark, with a tint: bold
	stMarkRev // the same without color or a tint: bold, reverse video
	stNewer   // the newer-messages row: reverse video
	// The sidebar cursor (slice M2.2d4).
	stCursorCur // its ▶ on the current room's row: bold, reverse video
	// The pane's state rows (slice M2.2e).
	stWarn // the failure and removed-account rows: the warning color
	// Unread marks (slice M2.2f1).
	stMention // a mention count: bold, in the mention color (yellow)
	stCurBold // a mark or name on the current room's row: bold, reverse video
	// The name of the room open to read (slice M3.10i).
	stOpen        // its sidebar row: dim, italic
	stOpenCur     // the same on the current room's bar
	stDivider     // the divider's rule: red
	stDividerText // the divider's words: bold, red
	// The Preferences (slice M2.2h1).
	badgePrefs // the PREFS badge
	stError    // a config.toml that would not load: red
	stApplied  // a setting a reload changed, and its notice: bold, green (slice M2.2h2)
	// Confirm mode (slice M2.3c).
	stAsk // the question: bold, in the warning color
	// The outbox's rows (slice M2.3b2).
	stFailed // a failed post's words, mark and count: bold, red
	// The server log (slice M2.4e1).
	stGood // `live · reconnected after 5s`: green
	// The server's notices without a room (slice M2.4e2).
	stNoticeText // a notice in the log and the status bar: the notice color
	// The input's mentions (slice M3.3a1).
	stPing // a mention the draft will send: bold, cyan
	// The member list (slice M4.4a3).
	stRole // a person's roles and the dnd mark: magenta
	stYou  // `you` beside the roles: bold, magenta
)

// seg is a run of text in one style. Its text is sanitize.Safe text or one
// of the shell's own glyphs, so the only escape sequences on screen are the
// shell's SGR (docs/DESIGN.md §9.1) and the terminal links that linkFrame
// decides on (§9.3).
type seg struct {
	text sanitize.Safe
	st   style
	// A run of a rendered message line (pane.go) carries render's style in
	// place of st; gutter marks the gutter column, where the selection
	// mark goes.
	rendered bool
	sgr      ansi.Style
	gutter   bool
	// bg tints the run: the selected message (docs/DESIGN.md §8.6). nil
	// for none.
	bg ansi.Color
	// link is the drawn address the run is part of, all of it or the piece
	// on this row, nil for none; a cut run keeps it. osc is the id of the
	// terminal link the run is written as, 0 for none (termlinks.go).
	link *sanitize.Link
	osc  uint64
	// pic marks cells that a preview's picture is drawn over (previews.go);
	// a cut run keeps it, and what covers it takes it away.
	pic *picCells
}

// with is s with text t.
func (s seg) with(t sanitize.Safe) seg {
	s.text = t
	return s
}

// line is one screen row.
type line []seg

func sp(s sanitize.Safe, st style) seg { return seg{text: s, st: st} }
func glyph(s string, st style) seg     { return seg{text: sanitize.Line(s), st: st} }

func (l line) width() int {
	w := 0
	for _, s := range l {
		w += s.text.Width()
	}
	return w
}

// fit cuts l to w cells, ending a cut in …, and pads it to exactly w.
// Cutting goes through sanitize.Fit, by grapheme cluster, so a cluster the
// terminal measures differently cannot move a rule (§9.1).
func (l line) fit(w int) line {
	var out line
	used := 0
	for _, s := range l {
		sw := s.text.Width()
		if used+sw > w {
			out = append(out, s.with(sanitize.Fit(s.text, w-used)))
			return out
		}
		out = append(out, s)
		used += sw
	}
	if used < w {
		out = append(out, glyph(strings.Repeat(" ", w-used), stPlain))
	}
	return out
}

// styled is the line with the shell's SGR sequences and the terminal links
// linkFrame set (osc; docs/DESIGN.md §9.3). Without grapheme
// mode each cluster the renderer would measure differently from the layout
// is drawn as a stand-in of the same width (standIns).
func (l line) styled(noColor, grapheme bool) string {
	var b strings.Builder
	for _, s := range l {
		t := s.text
		if !grapheme {
			t = sanitize.StandIns(t, wcAlike)
		}
		st := styleOf(s.st, noColor)
		if s.rendered {
			st = s.sgr
		}
		out := t.String()
		if s.bg != nil {
			out = st.BackgroundColor(s.bg).Styled(out)
		} else if s.rendered || s.st != stPlain {
			out = st.Styled(out)
		}
		if s.osc != 0 {
			// The link is closed after each run, so it never takes in a
			// gutter, a border or padding (M3.10l, B6).
			out = ansi.SetHyperlink(s.link.Text().String(), "id="+strconv.FormatUint(s.osc, 10)) + out + ansi.ResetHyperlink()
		}
		b.WriteString(out)
	}
	return b.String()
}

// wcAlike reports whether a cluster measures the same by code point, as
// Bubble Tea's renderer and the terminal do without Unicode mode 2027, as
// by the client's table; a flag never does (rex draws one 4 cells wide
// there, the renderer counts 2).
func wcAlike(c string) bool {
	for _, r := range c {
		if r >= 0x1f1e6 && r <= 0x1f1ff {
			return false
		}
	}
	return ansi.StringWidthWc(c) == sanitize.ClusterWidth(c)
}

// styleOf maps a style to SGR, in the terminal's own 16-color palette, so
// it follows the user's light or dark scheme. Without color the badge is
// reverse video (agreed on the M2.2b mockup).
func styleOf(st style, noColor bool) ansi.Style {
	var a ansi.Style
	switch st {
	case stBold:
		return a.Bold()
	case stFaint:
		return a.Faint()
	case stCurrent, stChosen:
		return a.Reverse(true)
	case stMatch:
		return a.Bold().Underline(true)
	case stChosenMatch:
		return a.Reverse(true).Bold().Underline(true)
	case stAuthor0, stAuthor1, stAuthor2, stAuthor3, stAuthor4, stNotice:
		a = a.Bold()
		if noColor {
			return a
		}
		return a.ForegroundColor(paneColors[st-stAuthor0])
	case stMark:
		return a.Bold()
	case stOpen:
		return a.Faint().Italic(true)
	case stOpenCur:
		return a.Reverse(true).Faint().Italic(true)
	case stMarkRev, stCursorCur, stCurBold:
		return a.Bold().Reverse(true)
	case stPing:
		a = a.Bold()
		if noColor {
			return a
		}
		return a.ForegroundColor(ansi.Cyan)
	case stMention, stAsk:
		a = a.Bold()
		if noColor {
			return a
		}
		return a.ForegroundColor(ansi.Yellow)
	case stDivider, stDividerText:
		if st == stDividerText {
			a = a.Bold()
		}
		if noColor {
			return a
		}
		return a.ForegroundColor(ansi.Red)
	case stNewer:
		return a.Reverse(true)
	case stWarn:
		if noColor {
			return a
		}
		return a.ForegroundColor(ansi.Yellow)
	case stError:
		if noColor {
			return a
		}
		return a.ForegroundColor(ansi.Red)
	case stFailed:
		a = a.Bold()
		if noColor {
			return a
		}
		return a.ForegroundColor(ansi.Red)
	case stGood:
		if noColor {
			return a
		}
		return a.ForegroundColor(ansi.Green)
	case stRole, stYou:
		if st == stYou {
			a = a.Bold()
		}
		if noColor {
			return a
		}
		return a.ForegroundColor(ansi.Magenta)
	case stNoticeText:
		if noColor {
			return a
		}
		return a.ForegroundColor(paneColors[stNotice-stAuthor0])
	case stApplied:
		a = a.Bold()
		if noColor {
			return a
		}
		return a.ForegroundColor(ansi.Green)
	case badgeInput, badgeSelect, badgeHelp, badgeSwitch, badgeRooms, badgePrefs:
		a = a.Bold()
		if noColor {
			return a.Reverse(true)
		}
		bg := ansi.Blue
		switch st {
		case badgeSelect:
			bg = ansi.Yellow
		case badgeHelp:
			bg = ansi.Magenta
		case badgeSwitch:
			bg = ansi.Green
		case badgeRooms:
			bg = ansi.Cyan
		case badgePrefs:
			bg = ansi.White
		}
		return a.BackgroundColor(bg).ForegroundColor(ansi.Black)
	}
	return a
}

// paneColors are the authors' five colors and the notices' (M2.2d mockup),
// from the terminal's palette.
var paneColors = [...]ansi.BasicColor{ansi.Blue, ansi.Magenta, ansi.Yellow, ansi.Green, ansi.Red, ansi.Cyan}

func (l line) append(s seg) line { return append(l, s) }
