package main

import (
	"context"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The sign-in's step table (docs/DESIGN.md §7.1) from outside: a SIGINT is
// a press of a cancel key, and a SIGTERM ends the program. Both go through
// the process's router, as in main, so what login does with a SIGINT is
// what these tests see.

// signalled returns a context for startLogin that the router ends, and how
// to send the process's router a signal. A signal is handled a moment after
// send returns, so send waits a little, as the tests' typed keys do.
func signalled(t *testing.T) (ctx context.Context, send func(os.Signal)) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	sigs, done, ended := make(chan os.Signal), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		interrupts.route(sigs, done, cancel, func(s os.Signal) { t.Errorf("%v killed the process", s) })
	}()
	t.Cleanup(func() {
		cancel()
		close(done)
		<-ended
	})
	return ctx, func(s os.Signal) {
		select {
		case sigs <- s:
		case <-ended:
			t.Errorf("%v: the router has ended", s)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

const (
	keptLine     = "The server had already signed in when the key was pressed: the sign-in is kept."
	savingLine   = "The new token is being saved: it is the only way back into this account. Wait..."
	questionLine = "Replace it with @ada? [y/N] "
	lostNote     = "login: the token of @ada was not stored"
)

var bobStored = auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"}

// pageSignedIn runs a passkey sign-in as ada up to the server's answer.
func pageSignedIn(t *testing.T, srv *fakeserver.Server, r *loginRun) {
	t.Helper()
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	finish(t, c, q, "C", adaResult)
}

// inviteSignedIn answers a token sign-in with a new token: the only copy.
func inviteSignedIn(t *testing.T, srv *fakeserver.Server) {
	t.Helper()
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, adaResult)
}

func lockStore(t *testing.T, sd, addr string) *auth.Held {
	t.Helper()
	h, err := auth.NewStore(sd).Lock(t.Context(), addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Unlock)
	return h
}

// N54: a SIGINT just after the server signed in is as a cancel key there:
// the kept line, and the question that follows is asked and answered.
func TestN54_SignInKeptAfterSIGINT(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, bobStored)
	ctx, send := signalled(t)
	var once sync.Once
	r := startLogin(t, loginOpts{stateDir: sd, ctx: ctx, afterFinish: func() {
		once.Do(func() { send(os.Interrupt) })
	}}, srv.URL)
	pageSignedIn(t, srv, r)
	waitFor(t, r.stderr, questionLine)
	r.term.typeKeys(t, "y")
	code := r.wait(t)
	e := r.stderr.String()
	if code != 0 || r.outcome.Cancelled || strings.Count(e, keptLine) != 1 {
		t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
	}
	if a, _ := storedAccount(t, sd, srv.URL); a.UserID != "ada" {
		t.Errorf("stored %+v", a)
	}
}

// A SIGINT before the replace question, with the lock free and nothing to
// lose, cancels without printing the question, as a cancel key does.
func TestLoginSIGINTBeforeQuestionCancelsUnasked(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, bobStored)
	ctx, send := signalled(t)
	var once sync.Once
	r := startLogin(t, loginOpts{stateDir: sd, ctx: ctx, afterLockWait: func(<-chan []byte) {
		once.Do(func() { send(os.Interrupt) })
	}}, srv.URL)
	pageSignedIn(t, srv, r)
	code := r.wait(t)
	e := r.stderr.String()
	if code != 1 || !r.outcome.Cancelled || strings.Contains(e, "Replace it with") || strings.Contains(e, "The stored account of this server is") {
		t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
	}
	if a, _ := storedAccount(t, sd, srv.URL); a.UserID != "bob" {
		t.Errorf("stored %+v", a)
	}
}

// N55: with the only copy of a new token, a press before the question says
// that the token is being saved, and the question waits for its answer: a
// SIGINT in the wait for the lock, and a key just before the question.
func TestN55_PressBeforeQuestionSaysSavingAndAsks(t *testing.T) {
	answer := func(t *testing.T, r *loginRun, sd, addr string) {
		t.Helper()
		waitFor(t, r.stderr, questionLine)
		time.Sleep(100 * time.Millisecond)
		if code, ok := r.exited(); ok {
			t.Fatalf("exit %d with the question open:\n%s", code, r.stderr.String())
		}
		r.term.typeKeys(t, "y")
		code := r.wait(t)
		e := r.stderr.String()
		if code != 0 || strings.Count(e, savingLine) != 1 {
			t.Errorf("exit %d, want 0 and the saving line once:\n%s", code, e)
		}
		if a, _ := storedAccount(t, sd, addr); a.UserID != "ada" || a.Token != "st_ADA_TOKEN" {
			t.Errorf("stored %+v", a)
		}
	}
	t.Run("SIGINT in the lock wait", func(t *testing.T) {
		srv := fakeserver.Start(t)
		sd, _ := storeAccount(t, srv.URL, bobStored)
		h := lockStore(t, sd, srv.URL)
		ctx, send := signalled(t)
		r := startLogin(t, loginOpts{stateDir: sd, ctx: ctx}, "--token", "inv_X", srv.URL)
		inviteSignedIn(t, srv)
		waitFor(t, r.stderr, "Signed in as")
		time.Sleep(100 * time.Millisecond)
		send(os.Interrupt)
		waitFor(t, r.stderr, savingLine)
		h.Unlock()
		answer(t, r, sd, srv.URL)
	})
	t.Run("a key with the lock free", func(t *testing.T) {
		srv := fakeserver.Start(t)
		sd, _ := storeAccount(t, srv.URL, bobStored)
		var r *loginRun
		var once sync.Once
		r = startLogin(t, loginOpts{stateDir: sd, afterLockWait: func(<-chan []byte) {
			once.Do(func() {
				r.term.typeKeys(t, "\x03")
				time.Sleep(100 * time.Millisecond) // the key is read
			})
		}}, "--token", "inv_X", srv.URL)
		inviteSignedIn(t, srv)
		answer(t, r, sd, srv.URL)
	})
}

