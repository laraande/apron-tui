package persist

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"sync/atomic"
)

// Positions files: tail-<name>.json, and the UI's state.json
// (docs/DESIGN.md §6.2). They hold positions only: losing one costs output
// from now in tail and unread marks in the UI, never a wrong resume
// (docs/DESIGN.md §7.7, §8.12; N96).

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
	// oversized: the file read was over positionsLimit and was discarded.
	oversized bool
	// leftOut: the rooms the last Snapshot left out to fit the limit.
	leftOut int
	// live is the user_id of this run (SetLive); "" before it is known.
	live string
}

// WasOversized reports whether LoadPositions discarded the file because it
// was larger than positionsLimit (docs/DESIGN.md §7.7).
func (p *Positions) WasOversized() bool { return p.oversized }

// LeftOut is the number of rooms the last Snapshot (or Save) left out of
// the file to keep it within positionsLimit: those of the live user
// (SetLive) only, or of every user when none is named.
func (p *Positions) LeftOut() int { return p.leftOut }

// SetLive names the live user, whose entries Snapshot leaves out only
// after every other user's (N139): the user_id of the latest sign-in. A
// later call replaces it. It changes nothing in the file.
func (p *Positions) SetLive(user string) { p.live = user }

// LoadPositions reads the positions file at path for the normalized
// address addr. A missing, invalid, oversized (over positionsLimit), or
// other-address file gives empty Positions (Missing, Discarded). A newer
// file (also an oversized one) is an error that matches
// ErrNewerPositions; so is a file that is unsafe to read (ErrUnsafe) or
// cannot be read.
func LoadPositions(path, addr string) (*Positions, Load, error) {
	p := &Positions{path: path, f: positionsFile{Version: PositionsVersion, Address: addr, Users: map[string]*userPositions{}}}
	b, err := ReadPrivate(path, positionsLimit)
	if errors.Is(err, fs.ErrNotExist) {
		return p, Missing, nil
	}
	if errors.Is(err, ErrTooLarge) {
		// F3: too large to use, so discarded, unless it is a newer
		// version's: that is never guessed at nor written over
		// (docs/DESIGN.md §7.7).
		v, verr := streamVersion(path)
		if verr != nil {
			return nil, 0, verr
		}
		if v > PositionsVersion {
			return nil, 0, fmt.Errorf("%w (version %d)", ErrNewerPositions, v)
		}
		p.oversized = true
		return p, Discarded, nil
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
// on another goroutine. The file stays within positionsLimit
// (docs/DESIGN.md §7.7), as a file over it does not read back. Past the
// limit it leaves out, for good (from memory too), first the unknown
// members it was read with (written out indented, they can grow), then
// user entries holding nothing, then the entries of every user but the
// live one (SetLive), then the live user's: each time room entries,
// longest room id first, then active_room values, longest first, and the
// user entries these passes leave holding nothing. A lost position costs
// output from now in tail and unread marks in the UI, never a wrong
// resume. What it still cannot fit is an error, and nothing is written.
// LeftOut says how many of the live user's rooms were left out. A user
// that still holds a position is never left out.
func (p *Positions) Snapshot() (path string, data []byte, err error) {
	p.leftOut = 0
	b, err := marshalPositions(p.f)
	if err == nil && len(b) > positionsLimit && p.dropUnknown() {
		b, err = marshalPositions(p.f)
	}
	if err == nil && len(b) > positionsLimit {
		b, err = p.trim(b)
	}
	if err != nil {
		return "", nil, err
	}
	return p.path, b, nil
}

// marshals counts the whole-file marshals (a test hook: the work of
// Snapshot is bounded, not timed).
var marshals atomic.Int64

// marshalPositions is a positions file's bytes, as Snapshot gives them.
func marshalPositions(f positionsFile) ([]byte, error) {
	marshals.Add(1)
	b, err := json.Marshal(f, json.Deterministic(true), jsontext.Multiline(true), jsontext.WithIndent("  "))
	return append(b, '\n'), err
}

// ErrPositionsTooLarge is Snapshot's (and Save's) error when nothing is left
// to leave out and the file is still over positionsLimit (only a huge
// address can do that: a guard). Nothing is
// written; LeftOut still counts the live user's rooms dropped from memory.
var ErrPositionsTooLarge = fmt.Errorf("the positions would pass %d bytes even with no room in them", positionsLimit)

// trimEntry is a thing Snapshot may leave out: a room or an active_room
// value, with the bytes it takes in the file at least.
type trimEntry struct {
	user, room string
	size       int
}

// trim leaves out entries until the file b, which is over the limit,
// fits, and checks the result with one marshal for each step. The sizes
// are worked out per entry and never more than the entry takes in the
// file, so one pass takes enough.
//
// N139: the order is unknown keys, user entries holding nothing (they
// are removed on every other path, so dead user ids never cost a live
// position), then the users that are not the live one, then the live
// user. For each of the two: room entries, active_room values, and the
// user entries these passes leave holding nothing. A user id's bytes
// count only once its entry holds nothing, so a huge dead id costs the
// other dead users' rooms first, never the live user's. With no live
// user, or one with no entry, every user is in the first group.
func (p *Positions) trim(b []byte) ([]byte, error) {
	var err error
	if p.dropEmptyUsers() {
		if b, err = marshalPositions(p.f); err != nil || len(b) <= positionsLimit {
			return b, err
		}
	}
	for _, live := range []bool{false, true} {
		of := func(user string) bool { return (p.live != "" && user == p.live) == live }
		var rooms int
		b, rooms, err = p.trimUsers(b, of)
		// LeftOut counts the live user's rooms; with none named, all.
		if live || p.live == "" {
			p.leftOut += rooms
		}
		if err != nil || len(b) <= positionsLimit {
			return b, err
		}
	}
	return b, ErrPositionsTooLarge
}

// trimUsers is trim's passes over the users that of accepts: room
// entries, then active_room values, until the file b fits. A pass with
// nothing to leave out costs no marshal. It returns the file and the
// number of rooms left out.
func (p *Positions) trimUsers(b []byte, of func(user string) bool) ([]byte, int, error) {
	var rooms []trimEntry
	for user, u := range p.f.Users {
		if !of(user) {
			continue
		}
		for id, e := range u.Rooms {
			rooms = append(rooms, trimEntry{user, id, len(id) + entrySize(e)})
		}
	}
	var err error
	n := 0
	if len(rooms) > 0 {
		n = p.drop(rooms, len(b)-positionsLimit, func(e trimEntry) int {
			u := p.f.Users[e.user]
			delete(u.Rooms, e.room)
			return emptiedBy(e.user, u)
		})
		p.dropEmptyUsers()
		if b, err = marshalPositions(p.f); err != nil || len(b) <= positionsLimit {
			return b, n, err
		}
	}
	var actives []trimEntry
	for user, u := range p.f.Users {
		if of(user) && u.ActiveRoom != "" {
			actives = append(actives, trimEntry{user, u.ActiveRoom, len(u.ActiveRoom)})
		}
	}
	if len(actives) > 0 {
		p.drop(actives, len(b)-positionsLimit, func(e trimEntry) int {
			u := p.f.Users[e.user]
			u.ActiveRoom = ""
			return emptiedBy(e.user, u)
		})
		p.dropEmptyUsers()
		b, err = marshalPositions(p.f)
	}
	return b, n, err
}

// dropEmptyUsers removes the users that hold nothing, as put does; it
// reports whether there were any.
func (p *Positions) dropEmptyUsers() bool {
	had := false
	for id, u := range p.f.Users {
		if len(u.Rooms) == 0 && u.ActiveRoom == "" {
			delete(p.f.Users, id)
			had = true
		}
	}
	return had
}

// entrySize is the bytes of a room entry's known members, as the least it
// takes in the file.
func entrySize(e roomEntry) int { return len(e.Checkpoint) + len(e.Read) }

// emptiedBy is the bytes freed once user u, which has just lost an entry,
// holds nothing and is removed: its id, at least.
func emptiedBy(user string, u *userPositions) int {
	if len(u.Rooms) == 0 && u.ActiveRoom == "" {
		return len(user)
	}
	return 0
}

// drop calls remove for entries, longest room id first (ties: room id,
// then user id), until their sizes, and the bytes remove reports (of a
// user it emptied), add up to excess; it returns how many entries.
func (p *Positions) drop(entries []trimEntry, excess int, remove func(trimEntry) int) int {
	slices.SortFunc(entries, func(a, b trimEntry) int {
		return cmp.Or(cmp.Compare(len(b.room), len(a.room)), cmp.Compare(a.room, b.room), cmp.Compare(a.user, b.user))
	})
	n := 0
	for _, e := range entries {
		if excess <= 0 {
			break
		}
		excess -= remove(e) + e.size
		n++
	}
	return n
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

// streamVersion finds the top-level "version" of the JSON object in the
// file at path, 0 when there is none, reading it through a small buffer:
// a file over positionsLimit is never held in memory. It checks the file
// as OpenPrivate does. It does not validate the JSON; a key is taken from
// its first 64 bytes. The last "version" wins, as when decoding, and a
// null one is 0.
func streamVersion(path string) (int, error) {
	f, err := OpenPrivate(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	return scanVersion(bufio.NewReaderSize(f, 64<<10))
}

func scanVersion(r *bufio.Reader) (int, error) {
	const keyCap = 64
	var (
		depth   int
		prev    byte // the last significant byte outside strings; '"' after a string
		key     []byte
		isKey   bool
		inStr   bool
		esc     bool
		wantVer bool // the key just read is "version"
		version int
	)
	for {
		c, err := r.ReadByte()
		if err == io.EOF {
			return version, nil
		}
		if err != nil {
			return 0, err
		}
		if inStr {
			if isKey && len(key) <= keyCap {
				key = append(key, c)
			}
			switch {
			case esc:
				esc = false
			case c == '\\':
				esc = true
			case c == '"':
				inStr = false
				prev = '"'
				wantVer = false
				if isKey && len(key) <= keyCap {
					var k string
					if json.Unmarshal(append([]byte{'"'}, key...), &k) == nil {
						wantVer = k == "version"
					}
				}
			}
			continue
		}
		switch c {
		case ' ', '\t', '\n', '\r':
			continue
		case '"':
			inStr = true
			isKey = depth == 1 && (prev == '{' || prev == ',')
			key = key[:0]
		case '{', '[':
			depth++
			wantVer = false
		case '}', ']':
			depth--
			wantVer = false
		case ':':
		case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
			if wantVer && depth == 1 && prev == ':' {
				lit := []byte{c}
				for {
					d, err := r.ReadByte()
					if err != nil {
						break
					}
					if !bytes.ContainsRune([]byte("0123456789+-.eE"), rune(d)) {
						_ = r.UnreadByte() // after a successful read: cannot fail
						break
					}
					if len(lit) < 32 {
						lit = append(lit, d)
					}
				}
				if v, err := strconv.ParseFloat(string(lit), 64); err == nil {
					version = int(max(min(v, 1<<30), -1<<30))
				}
				wantVer = false
				prev = '0'
				continue
			}
		default:
			if c == 'n' && wantVer && depth == 1 && prev == ':' {
				version = 0 // null: the decoder sets the int to zero
			}
			wantVer = false
		}
		prev = c
	}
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
	// Oversized: the file was over the size limit and is discarded
	// (How is Discarded); the next save replaces it.
	Oversized bool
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
	o.Positions, o.How, o.Lock, o.Oversized = p, how, lock, p.WasOversized()
	return o, nil, nil
}
