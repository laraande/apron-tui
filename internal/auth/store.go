// Package auth holds what sign-in needs: the account and token store
// (docs/DESIGN.md §7.6, §9.6), and the pieces of a sign-in through a page
// (§4.10.1, §4.12; docs/DESIGN.md §7.3): PKCE, the page URL, the redirect
// check, the paste, and the loopback listener.
package auth

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/laraande/apron-tui/internal/persist"
)

// Files of a server's directory (docs/DESIGN.md §6.2).
const (
	AccountFile = "account.json"
	LockFile    = "token.lock"
)

// LockWait is how long a sign-in waits for the token lock before it fails
// (docs/DESIGN.md §7.6).
const LockWait = 30 * time.Second

// accountLimit bounds the size of account.json.
const accountLimit = 64 << 10

// accountVersion is the version of account.json this build reads and
// writes (docs/DESIGN.md §7.7).
const accountVersion = 1

// Errors of the account store.
var (
	// ErrNoAccount: no account is stored for the address.
	ErrNoAccount = errors.New("no account is stored for this server")
	// ErrLockBusy: another process kept the token lock for LockWait.
	ErrLockBusy = errors.New("another apron-tui process is signing in to this server")
	// ErrNewerFile: account.json was written by a newer apron-tui. It is
	// neither read nor overwritten (docs/DESIGN.md §7.7).
	ErrNewerFile = errors.New("written by a newer apron-tui")
)

// Account is what is stored for one server address (docs/DESIGN.md §7.6).
type Account struct {
	// Address is the normalized server address (addr.Normalize).
	Address string `json:"address"`
	// Scheme is the scheme of the next sign-in: "token", or "guest" for a
	// guest without a token (decision D1).
	Scheme string `json:"scheme"`
	// Token is the bearer token (§3.2.1); "" for a guest without one.
	Token string `json:"token,omitempty"`
	// UserID is the identity of the latest sign-in; "" before the first.
	UserID string `json:"user_id,omitempty"`
	// Passkey: this client signed in to UserID with a passkey, or added
	// one, so the account has one (N59: an addition then signs in with a
	// passkey first). Dropped when the identity changes.
	Passkey bool `json:"passkey,omitempty"`
}

// LogValue keeps the token out of every log (docs/DESIGN.md §9.6).
func (a Account) LogValue() slog.Value {
	t := ""
	if a.Token != "" {
		t = "[redacted]"
	}
	return slog.GroupValue(slog.String("address", a.Address), slog.String("scheme", a.Scheme),
		slog.String("token", t), slog.String("user_id", a.UserID), slog.Bool("passkey", a.Passkey))
}

// accountFile is account.json.
type accountFile struct {
	Version int `json:"version"`
	Account `json:",embed"`
	// Unknown: members a newer build added without a version bump
	// (docs/DESIGN.md §7.7). They live here, not in Account, which is
	// compared with ==; Held.Save takes them from the stored file.
	Unknown jsontext.Value `json:",embed"`
}

// valid reports whether a is something to sign in with.
func (a Account) valid() bool {
	switch a.Scheme {
	case "token":
		return a.Token != ""
	case "guest":
		return true
	}
	return false
}

// Store is the account store under the state directory: one account.json
// per server address, mode 0600, and a token.lock beside it
// (docs/DESIGN.md §7.6). The key is the normalized address, never the
// title (§1).
type Store struct{ stateDir string }

// NewStore returns the store under stateDir.
func NewStore(stateDir string) *Store { return &Store{stateDir: stateDir} }

// Held is the token lock of one address, held across a sign-in round trip:
// read the token, send auth, receive the result, save the new token
// (docs/DESIGN.md §7.6). N11: so that two processes never present one
// token at once, and none presents a token that another just replaced.
type Held struct {
	addr string
	dir  string
	lock *persist.FileLock
}

// Lock takes the token lock of addr, waiting at most LockWait. It creates
// the server's directory when it is missing.
func (s *Store) Lock(ctx context.Context, addr string) (*Held, error) {
	dir, err := persist.EnsureServerDir(s.stateDir, addr)
	if err != nil {
		return nil, err
	}
	l, err := persist.Lock(ctx, filepath.Join(dir, LockFile), LockWait)
	if errors.Is(err, persist.ErrLockTimeout) {
		return nil, ErrLockBusy
	}
	if err != nil {
		return nil, err
	}
	return &Held{addr: addr, dir: dir, lock: l}, nil
}

