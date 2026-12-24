package main

import (
	"bufio"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/addr"
	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The test binary stands in for apron-tui when FAKE_APRON_TUI is set: it
// records how it was run, and acts as FAKE_MODE says.
func TestMain(m *testing.M) {
	if os.Getenv("FAKE_APRON_TUI") == "1" {
		os.Exit(fakeApronTUI(os.Args[1:]))
	}
	os.Exit(m.Run())
}

func fakeApronTUI(args []string) int {
	rec, _ := os.OpenFile(os.Getenv("FAKE_RECORD"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	defer rec.Close()
	fmt.Fprintf(rec, "run %s\n", strings.Join(args, " "))
	for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "APRON_TOKEN", "SSH_CONNECTION"} {
		fmt.Fprintf(rec, "env %s=%s\n", k, os.Getenv(k))
	}
	in := bufio.NewScanner(os.Stdin)
	switch args[0] {
	case "tail":
		if os.Getenv("FAKE_MODE") == "tailfail" {
			fmt.Fprintln(os.Stderr, "tail: the server refused the sign-in")
			return 1
		}
		for in.Scan() {
		}
		return 0
	case "login":
		switch os.Getenv("FAKE_MODE") {
		case "decline":
			fmt.Fprintln(os.Stderr, "Sign in to Example")
			fmt.Fprintln(os.Stderr, "login: the sign-in was declined")
			return 1
		case "signedinfirst":
			// The first login ends at once; a later one waits.
			b, _ := os.ReadFile(os.Getenv("FAKE_RECORD"))
			if strings.Count(string(b), "run login") <= 1 {
				fmt.Fprintln(os.Stderr, "Signed in to Example as @ada.")
				return 0
			}
		case "signedin":
			// The sign-in ends without a redirect from the driver, as
			// after the user signed in elsewhere.
			fmt.Fprintln(os.Stderr, "Signed in to Example as @ada.")
			return 0
		}
		fmt.Fprintln(os.Stderr, "1. Open this link in a browser on any device:")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, os.Getenv("FAKE_LINK"))
		fmt.Fprintln(os.Stderr, "2. After you sign in, the browser goes to http://127.0.0.1:1/callback")
		for in.Scan() {
			fmt.Fprintf(rec, "pasted %s\n", in.Text())
		}
		if os.Getenv("FAKE_MODE") == "failonend" {
			fmt.Fprintln(os.Stderr, "login: the sign-in was declined")
			return 1
		}
		return 0
	}
	return 2
}

// harness runs an adapter on pipes.
type harness struct {
	t      *testing.T
	a      *adapter
	in     *io.PipeWriter
	events chan map[string]any
	record string
	ended  chan int
}

func newHarness(t *testing.T, paste bool, env ...string) *harness {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(t.TempDir(), "record")
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	a, err := newAdapter(config{
		bin: exe, root: t.TempDir(), paste: paste, rpID: "localhost",
		out: outW, log: io.Discard,
		// GOCOVERDIR: under -cover, the fake would warn on stderr without it.
		env: append([]string{"FAKE_APRON_TUI=1", "FAKE_RECORD=" + record, "GOCOVERDIR=" + t.TempDir()}, env...),
	})
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, a: a, in: inW, events: make(chan map[string]any, 64), record: record, ended: make(chan int, 1)}
	go func() {
		sc := bufio.NewScanner(outR)
		for sc.Scan() {
			var e map[string]any
			if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
				t.Errorf("not a JSON line: %q", sc.Text())
				continue
			}
			h.events <- e
		}
	}()
	go func() {
		h.ended <- a.serve(context.Background(), inR)
		outW.Close()
	}()
	t.Cleanup(func() {
		inW.Close()
		select {
		case <-h.ended:
		case <-time.After(10 * time.Second):
			t.Error("the adapter did not end at the end of its input")
		}
	})
	if e := h.next(); e["event"] != "ready" {
		t.Fatalf("first event %v, want ready", e)
	}
	return h
}

func (h *harness) send(line string) {
	h.t.Helper()
	if _, err := io.WriteString(h.in, line+"\n"); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) next() map[string]any {
	h.t.Helper()
	select {
	case e := <-h.events:
		return e
	case <-time.After(10 * time.Second):
		h.t.Fatal("no event from the adapter")
		return nil
	}
}

