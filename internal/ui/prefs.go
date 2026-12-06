package ui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// The Preferences overlay (docs/DESIGN.md §8.14; slice M2.2h1, the M2.2h1
// mockup's agreed options): a mode on the stack, opened by F2 anywhere or
// , in selection mode and the sidebar, that shows each config.toml
// setting with the value in effect, where it comes from, what it does
// and the values it takes, and how to change it: edit the file, then
// restart (decision 4A). It changes nothing. On opening, config.toml is
// read again, off the update loop, and a notice says when it changed
// since the start, or that a restart would fail (decision 5A). Below, read
// only, what each server has set in another client: dnd, the pause, and
// the muted rooms (decision 3A). Esc or q closes it; it scrolls as help.

const (
	prefsBoxMax = 76 // the box is at most this wide, borders included
	prefsName   = 15 // the name column, with its gap
	prefsIndent = 4  // what a setting does, under it
)

// Prefs is what the Preferences overlay knows of the configuration beyond
// the Options in effect: config.toml as it was read at the start.
type Prefs struct {
	// Path is config.toml's path as shown, with ~ for the home directory.
	Path string
	// Found: the file was there at the start; ReadAt is when it was read.
	Found  bool
	ReadAt time.Time
	// The settings as config.toml set them: nil, or 0, when it did not.
	Notify, NotifyAbout  []string
	ASCII                *bool
	AwayAfter, IdleAfter time.Duration
	// Recheck reads config.toml again (config.Recheck); nil: never
	// changed. It is called off the update loop.
	Recheck func() PrefsChange
}

// PrefsChange is what a recheck of config.toml found.
type PrefsChange struct {
	Changed bool
	At      time.Time // when; zero when it is gone or not known
	Err     string    // why a restart would fail; "" when it would not
}

// prefsCheckMsg is a recheck's answer, for the opening n.
type prefsCheckMsg struct {
	n  int
	ch PrefsChange
}

// openPrefs pushes the Preferences, scrolled to the top, and rechecks
// config.toml. The last recheck's answer shows until the new one comes:
// a file that changed stays changed, so nothing jumps (the code review).
func (m *Shell) openPrefs() tea.Cmd {
	m.push(modePrefs)
	m.prefsScroll = 0
	m.prefsOpen++
	p := m.opts.Prefs
	if p == nil || p.Recheck == nil {
		return nil
	}
	n, check := m.prefsOpen, p.Recheck
	return func() tea.Msg { return prefsCheckMsg{n, check()} }
}

// prefsCheck takes a recheck's answer, unless the overlay was opened
// again since.
func (m *Shell) prefsCheck(msg prefsCheckMsg) {
	if msg.n == m.prefsOpen {
		m.prefsChange = msg.ch
	}
}

// prefsKey handles a key while the Preferences are open, as helpKey does.
func (m *Shell) prefsKey(msg tea.KeyPressMsg, k string) tea.Cmd {
	body := max(m.prefsGeom(m.width, m.height).rows-3, 1)
	switch a := lookupAnywhere(k); a {
	case 0, actHelp, actPrefs, actNextRoom, actPrevRoom, actRoomByNumber:
		// Rooms do not change behind it; it does not open again.
	case actScrollUp, actScrollDown, actPageUp, actPageDown:
		// Shift+Up/Down and PgUp/PgDn scroll the overlay, never the pane
		// under it (found by the code review).
		step := map[action]int{actScrollUp: -1, actScrollDown: 1, actPageUp: -body, actPageDown: body}[a]
		m.prefsScroll = max(min(m.prefsScroll+step, m.prefsMaxScroll()), 0)
		return nil
	case actSwitcher:
		m.pop()
		m.openSwitcher()
		return nil
	default:
		if rowOf(a).works {
			cmd, _ := m.do(a, k, msg)
			return cmd
		}
	}
	switch k {
	case "esc", "q":
		m.pop()
	case "down", "j":
		m.prefsScroll = min(m.prefsScroll+1, m.prefsMaxScroll())
	case "up", "k":
		m.prefsScroll = max(min(m.prefsScroll, m.prefsMaxScroll())-1, 0)
	}
	return nil
}

