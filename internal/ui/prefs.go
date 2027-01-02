package ui

import (
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/notify"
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
	prefsName   = 15 // the name column, with its gap; a longer name has one space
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
	TitleUnread          *bool  // nil when not set (slice M3.11a)
	ASCII, Mouse         *bool  // Mouse: slice M2.4g
	UpEditsLast          *bool  // nil when not set (slice M3.5a3)
	TerminalLinks        *bool  // nil when not set (slice M3.10l)
	AutoPictures         string // "" when not set (slice M4.3a)
	AwayAfter, IdleAfter time.Duration
	ReturnKey            string // "" when not set (slice M2.3a)
	InputHistoryMiB      *int   // nil when not set (slice M2.3e)
	// Unknown is the keys of config.toml this build does not know
	// (config.Config.Unknown): ignored, and named (slice M2.2h2).
	Unknown []string
	// Recheck reads config.toml again (config.Recheck); nil: never
	// changed. It is called off the update loop.
	Recheck func() PrefsChange
	// Reload reads config.toml again for r and after the editor (slice
	// M2.2h2); nil: a restart is the only way to apply it. It is called
	// off the update loop.
	Reload func() PrefsReload
	// Edit is the command that runs the editor on config.toml, for e
	// (slice M2.2h2); nil: no editor. created: it made the starter file
	// first, there being none (slice M2.2h6). Editor is its name, for the
	// footer and the hints ("nano").
	Edit   func() (cmd *exec.Cmd, created bool, err error)
	Editor string
	// Draft is the command that runs that editor on the file of the
	// input's text, for Ctrl+X Ctrl+E and Ctrl+G (drafteditor.go, slice
	// M4.1d2); nil: no editor.
	Draft func(path string) *exec.Cmd
	// IgnoreInterrupt, called, makes SIGINT do nothing in apron-tui until
	// the undo it returns is called; nil: no hook. e, and the input's
	// editor keys, call it before the terminal goes to the editor and undo
	// it before the editor's exit is reported: a Ctrl+C there belongs to
	// the editor.
	IgnoreInterrupt func() (undo func())
	// Link is the target, as shown, of a config.toml that is a symlink to
	// a missing file (a dotfiles checkout): e then creates nothing, and
	// opens the link (slice M2.2h6, the code review).
	Link string
}

// PrefsReload is what a reload of config.toml found: the Options it
// makes (Opts.Prefs the file as read now), or why it does not load.
type PrefsReload struct {
	Opts Options
	// Same: the file is as it was when the settings in effect were read.
	Same bool
	// Err is why the file does not load; "" when it loads. The settings
	// in effect stay as they are.
	Err string
}

// PrefsChange is what a recheck of config.toml found.
type PrefsChange struct {
	Changed bool
	At      time.Time // when; zero when it is gone or not known
	Err     string    // why a restart would fail; "" when it would not
	// Settings: Err is config.toml's own, so r would not apply it
	// either; false when only servers.toml would stop a restart.
	Settings bool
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
	m.prefsNotices, m.prefsApplied = nil, nil
	p := m.opts.Prefs
	if p == nil || p.Recheck == nil {
		return nil
	}
	n, check := m.prefsOpen, p.Recheck
	return func() tea.Msg { return prefsCheckMsg{n, check()} }
}