// Load reads the account of addr without the lock: for a look before a
// sign-in, never for the token that is sent. ok is false when none is
// stored. The directories are checked as Lock checks them (S-L5), without
// being created.
func (s *Store) Load(addr string) (a Account, ok bool, err error) {
	dir, err := persist.CheckServerDir(s.stateDir, addr)
	if errors.Is(err, fs.ErrNotExist) {
		return Account{}, false, nil
	}
	if err != nil {
		return Account{}, false, err
	}
	return load(dir, addr)
}

// Load reads the account. ok is false when none is stored, or when the file
// names another address (docs/DESIGN.md §6.2: a mismatch discards the file).
func (h *Held) Load() (Account, bool, error) { return load(h.dir, h.addr) }

func load(dir, addr string) (Account, bool, error) {
	path := filepath.Join(dir, AccountFile)
	b, err := persist.ReadPrivate(path, accountLimit)
	if errors.Is(err, fs.ErrNotExist) {
		return Account{}, false, nil
	}
	if err != nil {
		return Account{}, false, err
	}
	a, ok, err := parseAccount(b, addr)
	if errors.Is(err, ErrNewerFile) {
		// docs/DESIGN.md §7.7: no logout hint, the file is good.
		return Account{}, false, fmt.Errorf("%s was %w; update apron-tui to use it", path, err)
	}
	if err != nil {
		return Account{}, false, fmt.Errorf("%s is not a valid account file; apron-tui logout removes it", path)
	}
	return a, ok, nil
}

// errInvalidAccount: the bytes are not an account file.
var errInvalidAccount = errors.New("not a valid account file")

// parseAccount decodes account.json. ok is false when the file names
// another address. The error is ErrNewerFile for a version above
// accountVersion, and errInvalidAccount for anything else that is not an
// account file of this version.
func parseAccount(b []byte, addr string) (a Account, ok bool, err error) {
	f, ok, err := parseAccountFile(b, addr)
	return f.Account, ok, err
}

// parseAccountFile is parseAccount with the file's unknown members.
func parseAccountFile(b []byte, addr string) (f accountFile, ok bool, err error) {
	// The version is read on its own first: a newer file may change any
	// other key (docs/DESIGN.md §7.7).
	var v struct {
		Version int `json:"version"`
	}
	// What this build's strict decode refuses elsewhere in a newer file,
	// a repeated name or bytes that are not UTF-8, must not hide its
	// version.
	if err := json.Unmarshal(b, &v, jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true)); err != nil {
		return accountFile{}, false, errInvalidAccount
	}
	if v.Version > accountVersion {
		return accountFile{}, false, fmt.Errorf("%w (version %d)", ErrNewerFile, v.Version)
	}
	if err := json.Unmarshal(b, &f); err != nil || f.Version != accountVersion {
		return accountFile{}, false, errInvalidAccount
	}
	if f.Address != addr {
		return accountFile{}, false, nil
	}
	if !f.valid() {
		return accountFile{}, false, errInvalidAccount
	}
	return f, true, nil
}

// Save writes a as the account of the held address. The unknown members
// of the file stored now are written back with it, when that is a valid
// account file of this version for this address and names the same user
// as a (docs/DESIGN.md §7.7); otherwise, or when they would take the
// file past accountLimit, only the known keys are written.
func (h *Held) Save(a Account) error {
	a.Address = h.addr
	f := accountFile{Version: accountVersion, Account: a}
	if b, err := persist.ReadPrivate(filepath.Join(h.dir, AccountFile), accountLimit); err == nil {
		if old, ok, err := parseAccountFile(b, h.addr); err == nil && ok && old.UserID == a.UserID {
			f.Unknown = old.Unknown
		}
	}
	b, err := marshalAccount(f)
	if err == nil && len(b) > accountLimit && f.Unknown != nil {
		// Written out indented, the carried members can outgrow the
		// limit, and no build would read the token again: they go.
		f.Unknown = nil
		b, err = marshalAccount(f)
	}
	if err != nil {
		return err
	}
	return persist.WritePrivate(filepath.Join(h.dir, AccountFile), b)
}

