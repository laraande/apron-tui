package main

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/addr"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/debuglog"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/persist"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// syncBuf is a bytes.Buffer safe for the tail goroutine and the test.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// waitFor polls until buf holds sub.
func waitFor(t *testing.T, buf *syncBuf, sub string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(buf.String(), sub) {
		if time.Now().After(deadline) {
			t.Fatalf("output lacks %q:\n%s", sub, buf.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

type tailRun struct {
	stdout, stderr *syncBuf
	code           chan int
	cancel         context.CancelFunc
	stateDir       string
}

func startTail(t *testing.T, cfgDir string, args ...string) *tailRun {
	t.Helper()
	return startTailWith(t, tailOpts{cfgDir: cfgDir}, args...)
}

// tailOpts sets what tail sees of its environment.
type tailOpts struct {
	cfgDir   string            // "": a missing directory
	stateDir string            // "": a fresh one
	env      map[string]string // the environment
	stdin    string
	term     *fakeTerm // stdin is this terminal; nil: stdin is the string above
	rooms    int       // the session's room limit; 0: its default
	// cfgs, when set, gets each session's config.
	cfgs chan<- client.Config
}

func startTailWith(t *testing.T, opts tailOpts, args ...string) *tailRun {
	t.Helper()
	cfgDir := opts.cfgDir
	if cfgDir == "" {
		cfgDir = filepath.Join(t.TempDir(), "none")
	}
	r := &tailRun{stdout: &syncBuf{}, stderr: &syncBuf{}, code: make(chan int, 1), stateDir: opts.stateDir}
	if r.stateDir == "" {
		r.stateDir = filepath.Join(t.TempDir(), "state")
	}
	env := tailEnv{
		getenv:     func(k string) string { return opts.env[k] },
		stdin:      strings.NewReader(opts.stdin),
		configDir:  func() (string, error) { return cfgDir, nil },
		stateDir:   func() (string, error) { return r.stateDir, nil },
		newSession: client.New,
		now:        func() time.Time { return time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC) },
		loc:        time.UTC,
	}
	if opts.term != nil {
		env.stdin, env.term, env.errTTY = opts.term, opts.term, true
	}
	if opts.rooms > 0 || opts.cfgs != nil {
		env.newSession = func(c client.Config) (*client.Session, error) {
			if opts.rooms > 0 {
				c.Limits = store.Limits{Rooms: opts.rooms}
			}
			if opts.cfgs != nil {
				opts.cfgs <- c
			}
			return client.New(c)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	r.cancel = cancel
	go func() { r.code <- tailWith(ctx, env, args, out.New(r.stdout), out.New(r.stderr)) }()
	t.Cleanup(cancel)
	return r
}

func (r *tailRun) wait(t *testing.T) int {
	t.Helper()
	select {
	case c := <-r.code:
		return c
	case <-time.After(10 * time.Second):
		t.Fatal("tail did not exit")
		return -1
	}
}

const tailServer = `{"apron":11,"auth":["webauthn","token"],"signup":["guest"],"capabilities":["rooms","history"],"title":"Fake Chat"}`

// 1724803200042 ms is 2024-08-28 00:00:00.042 UTC.
func msg(id, log, room, from, extra string) string {
	return `{"message_id":"` + id + `","log_id":"` + log + `","room_id":"` + room + `","from":` + from + extra + `}`
}

func TestTailPrintsLiveMessages(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startTail(t, "", "--guest", srv.URL)
	c := srv.Accept()
	c.SendServer(tailServer)
	c.Notify("message", `{"from":{"user_id":"~private"},"body":{"text":"Welcome\n\nto *demo*","format":"markdown"}}`)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"guest_7","name":"Guest 7"}}`)
	rl := c.Expect("room_list")
	c.Reply(rl.ID, `{"joined":[{"room_id":"general","title":"General","log_id":"1"},{"room_id":"r2","log_id":"2"}]}`)
	waitFor(t, r.stderr, "tail: live")

	ada := `{"user_id":"ada","name":"Ada"}`
	c.Notify("message", msg("1724803200042", "1724803200042", "general", ada, `,"body":{"text":"hello\nworld"}`))
	c.Notify("message", msg("1724803200042", "1724803260000", "general", ada, `,"body":{"text":"hello again"}`))
	c.Notify("message", msg("1724803200042", "1724803320000", "general", ada, `,"deleted":true`))
	c.Notify("message", msg("1724803400000", "1724803400000", "r2", `{"user_id":"bob"}`, `,"body":{"text":"","embeds":[{"kind":"terminal","title":"make"}]}`))
	c.Notify("message", `{"room_id":"general","from":{"user_id":"~server"},"body":{"text":"a transient notice"}}`)
	waitFor(t, r.stdout, "a transient notice")
	r.cancel()
	if code := r.wait(t); code != 0 {
		t.Errorf("exit %d after interrupt", code)
	}
	want := strings.Join([]string{
		"09:00 * Welcome to *demo*",
		"00:00 #General <Ada> hello world",
		"00:01 #General <Ada> hello again (edited)",
		"00:02 #General <Ada> (deleted)",
		"00:03 #r2 <bob> [terminal: make]",
		"09:00 #General * a transient notice",
	}, "\n") + "\n"
	if got := r.stdout.String(); got != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", got, want)
	}
	errOut := r.stderr.String()
	for _, sub := range []string{"tail: Fake Chat (" + srv.URL + ")", "signed in as Guest 7 (@guest_7), a new guest identity"} {
		if !strings.Contains(errOut, sub) {
			t.Errorf("stderr lacks %q:\n%s", sub, errOut)
		}
	}
}

func TestTailRoomFilterAndJSON(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startTail(t, "", srv.URL, "#General", "--guest", "--json")
	c := srv.Accept()
	c.SendServer(tailServer)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"guest_7"}}`)
	rl := c.Expect("room_list")
	c.Reply(rl.ID, `{"joined":[{"room_id":"general","title":"General","log_id":"1"},{"room_id":"r2","log_id":"2"}]}`)
	waitFor(t, r.stderr, "printing #General")
	c.Notify("message", msg("10", "10", "r2", `{"user_id":"bob"}`, `,"body":{"text":"elsewhere"}`))
	c.Notify("message", msg("11", "11", "general", `{"user_id":"bob"}`, ",\"body\":{\"text\":\"caf\u00e9 \\u001b[2J\"},\"x\":1"))
	waitFor(t, r.stdout, `"change":"new"`)
	r.cancel()
	r.wait(t)
	got := strings.TrimSpace(r.stdout.String())
	if strings.Contains(got, "elsewhere") || strings.Count(got, "\n") != 0 {
		t.Errorf("filter: %s", got)
	}
	want := strings.ReplaceAll(`{"change":"new","record":{"message_id":"11","log_id":"11","room_id":"general","from":{"user_id":"bob"},"body":{"text":"caf~u00e9 ~u001b[2J"},"x":1}}`, "~", `\`)
	if got != want {
		t.Errorf("json:\n%s\nwant\n%s", got, want)
	}
	if !jsontext.Value(got).IsValid() {
		t.Error("not JSON")
	}
}

// V-S-5: server text with escape sequences and bidi controls in the title,
// labels, welcome, room titles, names, message text, and error messages
// prints none of them.
func TestTailHostileServerPrintsNoEscapes(t *testing.T) {
	// Each payload ends in a marker that must show, so the text after it
	// was printed.
	evil := hostile.JSON(hostile.All) + "~"
	srv := fakeserver.Start(t)
	r := startTail(t, "", "--guest", "--name", "x", srv.URL)
	c := srv.Accept()
	c.SendServer(`{"apron":12,"auth":["guest"],"capabilities":["rooms"],"title":"T` + evil + `","welcome":"W` + evil + `","labels":{"guest":"L` + evil + `"}}`)
	c.Notify("message", `{"room_id":"R`+evil+`","from":{"user_id":"~private","name":"N`+evil+`"},"body":{"text":"welcome`+evil+`"}}`)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"guest`+evil+`","name":"G`+evil+`"}}`)
	rl := c.Expect("room_list")
	c.Reply(rl.ID, `{"joined":[{"room_id":"r","title":"#`+evil+`","log_id":"1"}]}`)
	waitFor(t, r.stderr, "tail: live")
	c.Notify("message", msg("5", "5", "r", `{"user_id":"u`+evil+`","name":"A`+evil+`"}`, `,"body":{"text":"m`+evil+`","embeds":[{"kind":"k`+evil+`","title":"t`+evil+`"}]}`))
	c.Notify("message", msg("6", "6", "r", `{"user_id":"u"}`, `,"body":{"text":"","embeds":[{"kind":"k`+evil+`","title":"t`+evil+`"}]}`))
	c.Send(`{"error":{"code":-32000,"message":"E` + evil + `"}}`)
	waitFor(t, r.stderr, "tail: server: E")
	c.Send(`{"error":{"code":-32001,"message":"D` + evil + `"}}`)
	if code := r.wait(t); code != 1 {
		t.Errorf("exit %d after denied", code)
	}
	all := r.stdout.String() + r.stderr.String()
	hostile.Check(t, "tail", all, nil)
	for _, sub := range []string{"tail: T~ (", "Apron v12", "##~ <A~> m", "~ [k~: t~]", "<u> [k~: t~]", "signed in as G~ (@guest~)", "tail: server: E~", "signed out at 09:00:00: D~"} {
		if !strings.Contains(all, sub) {
			t.Errorf("output lacks %q:\n%s", sub, all)
		}
	}
}

// Without an account stored and nothing given, tail says how to sign in.
func TestTailNoStoredAccount(t *testing.T) {
	r := startTail(t, "", "wss://chat.example/")
	if code := r.wait(t); code != 2 || !strings.Contains(r.stderr.String(), "no account is stored for wss://chat.example/") ||
		!strings.Contains(r.stderr.String(), "--token-stdin") {
		t.Errorf("exit %d: %s", code, r.stderr.String())
	}
}

func TestTailAddressFromServersTOML(t *testing.T) {
	srv := fakeserver.Start(t)
	dir := filepath.Join(t.TempDir(), "cfg")
	mustMkdir(t, dir, 0o700)
	mustWriteFile(t, filepath.Join(dir, "servers.toml"), []byte("[[server]]\naddress = \""+srv.URL+"\"\n"), 0o600)
	r := startTail(t, dir, "--guest", "#general")
	c := srv.Accept()
	c.SendServer(`{"apron":11,"auth":["token"]}`)
	if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), "signed out at 09:00:00: this server does not offer guest sign-in") {
		t.Errorf("exit %d: %s", code, r.stderr.String())
	}
}

