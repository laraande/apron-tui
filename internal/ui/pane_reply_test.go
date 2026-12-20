package ui

import (
	"fmt"
	"strings"
	"testing"
)

// replyRecs is bo's message and n replies to it.
func replyRecs(n int) []rec {
	first := at(0, 9, 10)
	recs := []rec{{id: first, from: "bo", name: "Bobby", text: "first"}}
	for i := range n {
		recs = append(recs, rec{id: at(0, 9, 20+i), from: "ada", name: "Ada", text: fmt.Sprint("reply ", i),
			extra: map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(first)}}})
	}
	return recs
}

// M3.4a1 C2 (B10): a build of a pane holding replies unmarshals each
// target once while its log_id and deletion hold: a build with no change in
// the target, or a draw, parses none again. A count, not time.
func TestPaneReplyTargetParsedOnce(t *testing.T) {
	m := paneShell(Options{}, 100, 30, replyRecs(5)...)
	m.View()
	p := m.panes[m.cur]
	if p.parses != 7 { // the six messages, and the target once for five replies
		t.Fatalf("%d snapshots parsed, want 7 (6 messages, the target shared)", p.parses)
	}
	for range 3 {
		p.dirty = true
		m.View()
	}
	if p.parses != 7 {
		t.Errorf("%d snapshots parsed after 3 builds with no change, want 7", p.parses)
	}
	// A new snapshot of the target parses it once more, as a message and as a target.
	recs := replyRecs(5)
	recs[0].log = at(0, 9, 40)
	recs[0].text = "first, edited"
	feed(m, serverMsg{0, viewOf(recs...)})
	m.View()
	if p.parses != 9 {
		t.Errorf("%d snapshots parsed after an edit of the target, want 9", p.parses)
	}
}

// M3.4a1 C3 (B10): a delivered reply's quote follows a new target
// snapshot, a redaction and a rename of its author.
func TestPaneReplyQuoteFollows(t *testing.T) {
	m := paneShell(Options{}, 100, 30, replyRecs(1)...)
	if q := quoteRow(plainScreen(m)); !strings.Contains(q, "↪ Bobby: first") {
		t.Fatalf("quote %q", q)
	}
	edited := replyRecs(1)
	edited[0].log, edited[0].text = at(0, 9, 40), "first, edited"
	feed(m, serverMsg{0, viewOf(edited...)})
	if q := quoteRow(plainScreen(m)); !strings.Contains(q, "first, edited") {
		t.Errorf("after a new snapshot: %q", q)
	}
	gone := replyRecs(1)
	gone[0].log, gone[0].extra = at(0, 9, 41), map[string]any{"deleted": true}
	feed(m, serverMsg{0, viewOf(gone...)})
	if q := quoteRow(plainScreen(m)); !strings.Contains(q, "message unavailable") {
		t.Errorf("after a redaction: %q", q)
	}
	feed(m, namedView(map[string]string{"bo": "Robert"}, replyRecs(1)...))
	if q := quoteRow(plainScreen(m)); !strings.Contains(q, "↪ Robert: first") {
		t.Errorf("after a rename: %q", q)
	}
}
