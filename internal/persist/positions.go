package persist

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
)

// Positions files: tail-<name>.json, and the UI's state.json
// (docs/DESIGN.md §6.2). They hold positions only: losing one costs a fetch, never a
// message (docs/DESIGN.md §7.7).

// PositionsVersion is the version of the positions files this build reads
// and writes (docs/DESIGN.md §7.7).
const PositionsVersion = 1

// positionsLimit bounds the size of a positions file.
const positionsLimit = 4 << 20

// ErrNewerPositions: the file was written by a newer apron-tui. It is
// neither used nor written (docs/DESIGN.md §7.7).
var ErrNewerPositions = errors.New("written by a newer apron-tui")

// tailName is the name of a tail --resume (docs/DESIGN.md §8.12).
var tailName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

// ValidTailName reports whether name may name a tail --resume:
// [A-Za-z0-9_-]{1,32}, so it is safe in a file name.
func ValidTailName(name string) bool { return tailName.MatchString(name) }

// TailFile and TailLock are the positions file and its lock of the tail
// --resume named name, in a server's directory (ServerDir). name must be
// valid (ValidTailName).
func TailFile(serverDir, name string) string {
	return filepath.Join(serverDir, "tail-"+name+".json")
}

func TailLock(serverDir, name string) string {
	return filepath.Join(serverDir, "tail-"+name+".lock")
}

// StateFile and StateLock are the UI's positions file and its lock, in a
// server's directory (docs/DESIGN.md §6.2): one UI process writes it.
func StateFile(serverDir string) string { return filepath.Join(serverDir, "state.json") }

func StateLock(serverDir string) string { return filepath.Join(serverDir, "state.lock") }

// Load is how a positions file was found.
type Load int

const (
	// Loaded: the file was read.
	Loaded Load = iota
	// Missing: there was no file.
	Missing
	// Discarded: the file was not a positions file of this version, or
	// named another address. It is replaced at the next Save
	// (docs/DESIGN.md §6.2, §7.7).
	Discarded
)

// Position is what is kept for one room or thread. Values are log_ids as
// strings; the caller checks them. Read is carried through unchanged by a
// writer that does not use it. A key this build does not know, which a
// newer build added without a version bump, is kept beside it in the
// stored room entry (roomEntry), not here, so Position stays comparable
// (docs/DESIGN.md §7.7).
type Position struct {
	Checkpoint string `json:"checkpoint,omitempty"`
	Read       string `json:"read,omitempty"`
}

// roomEntry is a room's entry as stored: its Position and the unknown
// members it was read with, written back unchanged. A room this build
// forgets takes them with it.
type roomEntry struct {
	Position `json:",embed"`
	Unknown  jsontext.Value `json:",embed"`
}

// userPositions is the entry of one user_id: visibility differs per user.
type userPositions struct {
	Rooms map[string]roomEntry `json:"rooms"`
	// ActiveRoom belongs to state.json; carried through.
	ActiveRoom string `json:"active_room,omitempty"`
	// Unknown: members of a newer build, written back unchanged; dropped
	// with the entry when this build forgets it (docs/DESIGN.md §7.7).
	Unknown jsontext.Value `json:",embed"`
}

type positionsFile struct {
	Version int                       `json:"version"`
	Address string                    `json:"address"`
	Users   map[string]*userPositions `json:"users"`
	// Unknown: members of a newer build, written back unchanged.
	Unknown jsontext.Value `json:",embed"`
}

// Positions is a positions file in memory. It is not safe for concurrent
// use.
type Positions struct {
	path string
	f    positionsFile
}

// LoadPositions reads the positions file at path for the normalized
// address addr. A missing, invalid, or other-address file gives empty
// Positions (Missing, Discarded). A newer file is an error that matches
// ErrNewerPositions; so is a file that is unsafe to read (ErrUnsafe) or
// cannot be read.
func LoadPositions(path, addr string) (*Positions, Load, error) {
	p := &Positions{path: path, f: positionsFile{Version: PositionsVersion, Address: addr, Users: map[string]*userPositions{}}}
	b, err := ReadPrivate(path, positionsLimit)
	if errors.Is(err, fs.ErrNotExist) {
		return p, Missing, nil
	}
	if err != nil {
		return nil, 0, err
	}
	f, ok, err := parsePositions(b, addr)
	if err != nil {
		return nil, 0, err
	}
	if !ok {
		return p, Discarded, nil
	}
	p.f = f
	return p, Loaded, nil
}

// parsePositions decodes a positions file. ok is false for a file that is
// not a positions file of this version, or names another address.
func parsePositions(b []byte, addr string) (f positionsFile, ok bool, err error) {
	// The version is read on its own first: a newer file may change any
	// other key (docs/DESIGN.md §7.7).
	var v struct {
		Version int `json:"version"`
	}
	if json.Unmarshal(b, &v, jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true)) != nil {
		return f, false, nil
	}
	if v.Version > PositionsVersion {
		return f, false, fmt.Errorf("%w (version %d)", ErrNewerPositions, v.Version)
	}
	if json.Unmarshal(b, &f) != nil || f.Version != PositionsVersion || f.Address != addr {
		return positionsFile{}, false, nil
	}
	if f.Users == nil {
		f.Users = map[string]*userPositions{}
	}
	for id, u := range f.Users {
		if u == nil {
			delete(f.Users, id)
			continue
		}
		if u.Rooms == nil {
			u.Rooms = map[string]roomEntry{}
		}
	}
	return f, true, nil
}

