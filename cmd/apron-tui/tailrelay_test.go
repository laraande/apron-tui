package main

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// tail takes its events through client.Relay (fix-ui-events-byte-bound).
// The tests run in a synctest bubble, so that synctest.Wait says that tail
// and its session have gone as far as they can.

// pausedOut is an output that pauses, as a terminal after Ctrl+S: the
// first write that holds at, and each one after it, waits for resume.
type pausedOut struct {
	syncBuf
	at     string
	paused bool // only the tail loop writes
	open   chan struct{}
}

func (p *pausedOut) Write(b []byte) (int, error) {
	if p.at != "" && strings.Contains(string(b), p.at) {
		p.paused = true
	}
	if p.paused {
		<-p.open
	}
	return p.syncBuf.Write(b)
}

func (p *pausedOut) resume() { close(p.open) }

type pausedTail struct {
	srv            *fakeserver.Server
	stdout, stderr *pausedOut
	code           chan int
	cancel         context.CancelFunc
	clock          time.Time // what tail's clock says
}

// startPausedTail runs tail against a new server, stdout pausing at a
// write that holds outAt, stderr at one that holds errAt ("": never).
// Call it in a synctest bubble.
func startPausedTail(t *testing.T, outAt, errAt, cfgDir, stateDir string, env map[string]string, args ...string) *pausedTail {
	t.Helper()
	p := &pausedTail{
		srv:    fakeserver.StartMem(t),
		stdout: &pausedOut{at: outAt, open: make(chan struct{})},
		stderr: &pausedOut{at: errAt, open: make(chan struct{})},
		code:   make(chan int, 1),
		clock:  time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
	}
	e := tailEnv{
		getenv:    func(k string) string { return env[k] },
		stdin:     strings.NewReader(""),
		configDir: func() (string, error) { return cfgDir, nil },
		stateDir:  func() (string, error) { return stateDir, nil },
		newSession: func(c client.Config) (*client.Session, error) {
			c.DialContext = p.srv.Dial
			return client.New(c)
		},
		now: func() time.Time { return p.clock },
		loc: time.UTC,
	}
	ctx, cancel := context.WithCancel(t.Context())
	p.cancel = cancel
	t.Cleanup(cancel)
	args = append(args, p.srv.URL)
	go func() { p.code <- tailWith(ctx, e, args, out.New(p.stdout), out.New(p.stderr)) }()
	return p
}

// guestTail is startPausedTail with --guest, stdout pausing at its first
// message.
func guestTail(t *testing.T) *pausedTail {
	t.Helper()
	dir := t.TempDir()
	return startPausedTail(t, "#General", "", filepath.Join(dir, "cfg"), filepath.Join(dir, "state"), nil, "--guest")
}

func tailSignIn(c *fakeserver.Conn, joined string) {
	c.SendServer(tailServer)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
	rl := c.Expect("room_list")
	c.Reply(rl.ID, `{"joined":[`+joined+`]}`)
}

// sendMessages sends n messages to general, the i-th with the text
// m<1000+i> and extra members, and returns the texts.
func sendMessages(c *fakeserver.Conn, n int, extra string) []string {
	var texts []string
	for i := range n {
		id := strconv.Itoa(1724803200000 + i)
		text := "m" + strconv.Itoa(1000+i)
		c.Notify("message", msg(id, id, "general", `{"user_id":"bob"}`, `,"body":{"text":"`+text+`"}`+extra))
		texts = append(texts, text)
	}
	return texts
}

// printed checks that stdout holds each of texts once, in order.
func printed(t *testing.T, p *pausedTail, texts []string) {
	t.Helper()
	lines := strings.Split(strings.TrimSuffix(p.stdout.String(), "\n"), "\n")
	if len(lines) != len(texts) {
		t.Fatalf("%d lines, want %d:\n%s", len(lines), len(texts), p.stdout.String())
	}
	for i, l := range lines {
		if !strings.HasSuffix(l, "<bob> "+texts[i]) {
			t.Errorf("line %d is %q, want %s", i, l, texts[i])
		}
	}
}

func (p *pausedTail) exit(t *testing.T, want int) {
	t.Helper()
	if code := <-p.code; code != want {
		t.Errorf("exit %d, want %d; stderr:\n%s", code, want, p.stderr.String())
	}
}

// F6: while tail's output is paused, the session goes on reading its
// connection, past the places its channel had and its queue of frames, and
// answers pings.
func TestTailReadsOnWhileOutputPaused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := guestTail(t)
		c := p.srv.Accept()
		tailSignIn(c, generalAt("1"))
		texts := sendMessages(c, 600, "")
		synctest.Wait()
		if err := c.Ping(); err != nil {
			t.Fatalf("no pong with the output paused: %v", err)
		}
		p.stdout.resume()
		synctest.Wait()
		printed(t, p, texts)
		p.cancel()
		p.exit(t, 0)
	})
}

// F7: the session ends by itself while the output is paused: every event
// held is printed, then tail exits with its code.
func TestTailPrintsAllAfterSignedOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := guestTail(t)
		c := p.srv.Accept()
		tailSignIn(c, generalAt("1"))
		texts := sendMessages(c, 100, "")
		c.Send(`{"error":{"code":-32001,"message":"gone"}}`)
		synctest.Wait()
		p.stdout.resume()
		p.exit(t, 1)
		printed(t, p, texts)
		if !strings.Contains(p.stderr.String(), "tail: signed out at 09:00:00: gone") {
			t.Errorf("stderr:\n%s", p.stderr.String())
		}
	})
}