// prefsLine is /prefs (M4.1a1, B14): a local command, never sent (N116). It
// opens the Preferences, saved to the input history and the draft cleared;
// Esc goes back to the input. With a word after it, it says it takes none,
// and the draft is kept.
func (m *Shell) prefsLine(text string, f []string) tea.Cmd {
	if len(f) != 1 {
		return m.say("/prefs takes nothing after it", stWarn)
	}
	m.remember(text)
	m.clearText()
	m.inTop = 0
	return m.openPrefs()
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
	body, _ := overlayList(m.prefsGeom(m.width, m.height).rows)
	body = max(body, 1)
	if a := lookup(k, modePrefs, false); a == actPrefsEdit || a == actPrefsReload || a == actPause {
		cmd, _ := m.do(a, k, msg)
		return cmd
	}
	switch a := lookupAnywhere(k); a {
	case 0, actHelp, actPrefs, actServerPanel, actNextRoom, actPrevRoom, actRoomByNumber, actNextUnread:
		// Rooms do not change behind it; it does not open again, and
		// the server panel does not open over it (slice M2.4e1).
	case actScrollUp, actScrollDown, actPageUp, actPageDown:
		// Shift+Up/Down and PgUp/PgDn scroll the overlay, never the pane
		// under it (found by the code review).
		step := map[action]int{actScrollUp: -1, actScrollDown: 1, actPageUp: -body, actPageDown: body}[a]
		m.prefsScroll = max(min(m.prefsScroll+step, m.prefsMaxScroll()), 0)
		return nil
	case actSwitcher:
		// Through do, so that it ends the /add-server follow (B8).
		m.pop()
		cmd, _ := m.do(a, k, msg)
		return cmd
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
	body, _ := overlayList(g.rows)
	return max(len(m.prefsRows(g.inner))-body, 0)
}

// overlayPrefs draws the Preferences over the shell's lines.
func (m *Shell) overlayPrefs(out []line, w, h int) {
	g := m.prefsGeom(w, h)
	rows := m.prefsRows(g.inner)
	body, blank := overlayList(g.rows)
	maxTop := max(len(rows)-body, 0)
	blk := overlayBody("Preferences", rows, min(m.prefsScroll, maxTop), body, blank, g.inner, m.opts.ASCII)
	blk = append(blk, m.prefsFooter(g.inner, maxTop > 0))
	m.drawOverlay(out, w, g, blk)
}

// prefsFooter is the overlay's last row: e and r where they work, j/k
// when it scrolls, and how to close it; what does not fit in w goes,
// j/k first.
func (m *Shell) prefsFooter(w int, scrolls bool) line {
	p := m.opts.Prefs
	var keys []string
	if p != nil && p.Edit != nil {
		keys = append(keys, "e edit")
	}
	if p != nil && p.Reload != nil {
		keys = append(keys, "r reload")
	}
	if m.anyMutes() {
		keys = append([]string{"p pause"}, keys...)
	}
	scroll := []string(nil)
	if scrolls {
		scroll = []string{"j/k scroll"}
	}
	sep := glyph(m.glyphs().sep, stFaint)
	for _, parts := range [][]string{
		slices.Concat(keys, scroll, []string{"Esc or q close"}),
		slices.Concat(keys, []string{"Esc or q close"}),
		{"Esc or q close"},
	} {
		var l line
		for i, s := range parts {
			if i > 0 {
				l = append(l, sep)
			}
			l = append(l, glyph(s, stFaint))
		}
		if l.width() <= w || len(parts) == 1 {
			return l.fit(w)
		}
	}
	return nil
}

// unknownKeys is the notice for keys of config.toml this build does not
// know: at most five named.
func unknownKeys(u []string) string {
	names := strings.Join(u, ", ")
	if len(u) > 5 {
		names = fmt.Sprintf("%s and %d more", strings.Join(u[:5], ", "), len(u)-5)
	}
	if len(u) == 1 {
		return "Unknown key " + names + ": ignored (a typo, or a newer apron-tui's)."
	}
	return "Unknown keys " + names + ": ignored (typos, or a newer apron-tui's)."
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
		lead0 := "! "
		if st == stApplied {
			lead0 = m.glyphs().applied
		}
		for i, l := range wrapWords(s, w-2) {
			lead := "  "
			if i == 0 {
				lead = lead0
			}
			out = append(out, line{glyph(lead, st), glyph(l, st)}.fit(w))
		}
	}
	path := p.Path
	if path == "" {
		path = "config.toml"
	}
	ch := m.prefsChange
	reload := p.Reload != nil
	quiet := !ch.Changed && ch.Err == "" && len(m.prefsNotices) == 0
	switch {
	case p.Found:
		text("Read at "+m.when(p.ReadAt)+" from "+path, stFaint)
	case quiet:
		text("No config.toml: every setting is its default.", stPlain)
	case !p.ReadAt.IsZero():
		text("No config.toml at "+m.when(p.ReadAt)+": every setting is its default.", stFaint)
	default:
		text("No config.toml at the start: every setting is its default.", stFaint)
	}
	at := "Changed since"
	if !ch.At.IsZero() {
		at = "Changed at " + m.when(ch.At)
	}
	switch {
	case len(m.prefsNotices) > 0:
		// What the last reload or edit said (slice M2.2h2).
		for _, n := range m.prefsNotices {
			notice(n.text, map[noticeKind]style{noticeErr: stError, noticeWarn: stWarn, noticeOK: stApplied}[n.kind])
		}
	case ch.Err != "" && !ch.Changed:
		// The file is as read, but something else would stop a
		// restart: its mode, or servers.toml (the code review).
		notice("A restart would fail: "+ch.Err, stError)
	case ch.Err != "" && reload && ch.Settings:
		notice(at+", and it does not load: "+ch.Err+"."+m.editAgain(), stError)
	case ch.Err != "" && reload:
		// servers.toml: r applies config.toml all the same.
		notice(at+". r applies it; a restart would fail: "+ch.Err, stError)
	case ch.Err != "":
		notice(at+", and a restart would fail: "+ch.Err, stError)
	case ch.Changed && reload:
		notice(at+". r applies it.", stWarn)
	case ch.Changed:
		notice(at+". Restart apron-tui to apply it.", stWarn)
	}
	if u := p.Unknown; len(u) > 0 {
		// A typo, or a setting of a newer build: config.toml has no
		// version (docs/DESIGN.md §7.7), so it is ignored, and named.
		notice(unknownKeys(u), stWarn)
	}
	editor := p.Editor
	if editor == "" {
		editor = "your editor"
	}
	switch {
	case p.Edit != nil && p.Link != "" && !p.Found && !m.prefsMade && !ch.Changed:
		text("To change: e opens it in "+editor+". config.toml is a link to "+p.Link+", which is missing.", stFaint)
	case p.Edit != nil && (p.Found || m.prefsMade):
		text("To change: e edits it in "+editor+"; or edit it elsewhere, then r.", stFaint)
	case p.Edit != nil:
		// What e will do (slice M2.2h6).
		text("To change: e creates it, every setting commented out, and opens it in "+editor+".", stFaint)
	case reload && p.Found:
		text("To change: edit it, then r.", stFaint)
	case reload:
		text("To change: create "+path+", then r.", stFaint)
	case p.Found && quiet:
		text("To change: edit it, then restart apron-tui.", stFaint)
	case quiet:
		text("To change: create "+path+", then restart apron-tui.", stFaint)
	}
	gap := func() { out = append(out, line{}.fit(w)) }
	head := func(s line) { gap(); out = append(out, s.fit(w)) }
	// setting draws one setting (decision 4A): name, value and source on a
	// row, the source at the right, or before what it does where it does
	// not fit; what it does below, dim.
	setting := func(name string, value line, source, does string) {
		col := fmt.Sprintf("%-*s", prefsName, name)
		if len(name) >= prefsName {
			col = name + " " // input_history_mib (slice M2.3e)
		}
		lead := line{glyph("  "+col, stPlain)}
		if slices.Contains(m.prefsApplied, name) {
			// Changed by the last apply (decision 3A), whose marks an r on
			// the same file keeps.
			lead = line{glyph(m.glyphs().applied, stApplied), glyph(col, stApplied)}
		}
		valW := max(w-lead.width(), 1)
		// A value wider than its column wraps under itself (wrapWords: at
		// its spaces, a word wider than the column broken).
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
		first := lead.cat(vals[0])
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
			out = append(out, line{glyph(strings.Repeat(" ", lead.width()), stPlain)}.cat(v).fit(w))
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

	// The settings of config.toml, from the table the starter file is
	// built from (slice M2.2h6), with the rows that are not keys after the
	// key they go with.
	notifyVal := `["status"]`
	if p.Notify != nil {
		notifyVal = tomlList(p.Notify)
	}
	about := "mentions, replies, private"
	if p.NotifyAbout != nil {
		about = strings.Join(p.NotifyAbout, ", ")
	}
	section := ""
	for _, s := range config.Settings {
		if s.Section != section {
			section = s.Section
			head(line{glyph(section, stBold)})
		}
		switch s.Key {
		case "notify":
			setting(s.Key, plain(notifyVal), src(p.Notify != nil, "default"), s.Does)
		case "notify_about":
			setting(s.Key, plain(about), src(p.NotifyAbout != nil, "default"), s.Does)
			record, does := m.recordState()
			setting("status record", record, "", does)
			banner, does := m.bannerRow()
			setting("banner", banner, "", does)
		case "title_unread":
			setting(s.Key, plain(fmt.Sprint(m.opts.TitleUnread)), src(p.TitleUnread != nil, "default"), s.Does)
		case "away_after":
			setting(s.Key, plain(duration(m.awayAfter())), src(p.AwayAfter > 0, "default"), s.Does)
		case "idle_after":
			setting(s.Key, plain(duration(m.idleAfter())), src(p.IdleAfter > 0, "default"), s.Does)
		case "ascii":
			setting(s.Key, plain(fmt.Sprint(m.opts.ASCII)), src(p.ASCII != nil, "locale"), s.Does)
		case "mouse":
			// /mouse changes it until quit (slice M2.4g, B4).
			from := src(p.Mouse != nil, "default")
			if m.mouseOff != m.opts.MouseOff {
				from = "/mouse, until quit"
			}
			setting(s.Key, plain(fmt.Sprint(!m.mouseOff)), from, s.Does)
		case "return_key":
			// /set return changes it until quit (slice M2.3a).
			from := src(p.ReturnKey != "", "default")
			if m.returnSet != returnFromConfig {
				from = "/set, until quit"
			}
			setting(s.Key, plain(m.returnKeyName()), from, s.Does)
		case "terminal_links":
			setting(s.Key, plain(fmt.Sprint(!m.opts.LinksOff)), src(p.TerminalLinks != nil, "default"), s.Does)
		case "auto_pictures":
			value := "off"
			switch {
			case m.opts.AutoShow:
				value = "show"
			case m.opts.AutoDownload:
				value = "download"
			}
			setting(s.Key, plain(value), src(p.AutoPictures != "", "default"), s.Does)
		case "up_edits_last":
			setting(s.Key, plain(fmt.Sprint(m.opts.UpEditsLast)), src(p.UpEditsLast != nil, "default"), s.Does)
		case "input_history_mib":
			mib := config.DefaultInputHistoryMiB
			if p.InputHistoryMiB != nil {
				mib = *p.InputHistoryMiB
			}
			setting(s.Key, plain(fmt.Sprint(mib)), src(p.InputHistoryMiB != nil, "default"), s.Does)
		default:
			// A key added to the table and not drawn here: shown, so the
			// overlay never leaves one out (TestPrefsListsEverySetting).
			setting(s.Key, plain("?"), "", s.Does)
		}
	}
	colour, colourSrc := "on", "default"
	if m.opts.NoColor {
		colour, colourSrc = "off", "NO_COLOR"
	}
	setting("colour", plain(colour), colourSrc, "Off when NO_COLOR is set in the environment.")

	for i := range m.servers {
		s := &m.servers[i]
		// The server's name is drawn through sanitize, as in the sidebar.
		// "on the server": set here or in another client (slice M2.2h3).
		head(line{sp(s.nameIn(max(w/2, 1)), stBold), glyph(m.glyphs().sep+"on the server", stFaint)})
		switch {
		case s.youID == "" || s.signedOut:
			text("Not known until signed in.", stFaint)
			continue
		case !s.scopesKnown:
			// N102: what the server sends after a sign-in has no end
			// marker; the session sends it once Live (the spec review).
			text("Not known until the connection is live.", stFaint)
			continue
		case s.hasStatusKnown && !s.mutes() && !s.quiet.DND:
			text("No status or mutes on this server (no status capability).", stFaint)
			continue
		case !s.live:
			text("As of the last connection. Not connected: p and m send nothing.", stWarn)
		}
		now := m.clock()
		// Your status, read-only here: s on the server's heading sets it
		// (slice M2.2h5, decision 6A).
		switch {
		case s.askingStatus:
			setting("status", line{glyph("asking"+m.glyphs().ell, stFaint)}, "", "")
		case s.statusKnown:
			st := stPlain
			if s.status != client.StatusOnline && s.status != client.StatusNone {
				st = stWarn
			}
			setting("status", line{sp(sanitize.Line(statusName(s.status)), st)}, "", statusDoes(s.status))
		case s.quiet.DND:
			setting("status", line{glyph(statusName(client.StatusDND), stWarn)}, "", statusDoes(client.StatusDND))
		default:
			setting("status", line{glyph("not known", stFaint)}, "", "The server did not say.")
		}
		if s.asking("") {
			setting("notifications", line{glyph("asking"+m.glyphs().ell, stFaint)}, "", "")
		} else if s.quiet.Paused && (s.quiet.Until.IsZero() || now.Before(s.quiet.Until)) {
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
	if m.anyMutes() {
		gap()
		how := "s on a server's heading in the sidebar sets your status; p pauses every server; m in the sidebar mutes a room."
		if m.width < narrowWidth {
			// No sidebar: the commands do it (slice M3.1b3, B12).
			how = "p pauses every server; /status sets your status; /mute and /unmute mute this room. The sidebar (60 columns or wider) has s and m."
		}
		text(how, stFaint)
	}
	return out
}

// anyMutes reports whether a server takes mutes (its server frame lists
// status): p and m can do something.
func (m *Shell) anyMutes() bool {
	for i := range m.servers {
		if m.servers[i].mutes() {
			return true
		}
	}
	return false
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

// bannerRow is the banner's row (slice M4.5a, B16): the sequence in use,
// asking, or off and why.
func (m *Shell) bannerRow() (line, string) {
	o, p := m.opts.Banner, m.bannerInUse()
	switch {
	case p != notify.NoProtocol:
		does := "Sent while you are away from apron-tui."
		if o.Forced != notify.NoProtocol {
			does = "notify forces it, in any terminal."
		}
		if o.Tmux {
			// M4.5b, B10.
			if o.Forced == notify.NoProtocol {
				does = "Sent while you are away."
			}
			does += " tmux needs allow-passthrough all."
		}
		return line{glyph("on, "+p.String(), stPlain)}, does
	case !o.Desktop:
		return line{glyph("off", stWarn)}, `notify leaves out "desktop".`
	case m.banners.waiting:
		return line{glyph("asking the terminal", stFaint)}, ""
	}
	return line{glyph("off", stWarn)}, `This terminal is not known: "osc777" or "osc9" in notify forces one.`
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