// marshalAccount is account.json's bytes, as Save writes them.
func marshalAccount(f accountFile) ([]byte, error) {
	b, err := json.Marshal(f, jsontext.Multiline(true), jsontext.WithIndent("  "))
	return append(b, '\n'), err
}

// ErrLockLost is returned by Signed when the token lock it holds is no
// longer the lock file of the server's directory: a logout removed it.
var ErrLockLost = errors.New("the stored account was removed or replaced during the sign-in")

// holds reports whether the lock is still the lock file at its path.
func (h *Held) holds() bool { return h.lock.Holds(filepath.Join(h.dir, LockFile)) }

// SaveChecked is Save for a caller that sent the stored token under this
// lock and has its replacement: it checks first, as Signed does. A lock
// that is no longer the lock file of the server's directory writes nothing
// (ErrLockLost), and a file that a newer apron-tui wrote meanwhile is not
// written over (ErrNewerFile; docs/DESIGN.md §7.7). Any other fault of the
// read still saves.
func (h *Held) SaveChecked(a Account) error {
	if err := h.mayWrite(); err != nil {
		return err
	}
	return h.Save(a)
}

// Stores reports that a is what the store holds: the lock still holds
// (docs/DESIGN.md §7.6), and the account file reads as a. A caller that sent
// a's token under this lock, and got no other, then has nothing to save.
func (h *Held) Stores(a Account) bool {
	if !h.holds() {
		return false
	}
	now, ok, err := h.Load()
	return err == nil && ok && now == a
}

// mayWrite is the check before a sign-in's result is written: the lock still
// holds (ErrLockLost; docs/DESIGN.md §7.6), and the file is not a newer
// apron-tui's (ErrNewerFile; §7.7), which a writer that ignores the lock may
// have stored since the account was read.
func (h *Held) mayWrite() error {
	if !h.holds() {
		return ErrLockLost
	}
	if _, _, err := h.Load(); errors.Is(err, ErrNewerFile) {
		return err
	}
	return nil
}

// Unlock releases the lock. It may be called more than once.
func (h *Held) Unlock() {
	if h != nil {
		h.lock.Unlock()
	}
}

