package client

import (
	"context"
	"encoding/json/v2"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/persist"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

const tokenServer = `{"apron":11,"auth":["token","guest"],"capabilities":["rooms"],"title":"Fake"}`

// storeWith returns a store under a temp state dir holding a for addr.
func storeWith(t *testing.T, addr string, a auth.Account) (*auth.Store, string) {
	t.Helper()
	sd := filepath.Join(t.TempDir(), "state")
	s := auth.NewStore(sd)
	h, err := s.Lock(t.Context(), addr)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Unlock()
	if err := h.Save(a); err != nil {
		t.Fatal(err)
	}
	return s, sd
}

func busy(t *testing.T, st *auth.Store, addr string) bool {
	t.Helper()
	b, err := st.Busy(addr)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func authParams(t *testing.T, f fakeserver.Frame) map[string]any {
	t.Helper()
	var p map[string]any
	if err := json.Unmarshal(f.Params, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// docs/DESIGN.md §5.2 step 4: a stored token signs in with scheme token;
// a rotated token is saved before the session reports the sign-in
// (§3.2.1, docs/DESIGN.md §7.6 "newest wins").
func TestTokenSignInSavesRotation(t *testing.T) {
	srv := fakeserver.Start(t)
	st, _ := storeWith(t, srv.URL, auth.Account{Scheme: "token", Token: "t1", UserID: "ada"})
	h := start(t, srv, func(c *Config) {
		c.Credentials = auth.Stored(st, srv.URL)
		c.Name = "Ada"
	})
	c := srv.Accept()
	c.SendServer(tokenServer)
	a := c.Expect("auth")
	p := authParams(t, a)
	if p["scheme"] != "token" || p["token"] != "t1" || p["agent"] != "apron-tui/test" || p["name"] != "Ada" {
		t.Errorf("auth params %s", a.Params)
	}
	if !busy(t, st, srv.URL) {
		t.Error("the token lock is not held while auth is in flight")
	}
	c.Reply(a.ID, `{"you":{"user_id":"ada","name":"Ada"},"token":"t2"}`)
	si := waitFor[SignedIn](h)
	if si.NewIdentity {
		t.Error("a token sign-in is a new identity")
	}
	if si.Scheme != "token" {
		t.Errorf("the scheme is %q, want token", si.Scheme)
	}
	if got, _, _ := st.Load(srv.URL); got.Token != "t2" {
		t.Errorf("at SignedIn the store holds %q, want t2", got.Token)
	}
	if busy(t, st, srv.URL) {
		t.Error("the token lock is held after the result")
	}
	c.Expect("room_list")
}

// V-P-9 for tokens: a server that does not offer token gets no auth.
func TestTokenNotOfferedNoAuth(t *testing.T) {
	srv := fakeserver.Start(t)
	st, _ := storeWith(t, srv.URL, auth.Account{Scheme: "token", Token: "t1"})
	h := start(t, srv, func(c *Config) { c.Credentials = auth.Stored(st, srv.URL) })
	c := srv.Accept()
	c.SendServer(`{"apron":11,"auth":["guest"]}`)
	ee := h.waitEnd(SignedOut)
	if !strings.Contains(ee.Reason, "token") {
		t.Errorf("reason %q", ee.Reason)
	}
	c.ExpectClosed()
	if busy(t, st, srv.URL) {
		t.Error("lock held after the end")
	}
}

func TestNoStoredAccount(t *testing.T) {
	srv := fakeserver.Start(t)
	st := auth.NewStore(filepath.Join(t.TempDir(), "state"))
	h := start(t, srv, func(c *Config) { c.Credentials = auth.Stored(st, srv.URL) })
	c := srv.Accept()
	c.SendServer(tokenServer)
	if ee := h.waitEnd(SignedOut); !strings.Contains(ee.Reason, "no account") {
		t.Errorf("reason %q", ee.Reason)
	}
	c.ExpectClosed()
}

// docs/DESIGN.md §7.7: an account file that a newer build wrote meanwhile
// ends the session signed out (no retry), with the error, before any auth.
func TestNewerAccountFileSignedOut(t *testing.T) {
	srv := fakeserver.Start(t)
	st, sd := storeWith(t, srv.URL, auth.Account{Scheme: "token", Token: "t1"})
	path := filepath.Join(persist.ServerDir(sd, srv.URL), auth.AccountFile)
	if err := persist.WritePrivate(path, []byte(`{"version":2}`)); err != nil {
		t.Fatal(err)
	}
	h := start(t, srv, func(c *Config) { c.Credentials = auth.Stored(st, srv.URL) })
	c := srv.Accept()
	c.SendServer(tokenServer)
	if sc := h.waitState(SignedOut); !errors.Is(sc.Err, auth.ErrNewerFile) || !strings.Contains(sc.Reason, "update apron-tui") {
		t.Errorf("StateChanged %+v", sc)
	}
	_ = h.waitEnd(SignedOut)
	c.ExpectClosed()
	if busy(t, st, srv.URL) {
		t.Error("lock held after the end")
	}
}

func TestTokenDenied(t *testing.T) {
	srv := fakeserver.Start(t)
	st, _ := storeWith(t, srv.URL, auth.Account{Scheme: "token", Token: "old"})
	h := start(t, srv, func(c *Config) { c.Credentials = auth.Stored(st, srv.URL) })
	c := srv.Accept()
	c.SendServer(tokenServer)
	a := c.Expect("auth")
	c.ReplyError(a.ID, -32001, "Token expired")
	if ee := h.waitEnd(SignedOut); ee.Reason != "Token expired" {
		t.Errorf("reason %q", ee.Reason)
	}
	if busy(t, st, srv.URL) {
		t.Error("lock held after denied")
	}
	if got, _, _ := st.Load(srv.URL); got.Token != "old" {
		t.Errorf("denied changed the store: %+v", got)
	}
}

func TestTokenUnsupportedNamesScheme(t *testing.T) {
	srv := fakeserver.Start(t)
	h := start(t, srv, func(c *Config) {
		c.Credentials = auth.Ephemeral(srv.URL, auth.Account{Scheme: "token", Token: "x"})
	})
	c := srv.Accept()
	c.SendServer(tokenServer)
	a := c.Expect("auth")
	c.ReplyError(a.ID, -32601, "no")
	if ee := h.waitEnd(SignedOut); !strings.Contains(ee.Reason, "token sign-in") {
		t.Errorf("reason %q", ee.Reason)
	}
}

// docs/DESIGN.md §7.6: the lock is awaited for at most 30 s; then the
// attempt fails. Pings go on while it waits.
func TestTokenLockBusy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		st, sd := storeWith(t, srv.URL, auth.Account{Scheme: "token", Token: "t1"})
		other, ok, err := persist.TryLock(filepath.Join(persist.ServerDir(sd, srv.URL), auth.LockFile))
		if !ok || err != nil {
			t.Fatal(ok, err)
		}
		defer other.Unlock()
		h := start(t, srv, func(c *Config) { c.Credentials = auth.Stored(st, srv.URL) })
		c := srv.Accept()
		c.SendServer(`{"apron":11,"auth":["token"],"ping":20}`)
		pings := 0
		for {
			f, ok := c.Next()
			if !ok {
				break
			}
			if f.Method != "ping" {
				t.Fatalf("got %s while the lock is busy", f.Raw)
			}
			pings++
		}
		ee := h.waitEnd(Closed)
		if !strings.Contains(ee.Reason, "another apron-tui process") {
			t.Errorf("reason %q", ee.Reason)
		}
		if pings < 1 {
			t.Errorf("%d pings during a 30 s wait", pings)
		}
	})
}

// The lock is released when the session ends during the sign-in.
func TestTokenLockReleasedOnCancel(t *testing.T) {
	srv := fakeserver.Start(t)
	st, _ := storeWith(t, srv.URL, auth.Account{Scheme: "token", Token: "t1"})
	h := start(t, srv, func(c *Config) { c.Credentials = auth.Stored(st, srv.URL) })
	c := srv.Accept()
	c.SendServer(tokenServer)
	c.Expect("auth")
	h.cancel()
	if err := <-h.done; !errors.Is(err, context.Canceled) {
		t.Errorf("Run = %v", err)
	}
	if busy(t, st, srv.URL) {
		t.Error("lock held after Run returned")
	}
}

// docs/DESIGN.md §7.6: --save over another user's account warns, keeps the
// token for this run, and goes on.
func TestSaveOtherUserWarns(t *testing.T) {
	srv := fakeserver.Start(t)
	st, _ := storeWith(t, srv.URL, auth.Account{Scheme: "token", Token: "bobs", UserID: "bob"})
	h := start(t, srv, func(c *Config) {
		c.Credentials = auth.Saving(st, srv.URL, auth.Account{Scheme: "token", Token: "adas"}, false)
	})
	c := srv.Accept()
	c.SendServer(tokenServer)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"ada"},"token":"adas2"}`)
	w := waitFor[Warning](h)
	if !strings.Contains(w.Text, "bob") || w.OtherUser != "bob" {
		t.Errorf("warning %q", w.Text)
	}
	waitFor[SignedIn](h)
	if got, _, _ := st.Load(srv.URL); got.Token != "bobs" {
		t.Errorf("bob's account changed: %+v", got)
	}
}

// N11 and S-M5: two processes sign in at once against a server that rotates
// the token on every sign-in and denies a replaced one. With the lock held
// across each round trip, both end signed in, and the newest token is
// stored.
func TestN11_ConcurrentSignInsRotateNewestStored(t *testing.T) {
	srv := fakeserver.Start(t)
	st, sd := storeWith(t, srv.URL, auth.Account{Scheme: "token", Token: "t0", UserID: "ada"})

	var mu sync.Mutex
	current, n := "t0", 0
	serve := func(c *fakeserver.Conn) {
		c.SendServer(`{"apron":11,"auth":["token"]}`)
		a := c.Expect("auth")
		p := authParams(t, a)
		mu.Lock()
		defer mu.Unlock()
		if p["token"] != current {
			c.ReplyError(a.ID, -32001, "replaced token")
			return
		}
		n++
		current = "t" + string(rune('0'+n))
		c.Reply(a.ID, `{"you":{"user_id":"ada"},"token":"`+current+`"}`)
	}
	h1 := start(t, srv, func(c *Config) { c.Credentials = auth.Stored(auth.NewStore(sd), srv.URL) })
	h2 := start(t, srv, func(c *Config) { c.Credentials = auth.Stored(auth.NewStore(sd), srv.URL) })
	var wg sync.WaitGroup
	for range 2 {
		c := srv.Accept()
		wg.Go(func() { serve(c) })
	}
	h1.waitState(Live)
	h2.waitState(Live)
	wg.Wait()
	if got, _, _ := st.Load(srv.URL); got.Token != "t2" || current != "t2" {
		t.Errorf("stored %q, server's current %q; want t2", got.Token, current)
	}
}

// docs/DESIGN.md §7.6: an ephemeral session never writes, also when the
// server rotates.
func TestEphemeralRotationNotWritten(t *testing.T) {
	srv := fakeserver.Start(t)
	sd := filepath.Join(t.TempDir(), "state")
	creds := auth.Ephemeral(srv.URL, auth.Account{Scheme: "token", Token: "x"})
	h := start(t, srv, func(c *Config) { c.Credentials = creds })
	c := srv.Accept()
	c.SendServer(`{"apron":11,"auth":["token"]}`)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"ada"},"token":"y"}`)
	h.waitState(Live)
	if ok, _ := auth.NewStore(sd).Has(srv.URL); ok {
		t.Error("written")
	}
	g, _ := creds.Acquire(t.Context())
	defer g.Release()
	if g.Account().Token != "y" {
		t.Errorf("in memory %+v", g.Account())
	}
}