// do sends a command and returns its reply, after any other events.
func (h *harness) do(line string) (reply map[string]any, others []map[string]any) {
	h.t.Helper()
	h.send(line)
	var c map[string]any
	if err := json.Unmarshal([]byte(line), &c); err != nil {
		h.t.Fatal(err)
	}
	for {
		e := h.next()
		if e["id"] == c["id"] && (e["event"] == "done" || e["event"] == "error") {
			return e, others
		}
		others = append(others, e)
	}
}

func (h *harness) mustDo(line string) {
	h.t.Helper()
	if r, _ := h.do(line); r["event"] != "done" {
		h.t.Fatalf("%s: %v", line, r)
	}
}

// waitRecord waits until the record has a line with prefix, and returns it.
func (h *harness) waitRecord(prefix string) string {
	h.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		b, _ := os.ReadFile(h.record)
		for _, l := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(l, prefix) {
				return l
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	h.t.Fatalf("no %q in the record", prefix)
	return ""
}

// serverAt accepts the next connection of srv and sends its server frame.
func serverAt(srv *fakeserver.Server, params string) {
	go func() {
		c := srv.Accept()
		c.SendServer(params)
	}()
}

// N58: rp_id is declared, though apron-tui runs no ceremony for any RP ID.
func TestN58_ReadyDeclaresRPID(t *testing.T) {
	var out strings.Builder
	a, err := newAdapter(config{root: t.TempDir(), rpID: "localhost", out: &out, log: io.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if code := a.serve(context.Background(), strings.NewReader("")); code != 0 {
		t.Errorf("serve = %d at the end of its input", code)
	}
	var e map[string]any
	if err := json.Unmarshal([]byte(strings.SplitN(out.String(), "\n", 2)[0]), &e); err != nil {
		t.Fatal(err)
	}
	if e["event"] != "ready" || e["rp_id"] != "localhost" || e["token_endpoint"] != false || e["name"] != "apron-tui" {
		t.Errorf("ready = %v", e)
	}
	if got := fmt.Sprint(e["schemes"]); got != "[guest external webauthn]" {
		t.Errorf("schemes = %s", got)
	}
}

func TestSignInWithoutAccount_HoldsBareThenRunsLogin(t *testing.T) {
	srv := fakeserver.Start(t)
	link := "http://127.0.0.1:9/authorize?state=abc"
	h := newHarness(t, true, "FAKE_LINK="+link)
	serverAt(srv, `{"apron":10,"auth":["guest","token"]}`)
	h.mustDo(fmt.Sprintf(`{"cmd":"connect","id":"d1","url":%q}`, srv.URL))
	if h.a.held == nil {
		t.Fatal("no bare connection held for a server without an account")
	}

	for _, tc := range []struct{ scheme, args string }{
		{"guest", "run login --no-browser --replace --guest " + srv.URL},
		{"external", "run login --no-browser --replace " + srv.URL},
		{"webauthn", "run login --no-browser --replace " + srv.URL},
	} {
		os.Remove(h.record)
		_, others := h.do(fmt.Sprintf(`{"cmd":"sign_in","id":"s-%s","scheme":%q}`, tc.scheme, tc.scheme))
		if got := h.waitRecord("run "); got != tc.args {
			t.Errorf("%s: %q, want %q", tc.scheme, got, tc.args)
		}
		var opened map[string]any
		for _, e := range others {
			if e["event"] == "open_url" {
				opened = e
			}
		}
		if opened == nil {
			opened = h.next()
		}
		if opened["event"] != "open_url" || opened["url"] != link {
			t.Errorf("%s: event %v, want open_url of %s", tc.scheme, opened, link)
		}
	}
	// The child runs in the adapter's own directories, without the
	// caller's token or SSH session.
	for _, want := range []string{
		"env XDG_STATE_HOME=" + h.a.stateHome(), "env XDG_CONFIG_HOME=" + h.a.configHome(),
		"env HOME=" + h.a.home(), "env APRON_TOKEN=", "env SSH_CONNECTION=",
	} {
		if got := h.waitRecord(strings.SplitN(want, "=", 2)[0] + "="); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

func TestSignIn_UnknownSchemeAndNoConnect(t *testing.T) {
	h := newHarness(t, false)
	if r, _ := h.do(`{"cmd":"sign_in","id":"d1","scheme":"guest"}`); r["event"] != "error" {
		t.Errorf("sign_in before connect: %v", r)
	}
	for _, c := range []string{
		`{"cmd":"type_code","id":"d2","code":"1"}`,
		`{"cmd":"open_link","id":"d3","url":"https://x/"}`,
		`{"cmd":"fly","id":"d4"}`,
		`{"cmd":"connect","id":"d5","url":"not a url"}`,
		`{"cmd":"connect","id":"d6"}`,
	} {
		if r, _ := h.do(c); r["event"] != "error" || r["message"] == "" {
			t.Errorf("%s: %v", c, r)
		}
	}
	h.send(`{not json`)
	if e := h.next(); e["event"] != "error" {
		t.Errorf("bad line: %v", e)
	}
}

func TestConnectWithAccount_RunsTail(t *testing.T) {
	h := newHarness(t, false)
	addr := "ws://127.0.0.1:38765/ws"
	held, err := auth.NewStore(h.a.stateDir()).Lock(context.Background(), addr)
	if err != nil {
		t.Fatal(err)
	}
	if err := held.Save(auth.Account{Address: addr, Scheme: "token", Token: "t", UserID: "u"}); err != nil {
		t.Fatal(err)
	}
	held.Unlock()
	h.mustDo(fmt.Sprintf(`{"cmd":"connect","id":"d1","url":%q}`, addr))
	if got := h.waitRecord("run "); got != "run tail "+addr {
		t.Errorf("%q, want tail of %s", got, addr)
	}

	// reset ends tail and forgets every saved session.
	h.mustDo(`{"cmd":"reset","id":"d2"}`)
	if h.a.tail != nil {
		t.Error("tail still runs after reset")
	}
	if has, err := auth.NewStore(h.a.stateDir()).Has(addr); err != nil || has {
		t.Errorf("after reset the account is stored: %v %v", has, err)
	}
}

func TestDecline_ReportsStopped(t *testing.T) {
	srv := fakeserver.Start(t)
	h := newHarness(t, false, "FAKE_MODE=decline")
	serverAt(srv, `{"apron":10,"auth":["external","token"]}`)
	h.mustDo(fmt.Sprintf(`{"cmd":"connect","id":"d1","url":%q}`, srv.URL))
	_, others := h.do(`{"cmd":"sign_in","id":"d2","scheme":"external"}`)
	var e map[string]any
	if len(others) > 0 {
		e = others[0]
	} else {
		e = h.next()
	}
	if e["event"] != "stopped" || e["reason"] != "login: the sign-in was declined" {
		t.Errorf("event %v, want stopped with login's last line", e)
	}
}

func TestReset_StoppedLoginIsNotReported(t *testing.T) {
	srv := fakeserver.Start(t)
	h := newHarness(t, false, "FAKE_LINK=http://127.0.0.1:9/a")
	serverAt(srv, `{"apron":10,"auth":["external","token"]}`)
	h.mustDo(fmt.Sprintf(`{"cmd":"connect","id":"d1","url":%q}`, srv.URL))
	h.mustDo(`{"cmd":"sign_in","id":"d2","scheme":"external"}`)
	h.waitRecord("run login")
	_, others := h.do(`{"cmd":"reset","id":"d3"}`)
	// A reply to a later command comes after any event of the login.
	_, more := h.do(`{"cmd":"no_such_command","id":"d4"}`)
	for _, e := range append(others, more...) {
		if e["event"] == "stopped" {
			t.Errorf("a login that reset ended was reported: %v", e)
		}
	}
}

func TestRedirect_Paste(t *testing.T) {
	srv := fakeserver.Start(t)
	h := newHarness(t, true, "FAKE_LINK=http://127.0.0.1:9/a")
	serverAt(srv, `{"apron":10,"auth":["external","token"]}`)
	h.mustDo(fmt.Sprintf(`{"cmd":"connect","id":"d1","url":%q}`, srv.URL))
	h.mustDo(`{"cmd":"sign_in","id":"d2","scheme":"external"}`)
	u := "http://127.0.0.1:5/callback?code=c&state=s"
	h.mustDo(fmt.Sprintf(`{"cmd":"redirect","id":"d3","url":%q}`, u))
	if got := h.waitRecord("pasted "); got != "pasted "+u {
		t.Errorf("%q, want the URL pasted", got)
	}
	// null: the page did not answer, and nothing is pasted.
	h.mustDo(`{"cmd":"redirect","id":"d4","url":null}`)
	if r, _ := h.do(`{"cmd":"redirect","id":"d5","url":"http://127.0.0.1:5/c\nx"}`); r["event"] != "error" {
		t.Errorf("a URL with a line break: %v", r)
	}
}

func TestRedirect_Listener(t *testing.T) {
	got := make(chan string, 1)
	ls := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- r.URL.RequestURI()
		_, _ = io.WriteString(w, "ok") // the test cannot act on a failed write
	}))
	defer ls.Close()
	srv := fakeserver.Start(t)
	h := newHarness(t, false, "FAKE_LINK=http://127.0.0.1:9/a")

	if r, _ := h.do(`{"cmd":"redirect","id":"d0","url":"http://127.0.0.1:5/c"}`); r["event"] != "error" {
		t.Errorf("a redirect with no sign-in waiting: %v", r)
	}
	serverAt(srv, `{"apron":10,"auth":["external","token"]}`)
	h.mustDo(fmt.Sprintf(`{"cmd":"connect","id":"d1","url":%q}`, srv.URL))
	h.mustDo(`{"cmd":"sign_in","id":"d2","scheme":"external"}`)
	h.mustDo(fmt.Sprintf(`{"cmd":"redirect","id":"d3","url":%q}`, ls.URL+"/callback?code=c&state=s"))
	select {
	case u := <-got:
		if u != "/callback?code=c&state=s" {
			t.Errorf("listener got %q", u)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the listener was not loaded")
	}
	// Only a loopback http address is loaded.
	for _, u := range []string{"https://127.0.0.1:5/c", "http://example.com/c", "javascript:alert(1)", "http://127.0.0.1.nip.io/c"} {
		if r, _ := h.do(fmt.Sprintf(`{"cmd":"redirect","id":"x","url":%q}`, u)); r["event"] != "error" {
			t.Errorf("%s: %v, want error", u, r)
		}
	}
}

func TestLinkIn(t *testing.T) {
	for _, tc := range []struct {
		line string
		ok   bool
	}{
		{"https://chat.example/passkey?action=login&state=x", true},
		{"http://127.0.0.1:5/authorize?a=b", true},
		{"2. After you sign in, the browser goes to http://127.0.0.1:5/callback", false},
		{"   The page is on: 127.0.0.1", false},
		{" http://127.0.0.1/a", false},
		{"http://127.0.0.1/a b", false},
		{"http://127.0.0.1/a\x1b[0m", false},
		{"", false},
		// Any scheme: a javascript: link login should have refused still
		// reaches the driver, which fails it.
		{"javascript:void(location.href='http://127.0.0.1/x')", true},
		{"login: the sign-in was declined", false},
		{"login:", false},
		{"1:x", false},
	} {
		link, ok := linkIn(tc.line)
		if ok != tc.ok || (ok && link != tc.line) {
			t.Errorf("linkIn(%q) = %q, %v", tc.line, link, ok)
		}
	}
}

func TestLinkIn_LoginGolden(t *testing.T) {
	// The text that login prints (cmd/apron-tui's golden file) has exactly
	// one link line.
	b, err := os.ReadFile("../apron-tui/testdata/login_text.golden")
	if err != nil {
		t.Fatal(err)
	}
	var links []string
	for _, l := range strings.Split(string(b), "\n") {
		if link, ok := linkIn(l); ok {
			links = append(links, link)
		}
	}
	if len(links) != 1 || !strings.Contains(links[0], "/passkey?") {
		t.Errorf("links in the golden text: %q", links)
	}
}

func FuzzLinkIn(f *testing.F) {
	for _, s := range []string{"https://a/b", "http://127.0.0.1/x?y=z", "Sign in to x", "http://a b", "http://\x1b]8;;x"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, line string) {
		link, ok := linkIn(line)
		if !ok {
			return
		}
		if link != line || strings.ContainsFunc(link, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
			t.Errorf("linkIn(%q) = %q", line, link)
		}
	})
}

func FuzzCommandLine(f *testing.F) {
	for _, s := range []string{`{"cmd":"fly","id":"d1"}`, `{"cmd":"redirect","id":"d1","url":null}`, `[]`, `{"cmd":1}`, `{"cmd":"sign_in","scheme":"email"}`} {
		f.Add(s)
	}
	a, err := newAdapter(config{root: f.TempDir(), out: io.Discard, log: io.Discard})
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, line string) {
		// Commands that dial, wipe, or end are not fuzzed. The line is
		// decoded first, so an escape such as \u0063onnect is caught.
		var c command
		if json.Unmarshal([]byte(line), &c) == nil && slices.Contains([]string{"connect", "reset", "quit"}, c.Cmd) {
			return
		}
		a.handle(context.Background(), []byte(line))
	})
}

