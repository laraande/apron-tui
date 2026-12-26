package main

import (
	"context"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/persist"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The cases of docs/DESIGN.md §7.1's step table that need the whole
// sign-in; the table itself is run cell by cell in internal/signin
// (TestStepTable).

const (
	tokenServer = `{"apron":10,"auth":["webauthn","token","guest"]}`
	refusal     = `{"code":-32001,"message":"sign in with a passkey first","data":{"reauthenticate":true}}`
)

// pressNow presses a cancel key while the keys are read, and waits until it
// has been.
func pressNow(t *testing.T, r *loginRun) {
	t.Helper()
	for {
		select {
		case <-r.read:
			continue
		default:
		}
		break
	}
	r.term.typeKeys(t, "\x03")
	r.awaitKey(t)
}

func accountPath(sd, addr string) string {
	return filepath.Join(persist.ServerDir(sd, addr), auth.AccountFile)
}

// checkCancelledRun waits for r to end cancelled, with none of the given
// strings printed.
func checkCancelledRun(t *testing.T, r *loginRun, not ...string) string {
	t.Helper()
	code := r.wait(t)
	e := r.stderr.String()
	if code != 1 || !r.outcome.Cancelled {
		t.Errorf("exit %d, outcome %+v, want cancelled:\n%s", code, r.outcome, e)
	}
	for _, s := range not {
		if strings.Contains(e, s) {
			t.Errorf("printed %q:\n%s", s, e)
		}
	}
	return e
}

// pickPageUnless answers the scheme question with Enter, unless skip.
func (r *loginRun) pickPageUnless(t *testing.T, skip bool) {
	t.Helper()
	if !skip {
		r.pickPage(t, passkeyServer)
	}
}

// register starts --register over ada's account and signs it in.
func register(t *testing.T, opts loginOpts, passkey bool) (*loginRun, *fakeserver.Server, *fakeserver.Conn, string, string) {
	t.Helper()
	srv := fakeserver.Start(t)
	sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada", Passkey: passkey})
	opts.stateDir = sd
	r := startLogin(t, opts, "--register", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	return r, srv, c, sd, path
}

// A diversion that is undone gives SIGINT back to the one before it; one
// that was undone is never restored, in whatever order they go.
func TestInterruptRouterNests(t *testing.T) {
	r := &interruptRouter{}
	var got string
	divert := func(name string) func() { return r.divert(func() { got = name }) }
	at := func(want string) {
		t.Helper()
		got = ""
		if r.to != nil {
			r.to()
		}
		if got != want {
			t.Errorf("SIGINT goes to %q, want %q", got, want)
		}
	}
	a := divert("a")
	b := divert("b")
	at("b")
	b()
	at("a")
	b()
	at("a")
	c := divert("c")
	d := divert("d")
	c() // out of order
	at("d")
	d()
	at("a")
	a()
	at("")
	c()
	d()
	at("")
}

// In the UI's sign-in, a SIGINT after the server signed in is kept and the
// question asked; one between Run's return and Outcome does not end the
// program.
func TestUISignInKeptAfterSIGINT(t *testing.T) {
	srv := fakeserver.Start(t)
	a, _, sd := uiSignInAccounts(t, false)
	storeAccount2(t, sd, srv.URL, bobStored)
	ctx, send := signalled(t)
	a.ctx = ctx
	ft := newFakeTerm(true)
	t.Cleanup(func() { ft.w.Close() })
	a.term = ft
	env := a.login
	var once sync.Once
	a.login = func(w io.Writer) loginEnv {
		l := env(w)
		l.AfterFinish = func() { once.Do(func() { send(os.Interrupt) }) }
		return l
	}
	c := a.accounts().SignIn(srv.URL, false)
	var term syncBuf
	c.SetStdout(&term)
	done := make(chan error, 1)
	go func() { done <- c.Run() }()
	conn := srv.Accept()
	conn.SendServer(passkeyServer)
	waitFor(t, &term, "Enter = ")
	ft.typeKeys(t, "\r")
	f, _ := expectAuth(t, conn)
	conn.Reply(f.ID, `{"external":{"url":"`+pageURL(srv.URL)+`"}}`)
	waitFor(t, &term, "Ctrl+C cancels > ")
	m := linkRe.FindStringSubmatch(term.String())
	if m == nil {
		t.Fatalf("no link:\n%s", term.String())
	}
	u, err := url.Parse(m[1])
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	ft.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	finish(t, conn, q, "C", adaResult)
	waitFor(t, &term, questionLine)
	ft.typeKeys(t, "y")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	send(os.Interrupt)
	if ctx.Err() != nil {
		t.Error("a SIGINT before Outcome ended the program")
	}
	if o := c.Outcome(); o.Cancelled || o.User == nil || strings.Count(term.String(), keptLine) != 1 {
		t.Errorf("outcome %+v:\n%s", o, term.String())
	}
}

// After a cancel, while something still blocks, a SIGINT reaches the
// router's own action.
func TestLoginSIGINTAfterCancelEndsProgram(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, bobStored)
	lockStore(t, sd, srv.URL)
	ctx, send := signalled(t)
	release := make(chan struct{})
	blocked := make(chan struct{})
	var once sync.Once
	r := startLogin(t, loginOpts{stateDir: sd, ctx: ctx, afterLockWait: func(<-chan []byte) {
		once.Do(func() { close(blocked); <-release })
	}}, srv.URL)
	pageSignedIn(t, srv, r)
	waitFor(t, r.stderr, "Signed in as")
	time.Sleep(100 * time.Millisecond)
	send(os.Interrupt)
	<-blocked
	if ctx.Err() != nil {
		t.Fatal("the first SIGINT ended the program")
	}
	send(os.Interrupt)
	if ctx.Err() == nil {
		t.Error("a SIGINT after the cancel did not end the program")
	}
	close(release)
	checkCancelledRun(t, r)
}

// Without a terminal a SIGINT cancels at each step, and stdin is left for
// the redirect prompt.
func TestLoginSIGINTWithoutTerminal(t *testing.T) {
	t.Run("dial", func(t *testing.T) {
		ctx, send := signalled(t)
		r := startLogin(t, loginOpts{noTTY: true, ctx: ctx, dialBare: func(ctx context.Context, _ client.Config) (*client.Bare, error) {
			send(os.Interrupt)
			<-ctx.Done()
			return nil, ctx.Err()
		}}, "ws://127.0.0.1:1/")
		checkCancelledRun(t, r)
	})
	t.Run("token sign-in", func(t *testing.T) {
		srv := fakeserver.Start(t)
		ctx, send := signalled(t)
		r := startLogin(t, loginOpts{noTTY: true, ctx: ctx}, "--token", "inv_X", srv.URL)
		c := srv.Accept()
		c.SendServer(passkeyServer)
		expectAuth(t, c)
		send(os.Interrupt)
		checkCancelledRun(t, r)
	})
	for _, at := range []string{"redirect", "finish", "store"} {
		t.Run(at, func(t *testing.T) {
			srv := fakeserver.Start(t)
			ctx, send := signalled(t)
			sd := filepath.Join(t.TempDir(), "state")
			if at == "store" {
				lockStore(t, sd, srv.URL)
			}
			r := startLogin(t, loginOpts{noTTY: true, ctx: ctx, stateDir: sd}, srv.URL)
			c := begin(t, r, srv, passkeyServer)
			q := r.link(t, 1)
			if at != "redirect" {
				r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\n")
				if at == "finish" {
					expectAuth(t, c)
				} else {
					finish(t, c, q, "C", adaResult)
					waitFor(t, r.stderr, "Signed in as")
					time.Sleep(100 * time.Millisecond)
				}
			}
			send(os.Interrupt)
			checkCancelledRun(t, r)
			if _, ok := storedAccount(t, sd, srv.URL); ok {
				t.Error("something was stored")
			}
		})
	}
	t.Run("stdin waits for the redirect prompt", func(t *testing.T) {
		srv := fakeserver.Start(t)
		ctx, send := signalled(t)
		r := startLogin(t, loginOpts{noTTY: true, ctx: ctx}, srv.URL)
		c := srv.Accept()
		c.SendServer(passkeyServer)
		f, _ := expectAuth(t, c)
		r.term.typeKeys(t, "early\n")
		time.Sleep(100 * time.Millisecond)
		c.Reply(f.ID, `{"external":{"url":"`+pageURL(srv.URL)+`"}}`)
		waitFor(t, r.stderr, "wrong host") // "early" is not an address
		send(os.Interrupt)
		checkCancelledRun(t, r)
	})
}

// Two presses in one read as the server signs in: the kept line once, and
// the second is the press repeated, which is dropped.
func TestN54_TwoPressesInOneReadAsSignedIn(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, bobStored)
	var r *loginRun
	var once sync.Once
	r = startLogin(t, loginOpts{stateDir: sd, afterFinish: func() {
		once.Do(func() {
			r.term.typeKeys(t, "\x03\x03")
			r.awaitKey(t)
		})
	}}, srv.URL)
	pageSignedIn(t, srv, r)
	waitFor(t, r.stderr, questionLine)
	r.term.typeKeys(t, "y")
	if code := r.wait(t); code != 0 || strings.Count(r.stderr.String(), keptLine) != 1 {
		t.Errorf("exit %d:\n%s", code, r.stderr.String())
	}
}