// V-S-7 through tail: a config directory others can write is refused,
// also when the address is on the command line.
func TestTailRefusesUnsafeConfig(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cfg")
	mustMkdir(t, dir, 0o700)
	p := filepath.Join(dir, "config.toml")
	mustWriteFile(t, p, nil, 0o600)
	mustChmod(t, p, 0o666)
	r := startTail(t, dir, "--guest", "wss://chat.example/")
	if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), p) {
		t.Errorf("exit %d: %s", code, r.stderr.String())
	}
}

func TestTailAddressErrors(t *testing.T) {
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"--guest"}, "servers.toml lists none"},
		{[]string{"--guest", "https://chat.example/"}, "wss://"},
		{[]string{"--guest", "ws://chat.example/"}, "--insecure"},
		{[]string{"--guest", "a", "b"}, "unexpected argument b"},
	} {
		r := startTail(t, "", tt.args...)
		if code := r.wait(t); code != 2 || !strings.Contains(r.stderr.String(), tt.want) {
			t.Errorf("%v: exit %d: %s", tt.args, code, r.stderr.String())
		}
	}
}

func TestTailDebugLog(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startTail(t, "", "--guest", "--debug", srv.URL)
	c := srv.Accept()
	c.SendServer(`{"apron":11,"auth":["guest"]}`)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"guest_7"},"token":"SECRET-GUEST-TOKEN"}`)
	waitFor(t, r.stderr, "tail: live")
	r.cancel()
	r.wait(t)
	if !strings.Contains(r.stderr.String(), "message text included") {
		t.Errorf("no --debug notice: %s", r.stderr.String())
	}
	b, err := os.ReadFile(debugLogPath(t, r.stateDir, srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte("SECRET")) || !bytes.Contains(b, []byte(`"token":"[redacted]"`)) {
		t.Errorf("debug.log:\n%s", b)
	}
}

// N1: a guest name loses bidi controls; a control character is refused
// before anything is sent.
func TestTailNameControlRefused(t *testing.T) {
	r := startTail(t, "", "--guest", "--name", "x\x1b[31m", "wss://chat.example/")
	if code := r.wait(t); code != 2 || !strings.Contains(r.stderr.String(), "control characters") {
		t.Errorf("exit %d: %s", code, r.stderr.String())
	}
}

func TestTailNameLosesBidi(t *testing.T) {
	srv := fakeserver.Start(t)
	startTail(t, "", "--guest", "--name", "Ada\u202e", srv.URL)
	c := srv.Accept()
	c.SendServer(tailServer)
	a := c.Expect("auth")
	if !strings.Contains(string(a.Params), `"name":"Ada"`) {
		t.Errorf("auth params %s", a.Params)
	}
}

// listed signs in and lists two rooms that share the title General, and
// one called Ops.
func listed(t *testing.T, c *fakeserver.Conn) {
	t.Helper()
	c.SendServer(tailServer)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"guest_7"}}`)
	rl := c.Expect("room_list")
	c.Reply(rl.ID, `{"joined":[{"room_id":"g1","title":"General","log_id":"1"},{"room_id":"g2","title":"General","log_id":"2"},{"room_id":"ops","title":"Ops","log_id":"3"}]}`)
}

// N44: a title that several joined rooms have does not pick one; tail
// exits 2 and names the room ids. A room id always wins.
func TestN44_RoomFilterAmbiguousTitle(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startTail(t, "", "--guest", srv.URL, "#General")
	listed(t, srv.Accept())
	if code := r.wait(t); code != 2 {
		t.Errorf("exit %d", code)
	}
	if e := r.stderr.String(); !strings.Contains(e, "#General is the title of 2 rooms; name one by its room id: g1, g2") {
		t.Errorf("stderr:\n%s", e)
	}

	srv = fakeserver.Start(t)
	r = startTail(t, "", "--guest", "--room", "g2", srv.URL)
	c := srv.Accept()
	listed(t, c)
	waitFor(t, r.stderr, "tail: live")
	c.Notify("message", msg("10", "10", "g1", `{"user_id":"bob"}`, `,"body":{"text":"one"}`))
	c.Notify("message", msg("11", "11", "g2", `{"user_id":"bob"}`, `,"body":{"text":"two"}`))
	waitFor(t, r.stdout, "two")
	if strings.Contains(r.stdout.String(), "one") {
		t.Errorf("printed another room:\n%s", r.stdout.String())
	}
}

// §4.4: a move out of the tailed room is shown, with where it came from;
// N7: a live embed update is marked; §3.5.2: embeds follow the text; a
// notice without a room prints under a filter.
func TestTailMarkers(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startTail(t, "", "--guest", "--", srv.URL, "#Ops")
	c := srv.Accept()
	listed(t, c)
	waitFor(t, r.stderr, "printing #Ops")
	bob := `{"user_id":"bob"}`
	c.Notify("message", msg("1724803200000", "1724803200000", "ops", bob, `,"body":{"text":"look","embeds":[{"kind":"append","title":"log"},{}]}`))
	c.Notify("message", msg("1724803200000", "1724803260000", "ops", bob, `,"body":{"text":"look","embeds":[{"kind":"append","title":"log"}]}`))
	c.Notify("message", msg("1724803200000", "1724803320000", "g1", bob, `,"prev_room_id":"ops","body":{"text":"look","embeds":[{"kind":"append","title":"log"}]}`))
	c.Notify("message", `{"from":{"user_id":"~server"},"body":{"text":"maintenance"}}`)
	waitFor(t, r.stdout, "maintenance")
	want := strings.Join([]string{
		"00:00 #Ops <bob> look [append: log] [embed]",
		"00:01 #Ops <bob> look [append: log] (updated)",
		"00:02 #General <bob> look [append: log] (moved from #Ops)",
		"09:00 * maintenance",
	}, "\n") + "\n"
	if got := r.stdout.String(); got != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", got, want)
	}
}

func TestParseInterleavedDoubleDash(t *testing.T) {
	fs := flag.NewFlagSet("x", flag.ContinueOnError)
	j := fs.Bool("json", false, "")
	pos, err := parseInterleaved(fs, []string{"a", "--json", "--", "b", "--json"})
	if err != nil || !*j || strings.Join(pos, " ") != "a b --json" {
		t.Errorf("pos %q json %v err %v", pos, *j, err)
	}
}

func TestTailerConnectingReasonAndServerOnce(t *testing.T) {
	var eb syncBuf
	at := func() time.Time { return time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC) }
	tl := &tailer{e: out.New(&eb), addr: "wss://x/", titles: map[string]string{}, now: at, loc: time.UTC}
	tl.event(client.StateChanged{State: client.Connecting, Reason: "the server stopped answering"})
	srv := proto.Server{Apron: 11, Title: "\u200b"}
	tl.event(client.ServerChanged{Server: srv})
	tl.event(client.ServerChanged{Server: srv})
	want := "tail: connecting at 09:00:00: the server stopped answering\ntail: wss://x/\n"
	if eb.String() != want {
		t.Errorf("got %q", eb.String())
	}
}

