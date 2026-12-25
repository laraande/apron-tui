package signin

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// finishLogin stores the account (docs/DESIGN.md §7.3 step 10, §7.6) and
// adds the server to servers.toml (§7.1).
func finishLogin(ctx context.Context, s *pageSignIn, res signInResult) Outcome {
	store, e := s.store, s.e
	you := res.you
	if res.later {
		e.Printf("The guest is made when apron-tui connects.")
	} else {
		e.Printf("Signed in as %s (@%s).", sanitize.Name(nameOf(you), you.UserID), sanitize.Ident(you.UserID))
	}
	if res.added {
		return finishAdd(ctx, s, res)
	}
	acct, why := accountFor(res)
	lost := acct.Token != "" && (res.m == methodGuest || (res.m == methodToken && res.token != ""))
	if why != "" {
		// N53: nothing can sign back in: nothing is stored and the server
		// is not added.
		return s.fail("%s", sanitize.Line(why))
	}
	// S-M5: another user's account is replaced when the user says so, or
	// with --replace; without a terminal nobody is asked.
	var ask func(string, error, string) bool
	var asking atomic.Bool // the replace question is open
	// F5: the key reader stops after the first question (B6), so a second
	// one, after another login run changed the account again, could not be
	// answered: it is not asked, and the save ends as when nobody can be
	// asked (below).
	var answered bool
	var unasked *skippedQuestion
	keysRead := s.raw // the key reader still runs (a question may follow)
	switch {
	case s.flags.Replace:
		ask = func(string, error, string) bool { return true }
	case s.raw:
		ask = func(stored string, readErr error, newUser string) bool {
			if answered || !keysRead {
				// The reader has stopped (a question was answered, or none
				// was expected): nobody could answer this one.
				unasked = &skippedQuestion{stored, readErr}
				return false
			}
			answered = true
			asking.Store(true)
			yes := s.askReplace(ctx, stored, readErr, newUser)
			if ctx.Err() == nil {
				// A Ctrl+C that ended the question leaves asking set, so
				// the saving line, which may run after this, stays quiet
				// (found by the d2 fix PR's re-check).
				asking.Store(false)
			}
			// B6: the last question has ended (found by the M2.3d2
			// code review).
			keysRead = false
			s.stopKeys()
			return yes
		}
	}
	if s.flags.Replace || ask == nil || !s.mayAskReplace(acct.UserID) {
		// No question is left: the reader stops now, so a key typed while
		// the account is stored is left for the UI (M2.3d1's review). An
		// account that turns into another user's meanwhile (a login run
		// at the same time) is not asked about with no keys to read: it
		// ends with the no-terminal lines (F5).
		keysRead = false
		s.stopKeys()
	}
	// B7 (slice M2.3d2): a guest's token, or a new one a token sign-in's
	// result carries (an invite redeemed; S2, decided 2026-12-09), may be
	// the only way back into the account (N55), so a Ctrl+C or SIGINT
	// while it is stored does not drop it: a line says so, the store
	// finishes (the lock's wait is at most auth.LockWait), and the account
	// is kept. The question before replacing another user's account still
	// reads ctx. Other sign-ins cancel as before: nothing is lost. A
	// stored token the server rotates is saved under the lock of the auth
	// itself (directAuth), so it never waits here.
	saveCtx, stopSaying, release := ctx, func() bool { return true }, func() {}
	said := make(chan struct{}) // closed when the saving line is done
	keep := lost
	s.keepToken = keep
	var sayOnce sync.Once
	saving := func() {
		sayOnce.Do(func() {
			if res.m == methodGuest {
				e.Printf("The guest's token is being saved: it is the only way back into this account. Wait...")
				return
			}
			e.Printf("The new token is being saved: it is the only way back into this account. Wait...")
		})
	}
	if keep {
		// A second Ctrl+C, a SIGINT once the reader has stopped, must
		// not kill the process before the store ends either (found by
		// the M2.3d2 code review). In the UI's sign-in it cancels
		// again, as it is diverted.
		release = s.hold()
		saveCtx = context.WithoutCancel(ctx)
		stopSaying = context.AfterFunc(ctx, func() {
			defer close(said)
			if asking.Load() {
				// The question ends as a no: nothing is stored, and the
				// sign-in is cancelled (below).
				return
			}
			saving()
		})
	}
	// F6: see lockWithKeys.
	var lockKey atomic.Bool // a cancel key ended the wait
	lock := s.lockWithKeys(store, func() bool { return keysRead }, s.cancelsBeforeQuestion, keep, saving, &lockKey)
	err := saveAccountWith(saveCtx, lock, acct, ask)
	if !stopSaying() {
		// The line has started: it ends before anything after it is
		// written, and before the UI has the terminal back (found by the
		// d2 fix PR's code review).
		<-said
	}
	release()
	s.stopKeys()
	var oe *auth.OtherUserError
	var ue *unreadableError
	if unasked != nil && errors.Is(err, errNotReplaced) && ctx.Err() == nil {
		// F5: the question that was not asked ends as when nobody can be
		// asked.
		if unasked.readErr != nil {
			err = &unreadableError{unasked.readErr}
		} else {
			err = &auth.OtherUserError{Stored: unasked.stored}
		}
	}
	switch {
	case err != nil && ctx.Err() != nil && !keep:
		// A signal during the question or the wait for the lock.
		return s.cancelled()
	case err != nil && lockKey.Load() && !keep:
		// F6: a cancel key during the wait for the lock.
		return s.cancelled()
	case errors.As(err, &oe):
		o := s.fail("not stored: the stored account of this server is @%s's. --replace replaces it.", sanitize.Ident(oe.Stored))
		s.warnLost(lost, you.UserID)
		return o
	case errors.As(err, &ue):
		// The file broke after the check before connecting (the rule of
		// the older F6 of the unreadable-file brief), and nobody could be
		// asked.
		o := s.fail("not stored: %s", sanitize.Line(ue.err.Error()))
		e.Printf("login: --replace writes over it, or apron-tui logout %s removes it.", cmdAddr(s.addr))
		noteQuery(e, s.addr) // the command is not in the outcome
		s.warnLost(lost, you.UserID)
		return o
	case errors.Is(err, errNotReplaced) && ctx.Err() != nil:
		// A signal during the question: cancelled, with nothing stored
		// (found by the d2 fix PR's code review).
		o := s.cancelled()
		s.warnLost(lost, you.UserID)
		return o
	case errors.Is(err, errNotReplaced) && s.replaceCancel:
		// Ctrl+C, Ctrl+D or Esc at the question: cancelled, as after a
		// signal there.
		o := s.cancelled()
		s.warnLost(lost, you.UserID)
		return o
	case errors.Is(err, errNotReplaced) && s.keptFile:
		o := s.fail("not stored: the account file was kept. apron-tui logout %s removes it.", cmdAddr(s.addr))
		s.noteQuery()
		s.warnLost(lost, you.UserID)
		return o
	case errors.Is(err, errNotReplaced):
		o := s.fail("not stored: the stored account of @%s was kept", sanitize.Ident(s.kept))
		s.warnLost(lost, you.UserID)
		return o
	case err != nil:
		o := s.fail("the account could not be stored: %s", sanitize.Line(err.Error()))
		// N55: the line before may have said it was being saved (found
		// by the d2 fix PR's spec review).
		s.warnLost(lost, you.UserID)
		return o
	}
	if acct.Scheme == "guest" {
		// P-M5, D1: a guest without a token has no way back.
		s.note("Stored as a guest for %s. A guest has no way back into this account: each later run signs in as a new guest.", addrLabel(s.addr))
	} else {
		e.Printf("Stored the account for %s.", addrLabel(s.addr))
	}
	switch onlyWayBack(res, s.stored) {
	case wayBackSure:
		// §3.2.1 SHOULD: the token is the only credential of the account.
		s.note("This token is the only way back into this account. Add a passkey with: apron-tui login --register %s", cmdAddr(s.addr))
		s.noteQuery()
	case wayBackMaybe:
		// N55: a token result may be a rotation of a device token.
		s.note("If this token is the only way back into this account, add a passkey with: apron-tui login --register %s", cmdAddr(s.addr))
		s.noteQuery()
	}
	if err := s.addServer(s.addr); err != nil {
		s.note("login: warning: could not add the server to servers.toml: %s", sanitize.Line(err.Error()))
	}
	e.Printf("Next: apron-tui tail %s", cmdAddr(s.addr))
	noteQuery(e, s.addr) // the command is not in the outcome
	return Outcome{User: you, Guest: acct.Scheme == "guest"}
}

