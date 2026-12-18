package client

import (
	"maps"
	"slices"

	"github.com/laraande/apron-tui/internal/store"
)

// A joined thread's position T, and the "changed" mark (docs/DESIGN.md
// §6.4 "Threads", §8.4; slice M3.1a, B3 to B5). Thread messages cause no
// room_update (spec 4.2.3), so a thread that is not opened has only
// three signals of news: the latest_log_id of its room record (a listing,
// a join, an updated), and the log_id of a live record that is not your
// own message. The session keeps the newest of them, and of your own
// messages (ownThreadPos), and compares it with the thread's saved T. Opened threads are tracked, and their T
// follows the tip (moved).

// ThreadChanged says that a joined thread that is not open has, or no
// longer has, news since its saved position T: the sidebar's ◦ mark
// (docs/DESIGN.md §8.4, M3.1a B3). It is sent when the mark appears and
// when it goes (the thread was opened, marked read, left, or the server
// lost history or rooms); a thread without it has never had one sent.
type ThreadChanged struct {
	RoomID  string
	Changed bool
}

func (ThreadChanged) event() {}

// noteThreadPos notes lg as a position of the thread room, from a room
// record's latest_log_id, a live record that is not your own message, or
// your own (ownThreadPos).
// Only threads are kept (bounded by the rooms the store holds,
// docs/DESIGN.md §4.6): the entry goes with the room (forgetCheckpoint,
// syncThreads).
func (st *sessionState) noteThreadPos(room string, lg store.LogID) {
	if lg <= 0 || room == "" || st.store == nil || st.parent(room) == "" {
		return
	}
	if st.threadNewest == nil {
		st.threadNewest = map[string]store.LogID{}
	}
	st.threadNewest[room] = max(st.threadNewest[room], lg)
}

// headThreadPos notes lg, the latest_log_id of a room record of the
// thread room (noteThreadPos). In a listing or a join (greatest, true) it
// is the log's greatest log_id (§4.2.1), so a head below the saved T means
// the log started over (N3; the reset check of docs/DESIGN.md §6.2), also
// within the process, whatever was seen before: T is forgotten, and the
// new log's position is taken as T again (B4). An opened or tracked
// thread's restart is found by its recovery (restartRead), not here. In an
// updated (§4.2.3) latest_log_id is only from its last record change, so T
// stays. Found by the second code review and the re-check of its fixes.
func (st *sessionState) headThreadPos(room string, lg store.LogID, greatest bool) {
	if t := st.savedCP(room); greatest && lg > 0 && lg < t && st.parent(room) != "" && !st.opened[room] && st.tracks[room] == nil {
		st.forgetCheckpoint(room)
	}
	st.noteThreadPos(room, lg)
}

// ownThreadPos is your own message at lg in the thread room, from this
// or another client of yours (B3: no news). It is noted as a position,
// so that a mark read moves T past it; that sets no mark the thread does
// not already have, since T moves to it when nothing unseen lies before
// it. Then the next listing, whose latest_log_id is lg, does not mark
// the thread (found by the code and spec reviews of M3.1a, and the
// re-check of the fixes). An opened thread's T follows its tip (moved).
func (st *sessionState) ownThreadPos(room string, lg store.LogID) {
	if lg <= 0 || room == "" || st.store == nil || st.parent(room) == "" || st.opened[room] || st.tracks[room] != nil {
		return
	}
	newest, t := st.threadNewest[room], st.savedCP(room)
	st.noteThreadPos(room, lg)
	if t != 0 && newest > t {
		return // news before it: the mark stays
	}
	st.saveCheckpoint(room, max(lg, newest, t))
}

// syncThreads decides each joined thread's mark, saves the T of a thread
// that has none yet (B4: its newest known position when first seen), and
// sends ThreadChanged for each mark that changed. It runs with the unread
// counts (syncUnread).
func (st *sessionState) syncThreads(emit func(Event)) {
	if st.store == nil {
		return
	}
	now := map[string]bool{}
	// B6: nothing without history or rooms; and not while the rooms
	// listed are the previous account's.
	if !st.noRooms && !st.noHistory && !st.unlisted && st.userID != "" {
		joined := map[string]bool{}
		for _, room := range st.store.RoomIDs(true) {
			joined[room] = true
		}
		for room := range st.threadNewest {
			if !joined[room] {
				delete(st.threadNewest, room) // left, or evicted
			}
		}
		for _, room := range slices.Sorted(maps.Keys(st.threadNewest)) {
			newest, t := st.threadNewest[room], st.savedCP(room)
			switch {
			case st.parent(room) == "":
			case st.opened[room] || st.tracks[room] != nil:
				// B3, B5: an opened thread is tracked, its T follows its
				// tip (moved), never a head its recovery has not reached
				// (I3), and it has no mark.
			case t == 0:
				st.saveCheckpoint(room, newest) // B4 (N140)
			case newest > t:
				now[room] = true
			}
		}
	}
	for _, room := range slices.Sorted(maps.Keys(st.threadSent)) {
		if !now[room] {
			delete(st.threadSent, room)
			st.side.threadChanged(room, false)
			st.side.send(emit)
			emit(ThreadChanged{RoomID: room})
		}
	}
	for _, room := range slices.Sorted(maps.Keys(now)) {
		if !st.threadSent[room] {
			if st.threadSent == nil {
				st.threadSent = map[string]bool{}
			}
			st.threadSent[room] = true
			st.side.threadChanged(room, true)
			st.side.send(emit)
			emit(ThreadChanged{RoomID: room, Changed: true})
		}
	}
}

// markThreads is a mark read (MarkRead) over the thread room, or with all
// over every thread marked changed: T moves to the thread's newest known
// position and is saved (B5). The mark goes with the next syncThreads.
// It reports the threads whose mark it clears, which count in Marked as
// rooms that showed a mark (found by the code review). An opened thread is
// left to its tip (moved): its newest known position may be a head its
// recovery has not reached (I3; found by the second code review).
func (st *sessionState) markThreads(room string, all bool) []string {
	rooms := []string{room}
	if all {
		rooms = slices.Sorted(maps.Keys(st.threadSent))
	}
	var cleared []string
	for _, r := range rooms {
		if st.opened[r] || st.tracks[r] != nil {
			continue
		}
		if newest := st.threadNewest[r]; newest > st.savedCP(r) {
			st.saveCheckpoint(r, newest)
		}
		if st.threadSent[r] && st.threadNewest[r] <= st.savedCP(r) {
			cleared = append(cleared, r)
		}
	}
	return cleared
}