// docs/DESIGN.md §5.5, §9.8: tail says when it reconnects and why; after a
// reconnect to a server with history it adds nothing (the missed messages
// print as their rooms recover), and a sign-in as the same user prints
// nothing.
func TestTailerReconnectLines(t *testing.T) {
	var eb syncBuf
	at := func() time.Time { return time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC) }
	tl := &tailer{e: out.New(&eb), addr: "wss://x/", titles: map[string]string{}, now: at, loc: time.UTC}
	tl.event(client.ServerChanged{Server: proto.Server{Apron: 11, Title: "X", Capabilities: []string{"rooms", "history"}}})
	tl.event(client.SignedIn{You: proto.User{UserID: "ada"}})
	tl.event(client.RoomsListed{})
	tl.event(client.StateChanged{State: client.Live})
	tl.event(client.StateChanged{State: client.Backoff, Reason: "connection lost (reset)", Delay: 4200 * time.Millisecond})
	tl.event(client.StateChanged{State: client.Backoff, Reason: "busy\x1b[2J", Delay: 30 * time.Second, RetryAfter: 30 * time.Second})
	tl.event(client.StateChanged{State: client.Backoff, Reason: "x", Delay: 300 * time.Millisecond})
	tl.event(client.SignedIn{You: proto.User{UserID: "ada"}, Previous: "ada"})
	tl.event(client.RoomsListed{})
	tl.event(client.StateChanged{State: client.Live})
	tl.event(client.SignedIn{You: proto.User{UserID: "guest_2"}, Previous: "ada", NewIdentity: true})
	want := "tail: X (wss://x/)\n" +
		"tail: signed in as ada (@ada)\n" +
		"tail: live at 09:00:00\n" +
		"tail: reconnecting in 4s at 09:00:00: connection lost (reset)\n" +
		"tail: reconnecting in 30s at 09:00:00: busy (the server asks to wait 30s)\n" +
		"tail: reconnecting in under a second at 09:00:00: x\n" +
		"tail: live at 09:00:00\n" +
		"tail: signed in as guest_2 (@guest_2), a new guest identity\n" +
		"tail: no longer signed in as @ada\n"
	if eb.String() != want {
		t.Errorf("got\n%s\nwant\n%s", eb.String(), want)
	}
}

// A server's wait that is left of a retry_after (N61) is almost never whole
// seconds: both lines that show it print it to the second, as the delay.
func TestN61_TailRetryAfterWholeSeconds(t *testing.T) {
	var eb syncBuf
	at := func() time.Time { return time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC) }
	tl := &tailer{e: out.New(&eb), addr: "wss://x/", titles: map[string]string{}, now: at, loc: time.UTC}
	wait := 29*time.Second + 869871234*time.Nanosecond
	tl.event(client.StateChanged{State: client.Backoff, Reason: "busy", Delay: 30 * time.Second, RetryAfter: wait})
	tl.event(client.StateChanged{State: client.Closed, Reason: "busy", RetryAfter: wait})
	want := "tail: reconnecting in 30s at 09:00:00: busy (the server asks to wait 30s)\n" +
		"tail: disconnected at 09:00:00: busy (the server asks to wait 30s)\n"
	if eb.String() != want {
		t.Errorf("got\n%s\nwant\n%s", eb.String(), want)
	}
}

// docs/DESIGN.md §6.7: after a reconnect to a server without history, tail
// says the missed messages are lost; a second Live on one connection (a
// later server frame, N19) prints nothing; a room that a new identity no
// longer has is named.
func TestTailerReconnectNoHistoryAndLostRoom(t *testing.T) {
	var eb syncBuf
	at := func() time.Time { return time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC) }
	tl := &tailer{e: out.New(&eb), addr: "wss://x/", titles: map[string]string{}, now: at, loc: time.UTC, want: "a"}
	tl.event(client.ServerChanged{Server: proto.Server{Apron: 11, Title: "X"}})
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "a", Title: "A"}}})
	tl.event(client.StateChanged{State: client.Live})
	tl.event(client.StateChanged{State: client.Live})
	tl.event(client.StateChanged{State: client.Backoff, Reason: "lost", Delay: 2 * time.Second})
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "b"}}})
	tl.event(client.StateChanged{State: client.Live})
	want := "tail: X (wss://x/)\n" +
		"tail: printing #A\n" +
		"tail: live at 09:00:00\n" +
		"tail: reconnecting in 2s at 09:00:00: lost\n" +
		"tail: #A is not among your joined rooms now; printing its messages if any arrive\n" +
		"tail: live at 09:00:00\n" +
		"tail: this server keeps no history; messages sent while disconnected are lost\n"
	if eb.String() != want {
		t.Errorf("got\n%s\nwant\n%s", eb.String(), want)
	}
}

// docs/DESIGN.md §8.12, N63: tail starts at the head (no history request);
// after a reconnect it prints what was sent meanwhile, once each and in
// order, then the live messages. A room whose recovery fails says so, and
// says when a later one catches up.
func TestTailPrintsMissedMessages(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startTail(t, "", "--guest", srv.URL)
	c := srv.Accept()
	room := func(latest string) string {
		return `{"joined":[{"room_id":"general","title":"General","log_id":"1","latest_log_id":"` + latest + `","history_log_id":"1"}]}`
	}
	signIn := func(c *fakeserver.Conn, latest string) {
		c.SendServer(tailServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"guest_7"}}`)
		rl := c.Expect("room_list")
		c.Reply(rl.ID, room(latest))
	}
	bob := `{"user_id":"bob"}`
	signIn(c, "1724803200000")
	waitFor(t, r.stderr, "tail: live")
	c.Notify("message", msg("1724803200042", "1724803200042", "general", bob, `,"body":{"text":"one"}`))
	waitFor(t, r.stdout, "one")
	c.Close()

	c = srv.Accept()
	signIn(c, "1724803400000")
	hr := c.Expect("history")
	if !strings.Contains(string(hr.Params), `"after":"1724803200043","before":"1724803400000"`) {
		t.Errorf("history %s", hr.Params)
	}
	c.Notify("message", msg("1724803500000", "1724803500000", "general", bob, `,"body":{"text":"four"}`)) // live, buffered
	c.Reply(hr.ID, `{"messages":[`+
		msg("1724803300000", "1724803300000", "general", bob, `,"body":{"text":"three"}`)+","+
		msg("1724803260000", "1724803260000", "general", bob, `,"body":{"text":"two"}`)+
		`],"first_log_id":"1724803200043","last_log_id":"1724803400000","more":false,"latest_log_id":"1724803500000","history_log_id":"1"}`)
	waitFor(t, r.stdout, "four")
	c.Close()

	c = srv.Accept()
	signIn(c, "1724803600000")
	hr = c.Expect("history")
	c.ReplyError(hr.ID, -32603, "db down")
	waitFor(t, r.stderr, "may be missing")
	c.Close()

	c = srv.Accept()
	signIn(c, "1724803600000")
	hr = c.Expect("history")
	c.Reply(hr.ID, `{"messages":[],"first_log_id":"1724803500001","last_log_id":"1724803600000","more":false,"latest_log_id":"1724803600000","history_log_id":"1"}`)
	waitFor(t, r.stderr, "caught up")
	r.cancel()
	r.wait(t)
	want := strings.Join([]string{
		"00:00 #General <bob> one",
		"00:01 #General <bob> two",
		"00:01 #General <bob> three",
		"00:05 #General <bob> four",
	}, "\n") + "\n"
	if got := r.stdout.String(); got != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", got, want)
	}
	errOut := r.stderr.String()
	for _, sub := range []string{
		"tail: #General: messages sent while disconnected may be missing (the server refused a history request: db down); retrying at the next reconnect",
		"tail: #General: caught up",
	} {
		if !strings.Contains(errOut, sub) {
			t.Errorf("stderr lacks %q:\n%s", sub, errOut)
		}
	}
	if strings.Contains(errOut, "not printed") {
		t.Errorf("the M2.1a limit line is still printed:\n%s", errOut)
	}
}

// N65 and N3: a delayed history and a restarted log each print one line,
// filtered by #room, with server text sanitized.
func TestTailerRecoveryLines(t *testing.T) {
	var eb syncBuf
	tl := &tailer{e: out.New(&eb), addr: "wss://x/", titles: map[string]string{"a": "General\x1b[2J"}, want: "a", roomID: "a"}
	tl.event(client.RoomRecovery{RoomID: "a", Phase: client.PhaseFailed, Reason: "history delayed by the server", RetryIn: 30 * time.Second})
	tl.event(client.RoomRecovery{RoomID: "b", Phase: client.PhaseFailed, Reason: "x"})
	tl.event(client.RoomRestarted{RoomID: "a"})
	tl.event(client.RoomRestarted{RoomID: "b"})
	tl.event(client.RoomRecovery{RoomID: "a", Phase: client.PhaseLive})
	tl.event(client.RoomRecovery{RoomID: "a", Phase: client.PhaseFailed, Reason: client.TooLargeReason, NoRetry: true})
	want := "tail: #General: the server delayed the messages sent while disconnected; catching up in 30s\n" +
		"tail: #General: the server's history for this room restarted; printing from now\n" +
		"tail: #General: caught up\n" +
		"tail: #General: messages sent while disconnected may be missing (a history page was too large for this client); not retried in this run\n"
	if eb.String() != want {
		t.Errorf("got\n%q\nwant\n%q", eb.String(), want)
	}
}

// A hand check in rex: a joined thread (parent_room_id) missed two messages
// over a reconnect. tail opens every joined thread, so it recovers them.
func TestTailPrintsMissedThreadMessages(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startTail(t, "", "--guest", srv.URL)
	c := srv.Accept()
	signIn := func(c *fakeserver.Conn, latest string) {
		c.SendServer(tailServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"guest_7"}}`)
		rl := c.Expect("room_list")
		c.Reply(rl.ID, `{"joined":[{"room_id":"thread1","parent_room_id":"general","title":"Ideas","log_id":"1","latest_log_id":"`+latest+`","history_log_id":"1"}]}`)
	}
	bob := `{"user_id":"bob"}`
	signIn(c, "1724803200000")
	waitFor(t, r.stderr, "tail: live")
	c.Notify("message", msg("1724803200042", "1724803200042", "thread1", bob, `,"body":{"text":"one"}`))
	waitFor(t, r.stdout, "one")
	c.Close()

	c = srv.Accept()
	signIn(c, "1724803400000")
	hr := c.Expect("history")
	if !strings.Contains(string(hr.Params), `"room_id":"thread1","after":"1724803200043"`) {
		t.Errorf("history %s", hr.Params)
	}
	c.Reply(hr.ID, `{"messages":[`+
		msg("1724803260000", "1724803260000", "thread1", bob, `,"body":{"text":"two"}`)+","+
		msg("1724803400000", "1724803400000", "thread1", bob, `,"body":{"text":"three"}`)+
		`],"first_log_id":"1724803200043","last_log_id":"1724803400000","more":false,"latest_log_id":"1724803400000","history_log_id":"1"}`)
	waitFor(t, r.stdout, "three")
	if out := r.stdout.String(); strings.Index(out, "two") > strings.Index(out, "three") {
		t.Errorf("out of order:\n%s", out)
	}
}

