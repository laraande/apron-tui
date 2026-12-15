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
			d, _ := pe.RetryAfter()
			return historyReplied{kind: historyRetry, wait: ClampRetryAfter(d)}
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
