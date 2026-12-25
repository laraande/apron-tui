package signin

import (
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/laraande/apron-tui/internal/addr"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// countdown formats a remaining time as m:ss.
func countdown(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int(d.Round(time.Second) / time.Second)
	return strconv.Itoa(s/60) + ":" + pad2(s%60)
}

func pad2(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

// ValidToken reports whether t can be a token: a token is sent in JSON, which needs valid UTF-8, and has no
// control characters, C0 or C1 (as --name).
func ValidToken(t string) bool {
	return t != "" && utf8.ValidString(t) && !sanitize.HasControl(t)
}

// The five helpers below are copies of cmd/apron-tui's (addrlabel.go,
// tail.go), which its other commands use: each is a few lines over addr,
// sanitize or proto, where the rules are.

// nameOf is u's display name; "" when it has none.
func nameOf(u proto.User) string {
	n, _ := u.Name.Get()
	return n
}

// hiddenQueryNote follows the first command to copy whose address lost its
// query.
const hiddenQueryNote = addr.HiddenQueryNote

// addrLabel is address as a label: without its query, which may carry a
// secret (docs/DESIGN.md §8.13). Only what is shown changes.
func addrLabel(address string) sanitize.Safe { return sanitize.Line(addr.Label(address)) }

// cmdAddr is address as part of a command line printed to be copied: the
// label, and "?…" in the query's place. The line must be followed by
// noteQuery.
func cmdAddr(address string) sanitize.Safe {
	c, _ := addr.CommandLabel(address)
	return sanitize.Line(c)
}

// noteQuery prints hiddenQueryNote on e after a line that shows address
// through cmdAddr, once per printer (whichever package prints it first);
// it reports whether it printed.
func noteQuery(e *out.Printer, address string) bool {
	if _, hidden := addr.CommandLabel(address); !hidden || !e.Once(hiddenQueryNote) {
		return false
	}
	e.Printf("%s", sanitize.Line(hiddenQueryNote))
	return true
}

// roundDelay shows a server's wait to the second.
func roundDelay(d time.Duration) string {
	if d < time.Second {
		return "under a second"
	}
	return d.Round(time.Second).String()
}
