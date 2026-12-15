package client

import (
	"encoding/json/jsontext"
	"errors"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
)

// classifyHistory gives the recovery and a page load the same reading of a
// history reply (docs/DESIGN.md §6.5).
func TestClassifyHistory(t *testing.T) {
	req := proto.History{RoomID: "a", Before: "800", Limit: PageLimit}
	retry := func(data string) error {
		return &proto.Error{Code: proto.CodeRetryAfter, Message: "slow down", Data: jsontext.Value(data)}
	}
	cases := []struct {
		name    string
		res     string
		err     error
		kind    historyKind
		wait    time.Duration
		reason  string
		message string
	}{
		{"page", page("601", "800", true, "1000", "1", m("700", "700", "a")), nil, historyPage, 0, "", ""},
		{"retry_after", "", retry(`{"retry_after":3}`), historyRetry, 3 * time.Second, "", ""},
		{"retry_after below the least", "", retry(`{"retry_after":0}`), historyRetry, MinRetryAfter, "", ""},
		{"retry_after without a wait", "", retry(`{}`), historyRetry, MinRetryAfter, "", ""},
		{"retry_after above the most", "", retry(`{"retry_after":1e9}`), historyRetry, MaxRetryAfter, "", ""},
		{"refused", "", &proto.Error{Code: -32603, Message: "db down"}, historyFailed, 0, "the server refused a history request", "db down"},
		{"refused without a message", "", &proto.Error{Code: -32603}, historyFailed, 0, "the server refused a history request", ""},
		{"lost", "", errors.New("closed"), historyFailed, 0, "a history request failed", ""},
		{"not a result", `[]`, nil, historyFailed, 0, "invalid history page", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := classifyHistory(req, jsontext.Value(c.res), c.err)
			if got.kind != c.kind || got.wait != c.wait || got.reason != c.reason || got.message != c.message {
				t.Fatalf("got kind %d wait %v reason %q message %q", got.kind, got.wait, got.reason, got.message)
			}
		})
	}
	// A page that decodes but is not valid for req fails with the store's
	// reason: a last_log_id at or past before.
	got := classifyHistory(req, jsontext.Value(page("601", "900", true, "1000", "1")), nil)
	if got.kind != historyFailed || got.reason == "" || got.reason == "invalid history page" {
		t.Fatalf("invalid page: kind %d reason %q", got.kind, got.reason)
	}
	ok := classifyHistory(req, jsontext.Value(page("601", "800", true, "1000", "1", m("700", "700", "a"))), nil)
	if ok.page.First != 601 || ok.page.Last != 800 || !ok.page.More || len(ok.res.Messages.V) != 1 {
		t.Fatalf("page %+v, %d messages", ok.page, len(ok.res.Messages.V))
	}
}

// N65, B2, N113: the count of retry_after replies in a row gives up on the
// limit-th: a recovery's and a page load's on the fourth (MaxWaits + 1),
// a post's on the third (MaxRetryAfters).
func TestWaitCount(t *testing.T) {
	for _, limit := range []int{MaxWaits + 1, MaxRetryAfters} {
		var c waitCount
		for i := 1; i < limit; i++ {
			if c.note(limit) {
				t.Fatalf("limit %d: gave up on reply %d", limit, i)
			}
		}
		if !c.note(limit) {
			t.Fatalf("limit %d: did not give up on reply %d", limit, limit)
		}
	}
}
