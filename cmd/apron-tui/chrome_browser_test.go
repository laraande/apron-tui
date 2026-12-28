//go:build browser

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// chrome is a headless Chrome, driven over the DevTools protocol: the few
// commands that a passkey page needs, over the WebSocket package the
// client uses, so the module takes no browser-automation dependency.
type chrome struct {
	ws *websocket.Conn

	mu      sync.Mutex
	lastID  int
	waiting map[int]chan cdpReply
}

type cdpReply struct {
	ID     int             `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// findChrome is $CHROME, or Chrome where it is usually installed.
func findChrome(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("CHROME"); p != "" {
		return p
	}
	for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser",
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	t.Fatal("needs Chrome or Chromium; $CHROME names it when it is elsewhere")
	return ""
}

var devToolsRe = regexp.MustCompile(`DevTools listening on (ws://\S+)`)

// startChrome starts Chrome with a profile of its own, which ends with the
// test.
func startChrome(t *testing.T) *chrome {
	t.Helper()
	path := findChrome(t)
	// Not t.TempDir(): Chrome's helpers may still write there for a moment
	// after it ends, which would fail the test's own cleanup.
	profile, err := os.MkdirTemp("", "apron-tui-chrome-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for range 20 {
			if os.RemoveAll(profile) == nil {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Logf("left behind: %s", profile)
	})
	cmd := exec.Command(path, "--headless=new", "--remote-debugging-port=0",
		"--user-data-dir="+filepath.Join(profile, "profile"), "--no-first-run", "--no-default-browser-check",
		"--disable-background-networking", "--disable-component-update", "--disable-sync", "--use-mock-keychain", "about:blank")
	log := &syncBuf{}
	cmd.Stderr = log
	// A helper of Chrome may outlive it and hold stderr open.
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	c := &chrome{waiting: map[int]chan cdpReply{}}
	t.Cleanup(func() {
		// Asked first: when $CHROME is a script that runs Chrome, Kill
		// would end only the script.
		if c.ws != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = c.call(ctx, "", "Browser.close", map[string]any{}, nil)
			cancel()
			_ = c.ws.CloseNow()
		}
		kill := time.AfterFunc(3*time.Second, func() { _ = cmd.Process.Kill() })
		_ = cmd.Wait()
		kill.Stop()
	})
	var m []string
	for deadline := time.Now().Add(30 * time.Second); m == nil; time.Sleep(50 * time.Millisecond) {
		if m = devToolsRe.FindStringSubmatch(log.String()); m == nil && time.Now().After(deadline) {
			t.Fatalf("Chrome did not start:\n%s", log.String())
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if c.ws, _, err = websocket.Dial(ctx, m[1], nil); err != nil {
		t.Fatal(err)
	}
	c.ws.SetReadLimit(16 << 20)
	go c.read()
	return c
}

// read hands each reply to its call, until the connection ends. Events are
// dropped: follow asks the page instead.
func (c *chrome) read() {
	for {
		var r cdpReply
		err := wsjson.Read(context.Background(), c.ws, &r)
		c.mu.Lock()
		if err != nil {
			for _, ch := range c.waiting {
				close(ch)
			}
			c.waiting = nil
			c.mu.Unlock()
			return
		}
		if ch := c.waiting[r.ID]; ch != nil {
			delete(c.waiting, r.ID)
			ch <- r
		}
		c.mu.Unlock()
	}
}

// call runs a DevTools command, in session unless it is "", and decodes
// its result into result unless that is nil.
func (c *chrome) call(ctx context.Context, session, method string, params, result any) error {
	ch := make(chan cdpReply, 1)
	c.mu.Lock()
	if c.waiting == nil {
		c.mu.Unlock()
		return fmt.Errorf("%s: Chrome is gone", method)
	}
	c.lastID++
	id := c.lastID
	c.waiting[id] = ch
	c.mu.Unlock()
	req := map[string]any{"id": id, "method": method, "params": params}
	if session != "" {
		req["sessionId"] = session
	}
	if err := wsjson.Write(ctx, c.ws, req); err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	select {
	case r, ok := <-ch:
		switch {
		case !ok:
			return fmt.Errorf("%s: Chrome is gone", method)
		case r.Error != nil:
			return fmt.Errorf("%s: %s", method, r.Error.Message)
		case result != nil:
			return json.Unmarshal(r.Result, result)
		}
		return nil
	case <-ctx.Done():
		return fmt.Errorf("%s: %w", method, ctx.Err())
	}
}

// device is a tab with an authenticator of its own: it holds the passkeys
// made in it and no others, as another phone or laptop would. The server
// refuses a second passkey for an account on one authenticator.
type device struct {
	c       *chrome
	session string
}

func (c *chrome) newDevice(t *testing.T) *device {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	type obj = map[string]any
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var target struct{ TargetID string }
	must(c.call(ctx, "", "Target.createTarget", obj{"url": "about:blank"}, &target))
	var attached struct{ SessionID string }
	must(c.call(ctx, "", "Target.attachToTarget", obj{"targetId": target.TargetID, "flatten": true}, &attached))
	d := &device{c: c, session: attached.SessionID}
	must(c.call(ctx, d.session, "WebAuthn.enable", obj{}, nil))
	must(c.call(ctx, d.session, "WebAuthn.addVirtualAuthenticator", obj{"options": obj{
		"protocol": "ctap2", "transport": "internal", "hasResidentKey": true,
		"hasUserVerification": true, "isUserVerified": true, "automaticPresenceSimulation": true,
	}}, nil))
	return d
}

// eval returns the string that the expression js gives in the tab. An
// error may only mean that the tab is between two pages.
func (d *device) eval(ctx context.Context, js string) (string, error) {
	var r struct {
		Result           struct{ Value string }
		ExceptionDetails *struct{ Text string }
	}
	err := d.c.call(ctx, d.session, "Runtime.evaluate",
		map[string]any{"expression": js, "returnByValue": true, "userGesture": true}, &r)
	if err == nil && r.ExceptionDetails != nil {
		err = fmt.Errorf("script: %s", r.ExceptionDetails.Text)
	}
	return r.Result.Value, err
}

// follow opens link, presses button once the page has it ready, and waits
// until the tab has left for login's listener on 127.0.0.1.
func (d *device) follow(ctx context.Context, t *testing.T, link, button string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := d.c.call(ctx, d.session, "Page.navigate", map[string]any{"url": link}, nil); err != nil {
		t.Fatal(err)
	}
	// Complete: before that, the page's script may not listen to it yet.
	d.until(ctx, t, "the button "+strconv.Quote(button), `(() => {
		if (document.readyState !== "complete") return "";
		const b = [...document.querySelectorAll("button")].find((b) => b.textContent.trim() === `+strconv.Quote(button)+`);
		if (!b || b.disabled || location.href !== `+strconv.Quote(link)+`) return "";
		b.click();
		return "yes";
	})()`)
	d.until(ctx, t, "the redirect to login", `location.hostname === "127.0.0.1" ? "yes" : ""`)
}

// until runs js in the tab until it gives "yes".
func (d *device) until(ctx context.Context, t *testing.T, what, js string) {
	t.Helper()
	for {
		got, err := d.eval(ctx, js)
		if err == nil && got == "yes" {
			return
		}
		select {
		case <-ctx.Done():
			// The page's words, not its address: that may hold a code.
			last, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			page, _ := d.eval(last, `document.body ? document.body.innerText : ""`)
			t.Fatalf("timed out waiting for %s (last error %v); the page says:\n%s", what, err, page)
		case <-time.After(50 * time.Millisecond):
		}
	}
}
