package signin

import (
	"context"
	"errors"
	"slices"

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
	lost := onlyCopy(res)
	if why != "" {
		// N53: nothing can sign back in: nothing is stored and the server
		// is not added.
		return s.fail("%s", sanitize.Line(why))
	}
	if res.current {
		// Stored under the lock its token was sent under: no step 10 to
		// 12, and nothing is left for a press to cancel.
		_, _ = s.in.handOff(stepDone, s.stopKeys)
		return finishStored(s, res, acct)
	}
	// S-M5: another user's account is replaced when the user says so, or
	// with --replace; without a terminal nobody is asked. --replace is no
	// question either, so its save takes the token lock once (12a).
	var ask func(string, error, string) bool
	// F5: the key reader stops after the first question (B6), so a second
	// one, after another login run changed the account again, could not be
	// answered: it is not asked, and the save ends as when nobody can be
	// asked (below).
	var unasked *skippedQuestion
	// No question is left: the keys are given back before the store, so a
	// key typed while the account is stored is left for the UI (M2.3d1's
	// review). An account that turns into another user's meanwhile (a login
	// run at the same time) is not asked about with no keys to read: it ends
	// with the no-terminal lines (F5).
	given := s.flags.Replace || !s.raw || !s.mayAskReplace(acct.UserID)
	// B7 (slice M2.3d2): a guest's token, or a new one a token sign-in's
	// result carries (an invite redeemed; S2, decided 2026-12-09), may be
	// the only way back into the account (N55), so a press or the end while
	// it is stored does not drop it: a line says so, the store finishes (the
	// lock's wait is at most auth.LockWait), and the account is kept
	// (input.go, steps 10b and 12b). Other sign-ins cancel: nothing is lost.
	// A stored token the server rotates is saved under the lock of the auth
	// itself (directAuth), so it does not get here (current, above), if the
	// store still held that account when the lock was taken and the server
	// still offers token sign-in at the reply; else it is saved here as any
	// new token is.
	save, store12 := stepSave, stepStore
	if lost {
		save, store12 = stepSaveOnly, stepStoreOnly
		if res.m == methodGuest {
			s.in.newSave("The guest's token is being saved: it is the only way back into this account. Wait...")
		} else {
			s.in.newSave("The new token is being saved: it is the only way back into this account. Wait...")
		}
	}
	canAsk := !given // one question, while the keys are still read
	if s.raw && !s.flags.Replace {
		ask = func(stored string, readErr error, newUser string) bool {
			if !canAsk {
				// The keys are given back (a question was answered, or
				// none was expected): nobody could answer this one.
				unasked = &skippedQuestion{stored, readErr}
				return false
			}
			canAsk = false
			qctx, err := s.in.enter(stepQuestion)
			yes := err == nil && s.askReplace(qctx, stored, readErr, newUser)
			// The answer ends the step: what comes now is the next one's. A
			// SIGINT or the end that came with a yes cancels.
			if s.in.leave(false, false) != nil {
				yes = false
			}
			// B6: the last question has ended (found by the M2.3d2 code
			// review). After a yes, what was typed since is step 12's.
			if yes {
				_, _ = s.in.handOff(store12, s.stopKeys) // the lock says it
			} else {
				s.in.giveBack(s.stopKeys)
			}
			return yes
		}
	}
	var err error
	if given || ask == nil {
		_, err = s.in.handOff(store12, s.stopKeys)
	} else {
		_, err = s.in.enter(save)
	}
	if err == nil {
		err = saveAccountWith(ctx, s.lockSave(store), acct, s.flags.Replace, ask)
	}
	_ = s.in.leave(false, false) // the save has ended; stopped and err say how
	s.in.giveBack(s.stopKeys)
	var oe *auth.OtherUserError
	var ue *unreadableError
	stopped := s.in.stopped()
	if unasked != nil && errors.Is(err, errNotReplaced) && !stopped {
		// F5: the question that was not asked ends as when nobody can be
		// asked.
		if unasked.readErr != nil {
			err = &unreadableError{unasked.readErr}
		} else {
			err = &auth.OtherUserError{Stored: unasked.stored}
		}
	}
	switch {
	case errors.Is(err, ErrCancelled), errors.Is(err, errNotReplaced) && stopped:
		// A press or the end before the token lock was taken, or at the
		// question: cancelled, with nothing stored.
		o := s.cancelled()
		s.warnLost(lost, you.UserID)
		return o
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
	_, _ = s.in.enter(stepDone)
	return finishStored(s, res, acct)
}

// finishStored is step 14 of a sign-in whose account acct is stored: the last
// lines and servers.toml. Nothing cancels any more.
func finishStored(s *pageSignIn, res signInResult, acct auth.Account) Outcome {
	e, you := s.e, res.you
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

// lockSave returns the way the token lock of s.addr is taken for a save, at
// the step the sign-in is at (input.go): its context, not the caller's, ends
// the wait, so a step whose save must finish waits through a press and the
// end. ErrCancelled: the sign-in was cancelled before the lock was taken,
// and nothing is to be saved.
func (s *pageSignIn) lockSave(store *auth.Store) func(context.Context) (*auth.Held, error) {
	return func(context.Context) (*auth.Held, error) {
		reading := s.in.terminal()
		if s.env.BeforeLock != nil {
			s.env.BeforeLock()
		}
		if reading && s.env.LockWaiting != nil {
			s.env.LockWaiting()
		}
		h, err := store.Lock(s.in.stepContext(), s.addr)
		if reading {
			if err == nil && s.env.AfterLock != nil {
				s.env.AfterLock()
			}
			if s.env.AfterLockWait != nil {
				s.in.pause()
				s.env.AfterLockWait(s.keys)
				s.in.resume()
			}
		}
		if cerr := s.in.lockTaken(err == nil); cerr != nil {
			if err == nil {
				h.Unlock()
			}
			return nil, cerr
		}
		if err == nil && s.env.LockTaken != nil {
			s.env.LockTaken()
		}
		return h, err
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
	// N59: a press or the end while the lock is awaited cannot cancel: the
	// server added the passkey already (and a token it returned replaces
	// the stored one). It says so, and the save finishes (step 13).
	saying := "The passkey was added; the stored account is being updated. Wait..."
	if res.token != "" && offers(res.server, "token") {
		saying = "The passkey was added; its token is being saved. Wait..."
	}
	s.in.newSave(saying)
	sctx, err := s.in.enter(stepAddSave)
	if err == nil {
		err = notePasskeyWith(sctx, s.lockSave(store), res.you.UserID, res.token, offers(res.server, "token"))
	}
	_ = s.in.leave(false, false) // step 13 cancels nothing
	if err != nil {
		return s.fail("the stored account could not be updated: %s", sanitize.Line(err.Error()))
	}
	_, _ = s.in.enter(stepDone)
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
	return saveAccountWith(ctx, func(ctx context.Context) (*auth.Held, error) { return store.Lock(ctx, addr) }, a, false, ask)
}

// saveAccountWith is saveAccount with the way the token lock is taken.
// replace (--replace) is a yes given beforehand: whatever ask would be asked
// about is replaced under the first lock.
func saveAccountWith(ctx context.Context, lock func(context.Context) (*auth.Held, error), a auth.Account, replace bool, ask func(stored string, readErr error, newUser string) bool) error {
	confirmed := ""
	confirmedFile := replace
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
		if ok && old.UserID != "" && old.UserID != a.UserID && !replace && old.UserID != confirmed && !auth.Replaceable(old) {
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
