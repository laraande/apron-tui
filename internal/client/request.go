package client

import (
	"encoding/json/jsontext"
	"errors"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// A history request's reply, as the recovery of a room (historyReply) and
// a page load (loadReply) both take it (docs/DESIGN.md §6.5). What each
// does with it stays its own.

// historyKind is what a reply to a history request says.
type historyKind int

const (
	// historyPage: a valid page (store.ValidatePage, docs/DESIGN.md §6.5).
	historyPage historyKind = iota
	// historyRetry: a retry_after error (§1.1); wait says how long, clamped.
	historyRetry
	// historyFailed: any other error, or a page that is not valid.
	historyFailed
)

// historyReplied is a classified reply to a history request.
type historyReplied struct {
	kind historyKind
	// res and page: the decoded and validated page (historyPage).
	res  proto.HistoryResult
	page store.Page
	// wait: the server's retry_after, clamped (historyRetry).
	wait time.Duration
	// reason says why it failed (historyFailed); message is the server's
	// message of an error it refused with, if any. message is server text.
	reason  string
	message string
}

// classifyHistory classifies the reply to history request req: res and
// err as the call gave them.
func classifyHistory(req proto.History, res jsontext.Value, err error) historyReplied {
	if err != nil {
		var pe *proto.Error
		if errors.As(err, &pe) && pe.Code == proto.CodeRetryAfter {
			return historyReplied{kind: historyRetry, wait: clampedWait(pe)}
		}
		if pe != nil {
			return historyReplied{kind: historyFailed, reason: "the server refused a history request", message: pe.Message}
		}
		return historyReplied{kind: historyFailed, reason: "a history request failed"}
	}
	hr, derr := proto.DecodeResult[proto.HistoryResult](res)
	if derr != nil {
		return historyReplied{kind: historyFailed, reason: "invalid history page"}
	}
	pg, verr := store.ValidatePage(&hr, req)
	if verr != nil {
		return historyReplied{kind: historyFailed, reason: verr.Error()}
	}
	return historyReplied{kind: historyPage, res: hr, page: pg}
}

// historyCall is a history request of a recovery or a page load
// (docs/DESIGN.md §6.4, §6.5): its write with the id kept across a
// retry_after (§1.2), its timeout, and its short retry_after wait. Its
// owner keeps the call in its own map (loop.byReq, loop.pageReq), and
// decides what a reply, a timeout or the end of a wait does.
type historyCall struct {
	req   proto.History
	reqID string // the id in flight; "" for none
	// lastID is the id a retry_after answered: the next write keeps it
	// (§1.2).
	lastID string
	// timer: the timeout of the request in flight, or the end of the wait.
	timer *time.Timer
	// waiting: a short retry_after wait runs (N65, B2).
	waiting bool
	// sends counts the writes of the request: a timeout names the one it
	// guards, since a retry_after sends again with the same id (§1.2).
	sends int
}

// write writes c.req, with the id a retry_after answered (§1.2), and arms
// its timeout: timeout makes the message posted for send n of id. It
// reports false when the connection is going and nothing was written.
func (c *historyCall) write(l *loop, timeout func(id string, n int) any) bool {
	id := c.lastID
	c.lastID = ""
	call, err := l.request(id, proto.MethodHistory, c.req)
	if err != nil {
		return false
	}
	c.reqID = call.ID
	c.sends++
	h := handler{ch: l.msgs, done: l.ctx.Done()}
	m := timeout(call.ID, c.sends)
	c.timer = time.AfterFunc(ReadTimeout, func() { h.post(m) })
	return true
}

// guards reports whether a timeout for send n of id guards the request in
// flight: one of an earlier send, posted as its reply came, names the same
// id after a retry_after, but not the same send.
func (c *historyCall) guards(id string, n int) bool {
	return c.reqID == id && c.sends == n
}

// stopTimer stops the timeout or the wait.
func (c *historyCall) stopTimer() {
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
}

// waitFor starts a short retry_after wait of d after reqID was answered
// with retry_after: the next write keeps reqID (§1.2), and over is posted
// when the wait ends.
func (c *historyCall) waitFor(l *loop, d time.Duration, reqID string, over any) {
	h := handler{ch: l.msgs, done: l.ctx.Done()}
	c.waiting, c.lastID = true, reqID
	c.timer = time.AfterFunc(d, func() { h.post(over) })
}

// clampedWait is the wait a retry_after error asks of a request (§1.1),
// clamped (ClampRetryAfter): an absent or invalid one is the least wait.
func clampedWait(pe *proto.Error) time.Duration {
	d, _ := pe.RetryAfter()
	return ClampRetryAfter(d)
}

// waitCount counts retry_after replies in a row. Its owners count over
// different spans: track.waits over all of a room's recovery requests on
// a connection since the room last completed (N65), track.loadWaits over
// a room's page loads (B2), entry.retries over a post's sends since it
// was posted or last retried with RetrySend (N113). Each owner resets it
// as its own rules say.
type waitCount int

// note counts one more reply, and reports whether the count has reached
// limit: its owner gives up.
func (c *waitCount) note(limit int) bool {
	*c++
	return int(*c) >= limit
}