func TestUsage(t *testing.T) {
	var out, errb strings.Builder
	if code := run([]string{"--help"}, strings.NewReader(""), &out, &errb); code != 0 || out.Len() != 0 {
		t.Errorf("--help: %d, stdout %q", code, out.String())
	}
	if code := run([]string{"extra"}, strings.NewReader(""), &out, &errb); code != 2 {
		t.Errorf("an argument: %d", code)
	}
	if !slices.Contains(strings.Fields(errb.String()), "-paste") {
		t.Errorf("usage lacks -paste: %s", errb.String())
	}
}

// A sign-in that ended before it stored anything leaves the server's
// directory and its lock file: connect still holds a bare connection, as
// with no account, and does not run tail.
func TestConnect_DirectoryWithoutAccountHoldsBare(t *testing.T) {
	srv := fakeserver.Start(t)
	h := newHarness(t, false)
	addr, err := addr.Normalize(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	held, err := auth.NewStore(h.a.stateDir()).Lock(context.Background(), addr)
	if err != nil {
		t.Fatal(err)
	}
	held.Unlock()
	serverAt(srv, `{"apron":10,"auth":["external","token"]}`)
	h.mustDo(fmt.Sprintf(`{"cmd":"connect","id":"d1","url":%q}`, srv.URL))
	if h.a.held == nil || h.a.tail != nil {
		t.Errorf("held %v, tail %v: want a bare connection and no tail", h.a.held != nil, h.a.tail != nil)
	}
}

// A tail that fails on its own is reported as an error event.
func TestTailFailureReported(t *testing.T) {
	h := newHarness(t, false, "FAKE_MODE=tailfail")
	addr := "ws://127.0.0.1:38765/ws"
	held, err := auth.NewStore(h.a.stateDir()).Lock(context.Background(), addr)
	if err != nil {
		t.Fatal(err)
	}
	if err := held.Save(auth.Account{Address: addr, Scheme: "token", Token: "t", UserID: "u"}); err != nil {
		t.Fatal(err)
	}
	held.Unlock()
	_, others := h.do(fmt.Sprintf(`{"cmd":"connect","id":"d1","url":%q}`, addr))
	var e map[string]any
	if len(others) > 0 {
		e = others[0]
	} else {
		e = h.next()
	}
	if e["event"] != "error" || e["message"] != "tail ended: tail: the server refused the sign-in" {
		t.Errorf("event %v, want an error with tail's last line", e)
	}
}

// N58: done for a redirect goes out before login is handed the URL: the
// driver counts only what the client sends after done. The listener holds
// the request until the test has read done; an adapter that loaded the URL
// first would never send done, and the listener would time out.
func TestN58_DoneBeforeHandover(t *testing.T) {
	sawDone := make(chan struct{})
	order := make(chan string, 1)
	ls := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-sawDone:
			order <- "done, then the request"
		case <-time.After(3 * time.Second):
			order <- "the request, and no done"
		}
	}))
	defer ls.Close()
	srv := fakeserver.Start(t)
	h := newHarness(t, false, "FAKE_LINK=http://127.0.0.1:9/a")
	serverAt(srv, `{"apron":10,"auth":["external","token"]}`)
	h.mustDo(fmt.Sprintf(`{"cmd":"connect","id":"d1","url":%q}`, srv.URL))
	h.mustDo(`{"cmd":"sign_in","id":"d2","scheme":"external"}`)
	h.mustDo(fmt.Sprintf(`{"cmd":"redirect","id":"d3","url":%q}`, ls.URL+"/callback?code=c&state=s"))
	close(sawDone)
	if got := <-order; got != "done, then the request" {
		t.Error(got)
	}
}