// A SIGTERM in the wait for the lock, with the only copy of a new token:
// the saving line, but no question is opened after the wait. The sign-in is
// cancelled, and says that the token was not stored.
func TestN55_SIGTERMOpensNoQuestion(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, bobStored)
	h := lockStore(t, sd, srv.URL)
	ctx, send := signalled(t)
	r := startLogin(t, loginOpts{stateDir: sd, ctx: ctx}, "--token", "inv_X", srv.URL)
	inviteSignedIn(t, srv)
	waitFor(t, r.stderr, "Signed in as")
	time.Sleep(100 * time.Millisecond)
	send(syscall.SIGTERM)
	waitFor(t, r.stderr, savingLine)
	h.Unlock()
	code := r.wait(t)
	e := r.stderr.String()
	if code != 1 || !r.outcome.Cancelled || strings.Contains(e, "Replace it with") || !strings.Contains(e, lostNote) {
		t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
	}
}

// N59: in --register, a SIGINT while the passkey sign-in's new token waits
// for the lock, and a save that then fails: the save's error is said, as
// after a cancel key, since the stored token may be dead.
func TestN59_SaveErrorShownAfterSIGINT(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada", Passkey: true})
	waiting := make(chan struct{}, 4)
	ctx, send := signalled(t)
	r := startLogin(t, loginOpts{stateDir: sd, ctx: ctx, lockWaiting: func() { waiting <- struct{}{} }}, "--register", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	f, _ = pageRound(t, r, c, srv.URL, "login", 1)
	h := lockStore(t, sd, srv.URL)
	c.Reply(f.ID, `{"you":{"user_id":"ada"},"token":"st_ADA2"}`)
	select {
	case <-waiting:
	case <-time.After(10 * time.Second):
		t.Fatal("no wait for the lock")
	}
	send(os.Interrupt)
	waitFor(t, r.stderr, savingLine)
	writeNewer(t, path)
	h.Unlock()
	code := r.wait(t)
	if e := r.stderr.String(); code != 1 || !strings.Contains(e, "login: the stored account could not be updated: ") {
		t.Errorf("exit %d, want the save's error:\n%s", code, e)
	}
}

// Two presses in one read are two: after a kept sign-in the first is the
// same press repeated, and the second cancels the wait for the lock.
func TestLoginTwoPressesInOneRead(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, bobStored)
	lockStore(t, sd, srv.URL) // held until the end
	waiting := make(chan struct{}, 4)
	var r *loginRun
	var once sync.Once
	r = startLogin(t, loginOpts{stateDir: sd, lockWaiting: func() { waiting <- struct{}{} }, afterFinish: func() {
		once.Do(func() {
			r.term.typeKeys(t, "\x03") // the sign-in is kept
			r.awaitKey(t)
		})
	}}, srv.URL)
	pageSignedIn(t, srv, r)
	select {
	case <-waiting:
	case <-time.After(10 * time.Second):
		t.Fatal("no wait for the lock")
	}
	r.term.typeKeys(t, "\x03\x03")
	time.Sleep(500 * time.Millisecond)
	code, ok := r.exited()
	if e := r.stderr.String(); !ok || code != 1 || !r.outcome.Cancelled {
		t.Errorf("ended %v, exit %d, want cancelled while the lock is held:\n%s", ok, code, e)
	}
}

// A SIGINT at a prompt ends the prompt's line before "sign-in cancelled".
func TestLoginSIGINTEndsPromptLine(t *testing.T) {
	srv := fakeserver.Start(t)
	ctx, send := signalled(t)
	r := startLogin(t, loginOpts{ctx: ctx}, srv.URL)
	begin(t, r, srv, passkeyServer)
	r.link(t, 1)
	waitFor(t, r.stderr, "Ctrl+C cancels > ")
	send(os.Interrupt)
	code := r.wait(t)
	if e := r.stderr.String(); code != 1 || !r.outcome.Cancelled || !strings.Contains(e, "\nsign-in cancelled") {
		t.Errorf("exit %d, outcome %+v, want the cancel on its own line:\n%q", code, r.outcome, e)
	}
}