// lockWithKeys returns the way the token lock of s.addr is taken while the
// reader of s.keys still runs (readKeys; a replace question may follow, or
// none does and a cancel key still must act): raw mode has turned off the
// terminal's own Ctrl+C, so a reader of the keys runs for the wait only,
// never while a question reads them. A key for which cancels says yes
// (a replace sign-in drops a repeat key after a kept sign-in:
// cancelsBeforeQuestion; --register's waits, which no question follows,
// read every cancel key: isCancelKey) sets *pressed and either ends the
// wait at once by cancelling the wait's own context, never the sign-in's,
// or, with keep (the new token is already out there and must be saved:
// N55, N59), calls saying, and the wait goes on; a question that follows
// is still asked.
func (s *pageSignIn) lockWithKeys(store *auth.Store, readKeys func() bool, cancels func([]byte) bool, keep bool, saying func(), pressed *atomic.Bool) func(context.Context) (*auth.Held, error) {
	return func(ctx context.Context) (*auth.Held, error) {
		if !readKeys() {
			return store.Lock(ctx, s.addr)
		}
		lctx, cancel := context.WithCancel(ctx)
		defer cancel()
		stop, done := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(done)
			for {
				select {
				case <-stop:
					return
				case b, ok := <-s.keys:
					if !ok {
						return
					}
					if s.env.KeyRead != nil {
						s.env.KeyRead()
					}
					if !cancels(b) {
						continue // typed ahead of any question: dropped
					}
					pressed.Store(true)
					if keep {
						saying()
						continue
					}
					cancel()
					return
				}
			}
		}()
		if s.env.LockWaiting != nil {
			s.env.LockWaiting()
		}
		h, err := store.Lock(lctx, s.addr)
		if err == nil && s.env.AfterLock != nil {
			s.env.AfterLock()
		}
		close(stop)
		<-done
		if s.env.AfterLockWait != nil {
			s.env.AfterLockWait(s.keys)
		}
		if err == nil && !keep && pressed.Load() {
			// The key came as the lock was taken: it still cancels.
			h.Unlock()
			return nil, context.Canceled
		}
		return h, err
	}
}