// debugLogPath is where --debug writes for the server at url: its own
// directory under logs/ in the state directory (docs/DESIGN.md §6.2, §9.6).
func debugLogPath(t *testing.T, stateDir, url string) string {
	t.Helper()
	addr, err := addr.Normalize(url)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(persist.LogDir(stateDir, addr), debuglog.FileName)
}

// Two tails on two servers, one state directory: each writes its own log,
// says where, names its server on the first line, and marks every line
// with its run id. Neither mixes the other's lines in.
func TestTailDebugLogPerServer(t *testing.T) {
	sd := filepath.Join(t.TempDir(), "state")
	var paths []string
	for i := range 2 {
		srv := fakeserver.Start(t)
		r := startTailWith(t, tailOpts{stateDir: sd}, "--guest", "--debug", srv.URL)
		c := srv.Accept()
		c.SendServer(`{"apron":11,"auth":["guest"]}`)
		a := c.Expect("auth")
		c.Reply(a.ID, fmt.Sprintf(`{"you":{"user_id":"guest_%d"}}`, i))
		waitFor(t, r.stderr, "tail: live")
		r.cancel()
		r.wait(t)
		path := debugLogPath(t, sd, srv.URL)
		if !strings.Contains(r.stderr.String(), path) {
			t.Errorf("stderr does not name %s:\n%s", path, r.stderr.String())
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		addr, err := addr.Normalize(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		if !strings.Contains(lines[0], `"msg":"opened"`) || !strings.Contains(lines[0], `"server":"`+addr+`"`) {
			t.Errorf("first line %s", lines[0])
		}
		run := regexp.MustCompile(`"run":"([0-9]+-[0-9a-f]{6})"`).FindStringSubmatch(lines[0])
		if run == nil {
			t.Fatalf("no run id: %s", lines[0])
		}
		for _, l := range lines {
			if !strings.Contains(l, `"run":"`+run[1]+`"`) {
				t.Errorf("a line of another run: %s", l)
			}
			if other := fmt.Sprintf("guest_%d", 1-i); strings.Contains(l, other) {
				t.Errorf("the other server's line: %s", l)
			}
		}
		paths = append(paths, path)
	}
	if paths[0] == paths[1] {
		t.Errorf("one log for two servers: %s", paths[0])
	}
}

// N44: a title that no joined room has is not pinned as a room id. tail
// says so once, and prints the room once you join it, at the join
// (room_update) on the same connection.
func TestN44_TitleJoinedLaterPrints(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startTail(t, "", "--guest", srv.URL, "#Lobby")
	c := srv.Accept()
	// No history: the joined room is direct, so a live message prints at
	// once, with no recovery in between.
	c.SendServer(`{"apron":11,"auth":["token"],"signup":["guest"],"capabilities":["rooms"],"title":"Fake Chat"}`)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"guest_7"}}`)
	rl := c.Expect("room_list")
	c.Reply(rl.ID, `{"joined":[{"room_id":"ops","title":"Ops","log_id":"3"}]}`)
	waitFor(t, r.stderr, "tail: live")
	c.Notify("room_update", `{"joined":[{"room_id":"lobby1","title":"Lobby","log_id":"20"}]}`)
	waitFor(t, r.stderr, "tail: printing #Lobby (room id lobby1)")
	c.Notify("message", msg("1724803200000", "1724803200000", "ops", `{"user_id":"bob"}`, `,"body":{"text":"elsewhere"}`))
	c.Notify("message", msg("1724803260000", "1724803260000", "lobby1", `{"user_id":"bob"}`, `,"body":{"text":"hello"}`))
	waitFor(t, r.stdout, "hello")
	if strings.Contains(r.stdout.String(), "elsewhere") {
		t.Errorf("printed another room:\n%s", r.stdout.String())
	}
	if n := strings.Count(r.stderr.String(), "tail: no joined room is #Lobby; printing it once you join it\n"); n != 1 {
		t.Errorf("no-match line %d times:\n%s", n, r.stderr.String())
	}
}

// N44: with no match, the line is said once per run, not at each
// listing; a later listing with the title resolves it, and the room's
// messages pass the filter.
func TestN44_TitleNoMatchSaidOnce(t *testing.T) {
	var eb syncBuf
	tl := &tailer{e: out.New(&eb), titles: map[string]string{}, want: "Lobby", stop: func() {}}
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "ops", Title: "Ops"}}})
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "ops", Title: "Ops"}}}) // a reconnect
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "ops", Title: "Ops"}, {ID: "lobby1", Title: "Lobby"}}})
	want := "tail: no joined room is #Lobby; printing it once you join it\n" +
		"tail: printing #Lobby (room id lobby1)\n"
	if eb.String() != want {
		t.Errorf("got\n%s\nwant\n%s", eb.String(), want)
	}
	if !tl.wanted(proto.Message{RoomID: "lobby1"}) || tl.wanted(proto.Message{RoomID: "ops"}) {
		t.Errorf("filter: lobby1 %v, ops %v", tl.wanted(proto.Message{RoomID: "lobby1"}), tl.wanted(proto.Message{RoomID: "ops"}))
	}
}

// N44: two rooms with the title, joined after the start, end tail as at
// the start: exit 2, naming the room ids.
func TestN44_TitleJoinedTwiceLaterExits(t *testing.T) {
	var eb syncBuf
	stopped := false
	tl := &tailer{e: out.New(&eb), titles: map[string]string{}, want: "Lobby", stop: func() { stopped = true }}
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "ops", Title: "Ops"}}})
	tl.event(client.RoomList{Listed: true, Rooms: []client.RoomRow{
		{Room: client.Room{ID: "l1", Title: "Lobby"}},
		{Room: client.Room{ID: "l2", Title: "Lobby"}},
		{Room: client.Room{ID: "ops", Title: "Ops"}},
	}})
	if !strings.Contains(eb.String(), "tail: #Lobby is the title of 2 rooms; name one by its room id: l1, l2\n") {
		t.Errorf("stderr:\n%s", eb.String())
	}
	if tl.code != 2 || !stopped {
		t.Errorf("code %d, stopped %v", tl.code, stopped)
	}
}

// An empty room name ('#' alone, --room "" or --room '#') is refused
// before connecting, not read as "every room".
func TestTailEmptyRoomName(t *testing.T) {
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"--guest", "wss://chat.example/", "#"}, "tail: the room name is empty; leave out '#' to print every room\n"},
		{[]string{"--guest", "--room", "", "wss://chat.example/"}, "tail: the room name is empty; leave out --room to print every room\n"},
		{[]string{"--guest", "--room", "#", "wss://chat.example/"}, "tail: the room name is empty; leave out --room to print every room\n"},
	} {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			t.Parallel()
			r := startTail(t, "", tt.args...)
			if code := r.wait(t); code != 2 || r.stderr.String() != tt.want {
				t.Errorf("exit %d: %q, want %q", code, r.stderr.String(), tt.want)
			}
		})
	}
}

// A move from a room whose title is cut keeps its closing parenthesis.
func TestTailMovedFromLongTitleKeepsParen(t *testing.T) {
	var ob syncBuf
	long := strings.Repeat("x", 70)
	tl := &tailer{o: out.New(&ob), e: out.New(&syncBuf{}), titles: map[string]string{"ops": long, "g1": "General"},
		now: time.Now, loc: time.UTC}
	tl.event(client.MessageApplied{Change: client.ChangeMoved, Message: proto.Message{
		MessageID: "1", LogID: "1724803200000", RoomID: "g1", PrevRoomID: "ops", From: &proto.User{UserID: "bob"},
	}})
	got := strings.TrimSuffix(ob.String(), "\n")
	if !strings.Contains(got, "(moved from #x") || !strings.HasSuffix(got, "…)") {
		t.Errorf("got %q, want the cut title then \")\"", got)
	}
}

// N44: a RoomList that is not a full listing resolves nothing; a full one
// resolves by id before title; once resolved, a RoomList changes nothing.
func TestN44_RoomListResolution(t *testing.T) {
	var eb syncBuf
	tl := &tailer{e: out.New(&eb), titles: map[string]string{}, want: "Lobby", stop: func() {}}
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "ops", Title: "Ops"}}})
	tl.event(client.RoomList{Listed: false, Rooms: []client.RoomRow{{Room: client.Room{ID: "l1", Title: "Lobby"}}}})
	if tl.roomID != "" {
		t.Fatalf("an unlisted RoomList resolved %q", tl.roomID)
	}
	tl.event(client.RoomList{Listed: true, Rooms: []client.RoomRow{
		{Room: client.Room{ID: "Lobby", Title: "Other"}},
		{Room: client.Room{ID: "l1", Title: "Lobby"}},
	}})
	if tl.roomID != "Lobby" {
		t.Fatalf("id should win, got %q", tl.roomID)
	}
	before := eb.String()
	tl.event(client.RoomList{Listed: true, Rooms: []client.RoomRow{{Room: client.Room{ID: "l2", Title: "Lobby"}}}})
	if tl.roomID != "Lobby" || eb.String() != before {
		t.Errorf("a later RoomList changed id %q or output %q", tl.roomID, eb.String())
	}
}

// N44: a partial listing and a later full listing resolve; two titles in a
// later full listing end tail.
func TestN44_LaterListings(t *testing.T) {
	var eb syncBuf
	tl := &tailer{e: out.New(&eb), titles: map[string]string{}, want: "Lobby", stop: func() {}}
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "ops", Title: "Ops"}}})
	tl.event(client.RoomsListed{Partial: true, Joined: []client.Room{{ID: "l1", Title: "Lobby"}}})
	if tl.roomID != "l1" {
		t.Errorf("partial listing: %q", tl.roomID)
	}
	stopped := false
	t2 := &tailer{e: out.New(&eb), titles: map[string]string{}, want: "Lobby", stop: func() { stopped = true }}
	t2.event(client.RoomsListed{})
	t2.event(client.RoomsListed{Joined: []client.Room{{ID: "a", Title: "Lobby"}, {ID: "b", Title: "Lobby"}}})
	if t2.code != 2 || !stopped {
		t.Errorf("code %d stopped %v", t2.code, stopped)
	}
}

// While unresolved, the name as given filters by room_id and prev_room_id.
func TestTailerUnresolvedFilter(t *testing.T) {
	tl := &tailer{e: out.New(&syncBuf{}), titles: map[string]string{}, want: "r9", stop: func() {}}
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "ops", Title: "Ops"}}})
	if !tl.wanted(proto.Message{RoomID: "r9"}) || !tl.wanted(proto.Message{RoomID: "ops", PrevRoomID: "r9"}) || tl.wanted(proto.Message{RoomID: "ops"}) {
		t.Error("unresolved filter wrong")
	}
}

// A hostile title and id of a room joined later print no control.
func TestN44_RoomListHostile(t *testing.T) {
	var eb syncBuf
	evil := hostile.All + "x"
	tl := &tailer{e: out.New(&eb), titles: map[string]string{}, want: "Lobby", stop: func() {}}
	tl.event(client.RoomList{Listed: true, Rooms: []client.RoomRow{{Room: client.Room{ID: evil, Title: "Lobby"}}}})
	hostile.Check(t, "tail", eb.String(), nil)
	t2 := &tailer{e: out.New(&eb), titles: map[string]string{}, want: "Lobby", stop: func() {}}
	t2.event(client.RoomList{Listed: true, Rooms: []client.RoomRow{
		{Room: client.Room{ID: evil, Title: "Lobby"}}, {Room: client.Room{ID: evil + "2", Title: "Lobby"}}}})
	hostile.Check(t, "tail", eb.String(), nil)
	// The id is the name: the printing line shows the room's hostile title.
	var eb3 syncBuf
	t3 := &tailer{e: out.New(&eb3), titles: map[string]string{}, want: "Lobby", stop: func() {}}
	t3.event(client.RoomList{Listed: true, Rooms: []client.RoomRow{{Room: client.Room{ID: "Lobby", Title: evil}}}})
	if t3.roomID != "Lobby" || !strings.HasPrefix(eb3.String(), "tail: printing #") {
		t.Fatalf("not resolved by id: %q", eb3.String())
	}
	hostile.Check(t, "tail", eb3.String(), nil)
}

// N44: two rooms with the title print the two-rooms line once, though the
// session sends a full RoomList before RoomsListed and again later; after
// it, tail prints nothing more.
func TestN44_AmbiguousTitleSaidOnce(t *testing.T) {
	var eb syncBuf
	at := func() time.Time { return time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC) }
	tl := &tailer{e: out.New(&eb), titles: map[string]string{}, want: "General", stop: func() {}, now: at, loc: time.UTC}
	rows := []client.RoomRow{{Room: client.Room{ID: "g1", Title: "General"}}, {Room: client.Room{ID: "g2", Title: "General"}}}
	tl.event(client.RoomList{Listed: true, Rooms: rows})
	tl.event(client.RoomsListed{Joined: []client.Room{rows[0].Room, rows[1].Room}})
	tl.event(client.StateChanged{State: client.Live})
	tl.event(client.RoomList{Listed: true, Rooms: rows})
	want := "tail: #General is the title of 2 rooms; name one by its room id: g1, g2\n"
	if eb.String() != want {
		t.Errorf("got\n%s\nwant\n%s", eb.String(), want)
	}
}

// N44: over the fake server, the two-rooms line at the start is said once.
func TestN44_AmbiguousTitleOnceOverServer(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startTail(t, "", "--guest", srv.URL, "#General")
	listed(t, srv.Accept())
	if code := r.wait(t); code != 2 {
		t.Errorf("exit %d", code)
	}
	if n := strings.Count(r.stderr.String(), "#General is the title of 2 rooms"); n != 1 {
		t.Errorf("two-rooms line %d times:\n%s", n, r.stderr.String())
	}
}

// N44: while the name is unresolved, rooms joined and left keep no title in
// tail (DESIGN §9.10: memory stays bounded on one connection); the room
// that resolves keeps its title.
func TestN44_RoomListChurnKeepsNoTitles(t *testing.T) {
	tl := &tailer{e: out.New(&syncBuf{}), titles: map[string]string{}, want: "Lobby", stop: func() {}}
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "ops", Title: "Ops"}}})
	for i := range 100 {
		id := fmt.Sprintf("r%d", i)
		tl.event(client.RoomList{Listed: true, Rooms: []client.RoomRow{{Room: client.Room{ID: "ops", Title: "Ops"}}, {Room: client.Room{ID: id, Title: strings.Repeat("t", 1000) + id}}}})
	}
	if len(tl.titles) != 1 {
		t.Errorf("%d titles kept", len(tl.titles))
	}
	tl.event(client.RoomList{Listed: true, Rooms: []client.RoomRow{{Room: client.Room{ID: "Lobby", Title: "The Lobby"}}}})
	if tl.titles["Lobby"] != "The Lobby" || len(tl.titles) != 2 {
		t.Errorf("%d titles, Lobby's %q", len(tl.titles), tl.titles["Lobby"])
	}
}

// N44: once #general resolves by title to another room, a room whose id is
// "general" is filtered out of the status lines as of the messages.
func TestN44_ResolvedByTitleStatusLinesFollowFilter(t *testing.T) {
	var eb syncBuf
	tl := &tailer{e: out.New(&eb), titles: map[string]string{}, want: "general", stop: func() {}}
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "g1", Title: "general"}}})
	before := eb.String()
	tl.event(client.RoomRecovery{RoomID: "general", Phase: client.PhaseLive})
	tl.event(client.RoomRestarted{RoomID: "general"})
	if eb.String() != before {
		t.Errorf("status lines of another room:\n%s", strings.TrimPrefix(eb.String(), before))
	}
	tl.event(client.RoomRecovery{RoomID: "g1", Phase: client.PhaseLive})
	if !strings.HasSuffix(eb.String(), "tail: #general: caught up\n") {
		t.Errorf("no line for the tailed room:\n%s", eb.String())
	}
}

// N44, N68: with --resume '#general' resolved by title to g1, a move of the
// room whose id is "general" is not saved (none of its messages printed, I3);
// g1's is.
func TestN44_ResolvedByTitleResumeSavesOnlyTailed(t *testing.T) {
	pos, _, err := persist.LoadPositions(filepath.Join(t.TempDir(), "tail.json"), "wss://x/")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	r := &resumer{pos: pos, saving: true, last: now, told: map[string]bool{}}
	tl := &tailer{e: out.New(&syncBuf{}), titles: map[string]string{}, want: "general", stop: func() {}, now: func() time.Time { return now }, res: r}
	tl.event(client.RoomsListed{Partial: true, Joined: []client.Room{{ID: "g1", Title: "general"}}})
	if tl.roomID != "g1" {
		t.Fatalf("roomID %q", tl.roomID)
	}
	tl.event(client.CheckpointMoved{UserID: "ada", RoomID: "general", C: 5})
	tl.event(client.CheckpointMoved{UserID: "ada", RoomID: "g1", C: 7})
	rooms := pos.Rooms("ada")
	if _, ok := rooms["general"]; ok {
		t.Errorf("saved the move of room general: %v", rooms)
	}
	if rooms["g1"].Checkpoint != "7" {
		t.Errorf("g1 not saved: %v", rooms)
	}
}

// The room argument's other forms: a second room name, empty or not, is a
// usage error; '#' before the address and --room= are empty names.
func TestTailRoomArgumentErrors(t *testing.T) {
	const addr = "wss://chat.example/"
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"--guest", "#", addr}, "tail: the room name is empty; leave out '#' to print every room\n"},
		{[]string{"--guest", "--room=", addr}, "tail: the room name is empty; leave out --room to print every room\n"},
		{[]string{"--guest", "--room", "x", addr, "#y"}, "tail: unexpected argument #y\n"},
		{[]string{"--guest", addr, "#a", "#b"}, "tail: unexpected argument #b\n"},
		{[]string{"--guest", "--room", "", addr, "#ops"}, "tail: unexpected argument #ops\n"},
		{[]string{"--guest", addr, "#", "#ops"}, "tail: unexpected argument #ops\n"},
	} {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			t.Parallel()
			r := startTail(t, "", tt.args...)
			if code := r.wait(t); code != 2 || r.stderr.String() != tt.want {
				t.Errorf("exit %d: %q, want %q", code, r.stderr.String(), tt.want)
			}
		})
	}
}

// '#ops' before the address and --room ops filter on ops; with --room
// given twice, the last one counts (the flag package's rule).
func TestTailRoomArgumentFilters(t *testing.T) {
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"#ops"}, "tail: printing #Ops\n"},
		{[]string{"--room", "ops"}, "tail: printing #Ops\n"},
		{[]string{"--room", "ops", "--room", "g2"}, "tail: printing #General\n"},
	} {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			srv := fakeserver.Start(t)
			args := append([]string{"--guest"}, tt.args...)
			if strings.HasPrefix(tt.args[0], "#") {
				args = []string{"--guest", tt.args[0], srv.URL}
			} else {
				args = append(args, srv.URL)
			}
			r := startTail(t, "", args...)
			listed(t, srv.Accept())
			waitFor(t, r.stderr, "tail: live")
			if e := r.stderr.String(); !strings.Contains(e, tt.want) || strings.Count(e, "tail: printing") != 1 {
				t.Errorf("stderr:\n%s\nwant %q", e, tt.want)
			}
		})
	}
}

// N6, N44: on a server with rooms, a partial listing without the name
// says nothing (it may leave out a joined room); the full listing after it
// says the no-match line.
func TestN44_PartialListingNoMatchSilent(t *testing.T) {
	var eb syncBuf
	tl := &tailer{e: out.New(&eb), titles: map[string]string{}, want: "Lobby", stop: func() {}, roomsCap: true}
	tl.event(client.RoomsListed{Partial: true, Joined: []client.Room{{ID: "ops", Title: "Ops"}}})
	if eb.String() != "" {
		t.Errorf("partial listing said %q", eb.String())
	}
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "ops", Title: "Ops"}}})
	if eb.String() != "tail: no joined room is #Lobby; printing it once you join it\n" {
		t.Errorf("full listing said %q", eb.String())
	}
}

// N6, N44: a server without rooms sends only partial listings (the probe's),
// so the first one without the name says the no-match line, once; a later
// one with the name resolves it.
func TestN44_RoomlessPartialListingSaysNoMatchOnce(t *testing.T) {
	var eb syncBuf
	tl := &tailer{e: out.New(&eb), titles: map[string]string{}, want: "Lobby", stop: func() {}}
	tl.event(client.RoomsListed{Partial: true, Joined: []client.Room{{ID: "ops", Title: "Ops"}}})
	tl.event(client.RoomsListed{Partial: true, Joined: []client.Room{{ID: "ops", Title: "Ops"}}})
	// F9: no join can resolve a title there; name the room by its id.
	if eb.String() != "tail: no room is #Lobby yet; this server has no room list, so name the room by its id\n" {
		t.Fatalf("partial listings said %q", eb.String())
	}
	tl.event(client.RoomsListed{Partial: true, Joined: []client.Room{{ID: "ops", Title: "Ops"}, {ID: "lobby1", Title: "Lobby"}}})
	if !strings.HasSuffix(eb.String(), "tail: printing #Lobby (room id lobby1)\n") || tl.roomID != "lobby1" {
		t.Errorf("roomID %q, stderr:\n%s", tl.roomID, eb.String())
	}
}

// N44, F8: a room matched by its title and missing from a later full
// listing (a new identity) is forgotten, and the title matched again in
// that listing.
func TestN44_TitleRematchedAfterLoss(t *testing.T) {
	var eb syncBuf
	tl := &tailer{e: out.New(&eb), titles: map[string]string{}, want: "Lobby", stop: func() {}}
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "lobby1", Title: "Lobby"}}})
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "ops", Title: "Ops"}, {ID: "lobby9", Title: "Lobby"}}})
	want := "tail: printing #Lobby (room id lobby1)\n" +
		"tail: printing #Lobby (room id lobby9)\n"
	if eb.String() != want {
		t.Errorf("got\n%s\nwant\n%s", eb.String(), want)
	}
	if !tl.wanted(proto.Message{RoomID: "lobby9"}) || tl.wanted(proto.Message{RoomID: "lobby1"}) {
		t.Errorf("filter: lobby9 %v, lobby1 %v", tl.wanted(proto.Message{RoomID: "lobby9"}), tl.wanted(proto.Message{RoomID: "lobby1"}))
	}
}

// N44, F8: with no room of that title in the list that lost it, the join
// hint is said once (a leave comes as a RoomList, then the next listing
// adds nothing); a later join resolves it again.
func TestN44_TitleLostSaysJoinHintOnce(t *testing.T) {
	var eb syncBuf
	tl := &tailer{e: out.New(&eb), titles: map[string]string{}, want: "Lobby", stop: func() {}, roomsCap: true}
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "lobby1", Title: "Lobby"}, {ID: "ops", Title: "Ops"}}})
	tl.event(client.RoomList{Listed: true, Rooms: []client.RoomRow{{Room: client.Room{ID: "ops", Title: "Ops"}}}}) // left
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "ops", Title: "Ops"}}})                                 // a reconnect
	tl.event(client.RoomList{Listed: true, Rooms: []client.RoomRow{
		{Room: client.Room{ID: "lobby2", Title: "Lobby"}},
		{Room: client.Room{ID: "ops", Title: "Ops"}},
	}})
	want := "tail: printing #Lobby (room id lobby1)\n" +
		"tail: #Lobby is not among your joined rooms now; printing it once you join it\n" +
		"tail: printing #Lobby (room id lobby2)\n"
	if eb.String() != want {
		t.Errorf("got\n%s\nwant\n%s", eb.String(), want)
	}
	if tl.roomID != "lobby2" {
		t.Errorf("roomID %q", tl.roomID)
	}
}

// N44, F8 with F3: two rooms with the title in the list that lost the
// match end tail, saying so once.
func TestN44_TitleLostTwoRoomsExits(t *testing.T) {
	var eb syncBuf
	stopped := false
	tl := &tailer{e: out.New(&eb), titles: map[string]string{}, want: "Lobby", stop: func() { stopped = true }}
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "lobby1", Title: "Lobby"}}})
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "l2", Title: "Lobby"}, {ID: "l3", Title: "Lobby"}}})
	tl.event(client.RoomList{Listed: true, Rooms: []client.RoomRow{
		{Room: client.Room{ID: "l2", Title: "Lobby"}},
		{Room: client.Room{ID: "l3", Title: "Lobby"}},
	}})
	if n := strings.Count(eb.String(), "tail: #Lobby is the title of 2 rooms; name one by its room id: l2, l3\n"); n != 1 {
		t.Errorf("two-rooms line %d times:\n%s", n, eb.String())
	}
	if tl.code != 2 || !stopped {
		t.Errorf("code %d, stopped %v", tl.code, stopped)
	}
}

// N44, F8, N6: a partial listing never forgets a match; a name matched as
// a room id keeps today's line and its id.
func TestN44_LossKeepsIDMatchAndPartial(t *testing.T) {
	var eb syncBuf
	tl := &tailer{e: out.New(&eb), titles: map[string]string{}, want: "Lobby", stop: func() {}, roomsCap: true}
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "lobby1", Title: "Lobby"}}})
	tl.event(client.RoomsListed{Partial: true, Joined: []client.Room{{ID: "lobby9", Title: "Lobby"}}})
	if tl.roomID != "lobby1" || eb.String() != "tail: printing #Lobby (room id lobby1)\n" {
		t.Errorf("partial: roomID %q, stderr:\n%s", tl.roomID, eb.String())
	}

	var eb2 syncBuf
	tl = &tailer{e: out.New(&eb2), titles: map[string]string{}, want: "lobby1", stop: func() {}, roomsCap: true}
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "lobby1", Title: "Lobby"}}})
	tl.event(client.RoomList{Listed: true, Rooms: []client.RoomRow{{Room: client.Room{ID: "ops", Title: "Ops"}}}})
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "ops", Title: "Ops"}}})
	want := "tail: printing #Lobby\n" +
		"tail: #Lobby is not among your joined rooms now; printing its messages if any arrive\n"
	if tl.roomID != "lobby1" || eb2.String() != want {
		t.Errorf("by id: roomID %q, got\n%s\nwant\n%s", tl.roomID, eb2.String(), want)
	}
}

// N44, F8, in the order a session sends at a listing: the RoomList
// (Listed) that lost the match comes first, then RoomsListed. A match
// again prints once; two rooms exit at the RoomList, saying so once.
func TestN44_TitleLostAtRoomListOrder(t *testing.T) {
	var eb syncBuf
	tl := &tailer{e: out.New(&eb), titles: map[string]string{}, want: "Lobby", stop: func() {}, roomsCap: true}
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "lobby1", Title: "Lobby"}}})
	tl.event(client.RoomList{Listed: true, Rooms: []client.RoomRow{{Room: client.Room{ID: "lobby9", Title: "Lobby"}}}})
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "lobby9", Title: "Lobby"}}})
	want := "tail: printing #Lobby (room id lobby1)\n" +
		"tail: printing #Lobby (room id lobby9)\n"
	if eb.String() != want || tl.roomID != "lobby9" {
		t.Errorf("roomID %q, got\n%s\nwant\n%s", tl.roomID, eb.String(), want)
	}

	var eb2 syncBuf
	stopped := false
	tl = &tailer{e: out.New(&eb2), titles: map[string]string{}, want: "Lobby", stop: func() { stopped = true }, roomsCap: true}
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "lobby1", Title: "Lobby"}}})
	tl.event(client.RoomList{Listed: true, Rooms: []client.RoomRow{
		{Room: client.Room{ID: "l2", Title: "Lobby"}},
		{Room: client.Room{ID: "l3", Title: "Lobby"}},
	}})
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "l2", Title: "Lobby"}, {ID: "l3", Title: "Lobby"}}})
	want = "tail: printing #Lobby (room id lobby1)\n" +
		"tail: #Lobby is the title of 2 rooms; name one by its room id: l2, l3\n"
	if eb2.String() != want || tl.code != 2 || !stopped {
		t.Errorf("code %d, stopped %v, got\n%s\nwant\n%s", tl.code, stopped, eb2.String(), want)
	}
}

// F18, F24, C30: a room past the session's room limit that the store
// a room past the session's room limit that the store
// dropped is still the one tail '#title' picks: the session lists again for
// it, gives it a row and a recovery, and its messages print. A real
// session, over the fake server.
func TestTailPastRoomLimitFindsDroppedRoom(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startTailWith(t, tailOpts{rooms: 3}, "--guest", srv.URL, "#Deploys")
	c := srv.Accept()
	c.SendServer(tailServer)
	c.Reply(c.Expect("auth").ID, `{"you":{"user_id":"guest_7"}}`)
	var recs []string
	for i := range 30 {
		title := fmt.Sprintf("Room%02d", i)
		if i == 5 {
			title = "Deploys"
		}
		recs = append(recs, fmt.Sprintf(`{"room_id":"g%02d","title":%q,"log_id":"1","latest_log_id":"10","history_log_id":"1"}`, i, title))
	}
	list := `{"joined":[` + strings.Join(recs, ",") + `]}`
	rl := c.Expect("room_list")
	c.Reply(rl.ID, list)
	// g05 is past the limit and older than the rooms the store keeps: the
	// watch finds it dropped and lists again.
	rl = c.Expect("room_list")
	c.Reply(rl.ID, list)
	// N63: tail starts at the head, so the recovery asks for nothing.
	waitFor(t, r.stderr, "tail: live")
	c.Notify("message", msg("20", "20", "g05", `{"user_id":"bob"}`, `,"body":{"text":"shipped"}`))
	waitFor(t, r.stdout, "shipped")
	r.cancel()
	r.wait(t)
}

// N44, N62: where room_list is refused as unsupported, no full listing
// comes, so a title cannot resolve on that connection: after the first
// Live with no listing, an unresolved name says once that it prints only
// if it is a room id.
func TestN44_ListingRefusedSaysNameByID(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startTail(t, "", "--guest", srv.URL, "#Lobby")
	c := srv.Accept()
	c.SendServer(`{"apron":11,"auth":["token"],"signup":["guest"],"capabilities":["rooms"],"title":"Fake Chat"}`)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"guest_7"}}`)
	rl := c.Expect("room_list")
	c.ReplyError(rl.ID, -32601, "no")
	waitFor(t, r.stderr, "tail: live")
	const line = "tail: this server refused the room list, so #Lobby prints only if it is a room id, not a title\n"
	waitFor(t, r.stderr, line)
	got := r.stderr.String()
	if n := strings.Count(got, line); n != 1 {
		t.Errorf("line %d times:\n%s", n, got)
	}
	if strings.Index(got, line) < strings.Index(got, "tail: live") {
		t.Errorf("line before tail: live:\n%s", got)
	}
}

