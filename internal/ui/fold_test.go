package ui

import (
	"fmt"
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// Folding long messages (slice M3.4a2, docs/briefs/M3.4a2.md, C1 to C16).

// lines is n lines "line 1" to "line n", each a drawn line.
func lines(n int) string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("line %d", i+1)
	}
	return strings.Join(out, "\n")
}

// foldRecs is a short message of bob's, then alice's reply to it of n lines
// with a reaction: the newest message.
func foldRecs(n int) []rec {
	bob := rec{id: at(0, 9, 10), from: "bob", name: "Bob", text: "can we ship today?"}
	long := rec{id: at(0, 9, 20), from: "alice", name: "Alice", text: lines(n),
		extra:     map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(bob.id)}},
		reactions: map[string][]string{"bob": {"👍"}}}
	return []rec{bob, long}
}

// fillRecs is foldRecs(40) after 12 older messages, so that the pane is
// full and its rows keep their place on screen.
func fillRecs() []rec { return append(bigRoom(12), foldRecs(40)...) }

// the marker row, at 40 lines.
const marker40 = "… 30 more lines · Enter"

// paneRow is the screen row of the pane that holds s, -1 for none.
func paneRow(m *Shell, s string) int {
	if _, y, ok := paneCell(m, s); ok {
		return y
	}
	return -1
}

func dark() tea.Msg { return tea.BackgroundColorMsg{Color: color.RGBA{0x16, 0x18, 0x1b, 0xff}} }

