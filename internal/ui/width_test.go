package ui

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// Until the terminal reports Unicode mode 2027, the clusters the renderer
// would measure by code point differently from the layout are drawn as
// stand-ins; once it reports the mode (set or reset: Bubble Tea turns it
// on either way), they are drawn as they are.
func TestStandInsUntilGraphemeMode(t *testing.T) {
	draft := "Fam \U0001F468\u200d\U0001F469\u200d\U0001F467 \U0001F1FA\U0001F1F8 ❤️!"
	plain, stood := draft, "Fam \U0001F468 US ❤ !"
	for _, tt := range []struct {
		name   string
		report tea.Msg
		want   string
	}{
		{"no report", nil, stood},
		{"not recognized", tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeNotRecognized}, stood},
		{"other mode", tea.ModeReportMsg{Mode: ansi.ModeSynchronizedOutput, Value: ansi.ModeSet}, stood},
		{"reset", tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeReset}, plain},
		{"set", tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeSet}, plain},
		{"permanently set", tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModePermanentlySet}, plain},
	} {
		// The draft: Line text, which keeps ZWJ and VS16 (a title is Ident
		// text, without them).
		m := shellWith(Options{}, 80, 12, oneServer())
		m.draft = []rune(draft)
		if tt.report != nil {
			feed(m, tt.report)
		}
		view := ansi.Strip(m.View().Content)
		if !strings.Contains(view, tt.want) {
			t.Errorf("%s: %q not in\n%s", tt.name, tt.want, view)
		}
		for i, r := range strings.Split(view, "\n") {
			if w := ansi.StringWidth(r); w != 80 {
				t.Errorf("%s: row %d is %d cells", tt.name, i, w)
			}
		}
	}
}

// With RUNEWIDTH_EASTASIAN set, x/ansi counts East Asian Ambiguous
// characters (…, ─, │) as 2 cells; the client's table must too, or every
// row with a rule is wider to the renderer than to the layout (code
// review). The variable is read at start-up, so the check runs in a child.
func TestEastAsianWidthFollowsRenderer(t *testing.T) {
	if os.Getenv("APRON_TEST_EASTASIAN_CHILD") == "1" {
		for _, s := range []string{"…", "─", "│", "·", "›", "a中"} {
			if got, want := sanitize.StringWidth(s), ansi.StringWidth(s); got != want {
				t.Errorf("%q: table %d, renderer %d", s, got, want)
			}
		}
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestEastAsianWidthFollowsRenderer$", "-test.v")
	cmd.Env = append(os.Environ(), "APRON_TEST_EASTASIAN_CHILD=1", "RUNEWIDTH_EASTASIAN=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("with RUNEWIDTH_EASTASIAN=1: %v\n%s", err, out)
	}
}