// A redirect after login has ended gets one reply, an error, and nothing
// is handed over: neither pasted on the closed stdin nor loaded in the
// listener that is gone.
func TestRedirect_AfterLoginEnded(t *testing.T) {
	for _, paste := range []bool{true, false} {
		t.Run(fmt.Sprintf("paste=%v", paste), func(t *testing.T) {
			srv := fakeserver.Start(t)
			h := newHarness(t, paste, "FAKE_MODE=signedin")
			serverAt(srv, `{"apron":10,"auth":["external","token"]}`)
			h.mustDo(fmt.Sprintf(`{"cmd":"connect","id":"d1","url":%q}`, srv.URL))
			h.mustDo(`{"cmd":"sign_in","id":"d2","scheme":"external"}`)
			// The login must have ended before the redirect, so that the
			// redirect meets an ended login, not a running one.
			h.a.mu.Lock()
			p := h.a.login
			h.a.mu.Unlock()
			if p == nil {
				t.Fatal("no login after sign_in")
			}
			select {
			case <-p.done:
			case <-time.After(10 * time.Second):
				t.Fatal("login did not end")
			}
			// Port 1 is closed: a load fails at once, as a paste on the
			// closed stdin does.
			r, _ := h.do(`{"cmd":"redirect","id":"d3","url":"http://127.0.0.1:1/callback?code=c&state=s"}`)
			if r["event"] != "error" || r["message"] != "no sign-in is waiting for a redirect" {
				t.Errorf("reply %v, want the error that no sign-in is waiting", r)
			}
			// A URL the running login would refuse for its own reason
			// (a line break when pasted, not loopback http when loaded)
			// gets the same error: no login is waiting at all.
			for _, u := range []string{"http://127.0.0.1:1/c\nx", "http://example.com/c"} {
				r, _ := h.do(fmt.Sprintf(`{"cmd":"redirect","id":"d5","url":%q}`, u))
				if r["event"] != "error" || r["message"] != "no sign-in is waiting for a redirect" {
					t.Errorf("%q: reply %v, want the error that no sign-in is waiting", u, r)
				}
			}
			// Any event of the handover would come before the reply to a
			// later command.
			_, others := h.do(`{"cmd":"no_such_command","id":"d4"}`)
			for _, e := range others {
				t.Errorf("a second reply to the redirect: %v", e)
			}
		})
	}
}