// holdSaving keeps a save that must finish (N55, N59: a token that is the
// only way back) through a signal, as finishLogin's B7 hold does: it
// returns the context to wait on, which a signal does not cancel, and done,
// which ends the hold. A signal says it with saying (the line ends before
// done returns), and a second one does not kill the process meanwhile.
func holdSaving(ctx context.Context, hold func() (release func()), saying func()) (saveCtx context.Context, done func()) {
	release := hold()
	said := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(said)
		saying()
	})
	return context.WithoutCancel(ctx), func() {
		if !stop() {
			<-said
		}
		release()
	}
}

// finishAdd ends a run that added a passkey to the stored account
// (docs/DESIGN.md §7.2). The account stays; a token the finish returned
// replaces the stored one.
func finishAdd(ctx context.Context, s *pageSignIn, res signInResult) Outcome {
	store, e := s.store, s.e
	if res.you.UserID != s.adding {
		// The finish signed in someone else: nothing is changed.
		// N57.
		return s.fail("the server signed in @%s, not @%s; the stored account was not changed, but a passkey may have been made for @%s", sanitize.Ident(res.you.UserID), sanitize.Ident(s.adding), sanitize.Ident(res.you.UserID))
	}
	// N59: the account has a passkey now; a token the finish (or the
	// passkey sign-in before it) returned replaces the stored one.
	// F9, N59: a cancel key while the lock is awaited cannot cancel: the
	// server added the passkey already (and a token it returned replaces
	// the stored one). It says so, and the save finishes.
	tokenSaved := res.token != "" && offers(res.server, "token")
	var sayOnce sync.Once
	saying := func() {
		sayOnce.Do(func() {
			if tokenSaved {
				e.Printf("The passkey was added; its token is being saved. Wait...")
				return
			}
			e.Printf("The passkey was added; the stored account is being updated. Wait...")
		})
	}
	lock := s.lockWithKeys(store, func() bool { return s.raw }, isCancelKey, true, saying, new(atomic.Bool))
	saveCtx, endHold := holdSaving(ctx, s.hold, saying)
	err := notePasskeyWith(saveCtx, lock, res.you.UserID, res.token, offers(res.server, "token"))
	endHold()
	if err != nil {
		return s.fail("the stored account could not be updated: %s", sanitize.Line(err.Error()))
	}
	e.Printf("Added a passkey to @%s.", sanitize.Ident(res.you.UserID))
	if err := s.addServer(s.addr); err != nil {
		s.note("login: warning: could not add the server to servers.toml: %s", sanitize.Line(err.Error()))
	}
	return Outcome{User: res.you}
}

// notePasskey notes in the stored account that user has a passkey, and
// stores token if there is one and the server offers token sign-in, under
// the token lock (N59). An account removed meanwhile is stored again with
// the token; one that belongs to another user now is left as it is, and
// a token for this user is then an *auth.OtherUserError, not dropped
// silently.
func notePasskey(ctx context.Context, store *auth.Store, addr, user, token string, tokens bool) error {
	return notePasskeyWith(ctx, func(ctx context.Context) (*auth.Held, error) { return store.Lock(ctx, addr) }, user, token, tokens)
}

