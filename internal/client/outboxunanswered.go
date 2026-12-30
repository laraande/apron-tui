package client

import "slices"

// sentWrite is a write of an outbox entry with no answer (N113, N145). A
// reply of no known shape is no answer: the write stays.
type sentWrite struct {
	id string // the request id it was written with
	// open: written on the current connection, so its answer may still come.
	open bool
	// before: written before the entry last failed and a retry sent it again,
	// also as another user: that failure said what it did (Failure, MayBePosted).
	before bool
}

// sent notes a write of e under id, as it starts. ob.mu held, as for the
// others here.
func (e *entry) sent(id string) {
	e.unanswered = append(e.unanswered, sentWrite{id: id, open: true})
	e.noAnswer = append(e.noAnswer, id)
}

// answered takes an answer to a write of e under id, or notes that it was
// never written. Which of several under one id it answers is not said (§1.2
// has them share it): taken as the newest (N198). It reports whether one was
// open.
func (e *entry) answered(id string) bool {
	for i, w := range slices.Backward(e.unanswered) {
		if w.open && w.id == id {
			e.unanswered = slices.Delete(e.unanswered, i, i+1)
			if j := slices.Index(e.noAnswer, id); j >= 0 {
				e.noAnswer = slices.Delete(e.noAnswer, j, j+1)
			}
			return true
		}
	}
	return false
}

// sentAgain: a retry sends the failed e again. Its writes so far no longer count
// for mayHaveRun; an open one may still be answered.
func (e *entry) sentAgain() {
	e.unanswered = slices.DeleteFunc(e.unanswered, func(w sentWrite) bool { return !w.open })
	for i := range e.unanswered {
		e.unanswered[i].before = true
	}
}

// connEnded: no answer comes to the writes of e any more. It reports
// whether one was open.
func (e *entry) connEnded() bool {
	was := e.openWrite()
	e.unanswered = slices.DeleteFunc(e.unanswered, func(w sentWrite) bool { return w.before })
	for i := range e.unanswered {
		e.unanswered[i].open = false
	}
	return was
}

// openWrite is OutboxEntry.OpenWrite.
func (e *entry) openWrite() bool {
	return slices.ContainsFunc(e.unanswered, func(w sentWrite) bool { return w.open })
}

// mayHaveRun reports a write with no answer since e was made or last
// failed.
func (e *entry) mayHaveRun() bool {
	return slices.ContainsFunc(e.unanswered, func(w sentWrite) bool { return !w.before })
}
