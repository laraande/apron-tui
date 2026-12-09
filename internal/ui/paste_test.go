package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
)

// pasteOf is n lines, "line 1" to "line n", each ending in a line break.
func pasteOf(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	return b.String()
}

// A paste of several lines only inserts, whatever it ends with (UX-9;
// docs/DESIGN.md §12 M2: three lines send nothing). The tap hands a burst
// on as the same PasteMsg (TestPasteTap, TestPasteTapThroughBubbleTea).
func TestPasteThreeLinesSendsNothing(t *testing.T) {
	m, s := inputShell(Options{}, 100, 30)
	feed(m, tea.PasteMsg{Content: "a\r\nb\rc\n"})
	if string(m.draft) != "a\nb\nc\n" || len(s.posts) != 0 || m.top() != modeInput {
		t.Errorf("draft %q, sent %q, mode %v", string(m.draft), s.texts(), m.top())
	}
}

// 20 lines go straight in; 21 ask first, and the draft waits (§12 M2:
// 21 lines ask).
func TestPasteAsksOver20Lines(t *testing.T) {
	m, _ := inputShell(Options{}, 100, 30)
	feed(m, tea.PasteMsg{Content: pasteOf(20)})
	if m.top() != modeInput || string(m.draft) != pasteOf(20) {
		t.Fatalf("20 lines: mode %v, draft %q", m.top(), string(m.draft))
	}
	m, _ = inputShell(Options{}, 100, 30)
	feed(m, tea.PasteMsg{Content: pasteOf(21)})
	if m.top() != modeConfirm || len(m.draft) != 0 || m.confirm.question != "paste 21 lines as a code block? y/N" {
		t.Fatalf("21 lines: mode %v, draft %q, confirm %+v", m.top(), string(m.draft), m.confirm)
	}
	// Blank lines count; line breaks at the end do not.
	m, _ = inputShell(Options{}, 100, 30)
	feed(m, tea.PasteMsg{Content: strings.Repeat("\n", 5) + pasteOf(15) + "\n\n\n"})
	if m.top() != modeInput {
		t.Errorf("5 blank lines and 15 more: mode %v, want no question", m.top())
	}
	m, _ = inputShell(Options{}, 100, 30)
	feed(m, tea.PasteMsg{Content: strings.Repeat("\n", 5) + pasteOf(16) + "\n\n\n"})
	if m.top() != modeConfirm || m.confirm.question != "paste 21 lines as a code block? y/N" {
		t.Errorf("5 blank lines and 16 more: mode %v, confirm %+v", m.top(), m.confirm)
	}
}

// y puts the paste in the input as a fenced code block, on lines of its
// own, the cursor after the closing fence; nothing is sent until Enter
// (decisions 2A and 3A of the M2.3c mockup).
func TestPasteYesCodeBlock(t *testing.T) {
	m, s := inputShell(Options{}, 100, 30)
	feed(m, tea.PasteMsg{Content: pasteOf(21)})
	keys(m, "y")
	want := "```\n" + strings.TrimSuffix(pasteOf(21), "\n") + "\n```"
	if m.top() != modeInput || string(m.draft) != want || m.pos() != len(m.draft) || len(s.posts) != 0 {
		t.Fatalf("mode %v, draft %q, pos %d, sent %q", m.top(), string(m.draft), m.pos(), s.texts())
	}
	keys(m, "enter")
	if len(s.posts) != 1 || s.posts[0].Text != want {
		t.Errorf("sent %q", s.texts())
	}
}

// n, N, Esc and Enter put the paste in as it is, and send nothing; Y is
// yes.
func TestPasteAnswers(t *testing.T) {
	for _, k := range []string{"n", "N", "esc", "enter", "y", "Y"} {
		m, s := inputShell(Options{}, 100, 30)
		feed(m, tea.PasteMsg{Content: pasteOf(21)})
		keys(m, k)
		yes := strings.EqualFold(k, "y")
		if m.top() != modeInput || strings.HasPrefix(string(m.draft), "```") != yes || len(s.posts) != 0 {
			t.Errorf("%s: mode %v, draft %.20q, sent %q", k, m.top(), string(m.draft), s.texts())
		}
		if !yes && string(m.draft) != pasteOf(21) {
			t.Errorf("%s: draft %q", k, string(m.draft))
		}
	}
}