// The default credentials are a guest for this run.
func TestDefaultCredentialsGuest(t *testing.T) {
	srv := fakeserver.Start(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	c.SendServer(guestServer)
	a := c.Expect("auth")
	if p := authParams(t, a); p["scheme"] != "guest" {
		t.Errorf("params %s", a.Params)
	}
	c.Reply(a.ID, `{"you":{"user_id":"guest_1"},"token":"g"}`)
	if si := waitFor[SignedIn](h); !si.NewIdentity {
		t.Error("guest is not a new identity")
	}
}

// N45: a token sign-in sends no Origin, like every connection of an app
// (§4.12.4), also on a server whose error text asks for one.
func TestN45_TokenSignInSendsNoOrigin(t *testing.T) {
	srv := fakeserver.Start(t)
	h := start(t, srv, func(c *Config) {
		c.Credentials = auth.Ephemeral(srv.URL, auth.Account{Scheme: "token", Token: "x"})
	})
	c := srv.Accept()
	if o := c.Header.Get("Origin"); o != "" {
		t.Errorf("Origin header %q", o)
	}
	c.SendServer(tokenServer)
	a := c.Expect("auth")
	c.ReplyError(a.ID, -32001, "This connection sends no Origin; passkeys need a configured origin")
	if ee := h.waitEnd(SignedOut); !strings.Contains(ee.Reason, "Origin") {
		t.Errorf("reason %q", ee.Reason)
	}
}

// §3.2.1, docs/DESIGN.md §7.4: credentials of another address are refused,
// also the same host over ws://.
func TestCredentialsOfAnotherAddressRefused(t *testing.T) {
	st := auth.NewStore(t.TempDir())
	for _, a := range []string{"wss://localhost/", "ws://other.localhost/"} {
		_, err := New(Config{Address: "ws://localhost/", Credentials: auth.Stored(st, a)})
		if err == nil || !strings.Contains(err.Error(), "another server address") {
			t.Errorf("credentials of %s: %v", a, err)
		}
	}
}

// docs/DESIGN.md §7.6: the lock ends with the save, before the listing.
func TestTokenLockReleasedBeforeListing(t *testing.T) {
	srv := fakeserver.Start(t)
	st, _ := storeWith(t, srv.URL, auth.Account{Scheme: "token", Token: "t1"})
	start(t, srv, func(c *Config) { c.Credentials = auth.Stored(st, srv.URL) })
	c := srv.Accept()
	c.SendServer(tokenServer)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"ada"},"token":"t2"}`)
	c.Expect("room_list")
	if busy(t, st, srv.URL) {
		t.Error("the token lock is held while room_list is in flight")
	}
}

// N46: a token is sent when the server lists token only in signup (§3.2:
// a scheme from either list); a denied then signs out.
func TestN46_TokenInSignupOnlyIsSent(t *testing.T) {
	srv := fakeserver.Start(t)
	h := start(t, srv, func(c *Config) {
		c.Credentials = auth.Ephemeral(srv.URL, auth.Account{Scheme: "token", Token: "x"})
	})
	c := srv.Accept()
	c.SendServer(`{"apron":11,"auth":["guest"],"signup":["token"]}`)
	a := c.Expect("auth")
	if p := authParams(t, a); p["scheme"] != "token" || p["token"] != "x" {
		t.Errorf("auth %s", a.Params)
	}
	c.ReplyError(a.ID, -32001, "invites only")
	_ = h.waitEnd(SignedOut)
}

// N47: a guest result with a token from a server that offers no token
// scheme keeps the stored guest a guest.
func TestN47_TokenFromServerWithoutTokenScheme(t *testing.T) {
	srv := fakeserver.Start(t)
	st, _ := storeWith(t, srv.URL, auth.Account{Scheme: "guest"})
	h := start(t, srv, func(c *Config) { c.Credentials = auth.Stored(st, srv.URL) })
	c := srv.Accept()
	c.SendServer(`{"apron":11,"auth":["guest"]}`)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"guest_9"},"token":"unusable"}`)
	h.waitState(Live)
	if got, _, _ := st.Load(srv.URL); got.Scheme != "guest" || got.Token != "" || got.UserID != "guest_9" {
		t.Errorf("stored %+v", got)
	}
}

