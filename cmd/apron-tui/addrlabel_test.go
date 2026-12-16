package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/persist"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
	"github.com/laraande/apron-tui/internal/ui"
)

// The secret of these tests' addresses: no line the CLI prints may hold it
// (BACKLOG "An address's secret query shows in the CLI's lines").
const addrSecret = "s3cret"

// queryNote is the line, once per run, after a command to copy whose
// address lost its query.
const queryNote = "(the address's query is hidden: type it in place of ?…)"

func noSecret(t *testing.T, what, s string) {
	t.Helper()
	if strings.Contains(s, addrSecret) {
		t.Errorf("%s shows the address's query:\n%s", what, s)
	}
}

// tail's lines name the server without its query: the header with the
// title, and the line when no account is stored.
func TestTailHidesAddressQuery(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startTail(t, "", "--guest", srv.URL+"?key="+addrSecret)
	c := srv.Accept()
	c.SendServer(tailServer)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"guest_7","name":"Guest 7"}}`)
	rl := c.Expect("room_list")
	c.Reply(rl.ID, `{"joined":[{"room_id":"general","title":"General","log_id":"1"}]}`)
	waitFor(t, r.stderr, "tail: live")
	r.cancel()
	r.wait(t)
	got := r.stderr.String()
	noSecret(t, "tail", got)
	if !strings.Contains(got, "tail: Fake Chat ("+srv.URL+")") {
		t.Errorf("stderr lacks the header without the query:\n%s", got)
	}

	r = startTail(t, "", "wss://chat.example/ws?key="+addrSecret)
	if code := r.wait(t); code != 2 || !strings.Contains(r.stderr.String(), "no account is stored for wss://chat.example/ws.") {
		t.Errorf("exit %d: %s", code, r.stderr.String())
	}
	noSecret(t, "tail without an account", r.stderr.String())
}

// login's lines name the server without its query; a command to copy
// shows ?… in its place, with the note once.
func TestLoginHidesAddressQuery(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, "--guest", srv.URL+"?key="+addrSecret)
	c := srv.Accept()
	c.SendServer(guestServer)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"you":{"user_id":"g1"}}`)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	got := r.stdout.String() + r.stderr.String()
	noSecret(t, "login", got)
	for _, want := range []string{"Stored as a guest for " + srv.URL + ".", "Next: apron-tui tail " + srv.URL + "?…", queryNote} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
	if n := strings.Count(got, queryNote); n != 1 {
		t.Errorf("the note shows %d times, want once:\n%s", n, got)
	}
	// The account is still stored under the whole address.
	if _, ok := storedAccount(t, r.stateDir, srv.URL+"?key="+addrSecret); !ok {
		t.Error("no account stored under the address with its query")
	}
}

