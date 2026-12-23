package main

import (
	"errors"
	"strconv"
	"time"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/persist"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// saveEvery is how often a tail --resume writes its positions at most
// (docs/DESIGN.md §6.2). It also writes on a disconnect, on a change of
// identity, and on exit.
const saveEvery = 2 * time.Second

// resumeFlag is --resume[=name]: alone it names "default". As a boolean
// flag it takes no separate word: --resume name reads name as the
// address.
type resumeFlag struct {
	on   bool
	name string
}

func (f *resumeFlag) String() string {
	if f == nil || !f.on {
		return ""
	}
	return f.name
}

func (f *resumeFlag) Set(v string) error {
	switch v {
	case "true":
		f.on, f.name = true, "default"
	case "false":
		f.on, f.name = false, ""
	default:
		f.on, f.name = true, v
	}
	return nil
}

func (f *resumeFlag) IsBoolFlag() bool { return true }

// resumer keeps the positions of one tail --resume (docs/DESIGN.md §6.2,
// §8.12).
type resumer struct {
	name     string
	path     string
	lockPath string
	pos      *persist.Positions // nil: nothing is used or saved (a newer file)
	lock     *persist.FileLock  // held while saving
	// c0 is the saved checkpoint of each room, by user_id: where each room
	// starts (client.Config.Positions).
	c0     map[string]map[string]proto.LogID
	saving bool
	dirty  bool
	last   time.Time
	failed bool // the last write failed, and it was said
	// toldLeftOut: a save that left rooms out was said (F5).
	toldLeftOut bool
	told        map[string]bool // user_ids whose start was reported
	// toldNoList: "no room list" or "refused the room list" was said
	// (resumeLive).
	toldNoList bool
}

// openResume takes the lock of the named tail and reads its positions
// (docs/DESIGN.md §6.2, §7.7). A non-zero code ends tail.
func openResume(sd, addr, name string, e *out.Printer) (*resumer, int) {
	o, lockErr, readErr := persist.OpenPositions(sd, addr, name)
	if lockErr != nil {
		e.Printf("tail: %s", sanitize.Line(lockErr.Error()))
		return nil, 1
	}
	// The lock is let go when the file does not read.
	r := &resumer{name: name, path: o.Path, lockPath: o.LockPath, lock: o.Lock, saving: o.Lock != nil, told: map[string]bool{}}
	// The busy line waits for the read: it promises saved positions only
	// when the file loads or is missing (a missing file's rooms are listed
	// as having none).
	busy := func(used bool) {
		if !o.Busy {
			return
		}
		// docs/DESIGN.md §6.2: one writer per file.
		if used {
			e.Printf("tail: another tail --resume=%s runs for this server; this one starts from the saved positions but saves none", sanitize.Line(name))
			return
		}
		e.Printf("tail: another tail --resume=%s runs for this server; this one saves no positions", sanitize.Line(name))
	}
	ignored := false
	switch {
	case errors.Is(readErr, persist.ErrNewerPositions):
		// docs/DESIGN.md §7.7: a newer file is never guessed at, nor
		// written.
		e.Printf("tail: %s was written by a newer apron-tui; printing from now, and saving no positions (update apron-tui to use it)", sanitize.Line(r.path))
		return r, 0
	case readErr != nil:
		e.Printf("tail: %s", sanitize.Line(readErr.Error()))
		return nil, 1
	case o.Oversized && r.saving:
		e.Printf("tail: %s is larger than 4 MiB; it will be replaced", sanitize.Line(r.path))
	case o.Oversized:
		ignored = true
		busy(false)
		e.Printf("tail: %s is larger than 4 MiB; it is ignored", sanitize.Line(r.path))
	case o.How == persist.Discarded && r.saving:
		e.Printf("tail: %s is not a positions file of this server; it will be replaced", sanitize.Line(r.path))
	case o.How == persist.Discarded:
		ignored = true
		busy(false)
		e.Printf("tail: %s is not a positions file of this server; it is ignored", sanitize.Line(r.path))
	}
	if !ignored {
		busy(true)
	}
	r.pos = o.Positions
	r.c0 = map[string]map[string]proto.LogID{}
	for _, u := range r.pos.Users() {
		rooms := map[string]proto.LogID{}
		for id, p := range r.pos.Rooms(u) {
			// A value that is not a log_id is no position.
			if c, err := proto.ParseLogID(p.Checkpoint); err == nil && proto.ValidOpaqueID(id) {
				rooms[id] = c
			}
		}
		r.c0[u] = rooms
	}
	return r, 0
}

// release stops saving and lets the lock go.
func (r *resumer) release() {
	r.saving = false
	if r.lock != nil {
		r.lock.Unlock()
		r.lock = nil
	}
}

// checkpoint records a room's new checkpoint (client.CheckpointMoved).
// N68: with --room only that room's moves: the others keep their saved
// positions for a run that prints them.
func (t *tailer) checkpoint(ev client.CheckpointMoved) {
	r := t.res
	if r == nil || !r.saving || !t.wants(ev.RoomID) {
		return
	}
	c := ""
	if ev.C > 0 {
		c = ev.C.String()
	}
	r.pos.SetCheckpoint(ev.UserID, ev.RoomID, c)
	r.dirty = true
	if t.now().Sub(r.last) >= saveEvery {
		t.flush()
	}
}

// flush writes the positions when they changed. Lines are printed
// unbuffered, so every line up to a saved checkpoint was written before
// it (I3).
func (t *tailer) flush() {
	r := t.res
	if r == nil || !r.saving || !r.dirty {
		return
	}
	r.last = t.now()
	if err := t.o.Err(); err != nil {
		// A line was not written (a full disk): a saved position would
		// pass it (I3). Nothing more is saved.
		t.e.Printf("tail: output failed (%s); --resume saves no more positions", sanitize.Line(err.Error()))
		r.release()
		return
	}
	if !r.lock.Holds(r.lockPath) {
		// The lock file went, as with a logout: another tail may own the
		// new file now, and two writers could each save a position past
		// what the other printed.
		t.e.Printf("tail: the positions of --resume=%s were removed (by a logout?); saving stopped", sanitize.Line(r.name))
		r.release()
		return
	}
	err := r.pos.Save()
	// Said whether or not the write worked: the rooms are gone from
	// memory, so no later save leaves them out to say it (F5). Not when
	// nothing could fit (F1's error): nothing was saved, and the
	// failed-save warning says so.
	if n := r.pos.LeftOut(); n > 0 && !r.toldLeftOut && !errors.Is(err, persist.ErrPositionsTooLarge) {
		r.toldLeftOut = true
		t.e.Printf("tail: warning: the positions of %s rooms with long ids were not saved: the file would pass 4 MiB", sanitize.Line(strconv.Itoa(n)))
	}
	if err != nil {
		if !r.failed {
			t.e.Printf("tail: warning: could not save the positions: %s", sanitize.Line(err.Error()))
		}
		r.failed = true
		return
	}
	r.dirty, r.failed = false, false
}

// resumeGuest (N68): a guest that the server gives no token is a new identity
// on every run, also when stored with --save (decision D1), so no saved
// position can be its own. tail says so and saves nothing, so the file
// does not collect one dead entry per run (N68).
func (t *tailer) resumeGuest(ev client.SignedIn) {
	r := t.res
	if r == nil || !ev.NewIdentity || ev.TokenIssued || r.told[t.user] {
		return
	}
	r.told[t.user] = true
	if r.c0 != nil {
		t.e.Printf("tail: this server gives guests no token, so each run is a new guest: --resume cannot resume it, and saves nothing")
	}
	// Each reconnect is another guest: said once, nothing to resume.
	r.c0 = nil
	r.dirty = false
	r.release()
}

// resumeListed reports, once per user, where the listed rooms start. With
// no '#room', a joined room with no row (noRow, past the room limit) is
// not recovered, so it is not counted; the room '#room' picks is watched,
// gets a row and is.
func (t *tailer) resumeListed(joined []client.Room, noRow []string) {
	r := t.res
	if r == nil || r.c0 == nil || r.told[t.user] {
		return
	}
	r.told[t.user] = true
	if !t.history {
		t.e.Printf("tail: this server keeps no history; --resume prints from now")
		return
	}
	saved := r.c0[t.user]
	cut := make(map[string]bool, len(noRow))
	for _, id := range noRow {
		cut[id] = true
	}
	n := 0
	var missing []string
	for _, room := range joined {
		if !t.wants(room.ID) || t.want == "" && cut[room.ID] {
			continue
		}
		if _, ok := saved[room.ID]; ok {
			n++
		} else {
			missing = append(missing, room.ID)
		}
	}
	if n > 0 {
		t.e.Printf("tail: resuming %s from the positions saved by --resume=%s", sanitize.Line(plural(n, "room")), sanitize.Line(r.name))
	}
	if n == 0 && len(missing) > 1 {
		t.e.Printf("tail: no saved positions for --resume=%s; printing from now", sanitize.Line(r.name))
		return
	}
	for _, id := range missing {
		t.e.Printf("tail: no saved position for %s; printing from now", sanitize.Ident("#"+t.label(id)))
	}
}

// resumeWaiting says, once per listing, how many joined rooms with a saved
// position still got no row (a thread whose parent is not joined, a position
// saved by a '#room' run past the limit, a lowered limit): they wait, print
// nothing and keep their position, until '#room' names one (docs/DESIGN.md
// §6.4 "A joined room with no row"). The room '#room' names is watched and
// gets a row, so it does not wait.
//
// waiting is the client's list (RoomsListed.Waiting): the rooms it holds
// back, less those tail does not print (--room) and the one '#room' names,
// which t.rooms resolved against this listing before.
func (t *tailer) resumeWaiting(waiting []string) {
	r := t.res
	if r == nil || r.c0 == nil || !t.history {
		return
	}
	n := 0
	for _, id := range waiting {
		if t.wants(id) && id != t.roomID {
			n++
		}
	}
	if n == 0 {
		return
	}
	verb := "wait"
	if n == 1 {
		verb = "waits"
	}
	t.e.Printf("tail: %s past the room limit %s; name one with '#room' to print it", sanitize.Line(plural(n, "room")), sanitize.Line(verb))
}

// setLive names the signed-in user in the positions: past the file's
// size limit, the other users' positions go first (N139).
func (t *tailer) setLive() {
	if r := t.res; r != nil && r.pos != nil {
		r.pos.SetLive(t.user)
	}
}

// accountRemoved forgets every saved position of the removed account
// (N71): it can never resume.
func (t *tailer) accountRemoved() {
	r := t.res
	if r == nil || !r.saving || t.user == "" {
		return
	}
	for room := range r.pos.Rooms(t.user) {
		r.pos.SetCheckpoint(t.user, room, "")
		r.dirty = true
	}
	t.flush()
}

// resumeLive says, once, that without a room list no positions are
// started from: the server has none (N6, docs/DESIGN.md §6.7), or it
// refused it (N62).
func (t *tailer) resumeLive() {
	r := t.res
	if r == nil || r.c0 == nil || t.roomsCap && t.fullList || r.told[t.user] || r.toldNoList {
		return
	}
	// Not told[t.user]: a later server frame may add rooms (N19), and the
	// listing then says where each room starts.
	r.toldNoList = true
	if t.roomsCap {
		t.e.Printf("tail: this server refused the room list; --resume prints from now")
		return
	}
	t.e.Printf("tail: this server has no room list; --resume prints from now")
}

func plural(n int, s string) string {
	if n == 1 {
		return "1 " + s
	}
	return strconv.Itoa(n) + " " + s + "s"
}

// onlyRoom keeps, with --room given as a room id, only that room's saved
// positions (N68): the other rooms' positions are not saved by this run,
// so seeding them would page through their whole backlog on every run
// and print none of it. A room given by title is resolved by a listing or
// a join, after the positions are seeded: every room is seeded then.
func onlyRoom(c0 map[string]map[string]proto.LogID, room string) map[string]map[string]proto.LogID {
	if room == "" || c0 == nil {
		return c0
	}
	out := map[string]map[string]proto.LogID{}
	found := false
	for u, rooms := range c0 {
		if c, ok := rooms[room]; ok {
			out[u] = map[string]proto.LogID{room: c}
			found = true
		}
	}
	if !found {
		return c0
	}
	return out
}
