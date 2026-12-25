package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/persist"
	"github.com/laraande/apron-tui/internal/signin"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// noteTexts are an outcome's notes as strings.
func noteTexts(o signin.Outcome) []string {
	var out []string
	for _, n := range o.Notes {
		out = append(out, n.String())
	}
	return out
}

// The notices login prints beside the outcome are in it too, for the UI
// (M2.3d1's review): each case's notes, in order.
func TestSignInOutcomeNotes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		server string
		result string
		stored *auth.Account
		no     string // answers the replace question with n, after this prompt
		code   int
		want   []string
	}{
		{"guest", guestServer, `{"you":{"user_id":"g1"}}`, nil, "", 0,
			[]string{"Stored as a guest for %s. A guest has no way back into this account: each later run signs in as a new guest."}},
		{"only way back", `{"apron":10,"auth":["webauthn","token","guest"]}`, `{"you":{"user_id":"g2"},"token":"st_G2"}`, nil, "", 0,
			[]string{"This token is the only way back into this account. Add a passkey with: apron-tui login --register %s"}},
		{"token not stored", `{"apron":10,"auth":["webauthn","token","guest"]}`, `{"you":{"user_id":"g3"},"token":"st_G3"}`,
			&auth.Account{Scheme: "token", Token: "st_BOB", UserID: "bob"}, "Replace it with @g3? [y/N] ", 1,
			[]string{"login: the token of @g3 was not stored; if it was the only way back into that account, that account cannot be signed in to again"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			var opts loginOpts
			if tc.stored != nil {
				opts.stateDir, _ = storeAccount(t, srv.URL, *tc.stored)
			}
			r := startLogin(t, opts, "--guest", srv.URL)
			c := srv.Accept()
			c.SendServer(tc.server)
			f, _ := expectAuth(t, c)
			c.Reply(f.ID, tc.result)
			if tc.no != "" {
				waitFor(t, r.stderr, tc.no)
				r.term.typeKeys(t, "n")
			}
			if code := r.wait(t); code != tc.code {
				t.Fatalf("exit %d:\n%s", code, r.stderr.String())
			}
			// N118: a guest without a token is not named in the UI.
			if r.outcome.Guest != (tc.name == "guest") {
				t.Errorf("guest %v", r.outcome.Guest)
			}
			got := noteTexts(r.outcome)
			if len(got) != len(tc.want) {
				t.Fatalf("notes %q", got)
			}
			for i, w := range tc.want {
				if w = strings.ReplaceAll(w, "%s", srv.URL); got[i] != w {
					t.Errorf("note %d: %q, want %q", i, got[i], w)
				}
				if !strings.Contains(r.stderr.String(), got[i]) {
					t.Errorf("note %d not printed", i)
				}
			}
		})
	}
}

// A servers.toml that cannot be updated is a note: the account is stored,
// and the sign-in succeeded.
func TestSignInOutcomeServersWarning(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes a read-only directory")
	}
	srv := fakeserver.Start(t)
	cfg := filepath.Join(t.TempDir(), "config")
	if err := os.MkdirAll(cfg, 0o700); err != nil {
		t.Fatal(err)
	}
	r := startLogin(t, loginOpts{cfgDir: cfg}, "--guest", srv.URL)
	c := srv.Accept()
	c.SendServer(guestServer)
	f, _ := expectAuth(t, c)
	mustChmod(t, cfg, 0o500)
	restoreMode(t, cfg, 0o700)
	c.Reply(f.ID, `{"you":{"user_id":"g1"}}`)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	got := noteTexts(r.outcome)
	if len(got) != 2 || !strings.HasPrefix(got[1], "login: warning: could not add the server to servers.toml: ") {
		t.Errorf("notes %q", got)
	}
}

