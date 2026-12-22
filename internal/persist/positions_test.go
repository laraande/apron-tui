package persist

import (
	"bufio"
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const addr = "wss://chat.example/ws"

func positionsPath(t *testing.T) string {
	t.Helper()
	dir, err := EnsureServerDir(filepath.Join(t.TempDir(), "state"), addr)
	if err != nil {
		t.Fatal(err)
	}
	return TailFile(dir, "default")
}

func TestTailNames(t *testing.T) {
	for _, ok := range []string{"default", "a", "phone_2", "x-y", strings.Repeat("a", 32)} {
		if !ValidTailName(ok) {
			t.Errorf("%q refused", ok)
		}
	}
	for _, bad := range []string{"", strings.Repeat("a", 33), "../x", "a/b", "a.b", "a b", "é", "a\n"} {
		if ValidTailName(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
	if got := TailFile("/s", "n"); got != "/s/tail-n.json" {
		t.Errorf("file %s", got)
	}
	if got := TailLock("/s", "n"); got != "/s/tail-n.lock" {
		t.Errorf("lock %s", got)
	}
}

// docs/DESIGN.md §6.2: a round trip keeps each user's rooms apart, carries
// read cursors and other users through, and forgets a checkpoint without
// losing the read cursor.
func TestPositionsRoundTrip(t *testing.T) {
	path := positionsPath(t)
	p, how, err := LoadPositions(path, addr)
	if err != nil || how != Missing {
		t.Fatalf("%v, %v", how, err)
	}
	p.SetCheckpoint("ada", "general", "100")
	p.SetCheckpoint("ada", "ops", "200")
	p.SetCheckpoint("bob", "general", "50")
	p.SetCheckpoint("ada", "nothing", "") // nothing to forget: no entry
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("%v, %v", fi.Mode(), err)
	}
	// A read cursor written by another build (the UI, later) is kept.
	b, _ := os.ReadFile(path)
	b = []byte(strings.Replace(string(b), `"checkpoint": "200"`, `"checkpoint": "200", "read": "150"`, 1))
	if err := WritePrivate(path, b); err != nil {
		t.Fatal(err)
	}
	p, how, err = LoadPositions(path, addr)
	if err != nil || how != Loaded {
		t.Fatalf("%v, %v", how, err)
	}
	if got := p.Users(); len(got) != 2 || got[0] != "ada" || got[1] != "bob" {
		t.Errorf("users %v", got)
	}
	want := map[string]Position{"general": {Checkpoint: "100"}, "ops": {Checkpoint: "200", Read: "150"}}
	if got := p.Rooms("ada"); !maps.Equal(got, want) {
		t.Errorf("ada %v", got)
	}
	p.SetCheckpoint("ada", "ops", "")
	p.SetCheckpoint("ada", "general", "")
	want = map[string]Position{"ops": {Read: "150"}}
	if got := p.Rooms("ada"); !maps.Equal(got, want) {
		t.Errorf("after forgetting: %v", got)
	}
	p.SetCheckpoint("bob", "general", "")
	if got := p.Users(); len(got) != 1 || got[0] != "ada" {
		t.Errorf("a user without rooms stays: %v", got)
	}
	if got := p.Rooms("carol"); len(got) != 0 {
		t.Errorf("carol %v", got)
	}
}

// docs/DESIGN.md §7.7: an invalid file or one of another address is
// discarded (and replaced at the next Save); a newer one is an error and is
// left alone; an unsafe one is refused.
func TestPositionsFileRules(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		how        Load
		newer      bool
	}{
		{"not JSON", "{", Discarded, false},
		{"no version", `{"address":"` + addr + `","users":{}}`, Discarded, false},
		{"other address", `{"version":1,"address":"wss://other/","users":{"ada":{"rooms":{"a":{"checkpoint":"5"}}}}}`, Discarded, false},
		{"users not an object", `{"version":1,"address":"` + addr + `","users":[]}`, Discarded, false},
		{"duplicate key", `{"version":1,"version":1,"address":"` + addr + `"}`, Discarded, false},
		{"null user", `{"version":1,"address":"` + addr + `","users":{"ada":null}}`, Loaded, false},
		{"unknown keys", `{"version":1,"address":"` + addr + `","later":true,"users":{"ada":{"rooms":{"a":{"checkpoint":"5","x":1}}}}}`, Loaded, false},
		{"newer", `{"version":2,"anything":"else"}`, 0, true},
		{"newer, invalid UTF-8 elsewhere", "{\"version\":3,\"x\":\"\xff\"}", 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := positionsPath(t)
			if err := WritePrivate(path, []byte(tc.body)); err != nil {
				t.Fatal(err)
			}
			p, how, err := LoadPositions(path, addr)
			if tc.newer {
				if !errors.Is(err, ErrNewerPositions) {
					t.Errorf("err %v", err)
				}
				return
			}
			if err != nil || how != tc.how {
				t.Fatalf("%v, %v", how, err)
			}
			if how == Discarded && len(p.Users()) != 0 {
				t.Errorf("discarded file kept users %v", p.Users())
			}
		})
	}
	path := positionsPath(t)
	if err := os.WriteFile(path, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadPositions(path, addr); !errors.Is(err, ErrUnsafe) {
		t.Errorf("0644 file: %v", err)
	}
	os.Remove(path)
	if err := os.Symlink("/etc/hosts", path); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadPositions(path, addr); !errors.Is(err, ErrUnsafe) {
		t.Errorf("symlink: %v", err)
	}
}

func FuzzParsePositions(f *testing.F) {
	f.Add([]byte(`{"version":1,"address":"` + addr + `","users":{"ada":{"rooms":{"a":{"checkpoint":"5","read":"4"}},"active_room":"a"}}}`))
	f.Add([]byte(`{"version":1,"address":"` + addr + `","top":1,"users":{"ada":{"u":2,"rooms":{"a":{"checkpoint":"5","r":3}}}}}`))
	f.Add([]byte(`{"version":2}`))
	f.Add([]byte(`{"version":1,"address":"` + addr + `","users":{"ada":null,"bob":{"rooms":null}}}`))
	f.Add([]byte(`[]`))
	f.Fuzz(func(t *testing.T, b []byte) {
		pf, ok, err := parsePositions(b, addr)
		if err != nil && !errors.Is(err, ErrNewerPositions) {
			t.Fatalf("error %v", err)
		}
		if !ok {
			return
		}
		// What loads can be used and written back.
		p := &Positions{path: filepath.Join(t.TempDir(), "p.json"), f: pf}
		for _, u := range p.Users() {
			for id := range p.Rooms(u) {
				p.SetCheckpoint(u, id, "")
			}
		}
		if err := p.Save(); err != nil {
			t.Fatalf("save: %v", err)
		}
		// What loads, saved and loaded again, gives the same positions.
		b2, err := os.ReadFile(p.path)
		if err != nil {
			t.Fatal(err)
		}
		pf2, ok, err := parsePositions(b2, addr)
		if err != nil || !ok {
			t.Fatalf("reload: %v, %v: %s", ok, err, b2)
		}
		p2 := &Positions{f: pf2}
		if got, want := len(p2.Users()), len(p.Users()); got != want {
			t.Fatalf("users %d after, %d before", got, want)
		}
		for _, u := range p.Users() {
			if !maps.Equal(p.Rooms(u), p2.Rooms(u)) || p.ActiveRoom(u) != p2.ActiveRoom(u) {
				t.Fatalf("user %q changed: %s", u, b2)
			}
		}
	})
}

// The UI's state.json (docs/DESIGN.md §6.2; slice M2.2f3): read cursors
// and the last run's room, beside the checkpoints a tail kept.
func TestPositionsReadAndActiveRoom(t *testing.T) {
	dir := t.TempDir()
	if StateFile(dir) != dir+"/state.json" || StateLock(dir) != dir+"/state.lock" {
		t.Errorf("%s, %s", StateFile(dir), StateLock(dir))
	}
	path := positionsPath(t)
	p, _, err := LoadPositions(path, addr)
	if err != nil {
		t.Fatal(err)
	}
	p.SetCheckpoint("ada", "general", "100")
	p.SetRead("ada", "general", "90")
	p.SetRead("ada", "ops", "200")
	p.SetActiveRoom("ada", "ops")
	p.SetActiveRoom("bob", "general") // a user with only a room current
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	p, how, err := LoadPositions(path, addr)
	if err != nil || how != Loaded {
		t.Fatalf("%v, %v", how, err)
	}
	want := map[string]Position{"general": {Checkpoint: "100", Read: "90"}, "ops": {Read: "200"}}
	if got := p.Rooms("ada"); !maps.Equal(got, want) {
		t.Errorf("ada %v", got)
	}
	if p.ActiveRoom("ada") != "ops" || p.ActiveRoom("bob") != "general" || p.ActiveRoom("carol") != "" {
		t.Errorf("active rooms %q %q", p.ActiveRoom("ada"), p.ActiveRoom("bob"))
	}
	// Forgetting: the read cursor alone, then the room current; a user
	// with nothing left goes.
	p.SetRead("ada", "general", "")
	p.SetRead("ada", "ops", "")
	want = map[string]Position{"general": {Checkpoint: "100"}}
	if got := p.Rooms("ada"); !maps.Equal(got, want) {
		t.Errorf("after forgetting reads: %v", got)
	}
	p.SetActiveRoom("bob", "")
	if got := p.Users(); !slices.Equal(got, []string{"ada"}) {
		t.Errorf("users %v", got)
	}
	p.SetCheckpoint("ada", "general", "")
	if got := p.Users(); len(got) != 1 {
		t.Errorf("a user with a room current stays: %v", got)
	}
	p.SetActiveRoom("ada", "")
	if got := p.Users(); len(got) != 0 {
		t.Errorf("users %v", got)
	}
}

// OpenPositions: the file and lock of the UI or of a named tail, the lock
// held for the one writer, or not when another holds it, and let go when
// the file does not read.
func TestOpenPositions(t *testing.T) {
	sd := filepath.Join(t.TempDir(), "state")
	dir := ServerDir(sd, addr)

	o, lockErr, readErr := OpenPositions(sd, addr, "")
	if lockErr != nil || readErr != nil {
		t.Fatal(lockErr, readErr)
	}
	if o.Path != StateFile(dir) || o.LockPath != StateLock(dir) || o.How != Missing || o.Lock == nil || o.Busy || o.Positions == nil {
		t.Fatalf("state.json: %+v", o)
	}
	o.Lock.Unlock()

	o, lockErr, readErr = OpenPositions(sd, addr, "default")
	if lockErr != nil || readErr != nil {
		t.Fatal(lockErr, readErr)
	}
	if o.Path != TailFile(dir, "default") || o.LockPath != TailLock(dir, "default") || o.Lock == nil || o.Busy {
		t.Fatalf("tail: %+v", o)
	}
	// Another writer: read, but not held.
	o2, lockErr, readErr := OpenPositions(sd, addr, "default")
	if lockErr != nil || readErr != nil {
		t.Fatal(lockErr, readErr)
	}
	if !o2.Busy || o2.Lock != nil || o2.Positions == nil {
		t.Errorf("second writer: %+v", o2)
	}
	o.Lock.Unlock()

	// A file of another server is read as empty, Discarded.
	if err := WritePrivate(o.Path, []byte(`{"version":1,"address":"wss://other/","users":{}}`)); err != nil {
		t.Fatal(err)
	}
	o, _, readErr = OpenPositions(sd, addr, "default")
	if readErr != nil || o.How != Discarded || o.Lock == nil {
		t.Fatalf("discarded: %+v, %v", o, readErr)
	}
	o.Lock.Unlock()

	// A newer file: an error, and the lock let go.
	if err := WritePrivate(o.Path, []byte(`{"version":2}`)); err != nil {
		t.Fatal(err)
	}
	o, lockErr, readErr = OpenPositions(sd, addr, "default")
	if lockErr != nil || !errors.Is(readErr, ErrNewerPositions) || o.Lock != nil || o.Positions != nil || o.Busy {
		t.Fatalf("newer: %+v, %v, %v", o, lockErr, readErr)
	}
	l, ok, err := TryLock(o.LockPath)
	if err != nil || !ok {
		t.Fatalf("the lock was kept: %v, %v", ok, err)
	}
	// Held elsewhere and newer: both are said.
	o, _, readErr = OpenPositions(sd, addr, "default")
	if !o.Busy || !errors.Is(readErr, ErrNewerPositions) {
		t.Errorf("busy and newer: %+v, %v", o, readErr)
	}
	l.Unlock()

	// A file where the state directory goes: a lock error, nothing open.
	bad := filepath.Join(t.TempDir(), "state")
	if err := os.WriteFile(bad, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if o, lockErr, readErr = OpenPositions(bad, addr, ""); lockErr == nil || readErr != nil || o.Lock != nil {
		t.Errorf("bad state directory: %+v, %v, %v", o, lockErr, readErr)
	}
}

// A tail name that ValidTailName refuses opens nothing: not a path outside
// the server's directory, nor the UI's state.json.
func TestOpenPositions_InvalidTailName(t *testing.T) {
	sd := filepath.Join(t.TempDir(), "state")
	// "/../../x" would clean to a path outside it, "/../state" to state.json.
	for _, name := range []string{"/../../x", "/../state", "../x", "a/b", "has space", strings.Repeat("a", 33)} {
		o, lockErr, readErr := OpenPositions(sd, addr, name)
		if lockErr == nil || readErr != nil || o.Lock != nil || o.Path != "" {
			t.Errorf("%q: %+v, %v, %v", name, o, lockErr, readErr)
		}
	}
}

// docs/DESIGN.md §7.7: keys a newer build added without a version bump,
// at the top, in a user's entry and in a room's, survive this build's
// load and save, also in a room it changes. A room or user entry this
// build forgets takes its unknown keys with it.
func TestSaveKeepsUnknownPositionKeys(t *testing.T) {
	path := positionsPath(t)
	const later = `{"version":1,"address":"wss://chat.example/ws","top":"t",
"users":{"ada":{"active_room":"general","u":[1],
"rooms":{"general":{"checkpoint":"100","r":{"k":"v"}},"ops":{"checkpoint":"5","gone":1}}},
"bob":{"rooms":{"x":{"read":"9"}},"bobkey":2}}}`
	if err := WritePrivate(path, []byte(later)); err != nil {
		t.Fatal(err)
	}
	p, how, err := LoadPositions(path, addr)
	if err != nil || how != Loaded {
		t.Fatalf("%v, %v", how, err)
	}
	p.SetCheckpoint("ada", "general", "200")
	p.SetCheckpoint("ada", "ops", "") // forgets the room
	p.SetRead("bob", "x", "")         // forgets bob's entry
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Top   any `json:"top"`
		Users map[string]struct {
			U     any `json:"u"`
			Rooms map[string]struct {
				Checkpoint string `json:"checkpoint"`
				R          any    `json:"r"`
			} `json:"rooms"`
		} `json:"users"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	ada := m.Users["ada"]
	if m.Top != "t" || fmt.Sprint(ada.U) != "[1]" || fmt.Sprint(ada.Rooms["general"].R) != "map[k:v]" {
		t.Errorf("unknown keys lost: %s", b)
	}
	if ada.Rooms["general"].Checkpoint != "200" {
		t.Errorf("checkpoint not saved: %s", b)
	}
	if _, ok := ada.Rooms["ops"]; ok {
		t.Errorf("forgotten room kept: %s", b)
	}
	if _, ok := m.Users["bob"]; ok {
		t.Errorf("forgotten user kept: %s", b)
	}
	// A second load and save keeps them again, unchanged.
	p, _, err = LoadPositions(path, addr)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	b2, _ := os.ReadFile(path)
	if string(b2) != string(b) {
		t.Errorf("second save differs:\n%s\n%s", b, b2)
	}
}

// A discarded file (another address, an invalid one) carries nothing into
// the next save.
func TestDiscardedPositionsCarryNothing(t *testing.T) {
	for name, body := range map[string]string{
		"other address": `{"version":1,"address":"wss://other/ws","top":1,"users":{}}`,
		"bad users":     `{"version":1,"address":"wss://chat.example/ws","top":1,"users":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := positionsPath(t)
			if err := WritePrivate(path, []byte(body)); err != nil {
				t.Fatal(err)
			}
			p, how, err := LoadPositions(path, addr)
			if err != nil || how != Discarded {
				t.Fatalf("%v, %v", how, err)
			}
			p.SetCheckpoint("ada", "general", "1")
			if err := p.Save(); err != nil {
				t.Fatal(err)
			}
			if b, _ := os.ReadFile(path); strings.Contains(string(b), "top") {
				t.Errorf("carried: %s", b)
			}
		})
	}
}