func (m *Shell) prefsGeom(w, h int) helpGeom {
	return overlayGeom(w, h, prefsBoxMax, func(inner int) int { return len(m.prefsRows(inner)) + 3 })
}

func (m *Shell) prefsMaxScroll() int {
	g := m.prefsGeom(m.width, m.height)
	return max(len(m.prefsRows(g.inner))-(g.rows-3), 0)
}

// overlayPrefs draws the Preferences over the shell's lines.
func (m *Shell) overlayPrefs(out []line, w, h int) {
	g := m.prefsGeom(w, h)
	rows := m.prefsRows(g.inner)
	body := g.rows - 3
	maxTop := max(len(rows)-body, 0)
	blk := overlayBody("Preferences", rows, min(m.prefsScroll, maxTop), body, g.inner, m.opts.ASCII)
	sep := glyph(m.glyphs().sep, stFaint)
	var foot line
	end := glyph("Esc or q close", stFaint)
	if scroll := glyph("j/k scroll", stFaint); maxTop > 0 && scroll.text.Width()+sep.text.Width()+end.text.Width() <= g.inner {
		foot = line{scroll, sep}
	}
	blk = append(blk, append(foot, end).fit(g.inner))
	m.drawOverlay(out, w, g, blk)
}

// prefsRows are the Preferences' rows at width w: the file, the settings
// by section, then each server's.
func (m *Shell) prefsRows(w int) []line {
	p := m.opts.Prefs
	if p == nil {
		p = &Prefs{}
	}
	var out []line
	text := func(s string, st style) {
		for _, l := range wrapWords(s, w) {
			out = append(out, line{glyph(l, st)}.fit(w))
		}
	}
	notice := func(s string, st style) {
		for i, l := range wrapWords(s, w-2) {
			lead := "  "
			if i == 0 {
				lead = "! "
			}
			out = append(out, line{glyph(lead, st), glyph(l, st)}.fit(w))
		}
	}
	path := p.Path
	if path == "" {
		path = "config.toml"
	}
	ch := m.prefsChange
	switch {
	case !p.Found && !ch.Changed && ch.Err == "":
		text("No config.toml: every setting is its default.", stPlain)
		text("To change: create "+path+", then restart apron-tui.", stFaint)
	default:
		if p.Found {
			text("Read at "+m.when(p.ReadAt)+" from "+path, stFaint)
		} else {
			text("No config.toml at the start: every setting is its default.", stFaint)
		}
		at := "Changed since"
		if !ch.At.IsZero() {
			at = "Changed at " + m.when(ch.At)
		}
		switch {
		case ch.Err != "" && !ch.Changed:
			// The file is as read, but something else would stop a
			// restart: its mode, or servers.toml (the code review).
			notice("A restart would fail: "+ch.Err, stError)
		case ch.Err != "":
			notice(at+", and a restart would fail: "+ch.Err, stError)
		case ch.Changed:
			notice(at+". Restart apron-tui to apply it.", stWarn)
		default:
			text("To change: edit it, then restart apron-tui.", stFaint)
		}
	}
	gap := func() { out = append(out, line{}.fit(w)) }
	head := func(s line) { gap(); out = append(out, s.fit(w)) }
	// setting draws one setting (decision 4A): name, value and source on a
	// row, the source at the right, or before what it does where it does
	// not fit; what it does below, dim.
	setting := func(name string, value line, source, does string) {
		lead := glyph("  "+fmt.Sprintf("%-*s", prefsName, name), stPlain)
		valW := max(w-lead.text.Width(), 1)
		// A value wider than its column wraps at its spaces, under itself.
		// One of several parts, such as a room and when its mute ends,
		// goes on a row of its own first.
		vals := []line{value}
		if value.width() > valW {
			vals = nil
			for _, part := range value {
				for _, l := range wrapWords(strings.TrimSpace(part.text.String()), valW) {
					vals = append(vals, line{part.with(sanitize.Line(l))})
				}
			}
		}
		first := line{lead}.cat(vals[0])
		srcSt := stFaint
		if source == "config.toml" {
			srcSt = stBold
		}
		switch room := w - first.width() - len(source); {
		case source != "" && room >= 2 && len(vals) == 1:
			first = first.cat(line{glyph(strings.Repeat(" ", room), stPlain), glyph(source, srcSt)})
		case source != "" && does != "":
			does = source + m.glyphs().sep + does
		case source != "":
			does = source
		}
		out = append(out, first.fit(w))
		for _, v := range vals[1:] {
			out = append(out, line{glyph(strings.Repeat(" ", lead.text.Width()), stPlain)}.cat(v).fit(w))
		}
		if does == "" {
			return
		}
		for _, l := range wrapWords(does, w-prefsIndent) {
			out = append(out, line{glyph(strings.Repeat(" ", prefsIndent), stPlain), glyph(l, stFaint)}.fit(w))
		}
	}
	plain := func(s string) line { return line{glyph(s, stPlain)} }
	src := func(set bool, def string) string {
		if set {
			return "config.toml"
		}
		return def
	}

	head(line{glyph("Notifications", stBold)})
	notifyVal := `["status"]`
	if p.Notify != nil {
		notifyVal = tomlList(p.Notify)
	}
	setting("notify", plain(notifyVal), src(p.Notify != nil, "default"),
		`How you are told: "status", a mark on the terminal's tab; "bell". [] for none.`)
	about := "mentions, replies, private"
	if p.NotifyAbout != nil {
		about = strings.Join(p.NotifyAbout, ", ")
	}
	setting("notify_about", plain(about), src(p.NotifyAbout != nil, "default"),
		`What for: "mentions", "replies" (to you), "private" (rooms), "joined" (every room you joined).`)
	record, does := m.recordState()
	setting("status record", record, "", does)

	head(line{glyph("Away and idle", stBold)})
	setting("away_after", plain(duration(m.awayAfter())), src(p.AwayAfter > 0, "default"),
		`After focus has been away this long, the status bar says away. A time such as "30s", at most "24h".`)
	setting("idle_after", plain(duration(m.idleAfter())), src(p.IdleAfter > 0, "default"),
		`Without a key for this long, the room on screen is no longer marked read. A time such as "5m", at most "24h".`)

	head(line{glyph("Display", stBold)})
	setting("ascii", plain(fmt.Sprint(m.opts.ASCII)), src(p.ASCII != nil, "locale"),
		"true: ASCII glyphs; false: line glyphs. Unset: from the locale.")
	colour, colourSrc := "on", "default"
	if m.opts.NoColor {
		colour, colourSrc = "off", "NO_COLOR"
	}
	setting("colour", plain(colour), colourSrc, "Off when NO_COLOR is set in the environment.")

	for i := range m.servers {
		s := &m.servers[i]
		// The server's name is drawn through sanitize, as in the sidebar.
		head(line{sp(s.nameIn(max(w/2, 1)), stBold), glyph(m.glyphs().sep+"set in another client", stFaint)})
		switch {
		case s.youID == "" || s.signedOut:
			text("Not known until signed in.", stFaint)
			continue
		case !s.scopesKnown:
			// N102: what the server sends after a sign-in has no end
			// marker; the session sends it once Live (the spec review).
			text("Not known until the connection is live.", stFaint)
			continue
		case !s.live:
			text("As of the last connection.", stFaint)
		}
		now := m.clock()
		dnd, dndDoes := plain("off"), ""
		if s.quiet.DND {
			dnd, dndDoes = line{glyph("on", stWarn)}, "Nothing rings, and nothing shows on the tab."
		}
		setting("dnd", dnd, "", dndDoes)
		if s.quiet.Paused && (s.quiet.Until.IsZero() || now.Before(s.quiet.Until)) {
			v, does := line{glyph("paused", stWarn)}, "Nothing rings, and nothing shows on the tab."
			if until, ok := m.endOf(s.quiet.Until, now); ok {
				v = append(v, glyph(" until "+until, stPlain))
				does = "Until then, nothing rings, and nothing shows on the tab."
			}
			setting("notifications", v, "", does)
		} else {
			setting("notifications", plain("on"), "", "")
		}
		muted := m.mutedRooms(i, now)
		if len(muted) == 0 {
			setting("muted rooms", plain("none"), "", "")
			continue
		}
		for j, r := range muted {
			name := "muted rooms"
			if j > 0 {
				name = ""
			}
			does := ""
			if j == len(muted)-1 {
				does = "Only mentions ring there."
			}
			setting(name, r, "", does)
		}
	}
	return out
}