// The end keeps no sign-in and opens no question.
func TestLoginSIGTERMCancels(t *testing.T) {
	for _, at := range []string{"sign-in", "finish", "save", "store", "guest store"} {
		t.Run(at, func(t *testing.T) {
			srv := fakeserver.Start(t)
			ctx, send := signalled(t)
			sd := filepath.Join(t.TempDir(), "state")
			var r *loginRun
			var h *auth.Held
			switch at {
			case "sign-in":
				r = startLogin(t, loginOpts{ctx: ctx, stateDir: sd}, "--guest", srv.URL)
				c := srv.Accept()
				c.SendServer(tokenServer)
				expectAuth(t, c)
				send(syscall.SIGTERM)
			case "finish":
				var once sync.Once
				r = startLogin(t, loginOpts{ctx: ctx, stateDir: sd, afterFinish: func() {
					once.Do(func() { send(syscall.SIGTERM) })
				}}, srv.URL)
				pageSignedIn(t, srv, r)
			case "save", "store":
				if at == "save" {
					storeAccount2(t, sd, srv.URL, bobStored)
				}
				lockStore(t, sd, srv.URL)
				r = startLogin(t, loginOpts{ctx: ctx, stateDir: sd}, srv.URL)
				pageSignedIn(t, srv, r)
				waitFor(t, r.stderr, "Signed in as")
				time.Sleep(100 * time.Millisecond)
				send(syscall.SIGTERM)
			case "guest store":
				h = lockStore(t, sd, srv.URL)
				r = startLogin(t, loginOpts{ctx: ctx, stateDir: sd}, "--guest", srv.URL)
				c := srv.Accept()
				c.SendServer(tokenServer)
				f, _ := expectAuth(t, c)
				c.Reply(f.ID, adaResult)
				waitFor(t, r.stderr, "Signed in as")
				time.Sleep(100 * time.Millisecond)
				send(syscall.SIGTERM)
				waitFor(t, r.stderr, "The guest's token is being saved")
				h.Unlock()
				// The only copy is stored.
				if code := r.wait(t); code != 0 {
					t.Errorf("exit %d:\n%s", code, r.stderr.String())
				}
				if a, _ := storedAccount(t, sd, srv.URL); a.Token != "st_ADA_TOKEN" {
					t.Errorf("stored %+v", a)
				}
				return
			}
			checkCancelledRun(t, r, keptLine, "Replace it with", "being saved")
			if at != "save" && at != "store" {
				if _, ok := storedAccount(t, sd, srv.URL); ok {
					t.Error("something was stored")
				}
			}
		})
	}
}