// A login that failed, and a null redirect after a login ended.
func TestRedirect_AfterLoginDeclined(t *testing.T) {
	for _, paste := range []bool{true, false} {
		t.Run(fmt.Sprintf("paste=%v", paste), func(t *testing.T) {
			srv := fakeserver.Start(t)
			h := newHarness(t, paste, "FAKE_MODE=decline")
			serverAt(srv, `{"apron":10,"auth":["external","token"]}`)
			h.mustDo(fmt.Sprintf(`{"cmd":"connect","id":"d1","url":%q}`, srv.URL))
			_, others := h.do(`{"cmd":"sign_in","id":"d2","scheme":"external"}`)
			var e map[string]any
			if len(others) == 0 {
				e = h.next()
			} else {
				e = others[0]
			}
			if e["event"] != "stopped" {
				t.Fatalf("event %v, want stopped", e)
			}
			// No wait for the process: the login's end is marked before
			// its stopped event goes out.
			r, _ := h.do(`{"cmd":"redirect","id":"d3","url":"http://127.0.0.1:1/callback?code=c&state=s"}`)
			if r["event"] != "error" || r["message"] != "no sign-in is waiting for a redirect" {
				t.Errorf("reply %v, want the error that no sign-in is waiting", r)
			}
			r, others = h.do(`{"cmd":"redirect","id":"d4","url":null}`)
			if r["event"] != "done" || len(others) != 0 {
				t.Errorf("null redirect: %v then %v", r, others)
			}
		})
	}
}

