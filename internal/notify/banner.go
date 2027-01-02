package notify

import (
	"encoding/base64"
	"strings"
	"time"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// The banner (docs/DESIGN.md §8.11; slice M4.5a): the notification of the
// desktop, which a terminal shows when a program asks it to. There are
// three sequences for it, and a terminal takes one of them, if any.

// Protocol is the sequence a terminal shows a banner for.
type Protocol uint8

const (
	// NoProtocol: none, or the terminal is not known.
	NoProtocol Protocol = iota
	OSC9                // one text (iTerm2)
	OSC99               // a title, a body and an id (Kitty)
	OSC777              // a title and a body (Rex, Ghostty, WezTerm, foot)
)

// String is the sequence's name, as the Preferences show it; "" for none.
func (p Protocol) String() string {
	switch p {
	case OSC9:
		return "OSC 9"
	case OSC99:
		return "OSC 99"
	case OSC777:
		return "OSC 777"
	}
	return ""
}

// EnvProtocol is the sequence of the terminal the environment names
// (getenv), the first match of docs/DESIGN.md §8.11's order; NoProtocol
// when it names none that is known. TERM_PROGRAM comes first: the terminal
// nearest to the program sets it (Rex started from Kitty is Rex).
func EnvProtocol(getenv func(string) string) Protocol {
	if p := programProtocol(getenv); p != NoProtocol {
		return p
	}
	switch term := getenv("TERM"); {
	case strings.Contains(term, "kitty"):
		return OSC99
	case strings.Contains(term, "ghostty"), strings.HasPrefix(term, "foot"):
		return OSC777
	}
	switch {
	case getenv("KITTY_WINDOW_ID") != "":
		return OSC99
	case getenv("GHOSTTY_RESOURCES_DIR") != "", getenv("WEZTERM_EXECUTABLE") != "":
		return OSC777
	case getenv("LC_TERMINAL") == "iTerm2":
		return OSC9
	}
	return NoProtocol
}

// programProtocol is the sequence of the terminal TERM_PROGRAM names;
// NoProtocol when it names none that is known by it.
func programProtocol(getenv func(string) string) Protocol {
	switch strings.ToLower(getenv("TERM_PROGRAM")) {
	case "rex", "ghostty", "wezterm":
		return OSC777
	case "iterm.app":
		return OSC9
	}
	return NoProtocol
}

// InTmux reports whether tmux stands between the program and its terminal,
// so that a banner is wrapped (TmuxPassthrough): $TMUX is set, and the
// terminal is not one known by TERM_PROGRAM with a TERM that is neither
// tmux's nor screen's, which was started from a shell in tmux and only
// inherited $TMUX (docs/DESIGN.md §8.11; slice M4.5b, B9).
func InTmux(getenv func(string) string) bool {
	term := getenv("TERM")
	return getenv("TMUX") != "" && (programProtocol(getenv) == NoProtocol ||
		strings.HasPrefix(term, "tmux") || strings.HasPrefix(term, "screen"))
}

// MayAsk reports whether a terminal that the environment does not name may
// be asked for its name (XTVERSION). Apple's Terminal is not: it has no
// such sequence.
func MayAsk(getenv func(string) string) bool {
	return getenv("TERM_PROGRAM") != "Apple_Terminal"
}

// NameProtocol is the sequence of the terminal that answered XTVERSION
// with name, by its first word, in any case; a ( ends a word, as in
// foot(1.16). NoProtocol for any other terminal.
func NameProtocol(name string) Protocol {
	words := strings.FieldsFunc(name, func(r rune) bool { return r == ' ' || r == '(' })
	if len(words) == 0 {
		return NoProtocol
	}
	switch strings.ToLower(words[0]) {
	case "rex", "ghostty", "wezterm", "foot":
		return OSC777
	case "iterm2":
		return OSC9
	case "kitty":
		return OSC99
	}
	return NoProtocol
}

// Plain is s without what a banner's sequences must not hold: every
// control and escape sequence (sanitize.Line), and ; < and &, which
// separate the parts of a sequence or are markup to a desktop.
// N1: no isolates are written around a right-to-left name.
func Plain(s string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(Reserved, r) {
			return -1
		}
		return r
	}, sanitize.Line(s).String())
}

// Reserved are the characters Plain removes beside the controls.
const Reserved = sanitize.BannerReserved

// Banner is the sequence that shows a banner with title and body in a
// terminal that takes p; "" for NoProtocol. Both are cleaned here (Plain),
// whoever calls. id names the banner for OSC99, so that one does not take
// the place of another: only its letters, digits, - _ + . are kept.
func Banner(p Protocol, title, body, id string) string {
	title, body = Plain(title), Plain(body)
	switch p {
	case OSC9:
		return "\x1b]9;" + title + ": " + body + Bell
	case OSC777:
		return "\x1b]777;notify;" + title + ";" + body + Bell
	case OSC99:
		id = strings.Map(func(r rune) rune {
			switch {
			case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', strings.ContainsRune("-_+.", r):
				return r
			}
			return -1
		}, id)
		// e=1: the payload is base64. d=0: more follows.
		return "\x1b]99;i=" + id + ":e=1:d=0;" + base64.StdEncoding.EncodeToString([]byte(title)) + Bell +
			"\x1b]99;i=" + id + ":e=1:p=body;" + base64.StdEncoding.EncodeToString([]byte(body)) + Bell
	}
	return ""
}

// TmuxPassthrough wraps seq so that tmux hands it on to the terminal around
// it (ESC P tmux; seq with each ESC doubled, ESC \\), which needs tmux's
// allow-passthrough; "" for "" (docs/DESIGN.md §8.11; slice M4.5b).
func TmuxPassthrough(seq string) string {
	if seq == "" {
		return ""
	}
	return "\x1bPtmux;" + strings.ReplaceAll(seq, "\x1b", "\x1b\x1b") + "\x1b\\"
}

// The banner's stop for a flood (docs/DESIGN.md §8.11; slice M4.5c) [S-L7]:
// at most bannerBurst banners in any bannerWindow, over all rooms and
// servers together.
const (
	bannerBurst  = 5
	bannerWindow = 10 * time.Second
)

// BannerLimit holds the times of the last banners, and no room. The zero
// value is ready.
type BannerLimit struct {
	sent [bannerBurst]time.Time
	next int // the oldest of sent
}

// Allow reports whether a banner may go at now, and notes it when it may.
// One held back is not sent later, and is not noted.
func (l *BannerLimit) Allow(now time.Time) bool {
	if t := l.sent[l.next]; !t.IsZero() && now.Sub(t) < bannerWindow {
		return false
	}
	l.sent[l.next] = now
	l.next = (l.next + 1) % len(l.sent)
	return true
}
