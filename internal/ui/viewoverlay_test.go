package ui

import (
	"fmt"
	"image/color"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// viewRecs is a question and bob's markdown reply to it, which holds a
// U+202E and an escape sequence, and has reactions; then a later message.
func viewRecs() []rec {
	q := at(-1, 17, 40)
	return []rec{
		{id: q, from: "carol", name: "Carol", text: "did the deploy go out?"},
		{id: at(0, 9, 15), from: "bob", name: "Bob", markdown: true,
			text:      "Yes, `v0.4.0` is **live**.\u202Eevil\u202C and \x1b[31mred\n\n- the sidebar lists threads\n- `Ctrl+K` opens the switcher",
			extra:     map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(q)}},
			reactions: map[string][]string{"bob": {"🎉"}, "sam": {"🎉"}, "carol": {"👀"}}},
		{id: at(0, 9, 41), from: "ada", name: "Ada", text: "No rollback needed."},
	}
}

// viewOn selects the message with id in selection mode and presses v.
func viewOn(t *testing.T, m *Shell, id int64) {
	t.Helper()
	if !m.selecting() {
		keys(m, "esc")
	}
	for range 50 {
		if it := m.selItem(); it != nil && int64(it.key.id) == id && it.message() {
			keys(m, "v")
			return
		}
		keys(m, "k")
	}
	t.Fatalf("message %d not reached", id)
}

// reactorsView is a message with many reactors at 9:15: two whose kept
// names match, one not kept, and three counted but not kept (N37).
func reactorsView() client.RoomView {
	v := viewOf(rec{id: at(0, 9, 15), from: "bob", name: "Bob", text: "shipped",
		reactions: map[string][]string{"bob": {"🎉"}, "sam": {"🎉"}, "sam2": {"🎉"}, "carol": {"👀"},
			"dave": {"👀"}, "erin": {"🚀"}, "frank_the_reviewer": {"🚀"}}})
	v.Names = map[string]string{"bob": "bob", "sam": "Sam", "sam2": "Sam", "carol": "carol", "erin": "erin"}
	v.Rows[0].NotKept = 3
	return v
}

