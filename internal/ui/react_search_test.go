package ui

import (
	"slices"
	"strconv"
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

// The picker's `:` search (slice M3.6a3, docs/briefs/M3.6a3.md, B1–B11).

// reactionsOf sets the reactions of message id of a view, in the row's
// order.
func reactionsOf(id int64, keys ...string) func(*client.RoomView) {
	return func(v *client.RoomView) {
		for i := range v.Rows {
			if v.Rows[i].Msg.ID == proto.LogID(id) {
				v.Rows[i].Reactions = nil
				for _, k := range keys {
					v.Rows[i].Reactions = append(v.Rows[i].Reactions, store.Reaction{Emoji: k, UserIDs: []string{"carol"}})
				}
			}
		}
	}
}

func both(mods ...func(*client.RoomView)) func(*client.RoomView) {
	return func(v *client.RoomView) {
		for _, f := range mods {
			f(v)
		}
	}
}

// picker is a picker open on bob's message, with query typed.
func picker(t *testing.T, w, h int, mod func(*client.RoomView), query string) (*Shell, *reactLog) {
	t.Helper()
	m, _, l := reactShell(Options{}, w, h, mod)
	keys(m, "up", "+")
	keys(m, typed(query)...)
	if m.react == nil {
		t.Fatalf("no picker: %s", badges(m))
	}
	return m, l
}

// rowKeys are the search's rows, each the emoji's `:name:`, or a key's text,
// in quotes where the row draws them.
func rowKeys(m *Shell) []string {
	var out []string
	for _, mt := range m.react.matches {
		if mt.name.Width() == 0 {
			k := mt.drawn.String()
			if mt.quoted {
				k = `"` + k + `"`
			}
			out = append(out, k)
			continue
		}
		out = append(out, mt.name.String())
	}
	return out
}

// view is the screen as plain text without U+FE0F.
func view(m *Shell) string { return strings.ReplaceAll(plainScreen(m), "\uFE0F", "") }

// C1 [V-UX-10]: digits after `:` search, and `:100` picks no recent emoji;
// Enter sends 💯 as an add and closes the picker.
func TestReactSearchDigits(t *testing.T) {
	m, l := picker(t, 100, 30, nil, ":100")
	if len(l.calls) != 0 || string(m.react.query) != ":100" {
		t.Fatalf("calls %+v, query %q", l.calls, string(m.react.query))
	}
	if got := rowKeys(m); len(got) == 0 || got[0] != ":100:" || m.react.matches[0].emoji != "💯" {
		t.Fatalf("rows %q", got)
	}
	if s := view(m); !strings.Contains(s, "▶ 💯 :100:") {
		t.Errorf("screen:\n%s", s)
	}
	keys(m, "enter")
	if len(l.calls) != 1 || !slices.Equal(l.calls[0].adds, []string{"💯"}) || len(l.calls[0].removes) != 0 || l.calls[0].id != proto.LogID(bobRec.id) {
		t.Errorf("calls %+v", l.calls)
	}
	if m.react != nil || m.top() != modeSelection {
		t.Errorf("after Enter: %s", badges(m))
	}
}

// C2 (B2, B5): the goldens, at the mockup's widths, and in ASCII.
func TestReactSearchGolden(t *testing.T) {
	parrot := reactionsOf(bobRec.id, ":partyparrot:")
	odd := both(reactionsOf(bobRec.id, "💯 :100:", "👍🏽", "LGTM"), mineOf(bobRec.id, false, "LGTM"))
	marks := both(reactionsOf(bobRec.id, "❤️", "💯", ":partyparrot:"), mineOf(bobRec.id, false, "❤️", "💯", ":partyparrot:"))
	ascii := Options{ASCII: true, NoColor: true}
	for _, tc := range []struct {
		name  string
		o     Options
		w     int
		mod   func(*client.RoomView)
		query string
	}{
		{"digits44", Options{}, 44, nil, ":100"},
		{"digits72", Options{}, 72, nil, ":100"},
		{"pa44", Options{}, 44, parrot, ":pa"},
		{"pa72", Options{}, 72, parrot, ":pa"},
		{"bare44", Options{}, 44, marks, ":"},
		{"bare72", Options{}, 72, marks, ":"},
		{"bare-none44", Options{}, 44, nil, ":"},
		{"bare-none72", Options{}, 72, nil, ":"},
		{"nomatch44", Options{}, 44, nil, ":zzzz"},
		{"nomatch72", Options{}, 72, nil, ":zzzz"},
		{"quoted44", Options{}, 44, odd, ":"},
		{"quoted72", Options{}, 72, odd, ":100"},
		{"ascii72", ascii, 72, marks, ":pa"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _ := reactShell(tc.o, tc.w, 24, tc.mod)
			keys(m, "up", "+")
			keys(m, typed(tc.query)...)
			checkGrid(t, m, tc.w, 24)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// C3 (B1): Esc closes from any query; Backspace and Ctrl+H delete one
// character, on a bare `:` return to the recent line, where a digit picks,
// and there do nothing.
func TestReactSearchEscBackspace(t *testing.T) {
	for _, q := range []string{":", ":f", ":zzzz"} {
		m, l := picker(t, 100, 30, nil, q)
		keys(m, "esc")
		if m.react != nil || m.top() != modeSelection || len(l.calls) != 0 {
			t.Errorf("Esc from %q: %s", q, badges(m))
		}
	}
	for _, bs := range []string{"backspace", "ctrl+h"} {
		m, l := picker(t, 100, 30, nil, ":fi")
		keys(m, bs)
		if string(m.react.query) != ":f" {
			t.Errorf("%s: query %q", bs, string(m.react.query))
		}
		keys(m, bs)
		if string(m.react.query) != ":" || !m.react.searching() {
			t.Errorf("%s: query %q", bs, string(m.react.query))
		}
		keys(m, bs)
		if m.react.searching() || m.react.matches != nil || strings.Contains(lastRow(m), "Enter pick") {
			t.Fatalf("%s: still searching", bs)
		}
		before := screen(m)
		keys(m, bs)
		if m.react == nil || screen(m) != before {
			t.Errorf("%s on the recent line changed something", bs)
		}
		keys(m, "3")
		if len(l.calls) != 1 || !slices.Equal(l.calls[0].adds, []string{"😂"}) {
			t.Errorf("%s: calls %+v", bs, l.calls)
		}
	}
}

// C4 (B2): a bare `:` lists the message's own reactions in the row's order,
// at most 8, 👍🏽 among them; with none, the words, and Enter sends nothing.
func TestReactSearchBare(t *testing.T) {
	m, _ := picker(t, 100, 30, reactionsOf(bobRec.id, "🎉", "👍🏽", ":partyparrot:", "👍"), ":")
	if got, want := rowKeys(m), []string{":tada:", "👍🏽", ":partyparrot:", ":+1:"}; !slices.Equal(got, want) {
		t.Errorf("rows %q, want %q", got, want)
	}
	m, _ = picker(t, 100, 30, reactionsOf(bobRec.id, "a", "b", "c", "d", "e", "f", "g", "h", "i", "j"), ":")
	if got, want := rowKeys(m), []string{`"a"`, `"b"`, `"c"`, `"d"`, `"e"`, `"f"`, `"g"`, `"h"`}; !slices.Equal(got, want) {
		t.Errorf("rows %q", got)
	}
	m, l := picker(t, 100, 30, nil, ":")
	if s := view(m); !strings.Contains(s, "type an emoji's name") || strings.Contains(s, "no match") {
		t.Errorf("screen:\n%s", s)
	}
	keys(m, "enter", "up", "down")
	if m.react == nil || len(l.calls) != 0 {
		t.Errorf("Enter with no row: %s, calls %+v", badges(m), l.calls)
	}
}

// C5 (B3): the rows and the `▶` hold while reactions come and go; the marks
// follow; the next character uses the new ones; a picked key that went is
// sent; an input that leaves the query as it was moves nothing.
func TestReactSearchRowsHold(t *testing.T) {
	update := func(m *Shell, mods ...func(*client.RoomView)) {
		v := viewOf(adaRec, bobRec)
		v.RoomID = m.cur.id
		both(mods...)(&v)
		feed(m, serverMsg{0, v})
	}
	m, l := picker(t, 100, 30, reactionsOf(bobRec.id, "🎉", ":partyparrot:"), ":")
	keys(m, "down")
	rows := rowKeys(m)
	update(m, reactionsOf(bobRec.id, "👀"), mineOf(bobRec.id, false, "👀"))
	if got := rowKeys(m); !slices.Equal(got, rows) || m.react.at != 1 {
		t.Errorf("rows %q, at %d", got, m.react.at)
	}
	if s := view(m); !strings.Contains(s, ":partyparrot:  on this message") || !strings.Contains(s, "[👀]") {
		t.Errorf("the note or the mark:\n%s", s)
	}
	keys(m, "enter")
	if len(l.calls) != 1 || !slices.Equal(l.calls[0].adds, []string{":partyparrot:"}) {
		t.Errorf("calls %+v", l.calls)
	}

	m, _ = picker(t, 100, 30, reactionsOf(bobRec.id, ":partyparrot:"), ":pa")
	update(m, reactionsOf(bobRec.id, ":pancake_cat:"))
	if got := rowKeys(m); got[0] != ":partyparrot:" {
		t.Errorf("rows moved: %q", got)
	}
	keys(m, "r")
	if got := rowKeys(m); got[0] == ":partyparrot:" || slices.Contains(got, ":pancake_cat:") {
		t.Errorf("after a character: %q", got)
	}
	keys(m, "backspace")
	if got := rowKeys(m); got[0] != ":pancake_cat:" {
		t.Errorf("after Backspace: %q", got)
	}

	// At the limit, and an empty paste.
	m, _ = picker(t, 100, 30, reactionsOf(bobRec.id, ":"+strings.Repeat("a", 70), ":"+strings.Repeat("a", 71)), ":"+strings.Repeat("a", 63))
	keys(m, "down")
	searches := m.reactSearches
	keys(m, "b")
	feed(m, tea.PasteMsg{Content: ""}, tea.PasteMsg{Content: "c"})
	if m.react.at != 1 || m.reactSearches != searches || len(m.react.query) != maxQuery {
		t.Errorf("at %d, %d searches, %d runes", m.react.at, m.reactSearches-searches, len(m.react.query))
	}
}

// C6 (B4): the order, the exact name first, and the matching.
func TestReactSearchOrder(t *testing.T) {
	hold := []string{":fire1:", ":fire2:", ":fire3:", ":fire4:", ":fire5:", ":fire6:", ":fire7:", ":fire8:"}
	for _, tc := range []struct {
		name  string
		own   []string
		query string
		want  []string
	}{
		{"own first, prefix before substring", []string{"xfire", ":firefly:", "🚒"}, ":fir",
			[]string{":firefly:", ":fire_engine:", `"xfire"`, ":fire:", ":fire_extinguisher:"}},
		{"the exact name before 8 own keys", hold, ":fire:", append([]string{":fire:"}, hold[:7]...)},
		{"the exact name before an own text key", []string{":fire:"}, ":fire:", []string{":fire:", ":fire:", ":fire_engine:"}},
		{"the exact name, own and not first in the row", []string{"xfire", ":firefly:", "🔥"}, ":fire",
			[]string{":fire:", ":firefly:", `"xfire"`, ":fire_engine:", ":fire_extinguisher:", ":firecracker:", ":firefighter:", ":fireworks:"}},
		{"the table's prefix before its substring", nil, ":smile",
			[]string{":smile:", ":smile_cat:", ":smiley:", ":smiley_cat:"}},
		{"case ignored", []string{":PartyParrot:"}, ":PARTYP", []string{":PartyParrot:"}},
		{"a closing colon", nil, ":fire:", []string{":fire:", ":fire_engine:"}},
		{"colons alone are a bare colon", []string{"🎉", "ok"}, "::", []string{":tada:", `"ok"`}},
		{"two colons", nil, "::fire", []string{":fire:"}},
		{"colons at both ends", nil, "::fire:", []string{":fire:"}},
		{"own by its table name", []string{"👍🏽", "👍"}, ":+1", []string{":+1:"}},
		{"a key of text by its text", []string{"LGTM"}, ":lgt", []string{`"LGTM"`}},
		{"a key that draws as nothing", []string{"\u200b", "  ", "\x1b", "\u2800", "\u3164", "\uffa0", "\u115f", " \u2800\u3164",
			strings.Repeat("\u2800", 5000), strings.Repeat("\u3164", 5000), "ok"}, ":", []string{`"ok"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := picker(t, 100, 30, reactionsOf(bobRec.id, tc.own...), tc.query)
			got := rowKeys(m)
			if tc.query == ":" && len(got) != len(tc.want) {
				t.Errorf("%d rows, want %d", len(got), len(tc.want))
			}
			if len(got) > reactMaxMatches || len(got) < len(tc.want) || !slices.Equal(got[:len(tc.want)], tc.want) {
				t.Errorf("rows %q, want %q", got, tc.want)
			}
		})
	}
	// A key that shows something after many blanks is not lost.
	late := strings.Repeat("\u2800", 5000) + "x"
	m, _ := picker(t, 100, 30, reactionsOf(bobRec.id, late), ":")
	if len(m.react.matches) != 1 || m.react.matches[0].emoji != late {
		t.Errorf("a key with a blank start: %q", rowKeys(m))
	}
	// The exact name's row is the emoji, never an own key of that text; an
	// own one keeps its note, its mark and the message's form.
	m, _ = picker(t, 100, 30, reactionsOf(bobRec.id, ":fire:"), ":fire:")
	if a, b := m.react.matches[0], m.react.matches[1]; a.emoji != "🔥" || a.own || b.emoji != ":fire:" || !b.own {
		t.Errorf("rows %+v, %+v", a, b)
	}
	m, l := picker(t, 100, 30, both(reactionsOf(bobRec.id, ":heartbeats:", "❤"), mineOf(bobRec.id, false, "❤")), ":heart")
	if s := view(m); !strings.Contains(s, "▶ [❤] :heart:  on this message") {
		t.Errorf("the own exact name:\n%s", s)
	}
	keys(m, "enter")
	if len(l.calls) != 1 || !slices.Equal(l.calls[0].removes, []string{"❤"}) {
		t.Errorf("calls %+v", l.calls)
	}
	// One row per emoji, at most 8.
	m, _ = picker(t, 100, 30, nil, ":a")
	seen := map[string]bool{}
	for _, mt := range m.react.matches {
		if seen[store.EmojiKey(mt.emoji)] {
			t.Errorf("twice: %q", mt.emoji)
		}
		seen[store.EmojiKey(mt.emoji)] = true
	}
	if len(seen) != reactMaxMatches {
		t.Errorf("%d rows", len(seen))
	}
}

// C7 (B4): each name of the table, typed whole, lists its emoji first on a
// message without reactions.
func TestReactSearchEveryName(t *testing.T) {
	m, _ := picker(t, 100, 30, nil, ":")
	for _, g := range gemojiTable() {
		m.setReactQuery([]rune(":" + g.name))
		if len(m.react.matches) == 0 || store.EmojiKey(m.react.matches[0].emoji) != store.EmojiKey(g.emoji) {
			t.Errorf(":%s: rows %q", g.name, rowKeys(m))
		}
	}
}

// C8 (B5): an own key the table lacks is in double quotes unless it is one
// emoji or a plain `:name:`, so that none passes for an emoji's own row.
func TestReactSearchQuotes(t *testing.T) {
	const zwj = "\u200d"
	for _, tc := range []struct {
		key    string
		quoted bool
	}{
		{":partyparrot:", false},
		{":+1_b-C9:", false},
		{"👍🏽", false},
		{"👩🏽" + zwj + "💻", false},
		{"🕵🏽" + zwj + "♂\ufe0f", false},
		{"👩🏻" + zwj + "🤝" + zwj + "👨🏿", false}, // toneless, the table has it as 👫
		{"👩🏻" + zwj + "❤\ufe0f" + zwj + "👨🏿", false},
		{"🧑🏻" + zwj + "❤\ufe0f" + zwj + "🧑🏿", false},             // toneless, 💑
		{"🧑🏻" + zwj + "❤\ufe0f" + zwj + "💋" + zwj + "🧑🏿", false}, // toneless, 💏
		{"👨🏽" + zwj + "👩" + zwj + "👦", true},                     // a family takes no tone
		{"\U0001fae9", false},                                    // newer than the table
		{"\U0001f6d8", false},
		{"💯 :100:", true},
		{"[💯] :100:", true},
		{"💯\u200b", true},
		{"💯\u00a0:100:", true},
		{"💯\u3164:100:", true},
		{"💯\u2800:100:", true},
		{"💯" + zwj, true},
		{"💯" + zwj + zwj, true},
		{"💯\ufe0e", true},
		{"💯\U000e0061", true},
		{"💯\u0301", true},
		{"💯\x1b[0m", true},
		{"💯🏽", true}, // takes no tone: some terminals draw it as 💯
		{"👍🏽🏽", true},
		{"👍🏽\u200b", true},
		{"👩" + zwj + "💻🏽", true},
		{"👩" + zwj + "🤝" + zwj + "👨", true},
		{"🏴\U000e0075\U000e0073\U000e007f", true}, // no such flag: drawn as 🏴
		{"👍👍", true},
		{"👍🏽👍🏽", true},
		{"🏽", true},
		{"LGTM", true},
		{"+1", true},
		{"::", true},
		{":100", true},
		{":a b:", true},
		{":a\u200bb:", true},
		{":a\u3164:", true},
		{":a::b:", true},
		{":\u0444ire:", true},
		{" :fire:", true},
	} {
		m, l := picker(t, 100, 30, reactionsOf(bobRec.id, tc.key), ":")
		if len(m.react.matches) != 1 || m.react.matches[0].quoted != tc.quoted {
			t.Errorf("%+q: %+v, want quoted %v", tc.key, m.react.matches, tc.quoted)
			continue
		}
		checkGrid(t, m, 100, 30)
		if got := strings.Contains(view(m), `▶ "`) && strings.Contains(view(m), `"  on this message`); got != tc.quoted {
			t.Errorf("%+q: in quotes %v:\n%s", tc.key, got, view(m))
		}
		// The quotes are only drawn.
		keys(m, "enter")
		if len(l.calls) != 1 || !slices.Equal(l.calls[0].adds, []string{tc.key}) {
			t.Errorf("%+q: calls %+v", tc.key, l.calls)
		}
	}
	// A quote is no text to match, and 💯's own row comes before its copy.
	m, _ := picker(t, 100, 30, reactionsOf(bobRec.id, "LGTM"), `:"`)
	if len(m.react.matches) != 0 {
		t.Errorf("a quote matched: %q", rowKeys(m))
	}
	m, _ = picker(t, 100, 30, reactionsOf(bobRec.id, "💯 :100:"), ":100")
	if s := view(m); m.react.matches[0].emoji != "💯" || !strings.Contains(s, "▶ 💯 :100: ") || !strings.Contains(s, `  "💯 :100:"  on this message`) {
		t.Errorf("rows %q:\n%s", rowKeys(m), s)
	}
	// A cut key keeps its closing quote: at 64 cells, in a narrow box, in
	// brackets when marked; the key keeps 8 cells before the note goes.
	long := strings.Repeat("long ", 20)
	for _, tc := range []struct {
		w    int
		mine bool
		want string
	}{
		{120, false, `▶ "` + long[:63] + `…"  on this message`},
		{120, true, `▶ ["` + long[:63] + `…"]  on this message`},
		{30, false, `▶ "long long long long lon…"`}, // 7 cells: the note goes
		{31, false, `▶ "long lo…"  on this message`},
		{32, true, `▶ ["long long long long lon…"]`},
		{33, true, `▶ ["long lo…"]  on this message`},
	} {
		mod := reactionsOf(bobRec.id, long)
		if tc.mine {
			mod = both(mod, mineOf(bobRec.id, false, long))
		}
		m, _ := picker(t, tc.w, 24, mod, ":")
		checkGrid(t, m, tc.w, 24)
		if s := view(m); !strings.Contains(s, tc.want) {
			t.Errorf("width %d, mine %v: no %q:\n%s", tc.w, tc.mine, tc.want, s)
		}
	}
}

// C8 (B5): own rows end with the note; a narrow box cuts the name, to no
// less than 8 cells, before the note goes; every width draws a whole grid,
// also after a resize while searching.
func TestReactSearchNarrow(t *testing.T) {
	long := ":" + strings.Repeat("long", 10) + ":"
	m, _ := picker(t, 30, 24, reactionsOf(bobRec.id, long, "🎉"), ":")
	s := view(m)
	if !strings.Contains(s, "▶ :longlon…  on this message") { // 9 cells of the key
		t.Errorf("the long key:\n%s", s)
	}
	// One cell short of 8 for the name, the note goes and the name takes its
	// room: a marked key loses two cells to its brackets.
	marked := both(reactionsOf(bobRec.id, long), mineOf(bobRec.id, false, long))
	m, _ = picker(t, 30, 24, marked, ":")
	if s := view(m); !strings.Contains(s, "▶ [:longlonglonglonglonglo…]") || strings.Contains(s, "on this message") {
		t.Errorf("the note at 7 cells:\n%s", s)
	}
	m, _ = picker(t, 31, 24, marked, ":")
	if s := view(m); !strings.Contains(s, "▶ [:longlo…]  on this message") {
		t.Errorf("the note at 8 cells:\n%s", s)
	}
	for w := minWidth; w <= 80; w++ {
		for _, mod := range []func(*client.RoomView){
			reactionsOf(bobRec.id, long, "🎉", "👍🏽", "日本語日本語日本語日本語日本語日本語"),
			both(reactionsOf(bobRec.id, long, "🎉"), mineOf(bobRec.id, false, long, "🎉")),
			both(reactionsOf(bobRec.id, "long "+long, "💯 :100:"), mineOf(bobRec.id, false, "long "+long)),
		} {
			m, _ := picker(t, w, 24, mod, ":")
			checkGrid(t, m, w, 24)
			rows := 0
			for _, l := range strings.Split(view(m), "\n") {
				if !strings.Contains(l, "long") {
					continue
				}
				rows++
				_, after, _ := strings.Cut(l, "▶ ")
				name, _, note := strings.Cut(after, "  on this message")
				if note && ansi.StringWidth(strings.TrimRight(name, " ")) < reactNameCells {
					t.Errorf("width %d: %q", w, l)
				}
			}
			if rows == 0 {
				t.Errorf("width %d: no long key:\n%s", w, view(m))
			}
		}
	}
	m, _ = picker(t, 100, 30, reactionsOf(bobRec.id, long), ":lo")
	for _, sz := range [][2]int{{30, 24}, {44, 12}, {100, 30}, {59, 9}, {30, 8}} {
		feed(m, tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		checkGrid(t, m, sz[0], sz[1])
		if string(m.react.query) != ":lo" || m.react.at != 0 {
			t.Errorf("%v: query %q", sz, string(m.react.query))
		}
	}
	// A name cut in a narrow box keeps its note.
	m, _ = picker(t, 40, 24, reactionsOf(bobRec.id, "🧯"), ":")
	if s := view(m); !strings.Contains(s, "on this message") || !strings.Contains(s, "…") {
		t.Errorf("cut name:\n%s", s)
	}
}

// C9 (B6): the move keys go around the ends; a change puts the `▶` first;
// Ctrl+J is Enter; `?`, `+` and digits join the query, of 64 runes at most;
// other keys and a tap do nothing; Ctrl+C and Ctrl+L work.
func TestReactSearchKeys(t *testing.T) {
	m, l := picker(t, 100, 30, nil, ":fire")
	n := len(m.react.matches)
	for _, k := range []string{"up", "ctrl+p", "shift+tab"} {
		m.react.at = 0
		keys(m, k)
		if m.react.at != n-1 {
			t.Errorf("%s: at %d of %d", k, m.react.at, n)
		}
	}
	for _, k := range []string{"down", "ctrl+n", "tab"} {
		m.react.at = n - 1
		keys(m, k)
		if m.react.at != 0 {
			t.Errorf("%s: at %d", k, m.react.at)
		}
		keys(m, k)
		if m.react.at != 1 {
			t.Errorf("%s: at %d", k, m.react.at)
		}
	}
	keys(m, "_")
	if m.react.at != 0 {
		t.Errorf("after a change: at %d", m.react.at)
	}
	before := screen(m)
	for _, k := range []string{"left", "right", "alt+a", "ctrl+k", "ctrl+u", "f1", "f2", "f3", "shift+up", "pgup"} {
		msg := key(k)
		switch k {
		case "f1", "f2", "f3", "shift+up", "ctrl+u":
			msg.Text = ""
		}
		feed(m, msg)
		if m.react == nil || screen(m) != before {
			t.Fatalf("key %q changed something: %s", k, badges(m))
		}
	}
	x, y, ok := paneCell(m, "deploy is done")
	if !ok {
		t.Fatal("no pane row")
	}
	feed(m, tapAt(x, y)...)
	if screen(m) != before || len(l.calls) != 0 {
		t.Error("a tap changed something")
	}
	keys(m, "?", "+", "7")
	if got := string(m.react.query); got != ":fire_?+7" {
		t.Errorf("query %q", got)
	}
	feed(m, tea.PasteMsg{Content: strings.Repeat("y", 100)})
	keys(m, "z")
	if len(m.react.query) != maxQuery {
		t.Errorf("%d runes", len(m.react.query))
	}
	if cmd := keys(m, "ctrl+l"); !isClearScreen(cmd) || m.top() != modeReact {
		t.Error("Ctrl+L")
	}
	cmd := keys(m, "ctrl+c")
	if cmd == nil {
		t.Fatal("Ctrl+C did nothing")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("Ctrl+C did not quit")
	}
	m, l = picker(t, 100, 30, nil, ":100")
	m.enhanced = false
	keys(m, "ctrl+j")
	if len(l.calls) != 1 {
		t.Errorf("Ctrl+J: calls %+v", l.calls)
	}
}

// C10 (B7): a paste joins the query by its first line, and never picks; on
// the recent line one with `:` opens the search, another does nothing.
func TestReactSearchPaste(t *testing.T) {
	m, l := picker(t, 100, 30, nil, "")
	for _, p := range []string{"123", "1", "fire", " :x", "\n:x"} {
		feed(m, tea.PasteMsg{Content: p})
		if m.react.searching() || len(l.calls) != 0 {
			t.Fatalf("paste %q: query %q, calls %+v", p, string(m.react.query), l.calls)
		}
	}
	feed(m, tea.PasteMsg{Content: ":10\r\n0\n"})
	if got := string(m.react.query); got != ":10" {
		t.Errorf("query %q", got)
	}
	feed(m, tea.PasteMsg{Content: "0\x07\u202e\n"})
	if got := string(m.react.query); got != ":100" || len(l.calls) != 0 {
		t.Errorf("query %q, calls %+v", got, l.calls)
	}
	// `:fire:` pasted after a typed `:` finds it.
	m, _ = picker(t, 100, 30, nil, ":")
	feed(m, tea.PasteMsg{Content: ":fire:"})
	if got := rowKeys(m); len(got) == 0 || got[0] != ":fire:" || len(m.draft) != 0 {
		t.Errorf("rows %q", got)
	}
}

// C11 (B8): an own key is sent in the message's form, a table's in the
// table's; marked, as a remove; a table emoji goes to the front of the
// recent list, a key the table lacks never.
func TestReactSearchPick(t *testing.T) {
	for _, tc := range []struct {
		name    string
		own     []string
		mine    []string
		query   string
		adds    []string
		removes []string
		front   string
	}{
		{"own form", []string{"❤"}, nil, ":heart", []string{"❤"}, nil, "❤️"},
		{"own, mine", []string{"❤"}, []string{"❤️"}, ":heart", nil, []string{"❤"}, "❤️"},
		{"table form", nil, nil, ":heart", []string{"❤️"}, nil, "❤️"},
		{"table, mine", nil, []string{"💯"}, ":100", nil, []string{"💯"}, "💯"},
		{"a key of text", []string{":partyparrot:"}, nil, ":party", []string{":partyparrot:"}, nil, "👍"},
		{"a key of text, mine", []string{":partyparrot:"}, []string{":partyparrot:"}, ":party", nil, []string{":partyparrot:"}, "👍"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, l := picker(t, 100, 30, both(reactionsOf(bobRec.id, tc.own...), mineOf(bobRec.id, false, tc.mine...)), tc.query)
			keys(m, "enter")
			if len(l.calls) != 1 || !slices.Equal(l.calls[0].adds, tc.adds) || !slices.Equal(l.calls[0].removes, tc.removes) {
				t.Fatalf("calls %+v", l.calls)
			}
			if got := m.recentEmojis(); got[0] != tc.front || len(got) != len(recentDefault) || slices.Contains(got, ":partyparrot:") {
				t.Errorf("recent %q", got)
			}
		})
	}
}

// C12 (B8): the checks at Enter close the picker and send nothing; offline
// the reaction is queued.
func TestReactSearchRechecks(t *testing.T) {
	gone := bobRec
	gone.log, gone.extra = at(4, 14, 40), map[string]any{"deleted": true}
	for _, tc := range []struct {
		name string
		prep func(m *Shell)
		want string
		sent int
	}{
		{"deleted", func(m *Shell) { feed(m, replyView(m, adaRec, gone)) }, "can't react to a deleted message", 0},
		{"no reactions", func(m *Shell) { m.servers[0].caps = []string{"rooms"} }, "this server doesn't allow reactions", 0},
		{"another account", func(m *Shell) { m.panes[m.cur].view.You = "carol" }, "nothing sent: you are signed in as another account now", 0},
		{"signed out", func(m *Shell) { m.reactSend = nil; m.servers[0].session = nil }, "Example Chat is not signed in: nothing sent", 0},
		{"offline", func(m *Shell) { m.servers[0].state = client.Backoff }, "", 1},
		{"the message left the view", func(m *Shell) { feed(m, replyView(m, adaRec)) }, "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, l := picker(t, 100, 30, nil, ":100")
			tc.prep(m)
			keys(m, "enter")
			if got := strings.TrimPrefix(noteText(m), "! "); got != tc.want {
				t.Errorf("note %q, want %q", got, tc.want)
			}
			if m.react != nil || len(l.calls) != tc.sent {
				t.Errorf("%s, calls %d", badges(m), len(l.calls))
			}
		})
	}
}

// paneAt is a picker shell whose pane, without the picker, has n rows.
func paneAt(t *testing.T, w, n int) (*Shell, *reactLog) {
	t.Helper()
	for h := minHeight; h < 40; h++ {
		m, _, l := reactShell(Options{}, w, h, nil)
		if _, got := m.paneRoom(); got == n {
			keys(m, "up", "+")
			return m, l
		}
	}
	t.Fatalf("no height gives a pane of %d rows at %d", n, w)
	return nil, nil
}

// boxRows is the height of the box on the screen, 0 without one.
func boxRows(m *Shell) int {
	top, n := -1, 0
	for i, l := range strings.Split(plainScreen(m), "\n") {
		if strings.Contains(l, "┌") {
			top = i
		}
		if top >= 0 && strings.Contains(l, "└") {
			n = i - top + 1
			break
		}
	}
	return n
}

// C13 (B9): the box at each pane height; the message's row in view, the
// list scrolled to the `▶`; `:` and a paste with `:` refused under 5.
func TestN180_SearchRows(t *testing.T) {
	for _, w := range []int{44, 72} {
		for n := 3; n <= 14; n++ {
			if w == 72 && n == 3 {
				continue // a sidebar layout's pane of 3 is under the minimum height
			}
			m, l := paneAt(t, w, n)
			want := 4
			switch {
			case n < 4:
				want = 0
			case n == 4:
				want = 3
			}
			if got := boxRows(m); got != want {
				t.Errorf("%d, pane %d: recent box of %d rows, want %d:\n%s", w, n, got, want, view(m))
			}
			if st := lastRow(m); n < 5 && strings.Contains(st, ": search") {
				t.Errorf("%d, pane %d: status %q", w, n, st)
			}
			keys(m, ":")
			if n < 5 {
				noteIs(t, m, "no room to search here")
				m.notice = nil
				feed(m, tea.PasteMsg{Content: ":100"})
				noteIs(t, m, "no room to search here")
				if m.react.searching() {
					t.Errorf("%d, pane %d: searching", w, n)
				}
				keys(m, "1")
				if len(l.calls) != 1 {
					t.Errorf("%d, pane %d: the recent line: %+v", w, n, l.calls)
				}
				continue
			}
			keys(m, "a")
			want = min(n-1, 12)
			if n == 5 {
				want = 4
			}
			if got := boxRows(m); got != want {
				t.Errorf("%d, pane %d: search box of %d rows, want %d:\n%s", w, n, got, want, view(m))
			}
			if recent := strings.Contains(view(m), "1 👍"); recent != (n >= 6) {
				t.Errorf("%d, pane %d: recent line %v:\n%s", w, n, recent, view(m))
			}
			if _, rows := m.paneSize(); rows != n-want || rows < 1 {
				t.Errorf("%d, pane %d: %d rows left", w, n, rows)
			}
			if s := view(m); !strings.Contains(s, "▶ all quiet") && !strings.Contains(s, "▶ second line") {
				t.Errorf("%d, pane %d: the message left the view:\n%s", w, n, s)
			}
			for i := range reactMaxMatches + 1 {
				at := i % reactMaxMatches
				name := m.react.matches[at].name.String()
				if s := view(m); !strings.Contains(s, name) || strings.Count(s, "▶ ") < 2 {
					t.Errorf("%d, pane %d: row %d %s out of view:\n%s", w, n, at, name, s)
				}
				keys(m, "down")
			}
			checkGrid(t, m, w, m.height)
		}
	}
}

// N180 (B5): a joined emoji or a flag newer than the table is in quotes,
// can be picked, and is sent unchanged.
func TestN180_NewerJoinsQuoted(t *testing.T) {
	// drawn: the stand-in of a terminal without Unicode mode 2027.
	for _, tc := range []struct{ key, drawn string }{{"🐦\u200d🔥", "🐦"}, {"🇨🇶", "CQ"}} {
		key := tc.key
		m, l := picker(t, 100, 30, reactionsOf(bobRec.id, key), ":")
		if s := view(m); !m.react.matches[0].quoted || !strings.Contains(s, `▶ "`+tc.drawn+`"  on this message`) {
			t.Errorf("%+q: not in quotes:\n%s", key, s)
		}
		keys(m, "enter")
		if len(l.calls) != 1 || !slices.Equal(l.calls[0].adds, []string{key}) {
			t.Errorf("%+q: calls %+v", key, l.calls)
		}
	}
}

// C14 (B9): shrunk under 5 rows while searching, Enter sends nothing and
// says so, typing and Backspace work, and a taller pane shows the query.
func TestN180_SearchShrinks(t *testing.T) {
	m, l := picker(t, 72, 24, nil, ":10")
	for _, h := range []int{8, 7, 6, 5, 4} {
		feed(m, tea.WindowSizeMsg{Width: 72, Height: h})
		if _, n := m.paneRoom(); n >= 5 {
			continue
		}
		if boxRows(m) != 0 {
			t.Errorf("height %d: a box:\n%s", h, view(m))
		}
		keys(m, "enter")
		noteIs(t, m, "no room to search here")
		if m.react == nil || len(l.calls) != 0 {
			t.Fatalf("height %d: %s, calls %+v", h, badges(m), l.calls)
		}
		at := m.react.at
		keys(m, "down", "up")
		if st := lastRow(m); m.react.at != at || !strings.Contains(st, "Esc close") || strings.Contains(st, "Enter pick") {
			t.Errorf("height %d: at %d, status %q", h, m.react.at, st)
		}
		keys(m, "0", "x", "backspace")
		if got := string(m.react.query); got != ":100" {
			t.Errorf("height %d: query %q", h, got)
		}
		feed(m, tea.PasteMsg{Content: "x"})
		keys(m, "backspace", "backspace")
		checkGrid(t, m, 72, h)
	}
	keys(m, "0")
	feed(m, tea.WindowSizeMsg{Width: 72, Height: 24})
	if s := view(m); !strings.Contains(s, " :100") || !strings.Contains(s, "▶ 💯 :100:") {
		t.Errorf("taller:\n%s", s)
	}
}

// C15 (B10): the hints in each state; the cursor at the query's end; a
// query wider than the box shows its end.
func TestReactSearchHints(t *testing.T) {
	hint := func(m *Shell) string {
		_, after, _ := strings.Cut(lastRow(m), "Example Chat")
		return strings.TrimSpace(after)
	}
	m, _ := picker(t, 100, 30, nil, "")
	if got := hint(m); got != "1–5 pick · : search · Esc close" {
		t.Errorf("recent: %q", got)
	}
	if m.View().Cursor != nil {
		t.Error("a cursor on the recent line")
	}
	for q, want := range map[string]string{":": "Esc close", ":fire": "Enter pick · ↑↓ move · Esc close", ":zzzz": "Esc close"} {
		m, _ := picker(t, 100, 30, nil, q)
		if got := hint(m); got != want {
			t.Errorf("%q: %q, want %q", q, got, want)
		}
		c := m.View().Cursor
		if c == nil {
			t.Fatalf("%q: no cursor", q)
		}
		row := []rune(strings.Split(view(m), "\n")[c.Y])
		if before := ansi.Truncate(string(row), c.X, ""); !strings.HasSuffix(before, "│ "+q) {
			t.Errorf("%q: cursor after %q", q, before)
		}
	}
	m, _ = picker(t, 44, 30, nil, ":fire")
	if got := hint(m); got != "Esc close" {
		t.Errorf("narrow bar: %q", got)
	}
	a, _, _ := reactShell(Options{ASCII: true, NoColor: true}, 100, 30, nil)
	keys(a, "up", "+", ":", "a")
	if got := hint(a); got != "Enter pick - ^v move - Esc close" {
		t.Errorf("ASCII: %q", got)
	}
	m, _ = picker(t, 30, 30, nil, ":"+strings.Repeat("abcdefghij", 4)+"END")
	c := m.View().Cursor
	s := strings.Split(view(m), "\n")[c.Y]
	if before := ansi.Truncate(s, c.X, ""); !strings.HasSuffix(before, "hijEND") || strings.Contains(s, ":abc") || c.X >= 29 {
		t.Errorf("long query: cursor %d in %q", c.X, s)
	}
	checkGrid(t, m, 30, 30)
}

// C16 (B1, B3, B9): the states and events, cell by cell.
func TestReactSearchStates(t *testing.T) {
	type cell struct {
		open, searching bool
		query           string
		sent            int
		note            string
	}
	states := []struct {
		name  string
		start string // typed after `+`
		h     int    // shrunk to this height after start; 0: not
	}{
		{"recent", "", 0},
		{"recent, short", "", 6},
		{"a row", ":100", 0},
		{"no row", ":zzzz", 0},
		{"shrunk", ":100", 6},
	}
	const room = "no room to search here"
	closed := cell{}
	want := map[string]map[string]cell{
		"recent": {
			"1": {sent: 1}, ":": {open: true, searching: true, query: ":"}, "a": {open: true}, "backspace": {open: true},
			"enter": {open: true}, "up": {open: true}, "down": {open: true}, "esc": closed,
			"paste :x": {open: true, searching: true, query: ":x"}, "paste x": {open: true},
		},
		"recent, short": {
			"1": {sent: 1}, ":": {open: true, note: room}, "a": {open: true}, "backspace": {open: true},
			"enter": {open: true}, "up": {open: true}, "down": {open: true}, "esc": closed,
			"paste :x": {open: true, note: room}, "paste x": {open: true},
		},
		"a row": {
			"1": {open: true, searching: true, query: ":1001"}, ":": {open: true, searching: true, query: ":100:"},
			"a": {open: true, searching: true, query: ":100a"}, "backspace": {open: true, searching: true, query: ":10"},
			"enter": {sent: 1}, "up": {open: true, searching: true, query: ":100"}, "down": {open: true, searching: true, query: ":100"},
			"esc": closed, "paste :x": {open: true, searching: true, query: ":100:x"}, "paste x": {open: true, searching: true, query: ":100x"},
		},
		"no row": {
			"1": {open: true, searching: true, query: ":zzzz1"}, ":": {open: true, searching: true, query: ":zzzz:"},
			"a": {open: true, searching: true, query: ":zzzza"}, "backspace": {open: true, searching: true, query: ":zzz"},
			"enter": {open: true, searching: true, query: ":zzzz"}, "up": {open: true, searching: true, query: ":zzzz"},
			"down": {open: true, searching: true, query: ":zzzz"}, "esc": closed,
			"paste :x": {open: true, searching: true, query: ":zzzz:x"}, "paste x": {open: true, searching: true, query: ":zzzzx"},
		},
		"shrunk": {
			"1": {open: true, searching: true, query: ":1001"}, ":": {open: true, searching: true, query: ":100:"},
			"a": {open: true, searching: true, query: ":100a"}, "backspace": {open: true, searching: true, query: ":10"},
			"enter": {open: true, searching: true, query: ":100", note: room}, "up": {open: true, searching: true, query: ":100"},
			"down": {open: true, searching: true, query: ":100"}, "esc": closed,
			"paste :x": {open: true, searching: true, query: ":100:x"}, "paste x": {open: true, searching: true, query: ":100x"},
		},
	}
	input := func(m *Shell, in string) {
		if p, ok := strings.CutPrefix(in, "paste "); ok {
			feed(m, tea.PasteMsg{Content: p})
			return
		}
		keys(m, in)
	}
	for _, st := range states {
		setup := func() (*Shell, *reactLog) {
			m, l := picker(t, 72, 24, nil, st.start)
			if st.h != 0 {
				feed(m, tea.WindowSizeMsg{Width: 72, Height: st.h})
				if _, n := m.paneRoom(); n >= 5 || n < 1 {
					t.Fatalf("pane %d", n)
				}
			}
			return m, l
		}
		for in, w := range want[st.name] {
			m, l := setup()
			input(m, in)
			got := cell{open: m.react != nil, sent: len(l.calls), note: strings.TrimPrefix(noteText(m), "! ")}
			if m.react != nil {
				got.searching, got.query = m.react.searching(), string(m.react.query)
			}
			if got != w {
				t.Errorf("%s, %q: %+v, want %+v", st.name, in, got, w)
			}
		}
		// Under the quit question, every key is the question's and a paste
		// is left out; Esc closes the question, the picker as it was.
		for in := range want[st.name] {
			m, l := setup()
			feed(m, outboxOf(post(1, "waiting", client.Queued)))
			keys(m, "ctrl+c")
			if !m.asking() {
				t.Fatalf("%s: no question", st.name)
			}
			query := string(m.react.query)
			m.confirm.settle = false
			input(m, in)
			if m.react == nil || string(m.react.query) != query || len(l.calls) != 0 {
				t.Errorf("%s under the question, %q: query %q, calls %d", st.name, in, query, len(l.calls))
			}
			// Esc and Enter answer no; no other key or paste closes it.
			if want := in != "esc" && in != "enter"; m.asking() != want {
				t.Errorf("%s under the question, %q: asking %v", st.name, in, m.asking())
			}
			if strings.HasPrefix(in, "paste ") && !strings.Contains(noteText(m), "a paste while asking was left out") {
				t.Errorf("%s: note %q", st.name, noteText(m))
			}
		}
	}
	// The room leaves the list: the picker closes, the query with it.
	m, l := picker(t, 100, 30, nil, ":100")
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "ops", Title: "ops", Tracked: true}}}})
	keys(m, "enter")
	if m.react != nil || slices.Contains(m.stack, modeReact) || len(l.calls) != 0 {
		t.Errorf("room gone: %s, calls %d", badges(m), len(l.calls))
	}
	// The message leaves the view: the next change finds no own reactions.
	m, _ = picker(t, 100, 30, reactionsOf(bobRec.id, ":partyparrot:"), ":pa")
	feed(m, replyView(m, adaRec))
	if got := rowKeys(m); got[0] != ":partyparrot:" {
		t.Errorf("rows moved: %q", got)
	}
	keys(m, "r")
	if got := rowKeys(m); slices.Contains(got, ":partyparrot:") || len(got) == 0 {
		t.Errorf("rows %q", got)
	}
}

// C17: Esc and a refused pick put the pane back where it was after a search
// made the box taller.
func TestReactSearchPutsViewBack(t *testing.T) {
	var recs []rec
	for i := range 30 {
		recs = append(recs, rec{id: at(0, 9, i), from: "bob", name: "Bob", text: "line " + strconv.Itoa(i)})
	}
	for _, end := range []string{"esc", "enter"} {
		m, _, _ := reactShell(Options{}, 100, 24, nil, recs...)
		keys(m, "up", "g")
		for range 12 {
			keys(m, "j")
		}
		want := plainScreen(m)
		keys(m, "+", ":", "a")
		if m.top() != modeReact || boxRows(m) != 12 {
			t.Fatalf("box %d:\n%s", boxRows(m), view(m))
		}
		if end == "enter" {
			m.servers[0].caps = []string{"rooms"}
		}
		keys(m, end)
		got := plainScreen(m)
		if strings.Join(strings.Split(got, "\n")[:20], "\n") != strings.Join(strings.Split(want, "\n")[:20], "\n") {
			t.Errorf("after %s:\n%s\nwant\n%s", end, got, want)
		}
	}
}

// C18 (B3): the rows are worked out at a change of the query, once, never
// in a draw, reading the message's reactions and the table once each.
func TestReactSearchWork(t *testing.T) {
	var own []string
	for i := range 1000 {
		own = append(own, "key"+strconv.Itoa(i))
	}
	m, _ := picker(t, 100, 30, reactionsOf(bobRec.id, own...), "")
	if m.reactSearches != 0 {
		t.Fatalf("%d searches on the recent line", m.reactSearches)
	}
	// The totals, the table, and the own keys gathered from the totals.
	once := len(own) + len(gemojiTable()) + len(own)
	for i, k := range []string{":", "k", "e", "y"} {
		keys(m, k)
		for range 5 {
			m.View()
		}
		keys(m, "down", "up")
		if m.reactSearches != i+1 {
			t.Errorf("after %q: %d searches", k, m.reactSearches)
		}
		if m.reactSteps != (i+1)*once {
			t.Errorf("after %q: %d steps, want %d a search", k, m.reactSteps, once)
		}
	}
	if got := gemojiReads.Load(); got != 1 {
		t.Errorf("the table was read %d times", got)
	}
	if len(m.react.matches) != reactMaxMatches {
		t.Errorf("%d rows", len(m.react.matches))
	}
}

// C19 (S-M11): a hostile key on the message draws nothing unsafe, listed or
// picked, and what follows it is drawn.
func TestReactSearchHostile(t *testing.T) {
	run := func(h string) (*Shell, *reactLog) {
		return picker(t, 100, 30, reactionsOf(bobRec.id, "k"+h+"MARK", "after"), ":")
	}
	plain, _ := run("")
	before := hostile.Styles(screen(plain))
	keys(plain, "enter")
	after := hostile.Styles(screen(plain))
	for _, h := range []string{hostile.CSI, hostile.OSC, hostile.Escapes, hostile.C1, hostile.C0, hostile.Bidi, hostile.All} {
		m, l := run(h)
		s := screen(m)
		hostile.Check(t, "search", s, before)
		checkGrid(t, m, 100, 30)
		if !strings.Contains(ansi.Strip(s), "after") || !strings.Contains(ansi.Strip(s), "▶ k") {
			t.Errorf("rows:\n%s", ansi.Strip(s))
		}
		if h != hostile.All && !strings.Contains(ansi.Strip(s), "MARK") {
			t.Errorf("no marker:\n%s", ansi.Strip(s))
		}
		keys(m, "enter")
		if len(l.calls) != 1 || !slices.Equal(l.calls[0].adds, []string{"k" + h + "MARK"}) {
			t.Errorf("calls %+v", l.calls)
		}
		hostile.Check(t, "after the pick", screen(m), after)
	}
}

// FuzzReactSearch puts any key on the message and searches for any text:
// the screen stays whole with no control on it, at most 8 rows are listed,
// and Enter sends an own key byte for byte.
func FuzzReactSearch(f *testing.F) {
	for _, s := range []struct {
		key, query string
		w          uint8
	}{
		{":partyparrot:", "pa", 72},
		{hostile.All, "", 100},
		{"k" + hostile.All, "k", 44},
		{"::::", ":", 30},
		{strings.Repeat("日本語", 40), "日", 31},
		{"\u200b", "", 60},
		{"👍\ufe0f", "+1", 40},
		{"💯 :100:", "100", 40},
		{"👩🏽\u200d💻", "", 31},
		{strings.Repeat("\u2800", 300), "", 44},
		{strings.Repeat("a", 3000), strings.Repeat("a", 100), 30},
		{"\xff\x9b", "\u202e\x1b[2J", 80},
	} {
		f.Add(s.key, s.query, s.w)
	}
	f.Fuzz(func(t *testing.T, key, query string, w uint8) {
		width := minWidth + int(w)%130
		m, l := picker(t, width, 24, reactionsOf(bobRec.id, key, "after"), ":")
		check(t, m, width, 24)
		feed(m, tea.PasteMsg{Content: query})
		check(t, m, width, 24)
		if len(m.react.matches) > reactMaxMatches || len(m.react.query) > maxQuery {
			t.Fatalf("%d rows, %d runes", len(m.react.matches), len(m.react.query))
		}
		if len(m.react.matches) == 0 {
			return
		}
		first := m.react.matches[0]
		keys(m, "enter")
		if len(l.calls) != 1 || !slices.Equal(l.calls[0].adds, []string{first.emoji}) {
			t.Fatalf("calls %+v, want %q", l.calls, first.emoji)
		}
		if first.own && first.emoji != key && first.emoji != "after" {
			t.Fatalf("own key %q sent as %q", key, first.emoji)
		}
		check(t, m, width, 24)
	})
}

// C21 (B11): before any room was chosen, with the picker open or searching,
// a room list that arrives leaves the view, the query and the picker.
func TestReactChoosesRoom(t *testing.T) {
	general := client.Room{ID: "general", Title: "general", Tracked: true}
	aaa := client.Room{ID: "aaa", Title: "aaa", Tracked: true}
	for _, tc := range []struct {
		name  string
		srv   int // the server of the room in view
		query string
		prep  func(m *Shell)
		ev    tea.Msg
	}{
		// The other server is the first of the file: its rooms come first.
		{"another server's first list", 1, "", nil,
			serverMsg{0, client.RoomsListed{Joined: []client.Room{aaa}}}},
		{"another server's first list, searching", 1, ":fi", nil,
			serverMsg{0, client.RoomsListed{Joined: []client.Room{aaa}}}},
		{"the last run's room", 0, ":fi", func(m *Shell) { m.restore = roomRef{0, "zzz"} },
			serverMsg{0, client.RoomsListed{Joined: []client.Room{general, {ID: "zzz", Title: "zzz", Tracked: true}}}}},
		{"a new room that sorts first", 0, ":fi", nil,
			serverMsg{0, client.RoomsListed{Joined: []client.Room{aaa, general}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			servers, ev := roomServers()
			m := shellWith(Options{}, 100, 30, servers, ev[:4]...)
			feed(m, serverMsg{tc.srv, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"rooms", "reactions"}}}})
			feed(m, serverMsg{tc.srv, client.RoomsListed{Joined: []client.Room{general}}})
			v := viewOf(adaRec, bobRec)
			v.RoomID = "general"
			feed(m, serverMsg{tc.srv, v})
			if m.moved || m.cur != (roomRef{tc.srv, "general"}) {
				t.Fatalf("set up: moved %v, %+v", m.moved, m.cur)
			}
			keys(m, "up")
			if tc.prep != nil {
				tc.prep(m)
			}
			keys(m, "+")
			keys(m, typed(tc.query)...)
			feed(m, tc.ev)
			if m.cur != (roomRef{tc.srv, "general"}) || m.react == nil || string(m.react.query) != tc.query {
				t.Errorf("%+v, %s", m.cur, badges(m))
			}
		})
	}
}
