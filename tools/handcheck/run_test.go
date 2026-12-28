package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeServer answers WebSocket requests the way the actor needs: a first
// frame, then a reply per request with a notification before each, and a
// ping before the first reply. handle answers one request.
func fakeServer(t *testing.T, handle func(method string, params map[string]any) (any, *apronError)) string {
	t.Helper()
	return fakeServerConn(t, func() int { return 0 }, func(_ int, method string, params map[string]any) (any, *apronError) {
		return handle(method, params)
	})
}

// fakeServerConn is fakeServer with handle told which connection a
// request came on: the number next returned when the connection opened.
func fakeServerConn(t *testing.T, next func() int, handle func(conn int, method string, params map[string]any) (any, *apronError)) string {
	t.Helper()
	srv := httptest.NewServer(fakeWS(t, next, handle))
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
}

// fakeWS is fakeServerConn's handler, for a server that answers plain HTTP
// requests too.
func fakeWS(t *testing.T, next func() int, handle func(conn int, method string, params map[string]any) (any, *apronError)) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Origin") != "" {
			t.Errorf("the client sent Origin %q", req.Header.Get("Origin"))
		}
		hj := w.(http.Hijacker)
		c, rw, err := hj.Hijack()
		if err != nil {
			return
		}
		defer c.Close()
		fmt.Fprintf(rw, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", wsAccept(req.Header.Get("Sec-WebSocket-Key")))
		rw.Flush()
		ws := &wsConn{c: c, r: rw.Reader}
		conn := next()
		send := func(op byte, b []byte) { serverFrame(c, op, b) }
		send(0x1, []byte(`{"method":"server","params":{"protocol":"apron-go/10"}}`))
		first := true
		for {
			m, err := ws.Read(time.Now().Add(5 * time.Second))
			if err != nil {
				return
			}
			var f struct {
				Method string         `json:"method"`
				ID     string         `json:"id"`
				Params map[string]any `json:"params"`
			}
			if err := json.Unmarshal(m, &f); err != nil {
				t.Error(err)
				return
			}
			if first {
				send(0x9, []byte("p")) // a ping the client must answer
				first = false
			}
			send(0x1, []byte(`{"method":"user","params":{}}`))
			res, aerr := handle(conn, f.Method, f.Params)
			var out []byte
			if aerr != nil {
				out, _ = json.Marshal(map[string]any{"id": f.ID, "error": aerr})
			} else {
				out, _ = json.Marshal(map[string]any{"id": f.ID, "result": res})
			}
			// Send the reply in two fragments.
			half := len(out) / 2
			serverFrameFin(c, 0x1, out[:half], false)
			serverFrameFin(c, 0x0, out[half:], true)
		}
	}
}

func serverFrame(c net.Conn, op byte, b []byte) { serverFrameFin(c, op, b, true) }

// serverFrameFin writes an unmasked frame, as a server does.
func serverFrameFin(c net.Conn, op byte, b []byte, fin bool) {
	h := op
	if fin {
		h |= 0x80
	}
	hdr := []byte{h}
	switch n := len(b); {
	case n < 126:
		hdr = append(hdr, byte(n))
	case n <= 0xffff:
		hdr = append(hdr, 126, byte(n>>8), byte(n))
	default:
		hdr = append(hdr, 127, 0, 0, 0, 0, byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
	}
	_, _ = c.Write(append(hdr, b...)) // a test server: a failed write shows as a failed read in the client
}

func TestActorAgainstFakeServer(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	addr := fakeServer(t, func(method string, p map[string]any) (any, *apronError) {
		mu.Lock()
		calls = append(calls, method)
		mu.Unlock()
		switch method {
		case "auth":
			if p["scheme"] == "email" && p["email"] != nil {
				return map[string]any{}, nil
			}
			return map[string]any{"you": map[string]any{"user_id": "u7"}, "token": "tok"}, nil
		case "room_set":
			return map[string]any{"room_id": "r1"}, nil
		case "room_join":
			if p["user_id"] == "nobody" {
				return nil, &apronError{Code: -32602, Message: "no such user"}
			}
			return map[string]any{}, nil
		case "message":
			return map[string]any{"message_id": strings.Repeat("9", 300)}, nil // a 16-bit length
		}
		return nil, &apronError{Code: -32601, Message: "unsupported"}
	})
	a, err := connect("bob", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	if err := a.guest("Bob", ""); err != nil || a.userID != "u7" {
		t.Fatalf("guest: %v, %q", err, a.userID)
	}
	id, err := a.makeRoom("ops")
	if err != nil || id != "r1" {
		t.Fatalf("makeRoom: %q, %v", id, err)
	}
	if err := a.join("r1", ""); err != nil {
		t.Fatal(err)
	}
	if err := a.join("r1", "nobody"); err == nil || !strings.Contains(err.Error(), "no such user") {
		t.Errorf("join error: %v", err)
	}
	if err := a.post("r1", "hi"); err != nil {
		t.Fatal(err)
	}
	tok, err := a.email("me@x.test", "", func(addr string) (string, error) { return "CODE", nil })
	if err != nil || tok != "tok" {
		t.Errorf("email: %q, %v", tok, err)
	}
	if _, err := a.email("me@x.test", "", func(string) (string, error) { return "", fmt.Errorf("no code") }); err == nil {
		t.Error("a missing code is not an error")
	}
	if _, err := a.call("nonsense", nil); err == nil {
		t.Error("an error reply is not an error")
	}
	if _, err := wsDial("wss://example.test/ws", time.Second); err == nil {
		t.Error("wss is dialed")
	}
}

func TestWSHandshakeRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "no", http.StatusForbidden)
	}))
	defer srv.Close()
	if _, err := wsDial("ws"+strings.TrimPrefix(srv.URL, "http"), time.Second); err == nil || !strings.Contains(err.Error(), "403") {
		t.Errorf("err = %v", err)
	}
}

// fakeRex answers rex commands from a script of screens and records them.
type fakeRex struct {
	mu         sync.Mutex
	calls      []string
	windows    string
	blocks     string
	screens    []string // capture text, one per call; the last repeats
	html       string
	exited     bool
	exitCode   int
	exitOnKeys bool // the quit keys end the program
	newID      int
	records    []string // program_status answers, one per call; the last repeats
	size       string   // the size every pane has, as the last resize asked
	owned      string   // the size of a pane that a rex app shows: a resize changes nothing
}

func (f *fakeRex) run(args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, strings.Join(args, " "))
	switch {
	case args[0] == "window" && args[1] == "list":
		return []byte(f.windows), nil
	case args[0] == "block" && args[1] == "list":
		return []byte(f.blocks), nil
	case args[0] == "window" && args[1] == "new", args[0] == "split":
		f.newID++
		return []byte(fmt.Sprintf(`{"block_ids":["block:new%d"]}`, f.newID)), nil
	case args[0] == "send-key" && f.exitOnKeys:
		f.exited = true
		return []byte("{}"), nil
	case args[0] == "capture":
		asHTML := strings.Contains(strings.Join(args, " "), "--format=html")
		if asHTML && f.html != "" {
			return []byte(f.html), nil
		}
		s := f.screens[0]
		if len(f.screens) > 1 {
			f.screens = f.screens[1:]
		}
		if asHTML { // as rex draws it: newlines in a pre block
			s = `<div style="font-family: monospace; white-space: pre;">` + html.EscapeString(s) + "</div>"
		}
		return []byte(s), nil
	case args[0] == "block" && args[1] == "call" && args[len(args)-1] == "program_status":
		s := `{"records":[]}`
		if len(f.records) > 0 {
			s = f.records[0]
		}
		if len(f.records) > 1 {
			f.records = f.records[1:]
		}
		return []byte(s), nil
	case args[0] == "block" && args[1] == "call" && args[len(args)-2] == "resize":
		f.size = args[len(args)-1]
		return []byte("{}"), nil
	case args[0] == "block" && args[1] == "call" && args[len(args)-1] == "size":
		if f.owned != "" {
			return []byte(f.owned), nil
		}
		return []byte(f.size), nil
	case args[0] == "block" && args[1] == "call" && args[len(args)-1] == "process":
		if f.exited {
			return []byte(fmt.Sprintf(`{"last_exit":{"exit_code":%d}}`, f.exitCode)), nil
		}
		return []byte(`{"processes":[]}`), nil
	}
	return []byte("{}"), nil
}

func (f *fakeRex) saw(prefix string) []string {
	var out []string
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			out = append(out, c)
		}
	}
	return out
}

