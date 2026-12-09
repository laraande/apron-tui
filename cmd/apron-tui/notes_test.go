package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// noteTexts are an outcome's notes as strings.
func noteTexts(o signInOutcome) []string {
	var out []string
	for _, n := range o.notes {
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
			if r.outcome.guest != (tc.name == "guest") {
				t.Errorf("guest %v", r.outcome.guest)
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
	os.Chmod(cfg, 0o500)
	t.Cleanup(func() { os.Chmod(cfg, 0o700) })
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
	if code := r.wait(t); code != 2 || r.outcome.reason.String() == "" ||
		!strings.Contains(r.stderr.String(), "login: "+r.outcome.reason.String()) {
		t.Errorf("exit %d, reason %q:\n%s", code, r.outcome.reason, r.stderr.String())
	}
}
