package ui

import (
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/notify"
	"github.com/laraande/apron-tui/internal/store"
)

// The bell (docs/DESIGN.md §8.11; slice M2.2f2): a session says what
// triggers a message matches (client.Notify); the shell rings when one is
// among those the user chose (config.toml's notify_about, as the web
// client's "Notify me about"; in a muted room only mentions), unless that
// room is in view, at most once a room in 10 s and once a second overall,
// and only with "bell" in config.toml's notify (Options.Bell).

// DefaultNotifyAbout is the triggers that ring until the user chooses:
// mentions, replies, and private rooms, as the web client
// (notify-scopes.ts).
const DefaultNotifyAbout = client.WhyMention | client.WhyReply | client.WhyPrivate

// bellEvent decides whether a Notify rings.
func (m *Shell) bellEvent(i int, ev client.Notify) {
	if !m.opts.Bell {
		return
	}
	if ev.Why&m.triggers(ev.Muted) == 0 {
		return
	}
	ref := roomRef{i, ev.RoomID}
	if ref == m.cur && m.inView() && !m.editedOffScreen(ev.Edited) {
		// In view: it is being read. While the terminal is not attended
		// no room is in view, and the room on screen rings too (D§4.5).
		// An edited mention off screen rings all the same (the user's
		// decision in the M2.2f2 review).
		return
	}
	if m.bells.Allow(strconv.Itoa(i)+"\x00"+ev.RoomID, m.clock()) {
		m.ring = true
	}
}

// triggers is what rings, and sends a banner: the triggers of notify_about,
// in a muted room only mentions (§4.5.3's suggested convention; the web
// client's inMutedRoom).
func (m *Shell) triggers(muted bool) client.NotifyWhy {
	about := m.opts.NotifyAbout
	if about == 0 {
		about = DefaultNotifyAbout
	}
	if muted {
		about &= client.WhyMention
	}
	return about
}

// bell is the ring this update owes, if any.
func (m *Shell) bell() tea.Cmd {
	if !m.ring {
		return nil
	}
	m.ring = false
	m.rang++
	return tea.Raw(notify.Bell)
}

// editedOffScreen reports whether message id, which an edit made mention
// you, is not drawn in the current room's pane; false for id 0.
func (m *Shell) editedOffScreen(id store.LogID) bool {
	if id == 0 {
		return false
	}
	k := messageAt(m.items(), id)
	return k < 0 || !m.drawn(k)
}