// --register: a press that came before a reauthenticate refusal is handled
// cancels: the refusal is not said, and no begin is sent.
func TestN59_PressBeforeRefusalCancels(t *testing.T) {
	for _, way := range []string{"key", "SIGINT"} {
		t.Run(way, func(t *testing.T) {
			ctx, send := signalled(t)
			var r *loginRun
			var once sync.Once
			r, srv, c, _, _ := register(t, loginOpts{ctx: ctx, afterRefusal: func() {
				once.Do(func() {
					if way == "key" {
						pressNow(t, r)
						return
					}
					send(os.Interrupt)
				})
			}}, false)
			f, _ := pageRound(t, r, c, srv.URL, "register", 1)
			c.Send(`{"id":"` + f.ID + `","error":` + refusal + `}`)
			checkCancelledRun(t, r, "did not add the passkey", "Sign in with one of")
			c.ExpectClosed() // with no frame before the end
		})
	}
}

// --register: a save that a press or the end no longer cancels shows its
// error when it fails.
func TestN59_SaveErrorShownAfterPress(t *testing.T) {
	for _, way := range []string{"key", "SIGINT", "SIGTERM"} {
		for _, at := range []string{"before the link", "after the passkey was added"} {
			t.Run(way+" "+at, func(t *testing.T) {
				ctx, send := signalled(t)
				waiting := make(chan struct{}, 4)
				passkey := at == "before the link"
				r, srv, c, sd, path := register(t, loginOpts{ctx: ctx, lockWaiting: func() { waiting <- struct{}{} }}, passkey)
				action, line := "register", "The passkey was added; its token is being saved. Wait..."
				if passkey {
					action, line = "login", savingLine
				}
				f, _ := pageRound(t, r, c, srv.URL, action, 1)
				h := lockStore(t, sd, srv.URL)
				c.Reply(f.ID, `{"you":{"user_id":"ada"},"token":"st_ADA2"}`)
				<-waiting
				switch way {
				case "key":
					r.term.typeKeys(t, "\x03")
				case "SIGINT":
					send(os.Interrupt)
				default:
					send(syscall.SIGTERM)
				}
				waitFor(t, r.stderr, line)
				writeNewer(t, path)
				h.Unlock()
				code := r.wait(t)
				if e := r.stderr.String(); code != 1 || r.outcome.Cancelled || !strings.Contains(e, "login: the stored account could not be updated: ") {
					t.Errorf("exit %d, want the save's error:\n%s", code, e)
				}
			})
		}
	}
}

