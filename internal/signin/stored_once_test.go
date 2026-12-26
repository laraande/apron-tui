package signin

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// storedRun is a `login --token` with ada's stored token, st_ADA.
type storedRun struct {
	srv  *fakeserver.Server
	sd   string
	path string // the account file
	e    *onWrite
	keys *io.PipeWriter
	read chan struct{} // a key was read outside a prompt
	// press is a SIGINT, and end the end of the context.
	press, end func()
	locks      int // the waits for the token lock of a save of finishLogin
	out        chan Outcome
}

// startStored starts one. signedIn is called as "Signed in as" is printed,
// and saved when a rotated token has been stored, under its lock.
func startStored(t *testing.T, flags Flags, signedIn, saved func(*storedRun)) *storedRun {
	t.Helper()
	r := &storedRun{srv: fakeserver.Start(t), read: make(chan struct{}, 4), out: make(chan Outcome, 1)}
	ada := auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada", Passkey: true}
	r.sd, r.path = storeAccount(t, r.srv.URL, ada)
	r.e = &onWrite{sub: "Signed in as", f: func() {
		if signedIn != nil {
			signedIn(r)
		}
	}}
	pr, pw := io.Pipe()
	t.Cleanup(func() { pw.Close() })
	r.keys = pw
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	r.end = cancel
	env := Env{Getenv: func(string) string { return "" }, Term: typedTerm{pr}, DialBare: client.DialBare, Listen: auth.Listen, Wait: Wait,
		BeforeLock: func() { r.locks++ },
		KeyRead:    func() { r.read <- struct{}{} },
		AfterStoredSave: func() {
			if saved != nil {
				saved(r)
			}
		}}
	opts := Options{Out: out.New(r.e), Err: out.New(r.e), Addr: r.srv.URL, Config: client.Config{Address: r.srv.URL},
		Flags: flags, Store: auth.NewStore(r.sd), Stored: ada, Given: "st_ADA",
		AddServer: func(string) error { return nil },
		Divert:    func(press func()) func() { r.press = press; return func() {} }}
	go func() { r.out <- Run(ctx, env, opts) }()
	return r
}

// storeAs stores a as another apron-tui does. It may run on any goroutine.
func storeAs(t *testing.T, r *storedRun, a auth.Account) {
	t.Helper()
	h, err := auth.NewStore(r.sd).Lock(t.Context(), r.srv.URL)
	if err != nil {
		t.Error(err)
		return
	}
	defer h.Unlock()
	if err := h.Save(a); err != nil {
		t.Error(err)
	}
}

func (r *storedRun) wait(t *testing.T) Outcome {
	t.Helper()
	select {
	case o := <-r.out:
		return o
	case <-time.After(10 * time.Second):
		t.Fatalf("login did not end:\n%s", r.e.String())
		return Outcome{}
	}
}

const (
	anyServer   = `{"apron":10,"auth":["webauthn","token"]}`
	replyNoNew  = `{"you":{"user_id":"ada"}}`
	replySame   = `{"you":{"user_id":"ada"},"token":"st_ADA"}`
	replyRotate = `{"you":{"user_id":"ada"},"token":"st_ADA2"}`
)

// A sign-in with the stored token is stored once, under the lock its token
// was sent under (docs/DESIGN.md §7.6). After that lock another apron-tui
// may store a newer token, which is not written over, and a store that can
// not be written any more is no failure.
func TestStoredSignInIsSavedOnce(t *testing.T) {
	for _, reply := range []struct{ name, result, token string }{
		{"rotated", replyRotate, "st_ADA2"},
		{"no new token", replyNoNew, "st_ADA"},
		{"the one sent", replySame, "st_ADA"},
	} {
		for _, broken := range []bool{false, true} {
			t.Run(reply.name+map[bool]string{false: ", then a newer token", true: ", then a read-only folder"}[broken], func(t *testing.T) {
				want := reply.token
				if broken {
					if os.Geteuid() == 0 {
						t.Skip("root writes a read-only directory")
					}
				} else {
					want = "st_ADA3"
				}
				r := startStored(t, Flags{}, func(r *storedRun) {
					if broken {
						dir := filepath.Dir(r.path)
						t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) // for TempDir's removal
						if err := os.Chmod(dir, 0o500); err != nil {
							t.Error(err)
						}
						return
					}
					storeAs(t, r, auth.Account{Scheme: "token", Token: "st_ADA3", UserID: "ada", Passkey: true})
				}, nil)
				c := r.srv.Accept()
				c.SendServer(anyServer)
				c.Reply(c.Expect("auth").ID, reply.result)
				o := r.wait(t)
				got := r.e.String()
				if o.Code != 0 || o.User.UserID != "ada" || len(o.Notes) != 0 || !strings.Contains(got, "Stored the account for ") {
					t.Errorf("outcome %+v:\n%s", o, got)
				}
				if broken {
					if err := os.Chmod(filepath.Dir(r.path), 0o700); err != nil { // it reads no other
						t.Fatal(err)
					}
				}
				if a, _ := storedAccount(t, r.sd, r.srv.URL); a.Token != want || !a.Passkey {
					t.Errorf("stored %q, passkey %v; want %q", a.Token, a.Passkey, want)
				}
				if r.locks != 0 {
					t.Errorf("the token lock was taken again %d times", r.locks)
				}
			})
		}
	}
}