// Users returns the user_ids that have an entry.
func (p *Positions) Users() []string {
	var out []string
	for id := range p.f.Users {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// Rooms returns the positions of user, keyed by room_id. The map is a
// copy.
func (p *Positions) Rooms(user string) map[string]Position {
	out := map[string]Position{}
	if u := p.f.Users[user]; u != nil {
		for id, e := range u.Rooms {
			out[id] = e.Position
		}
	}
	return out
}

// SetCheckpoint sets the checkpoint of a room of user. An empty c forgets
// it; the room's read cursor stays (docs/DESIGN.md §6.4 "Leaving").
func (p *Positions) SetCheckpoint(user, room, c string) {
	p.set(user, room, func(pos *Position) { pos.Checkpoint = c })
}

// SetRead sets the read cursor of a room of user; an empty r forgets it.
// The checkpoint stays.
func (p *Positions) SetRead(user, room, r string) {
	p.set(user, room, func(pos *Position) { pos.Read = r })
}

func (p *Positions) set(user, room string, f func(*Position)) {
	u := p.f.Users[user]
	if u == nil {
		u = &userPositions{Rooms: map[string]roomEntry{}}
	}
	e := u.Rooms[room]
	f(&e.Position)
	if e.Position == (Position{}) {
		delete(u.Rooms, room)
	} else {
		u.Rooms[room] = e
	}
	p.put(user, u)
}

// put keeps user's entry, unless it holds nothing.
func (p *Positions) put(user string, u *userPositions) {
	if len(u.Rooms) == 0 && u.ActiveRoom == "" {
		delete(p.f.Users, user)
		return
	}
	p.f.Users[user] = u
}

// ActiveRoom is the room user had current in the UI's last run; "" for
// none (docs/DESIGN.md §6.2, §8.4).
func (p *Positions) ActiveRoom(user string) string {
	if u := p.f.Users[user]; u != nil {
		return u.ActiveRoom
	}
	return ""
}

// SetActiveRoom sets the room user has current; "" for none.
func (p *Positions) SetActiveRoom(user, room string) {
	u := p.f.Users[user]
	if u == nil {
		u = &userPositions{Rooms: map[string]roomEntry{}}
	}
	u.ActiveRoom = room
	p.put(user, u)
}

// Save writes the file: a temp file, synced, then renamed (WritePrivate).
// The directory must have passed EnsureDir.
func (p *Positions) Save() error {
	path, b, err := p.Snapshot()
	if err != nil {
		return err
	}
	return WritePrivate(path, b)
}

// Snapshot is what Save writes, and where: a caller can write it later,
// on another goroutine. The unknown members it was read with are dropped,
// for good, when they would take the file past positionsLimit (written
// out indented, they can grow), so that the file still reads
// (docs/DESIGN.md §7.7).
func (p *Positions) Snapshot() (path string, data []byte, err error) {
	b, err := marshalPositions(p.f)
	if err == nil && len(b) > positionsLimit && p.dropUnknown() {
		b, err = marshalPositions(p.f)
	}
	if err != nil {
		return "", nil, err
	}
	return p.path, b, nil
}

// marshalPositions is a positions file's bytes, as Snapshot gives them.
func marshalPositions(f positionsFile) ([]byte, error) {
	b, err := json.Marshal(f, json.Deterministic(true), jsontext.Multiline(true), jsontext.WithIndent("  "))
	return append(b, '\n'), err
}

// dropUnknown forgets every unknown member; it reports whether there was
// any.
func (p *Positions) dropUnknown() bool {
	had := p.f.Unknown != nil
	p.f.Unknown = nil
	for _, u := range p.f.Users {
		had = had || u.Unknown != nil
		u.Unknown = nil
		for id, e := range u.Rooms {
			had = had || e.Unknown != nil
			e.Unknown = nil
			u.Rooms[id] = e
		}
	}
	return had
}

// OpenedPositions is a positions file as OpenPositions opened it.
type OpenedPositions struct {
	Path, LockPath string     // the file and its lock
	Positions      *Positions // nil when the file did not read
	How            Load       // means nothing when the file did not read
	// Lock is held for the caller, the file's one writer (docs/DESIGN.md
	// §6.2); nil when another process holds it (Busy: the positions are
	// read but not saved) or the file did not read (nothing is saved).
	Lock *FileLock
	Busy bool // another process holds the lock
}

// OpenPositions opens a positions file of the server at the normalized
// address addr in stateDir for its one writer: the UI's state.json when
// tail is "", else the file of the tail named tail, which must be valid
// (ValidTailName; an invalid one is a lockErr). It makes the server's
// directory, tries the file's lock, then reads the file (LoadPositions).
// lockErr is a directory or lock that failed: nothing is opened. readErr
// is a file that did not read, ErrNewerPositions among others: the lock is
// let go, and Busy still says whether another process held it.
func OpenPositions(stateDir, addr, tail string) (o OpenedPositions, lockErr, readErr error) {
	if tail != "" && !ValidTailName(tail) {
		return o, fmt.Errorf("invalid tail name %q", tail), nil
	}
	dir, err := EnsureServerDir(stateDir, addr)
	if err != nil {
		return o, err, nil
	}
	o.Path, o.LockPath = StateFile(dir), StateLock(dir)
	if tail != "" {
		o.Path, o.LockPath = TailFile(dir, tail), TailLock(dir, tail)
	}
	lock, ok, err := TryLock(o.LockPath)
	if err != nil {
		return o, err, nil
	}
	o.Busy = !ok
	p, how, err := LoadPositions(o.Path, addr)
	if err != nil {
		if lock != nil {
			lock.Unlock()
		}
		return o, nil, err
	}
	o.Positions, o.How, o.Lock = p, how, lock
	return o, nil, nil
}
