package ui

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// The `:` emoji of the completion popup, slice M3.1c3
// (docs/briefs/M3.1c3.md, B1–B9).

// emojiRows are the rows' texts (emoji, space, :name:) and the chosen one's.
func emojiRows(m *Shell) ([]string, string) { return compNames(m) }

// typeIn types draft into a room's input, each rune a key.
func typeIn(draft string) *Shell {
	m, _ := compShell()
	keys(m, typed(draft)...)
	return m
}

// C1 (B1): the data files are gemoji v4.1.0's, byte for byte; the folder
// holds no Go file.
func TestEmojiTableIsGemoji(t *testing.T) {
	for _, f := range []struct{ path, sum string }{
		{"gemoji/emoji.json", "b174ae2aeb321b52f64adb9ff412f966a7f338839d780784dd15dcad702c2dd6"},
		{"gemoji/LICENSE", "7ea1d1fd0602e6623b9a65e791499a0ea5a2f5f60f91bfad78cbaeee19da26e6"},
	} {
		b, err := os.ReadFile(f.path)
		if err != nil {
			t.Fatal(err)
		}
		if h := sha256.Sum256(b); hex.EncodeToString(h[:]) != f.sum {
			t.Errorf("%s: sha256 %x", f.path, h)
		}
	}
	h := sha256.Sum256(gemojiJSON)
	if hex.EncodeToString(h[:]) != "b174ae2aeb321b52f64adb9ff412f966a7f338839d780784dd15dcad702c2dd6" {
		t.Errorf("the embedded table is not the file: %x", h)
	}
	ents, err := os.ReadDir("gemoji")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".go") {
			t.Errorf("gemoji/%s: the folder is no package", e.Name())
		}
	}
}

// C2 (B1): every entry has an emoji and names of `a-z 0-9 _ + -` only, and
// no emoji holds a C0 or C1 control, ESC or a bidi control: it goes in the
// draft as the table has it, not through sanitize.Ident.
func TestEmojiTableClean(t *testing.T) {
	tab := gemojiTable()
	if len(tab) != 1913 {
		t.Errorf("%d names, want 1913", len(tab))
	}
	bidi := "\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069\u200e\u200f\u061c"
	seen := map[string]bool{}
	for _, g := range tab {
		if g.emoji == "" || g.name == "" {
			t.Errorf("entry %+v", g)
		}
		for _, r := range g.name {
			if !emojiChar(r) {
				t.Errorf("name %q holds %q", g.name, r)
			}
		}
		for _, r := range g.emoji {
			if unicode.IsControl(r) || r == 0x1b || strings.ContainsRune(bidi, r) || r == unicode.ReplacementChar {
				t.Errorf("%q: emoji holds %U", g.name, r)
			}
		}
		if seen[g.name] {
			t.Errorf("name %q twice", g.name)
		}
		seen[g.name] = true
	}
	if !slices.IsSortedFunc(tab, func(a, b gemojiName) int { return strings.Compare(a.name, b.name) }) {
		t.Error("names are not in byte order")
	}
}

// C3 (B1): the table is read once, however many `:` words are typed.
func TestEmojiTableReadOnce(t *testing.T) {
	for range 5 {
		m := typeIn("see :ta")
		keys(m, "d", "a")
		cpress(m, "esc")
	}
	gemojiTable()
	if n := gemojiReads.Load(); n != 1 {
		t.Errorf("the table was read %d times", n)
	}
}

