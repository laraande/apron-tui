package sanitize

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Piece is a part of the text BlockShown returns: kept text, or a part of
// what Block removes.
type Piece struct {
	Text Safe
	// Removed is a part of what Block removes: a placeholder, or the rest
	// of an escape sequence after its ⟨ESC⟩, shown as text.
	Removed bool
	// Hole is a placeholder, ⟨U+202E⟩ or ⟨ESC⟩, which the caller draws
	// apart from text (reverse video, design §8.6), so that it is told from
	// the same characters typed in a message.
	Hole bool
	// Esc is the placeholder that starts an escape sequence, where Block
	// leaves its ␛ (Line leaves nothing: LineShown).
	Esc bool
	// Base is a ◌ that BlockShown adds, not Block, before a mark (an
	// attaching code point) that follows what it removed, so that the mark
	// keeps a base of its own and does not join the placeholder.
	Base bool
}

// BlockShown is Block that shows what it removes (the view overlay,
// design §8.6; slice M2.4f2, brief docs/briefs/M2.4f2.md, B3; N1): each
// removed character as a placeholder, ⟨U+202E⟩ (four hex digits or more,
// upper case), and an escape sequence as ⟨ESC⟩ in place of its ESC, or its
// 8-bit introducer's code point (⟨U+009B⟩), then the rest of it as text,
// where only printable ASCII is drawn and any other character is a
// placeholder too, so that nothing in it can join the text around it.
// \r\n is a line end, with no placeholder. What Block replaces or adds
// stays as drawn: U+FFFD, and U+25CC before a mark with no base. With
// ascii the placeholders read <U+202E> and <ESC>. A mark that follows
// what was removed gets a ◌ of its own (a Base piece), so that it does
// not draw on the placeholder.
//
// The kept pieces (neither Removed nor Base), with ␛ where an Esc piece
// starts, are Block's text exactly: the removal rules are Block's own (cleanTrace), not a copy.
func BlockShown(s string, ascii bool) []Piece { return shown(s, modeBlock, ascii, nil) }

// BlockShownAs is BlockShown with the bytes shown for each escape sequence
// of s given by as, for a caller that put one in s in place of another
// (render's markdown, design §9.1). Only what is shown as removed changes,
// by the same rules: the kept pieces are Block's text of s.
func BlockShownAs(s string, ascii bool, as func(seq string) string) []Piece {
	return shown(s, modeBlock, ascii, as)
}

// LineShown is BlockShown for text the pane draws by Line (a code block's
// info string, a URL that cannot be opened): Line's rules, without its cut
// (the view draws the text whole, as sanitize.URL's text is). Line breaks
// and tabs are one space each, and a ZWJ or ZWNJ that Line drops at the
// end (step 7) shows as a placeholder. Its kept pieces are Line's text
// exactly, uncut: an escape sequence leaves nothing in it, so an Esc piece
// stands for no kept text.
func LineShown(s string, ascii bool) []Piece { return shown(s, modeLine, ascii, nil) }

// LineShownAs is LineShown, as BlockShownAs is BlockShown.
func LineShownAs(s string, ascii bool, as func(seq string) string) []Piece {
	return shown(s, modeLine, ascii, as)
}

// shown is BlockShownAs in mode m, modeBlock or modeLine; as nil shows each
// sequence's own bytes.
func shown(s string, m mode, ascii bool, as func(seq string) string) []Piece {
	t := &trace{}
	kept := cleanTrace(s, m, 0, t)
	var out []Piece
	last := 0
	keep := func(to int) {
		if to > last {
			if n := len(out); n > 0 && out[n-1].Removed {
				if r, _ := utf8.DecodeRuneInString(kept[last:]); attaches(r) {
					out = append(out, Piece{Text: Safe{dottedBase}, Base: true})
				}
			}
			out = append(out, Piece{Text: Safe{kept[last:to]}})
			last = to
		}
	}
	for _, h := range t.in {
		keep(h.at)
		if !h.esc {
			out = append(out, hole(h.text, ascii))
			continue
		}
		if m == modeBlock {
			// Block wrote ␛ where the sequence was.
			last += len(escMark)
		}
		seq := h.text
		if as != nil {
			seq = as(seq)
		}
		out = append(out, escape(seq, ascii)...)
	}
	keep(len(kept))
	return out
}

// hole is the placeholder of the removed rune r.
func hole(r string, ascii bool) Piece {
	c, _ := utf8.DecodeRuneInString(r)
	open, closing := "⟨", "⟩"
	if ascii {
		open, closing = "<", ">"
	}
	text := fmt.Sprintf("%sU+%04X%s", open, c, closing)
	if c == esc {
		text = open + "ESC" + closing
	}
	return Piece{Text: Safe{text}, Removed: true, Hole: true}
}

// escape shows the escape sequence seq: its ESC or 8-bit introducer as a
// placeholder, then the rest, printable ASCII as text and every other
// character as a placeholder.
func escape(seq string, ascii bool) []Piece {
	_, n := utf8.DecodeRuneInString(seq)
	first := hole(seq[:n], ascii)
	first.Esc = true
	out := []Piece{first}
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			out = append(out, Piece{Text: Safe{text.String()}, Removed: true})
			text.Reset()
		}
	}
	for _, r := range seq[n:] {
		if r >= 0x20 && r < 0x7f {
			text.WriteRune(r)
			continue
		}
		flush()
		out = append(out, hole(string(r), ascii))
	}
	flush()
	return out
}

// holeAt is a place in the text clean has kept so far where it removed
// something: before byte at of the kept text, the removed rune, or with
// esc the whole escape sequence (where Block's ␛ starts at at).
type holeAt struct {
	at   int
	text string
	esc  bool
}

// trace records where cleanTrace removes what. A step reads the holes of
// the step before (in) and writes them, at their places in its own output,
// to out, with the ones it adds. Every method does nothing on a nil trace,
// so Block's path records nothing.
type trace struct {
	in   []holeAt
	next int
	out  []holeAt
}

// step makes the holes written so far the input of the next step.
func (t *trace) step() *trace {
	if t == nil {
		return nil
	}
	t.in, t.next, t.out = t.out, 0, nil
	return t
}

// removed records that the rune r was removed at w of the output.
func (t *trace) removed(w int, r rune) {
	if t != nil {
		t.out = append(t.out, holeAt{at: w, text: string(r)})
	}
}

// escape records that the escape sequence seq was removed at w of the
// output, where Block writes ␛.
func (t *trace) escape(w int, seq string) {
	if t != nil {
		t.out = append(t.out, holeAt{at: w, text: seq, esc: true})
	}
}

// move places the input's holes at or before o (the step's input) at w of
// its output: before what the step writes for o next.
func (t *trace) move(o, w int) {
	if t == nil {
		return
	}
	for ; t.next < len(t.in) && t.in[t.next].at <= o; t.next++ {
		h := t.in[t.next]
		h.at = w
		t.out = append(t.out, h)
	}
}

// copy writes s[from:to] to b unchanged, the holes inside it keeping
// their places in it.
func (t *trace) copy(b *strings.Builder, s string, from, to int) {
	if t != nil {
		for ; t.next < len(t.in) && t.in[t.next].at < to; t.next++ {
			h := t.in[t.next]
			h.at = b.Len() + max(h.at-from, 0)
			t.out = append(t.out, h)
		}
	}
	b.WriteString(s[from:to])
}