// recordState is the status record's row: on, asking, or off and why.
func (m *Shell) recordState() (line, string) {
	switch {
	case !m.opts.Status:
		return line{glyph("off", stWarn)}, `notify leaves out "status".`
	case m.record.answer == statusYes:
		return line{glyph("on", stPlain)}, "The terminal answered: its tab shows what is unread."
	case m.record.answer == statusAsking:
		return line{glyph("asking the terminal", stFaint)}, ""
	}
	return line{glyph("off", stWarn)}, "The terminal did not answer; the sidebar still shows what is unread."
}

// mutedRooms are server i's muted rooms at now, in sidebar order, each
// with when its mute ends.
func (m *Shell) mutedRooms(i int, now time.Time) []line {
	s := &m.servers[i]
	var out []line
	for _, o := range m.order {
		if o.ref.srv != i {
			continue
		}
		sc, ok := s.scopes[o.ref.id]
		r := m.roomOf(o.ref)
		if !ok || r == nil || !sc.MutedAt(now) {
			continue
		}
		name := r.label(m.glyphs(), false)
		if o.thread {
			// N104: a thread is muted with its room (§4.5.3), and only the
			// room is listed; a thread muted on its own shows with its
			// room (found by the spec review).
			// Unless its own mute lasts longer (the session's scope holds
			// the later end; found by the re-check).
			if p, ok := s.scopes[r.parent]; ok && p.MutedAt(now) &&
				(p.MutedUntil.IsZero() || !sc.MutedUntil.IsZero() && !sc.MutedUntil.After(p.MutedUntil)) {
				continue
			}
			name = r.label(m.glyphs(), true)
			if m.roomOf(roomRef{i, r.parent}) != nil {
				name = m.fullName(o)
			}
		}
		l := line{sp(name, stPlain)}
		if until, ok := m.endOf(sc.MutedUntil, now); ok {
			l = append(l, glyph(" until "+until, stFaint))
		}
		out = append(out, l)
	}
	return out
}