func TestRexDriverReplacesOnlyItsBlocks(t *testing.T) {
	f := &fakeRex{
		windows: `{"windows":[{"window_id":"w1","label":"other"},{"window_id":"w2","label":"handcheck"}]}`,
		blocks:  `{"blocks":[{"block_id":"b1","label":"hc server","window_id":"w2"},{"block_id":"b2","label":"shell","window_id":"w2"},{"block_id":"b3","label":"hc client 1","window_id":"w2"},{"block_id":"b4","label":"hc server","window_id":"w1"}]}`,
	}
	d := &rexDriver{r: f, session: "s", window: "handcheck"}
	if err := d.clear(); err != nil {
		t.Fatal(err)
	}
	if got := f.saw("block close"); len(got) != 1 || got[0] != "block close -s s b1 b3" {
		t.Errorf("closed: %q", got)
	}
	// The window still has another's block: the server goes beside it.
	id, err := d.startServer([]string{"srv"})
	if err != nil || id != "block:new1" {
		t.Fatalf("startServer: %q, %v", id, err)
	}
	if got := f.saw("split"); len(got) != 1 || !strings.Contains(got[0], "-b b1") || !strings.HasSuffix(got[0], "-- srv") {
		t.Errorf("split: %q", got)
	}
	if got := f.saw("block rename"); len(got) != 1 || !strings.HasSuffix(got[0], "block:new1 hc server") {
		t.Errorf("rename: %q", got)
	}
	// No window: a new one.
	f2 := &fakeRex{windows: `{"windows":[]}`, blocks: `{"blocks":[]}`}
	d2 := &rexDriver{r: f2, session: "s", window: "handcheck"}
	if err := d2.clear(); err != nil {
		t.Fatal(err)
	}
	if _, err := d2.startServer([]string{"srv"}); err != nil {
		t.Fatal(err)
	}
	if got := f2.saw("window new"); len(got) != 1 || !strings.Contains(got[0], "window new -s s handcheck") {
		t.Errorf("window new: %q", got)
	}
	if done, _, err := d2.exited("b"); err != nil || done {
		t.Errorf("exited = %v, %v", done, err)
	}
	f2.exited = true
	if done, how, _ := d2.exited("b"); !done || how != "" {
		t.Errorf("exit not seen: %v %q", done, how)
	}
	f2.exitCode = 3
	if done, how, _ := d2.exited("b"); !done || how != "exit code 3" {
		t.Errorf("exit code: %v %q", done, how)
	}
}

func newTestRunner(t *testing.T, f *fakeRex) *runner {
	dir := t.TempDir()
	c := &conf{vals: map[string][]string{
		"client-env": {"XDG_CONFIG_HOME={config}", "XDG_STATE_HOME={state}"},
		"client-run": {"{bin}"},
		"quit-keys":  {"ctrl+c"},
	}}
	return &runner{
		c: c, rex: &rexDriver{r: f, session: "s", window: "handcheck"},
		out: &strings.Builder{}, in: bufio.NewReader(strings.NewReader("\n\n\n")),
		timeout: 600 * time.Millisecond, cols: 100, rows: 30,
		dir: dir, config: filepath.Join(dir, "config"), state: filepath.Join(dir, "state"),
		client: filepath.Join(dir, "client"), serverBlock: "srv",
		panes: map[string]string{}, actors: map[string]*actor{},
		rooms: map[string]string{}, members: map[string]map[string]bool{},
	}
}

func mustParse(t *testing.T, body string) []step {
	t.Helper()
	p := write(t, t.TempDir(), "s.hc", body)
	steps, err := parseFile(p, "")
	if err != nil {
		t.Fatal(err)
	}
	return steps
}

func TestPlayChecksAndStopsAtFailure(t *testing.T) {
	f := &fakeRex{
		screens: []string{""},
		html:    `<div>1 #ops ● │ hi<br><div style="color: var(--vt-palette-1);">──── new messages</div><br>posted later</div>`,
	}
	r := newTestRunner(t, f)
	steps := mustParse(t, `check "first"
  start
  see "new messages" above "posted later" in red
  row "#ops" has "●"
  key ctrl+k enter
  type "ops"
check "second"
  see-not "posted later"
check "third"
  see "anything"
`)
	res := r.play(steps)
	if len(res) != 4 || res[1].err != nil || res[2].err == nil || res[3].ran {
		t.Fatalf("results: %+v", res)
	}
	if !strings.Contains(res[2].err.Error(), "s.hc:8") || !strings.Contains(res[2].err.Error(), "│ posted later") {
		t.Errorf("the failure names the line and shows the screen: %v", res[2].err)
	}
	start := f.saw("split")
	if len(start) != 1 || !strings.Contains(start[0], "-b srv --split right") || !strings.Contains(start[0], "/usr/bin/env XDG_CONFIG_HOME="+r.config) {
		t.Errorf("start: %q", start)
	}
	if got := f.saw("send-key"); len(got) != 1 || !strings.HasSuffix(got[0], "ctrl+k enter") {
		t.Errorf("keys: %q", got)
	}
	if got := f.saw("send "); len(got) != 1 || !strings.HasSuffix(got[0], " ops") {
		t.Errorf("type: %q", got)
	}
	var out strings.Builder
	if err := summary(&out, res); !errors.Is(err, errFailed) || !strings.Contains(out.String(), "1 passed, 1 failed, 1 not run") {
		t.Errorf("summary: %v %q", err, out.String())
	}
}

func TestNegativeChecksWaitToBeSure(t *testing.T) {
	f := &fakeRex{screens: []string{"", "x"}}
	r := newTestRunner(t, f)
	r.panes["1"] = "c1"
	begin := time.Now()
	if err := r.do(mustParse(t, `see-not "absent"`)[0]); err != nil {
		t.Fatal(err)
	}
	if time.Since(begin) < settle {
		t.Error("see-not passed before the screen settled")
	}
	// A row that is not there does not pass "lacks".
	r.timeout = 300 * time.Millisecond
	if err := r.do(mustParse(t, `row "#ops" lacks "●"`)[0]); err == nil {
		t.Error("lacks passed without the row")
	}
	f.screens = []string{"#ops ● │"}
	if err := r.do(mustParse(t, `row "#ops" lacks "●"`)[0]); err == nil {
		t.Error("lacks passed with the mark")
	}
	if err := r.do(mustParse(t, `see "x" in red`)[0]); err == nil {
		t.Error("a color check passed without the text")
	}
}

// seen TEXT holds when the screen the check began with, or one captured
// since, showed TEXT, though the screen no longer does. It gets a frame
// of its own, showing that capture. A screen gone before the check began
// doesn't count, nor one of another pane, or of a client that has quit.
func TestSeenLooksBackOverTheCheck(t *testing.T) {
	play := func(body string, screens ...string) (*runner, []result) {
		r := newTestRunner(t, &fakeRex{screens: screens})
		r.timeout, r.inputWait = 0, 100*time.Millisecond
		return r, r.play(mustParse(t, body))
	}
	r, res := play("check \"c\"\n  start\n  key x\n  key y\n  seen \"slow down\"\n", "a", "! slow down", "b")
	if err := summary(&strings.Builder{}, res); err != nil {
		t.Fatalf("a notice a later key cleared: %v", res[1].err)
	}
	fs := r.rec.frames
	if len(fs) != 4 || fs[1].Judged || !fs[3].Judged || !strings.HasPrefix(fs[3].Step, "seen") ||
		fs[3].raw["1"] != fs[1].raw["1"] || fs[3].At != fs[1].At {
		t.Errorf("frames: %+v", fs)
	}
	steps := r.checks[1].Steps
	if last := steps[len(steps)-1]; !strings.Contains(last.raw, "slow down") || last.FrameID != 4 {
		t.Errorf("the report shows frame %d: %q", last.FrameID, last.raw)
	}

	if _, res := play("check \"c\"\n  start\n  seen \"late\"\n", "a", "a", "late"); res[1].err != nil {
		t.Errorf("a text that comes while it waits: %v", res[1].err)
	}
	if _, res := play("check \"c\"\n  start\n  key x\n  seen \"slow down\"\n", "slow", "down"); res[1].err == nil {
		t.Error("a text no capture showed passed")
	}
	if _, res := play("check \"c\"\n  start\n  seen \"slow down\"\n", "a"); res[1].err == nil || !strings.Contains(res[1].err.Error(), "since the check began") {
		t.Errorf("a failure says what it looked at: %v", res[1].err)
	}
	// On the screen as the check began, with a key that redraws nothing or not.
	two := "check \"one\"\n  start\n  see \"slow down\"\ncheck \"two\"\n"
	if _, res := play(two+"  key x\n  seen \"slow down\"\n", "slow down", "slow down", "b"); res[2].err != nil {
		t.Errorf("the screen the check began with: %v", res[2].err)
	}
	if _, res := play("check \"one\"\n  start\n  key x\ncheck \"two\"\n  seen \"slow down\"\n", "slow down", "b"); res[2].err == nil {
		t.Error("a screen gone before the check began counted")
	}
	// Nor through the frame an earlier seen left.
	if _, res := play("check \"one\"\n  start\n  key x\n  seen \"slow down\"\ncheck \"two\"\n  seen \"slow down\"\n", "slow down", "b"); res[1].err != nil || res[2].err == nil {
		t.Errorf("after an earlier seen: %v, then %v", res[1].err, res[2].err)
	}
	f := &fakeRex{screens: []string{"slow down", "b"}, exitOnKeys: true}
	r = newTestRunner(t, f)
	r.timeout, r.inputWait = 0, 100*time.Millisecond
	res = r.play(mustParse(t, "check \"c\"\n  start\n  quit\n  start\n  seen \"slow down\"\n"))
	if res[1].err == nil || !strings.Contains(res[1].err.Error(), "seen") {
		t.Errorf("a client that has quit counted, or another step failed: %v", res[1].err)
	}
	// Pane 1 starts on "a", pane 2 on "slow down"; both show "b" after.
	if _, res := play("check \"c\"\n  start\n  start on 2\n  seen \"slow down\"\n", "a", "a", "slow down", "b"); res[1].err == nil {
		t.Error("another pane's capture counted")
	}
}

