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
// every ViewEvery. The UI names the user_ids of the authors it remembers as
// quoted in the same way, and is told the newest one of each beside the
// messages (N87), so that both are of one state. The server is asked
// nothing, and naming a message neither keeps it in memory nor marks its
// room as viewed. Every function here runs on the loop goroutine but
// NameQuotes, NameQuoteAuthors and their pokeQuotes, which run on the
// caller's.

// QuoteRef names a message as a link does: by its room and message_id.
type QuoteRef struct {
	Room string
	ID   store.LogID
}

// Quotes tells of the named messages that are held: those the room's pane
// would show as a row, without the deleted ones. A named message that is
// not among them has no quote.
type Quotes struct {
	Messages []QuotedMessage
	// Newest is, for each user_id named by NameQuoteAuthors, the newest
	// one of its account (N87): the ID itself when no link leads on from
	// it. Nil when none is named. Read it only.
	Newest map[string]string
}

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

// quotesSent is what the session last told of the named messages and
// authors.
type quotesSent struct {
	marks map[QuoteRef]quoteMark
	// newest is the authors' newest IDs, and gen since which change of
	// the named authors they are told: the same authors named again after
	// they were not are told again.
	newest map[string]string
	gen    uint64
	// at is when the named messages and authors were last looked at.
	at time.Time
	// looks counts the looks, reads the messages they read and lookups
	// the authors they looked up, for the tests' work bounds.
	looks, reads, lookups int
}

// quoteDueMsg: the coalescing wait after a look is over.
type quoteDueMsg struct{}

// NameQuotes hands the session the messages the UI draws quotes of; they
// replace those handed before. It never blocks. The session tells those it
// holds with a Quotes event, between connections too (later around a dial:
// docs/DESIGN.md §3), and again after each change of them. Nothing is told
// with Config.NoView, or while the previous account's rooms may still be
// held (N84).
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
	if !same {
		s.pokeQuotes()
	}
}

// NameQuoteAuthors hands the session the user_ids of the authors the UI
// remembers as quoted; they replace those handed before. It never blocks.
// The session tells the newest ID of each in a Quotes event (N87), when
// NameQuotes would: at once, between connections too (later around a dial),
// and again after each change. ids is kept: the caller must not change it.
func (s *Session) NameQuoteAuthors(ids []string) {
	s.quoteMu.Lock()
	same := slices.Equal(ids, s.quoteAuthors)
	if !same {
		s.quoteAuthors = ids
		s.quoteAuthorGen++
	}
	s.quoteMu.Unlock()
	if !same {
		s.pokeQuotes()
	}
}

func (s *Session) pokeQuotes() {
	select {
	case s.quotePoke <- struct{}{}:
	default:
	}
}

// quotingAuthors is the named authors, and since which change of them. The
// slice is never changed in place.
func (s *Session) quotingAuthors() ([]string, uint64) {
	s.quoteMu.Lock()
	defer s.quoteMu.Unlock()
	return s.quoteAuthors, s.quoteAuthorGen
}

// quoting is the named messages. The slice is never changed in place.
func (s *Session) quoting() []quoteWant {
	s.quoteMu.Lock()
	defer s.quoteMu.Unlock()
	return s.quoteWants
}

// sendQuotes tells what is held of the named messages, and the newest ID of
// each named author, when a quote would show something else than at the
// last telling, or, while any author is named, when the named authors or
// the newest ID of one changed. Its work is in the number of messages and
// authors named, not in the number held. Before the first server frame
// there is no store, and no quote.
func (s *Session) sendQuotes(st *sessionState, emit func(Event)) {
	if st.store == nil || s.cfg.NoView {
		return
	}
	if st.unlisted {
		// N84: told again once the rooms are listed, the same messages too.
		st.quotes.marks, st.quotes.newest = nil, nil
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
	ids, gen := s.quotingAuthors()
	var newest map[string]string
	for _, id := range ids {
		if newest == nil {
			newest = make(map[string]string, len(ids))
		}
		st.quotes.lookups++
		newest[id] = st.users.newest(id)
	}
	// No author named any more is no news; any other change of the named
	// authors is told, also one that only leaves some out.
	same := maps.Equal(marks, st.quotes.marks) &&
		(len(newest) == 0 || gen == st.quotes.gen && maps.Equal(newest, st.quotes.newest))
	st.quotes.marks, st.quotes.newest, st.quotes.gen = marks, newest, gen
	if !same {
		emit(Quotes{Messages: out, Newest: newest})
	}
}

// quotesWait is how long until what is named may be looked at again,
// 0 for now; false when there is nothing to look at.
func (s *Session) quotesWait(st *sessionState) (time.Duration, bool) {
	ids, _ := s.quotingAuthors()
	if s.cfg.NoView || len(s.quoting()) == 0 && len(st.quotes.marks) == 0 &&
		len(ids) == 0 && len(st.quotes.newest) == 0 {
		return 0, false
	}
	return max(ViewEvery-time.Since(st.quotes.at), 0), true
}

// quotesChanged runs after each message (but viewDueMsg and quoteDueMsg,
// unless eviction took something), timer, and command of the loop, and when
// the names change: it looks at what is named, or arms the wait until the
// next look may be. One timer at a time, stopped by stopTimers.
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