// N44, N62: the refused-listing line, case by case: said once per run, and
// once more after each promise to print the name once you join it
// (TestN44_RefusedAfterJoinPromise), at a Live whose latest listing was not
// full, while the name is unresolved, on a server that offers rooms.
func TestN44_ListingRefusedLineCases(t *testing.T) {
	const line = "tail: this server refused the room list, so #Lobby prints only if it is a room id, not a title\n"
	live := client.StateChanged{State: client.Live}
	backoff := client.StateChanged{State: client.Backoff, Reason: "dropped"}
	listed := client.RoomsListed{Joined: []client.Room{{ID: "ops", Title: "Ops"}}}
	for _, tc := range []struct {
		name     string
		roomsCap bool
		evs      []client.Event
		want     int
	}{
		{"refused", true, []client.Event{live}, 1},
		{"refused twice", true, []client.Event{live, backoff, live}, 1},
		{"listed", true, []client.Event{listed, live}, 0},
		{"listed then refused", true, []client.Event{listed, live, backoff, live}, 1},
		{"refused then listed", true, []client.Event{live, backoff, listed, live}, 1},
		{"no rooms capability", false, []client.Event{live}, 0},
		{"resolved by id, then refused", true, []client.Event{
			client.RoomsListed{Joined: []client.Room{{ID: "Lobby"}}}, live, backoff, live}, 0},
		{"partial listing only", true, []client.Event{
			client.RoomsListed{Partial: true, Joined: []client.Room{{ID: "ops"}}}, live}, 1},
		{"rooms offered on a live connection, then refused", false, []client.Event{
			live, client.ServerChanged{Server: proto.Server{Apron: 11, Capabilities: []string{"rooms", "history"}}},
			client.StateChanged{State: client.Listing}, live}, 1},
		{"listed, then refused again on the same connection", true, []client.Event{
			listed, live, client.StateChanged{State: client.Listing}, live}, 1},
		{"rooms offered on a live connection, then listed", false, []client.Event{
			live, client.ServerChanged{Server: proto.Server{Apron: 11, Capabilities: []string{"rooms", "history"}}},
			client.StateChanged{State: client.Listing}, listed, live}, 0},
		{"resolved, then refused again on the same connection", true, []client.Event{
			client.RoomsListed{Partial: true, Joined: []client.Room{{ID: "Lobby"}}}, live,
			client.StateChanged{State: client.Listing}, live}, 0},
		{"refused, then refused again after a new identity", true, []client.Event{
			live, client.IdentityChanged{You: proto.User{UserID: "bob"}, Previous: "ada"},
			client.StateChanged{State: client.Listing}, live}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var eb syncBuf
			tl := &tailer{e: out.New(&eb), titles: map[string]string{}, want: "Lobby", stop: func() {},
				roomsCap: tc.roomsCap, history: true, now: time.Now, loc: time.UTC}
			for _, ev := range tc.evs {
				tl.event(ev)
			}
			if n := strings.Count(eb.String(), line); n != tc.want {
				t.Errorf("line %d times, want %d:\n%s", n, tc.want, eb.String())
			}
		})
	}
	// A room id never listed: the line holds for it too, said once, and
	// the room's messages still pass the filter.
	t.Run("room id never listed", func(t *testing.T) {
		const idLine = "tail: this server refused the room list, so #room_abc prints only if it is a room id, not a title\n"
		var eb syncBuf
		tl := &tailer{e: out.New(&eb), titles: map[string]string{}, want: "room_abc", stop: func() {},
			roomsCap: true, history: true, now: time.Now, loc: time.UTC}
		for _, ev := range []client.Event{live, backoff, live} {
			tl.event(ev)
		}
		if n := strings.Count(eb.String(), idLine); n != 1 {
			t.Errorf("line %d times, want 1:\n%s", n, eb.String())
		}
		if !tl.wanted(proto.Message{RoomID: "room_abc"}) {
			t.Error("a message in room_abc is filtered out")
		}
		if tl.wanted(proto.Message{RoomID: "ops"}) {
			t.Error("a message in ops passes the filter")
		}
	})
	// A run with no '#room' reaches the check at every Live too, and
	// says nothing.
	t.Run("no room named", func(t *testing.T) {
		var eb syncBuf
		tl := &tailer{e: out.New(&eb), titles: map[string]string{}, stop: func() {},
			roomsCap: true, history: true, now: time.Now, loc: time.UTC}
		for _, ev := range []client.Event{live, backoff, live} {
			tl.event(ev)
		}
		// The reconnect line of a refused list prints there (N62).
		if got := eb.String(); strings.Contains(got, "prints only if it is a room id") {
			t.Errorf("refused-listing line with no '#room':\n%s", got)
		}
	})
}