// A new sign_in after an ended login gets the redirect, pasted or loaded
// in the new login's listener.
func TestRedirect_NewLoginAfterEnded(t *testing.T) {
	for _, paste := range []bool{true, false} {
		t.Run(fmt.Sprintf("paste=%v", paste), func(t *testing.T) {
			got := make(chan string, 1)
			ls := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got <- r.URL.RequestURI()
				_, _ = io.WriteString(w, "ok") // the test cannot act on a failed write
			}))
			defer ls.Close()
			srv := fakeserver.Start(t)
			h := newHarness(t, paste, "FAKE_MODE=signedinfirst", "FAKE_LINK=http://127.0.0.1:9/a")
			serverAt(srv, `{"apron":10,"auth":["external","token"]}`)
			h.mustDo(fmt.Sprintf(`{"cmd":"connect","id":"d1","url":%q}`, srv.URL))
			h.mustDo(`{"cmd":"sign_in","id":"d2","scheme":"external"}`)
			h.a.mu.Lock()
			p := h.a.login
			h.a.mu.Unlock()
			if p == nil {
				t.Fatal("no login after sign_in")
			}
			select {
			case <-p.done:
			case <-time.After(10 * time.Second):
				t.Fatal("first login did not end")
			}
			h.mustDo(`{"cmd":"sign_in","id":"d3","scheme":"external"}`)
			u := ls.URL + "/callback?code=c&state=s"
			h.mustDo(fmt.Sprintf(`{"cmd":"redirect","id":"d4","url":%q}`, u))
			if paste {
				if got := h.waitRecord("pasted "); got != "pasted "+u {
					t.Errorf("%q, want the URL pasted into the new login", got)
				}
				return
			}
			select {
			case r := <-got:
				if r != "/callback?code=c&state=s" {
					t.Errorf("listener got %q", r)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("the new login's listener was not loaded")
			}
		})
	}
}