// C1, C3: a message over 30 lines shows its quote, 10 lines, the marker and
// its reactions; behind ▶ and the tint when selected; ASCII; unfolded.
func TestFoldGolden(t *testing.T) {
	notice := serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
		RoomID: "g", From: &proto.User{UserID: "~server"}, Body: &proto.Body{Text: proto.Some(lines(40))}}}}
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
		run  func(m *Shell)
	}{
		{"fold100", Options{}, 100, 30, func(m *Shell) {}},
		{"select100", Options{}, 100, 30, func(m *Shell) { feed(m, dark()); keys(m, "esc") }},
		{"selectnocolor44", Options{NoColor: true}, 44, 24, func(m *Shell) { keys(m, "esc") }},
		{"selectascii100", Options{ASCII: true, NoColor: true}, 100, 30, func(m *Shell) { keys(m, "esc") }},
		{"foldascii44", Options{ASCII: true, NoColor: true}, 44, 24, func(m *Shell) {}},
		{"unfold100", Options{}, 100, 30, func(m *Shell) { feed(m, dark()); keys(m, "esc", "enter", "1") }},
		{"unfoldascii44", Options{ASCII: true, NoColor: true}, 44, 24, func(m *Shell) { keys(m, "esc", "enter", "1") }},
		{"notice100", Options{}, 100, 30, func(m *Shell) { feed(m, notice); feed(m, dark()); keys(m, "esc") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := paneShell(tc.o, tc.w, tc.h, foldRecs(40)...)
			tc.run(m)
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// C1, C3: the plain shape of a folded message: header, quote, 10 lines,
// the marker (30 more), reactions; none of the rest.
func TestFoldShape(t *testing.T) {
	m := paneShell(Options{}, 100, 30, foldRecs(40)...)
	s := plainScreen(m)
	for _, want := range []string{"↪ Bob", "line 1", "line 10", marker40, "👍"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "line 11") {
		t.Errorf("line 11 is drawn:\n%s", s)
	}
	h, q, l10, mk, re := paneRow(m, "Alice"), paneRow(m, "↪ Bob"), paneRow(m, "line 10"), paneRow(m, marker40), paneRow(m, "👍")
	if q != h+1 || l10 != q+10 || mk != l10+1 || re != mk+1 {
		t.Errorf("rows: header %d, quote %d, line 10 at %d, marker %d, reactions %d", h, q, l10, mk, re)
	}
	a := paneShell(Options{ASCII: true}, 100, 30, foldRecs(40)...)
	if s := plainScreen(a); !strings.Contains(s, "... 30 more lines - Enter") {
		t.Errorf("ASCII marker:\n%s", s)
	}
	// Exactly 30 lines do not fold; 31 do.
	if s := plainScreen(paneShell(Options{}, 100, 30, foldRecs(30)...)); strings.Contains(s, "more lines") {
		t.Errorf("30 lines folded:\n%s", s)
	}
	if s := plainScreen(paneShell(Options{}, 100, 30, foldRecs(31)...)); !strings.Contains(s, "… 21 more lines · Enter") {
		t.Errorf("31 lines:\n%s", s)
	}
}

// C2: the count is of lines as drawn at the pane's width; embed labels
// count; the quote, the header and the reactions do not.
func TestFoldCountsDrawnLines(t *testing.T) {
	para := rec{id: at(0, 9, 20), from: "alice", name: "Alice", text: strings.TrimSpace(strings.Repeat("word ", 400))}
	if s := plainScreen(paneShell(Options{}, 44, 24, para)); !strings.Contains(s, "more lines") {
		t.Errorf("a long paragraph at 44 columns did not fold:\n%s", s)
	}
	if s := plainScreen(paneShell(Options{}, 200, 24, para)); strings.Contains(s, "more lines") {
		t.Errorf("the same paragraph at 200 columns folded:\n%s", s)
	}
	var embeds []any
	for i := range 8 {
		embeds = append(embeds, map[string]any{"kind": "image", "title": fmt.Sprintf("pic%d", i)})
	}
	withEmbeds := rec{id: at(0, 9, 20), from: "alice", name: "Alice",
		extra: map[string]any{"body": map[string]any{"text": lines(25), "embeds": embeds}}}
	if s := plainScreen(paneShell(Options{}, 100, 30, withEmbeds)); !strings.Contains(s, "… 23 more lines · Enter") {
		t.Errorf("25 lines and 8 labels (33) did not fold by 23:\n%s", s)
	}
	// 30 lines, a quote and reactions: the quote and reactions are not counted.
	if s := plainScreen(paneShell(Options{}, 100, 30, foldRecs(30)...)); strings.Contains(s, "more lines") {
		t.Errorf("30 lines with a quote and a reaction folded:\n%s", s)
	}
}

// C4: your own messages and the server's notices fold; an outbox row never.
func TestFoldWhichRows(t *testing.T) {
	own := rec{id: at(0, 9, 20), from: "ada", name: "Ada", text: lines(40)}
	if s := plainScreen(paneShell(Options{}, 100, 30, own)); !strings.Contains(s, marker40) {
		t.Errorf("your own message did not fold:\n%s", s)
	}
	m := paneShell(Options{}, 100, 30, rec{id: at(0, 9, 20), from: "bob", name: "Bob", text: "hi"})
	feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
		RoomID: "g", From: &proto.User{UserID: "~private"}, Body: &proto.Body{Text: proto.Some(lines(40))}}}})
	if s := plainScreen(m); !strings.Contains(s, marker40) {
		t.Errorf("a notice did not fold:\n%s", s)
	}
	// A post of yours that waits: drawn whole.
	o, _ := replyShell(Options{}, 100, 40)
	e := post(1, lines(40), client.Queued)
	e.Post.RoomID = "g"
	feed(o, outboxOf(e))
	s := plainScreen(o)
	if strings.Contains(s, "more lines") {
		t.Errorf("an outbox row folded:\n%s", s)
	}
	for _, it := range o.items() {
		if (it.out != nil || it.local != nil || it.echo != nil) && it.foldable() {
			t.Errorf("a block row is foldable: %+v", it.key)
		}
	}
	// The client's own notice, a command's echo and a sent row: blocks,
	// drawn whole.
	b := paneShell(Options{}, 100, 160, rec{id: at(0, 9, 20), from: "bob", name: "Bob", text: "hi"})
	b.addOwn(b.cur, lines(40), false, false)
	p := b.paneOf(b.cur)
	b.seq++
	p.echoes = append(p.echoes, echoNote{key: itemKey{b.noticeAfter(p), b.seq, 0}, text: "/x\n" + lines(40)})
	b.seq++
	p.sent = append(p.sent, sentNote{key: itemKey{b.noticeAfter(p), b.seq, 0}, id: store.LogID(at(0, 9, 50)), text: lines(40)})
	p.dirty = true
	if s := plainScreen(b); strings.Contains(s, "more lines") {
		t.Errorf("an own notice, echo or sent row folded:\n%s", s)
	}
	kinds := map[string]bool{}
	for _, it := range b.items() {
		switch {
		case it.own:
			kinds["own"] = true
		case it.echo != nil:
			kinds["echo"] = true
		case it.out != nil && it.out.sent:
			kinds["sent"] = true
		default:
			continue
		}
		if it.foldable() {
			t.Errorf("a block row is foldable: own %v echo %v out %v", it.own, it.echo != nil, it.out != nil)
		}
	}
	if len(kinds) != 3 {
		t.Errorf("rows seeded: %v, want own, echo and sent", kinds)
	}
	// A tombstone does not fold.
	gone := rec{id: at(0, 9, 20), from: "bob", name: "Bob", text: lines(40)}
	gone.log, gone.extra = at(0, 9, 30), map[string]any{"deleted": true}
	g := paneShell(Options{}, 100, 30, gone)
	for _, it := range g.items() {
		if it.foldable() {
			t.Errorf("a tombstone is foldable")
		}
	}
}