// Snapshot, the UI's later write, keeps unknown keys as Save does.
func TestSnapshotKeepsUnknownPositionKeys(t *testing.T) {
	path := positionsPath(t)
	if err := WritePrivate(path, []byte(`{"version":1,"address":"wss://chat.example/ws","top":"t","users":{"ada":{"rooms":{"g":{"checkpoint":"1","r":2}}}}}`)); err != nil {
		t.Fatal(err)
	}
	p, _, err := LoadPositions(path, addr)
	if err != nil {
		t.Fatal(err)
	}
	p.SetRead("ada", "g", "7")
	_, data, err := p.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"top": "t"`, `"r": 2`, `"read": "7"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("missing %s: %s", want, data)
		}
	}
}

// A missing file carries nothing.
func TestMissingPositionsCarryNothing(t *testing.T) {
	p, how, err := LoadPositions(positionsPath(t), addr)
	if err != nil || how != Missing {
		t.Fatalf("%v, %v", how, err)
	}
	p.SetCheckpoint("ada", "g", "1")
	p.SetRead("ada", "g", "2")
	p.SetActiveRoom("ada", "g")
	_, data, err := p.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	// Only the known keys, at each level unknown members are kept at.
	var top map[string]any
	if err := json.Unmarshal(data, &top); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	keys := func(m any) []string {
		mm, _ := m.(map[string]any)
		return slices.Sorted(maps.Keys(mm))
	}
	user, _ := top["users"].(map[string]any)
	ada, _ := user["ada"].(map[string]any)
	rooms, _ := ada["rooms"].(map[string]any)
	for _, c := range []struct {
		level string
		m     any
		want  []string
	}{
		{"top", top, []string{"address", "users", "version"}},
		{"user", ada, []string{"active_room", "rooms"}},
		{"room", rooms["g"], []string{"checkpoint", "read"}},
	} {
		if got := keys(c.m); !slices.Equal(got, c.want) {
			t.Errorf("%s keys %v, want %v: %s", c.level, got, c.want, data)
		}
	}
}