// Before the replace question with an account file that does not read: with
// nothing to lose a press cancels without the question, and with an only
// copy the question is asked.
func TestLoginPressBeforeUnreadableQuestion(t *testing.T) {
	const asked = "The stored account file of this server cannot be read"
	for _, only := range []bool{false, true} {
		t.Run(map[bool]string{false: "nothing to lose", true: "only copy"}[only], func(t *testing.T) {
			srv := fakeserver.Start(t)
			sd, path := storeAccount(t, srv.URL, bobStored)
			unreadableAccount(t, path, "mode")
			h := lockStore(t, sd, srv.URL)
			var r *loginRun
			if only {
				r = startLogin(t, loginOpts{stateDir: sd}, "--token", "inv_X", srv.URL)
				inviteSignedIn(t, srv)
			} else {
				r = startLogin(t, loginOpts{stateDir: sd}, srv.URL)
				pageSignedIn(t, srv, r)
			}
			waitFor(t, r.stderr, "Signed in as")
			time.Sleep(100 * time.Millisecond)
			r.term.typeKeys(t, "\x03")
			if !only {
				checkCancelledRun(t, r, asked)
				return
			}
			waitFor(t, r.stderr, savingLine)
			h.Unlock()
			waitFor(t, r.stderr, asked)
			waitFor(t, r.stderr, "[y/N] ")
			r.term.typeKeys(t, "y")
			if code := r.wait(t); code != 0 {
				t.Errorf("exit %d:\n%s", code, r.stderr.String())
			}
		})
	}
}

// Two presses with a guest's only copy say once that it is being saved, and
// the question is asked.
func TestN55_GuestSavingLineOnce(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, bobStored)
	h := lockStore(t, sd, srv.URL)
	r := startLogin(t, loginOpts{stateDir: sd}, "--guest", srv.URL)
	c := srv.Accept()
	c.SendServer(tokenServer)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, adaResult)
	waitFor(t, r.stderr, "Signed in as")
	time.Sleep(100 * time.Millisecond)
	pressNow(t, r)
	pressNow(t, r)
	h.Unlock()
	waitFor(t, r.stderr, questionLine)
	r.term.typeKeys(t, "y")
	code := r.wait(t)
	if e := r.stderr.String(); code != 0 || strings.Count(e, "The guest's token is being saved") != 1 {
		t.Errorf("exit %d:\n%s", code, e)
	}
}