// Presses and the end while the rotated token is stored: the kept line for a
// press, once, and then nothing is left to cancel or to save.
func TestStoredSignInPressesAsSaved(t *testing.T) {
	for _, way := range []string{"key", "SIGINT", "end"} {
		t.Run(way, func(t *testing.T) {
			r := startStored(t, Flags{}, nil, func(r *storedRun) {
				switch way {
				case "key":
					if _, err := r.keys.Write([]byte("\x03\x03\x03")); err != nil {
						t.Error(err)
					}
					select {
					case <-r.read:
					case <-time.After(10 * time.Second):
						t.Error("nobody read the keys")
					}
				case "SIGINT":
					r.press()
					r.press()
					r.press()
				default:
					r.end()
				}
			})
			c := r.srv.Accept()
			c.SendServer(anyServer)
			c.Reply(c.Expect("auth").ID, replyRotate)
			o := r.wait(t)
			got := r.e.String()
			kept := 1
			if way == "end" {
				kept = 0
			}
			if o.Code != 0 || o.Cancelled || strings.Count(got, keptSignIn) != kept || strings.Contains(got, "is being saved") {
				t.Errorf("outcome %+v:\n%s", o, got)
			}
			if a, _ := storedAccount(t, r.sd, r.srv.URL); a.Token != "st_ADA2" {
				t.Errorf("stored %+v", a)
			}
		})
	}
}

// Where the store changed before or during the sign-in: a newer token of the
// same user is the one sent, and stays; otherwise the store is not current,
// and the account is saved as any other token sign-in's is.
func TestStoredSignInStoreChanged(t *testing.T) {
	for _, tt := range []struct {
		name        string
		before      func(t *testing.T, r *storedRun) // before the token lock
		during      func(t *testing.T, r *storedRun, c *fakeserver.Conn)
		result      string
		user, token string
		passkey     bool
		current     bool // nothing is saved
	}{
		{name: "a newer token by then", before: func(t *testing.T, r *storedRun) {
			storeAs(t, r, auth.Account{Scheme: "token", Token: "st_ADA9", UserID: "ada"})
		}, result: replyNoNew, user: "ada", token: "st_ADA9", current: true},
		{name: "another user's by then", before: func(t *testing.T, r *storedRun) {
			storeAs(t, r, auth.Account{Scheme: "token", Token: "st_BOB", UserID: "bob"})
		}, result: replyNoNew, user: "ada", token: "st_ADA"},
		{name: "none by then", before: func(t *testing.T, r *storedRun) {
			if err := os.Remove(r.path); err != nil {
				t.Fatal(err)
			}
		}, result: replyRotate, user: "ada", token: "st_ADA2"},
		{name: "removed during the sign-in", during: func(t *testing.T, r *storedRun, _ *fakeserver.Conn) {
			if err := os.RemoveAll(filepath.Dir(r.path)); err != nil {
				t.Fatal(err)
			}
		}, result: replyNoNew, user: "ada", token: "st_ADA"},
		{name: "token not offered any more", during: func(_ *testing.T, _ *storedRun, c *fakeserver.Conn) {
			c.SendServer(`{"apron":10,"auth":["webauthn"]}`)
		}, result: replyRotate, user: "ada", token: "st_ADA2", passkey: true},
		{name: "signed in as another user", result: `{"you":{"user_id":"bea"},"token":"st_BEA"}`, user: "bea", token: "st_BEA"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := startStored(t, Flags{Replace: true}, nil, nil)
			c := r.srv.Accept()
			if tt.before != nil {
				tt.before(t, r)
			}
			c.SendServer(anyServer)
			f := c.Expect("auth")
			if tt.during != nil {
				tt.during(t, r, c)
			}
			c.Reply(f.ID, tt.result)
			want := 1
			if tt.current {
				want = 0
			}
			if o := r.wait(t); o.Code != 0 || r.locks != want {
				t.Errorf("outcome %+v, %d saves; want %d:\n%s", o, r.locks, want, r.e.String())
			}
			if a, _ := storedAccount(t, r.sd, r.srv.URL); a.UserID != tt.user || a.Token != tt.token || a.Passkey != tt.passkey {
				t.Errorf("stored %+v", a)
			}
		})
	}
}
