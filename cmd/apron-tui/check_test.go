package main

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

type checkRun struct {
	stdout, stderr *syncBuf
	code           chan int
	cancel         context.CancelFunc
}

// startCheck runs check with cfgDir as the config directory ("": a
// missing one) and the real dial.
func startCheck(t *testing.T, cfgDir string, args ...string) *checkRun {
	t.Helper()
	return startCheckWith(t, checkEnv{dialBare: client.DialBare}, cfgDir, args...)
}

func startCheckWith(t *testing.T, env checkEnv, cfgDir string, args ...string) *checkRun {
	t.Helper()
	if cfgDir == "" {
		cfgDir = filepath.Join(t.TempDir(), "none")
	}
	env.configDir = func() (string, error) { return cfgDir, nil }
	ctx, cancel := context.WithCancel(t.Context())
	r := &checkRun{stdout: &syncBuf{}, stderr: &syncBuf{}, code: make(chan int, 1), cancel: cancel}
	t.Cleanup(cancel)
	go func() { r.code <- checkWith(ctx, env, args, out.New(r.stdout), out.New(r.stderr)) }()
	return r
}

func (r *checkRun) wait(t *testing.T) int {
	t.Helper()
	select {
	case c := <-r.code:
		return c
	case <-time.After(10 * time.Second):
		t.Fatal("check did not exit")
		return -1
	}
}

func TestCheckPrintsServerFrame(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startCheck(t, "", srv.URL)
	c := srv.Accept()
	c.SendServer(`{"apron":11,"agent":"apron-go/11","auth":["webauthn","token"],"signup":["guest"],"capabilities":["rooms","history"],"title":"Fake Chat","description":"A test server"}`)
	// Nothing but the connection: no auth, then the close.
	c.ExpectClosed()
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, r.stderr.String())
	}
	want := srv.URL + "\n" +
		"  title         Fake Chat\n" +
		"  description   A test server\n" +
		"  protocol      Apron v11\n" +
		"  software      apron-go/11\n" +
		"  sign-in       webauthn, token\n" +
		"  sign-up       guest\n" +
		"  capabilities  history, rooms\n"
	if got := r.stdout.String(); got != want {
		t.Errorf("stdout =\n%s\nwant\n%s", got, want)
	}
	if r.stderr.String() != "" {
		t.Errorf("stderr = %q", r.stderr.String())
	}
}

func TestCheckLeavesOutWhatTheServerDoesNotSay(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startCheck(t, "", srv.URL)
	c := srv.Accept()
	c.SendServer(`{"apron":10,"auth":["guest"]}`)
	c.ExpectClosed()
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, r.stderr.String())
	}
	// No title, description, software, or sign-up row (signup absent is
	// auth, §3.1); no capabilities is said, not left out.
	want := srv.URL + "\n" +
		"  protocol      Apron v10\n" +
		"  sign-in       guest\n" +
		"  capabilities  (none)\n"
	if got := r.stdout.String(); got != want {
		t.Errorf("stdout =\n%s\nwant\n%s", got, want)
	}
}

func TestCheckOtherVersionWarns(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startCheck(t, "", srv.URL)
	c := srv.Accept()
	c.SendServer(`{"apron":12,"auth":["guest"],"signup":[]}`)
	c.ExpectClosed()
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, r.stderr.String())
	}
	got := r.stdout.String()
	for _, want := range []string{
		"  protocol      Apron v12 (apron-tui speaks v10 and v11; some features may not work)\n",
		"  sign-up       (none)\n", // signup [] differs from auth
	} {
		if !strings.Contains(got, want) {
			t.Errorf("stdout lacks %q:\n%s", want, got)
		}
	}
}

func TestCheckSanitizesServerStrings(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startCheck(t, "", srv.URL)
	c := srv.Accept()
	c.SendServer(`{"apron":11,"agent":"go\u001b]0;pwned\u0007","auth":["guest\n  sign-in       evil"],` +
		`"capabilities":["rooms\u202e","x\u001b[2J",", fake"],"title":"Chat\u001b[31m\u202eRed","description":"one\ntwo\u009b"}`)
	c.ExpectClosed()
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, r.stderr.String())
	}
	got := r.stdout.String()
	if strings.ContainsFunc(got, func(r rune) bool { return r != '\n' && (unicode.IsControl(r) || (r >= 0x202a && r <= 0x202e)) }) {
		t.Errorf("stdout has a control character: %q", got)
	}
	if n := strings.Count(got, "\n"); n != 7 {
		t.Errorf("stdout has %d lines, want 7 (a string broke a line):\n%s", n, got)
	}
}

