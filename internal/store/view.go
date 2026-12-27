package store

import (
	"cmp"
	"slices"
)

// Mode is the display mode of a room's pane (docs/DESIGN.md §4.4). A room is
// always in exactly one.
type Mode int

const (
	// Direct: no segment and not tracked. Every delivered message homed in
	// the room is shown: session-only scrollback.
	Direct Mode = iota
	// Loading: tracked, with no segment yet, and no failed recovery.
	Loading
	// Covered: at least one segment, and the last recovery did not fail.
	Covered
	// Failed: the last recovery failed, and the room is tracked or has a
	// segment. Covered rows plus every delivered message above C, under a
	// failure row at C. A failed room that is untracked with its segments
	// kept (history gone, no longer listed) stays Failed: its failure row
	// is the only mark of the hole above C (slice M2.4c B1).
	Failed
)

// RowKind is the kind of a pane row. Every kind but RowMessage is a local
// row: never in the store, drawn in the apron-tui notice style.
type RowKind int

const (
	RowMessage   RowKind = iota
	RowGap               // between two segments: From..To not loaded
	RowOlder             // above the oldest segment: scroll up to load
	RowStart             // the oldest segment reached the floor
	RowDiscarded         // the room was cleared for a moved floor
	RowFailure           // failed mode: at C (From), or at the top (From == 0)
	RowNoHistory         // a room not tracked: a reconnect without history
	// RowRemoved stands for Count messages of an account the server
	// removed, where they were (ForgetUser, N74).
	RowRemoved
	// RowMemory: a room in direct mode was trimmed for memory; what went
	// cannot be loaded again (docs/DESIGN.md §4.4, §4.6, N92).
	RowMemory
	// RowNoHistoryTop: the top of a room in direct mode on a server
	// without history, unless RowMemory is there (the M2.2e mockup).
	RowNoHistoryTop
)

// Row is one row of a pane. Msg.Raw shares the store's bytes: read only.
type Row struct {
	Kind RowKind
	Msg  Message // RowMessage
	// Earlier marks a message shown only because its snapshot's log_id lies
	// in a segment: its neighbours in time are not loaded ("↑ earlier
	// message").
	Earlier bool
	// From, To: RowGap, the range not loaded. RowFailure: From is C, or 0
	// when the room has no tip (the row is then at the top).
	From, To LogID
	// Loadable is true on RowGap, RowOlder and RowFailure when the room is
	// tracked; when history went away the gap and older rows read "not
	// available", and the failure row offers no retry (docs/DESIGN.md
	// §4.4).
	Loadable bool
	// Count is RowRemoved's number of messages.
	Count int
	key   rowKey
}

// rowKey orders rows: by position on the log clock, then rank. Messages
// sort by message_id (rank 1, N36); a local row at position p sits after
// the message with id p (rank 2) (§2.1: both are times on one clock). The
// older and start rows are {0, 0}: above everything.
type rowKey struct {
	pos  LogID
	rank int
}

type modeState struct {
	tracked, failed bool
	marks           []Row // RowDiscarded, RowNoHistory and RowRemoved, with their keys
	// memory: eviction trimmed the room while it had no segment (RowMemory).
	memory bool
	// missing: messages may be missing after missingAfter (F2): set by a
	// reconnect without history and by eviction of a direct room, cleared
	// by a completed recovery (ClearMissing), ResetRoom and dropRoom. It is
	// what the counts' lower bound asks (MissingAfter); the row and the
	// memory flag are display only.
	missing      bool
	missingAfter LogID
}

const maxMarks = 32

// SetTracked records whether a room is tracked: the server has history and
// the room is joined (or a joined thread that was opened), or is open to
// read without joining (docs/DESIGN.md §6.3). The session owns it: it clears it when the room is left or history
// goes away (§5.6). A room that becomes tracked drops its no-history
// marks: the recovery that follows loads what they stood for, or marks what
// is missing with its own rows (slice M2.4c B11).
func (s *Store) SetTracked(roomID string, tracked bool) {
	if r := s.rooms[roomID]; r != nil || tracked {
		r := s.room(roomID)
		r.mode.tracked = tracked
		if tracked {
			r.dropMarks(func(m Row) bool { return m.Kind == RowNoHistory })
		}
	}
	if !tracked {
		s.roomsStuck = 0 // the room may go now
	}
}

// SetFailed records whether the room's last recovery failed
// (docs/DESIGN.md §6.5). A completed recovery clears it, and so does
// ResetRoom.
func (s *Store) SetFailed(roomID string, failed bool) {
	if r := s.rooms[roomID]; r != nil || failed {
		s.room(roomID).mode.failed = failed
	}
}