// N44, N6: on a server with no rooms, the probe's partial listing says
// the roomless line; rooms offered later on the same connection and then
// refused say the refused line too, each once: each is true when said.
func TestN44_RoomlessThenRefusedSaysBothLines(t *testing.T) {
	const roomless = "tail: no room is #Lobby yet; this server has no room list, so name the room by its id\n"
	const refused = "tail: this server refused the room list, so #Lobby prints only if it is a room id, not a title\n"
	var eb syncBuf
	tl := &tailer{e: out.New(&eb), titles: map[string]string{}, want: "Lobby", stop: func() {},
		roomsCap: false, history: true, now: time.Now, loc: time.UTC}
	for _, ev := range []client.Event{
		client.RoomsListed{Partial: true, Joined: []client.Room{{ID: "ops"}}},
		client.StateChanged{State: client.Live},
		client.ServerChanged{Server: proto.Server{Apron: 11, Capabilities: []string{"rooms", "history"}}},
		client.StateChanged{State: client.Listing},
		client.StateChanged{State: client.Live},
	} {
		tl.event(ev)
	}
	got := eb.String()
	if n := strings.Count(got, roomless); n != 1 {
		t.Errorf("roomless line %d times, want 1:\n%s", n, got)
	}
	if n := strings.Count(got, refused); n != 1 {
		t.Errorf("refused line %d times, want 1:\n%s", n, got)
	}
	if strings.Index(got, refused) < strings.Index(got, roomless) {
		t.Errorf("refused line before the roomless line:\n%s", got)
	}
}