// C5: Enter unfolds and folds again; on a short message it does nothing.
func TestFoldEnterToggles(t *testing.T) {
	m := paneShell(Options{}, 100, 30, foldRecs(40)...)
	keys(m, "esc")
	folded := plainScreen(m)
	keys(m, "enter", "1")
	open := plainScreen(m)
	if !strings.Contains(open, "line 12") || strings.Contains(open, "more lines") {
		t.Errorf("Enter did not unfold:\n%s", open)
	}
	keys(m, "enter", "1")
	if got := plainScreen(m); got != folded {
		t.Errorf("Enter again did not fold it back:\n%s\nwant\n%s", got, folded)
	}
	keys(m, "k") // bob's short message
	before := plainScreen(m)
	keys(m, "enter", "esc") // M4.1e2: the menu, with no fold row
	if got := plainScreen(m); got != before || len(m.unfolded) != 0 {
		t.Errorf("Enter on a short message changed something:\n%s", got)
	}
}

// C6: a second tap on the selected message, on its marker too, opens the
// menu, whose first row toggles (M4.1e2); a first tap only selects.
func TestFoldTapToggles(t *testing.T) {
	for _, on := range []string{"line 3", marker40} {
		t.Run(on, func(t *testing.T) {
			m := paneShell(Options{}, 100, 30, foldRecs(40)...)
			keys(m, "esc", "k") // bob's message selected
			tapText(t, m, on)
			if k := index(m.items(), m.pv.sel); k != 1 || len(m.unfolded) != 0 || !strings.Contains(plainScreen(m), marker40) {
				t.Fatalf("the first tap: item %d selected, %d unfolded", k, len(m.unfolded))
			}
			tapText(t, m, on) // M4.1e2: the menu
			tapRow(t, m, "Unfold")
			if len(m.unfolded) != 1 || strings.Contains(plainScreen(m), "more lines") {
				t.Fatalf("the second tap did not unfold:\n%s", plainScreen(m))
			}
			tapText(t, m, "line 3")
			tapRow(t, m, "Fold")
			if len(m.unfolded) != 0 || !strings.Contains(plainScreen(m), marker40) {
				t.Errorf("the third tap did not fold:\n%s", plainScreen(m))
			}
		})
	}
}