// With no question left and the lock free, a press before the lock is taken
// cancels. After it the account is stored, whatever comes: a second SIGINT
// does not kill the process in the middle of the save (signalled's kill
// fails the test).
func TestLoginPressAroundFreeLock(t *testing.T) {
	for _, before := range []bool{true, false} {
		t.Run(map[bool]string{true: "before", false: "after"}[before], func(t *testing.T) {
			srv := fakeserver.Start(t)
			ctx, send := signalled(t)
			opts := loginOpts{ctx: ctx}
			press := func() { send(os.Interrupt) }
			if before {
				opts.beforeLock = press
			} else {
				opts.lockTaken = func() { press(); press() }
			}
			r := startLogin(t, opts, srv.URL)
			pageSignedIn(t, srv, r)
			code := r.wait(t)
			_, ok := storedAccount(t, r.stateDir, srv.URL)
			if before && (code != 1 || !r.outcome.Cancelled || ok) || !before && (code != 0 || r.outcome.Cancelled || !ok) {
				t.Errorf("exit %d, stored %v:\n%s", code, ok, r.stderr.String())
			}
		})
	}
}

// A SIGINT at each prompt ends the prompt's line, with no empty line before
// "sign-in cancelled".
func TestLoginSIGINTAtEachPrompt(t *testing.T) {
	for _, at := range []string{"scheme", "token", "redirect", "replace"} {
		t.Run(at, func(t *testing.T) {
			srv := fakeserver.Start(t)
			sd, _ := storeAccount(t, srv.URL, bobStored)
			ctx, send := signalled(t)
			args := []string{srv.URL}
			if at == "token" {
				args = []string{"--token-stdin", srv.URL}
			}
			r := startLogin(t, loginOpts{stateDir: sd, ctx: ctx}, args...)
			c := srv.Accept()
			switch at {
			case "scheme":
				c.SendServer(tokenServer)
				waitFor(t, r.stderr, "Enter = passkey > ")
			case "token":
				c.SendServer(passkeyServer)
				waitFor(t, r.stderr, "Token (not shown) > ")
			default:
				c.SendServer(passkeyServer)
				r.pickPage(t, passkeyServer)
				f, _ := expectAuth(t, c)
				c.Reply(f.ID, `{"external":{"url":"`+pageURL(srv.URL)+`"}}`)
				q := r.link(t, 1)
				waitFor(t, r.stderr, "Ctrl+C cancels > ")
				if at == "replace" {
					r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
					finish(t, c, q, "C", adaResult)
					waitFor(t, r.stderr, questionLine)
				}
			}
			time.Sleep(50 * time.Millisecond)
			send(os.Interrupt)
			checkCancelledRun(t, r)
			got := printedLines(r)
			// The replace prompt's line may be followed by the lost note
			// only for an only copy; here nothing follows.
			if !strings.HasSuffix(got, "\x1b[K\nsign-in cancelled\n") {
				t.Errorf("want the prompt's line, then the cancel:\n%q", got)
			}
		})
	}
}

// The end of the keys at a prompt that it cancels ends the prompt's line too.
func TestLoginKeysEndAtEachPrompt(t *testing.T) {
	for _, at := range []string{"scheme", "token", "redirect"} {
		t.Run(at, func(t *testing.T) {
			srv := fakeserver.Start(t)
			args := []string{srv.URL}
			if at == "token" {
				args = []string{"--token-stdin", srv.URL}
			}
			r := startLogin(t, loginOpts{}, args...)
			switch at {
			case "scheme":
				srv.Accept().SendServer(tokenServer)
				waitFor(t, r.stderr, "Enter = passkey > ")
			case "token":
				srv.Accept().SendServer(passkeyServer)
				waitFor(t, r.stderr, "Token (not shown) > ")
			default:
				begin(t, r, srv, passkeyServer)
				waitFor(t, r.stderr, "Ctrl+C cancels > ")
			}
			r.term.w.Close()
			checkCancelledRun(t, r)
			if got := printedLines(r); !strings.HasSuffix(got, "\x1b[K\nsign-in cancelled\n") {
				t.Errorf("want the prompt's line, then the cancel:\n%q", got)
			}
		})
	}
}