// docs/DESIGN.md §7.6: a logout --yes while the sign-in waits for its
// reply removes the lock; the sign-in writes nothing and warns, and the
// session goes on with the new token in memory.
func TestTokenSignInLostLockWarns(t *testing.T) {
	srv := fakeserver.Start(t)
	st, _ := storeWith(t, srv.URL, auth.Account{Scheme: "token", Token: "t1", UserID: "ada"})
	creds := auth.Stored(st, srv.URL)
	h := start(t, srv, func(c *Config) { c.Credentials = creds })
	c := srv.Accept()
	c.SendServer(tokenServer)
	a := c.Expect("auth")
	if _, err := st.Remove(srv.URL, true); err != nil {
		t.Fatal(err)
	}
	c.Reply(a.ID, `{"you":{"user_id":"ada","name":"Ada"},"token":"t2"}`)
	w := waitFor[Warning](h)
	const want = "the new token could not be saved (the stored account was removed or replaced during the sign-in); it is kept for this run only"
	if w.Text != want {
		t.Errorf("warning %q; want %q", w.Text, want)
	}
	waitFor[SignedIn](h)
	if ok, _ := st.Has(srv.URL); ok {
		t.Error("an account was written after the removal")
	}
	g, err := creds.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer g.Release()
	if g.Account().Token != "t2" {
		t.Errorf("in memory %+v; want t2", g.Account())
	}
}