// C7: unfolded stays across a width change, a room switch and back, and a
// new snapshot; a new Shell shows it folded.
func TestFoldStateLasts(t *testing.T) {
	recs := foldRecs(40)
	m := paneShell(Options{}, 100, 30, recs...)
	keys(m, "esc", "enter", "1")
	feed(m, tea.WindowSizeMsg{Width: 90, Height: 30})
	if strings.Contains(plainScreen(m), "more lines") {
		t.Errorf("a width change folded it:\n%s", plainScreen(m))
	}
	keys(m, "ctrl+k")
	keys(m, typed("ops")...)
	keys(m, "enter")
	if m.cur.id != "o" {
		t.Fatalf("current %q", m.cur.id)
	}
	keys(m, "ctrl+k")
	keys(m, typed("general")...)
	keys(m, "enter")
	if m.cur.id != "g" || strings.Contains(plainScreen(m), "more lines") {
		t.Errorf("after a switch and back (%q):\n%s", m.cur.id, plainScreen(m))
	}
	edited := recs[1]
	edited.log = edited.id + 5000
	edited.text += "\nmore"
	feed(m, serverMsg{0, viewOf(recs[0], edited)})
	if strings.Contains(plainScreen(m), "more lines") {
		t.Errorf("a new snapshot folded it:\n%s", plainScreen(m))
	}
	if s := plainScreen(paneShell(Options{}, 100, 30, recs...)); !strings.Contains(s, "more lines") {
		t.Errorf("a new Shell shows it unfolded:\n%s", s)
	}
}

// C8: an unfolded message of 30 lines or fewer at the current width is
// drawn whole and offers no Enter; at a narrower width it is unfolded.
func TestFoldWidthChange(t *testing.T) {
	para := rec{id: at(0, 9, 20), from: "alice", name: "Alice", text: strings.TrimSpace(strings.Repeat("word ", 400))}
	m := paneShell(Options{}, 44, 24, para)
	keys(m, "esc")
	if h := m.foldHint(); h != "Enter unfold" {
		t.Fatalf("hint %q", h)
	}
	keys(m, "enter", "1")
	if h := m.foldHint(); h != "Enter fold" || strings.Contains(plainScreen(m), "more lines") {
		t.Fatalf("hint %q:\n%s", h, plainScreen(m))
	}
	feed(m, tea.WindowSizeMsg{Width: 200, Height: 24})
	if h := m.foldHint(); h != "" || strings.Contains(plainScreen(m), "more lines") {
		t.Errorf("wide: hint %q:\n%s", h, plainScreen(m))
	}
	keys(m, "enter", "esc") // the menu has no fold row here
	if len(m.unfolded) != 1 {
		t.Errorf("Enter at 200 columns changed the state")
	}
	feed(m, tea.WindowSizeMsg{Width: 44, Height: 24})
	if h := m.foldHint(); h != "Enter fold" || strings.Contains(plainScreen(m), "more lines") {
		t.Errorf("narrow again: hint %q:\n%s", h, plainScreen(m))
	}
}

// C9: unfolding keeps the header's screen row; at the newest rows the pane
// is held, and a message that arrives brings the newer row.
func TestFoldUnfoldKeepsHeader(t *testing.T) {
	recs := fillRecs()
	m := paneShell(Options{}, 100, 30, recs...)
	keys(m, "esc")
	row := paneRow(m, "Alice")
	keys(m, "enter", "1")
	if got := paneRow(m, "Alice"); got != row {
		t.Fatalf("the header moved from row %d to %d:\n%s", row, got, plainScreen(m))
	}
	if m.pv.bottom || !m.pv.anchored {
		t.Errorf("not held: bottom %v anchored %v", m.pv.bottom, m.pv.anchored)
	}
	before := plainScreen(m)
	recs = append(recs, rec{id: at(0, 9, 40), from: "carol", name: "Carol", text: "new one"})
	feed(m, serverMsg{0, viewOf(recs...)})
	after := plainScreen(m)
	if !strings.Contains(after, "↓ 1 newer message · G") {
		t.Errorf("no newer row:\n%s", after)
	}
	if got := paneRow(m, "Alice"); got != row {
		t.Errorf("the arrival moved the view: header at %d, was %d", got, row)
	}
	// The rows above the newer row are as they were.
	b, a := strings.Split(before, "\n"), strings.Split(after, "\n")
	newer := paneRow(m, "↓ 1 newer message")
	if newer < 0 || len(a) != len(b) {
		t.Fatalf("newer row %d, %d rows, were %d", newer, len(a), len(b))
	}
	for y := range newer {
		if a[y] != b[y] {
			t.Errorf("row %d changed:\n%q\nwas\n%q", y, a[y], b[y])
		}
	}
}