func TestStartQuitAndPanes(t *testing.T) {
	f := &fakeRex{screens: []string{""}}
	r := newTestRunner(t, f)
	if err := r.do(mustParse(t, "key a")[0]); err == nil || !strings.Contains(err.Error(), "not been started") {
		t.Errorf("key before start: %v", err)
	}
	if err := r.do(mustParse(t, "quit")[0]); err == nil {
		t.Error("quit before start")
	}
	start := mustParse(t, "start")[0]
	if err := r.do(start); err != nil {
		t.Fatal(err)
	}
	if err := r.do(start); err == nil || !strings.Contains(err.Error(), "quit it first") {
		t.Errorf("a second start: %v", err)
	}
	if err := r.do(mustParse(t, "start on 2")[0]); err != nil {
		t.Fatal(err)
	}
	if got := f.saw("split"); len(got) != 2 || !strings.Contains(got[1], "-b block:new1 --split below") {
		t.Errorf("pane 2 goes below pane 1: %q", got)
	}
	r.timeout = 200 * time.Millisecond
	if err := r.do(mustParse(t, "quit")[0]); err == nil || !strings.Contains(err.Error(), "did not exit") {
		t.Errorf("quit without exit: %v", err)
	}
	f.exitOnKeys = true
	if err := r.do(mustParse(t, "quit")[0]); err != nil {
		t.Fatal(err)
	}
	// Already exited: quit says so instead of passing.
	if err := r.do(mustParse(t, "quit")[0]); err == nil || !strings.Contains(err.Error(), "already exited") {
		t.Errorf("quit after exit: %v", err)
	}
	if err := r.do(start); err != nil {
		t.Fatal(err)
	}
	if got := f.saw("block close"); len(got) != 1 || !strings.HasSuffix(got[0], "block:new1") {
		t.Errorf("a restart closes the old pane: %q", got)
	}
}

// `start half-blocks` empties the variables that name the terminal, and sets
// STY, so that the client draws half-blocks as inside GNU screen; for that
// start only. The folders of the run stay as they are.
func TestStartHalfBlocks(t *testing.T) {
	f := &fakeRex{screens: []string{""}}
	r := newTestRunner(t, f)
	for _, line := range []string{"start half-blocks", "start on 2", "start half-blocks on 3"} {
		if err := r.do(mustParse(t, line)[0]); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
	}
	got := f.saw("split")
	if len(got) != 3 {
		t.Fatalf("%d panes, want 3: %q", len(got), got)
	}
	for i, want := range []bool{true, false, true} {
		if has := strings.Contains(got[i], " TERM_PROGRAM= LC_TERMINAL= TMUX= STY=half-blocks "+r.client); has != want {
			t.Errorf("pane %d: half-blocks forced = %t, want %t: %q", i+1, has, want, got[i])
		}
		if !strings.Contains(got[i], "XDG_CONFIG_HOME="+r.config+" ") {
			t.Errorf("pane %d lacks the run's config folder: %q", i+1, got[i])
		}
	}
	for _, line := range []string{"start sixel", "start half-blocks half-blocks", "quit half-blocks", "pause half-blocks"} {
		if _, err := parseFile(write(t, t.TempDir(), "s.hc", line), ""); err == nil {
			t.Errorf("%s: accepted", line)
		}
	}
}

// `size` resizes a running pane at once, and holds for the pane's later
// starts; the other panes keep the run's size.
func TestSizeStep(t *testing.T) {
	f := &fakeRex{screens: []string{""}, exitOnKeys: true}
	r := newTestRunner(t, f)
	resized := func(line string, want ...string) {
		t.Helper()
		f.calls = nil
		if err := r.do(mustParse(t, line)[0]); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		var got []string
		for _, c := range f.saw("block call") {
			if _, a, ok := strings.Cut(c, " resize "); ok {
				got = append(got, strings.Fields(c)[5]+" "+a)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: resized %q, want %q", line, got, want)
		}
	}
	resized("size 44x4") // no pane yet: for its start
	resized("start", `block:new1 {"columns":44,"rows":4}`)
	resized("start on 2", `block:new2 {"columns":100,"rows":30}`)
	resized("size 57x6 on 2", `block:new2 {"columns":57,"rows":6}`)
	resized("size 100x30", `block:new1 {"columns":100,"rows":30}`)
	resized("size 60x5", `block:new1 {"columns":60,"rows":5}`)
	resized("quit")
	resized("size 44x4") // its program has ended: for the next start
	resized("start", `block:new3 {"columns":44,"rows":4}`)
}

// A rex app that shows a pane owns its size: a step that sets one fails
// there, at once or at the pane's start, and a start without one goes on.
func TestSizeStepFailsInAPaneAnAppShows(t *testing.T) {
	f := &fakeRex{screens: []string{""}, owned: `{"columns":161,"rows":53,"owner":"client:x"}`}
	r := newTestRunner(t, f)
	if err := r.do(mustParse(t, "start")[0]); err != nil {
		t.Fatalf("a start at the run's size: %v", err)
	}
	for _, line := range []string{"size 44x4", "start on 2"} {
		if line == "start on 2" {
			if err := r.do(mustParse(t, "size 44x4 on 2")[0]); err != nil {
				t.Fatalf("a size before the start: %v", err)
			}
		}
		err := r.do(mustParse(t, line)[0])
		if err == nil || !strings.Contains(err.Error(), "is 161x53, not 44x4") || !strings.Contains(err.Error(), "rex app") {
			t.Errorf("%s: %v", line, err)
		}
	}
}

// The failure names a rex app only when one owns the pane's size.
func TestSizeStepSaysWhyItFailed(t *testing.T) {
	for _, c := range []struct{ answer, want string }{
		{`{"columns":161,"rows":53,"owner":"client:x"}`, "rex app that shows the run's window owns its size"},
		{`{"columns":100,"rows":30,"owner":null}`, "is 100x30, not 44x4, though no rex app owns its size"},
		{`{}`, "rex gave no size: {}"},
	} {
		r := newTestRunner(t, &fakeRex{screens: []string{""}, owned: c.answer})
		if err := r.do(mustParse(t, "start")[0]); err != nil {
			t.Fatal(err)
		}
		if err := r.do(mustParse(t, "size 44x4")[0]); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.answer, err, c.want)
		}
	}
}

// A `seen` after a `size` step doesn't hold on a screen of the old size,
// in the same check or the next one.
func TestSeenIgnoresScreensBeforeASize(t *testing.T) {
	for _, src := range []string{
		"check \"c\"\n  start\n  see \"tall\"\n  size 44x4\n  seen \"tall\"\n",
		"check \"b\"\n  start\n  see \"tall\"\ncheck \"c\"\n  size 44x4\n  seen \"tall\"\n",
	} {
		r := newTestRunner(t, &fakeRex{screens: []string{"tall", "tall", "tall", "short"}})
		r.inputWait = time.Second
		r.play(mustParse(t, src))
		steps := r.checks[len(r.checks)-1].Steps
		if last := steps[len(steps)-1]; last.Step != "seen tall" || last.Err == "" {
			t.Errorf("%q: the last step is %+v, want a failed seen", src, last)
		}
	}
}

// The report keeps the step, with a frame of the pane as it redrew.
func TestSizeStepIsInTheReport(t *testing.T) {
	f := &fakeRex{screens: []string{"tall", "tall", "short"}}
	r := newTestRunner(t, f)
	r.inputWait = time.Second
	r.play(mustParse(t, "check \"c\"\n  start\n  size 44x4\n  see \"short\"\n"))
	var steps, frames []string
	for _, s := range r.checks[len(r.checks)-1].Steps {
		steps = append(steps, s.Step)
	}
	for _, fr := range r.rec.frames {
		frames = append(frames, fr.Step+"="+screenText(string(fr.Panes[0].Screen)))
	}
	if got := strings.Join(steps, ","); got != "start,size 44x4,see short" {
		t.Errorf("steps: %q", got)
	}
	if got := strings.Join(frames, ","); got != "start=tall,size 44x4=short,see short=short" {
		t.Errorf("frames: %q", got)
	}
}

