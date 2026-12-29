package ui

import (
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// The keys of M4.1b (docs/briefs/M4.1b.md).

// ek is a key press by tea.Key.String's name, with its modifiers, a
// capital after alt+ as the decoder reports it.
func ek(name string) tea.KeyPressMsg {
	var mod tea.KeyMod
	for {
		if rest, ok := strings.CutPrefix(name, "ctrl+"); ok {
			mod, name = mod|tea.ModCtrl, rest
		} else if rest, ok := strings.CutPrefix(name, "alt+"); ok {
			mod, name = mod|tea.ModAlt, rest
		} else {
			break
		}
	}
	codes := map[string]rune{"left": tea.KeyLeft, "right": tea.KeyRight, "home": tea.KeyHome, "end": tea.KeyEnd,
		"delete": tea.KeyDelete, "backspace": tea.KeyBackspace}
	if c, ok := codes[name]; ok {
		return tea.KeyPressMsg{Code: c, Mod: mod}
	}
	r := []rune(name)[0]
	if mod != 0 && unicode.IsUpper(r) {
		return tea.KeyPressMsg{Code: unicode.ToLower(r), ShiftedCode: r, Mod: mod | tea.ModShift}
	}
	return tea.KeyPressMsg{Code: r, Mod: mod}
}

func press41(m *Shell, names ...string) {
	for _, n := range names {
		m.Update(ek(n))
	}
}

// loadDraft puts s in the input, the cursor where its | is, as an edit's
// load may (tabs and all).
func loadDraft(m *Shell, s string) {
	before, after, ok := strings.Cut(s, "|")
	if !ok {
		panic("no cursor in " + s)
	}
	m.draft = []rune(before + after)
	m.setPos(utf8.RuneCountInString(before))
}

// shownDraft is the draft with a | at the cursor.
func shownDraft(m *Shell) string {
	p := m.pos()
	return string(m.draft[:p]) + "|" + string(m.draft[p:])
}

type keyCase struct{ from, want string }

func checkKey(t *testing.T, key string, cases []keyCase) {
	t.Helper()
	for _, c := range cases {
		m, _ := inputShell(Options{}, 100, 30)
		loadDraft(m, c.from)
		press41(m, key)
		if got := shownDraft(m); got != c.want || badges(m) != "WRITE" {
			t.Errorf("%s on %q: %q (%s), want %q", key, c.from, got, badges(m), c.want)
		}
	}
}

// C4 (B1).
func TestLineEndKeys(t *testing.T) {
	long := strings.Repeat("word ", 60)
	checkKey(t, "ctrl+a", []keyCase{
		{"one|\ntwo\nthree", "|one\ntwo\nthree"},
		{"one\nt|wo\nthree", "one\n|two\nthree"},
		{"one\ntwo\nthr|ee", "one\ntwo\n|three"},
		{"one\n|two", "one\n|two"},
		{"one\n|\ntwo", "one\n|\ntwo"},
		{"|", "|"},
		{long + "|end", "|" + long + "end"},
	})
	checkKey(t, "ctrl+e", []keyCase{
		{"o|ne\ntwo\nthree", "one|\ntwo\nthree"},
		{"one\n|two\nthree", "one\ntwo|\nthree"},
		{"one\ntwo\n|three", "one\ntwo\nthree|"},
		{"one|\ntwo", "one|\ntwo"},
		{"one\n|\ntwo", "one\n|\ntwo"},
		{"|", "|"},
		{"|" + long + "end", long + "end|"},
	})
}

// cursorRow is the row of the input the cursor is drawn on.
func cursorRow(m *Shell) int {
	_, cr, _, _ := m.inputShape(m.width, m.height)
	return cr
}

// C5 (B2): at 40 columns a row holds 38 cells.
func TestRowEndKeys(t *testing.T) {
	a := func(n int) string { return strings.Repeat("a", n) }
	for _, c := range []struct {
		name, text      string
		pos, home, end  int
		rowOfEndIsLater bool // the end is the line's, on the empty row below
	}{
		{"first row", a(86), 10, 0, 37, false},
		{"middle row", a(86), 50, 38, 75, false},
		{"last row", a(86), 80, 76, 86, false},
		{"wide last", a(36) + "漢" + a(10), 5, 0, 36, false},
		{"wide wraps", a(37) + "漢" + a(10), 5, 0, 36, false},
		{"short line", "one\ntwo words\nthree", 6, 4, 13, false},
		{"full last row", a(38), 5, 0, 38, true},
		{"full row before a line", a(38) + "\nbb", 5, 0, 38, true},
		{"the empty row after a full one", a(38), 38, 38, 38, false},
		{"after a full one and a line", a(38) + "\nbb", 38, 38, 38, false},
	} {
		m, _ := inputShell(Options{}, 40, 30)
		m.replaceText([]rune(c.text))
		for key, want := range map[string]int{"home": c.home, "end": c.end} {
			m.setPos(c.pos)
			row := cursorRow(m)
			press41(m, key)
			if m.pos() != want {
				t.Errorf("%s: %s at %d: %d, want %d", c.name, key, c.pos, m.pos(), want)
				continue
			}
			later := key == "end" && c.rowOfEndIsLater
			if got := cursorRow(m); got != row && !later || later && got != row+1 {
				t.Errorf("%s: %s: drawn on row %d, was %d", c.name, key, got, row)
			}
			press41(m, key)
			if m.pos() != want {
				t.Errorf("%s: %s twice: %d, want %d", c.name, key, m.pos(), want)
			}
		}
	}
}

// C6 (B3, B4).
func TestWordKeys(t *testing.T) {
	for _, k := range []string{"alt+left", "ctrl+left", "alt+b"} {
		checkKey(t, k, []keyCase{
			{"one two|", "one |two"},
			{"one |two", "|one two"},
			{"hel|lo", "|hello"},
			{"one, -- two|", "one, -- |two"},
			{"one, -- |two", "|one, -- two"},
			{"a_b|", "a_|b"},
			{"one\ntwo|", "one\n|two"},
			{"one\n|two", "|one\ntwo"},
			{"x cafe\u0301|", "x |cafe\u0301"},
			{"x e\u0301te\u0301|", "x |e\u0301te\u0301"},
			{"ab 漢字仮名|", "ab |漢字仮名"},
			{"ab 👨‍👩‍👧 cd|", "ab 👨‍👩‍👧 |cd"},
			{"ab 👨‍👩‍👧 |cd", "|ab 👨‍👩‍👧 cd"},
			{"ab\tcd|", "ab\t|cd"},
			{"ab\t|cd", "|ab\tcd"},
			{"v2 |", "|v2 "},
			{"  |", "|  "},
			{"|x", "|x"},
			{"|", "|"},
		})
	}
	for _, k := range []string{"alt+right", "ctrl+right", "alt+f"} {
		checkKey(t, k, []keyCase{
			{"|one two", "one| two"},
			{"one| two", "one two|"},
			{"o|ne", "one|"},
			{"one|, -- two", "one, -- two|"},
			{"|a_b", "a|_b"},
			{"one|\ntwo", "one\ntwo|"},
			{"|cafe\u0301 x", "cafe\u0301| x"},
			{"|漢字仮名 ab", "漢字仮名| ab"},
			{"ab| 👨‍👩‍👧 cd", "ab 👨‍👩‍👧 cd|"},
			{"|ab\tcd", "ab|\tcd"},
			{"ab| .. ", "ab .. |"},
			{"x|", "x|"},
			{"|", "|"},
		})
	}
	// With a capital B or F it is Esc, then the key.
	for _, k := range []string{"alt+B", "alt+F"} {
		m, _ := replyShell(Options{}, 100, 30)
		keys(m, typed("one two")...)
		press41(m, k)
		if badges(m) != "WRITE>MESSAGES" || shownDraft(m) != "one two|" {
			t.Errorf("%s: %s, %q", k, badges(m), shownDraft(m))
		}
	}
}

// C7 (B4, B5).
func TestDeleteWordKeys(t *testing.T) {
	checkKey(t, "ctrl+w", []keyCase{
		{"see chat.example/a-b|", "see |"},
		{"see   |", "|"},
		{"a b\t|", "a |"},
		{"one two\n|three", "one |three"},
		{"one tw|o", "one |o"},
		{"|x", "|x"},
		{"|", "|"},
	})
	for _, k := range []string{"alt+backspace", "ctrl+alt+h"} {
		checkKey(t, k, []keyCase{
			{"see chat.example/a-b|", "see chat.example/a-|"},
			{"see   |", "|"},
			{"a b\t|", "a |"},
			{"one two\n|three", "one |three"},
			{"one tw|o", "one |o"},
			{"|x", "|x"},
			{"|", "|"},
		})
	}
}

// C8 (B6).
func TestDeleteAfterKey(t *testing.T) {
	checkKey(t, "delete", []keyCase{
		{"he|llo", "he|lo"},
		{"a|👨‍👩‍👧b", "a|b"},
		{"ab|\ncd", "ab|cd"},
		{"ab|", "ab|"},
		{"|", "|"},
		{"🇫|x🇷", "🇫|🇷"},
	})
	// Between the halves of a flag it joined, the cursor stays inside, and
	// Delete takes the rest.
	m, _ := inputShell(Options{}, 100, 30)
	loadDraft(m, "🇫|x🇷")
	press41(m, "delete", "delete")
	if got := shownDraft(m); got != "🇫|" {
		t.Errorf("Delete twice: %q", got)
	}
}

// editKeys are the keys of the slice.
var editKeys = []string{"ctrl+a", "ctrl+e", "home", "end", "alt+left", "ctrl+left", "alt+b", "alt+right", "ctrl+right", "alt+f",
	"ctrl+w", "alt+backspace", "ctrl+alt+h", "delete"}

// refCluster is a cluster of a text: its first rune's offset and it.
type refCluster struct {
	at    int
	first rune
}

func refClusters(d []rune) []refCluster {
	var out []refCluster
	at := 0
	sanitize.Clusters(string(d), func(c string, _ int) bool {
		out = append(out, refCluster{at, []rune(c)[0]})
		at += utf8.RuneCountInString(c)
		return true
	})
	return append(out, refCluster{at: at})
}

// C9 (B4, B5, B6): a move changes no text and ends where a cluster starts
// or at the end; a deletion takes exactly what lies between the cursor and
// where it goes; the old draft's array is unchanged.
func FuzzEditKeys(f *testing.F) {
	f.Add("see chat.example/a-b\n  two_three\tx", 7, []byte{0, 1, 2, 3, 4, 7, 10, 11, 13})
	f.Add("🇫x🇷 e\u0301 👨‍👩‍👧 漢字", 2, []byte{13, 13, 4, 10, 8, 11, 1})
	f.Add(strings.Repeat("long words ", 30)+"\n\n", 100, []byte{2, 3, 2, 10, 3, 3, 0, 13})
	f.Add("/join #x :sm", 12, []byte{4, 10, 7, 11, 13})
	f.Fuzz(func(t *testing.T, text string, pos int, run []byte) {
		if len(text) > 2000 || len(run) > 20 {
			t.Skip()
		}
		m, _ := inputShell(Options{}, 40, 30)
		m.replaceText([]rune(cleanTyped(text)))
		cl := refClusters(m.draft)
		m.setPos(cl[int(uint(pos)%uint(len(cl)))].at)
		for _, b := range run {
			key := editKeys[int(b)%len(editKeys)]
			old, p := m.draft, m.pos()
			was := slices.Clone(old)
			cl := refClusters(old)
			m.Update(ek(key))
			if !slices.Equal(old, was) {
				t.Fatalf("%s changed the old array of %q", key, string(was))
			}
			q := m.pos()
			now := refClusters(m.draft)
			isStart := slices.ContainsFunc(now, func(c refCluster) bool { return c.at == q })
			// back is the start of the clusters before p that in takes.
			i := 0
			for i < len(cl)-1 && cl[i].at < p {
				i++
			}
			back := func(in func(rune) bool) {
				for i > 0 && in(cl[i-1].first) {
					i--
				}
			}
			from, to := p, p
			switch key {
			case "ctrl+w":
				back(unicode.IsSpace)
				back(func(r rune) bool { return !unicode.IsSpace(r) })
				from = cl[i].at
				if i == len(cl)-1 || cl[i].at > p {
					from = p
				}
			case "alt+backspace", "ctrl+alt+h":
				back(func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
				back(func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
				from = min(cl[i].at, p)
			case "delete":
				for _, c := range cl {
					if c.at > p {
						to = c.at
						break
					}
				}
			default:
				if !slices.Equal(m.draft, was) || q != p && !isStart {
					t.Fatalf("%s at %d of %q: %q, cursor %d", key, p, string(was), string(m.draft), q)
				}
				continue
			}
			want := append(slices.Clone(was[:from]), was[to:]...)
			if !slices.Equal(m.draft, want) || q != from {
				t.Fatalf("%s at %d of %q: %q at %d, want %q at %d", key, p, string(was), string(m.draft), q, string(want), from)
			}
		}
	})
}

// state41 is what a key that does nothing leaves as it was.
func state41(m *Shell) string {
	reply := ""
	if m.reply != nil {
		reply = "reply " + m.cur.id
	}
	return badges(m) + " " + shownDraft(m) + " " + reply + " " + m.cur.id
}

// C10 (B7).
func TestEditKeysNeverLeaveInput(t *testing.T) {
	for _, draft := range []string{"|", "|one", "one|"} {
		for _, k := range editKeys {
			m, _ := replyShell(Options{}, 100, 30)
			keys(m, "esc", "r")
			loadDraft(m, draft)
			before := state41(m)
			press41(m, k)
			atStart := slices.Contains([]string{"ctrl+a", "home", "alt+left", "ctrl+left", "alt+b", "ctrl+w", "alt+backspace", "ctrl+alt+h"}, k)
			noop := draft == "|" || draft == "|one" && atStart || draft == "one|" && !atStart
			if noop && state41(m) != before {
				t.Errorf("%s on %q: %s, was %s", k, draft, state41(m), before)
			}
			if badges(m) != "WRITE" || m.reply == nil {
				t.Errorf("%s on %q left the input or the reply: %s", k, draft, state41(m))
			}
		}
	}
	for _, k := range []string{"alt+k", "alt+d", "alt+delete"} {
		m, _ := replyShell(Options{}, 100, 30)
		press41(m, k)
		if m.top() != modeSelection {
			t.Errorf("%s: %s, want Esc then the key", k, badges(m))
		}
	}
	// An edit and a title are opened over a draft, its cursor in the middle,
	// where each of the keys would show.
	const kept = "one| two"
	setups := map[string]func() *Shell{
		"reply": func() *Shell {
			m, _ := replyShell(Options{}, 100, 30)
			keys(m, "esc", "r")
			keys(m, typed("one two")...)
			return m
		},
		"edit": func() *Shell {
			m, _, _ := editShell(Options{}, 100, 30)
			loadDraft(m, kept)
			keys(m, "esc")
			editOnAda(m)
			return m
		},
		"title": func() *Shell {
			m, _, _ := titleShell(Options{}, 100, 30)
			loadDraft(m, kept)
			keys(m, "esc")
			onBob(m)
			return m
		},
		"list": func() *Shell {
			m, _ := compShell()
			keys(m, typed("see #gen")...)
			return m
		},
		"list on the command line": func() *Shell {
			m, _, _ := slashShell("")
			keys(m, typed("join #gen")...)
			return m
		},
	}
	for name, setup := range setups {
		for _, k := range []string{"alt+delete", "alt+home", "ctrl+alt+w", "alt+end", "ctrl+alt+a"} {
			m := setup()
			m.setPos(len(m.draft) - 2)
			upd(m)
			shown, open, text := m.compShown(), m.editing() || m.titling(), shownDraft(m)
			if !open && m.reply == nil && !shown {
				t.Fatalf("%s: nothing for Esc to close: %s", name, state41(m))
			}
			press41(m, k)
			switch {
			case shown:
				if m.compShown() || shownDraft(m) != text {
					t.Errorf("%s, %s: list %v, %q", name, k, m.compShown(), shownDraft(m))
				}
			case open:
				if m.editing() || m.titling() || shownDraft(m) != kept || badges(m) != "WRITE" {
					t.Errorf("%s, %s: open %v, %s, want %q back", name, k, m.asideOpen(), state41(m), kept)
				}
			default:
				if m.reply != nil || shownDraft(m) != text || badges(m) != "WRITE" {
					t.Errorf("%s, %s: %s", name, k, state41(m))
				}
			}
		}
	}
}

// C11 (B8): a deletion that takes something is typing, and ends the wait
// for a new server's first room; a move and a deletion that finds nothing
// are neither.
func TestEditKeysCountAsTyping(t *testing.T) {
	for _, k := range editKeys {
		m, _ := outShell(Options{}, 100, 30)
		keys(m, typed("one two")...)
		press41(m, "alt+left")
		handed := hookTyping(m)
		m.following = true
		press41(m, k)
		deletes := slices.Contains([]string{"ctrl+w", "alt+backspace", "ctrl+alt+h", "delete"}, k)
		if got := handed(); (len(got) > 0) != deletes || m.following == deletes {
			t.Errorf("%s: handed %q, following %v, draft %q", k, got, m.following, shownDraft(m))
		}
	}
	for _, k := range []string{"ctrl+w", "alt+backspace", "delete"} {
		m, _ := outShell(Options{}, 100, 30)
		keys(m, typed("one")...)
		if k == "delete" {
			press41(m, "ctrl+e")
		} else {
			press41(m, "ctrl+a")
		}
		handed := hookTyping(m)
		m.following = true
		press41(m, k)
		if got := handed(); len(got) != 0 || !m.following {
			t.Errorf("%s with nothing to delete: handed %q, following %v", k, got, m.following)
		}
	}
}

// C12 (B9).
func TestEditKeysOverList(t *testing.T) {
	moves := editKeys[:10]
	// list is a shell with text typed, which ends in a word of a list.
	list := func(text string) *Shell {
		m, _ := atShell(Options{}, 100, 30, generalIndex(roomPeople...))
		keys(m, typed(text)...)
		return m
	}
	// Each word: before it, with its sign, and the word.
	words := map[string][2]string{"/": {"/", "jo"}, "#": {"see #", "gen"}, "@": {"see @", "bo"}, ":": {"see :", "smi"}}
	for name, w := range words {
		text, n := w[0]+w[1], len(w[1])
		for _, k := range moves {
			for _, inside := range []bool{false, true} {
				m := list(text)
				if inside {
					keys(m, "left", "tab") // before the last letter, the list open again
				}
				if !m.compShown() {
					t.Fatalf("%s: no list at %q", name, shownDraft(m))
				}
				from := shownDraft(m)
				press41(m, k)
				want := text + "|"
				switch k {
				case "ctrl+a", "home":
					want = "|" + text
				case "alt+left", "ctrl+left", "alt+b":
					want = w[0] + "|" + w[1]
				}
				if m.compShown() || badges(m) != "WRITE" || shownDraft(m) != want {
					t.Errorf("%s on %q: list %v (%s), %q, want %q", k, from, m.compShown(), badges(m), shownDraft(m), want)
				}
			}
		}
		// Alt+Backspace and Delete leave the list with the rows that typing
		// what is left gives; a `:` alone has none.
		for k, left := range map[string]string{"alt+backspace": w[0], "delete": w[0] + w[1][:n-1]} {
			m, fresh := list(text), list(left)
			if k == "delete" {
				keys(m, "left", "tab")
			}
			press41(m, k)
			got, _ := compNames(m)
			want, _ := compNames(fresh)
			if m.compShown() != fresh.compShown() || !slices.Equal(got, want) || shownDraft(m) != left+"|" {
				t.Errorf("%s in %q: list %v, %q, %q; want %v, %q, %q", k, text, m.compShown(), got, shownDraft(m), fresh.compShown(), want, left+"|")
			}
			if left != "see :" && (len(got) == 0 || !m.compShown()) {
				t.Errorf("%s in %q: no list left", k, text)
			}
		}
	}
	// Ctrl+W takes the word and the list, and the next # opens one.
	m := list("see #gen")
	press41(m, "ctrl+w")
	if m.compShown() || string(m.draft) != "see " {
		t.Errorf("ctrl+w: list %v, %q", m.compShown(), string(m.draft))
	}
	keys(m, "#")
	if !m.compShown() {
		t.Error("no list at the next #")
	}
	// A list that waits goes on waiting after a Delete.
	m, _ = compShell()
	keys(m, typed("/join")...)
	press41(m, "alt+left", "delete")
	if m.compShown() || shownDraft(m) != "/|oin" {
		t.Errorf("delete on a waiting list: %v, %q", m.compShown(), shownDraft(m))
	}
	// A / word a move reaches waits: a second move opens nothing, typing or
	// Tab does, and Enter sends the line.
	for _, line := range []string{"/jo", "/join foo"} {
		for _, k := range moves {
			m, _ := compShell()
			keys(m, typed(line)...)
			for _, k2 := range []string{k, "ctrl+a", "ctrl+e", "alt+f", "alt+b", "end", "home", "alt+f"} {
				press41(m, k2)
				if m.compShown() {
					t.Fatalf("%q, %s then %s: a list opened at %q", line, k, k2, shownDraft(m))
				}
			}
		}
	}
	m, _ = compShell()
	keys(m, typed("/jo")...)
	press41(m, "ctrl+a", "ctrl+e")
	// Delete after the cursor leaves it waiting.
	press41(m, "delete")
	if m.compShown() {
		t.Error("delete at the end opened the list")
	}
	keys(m, "tab")
	if !m.compShown() {
		t.Error("Tab did not open the list")
	}
	press41(m, "ctrl+a", "ctrl+e")
	keys(m, "i")
	if !m.compShown() {
		t.Error("typing did not open the list")
	}
	m, s := compShell()
	keys(m, typed("/join foo")...)
	press41(m, "ctrl+a", "ctrl+e")
	keys(m, "enter")
	if len(m.draft) != 0 {
		t.Errorf("enter: draft %q, posts %v", string(m.draft), s.posts)
	}
}

// B9: a moving key's wait on a `/` word is that draft's alone: it does not
// hold the list of another room's `/` draft closed, and back in its own room
// the list opens, as on a `/` draft that no key moved in.
func TestSlashWaitEndsAtRoomSwitch(t *testing.T) {
	for _, moves := range [][]string{nil, {"ctrl+a", "ctrl+e"}} {
		m, _ := compShell()
		keys(m, typed("/jo")...)
		press41(m, moves...)
		if m.compShown() != (moves == nil) {
			t.Fatalf("after %v: list %v", moves, m.compShown())
		}
		here := m.cur
		for _, r := range m.order {
			if r.ref != here {
				m.drafts[r.ref] = draftState{text: textOf([]rune("/ke"))}
				m.goTo(r.ref)
				break
			}
		}
		upd(m)
		if m.cur == here || string(m.draft) != "/ke" || !m.compShown() {
			t.Fatalf("in the other room: %v, %q, list %v", m.cur, string(m.draft), m.compShown())
		}
		m.goTo(here)
		upd(m)
		if string(m.draft) != "/jo" || !m.compShown() {
			t.Errorf("back after %v: %q, list %v", moves, string(m.draft), m.compShown())
		}
	}
}

// C13 (B10).
func TestEditKeysOnCommandLine(t *testing.T) {
	m, _, _ := slashShell("keep this")
	keys(m, typed("join foo")...)
	press41(m, "alt+left")
	if got := shownDraft(m); got != "/join |foo" {
		t.Fatalf("alt+left: %q", got)
	}
	press41(m, "delete")
	if got := shownDraft(m); got != "/join |oo" {
		t.Errorf("delete: %q", got)
	}
	for _, k := range editKeys[:10] {
		press41(m, k)
		if m.compShown() && m.compSet().kind == kindCommand {
			t.Errorf("%s opened the line's list at %q", k, shownDraft(m))
		}
	}
	// A deletion that empties the line ends it, back where it began; held
	// down, the key leaves the draft and the mode as they are.
	for _, from := range []string{"MESSAGES", "ROOMS"} {
		for k, first := range map[string][]string{
			"ctrl+w": {"ctrl+w"}, "alt+backspace": {"alt+backspace", "alt+backspace"},
			"delete": {"ctrl+a", "delete", "delete", "delete", "delete", "delete"},
		} {
			m, _ := outShell(Options{}, 100, 30)
			keys(m, typed("keep this")...)
			keys(m, "left", "left")
			keys(m, "esc")
			if from == "ROOMS" {
				keys(m, "left")
			}
			began := badges(m)
			if !strings.HasSuffix(began, from) {
				t.Fatalf("not in %s: %s", from, began)
			}
			keys(m, typed("/join")...)
			press41(m, first[:len(first)-1]...)
			if m.slash == nil || badges(m) != "WRITE" {
				t.Fatalf("%s, %s: the line ended early at %q, %s", from, k, shownDraft(m), badges(m))
			}
			press41(m, first[len(first)-1])
			if m.slash != nil || string(m.draft) != "keep this" || badges(m) != began {
				t.Fatalf("%s, %s: line %v, %q, %s", from, k, m.slash != nil, shownDraft(m), badges(m))
			}
			was := shownDraft(m)
			press41(m, k, k, k)
			if shownDraft(m) != was || badges(m) != began {
				t.Errorf("%s, %s held: %q, %s", from, k, shownDraft(m), badges(m))
			}
		}
	}
}

// C14 (B5, B6).
func TestEditKeysInEditAndTitle(t *testing.T) {
	edit, _, _ := editShell(Options{}, 100, 30)
	editOnAda(edit)
	title, _, _ := titleShell(Options{}, 100, 30)
	onBob(title)
	for name, m := range map[string]*Shell{"edit": edit, "title": title} {
		if !m.asideOpen() {
			t.Fatalf("%s: not open: %s", name, badges(m))
		}
		m.replaceText([]rune("one two"))
		press41(m, "alt+left", "delete")
		if got := shownDraft(m); got != "one |wo" {
			t.Errorf("%s: %q", name, got)
		}
		press41(m, "ctrl+e", "ctrl+w", "alt+backspace", "ctrl+a", "delete")
		if len(m.draft) != 0 || !m.asideOpen() {
			t.Errorf("%s emptied: %q, open %v", name, string(m.draft), m.asideOpen())
		}
	}
}

// C15 (B7).
func TestEditKeysElsewhere(t *testing.T) {
	for _, k := range editKeys {
		// The paste question stays open.
		m, _ := outShell(Options{}, 100, 30)
		keys(m, typed("one two")...)
		settled(m)
		m.Update(tea.PasteMsg{Content: pasteOf(21)})
		if !m.asking() {
			t.Fatal("no paste question")
		}
		press41(m, k)
		if !m.asking() || string(m.draft) != "one two" {
			t.Errorf("%s on the paste question: %v %q", k, m.asking(), string(m.draft))
		}
		// A question that any key answers: no, but not while it settles.
		for _, settle := range []bool{false, true} {
			m, _ = outShell(Options{}, 100, 30)
			keys(m, typed("one two")...)
			said := ""
			m.ask(&confirmState{question: "really? y/N", anyNo: true, settle: settle, opened: m.clock(),
				yes: func() tea.Cmd { said = "yes"; return nil }, no: func() tea.Cmd { said = "no"; return nil }})
			press41(m, k)
			if settle && (said != "" || !m.asking()) || !settle && said != "no" || string(m.draft) != "one two" {
				t.Errorf("%s, settling %v: %q, asking %v, %q", k, settle, said, m.asking(), string(m.draft))
			}
		}
		for name, open := range map[string][]string{
			"switcher": {"ctrl+o"}, "help": {"f1"}, "messages": {"esc"}, "rooms": {"esc", "left"},
		} {
			m, _ := outShell(Options{}, 100, 30)
			keys(m, typed("one two")...)
			if name == "help" {
				m.openHelp()
			} else {
				keys(m, open...)
			}
			press41(m, k)
			if string(m.draft) != "one two" || m.pos() != 7 {
				t.Errorf("%s in %s: %q", k, name, shownDraft(m))
			}
		}
		w := shellWith(Options{}, 100, 30, nil)
		keys(w, typed("chat.example")...)
		press41(w, k)
		if len(w.draft) != 0 || string(w.addr) != "chat.example" {
			t.Errorf("%s on the welcome screen: %q, %q", k, string(w.draft), string(w.addr))
		}
	}
}

// C16 (B3, B5): one key walks a long draft's clusters once.
func TestEditKeysWalkOnce(t *testing.T) {
	for name, text := range map[string]string{
		"one word":       strings.Repeat("a", 256*1024),
		"single letters": strings.Repeat("a ", 128*1024),
		"short":          "a b",
	} {
		m, _ := inputShell(Options{}, 100, 30)
		for _, c := range []struct {
			a     action
			key   string
			walks int
		}{
			{actWordLeft, "alt+left", 1}, {actWordRight, "alt+right", 1}, {actDeleteWord, "ctrl+w", 1},
			{actDeleteWord, "alt+backspace", 1}, {actDeleteAfter, "delete", 1},
			{actLineStart, "ctrl+a", 0}, {actLineEnd, "ctrl+e", 0},
		} {
			m.replaceText([]rune(text))
			m.setPos(len(m.draft) / 2)
			m.do(c.a, c.key, ek(c.key))
			if m.walks != c.walks {
				t.Errorf("%s, %s: %d walks, want %d", name, c.key, m.walks, c.walks)
			}
		}
	}
}