// C10: folding again with no move since puts the pane back, at its newest
// rows if it was there, also after a message arrived meanwhile.
func TestFoldFoldAgainRestores(t *testing.T) {
	recs := fillRecs()
	t.Run("newest rows", func(t *testing.T) {
		m := paneShell(Options{}, 100, 30, recs...)
		keys(m, "esc")
		want := plainScreen(m)
		keys(m, "enter", "1", "enter", "1")
		if got := plainScreen(m); got != want || !m.pv.bottom {
			t.Errorf("not put back (bottom %v):\n%s\nwant\n%s", m.pv.bottom, got, want)
		}
	})
	t.Run("an arrival meanwhile", func(t *testing.T) {
		m := paneShell(Options{}, 100, 30, recs...)
		keys(m, "esc", "enter", "1")
		feed(m, serverMsg{0, viewOf(append(recs, rec{id: at(0, 9, 40), from: "carol", name: "Carol", text: "new one"})...)})
		keys(m, "enter", "1")
		if s := plainScreen(m); !m.pv.bottom || !strings.Contains(s, "new one") {
			t.Errorf("the pane is not at its newest rows (bottom %v):\n%s", m.pv.bottom, s)
		}
	})
	t.Run("scrolled back", func(t *testing.T) {
		// The long message selected with older ones above it and newer
		// ones below: the pane is scrolled back.
		recs := append(bigRoom(10), foldRecs(40)...)
		for i := range 20 {
			recs = append(recs, rec{id: at(0, 9, 30+i), from: "carol", name: "Carol", text: fmt.Sprintf("after %d", i)})
		}
		m := paneShell(Options{}, 100, 30, recs...)
		k := messageAt(m.items(), store.LogID(foldRecs(40)[1].id))
		keys(m, "esc", "g")
		for i := 0; index(m.items(), m.pv.sel) < k; i++ {
			if i > 100 {
				t.Fatal("the long message is not reached")
			}
			keys(m, "j")
		}
		want := plainScreen(m)
		keys(m, "enter", "1", "enter", "1")
		if got := plainScreen(m); got != want {
			t.Errorf("not put back:\n%s\nwant\n%s", got, want)
		}
	})
}

// C11: folding again after a move keeps the header's screen row, or makes
// the header the top row when it is above the view.
func TestFoldFoldAgainAfterMove(t *testing.T) {
	t.Run("a Space puts the header above the view", func(t *testing.T) {
		m := paneShell(Options{}, 100, 16, fillRecs()...)
		keys(m, "esc", "enter", "1", "space")
		if paneRow(m, "Alice") >= 0 {
			t.Fatalf("the header is still in view:\n%s", plainScreen(m))
		}
		keys(m, "enter", "1")
		if got := paneRow(m, "Alice"); got != 0 {
			t.Errorf("the header is at %d, want the top row:\n%s", got, plainScreen(m))
		}
	})
	t.Run("a move out and back keeps the header's row", func(t *testing.T) {
		m := paneShell(Options{}, 100, 16, fillRecs()...)
		keys(m, "esc", "enter", "1")
		keys(m, "k", "j")
		row := paneRow(m, "Alice")
		keys(m, "enter", "1")
		if got := paneRow(m, "Alice"); got != row {
			t.Errorf("the header moved from %d to %d:\n%s", row, got, plainScreen(m))
		}
	})
	t.Run("a key that changes nothing is no move", func(t *testing.T) {
		// The long message is the newest: j stays on it and the top row
		// stays, so the header keeps its row and folding again puts the
		// pane back (B7: only a key that changed the selection or the top
		// row moved it; found by the code review: the view jumped).
		m := paneShell(Options{}, 100, 30, fillRecs()...)
		keys(m, "esc")
		want := plainScreen(m)
		keys(m, "enter", "1")
		row, unfolded := paneRow(m, "Alice"), plainScreen(m)
		keys(m, "j")
		if got := plainScreen(m); got != unfolded {
			t.Fatalf("j moved the view (header at %d, was %d):\n%s", paneRow(m, "Alice"), row, got)
		}
		if !m.foldBack.ok {
			t.Errorf("the saved view did not survive a key that changed nothing")
		}
		keys(m, "enter", "1")
		if got := plainScreen(m); got != want || !m.pv.bottom {
			t.Errorf("not put back (bottom %v):\n%s\nwant\n%s", m.pv.bottom, got, want)
		}
	})
	t.Run("a resize is a move", func(t *testing.T) {
		m := paneShell(Options{}, 100, 30, fillRecs()...)
		keys(m, "esc", "enter", "1")
		feed(m, tea.WindowSizeMsg{Width: 100, Height: 26})
		feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
		if m.foldBack.ok {
			t.Errorf("the saved view survived a resize")
		}
	})
	t.Run("leaving selection mode is a move", func(t *testing.T) {
		m := paneShell(Options{}, 100, 30, fillRecs()...)
		keys(m, "esc", "enter", "1", "i", "esc")
		if m.foldBack.ok {
			t.Errorf("the saved view survived leaving selection mode")
		}
	})
}

