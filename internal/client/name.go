package client

import (
	"encoding/json/jsontext"

	"github.com/laraande/apron-tui/internal/proto"
)

// The name write of docs/DESIGN.md §5.4, §8.7 (slice M3.1b3, B1, B3, B4):
// /nick sets your name with me {name} (§3.3.2). It is the outbox's first
// write that sets state: checked before each write, built from the state
// then, and ended by its result or its error, which are no failed entry.

// nameQueue is the queue the name write waits in: no room's, so that it
// never waits behind a room's posts or commands (B1). A room_id is an
// opaque id (§2.4) that cannot hold a NUL.
const nameQueue = "\x00me"

// NameDone is a name write that ended: its result came (Err nil), or an
// error ended it, which is no failed entry (B3), or its check found the
// name already yours (Err nil, Named false: nothing to say, B4).
type NameDone struct {
	Key uint64
	// Name is the name that was asked for.
	Name string
	// Got is the name of the result's you, when it carried one (Named), as
	// it is kept (keptName, N203); the server may store another form
	// (§1.1). Server text: sanitize it before display.
	Got   string
	Named bool
	// Err is the server's error; nil for a result. Its message is server
	// text.
	Err *proto.Error
}

// SetName adds a write of your name to the outbox and returns its key at
// once: it waits in a queue of its own and is written when the connection
// is live and signed in (docs/DESIGN.md §5.4). name is sent as it is; the
// caller has made it fit §3.3.1. A frame over proto.MaxFrameSize is not
// queued (*proto.TooLargeError; P-m8).
func (s *Session) SetName(name string) (uint64, error) {
	return s.enqueue(nameWrite{name: name})
}

// nameWrite is me {name} as an outbox write that sets state.
type nameWrite struct{ name string }

type nameParams struct {
	Name string `json:"name"`
}

func (nameWrite) method() string            { return proto.MethodMe }
func (nameWrite) queue() string             { return nameQueue }
func (nameWrite) creates() bool             { return false }
func (w nameWrite) build(*sessionState) any { return nameParams{w.name} }

// check is steps 1 and 2 of §5.4 (N142: an exact comparison, NameHeld): the
// write is done when the name held for you is the name exactly, and never
// changed meanwhile: the newest /nick wins (B4). A name the server
// normalized is not the one typed, so it is sent again, as is one long
// enough that the name held may be cut.
func (w nameWrite) check(st *sessionState) verdict {
	if n, ok := st.users.name(st.userID); ok && NameHeld(n, w.name) {
		return holds
	}
	return sendIt
}

// resultEnd (slice M3.1b3, B3): its you is applied, and its words reach
// the UI.
func (w nameWrite) resultEnd(l *loop, e *entry, res jsontext.Value) func() {
	d, apply := l.nameResult(e, w.name, res)
	l.s.ob.names = append(l.s.ob.names, d)
	return apply
}

// errorEnd (slice M3.1b3, B3): any error ends a name write; no failed
// entry, the UI says the error.
func (w nameWrite) errorEnd(ob *outbox, e *entry, err *proto.Error) {
	ob.names = append(ob.names, NameDone{Key: e.key, Name: w.name, Err: err})
}

// holdsEnd: a NameDone with no name and no error, which says nothing, so
// that the UI drops its note (slice M3.1b3).
func (w nameWrite) holdsEnd(ob *outbox, e *entry) {
	ob.names = append(ob.names, NameDone{Key: e.key, Name: w.name})
}

func (w nameWrite) view(v *OutboxEntry) { v.Name = w.name }

// nameResult applies the result of name write e of the loop: the you it
// carries replaces the kept one, as a me result's does (statusReply), and
// YouUpdated is sent with it, a you without a name included: the name
// kept and the name shown stay one (§3.3.1: no name shows as the
// user_id). It returns the NameDone.
func (l *loop) nameResult(e *entry, name string, res jsontext.Value) (NameDone, func()) {
	d := NameDone{Key: e.key, Name: name}
	var mr proto.MeResult
	if derr := proto.Unmarshal(res, &mr); derr != nil {
		l.s.log.Debug("me result not decoded", "err", derr.Error())
		return d, nil
	}
	// A you without user_id (§3.3.1 requires one) is taken as yours: it
	// answers your own request. Another user_id is not.
	if mr.You == nil || (mr.You.UserID != "" && mr.You.UserID != l.st.userID) {
		return d, nil
	}
	you := keptYou(*mr.You)
	d.Got, d.Named = you.Name.Get()
	you.UserID = l.st.userID
	return d, func() {
		// §3.3.1: you in a result is complete (slice M2.4f1 B2).
		l.st.users.replace(l.notYourStatus(you))
		l.capUsers()
		l.youStatus(you)
		l.emit(YouUpdated{You: you})
	}
}