func TestClientEnvStaysInTheRun(t *testing.T) {
	f := &fakeRex{screens: []string{""}}
	r := newTestRunner(t, f)
	r.c.vals["client-env"] = []string{"XDG_CONFIG_HOME={config}/../../escape"}
	if err := r.checkEnv([]string{"XDG_CONFIG_HOME=/Users/me/.config"}); err == nil {
		t.Error("a home directory is accepted")
	}
	if err := r.checkEnv(r.clientEnv()); err == nil {
		t.Error("{config}/../../escape is accepted")
	}
	if err := r.checkEnv([]string{"A=" + r.dir}); err == nil {
		t.Error("the run's directory itself is accepted")
	}
	if err := r.checkEnv([]string{"A=relative/config"}); err == nil {
		t.Error("a relative path is accepted")
	}
	if err := r.checkEnv([]string{"A=" + r.dir + "/config"}); err != nil {
		t.Error(err)
	}
}

func TestSetupErrors(t *testing.T) {
	r := newTestRunner(t, &fakeRex{screens: []string{""}})
	for _, c := range []struct{ line, want string }{
		{`room ops by bob`, "no user bob"},
		{`post bob ops "x"`, "no user bob"},
	} {
		if err := r.do(mustParse(t, c.line)[0]); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.line, err)
		}
	}
	r.actors["bob"] = &actor{}
	if err := r.do(mustParse(t, `post bob ops "x"`)[0]); err == nil || !strings.Contains(err.Error(), "no room ops") {
		t.Errorf("post to a missing room: %v", err)
	}
	if err := r.doUser([]string{"bob", "guest"}); err == nil {
		t.Error("a user set up twice")
	}
	r.meKind = "guest"
	if err := r.doMe([]string{"guest"}); err == nil {
		t.Error("me set up twice")
	}
}

func TestRunFlags(t *testing.T) {
	t.Setenv("REX_BLOCK", "") // as outside rex
	var out strings.Builder
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"-session", "s", "-pr", "12a"}, "not a pull request number"},
		{[]string{"-session", "s", "-pr", "7", "-ref", "x"}, "give one"},
		{[]string{"-size", "10", "x.hc"}, "COLUMNSxROWS"},
		{[]string{"-size", "100x30x9", "x.hc"}, "COLUMNSxROWS"},
		{[]string{"-size", "44x4", "x.hc"}, "20x5 to 999x999"},
		{[]string{"-session", "", "x.hc"}, "no rex session"},
		{[]string{"-session", "s", filepath.Join(t.TempDir(), "missing.hc")}, "no such file"},
	} {
		if err := run(c.args, strings.NewReader(""), &out); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v", c.args, err)
		}
	}
	dir := t.TempDir()
	p := write(t, dir, "s.hc", "pause\n")
	if err := run([]string{"-session", "s", p}, strings.NewReader(""), &out); err == nil || !strings.Contains(err.Error(), "no handcheck.conf") {
		t.Errorf("no conf: %v", err)
	}
	mustWriteFile(t, filepath.Join(dir, "handcheck.conf"), []byte("client-run x\n"), 0o644)
	if err := run([]string{"-session", "s", p}, strings.NewReader(""), &out); err == nil || !strings.Contains(err.Error(), "is missing") {
		t.Errorf("bad conf: %v", err)
	}
}

func TestBuildServerAtCommitOnce(t *testing.T) {
	repo := t.TempDir()
	write(t, repo, "go.mod", "module example.test/srv\n\ngo 1.21\n")
	write(t, repo, "cmd/s/main.go", "package main\n\nfunc main() {}\n")
	git := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@x.test", "-c", "commit.gpgsign=false"}, args...)...)
		// Never the repository the test runs in (git rebase --exec sets GIT_DIR).
		cmd.Env = cleanGitEnv(os.Environ())
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	git("add", ".")
	git("commit", "-q", "-m", "x")
	sha := git("rev-parse", "HEAD")
	// A later change in the checkout does not reach the build.
	write(t, repo, "cmd/s/main.go", "package main\n\nthis does not compile\n")
	cache := t.TempDir()
	bin, err := buildServer(repo, sha[:12], "./cmd/s", cache)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(bin, filepath.Join(cache, sha)) {
		t.Errorf("binary at %s", bin)
	}
	if _, err := os.Stat(filepath.Join(cache, sha, "src")); !os.IsNotExist(err) {
		t.Error("the source is left behind")
	}
	again, err := buildServer(repo, sha, "./cmd/s", cache)
	if err != nil || again != bin {
		t.Errorf("second build: %s, %v", again, err)
	}
	if _, err := buildServer(repo, "0123456789abcdef", "./cmd/s", cache); err == nil || !strings.Contains(err.Error(), "fetch it") {
		t.Errorf("unknown commit: %v", err)
	}
	if _, err := buildServer(repo, "HEAD~1;rm", "./cmd/s", cache); err == nil {
		t.Error("a non-hash commit is accepted")
	}
	if _, err := buildClient(repo, "./cmd/s", t.TempDir()); err == nil || !strings.Contains(err.Error(), "go build") {
		t.Errorf("a client that does not compile: %v", err)
	}
}

func TestRoomsAndPostsAgainstFakeServer(t *testing.T) {
	var mu sync.Mutex
	var log []string
	addr := fakeServer(t, func(method string, p map[string]any) (any, *apronError) {
		mu.Lock()
		defer mu.Unlock()
		b, _ := json.Marshal(p)
		log = append(log, method+" "+string(b))
		switch method {
		case "auth":
			return map[string]any{"you": map[string]any{"user_id": "u-" + fmt.Sprint(p["name"])}}, nil
		case "room_set":
			return map[string]any{"room_id": "r-" + fmt.Sprint(p["title"])}, nil
		}
		return map[string]any{}, nil
	})
	r := newTestRunner(t, &fakeRex{screens: []string{""}})
	r.address = addr
	for _, line := range []string{
		"user bob guest Bob", "user carol guest", `room ops by bob with carol say "hi"`,
		`post carol ops "from carol"`, `room lounge by bob`, `post carol lounge "joins first"`,
		`post bob ops "hey carol" mention carol`,
	} {
		if err := r.do(mustParse(t, line)[0]); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
	}
	defer r.closeActors()
	want := []string{
		`auth {"name":"Bob","scheme":"guest"}`, `auth {"name":"carol","scheme":"guest"}`,
		`room_set {"title":"ops"}`, `room_join {"room_id":"r-ops","user_id":"u-carol"}`,
		`message {"body":{"text":"hi"},"room_id":"r-ops"}`, `message {"body":{"text":"from carol"},"room_id":"r-ops"}`,
		`room_set {"title":"lounge"}`, `room_join {"room_id":"r-lounge"}`, `message {"body":{"text":"joins first"},"room_id":"r-lounge"}`,
		`message {"body":{"mentions":["u-carol"],"text":"hey carol"},"room_id":"r-ops"}`,
	}
	if strings.Join(log, "\n") != strings.Join(want, "\n") {
		t.Errorf("requests:\n%s\nwant\n%s", strings.Join(log, "\n"), strings.Join(want, "\n"))
	}
	for _, c := range []struct{ line, want string }{
		{`room ops by bob`, "already made"},
		{`room x by bob with me`, "needs `me email"},
		{`room y by bob with dave`, "no user dave"},
		{`post bob ops "x" mention me`, "needs `me email"},
		{`post bob ops "x" mention dave`, "no user dave"},
	} {
		if err := r.do(mustParse(t, c.line)[0]); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.line, err)
		}
	}
	r.meID = "u-me"
	if err := r.do(mustParse(t, `room z by bob with me`)[0]); err != nil {
		t.Fatal(err)
	}
	if last := log[len(log)-1]; last != `room_join {"room_id":"r-z","user_id":"u-me"}` {
		t.Errorf("with me: %s", last)
	}
}

func TestCodeForWaitsForANewLine(t *testing.T) {
	r := newTestRunner(t, &fakeRex{screens: []string{""}})
	r.c.vals["code-match"] = []string{"sign-in code", "code="}
	r.logPath = filepath.Join(r.dir, "log")
	mustWriteFile(t, r.logPath, []byte(`msg="sign-in code" to=a@x.test code=OLD`+"\n"), 0o600)
	get := r.codeFor()
	go func() {
		time.Sleep(200 * time.Millisecond)
		f, _ := os.OpenFile(r.logPath, os.O_APPEND|os.O_WRONLY, 0)
		if _, err := f.WriteString(`msg="sign-in code" to=a@x.test code=NEW` + "\n"); err != nil {
			t.Error(err)
		}
		f.Close()
	}()
	if c, err := get("a@x.test"); err != nil || c != "NEW" {
		t.Errorf("code = %q, %v", c, err)
	}
}

func TestQuitReportsAFailedExit(t *testing.T) {
	f := &fakeRex{screens: []string{""}, exitOnKeys: true, exitCode: 2}
	r := newTestRunner(t, f)
	r.panes["1"] = "c1"
	if err := r.do(mustParse(t, "quit")[0]); err == nil || !strings.Contains(err.Error(), "exit code 2") {
		t.Errorf("quit: %v", err)
	}
}