// MarkDiscarded puts the "discarded" row just above the room's floor, where
// the room was cleared for a moved floor (docs/DESIGN.md §6.5). A room has
// one: an earlier one, at an older floor, goes.
func (s *Store) MarkDiscarded(roomID string) {
	r := s.room(roomID)
	r.dropMarks(func(m Row) bool { return m.Kind == RowDiscarded })
	r.addMark(Row{Kind: RowDiscarded, key: rowKey{max(r.floor, 1) - 1, 2}})
}

// MarkNoHistory adds the "no history" row after the newest message the
// room shows, at a reconnect on a server without history (docs/DESIGN.md §4.4).
// The row sits at least at the top of the room's tip: a message there that
// moved out or was forgotten was still reached, and the row still draws
// after every message the room held at the reconnect. The counts do not ask
// the row: MarkNoHistory also sets the room's position of missing messages
// (MissingAfter).
func (s *Store) MarkNoHistory(roomID string) {
	var newest LogID
	for id, m := range s.homed[roomID] {
		if m.Delivered {
			newest = max(newest, id)
		}
	}
	r := s.room(roomID)
	r.markMissing() // F2, N154: the counts ask the position reached, not the row
	if len(r.cov) > 0 {
		newest = max(newest, r.cov[len(r.cov)-1].Hi)
	}
	k := rowKey{newest, 2}
	if slices.ContainsFunc(r.mode.marks, func(m Row) bool { return m.Kind == RowNoHistory && m.key == k }) {
		return // nothing arrived since the last reconnect
	}
	r.addMark(Row{Kind: RowNoHistory, key: k})
}

func (r *room) dropMarks(drop func(Row) bool) {
	r.mode.marks = slices.DeleteFunc(r.mode.marks, drop)
}

// trimMarks drops the marks whose position Trim(x) cut: a no-history row
// after a message below x, and a discarded row below x-1 (the one at x-1 is
// the row for a floor at x).
func (r *room) trimMarks(x LogID) {
	r.dropMarks(func(m Row) bool {
		return m.key.pos < x && (m.Kind != RowDiscarded || m.key.pos+1 < x)
	})
}

func (r *room) addMark(row Row) {
	r.mode.marks = append(r.mode.marks, row)
	if len(r.mode.marks) <= maxMarks {
		return
	}
	// Past the bound the oldest mark of the most numerous kind goes, so
	// many of one kind (a removed account's runs) never push out another
	// (the discarded row; the M2.2e reviews). A removed row's count goes
	// to the next one, so no message leaves without a trace (N74).
	n := map[RowKind]int{}
	most := row.Kind
	for _, m := range r.mode.marks {
		n[m.Kind]++
		if n[m.Kind] > n[most] {
			most = m.Kind
		}
	}
	i := slices.IndexFunc(r.mode.marks, func(m Row) bool { return m.Kind == most })
	if most == RowRemoved {
		j := i + 1 + slices.IndexFunc(r.mode.marks[i+1:], func(m Row) bool { return m.Kind == RowRemoved })
		r.mode.marks[j].Count += r.mode.marks[i].Count
	}
	r.mode.marks = slices.Delete(r.mode.marks, i, i+1)
}

// Mode returns the display mode of a room. A failed room stays Failed once
// untracked while it has a segment (slice M2.4c B1); with none it is
// Direct.
func (s *Store) Mode(roomID string) Mode {
	r := s.rooms[roomID]
	switch {
	case r == nil || !r.mode.tracked && len(r.cov) == 0:
		return Direct
	case r.mode.failed:
		return Failed
	case len(r.cov) == 0:
		return Loading
	default:
		return Covered
	}
}

