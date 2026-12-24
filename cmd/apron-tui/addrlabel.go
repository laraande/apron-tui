package main

import (
	"github.com/laraande/apron-tui/internal/addr"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// hiddenQueryNote follows the first command to copy whose address lost its
// query.
const hiddenQueryNote = addr.HiddenQueryNote

// addrLabel is address as a label: without its query, which may carry a secret
// (docs/DESIGN.md §8.13). Only what is shown changes; the account, the
// state directory, servers.toml and the dial keep the whole address.
func addrLabel(address string) sanitize.Safe { return sanitize.Line(addr.Label(address)) }

// cmdAddr is address as part of a command line printed to be copied: the
// label, and "?…" in the query's place. The line must be followed by
// noteQuery.
func cmdAddr(address string) sanitize.Safe {
	c, _ := addr.CommandLabel(address)
	return sanitize.Line(c)
}

// noteQuery prints hiddenQueryNote on e after a line that shows address through
// cmdAddr, once per printer; it reports whether it printed. A CLI run
// prints every such line on its one stderr printer, so the note shows
// once per run; each UI sign-in has a printer of its own, so the note
// shows once in each sign-in's pane, where its commands are.
func noteQuery(e *out.Printer, address string) bool {
	if _, hidden := addr.CommandLabel(address); !hidden || !e.Once(hiddenQueryNote) {
		return false
	}
	e.Printf("%s", sanitize.Line(hiddenQueryNote))
	return true
}