// --register: once the passkey sign-in's new token is saved, signals are not
// held while the new passkey's link waits.
func TestN59_NoHoldAtSecondLink(t *testing.T) {
	r, srv, c, _, _ := register(t, loginOpts{}, true)
	f, _ := pageRound(t, r, c, srv.URL, "login", 1)
	c.Reply(f.ID, `{"you":{"user_id":"ada"},"token":"st_ADA2"}`)
	f, _ = expectAuth(t, c)
	c.Reply(f.ID, `{"external":{"url":"`+pageURL(srv.URL)+`"}}`)
	r.link(t, 2)
	interrupts.mu.Lock()
	holds := interrupts.holds
	interrupts.mu.Unlock()
	if holds != 0 {
		t.Errorf("%d holds at the second link, want none", holds)
	}
	r.term.typeKeys(t, "\x03")
	checkCancelledRun(t, r)
}

// --replace asks nobody, so it takes the token lock once: a press cancels
// until then, over another user's account and over one that does not read,
// and the account is stored after it.
func TestLoginReplaceTakesLockOnce(t *testing.T) {
	for _, file := range []string{"another user's", "unreadable"} {
		for _, press := range []string{"in the lock wait", "at a second wait"} {
			t.Run(file+", "+press, func(t *testing.T) {
				srv := fakeserver.Start(t)
				sd, path := storeAccount(t, srv.URL, bobStored)
				if file == "unreadable" {
					unreadableAccount(t, path, "mode")
				}
				ctx, send := signalled(t)
				var locks atomic.Int32
				opts := loginOpts{stateDir: sd, ctx: ctx, beforeLock: func() {
					if locks.Add(1) == 2 {
						send(os.Interrupt)
					}
				}}
				if press == "in the lock wait" {
					lockStore(t, sd, srv.URL) // held until the end
				}
				before, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				r := startLogin(t, opts, "--replace", srv.URL)
				pageSignedIn(t, srv, r)
				if press == "in the lock wait" {
					waitFor(t, r.stderr, "Signed in as")
					time.Sleep(100 * time.Millisecond)
					send(os.Interrupt)
					checkCancelledRun(t, r)
					if after, _ := os.ReadFile(path); string(after) != string(before) {
						t.Error("the account file changed")
					}
					return
				}
				if code := r.wait(t); code != 0 || locks.Load() != 1 {
					t.Errorf("exit %d, waited for the lock %d times, want once:\n%s", code, locks.Load(), r.stderr.String())
				}
				if a, _ := storedAccount(t, sd, srv.URL); a.UserID != "ada" {
					t.Errorf("stored %+v", a)
				}
			})
		}
	}
}

// A token typed right after the scheme question's answer is the token
// prompt's.
func TestLoginTokenTypedAfterSchemeAnswer(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	c := srv.Accept()
	c.SendServer(tokenServer)
	waitFor(t, r.stderr, "Enter = passkey > ")
	r.term.typeKeys(t, "t")
	r.term.typeKeys(t, "st_TYPED\r")
	f, p := expectAuth(t, c)
	if p.Token != "st_TYPED" {
		t.Errorf("auth %s", f.Params)
	}
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	if code := r.wait(t); code != 0 {
		t.Errorf("exit %d:\n%s", code, r.stderr.String())
	}
}

// A save that fails after a press shows its error, with the lost note for an
// only copy.
func TestN55_SaveFailsAfterPress(t *testing.T) {
	for _, at := range []string{"only copy, a question may follow", "only copy, no question", "no question, lock taken"} {
		t.Run(at, func(t *testing.T) {
			srv := fakeserver.Start(t)
			ctx, send := signalled(t)
			sd := filepath.Join(t.TempDir(), "state")
			if at == "only copy, a question may follow" {
				storeAccount2(t, sd, srv.URL, bobStored)
			}
			path := accountPath(sd, srv.URL)
			opts := loginOpts{ctx: ctx, stateDir: sd}
			var r *loginRun
			if at == "no question, lock taken" {
				opts.lockTaken = func() {
					writeNewer(t, path)
					send(os.Interrupt)
				}
				r = startLogin(t, opts, srv.URL)
				pageSignedIn(t, srv, r)
			} else {
				h := lockStore(t, sd, srv.URL)
				r = startLogin(t, opts, "--token", "inv_X", srv.URL)
				inviteSignedIn(t, srv)
				waitFor(t, r.stderr, "Signed in as")
				time.Sleep(100 * time.Millisecond)
				send(os.Interrupt)
				waitFor(t, r.stderr, savingLine)
				writeNewer(t, path)
				h.Unlock()
			}
			code := r.wait(t)
			e := r.stderr.String()
			if code != 1 || r.outcome.Cancelled || !strings.Contains(e, "the account could not be stored: ") {
				t.Errorf("exit %d, want the save's error:\n%s", code, e)
			}
			if at != "no question, lock taken" && !strings.Contains(e, lostNote) {
				t.Errorf("no lost note:\n%s", e)
			}
		})
	}
}