// View returns a room's display mode and the rows of its pane, in order
// (docs/DESIGN.md §4.4). Only delivered messages are rows (N25).
func (s *Store) View(roomID string) (Mode, []Row) {
	mode := s.Mode(roomID)
	if mode == Loading {
		return mode, nil
	}
	r := s.rooms[roomID]
	var cov coverage
	var c LogID
	if r != nil {
		cov = r.cov
	}
	if len(cov) > 0 {
		c = cov[len(cov)-1].Hi
	}
	var rows []Row
	for id, m := range s.homed[roomID] {
		if !m.Delivered {
			continue
		}
		show, earlier := true, false
		if mode != Direct && len(cov) > 0 {
			byID, byLog := cov.holds(id), cov.holds(m.Log)
			// Failed mode also shows every delivered message above C: the
			// open tip already holds them (Lo <= C+1).
			show = byID || byLog
			earlier = !byID
		}
		if show {
			rows = append(rows, Row{Kind: RowMessage, Msg: *m, Earlier: earlier, key: rowKey{id, 1}})
		}
	}
	if r != nil {
		for _, m := range r.mode.marks {
			// The no-history row shows in a room that is not tracked, in
			// any mode (docs/DESIGN.md §4.4, slice M2.4c B3): a tracked one
			// recovers what it stood for.
			if m.Kind != RowNoHistory || !r.mode.tracked {
				rows = append(rows, m)
			}
		}
	}
	if mode == Failed {
		rows = append(rows, Row{Kind: RowFailure, From: c, Loadable: r.mode.tracked, key: rowKey{c, 2}})
	}
	if mode == Direct && r != nil && r.mode.memory {
		rows = append(rows, Row{Kind: RowMemory})
	} else if mode == Direct && !s.cfg.History {
		rows = append(rows, Row{Kind: RowNoHistoryTop})
	}
	for i := 1; i < len(cov); i++ {
		a, b := cov[i-1], cov[i]
		rows = append(rows, Row{Kind: RowGap, From: a.Hi + 1, To: b.Lo - 1, Loadable: r.mode.tracked, key: rowKey{a.Hi, 2}})
	}
	if len(cov) > 0 {
		// Nothing lies below the floor, or below the first log_id, 1.
		if cov[0].Lo <= max(r.floor, 1) {
			rows = append(rows, Row{Kind: RowStart})
		} else {
			rows = append(rows, Row{Kind: RowOlder, Loadable: r.mode.tracked})
		}
	}
	slices.SortStableFunc(rows, func(a, b Row) int {
		return cmp.Or(cmp.Compare(a.key.pos, b.key.pos), cmp.Compare(a.key.rank, b.key.rank))
	})
	// With the start row at the top, the discarded row goes above it:
	// "earlier messages are no longer kept", then "start of the history
	// the server keeps" (found in the M2.2e hand check). Both take the
	// top's key, above a message shown by an earlier message_id.
	if len(rows) > 1 && rows[0].Kind == RowStart {
		var top []Row
		for _, x := range rows {
			if x.Kind == RowDiscarded {
				x.key = rows[0].key
				top = append(top, x)
			}
		}
		if len(top) > 0 {
			rows = slices.DeleteFunc(rows, func(x Row) bool { return x.Kind == RowDiscarded })
			rows = append(top, rows...)
		}
	}
	return mode, rows
}

// HasRow reports whether View(roomID) has a row for message id, a
// tombstone too, without building the view.
func (s *Store) HasRow(roomID string, id LogID) bool {
	mode := s.Mode(roomID)
	m := s.msgs[id]
	// Only delivered messages are rows (N25).
	if mode == Loading || m == nil || !m.Delivered || m.RoomID != roomID {
		return false
	}
	r := s.rooms[roomID]
	return mode == Direct || r == nil || len(r.cov) == 0 || r.cov.holds(id) || r.cov.holds(m.Log)
}

// closedHolds reports whether l lies in a segment, the tip ending at C.
func (c coverage) closedHolds(l LogID) bool {
	for _, g := range c {
		if l >= g.Lo && l <= g.Hi {
			return true
		}
	}
	return false
}

// holds reports whether l lies in a segment. The tip has no upper end: live
// records and recovery pages show as they arrive (docs/DESIGN.md §4.4).
func (c coverage) holds(l LogID) bool {
	for i, g := range c {
		if l >= g.Lo && (l <= g.Hi || i == len(c)-1) {
			return true
		}
	}
	return false
}

// markMissing sets the room's position of missing messages to the newest
// position it reached (MarkNoHistory: a reconnect without history or
// without rooms; eviction of a direct room), and no lower than the top of
// its tip, the checkpoint C (§4.3.5 step 4), which the room reached though
// no record there may have come in this run (N154: a tip seeded at a saved
// checkpoint). A later call never lowers it.
func (r *room) markMissing() {
	p := r.reached
	if len(r.cov) > 0 {
		p = max(p, r.cov[len(r.cov)-1].Hi)
	}
	r.mode.missingAfter = max(r.mode.missingAfter, p)
	r.mode.missing = true
}

// ClearMissing forgets the room's position of missing messages: its
// recovery completed and loaded them, and queued no other for a newer
// head. SetTracked, Cover, a failed recovery and a page load leave it.
func (s *Store) ClearMissing(roomID string) {
	if r := s.rooms[roomID]; r != nil {
		r.mode.missing, r.mode.missingAfter = false, 0
	}
}

// MissingAfter reports whether messages may be missing from the room after
// r: r is at or below its position of missing messages (MarkNoHistory, or
// eviction of a direct room). The counts at r are then a lower bound.
func (s *Store) MissingAfter(roomID string, r LogID) bool {
	rm := s.rooms[roomID]
	return rm != nil && rm.mode.missing && r <= rm.mode.missingAfter
}