// Has reports whether anything is stored for addr: its directory exists
// and passes the checks of docs/DESIGN.md §9.6.
func (s *Store) Has(addr string) (bool, error) {
	_, err := persist.CheckServerDir(s.stateDir, addr)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// Busy reports whether another process holds the token lock of addr now,
// in the middle of a sign-in. An error means it could not be told, such as
// a lock file with the wrong mode.
func (s *Store) Busy(addr string) (bool, error) {
	dir, err := persist.CheckServerDir(s.stateDir, addr)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	path := filepath.Join(dir, LockFile)
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	l, ok, err := persist.TryLock(path)
	if err != nil {
		return false, err
	}
	l.Unlock()
	return !ok, nil
}

// Remove deletes everything stored for addr: the account, the lock, and
// the server's state (docs/DESIGN.md §7.5). It is local only (N10).
//
// It holds the token lock while it removes, so that no sign-in saves into
// the directory meanwhile; a waiting sign-in then finds the lock file gone
// and fails. When another process holds the lock, Remove returns
// ErrLockBusy, unless force: then it removes anyway. Once the lock file
// is gone, that process's Signed finds its lock is no longer the lock file
// of the directory, writes nothing (ErrLockLost), and keeps a changed
// result in memory for that run; until then (between the account file's
// removal and the directory's), its Signed may still save, and that file
// goes with the directory.
//
// The result says what account was removed (Removed). When Remove holds the lock, it
// is told from the file just before its removal and from the removal itself,
// so a sign-in that saves just before is counted. Forced past a holder of
// the lock, it is RemovedToken whatever the file holds, or with no file,
// unless the file could not be removed. It may be other than
// RemovedNoAccount with an error, when the rest of the directory could not
// be removed.
func (s *Store) Remove(addr string, force bool) (Removed, error) {
	dir, err := persist.CheckServerDir(s.stateDir, addr)
	if errors.Is(err, fs.ErrNotExist) {
		return RemovedNoAccount, nil
	}
	if err != nil {
		return RemovedNoAccount, err
	}
	l, ok, err := persist.TryLock(filepath.Join(dir, LockFile))
	if err != nil {
		return RemovedNoAccount, err
	}
	defer l.Unlock()
	if !ok && !force {
		return RemovedNoAccount, ErrLockBusy
	}
	// Forced past a sign-in: it may save a token before the directory goes,
	// whatever the account file holds now.
	removed, file := RemovedNoAccount, RemovedToken
	if !ok {
		removed = RemovedToken
	} else if a, found, err := load(dir, addr); err == nil && found && Replaceable(a) {
		// A file that does not read may hold a token: the removal goes on.
		file = RemovedGuest
	}
	// The account goes first: a crash part way leaves no token behind.
	switch err := os.Remove(filepath.Join(dir, AccountFile)); {
	case err == nil:
		removed = file
	case !errors.Is(err, fs.ErrNotExist):
		return RemovedNoAccount, err
	}
	return removed, os.RemoveAll(dir)
}

// Removed is what Store.Remove removed of an account.
type Removed int

const (
	// RemovedNoAccount: no account file was removed.
	RemovedNoAccount Removed = iota
	// RemovedGuest: the account file of a guest without a token
	// (Replaceable) was removed, so no token was stored.
	RemovedGuest
	// RemovedToken: a token may have been stored. An account file with one
	// was removed, or one that could not be read or parsed or names another
	// address (it may hold a token still valid on the server); or Remove was
	// forced past a holder of the lock, which may have saved one.
	RemovedToken
)

// Credentials is where a session's account comes from and where the result
// of each sign-in goes (docs/DESIGN.md §7.6). One value serves every
// connection of one process to one address.
//
// - Stored: each sign-in reads the account under the token lock and saves
// what the result returns, after it reads the file again and checks that
// its lock still holds (Signed). Nothing is kept in memory across
// connections.
// - Ephemeral (a token or --guest given for one run): nothing is written,
// and a rotated token is kept in memory for this process only.
// - Saving (--save): the given account signs in once under the lock, and
// the result is saved; from then on the credentials are stored ones.
type Credentials struct {
	addr    string
	replace bool

	mu    sync.Mutex
	store *Store   // nil: ephemeral
	mem   *Account // the account to use instead of the store's; nil: read the store
}

// Stored returns credentials read from store for addr.
func Stored(store *Store, addr string) *Credentials {
	return &Credentials{addr: addr, store: store}
}

// Ephemeral returns credentials for one run: a is never written.
func Ephemeral(addr string, a Account) *Credentials {
	a.Address = addr
	return &Credentials{addr: addr, mem: &a}
}

// Saving returns credentials that sign in with a and save the result in
// store. A stored account of another user is replaced only with replace,
// unless it is Replaceable (docs/DESIGN.md §7.6). A stored file that does
// not read is also replaced only with replace; a newer file never is
// (§7.7). One of the same user keeps its passkey note, with or without
// replace (N59), so Signed reads the stored file in both.
func Saving(store *Store, addr string, a Account, replace bool) *Credentials {
	a.Address = addr
	return &Credentials{addr: addr, store: store, mem: &a, replace: replace}
}

// Address is the normalized server address the credentials belong to. A
// session refuses credentials of another address (§3.2.1, docs/DESIGN.md
// §7.4).
func (c *Credentials) Address() string { return c.addr }

// Ephemeral reports whether nothing will be written.
func (c *Credentials) Ephemeral() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.store == nil
}

// Grant is the account of one sign-in, with the token lock when the
// account comes from the store.
type Grant struct {
	c    *Credentials
	acct Account
	held *Held // nil: ephemeral
}

// Acquire returns the account for the next auth. For stored credentials it
// takes the token lock first, waiting at most LockWait (ErrLockBusy), and
// returns ErrNoAccount when nothing is stored. The caller must Release the
// grant.
func (c *Credentials) Acquire(ctx context.Context) (*Grant, error) {
	c.mu.Lock()
	store, mem := c.store, c.mem
	c.mu.Unlock()
	if store == nil {
		return &Grant{c: c, acct: *mem}, nil
	}
	if mem == nil {
		// Without an account there is nothing to lock: do not create the
		// server's directory for nothing.
		if _, ok, err := store.Load(c.addr); err != nil {
			return nil, err
		} else if !ok {
			return nil, ErrNoAccount
		}
	}
	held, err := store.Lock(ctx, c.addr)
	if err != nil {
		return nil, err
	}
	if mem != nil {
		// docs/DESIGN.md §7.7: a newer account file is never overwritten.
		// Checked before the sign-in, which may use up the given token.
		if _, _, err := held.Load(); errors.Is(err, ErrNewerFile) {
			held.Unlock()
			return nil, err
		}
		return &Grant{c: c, acct: *mem, held: held}, nil
	}
	a, ok, err := held.Load()
	if err == nil && !ok {
		err = ErrNoAccount
	}
	if err != nil {
		held.Unlock()
		return nil, err
	}
	return &Grant{c: c, acct: a, held: held}, nil
}