// TestViewGolden pins the view overlay (slice M2.4f2) [UX-4]: the header,
// the message as the pane draws it with no gutter from column 0, the
// placeholders in reverse video, who reacted, and the status bar's VIEW
// and q close, at 100 and 44 columns, without color and in ASCII (C5, C6,
// C8, C12).
func TestViewGolden(t *testing.T) {
	dark := tea.BackgroundColorMsg{Color: color.RGBA{0x16, 0x18, 0x1b, 0xff}}
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
		view *client.RoomView
	}{
		{"message", Options{}, 100, 24, nil},
		{"phone44", Options{}, 44, 24, nil},
		{"nocolor", Options{NoColor: true}, 72, 20, nil},
		{"ascii", Options{ASCII: true, NoColor: true}, 72, 20, nil},
		{"reactions", Options{}, 44, 16, ptr(reactorsView())},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := paneShell(tc.o, tc.w, tc.h, viewRecs()...)
			if tc.view != nil {
				m = paneShell(tc.o, tc.w, tc.h)
				feed(m, serverMsg{0, *tc.view})
			}
			feed(m, dark)
			viewOn(t, m, at(0, 9, 15))
			checkGrid(t, m, tc.w, tc.h)
			check(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

func ptr[T any](v T) *T { return &v }

// TestViewPane: the overlay covers the pane and the sidebar, from
// column 0, with the header's day words (B1, B2, B9; C6, C12).
func TestViewPane(t *testing.T) {
	m := paneShell(Options{}, 100, 24, viewRecs()...)
	viewOn(t, m, at(0, 9, 15))
	rows := strings.Split(plainScreen(m), "\n")
	if !strings.HasPrefix(rows[0], "Bob  Today 09:15") || !strings.HasPrefix(rows[1], "↪ Carol: did the deploy go out?") {
		t.Errorf("header or quote not at column 0:\n%s", strings.Join(rows, "\n"))
	}
	if strings.Contains(plainScreen(m), "general") || strings.Contains(plainScreen(m), "▏") {
		t.Errorf("the sidebar or a gutter shows:\n%s", plainScreen(m))
	}
	if last := rows[len(rows)-1]; !strings.HasPrefix(last, " VIEW ") || !strings.HasSuffix(strings.TrimSpace(last), "q close") {
		t.Errorf("status bar %q", last)
	}
	keys(m, "esc", "esc")
	viewOn(t, m, at(-1, 17, 40))
	if s := plainScreen(m); !strings.HasPrefix(s, "Carol  Yesterday 17:40") {
		t.Errorf("yesterday's header:\n%s", s)
	}
}

// B2: the day words of the header, as the day separator's.
func TestViewDayWords(t *testing.T) {
	m := paneShell(Options{}, 80, 20)
	for _, c := range []struct {
		at   int64
		want string
	}{
		{at(0, 14, 2), "Today"},
		{at(-1, 9, 15), "Yesterday"},
		{at(-2, 14, 2), "Wednesday 2 December"},
		{at(-340, 14, 2), "Monday 29 December 2025"},
	} {
		if got := m.dayWords(time.UnixMilli(c.at), paneNow); got != c.want {
			t.Errorf("%d: %q, want %q", c.at, got, c.want)
		}
	}
}

// N1 (decision 6, C7): the overlay shows ⟨U+202E⟩ where the message holds
// U+202E, in reverse video, where the pane shows nothing.
func TestN1_ViewShowsPlaceholders(t *testing.T) {
	m := paneShell(Options{}, 80, 20, rec{id: at(0, 9, 0), from: "bob", name: "Bob", text: "a\u202Eb"})
	if s := plainScreen(m); strings.Contains(s, "U+202E") {
		t.Fatalf("the pane shows a placeholder:\n%s", s)
	}
	viewOn(t, m, at(0, 9, 0))
	if s := plainScreen(m); !strings.Contains(s, "a⟨U+202E⟩b") {
		t.Errorf("no placeholder:\n%s", s)
	}
	if !strings.Contains(m.View().Content, "\x1b[7m⟨U+202E⟩") {
		t.Errorf("the placeholder is not in reverse video:\n%q", m.View().Content)
	}
}

// B5 (C8): who reacted, in the pane's order, a reactor not kept by
// user_id, two matching kept names told apart, and +3 more (N37); a
// message with no reactions has no such line.
func TestViewWhoReacted(t *testing.T) {
	m := paneShell(Options{}, 100, 24)
	feed(m, serverMsg{0, reactorsView()})
	viewOn(t, m, at(0, 9, 15))
	want := "🎉 bob, Sam (@sam), Sam (@sam2) · 👀 carol, dave · 🚀 erin, frank_the_reviewer · +3 more"
	if s := plainScreen(m); !strings.Contains(s, want) {
		t.Errorf("no %q:\n%s", want, s)
	}
	keys(m, "esc", "esc")
	feed(m, serverMsg{0, viewOf(rec{id: at(0, 9, 20), from: "bob", name: "Bob", text: "none"})})
	viewOn(t, m, at(0, 9, 20))
	if n := len(m.viewLines(100)); n != 2 {
		t.Errorf("a message with no reactions has %d lines, want the header and the text", n)
	}
}

// N86, B5 (C8): reactors whose kept names match are told apart, also
// from an author of the same name, and the author in the header and the
// reply quote from them (the reactors count with the pane's owners for
// every name the overlay draws).
func TestN86_ViewReactorsToldApart(t *testing.T) {
	v := viewOf(rec{id: at(0, 9, 15), from: "carol2", name: "Carol", text: "shipped",
		reactions: map[string][]string{"carol": {"👀"}, "dave": {"👀"}}})
	v.Names = map[string]string{"carol": "Carol"}
	m := paneShell(Options{}, 100, 24)
	feed(m, serverMsg{0, v})
	viewOn(t, m, at(0, 9, 15))
	if s := plainScreen(m); !strings.Contains(s, "👀 Carol (@carol)") {
		t.Errorf("reactors not told apart:\n%s", s)
	}
	// §3.3.1 MUST: the header's author is told apart from the reactor
	// too, with the same owners.
	if got := viewText(m)[0]; !strings.HasPrefix(got, "Carol (@carol2)  ") {
		t.Errorf("header %q, want Carol (@carol2) first", got)
	}
	// And so is the reply quote's author.
	q := at(-1, 17, 40)
	v = viewOf(rec{id: q, from: "carol2", name: "Carol", text: "did it ship?"},
		rec{id: at(0, 9, 15), from: "bob", name: "Bob", text: "yes",
			extra:     map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(q)}},
			reactions: map[string][]string{"carol": {"👀"}}})
	v.Names = map[string]string{"carol": "Carol"}
	m = paneShell(Options{}, 100, 24)
	feed(m, serverMsg{0, v})
	viewOn(t, m, at(0, 9, 15))
	if s := strings.Join(viewText(m), "\n"); !strings.Contains(s, "Carol (@carol2): did it ship?") {
		t.Errorf("reply quote's author not told apart:\n%s", s)
	}
	// A reaction coming or going while the view is open changes the
	// owners, and with them the reply quote's author.
	reply := func(reactions map[string][]string) client.RoomView {
		v := viewOf(rec{id: q, from: "carol2", name: "Carol", text: "did it ship?"},
			rec{id: at(0, 9, 15), from: "bob", name: "Bob", text: "yes",
				extra:     map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(q)}},
				reactions: reactions})
		v.Names = map[string]string{"carol": "Carol"}
		return v
	}
	m = paneShell(Options{}, 100, 24)
	feed(m, serverMsg{0, reply(nil)})
	viewOn(t, m, at(0, 9, 15))
	feed(m, serverMsg{0, reply(map[string][]string{"carol": {"👀"}})})
	if s := strings.Join(viewText(m), "\n"); !strings.Contains(s, "Carol (@carol2): did it ship?") {
		t.Errorf("after a reaction while open, the quote's author not told apart:\n%s", s)
	}
	feed(m, serverMsg{0, reply(nil)})
	if s := strings.Join(viewText(m), "\n"); !strings.Contains(s, "Carol: did it ship?") {
		t.Errorf("after the reaction goes, the quote's author still told apart:\n%s", s)
	}
}