// A second SIGINT and a SIGTERM while a rotated stored token is saved do not
// kill the process (signalled's kill fails the test).
func TestLoginSignalsWhileRotatedTokenSaved(t *testing.T) {
	const rotated = `{"you":{"user_id":"ada"},"token":"st_ADA2"}`
	for _, at := range []string{"sign-in", "addition", "redial"} {
		t.Run(at, func(t *testing.T) {
			ctx, send := signalled(t)
			var saves atomic.Int32
			opts := loginOpts{ctx: ctx, silent: at == "redial", afterStoredSave: func() {
				if at == "redial" && saves.Add(1) == 1 {
					return
				}
				send(syscall.SIGTERM)
				send(os.Interrupt)
				send(syscall.SIGTERM)
			}}
			var r *loginRun
			var sd, addr string
			switch at {
			case "sign-in":
				srv := fakeserver.Start(t)
				addr = srv.URL
				sd, _ = storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada"})
				opts.stateDir = sd
				r = startLogin(t, opts, "--token", "st_ADA", srv.URL)
				c := srv.Accept()
				c.SendServer(passkeyServer)
				f, _ := expectAuth(t, c)
				c.Reply(f.ID, rotated)
			default:
				srv := fakeserver.Start(t)
				addr = srv.URL
				sd, _ = storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada"})
				opts.stateDir = sd
				r = startLogin(t, opts, "--register", srv.URL)
				c := srv.Accept()
				c.SendServer(passkeyServer)
				f, _ := expectAuth(t, c)
				if at == "addition" {
					c.Reply(f.ID, rotated)
					break
				}
				c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
				f, _ = expectAuth(t, c)
				c.Reply(f.ID, `{"external":{"url":"`+pageURL(srv.URL)+`"}}`)
				q := r.link(t, 1)
				r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
				c = srv.Accept()
				c.SendServer(passkeyServer)
				f, _ = expectAuth(t, c)
				c.Reply(f.ID, rotated)
			}
			// The end cancels, except that a signed-in only copy goes on (4b).
			if at == "sign-in" {
				if code := r.wait(t); code != 0 {
					t.Errorf("exit %d:\n%s", code, r.stderr.String())
				}
			} else {
				checkCancelledRun(t, r)
			}
			if a, _ := storedAccount(t, sd, addr); a.Token != "st_ADA2" {
				t.Errorf("stored %+v:\n%s", a, r.stderr.String())
			}
		})
	}
}

// --register with no stored account, and a page sign-in with nothing to
// store: a press as the server signs in, and one more.
func TestN54_PressesAsSignedInElsewhere(t *testing.T) {
	for _, stores := range []bool{true, false} {
		t.Run(map[bool]string{true: "register, no account", false: "nothing to store"}[stores], func(t *testing.T) {
			srv := fakeserver.Start(t)
			var r *loginRun
			var once sync.Once
			opts := loginOpts{afterFinish: func() {
				once.Do(func() {
					r.term.typeKeys(t, "\x03\x03")
					r.awaitKey(t)
				})
			}}
			args, action, result := []string{srv.URL}, "login", `{"you":{"user_id":"ada"}}`
			if stores {
				args, action, result = []string{"--register", srv.URL}, "register", adaResult
			}
			r = startLogin(t, opts, args...)
			c := srv.Accept()
			c.SendServer(passkeyServer)
			r.pickPageUnless(t, stores)
			f, _ := pageRound(t, r, c, srv.URL, action, 1)
			c.Reply(f.ID, result)
			code := r.wait(t)
			e := r.stderr.String()
			want := 1
			if stores {
				want = 0
			}
			if code != want || r.outcome.Cancelled || strings.Count(e, keptLine) != 1 {
				t.Errorf("exit %d:\n%s", code, e)
			}
		})
	}
}