func TestCheckServersFromConfig(t *testing.T) {
	a, b := fakeserver.Start(t), fakeserver.Start(t)
	cfg := t.TempDir()
	if err := config.WriteServers(cfg, []config.Server{{Address: a.URL}, {Address: b.URL}}); err != nil {
		t.Fatal(err)
	}
	r := startCheck(t, cfg)
	ca := a.Accept()
	ca.SendServer(`{"apron":10,"auth":["guest"],"title":"A"}`)
	ca.ExpectClosed()
	cb := b.Accept()
	cb.SendServer(`{"apron":11,"auth":["guest"],"title":"B"}`)
	cb.ExpectClosed()
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, r.stderr.String())
	}
	got := r.stdout.String()
	ia, ib := strings.Index(got, a.URL+"\n  title         A\n"), strings.Index(got, "\n\n"+b.URL+"\n  title         B\n")
	if ia != 0 || ib < 0 {
		t.Errorf("want A, a blank line, then B, in servers.toml order:\n%s", got)
	}
}

func TestCheckNoServers(t *testing.T) {
	r := startCheck(t, "")
	if code := r.wait(t); code != 2 {
		t.Errorf("exit code = %d, want 2", code)
	}
	if !strings.Contains(r.stderr.String(), "servers.toml lists none") {
		t.Errorf("stderr = %q", r.stderr.String())
	}
}

func TestCheckBadAddress(t *testing.T) {
	dialed := false
	env := checkEnv{dialBare: func(context.Context, client.Config) (*client.Bare, error) {
		dialed = true
		return nil, errors.New("dialed")
	}}
	r := startCheckWith(t, env, "", "wss://ok.example/", "https://chat.example/")
	if code := r.wait(t); code != 2 {
		t.Errorf("exit code = %d, want 2", code)
	}
	if dialed {
		t.Error("a server was dialed before every address was checked")
	}
	if !strings.HasPrefix(r.stderr.String(), "check: https://chat.example/: ") {
		t.Errorf("stderr = %q", r.stderr.String())
	}
}

func TestCheckFailureGoesOn(t *testing.T) {
	down := fakeserver.Start(t)
	up := fakeserver.Start(t)
	r := startCheck(t, "", down.URL, up.URL)
	d := down.Accept()
	d.Close() // closes before the server frame
	c := up.Accept()
	c.SendServer(`{"apron":11,"auth":["guest"]}`)
	c.ExpectClosed()
	if code := r.wait(t); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.HasPrefix(r.stderr.String(), "check: "+down.URL+": ") {
		t.Errorf("stderr = %q", r.stderr.String())
	}
	// No blank line before the first block that is printed.
	if !strings.HasPrefix(r.stdout.String(), up.URL+"\n  protocol      Apron v11\n") {
		t.Errorf("stdout =\n%s", r.stdout.String())
	}
}

func TestCheckNotAnApronServer(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startCheck(t, "", srv.URL)
	c := srv.Accept()
	c.Notify("message", `{}`)
	c.ExpectClosed()
	if code := r.wait(t); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(r.stderr.String(), "not an Apron server") {
		t.Errorf("stderr = %q", r.stderr.String())
	}
	if r.stdout.String() != "" {
		t.Errorf("stdout = %q", r.stdout.String())
	}
}

func TestCheckHidesQuery(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startCheck(t, "", srv.URL+"?invite=s3cret")
	c := srv.Accept()
	c.SendServer(`{"apron":11,"auth":["guest"]}`)
	c.ExpectClosed()
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, r.stderr.String())
	}
	if got := r.stdout.String(); strings.Contains(got, "s3cret") || !strings.HasPrefix(got, srv.URL+"\n") {
		t.Errorf("stdout = %q", got)
	}
}

// N79: ws:// to another machine is not dialed without a yes, and with no
// terminal to ask on the answer is no.
func TestN79_CheckAsksBeforeInsecure(t *testing.T) {
	dialed := false
	env := checkEnv{dialBare: func(context.Context, client.Config) (*client.Bare, error) {
		dialed = true
		return nil, errors.New("dialed")
	}}
	r := startCheckWith(t, env, "", "ws://chat.example/?invite=s3cret")
	if code := r.wait(t); code != 2 {
		t.Errorf("exit code = %d, want 2", code)
	}
	if dialed {
		t.Error("dialed without a yes")
	}
	// Without the query, as everywhere check names an address.
	if got := r.stderr.String(); !strings.Contains(got, "check: insecure connection to ws://chat.example/:") || strings.Contains(got, "s3cret") {
		t.Errorf("stderr = %q", got)
	}
}