// N138, B5 (C8): a reactor whose user object is not kept shows as its
// user_id, even when a message of theirs records a name: the store keeps
// a reaction's user_ids only. The header of dave's own message reads the
// recorded name.
func TestN138_ViewReactorNotKeptShowsUserID(t *testing.T) {
	v := viewOf(rec{id: at(0, 9, 15), from: "dave", name: "Dave", text: "shipped",
		reactions: map[string][]string{"carol": {"👀"}, "dave": {"👀"}}})
	v.Names = map[string]string{"carol": "Carol"}
	m := paneShell(Options{}, 100, 24)
	feed(m, serverMsg{0, v})
	viewOn(t, m, at(0, 9, 15))
	got := viewText(m)
	if !strings.HasPrefix(got[0], "Dave  ") {
		t.Errorf("header %q, want the recorded Dave", got[0])
	}
	if last := got[len(got)-1]; last != "👀 Carol, dave" {
		t.Errorf("who reacted %q, want 👀 Carol, dave", last)
	}
}

// N37, B5 (C8): the users counted but not kept are one last item, +3
// more, also with no reactor kept.
func TestN37_ViewCountsNotKept(t *testing.T) {
	v := viewOf(rec{id: at(0, 9, 15), from: "bob", name: "Bob", text: "shipped"})
	v.Rows[0].NotKept = 3
	m := paneShell(Options{}, 100, 24)
	feed(m, serverMsg{0, v})
	viewOn(t, m, at(0, 9, 15))
	if got := viewText(m); got[len(got)-1] != "+3 more" {
		t.Errorf("last line %q, want +3 more", got[len(got)-1])
	}
}