// C4, C5 (B2): where `:` opens the popup.
func TestEmojiOpens(t *testing.T) {
	for _, tc := range []struct {
		draft string
		tab   bool // Tab pressed after typing
		shown bool
	}{
		{":ta", false, true},
		{":tada", false, true},
		{"great :ta", false, true},
		{"(:ta", false, true},
		{"_:ta", false, true},
		{"::ta", false, true},
		{"a\n:ta", false, true},
		{":t", false, false},
		{":t", true, true},
		{":", false, false},
		{":", true, false},
		{"10:30", false, false},
		{"at 10:30", false, false},
		{"https:", false, false},
		{"https:ta", false, false},
		{":)", false, false},
		{":Ta", false, false},
		{":ta)", false, false},
		{":ta ", false, false},
		{":tada:", false, false},
		{":zzzz", false, false}, // no row
		{"hello", false, false},
	} {
		m := typeIn(tc.draft)
		if tc.tab {
			cpress(m, "tab")
		}
		if m.compShown() != tc.shown {
			t.Errorf("%q tab %v: shown %v", tc.draft, tc.tab, m.compShown())
		}
	}
	// The popup is titled emoji and each row is the emoji, a space and
	// `:name:`.
	m := typeIn("great :ta")
	s := plainScreen(m)
	for _, w := range []string{"─ emoji ─", "🎉 :tada:", "Enter choose"} {
		if !strings.Contains(s, w) {
			t.Errorf("no %q on the screen:\n%s", w, s)
		}
	}
	if badges(m) != "INSERT" {
		t.Errorf("stack %s", badges(m))
	}
	// Not on the welcome screen, in selection mode, nor after a paste.
	m, _ = compShell()
	m.welcome = true
	m.draft = []rune(":ta")
	m.setPos(3)
	if m.compShown() {
		t.Error("shown on the welcome screen")
	}
	m = typeIn(":ta")
	m.stack = append(m.stack, modeSelection)
	if m.compShown() {
		t.Error("shown in selection mode")
	}
	m, _ = compShell()
	m.compPasted()
	m.draft = []rune(":ta")
	m.setPos(3)
	feed(m)
	if m.compShown() {
		t.Error("shown after a paste")
	}
	cpress(m, "tab")
	if !m.compShown() {
		t.Error("Tab did not open a pasted word")
	}
}

// C6 (B3): once shown, it stays down to one character; a bare `:`
// closes it and the word starts over.
func TestEmojiDownToOne(t *testing.T) {
	m := typeIn(":ta")
	if !m.compShown() {
		t.Fatal("not shown at :ta")
	}
	keys(m, "backspace")
	if string(m.draft) != ":t" || !m.compShown() {
		t.Errorf("%q shown %v at :t", string(m.draft), m.compShown())
	}
	keys(m, "backspace")
	if string(m.draft) != ":" || m.compShown() {
		t.Errorf("%q shown %v at :", string(m.draft), m.compShown())
	}
	keys(m, "t")
	if m.compShown() {
		t.Error("one character opened it again")
	}
	keys(m, "a")
	if !m.compShown() {
		t.Error("two characters did not open it")
	}
	// Tab at one character opens it, and it stays down to one.
	m = typeIn(":t")
	cpress(m, "tab")
	if !m.compShown() {
		t.Fatal("Tab at one character")
	}
	keys(m, "a", "backspace")
	if !m.compShown() {
		t.Error("closed at :t after a Tab")
	}
	// Only a word that was shown stays open down to one (B2, B3; found
	// by the second code review): two characters with no row, or a word
	// that waits after a cursor move, were never shown.
	m = typeIn(":qx")
	if m.compShown() {
		t.Fatal("shown at :qx, with no row")
	}
	keys(m, "backspace")
	if string(m.draft) != ":q" || m.compShown() {
		t.Errorf("%q shown %v after :qx and Backspace", string(m.draft), m.compShown())
	}
	m = typeIn("see :ta")
	cpress(m, "esc")
	keys(m, typed(" more")...)
	cpress(m, "left", "left", "left", "left", "left")
	if m.pos() != len([]rune("see :ta")) || m.compShown() {
		t.Fatalf("pos %d shown %v after the cursor move", m.pos(), m.compShown())
	}
	keys(m, "backspace")
	if string(m.draft) != "see :t more" || m.compShown() {
		t.Errorf("%q shown %v after a move and Backspace", string(m.draft), m.compShown())
	}
}