func TestN79_CheckInsecureWithoutAsking(t *testing.T) {
	var got client.Config
	env := checkEnv{dialBare: func(_ context.Context, c client.Config) (*client.Bare, error) {
		got = c
		return nil, &client.DialError{Reason: "no route"}
	}}
	r := startCheckWith(t, env, "", "--insecure", "ws://chat.example/")
	if code := r.wait(t); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !got.Insecure || got.Credentials != nil {
		t.Errorf("dialed with %+v, want Insecure and no credentials", got)
	}
	if !strings.Contains(r.stderr.String(), "check: ws://chat.example/: no route") {
		t.Errorf("stderr = %q", r.stderr.String())
	}
	// check sends no token: the warning says what is at risk for it.
	if got := r.stderr.String(); strings.Contains(got, "token") || !strings.Contains(got, "(--insecure): what the server says could be read or changed on the way") {
		t.Errorf("stderr = %q", got)
	}
}

// N79: an insecure address that cannot be asked about is skipped, and the
// next server is still checked.
func TestN79_CheckSkipsInsecureGoesOn(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startCheck(t, "", "ws://chat.example/", srv.URL)
	c := srv.Accept()
	c.SendServer(`{"apron":11,"auth":["guest"]}`)
	c.ExpectClosed()
	if code := r.wait(t); code != 2 {
		t.Errorf("exit code = %d, want 2", code)
	}
	if !strings.Contains(r.stdout.String(), srv.URL+"\n  protocol      Apron v11\n") {
		t.Errorf("the second server was not checked:\n%s", r.stdout.String())
	}
}

// A cancel after an address that exited 2 keeps the worse code.
func TestCheckCancelKeepsWorstCode(t *testing.T) {
	var r *checkRun
	env := checkEnv{dialBare: func(ctx context.Context, _ client.Config) (*client.Bare, error) {
		r.cancel()
		return nil, context.Canceled
	}}
	ready := make(chan struct{})
	inner := env.dialBare
	env.dialBare = func(ctx context.Context, c client.Config) (*client.Bare, error) { <-ready; return inner(ctx, c) }
	r = startCheckWith(t, env, "", "ws://chat.example/", "a.example", "b.example")
	close(ready)
	if code := r.wait(t); code != 2 {
		t.Errorf("exit code = %d, want 2", code)
	}
}

func TestCheckBadConfigEntryGoesOn(t *testing.T) {
	cfg := t.TempDir()
	if err := config.WriteServers(cfg, []config.Server{{Address: "https://bad.example/?k=s3cret"}, {Address: "good.example"}}); err != nil {
		t.Fatal(err)
	}
	var dialed []string
	env := checkEnv{dialBare: func(_ context.Context, c client.Config) (*client.Bare, error) {
		dialed = append(dialed, c.Address)
		return nil, &client.DialError{Reason: "down"}
	}}
	r := startCheckWith(t, env, cfg)
	if code := r.wait(t); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if got := r.stderr.String(); !strings.HasPrefix(got, "check: servers.toml: https://bad.example/: ") {
		t.Errorf("stderr = %q", got)
	}
	if len(dialed) != 1 || dialed[0] != "wss://good.example/" {
		t.Errorf("dialed %q, want the good entry", dialed)
	}
}

func TestCheckSameServerOnce(t *testing.T) {
	var dials int
	env := checkEnv{dialBare: func(context.Context, client.Config) (*client.Bare, error) {
		dials++
		return nil, &client.DialError{Reason: "down"}
	}}
	r := startCheckWith(t, env, "", "chat.example", "wss://chat.example:443/", "WSS://Chat.Example/")
	r.wait(t)
	if dials != 1 {
		t.Errorf("dialed %d times, want 1", dials)
	}
}

