package ui

import (
	"strings"
	"testing"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// fix-edit-load-keeps-tabs (docs/briefs/fix-edit-load-keeps-tabs.md): `e`
// loads a message's text with its tabs, removes what the input can't
// hold without a marker, and says so once.

// N177: a loaded tab stays a tab in the input and in the save; an escape
// sequence and other hidden characters go without a ␛ marker or any other
// added character, and the status bar says `hidden characters removed`.
func TestN177_EditLoadKeepsTabsDropsEscapes(t *testing.T) {
	// Tabs only: loaded as they are, no note, saved with them.
	code := "if x {\n\treturn\n}"
	tab := rec{id: at(4, 14, 22), from: "ada", name: "Ada", text: code}
	m, _, l := editShell(Options{}, 100, 30, tab, bobRec)
	editOnAda(m)
	if !m.editing() || string(m.draft) != code {
		t.Fatalf("editing %v, draft %q, want %q", m.editing(), string(m.draft), code)
	}
	if got := noteText(m); got != "" {
		t.Errorf("tabs only: note %q, want none", got)
	}
	keys(m, typed("!")...)
	keys(m, "enter")
	if len(l.calls) != 1 || l.calls[0].text != code+"!" {
		t.Errorf("saved %+v, want text %q", l.calls, code+"!")
	}

	// An escape sequence, a bidi control and U+2028: removed (the line
	// separator a line break), a tab kept, nothing added.
	h := rec{id: at(4, 14, 22), from: "ada", name: "Ada", text: "a\tb\x1b[31mc\u202ed\u2028e"}
	m, _, l = editShell(Options{}, 100, 30, h, bobRec)
	editOnAda(m)
	if want := "a\tbcd\ne"; string(m.draft) != want {
		t.Errorf("draft %q, want %q", string(m.draft), want)
	}
	if got := noteText(m); got != "hidden characters removed" {
		t.Errorf("note %q, want %q", got, "hidden characters removed")
	}
	keys(m, typed("!")...)
	keys(m, "enter")
	if len(l.calls) != 1 || l.calls[0].text != "a\tbcd\ne!" {
		t.Errorf("saved %+v", l.calls)
	}
}

// A combining mark with no base is loaded as it is: the input adds no ◌
// to the text it saves.
func TestEditLoadAddsNoBaseMark(t *testing.T) {
	text := "\u0301x"
	r := rec{id: at(4, 14, 22), from: "ada", name: "Ada", text: text}
	m, _, _ := editShell(Options{}, 100, 30, r, bobRec)
	editOnAda(m)
	if string(m.draft) != text {
		t.Errorf("draft %q, want %q", string(m.draft), text)
	}
	if got := noteText(m); got != "" {
		t.Errorf("note %q, want none", got)
	}
}

// The input draws a loaded tab as spaces to the next stop of 4 columns,
// as the message pane does, and its cursor stands past them.
func TestInputDrawsTab(t *testing.T) {
	rows, cr, cc := inputLayout([]rune("a\tb"), 2, 40)
	if len(rows) != 1 || cr != 0 || cc != 4 {
		t.Errorf("rows %d, cursor %d,%d; want 1 row, cursor 0,4", len(rows), cr, cc)
	}
	tab := rec{id: at(4, 14, 22), from: "ada", name: "Ada", text: "a\tb"}
	m, _, _ := editShell(Options{}, 100, 30, tab, bobRec)
	editOnAda(m)
	rs := strings.Split(plainScreen(m), "\n")
	if in := rs[len(rs)-2]; !strings.HasPrefix(in, "› a   b") {
		t.Errorf("input row %q, want it to start %q", in, "› a   b")
	}
	checkGrid(t, m, 100, 30)
}

// F5: Enter on a loaded text sends nothing, tabs or removals or not.
func TestEditLoadUnchangedSendsNothing(t *testing.T) {
	for _, text := range []string{"if x {\n\treturn\n}", "a\tb\x1b[31mc\u202ed\r\ne"} {
		r := rec{id: at(4, 14, 22), from: "ada", name: "Ada", text: text}
		m, _, l := editShell(Options{}, 100, 30, r, bobRec)
		editOnAda(m)
		keys(m, "enter")
		if m.editing() || len(l.calls) != 0 {
			t.Errorf("%q: editing %v, calls %v", text, m.editing(), l.calls)
		}
	}
}

// F4: a tab typed or pasted into the input is a space; the long text
// wins over the note (F2).
func TestInputTypedTabIsSpace(t *testing.T) {
	// Tab is the completion key in the input, never a character: a typed
	// tab is one only through insert.
	m, _, _ := editShell(Options{}, 100, 30)
	keys(m, "a")
	m.insert("\t")
	feed(m, tea.PasteMsg{Content: "b\tc"})
	if got := string(m.draft); got != "a b c" {
		t.Errorf("draft %q, want %q", got, "a b c")
	}
	if got := cleanTyped("x\ty"); got != "x y" {
		t.Errorf("cleanTyped %q", got)
	}
	long := rec{id: at(4, 14, 22), from: "ada", name: "Ada", text: "\x1b[1m" + strings.Repeat("a", maxDraft+1)}
	m, _, _ = editShell(Options{}, 100, 30, long, bobRec)
	editOnAda(m)
	if m.editing() || noteText(m) != "too long to edit here" {
		t.Errorf("editing %v, note %q", m.editing(), noteText(m))
	}
}

// F3: a tab wraps as a cluster does, the next stop counted from its row's
// start; Backspace removes it whole; the grid holds at 44 and 100.
func TestInputTabWrapsAndEdits(t *testing.T) {
	rows, cr, cc := inputLayout([]rune("abcd\te"), 6, 6)
	if len(rows) != 2 || cr != 1 || cc != 5 {
		t.Errorf("rows %d, cursor %d,%d; want 2 rows, cursor 1,5", len(rows), cr, cc)
	}
	rows, _, _ = inputLayout([]rune("ab\tc\td"), 6, 40)
	if len(rows) != 1 {
		t.Errorf("rows %d", len(rows))
	}
	tab := rec{id: at(4, 14, 22), from: "ada", name: "Ada", text: "a\tb"}
	for _, w := range []int{44, 100} {
		m, _, _ := editShell(Options{}, w, 30, tab, bobRec)
		editOnAda(m)
		checkGrid(t, m, w, 30)
		keys(m, "left")
		keys(m, "backspace")
		if string(m.draft) != "ab" {
			t.Errorf("draft %q after one Backspace", string(m.draft))
		}
	}
}

// C9: many tabs, and tabs among hostile text, load and draw within the
// input's bounds, and no control reaches the screen.
func TestEditLoadManyTabs(t *testing.T) {
	r := rec{id: at(4, 14, 22), from: "ada", name: "Ada", text: strings.Repeat("\t", 256<<10)}
	m, _, _ := editShell(Options{}, 44, 30, r, bobRec)
	editOnAda(m)
	if !m.editing() || len(m.draft) > maxDraft {
		t.Fatalf("editing %v, draft %d runes", m.editing(), len(m.draft))
	}
	checkGrid(t, m, 44, 30)
	if strings.ContainsRune(screen(m), '\t') {
		t.Error("a tab on the screen")
	}
	// Escape sequences, bidi controls, C0 and C1 controls among tabs: none
	// reaches the screen.
	hostile := strings.Repeat("\t\x1b]0;title\x07\x1b[2J\u202e\u2066\x00\x07\u0085\u009b31m", 64) + "x"
	r = rec{id: at(4, 14, 22), from: "ada", name: "Ada", text: hostile}
	m, _, _ = editShell(Options{}, 44, 30, r, bobRec)
	editOnAda(m)
	if !m.editing() {
		t.Fatal("hostile: not editing")
	}
	checkGrid(t, m, 44, 30)
	// The drawn frame's own styling is the only ESC: no other control, and
	// nothing of a sequence's text.
	raw := m.View().Content
	if i := strings.IndexFunc(raw, func(r rune) bool {
		return r == '\t' || r < 0x20 && r != '\n' && r != 0x1b || r >= 0x7f && r <= 0x9f ||
			r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069
	}); i >= 0 {
		t.Errorf("hostile: %q on the screen", raw[i:min(i+8, len(raw))])
	}
	for _, seq := range []string{"\x1b[2J", "\x1b]0;", "\x1b[31m", "title"} {
		if strings.Contains(raw, seq) {
			t.Errorf("hostile: raw output holds %q", seq)
		}
	}
	for _, rest := range []string{"title", "2J", "31m"} {
		if strings.Contains(plainScreen(m), rest) {
			t.Errorf("hostile: %q on the screen", rest)
		}
	}
}

// F3: the drawn row is as wide as the layout says, so the cursor at the
// end of the text stands right after it: for a mark with no base (which
// the draw shows on a ◌, as everywhere) at a row's start, after a line
// break, after a zero-width format character, and after a tab (where it
// stands on the tab's last space).
func TestInputDrawAgreesWithLayout(t *testing.T) {
	for _, d := range []string{"\u0301x", "a\n\u0301x", "a\u200b\u0301x", "\t\u0301\tx", "\u0301\tx", "ab\t\u0301"} {
		rows, cr, cc := inputLayout([]rune(d), len([]rune(d)), 40)
		if got := dimRange(rows[cr], 0, 0, nil).width(); got != cc {
			t.Errorf("%q: row %q drawn %d cells, cursor at %d", d, rows[cr].text, got, cc)
		}
	}
	// A faint paste or a mention span that starts or ends at a mark: the
	// row draws as wide still, with no ◌ the layout doesn't count.
	for _, c := range []struct {
		d        string
		from, to int
		spans    []runSpan
	}{
		{"\t\u0301x", 1, 2, nil},
		{"\thello\u0301x", 1, 6, nil},
		{"ab\u0301\u0302c", 2, 5, nil},
		{"@bob\u0301 x", 0, 0, []runSpan{{0, 4}}},
		{"x\t\u0301y", 0, 0, []runSpan{{0, 2}}},
	} {
		rows, cr, cc := inputLayout([]rune(c.d), len([]rune(c.d)), 40)
		if got := dimRange(rows[cr], c.from, c.to, c.spans).width(); got != cc {
			t.Errorf("%q faint %d..%d spans %v: drawn %d cells, cursor at %d", c.d, c.from, c.to, c.spans, got, cc)
		}
	}
	r := rec{id: at(4, 14, 22), from: "ada", name: "Ada", text: "\u0301x"}
	m, _, _ := editShell(Options{}, 100, 30, r, bobRec)
	editOnAda(m)
	if _, _, cc := inputLayout(m.draft, m.pos(), 100); cc != 2 {
		t.Errorf("cursor at %d, want 2 (after ◌́x)", cc)
	}
	checkGrid(t, m, 100, 30)
}

// FuzzInputLayoutLoaded: for a draft as an edit loads it (tabs, wide
// clusters, marks with no base), at any width down to 1, each row draws
// as wide as the layout measures it, at most the width unless it is one
// cluster with cells, and the cursor is on a row, within its drawn width
// (F3); every character is in exactly one row (M4.1c, C4).
func FuzzInputLayoutLoaded(f *testing.F) {
	for _, s := range []string{"", "a\tb", "\t\u0301\tx", "\u0301x\n\u0301", "a\u200b\u0301\t中文\tx", "abcd\te\tf", "x\u0600\ty", "\U0001F468\u200d\U0001F469\t\u0301\u0302", "\thello\u0301x", "\t\u0d4e\ty", "a\u0d4e\tb"} {
		f.Add(s, uint8(10), uint8(3))
	}
	f.Add("ab\u0301c", uint8(10), uint8(2)) // a faint paste or a mention's edge at a mark
	f.Fuzz(func(t *testing.T, s string, w, at uint8) {
		width := int(w)%80 + 1
		d := []rune(sanitize.Load(s))
		pos := int(at) % (len(d) + 1)
		rows, cr, cc := inputLayout(d, pos, width)
		if cr < 0 || cr >= len(rows) || cc < 0 || cc > dimRange(rows[cr], 0, 0, nil).width() {
			t.Fatalf("%q w %d at %d: cursor %d,%d in %d rows", s, width, pos, cr, cc, len(rows))
		}
		if err := wholeRows(rows, d); err != "" {
			t.Fatalf("%q w %d at %d: %s", s, width, pos, err)
		}
		// The rows without a cursor: one at the end of a full row adds one.
		rows, _, _ = inputLayout(d, -1, width)
		for i, r := range rows {
			drawn := dimRange(r, 0, 0, nil).width()
			// A faint paste from the cursor on, or a mention up to it:
			// its edge at a mark adds no cell.
			if f := dimRange(r, pos, len(d), nil).width(); f != drawn {
				t.Fatalf("%q w %d: row %q faint from %d draws %d cells, plain %d", s, width, r.text, pos, f, drawn)
			}
			if p := dimRange(r, 0, 0, []runSpan{{0, pos}}).width(); p != drawn {
				t.Fatalf("%q w %d: row %q mention to %d draws %d cells, plain %d", s, width, r.text, pos, p, drawn)
			}
			n, at := 0, 0
			sanitize.Clusters(r.drawn(), func(c string, w int) bool {
				at += len(c)
				if strings.HasPrefix(r.drawn()[at:], "\t") {
					w = besideTabs(c, false, true) // U+0D4E joins the tab's space
				}
				if w > 0 || c == "\t" {
					n++ // a cluster with cells: zero-width ones go with it
				}
				return true
			})
			if drawn > width && n > 1 {
				t.Fatalf("%q w %d: row %q draws %d cells", s, width, r.text, drawn)
			}
			// The layout's width of row i: its cursor at the row's end, the
			// row laid out alone, where its words cannot move it (M4.1c).
			_, er, ec := inputLayout([]rune(r.text), utf8.RuneCountInString(r.text), width)
			if er == 0 && len([]rune(r.text)) > 0 && ec != drawn || er != 0 && drawn < width {
				t.Fatalf("%q w %d: row %d %q draws %d cells, laid out %d (row %d)", s, width, i, r.text, drawn, ec, er)
			}
		}
	})
}

// The other ways into the EDIT mode load by the same rule (F1, F2): `e
// edit again` on the failed text (a tab it kept stays, no note), the same
// after a change meanwhile (the current text, with the note), and Up with
// up_edits_last. `e` on a save whose message the view lacks puts its text
// into the input as a draft, not an edit (B12): there a tab is a space,
// as in any draft (F4).
func TestEditLoadOtherRoutes(t *testing.T) {
	discarding := func(m *Shell, s *outbox) {
		m.discard = func(i int, key uint64) (client.OutboxEntry, bool) {
			s.discards = append(s.discards, key)
			return client.OutboxEntry{}, true
		}
	}
	// The failed text, as the first edit loaded it.
	m, s, _ := editShell(Options{}, 100, 30)
	discarding(m, s)
	e := failed(saveOf(1, "a\tb!", client.Failed), client.Rejected)
	e.Failure.Err = &proto.Error{Code: proto.CodeDenied, Message: "no"}
	feed(m, outboxOf(e))
	keys(m, "up", "k", "e")
	if !m.editing() || string(m.draft) != "a\tb!" || noteText(m) != "" {
		t.Errorf("again: editing %v, draft %q, note %q", m.editing(), string(m.draft), noteText(m))
	}
	// Changed meanwhile: the message's current text.
	cur := rec{id: at(4, 14, 22), from: "ada", name: "Ada", text: "a\tb\x1b[31mc"}
	m, s, _ = editShell(Options{}, 100, 30, cur, bobRec)
	discarding(m, s)
	e = failed(saveOf(1, "x", client.Failed), client.Changed)
	e.Save.Message = proto.LogID(cur.id)
	feed(m, outboxOf(e))
	keys(m, "up", "k", "e")
	if !m.editing() || string(m.draft) != "a\tbc" || noteText(m) != "hidden characters removed" {
		t.Errorf("changed: editing %v, draft %q, note %q", m.editing(), string(m.draft), noteText(m))
	}
	// Up with up_edits_last.
	m, _, _ = upShell(true, bobRec, cur)
	keys(m, "up")
	if !m.editing() || string(m.draft) != "a\tbc" || noteText(m) != "hidden characters removed" {
		t.Errorf("up: editing %v, draft %q, note %q", m.editing(), string(m.draft), noteText(m))
	}
	// A pending save whose message the view lacks: a draft.
	m, s, _ = editShell(Options{}, 100, 30, bobRec)
	discarding(m, s)
	feed(m, outboxOf(saveOf(1, "if x {\n\treturn\n}", client.Queued)))
	keys(m, "up", "e")
	if m.editing() || string(m.draft) != "if x {\n return\n}" {
		t.Errorf("draft: editing %v, draft %q", m.editing(), string(m.draft))
	}
}

// F2: a message whose line ends are \r\n, a lone \r, U+2028 or U+2029
// loads without the note: the pane draws \r\n, U+2028 and U+2029 as
// breaks, a lone \r it does not show, but the input shows all four as
// breaks, so nothing hidden is removed; a real removal beside them still
// has it.
func TestEditLoadLineEndsNoNote(t *testing.T) {
	for _, c := range []struct{ text, note string }{
		{"a\r\nb\rc\u2028d\u2029e", ""},
		{"a\r\nb\u202ec", "hidden characters removed"},
	} {
		r := rec{id: at(4, 14, 22), from: "ada", name: "Ada", text: c.text}
		m, _, _ := editShell(Options{}, 100, 30, r, bobRec)
		editOnAda(m)
		if !m.editing() || noteText(m) != c.note {
			t.Errorf("%q: editing %v, note %q, want %q", c.text, m.editing(), noteText(m), c.note)
		}
	}
}