// B6 (C9): v opens on a notice and a tombstone, and does nothing on an
// unsent post, a gap, older or failure row.
func TestViewOpensOn(t *testing.T) {
	try := func(m *Shell, pick func(*item) bool) (found, opened bool) {
		if !m.selecting() {
			keys(m, "esc")
		}
		for _, it := range m.items() {
			if pick(&it) {
				m.pv.sel, m.pv.hasSel = it.key, true
				keys(m, "v")
				return true, m.top() == modeView
			}
		}
		return false, false
	}
	isKind := func(k store.RowKind) func(*item) bool {
		return func(it *item) bool { return it.local != nil && it.local.kind == k }
	}
	recs := append(viewRecs(), rec{id: at(0, 9, 50), from: "bob", name: "Bob", extra: map[string]any{"deleted": true}})
	pane := func(v client.RoomView) *Shell {
		m := paneShell(Options{}, 80, 24, recs...)
		feed(m, serverMsg{0, v})
		return m
	}
	notice := func() *Shell {
		m := paneShell(Options{}, 80, 24, recs...)
		feed(m, privateNotice("a notice"))
		return m
	}
	outM := func(st client.EntryState) *Shell {
		m, _ := outShell(Options{}, 80, 24)
		e := post(1, "unsent", st)
		if st == client.Failed {
			e = denied(e)
		}
		feed(m, outboxOf(e))
		return m
	}
	for _, c := range []struct {
		name string
		m    *Shell
		pick func(*item) bool
		open bool
	}{
		{"message", pane(viewOf(recs...)), func(it *item) bool { return it.message() && !it.row.Msg.Deleted }, true},
		{"tombstone", pane(viewOf(recs...)), func(it *item) bool { return it.message() && it.row.Msg.Deleted }, true},
		{"notice", notice(), func(it *item) bool { return it.notice }, true},
		{"pending", outM(client.Queued), func(it *item) bool { return it.out != nil }, false},
		{"failed post", outM(client.Failed), func(it *item) bool { return it.out != nil }, false},
		{"gap", pane(belowView(nil)), isKind(store.RowGap), false},
		{"older", pane(tallView(nil)), isKind(store.RowOlder), false},
		{"failure", pane(failedView()), isKind(store.RowFailure), false},
	} {
		found, opened := try(c.m, c.pick)
		if !found {
			t.Errorf("%s: no such row", c.name)
			continue
		}
		if opened != c.open {
			t.Errorf("%s: opened %v, want %v", c.name, opened, c.open)
		}
	}
}

// longRecs is one message of 40 lines.
func longRecs(text string) rec {
	var lines []string
	for i := range 40 {
		lines = append(lines, fmt.Sprintf("%s %d", text, i))
	}
	return rec{id: at(0, 9, 15), from: "bob", name: "Bob", text: strings.Join(lines, "\n")}
}