// C7 (B4): the order of the rows.
func TestEmojiOrder(t *testing.T) {
	m := typeIn(":smile")
	rows, chosen := emojiRows(m)
	if len(rows) == 0 || rows[0] != "😄 :smile:" || chosen != "😄 :smile:" {
		t.Fatalf("rows %q, chosen %q", rows[:min(len(rows), 3)], chosen)
	}
	if !slices.Contains(rows, "😃 :smiley:") {
		t.Error("smiley is not listed")
	}
	// Exact, then starting with, then containing; each group in byte order.
	var group []int
	var names []string
	for _, r := range rows {
		names = append(names, strings.Trim(strings.SplitN(r, " ", 2)[1], ":"))
	}
	for i, n := range names {
		g := 2
		switch {
		case n == "smile":
			g = 0
		case strings.HasPrefix(n, "smile"):
			g = 1
		}
		group = append(group, g)
		if i > 0 && (group[i] < group[i-1] || group[i] == group[i-1] && names[i] < names[i-1]) {
			t.Fatalf("row %d %q after %q", i, n, names[i-1])
		}
	}
	if group[len(group)-1] != 2 {
		t.Error("no name that only contains the text")
	}
	m = typeIn(":+1")
	rows, _ = emojiRows(m)
	if len(rows) == 0 || rows[0] != "👍 :+1:" {
		t.Errorf("rows %q", rows)
	}
	// Each alias is its own row.
	m = typeIn(":thumbsup")
	rows, _ = emojiRows(m)
	if len(rows) == 0 || rows[0] != "👍 :thumbsup:" {
		t.Errorf("rows %q", rows)
	}
	// Names only: never gemoji's tags or descriptions.
	m = typeIn(":grinn")
	rows, _ = emojiRows(m)
	for _, r := range rows {
		if !strings.Contains(r, "grinn") {
			t.Errorf("row %q does not match by name", r)
		}
	}
	// The count line: every match is listed.
	m = typeIn(":sm")
	if s := plainScreen(m); !strings.Contains(s, "1–8 of ") {
		t.Errorf("no count:\n%s", s)
	}
}

// C8 (B5): the choice.
func TestEmojiChoose(t *testing.T) {
	m, s := compShell()
	keys(m, typed("great :tada")...)
	cpress(m, "enter")
	if string(m.draft) != "great 🎉 " || len(s.posts) != 0 || m.compShown() {
		t.Errorf("draft %q, sent %q, shown %v", string(m.draft), s.texts(), m.compShown())
	}
	if m.pos() != len([]rune("great 🎉 ")) {
		t.Errorf("cursor %d", m.pos())
	}
	// The next Enter sends what was chosen.
	cpress(m, "enter")
	if len(s.posts) != 1 {
		t.Errorf("sent %q", s.texts())
	}
	// A bare name in full, on its own.
	m, s = compShell()
	keys(m, typed(":tada")...)
	cpress(m, "enter")
	if string(m.draft) != "🎉 " || len(s.posts) != 0 {
		t.Errorf("draft %q sent %q", string(m.draft), s.texts())
	}
	// The row under the ▶ and the text after the cursor kept.
	m, _ = compShell()
	m.draft = []rune("a :tada b")
	m.setPos(7)
	feed(m)
	cpress(m, "tab")
	cpress(m, "enter")
	if string(m.draft) != "a 🎉  b" {
		t.Errorf("draft %q", string(m.draft))
	}
	// A joined emoji goes in unchanged.
	var joined string
	for _, g := range gemojiTable() {
		if strings.ContainsRune(g.emoji, 0x200d) {
			joined = g.emoji
			m = typeIn(":" + g.name)
			cpress(m, "enter")
			break
		}
	}
	if joined == "" || string(m.draft) != joined+" " {
		t.Errorf("draft %q, want %q", string(m.draft), joined+" ")
	}
	// The ▶ moves and the chosen row goes in.
	m = typeIn(":smile")
	rows, _ := emojiRows(m)
	cpress(m, "down", "enter")
	if want := strings.SplitN(rows[1], " ", 2)[0] + " "; string(m.draft) != want {
		t.Errorf("draft %q, want %q", string(m.draft), want)
	}
	// A choice that would pass the draft's limit inserts nothing and says
	// so; the popup stays open.
	// `:m` is one name and two runes (M and a variation selector): the
	// choice is one rune longer than the text it replaces.
	if e := gemojiTable()[slices.IndexFunc(gemojiTable(), func(g gemojiName) bool { return g.name == "m" })].emoji; len([]rune(e)) != 2 {
		t.Fatalf("the table's :m is %q", e)
	}
	m, _ = compShell()
	m.draft = []rune(strings.Repeat("x", maxDraft-3) + " :m")
	m.setPos(len(m.draft))
	cpress(m, "tab")
	n := len(m.draft)
	cpress(m, "enter")
	if len(m.draft) != n {
		t.Errorf("a choice past the limit changed the draft")
	}
	if m.notice == nil || m.notice.text.String() != tooFull || !m.compShown() {
		t.Errorf("a choice past the limit: notice %+v, shown %v", m.notice, m.compShown())
	}
}

