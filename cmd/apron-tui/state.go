package main

import (
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/laraande/apron-tui/internal/persist"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// uiState is a server's state.json for the UI (docs/DESIGN.md §6.2): the
// room current in the last run, which the UI saves (ui.State), and each
// room's read cursor and checkpoint, which the session saves
// (client.Saved), by user_id. It writes at most every saveEvery, and on
// exit (Close), under state.lock: one UI process per server saves. The
// calls only change the file in memory: each write runs on a timer's
// goroutine, as an fsync can take long on the Pi's SD card (found by the
// code review). A process that saves nothing (no lock) still keeps the
// read cursors and checkpoints it is given in memory, for the session to
// read back in this run, and writes none.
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
	o, lockErr, readErr := persist.OpenPositions(sd, addr, "")
	if lockErr != nil {
		return nil, "the state of this server cannot be saved: " + lockErr.Error()
	}
	if o.Busy {
		// docs/DESIGN.md §6.2: one writer per file.
		note = "another apron-tui runs for this server; this one saves no state (the room you are in, where you read to)"
	}
	if errors.Is(readErr, persist.ErrNewerPositions) {
		// docs/DESIGN.md §7.7: neither used nor written.
		return nil, "state.json of this server was written by a newer apron-tui; it is not used or saved (update apron-tui to use it)"
	} else if readErr != nil {
		return nil, "the state of this server cannot be read: " + readErr.Error()
	}
	return &uiState{addr: addr, pos: o.Positions, lockPath: o.LockPath, lock: o.Lock, now: time.Now, write: persist.WritePrivate}, note
}

// laterSaved is the saved state of a session made before its server's
// state.json is opened (uiServer), which it forwards to once open:
// nothing is saved or read before. The session runs only after.
type laterSaved struct{ st atomic.Pointer[uiState] }

func (l *laterSaved) Reads(user string) map[string]store.LogID {
	if st := l.st.Load(); st != nil {
		return st.Reads(user)
	}
	return nil
}

func (l *laterSaved) Checkpoints(user string) map[string]store.LogID {
	if st := l.st.Load(); st != nil {
		return st.Checkpoints(user)
	}
	return nil
}

func (l *laterSaved) SetRead(user, room string, r store.LogID) {
	if st := l.st.Load(); st != nil {
		st.SetRead(user, room, r)
	}
}

func (l *laterSaved) SetCheckpoint(user, room string, c store.LogID) {
	if st := l.st.Load(); st != nil {
		st.SetCheckpoint(user, room, c)
	}
}

func (l *laterSaved) CopyUser(from, to string) {
	if st := l.st.Load(); st != nil {
		st.CopyUser(from, to)
	}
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

// Reads implements client.Saved. A value that is not a log_id is no cursor.
//
// The session asks for them at each sign-in and change of identity, as
// the signed-in user_id and before it saves anything under it: that user
// is the live one, whose positions a full file keeps longest (N139).
func (s *uiState) Reads(user string) map[string]store.LogID {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pos.SetLive(user)
	out := map[string]store.LogID{}
	for room, p := range s.pos.Rooms(user) {
		if r, err := proto.ParseLogID(p.Read); err == nil && r > 0 && proto.ValidOpaqueID(room) {
			out[room] = r
		}
	}
	return out
}

// Checkpoints implements client.Saved. A value that is not a log_id is no
// checkpoint.
func (s *uiState) Checkpoints(user string) map[string]store.LogID {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]store.LogID{}
	for room, p := range s.pos.Rooms(user) {
		if c, err := proto.ParseLogID(p.Checkpoint); err == nil && c > 0 && proto.ValidOpaqueID(room) {
			out[room] = c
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

// SetRead implements client.Saved; r 0 forgets the room's cursor.
func (s *uiState) SetRead(user, room string, r store.LogID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := idString(r)
	if s.pos.Rooms(user)[room].Read == v {
		return
	}
	s.pos.SetRead(user, room, v)
	s.changed()
}

// SetCheckpoint implements client.Saved; c 0 forgets the room's
// checkpoint, and its read cursor stays.
func (s *uiState) SetCheckpoint(user, room string, c store.LogID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := idString(c)
	if s.pos.Rooms(user)[room].Checkpoint == v {
		return
	}
	s.pos.SetCheckpoint(user, room, v)
	s.changed()
}

// CopyUser implements client.Saved: docs/DESIGN.md §5.7 step 1 (N70), the
// same account under a new user_id takes the old one's entry (its rooms'
// read cursors and checkpoints, and its room current) when it has none.
func (s *uiState) CopyUser(from, to string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if from == "" || to == "" || from == to {
		return
	}
	// N139: to is the live user from now on. Said before the copy is
	// written: a write can come before the session's Reads(to).
	s.pos.SetLive(to)
	if len(s.pos.Rooms(to)) > 0 || s.pos.ActiveRoom(to) != "" {
		return
	}
	rooms := s.pos.Rooms(from)
	a := s.pos.ActiveRoom(from)
	if len(rooms) == 0 && a == "" {
		return
	}
	for room, p := range rooms {
		s.pos.SetRead(to, room, p.Read)
		s.pos.SetCheckpoint(to, room, p.Checkpoint)
	}
	if a != "" && s.lock != nil {
		// As SetActiveRoom: kept in memory only by a process that saves.
		s.pos.SetActiveRoom(to, a)
	}
	s.changed()
}

// idString is id as a file value: "" for 0, which forgets it.
func idString(id store.LogID) string {
	if id > 0 {
		return id.String()
	}
	return ""
}

// changed marks the file dirty, and has a timer write it once saveEvery
// has passed since the last write, at once if it has; nothing when this
// process saves nothing (no lock). s.mu is held.
func (s *uiState) changed() {
	if s.lock == nil {
		return
	}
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
	path, b, ok, _ := s.take() // a failed snapshot stays dirty: tried again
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
// to write, and err says why when the snapshot failed (a file that cannot
// fit the size limit). A lock file that went, as with a logout, stops the
// saving: another process may own the new file. s.mu is held.
func (s *uiState) take() (path string, b []byte, ok bool, err error) {
	if s.lock == nil || !s.dirty {
		return "", nil, false, nil
	}
	s.last = s.now()
	if !s.lock.Holds(s.lockPath) {
		s.release()
		return "", nil, false, nil
	}
	path, b, err = s.pos.Snapshot()
	if err != nil {
		return "", nil, false, err
	}
	s.dirty = false
	return path, b, true, nil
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
// exit), after a write in progress. It returns the final write's error,
// or the snapshot's when the file cannot fit (docs/DESIGN.md §7.7): nil
// when nothing changed, when this process saves nothing (no lock), and
// when the lock went (a logout), none of which is a failure.
func (s *uiState) Close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.writing.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	path, b, ok, err := s.take()
	if ok {
		err = s.write(path, b)
	}
	s.release()
	return err
}