// N44: after the refused-listing line, a later connection's full listing
// still resolves the name and says the printing line.
func TestN44_ListingRefusedThenListedResolves(t *testing.T) {
	var eb syncBuf
	tl := &tailer{e: out.New(&eb), titles: map[string]string{}, want: "Lobby", stop: func() {},
		roomsCap: true, history: true, now: time.Now, loc: time.UTC}
	tl.event(client.StateChanged{State: client.Live})
	tl.event(client.StateChanged{State: client.Backoff, Reason: "dropped"})
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "x", Title: "Lobby"}}})
	tl.event(client.StateChanged{State: client.Live})
	got := eb.String()
	refused := strings.Index(got, "this server refused the room list")
	printing := strings.Index(got, "tail: printing #Lobby (room id x)\n")
	if refused < 0 || printing < refused {
		t.Errorf("want the refused line, then the printing line:\n%s", got)
	}
	if tl.roomID != "x" {
		t.Errorf("roomID = %q, want x", tl.roomID)
	}
}

// N44: the name in the refused-listing line is sanitized.
func TestN44_ListingRefusedLineSanitizesName(t *testing.T) {
	var eb syncBuf
	tl := &tailer{e: out.New(&eb), titles: map[string]string{}, want: "Lo\x07b\x1b[31mby", stop: func() {},
		roomsCap: true, history: true, now: time.Now, loc: time.UTC}
	tl.event(client.StateChanged{State: client.Live})
	got := eb.String()
	if !strings.Contains(got, "this server refused the room list") {
		t.Fatalf("no line:\n%s", got)
	}
	if strings.ContainsAny(got, "\x07\x1b") {
		t.Errorf("raw control in output: %q", got)
	}
}