// C9 (B6): closed per word.
func TestEmojiEsc(t *testing.T) {
	m := typeIn("a :ta")
	cpress(m, "esc")
	if m.compShown() || string(m.draft) != "a :ta" {
		t.Fatalf("after Esc: %q shown %v", string(m.draft), m.compShown())
	}
	keys(m, "d")
	if m.compShown() {
		t.Error("typing on in the closed word opened it")
	}
	cpress(m, "tab")
	if !m.compShown() {
		t.Error("Tab did not open it")
	}
	cpress(m, "esc")
	keys(m, typed(" :t")...)
	if m.compShown() {
		t.Error("one character of another word opened it")
	}
	keys(m, "a")
	if !m.compShown() {
		t.Error("another word did not open at two characters")
	}
	// A choice holds it closed.
	cpress(m, "enter")
	if m.compShown() {
		t.Error("shown after a choice")
	}
}

// C10 (B2): a `:` word reached without typing waits.
func TestEmojiWaits(t *testing.T) {
	// A cursor move.
	m := typeIn("see :tada")
	cpress(m, "esc", "shift+enter")
	keys(m, typed("more text")...)
	cpress(m, "up")
	if m.compShown() {
		t.Fatalf("the cursor move opened it: pos %d", m.pos())
	}
	keys(m, "backspace")
	if !m.compShown() {
		t.Error("typing did not open it")
	}
	cpress(m, "esc", "down", "up")
	cpress(m, "tab")
	if !m.compShown() {
		t.Error("Tab did not open it")
	}
	// A recalled history entry, and back.
	m = typeIn(":tada")
	cpress(m, "esc", "enter")
	keys(m, typed("x :ta")...)
	cpress(m, "ctrl+r", "enter")
	if string(m.draft) != ":tada" || m.compShown() {
		t.Fatalf("recalled %q shown %v", string(m.draft), m.compShown())
	}
	keys(m, "backspace")
	if !m.compShown() {
		t.Error("typing did not open the recalled word")
	}
	m = typeIn(":tada")
	cpress(m, "esc", "enter")
	keys(m, typed("x :ta")...)
	cpress(m, "ctrl+r", "esc")
	if string(m.draft) != "x :ta" || m.compShown() == false {
		t.Errorf("back %q shown %v", string(m.draft), m.compShown())
	}
	// A room switch to a saved draft.
	m = typeIn("hi :ta")
	cpress(m, "esc", "ctrl+n")
	cpress(m, "ctrl+p")
	if string(m.draft) != "hi :ta" || m.compShown() {
		t.Fatalf("back %q shown %v", string(m.draft), m.compShown())
	}
	cpress(m, "tab")
	if !m.compShown() {
		t.Error("Tab did not open it")
	}
}

// C11 (B7): which word.
func TestEmojiWhichWord(t *testing.T) {
	for _, tc := range []struct {
		draft, title string
	}{
		{"#:ta", "emoji"},
		{"#ge", "rooms"},
		{"/se", "commands"},
		{"/nick :ta", "emoji"},
		{"/me :ta", "emoji"},
		{"#ge :ta", "emoji"},
		{":ta #ge", "rooms"},
		{"#ops-:ea", "emoji"}, // no room starts it
	} {
		m := typeIn(tc.draft)
		if !m.compShown() {
			t.Errorf("%q: not shown", tc.draft)
			continue
		}
		if s := plainScreen(m); !strings.Contains(s, "─ "+tc.title+" ─") {
			t.Errorf("%q: want %s:\n%s", tc.draft, tc.title, s)
		}
	}
}

