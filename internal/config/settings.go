package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Setting is one key of config.toml, as the Preferences overlay and the
// starter file show it (slice M2.2h6: one table, so the two say the same
// thing).
type Setting struct {
	// Key is the TOML key.
	Key string
	// Section is the heading it is shown under.
	Section string
	// Value is the value of its commented-out line in the starter file,
	// in TOML: the default, or for ascii, which has none (the locale
	// decides), the value to set (the M2.2h6 mockup's decision 3A).
	Value string
	// Does is what it does and the values it takes, in one sentence or
	// two.
	Does string
}

// Settings are the keys of config.toml, in the order the overlay and the
// starter file show them.
var Settings = []Setting{
	{"notify", "Notifications", `["status"]`,
		`How you are told: "status", a mark on the terminal's tab (where the terminal keeps one, such as Rex); "bell"; "desktop", a banner that names who wrote and where, while you are away. [] for none.`},
	{"notify_about", "Notifications", `["mentions", "replies", "private"]`,
		`What for, one or more of: "mentions", "replies" (to you), "private" (rooms), "joined" (every room you joined).`},
	// Slice M3.11a, B7.
	{"title_unread", "Notifications", "false",
		"true: the terminal's title counts what is unread for you, such as apron-tui (3). false: it is always apron-tui."},
	{"away_after", "Away and idle", `"10s"`,
		`After focus has been away this long, the status bar says away. A time such as "30s", at most "24h".`},
	{"idle_after", "Away and idle", `"5m"`,
		`Without a key or the mouse for this long, the room on screen is no longer marked read, and others may see you idle. A time such as "5m", at most "24h".`},
	{"return_key", "Typing", `"cr"`,
		`What Return does: "cr" sends, and Ctrl+J makes a new line. "lf" is for a terminal that sends Ctrl+J's byte for Return (some phone keyboards): it sends too. /set return lf changes it until apron-tui quits.`},
	{"input_history_mib", "Typing", "5",
		`How much the input history (Ctrl+R) keeps of what you sent, in MiB across all rooms, in memory only: a whole number from 0 to 64. 0 keeps none.`},
	// Slice M3.5a3, B9.
	{"up_edits_last", "Typing", "false",
		"true: Up in an empty input edits your newest message in the room, or your newest unsent one; where e would refuse, or while the status bar says retry or discard, it selects as before. false: Up selects as before (the newest row, or the first unread message in a room opened at its unread line), and e edits a message of yours."},
	{"ascii", "Display", "true",
		"true: ASCII glyphs; false: line glyphs. Unset: from the locale (ASCII when it is not UTF-8)."},
	// Slice M2.4g, B9.
	{"mouse", "Display", "true",
		"true: taps and the wheel go to apron-tui. false: the terminal's own text selection works. /mouse changes it until apron-tui quits."},
	// Slice M3.10l, B9.
	{"terminal_links", "Display", "true",
		"true: a web address in a message or in the o view is a link the terminal opens (Cmd-click or tap). false: it is text only."},
	// Slice M4.3a, B2.
	{"auto_pictures", "Display", `"off"`,
		`"off": a picture is fetched only when you ask. "download": pictures on screen in rooms you joined are fetched by themselves, so p shows them at once. "show": they are also drawn there by themselves, and p closes them. Whoever runs a picture's address then sees your IP address and about when you read, and anyone who can post there can make this computer fetch and decode a file. At most 5 MiB each, and none starts once 200 MiB have come, until you quit.`},
}

// SettingsURL is where each setting is explained: docs/CONFIGURATION.md's
// Settings section (the M2.2h6 mockup's decision 7A). A test checks that the
// section names every key.
const SettingsURL = "https://github.com/laraande/apron-tui/blob/main/docs/CONFIGURATION.md#settings"

// templateWidth is the width the starter file's comments are wrapped at
// (the M2.2h6 mockup's decision 6A), so that lines stay whole in a
// 72-column terminal.
const templateWidth = 64

// Template is the starter config.toml (slice M2.2h6): a header, then every
// setting commented out, under its section, after what it does; so that
// the file sets nothing (every source stays "default", and the locale
// still chooses ascii) and shows what can be set. version is the build's
// (main.version), named in a comment only: the file has no format version
// (docs/DESIGN.md §7.7; the mockup's decision 8A).
func Template(version string) []byte {
	var b strings.Builder
	comment := func(s string) {
		for _, l := range wrapWords(s, templateWidth-2) {
			b.WriteString("# " + l + "\n")
		}
	}
	comment("apron-tui settings.")
	b.WriteString("#\n")
	comment(`Every setting below is commented out, so it has its default. To change one, remove the "# " before it and edit the value. In apron-tui, F2 shows each setting in effect; e there edits this file and applies it when the editor exits, and r applies an edit made somewhere else.`)
	b.WriteString("#\n")
	comment("Each setting, explained: " + SettingsURL)
	b.WriteString("#\n")
	// The version comes from the build (-ldflags): one line of it, no
	// controls, so it cannot end the comment (the code review).
	version, _, _ = strings.Cut(version, "\n")
	version = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, version)
	comment("apron-tui " + version + " created this file and never changes it. A later build may know more settings; F2 in it lists them all.")
	section := ""
	for _, s := range Settings {
		if s.Section != section {
			section = s.Section
			b.WriteString("\n# --- " + section + " ---\n")
		}
		b.WriteString("\n")
		comment(s.Does)
		b.WriteString("# " + s.Key + " = " + s.Value + "\n")
	}
	return []byte(b.String())
}

// wrapWords breaks s at spaces into lines of at most w bytes; a word
// longer than w (a URL) has a line of its own.
func wrapWords(s string, w int) []string {
	var out []string
	line := ""
	for _, word := range strings.Fields(s) {
		switch {
		case line == "":
			line = word
		case len(line)+1+len(word) <= w:
			line += " " + word
		default:
			out = append(out, line)
			line = word
		}
	}
	return append(out, line)
}

// Create writes the starter config.toml in dir (slice M2.2h6), creating
// dir (0700) when it is missing. The file is made with O_EXCL and mode
// 0600: anything at the path, a file or a symlink (even one whose target
// is missing), is left alone, and the error wraps fs.ErrExist. The program
// may create config.toml, and never rewrites it (docs/DESIGN.md §7.1).
// A directory that another user owns or may write is refused, as every
// command refuses it (V-S-7, docs/DESIGN.md §9.6; the spec review), with
// ErrUnsafe.
func Create(dir, version string) error {
	if err := MakeDir(dir); err != nil {
		return err
	}
	if err := checkOwned(dir, true); err != nil {
		return err
	}
	path := filepath.Join(dir, ConfigFile)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(Template(version))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		// A file cut short would set nothing, but would stop the next
		// Create: it goes.
		return errors.Join(fmt.Errorf("%s: %w", path, err), os.Remove(path))
	}
	return nil
}
