package persist

import (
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