// C11 (B7): a `#` word that lists a room takes the popup from a `:` inside
// it, closed or not; else the `:` word does, and the popup follows the rooms.
func TestEmojiHashWordWithRoom(t *testing.T) {
	m := typeIn("")
	gen := client.Room{ID: "general", Title: "General"}
	listRooms(m, gen, client.Room{ID: "ops-:eu", Title: "Ops"})
	title := func() string {
		s := plainScreen(m)
		for _, w := range []string{"rooms", "emoji", "commands"} {
			if strings.Contains(s, "─ "+w+" ─") {
				return w
			}
		}
		return ""
	}
	keys(m, typed("#ops-:e")...) // one character after the `:`: no emoji yet
	if rows, _ := compNames(m); len(rows) != 1 || m.compSet().kind != kindRoom || title() != "rooms" {
		t.Fatalf("%d rows, title %q", len(rows), title())
	}
	// Esc closes the # word; the : word does not take over.
	cpress(m, "esc")
	if m.compShown() {
		t.Fatalf("shown after Esc:\n%s", plainScreen(m))
	}
	// The room is left: the `#` word and the `:` word are one word, so
	// Esc's close carries over and nothing is shown (B7).
	listRooms(m, gen)
	feed(m)
	if m.compSet().kind != kindEmoji || m.compShown() {
		t.Errorf("kind %q shown %v after the room is left", m.compSet().kind, m.compShown())
	}
	cpress(m, "tab")
	if !m.compShown() || m.compSet().kind != kindEmoji {
		t.Errorf("Tab: kind %q shown %v", m.compSet().kind, m.compShown())
	}
	// `#:ta` with a room starting `:ta` lists it, not emoji.
	m = typeIn("")
	listRooms(m, gen, client.Room{ID: ":tab", Title: "Tab"})
	keys(m, typed("#:ta")...)
	if m.compSet().kind != kindRoom {
		t.Errorf("#:ta with a room :tab: kind %q", m.compSet().kind)
	}
}

// C13: every table row drawn in the popup passes hostile.Check, the text
// after the word shows. (The screen draws a variation selector as a space
// and a flag as its letters: sanitize's rule, not this slice's.)
func TestEmojiHostile(t *testing.T) {
	base := typeIn("x")
	allowed := hostile.Styles(screen(base))
	for _, g := range gemojiTable() {
		m, _ := compShell()
		m.draft = []rune(":" + g.name + " MARK")
		m.setPos(len(g.name) + 1)
		feed(m)
		cpress(m, "tab")
		if !m.compShown() {
			t.Fatalf("%q: not shown", g.name)
		}
		s := screen(m)
		hostile.Check(t, ":"+g.name, s, allowed)
		p := ansi.Strip(s)
		if !strings.Contains(p, "MARK") || !strings.Contains(p, " :"+g.name[:min(len(g.name), 16)]) {
			t.Fatalf("%q: marker or name missing:\n%s", g.name, p)
		}
	}
}

// C14: `/` and `#` words are not read as `:` words.
func TestEmojiSlashAndHashUnchanged(t *testing.T) {
	m := typeIn("/re")
	if rows, _ := emojiRows(m); !slices.Contains(rows, "/read") || len(rows) != 5 {
		t.Errorf("rows %q", rows)
	}
	m = typeIn("#gen")
	if rows, _ := emojiRows(m); len(rows) != 1 || rows[0] != "#general" {
		t.Errorf("rows %q", rows)
	}
}

// FuzzEmojiWord: for any draft and cursor, a `:` word found is `:` and
// `a-z 0-9 _ + -` up to the cursor, not after an ASCII letter or digit.
func FuzzEmojiWord(f *testing.F) {
	for _, s := range []string{":ta", "a:ta", " :a_b", ":\x1b[2J", ":+1", "é:ta", ":Ta", ":t\u200d"} {
		f.Add(s, 3)
	}
	f.Fuzz(func(t *testing.T, draft string, at int) {
		m, _ := compShell()
		m.draft = []rune(draft)
		if len(m.draft) > 200 {
			m.draft = m.draft[:200]
		}
		m.setPos(max(0, min(at, len(m.draft))))
		i, ok := m.emojiWord()
		if !ok {
			return
		}
		w := string(m.draft[i:m.pos()])
		if w[0] != ':' || len(w) < 2 {
			t.Fatalf("word %q", w)
		}
		for _, r := range w[1:] {
			if !emojiChar(r) {
				t.Fatalf("word %q", w)
			}
		}
		if i > 0 && asciiAlnum(m.draft[i-1]) {
			t.Fatalf("word %q after %q", w, string(m.draft[i-1]))
		}
	})
}