// B7 (C10): an edit, a reaction, a rename and a delete while open redraw
// the overlay and keep its scroll; the message trimmed from the view
// keeps its last copy.
func TestViewFollowsSnapshot(t *testing.T) {
	m := paneShell(Options{}, 80, 12, longRecs("line"))
	viewOn(t, m, at(0, 9, 15))
	keys(m, "j", "j", "j")
	if m.viewer.top != 3 {
		t.Fatalf("top %d after three j", m.viewer.top)
	}
	edited := longRecs("edited")
	edited.log = at(0, 9, 20)
	feed(m, serverMsg{0, viewOf(edited)})
	if s := plainScreen(m); !strings.HasPrefix(s, "edited 2") || m.viewer.top != 3 {
		t.Errorf("after an edit (top %d):\n%s", m.viewer.top, s)
	}
	reacted := edited
	reacted.reactions = map[string][]string{"carol": {"👀"}}
	feed(m, serverMsg{0, viewOf(reacted)})
	if s := strings.Join(viewText(m), "\n"); !strings.Contains(s, "👀 carol") || m.viewer.top != 3 {
		t.Errorf("after a reaction (top %d):\n%s", m.viewer.top, s)
	}
	v := viewOf(reacted)
	v.Names = map[string]string{"bob": "Robert", "carol": "Caz"}
	feed(m, serverMsg{0, v})
	if s := strings.Join(viewText(m), "\n"); !strings.HasPrefix(s, "Robert  Today 09:15") || !strings.Contains(s, "👀 Caz") {
		t.Errorf("after a rename:\n%s", s)
	}
	feed(m, serverMsg{0, viewOf(rec{id: at(0, 9, 30), from: "ada", name: "Ada", text: "the rest is trimmed"})})
	if s := plainScreen(m); !strings.HasPrefix(s, "edited 2") || strings.Contains(s, "trimmed") {
		t.Errorf("after the message left the view:\n%s", s)
	}
	// A shorter snapshot cuts the scroll to its new end.
	short := rec{id: at(0, 9, 15), log: at(0, 9, 40), from: "bob", name: "Bob", text: "one line",
		reactions: map[string][]string{"carol": {"👀"}}}
	feed(m, serverMsg{0, viewOf(short)})
	plainScreen(m)
	if m.viewer.top != 0 || !strings.HasPrefix(plainScreen(m), "Bob  Today 09:15") || !strings.Contains(plainScreen(m), "👀 carol") {
		t.Errorf("a shorter snapshot (top %d):\n%s", m.viewer.top, plainScreen(m))
	}
	// A delete: the tombstone at a higher log_id redraws the overlay as
	// the deleted message, without who reacted.
	gone := rec{id: at(0, 9, 15), log: at(0, 9, 50), from: "bob", name: "Bob", extra: map[string]any{"deleted": true}}
	feed(m, serverMsg{0, viewOf(gone)})
	if s := strings.Join(viewText(m), "\n"); !strings.Contains(s, "message deleted") || strings.Contains(s, "👀") || strings.Contains(s, "one line") {
		t.Errorf("after a delete:\n%s", s)
	}
}

// viewText is the overlay's lines at the screen's width, without styles.
func viewText(m *Shell) []string {
	var out []string
	for _, l := range m.viewLines(m.width) {
		out = append(out, ansi.Strip(l.styled(true, false)))
	}
	return out
}

// B8 (C11): the scroll keys scroll; Esc, q and v close; the other keys,
// a room key, the help and the panels do nothing; Ctrl+L redraws.
func TestViewKeys(t *testing.T) {
	m := paneShell(Options{}, 80, 12, longRecs("line"))
	viewOn(t, m, at(0, 9, 15))
	page := 11
	maxTop := len(m.viewLines(80)) - page
	for _, c := range []struct {
		key string
		top int
	}{
		{"j", 1}, {"down", 2}, {"k", 1}, {"up", 0}, {"up", 0},
		{"space", page}, {"b", 0}, {"pgdown", page}, {"pgup", 0},
		{"G", maxTop}, {"j", maxTop}, {"g", 0},
	} {
		keys(m, c.key)
		if m.viewer.top != c.top {
			t.Errorf("%s: top %d, want %d", c.key, m.viewer.top, c.top)
		}
	}
	cur := m.cur
	for _, k := range []string{"?", "f1", "f2", "f3", "ctrl+k", "ctrl+n", "ctrl+p", "1", "2", "S", ",", "i", "x", "enter", "alt+2"} {
		keys(m, k)
		if badges(m) != "WRITE>MESSAGES>VIEW" || m.cur != cur {
			t.Errorf("%s: stack %s, room %v", k, badges(m), m.cur)
		}
	}
	if cmd := keys(m, "ctrl+l"); cmd == nil || badges(m) != "WRITE>MESSAGES>VIEW" {
		t.Errorf("Ctrl+L: %v, stack %s", cmd, badges(m))
	}
	for _, k := range []string{"esc", "q", "v"} {
		keys(m, k)
		if badges(m) != "WRITE>MESSAGES" {
			t.Errorf("%s: stack %s", k, badges(m))
		}
		keys(m, "v")
		if badges(m) != "WRITE>MESSAGES>VIEW" {
			t.Fatalf("v did not open it again: %s", badges(m))
		}
	}
	if !quits(keys(m, "ctrl+c")) {
		t.Error("Ctrl+C did not quit")
	}
}