// Without a terminal nobody is asked: a SIGINT and the end in the lock wait,
// with an only copy over another user's account, still end with --replace
// and the lost note.
func TestN55_NoTerminalAfterPressAndEnd(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, bobStored)
	h := lockStore(t, sd, srv.URL)
	ctx, send := signalled(t)
	r := startLogin(t, loginOpts{noTTY: true, stateDir: sd, ctx: ctx}, "--token", "inv_X", srv.URL)
	inviteSignedIn(t, srv)
	waitFor(t, r.stderr, "Signed in as")
	time.Sleep(100 * time.Millisecond)
	send(os.Interrupt)
	send(syscall.SIGTERM)
	h.Unlock()
	code := r.wait(t)
	e := r.stderr.String()
	if code != 1 || r.outcome.Cancelled || !strings.Contains(e, "--replace replaces it.") || !strings.Contains(e, lostNote) {
		t.Errorf("exit %d:\n%s", code, e)
	}
}

// An addition's redial signs in with the stored token: a press and the end
// in its wait for the lock cancel.
func TestN59_RedialLockWaitCancels(t *testing.T) {
	for _, way := range []string{"key", "SIGINT", "SIGTERM"} {
		t.Run(way, func(t *testing.T) {
			ctx, send := signalled(t)
			r, srv, c, sd, _ := register(t, loginOpts{ctx: ctx, silent: true}, false)
			// The first finish round, on a connection that went silent.
			f, _ := expectAuth(t, c)
			c.Reply(f.ID, `{"external":{"url":"`+pageURL(srv.URL)+`"}}`)
			q := r.link(t, 1)
			h := lockStore(t, sd, srv.URL)
			r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
			c = srv.Accept()
			c.SendServer(passkeyServer)
			time.Sleep(200 * time.Millisecond)
			switch way {
			case "key":
				r.term.typeKeys(t, "\x03")
			case "SIGINT":
				send(os.Interrupt)
			default:
				send(syscall.SIGTERM)
			}
			checkCancelledRun(t, r) // the lock is still held
			h.Unlock()
		})
	}
}

// The end as a step succeeds: no new prompt, question or link.
func TestLoginEndAsStepSucceeds(t *testing.T) {
	t.Run("dial", func(t *testing.T) {
		srv := fakeserver.Start(t)
		ctx, send := signalled(t)
		r := startLogin(t, loginOpts{ctx: ctx, dialBare: func(ctx context.Context, cfg client.Config) (*client.Bare, error) {
			b, err := client.DialBare(ctx, cfg)
			send(syscall.SIGTERM)
			return b, err
		}}, srv.URL)
		c := srv.Accept()
		c.SendServer(tokenServer)
		checkCancelledRun(t, r, "Sign in to", "Sign in with")
	})
	t.Run("the addition's stored sign-in", func(t *testing.T) {
		ctx, send := signalled(t)
		r, _, _, _, _ := register(t, loginOpts{ctx: ctx, afterStoredSave: func() { send(syscall.SIGTERM) }}, false)
		checkCancelledRun(t, r, "Adding a passkey", "Open this link")
	})
}

// An addition whose passkey sign-in is another user's, with a press as it is
// answered: the kept line, then the error.
func TestN59_PressAsOtherUserSignsIn(t *testing.T) {
	var r *loginRun
	var once sync.Once
	r, srv, c, sd, path := register(t, loginOpts{afterFinish: func() { once.Do(func() { pressNow(t, r) }) }}, true)
	before, _ := os.ReadFile(path)
	f, _ := pageRound(t, r, c, srv.URL, "login", 1)
	c.Reply(f.ID, `{"you":{"user_id":"bob"},"token":"st_BOB"}`)
	code := r.wait(t)
	e := r.stderr.String()
	_, after, ok := strings.Cut(e, keptLine)
	if code != 1 || r.outcome.Cancelled || !ok || !strings.Contains(after, "the passkey signed in @bob, not @ada") {
		t.Errorf("exit %d:\n%s", code, e)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Errorf("the account file changed in %s", sd)
	}
}