// F8: interrupted with events held, tail handles each once its output goes
// on: the lines print, the positions of them and a room's first position
// are saved, and so is the server of a --save sign-in.
func TestTailInterruptedHandlesEveryEventHeld(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		cfg, state := filepath.Join(dir, "cfg"), filepath.Join(dir, "state")
		// The server's line comes before the sign-in's.
		p := startPausedTail(t, "", "Fake Chat", cfg, state, map[string]string{"APRON_TOKEN": "tok"}, "--save", "--resume")
		c := p.srv.Accept()
		quiet := `{"room_id":"quiet","title":"Quiet","log_id":"1","latest_log_id":"50","history_log_id":"1"}`
		tailSignIn(c, generalAt("1")+","+quiet)
		texts := sendMessages(c, 100, "")
		synctest.Wait()
		p.cancel()
		synctest.Wait()
		if p.stdout.String() != "" {
			t.Fatalf("printed before the output went on:\n%s", p.stdout.String())
		}
		p.stderr.resume()
		p.exit(t, 0)
		printed(t, p, texts)
		f := tailFile(t, state, p.srv.URL, "default")
		for _, want := range []string{`"checkpoint": "1724803200099"`, `"checkpoint": "50"`} {
			if !strings.Contains(f, want) {
				t.Errorf("positions lack %s:\n%s", want, f)
			}
		}
		servers, err := os.ReadFile(filepath.Join(cfg, "servers.toml"))
		if err != nil || !strings.Contains(string(servers), p.srv.URL) {
			t.Errorf("servers.toml %q, %v", servers, err)
		}
	})
}

// F7, F8: a session that ended by itself, the reason of its end the event
// that reached the byte bound, and then an interrupt: all is printed, with
// the reason and its hint.
func TestTailInterruptedAfterSignOutAtByteBound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const address = "ws://localhost/"
		state, _ := storeAccount(t, address, auth.Account{Scheme: "token", Token: "tok"})
		p := startPausedTail(t, "#General", "", filepath.Join(t.TempDir(), "cfg"), state, nil)
		c := p.srv.Accept()
		tailSignIn(c, generalAt("1"))
		// One being written and 4 of 14 MiB held: 56 MiB.
		texts := sendMessages(c, 5, `,"ext":{"p":"`+strings.Repeat("x", 7<<20)+`"}`)
		// The reason counts as it is and as its short form: 16 MiB.
		c.Send(`{"error":{"code":-32001,"message":"gone` + strings.Repeat("!", 8<<20) + `"}}`)
		synctest.Wait()
		p.cancel()
		synctest.Wait()
		p.stdout.resume()
		p.exit(t, 0)
		printed(t, p, texts)
		errOut := p.stderr.String()
		for _, want := range []string{"tail: signed out at 09:00:00: gone!", "tail: to sign in again: apron-tui login"} {
			if !strings.Contains(errOut, want) {
				t.Errorf("stderr lacks %q", want)
			}
		}
	})
}

// F8: tail ends the run itself, over a title that two rooms have, with
// messages held behind the listing: it says why once, prints none of them
// and exits 2. The bubble ends only once no goroutine is left.
func TestTailStopsItselfWithEventsHeld(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		// The server's line comes before the listing's.
		p := startPausedTail(t, "", "Fake Chat", filepath.Join(dir, "cfg"), filepath.Join(dir, "state"), nil, "--guest", "#General")
		c := p.srv.Accept()
		tailSignIn(c, generalAt("1")+`,{"room_id":"g2","title":"General","log_id":"2"}`)
		sendMessages(c, 100, "")
		synctest.Wait()
		p.stderr.resume()
		p.exit(t, 2)
		if n := strings.Count(p.stderr.String(), "is the title of 2 rooms"); n != 1 {
			t.Errorf("the refusal is there %d times; stderr:\n%s", n, p.stderr.String())
		}
		if o := p.stdout.String(); o != "" {
			t.Errorf("printed after the refusal:\n%s", o)
		}
	})
}

// N17, F9: a transient notice that waited shows the time it is handled.
func TestN17_TailHeldNoticeShowsTimeHandled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := guestTail(t)
		c := p.srv.Accept()
		tailSignIn(c, generalAt("1"))
		sendMessages(c, 1, "")
		c.Notify("message", `{"room_id":"general","from":{"user_id":"bob"},"body":{"text":"held notice"}}`)
		synctest.Wait()
		p.clock = p.clock.Add(90 * time.Minute)
		p.stdout.resume()
		synctest.Wait()
		if o := p.stdout.String(); !strings.Contains(o, "10:30 #General * held notice\n") {
			t.Errorf("stdout:\n%s", o)
		}
		p.cancel()
		p.exit(t, 0)
	})
}

// F9: a status line that waited shows the time it is handled.
func TestTailHeldStatusLineShowsTimeHandled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := guestTail(t)
		c := p.srv.Accept()
		tailSignIn(c, generalAt("1"))
		sendMessages(c, 1, "")
		c.Close()
		synctest.Wait()
		p.clock = p.clock.Add(90 * time.Minute)
		p.stdout.resume()
		synctest.Wait()
		if errOut := p.stderr.String(); !strings.Contains(errOut, "at 10:30:00: connection lost") {
			t.Errorf("stderr:\n%s", errOut)
		}
		p.cancel()
		p.exit(t, 0)
	})
}