// C12: the hint names Enter and, last, r reply (M4.1e2, B15); what Enter's
// first row does follows the fold.
func TestFoldHint(t *testing.T) {
	m := paneShell(Options{}, 100, 30, foldRecs(40)...)
	keys(m, "esc")
	g := unicodeShell
	h := m.selectionHints(g, true, false)
	if !strings.HasPrefix(h[0], "Enter actions · i write · ? help · j/k move · ← rooms · r reply") {
		t.Errorf("hint %q", h[0])
	}
	if h[len(h)-1] != "Enter actions" {
		t.Errorf("forms %q", h)
	}
	if !strings.Contains(plainScreen(m), "Enter actions · i write") || m.foldHint() != "Enter unfold" {
		t.Errorf("status bar, fold %q:\n%s", m.foldHint(), plainScreen(m))
	}
	keys(m, "enter", "1")
	if h := m.foldHint(); h != "Enter fold" {
		t.Errorf("unfolded %q", h)
	}
	keys(m, "k")
	if h := m.foldHint(); h != "" {
		t.Errorf("a short message folds: %q", h)
	}
	// A notice has no r reply.
	n := paneShell(Options{}, 100, 30, rec{id: at(0, 9, 20), from: "bob", name: "Bob", text: "hi"})
	feed(n, serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
		RoomID: "g", From: &proto.User{UserID: "~private"}, Body: &proto.Body{Text: proto.Some(lines(40))}}}})
	keys(n, "esc")
	if h := n.selectionHints(g, true, false); !strings.HasPrefix(h[0], "Enter actions · i write") || strings.Contains(h[0], "reply") {
		t.Errorf("notice hint %q", h[0])
	}
}

// C14: j and k step over a folded message as one stop; v shows it whole.
func TestFoldOneStopAndView(t *testing.T) {
	recs := append(foldRecs(40), rec{id: at(0, 9, 30), from: "carol", name: "Carol", text: "after"})
	m := paneShell(Options{}, 100, 30, recs...)
	keys(m, "esc", "k")
	if k := index(m.items(), m.pv.sel); k != 1 {
		t.Fatalf("k: item %d, want the folded message (1)", k)
	}
	keys(m, "k")
	if k := index(m.items(), m.pv.sel); k != 0 {
		t.Errorf("k past it: item %d", k)
	}
	keys(m, "j", "v")
	s := plainScreen(m)
	if !strings.Contains(s, "line 12") || strings.Contains(s, "more lines") {
		t.Errorf("v lacks line 12:\n%s", s)
	}
}