// The terminal's reader stops once no question is left, before the
// account is stored, so a key typed meanwhile is left for the UI
// (M2.3d1's review): the raw mode ends while the store's lock is held.
func TestSignInStopsKeysBeforeStoring(t *testing.T) {
	srv := fakeserver.Start(t)
	sd := filepath.Join(t.TempDir(), "state")
	r := startLogin(t, loginOpts{stateDir: sd}, "--guest", srv.URL)
	c := srv.Accept()
	c.SendServer(guestServer)
	f, _ := expectAuth(t, c)
	h, err := auth.NewStore(sd).Lock(t.Context(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	c.Reply(f.ID, `{"you":{"user_id":"g1"}}`)
	deadline := time.Now().Add(10 * time.Second)
	for r.term.raw.Load() {
		if time.Now().After(deadline) {
			h.Unlock()
			t.Fatal("still reading the terminal while the account waits to be stored")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, ok := storedAccount(t, sd, srv.URL); ok {
		t.Error("stored before the lock was free")
	}
	h.Unlock()
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
}

// login's own failures before the sign-in carry their reason, for the UI.
func TestLoginOutcomeReason(t *testing.T) {
	r := startLogin(t, loginOpts{}, "--guest", "https://chat.example")
	if code := r.wait(t); code != 2 || r.outcome.Reason.String() == "" ||
		!strings.Contains(r.stderr.String(), "login: "+r.outcome.Reason.String()) {
		t.Errorf("exit %d, reason %q:\n%s", code, r.outcome.Reason, r.stderr.String())
	}
}

// B7 (slice M2.3d2): a Ctrl+C or the end while a new token is stored (here:
// the token lock is held by another process) does not drop it: a guest's
// token, or one a token sign-in's result carries, may be the only way back
// (N55), so a line says it is being saved, the store finishes, and the
// account is kept. A sign-in with no new token loses nothing and still
// cancels, as a passkey sign-in does (TestLoginCancelledWhileSaving).
func TestLoginInterruptKeepsNewToken(t *testing.T) {
	for _, tc := range []struct {
		name   string
		args   []string
		server string
		result string
		say    string // the wait line; "": cancelled, nothing stored
		token  string
	}{
		{"guest token", []string{"--guest"}, `{"apron":10,"auth":["webauthn","token","guest"]}`, `{"you":{"user_id":"g1"},"token":"st_G1"}`,
			"The guest's token is being saved: it is the only way back into this account. Wait...", "st_G1"},
		{"guest without token", []string{"--guest"}, guestServer, `{"you":{"user_id":"g2"}}`, "", ""},
		// S2 (decided 2026-12-09): a token sign-in whose result carries a
		// new token (an invite redeemed) is kept the same way.
		{"new token", []string{"--token", "inv_X"}, passkeyServer, `{"you":{"user_id":"bea"},"token":"st_BEA"}`,
			"The new token is being saved: it is the only way back into this account. Wait...", "st_BEA"},
		{"token without new token", []string{"--token", "st_BEA"}, passkeyServer, `{"you":{"user_id":"bea"}}`, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			sd := filepath.Join(t.TempDir(), "state")
			h, err := auth.NewStore(sd).Lock(t.Context(), srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			r := startLogin(t, loginOpts{stateDir: sd}, append(tc.args, srv.URL)...)
			c := srv.Accept()
			c.SendServer(tc.server)
			f, _ := expectAuth(t, c)
			c.Reply(f.ID, tc.result)
			waitFor(t, r.stderr, "Signed in as")
			time.Sleep(100 * time.Millisecond)
			r.cancel()
			if tc.say != "" {
				waitFor(t, r.stderr, tc.say)
			} else {
				time.Sleep(100 * time.Millisecond)
			}
			h.Unlock()
			code := r.wait(t)
			a, ok := storedAccount(t, sd, srv.URL)
			if tc.say == "" {
				if code != 1 || !r.outcome.Cancelled || ok {
					t.Errorf("exit %d, stored %v:\n%s", code, ok, r.stderr.String())
				}
				return
			}
			if code != 0 || r.outcome.Cancelled || !ok || a.Token != tc.token {
				t.Errorf("exit %d, stored %+v %v:\n%s", code, a, ok, r.stderr.String())
			}
		})
	}
}

// waitKeysStopped waits until r's terminal reader has stopped (raw mode
// ended) while h, the store's lock, holds the account back; it fails t
// otherwise.
func waitKeysStopped(t *testing.T, r *loginRun, h *auth.Held) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for r.term.raw.Load() {
		if time.Now().After(deadline) {
			h.Unlock()
			t.Fatal("still reading the terminal while the account waits to be stored")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// B6 with another user's account stored: with --replace no question is
// asked, so the reader stops before the store; when the replace question
// is asked, it stops once it is answered, not after the store (found by
// the M2.3d2 code review).
func TestSignInStopsKeysAfterReplace(t *testing.T) {
	bob := auth.Account{Scheme: "token", Token: "st_BOB", UserID: "bob"}
	t.Run("--replace", func(t *testing.T) {
		srv := fakeserver.Start(t)
		sd, _ := storeAccount(t, srv.URL, bob)
		r := startLogin(t, loginOpts{stateDir: sd}, "--guest", "--replace", srv.URL)
		c := srv.Accept()
		c.SendServer(guestServer)
		f, _ := expectAuth(t, c)
		h, err := auth.NewStore(sd).Lock(t.Context(), srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		c.Reply(f.ID, `{"you":{"user_id":"g1"}}`)
		waitKeysStopped(t, r, h)
		h.Unlock()
		if code := r.wait(t); code != 0 {
			t.Fatalf("exit %d:\n%s", code, r.stderr.String())
		}
	})
	t.Run("answered", func(t *testing.T) {
		srv := fakeserver.Start(t)
		sd, _ := storeAccount(t, srv.URL, bob)
		r := startLogin(t, loginOpts{stateDir: sd}, "--guest", srv.URL)
		c := srv.Accept()
		c.SendServer(guestServer)
		f, _ := expectAuth(t, c)
		c.Reply(f.ID, `{"you":{"user_id":"g1"}}`)
		waitFor(t, r.stderr, "Replace it with @g1? [y/N] ")
		h, err := auth.NewStore(sd).Lock(t.Context(), srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		r.term.typeKeys(t, "y")
		waitKeysStopped(t, r, h)
		h.Unlock()
		if code := r.wait(t); code != 0 {
			t.Fatalf("exit %d:\n%s", code, r.stderr.String())
		}
	})
}

// N55: a token that may be the only way back and still fails to store
// (here the lock cannot be taken: its file is a directory) says it was
// not stored, as the other failures to store do (found by the d2 fix
// PR's spec review).
func TestN55_StoreFailureWarnsLost(t *testing.T) {
	srv := fakeserver.Start(t)
	sd := filepath.Join(t.TempDir(), "state")
	dir, err := persist.EnsureServerDir(sd, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, auth.LockFile), 0o700); err != nil {
		t.Fatal(err)
	}
	r := startLogin(t, loginOpts{stateDir: sd}, "--guest", srv.URL)
	c := srv.Accept()
	c.SendServer(`{"apron":10,"auth":["webauthn","token","guest"]}`)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"you":{"user_id":"g1"},"token":"st_G1"}`)
	code := r.wait(t)
	out := r.stderr.String()
	if code != 1 || !strings.Contains(out, "could not be stored") || !strings.Contains(out, "the token of @g1 was not stored") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

// N55: a Ctrl+C during the question before replacing another user's
// account cancels the sign-in, also when its token is kept through a
// Ctrl+C in the store (B7): nothing was stored, so it says the token was
// not (found by the d2 fix PR's code review).
func TestN55_CancelAtReplaceQuestionWarnsLost(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada"})
	r := startLogin(t, loginOpts{stateDir: sd}, "--guest", srv.URL)
	c := srv.Accept()
	c.SendServer(`{"apron":10,"auth":["webauthn","token","guest"]}`)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"you":{"user_id":"g5"},"token":"st_G5"}`)
	waitFor(t, r.stderr, "Replace it with @g5? [y/N] ")
	r.cancel()
	code := r.wait(t)
	o := r.stderr.String()
	if code != 1 || !r.outcome.Cancelled || !strings.Contains(o, "the token of @g5 was not stored") || strings.Contains(o, "was kept") || strings.Contains(o, "being saved") {
		t.Errorf("exit %d, cancelled %v:\n%s", code, r.outcome.Cancelled, o)
	}
	if a, ok := storedAccount(t, sd, srv.URL); !ok || a.UserID != "ada" {
		t.Errorf("stored %+v %v, want ada's", a, ok)
	}
}