// C7 (B4): an emoji row has no second column, so a long name takes the
// box's width and rows that differ only at the end stay apart; under the
// box's width a name is cut at its edge (found by the code review).
func TestEmojiLongNames(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	keys(m, typed("x :family_woman_woman_gi")...)
	s := plainScreen(m)
	for _, w := range []string{":family_woman_woman_girl:", ":family_woman_woman_girl_boy:", ":family_woman_woman_girl_girl:"} {
		if !strings.Contains(s, w) {
			t.Errorf("no %q on the screen:\n%s", w, s)
		}
	}
	m, _ = outShell(Options{}, 100, 30)
	keys(m, typed("x :face_with_open_eyes_and")...)
	if s := plainScreen(m); !strings.Contains(s, ":face_with_open_eyes_and_hand_over_mouth:") {
		t.Errorf("the longest name is cut:\n%s", s)
	}
	m, _ = outShell(Options{}, 44, 24)
	keys(m, typed("x :face_with_open_eyes_and")...)
	checkGrid(t, m, 44, 24)
	if s := plainScreen(m); !strings.Contains(s, ":face_with_open_eyes_and_hand_over_m…│") {
		t.Errorf("at 44 columns the name is not cut at the box's edge:\n%s", s)
	}
	// From 60 to 89 columns the box is held beside the small sidebar: at 60
	// it is 44 wide and the longest name is cut at its edge; at 72 it is 56
	// wide and the name fits (found by the re-check).
	m, _ = outShell(Options{}, 60, 24)
	keys(m, typed("x :face_with_open_eyes_and")...)
	checkGrid(t, m, 60, 24)
	if s := plainScreen(m); !strings.Contains(s, ":face_with_open_eyes_and_hand_over_m…│") {
		t.Errorf("at 60 columns the name is not cut at the box's edge:\n%s", s)
	}
	m, _ = outShell(Options{}, 72, 24)
	keys(m, typed("x :face_with_open_eyes_and")...)
	checkGrid(t, m, 72, 24)
	if s := plainScreen(m); !strings.Contains(s, ":face_with_open_eyes_and_hand_over_mouth:") {
		t.Errorf("at 72 columns the longest name is cut:\n%s", s)
	}
}

// C12 (B4): at every width, with and without a sidebar, over long and
// short names, each row of the emoji box keeps its borders in the box's
// columns, no screen row is wider than the screen, and each name is
// whole or ends in … inside the box (found by the re-check).
func TestEmojiBoxWidths(t *testing.T) {
	cell := func(row string, x int) string { return ansi.Cut(row, x, x+1) }
	for _, draft := range []string{"x :face_with_open_eyes_and", "x :family_woman_woman_gi", "x :ta", ":flag_"} {
		for _, ascii := range []bool{false, true} {
			gl := unicodeShell
			if ascii {
				gl = asciiShell
			}
			for w := minWidth; w <= 100; w++ {
				m, _ := outShell(Options{ASCII: ascii}, w, 24)
				keys(m, typed(draft)...)
				checkGrid(t, m, w, 24)
				rows := strings.Split(plainScreen(m), "\n")
				top := slices.IndexFunc(rows, func(r string) bool { return strings.Contains(r, gl.tl+gl.hrule+" emoji ") })
				if top < 0 {
					t.Fatalf("%q at %d: no box:\n%s", draft, w, strings.Join(rows, "\n"))
				}
				left := ansi.StringWidth(rows[top][:strings.Index(rows[top], gl.tl+gl.hrule+" emoji ")])
				right := left + ansi.StringWidth(strings.TrimRight(ansi.Cut(rows[top], left, w), " ")) - 1
				if cell(rows[top], right) != gl.tr {
					t.Fatalf("%q at %d: top border %q", draft, w, rows[top])
				}
				i := top + 1
				for ; i < len(rows) && cell(rows[i], left) != gl.bl; i++ {
					if cell(rows[i], left) != gl.vrule || cell(rows[i], right) != gl.vrule {
						t.Fatalf("%q ascii=%v at %d: row %d is out of the box's columns %d–%d: %q", draft, ascii, w, i, left, right, rows[i])
					}
					// A name is whole or cut with … inside the box, never clipped.
					if in := strings.TrimRight(ansi.Cut(rows[i], left+1, right), " "); !strings.HasSuffix(in, ":") && !strings.HasSuffix(in, "…") {
						t.Fatalf("%q ascii=%v at %d: row %d's name is clipped: %q", draft, ascii, w, i, rows[i])
					}
				}
				if i == len(rows) || cell(rows[i], right) != gl.br || i == top+1 {
					t.Fatalf("%q ascii=%v at %d: no bottom border", draft, ascii, w)
				}
			}
		}
	}
}

