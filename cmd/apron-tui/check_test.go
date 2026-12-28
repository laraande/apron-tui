package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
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

// An entry with no address is said as servers and the UI say it, not with a
// blank name.
func TestCheckEntryWithNoAddress(t *testing.T) {
	for _, tc := range []struct{ name, entry, want string }{
		{"empty", "", "check: servers.toml: an entry has no address\n"},
		{"blank", "  ", "check: servers.toml: an entry has no address\n"},
		{"only a query", "?key=SECRET", "check: servers.toml: (no address): the address has no valid host name\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			serversHome(t, listOf(tc.entry))
			var o, e bytes.Buffer
			code := run(t.Context(), []string{"check"}, &o, &e)
			if code != 1 || o.String() != "" || e.String() != tc.want {
				t.Errorf("code %d, stdout %q, stderr %q; want 1, none, %q", code, o.String(), e.String(), tc.want)
			}
		})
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
		if strings.Contains(l, "…") || len(l) > 2+13+1+wrapWidth+1 {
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

// A server listing many long sign-in and sign-up schemes gets every one
// shown, none cut with "…", wrapped as the capabilities are: the label on
// the first line only, later lines under the value with a blank label,
// each line but the last ending in ",", in the server's order (BACKLOG:
// "`check` cuts a long sign-in row and measures runes, not cells").
func TestCheckWrapsLongSignInRows(t *testing.T) {
	var auth, up []string
	for i := range 10 {
		auth = append(auth, "ext:"+strings.Repeat("s", 50)+"-"+strconv.Itoa(i))
		up = append(up, "ext:"+strings.Repeat("u", 50)+"-"+strconv.Itoa(i))
	}
	// The server's order, not sorted: the last scheme first.
	auth[0], auth[9] = auth[9], auth[0]
	srv := proto.Server{Apron: 11, Auth: auth, Signup: proto.Some(up), Capabilities: []string{"rooms"}}
	if slices.Equal(srv.SignupSchemes(), srv.Auth) {
		t.Fatal("the test needs a sign-up row of its own")
	}
	var b bytes.Buffer
	printServer(out.New(&b), "wss://x/", srv)
	got := b.String()
	// Two 55-cell schemes don't fit in wrapWidth: one to a line.
	want := "wss://x/\n  protocol      Apron v11\n"
	for _, r := range []struct {
		label   string
		schemes []string
	}{{"sign-in", auth}, {"sign-up", up}} {
		for i, s := range r.schemes {
			label, comma := r.label, ","
			if i > 0 {
				label = ""
			}
			if i == len(r.schemes)-1 {
				comma = ""
			}
			want += fmt.Sprintf("  %-13s %s%s\n", label, s, comma)
		}
	}
	want += "  capabilities  rooms\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	for l := range strings.SplitSeq(got, "\n") {
		if strings.Contains(l, "…") || sanitize.StringWidth(l) > 2+13+1+wrapWidth {
			t.Errorf("line too long or cut (%d cells): %q", sanitize.StringWidth(l), l)
		}
	}
}

// An item as wide as the width, not the last, is alone on its line with
// its comma, one cell past the width (wrapList's doc comment); the next
// item starts the next line.
func TestWrapListFullWidthItemAlone(t *testing.T) {
	full := strings.Repeat("s", wrapWidth)
	for _, c := range []struct {
		items []string
		want  []string
	}{
		{[]string{full, "guest"}, []string{full + ",", "guest"}},
		{[]string{"guest", full}, []string{"guest,", full}},
		{[]string{full}, []string{full}},
		{[]string{"a", full[1:], "b"}, []string{"a,", full[1:] + ",", "b"}},
	} {
		if got := wrapList(c.items, wrapWidth); !slices.Equal(got, c.want) {
			t.Errorf("wrapList(%q) = %q, want %q", c.items, got, c.want)
		}
	}
}

// STANDARDS, Go: wrapList over random items and widths from the smallest
// it takes (1), wide runes, commas (quoted items) and items that sanitize
// to nothing among them. The lines joined give every non-empty item, in
// order, as item shows it; each line holds as many items as fit; and a
// line is at most width cells, its trailing comma counted, unless it is
// one item that is wider than that once its own comma is counted.
func TestWrapListProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	parts := []string{"a", "ext:", "rooms", "漢", "字字", "é", "🙂", "x", "-", "longerwordthanmost", ",", ", ", "\u202e", "\x1b", `"`, `\`, `""""`}
	for range 3000 {
		var items, shown []string
		for range r.IntN(12) {
			var b strings.Builder
			for range r.IntN(8) + 1 {
				b.WriteString(parts[r.IntN(len(parts))])
			}
			items = append(items, b.String())
			if v := item(b.String()); v != "" {
				shown = append(shown, v)
			}
		}
		w := r.IntN(40) + 1
		lines := wrapList(items, w)
		if got, want := strings.Join(lines, " "), strings.Join(shown, ", "); got != want {
			t.Fatalf("width %d: %q, want %q", w, got, want)
		}
		// Match each line to the items it holds, in order.
		k := 0
		for li, l := range lines {
			last := li == len(lines)-1
			n := 0
			for m := 1; k+m <= len(shown); m++ {
				body := strings.Join(shown[k:k+m], ", ")
				if !last {
					body += ","
				}
				if body == l {
					n = m
					break
				}
			}
			if n == 0 {
				t.Fatalf("width %d: line %q is not the next items of %q", w, l, shown[k:])
			}
			comma := 1
			if last {
				comma = 0
			}
			lw := sanitize.StringWidth(l)
			if lw > w && (n > 1 || sanitize.StringWidth(shown[k])+comma <= w) {
				t.Fatalf("width %d: %q is %d cells (items %q)", w, l, lw, items)
			}
			if !last {
				// The next item did not fit: greedy, nothing left short.
				nextComma := 1
				if k+n == len(shown)-1 {
					nextComma = 0
				}
				if lw-1+2+sanitize.StringWidth(shown[k+n])+nextComma <= w {
					t.Fatalf("width %d: %q ends early, %q fits (items %q)", w, l, shown[k+n], items)
				}
			}
			k += n
		}
		if k != len(shown) {
			t.Fatalf("width %d: %d of %d items in %q", w, k, len(shown), lines)
		}
	}
}

// A hostile scheme on a wrapped (not the first) sign-in line prints
// sanitized, and cannot start a line of its own.
func TestCheckSanitizesWrappedSignInRows(t *testing.T) {
	auth := []string{"ext:" + strings.Repeat("a", 55), "ext:\u001b[2Jb\u202e\nfake", "ext:" + strings.Repeat("c", 55)}
	var b bytes.Buffer
	printServer(out.New(&b), "wss://x/", proto.Server{Apron: 11, Auth: auth})
	got := b.String()
	if strings.ContainsFunc(got, func(r rune) bool { return r != '\n' && (unicode.IsControl(r) || (r >= 0x202a && r <= 0x202e)) }) {
		t.Errorf("control character in %q", got)
	}
	// address, protocol, three sign-in lines, no capabilities row output beyond (none)
	if n := strings.Count(got, "\n"); n != 6 {
		t.Errorf("%d lines, want 6:\n%s", n, got)
	}
}

// A hostile scheme on a wrapped (not the first) sign-up line prints
// sanitized too: the sign-up row's sibling form of the test above.
func TestCheckSanitizesWrappedSignUpRows(t *testing.T) {
	up := []string{"ext:" + strings.Repeat("a", 55), "ext:\u001b[2Jb\u202e\nfake", "ext:" + strings.Repeat("c", 55)}
	var b bytes.Buffer
	printServer(out.New(&b), "wss://x/", proto.Server{Apron: 11, Auth: []string{"guest"}, Signup: proto.Some(up)})
	got := b.String()
	if strings.ContainsFunc(got, func(r rune) bool { return r != '\n' && (unicode.IsControl(r) || (r >= 0x202a && r <= 0x202e)) }) {
		t.Errorf("control character in %q", got)
	}
	if !strings.Contains(got, "  sign-up       ext:"+strings.Repeat("a", 55)+",\n") {
		t.Errorf("sign-up row does not start with its first scheme:\n%s", got)
	}
	// address, protocol, sign-in, three sign-up lines, capabilities (none)
	if n := strings.Count(got, "\n"); n != 7 {
		t.Errorf("%d lines, want 7:\n%s", n, got)
	}
}

// A quoted item keeps the runes sanitize.Ident kept: quoting escapes only
// `"` and `\`, so a 64-cell item with a comma and private-use runes is
// not grown past sanitize.Line's bound and cut, as strconv.Quote's
// \U000f0000 escapes made it.
func TestCheckQuotedItemNotCut(t *testing.T) {
	scheme := "," + strings.Repeat("\U000F0000", 63)
	var b bytes.Buffer
	printServer(out.New(&b), "wss://x/", proto.Server{Apron: 11, Auth: []string{scheme}, Capabilities: []string{scheme}})
	got := b.String()
	if strings.Contains(got, "…") || strings.Contains(got, `\U`) {
		t.Errorf("a quoted item was escaped or cut:\n%s", got)
	}
	want := `"` + scheme + `"`
	for _, row := range []string{"  sign-in       " + want + "\n", "  capabilities  " + want + "\n"} {
		if !strings.Contains(got, row) {
			t.Errorf("output lacks %q:\n%s", row, got)
		}
	}
}

// The sign-up row is left out when it shows the same items as sign-in,
// though the server's strings differ in what sanitizing removes, in an
// empty item or past sanitize.Ident's cut. A sign-up list that shows
// differently still prints.
func TestCheckSignUpSameAsShown(t *testing.T) {
	long := strings.Repeat("a", 70)
	for _, c := range []struct{ auth, up []string }{
		{[]string{"guest"}, []string{"guest\u200b"}},
		{[]string{"guest"}, []string{"guest", ""}},
		{[]string{"guest"}, []string{"", "guest"}},
		{[]string{long + "x"}, []string{long + "y"}}, // the same once cut
	} {
		auth, up := c.auth, c.up
		var b bytes.Buffer
		printServer(out.New(&b), "wss://x/", proto.Server{Apron: 11, Auth: auth, Signup: proto.Some(up)})
		if got := b.String(); strings.Contains(got, "sign-up") {
			t.Errorf("signup %q: a sign-up row like sign-in is shown:\n%s", up, got)
		}
	}
	// Sign-in shows nothing, so has no row: a sign-up list the server sent
	// that shows nothing says (none) rather than vanish; so it does beside
	// a sign-in row.
	for _, c := range []struct{ auth, up []string }{
		{[]string{"\u200b"}, nil}, {nil, []string{"\u200b"}}, {nil, []string{}},
		{[]string{"\u200b"}, []string{"\u200b"}}, {[]string{"\u200b"}, []string{"\u200c"}},
		{[]string{"guest"}, []string{"\u200b"}},
	} {
		var b bytes.Buffer
		printServer(out.New(&b), "wss://x/", proto.Server{Apron: 11, Auth: c.auth, Signup: proto.Some(c.up)})
		if got := b.String(); !strings.Contains(got, "  sign-up       (none)\n") {
			t.Errorf("auth %q, signup %q: no sign-up (none) row:\n%s", c.auth, c.up, got)
		}
	}
	// Sign-in shows nothing and no sign-up list was sent: no sign-up row.
	for _, srv := range []proto.Server{{Apron: 11}, {Apron: 11, Auth: []string{"\u200b"}}} {
		var b bytes.Buffer
		printServer(out.New(&b), "wss://x/", srv)
		if got := b.String(); strings.Contains(got, "sign-up") {
			t.Errorf("signup %v: a sign-up row is shown:\n%s", srv.Signup, got)
		}
	}
	var b bytes.Buffer
	printServer(out.New(&b), "wss://x/", proto.Server{Apron: 11, Auth: []string{"guest", "token"}, Signup: proto.Some([]string{"guest\u200b"})})
	if got := b.String(); !strings.Contains(got, "  sign-up       guest\n") {
		t.Errorf("a sign-up row that differs is missing:\n%s", got)
	}
}

// An item holding `"` is quoted, its quotes escaped, so two items such as
// `"webauthn` and `token"` cannot pass for one quoted item.
func TestCheckQuoteMarksKeepApart(t *testing.T) {
	var b bytes.Buffer
	printServer(out.New(&b), "wss://x/", proto.Server{Apron: 11,
		Auth:         []string{`"webauthn`, `token"`, `a\b`, `x\", "y`, `a\,b`},
		Signup:       proto.Some([]string{`"webauthn`, `token"`, "guest"}),
		Capabilities: []string{"rooms", `token"`, `"webauthn`}})
	got := b.String()
	// A quoted item's backslash is escaped too, so `x\", "y` stays one
	// item; the sign-up and the sorted capabilities rows quote the same way.
	for _, want := range []string{
		`  sign-in       "\"webauthn", "token\"", "a\\b", "x\\\", \"y", "a\\,b"` + "\n",
		`  sign-up       "\"webauthn", "token\"", guest` + "\n",
		`  capabilities  "\"webauthn", "token\"", rooms` + "\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
}

// Every backslash shown is an escaped one, and a name that reads as the
// empty-list placeholder is quoted, so neither can pass for something
// else; the widest quoted item stays far under sanitize.Line's bound.
func TestCheckQuotesBackslashAndPlaceholder(t *testing.T) {
	var b bytes.Buffer
	printServer(out.New(&b), "wss://x/", proto.Server{Apron: 11, Auth: []string{`a\`, "b"},
		Signup: proto.Some([]string{"(none)"}), Capabilities: []string{"(none)"}})
	got := b.String()
	for _, want := range []string{
		`  sign-in       "a\\", b` + "\n",
		`  sign-up       "(none)"` + "\n",
		`  capabilities  "(none)"` + "\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
	if w := sanitize.StringWidth(item(strings.Repeat(`"`, sanitize.MaxIdentWidth))); w != 2*sanitize.MaxIdentWidth+2 {
		t.Errorf("a quoted item of 64 quote marks is %d cells, want %d", w, 2*sanitize.MaxIdentWidth+2)
	}
}