// Without a query, a command to copy shows the address whole and no note.
func TestLoginWithoutQueryHasNoNote(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, "--guest", srv.URL)
	c := srv.Accept()
	c.SendServer(guestServer)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"you":{"user_id":"g1"}}`)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	got := r.stdout.String() + r.stderr.String()
	if !strings.Contains(got, "Next: apron-tui tail "+srv.URL+"\n") || strings.Contains(got, "?…") || strings.Contains(got, queryNote) {
		t.Errorf("output:\n%s", got)
	}
}

// logout's lines name the server without its query, stored or not.
func TestLogoutHidesAddressQuery(t *testing.T) {
	const addr = "wss://chat.example/ws?key=" + addrSecret
	cfg := filepath.Join(t.TempDir(), "cfg")
	sd := t.TempDir()
	if err := os.Chmod(sd, 0o700); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := logoutRun(t, cfg, sd, false, "", addr)
	if code != 1 || !strings.Contains(stderr, "nothing is stored for wss://chat.example/ws") {
		t.Errorf("nothing stored: exit %d: %s", code, stderr)
	}
	noSecret(t, "logout, nothing stored", stdout+stderr)

	sd, _ = storeAccount(t, addr, auth.Account{Scheme: "token", Token: "t", UserID: "ada"})
	code, stdout, stderr = logoutRun(t, cfg, sd, false, "", addr)
	if code != 0 || !strings.Contains(stdout, "Removed the local token and state for wss://chat.example/ws.") {
		t.Errorf("stored: exit %d:\n%s%s", code, stdout, stderr)
	}
	noSecret(t, "logout", stdout+stderr)
}

// The ws:// question and its lines name the server without its query, in
// each of the three ways it ends.
func TestInsecureHidesAddressQuery(t *testing.T) {
	const addr = "ws://chat.example/ws?key=" + addrSecret
	for _, tt := range []struct {
		name  string
		term  *answerTerm
		flag  bool
		shown bool
	}{
		{"--insecure", &answerTerm{tty: true}, true, true},
		{"no terminal", &answerTerm{}, false, true},
		{"asked", &answerTerm{answer: "n\n", tty: true}, false, true},
	} {
		e := &syncBuf{}
		confirmInsecure(t.Context(), "tail", addr, tt.flag, tt.term, tt.shown, out.New(e))
		got := e.String()
		noSecret(t, tt.name, got)
		if !strings.Contains(got, "ws://chat.example/ws") {
			t.Errorf("%s: no address in %q", tt.name, got)
		}
	}
}

// check names an invalid servers.toml entry without its user name and
// password, as the UI does.
func TestCheckHidesEntryUserinfo(t *testing.T) {
	cfg := t.TempDir()
	if err := config.WriteServers(cfg, []config.Server{{Address: "wss://ada:" + addrSecret + "@bad.example/"}}); err != nil {
		t.Fatal(err)
	}
	env := checkEnv{dialBare: func(context.Context, client.Config) (*client.Bare, error) {
		return nil, &client.DialError{Reason: "down"}
	}}
	r := startCheckWith(t, env, cfg)
	r.wait(t)
	got := r.stdout.String() + r.stderr.String()
	noSecret(t, "check", got)
	if strings.Contains(got, "ada") || !strings.Contains(got, "bad.example") {
		t.Errorf("output:\n%s", got)
	}
}

// The UI's warning on exit that the state was not saved names the server
// without its query.
func TestUILostStateHidesAddressQuery(t *testing.T) {
	const addr = "wss://a.example/?key=" + addrSecret
	sd, _ := storeAccount(t, addr, auth.Account{Scheme: "token", Token: "T", UserID: "ada"})
	var r uiRun
	env := uiTestEnv(t, "[[server]]\naddress = \"a.example/?key="+addrSecret+"\"\n", "", sd, map[string]string{"LANG": "en_US.UTF-8"}, &r, nil)
	env.run = func(_ context.Context, _ *os.File, _ io.Writer, s []ui.Server, _ ui.Options) error {
		st := s[0].State.(*uiState)
		st.write = func(string, []byte) error { return errors.New("disk full") }
		st.SetRead("ada", "g", 120)
		return nil
	}
	code, stderr := uiTest(t, env)
	if code != 0 || !strings.Contains(stderr, "apron-tui: wss://a.example/: the latest room and read positions were not saved") {
		t.Errorf("code %d, stderr %q", code, stderr)
	}
	noSecret(t, "the exit warning", stderr)
}

// A command to copy shows ?… and the note, once per printer however many
// such lines print; an address without a query shows whole, no note.
func TestCmdAddrNoteOnce(t *testing.T) {
	var b syncBuf
	e := out.New(&b)
	const q = "wss://chat.example/ws?key=" + addrSecret
	for i := 0; i < 2; i++ {
		e.Printf("apron-tui logout %s", cmdAddr(q))
		noteQuery(e, q)
	}
	noteQuery(e, "wss://chat.example/ws")
	got := b.String()
	if strings.Count(got, hiddenQueryNote) != 1 || !strings.Contains(got, "logout wss://chat.example/ws?…\n") {
		t.Errorf("output:\n%s", got)
	}
	noSecret(t, "copy lines", got)
	if s := cmdAddr("wss://chat.example/ws").String(); s != "wss://chat.example/ws" {
		t.Errorf("no query: %q", s)
	}
}

// The notes the UI shows after its sign-in carry the query's note only
// after a command that is itself a note: a guest's "Next:" is printed in
// the pane alone, so its note stays there too (found by the code review).
// A token's --register hint and Next: print the note once, and the account
// line names the server without its query.
func TestSignInNotesHideAddressQuery(t *testing.T) {
	for _, tc := range []struct {
		name, server, result string
		want                 []string
	}{
		{"guest", guestServer, `{"you":{"user_id":"g1"}}`,
			[]string{"Stored as a guest for %s. A guest has no way back into this account: each later run signs in as a new guest."}},
		{"only way back", `{"apron":10,"auth":["webauthn","token","guest"]}`, `{"you":{"user_id":"g2"},"token":"st_G2"}`,
			[]string{"This token is the only way back into this account. Add a passkey with: apron-tui login --register %s?…", queryNote}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			r := startLogin(t, loginOpts{}, "--guest", srv.URL+"?key="+addrSecret)
			c := srv.Accept()
			c.SendServer(tc.server)
			f, _ := expectAuth(t, c)
			c.Reply(f.ID, tc.result)
			if code := r.wait(t); code != 0 {
				t.Fatalf("exit %d:\n%s", code, r.stderr.String())
			}
			got := noteTexts(r.outcome)
			if len(got) != len(tc.want) {
				t.Fatalf("notes %q", got)
			}
			for i, w := range tc.want {
				if w = strings.ReplaceAll(w, "%s", srv.URL); got[i] != w {
					t.Errorf("note %d: %q, want %q", i, got[i], w)
				}
			}
			e := r.stdout.String() + r.stderr.String()
			noSecret(t, "login", e)
			if n := strings.Count(e, queryNote); n != 1 || !strings.Contains(e, "Next: apron-tui tail "+srv.URL+"?…\n") {
				t.Errorf("the note shows %d times, want once:\n%s", n, e)
			}
			if tc.name != "guest" && !strings.Contains(e, "Stored the account for "+srv.URL+".\n") {
				t.Errorf("no account line:\n%s", e)
			}
		})
	}
}

// tail's three commands to copy show ?… in the query's place, with the
// note once however many of them print.
func TestTailHintsHideAddressQuery(t *testing.T) {
	const addr = "wss://x/?key=" + addrSecret
	at := func() time.Time { return time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC) }
	for _, tc := range []struct {
		name string
		page bool
		evs  []client.StateChanged
		want []string
	}{
		{"removed", false, []client.StateChanged{{State: client.SignedOut, Reason: client.AccountRemovedReason, Err: client.ErrAccountRemoved}},
			[]string{"tail: to remove the stored account and this server's local state: apron-tui logout wss://x/?…\n" + queryNote + "\n"}},
		{"login", true, []client.StateChanged{{State: client.SignedOut, Reason: "Token expired"}},
			[]string{"tail: to sign in again: apron-tui login wss://x/?…\n" + queryNote + "\n"}},
		{"token", false, []client.StateChanged{{State: client.SignedOut, Reason: "Token expired"}},
			[]string{"tail: to store a new token: apron-tui tail --token-stdin --save wss://x/?…\n" + queryNote + "\n"}},
		{"two", true, []client.StateChanged{
			{State: client.SignedOut, Reason: client.AccountRemovedReason, Err: client.ErrAccountRemoved},
			{State: client.SignedOut, Reason: "Token expired"},
		}, []string{"apron-tui logout wss://x/?…\n" + queryNote + "\n", "apron-tui login wss://x/?…\n"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var eb syncBuf
			tl := &tailer{e: out.New(&eb), addr: addr, titles: map[string]string{}, now: at, loc: time.UTC, storedToken: true, page: tc.page}
			for _, ev := range tc.evs {
				tl.event(ev)
			}
			got := eb.String()
			noSecret(t, tc.name, got)
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("output lacks %q:\n%s", w, got)
				}
			}
			if n := strings.Count(got, queryNote); n != 1 {
				t.Errorf("the note shows %d times, want once:\n%s", n, got)
			}
		})
	}
}

// tail's error from its session and its --save line name the server
// without its query.
func TestTailLinesHideAddressQuery(t *testing.T) {
	code, stderr, _ := tailInsecureErr(t, nil, false, "--guest", "wss://chat.example/ws?key="+addrSecret)
	if code != 2 || !strings.Contains(stderr, "tail: wss://chat.example/ws: "+errStopHere.Error()) {
		t.Errorf("exit %d: %s", code, stderr)
	}
	noSecret(t, "tail's session error", stderr)

	srv := fakeserver.Start(t)
	addr := srv.URL + "?key=" + addrSecret
	r := startTailWith(t, tailOpts{cfgDir: filepath.Join(t.TempDir(), "cfg"), stdin: "invite\n"}, "--token-stdin", "--save", addr)
	signInToken(t, srv.Accept(), "invite", "ada", "own")
	waitFor(t, r.stderr, "tail: live")
	r.cancel()
	r.wait(t)
	if !strings.Contains(r.stderr.String(), "tail: stored the account for "+srv.URL+"\n") {
		t.Errorf("stderr: %s", r.stderr.String())
	}
	noSecret(t, "tail --save", r.stderr.String())
	if a, ok, err := auth.NewStore(r.stateDir).Load(addr); !ok || err != nil || a.UserID != "ada" {
		t.Errorf("not stored under the whole address: %+v %v %v", a, ok, err)
	}
}

// login's logout hints, refused before connecting, under the lock, or
// after a no, show ?… and the note once, which the outcome carries only
// with its command; its dial error names the server without its query.
func TestLoginHintsHideAddressQuery(t *testing.T) {
	for _, tc := range []struct {
		args []string
		hint string
	}{
		{nil, "login: --replace writes over it, or apron-tui logout %s?… removes it.\n"},
		{[]string{"--register"}, "login: apron-tui logout %s?… removes it.\n"},
	} {
		t.Run("refused"+strings.Join(tc.args, ""), func(t *testing.T) {
			srv := fakeserver.Start(t)
			addr := srv.URL + "?key=" + addrSecret
			sd, path := storeAccount(t, addr, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
			unreadableAccount(t, path, "invalid")
			r := startLogin(t, loginOpts{stateDir: sd, noTTY: true}, append(tc.args, addr)...)
			code := waitLoginRefused(t, srv, r)
			e := r.stderr.String()
			if want := fmt.Sprintf(tc.hint, srv.URL) + queryNote + "\n"; code != 1 || !strings.Contains(e, want) {
				t.Errorf("exit %d, want %q:\n%s", code, want, e)
			}
			noSecret(t, "login", e)
		})
	}

	t.Run("under the lock", func(t *testing.T) {
		srv := fakeserver.Start(t)
		addr := srv.URL + "?key=" + addrSecret
		sd, path := storeAccount(t, addr, auth.Account{Scheme: "token", Token: "OLD", UserID: "ada"})
		r := startLogin(t, loginOpts{stateDir: sd, noTTY: true}, "--token", "inv_X", addr)
		r.mustConnect(t, srv)
		unreadableAccount(t, path, "mode")
		c := srv.Accept()
		c.SendServer(passkeyServer)
		f, _ := expectAuth(t, c)
		c.Reply(f.ID, adaResult)
		code := r.wait(t)
		e := r.stderr.String()
		want := "login: --replace writes over it, or apron-tui logout " + srv.URL + "?… removes it.\n" + queryNote + "\n"
		if code != 1 || !strings.Contains(e, want) || strings.Count(e, queryNote) != 1 {
			t.Errorf("exit %d, want %q:\n%s", code, want, e)
		}
		noSecret(t, "login", e)
		// The hint is printed in the pane alone, so the outcome leaves
		// the note out: the UI would show it without its command.
		for _, n := range noteTexts(r.outcome) {
			if n == queryNote {
				t.Errorf("the outcome's notes hold the note: %q", noteTexts(r.outcome))
			}
		}
	})

	t.Run("after a no", func(t *testing.T) {
		srv := fakeserver.Start(t)
		addr := srv.URL + "?key=" + addrSecret
		sd, path := storeAccount(t, addr, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
		unreadableAccount(t, path, "invalid")
		r := startLogin(t, loginOpts{stateDir: sd}, addr)
		r.mustConnect(t, srv)
		c := begin(t, r, srv, passkeyServer)
		q := r.link(t, 1)
		r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
		finish(t, c, q, "C", adaResult)
		waitFor(t, r.stderr, "Replace it with @ada? [y/N] ")
		r.term.typeKeys(t, "n")
		code := r.wait(t)
		e := r.stderr.String()
		reason := "not stored: the account file was kept. apron-tui logout " + srv.URL + "?… removes it."
		if want := "login: " + reason + "\n" + queryNote + "\n"; code != 1 || !strings.Contains(e, want) || strings.Count(e, queryNote) != 1 {
			t.Errorf("exit %d, want %q:\n%s", code, want, e)
		}
		noSecret(t, "login", e)
		// The command is the outcome's reason, so the note goes with it.
		if got := noteTexts(r.outcome); r.outcome.reason.String() != reason || !slices.Equal(got, []string{queryNote}) {
			t.Errorf("reason %q, notes %q", r.outcome.reason.String(), got)
		}
	})

	t.Run("dial", func(t *testing.T) {
		r := startLogin(t, loginOpts{noTTY: true}, "--guest", "ws://127.0.0.1:1/?key="+addrSecret)
		code := r.wait(t)
		e := r.stderr.String()
		if code == 0 || !strings.Contains(e, "ws://127.0.0.1:1/: ") {
			t.Errorf("exit %d:\n%s", code, e)
		}
		noSecret(t, "login's dial error", e)
	})
}

// logout's busy lines and its server-list line name the server without
// its query.
func TestLogoutLinesHideAddressQuery(t *testing.T) {
	const addr = "wss://chat.example/?key=" + addrSecret
	sd, path := storeAccount(t, addr, auth.Account{Scheme: "token", Token: "t"})
	cfg := filepath.Join(t.TempDir(), "cfg")
	l, ok, err := persist.TryLock(filepath.Join(filepath.Dir(path), auth.LockFile))
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	code, _, stderr := logoutRun(t, cfg, sd, false, "", addr)
	if code != 1 || !strings.Contains(stderr, "signing in to wss://chat.example/; run again with --yes") {
		t.Errorf("non-interactive: exit %d: %s", code, stderr)
	}
	noSecret(t, "logout, busy", stderr)
	code, _, stderr = logoutRun(t, cfg, sd, true, "n\n", addr)
	if code != 1 || !strings.Contains(stderr, "signing in to wss://chat.example/.\n") || !strings.Contains(stderr, "Log out anyway? [y/N]") {
		t.Errorf("asked: exit %d: %s", code, stderr)
	}
	noSecret(t, "logout, asked", stderr)
	l.Unlock()

	sd = filepath.Join(t.TempDir(), "state")
	if err := config.WriteServers(cfg, []config.Server{{Address: addr}}); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := logoutRun(t, cfg, sd, false, "", addr)
	if code != 0 || !strings.Contains(stdout, "Removed wss://chat.example/ from the server list") {
		t.Errorf("listed: exit %d: %s%s", code, stdout, stderr)
	}
	noSecret(t, "logout, listed", stdout+stderr)
}

// The UI's sign-in header names the server without its query; the
// account is stored under the whole address.
func TestUISignInHidesAddressQuery(t *testing.T) {
	srv := fakeserver.Start(t)
	addr := srv.URL + "?key=" + addrSecret
	a, _, sd := uiSignInAccounts(t, false)
	c := a.accounts().SignIn(addr, false)
	var term syncBuf
	c.SetStdout(&term)
	c.SetStderr(io.Discard)
	done := make(chan error, 1)
	go func() { done <- c.Run() }()
	conn := srv.Accept()
	conn.SendServer(`{"apron":10,"auth":["guest","token"]}`)
	f, _ := expectAuth(t, conn)
	conn.Reply(f.ID, `{"you":{"user_id":"g1","name":"Guest"}}`)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	got := term.String()
	noSecret(t, "the UI's sign-in", got)
	if !strings.HasPrefix(got, "Signing in to "+srv.URL+" · Ctrl+C cancels\n") || !strings.Contains(got, "Sign in to "+srv.URL+"\n") {
		t.Errorf("terminal:\n%s", got)
	}
	o := c.Outcome()
	noSecret(t, "the UI's notes", strings.Join(o.Notes, "\n"))
	if _, ok := storedAccount(t, sd, addr); !ok {
		t.Error("nothing stored under the whole address")
	}
}