// S-M11 (C14): a hostile message and a hostile reactor name reach the
// overlay without a control, an escape or a bidi control: the removed
// characters show as placeholders, and the marker after each payload is
// drawn.
func TestViewHostile(t *testing.T) {
	run := func(p string) *Shell {
		var u proto.User
		if err := proto.Unmarshal([]byte(`{"user_id":"sam","name":"`+hostile.JSON(p)+`NAME"}`), &u); err != nil {
			t.Fatal(err)
		}
		var body proto.Body
		if err := proto.Unmarshal([]byte(`{"text":"`+hostile.JSON(p)+`MARK"}`), &body); err != nil {
			t.Fatal(err)
		}
		r := rec{id: at(0, 9, 15), from: "bob", name: "Bob", text: body.Text.V, reactions: map[string][]string{"sam": {"🎉"}}}
		v := viewOf(r)
		v.Names = map[string]string{"sam": u.Name.V}
		m := paneShell(Options{}, 100, 40)
		feed(m, serverMsg{0, v})
		viewOn(t, m, at(0, 9, 15))
		return m
	}
	plain := screen(run("\u202E"))
	m := run(hostile.All)
	s := screen(m)
	if p := ansi.Strip(s); !strings.Contains(p, "MARK") || !strings.Contains(p, "NAME") {
		t.Errorf("a marker is missing:\n%s", p)
	}
	hostile.Check(t, "view overlay", s, hostile.Styles(plain))
	check(t, m, 100, 40)
}

// wrapPieces: no line is wider than the width, but for a single cluster
// wider than it; the text is kept in order, the separators but for their
// trailing spaces, in order (docs/review/STANDARDS.md, "Go").
func TestWrapPiecesProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	words := []string{"bob", "Sam (@sam)", "a", "frank_the_reviewer_with_a_long_name", "界界界", "🎉", "x"}
	for range 2000 {
		var ps []viewPiece
		var all strings.Builder
		for i := range 1 + r.IntN(8) {
			sep := []string{", ", " · "}[r.IntN(2)]
			if i == 0 {
				sep = ""
			}
			w := words[r.IntN(len(words))]
			ps = append(ps, viewPiece{sep, line{glyph(w, stPlain)}})
			all.WriteString(w)
		}
		w := 1 + r.IntN(30)
		lines := wrapPieces(ps, w)
		var got strings.Builder
		for _, l := range lines {
			if txt := strings.TrimLeft(lineText(l), " "); strings.HasPrefix(txt, ",") || strings.HasPrefix(txt, "·") {
				t.Fatalf("width %d: line %q starts with a separator's mark", w, txt)
			}
			if l.width() > w && !(len(l) == 1 && sanitize.Line(l[0].text.String()).Width() > w && clusters(l) == 1) {
				t.Fatalf("width %d: %q is %d cells", w, ansi.Strip(l.styled(true, false)), l.width())
			}
			for _, s := range l {
				got.WriteString(s.text.String())
			}
		}
		// The words hold no , or ·: what is left of the separators.
		strip := strings.NewReplacer(",", "", "·", "", " ", "")
		if strip.Replace(got.String()) != strip.Replace(all.String()) {
			t.Fatalf("width %d: text %q, want %q", w, got.String(), all.String())
		}
	}
}