// N44, N62: over a real session, a listing again on the same connection
// (here after a new identity, docs/DESIGN.md §5.7) that is refused corrects
// the promise the first listing made.
func TestN44_RelistRefusedCorrectsPromise(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startTail(t, "", "--guest", srv.URL, "#Lobby")
	c := srv.Accept()
	listed(t, c)
	const promise = "tail: no joined room is #Lobby; printing it once you join it\n"
	const refused = "tail: this server refused the room list, so #Lobby prints only if it is a room id, not a title\n"
	waitFor(t, r.stderr, "tail: live")
	c.Notify("user", `{"you":{"user_id":"bob"}}`)
	c.ReplyError(c.Expect("room_list").ID, -32601, "no")
	waitFor(t, r.stderr, refused)
	r.cancel()
	r.wait(t)
	got := r.stderr.String()
	if strings.Count(got, promise) != 1 || strings.Count(got, refused) != 1 || strings.Index(got, refused) < strings.Index(got, promise) {
		t.Errorf("want the promise once, then the refused line once:\n%s", got)
	}
}

// A line that promises to print '#name' once you join it is corrected
// when the room list is refused after it: on the same connection (a
// listing again, docs/DESIGN.md §5.7) and on a later one, also when the
// refused line was said before the promise. The promises bound the lines:
// a server that lists and refuses in turn adds none. Found by the reviews
// of fix-tail-title-listing-refused.
func TestN44_RefusedAfterJoinPromise(t *testing.T) {
	const promise = "tail: no joined room is #Lobby; printing it once you join it\n"
	const lost = "tail: #Lobby is not among your joined rooms now; printing it once you join it\n"
	const refused = "tail: this server refused the room list, so #Lobby prints only if it is a room id, not a title\n"
	const printing = "tail: printing #Lobby (room id x)\n"
	live := client.StateChanged{State: client.Live}
	again := client.StateChanged{State: client.Listing}
	backoff := client.StateChanged{State: client.Backoff, Reason: "dropped"}
	none := client.RoomsListed{Joined: []client.Room{{ID: "ops", Title: "Ops"}}}
	lobby := client.RoomsListed{Joined: []client.Room{{ID: "x", Title: "Lobby"}}}
	for _, tc := range []struct {
		name string
		evs  []client.Event
		want string
	}{
		{"same connection", []client.Event{again, none, live, again, live}, promise + refused},
		{"same connection, refused twice", []client.Event{again, none, live, again, live, again, live}, promise + refused},
		{"refused, listed, refused", []client.Event{
			again, live, backoff, again, none, live, backoff, again, live}, refused + promise + refused},
		{"listed and refused in turn", []client.Event{
			again, live, backoff, again, none, live, backoff, again, live, backoff, again, none, live, backoff, again, live},
			refused + promise + refused},
		{"refused, matched, lost, refused", []client.Event{
			again, live, backoff, again, lobby, live, backoff, again, none, live, backoff, again, live},
			refused + printing + lost + refused},
		{"listed again on the same connection", []client.Event{again, none, live, again, none, live}, promise},
		{"matched, then refused on the same connection", []client.Event{again, lobby, live, again, live}, printing},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var eb syncBuf
			tl := &tailer{e: out.New(&eb), titles: map[string]string{}, want: "Lobby", stop: func() {},
				roomsCap: true, history: true, now: time.Now, loc: time.UTC}
			for _, ev := range tc.evs {
				tl.event(ev)
			}
			var got strings.Builder
			for line := range strings.Lines(eb.String()) {
				if strings.Contains(line, "#Lobby") {
					got.WriteString(line)
				}
			}
			if got.String() != tc.want {
				t.Errorf("got\n%s\nwant\n%s", got.String(), tc.want)
			}
		})
	}
}

// M3.12a C11 (B11): the pane's file card leaves tail's label as it was.
func TestTailFileLabel(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startTail(t, "", "--guest", "--", srv.URL, "#Ops")
	c := srv.Accept()
	listed(t, c)
	waitFor(t, r.stderr, "printing #Ops")
	c.Notify("message", msg("1724803200000", "1724803200000", "ops", `{"user_id":"bob"}`, `,"body":{"text":"","embeds":[{"kind":"upload","title":"demo.mp4","url":"https://f.example/d","og":{"title":"other","video":{"type":"video/mp4"}}},{"title":5,"kind":"upload"}]}`))
	waitFor(t, r.stdout, "demo.mp4")
	// A member of the wrong type loses none of the others, as in the UI (B14).
	if got := r.stdout.String(); !strings.HasSuffix(got, "<bob> [upload: demo.mp4] [upload]\n") {
		t.Errorf("stdout %q", got)
	}
}