func TestCheckItemsKeepApart(t *testing.T) {
	var b bytes.Buffer
	caps := []string{"rooms, history", "edit"}
	for i := range 30 {
		caps = append(caps, "ext:capability-"+strconv.Itoa(i))
	}
	printServer(out.New(&b), "wss://x/", proto.Server{Apron: 11, Auth: []string{"a,b"}, Capabilities: caps})
	got := b.String()
	if !strings.Contains(got, "  sign-in       \"a,b\"\n") {
		t.Errorf("a scheme with a comma is not quoted:\n%s", got)
	}
	if !strings.Contains(got, "  capabilities  \"rooms, history\", edit, ext:capability-0,") {
		t.Errorf("a capability with a comma is not quoted:\n%s", got)
	}
	// Every capability is shown, none cut off, over several lines.
	for _, c := range caps[2:] {
		if !strings.Contains(got, c+",") && !strings.Contains(got, c+"\n") {
			t.Errorf("capability %s is missing:\n%s", c, got)
		}
	}
	for l := range strings.SplitSeq(got, "\n") {
		if strings.Contains(l, "…") || len(l) > 2+13+1+capsWidth+1 {
			t.Errorf("line too long or cut: %q", l)
		}
	}
}

// Capabilities are sorted, so that servers compare line by line; sign-in
// schemes stay in the server's order, a preference order (§3.1).
func TestCheckSortsCapabilitiesOnly(t *testing.T) {
	var b bytes.Buffer
	printServer(out.New(&b), "wss://x/", proto.Server{Apron: 11, Auth: []string{"token", "guest"},
		Capabilities: []string{"status", "ext:emoji", "history", "edit"}})
	got := b.String()
	for _, want := range []string{"  sign-in       token, guest\n", "  capabilities  edit, ext:emoji, history, status\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
}

func TestCheckRetryAfter(t *testing.T) {
	env := checkEnv{dialBare: func(context.Context, client.Config) (*client.Bare, error) {
		return nil, &client.DialError{Reason: "server full", RetryAfter: 30 * time.Second}
	}}
	r := startCheckWith(t, env, "", "chat.example")
	if code := r.wait(t); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if want := "check: wss://chat.example/: server full (the server asks to wait 30s)\n"; r.stderr.String() != want {
		t.Errorf("stderr = %q, want %q", r.stderr.String(), want)
	}
}

// N61: check shows a server's wait in whole seconds, as tail does.
func TestN61_CheckRetryAfterWholeSeconds(t *testing.T) {
	env := checkEnv{dialBare: func(context.Context, client.Config) (*client.Bare, error) {
		return nil, &client.DialError{Reason: "server full", RetryAfter: 29*time.Second + 869871234*time.Nanosecond}
	}}
	r := startCheckWith(t, env, "", "chat.example")
	if code := r.wait(t); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if want := "check: wss://chat.example/: server full (the server asks to wait 30s)\n"; r.stderr.String() != want {
		t.Errorf("stderr = %q, want %q", r.stderr.String(), want)
	}
}

func TestRunCheckListed(t *testing.T) {
	var o, e bytes.Buffer
	if code := run(t.Context(), []string{"--help"}, &o, &e); code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	if !strings.Contains(e.String(), "  check ") {
		t.Errorf("usage does not list check:\n%s", e.String())
	}
	e.Reset()
	if code := run(t.Context(), []string{"check", "--help"}, &o, &e); code != 0 {
		t.Errorf("check --help: exit code = %d", code)
	}
	if !strings.Contains(e.String(), "usage: apron-tui check") {
		t.Errorf("check --help:\n%s", e.String())
	}
}

// FuzzPrintServer: whatever a server frame holds, check prints one line
// for the address and one for each row, with no control character.
func FuzzPrintServer(f *testing.F) {
	f.Add(11, "Chat", "desc", "apron-go/11", "guest", "rooms")
	f.Add(12, "a\x1b[2Jb", "x\ny\u2028z", "\u202eevil", "a\nb", "c\x9bd")
	f.Fuzz(func(t *testing.T, apron int, title, desc, agent, scheme, capability string) {
		var b bytes.Buffer
		srv := proto.Server{Apron: apron, Title: title, Description: desc, Agent: agent,
			Auth: []string{scheme}, Capabilities: []string{capability, scheme}}
		printServer(out.New(&b), "wss://x/", srv)
		got := b.String()
		if strings.ContainsFunc(got, func(r rune) bool { return r != '\n' && (unicode.IsControl(r) || (r >= 0x202a && r <= 0x202e)) }) {
			t.Fatalf("control character in %q", got)
		}
		if n := strings.Count(got, "\n"); n > 8 {
			t.Fatalf("%d lines in %q", n, got)
		}
	})
}