// C15: a folded message of 5,000 drawn lines lays out its header, quote,
// 10 lines, the marker and its reactions, and is rendered once.
func TestFoldWorkBound(t *testing.T) {
	m := paneShell(Options{}, 100, 30, foldRecs(5000)...)
	p := m.panes[m.cur]
	w, n := m.paneSize()
	c := m.viewLayout(w, n)
	k := len(p.items) - 1
	if rows := c.last[k] - c.first[k] + 1; rows != 1+1+10+1+1 {
		t.Errorf("the message lays out %d rows, want 14", rows)
	}
	it := &p.items[k]
	a := m.body(p, it, w)
	keys(m, "esc", "enter", "1", "enter", "1")
	b := m.body(p, it, w)
	if len(a) < 5000 || &a[0] != &b[0] {
		t.Errorf("the body was rendered again (%d lines)", len(a))
	}
	if it := len(m.itemRows(p, w, k, make([]bool, len(p.items)), make([]bool, len(p.items)))); it != 13 {
		t.Errorf("itemRows says %d, want 13 (no header, in no group)", it)
	}
}

// itemRows and the layout agree for a folded and an unfolded message.
func TestFoldItemRowsAgree(t *testing.T) {
	m := paneShell(Options{}, 72, 30, foldRecs(45)...)
	for range 2 {
		p := m.panes[m.cur]
		w, _ := m.paneSize()
		newDay, head := m.groups(p)
		c := m.layoutItems(p, w, 0, len(p.items), newDay, head, nil, m.clock())
		total := 0
		for k := range p.items {
			total += len(m.itemRows(p, w, k, newDay, head))
		}
		if total != len(c.rows) {
			t.Errorf("itemRows sum %d, layout %d rows", total, len(c.rows))
		}
		keys(m, "esc", "enter", "1")
	}
}

// C16 (S-M11): a hostile text over 40 lines draws clean, with a marker
// after the payload.
func TestFoldHostile(t *testing.T) {
	run := func(h string) *Shell {
		text := strings.Repeat(h+"MARK\n", 40)
		return paneShell(Options{}, 100, 30, rec{id: at(0, 9, 20), from: "mal", name: "Mal", text: text})
	}
	plain := screen(run(""))
	for _, h := range []string{hostile.CSI, hostile.OSC, hostile.Escapes, hostile.C1, hostile.C0, hostile.Bidi, hostile.All} {
		m := run(h)
		s := screen(m)
		if !strings.Contains(ansi.Strip(s), "more lines") || !strings.Contains(ansi.Strip(s), "MARK") {
			t.Errorf("no marker or payload seen:\n%s", ansi.Strip(s))
		}
		hostile.Check(t, "fold", s, hostile.Styles(plain))
		checkGrid(t, m, 100, 30)
	}
}

// N170: folded, a message's embed labels and its "(edited)" mark past the
// tenth body line are hidden until it is unfolded (or shown with v); the
// marker counts them.
func TestN170_FoldHidesLabelsAndEdited(t *testing.T) {
	embeds := []any{
		map[string]any{"kind": "image", "title": "pic0"},
		map[string]any{"kind": "image", "title": "pic1"},
	}
	r := rec{id: at(0, 9, 20), log: at(0, 9, 25), from: "alice", name: "Alice",
		extra: map[string]any{"body": map[string]any{"text": lines(40), "embeds": embeds}}}
	m := paneShell(Options{}, 100, 80, r)
	s := plainScreen(m)
	if !strings.Contains(s, "… 32 more lines · Enter") {
		t.Fatalf("40 lines and 2 labels did not fold by 32:\n%s", s)
	}
	if strings.Contains(s, "pic") || strings.Contains(s, "(edited)") {
		t.Errorf("folded, the labels or (edited) show:\n%s", s)
	}
	keys(m, "esc", "enter", "1")
	s = plainScreen(m)
	if !strings.Contains(s, "pic0") || !strings.Contains(s, "pic1") || !strings.Contains(s, "(edited)") {
		t.Errorf("unfolded, the labels or (edited) are missing:\n%s", s)
	}
}
