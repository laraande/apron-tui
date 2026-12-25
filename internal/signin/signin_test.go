package signin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/persist"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// saveAccount asks again when the stored account changes to yet another
// user while the question is open.
func TestSaveAccountAsksAgain(t *testing.T) {
	addr := "wss://chat.example/"
	sd, _ := storeAccount(t, addr, auth.Account{Scheme: "token", Token: "B", UserID: "bob"})
	store := auth.NewStore(sd)
	var asked []string
	var mu sync.Mutex
	err := saveAccount(t.Context(), store, addr, auth.Account{Scheme: "token", Token: "A", UserID: "ada"}, func(stored string, _ error, _ string) bool {
		mu.Lock()
		asked = append(asked, stored)
		mu.Unlock()
		if stored == "bob" {
			// Another process stores carol meanwhile.
			h, _ := store.Lock(t.Context(), addr)
			if err := h.Save(auth.Account{Scheme: "token", Token: "C", UserID: "carol"}); err != nil {
				t.Error(err)
			}
			h.Unlock()
		}
		return true
	})
	if err != nil || strings.Join(asked, ",") != "bob,carol" {
		t.Errorf("err %v, asked %v", err, asked)
	}
	if a, _, _ := store.Load(addr); a.UserID != "ada" {
		t.Errorf("stored %q", a.UserID)
	}
}

func TestCountdown(t *testing.T) {
	for d, want := range map[time.Duration]string{
		10 * time.Minute:               "10:00",
		9*time.Minute + 58*time.Second: "9:58",
		5 * time.Second:                "0:05",
		-time.Second:                   "0:00",
	} {
		if got := countdown(d); got != want {
			t.Errorf("countdown(%v) = %q, want %q", d, got, want)
		}
	}
}

// After the code was sent, an error that leaves its fate unknown says to
// run login again (N54).
func TestFinishError(t *testing.T) {
	for _, tt := range []struct {
		err     error
		retried bool
		want    string
	}{
		{&proto.Error{Code: -32001, Message: "bad code"}, false, "the server refused the sign-in: bad code"},
		{&proto.Error{Code: -32001, Message: "bad code"}, true, "the server refused the sign-in: bad code (the connection was lost after the code was sent, and the server may have used the code then; run apron-tui login again)"},
		{client.ErrLost, true, "the connection was lost after the code was sent; run apron-tui login again"},
		{client.ErrNoReply, false, "no reply to sign-in from the server, and the server may have used the code; run apron-tui login again"},
		{client.ErrLost, false, "the connection was lost after the code was sent; run apron-tui login again"},
		{context.Canceled, false, "context canceled"},
	} {
		if got := finishError(tt.err, tt.retried).Error(); got != tt.want {
			t.Errorf("%v, %v: %q", tt.err, tt.retried, got)
		}
	}
	// N57: an addition names what to check before trying again.
	if got := finishErrorFor(client.ErrLost, true, "check X").Error(); got != "the connection was lost after the code was sent; check X" {
		t.Errorf("addition: %q", got)
	}
}

// The replace prompt is cut by terminal columns: wide characters count
// two.
func TestShortIdentWidth(t *testing.T) {
	for _, tt := range []struct {
		id   string
		want string
	}{
		{"ada", "ada"},
		{"abcdefghijklmn", "abcdefghijklmn"},
		{"abcdefghijklmno", "abcdefghijklm…"},
		{"漢字漢字漢字漢字漢字", "漢字漢字漢字…"},
	} {
		got := shortIdent(tt.id, 14)
		if got != tt.want || sanitize.StringWidth(got) > 14 {
			t.Errorf("%q: %q (%d columns)", tt.id, got, sanitize.StringWidth(got))
		}
	}
}

// Under the token lock, saveAccount treats an account file that does not
// read as it treats another user's account: kept without a yes (an error,
// the file unchanged), written over with one; a newer file never. The
// file is broken after the check before connecting, so saveAccount is
// the code that meets it. The builder may change the ask callback's
// signature (the question names the read error), keeping these cases.
func TestSaveAccountUnreadableUnderLock(t *testing.T) {
	addr := "wss://chat.example/"
	ada := auth.Account{Scheme: "token", Token: "A", UserID: "ada"}
	for _, how := range unreadableCases {
		for _, answer := range []string{"none", "no", "yes"} {
			t.Run(how+" "+answer, func(t *testing.T) {
				sd, path := storeAccount(t, addr, auth.Account{Scheme: "token", Token: "B", UserID: "bob"})
				store := auth.NewStore(sd)
				unreadableAccount(t, path, how)
				before, _ := os.ReadFile(path)
				asked := 0
				var ask func(string, error, string) bool
				if answer != "none" {
					ask = func(string, error, string) bool { asked++; return answer == "yes" }
				}
				err := saveAccount(t.Context(), store, addr, ada, ask)
				if answer == "yes" {
					if a, _, lerr := store.Load(addr); err != nil || asked != 1 || lerr != nil || a.UserID != "ada" {
						t.Errorf("err %v, asked %d, stored %+v %v", err, asked, a, lerr)
					}
					return
				}
				if err == nil {
					t.Error("saved without a yes")
				}
				if answer == "no" && asked != 1 {
					t.Errorf("asked %d times", asked)
				}
				if after, _ := os.ReadFile(path); string(after) != string(before) {
					t.Error("the account file changed")
				}
			})
		}
	}
	t.Run("newer", func(t *testing.T) {
		sd, path := storeAccount(t, addr, auth.Account{Scheme: "token", Token: "B", UserID: "bob"})
		if err := persist.WritePrivate(path, []byte(`{"version":2}`)); err != nil {
			t.Fatal(err)
		}
		asked := 0
		err := saveAccount(t.Context(), auth.NewStore(sd), addr, ada, func(string, error, string) bool { asked++; return true })
		if !errors.Is(err, auth.ErrNewerFile) || asked != 0 {
			t.Errorf("err %v, asked %d", err, asked)
		}
		if b, _ := os.ReadFile(path); string(b) != `{"version":2}` {
			t.Errorf("the newer file changed: %s", b)
		}
	})
}