// Position stays comparable with == (F3): this fails to compile otherwise.
var _ = map[Position]bool{}

// A save that would write the stored unknown members past positionsLimit
// (a compact file, written out indented, grows) writes the known keys
// only, so the file still loads, wherever the members are; and they stay
// dropped (docs/DESIGN.md §7.7).
func TestSaveDropsUnknownKeysOverLimit(t *testing.T) {
	big := `"bulk":[` + strings.Repeat("1,", 1500000) + `1]`
	for name, stored := range map[string]string{
		"top":  `{"version":1,"address":"wss://chat.example/ws",` + big + `,"users":{"ada":{"rooms":{"general":{"checkpoint":"1"}}}}}`,
		"user": `{"version":1,"address":"wss://chat.example/ws","users":{"ada":{` + big + `,"rooms":{"general":{"checkpoint":"1"}}}}}`,
		"room": `{"version":1,"address":"wss://chat.example/ws","users":{"ada":{"rooms":{"general":{"checkpoint":"1",` + big + `}}}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := positionsPath(t)
			if len(stored) >= positionsLimit {
				t.Fatalf("stored file %d bytes, want under the limit", len(stored))
			}
			if err := WritePrivate(path, []byte(stored)); err != nil {
				t.Fatal(err)
			}
			p, how, err := LoadPositions(path, addr)
			if err != nil || how != Loaded {
				t.Fatalf("%v, %v", how, err)
			}
			p.SetCheckpoint("ada", "general", "2")
			if err := p.Save(); err != nil {
				t.Fatal(err)
			}
			if _, b, err := p.Snapshot(); err != nil || strings.Contains(string(b), `"bulk"`) {
				t.Errorf("a later snapshot brings them back: %v", err)
			}
			p, how, err = LoadPositions(path, addr)
			if err != nil || how != Loaded {
				t.Fatalf("after the save: %v, %v", how, err)
			}
			if got := p.Rooms("ada")["general"].Checkpoint; got != "2" {
				t.Errorf("checkpoint %q", got)
			}
			if b, _ := os.ReadFile(path); strings.Contains(string(b), `"bulk"`) {
				t.Errorf("unknown key over the limit kept")
			}
		})
	}
}

// A save whose rooms would take the file past positionsLimit (room ids have
// no length bound) leaves out the rooms with the longest ids until it fits,
// so the file still loads and the rooms with short ids keep their
// positions (docs/DESIGN.md §7.7: a lost position costs a fetch).
func TestSaveOverLimitDropsLongestIDRooms(t *testing.T) {
	path := positionsPath(t)
	p, _, err := LoadPositions(path, addr)
	if err != nil {
		t.Fatal(err)
	}
	short := []string{"general", "random", "dev"}
	for _, id := range short {
		p.SetCheckpoint("ada", id, "7")
		p.SetRead("bob", id, "5")
	}
	// 60 ids of 70 to 129 KiB: about 6 MiB in all.
	long := map[string]int{}
	for i := range 60 {
		id := fmt.Sprintf("%02d", i) + strings.Repeat("r", (70+i)<<10)
		long[id] = len(id)
		user := "ada"
		if i%2 == 1 {
			user = "bob"
		}
		p.SetCheckpoint(user, id, "9")
	}
	if err := p.Save(); err != nil {
		t.Fatalf("save: %v", err)
	}
	if b, err := os.ReadFile(path); err != nil || len(b) > positionsLimit {
		t.Fatalf("file %d bytes, %v: want at most %d", len(b), err, positionsLimit)
	}
	got, how, err := LoadPositions(path, addr)
	if err != nil || how != Loaded {
		t.Fatalf("load after the save: %v, %v", how, err)
	}
	for _, id := range short {
		if got.Rooms("ada")[id].Checkpoint != "7" || got.Rooms("bob")[id].Read != "5" {
			t.Errorf("room %q lost its positions", id)
		}
	}
	// Every kept long id is shorter than every dropped one.
	kept := map[string]bool{}
	for _, u := range []string{"ada", "bob"} {
		for id := range got.Rooms(u) {
			if _, ok := long[id]; ok {
				kept[id] = true
			}
		}
	}
	if len(kept) == 0 || len(kept) == len(long) {
		t.Fatalf("kept %d of %d long rooms: want some, not all", len(kept), len(long))
	}
	for id, n := range long {
		if kept[id] {
			continue
		}
		for k := range kept {
			if len(k) > n {
				t.Errorf("kept a %d-byte id, dropped a %d-byte one", len(k), n)
			}
		}
	}
}

// A positions file one byte over positionsLimit, which earlier builds
// wrote, reads as Discarded (WasOversized), not as an error that stops
// every later run, and the next save replaces it; one of exactly the
// limit loads.
func TestLoadOversizedPositionsIsDiscarded(t *testing.T) {
	path := positionsPath(t)
	// A file of n bytes, a valid one, padded by an unknown key.
	file := func(n int) []byte {
		head := `{"version":1,"address":"` + addr + `","users":{"ada":{"rooms":{"general":{"checkpoint":"1"}}}},"pad":"`
		return []byte(head + strings.Repeat("x", n-len(head)-2) + `"}`)
	}
	if err := WritePrivate(path, file(positionsLimit)); err != nil {
		t.Fatal(err)
	}
	if p, how, err := LoadPositions(path, addr); err != nil || how != Loaded || p.WasOversized() || p.Rooms("ada")["general"].Checkpoint != "1" {
		t.Fatalf("exactly the limit: %v, %v", how, err)
	}
	if err := WritePrivate(path, file(positionsLimit+1)); err != nil {
		t.Fatal(err)
	}
	p, how, err := LoadPositions(path, addr)
	if err != nil || how != Discarded || p == nil || !p.WasOversized() {
		t.Fatalf("one past the limit: got %v, %v: want Discarded and oversized", how, err)
	}
	if len(p.Users()) != 0 {
		t.Errorf("a discarded file carries users %v", p.Users())
	}
	p.SetCheckpoint("ada", "general", "2")
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	if p, how, err := LoadPositions(path, addr); err != nil || how != Loaded || p.Rooms("ada")["general"].Checkpoint != "2" {
		t.Errorf("after the save: %v, %v", how, err)
	}
}

// An oversized file of a newer version is still ErrNewerPositions: it is
// never discarded and written over (docs/DESIGN.md §7.7), wherever its
// version key is.
func TestLoadOversizedNewerPositionsIsNewer(t *testing.T) {
	pad := `"bulk":"` + strings.Repeat("x", positionsLimit) + `"`
	for name, body := range map[string]string{
		"first": `{"version":2,` + pad + `}`,
		"last":  `{` + pad + `,"version":2}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := positionsPath(t)
			if err := WritePrivate(path, []byte(body)); err != nil {
				t.Fatal(err)
			}
			if _, _, err := LoadPositions(path, addr); !errors.Is(err, ErrNewerPositions) {
				t.Errorf("got %v, want ErrNewerPositions", err)
			}
		})
	}
}

// F1: with no room entries left, active_room values go, longest first; the
// shorter ones stay. Rooms go before them.
func TestSaveOverLimitDropsLongestActiveRoomsLast(t *testing.T) {
	path := positionsPath(t)
	p, _, err := LoadPositions(path, addr)
	if err != nil {
		t.Fatal(err)
	}
	p.SetCheckpoint("ada", "general", "7")
	for i := range 3 {
		p.SetActiveRoom(fmt.Sprintf("u%d", i), strings.Repeat("a", (2<<20)+i*1000))
	}
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || len(b) > positionsLimit {
		t.Fatalf("file %d bytes, %v", len(b), err)
	}
	got, how, err := LoadPositions(path, addr)
	if err != nil || how != Loaded {
		t.Fatalf("%v, %v", how, err)
	}
	// Rooms go before active rooms, so the short room is gone too.
	if n := len(got.Rooms("ada")); n != 0 {
		t.Errorf("%d room entries kept, want none: rooms go before active rooms", n)
	}
	if got.ActiveRoom("u0") == "" || got.ActiveRoom("u1") != "" || got.ActiveRoom("u2") != "" {
		t.Errorf("active rooms kept: %d %d %d, want the shortest only", len(got.ActiveRoom("u0")), len(got.ActiveRoom("u1")), len(got.ActiveRoom("u2")))
	}
}

// F1: a user id over the limit loses its entry instead of failing every
// save: the room it holds goes first, then the empty user is removed. The
// other users stay.
func TestSaveHugeUserIDLosesItsEntry(t *testing.T) {
	path := positionsPath(t)
	p, _, err := LoadPositions(path, addr)
	if err != nil {
		t.Fatal(err)
	}
	p.SetCheckpoint("ada", "general", "7")
	p.SetCheckpoint(strings.Repeat("u", positionsLimit+1), "general-and-more", "1")
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || len(b) > positionsLimit {
		t.Fatalf("file %d bytes, %v", len(b), err)
	}
	got, how, err := LoadPositions(path, addr)
	if err != nil || how != Loaded {
		t.Fatalf("%v, %v", how, err)
	}
	if got.Rooms("ada")["general"].Checkpoint != "7" || len(got.f.Users) != 1 {
		t.Errorf("users %d, ada %v: want only ada, with her room", len(got.f.Users), got.Rooms("ada"))
	}
}

// F1: user entries left holding nothing (dead user ids, as after user_id
// changes) are removed and counted, so they never push a live user's
// position out.
func TestSaveEmptiedUsersDoNotFillTheFile(t *testing.T) {
	path := positionsPath(t)
	var sb strings.Builder
	sb.WriteString(`{"version":1,"address":"` + addr + `","users":{"live":{"rooms":{"general":{"checkpoint":"7"}}}`)
	for i := range 14 {
		fmt.Fprintf(&sb, `,"%02d%s":{"rooms":{}}`, i, strings.Repeat("d", 300<<10))
	}
	sb.WriteString(`}}`)
	if sb.Len() <= positionsLimit {
		t.Fatalf("setup: %d bytes", sb.Len())
	}
	p, _, err := LoadPositions(path, addr)
	if err != nil {
		t.Fatal(err)
	}
	// The file is written as it is (over the limit it would not read
	// back), so load the entries through the parser.
	f, ok, err := parsePositions([]byte(sb.String()), addr)
	if err != nil || !ok {
		t.Fatalf("%v, %v", ok, err)
	}
	p.f = f
	p.SetCheckpoint("live", "random", "9")
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	if p.LeftOut() != 0 {
		t.Errorf("%d rooms left out for dead users", p.LeftOut())
	}
	got, how, err := LoadPositions(path, addr)
	if err != nil || how != Loaded {
		t.Fatalf("%v, %v", how, err)
	}
	if len(got.f.Users) != 1 || len(got.Rooms("live")) != 2 {
		t.Errorf("%d users, live rooms %v", len(got.f.Users), got.Rooms("live"))
	}
}

// F1: what no trimming can help (here an address over the limit) is an
// error, and the old file stays. The guard: ids alone cannot reach it.
func TestSaveUntrimmableKeepsOldFile(t *testing.T) {
	path := positionsPath(t)
	p, _, err := LoadPositions(path, addr)
	if err != nil {
		t.Fatal(err)
	}
	p.SetCheckpoint("ada", "general", "7")
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	old, _ := os.ReadFile(path)
	p.f.Address = strings.Repeat("a", positionsLimit+1)
	if err := p.Save(); !errors.Is(err, ErrPositionsTooLarge) {
		t.Fatalf("Save: %v, want ErrPositionsTooLarge", err)
	}
	if now, _ := os.ReadFile(path); string(now) != string(old) {
		t.Errorf("the old file changed")
	}
}

// N139: a compact trim-then-load: the file written past the limit reads
// back, the longest room id is the one left out, and a short one stays.
func TestN139_PositionsFileStaysWithinLimit(t *testing.T) {
	path := positionsPath(t)
	p, _, err := LoadPositions(path, addr)
	if err != nil {
		t.Fatal(err)
	}
	p.SetCheckpoint("ada", "general", "7")
	p.SetCheckpoint("ada", strings.Repeat("r", positionsLimit), "9")
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	got, how, err := LoadPositions(path, addr)
	if err != nil || how != Loaded {
		t.Fatalf("%v, %v", how, err)
	}
	if r := got.Rooms("ada"); len(r) != 1 || r["general"].Checkpoint != "7" {
		t.Errorf("rooms after load: %v", r)
	}
}

// F1: what a snapshot leaves out is gone from memory, and counted; the
// next snapshot agrees with the file. F2: the marshals do not grow with the
// rooms left out.
func TestSnapshotLeftOutIsForgotten(t *testing.T) {
	p, _, err := LoadPositions(positionsPath(t), addr)
	if err != nil {
		t.Fatal(err)
	}
	p.SetCheckpoint("ada", "general", "7")
	for i := range 5000 {
		p.SetCheckpoint("ada", fmt.Sprintf("%05d", i)+strings.Repeat("r", 2000), "9")
	}
	before := marshals.Load()
	_, b1, err := p.Snapshot()
	if err != nil || len(b1) > positionsLimit {
		t.Fatalf("%d bytes, %v", len(b1), err)
	}
	if n := marshals.Load() - before; n > 5 {
		t.Errorf("%d whole-file marshals", n)
	}
	left := p.LeftOut()
	if left == 0 || left == 5000 {
		t.Fatalf("left out %d", left)
	}
	if got := len(p.Rooms("ada")); got != 5001-left {
		t.Errorf("%d rooms in memory, want %d", got, 5001-left)
	}
	_, b2, err := p.Snapshot()
	if err != nil || string(b1) != string(b2) || p.LeftOut() != 0 {
		t.Errorf("second snapshot differs or leaves out %d: %v", p.LeftOut(), err)
	}
}

// F3: only a top-level version counts; a nested "version" key does not.
func TestLoadOversizedNestedVersionIsDiscarded(t *testing.T) {
	path := positionsPath(t)
	body := `{"version":1,"address":"` + addr + `","users":{"ada":{"rooms":{"g":{"version":5,"version":9}}}},"bulk":"` +
		strings.Repeat("x", positionsLimit) + `"}`
	if err := WritePrivate(path, []byte(body)); err != nil {
		t.Fatal(err)
	}
	if _, how, err := LoadPositions(path, addr); err != nil || how != Discarded {
		t.Errorf("%v, %v", how, err)
	}
	// An escaped top-level key still counts.
	body = `{"vers\u0069on":3,"bulk":"` + strings.Repeat("x", positionsLimit) + `"}`
	if err := WritePrivate(path, []byte(body)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadPositions(path, addr); !errors.Is(err, ErrNewerPositions) {
		t.Errorf("got %v, want ErrNewerPositions", err)
	}
}

// F3: an oversized newer file is not written over by a caller that opens it.
func TestOpenPositionsOversizedNewerStaysUnwritten(t *testing.T) {
	sd := filepath.Join(t.TempDir(), "state")
	dir, err := EnsureServerDir(sd, addr)
	if err != nil {
		t.Fatal(err)
	}
	path := TailFile(dir, "default")
	body := `{"version":2,"bulk":"` + strings.Repeat("x", positionsLimit) + `"}`
	if err := WritePrivate(path, []byte(body)); err != nil {
		t.Fatal(err)
	}
	o, _, readErr := OpenPositions(sd, addr, "default")
	if !errors.Is(readErr, ErrNewerPositions) || o.Positions != nil || o.Lock != nil {
		t.Fatalf("%v %v %v", readErr, o.Positions, o.Lock)
	}
	if b, _ := os.ReadFile(path); string(b) != body {
		t.Errorf("file changed")
	}
}

// F3: the safety check still comes first, at any size.
func TestLoadOversizedUnsafeIsUnsafe(t *testing.T) {
	big := []byte(`{"version":1,"bulk":"` + strings.Repeat("x", positionsLimit) + `"}`)
	t.Run("mode", func(t *testing.T) {
		path := positionsPath(t)
		if err := os.WriteFile(path, big, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, _, err := LoadPositions(path, addr); !errors.Is(err, ErrUnsafe) {
			t.Errorf("got %v", err)
		}
	})
	t.Run("symlink", func(t *testing.T) {
		path := positionsPath(t)
		target := filepath.Join(filepath.Dir(path), "target")
		if err := os.WriteFile(target, big, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
		if _, _, err := LoadPositions(path, addr); !errors.Is(err, ErrUnsafe) {
			t.Errorf("got %v", err)
		}
	})
}

// scanVersion never fails on bytes it is given, and agrees with the decoder
// on every input the decoder reads (a null version included).
func FuzzScanVersion(f *testing.F) {
	for _, s := range []string{``, `{`, `{"version":2}`, `{"a":{"version":9},"version":1}`, `{"vers\u0069on":3}`, `["version",2]`, `{"version":-1e3}`, `{"version":5,"version":null}`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		got, err := scanVersion(bufio.NewReader(bytes.NewReader(b)))
		if err != nil {
			t.Fatal(err)
		}
		// The decoder's reading, as parsePositions does it.
		var v struct {
			Version int `json:"version"`
		}
		if json.Unmarshal(b, &v, jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true)) != nil || v.Version > 1<<30 || v.Version < -1<<30 {
			return
		}
		if got != v.Version {
			t.Errorf("scanVersion %d, the decoder %d", got, v.Version)
		}
	})
}

// fix-positions-trim-live-user (N139): past the limit, a user that is not
// the live one (SetLive) loses its entries before the live user loses
// any. Here a dead user_id ("old", as after an N70 change) holds a copy of
// each of the live user's long-id rooms; the tie by user id alone drops
// ada's copy first, as "ada" < "old".
func TestSaveOverLimitKeepsLiveUserRooms(t *testing.T) {
	path := positionsPath(t)
	p, _, err := LoadPositions(path, addr)
	if err != nil {
		t.Fatal(err)
	}
	// 30 ids of 70 to 99 KiB: about 2.5 MiB a user, 5 MiB for both.
	var ids []string
	for i := range 30 {
		id := fmt.Sprintf("%02d", i) + strings.Repeat("r", (70+i)<<10)
		ids = append(ids, id)
		p.SetCheckpoint("ada", id, "9")
		p.SetCheckpoint("old", id, "8")
	}
	p.SetCheckpoint("ada", "general", "7")
	p.SetLive("ada")
	if err := p.Save(); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, how, err := LoadPositions(path, addr)
	if err != nil || how != Loaded {
		t.Fatalf("load after the save: %v, %v", how, err)
	}
	ada := got.Rooms("ada")
	lost := 0
	for _, id := range append(ids, "general") {
		if _, ok := ada[id]; !ok {
			lost++
		}
	}
	if lost > 0 {
		t.Errorf("the live user lost %d of %d rooms; the dead user kept %d", lost, len(ids)+1, len(got.Rooms("old")))
	} // LeftOut counts only the live user's rooms: the dead user's go
	// without a word.
	if n := p.LeftOut(); n != 0 {
		t.Errorf("LeftOut %d: want 0, the live user lost no room", n)
	}
}

// fix-positions-trim-live-user (N139): a dead user with a multi-MiB id and
// a short room id goes before any of the live user's rooms, though its
// room id is the shortest: its id's bytes are freed with its entry.
func TestSaveHugeDeadUserIDGoesBeforeLiveRooms(t *testing.T) {
	path := positionsPath(t)
	p, _, err := LoadPositions(path, addr)
	if err != nil {
		t.Fatal(err)
	}
	p.SetCheckpoint(strings.Repeat("u", 3<<20), "dm", "1")
	// 20 ids of 70 to 89 KiB: about 1.5 MiB.
	var ids []string
	for i := range 20 {
		id := fmt.Sprintf("%02d", i) + strings.Repeat("r", (70+i)<<10)
		ids = append(ids, id)
		p.SetCheckpoint("ada", id, "9")
	}
	p.SetLive("ada")
	if err := p.Save(); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, how, err := LoadPositions(path, addr)
	if err != nil || how != Loaded {
		t.Fatalf("load after the save: %v, %v", how, err)
	}
	if n := len(got.Rooms("ada")); n != len(ids) || len(got.f.Users) != 1 {
		t.Errorf("users %d, ada kept %d of %d rooms: want only ada, with all her rooms", len(got.f.Users), n, len(ids))
	}
}

// bigRooms gives user a checkpoint in n rooms whose ids are base, base+1,
// ... KiB long, and returns the ids, shortest first.
func bigRooms(p *Positions, user string, n, base int) []string {
	var ids []string
	for i := range n {
		id := fmt.Sprintf("%02d", i) + strings.Repeat("r", (base+i)<<10)
		ids = append(ids, id)
		p.SetCheckpoint(user, id, "9")
	}
	return ids
}

// N139: a live user too big to fit alone loses its rooms, longest id
// first, only once every other user's entry is gone; its active_room
// stays while a room is left. A second SetLive moves the live mark.
func TestSaveOverLimitLiveUserTooBig(t *testing.T) {
	p, _, err := LoadPositions(positionsPath(t), addr)
	if err != nil {
		t.Fatal(err)
	}
	ids := bigRooms(p, "ada", 60, 90) // about 7 MiB
	p.SetActiveRoom("ada", "general")
	p.SetCheckpoint("bob", "dm", "1")
	p.SetActiveRoom("bob", "dm")
	p.SetLive("ada")
	if _, _, err := p.Snapshot(); err != nil {
		t.Fatal(err)
	}
	if got := p.Users(); !slices.Equal(got, []string{"ada"}) {
		t.Fatalf("users %v, want the live one only", got)
	}
	kept := p.Rooms("ada")
	if len(kept) == 0 || len(kept) == len(ids) || p.ActiveRoom("ada") != "general" {
		t.Fatalf("kept %d rooms, active %q", len(kept), p.ActiveRoom("ada"))
	}
	for i, id := range ids {
		if _, ok := kept[id]; ok != (i < len(kept)) {
			t.Errorf("room %d kept %v: want the shortest %d", i, ok, len(kept))
		}
	}
	if p.LeftOut() != len(ids)-len(kept) {
		t.Errorf("LeftOut %d, lost %d", p.LeftOut(), len(ids)-len(kept))
	}

	// bob is live now: ada's rooms go first, though bob's are shorter.
	bob := bigRooms(p, "bob", 20, 70)
	p.SetLive("bob")
	if _, _, err := p.Snapshot(); err != nil {
		t.Fatal(err)
	}
	if n := len(p.Rooms("bob")); n != len(bob) || p.LeftOut() != 0 {
		t.Errorf("bob kept %d of %d rooms, LeftOut %d", n, len(bob), p.LeftOut())
	}
	if n := len(p.Rooms("ada")); n >= len(kept) {
		t.Errorf("ada kept %d of %d rooms: want fewer", n, len(kept))
	}
}

// N139: a live user's active_room goes last, after every other user's
// entry and its own rooms.
func TestSaveOverLimitLiveActiveRoomGoesLast(t *testing.T) {
	p, _, err := LoadPositions(positionsPath(t), addr)
	if err != nil {
		t.Fatal(err)
	}
	p.SetActiveRoom("ada", strings.Repeat("a", positionsLimit))
	p.SetCheckpoint("ada", "general", "7")
	p.SetActiveRoom("zed", "x")
	p.SetCheckpoint("zed", "dm", "1")
	p.SetLive("ada")
	if _, _, err := p.Snapshot(); err != nil {
		t.Fatal(err)
	}
	if len(p.Users()) != 0 || p.LeftOut() != 1 {
		t.Errorf("users %v, LeftOut %d: want none left, 1 live room", p.Users(), p.LeftOut())
	}
}

// N139: a live user with no entry in the file: the order is as with no
// live user, and nothing is counted, as the run loses nothing.
func TestSaveOverLimitLiveUserWithoutEntry(t *testing.T) {
	var files [2]string
	for i, live := range []string{"", "nobody"} {
		p, _, err := LoadPositions(positionsPath(t), addr)
		if err != nil {
			t.Fatal(err)
		}
		bigRooms(p, "ada", 30, 70)
		bigRooms(p, "old", 30, 70)
		p.SetActiveRoom("old", "general")
		p.SetLive(live)
		_, b, err := p.Snapshot()
		if err != nil {
			t.Fatalf("live %q: %v", live, err)
		}
		files[i] = string(b)
		if (p.LeftOut() == 0) != (live != "") {
			t.Errorf("live %q: LeftOut %d", live, p.LeftOut())
		}
	}
	if files[0] != files[1] {
		t.Error("the order differs from that with no live user")
	}
}

// N139: LeftOut counts the live user's rooms only, and every room with no
// live user named.
func TestSnapshotLeftOutCountsLiveUser(t *testing.T) {
	for _, c := range []struct {
		live string
		want int
	}{{"ada", 2}, {"", 5}} {
		t.Run("live="+c.live, func(t *testing.T) {
			p, _, err := LoadPositions(positionsPath(t), addr)
			if err != nil {
				t.Fatal(err)
			}
			// Three dead rooms of 2 MiB, and four live rooms of 1.5 MiB of
			// which two fit: with no live user, the three and then two.
			for i := range 3 {
				p.SetCheckpoint("old", fmt.Sprint(i)+strings.Repeat("o", 2<<20), "1")
			}
			for i := range 4 {
				p.SetCheckpoint("ada", fmt.Sprint(i)+strings.Repeat("a", 3<<19), "1")
			}
			p.SetLive(c.live)
			if _, _, err := p.Snapshot(); err != nil {
				t.Fatal(err)
			}
			if p.LeftOut() != c.want {
				t.Errorf("LeftOut %d, want %d (ada %d rooms, old %d)", p.LeftOut(), c.want, len(p.Rooms("ada")), len(p.Rooms("old")))
			}
		})
	}
}

// F5: with a live user named, the whole-file marshals of a Snapshot do not
// grow with the rooms or users left out.
func TestSnapshotLiveUserBoundedMarshals(t *testing.T) {
	p, _, err := LoadPositions(positionsPath(t), addr)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 5000 {
		user := []string{"ada", "bob", "cyd", "dee"}[i%4]
		p.SetCheckpoint(user, fmt.Sprintf("%05d", i)+strings.Repeat("r", 5000), "9")
		p.SetActiveRoom(user, strings.Repeat("a", 1<<20))
	}
	p.SetLive("ada")
	before := marshals.Load()
	_, b, err := p.Snapshot()
	if err != nil || len(b) > positionsLimit {
		t.Fatalf("%d bytes, %v", len(b), err)
	}
	// The first, then rooms and active_room values for the other users and
	// for the live one (no unknown keys or empty users here, which add one
	// each).
	if n := marshals.Load() - before; n > 5 {
		t.Errorf("%d whole-file marshals", n)
	}
}
