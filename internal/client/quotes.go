package client

import (
	"maps"
	"slices"
	"time"

	"github.com/laraande/apron-tui/internal/store"
)

// The messages the UI draws quotes of (slice M3.10m, brief
// docs/briefs/M3.10m.md; docs/DESIGN.md §3, §4.6): the UI names the
// messages that links lead to, whole each time they change, and the
// session tells it those it holds, at once and after each change, at most
// every ViewEvery. The server is asked nothing, and naming a message
// neither keeps it in memory nor marks its room as viewed. Every function
// here but NameQuotes runs on the loop goroutine.

// QuoteRef names a message as a link does: by its room and message_id.
type QuoteRef struct {
	Room string
	ID   store.LogID
}

// Quotes tells of the named messages that are held: those the room's pane
// would show as a row, without the deleted ones. A named message that is
// not among them has no quote.
type Quotes struct{ Messages []QuotedMessage }

func (Quotes) event() {}

// QuotedMessage is one of them. Msg.Raw is the store's own: read it only.
// Strings are server text.
type QuotedMessage struct {
	Msg store.Message
	// Name is the author's kept name, when Named (users.go; N168's rule,
	// as RoomView.Names): "" for a name that was cleared.
	Name  string
	Named bool
	// Newest is the newest user_id of the author's account when the
	// message's is an earlier one (N87), else "".
	Newest string
}

// quoteWant is a named message, and since which change of the names it has
// been one without a break: a message named again after it was not is told
// again, though nothing of it changed.
type quoteWant struct {
	ref   QuoteRef
	since uint64
}

// quoteMark is what a quote shows of a message, as it was last told. A
// snapshot is named by its log_id: a stored one never changes (§2.3).
type quoteMark struct {
	since        uint64
	log          store.LogID
	named        bool
	name, newest string
}

// quotesSent is what the session last told of the named messages.
type quotesSent struct {
	marks map[QuoteRef]quoteMark
	// at is when the named messages were last looked at.
	at time.Time
	// looks counts the looks and reads the messages they read, for the
	// tests' work bounds.
	looks, reads int
}

// quoteDueMsg: the coalescing wait after a look is over.
type quoteDueMsg struct{}

// NameQuotes hands the session the messages the UI draws quotes of; they
// replace those handed before. It never blocks. The session tells those it
// holds with a Quotes event, between connections too, and again after each
// change of them. Nothing is told with Config.NoView, or while the previous
// account's rooms may still be held (N84).
func (s *Session) NameQuotes(refs []QuoteRef) {
	s.quoteMu.Lock()
	same := slices.EqualFunc(refs, s.quoteWants, func(r QuoteRef, w quoteWant) bool { return r == w.ref })
	if !same {
		since := make(map[QuoteRef]uint64, len(s.quoteWants))
		for _, w := range s.quoteWants {
			since[w.ref] = w.since
		}
		s.quoteGen++
		wants := make([]quoteWant, len(refs))
		for i, r := range refs {
			n, held := since[r]
			if !held {
				n = s.quoteGen
			}
			wants[i] = quoteWant{r, n}
		}
		s.quoteWants = wants
	}
	s.quoteMu.Unlock()
	if same {
		return
	}
	select {
	case s.quotePoke <- struct{}{}:
	default:
	}
}

// quoting is the named messages. The slice is never changed in place.
func (s *Session) quoting() []quoteWant {
	s.quoteMu.Lock()
	defer s.quoteMu.Unlock()
	return s.quoteWants
}

// sendQuotes tells what is held of the named messages when a quote would
// show something else than at the last telling. Its work is in the number
// of messages named, not in the number held. Before the first server frame
// there is no store, and no quote.
func (s *Session) sendQuotes(st *sessionState, emit func(Event)) {
	if st.store == nil || s.cfg.NoView {
		return
	}
	if st.unlisted {
		// N84: told again once the rooms are listed, the same messages too.
		st.quotes.marks = nil
		return
	}
	wants := s.quoting()
	st.quotes.at = time.Now()
	st.quotes.looks++
	var out []QuotedMessage
	marks := map[QuoteRef]quoteMark{}
	for _, w := range wants {
		st.quotes.reads++
		m, ok := st.store.Message(w.ref.ID)
		if !ok || m.Deleted || !st.store.HasRow(w.ref.Room, w.ref.ID) {
			continue
		}
		q := QuotedMessage{Msg: m}
		q.Name, q.Named = st.users.shownName(m.From, st.userID)
		if nu := st.users.newest(m.From); nu != m.From {
			q.Newest = nu
		}
		marks[w.ref] = quoteMark{w.since, m.Log, q.Named, q.Name, q.Newest}
		out = append(out, q)
	}
	if maps.Equal(marks, st.quotes.marks) {
		return
	}
	st.quotes.marks = marks
	emit(Quotes{Messages: out})
}

// quotesWait is how long until the named messages may be looked at again,
// 0 for now; false when there is nothing to look at.
func (s *Session) quotesWait(st *sessionState) (time.Duration, bool) {
	if s.cfg.NoView || len(s.quoting()) == 0 && len(st.quotes.marks) == 0 {
		return 0, false
	}
	return max(ViewEvery-time.Since(st.quotes.at), 0), true
}

// quotesChanged runs after each message (but quoteDueMsg), timer, and
// command of the loop, and when the names change: it looks at the named
// messages, or arms the wait until the next look may be. One timer at a
// time, stopped by stopTimers.
func (l *loop) quotesChanged() {
	d, look := l.s.quotesWait(l.st)
	if l.quoteDue != nil || !look {
		return
	}
	if d > 0 {
		h := handler{ch: l.msgs, done: l.ctx.Done()}
		l.quoteDue = time.AfterFunc(d, func() { h.post(quoteDueMsg{}) })
		return
	}
	l.s.sendQuotes(l.st, l.emit)
}
