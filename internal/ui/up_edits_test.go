package ui

import (
	"strconv"
	"testing"

	"github.com/laraande/apron-tui/internal/client"
)

// up_edits_last (slice M3.5a3, docs/briefs/M3.5a3.md, B9, B10).

// upShell is editShell with up_edits_last as given.
func upShell(on bool, recs ...rec) (*Shell, *outbox, *editLog) {
	m, s, l := editShell(Options{UpEditsLast: on}, 100, 30, recs...)
	return m, s, l
}

// C13 (B10): with up_edits_last, Up in an empty input opens the EDIT mode
// on your newest message, skipping a tombstone; on your newest unsent post
// it edits and resends it.
func TestUpEditsLast(t *testing.T) {
	m, _, _ := upShell(true, bobRec)
	keys(m, "up")
	if m.editing() || m.top() != modeSelection {
		t.Fatalf("someone else's newest: editing %v, mode %v", m.editing(), m.top())
	}
	// Your newest is ada's, under bob's.
	m, _, _ = upShell(true, bobRec, adaRec)
	keys(m, "up")
	if !m.editing() || m.top() != modeInput || string(m.draft) != adaRec.text {
		t.Fatalf("editing %v, mode %v, draft %q", m.editing(), m.top(), string(m.draft))
	}
	// A tombstone of yours is skipped.
	gone := rec{id: at(4, 14, 30), from: "ada", name: "Ada", extra: map[string]any{"deleted": true}}
	m, _, _ = upShell(true, adaRec, bobRec, gone)
	keys(m, "up")
	if !m.editing() || string(m.draft) != adaRec.text {
		t.Errorf("tombstone: editing %v, draft %q", m.editing(), string(m.draft))
	}
	// An unsent post is newer than any message.
	m, _, _ = upShell(true)
	feed(m, outboxOf(post(1, "waiting", client.Queued)))
	keys(m, "up")
	if m.editing() || string(m.draft) != "waiting" || m.top() != modeInput {
		t.Errorf("unsent: editing %v, draft %q, mode %v", m.editing(), string(m.draft), m.top())
	}
	// Enter saves the edit as the e route does.
	m, _, l := upShell(true, bobRec, adaRec)
	keys(m, "up")
	keys(m, typed(" more")...)
	keys(m, "enter")
	if len(l.calls) != 1 || l.calls[0].text != adaRec.text+" more" {
		t.Errorf("calls %+v", l.calls)
	}
	// After a failed edit it acts as `e edit again`.
	m, s, _ := upShell(true, bobRec, adaRec)
	m.discard = func(i int, key uint64) (client.OutboxEntry, bool) {
		s.discards = append(s.discards, key)
		return saveOf(key, "my failed words", client.Failed), true
	}
	feed(m, outboxOf(failed(saveOf(1, "my failed words", client.Failed), client.Rejected)))
	keys(m, "up")
	if !m.editing() || string(m.draft) != "my failed words" {
		t.Errorf("failed: editing %v, draft %q", m.editing(), string(m.draft))
	}
}

// C14 (B10): Up enters selection mode as now, silently, with no row of
// yours and for each refusal of `e`; with false, and in the EDIT mode, Up
// is as now.
func TestUpEditsLastFallsBack(t *testing.T) {
	embed := adaRec
	embed.id = at(4, 14, 22) // a new message: the shell holds ada's own already
	embed.extra = map[string]any{"body": map[string]any{"text": adaRec.text, "embeds": []any{map[string]any{"embed_id": "embed_1", "kind": "append"}}}}
	for _, tc := range []struct {
		name string
		on   bool
		recs []rec
		prep func(m *Shell)
	}{
		{"no row of yours", true, []rec{bobRec}, nil},
		{"only a tombstone", true, []rec{{id: at(4, 14, 30), from: "ada", name: "Ada", extra: map[string]any{"deleted": true}}, bobRec}, nil},
		{"not connected yet", true, nil, func(m *Shell) { m.servers[0].hasStatusKnown = false }},
		{"no edit", true, nil, func(m *Shell) { m.servers[0].caps = []string{"rooms"} }},
		{"streaming", true, []rec{embed, bobRec}, nil},
		{"pending edit", true, nil, func(m *Shell) { feed(m, outboxOf(saveOf(1, "new words", client.Queued))) }},
		// Your newest row is a posted one the view lacks: `e` offers
		// nothing there, so Up does not reach past it to an older message.
		{"sent row", true, nil, func(m *Shell) {
			feed(m, serverMsg{0, client.OutboxChanged{Confirmed: []client.Confirmed{{Key: 1,
				Post: client.Post{RoomID: "general", Text: "typo here"}, MessageID: strconv.FormatInt(at(4, 14, 40), 10)}}}})
		}},
		{"written post", true, nil, func(m *Shell) {
			feed(m, outboxOf(written(post(1, "sent", client.Sending), paneNow)))
		}},
		// The input's hint is `↑ retry or discard` (outAttention): Up
		// reaches the failed row, as the hint says, and edits nothing.
		{"failed post", true, []rec{bobRec, adaRec}, func(m *Shell) {
			feed(m, outboxOf(failed(post(1, "lost", client.Failed), client.Rejected)))
		}},
		{"failed delete at the bottom", true, []rec{bobRec, adaRec}, func(m *Shell) {
			e := failed(saveOf(1, "", client.Failed), client.Rejected)
			e.Save.Kind, e.Save.Message = client.SaveDelete, 999
			feed(m, outboxOf(e))
		}},
		{"off", false, []rec{bobRec, adaRec}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, l := upShell(tc.on, tc.recs...)
			if tc.prep != nil {
				tc.prep(m)
			}
			note := noteText(m)
			keys(m, "up")
			if m.editing() || m.top() != modeSelection || noteText(m) != note || len(l.calls) != 0 {
				t.Errorf("editing %v, mode %v, note %q", m.editing(), m.top(), noteText(m))
			}
		})
	}
	// In the EDIT mode with an emptied input, Up stays as now: no new edit,
	// the edit is still the first message's.
	m, _, _ := upShell(true, bobRec, adaRec)
	keys(m, "up")
	if !m.editing() {
		t.Fatal("no edit")
	}
	base := m.edit.base.ID
	m.draft, m.back = nil, 0
	keys(m, "up")
	if m.edit != nil && m.edit.base.ID != base {
		t.Errorf("edit moved to %v", m.edit.base.ID)
	}
}