// shownKind is the kind of the word the popup draws, 0 for none.
func shownKind(m *Shell) rune {
	if !m.compShown() {
		return 0
	}
	return m.compSet().kind
}

// C11 (B7, 2026-12-17 re-check): a `#` word and a `:` word inside it are
// one word for the popup's state.
func TestEmojiHashWordOneState(t *testing.T) {
	gen := client.Room{ID: "general", Title: "General"}
	ops := client.Room{ID: "ops-:eu", Title: "Ops"}
	// Esc on the rooms, then `a` (no room matches): nothing shown; Tab opens.
	m := typeIn("")
	listRooms(m, gen, ops)
	keys(m, typed("#ops-:e")...)
	cpress(m, "esc")
	keys(m, typed("a")...)
	if got := shownKind(m); got != 0 || m.compSet().kind != kindEmoji {
		t.Errorf("Esc then a: shown %q kind %q", got, m.compSet().kind)
	}
	cpress(m, "tab")
	if shownKind(m) != kindEmoji {
		t.Errorf("Tab after Esc: shown %q", shownKind(m))
	}
	// Esc on emoji, then Backspace back to a room: nothing shown.
	m = typeIn("")
	listRooms(m, gen, ops)
	keys(m, typed("#ops-:ea")...)
	if shownKind(m) != kindEmoji {
		t.Fatalf("emoji not shown: %q", shownKind(m))
	}
	cpress(m, "esc")
	cpress(m, "backspace")
	if m.compSet().kind != kindRoom || m.compShown() {
		t.Errorf("Esc then Backspace: kind %q shown %v", m.compSet().kind, m.compShown())
	}
	cpress(m, "tab")
	if shownKind(m) != kindRoom {
		t.Errorf("Tab: shown %q", shownKind(m))
	}
	// Emoji shown, a room joins: the rooms follow, shown.
	m = typeIn("")
	listRooms(m, gen)
	keys(m, typed("#ops-:ea")...)
	if shownKind(m) != kindEmoji {
		t.Fatalf("emoji not shown: %q", shownKind(m))
	}
	listRooms(m, gen, client.Room{ID: "ops-:eab", Title: "Ab"})
	feed(m)
	if shownKind(m) != kindRoom {
		t.Errorf("room joined: shown %q", shownKind(m))
	}
	// Rooms shown, the room leaves: emoji follow, shown.
	listRooms(m, gen)
	feed(m)
	if shownKind(m) != kindEmoji {
		t.Errorf("room left: shown %q", shownKind(m))
	}
	// At one character after the `:`: shown carries.
	m = typeIn("")
	listRooms(m, gen, ops)
	keys(m, typed("#ops-:e")...)
	if shownKind(m) != kindRoom {
		t.Fatalf("rooms not shown: %q", shownKind(m))
	}
	listRooms(m, gen)
	feed(m)
	if shownKind(m) != kindEmoji {
		t.Errorf("one character, room left: shown %q", shownKind(m))
	}
	// A word that waits still waits across a flip, and typing opens it.
	m = typeIn("")
	listRooms(m, gen)
	keys(m, typed("#ops-:ea")...)
	cpress(m, "esc", "shift+enter")
	keys(m, typed("more")...)
	cpress(m, "up", "right", "right", "right", "right")
	if m.compShown() || m.pos() != 8 {
		t.Fatalf("cursor move: shown %v pos %d", m.compShown(), m.pos())
	}
	listRooms(m, gen, client.Room{ID: "ops-:eab", Title: "Ab"})
	feed(m)
	if m.compSet().kind != kindRoom || m.compShown() {
		t.Errorf("flip while waiting: kind %q shown %v", m.compSet().kind, m.compShown())
	}
	keys(m, "backspace")
	if shownKind(m) != kindRoom {
		t.Errorf("typing after the flip: shown %q draft %q", shownKind(m), string(m.draft))
	}
}
