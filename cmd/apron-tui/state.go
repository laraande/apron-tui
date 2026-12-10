package main

import (
	"errors"
	"sync"
	"time"

	"github.com/laraande/apron-tui/internal/persist"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// uiState is a server's state.json for the UI (docs/DESIGN.md §6.2;
// slice M2.2f3): the room current in the last run, and each room's read
// cursor, by user_id. Checkpoints are carried through unchanged: the UI
// saves none before M3. It writes at most every saveEvery, and on exit
// (Close), under state.lock: one UI process per server saves. The UI's
// calls only change the file in memory: each write runs on a timer's
// goroutine, as an fsync can take long on the Pi's SD card (found by the
// code review).
type uiState struct {
	mu       sync.Mutex
	addr     string // the server's address, for the line on a failed Close
	pos      *persist.Positions
	lockPath string
	lock     *persist.FileLock // nil: nothing is saved
	dirty    bool
	last     time.Time
	timer    *time.Timer
	writing  sync.WaitGroup // the write in progress, if any
	closed   bool           // Close began: no timer writes
	inFlight bool           // a write runs; the next waits for it
	now      func() time.Time
	write    func(path string, b []byte) error
}

// openState opens server addr's state.json in the state directory sd. A
// non-empty note says why it is not used or not saved; st is nil when it
// is not used.
func openState(sd, addr string) (st *uiState, note string) {
	dir, err := persist.EnsureServerDir(sd, addr)
	if err != nil {
		return nil, "the state of this server cannot be saved: " + err.Error()
	}
	st = &uiState{addr: addr, lockPath: persist.StateLock(dir), now: time.Now, write: persist.WritePrivate}
	lock, ok, err := persist.TryLock(st.lockPath)
	if err != nil {
		return nil, "the state of this server cannot be saved: " + err.Error()
	}
	if !ok {
		// docs/DESIGN.md §6.2: one writer per file.
		note = "another apron-tui runs for this server; this one saves no state (the room you are in, where you read to)"
	}
	pos, _, err := persist.LoadPositions(persist.StateFile(dir), addr)
	if err != nil {
		if lock != nil {
			lock.Unlock()
		}
		if errors.Is(err, persist.ErrNewerPositions) {
			// docs/DESIGN.md §7.7: neither used nor written.
			return nil, "state.json of this server was written by a newer apron-tui; it is not used or saved (update apron-tui to use it)"
		}
		return nil, "the state of this server cannot be read: " + err.Error()
	}
	st.pos = pos
	if ok {
		st.lock = lock
	}
	return st, note
}

// ActiveRoom implements ui.State.
func (s *uiState) ActiveRoom(user string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if room := s.pos.ActiveRoom(user); proto.ValidOpaqueID(room) {
		return room
	}
	return ""
}

// Reads implements ui.State. A value that is not a log_id is no cursor.
func (s *uiState) Reads(user string) map[string]store.LogID {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]store.LogID{}
	for room, p := range s.pos.Rooms(user) {
		if r, err := proto.ParseLogID(p.Read); err == nil && r > 0 && proto.ValidOpaqueID(room) {
			out[room] = r
		}
	}
	return out
}

// SetActiveRoom implements ui.State.
func (s *uiState) SetActiveRoom(user, room string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lock == nil || s.pos.ActiveRoom(user) == room {
		return
	}
	s.pos.SetActiveRoom(user, room)
	s.changed()
}

// SetRead implements ui.State; r 0 forgets the room's cursor.
func (s *uiState) SetRead(user, room string, r store.LogID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := ""
	if r > 0 {
		v = r.String()
	}
	if s.lock == nil || s.pos.Rooms(user)[room].Read == v {
		return
	}
	s.pos.SetRead(user, room, v)
	s.changed()
}

// changed marks the file dirty, and has a timer write it once saveEvery
// has passed since the last write, at once if it has. s.mu is held.
func (s *uiState) changed() {
	s.dirty = true
	s.schedule()
}

// schedule has a timer write the file once saveEvery has passed since the
// last write, unless one is set, or a write runs: that one schedules the
// next at its end, so that writes never overlap and an older snapshot
// never lands after a newer one (found by the re-check of the review
// fixes). s.mu is held.
func (s *uiState) schedule() {
	if s.timer == nil && !s.inFlight && !s.closed {
		s.timer = time.AfterFunc(max(saveEvery-s.now().Sub(s.last), 0), s.flush)
	}
}

// flush writes the file when it changed, on the timer's goroutine: the
// file is copied under s.mu and written without it.
func (s *uiState) flush() {
	s.mu.Lock()
	s.timer = nil
	if s.closed {
		s.mu.Unlock()
		return
	}
	path, b, ok := s.take()
	if ok {
		s.writing.Add(1)
		s.inFlight = true
	}
	s.mu.Unlock()
	if !ok {
		return
	}
	defer s.writing.Done()
	err := s.write(path, b)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inFlight = false
	if err != nil {
		// Tried again at the next change: losing the file costs a
		// divider, never a message (docs/DESIGN.md §7.7).
		s.dirty = true
		return
	}
	if s.dirty {
		s.schedule() // what changed during the write
	}
}

// take is what to write, if anything changed: ok is false with nothing
// to write. A lock file that went, as with a logout, stops the saving:
// another process may own the new file. s.mu is held.
func (s *uiState) take() (path string, b []byte, ok bool) {
	if s.lock == nil || !s.dirty {
		return "", nil, false
	}
	s.last = s.now()
	if !s.lock.Holds(s.lockPath) {
		s.release()
		return "", nil, false
	}
	path, b, err := s.pos.Snapshot()
	if err != nil {
		return "", nil, false
	}
	s.dirty = false
	return path, b, true
}

// release stops saving and lets the lock go. s.mu is held.
func (s *uiState) release() {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if s.lock != nil {
		s.lock.Unlock()
		s.lock = nil
	}
}

// Close writes what changed and lets the lock go (docs/DESIGN.md §6.2: on
// exit), after a write in progress. It returns the final write's error: nil
// when nothing changed, when this process saves nothing (no lock), and
// when the lock went (a logout), none of which is a failure.
func (s *uiState) Close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.writing.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	var err error
	if path, b, ok := s.take(); ok {
		err = s.write(path, b)
	}
	s.release()
	return err
}
