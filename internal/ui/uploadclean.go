package ui

import (
	"slices"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/store"
)

// The cleanup of a message that a file's write left empty (docs/DESIGN.md
// §8.7, "Sending a file", step 9; slice M4.2a8, docs/briefs/M4.2a8.md). The
// session offers the deletions that are due; the shell alone knows which
// messages are being edited, so it asks for each.

// askEmptied asks for the deletions that are due, but for a message you are
// editing, also with the edit left open in another room: that one is asked
// for once the edit is closed (B9).
func (m *Shell) askEmptied() {
	for i := range m.servers {
		s := &m.servers[i]
		var left []client.Due
		for _, d := range s.due {
			if m.editingMessage(i, d.Message) {
				left = append(left, d)
				continue
			}
			var e client.OutboxEntry
			var ok bool
			switch {
			case m.deleteEmptied != nil:
				e, ok = m.deleteEmptied(i, d.Key)
			case s.session != nil:
				e, ok = s.session.DeleteEmptied(d.Key)
			}
			// Its row at once, so that `d` and `e` on the message find it.
			if ok {
				s.outbox = append(slices.Clone(s.outbox), e)
			}
		}
		s.due = left
	}
}

// editingMessage reports an edit of message id of server i, open or left
// open in another room's draft.
func (m *Shell) editingMessage(i int, id store.LogID) bool {
	of := func(e *editDraft) bool { return e != nil && !e.thread && e.base.ID == id }
	if m.draftAt.srv == i && of(m.edit) {
		return true
	}
	for ref, d := range m.drafts {
		if ref.srv == i && of(d.edit) {
			return true
		}
	}
	return false
}

// isCleanup reports the deletion of a message left empty, which the client
// asks for by itself: it is counted and named nowhere (B10).
func isCleanup(e client.OutboxEntry) bool { return e.Save != nil && e.Save.Cleanup }
