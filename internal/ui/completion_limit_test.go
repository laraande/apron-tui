package ui

import (
	"strings"
	"testing"
)

// tooFull is what the status bar says when a choice does not fit (F1).
const tooFull = "! the input is full; not inserted"

// limitShell is a w × 30 shell whose draft is word, the cursor after it,
// and a tail that leaves room for free more runes; Tab has opened the
// popup.
func limitShell(t *testing.T, o Options, w int, word string, free int) (*Shell, *outbox) {
	t.Helper()
	m, s := atShell(o, w, 30, generalIndex(roomPeople...))
	tail := " " + strings.Repeat("x", maxDraft-len([]rune(word))-free-1)
	m.draft = []rune(word + tail)
	m.setPos(len([]rune(word)))
	feed(m)
	cpress(m, "tab")
	if !m.compShown() {
		t.Fatalf("%q: the popup is not open", word)
	}
	return m, s
}

// F1, F2: a choice that would pass the draft's limit inserts nothing, and
// says so with the popup still open on the row, for each kind of word; one
// that just fits goes in and closes the popup as ever.
func TestCompletionPastLimitSaysSo(t *testing.T) {
	for _, tc := range []struct {
		word, puts string
	}{
		{"/key", "/keys "},
		{"#op", "#ops "},
		{"@al", "@alice "},
		{":m", "Ⓜ️ "},
	} {
		grows := len([]rune(tc.puts)) - len([]rune(tc.word))
		m, s := limitShell(t, Options{}, 100, tc.word, grows-1)
		before, sel := string(m.draft), m.comp.sel
		cmd := cpress(m, "enter")
		if string(m.draft) != before || m.pos() != len([]rune(tc.word)) || len(s.posts)+len(s.cmds) != 0 {
			t.Errorf("%q: the draft, the cursor or what was sent changed", tc.word)
		}
		if !m.compShown() || m.comp.sel != sel {
			t.Errorf("%q: popup shown %v on row %d, want it open on row %d", tc.word, m.compShown(), m.comp.sel, sel)
		}
		if m.notice == nil || m.notice.text.String() != tooFull || cmd == nil {
			t.Errorf("%q: notice %+v, want %q", tc.word, m.notice, tooFull)
		}
		// Esc closes it, the draft kept.
		cpress(m, "esc")
		if m.compShown() || string(m.draft) != before {
			t.Errorf("%q: Esc: shown %v, or the draft changed", tc.word, m.compShown())
		}

		// One rune more room, and it fits.
		m, _ = limitShell(t, Options{}, 100, tc.word, grows)
		cpress(m, "enter")
		if len(m.draft) != maxDraft || !strings.HasPrefix(string(m.draft), tc.puts) || m.compShown() || m.notice != nil {
			t.Errorf("%q: with just enough room: %d runes from %q, shown %v, notice %+v",
				tc.word, len(m.draft), string(m.draft[:10]), m.compShown(), m.notice)
		}
	}
}

// F2: a refused choice keeps the row the user moved to, and a shorter one
// can still be chosen.
func TestCompletionPastLimitKeepsRow(t *testing.T) {
	// `/re` lists /reconnect first; /read is one of the shorter ones.
	m, _ := limitShell(t, Options{}, 100, "/re", len("/read ")-len("/re"))
	rows := m.compSet().rows
	row := func(name string) int {
		t.Helper()
		for i, r := range rows {
			if r.name == name {
				return i
			}
		}
		t.Fatalf("%s is not listed", name)
		return -1
	}
	long, short := row("/read all"), row("/read")
	if long == 0 {
		t.Fatal("/read all is the first row: the test needs a later one")
	}
	move := func(to int) {
		for range len(rows) {
			if m.compSel(len(rows)) == to {
				return
			}
			cpress(m, "down")
		}
		t.Fatalf("row %d not reached", to)
	}
	move(long)
	cpress(m, "enter")
	if !m.compShown() || m.compSel(len(rows)) != long || m.notice == nil || m.notice.text.String() != tooFull {
		t.Errorf("shown %v on row %d, notice %+v; want it open on row %d", m.compShown(), m.compSel(len(rows)), m.notice, long)
	}
	move(short)
	cpress(m, "enter")
	if m.compShown() || len(m.draft) != maxDraft || !strings.HasPrefix(string(m.draft), "/read ") {
		t.Errorf("a shorter row after a refusal: shown %v, %d runes from %q", m.compShown(), len(m.draft), string(m.draft[:10]))
	}
}

// F1: the notice shows whole at 44 columns, in ASCII mode too.
func TestCompletionPastLimitNarrow(t *testing.T) {
	for _, o := range []Options{{}, {ASCII: true}} {
		m, _ := limitShell(t, o, 44, ":m", 0)
		cpress(m, "enter")
		if b := statusBar(m); !strings.Contains(b, tooFull) {
			t.Errorf("ascii %v: status bar %q", o.ASCII, b)
		}
	}
}
