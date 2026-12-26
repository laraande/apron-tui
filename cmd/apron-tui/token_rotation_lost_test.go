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

// login --token with the stored token, which the server rotates: a new
// token that cannot be saved is lost at exit (§3.2.1: the server may reject
// the one it replaced), so login says so after the save's error, as login
// --register does (TestLoginRegisterSaysRotatedTokenLost). A newer
// apron-tui's file is not written over (docs/DESIGN.md §7.7).
func TestLoginTokenSaysRotatedTokenLost(t *testing.T) {
	for _, tt := range []struct {
		name, err string
		breakSave func(t *testing.T, path string)
	}{
		{"write error", "permission denied", func(t *testing.T, path string) {
			if os.Geteuid() == 0 {
				t.Skip("root writes a read-only directory")
			}
			dir := filepath.Dir(path)
			restoreMode(t, dir, 0o700)
			mustChmod(t, dir, 0o500)
		}},
		{"newer file", "newer apron-tui (version 2); update apron-tui", writeNewer},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada"})
			r := startLogin(t, loginOpts{stateDir: sd}, "--token", "st_ADA", srv.URL)
			c := srv.Accept()
			c.SendServer(passkeyServer)
			f, _ := expectAuth(t, c)
			// The auth was sent under the token lock, after the store was
			// read: only the save meets this.
			tt.breakSave(t, path)
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			c.Reply(f.ID, `{"you":{"user_id":"ada"},"token":"st_ADA2"}`)
			code := r.wait(t)
			got := printedLines(r)
			_, after, ok := strings.Cut(got, tt.err)
			if code != 1 || !ok {
				t.Errorf("exit %d, want 1 and the save's error:\n%s", code, got)
			}
			if !strings.HasSuffix(after, "\n"+lostTokenLine(srv.URL)) {
				t.Errorf("the last line does not say that the new token was lost:\n%s", got)
			}
			if b, _ := os.ReadFile(path); string(b) != string(before) {
				t.Error("the account file changed")
			}
			if all := r.stdout.String() + got; strings.Contains(all, "st_ADA") {
				t.Errorf("a token was printed:\n%s", all)
			}
		})
	}
}

// loginStoredToken starts login --token with ada's stored token and returns
// at its auth, which was sent under the token lock: what the caller changes
// now is met by the save.
func loginStoredToken(t *testing.T, opts loginOpts) (r *loginRun, c *fakeserver.Conn, path, url string) {
	t.Helper()
	srv := fakeserver.Start(t)
	opts.stateDir, path = storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada"})
	r = startLogin(t, opts, "--token", "st_ADA", srv.URL)
	c = srv.Accept()
	return r, c, path, srv.URL
}

// A failed save says that a token was lost only for a new one (N49), on a
// server that offers token sign-in (N47).
func TestLoginTokenNoLostLineWithoutNewToken(t *testing.T) {
	for _, tt := range []struct{ name, later, result string }{
		{"no token", "", `{"you":{"user_id":"ada"}}`},
		{"the one sent", "", `{"you":{"user_id":"ada"},"token":"st_ADA"}`},
		// A later server frame, before the reply, offers token no more.
		{"token not offered", `{"apron":10,"auth":["webauthn"]}`, `{"you":{"user_id":"ada"},"token":"st_ADA2"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r, c, path, _ := loginStoredToken(t, loginOpts{})
			c.SendServer(passkeyServer)
			f, _ := expectAuth(t, c)
			writeNewer(t, path)
			if tt.later != "" {
				c.SendServer(tt.later)
			}
			c.Reply(f.ID, tt.result)
			r.wait(t)
			if e := r.stderr.String(); strings.Contains(e, "could not be saved") || strings.Contains(e, "st_ADA") {
				t.Errorf("output:\n%s", e)
			}
		})
	}
}

// A press or the end as the save fails: "sign-in cancelled", then the line.
func TestLoginTokenCancelledSaysRotatedTokenLost(t *testing.T) {
	for _, key := range []bool{true, false} {
		t.Run(map[bool]string{true: "key", false: "end"}[key], func(t *testing.T) {
			var r *loginRun
			opts := loginOpts{afterStoredSave: func() {
				if !key {
					r.cancel()
					return
				}
				r.term.typeKeys(t, "\x03")
				select {
				case <-r.read:
				case <-time.After(10 * time.Second):
					t.Error("nobody read the key")
				}
			}}
			var c *fakeserver.Conn
			var path, url string
			r, c, path, url = loginStoredToken(t, opts)
			c.SendServer(passkeyServer)
			f, _ := expectAuth(t, c)
			writeNewer(t, path)
			c.Reply(f.ID, `{"you":{"user_id":"ada"},"token":"st_ADA2"}`)
			code := r.wait(t)
			got := printedLines(r)
			if code != 1 || !r.outcome.Cancelled || !strings.HasSuffix(got, "sign-in cancelled\n"+lostTokenLine(url)) {
				t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, got)
			}
		})
	}
}

// A logout removed the account folder after the token was sent: the lost
// lock's error stands alone, and nothing is written (docs/DESIGN.md §7.6).
func TestLoginTokenLostLockWritesNothing(t *testing.T) {
	r, c, path, _ := loginStoredToken(t, loginOpts{})
	c.SendServer(passkeyServer)
	f, _ := expectAuth(t, c)
	if err := os.RemoveAll(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
	c.Reply(f.ID, `{"you":{"user_id":"ada"},"token":"st_ADA2"}`)
	code := r.wait(t)
	got := printedLines(r)
	if code != 1 || !strings.Contains(got, auth.ErrLockLost.Error()) || strings.Contains(got, "could not be saved") {
		t.Errorf("exit %d:\n%s", code, got)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("the account file was written: %v", err)
	}
}