func TestRexArgumentsAfterDashes(t *testing.T) {
	f := &fakeRex{screens: []string{""}}
	r := newTestRunner(t, f)
	r.panes["1"] = "c1"
	for _, line := range []string{`type "-1 --help"`, `key -x`} {
		if err := r.do(mustParse(t, line)[0]); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.saw("send "); len(got) != 1 || got[0] != "send -s s -b c1 -- -1 --help" {
		t.Errorf("send: %q", got)
	}
	if got := f.saw("send-key"); len(got) != 1 || got[0] != "send-key -s s -b c1 -- -x" {
		t.Errorf("send-key: %q", got)
	}
}

// rex reads a key name without its case, so a capital letter alone would
// arrive as the small one: the runner presses it with shift.
func TestKeyCapitalLetterIsShifted(t *testing.T) {
	for _, c := range []struct{ line, want string }{
		{"key L", "shift+l"},
		{"key A Z", "shift+a shift+z"},
		{"key G v", "shift+g v"},
		// Everything else goes to rex as written.
		{"key l", "l"},
		{"key shift+l shift+L", "shift+l shift+L"},
		{"key ctrl+K alt+L", "ctrl+K alt+L"},
		{"key enter F5 [KeyQ] 1 É", "enter F5 [KeyQ] 1 É"},
	} {
		f := &fakeRex{screens: []string{""}}
		r := newTestRunner(t, f)
		r.panes["1"] = "c1"
		s := mustParse(t, c.line)[0]
		written := strings.Join(s.args, " ")
		if err := r.do(s); err != nil {
			t.Fatalf("%s: %v", c.line, err)
		}
		if got, want := f.saw("send-key"), "send-key -s s -b c1 -- "+c.want; len(got) != 1 || got[0] != want {
			t.Errorf("%s: sent %q, want %q", c.line, got, want)
		}
		if got := strings.Join(s.args, " "); got != written {
			t.Errorf("%s: the step's own keys became %q", c.line, got)
		}
	}
}

func TestQuitKeysCapitalLetterIsShifted(t *testing.T) {
	f := &fakeRex{screens: []string{""}, exitOnKeys: true}
	r := newTestRunner(t, f)
	r.panes["1"] = "c1"
	r.c.vals["quit-keys"] = []string{"Q"}
	if err := r.do(mustParse(t, "quit")[0]); err != nil {
		t.Fatal(err)
	}
	if got := f.saw("send-key"); len(got) != 1 || !strings.HasSuffix(got[0], " -- shift+q") {
		t.Errorf("quit keys: %q", got)
	}
}

func TestAboveMatchesAnyPair(t *testing.T) {
	f := &fakeRex{screens: []string{"posted later (in the sidebar)\nnew messages\nposted later"}}
	r := newTestRunner(t, f)
	r.panes["1"] = "c1"
	if err := r.do(mustParse(t, `see "new messages" above "posted later"`)[0]); err != nil {
		t.Error(err)
	}
	r.timeout = 200 * time.Millisecond
	if err := r.do(mustParse(t, `see "posted later" above "posted later (in"`)[0]); err == nil {
		t.Error("a line is above itself")
	}
}

func TestDoMeRefusesAnEnvOutsideTheRun(t *testing.T) {
	r := newTestRunner(t, &fakeRex{screens: []string{""}})
	r.c.vals["client-env"] = []string{"XDG_CONFIG_HOME={config}/../..", "XDG_STATE_HOME={state}"}
	r.c.vals["login-guest"] = []string{"/bin/false"}
	if err := r.doMe([]string{"guest"}); err == nil || !strings.Contains(err.Error(), "outside the run") {
		t.Errorf("doMe: %v", err)
	}
}

func TestActorAnswersPingsWhileIdle(t *testing.T) {
	ponged := make(chan bool, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		c, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer c.Close()
		fmt.Fprintf(rw, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", wsAccept(req.Header.Get("Sec-WebSocket-Key")))
		rw.Flush()
		ws := &wsConn{c: c, r: rw.Reader}
		serverFrame(c, 0x1, []byte(`{"method":"server","params":{}}`))
		// The actor makes no call: its pong must come on its own.
		time.Sleep(100 * time.Millisecond)
		serverFrame(c, 0x9, []byte("are you there"))
		if err := c.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
			t.Error(err)
			return
		}
		_, op, payload, err := ws.readFrame()
		ponged <- err == nil && op == 0xA && string(payload) == "are you there"
		// Then a call still works.
		m, err := ws.Read(time.Now().Add(2 * time.Second))
		if err != nil {
			return
		}
		var f struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(m, &f); err != nil {
			t.Error(err)
			return
		}
		serverFrame(c, 0x1, []byte(`{"id":"`+f.ID+`","result":{"room_id":"r"}}`))
		time.Sleep(200 * time.Millisecond)
	}))
	defer srv.Close()
	a, err := connect("bob", "ws"+strings.TrimPrefix(srv.URL, "http"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	if !<-ponged {
		t.Fatal("no pong to a ping while idle")
	}
	if id, err := a.makeRoom("x"); err != nil || id != "r" {
		t.Errorf("call after the ping: %q, %v", id, err)
	}
}

func TestCallAfterTheServerCloses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		c, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer c.Close()
		fmt.Fprintf(rw, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", wsAccept(req.Header.Get("Sec-WebSocket-Key")))
		rw.Flush()
		serverFrame(c, 0x1, []byte(`{"method":"server","params":{}}`))
		serverFrame(c, 0x8, []byte{0x03, 0xe8})
		time.Sleep(300 * time.Millisecond)
	}))
	defer srv.Close()
	a, err := connect("bob", "ws"+strings.TrimPrefix(srv.URL, "http"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	time.Sleep(100 * time.Millisecond)
	begin := time.Now()
	if _, err := a.makeRoom("x"); err == nil {
		t.Fatal("a call on a closed connection worked")
	}
	if d := time.Since(begin); d > 2*time.Second {
		t.Errorf("the call waited %s for a closed connection", d)
	}
}

func TestCheckEnvRefusesAPathList(t *testing.T) {
	r := newTestRunner(t, &fakeRex{screens: []string{""}})
	if err := r.checkEnv([]string{"XDG_CONFIG_DIRS=" + r.config + string(filepath.ListSeparator) + "/etc/xdg"}); err == nil || !strings.Contains(err.Error(), "list of paths") {
		t.Errorf("checkEnv: %v", err)
	}
}

// A run from a git hook or `git rebase --exec` inherits GIT_DIR and its
// kind: the server build must still read the server's repository, and
// never the repository that started it.
func TestBuildServerIgnoresGitEnv(t *testing.T) {
	repo := t.TempDir()
	write(t, repo, "go.mod", "module example.test/srv\n\ngo 1.21\n")
	write(t, repo, "cmd/s/main.go", "package main\n\nfunc main() {}\n")
	git := func(dir string, args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@x.test", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = cleanGitEnv(os.Environ())
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git(repo, "init", "-q")
	git(repo, "add", ".")
	git(repo, "commit", "-q", "-m", "x")
	sha := git(repo, "rev-parse", "HEAD")
	decoy := t.TempDir()
	git(decoy, "init", "-q")
	t.Setenv("GIT_DIR", filepath.Join(decoy, ".git"))
	t.Setenv("GIT_WORK_TREE", decoy)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(decoy, ".git", "index"))
	if _, err := buildServer(repo, sha, "./cmd/s", t.TempDir()); err != nil {
		t.Fatalf("with GIT_DIR set: %v", err)
	}
}

// A check that fails before it looks at a screen shows none, not the
// screen of the check before.
func TestReportShowsNoStaleScreen(t *testing.T) {
	f := &fakeRex{screens: []string{"pane one"}}
	r := newTestRunner(t, f)
	r.play(mustParse(t, "check \"c\"\n  start\n  see \"pane one\"\n  see \"x\" on 2\n"))
	steps := r.checks[1].Steps
	if len(steps) != 3 || steps[1].Screen == "" {
		t.Fatalf("steps: %+v", steps)
	}
	if steps[2].Err == "" || steps[2].Screen != "" {
		t.Errorf("the failed step on pane 2: %+v", steps[2])
	}
}

func TestWriteRefusesAnOversizedMessage(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	w := &wsConn{c: a}
	if err := w.Write(make([]byte, maxMessage+1)); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("Write: %v", err)
	}
}