// Other keys do nothing while it asks, so that typing does not answer it;
// another paste is left out, and the status bar says so (the M2.3c
// mockup's smaller choices).
func TestPasteAskingIgnoresKeys(t *testing.T) {
	m, s := inputShell(Options{}, 100, 30)
	feed(m, tea.PasteMsg{Content: pasteOf(21)})
	keys(m, "x", "ctrl+j", "backspace", "up", "ctrl+u", "ctrl+n", "ctrl+k", "?", "1")
	feed(m, tea.PasteMsg{Content: "more"})
	if m.top() != modeConfirm || len(m.draft) != 0 || len(s.posts) != 0 {
		t.Fatalf("mode %v, draft %q, sent %q", m.top(), string(m.draft), s.texts())
	}
	if m.notice == nil || !strings.Contains(m.notice.text.String(), "left out") {
		t.Errorf("notice %+v", m.notice)
	}
	keys(m, "n")
	if string(m.draft) != pasteOf(21) {
		t.Errorf("draft %q", string(m.draft))
	}
}

// Ctrl+C still quits while it asks (docs/DESIGN.md §8.2).
func TestPasteAskingCtrlCQuits(t *testing.T) {
	m, _ := inputShell(Options{}, 100, 30)
	feed(m, tea.PasteMsg{Content: pasteOf(21)})
	if !isQuit(keys(m, "ctrl+c")) {
		t.Error("Ctrl+C did not quit")
	}
}

// Esc closes a confirm first (docs/DESIGN.md §8.2, the Esc rule, 1), as
// its no; it never discards the text.
func TestEscRuleClosesConfirm(t *testing.T) {
	m, _ := inputShell(Options{}, 100, 30)
	feed(m, tea.PasteMsg{Content: pasteOf(21)})
	m.escape()
	if m.top() != modeInput || string(m.draft) != pasteOf(21) {
		t.Errorf("mode %v, draft %q", m.top(), string(m.draft))
	}
}

// The block goes at the cursor, on lines of its own.
func TestPasteBlockPlacement(t *testing.T) {
	body := strings.TrimSuffix(pasteOf(21), "\n")
	for _, c := range []struct {
		name  string
		draft string
		back  int // the cursor, as runes after it
		want  string
	}{
		{"empty", "", 0, "```\n" + body + "\n```"},
		{"after text", "see:", 0, "see:\n```\n" + body + "\n```"},
		{"at a line's start", "see:\n", 0, "see:\n```\n" + body + "\n```"},
		{"mid-line", "ab", 1, "a\n```\n" + body + "\n```\nb"},
		{"before a line break", "a\nb", 2, "a\n```\n" + body + "\n```\nb"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, _ := inputShell(Options{}, 100, 30)
			m.draft, m.back = []rune(c.draft), c.back
			feed(m, tea.PasteMsg{Content: pasteOf(21)})
			keys(m, "y")
			if string(m.draft) != c.want {
				t.Errorf("draft %q, want %q", string(m.draft), c.want)
			}
			// The cursor is right after the closing fence.
			if at := len([]rune(c.want[:strings.LastIndex(c.want, "```")+3])); m.pos() != at {
				t.Errorf("cursor at %d, want %d", m.pos(), at)
			}
		})
	}
}