// clusters counts l's grapheme clusters.
func clusters(l line) int {
	n := 0
	for _, s := range l {
		sanitize.Clusters(s.text.String(), func(string, int) bool { n++; return true })
	}
	return n
}

// lineText is l's text.
func lineText(l line) string {
	var b strings.Builder
	for _, s := range l {
		b.WriteString(s.text.String())
	}
	return b.String()
}

// TestWrapPiecesMarkKeepsLine: a separator's mark never stands alone on a
// line: when it does not fit after a full line, the line's last piece goes
// down with the next, and a piece alone that fills its line ends without
// the mark (B5).
func TestWrapPiecesMarkKeepsLine(t *testing.T) {
	pieces := func(ps ...string) []viewPiece {
		var out []viewPiece
		for i := 0; i < len(ps); i += 2 {
			out = append(out, viewPiece{ps[i], line{glyph(ps[i+1], stPlain)}})
		}
		return out
	}
	for _, c := range []struct {
		ps   []viewPiece
		want []string
	}{
		{pieces("", "🎉 abcdefg", ", ", "sam"), []string{"🎉 abcdefg", "sam"}},
		{pieces("", "abcde", ", ", "fgh", ", ", "ijk", " · ", "lmnopqrstu", ", ", "x"),
			[]string{"abcde,", "fgh, ijk ·", "lmnopqrstu", "x"}},
	} {
		var got []string
		for _, l := range wrapPieces(c.ps, 10) {
			got = append(got, lineText(l))
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("wrapPieces = %q, want %q", got, c.want)
		}
	}
}

// N86 (docs/DESIGN.md §4.3): in the view overlay a name that is another
// user's user_id is told apart: an author's from a reactor's ID, and a
// reactor's from the author's. A reactor shown as their own ID is not.
func TestN86_ViewNameIsAnotherID(t *testing.T) {
	for _, tc := range []struct {
		from, name string
		names      map[string]string
		head, who  string
	}{
		{"mallory", "alice", map[string]string{"alice": "Alice Smith"}, "alice (@mallory)  ", "👀 Alice Smith, dave"},
		{"alice", "Alice Smith", map[string]string{"dave": "alice"}, "Alice Smith  ", "👀 Alice Smith, alice (@dave)"},
	} {
		v := viewOf(rec{id: at(0, 9, 15), from: tc.from, name: tc.name, text: "shipped",
			reactions: map[string][]string{"alice": {"👀"}, "dave": {"👀"}}})
		v.Names = tc.names
		if tc.from == "alice" {
			v.Names["alice"] = tc.name
		}
		m := paneShell(Options{}, 100, 24)
		feed(m, serverMsg{0, v})
		viewOn(t, m, at(0, 9, 15))
		got := viewText(m)
		if !strings.HasPrefix(got[0], tc.head) {
			t.Errorf("header %q, want %q first", got[0], tc.head)
		}
		if last := got[len(got)-1]; last != tc.who {
			t.Errorf("who reacted %q, want %q", last, tc.who)
		}
	}
}

// N86: a name that is the user's own user_id, but for its case, never
// counts against them: the header and the reactors of the view overlay
// show it alone.
func TestN86_ViewOwnIDName(t *testing.T) {
	v := viewOf(rec{id: at(0, 9, 15), from: "bo", name: "Bo", text: "shipped",
		reactions: map[string][]string{"bo": {"👀"}, "dee": {"👀"}}})
	v.Names = map[string]string{"bo": "Bo", "dee": "Dee"}
	m := paneShell(Options{}, 100, 24)
	feed(m, serverMsg{0, v})
	viewOn(t, m, at(0, 9, 15))
	got := viewText(m)
	if !strings.HasPrefix(got[0], "Bo  ") {
		t.Errorf("header %q", got[0])
	}
	if last := got[len(got)-1]; last != "👀 Bo, Dee" {
		t.Errorf("who reacted %q", last)
	}
}