// atStopped is the adapter's output: when the stopped event is written,
// it runs onStopped then, while the login's watch is still in its emit.
type atStopped struct {
	onStopped func()
}

func (w *atStopped) Write(b []byte) (int, error) {
	if strings.Contains(string(b), `"event":"stopped"`) && w.onStopped != nil {
		w.onStopped()
	}
	return len(b), nil
}

// A redirect sent as the stopped event goes out already meets an ended
// login: the end is marked before the event, not after it.
func TestRedirect_AtStoppedEvent(t *testing.T) {
	for _, paste := range []bool{true, false} {
		t.Run(fmt.Sprintf("paste=%v", paste), func(t *testing.T) {
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			w := &atStopped{}
			a, err := newAdapter(config{
				bin: exe, root: t.TempDir(), paste: paste, rpID: "localhost",
				out: w, log: io.Discard,
				env: []string{"FAKE_APRON_TUI=1", "FAKE_MODE=decline", "FAKE_RECORD=" + filepath.Join(t.TempDir(), "record"), "GOCOVERDIR=" + t.TempDir()},
			})
			if err != nil {
				t.Fatal(err)
			}
			var handover func()
			var rerr error
			var p *proc
			ran, current := false, false
			// The redirect waits until a.login is p: start's watch may
			// emit stopped before the test sets it, and a nil a.login
			// would refuse the redirect without reading p.ended.
			set := make(chan struct{})
			w.onStopped = func() {
				ran = true
				<-set
				a.mu.Lock()
				current = a.login == p
				a.mu.Unlock()
				u := "http://127.0.0.1:1/callback?code=c&state=s"
				handover, rerr = a.redirect(context.Background(), &u)
			}
			p, err = a.start("login", "login", "ws://127.0.0.1:1/")
			if err != nil {
				t.Fatal(err)
			}
			a.mu.Lock()
			a.login = p
			a.mu.Unlock()
			close(set)
			select {
			case <-p.done:
			case <-time.After(10 * time.Second):
				t.Fatal("login did not end")
			}
			if !ran {
				t.Fatal("no stopped event")
			}
			if !current {
				t.Fatal("the redirect ran while a.login was not the ended login")
			}
			if handover != nil || rerr == nil || rerr.Error() != "no sign-in is waiting for a redirect" {
				t.Errorf("redirect at the stopped event: handover %v, error %v; want the error that no sign-in is waiting", handover != nil, rerr)
			}
		})
	}
}

// lines records the adapter's JSON lines.
type lines struct {
	mu  sync.Mutex
	got []string
}

func (w *lines) Write(b []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.got = append(w.got, strings.TrimSpace(string(b)))
	return len(b), nil
}

func (w *lines) all() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.got...)
}