// Account is the account to sign in with.
func (g *Grant) Account() Account { return g.acct }

// Ephemeral reports whether this sign-in's result will not be written.
func (g *Grant) Ephemeral() bool { return g.held == nil }

// Replaceable reports a stored account with nothing to lose: a guest
// without a token, which can never be signed back in to (D1). login, the
// UI sign-in and Saving replace it without asking.
func Replaceable(a Account) bool { return a.Scheme == "guest" && a.Token == "" }

// OtherUserError is returned by Signed when --save would replace the
// stored account of another user without --replace. The new account is
// kept in memory for this run.
type OtherUserError struct{ Stored string }

func (e *OtherUserError) Error() string {
	return "the stored account of this server belongs to another user (" + e.Stored + ")"
}

// Signed records a successful auth result: the identity, and the token
// when the result has one (§3.2.1: the latest replaces any earlier one).
// Call it before doing anything else with the result (docs/DESIGN.md §7.6,
// "newest wins"). An error means the result was not written: it is then
// kept in memory, and the credentials are ephemeral from now on. Before
// it reads or writes the file it checks that its lock still holds the lock
// file (ErrLockLost); on the stored path it reads the file again, and a
// newer file is not written (ErrNewerFile, docs/DESIGN.md §7.7).
//
// N47: tokenOffered says whether the server offers the token scheme. A
// token from a server that does not is not kept, and the account keeps its
// scheme, so that a guest is not stranded with a token it cannot use.
func (g *Grant) Signed(userID, token string, tokenOffered bool) error {
	a := g.acct
	if a.UserID != userID {
		a.Passkey = false // N59: known of the identity before, not of this one
	}
	a.UserID = userID
	if token != "" && tokenOffered {
		a.Scheme, a.Token = "token", token
	}
	c := g.c
	c.mu.Lock()
	defer c.mu.Unlock()
	if g.held == nil || c.store == nil {
		c.mem = &a
		return nil
	}
	if c.mem == nil && a == g.acct {
		return nil // nothing changed: leave the file as it is
	}
	// docs/DESIGN.md §7.6: the stored account may have been removed or
	// replaced since Acquire (logout --yes removes the directory and its
	// lock), or a newer apron-tui may have written the file: nothing is
	// written then. On the stored path any other result of the read still
	// saves.
	if err := g.held.mayWrite(); err != nil {
		c.store, c.mem = nil, &a
		return err
	}
	if c.mem != nil {
		// The account was given, not read from the store: read the stored
		// one, even with replace, for the note and (without replace) the
		// other-user refusal.
		old, ok, err := g.held.Load()
		if err != nil && (!c.replace || errors.Is(err, ErrNewerFile)) {
			// A file that does not read counts as another user's account:
			// it is not written over without replace (the race after the
			// check before connecting; docs/briefs/fix-tail-save-unreadable.md, F4).
			// A newer file never is, even with replace (docs/DESIGN.md §7.7).
			c.store, c.mem = nil, &a
			return err
		}
		if err == nil && ok && old.UserID != "" {
			if old.UserID != userID {
				if !c.replace && !Replaceable(old) {
					c.store, c.mem = nil, &a
					return &OtherUserError{Stored: old.UserID}
				}
			} else if old.Passkey {
				a.Passkey = true // N59: same user, the note is kept
			}
		}
	}
	if err := g.held.Save(a); err != nil {
		c.store, c.mem = nil, &a
		return err
	}
	c.mem = nil
	return nil
}

// Release releases the token lock. It may be called more than once.
func (g *Grant) Release() {
	if g != nil {
		g.held.Unlock()
	}
}
