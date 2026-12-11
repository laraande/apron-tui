package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/client"
)

// FuzzPagingRows feeds the gap and older rows a failed page load whose
// Reason and Message are server bytes (§3.5.2, §5.4; slice M2.4a2 B3),
// with and without a server's wait, and checks what the pane draws:
// every row exactly as wide as the screen, and no control bytes (check).
func FuzzPagingRows(f *testing.F) {
	for _, s := range []struct {
		reason, message string
		w, h            uint8
	}{
		{"the server refused a history request", "db down", 100, 40},
		{"Evil\x1b]0;pwned\x07\u202ereason\x1b[2J", "a\x1b[31mb\r\nsecond\x9b31m", 72, 12},
		{strings.Repeat("中", 700), strings.Repeat("a", 3000), 30, 8},
		{"\u0301\u0301\U0001F468\u200d\U0001F469", "\u200b\ufe0f", 44, 9},
		{"", "", 12, 3},
	} {
		f.Add(s.reason, s.message, s.w, s.h)
	}
	f.Fuzz(func(t *testing.T, reason, message string, w, h uint8) {
		width, height := int(w)%160+1, int(h)%40+1
		for _, wait := range []time.Duration{0, 12 * time.Second, time.Hour} {
			for _, ld := range []*client.PageLoad{gapLoad(true, wait), olderLoad(true, wait)} {
				ld.Reason, ld.Message = reason, message
				m, _ := pagingShell(width, height, gapView(true, ld))
				check(t, m, width, height)
				keys(m, "esc", "g")
				check(t, m, width, height)
			}
		}
	})
}