// A login that ends after redirect has checked it, but before the
// handover that runs after done (N58), sends no second reply: the
// handover's failure is logged, not emitted.
func TestRedirect_LoginEndsBeforeHandover(t *testing.T) {
	for _, tc := range []struct {
		paste bool
		mode  string // "" ends with 0; failonend with 1, and stopped
	}{{true, ""}, {false, ""}, {true, "failonend"}, {false, "failonend"}} {
		paste := tc.paste
		t.Run(fmt.Sprintf("paste=%v,mode=%q", tc.paste, tc.mode), func(t *testing.T) {
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			w := &lines{}
			a, err := newAdapter(config{
				bin: exe, root: t.TempDir(), paste: paste, rpID: "localhost",
				out: w, log: io.Discard,
				env: []string{"FAKE_APRON_TUI=1", "FAKE_MODE=" + tc.mode, "FAKE_LINK=http://127.0.0.1:9/a", "FAKE_RECORD=" + filepath.Join(t.TempDir(), "record"), "GOCOVERDIR=" + t.TempDir()},
			})
			if err != nil {
				t.Fatal(err)
			}
			p, err := a.start("login", "login", "ws://127.0.0.1:1/")
			if err != nil {
				t.Fatal(err)
			}
			a.mu.Lock()
			a.login = p
			a.mu.Unlock()
			// The check meets a running login.
			u := "http://127.0.0.1:1/callback?code=c&state=s"
			handover, err := a.redirect(context.Background(), &u)
			if err != nil || handover == nil {
				t.Fatalf("redirect while login runs: handover %v, error %v", handover != nil, err)
			}
			// Then login ends (the fake ends at the end of its stdin), before
			// the handover runs.
			p.stdin.Close()
			select {
			case <-p.done:
			case <-time.After(10 * time.Second):
				t.Fatal("login did not end")
			}
			if tc.mode == "failonend" {
				if all := w.all(); len(all) == 0 || !strings.Contains(all[len(all)-1], `"event":"stopped"`) {
					t.Fatalf("events %q, want stopped last before the handover", all)
				}
			}
			before := len(w.all())
			handover()
			if got := w.all()[before:]; len(got) != 0 {
				t.Errorf("events after the handover to an ended login: %q, want none", got)
			}
		})
	}
}

// A handover that fails while login still runs is still reported.
func TestRedirect_HandoverFailsWhileLoginRuns(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	w := &lines{}
	a, err := newAdapter(config{
		bin: exe, root: t.TempDir(), paste: false, rpID: "localhost",
		out: w, log: io.Discard,
		env: []string{"FAKE_APRON_TUI=1", "FAKE_LINK=http://127.0.0.1:9/a", "FAKE_RECORD=" + filepath.Join(t.TempDir(), "record"), "GOCOVERDIR=" + t.TempDir()},
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := a.start("login", "login", "ws://127.0.0.1:1/")
	if err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	a.login = p
	a.mu.Unlock()
	t.Cleanup(func() { a.stop(&a.login) })
	// Port 1 is closed: the load fails while the fake login still runs.
	u := "http://127.0.0.1:1/callback?code=c&state=s"
	handover, err := a.redirect(context.Background(), &u)
	if err != nil || handover == nil {
		t.Fatalf("redirect while login runs: handover %v, error %v", handover != nil, err)
	}
	handover()
	var got []string // the fake's open_url line may come too
	for _, l := range w.all() {
		if strings.Contains(l, `"event":"error"`) {
			got = append(got, l)
		}
	}
	if len(got) != 1 || !strings.Contains(got[0], `"message":"loading the redirect: `) {
		t.Errorf("events %q, want the one error that loading the redirect failed", got)
	}
}

// A handover that fails a moment before watch sees login end (the exit
// and cmd.Wait still to come) waits for the end, and only logs: the case
// TestRedirect_LoginEndsBeforeHandover reaches only once done has closed.
func TestHandoverFailed_LoginEndsDuringWait(t *testing.T) {
	w := &lines{}
	a, err := newAdapter(config{bin: "unused", root: t.TempDir(), out: w, log: io.Discard})
	if err != nil {
		t.Fatal(err)
	}
	p := &proc{name: "login", done: make(chan struct{})}
	go func() {
		time.Sleep(100 * time.Millisecond)
		close(p.done)
	}()
	start := time.Now()
	a.handoverFailed(p, "pasting the redirect: write |1: broken pipe")
	if d := time.Since(start); d < 100*time.Millisecond || d >= handoverGrace {
		t.Errorf("waited %v, want until login ended (100ms), less than %v", d, handoverGrace)
	}
	if got := w.all(); len(got) != 0 {
		t.Errorf("events %q, want none: login ended during the wait", got)
	}
}
