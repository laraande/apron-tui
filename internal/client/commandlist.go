package client

import (
	"encoding/json/jsontext"
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/laraande/apron-tui/internal/proto"
)

// The server's command list (slice M3.1c4, docs/briefs/M3.1c4.md;
// protocol/extensions/ext_command_list.md, DESIGN §8.8): an
// ext:command_list request, asked by the UI at the first `/` word typed on
// a connection. The session sends it only on a live connection whose
// latest server frame lists both ext:command_list and command (the
// extension's rule: a server that lists the first lists the second; N149),
// one at a time per server (the UI asks again only after the event).

// MethodCommandList is the ext:command_list request.
const MethodCommandList = "ext:command_list"

// CommandListTimeout is how long an ext:command_list request waits for its
// reply (DESIGN §5.3, P-m3; B6). A reply after it is dropped.
const CommandListTimeout = 30 * time.Second

// ServerCommand is one entry of the result's commands, kept as the server
// sent it: the UI sanitizes the three strings before they are drawn. Name
// has passed B2's shape rules (see parseCommandList).
type ServerCommand struct {
	Name, Hint, Description string
}

// CommandList is how an ask for the command list ended (B6). Seq is the
// number AskCommands returned for it. Exactly one of NotSent, NoAnswer,
// Err, Bad, or none (Commands holds the list) holds. A connection that
// ends while the request waits sends no CommandList: the next connection's
// first `/` asks again.
type CommandList struct {
	Seq uint64
	// Commands are the entries that passed the shape rules, in the
	// server's order, a name once (the first entry of it).
	Commands []ServerCommand
	// NotSent says why nothing was sent: the connection is not live, or
	// the server frame lacks ext:command_list or command (§4: a
	// capability is used only when it is listed).
	NotSent NotSent
	// NoAnswer: no reply within CommandListTimeout.
	NoAnswer bool
	// Err is the server's error (§1.1). Its Message is server text.
	Err *proto.Error
	// Bad: the result is not a commands list.
	Bad bool
}

func (CommandList) event() {}

// commandListReq is an ext:command_list request that waits for its reply.
type commandListReq struct{ seq uint64 }

// AskCommands asks the server for its commands (§4, ext:command_list). It
// never blocks: false when the session's command queue is full, and
// nothing is sent; otherwise it returns the number its CommandList event
// carries, which the UI uses to drop the answer of a request it no longer
// wants (B8).
func (s *Session) AskCommands() (uint64, bool) {
	n := s.cmdSeq.Add(1)
	select {
	case s.cmds <- func(l *loop) { s.commandListCmd(l, n) }:
		return n, true
	default:
		return 0, false
	}
}

// commandListCmd runs AskCommands on the session loop; l is nil between
// connections.
func (s *Session) commandListCmd(l *loop, n uint64) {
	res := CommandList{Seq: n}
	switch {
	case l == nil || l.state != Live:
		res.NotSent = NotLive
	case !l.server.HasCapability("ext:command_list") || !l.server.HasCapability("command"):
		res.NotSent = NoCommandList // N149: both are needed
	}
	if res.NotSent != Sent {
		s.emitFrom(l, res)
		return
	}
	call, err := l.request("", MethodCommandList, struct{}{})
	if err != nil {
		l.s.log.Debug("ext:command_list request not written", "err", err.Error())
		res.NotSent = SendFailed
		l.emit(res)
		return
	}
	if l.cmdListReqs == nil {
		l.cmdListReqs = map[string]*commandListReq{}
	}
	l.cmdListReqs[call.ID] = &commandListReq{n}
	l.after(CommandListTimeout, call.ID)
}

// commandListTimeout ends the wait for a reply; false when id is not one
// of its requests. The late reply is dropped (B6).
func (l *loop) commandListTimeout(id string) bool {
	r, ok := l.cmdListReqs[id]
	if !ok {
		return false
	}
	delete(l.cmdListReqs, id)
	l.forgetRequest(id)
	l.emit(CommandList{Seq: r.seq, NoAnswer: true})
	return true
}

// commandListReply handles the reply to an ext:command_list request; false
// when id is not one.
func (l *loop) commandListReply(id string, res jsontext.Value, err error) bool {
	r, ok := l.cmdListReqs[id]
	if !ok {
		return false
	}
	delete(l.cmdListReqs, id)
	out := CommandList{Seq: r.seq}
	var pe *proto.Error
	switch {
	case errors.As(err, &pe):
		out.Err = pe
	case err != nil:
		// The connection went (ErrClosed): no event; the connection's own
		// entry says it, and the next connection asks again (B6).
		return true
	default:
		var ok bool
		if out.Commands, ok = parseCommandList(res); !ok {
			out.Bad = true
		}
	}
	l.emit(out)
	return true
}

// parseCommandList reads the result of ext:command_list: ok is false when
// it is not an object with a commands array. An entry that is not an
// object with a string name is skipped, as is one whose name is not words
// of non-space characters joined by single spaces (B2), and a name listed
// twice keeps its first entry. A hint or description that is not a string
// is absent. The work is bounded by the frame (proto.MaxFrameSize).
func parseCommandList(res jsontext.Value) (out []ServerCommand, ok bool) {
	var r struct {
		Commands *[]jsontext.Value `json:"commands"`
	}
	if proto.Unmarshal(res, &r) != nil || r.Commands == nil {
		return nil, false
	}
	seen := map[string]bool{}
	for _, raw := range *r.Commands {
		var e struct {
			Name        any `json:"name"`
			Hint        any `json:"hint"`
			Description any `json:"description"`
		}
		if proto.Unmarshal(raw, &e) != nil {
			continue
		}
		name, isStr := e.Name.(string)
		if !isStr || !commandNameOK(name) || seen[name] {
			continue
		}
		seen[name] = true
		c := ServerCommand{Name: name}
		c.Hint, _ = e.Hint.(string)
		c.Description, _ = e.Description.(string)
		out = append(out, c)
	}
	return out, true
}

// commandNameOK reports whether name is one or more words of non-space
// characters, one space between them (ext_command_list.md, "Names").
func commandNameOK(name string) bool {
	if name == "" {
		return false
	}
	for w := range strings.SplitSeq(name, " ") {
		if w == "" || strings.IndexFunc(w, unicode.IsSpace) >= 0 {
			return false
		}
	}
	return true
}
