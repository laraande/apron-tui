package auth

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/persist"
)

const testAddr = "wss://chat.example/"

func busy(t *testing.T, s *Store) bool {
	t.Helper()
	b, err := s.Busy(testAddr)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func has(t *testing.T, s *Store) bool {
	t.Helper()
	b, err := s.Has(testAddr)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func newStore(t *testing.T) (*Store, string) {
	t.Helper()
	sd := filepath.Join(t.TempDir(), "state")
	return NewStore(sd), sd
}

func accountPath(sd string) string {
	return filepath.Join(persist.ServerDir(sd, testAddr), AccountFile)
}

// save stores a directly, as a finished login would.
func save(t *testing.T, s *Store, a Account) {
	t.Helper()
	h, err := s.Lock(t.Context(), testAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Unlock()
	if err := h.Save(a); err != nil {
		t.Fatal(err)
	}
}

// S-L5: account files are 0600 in a 0700 directory.
func TestAccountFileModes(t *testing.T) {
	s, sd := newStore(t)
	save(t, s, Account{Scheme: "token", Token: "t1", UserID: "ada"})
	fi, err := os.Lstat(accountPath(sd))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("account.json: %v, %v", fi.Mode(), err)
	}
	for _, d := range []string{sd, filepath.Dir(filepath.Dir(accountPath(sd))), filepath.Dir(accountPath(sd))} {
		if fi, err := os.Lstat(d); err != nil || fi.Mode().Perm() != 0o700 {
			t.Errorf("%s: %v, %v", d, fi.Mode(), err)
		}
	}
	a, ok, err := s.Load(testAddr)
	if err != nil || !ok || a != (Account{Address: testAddr, Scheme: "token", Token: "t1", UserID: "ada"}) {
		t.Errorf("Load = %+v, %v, %v", a, ok, err)
	}
	b, _ := os.ReadFile(accountPath(sd))
	if !bytes.Contains(b, []byte(`"version": 1`)) || !bytes.Contains(b, []byte(`"address": "wss://chat.example/"`)) {
		t.Errorf("file:\n%s", b)
	}
}

// S-L5: a file with another mode, or a symlink, is refused, by path.
func TestAccountFileRefused(t *testing.T) {
	s, sd := newStore(t)
	save(t, s, Account{Scheme: "token", Token: "t1"})
	p := accountPath(sd)
	if err := os.Chmod(p, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Load(testAddr); !errors.Is(err, persist.ErrUnsafe) {
		t.Errorf("0644: %v", err)
	}
	if _, err := Stored(s, testAddr).Acquire(t.Context()); !errors.Is(err, persist.ErrUnsafe) {
		t.Errorf("Acquire 0644: %v", err)
	}
	other := filepath.Join(t.TempDir(), "other.json")
	if err := os.WriteFile(other, []byte(`{"version":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	os.Remove(p)
	if err := os.Symlink(other, p); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Load(testAddr); !errors.Is(err, persist.ErrUnsafe) {
		t.Errorf("symlink: %v", err)
	}
}

func TestAccountFileContent(t *testing.T) {
	s, sd := newStore(t)
	if _, ok, err := s.Load(testAddr); ok || err != nil {
		t.Errorf("empty store: %v, %v", ok, err)
	}
	save(t, s, Account{Scheme: "token", Token: "t1"})
	p := accountPath(sd)
	for name, content := range map[string]string{
		"not JSON":        `{`,
		"no version":      `{"address":"wss://chat.example/","scheme":"guest"}`,
		"version 0":       `{"version":0,"address":"wss://chat.example/","scheme":"guest"}`,
		"version text":    `{"version":"2","address":"wss://chat.example/","scheme":"guest"}`,
		"unknown scheme":  `{"version":1,"address":"wss://chat.example/","scheme":"magic"}`,
		"token without":   `{"version":1,"address":"wss://chat.example/","scheme":"token"}`,
		"duplicate names": `{"version":1,"address":"wss://chat.example/","scheme":"token","token":"a","token":"b"}`,
	} {
		if err := persist.WritePrivate(p, []byte(content)); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.Load(testAddr); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// docs/DESIGN.md §6.2: a file that names another address is discarded.
	if err := persist.WritePrivate(p, []byte(`{"version":1,"address":"wss://other.example/","scheme":"token","token":"x"}`)); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Load(testAddr); ok || err != nil {
		t.Errorf("other address: %v, %v", ok, err)
	}
	if err := persist.WritePrivate(p, []byte(`{"version":1,"address":"wss://chat.example/","scheme":"guest","later":true}`)); err != nil {
		t.Fatal(err)
	}
	if a, ok, err := s.Load(testAddr); !ok || err != nil || a.Scheme != "guest" {
		t.Errorf("guest with an unknown key: %+v %v %v", a, ok, err)
	}
}

// docs/DESIGN.md §7.7: an account file of a newer version is refused
// with "update", never with the logout hint, and nothing overwrites it:
// not a sign-in from the store, not --save, not --save --replace.
func TestAccountFileNewer(t *testing.T) {
	s, sd := newStore(t)
	save(t, s, Account{Scheme: "token", Token: "t1", UserID: "ada"})
	p := accountPath(sd)
	// What this build refuses elsewhere in the file does not hide the
	// version: a repeated name, bytes that are not UTF-8.
	for _, b := range []string{`{"version":2,"later":1,"later":2}`, "{\"version\":2,\"later\":\"\xff\"}"} {
		if err := persist.WritePrivate(p, []byte(b)); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.Load(testAddr); !errors.Is(err, ErrNewerFile) {
			t.Errorf("%q: %v, want ErrNewerFile", b, err)
		}
	}
	// A newer version may change any key, even the type of address.
	newer := []byte(`{"version":2,"address":{"url":"wss://chat.example/"},"scheme":"webauthn","later":[1]}`)
	if err := persist.WritePrivate(p, newer); err != nil {
		t.Fatal(err)
	}
	check := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, ErrNewerFile) {
			t.Errorf("%s: %v, want ErrNewerFile", what, err)
		}
		if err != nil && bytes.Contains([]byte(err.Error()), []byte("logout")) {
			t.Errorf("%s: %q suggests logout", what, err)
		}
	}
	_, ok, err := s.Load(testAddr)
	check("Load", err)
	if ok {
		t.Error("Load: ok")
	}
	if err != nil && !bytes.Contains([]byte(err.Error()), []byte("version 2")) {
		t.Errorf("Load: %q does not name the version", err)
	}
	_, err = Stored(s, testAddr).Acquire(t.Context())
	check("Stored", err)
	for _, replace := range []bool{false, true} {
		g, err := Saving(s, testAddr, Account{Scheme: "token", Token: "invite"}, replace).Acquire(t.Context())
		check("Saving", err)
		if err == nil {
			if err := g.Signed("ada", "own", true); err != nil {
				t.Error(err) // not Fatal: the lock is still held
			}
			g.Release()
		}
	}
	if busy(t, s) {
		t.Error("the lock is still held")
	}
	if b, _ := os.ReadFile(p); !bytes.Equal(b, newer) {
		t.Errorf("the newer file was changed: %s", b)
	}
	// logout, asked for by the user, still removes it.
	if _, err := s.Remove(testAddr, false); err != nil || has(t, s) {
		t.Errorf("Remove: %v", err)
	}
}

func TestStoredNoAccountReleasesLock(t *testing.T) {
	s, sd := newStore(t)
	if _, err := Stored(s, testAddr).Acquire(t.Context()); !errors.Is(err, ErrNoAccount) {
		t.Fatalf("Acquire = %v", err)
	}
	if busy(t, s) {
		t.Error("the lock is still held")
	}
	if _, err := os.Lstat(filepath.Dir(accountPath(sd))); err == nil {
		t.Error("the server's directory was created without an account")
	}
}

// docs/DESIGN.md §7.6: a stored session saves rotations, and a result that
// changes nothing leaves the file byte-identical.
func TestStoredSavesRotation(t *testing.T) {
	s, sd := newStore(t)
	save(t, s, Account{Scheme: "token", Token: "t1", UserID: "ada"})
	c := Stored(s, testAddr)
	if c.Ephemeral() {
		t.Error("stored credentials say ephemeral")
	}
	g, err := c.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !busy(t, s) {
		t.Error("the lock is not held during the sign-in")
	}
	if g.Account().Token != "t1" {
		t.Errorf("account %+v", g.Account())
	}
	before, _ := os.ReadFile(accountPath(sd))
	if err := g.Signed("ada", "", true); err != nil {
		t.Fatal(err)
	}
	g.Release()
	g.Release()
	if after, _ := os.ReadFile(accountPath(sd)); !bytes.Equal(before, after) {
		t.Errorf("a result without a token rewrote the file:\n%s", after)
	}
	g, _ = c.Acquire(t.Context())
	if err := g.Signed("ada", "t2", true); err != nil {
		t.Fatal(err)
	}
	g.Release()
	if a, _, _ := s.Load(testAddr); a.Token != "t2" {
		t.Errorf("stored %+v, want t2", a)
	}
	// Nothing is cached: the next sign-in reads what another process saved.
	save(t, s, Account{Scheme: "token", Token: "t3", UserID: "ada"})
	g, _ = c.Acquire(t.Context())
	defer g.Release()
	if g.Account().Token != "t3" {
		t.Errorf("next sign-in uses %q, want t3", g.Account().Token)
	}
}

// docs/DESIGN.md §7.6: an ephemeral session writes nothing, and keeps a
// rotated token in memory.
func TestEphemeralWritesNothing(t *testing.T) {
	s, sd := newStore(t)
	_ = s
	c := Ephemeral(testAddr, Account{Scheme: "token", Token: "x"})
	if !c.Ephemeral() {
		t.Error("not ephemeral")
	}
	g, err := c.Acquire(t.Context())
	if err != nil || g.Account() != (Account{Address: testAddr, Scheme: "token", Token: "x"}) {
		t.Fatalf("%+v, %v", g.Account(), err)
	}
	if err := g.Signed("ada", "y", true); err != nil {
		t.Fatal(err)
	}
	g.Release()
	g, _ = c.Acquire(t.Context())
	if g.Account().Token != "y" {
		t.Errorf("rotated token not kept: %+v", g.Account())
	}
	if _, err := os.Lstat(sd); err == nil {
		t.Error("the state directory was created")
	}
}

func TestGuestResult(t *testing.T) {
	s, _ := newStore(t)
	// A guest without a token stays a guest (decision D1).
	c := Saving(s, testAddr, Account{Scheme: "guest"}, false)
	g, _ := c.Acquire(t.Context())
	if err := g.Signed("guest_1", "", true); err != nil {
		t.Fatal(err)
	}
	g.Release()
	if a, ok, _ := s.Load(testAddr); !ok || a.Scheme != "guest" || a.UserID != "guest_1" || a.Token != "" {
		t.Errorf("stored %+v", a)
	}
	// A guest result with a token signs in by token next time (§3.2.1).
	g, _ = c.Acquire(t.Context())
	if g.Account().Scheme != "guest" {
		t.Errorf("account %+v", g.Account())
	}
	if err := g.Signed("guest_2", "tok", true); err != nil {
		t.Fatal(err)
	}
	g.Release()
	if a, _, _ := s.Load(testAddr); a.Scheme != "token" || a.Token != "tok" || a.UserID != "guest_2" {
		t.Errorf("stored %+v", a)
	}
}

func TestSaving(t *testing.T) {
	s, _ := newStore(t)
	c := Saving(s, testAddr, Account{Scheme: "token", Token: "invite"}, false)
	if c.Ephemeral() {
		t.Error("--save is ephemeral")
	}
	g, err := c.Acquire(t.Context())
	if err != nil || g.Account().Token != "invite" {
		t.Fatal(g, err)
	}
	// B.3: the result's own token replaces the invite.
	if err := g.Signed("ada", "own", true); err != nil {
		t.Error(err) // not Fatal: the lock is still held
	}
	g.Release()
	if a, _, _ := s.Load(testAddr); a.Token != "own" || a.UserID != "ada" {
		t.Errorf("stored %+v", a)
	}
	// From now on it reads the store.
	save(t, s, Account{Scheme: "token", Token: "newer", UserID: "ada"})
	g, _ = c.Acquire(t.Context())
	defer g.Release()
	if g.Account().Token != "newer" {
		t.Errorf("after saving: %+v", g.Account())
	}
}

// docs/DESIGN.md §7.6: --save over another user's account needs --replace.
func TestSavingOtherUser(t *testing.T) {
	s, sd := newStore(t)
	save(t, s, Account{Scheme: "token", Token: "bobs", UserID: "bob"})
	before, _ := os.ReadFile(accountPath(sd))
	c := Saving(s, testAddr, Account{Scheme: "token", Token: "adas"}, false)
	g, _ := c.Acquire(t.Context())
	err := g.Signed("ada", "adas2", true)
	g.Release()
	var oe *OtherUserError
	if !errors.As(err, &oe) || oe.Stored != "bob" {
		t.Fatalf("Signed = %v", err)
	}
	if after, _ := os.ReadFile(accountPath(sd)); !bytes.Equal(before, after) {
		t.Error("bob's account was changed")
	}
	if !c.Ephemeral() {
		t.Error("not ephemeral after the refusal")
	}
	g, _ = c.Acquire(t.Context())
	if g.Account().Token != "adas2" {
		t.Errorf("kept %+v", g.Account())
	}
	g.Release()

	c = Saving(s, testAddr, Account{Scheme: "token", Token: "adas"}, true)
	g, _ = c.Acquire(t.Context())
	if err := g.Signed("ada", "", true); err != nil {
		t.Fatal(err)
	}
	g.Release()
	if a, _, _ := s.Load(testAddr); a.UserID != "ada" || a.Token != "adas" {
		t.Errorf("with replace: %+v", a)
	}
}

func TestSaveFailureKeepsTokenInMemory(t *testing.T) {
	s, sd := newStore(t)
	save(t, s, Account{Scheme: "token", Token: "t1", UserID: "ada"})
	c := Stored(s, testAddr)
	g, _ := c.Acquire(t.Context())
	dir := filepath.Dir(accountPath(sd))
	if err := os.Chmod(dir, 0o500); err != nil { // no new files
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(dir, 0o700) }() // best effort: the test restores it below too
	if err := g.Signed("ada", "t2", true); err == nil {
		t.Skip("the directory is writable anyway (root?)")
	}
	g.Release()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if !c.Ephemeral() {
		t.Error("not ephemeral after a failed save")
	}
	g, _ = c.Acquire(t.Context())
	defer g.Release()
	if g.Account().Token != "t2" {
		t.Errorf("the new token was lost: %+v", g.Account())
	}
}

// docs/DESIGN.md §7.6: the lock is awaited for at most 30 s.
func TestLockBusy(t *testing.T) {
	s, sd := newStore(t)
	save(t, s, Account{Scheme: "token", Token: "t1"})
	l, ok, err := persist.TryLock(filepath.Join(filepath.Dir(accountPath(sd)), LockFile))
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	defer l.Unlock()
	if !busy(t, s) {
		t.Error("Busy = false")
	}
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		if _, err := Stored(s, testAddr).Acquire(t.Context()); !errors.Is(err, ErrLockBusy) {
			t.Errorf("Acquire = %v", err)
		}
		if d := time.Since(start); d < LockWait {
			t.Errorf("gave up after %v", d)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := Stored(s, testAddr).Acquire(ctx); !errors.Is(err, context.Canceled) {
			t.Errorf("Acquire with a cancelled context = %v", err)
		}
	})
}

// N47: a token is kept only when the server offers the token scheme.
func TestN47_TokenNotOfferedNotKept(t *testing.T) {
	s, _ := newStore(t)
	c := Saving(s, testAddr, Account{Scheme: "guest"}, false)
	g, _ := c.Acquire(t.Context())
	if err := g.Signed("guest_1", "tok", false); err != nil {
		t.Fatal(err)
	}
	g.Release()
	if a, _, _ := s.Load(testAddr); a.Scheme != "guest" || a.Token != "" {
		t.Errorf("stored %+v", a)
	}
}

func TestRemoveWhileBusy(t *testing.T) {
	s, sd := newStore(t)
	save(t, s, Account{Scheme: "token", Token: "t1"})
	l, ok, err := persist.TryLock(filepath.Join(filepath.Dir(accountPath(sd)), LockFile))
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	defer l.Unlock()
	if _, err := s.Remove(testAddr, false); !errors.Is(err, ErrLockBusy) {
		t.Errorf("Remove = %v", err)
	}
	if !has(t, s) {
		t.Fatal("removed while busy")
	}
	if _, err := s.Remove(testAddr, true); err != nil {
		t.Fatal(err)
	}
	if has(t, s) {
		t.Error("force did not remove")
	}
	if _, err := s.Remove(testAddr, false); err != nil {
		t.Errorf("Remove of nothing: %v", err)
	}
}

// Busy reports an error when it cannot tell, rather than "free".
func TestBusyError(t *testing.T) {
	s, sd := newStore(t)
	save(t, s, Account{Scheme: "token", Token: "t1"})
	p := filepath.Join(filepath.Dir(accountPath(sd)), LockFile)
	if err := os.Chmod(p, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Busy(testAddr); !errors.Is(err, persist.ErrUnsafe) {
		t.Errorf("Busy = %v", err)
	}
	if _, err := s.Remove(testAddr, true); !errors.Is(err, persist.ErrUnsafe) {
		t.Errorf("Remove = %v", err)
	}
}

// S-L5: the unlocked paths check the directories too: a symlinked servers
// directory is refused by Load, Has, and Remove.
func TestUnlockedPathsCheckDirs(t *testing.T) {
	s, sd := newStore(t)
	save(t, s, Account{Scheme: "token", Token: "t1"})
	servers := filepath.Join(sd, persist.ServersDir)
	moved := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.Rename(servers, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(moved, servers); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Load(testAddr); !errors.Is(err, persist.ErrUnsafe) {
		t.Errorf("Load = %v", err)
	}
	if _, err := s.Has(testAddr); !errors.Is(err, persist.ErrUnsafe) {
		t.Errorf("Has = %v", err)
	}
	if _, err := s.Remove(testAddr, true); !errors.Is(err, persist.ErrUnsafe) {
		t.Errorf("Remove = %v", err)
	}
	if _, err := os.Lstat(filepath.Join(moved, persist.ServerKey(testAddr), AccountFile)); err != nil {
		t.Errorf("Remove went through the symlink: %v", err)
	}
}

// docs/DESIGN.md §9.6: an Account in a log shows no token.
func TestAccountLogValue(t *testing.T) {
	var b bytes.Buffer
	slog.New(slog.NewJSONHandler(&b, nil)).Info("x", "account", Account{Scheme: "token", Token: "SECRET", UserID: "ada"})
	if bytes.Contains(b.Bytes(), []byte("SECRET")) || !bytes.Contains(b.Bytes(), []byte("[redacted]")) {
		t.Errorf("log: %s", b.Bytes())
	}
}

func TestRemove(t *testing.T) {
	s, sd := newStore(t)
	if has(t, s) || busy(t, s) {
		t.Error("empty store has or is busy")
	}
	save(t, s, Account{Scheme: "token", Token: "t1"})
	if err := persist.WritePrivate(filepath.Join(filepath.Dir(accountPath(sd)), "state.json"), []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if !has(t, s) {
		t.Error("Has = false")
	}
	if _, err := s.Remove(testAddr, false); err != nil {
		t.Fatal(err)
	}
	if has(t, s) {
		t.Error("still there")
	}
	if _, err := os.Lstat(filepath.Join(sd, persist.ServersDir)); err != nil {
		t.Errorf("the servers directory went too: %v", err)
	}
}

// Remove reports what account it removed: none, a guest without a token, or
// one that may have held a token, as a file that does not read may. logout
// picks its words from it.
func TestRemoveReportsAccount(t *testing.T) {
	for _, tc := range []struct {
		name string
		file []byte // account.json written over a saved one; nil: saved as is
		dir  bool   // only the server's directory, no account file
		none bool   // nothing stored
		mode os.FileMode
		want Removed
	}{
		{name: "nothing stored", none: true},
		{name: "state without account", dir: true},
		{name: "account", want: RemovedToken},
		{name: "guest without a token", file: []byte(`{"version":1,"address":"wss://chat.example/","scheme":"guest"}`), want: RemovedGuest},
		{name: "guest with a token", file: []byte(`{"version":1,"address":"wss://chat.example/","scheme":"guest","token":"t"}`), want: RemovedToken},
		{name: "unreadable guest", file: []byte(`{"version":1,"address":"wss://chat.example/","scheme":"guest"}`), mode: 0o644, want: RemovedToken},
		{name: "garbage", file: []byte("\x00garbage"), want: RemovedToken},
		{name: "newer version", file: []byte(`{"version":2,"address":"wss://chat.example/","scheme":"guest"}`), want: RemovedToken},
		{name: "another address", file: []byte(`{"version":1,"address":"wss://other.example/","scheme":"guest"}`), want: RemovedToken},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, sd := newStore(t)
			switch {
			case tc.none:
			case tc.dir:
				if _, err := persist.EnsureServerDir(sd, testAddr); err != nil {
					t.Fatal(err)
				}
			default:
				save(t, s, Account{Scheme: "token", Token: "t1"})
				if tc.file != nil {
					if err := os.WriteFile(accountPath(sd), tc.file, 0o600); err != nil {
						t.Fatal(err)
					}
				}
				if tc.mode != 0 {
					if err := os.Chmod(accountPath(sd), tc.mode); err != nil {
						t.Fatal(err)
					}
				}
			}
			got, err := s.Remove(testAddr, false)
			if err != nil || got != tc.want {
				t.Errorf("Remove = %v, %v; want %v, nil", got, err, tc.want)
			}
			if has(t, s) {
				t.Error("still there")
			}
		})
	}
	// Forced with the lock free, the account file still decides.
	s, _ := newStore(t)
	save(t, s, Account{Scheme: "guest"})
	if got, err := s.Remove(testAddr, true); got != RemovedGuest || err != nil {
		t.Errorf("Remove forced, lock free, guest = %v, %v; want RemovedGuest, nil", got, err)
	}
	// Busy without force removes nothing and reports no account.
	s, sd := newStore(t)
	save(t, s, Account{Scheme: "token", Token: "t1"})
	l, ok, err := persist.TryLock(filepath.Join(filepath.Dir(accountPath(sd)), LockFile))
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	defer l.Unlock()
	if got, err := s.Remove(testAddr, false); got != RemovedNoAccount || !errors.Is(err, ErrLockBusy) {
		t.Errorf("Remove while busy = %v, %v", got, err)
	}
	// Forced while busy, it removes the account file and says so.
	if got, err := s.Remove(testAddr, true); got != RemovedToken || err != nil {
		t.Errorf("Remove forced while busy = %v, %v; want RemovedToken, nil", got, err)
	}
	if has(t, s) {
		t.Error("force did not remove")
	}
	// Forced past a sign-in with no account file: that sign-in may save
	// one before the directory goes, so a token may have been stored.
	s, sd = newStore(t)
	dir, err := persist.EnsureServerDir(sd, testAddr)
	if err != nil {
		t.Fatal(err)
	}
	l2, ok, err := persist.TryLock(filepath.Join(dir, LockFile))
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	defer l2.Unlock()
	if got, err := s.Remove(testAddr, true); got != RemovedToken || err != nil {
		t.Errorf("Remove forced past a sign-in, no account = %v, %v; want RemovedToken, nil", got, err)
	}
	// Forced past a sign-in, a guest without a token counts as a token too:
	// that sign-in may save one.
	s, sd = newStore(t)
	save(t, s, Account{Scheme: "guest"})
	l3, ok, err := persist.TryLock(filepath.Join(filepath.Dir(accountPath(sd)), LockFile))
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	defer l3.Unlock()
	if got, err := s.Remove(testAddr, true); got != RemovedToken || err != nil {
		t.Errorf("Remove forced past a sign-in, guest = %v, %v; want RemovedToken, nil", got, err)
	}
}

func TestOtherUserErrorText(t *testing.T) {
	if (&OtherUserError{Stored: "bob"}).Error() == "" {
		t.Error("empty")
	}
}

// N59: Passkey belongs to the identity: a sign-in as the same user keeps
// it, one as another user drops it.
func TestN59_PasskeyKeptForSameUser(t *testing.T) {
	s, _ := newStore(t)
	save(t, s, Account{Scheme: "token", Token: "t1", UserID: "ada", Passkey: true})
	c := Stored(s, testAddr)
	g, _ := c.Acquire(t.Context())
	if err := g.Signed("ada", "t2", true); err != nil {
		t.Fatal(err)
	}
	g.Release()
	if a, _, _ := s.Load(testAddr); !a.Passkey || a.Token != "t2" {
		t.Errorf("same user: %+v", a)
	}
	g, _ = c.Acquire(t.Context())
	if err := g.Signed("bob", "t3", true); err != nil {
		t.Fatal(err)
	}
	g.Release()
	if a, _, _ := s.Load(testAddr); a.Passkey || a.UserID != "bob" {
		t.Errorf("another user: %+v", a)
	}
}

// N59: a token given with tail --save (Saving), as the stored user, keeps
// the account's passkey note, as login does
// (TestN59_LoginTokenSameUserKeepsNote); with --replace too. Another user
// drops it, and so does a stored file that does not read (brief F2).
func TestN59_SavingSameUserKeepsPasskey(t *testing.T) {
	for _, replace := range []bool{false, true} {
		for _, tc := range []struct {
			name    string
			user    string
			corrupt bool // the stored file is cut short
			passkey bool
		}{
			{"same user", "ada", false, true},
			{"another user", "bob", false, false},
			// Without replace the file is kept and Signed returns the read
			// error (F4: TestSavingKeepsUnreadableAccount); with it, written over.
			{"unreadable file", "ada", true, false},
		} {
			if (tc.user == "bob" || tc.corrupt) && !replace {
				continue // refused without --replace (TestSavingOtherUser, TestSavingKeepsUnreadableAccount)
			}
			t.Run(fmt.Sprintf("replace=%v/%s", replace, tc.name), func(t *testing.T) {
				s, sd := newStore(t)
				save(t, s, Account{Scheme: "token", Token: "t1", UserID: "ada", Passkey: true})
				if tc.corrupt {
					p := accountPath(sd)
					b, err := os.ReadFile(p)
					if err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(p, b[:len(b)/2], 0o600); err != nil {
						t.Fatal(err)
					}
					if _, _, err := s.Load(testAddr); err == nil {
						t.Fatal("the cut file still loads")
					}
				}
				c := Saving(s, testAddr, Account{Scheme: "token", Token: "t2"}, replace)
				g, err := c.Acquire(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				if err := g.Signed(tc.user, "", true); err != nil {
					t.Fatal(err)
				}
				g.Release()
				a, ok, err := s.Load(testAddr)
				if err != nil || !ok {
					t.Fatalf("load: %v %v", ok, err)
				}
				if a.Token != "t2" || a.UserID != tc.user || a.Passkey != tc.passkey {
					t.Errorf("stored %+v; want token t2, user %s, passkey %v", a, tc.user, tc.passkey)
				}
			})
		}
	}
}

// BACKLOG "tail --save writes over an account file it cannot read": under
// the lock, Signed of a Saving session keeps an account file that does not
// read, unless replace; the result is then kept in memory. The file is
// broken after Acquire, so Signed is the one to meet it.
func TestSavingKeepsUnreadableAccount(t *testing.T) {
	for _, how := range []string{"invalid", "mode", "symlink"} {
		for _, replace := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s replace=%v", how, replace), func(t *testing.T) {
				s, sd := newStore(t)
				save(t, s, Account{Scheme: "token", Token: "bobs", UserID: "bob"})
				c := Saving(s, testAddr, Account{Scheme: "token", Token: "adas"}, replace)
				g, err := c.Acquire(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				p := accountPath(sd)
				target := ""
				switch how {
				case "invalid":
					if err := persist.WritePrivate(p, []byte(`{"version":1,"scheme":"tok`)); err != nil {
						t.Fatal(err)
					}
				case "mode":
					if err := os.Chmod(p, 0o644); err != nil {
						t.Fatal(err)
					}
				case "symlink":
					target = filepath.Join(t.TempDir(), "elsewhere.json")
					if err := os.Rename(p, target); err != nil {
						t.Fatal(err)
					}
					if err := os.Symlink(target, p); err != nil {
						t.Fatal(err)
					}
				}
				before, _ := os.ReadFile(p)
				serr := g.Signed("ada", "", true)
				g.Release()
				if !replace {
					if serr == nil {
						t.Error("Signed = nil; want the read error")
					}
					if !c.Ephemeral() {
						t.Error("the credentials still save")
					}
					if after, _ := os.ReadFile(p); !bytes.Equal(before, after) {
						t.Errorf("the account file changed: %s", after)
					}
					if fi, err := os.Lstat(p); err != nil || (target != "") != (fi.Mode()&os.ModeSymlink != 0) {
						t.Errorf("the file was replaced: %v", err)
					}
					return
				}
				if serr != nil {
					t.Errorf("Signed = %v", serr)
				}
				if a, ok, err := s.Load(testAddr); !ok || err != nil || a.UserID != "ada" || a.Token != "adas" {
					t.Errorf("stored %+v %v %v", a, ok, err)
				}
				if target != "" {
					if b, _ := os.ReadFile(target); !bytes.Contains(b, []byte("bobs")) {
						t.Errorf("the link's target changed: %s", b)
					}
				}
			})
		}
	}
}

// BACKLOG "tail --save refuses to replace a stored guest without a token":
// Saving follows login (D1): a stored guest without a token is replaced
// without replace, its passkey note dropped (N59); a token account of
// another user is still refused. N47: a guest result on a server that does
// not offer token replaces it as a guest, without the token.
func TestSavingReplacesTokenlessGuest(t *testing.T) {
	for _, tc := range []struct {
		name    string
		stored  Account
		given   Account
		user    string
		token   string
		offered bool
		want    Account // zero: refused, the stored one kept
	}{
		{"token over tokenless guest", Account{Scheme: "guest", UserID: "guest_1", Passkey: true}, Account{Scheme: "token", Token: "adas"}, "ada", "", true,
			Account{Address: testAddr, Scheme: "token", Token: "adas", UserID: "ada"}},
		{"guest over tokenless guest, N47", Account{Scheme: "guest", UserID: "guest_1"}, Account{Scheme: "guest"}, "guest_2", "gtok", false,
			Account{Address: testAddr, Scheme: "guest", UserID: "guest_2"}},
		{"token over guest with token", Account{Scheme: "token", Token: "g1", UserID: "guest_1"}, Account{Scheme: "token", Token: "adas"}, "ada", "", true,
			Account{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, sd := newStore(t)
			save(t, s, tc.stored)
			before, _ := os.ReadFile(accountPath(sd))
			g, err := Saving(s, testAddr, tc.given, false).Acquire(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			serr := g.Signed(tc.user, tc.token, tc.offered)
			g.Release()
			if tc.want == (Account{}) {
				var oe *OtherUserError
				if !errors.As(serr, &oe) || oe.Stored != tc.stored.UserID {
					t.Errorf("Signed = %v; want OtherUserError", serr)
				}
				if after, _ := os.ReadFile(accountPath(sd)); !bytes.Equal(before, after) {
					t.Error("the stored account changed")
				}
				return
			}
			if serr != nil {
				t.Errorf("Signed = %v", serr)
			}
			if a, ok, err := s.Load(testAddr); !ok || err != nil || a != tc.want {
				t.Errorf("stored %+v %v %v; want %+v", a, ok, err, tc.want)
			}
		})
	}
}

// docs/DESIGN.md §7.7: a newer account file that appears after Acquire is
// never written over by Signed, with or without replace; the result is
// kept in memory (found by the code and spec reviews of this fix).
func TestSavingKeepsNewerAccountUnderLock(t *testing.T) {
	for _, replace := range []bool{false, true} {
		t.Run(fmt.Sprintf("replace=%v", replace), func(t *testing.T) {
			s, sd := newStore(t)
			save(t, s, Account{Scheme: "token", Token: "bobs", UserID: "bob"})
			c := Saving(s, testAddr, Account{Scheme: "token", Token: "adas"}, replace)
			g, err := c.Acquire(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			newer := []byte(`{"version":2,"address":"` + testAddr + `","scheme":"later"}`)
			if err := persist.WritePrivate(accountPath(sd), newer); err != nil {
				t.Fatal(err)
			}
			serr := g.Signed("ada", "", true)
			g.Release()
			if !errors.Is(serr, ErrNewerFile) {
				t.Errorf("Signed = %v; want ErrNewerFile", serr)
			}
			if !c.Ephemeral() {
				t.Error("the credentials still save")
			}
			if b, _ := os.ReadFile(accountPath(sd)); !bytes.Equal(b, newer) {
				t.Errorf("the newer file was changed: %s", b)
			}
		})
	}
}

// readAccountMap decodes account.json as plain JSON, for the keys this
// build does not know.
func readAccountMap(t *testing.T, sd string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(accountPath(sd))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	return m
}

// docs/DESIGN.md §7.7: a key a newer build added without a version bump
// survives this build's save, whether the saved account was loaded from
// the file or built afresh (a new sign-in of the same user). Another
// user's sign-in drops it, as it drops passkey (N59).
func TestSaveKeepsUnknownAccountKeys(t *testing.T) {
	const later = `{"version":1,"address":"wss://chat.example/","scheme":"token","token":"t1","user_id":"ada","later":{"x":[1,2]},"note":"kept"}`
	for _, tc := range []struct {
		name string
		acct func(h *Held) Account
		keep bool
	}{
		{"loaded then saved", func(h *Held) Account {
			a, ok, err := h.Load()
			if !ok || err != nil {
				t.Fatalf("load: %v %v", ok, err)
			}
			a.Token = "t2"
			return a
		}, true},
		{"same user afresh", func(*Held) Account {
			return Account{Scheme: "token", Token: "t2", UserID: "ada"}
		}, true},
		{"another user", func(*Held) Account {
			return Account{Scheme: "token", Token: "t2", UserID: "bob"}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, sd := newStore(t)
			save(t, s, Account{Scheme: "guest"}) // makes the directory
			if err := persist.WritePrivate(accountPath(sd), []byte(later)); err != nil {
				t.Fatal(err)
			}
			h, err := s.Lock(t.Context(), testAddr)
			if err != nil {
				t.Fatal(err)
			}
			err = h.Save(tc.acct(h))
			h.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			m := readAccountMap(t, sd)
			if m["token"] != "t2" {
				t.Errorf("token %v", m["token"])
			}
			_, hasLater := m["later"]
			_, hasNote := m["note"]
			if hasLater != tc.keep || hasNote != tc.keep {
				t.Errorf("unknown keys kept: later %v, note %v; want %v (%v)", hasLater, hasNote, tc.keep, m)
			}
			if tc.keep && fmt.Sprint(m["later"]) != "map[x:[1 2]]" {
				t.Errorf("later changed: %v", m["later"])
			}
			if a, ok, err := s.Load(testAddr); !ok || err != nil || a.Token != "t2" {
				t.Errorf("reload: %+v %v %v", a, ok, err)
			}
		})
	}
}

// What is not this address's account file of this version carries
// nothing into the save: a file of another address, an invalid one, none.
func TestSaveCarriesNothingFromAnotherFile(t *testing.T) {
	for name, content := range map[string]string{
		"other address": `{"version":1,"address":"wss://other.example/","scheme":"guest","later":1}`,
		"invalid":       `{"version":1,"address":"wss://chat.example/","scheme":"magic","later":1}`,
		"no version":    `{"address":"wss://chat.example/","scheme":"guest","later":1}`,
	} {
		t.Run(name, func(t *testing.T) {
			s, sd := newStore(t)
			save(t, s, Account{Scheme: "guest"})
			if err := persist.WritePrivate(accountPath(sd), []byte(content)); err != nil {
				t.Fatal(err)
			}
			save(t, s, Account{Scheme: "token", Token: "t2", UserID: "ada"})
			if m := readAccountMap(t, sd); m["later"] != nil || m["token"] != "t2" {
				t.Errorf("saved %v", m)
			}
		})
	}
	s, sd := newStore(t)
	save(t, s, Account{Scheme: "token", Token: "t1", UserID: "ada"})
	for k := range readAccountMap(t, sd) {
		switch k {
		case "version", "address", "scheme", "token", "user_id", "passkey":
		default:
			t.Errorf("a first save writes %q", k)
		}
	}
}

// A stored file the read refuses carries nothing, and the save still
// goes ahead with only the known keys: one over the limit or unsafe
// (what `tail --save --replace` writes over), and one of a newer
// version that appears after the check (tail refuses one it sees).
func TestSaveOverRefusedFileCarriesNothing(t *testing.T) {
	stored := `{"version":1,"address":"wss://chat.example/","scheme":"guest","user_id":"ada","later":1}`
	write := func(t *testing.T, path, content string) {
		t.Helper()
		if err := persist.WritePrivate(path, []byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	for name, setup := range map[string]func(t *testing.T, path string){
		"newer version": func(t *testing.T, path string) {
			write(t, path, `{"version":2,"address":"wss://chat.example/","scheme":"guest","user_id":"ada","later":1}`)
		},
		"over the limit": func(t *testing.T, path string) {
			write(t, path, stored[:len(stored)-1]+`,"pad":"`+strings.Repeat("x", accountLimit)+`"}`)
		},
		"wrong mode": func(t *testing.T, path string) {
			write(t, path, stored)
			if err := os.Chmod(path, 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"symlink": func(t *testing.T, path string) {
			target := filepath.Join(t.TempDir(), "elsewhere.json")
			if err := os.WriteFile(target, []byte(stored), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, path); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, sd := newStore(t)
			save(t, s, Account{Scheme: "guest"})
			setup(t, accountPath(sd))
			save(t, s, Account{Scheme: "token", Token: "t2", UserID: "ada"})
			m := readAccountMap(t, sd)
			if m["later"] != nil || m["pad"] != nil || m["token"] != "t2" || m["version"] != float64(accountVersion) {
				t.Errorf("saved %v", m)
			}
		})
	}
}

// A stored file without a user_id carries nothing to a saved user.
func TestSaveCarriesNothingFromEmptyUser(t *testing.T) {
	s, sd := newStore(t)
	save(t, s, Account{Scheme: "guest"})
	if err := persist.WritePrivate(accountPath(sd), []byte(`{"version":1,"address":"wss://chat.example/","scheme":"guest","later":1}`)); err != nil {
		t.Fatal(err)
	}
	save(t, s, Account{Scheme: "token", Token: "t2", UserID: "ada"})
	if m := readAccountMap(t, sd); m["later"] != nil || m["token"] != "t2" {
		t.Errorf("saved %v", m)
	}
}

// Account stays comparable with == (Grant.Commit and Signed compare it).
func TestAccountComparable(t *testing.T) {
	a, b := Account{Scheme: "guest"}, Account{Scheme: "guest"}
	if a != b {
		t.Error("equal accounts differ")
	}
}

// A save that would write the stored unknown members past accountLimit
// (a compact file, written out indented, grows) writes the known keys
// only: the token always lands in a file that reads (docs/DESIGN.md
// §7.7).
func TestSaveDropsUnknownKeysOverLimit(t *testing.T) {
	s, sd := newStore(t)
	save(t, s, Account{Scheme: "token", Token: "t1", UserID: "ada"})
	big := strings.Repeat("1,", 20000) + "1"
	stored := `{"version":1,"address":"wss://chat.example/","scheme":"token","token":"t1","user_id":"ada","later":[` + big + `]}`
	if len(stored) >= accountLimit {
		t.Fatalf("stored file %d bytes, want under the limit", len(stored))
	}
	if err := persist.WritePrivate(accountPath(sd), []byte(stored)); err != nil {
		t.Fatal(err)
	}
	save(t, s, Account{Scheme: "token", Token: "t2", UserID: "ada"})
	a, ok, err := s.Load(testAddr)
	if !ok || err != nil || a.Token != "t2" {
		t.Fatalf("after the save: %+v %v %v", a, ok, err)
	}
	if m := readAccountMap(t, sd); m["later"] != nil {
		t.Errorf("unknown key over the limit kept")
	}
}

// docs/DESIGN.md §7.7: a newer account file is never written over. A
// stored sign-in read the file at Acquire; one written after that by a
// writer that ignores the token lock (a restore or a sync of the state
// directory) must be kept, and the rotated token kept in memory.
func TestStoredSignedKeepsNewerAccountUnderLock(t *testing.T) {
	s, sd := newStore(t)
	save(t, s, Account{Scheme: "token", Token: "old", UserID: "ada"})
	c := Stored(s, testAddr)
	g, err := c.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	newer := []byte(`{"version":2,"address":"` + testAddr + `","scheme":"later"}`)
	if err := persist.WritePrivate(accountPath(sd), newer); err != nil {
		t.Fatal(err)
	}
	// A rotated token: the account changed, so Signed reaches its save.
	serr := g.Signed("ada", "rotated", true)
	g.Release()
	if !errors.Is(serr, ErrNewerFile) {
		t.Errorf("Signed = %v; want ErrNewerFile", serr)
	}
	if b, _ := os.ReadFile(accountPath(sd)); !bytes.Equal(b, newer) {
		t.Errorf("the newer file was changed: %s", b)
	}
	if !c.Ephemeral() {
		t.Error("the credentials still save")
	}
	g2, err := c.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer g2.Release()
	if a := g2.Account(); a.Token != "rotated" || a.UserID != "ada" {
		t.Errorf("the account kept for this run = %+v; want ada's rotated token", a)
	}
}

// A sign-in whose token lock was removed while it waited for its reply
// (logout --yes, which removes the server's directory and its lock) saves
// nothing: a new login may have made the directory and the lock again and
// stored another account, which the old sign-in must not write over. Each
// case removes the directory between Acquire and Signed, and changes the
// account (a rotated token), so that Signed reaches its save.
func TestSignedRefusesLostLock(t *testing.T) {
	cases := []struct {
		name     string
		creds    func(s *Store) *Credentials
		newLogin bool
	}{
		{"stored, a new login meanwhile", func(s *Store) *Credentials { return Stored(s, testAddr) }, true},
		{"stored, nothing stored since", func(s *Store) *Credentials { return Stored(s, testAddr) }, false},
		{"saving with replace, a new login meanwhile", func(s *Store) *Credentials {
			return Saving(s, testAddr, Account{Scheme: "token", Token: "given"}, true)
		}, true},
		{"saving with replace, nothing stored since", func(s *Store) *Credentials {
			return Saving(s, testAddr, Account{Scheme: "token", Token: "given"}, true)
		}, false},
		// Without replace, bob's account would be an other-user refusal:
		// the lost lock is found before the file is read.
		{"saving, a new login meanwhile", func(s *Store) *Credentials {
			return Saving(s, testAddr, Account{Scheme: "token", Token: "given"}, false)
		}, true},
		{"saving, nothing stored since", func(s *Store) *Credentials {
			return Saving(s, testAddr, Account{Scheme: "token", Token: "given"}, false)
		}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, sd := newStore(t)
			save(t, s, Account{Scheme: "token", Token: "old", UserID: "ada"})
			c := tc.creds(s)
			g, err := c.Acquire(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Remove(testAddr, true); err != nil {
				t.Fatal(err)
			}
			var bobs []byte
			if tc.newLogin {
				save(t, s, Account{Scheme: "token", Token: "bobs", UserID: "bob"})
				if bobs, err = os.ReadFile(accountPath(sd)); err != nil {
					t.Fatal(err)
				}
			}
			serr := g.Signed("ada", "rotated", true)
			g.Release()
			const want = "the stored account was removed or replaced during the sign-in"
			if serr == nil || !strings.Contains(serr.Error(), want) {
				t.Errorf("Signed = %v; want an error saying %q", serr, want)
			}
			b, rerr := os.ReadFile(accountPath(sd))
			switch {
			case tc.newLogin && !bytes.Equal(b, bobs):
				t.Errorf("the new login's account was written over: %s", b)
			case !tc.newLogin && !errors.Is(rerr, os.ErrNotExist):
				t.Errorf("an account file is back after the removal: %s (%v)", b, rerr)
			}
			if !c.Ephemeral() {
				t.Error("the credentials still save")
			}
			g2, err := c.Acquire(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer g2.Release()
			if a := g2.Account(); a.Token != "rotated" || a.UserID != "ada" {
				t.Errorf("the account kept for this run = %+v; want ada's rotated token", a)
			}
		})
	}
}

// F3: a stored sign-in whose result equals the account read at Acquire
// writes and reads nothing, even with a newer file present.
func TestStoredSignedUnchangedLeavesNewerFile(t *testing.T) {
	s, sd := newStore(t)
	save(t, s, Account{Scheme: "token", Token: "same", UserID: "ada"})
	c := Stored(s, testAddr)
	g, err := c.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	newer := []byte(`{"version":2,"address":"` + testAddr + `","scheme":"later"}`)
	if err := persist.WritePrivate(accountPath(sd), newer); err != nil {
		t.Fatal(err)
	}
	serr := g.Signed("ada", "same", true)
	g.Release()
	if serr != nil {
		t.Errorf("Signed = %v; want nil", serr)
	}
	if b, _ := os.ReadFile(accountPath(sd)); !bytes.Equal(b, newer) {
		t.Errorf("the file was changed: %s", b)
	}
	if c.Ephemeral() {
		t.Error("the credentials became ephemeral")
	}
}

// F4: on the stored path, what the re-read meets other than a newer file
// does not stop the save.
func TestStoredSignedSavesOverWhatTheRereadMeets(t *testing.T) {
	cases := []struct {
		name  string
		write string // "" removes the file
	}{
		{"no file", ""},
		{"an invalid file", `not json`},
		{"another address", `{"version":1,"address":"wss://other.example/","scheme":"token","token":"x","user_id":"ada"}`},
		{"another user", `{"version":1,"address":"` + testAddr + `","scheme":"token","token":"x","user_id":"bob"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, sd := newStore(t)
			save(t, s, Account{Scheme: "token", Token: "old", UserID: "ada"})
			c := Stored(s, testAddr)
			g, err := c.Acquire(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if tc.write == "" {
				if err := os.Remove(accountPath(sd)); err != nil {
					t.Fatal(err)
				}
			} else if err := persist.WritePrivate(accountPath(sd), []byte(tc.write)); err != nil {
				t.Fatal(err)
			}
			serr := g.Signed("ada", "rotated", true)
			g.Release()
			if serr != nil {
				t.Fatalf("Signed = %v", serr)
			}
			a, ok, err := s.Load(testAddr)
			if err != nil || !ok || a.Token != "rotated" || a.UserID != "ada" {
				t.Errorf("stored %+v %v %v; want ada's rotated token", a, ok, err)
			}
			if c.Ephemeral() {
				t.Error("the credentials became ephemeral")
			}
		})
	}
}

// C7: the unknown keys of the file stored at the re-read are written back
// on a stored save of the same user (docs/DESIGN.md §7.7).
func TestStoredSignedKeepsUnknownKeys(t *testing.T) {
	s, sd := newStore(t)
	save(t, s, Account{Scheme: "token", Token: "old", UserID: "ada"})
	c := Stored(s, testAddr)
	g, err := c.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	stored := `{"version":1,"address":"` + testAddr + `","scheme":"token","token":"old","user_id":"ada","later":7}`
	if err := persist.WritePrivate(accountPath(sd), []byte(stored)); err != nil {
		t.Fatal(err)
	}
	serr := g.Signed("ada", "rotated", true)
	g.Release()
	if serr != nil {
		t.Fatal(serr)
	}
	if m := readAccountMap(t, sd); m["later"] == nil || m["token"] != "rotated" {
		t.Errorf("saved %v", m)
	}
}

// An account file one byte past accountLimit is refused, by path and size,
// and never read cut; one of exactly the limit still loads.
func TestAccountFilePastLimit(t *testing.T) {
	s, sd := newStore(t)
	save(t, s, Account{Scheme: "token", Token: "t1"})
	p := accountPath(sd)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	pad := func(n int) []byte {
		return append(bytes.TrimRight(b, "\n"), bytes.Repeat([]byte(" "), n-len(bytes.TrimRight(b, "\n")))...)
	}
	if err := persist.WritePrivate(p, pad(accountLimit)); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Load(testAddr); err != nil || !ok {
		t.Fatalf("exactly the limit: %v, %v", ok, err)
	}
	if err := persist.WritePrivate(p, pad(accountLimit+1)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Load(testAddr); err == nil || !errors.Is(err, persist.ErrTooLarge) || !strings.Contains(err.Error(), p+" is larger than 64 KiB") {
		t.Errorf("one past the limit: %v", err)
	}
}

// Stores says yes only while the lock holds and the file reads as the
// account.
func TestHeldStores(t *testing.T) {
	ada := Account{Scheme: "token", Token: "A", UserID: "ada", Passkey: true}
	for _, tt := range []struct {
		name   string
		change func(t *testing.T, s *Store, path string)
		want   bool
	}{
		{"unchanged", func(*testing.T, *Store, string) {}, true},
		{"another token, by a writer that ignores the lock", func(t *testing.T, _ *Store, path string) {
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := persist.WritePrivate(path, bytes.Replace(b, []byte(`"A"`), []byte(`"B"`), 1)); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"a newer apron-tui's file", func(t *testing.T, _ *Store, path string) {
			if err := persist.WritePrivate(path, []byte(`{"version": 2}`)); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"no file", func(t *testing.T, _ *Store, path string) {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"removed, and the same account stored again", func(t *testing.T, s *Store, _ string) {
			if _, err := s.Remove(testAddr, true); err != nil {
				t.Fatal(err)
			}
			save(t, s, ada)
		}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s, sd := newStore(t)
			save(t, s, ada)
			h, err := s.Lock(t.Context(), testAddr)
			if err != nil {
				t.Fatal(err)
			}
			defer h.Unlock()
			a, _, err := h.Load()
			if err != nil {
				t.Fatal(err)
			}
			tt.change(t, s, accountPath(sd))
			if got := h.Stores(a); got != tt.want {
				t.Errorf("Stores = %v, want %v", got, tt.want)
			}
		})
	}
}