// The fence is longer than any run of backticks in the paste, so a paste
// that holds its own fences shows whole (CommonMark; decision 3A).
func TestCodeFence(t *testing.T) {
	for in, want := range map[string]string{
		"":                 "```",
		"no ticks":         "```",
		"`one`":            "```",
		"``two``":          "```",
		"```go\nx\n```":    "````",
		"a ```` b ``":      "`````",
		"````````":         "`````````",
		"~~~ tildes ~~~ `": "```",
	} {
		if got := codeFence(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// A paste that fills the draft keeps its closing fence: the end of the
// text is left out instead, and the status bar says so.
func TestPasteBlockAtTheLimit(t *testing.T) {
	m, _ := inputShell(Options{}, 100, 30)
	m.draft = []rune(strings.Repeat("a", maxDraft-30))
	m.back = 0
	feed(m, tea.PasteMsg{Content: pasteOf(30)})
	keys(m, "y")
	if len(m.draft) != maxDraft || !strings.HasSuffix(string(m.draft), "\n```") {
		t.Errorf("draft of %d runes ends %q", len(m.draft), string(m.draft[len(m.draft)-10:]))
	}
	if m.notice == nil || !strings.Contains(m.notice.text.String(), "left out") {
		t.Errorf("notice %+v", m.notice)
	}
}

// A hostile paste of many lines leaves no control character and no
// bidirectional control in the draft, in a block or not (S-M11, the paste
// path).
func TestPasteHostile(t *testing.T) {
	evil := strings.Repeat("a\x1b[2J\u202eb\u009b31m\x07\tc\r\n", 25)
	for _, k := range []string{"y", "n"} {
		m, _ := inputShell(Options{}, 100, 30)
		feed(m, tea.PasteMsg{Content: evil})
		if m.top() != modeConfirm {
			t.Fatalf("mode %v", m.top())
		}
		_ = screen(m) // drawn while it asks
		keys(m, k)
		for _, r := range m.draft {
			if r != '\n' && (r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == '\u202e') {
				t.Fatalf("%s: draft holds %U", k, r)
			}
		}
	}
}

// TestConfirmGolden: the question in the status bar after the badge of the
// mode below (INSERT), its keys on the right, and the paste dim in the
// input (docs/DESIGN.md §8.2; [UX-4] the confirm golden; option A, agreed
// 2026-12-09, in place of decision 1A of the M2.3c mockup).
func TestConfirmGolden(t *testing.T) {
	for _, tc := range []struct {
		name  string
		o     Options
		w, h  int
		draft []string
	}{
		{"paste100", Options{}, 100, 30, nil},
		{"paste72", Options{}, 72, 24, typed("see the script:")},
		{"phone44", Options{}, 44, 26, nil},
		{"ascii", Options{ASCII: true}, 72, 24, nil},
		{"nocolor", Options{NoColor: true}, 72, 24, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := inputShell(tc.o, tc.w, tc.h)
			keys(m, "enter")
			keys(m, tc.draft...)
			feed(m, tea.PasteMsg{Content: pasteOf(21)})
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// Return answers no, and a \n right after it is the same press: no line
// break after the paste (found by the M2.3c code review). With
// return_key = "lf", Return arrives as \n alone, and answers too.
func TestPasteAnswerReturn(t *testing.T) {
	for _, c := range []struct {
		name string
		o    Options
		enh  bool
		keys []string
	}{
		{"cr lf", Options{}, false, []string{"enter", "ctrl+j"}},
		{"cr lf enhanced", Options{}, true, []string{"enter", "ctrl+j"}},
		{"lf", Options{ReturnLF: true}, false, []string{"ctrl+j"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, s := inputShell(c.o, 100, 30)
			if c.enh {
				feed(m, tea.KeyboardEnhancementsMsg{Flags: 1})
			}
			feed(m, tea.PasteMsg{Content: pasteOf(21)})
			keys(m, c.keys...)
			if m.top() != modeInput || string(m.draft) != pasteOf(21) || len(s.posts) != 0 {
				t.Errorf("mode %v, draft ends %q, sent %q", m.top(), string(m.draft[max(len(m.draft)-12, 0):]), s.texts())
			}
		})
	}
}

// y with a draft too full for the fences puts the paste in plainly, as
// much as fits, and says the rest was left out; the paste is never lost
// whole (found by the M2.3c code review).
func TestPasteBlockNoRoom(t *testing.T) {
	m, _ := inputShell(Options{}, 100, 30)
	m.draft = []rune(strings.Repeat("a", maxDraft-5))
	feed(m, tea.PasteMsg{Content: pasteOf(21)})
	keys(m, "y")
	if len(m.draft) != maxDraft || string(m.draft[maxDraft-5:]) != "line " {
		t.Errorf("draft of %d runes ends %q", len(m.draft), string(m.draft[len(m.draft)-8:]))
	}
	if m.notice == nil || !strings.Contains(m.notice.text.String(), "left out") {
		t.Errorf("notice %+v", m.notice)
	}
}

// A question is in the status bar (option A, agreed 2026-12-09), not in a
// row over the input, and what does not fit goes in order: the keys,
// the long form of the question, then the badge. A notice takes the keys'
// place.
func TestAskStatus(t *testing.T) {
	for _, c := range []struct {
		w    int
		want string
	}{
		{100, " INSERT  paste 21 lines as a code block? y/N" + strings.Repeat(" ", 44) + "y yes · n no"},
		{58, " INSERT  paste 21 lines as a code block? y/N  y yes · n no"},
		{57, " INSERT  paste 21 lines as a code block? y/N             "},
		{44, " INSERT  paste 21 lines as a code block? y/N"},
		{43, " INSERT  paste as a code block? y/N        "},
		{34, " paste as a code block? y/N       "},
		{30, " paste as a code block? y/N   "},
	} {
		m, _ := inputShell(Options{}, c.w, 26)
		feed(m, tea.PasteMsg{Content: pasteOf(21)})
		if got := linePlain(m.status(c.w)); got != c.want {
			t.Errorf("%d columns:\n got %q\nwant %q", c.w, got, c.want)
		}
	}
	// Ctrl+C's question moves nothing: above the input (dim while it
	// asks), the screen is as it was.
	m, _ := outShell(Options{}, 72, 24)
	feed(m, outboxOf(post(1, "a", client.Queued)))
	before := m.View().Content
	keys(m, "ctrl+c")
	after := m.View().Content
	if b, a := strings.Split(before, "\n"), strings.Split(after, "\n"); len(a) != len(b) || strings.Join(a[:len(a)-2], "\n") != strings.Join(b[:len(b)-2], "\n") {
		t.Errorf("Ctrl+C's question changed more than the input and the status bar:\n%s\n---\n%s", before, after)
	}
	m, _ = inputShell(Options{}, 100, 30)
	feed(m, tea.PasteMsg{Content: pasteOf(21)}, tea.PasteMsg{Content: "x"})
	if got := linePlain(m.status(100)); !strings.HasPrefix(got, " INSERT  paste 21 lines") || !strings.HasSuffix(got, "! a paste while asking was left out") {
		t.Errorf("a notice while asking: %q", got)
	}
}

// The quit question narrows in the same order (found in the spec review):
// once its long part is gone, the keys do not come back.
func TestAskStatusQuitOrder(t *testing.T) {
	for _, c := range []struct {
		w    int
		want string
	}{
		{68, " INSERT  quit and drop 2 unsent, 1 may still post? y/N  y yes · n no"},
		{67, " INSERT  quit and drop 2 unsent, 1 may still post? y/N"},
		{54, " INSERT  quit and drop 2 unsent, 1 may still post? y/N"},
		{53, " INSERT  quit and drop 2 unsent? y/N"},
		{36, " INSERT  quit and drop 2 unsent? y/N"},
		{35, " quit and drop 2 unsent? y/N"},
	} {
		m, _ := outShell(Options{}, c.w, 26)
		feed(m, outboxOf(written(post(1, "a", client.Sending), time.Now()), post(2, "b", client.Queued)))
		keys(m, "ctrl+c")
		if got := strings.TrimRight(linePlain(m.status(c.w)), " "); got != c.want {
			t.Errorf("%d columns:\n got %q\nwant %q", c.w, got, c.want)
		}
	}
}

// A notice while asking keeps its place where the short question leaves
// room for it (found in the spec review): at 72 columns the second paste
// is not left out without a word.
func TestAskStatusNoticeShortens(t *testing.T) {
	m, _ := inputShell(Options{}, 72, 24)
	feed(m, tea.PasteMsg{Content: pasteOf(21)}, tea.PasteMsg{Content: "x"})
	if got, want := linePlain(m.status(72)), " INSERT  paste as a code block? y/N  ! a paste while asking was left out"; got != want {
		t.Errorf("72 columns:\n got %q\nwant %q", got, want)
	}
}

// A question over an overlay keeps the overlay drawn (found in the spec
// review): the badge names the mode below, which stays on screen.
func TestAskOverOverlay(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	feed(m, outboxOf(post(1, "a", client.Queued)))
	keys(m, "f1")
	if m.top() != modeHelp {
		t.Fatalf("F1: %s", badges(m))
	}
	before := m.View().Content
	keys(m, "ctrl+c")
	after := m.View().Content
	b, a := strings.Split(before, "\n"), strings.Split(after, "\n")
	if strings.Join(a[:len(a)-1], "\n") != strings.Join(b[:len(b)-1], "\n") {
		t.Errorf("the question over help changed more than the status bar:\n%s\n---\n%s", before, after)
	}
	if got := linePlain(m.status(100)); !strings.HasPrefix(got, " HELP  quit and drop 1 unsent? y/N") {
		t.Errorf("status bar %q", got)
	}
}

// The away hint shows in every mode (the M2.2f mockup's decision 3A),
// a question's too, in the keys' place (found in the code review).
func TestAskStatusAway(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	feed(m, outboxOf(post(1, "a", client.Queued)))
	keys(m, "ctrl+c")
	feed(m, tea.BlurMsg{})
	m.focusOutAt = m.clock().Add(-time.Hour)
	if got := linePlain(m.status(100)); !strings.HasPrefix(got, " INSERT  quit and drop 1 unsent? y/N") || !strings.HasSuffix(got, "away · not marking read · any key") {
		t.Errorf("away while asking: %q", got)
	}
}

// Ctrl+C over a paste question keeps the paste in the input, so the pane
// does not move (found in the code review); n brings the paste question
// back.
func TestAskQuitOverPasteKeepsInput(t *testing.T) {
	m, _ := outShell(Options{}, 72, 30)
	feed(m, outboxOf(post(1, "a", client.Queued)), tea.PasteMsg{Content: pasteOf(30)})
	h := m.bodyHeight()
	keys(m, "ctrl+c")
	if !m.confirm.quit || m.bodyHeight() != h {
		t.Errorf("Ctrl+C over the paste question: quit %v, %d rows above the rule, was %d", m.confirm.quit, m.bodyHeight(), h)
	}
	keys(m, "n")
	if m.confirm == nil || m.confirm.quit || m.bodyHeight() != h {
		t.Errorf("n: confirm %+v, %d rows, was %d", m.confirm, m.bodyHeight(), h)
	}
}
