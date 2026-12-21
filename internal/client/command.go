package client

import (
	"encoding/json/jsontext"
	"slices"

	"github.com/laraande/apron-tui/internal/proto"
)

// commandWrite is a command as an outbox write: a creating one, whose
// result is {} (§4.1) and which an error ends.
type commandWrite struct{ c Command }

type commandParams struct {
	RoomID  string      `json:"room_id,omitzero"`
	Body    commandBody `json:"body"`
	ReplyTo *msgRef     `json:"reply_to,omitzero"`
}

type commandBody struct {
	Text     string   `json:"text"`
	Mentions []string `json:"mentions,omitzero"`
}

func (commandWrite) method() string              { return proto.MethodCommand }
func (w commandWrite) queue() string             { return w.c.RoomID }
func (commandWrite) creates() bool               { return true }
func (commandWrite) check(*sessionState) verdict { panic("a creating write is never checked") }
func (w commandWrite) build(st *sessionState) any {
	if st != nil {
		panic("a creating write is built once, by enqueue")
	}
	cp := commandParams{RoomID: w.c.RoomID, Body: commandBody{Text: w.c.Text, Mentions: slices.Clone(w.c.Mentions)}}
	if w.c.ReplyTo != "" {
		cp.ReplyTo = &msgRef{w.c.ReplyTo} // bare, as a post's (§3.5.4)
	}
	return cp
}

// capability is the capability a command is never written without (§4;
// N146).
func (commandWrite) capability() string { return "command" }

// resultEnd: §4.1: the result is {} or embeds with write URLs (M4); the
// body is not read.
func (w commandWrite) resultEnd(l *loop, e *entry, _ jsontext.Value) func() {
	ob := &l.s.ob
	ob.commands = append(ob.commands, CommandDone{Key: e.key, Command: w.c})
	return nil
}

// errorEnd (slice M3.1b2, B6): any error ends a command; no failed entry,
// the UI shows the error on its echo. N146's late error can come after the
// user changed: its line is then another user's (found by the re-check of
// fix/failed-post-resent).
func (w commandWrite) errorEnd(ob *outbox, e *entry, err *proto.Error) {
	ob.commands = append(ob.commands, CommandDone{Key: e.key, Command: w.c, Err: err, OtherUser: e.user != ob.user})
}

func (w commandWrite) view(v *OutboxEntry) {
	v.Command = w.c
	v.Command.Mentions = slices.Clone(w.c.Mentions)
}