// -ref builds the client from a branch of its repository, as committed:
// no worktree, and the checkout's own changes do not count.
func TestBuildClientAtRef(t *testing.T) {
	repo := t.TempDir()
	write(t, repo, "go.mod", "module example.test/cli\n\ngo 1.21\n")
	write(t, repo, "cmd/c/main.go", "package main\n\nfunc main() {}\n")
	git := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@x.test", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = cleanGitEnv(os.Environ())
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", "-b", "main")
	git("add", ".")
	git("commit", "-q", "-m", "x")
	git("branch", "m2/state")
	write(t, repo, "cmd/c/main.go", "package main\n\nthis does not compile\n")
	cache := t.TempDir()
	bin, sha, err := buildClientAt(repo, "m2/state", "./cmd/c", cache)
	if err != nil {
		t.Fatal(err)
	}
	if sha != git("rev-parse", "m2/state") || !strings.HasPrefix(bin, filepath.Join(cache, sha)) {
		t.Errorf("built %s at %s", bin, sha)
	}
	for _, bad := range []string{"-x", "--output=/tmp/x", "a b", ""} {
		if _, _, err := buildClientAt(repo, bad, "./cmd/c", cache); err == nil || !strings.Contains(err.Error(), "not a branch") {
			t.Errorf("ref %q: %v", bad, err)
		}
	}
	if _, _, err := buildClientAt(repo, "no/such", "./cmd/c", cache); err == nil || !strings.Contains(err.Error(), "fetch") {
		t.Errorf("unknown ref: %v", err)
	}
}

func TestBuildCacheKeyedByPackage(t *testing.T) {
	repo := t.TempDir()
	write(t, repo, "go.mod", "module example.test/m\n\ngo 1.21\n")
	write(t, repo, "cmd/a/main.go", "package main\n\nfunc main() {}\n")
	write(t, repo, "cmd/b/main.go", "package main\n\nfunc main() { println() }\n")
	cmd := exec.Command("sh", "-c", "git init -q && git add . && git -c user.name=t -c user.email=t@x.test -c commit.gpgsign=false commit -q -m x")
	cmd.Dir, cmd.Env = repo, cleanGitEnv(os.Environ())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	cache := t.TempDir()
	a, _, err := buildClientAt(repo, "HEAD", "./cmd/a", cache)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := buildClientAt(repo, "HEAD", "./cmd/b", cache)
	if err != nil || a == b {
		t.Errorf("two packages, one binary: %s %s %v", a, b, err)
	}
}

func TestSessionFromRexBlock(t *testing.T) {
	// Rex sets REX_BLOCK in its terminals, not REX_SESSION (since its
	// 0.1.0-preview.23); a block's ID names its session.
	var out strings.Builder
	missing := filepath.Join(t.TempDir(), "missing.hc")
	t.Setenv("REX_SESSION", "")
	t.Setenv("REX_BLOCK", "block:01a2")
	if err := run([]string{missing}, strings.NewReader(""), &out); err == nil || !strings.Contains(err.Error(), "no such file") {
		t.Errorf("with REX_BLOCK: %v", err)
	}
	t.Setenv("REX_BLOCK", "")
	if err := run([]string{missing}, strings.NewReader(""), &out); err == nil || !strings.Contains(err.Error(), "no rex session") || !strings.Contains(err.Error(), "REX_BLOCK") {
		t.Errorf("without REX_BLOCK: %v", err)
	}
}

func TestSessionDefaultsToRexBlock(t *testing.T) {
	t.Setenv("REX_BLOCK", "block:01a2")
	if got := sessionOr(""); got != "block:01a2" {
		t.Errorf("no -session: %q", got)
	}
	if got := sessionOr("session:9"); got != "session:9" {
		t.Errorf("-session given: %q", got)
	}
}

func TestDriverResolvesABlockToItsSession(t *testing.T) {
	// A block's session is read once, so a run keeps it if the block
	// closes or moves.
	f := &fakeRex{
		windows: `{"session_id":"session:9","windows":[{"window_id":"w2","label":"handcheck"}]}`,
		blocks:  `{"blocks":[]}`,
		html:    "x",
	}
	d := &rexDriver{r: f, session: "block:01a2", window: "handcheck"}
	if err := d.clear(); err != nil {
		t.Fatal(err)
	}
	if _, err := d.capture("b", true); err != nil {
		t.Fatal(err)
	}
	if d.session != "session:9" {
		t.Errorf("session %q", d.session)
	}
	for _, c := range f.calls[1:] {
		if strings.Contains(c, "block:01a2") {
			t.Errorf("a later call still names the block: %s", c)
		}
	}
}

// status checks apron-tui's record in the terminal (OSC 7501): done, from
// apron-tui, with the message; none waits to be sure, as see-not does;
// another program's record does not count.
func TestStatusChecks(t *testing.T) {
	rec := func(id, state, app, msg string) string {
		return `{"records":[{"id":"` + id + `","state":"` + state + `","app":"` + app + `","msg":"` + msg + `","owner":{"pid":1}}]}`
	}
	f := &fakeRex{screens: []string{"x"}, records: []string{
		`{"records":[]}`,
		rec("unread", "done", "apron-tui", "2 mentions"),
		rec("unread", "done", "apron-tui", "2 mentions"),
		rec("build", "done", "cargo", "built"),
	}}
	r := newTestRunner(t, f)
	r.panes["1"] = "c1"
	steps := mustParse(t, `check "shown"
  status "2 mentions"
check "gone"
  status none
check "wrong"
  status "3 mentions"
`)
	res := r.play(steps)
	if len(res) != 4 || res[1].err != nil || res[2].err != nil || res[3].err == nil {
		t.Fatalf("results: %+v", res)
	}
	if !strings.Contains(res[3].err.Error(), `"app":"cargo"`) {
		t.Errorf("the failure shows the records: %v", res[3].err)
	}
	if got := f.saw("block call -s"); len(got) == 0 || !strings.Contains(got[0], "-b c1 program_status") {
		t.Errorf("calls: %q", got)
	}
	if _, err := parseFile(write(t, t.TempDir(), "s.hc", "status\n"), ""); err == nil {
		t.Error("status without TEXT parsed")
	}
}

// meServer is a fake server for the client's email account and guest
// users: it logs each request with the connection it came on (c1, c2,
// ...), so a test sees which actor sent it, and writes each sign-in
// code it sends to serverLog.
func meServer(t *testing.T, serverLog string) (addr string, log func() []string) {
	t.Helper()
	var mu sync.Mutex
	var lines []string
	conns := 0
	addr = fakeServerConn(t, func() int { mu.Lock(); defer mu.Unlock(); conns++; return conns },
		func(conn int, method string, p map[string]any) (any, *apronError) {
			mu.Lock()
			defer mu.Unlock()
			b, _ := json.Marshal(p)
			lines = append(lines, fmt.Sprintf("c%d %s %s", conn, method, b))
			switch {
			case method == "auth" && p["email"] != nil:
				f, err := os.OpenFile(serverLog, os.O_APPEND|os.O_WRONLY, 0)
				if err != nil {
					return nil, &apronError{Code: -32603, Message: err.Error()}
				}
				defer f.Close()
				fmt.Fprintf(f, "msg=\"sign-in code\" to=%s code=C1\n", p["email"])
				return map[string]any{}, nil
			case method == "auth" && p["token"] != nil:
				return map[string]any{"you": map[string]any{"user_id": "u-me"}, "token": "tok"}, nil
			case method == "auth":
				return map[string]any{"you": map[string]any{"user_id": "u-" + fmt.Sprint(p["name"])}}, nil
			case method == "room_set":
				return map[string]any{"room_id": "r-" + fmt.Sprint(p["title"])}, nil
			}
			return map[string]any{}, nil
		})
	return addr, func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(lines) }
}

// meRunner is a test runner against a meServer, with a login-token
// command that reads the token and stores nothing.
func meRunner(t *testing.T) (*runner, func() []string) {
	t.Helper()
	r := newTestRunner(t, &fakeRex{screens: []string{""}})
	r.c.vals["code-match"] = []string{"sign-in code", "code="}
	r.c.vals["login-token"] = []string{"/bin/sh", "-c", "cat >/dev/null"}
	r.c.vals["login-guest"] = []string{"/bin/sh", "-c", "true"}
	r.logPath = filepath.Join(r.dir, "server.log")
	mustWriteFile(t, r.logPath, nil, 0o600)
	var log func() []string
	r.address, log = meServer(t, r.logPath)
	t.Cleanup(r.closeActors)
	return r, log
}

