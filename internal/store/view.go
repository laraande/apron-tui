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
	// Failed: tracked, and the last recovery failed. Covered rows plus every
	// delivered message above C, under a failure row at C.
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
	RowNoHistory         // direct mode: a reconnect without history
)

// Row is one row of a pane.
type Row struct {
	Kind RowKind
	Msg  Message // RowMessage
	// Earlier marks a message shown only because its snapshot's log_id lies
	// in a segment: its neighbours in time are not loaded ("↑ earlier
	// message").
	Earlier  bool
	From, To LogID // RowGap: the range not loaded; RowFailure: C
	key      rowKey
}

// rowKey orders rows: by position on the log clock, then rank. Messages
// sort by message_id (rank 1); a local row at position p sits after the
// message with id p (rank 2) (§2.1: both are times on one clock).
type rowKey struct {
	pos  LogID
	rank int
}

type modeState struct {
	tracked, failed bool
	marks           []Row // RowDiscarded and RowNoHistory, with their keys
}

const maxMarks = 32

// SetTracked records whether a room is tracked: the server has history and
// the room is joined (or a joined thread that was opened) (docs/DESIGN.md §6.3).
func (s *Store) SetTracked(roomID string, tracked bool) { s.room(roomID).mode.tracked = tracked }

// SetFailed records whether the room's last recovery failed
// (docs/DESIGN.md §6.5). A completed recovery clears it.
func (s *Store) SetFailed(roomID string, failed bool) { s.room(roomID).mode.failed = failed }

// MarkDiscarded adds the "discarded" row just above the room's floor, where
// the room was cleared for a moved floor (docs/DESIGN.md §6.5).
func (s *Store) MarkDiscarded(roomID string) {
	r := s.room(roomID)
	r.addMark(Row{Kind: RowDiscarded, key: rowKey{max(r.floor, 1) - 1, 2}})
}

// MarkNoHistory adds the "no history" row after the newest message the
// room shows, at a reconnect on a server without history (docs/DESIGN.md §4.4).
func (s *Store) MarkNoHistory(roomID string) {
	var newest LogID
	for id, m := range s.homed[roomID] {
		if m.Delivered {
			newest = max(newest, id)
		}
	}
	s.room(roomID).addMark(Row{Kind: RowNoHistory, key: rowKey{newest, 2}})
}

func (r *room) addMark(row Row) {
	r.mode.marks = append(r.mode.marks, row)
	if len(r.mode.marks) > maxMarks {
		r.mode.marks = r.mode.marks[1:]
	}
}

// Mode returns the display mode of a room.
func (s *Store) Mode(roomID string) Mode {
	r := s.rooms[roomID]
	switch {
	case r == nil || !r.mode.tracked && len(r.cov) == 0:
		return Direct
	case r.mode.tracked && r.mode.failed:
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
		rows = append(rows, r.mode.marks...)
	}
	if mode == Failed {
		rows = append(rows, Row{Kind: RowFailure, From: c, key: rowKey{c, 2}})
	}
	for i := 1; i < len(cov); i++ {
		a, b := cov[i-1], cov[i]
		rows = append(rows, Row{Kind: RowGap, From: a.Hi + 1, To: b.Lo - 1, key: rowKey{a.Hi, 2}})
	}
	if len(cov) > 0 {
		if r.floor != 0 && cov[0].Lo <= r.floor {
			rows = append(rows, Row{Kind: RowStart})
		} else {
			rows = append(rows, Row{Kind: RowOlder})
		}
	}
	slices.SortStableFunc(rows, func(a, b Row) int {
		return cmp.Or(cmp.Compare(a.key.pos, b.key.pos), cmp.Compare(a.key.rank, b.key.rank))
	})
	return mode, rows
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