// A unit test of input and askReplace for the case direct keeps a sign-in
// after a cancel key (the server signed in before the key was handled): the
// user presses the key again, as nothing seemed to happen, after the wait
// has ended. That key is not read as a cancel at the replace question, and
// the question is asked (found by the fix's re-check and second review).
func TestLoginGuardLeftoverCancelKeyIsNotReplaceCancel(t *testing.T) {
	for _, k := range []string{"\x03", "\x04", "\x1b"} {
		t.Run(fmt.Sprintf("%q", k), func(t *testing.T) {
			keys := make(chan []byte, 16)
			e := &syncBuf{}
			s := &pageSignIn{raw: true, keys: keys, e: out.New(e)}
			s.in = startInput(t.Context(), inputConfig{keys: keys, e: s.e})
			defer s.in.stop()
			gctx, err := s.in.enter(stepDirect)
			if err != nil {
				t.Fatal(err)
			}
			keys <- []byte("\x03")
			<-gctx.Done()
			if err := s.in.leave(true, false); err != nil { // the sign-in is kept
				t.Fatal(err)
			}
			waitFor(t, e, keptSignIn)
			keys <- []byte(k) // pressed again, after the wait ended
			if _, err := s.in.enter(stepSave); err != nil {
				t.Fatal(err)
			}
			qctx, err := s.in.enter(stepQuestion)
			if err != nil {
				t.Fatal(err)
			}
			got := make(chan bool, 1)
			go func() { got <- s.askReplace(qctx, "bob", nil, "ada") }()
			waitFor(t, e, "Replace it with @ada? [y/N] ")
			keys <- []byte("n")
			if yes := <-got; yes || s.in.isCancelled() {
				t.Errorf("yes %v, cancelled %v, want a plain no:\n%s", yes, s.in.isCancelled(), e.String())
			}
		})
	}
}

// isCancelKey is the one rule of every raw-mode prompt's cancel key, the
// pasted-redirect reader's among them (auth.EscEndsLone).
func TestIsCancelKey(t *testing.T) {
	for _, k := range []string{"\x03", "\x04", "\x1b", "\x1b\r", "\x1b\x1b", "\x1b\x7f", "y\x03"} {
		if !isCancelKey([]byte(k)) {
			t.Errorf("%q does not cancel", k)
		}
	}
	for _, k := range []string{"\x1b[A", "y\x1b[A", "\x1bOA", "\x1bb", "\x1b[200~abc\x1b[201~", "\x1b[200~a\x1b\rb\x1b[201~", "y", "\r"} {
		if isCancelKey([]byte(k)) {
			t.Errorf("%q cancels", k)
		}
	}
}

// N59: a passkey sign-in stores that the account has a passkey; a token or
// guest sign-in does not.
func TestN59_PasskeySignInRemembered(t *testing.T) {
	for _, c := range []struct {
		res  signInResult
		want bool
	}{
		{signInResult{m: methodPage, pg: page{"webauthn", "login"}, token: "t", you: proto.User{UserID: "ada"}, server: passkeyServerFrame()}, true},
		{signInResult{m: methodPage, pg: page{"webauthn", "register"}, token: "t", you: proto.User{UserID: "ada"}, server: passkeyServerFrame()}, true},
		{signInResult{m: methodPage, pg: page{scheme: "external"}, token: "t", you: proto.User{UserID: "ada"}, server: passkeyServerFrame()}, false},
		{signInResult{m: methodToken, given: "t", you: proto.User{UserID: "ada"}, server: passkeyServerFrame()}, false},
	} {
		if a, _ := accountFor(c.res); a.Passkey != c.want {
			t.Errorf("%+v: passkey %v, want %v", c.res.pg, a.Passkey, c.want)
		}
	}
}

// N59: a token for the account is never dropped silently. An account
// removed meanwhile is stored again with it; one that belongs to another
// user now is an error, and is left as it is.
func TestN59_NotePasskeyAccountChanged(t *testing.T) {
	const addr = "wss://chat.example/"
	sd := filepath.Join(t.TempDir(), "state")
	store := auth.NewStore(sd)
	if err := notePasskey(t.Context(), store, addr, "ada", "st_NEW", true); err != nil {
		t.Fatal(err)
	}
	if a, _ := storedAccount(t, sd, addr); a.Token != "st_NEW" || a.UserID != "ada" || !a.Passkey {
		t.Errorf("removed: stored %+v", a)
	}
	sd, _ = storeAccount(t, addr, auth.Account{Scheme: "token", Token: "st_BOB", UserID: "bob"})
	store = auth.NewStore(sd)
	var oe *auth.OtherUserError
	if err := notePasskey(t.Context(), store, addr, "ada", "st_NEW", true); !errors.As(err, &oe) {
		t.Errorf("other user: %v", err)
	}
	if err := notePasskey(t.Context(), store, addr, "ada", "", true); err != nil {
		t.Errorf("other user, no token: %v", err)
	}
	if a, _ := storedAccount(t, sd, addr); a.Token != "st_BOB" || a.Passkey {
		t.Errorf("other user: stored %+v", a)
	}
}
