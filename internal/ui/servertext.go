package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// How the UI words a server's text and a server's wait (repo health review
// 2026-12-10, #6): one cut for a server's message in a failed post, a
// failed page load, and a status or mute error (a server's error with no
// request, client.Notice, is sanitized but not cut: states.go), and one
// shape for a retry_after wait: `45s`, `1m 20s`, `at 14:52`.

// serverTextMax is how many characters of a server's message are shown.
const serverTextMax = 200

// serverText is a server's message as the UI shows it: through
// sanitize.Line first (§3.5.2, §5.4), then cut to serverTextMax
// characters, the ellipsis among them (`…`, or ASCII's `...`). A failed
// post, a failed page load, and a status or mute error show their server
// text through it.
func (m *Shell) serverText(s string) string {
	return m.cutText(sanitize.Line(s).String())
}

// cutText cuts sanitized text to serverTextMax characters, ending in the
// ellipsis when it was cut.
func (m *Shell) cutText(t string) string {
	if r := []rune(t); len(r) > serverTextMax {
		ell := m.glyphs().ell
		return string(r[:serverTextMax-utf8.RuneCountInString(ell)]) + ell
	}
	return t
}

// waitWords is how long a retry_after wait has left: `45s` under a minute,
// then `1m 20s`, and past ten minutes the clock time, `at 14:52`.
func (m *Shell) waitWords(at, now time.Time) string {
	sec := int((at.Sub(now) + time.Second - 1) / time.Second)
	switch {
	case sec < 60:
		return fmt.Sprintf("%ds", sec)
	case sec <= 600:
		return fmt.Sprintf("%dm %02ds", sec/60, sec%60)
	}
	return "at " + at.In(m.zone()).Format("15:04")
}

// afterWords is how long something took, in waitWords' words: `5s`,
// `2m 00s` (slice M2.4e1, B12). Past ten minutes, where waitWords says a
// clock time, it goes on in minutes, `25m 10s`, and from an hour on in
// hours, `1h 05m`.
func (m *Shell) afterWords(d time.Duration) string {
	now := time.Time{}
	if d <= 10*time.Minute {
		return m.waitWords(now.Add(d), now)
	}
	sec := int((d + time.Second - 1) / time.Second)
	if sec < 3600 {
		return fmt.Sprintf("%dm %02ds", sec/60, sec%60)
	}
	return fmt.Sprintf("%dh %02dm", sec/3600, sec/60%60)
}

// untilWords is `in 12s`, `in 1m 05s`, or past ten minutes `at 15:04`
// (waitWords).
func (m *Shell) untilWords(at, now time.Time) string {
	w := m.waitWords(at, now)
	if strings.HasPrefix(w, "at ") {
		return w
	}
	return "in " + w
}

// errText is a server error as a notice says it: its message as server
// text, else its name or code, and a retry_after's wait from now, as the
// paging rows say it: `try again in 5s`, `in 2m 00s`, `at 14:52`.
func (m *Shell) errText(e *proto.Error, wait time.Duration) string {
	// The trailing dots go before the cut, so that ASCII's `...` stays.
	msg := m.cutText(strings.TrimRight(sanitize.Line(e.Message).String(), "."))
	if msg == "" {
		msg = e.Name()
	}
	if msg == "" {
		msg = "error " + strconv.FormatInt(e.Code, 10)
	}
	if wait > 0 {
		now := m.clock()
		msg += "; try again " + m.untilWords(now.Add(wait), now)
	}
	return msg
}