// notePasskeyWith is notePasskey with the way the token lock is taken.
func notePasskeyWith(ctx context.Context, lock func(context.Context) (*auth.Held, error), user, token string, tokens bool) error {
	h, err := lock(ctx)
	if err != nil {
		return err
	}
	defer h.Unlock()
	a, ok, err := h.Load()
	switch {
	case err != nil:
		return err
	case !ok:
		if token == "" || !tokens {
			return nil
		}
		a = auth.Account{UserID: user}
	case a.UserID != user:
		if token == "" || !tokens {
			return nil
		}
		return &auth.OtherUserError{Stored: a.UserID}
	}
	a.Passkey = true
	if token != "" && tokens {
		a.Scheme, a.Token = "token", token
	}
	return h.Save(a)
}

// warnLost says that a token that only this run had was not stored.
func (s *pageSignIn) warnLost(lost bool, user string) {
	if lost {
		s.note("login: the token of @%s was not stored; if it was the only way back into that account, that account cannot be signed in to again", sanitize.Ident(user))
	}
}

// mayAskReplace reports whether storing user's account may ask the
// replace question: the stored account is another user's that has
// something to lose (saveAccount). When it cannot be read, it may.
func (s *pageSignIn) mayAskReplace(user string) bool {
	old, ok, err := s.store.Load(s.addr)
	return err != nil || ok && old.UserID != "" && old.UserID != user && !auth.Replaceable(old)
}

// skippedQuestion is a replace question that was not asked (F5).
type skippedQuestion struct {
	stored  string
	readErr error
}

// errNotReplaced: the user kept the stored account of another user.
var errNotReplaced = errors.New("the stored account was kept")

// unreadableError: the account file does not read, and nobody could say
// to write over it.
type unreadableError struct{ err error }

func (u *unreadableError) Error() string { return u.err.Error() }

func (u *unreadableError) Unwrap() error { return u.err }

// saveAccount stores a under the token lock. A stored account of another
// user, or a file that does not read (a newer one excepted, which is
// never written), is replaced only when ask says yes (S-M5, docs/DESIGN.md
// §7.6); ask gets the stored user, or "" and the read error. ask is nil
// when nobody can be asked, and the save then fails with
// *auth.OtherUserError or *unreadableError. The lock is not held while
// asking: the account is read again afterwards, and a change meanwhile to
// yet another user is asked about again.
func saveAccount(ctx context.Context, store *auth.Store, addr string, a auth.Account, ask func(stored string, readErr error, newUser string) bool) error {
	return saveAccountWith(ctx, func(ctx context.Context) (*auth.Held, error) { return store.Lock(ctx, addr) }, a, ask)
}

// saveAccountWith is saveAccount with the way the token lock is taken.
func saveAccountWith(ctx context.Context, lock func(context.Context) (*auth.Held, error), a auth.Account, ask func(stored string, readErr error, newUser string) bool) error {
	confirmed := ""
	confirmedFile := false
	for {
		h, err := lock(ctx)
		if err != nil {
			return err
		}
		old, ok, err := h.Load()
		if err != nil {
			if errors.Is(err, auth.ErrNewerFile) {
				h.Unlock()
				return err
			}
			if !confirmedFile {
				h.Unlock()
				if ask == nil {
					return &unreadableError{err}
				}
				if !ask("", err, a.UserID) {
					return errNotReplaced
				}
				confirmedFile = true
				continue
			}
			// A yes covers the file as it is now; nothing of it is kept.
			old, ok = auth.Account{}, false
		}
		if ok && old.UserID != "" && old.UserID != a.UserID && old.UserID != confirmed && !auth.Replaceable(old) {
			h.Unlock()
			if ask == nil {
				return &auth.OtherUserError{Stored: old.UserID}
			}
			if !ask(old.UserID, nil, a.UserID) {
				return errNotReplaced
			}
			confirmed = old.UserID
			continue
		}
		if ok && old.UserID == a.UserID && old.Passkey {
			a.Passkey = true // N59: still the same account, which has a passkey
		}
		err = h.Save(a)
		h.Unlock()
		return err
	}
}

// offers reports whether scheme is in server.auth or server.signup (§3.2;
// N46).
func offers(srv proto.Server, scheme string) bool {
	return slices.Contains(srv.Auth, scheme) || slices.Contains(srv.SignupSchemes(), scheme)
}
