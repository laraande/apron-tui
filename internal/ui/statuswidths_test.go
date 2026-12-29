package ui

import (
	"errors"
	"fmt"
	"image"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/store"
)

// The status bar at every width from 1 to 120 (M4.1e1, B4, C3,
// docs/briefs/M4.1e1.md): recorded before what gives way became data, and
// unchanged by it.

var spaces = regexp.MustCompile(` {2,}`)

// statusRows are the status bar at each width from 1 to 120 of a screen h
// rows high, each segment with its style's number, the runs of blanks
// shortened; widths that read alike are one line.
func statusRows(m *Shell, h int) string {
	var b strings.Builder
	last, from := "", 1
	put := func(to int) {
		if last != "" {
			fmt.Fprintf(&b, "%d-%d %s\n", from, to, last)
		}
	}
	for w := 1; w <= 120; w++ {
		feed(m, tea.WindowSizeMsg{Width: w, Height: h})
		var row strings.Builder
		for _, s := range m.status(w) {
			if t := s.text.String(); strings.TrimSpace(t) != "" {
				fmt.Fprintf(&row, "%s{%d}", t, s.st)
			} else {
				row.WriteString(t)
			}
		}
		text := spaces.ReplaceAllString(row.String(), "  ")
		if text != last {
			put(w - 1)
			last, from = text, w
		}
	}
	put(120)
	return b.String()
}

// statusAdds are what may stand on the status bar beside a mode.
var statusAdds = map[string]func(m *Shell){
	"plain":  func(*Shell) {},
	"notice": func(m *Shell) { m.say("a notice that needs some room on the bar", stWarn) },
	"short notice": func(m *Shell) {
		m.say("copied, without the address's query", stWarn)
		m.notice.short = heldShortHint(m.glyphs())
	},
	"paused": func(m *Shell) {
		feed(m, serverMsg{0, client.Quiet{On: true, Paused: true, Until: paneNow.Add(time.Hour)}})
	},
	"reason": func(m *Shell) {
		feed(m, serverMsg{0, client.StateChanged{State: client.Backoff, Reason: "the server closed the connection", Brief: "closed", Delay: 30 * time.Second}})
	},
	"reconnected": func(m *Shell) {
		feed(m, serverMsg{0, client.StateChanged{State: client.Backoff, Reason: "connection lost", Brief: "connection lost", Delay: time.Second}},
			serverMsg{0, client.StateChanged{State: client.Live}})
	},
	"typing": func(m *Shell) {
		typingNow(m, typist("ada", "Ada"), typist("bob", "Bob"), typist("carol", "Carol"))
	},
	"note": func(m *Shell) { feed(m, noticeMsg("", "bob", "the server restarts at noon")) },
	"all": func(m *Shell) {
		feed(m, serverMsg{0, client.Quiet{On: true, Paused: true}},
			serverMsg{0, client.StateChanged{State: client.Backoff, Reason: "the server closed the connection", Brief: "closed", Delay: 30 * time.Second}},
			noticeMsg("", "bob", "the server restarts at noon"))
		typingNow(m, typist("ada", "Ada"))
	},
	"draft count": func(m *Shell) { m.draft, m.inTop = []rune("one\ntwo\nthree\nfour\nfive\nsix\nseven\neight"), 0 },
}

func TestStatusBarWidths(t *testing.T) {
	var b strings.Builder
	record := func(name string, m *Shell, h int) {
		fmt.Fprintf(&b, "## %s\n%s", name, statusRows(m, h))
	}
	setups := modeSetups()
	rows := map[string]*Shell{}
	for _, mode := range slices.Sorted(maps.Keys(setups)) {
		for _, add := range slices.Sorted(maps.Keys(statusAdds)) {
			h := 30
			if add == "draft count" {
				h = 6
			}
			m := setups[mode]()
			statusAdds[add](m)
			record(mode+", "+add, m, h)
		}
	}
	// A guest's mark, the left's third item.
	for _, mode := range []string{"input", "selection"} {
		for _, add := range []string{"plain", "notice", "reason", "draft count"} {
			h := 30
			if add == "draft count" {
				h = 6
			}
			m := setups[mode]()
			m.servers[0].guest = true
			statusAdds[add](m)
			record("guest "+mode+", "+add, m, h)
		}
	}
	for _, mode := range []string{"input", "selection"} {
		for _, add := range []string{"plain", "notice", "paused", "note", "typing"} {
			v := gapView(true, nil)
			m := heldShell(100, 30, v, store.LogID(gapRecs()[1].id), 2)
			if mode == "selection" {
				keys(m, "esc")
			}
			statusAdds[add](m)
			record("held "+mode+", "+add, m, 30)
		}
	}
	// M4.1e4 (B14): the hints of an unsent row, and of a gap.
	waits := mineFailed(1)
	clock, _ := outShell(Options{}, 100, 30)
	waits.RetryAt = clock.clock().Add(5 * time.Second)
	for name, e := range map[string]client.OutboxEntry{
		"queued":       post(1, "a line", client.Queued),
		"failed":       mineFailed(1),
		"failed waits": waits,
		"made as":      theirsFailed(1),
	} {
		m, _ := queueShell(e)
		selectKey(t, m, 1)
		rows[name] = m
	}
	gap, _ := pagingShell(100, 30, gapView(true, nil))
	keys(gap, "esc", "k", "k")
	rows["gap"] = gap
	for _, name := range slices.Sorted(maps.Keys(rows)) {
		record("row "+name, rows[name], 30)
	}
	for _, p := range []struct {
		name  string
		size  image.Point
		files []string
		fail  bool
	}{
		{"small", image.Pt(320, 180), []string{"a.png"}, false},
		{"two files", image.Pt(320, 180), []string{"a.png", "b.png"}, false},
		{"large", image.Pt(4000, 3000), []string{"a.png", "b.png"}, false},
		{"tall", image.Pt(300, 4000), []string{"a.png"}, false},
		{"failed", image.Pt(320, 180), []string{"a.png"}, true},
	} {
		for _, step := range []int{0, 1, 2} {
			if step > 0 && p.name != "large" && p.name != "tall" {
				continue
			}
			for _, add := range []string{"plain", "notice", "paused", "reason"} {
				m, _ := viewShell(t, Options{}, 100, 30, p.size, p.files...)
				keys(m, "v")
				if p.fail {
					m.viewer.pic.img, m.viewer.pic.failed = nil, "it is not a picture"
				}
				if p.fail && m.viewer.pic.ask != nil {
					viewFail(t, m, errors.New("it is not a picture"))
				} else if !p.fail && m.viewer.pic.ask != nil {
					viewAnswer(t, m, p.size)
				}
				for range step {
					keys(m, "enter")
				}
				statusAdds[add](m)
				record(fmt.Sprintf("picture %s, step %d, %s", p.name, step, add), m, 30)
			}
		}
	}
	golden.RequireEqual(t, []byte(b.String()))
}