// when is t as the Preferences show it: the time, the day when it is not
// today, and the year when it is not this year.
func (m *Shell) when(t time.Time) string {
	t, now := t.In(m.zone()), m.clock().In(m.zone())
	switch {
	case t.Format(time.DateOnly) == now.Format(time.DateOnly):
		return t.Format("15:04")
	case t.Year() == now.Year():
		return t.Format("Jan 2 15:04")
	}
	return t.Format("Jan 2 2006 15:04")
}

// endOf is when a mute that ends at t ends, as shown; false for one
// without an end: t zero, or past the client's cap on a timed mute (a
// year is as good as forever, client.statusNotice; the spec review).
func (m *Shell) endOf(t, now time.Time) (string, bool) {
	if t.IsZero() || t.After(now.AddDate(1, 0, 0)) {
		return "", false
	}
	return m.when(t), true
}

// duration is d as config.toml takes it: "10s", "5m", "1h30m".
func duration(d time.Duration) string {
	s := d.String() // "10s", "5m0s", "1h0m0s"
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

// tomlList is v as a TOML array of strings.
func tomlList(v []string) string {
	q := make([]string, len(v))
	for i, s := range v {
		q[i] = fmt.Sprintf("%q", s)
	}
	return "[" + strings.Join(q, ", ") + "]"
}