// `post me` posts with the connection `me email` signed in on: one
// sign-in for the client's account, however many posts.
func TestPostAsMe(t *testing.T) {
	r, log := meRunner(t)
	for _, line := range []string{
		"me email me@hc.test", "user bob guest Bob", `room ops by bob with me`,
		`post me ops "from my phone"`, `room lounge by bob`, `post me lounge "joins first"`,
		`post me ops "hi bob" mention bob`, `post me ops "note to self" mention me`,
	} {
		if err := r.do(mustParse(t, line)[0]); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
	}
	want := []string{
		`c1 auth {"email":"me@hc.test","scheme":"email"}`,
		`c1 auth {"scheme":"email","token":"C1"}`,
		`c2 auth {"name":"Bob","scheme":"guest"}`,
		`c2 room_set {"title":"ops"}`, `c2 room_join {"room_id":"r-ops","user_id":"u-me"}`,
		`c1 message {"body":{"text":"from my phone"},"room_id":"r-ops"}`,
		`c2 room_set {"title":"lounge"}`, `c1 room_join {"room_id":"r-lounge"}`,
		`c1 message {"body":{"text":"joins first"},"room_id":"r-lounge"}`,
		`c1 message {"body":{"mentions":["u-Bob"],"text":"hi bob"},"room_id":"r-ops"}`,
		`c1 message {"body":{"mentions":["u-me"],"text":"note to self"},"room_id":"r-ops"}`,
	}
	if got := log(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("requests:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// `read me` reads with the connection `me email` signed in on, up to the
// newest message or the one named; the newest record of a room may be no
// message (a leave), so the id comes from its messages. An unknown text
// and an empty room fail the step.
func TestReadAsMe(t *testing.T) {
	var mu sync.Mutex
	var reads []string
	addr := fakeServer(t, func(method string, p map[string]any) (any, *apronError) {
		mu.Lock()
		defer mu.Unlock()
		switch method {
		case "history":
			if p["room_id"] == "r-empty" {
				return map[string]any{}, nil
			}
			msg := func(id, text string) any {
				return map[string]any{"message_id": id, "body": map[string]any{"text": text}}
			}
			return map[string]any{"latest_log_id": "9", "messages": []any{msg("1", "one"), msg("2", "two"), msg("3", "one"), msg("4", "last")}}, nil
		case "activity":
			reads = append(reads, fmt.Sprint(p["room_id"], " ", p["read_message_id"]))
		}
		return map[string]any{}, nil
	})
	r := newTestRunner(t, &fakeRex{screens: []string{""}})
	r.address = addr
	if err := r.do(mustParse(t, "read me ops")[0]); err == nil || !strings.Contains(err.Error(), "needs `me email") {
		t.Errorf("without me: %v", err)
	}
	a, err := connect("me", addr)
	if err != nil {
		t.Fatal(err)
	}
	r.actors["me"], r.meID = a, "u-me"
	defer r.closeActors()
	r.rooms["ops"], r.rooms["empty"] = "r-ops", "r-empty"
	for _, c := range []struct{ line, want string }{
		{"read me ops", ""},
		{`read me ops to "two"`, ""},
		{`read me ops to "one"`, ""},
		{`read me ops to "three"`, `no message "three"`},
		{"read me empty", "no message to read"},
		{"read me lounge", "no room lounge"},
	} {
		err := r.do(mustParse(t, c.line)[0])
		if (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.line, err, c.want)
		}
	}
	if got := strings.Join(reads, ", "); got != "r-ops 4, r-ops 2, r-ops 3" {
		t.Errorf("reads: %s", got)
	}
}

// `cursor me` waits for the account's own read position to come to the
// runner's connection; another user's or another room's is not it, and one
// that moves on within settle fails the step.
func TestCursorStep(t *testing.T) {
	addr := fakeServer(t, func(string, map[string]any) (any, *apronError) {
		msg := func(id, text string) any {
			return map[string]any{"message_id": id, "body": map[string]any{"text": text}}
		}
		return map[string]any{"messages": []any{msg("1", "one"), msg("2", "two")}}, nil
	})
	r := newTestRunner(t, &fakeRex{screens: []string{""}})
	r.address = addr
	a, err := connect("me", addr)
	if err != nil {
		t.Fatal(err)
	}
	a.userID = "u-me"
	r.actors["me"], r.meID = a, "u-me"
	defer r.closeActors()
	r.rooms["ops"] = "r-ops"
	got := func(user, room, id string) {
		a.noteCursor(fmt.Appendf(nil, `{"method":"activity","params":{"room_id":%q,"from":{"user_id":%q},"read_message_id":%q}}`, room, user, id))
	}
	step := func(line, want string) {
		t.Helper()
		err := r.do(mustParse(t, line)[0])
		if (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", line, err, want)
		}
	}
	got("u-bob", "r-ops", "2")
	got("u-me", "r-other", "2")
	a.noteCursor([]byte(`{"method":"activity","params":{"room_id":"r-ops","from":{"user_id":"u-me"},"typing":8}}`))
	step("cursor me ops none", "")
	step(`cursor me ops at "two"`, `want "2"`)
	time.AfterFunc(200*time.Millisecond, func() { got("u-me", "r-ops", "1") })
	step(`cursor me ops at "one"`, "")
	step("cursor me ops none", `is "1"`)
	time.AfterFunc(200*time.Millisecond, func() { got("u-me", "r-ops", "2") })
	step(`cursor me ops at "one"`, `is "2"`)
	step(`cursor me ops at "three"`, `no message "three"`)
	step("cursor me lounge none", "no room lounge")
	// A connection that is gone receives nothing: that is not none.
	r.rooms["other"] = "r-quiet"
	step("cursor me other none", "")
	a.close()
	step("cursor me other none", "connection")
}

// `typing` sends one activity with the seconds (8 without a number, 0 to
// stop) on the user's own connection, joining nothing, and returns once
// the server has answered a call after it. A user or a room the scenario
// has not set up fails the step, and so does a connection that is gone.
func TestTypingStep(t *testing.T) {
	r, log := meRunner(t)
	for _, line := range []string{"me email me@hc.test", "user bob guest Bob", "user cy guest Cy", "room ops by bob"} {
		if err := r.do(mustParse(t, line)[0]); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
	}
	setup := len(log())
	for _, c := range []struct{ line, want string }{
		{"typing bob ops", ""},
		{"typing bob ops 3", ""},
		{"typing cy ops 0", ""},
		{"typing me ops 30", ""},
		{"typing dan ops", "no user dan"},
		{"typing bob lounge", "no room lounge"},
	} {
		err := r.do(mustParse(t, c.line)[0])
		if (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.line, err, c.want)
		}
	}
	const after = ` history {"limit":1,"room_id":"r-ops"}`
	want := []string{
		`c2 activity {"room_id":"r-ops","typing":8}`, `c2` + after,
		`c2 activity {"room_id":"r-ops","typing":3}`, `c2` + after,
		`c3 activity {"room_id":"r-ops","typing":0}`, `c3` + after,
		`c1 activity {"room_id":"r-ops","typing":30}`, `c1` + after,
	}
	if got := log()[setup:]; !slices.Equal(got, want) {
		t.Errorf("requests:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	r.actors["bob"].close()
	if err := r.do(mustParse(t, "typing bob ops")[0]); err == nil {
		t.Error("typing on a closed connection passed")
	}
}

// `room … by me` makes the room with the client's account, which is in
// it then: a `post me` there joins nothing.
func TestRoomByMe(t *testing.T) {
	r, log := meRunner(t)
	for _, line := range []string{"me email me@hc.test", `room mine by me say "first"`, `post me mine "second"`} {
		if err := r.do(mustParse(t, line)[0]); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
	}
	want := []string{
		`c1 room_set {"title":"mine"}`,
		`c1 message {"body":{"text":"first"},"room_id":"r-mine"}`,
		`c1 message {"body":{"text":"second"},"room_id":"r-mine"}`,
	}
	if got := log()[2:]; strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("requests:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// `post ... link ROOM TEXT` ends the text with an Apron link to the newest
// message that says exactly TEXT, of anyone's, in a room USER need not be
// in and doesn't join. A message counts by its text now, and only while it
// is in the room. The ids are escaped as a client writes them (spec
// A.4). When there is no such message or room, nothing is posted.
func TestPostLink(t *testing.T) {
	var mu sync.Mutex
	var posts, joins []string
	addr := fakeServer(t, func(method string, p map[string]any) (any, *apronError) {
		mu.Lock()
		defer mu.Unlock()
		switch method {
		case "history":
			msg := func(id, text string) any {
				return map[string]any{"message_id": id, "body": map[string]any{"text": text}}
			}
			switch p["room_id"] {
			case "r-ops":
				return map[string]any{"messages": []any{msg("1", "deploy"), msg("2", "deploy"), msg("3", "deploy at noon")}}, nil
			case "r:a/b &c":
				return map[string]any{"messages": []any{msg("m#1+=%3A", "odd")}}, nil
			case "r-edits": // an edit or a move is a new record: the old one stays
				moved := msg("7", "moved").(map[string]any)
				moved["room_id"] = "r-ops"
				back := msg("8", "back").(map[string]any)
				back["room_id"] = "r-edits"
				return map[string]any{"messages": []any{
					msg("5", "deploy"), msg("6", "deploy"), msg("7", "moved"),
					msg("6", "cancelled"), moved, back,
				}}, nil
			case "r-secret":
				return nil, &apronError{Code: -32003, Message: "not yours to read"}
			}
			return map[string]any{}, nil
		case "message":
			b, _ := json.Marshal(p["body"].(map[string]any)["mentions"])
			posts = append(posts, fmt.Sprintf("%s %s %s", p["room_id"], p["body"].(map[string]any)["text"], b))
		case "room_join":
			joins = append(joins, fmt.Sprint(p["room_id"]))
		}
		return map[string]any{}, nil
	})
	r := newTestRunner(t, &fakeRex{screens: []string{""}})
	r.address = addr
	defer r.closeActors()
	for _, name := range []string{"me", "bob"} {
		a, err := connect(name, addr)
		if err != nil {
			t.Fatal(err)
		}
		a.userID = "u-" + name
		r.actors[name] = a
	}
	r.meID = "u-me"
	for title, id := range map[string]string{"design": "r-design", "ops": "r-ops", "odd": "r:a/b &c", "edits": "r-edits", "secret": "r-secret"} {
		r.rooms[title], r.members[id] = id, map[string]bool{}
	}
	const link = "https://link.apron.chat/#room="
	for _, c := range []struct{ line, post, err string }{
		{`post bob design "see" link ops "deploy at noon"`, "r-design see " + link + "r-ops&message=3 null", ""},
		{`post bob design "see" link ops "deploy"`, "r-design see " + link + "r-ops&message=2 null", ""},
		{`post me design "" link ops "deploy"`, "r-design " + link + "r-ops&message=2 null", ""},
		{`post bob design "hi" link ops "deploy" mention me bob`, "r-design hi " + link + `r-ops&message=2 ["u-me","u-bob"]`, ""},
		{`post bob design "see" link odd "odd"`, "r-design see " + link + "r:a/b+%26c&message=m%231%2B%3D%253A null", ""},
		{`post bob design "see" link edits "deploy"`, "r-design see " + link + "r-edits&message=5 null", ""},
		{`post bob design "see" link edits "cancelled"`, "r-design see " + link + "r-edits&message=6 null", ""},
		{`post bob design "see" link edits "back"`, "r-design see " + link + "r-edits&message=8 null", ""},
		{`post bob design "see" link edits "moved"`, "", `no message "moved"`},
		{`post bob design "see" link ops "deploy at"`, "", `no message "deploy at"`},
		{`post bob design "see" link lounge "x"`, "", "no room lounge"},
		{`post bob design "see" link secret "x"`, "", "not yours to read"},
	} {
		mu.Lock()
		posts = nil
		mu.Unlock()
		err := r.do(mustParse(t, c.line)[0])
		if (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
			t.Errorf("%s: %v, want %q", c.line, err, c.err)
		}
		mu.Lock()
		if got := strings.Join(posts, "\n"); got != c.post {
			t.Errorf("%s: posted %q, want %q", c.line, got, c.post)
		}
		mu.Unlock()
	}
	mu.Lock()
	defer mu.Unlock()
	if got := strings.Join(joins, " "); got != "r-design r-design" {
		t.Errorf("rooms joined: %s, want r-design for each user", got)
	}
}

// `post me` needs the client's account signed in by email: a guest
// account is signed in by the client itself, and none at all is a typo.
func TestPostMeNeedsMeEmail(t *testing.T) {
	for _, c := range []struct {
		setup []string
		guest bool
	}{
		{[]string{"user bob guest", "room ops by bob"}, false},
		{[]string{"me guest", "user bob guest", "room ops by bob"}, true},
	} {
		r, _ := meRunner(t)
		for _, line := range c.setup {
			if err := r.do(mustParse(t, line)[0]); err != nil {
				t.Fatalf("%s: %v", line, err)
			}
		}
		for _, line := range []string{`post me ops "x"`, `room x by me`} {
			err := r.do(mustParse(t, line)[0])
			if err == nil || !strings.Contains(err.Error(), "needs `me email") {
				t.Errorf("%v, %s: %v", c.setup, line, err)
			} else if strings.Contains(err.Error(), "guest") != c.guest {
				t.Errorf("%v, %s: %v (names a guest account: want %v)", c.setup, line, err, c.guest)
			}
		}
	}
}

// A `me email` whose token can't be stored leaves no me: no actor and
// no user id, and a later `post me` says it needs `me email`.
func TestMeEmailStoreFailsLeavesNoMe(t *testing.T) {
	r, _ := meRunner(t)
	r.c.vals["login-token"] = []string{"/bin/sh", "-c", "cat >/dev/null; exit 1"}
	if err := r.do(mustParse(t, "me email me@hc.test")[0]); err == nil || !strings.Contains(err.Error(), "storing the account") {
		t.Fatalf("me email: %v", err)
	}
	if r.actors["me"] != nil || r.meID != "" {
		t.Errorf("me left behind: actor %v, id %q", r.actors["me"], r.meID)
	}
	for _, line := range []string{"user bob guest", "room ops by bob"} {
		if err := r.do(mustParse(t, line)[0]); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
	}
	if err := r.do(mustParse(t, `post me ops "x"`)[0]); err == nil || !strings.Contains(err.Error(), "needs `me email") {
		t.Errorf("post me: %v", err)
	}
}

// `servers-entry` appends a [[server]] table to the run's servers.toml
// in step order, after what login wrote, with `"` and `\` escaped, the
// file kept at mode 0600 (handcheck/README.md, the `servers-entry` row).
func TestServersEntryAppendsInStepOrder(t *testing.T) {
	r := newTestRunner(t, &fakeRex{screens: []string{""}})
	r.c.vals["servers-file"] = []string{"{config}/c/servers.toml"}
	path := filepath.Join(r.config, "c", "servers.toml")
	for _, s := range mustParse(t, `servers-entry "https://x.example/ws?key=s"
servers-entry ""
servers-entry "a\"b\\c"
`) {
		if err := r.do(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	// What login writes next keeps the entries above and adds its own;
	// one written before is kept above them.
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "\n[[server]]\naddress = \"https://x.example/ws?key=s\"\n" +
		"\n[[server]]\naddress = \"\"\n" +
		"\n[[server]]\naddress = \"a\\\"b\\\\c\"\n"
	if string(b) != want {
		t.Errorf("servers.toml:\n%s\nwant:\n%s", b, want)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("mode: %v, %v", fi.Mode(), err)
	}
	if fi, err := os.Stat(filepath.Dir(path)); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("folder mode: %v, %v", fi.Mode(), err)
	}

	r2 := newTestRunner(t, &fakeRex{screens: []string{""}})
	r2.c.vals["servers-file"] = []string{"{config}/c/servers.toml"}
	p2 := filepath.Join(r2.config, "c", "servers.toml")
	mustMkdirAll(t, filepath.Dir(p2), 0o700)
	mustWriteFile(t, p2, []byte("# login\n\n[[server]]\n  address = \"ws://127.0.0.1:1/ws\"\n"), 0o600)
	if err := r2.do(mustParse(t, `servers-entry "wss://y.example"`)[0]); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(p2)
	if want := "# login\n\n[[server]]\n  address = \"ws://127.0.0.1:1/ws\"\n\n[[server]]\naddress = \"wss://y.example\"\n"; string(b) != want {
		t.Errorf("after login's file:\n%s\nwant:\n%s", b, want)
	}
}

// A symlink inside the run's config folder that leads out of it (one a
// pull request's client could plant) is not followed: the file it points
// at stays as it was.
func TestServersEntryFollowsNoSymlinkOut(t *testing.T) {
	outside := t.TempDir()
	for _, link := range []string{"c", "c/servers.toml"} {
		r := newTestRunner(t, &fakeRex{screens: []string{""}})
		r.c.vals["servers-file"] = []string{"{config}/c/servers.toml"}
		target := filepath.Join(outside, "servers.toml")
		mustWriteFile(t, target, []byte("# yours\n"), 0o600)
		mustMkdirAll(t, r.config, 0o700)
		if link == "c" {
			if err := os.Symlink(outside, filepath.Join(r.config, "c")); err != nil {
				t.Fatal(err)
			}
		} else {
			mustMkdirAll(t, filepath.Join(r.config, "c"), 0o700)
			if err := os.Symlink(target, filepath.Join(r.config, link)); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.do(mustParse(t, `servers-entry "wss://x.example"`)[0]); err == nil {
			t.Errorf("%s as a symlink out: no error", link)
		}
		if b, _ := os.ReadFile(target); string(b) != "# yours\n" {
			t.Errorf("%s as a symlink out: wrote %q", link, b)
		}
	}
}

// The servers file must be inside the run's config folder: a
// handcheck.conf naming one elsewhere, or none, writes nothing.
func TestServersEntryStaysInTheRun(t *testing.T) {
	for _, c := range []struct{ file, want string }{
		{"", "servers-file"},
		{"{config}/../../escape/servers.toml", "outside the run's config folder"},
		{"{state}/c/servers.toml", "outside the run's config folder"},
		{"{config}", "outside the run's config folder"},
		{"relative/servers.toml", "outside the run's config folder"},
	} {
		r := newTestRunner(t, &fakeRex{screens: []string{""}})
		if c.file != "" {
			r.c.vals["servers-file"] = []string{c.file}
		}
		err := r.do(mustParse(t, `servers-entry "wss://y.example"`)[0])
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v, want %q", c.file, err, c.want)
		}
	}
}
