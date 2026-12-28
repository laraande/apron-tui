//go:build browser

package main

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
)

// The passkey paths of login, end to end (docs/DESIGN.md §11): the real
// apron-tui, the real server of ../apron-server-go, and its passkey page
// in a headless Chrome (chrome_browser_test.go), whose redirect reaches
// login's own listener. Whoever sets the tag wants the run, so a missing
// Chrome or checkout fails it, not skips it:
//
//	go test -count=1 -v -tags browser -run TestBrowser ./cmd/apron-tui
//
// $CHROME names the browser when it is not in a usual place.

// passkeyBench is a running aprond, a built apron-tui and a Chrome.
type passkeyBench struct {
	bin, addr string
	chrome    *chrome
}

func newPasskeyBench(t *testing.T) *passkeyBench {
	t.Helper()
	src, err := filepath.Abs("../../../apron-server-go")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(src, "cmd", "aprond")); err != nil {
		t.Fatalf("needs a checkout of apron-server-go: %v", err)
	}
	dir := t.TempDir()
	b := &passkeyBench{bin: filepath.Join(dir, "apron-tui")}
	aprond := filepath.Join(dir, "aprond")
	for _, c := range []struct{ dir, out, pkg string }{{".", b.bin, "."}, {src, aprond, "./cmd/aprond"}} {
		cmd := exec.Command("go", "build", "-o", c.out, c.pkg)
		cmd.Dir = c.dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go build %s in %s: %v\n%s", c.pkg, c.dir, err, out)
		}
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listen := l.Addr().String()
	l.Close()
	// Passkeys are for the RP ID localhost, so the server is addressed by
	// that name, and its page's origin is listed.
	_, port, _ := net.SplitHostPort(listen)
	b.addr = "ws://localhost:" + port + "/ws"
	cmd := exec.Command(aprond, "--addr="+listen, "--store=memory", "--upload.dir="+filepath.Join(dir, "uploads"),
		"--webauthn.rp-id=localhost", "--webauthn.origin=http://localhost:"+port)
	cmd.Env = []string{"HOME=" + dir, "PATH=" + os.Getenv("PATH")}
	log := &syncBuf{}
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { _ = cmd.Wait(); close(ended) }()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-ended
		if t.Failed() {
			t.Logf("aprond:\n%s", log.String())
		}
	})
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		select {
		case <-ended:
			t.Fatal("aprond ended at its start")
		default:
		}
		if c, err := net.Dial("tcp", listen); err == nil {
			c.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("aprond did not start")
		}
	}
	b.chrome = startChrome(t)
	return b
}

// step is one link of a login: the device that opens it, and the button
// that its page must show.
type step struct {
	on     *device
	button string
}

const (
	signInButton = "Continue with passkey"
	createButton = "Create passkey"
)

// login runs apron-tui login with stateDir, follows each printed link as
// steps say, and returns what it printed and the account it stored. The
// number of links must be the number of steps.
func (b *passkeyBench) login(t *testing.T, stateDir string, steps []step, args ...string) (string, auth.Account) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	// --no-browser: the links are for our Chrome, not the user's browser.
	cmd := exec.CommandContext(ctx, b.bin, append([]string{"login", "--no-browser"}, append(args, b.addr)...)...)
	home := t.TempDir()
	cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"),
		"XDG_CONFIG_HOME=" + filepath.Join(home, "config"), "XDG_STATE_HOME=" + stateDir}
	// Held open: the redirect must come from the browser, by the listener.
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	printed := &syncBuf{}
	cmd.Stdout, cmd.Stderr = printed, printed
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	links := func() [][]string { return linkRe.FindAllStringSubmatch(printed.String(), -1) }
	for i, s := range steps {
		for len(links()) <= i {
			select {
			case err := <-done:
				t.Fatalf("login ended (%v) before link %d:\n%s", err, i+1, printed.String())
			case <-time.After(20 * time.Millisecond):
			}
		}
		s.on.follow(ctx, t, links()[i][1], s.button)
	}
	if err := <-done; err != nil {
		t.Fatalf("login: %v\n%s", err, printed.String())
	}
	if n := len(links()); n != len(steps) {
		t.Fatalf("login printed %d links, want %d:\n%s", n, len(steps), printed.String())
	}
	a, ok := storedAccount(t, filepath.Join(stateDir, "apron-tui"), b.addr)
	if !ok {
		t.Fatalf("no account stored:\n%s", printed.String())
	}
	return printed.String(), a
}

// signIn signs in from an empty state with the passkey on d, and returns
// the account.
func (b *passkeyBench) signIn(t *testing.T, d *device) auth.Account {
	t.Helper()
	_, a := b.login(t, t.TempDir(), []step{{d, signInButton}})
	return a
}

func (b *passkeyBench) tokenLogin(t *testing.T, stateDir, token string) auth.Account {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, b.bin, "login", "--token-stdin", b.addr)
	home := t.TempDir()
	cmd.Env = []string{"HOME=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, "config"), "XDG_STATE_HOME=" + stateDir}
	cmd.Stdin = strings.NewReader(token + "\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("login --token-stdin: %v\n%s", err, out)
	}
	a, _ := storedAccount(t, filepath.Join(stateDir, "apron-tui"), b.addr)
	return a
}

func TestBrowserPasskeys(t *testing.T) {
	b := newPasskeyBench(t)
	// newAccount makes an account whose first passkey is on a new device.
	newAccount := func(t *testing.T) (stateDir string, first *device, a auth.Account) {
		t.Helper()
		stateDir, first = t.TempDir(), b.chrome.newDevice(t)
		_, a = b.login(t, stateDir, []step{{first, createButton}}, "--register", "--name", "Ada")
		if a.UserID == "" || a.Token == "" || !a.Passkey {
			t.Fatalf("stored user %q, a token: %t, passkey %t", a.UserID, a.Token != "", a.Passkey)
		}
		return stateDir, first, a
	}

	t.Run("new account, then a sign-in", func(t *testing.T) {
		_, first, a := newAccount(t)
		got := b.signIn(t, first)
		if got.UserID != a.UserID || !got.Passkey {
			t.Errorf("signed in as %q (passkey %t), want %q", got.UserID, got.Passkey, a.UserID)
		}
	})

	// N59: the stored account is known to have a passkey, so the addition
	// signs in with it first: two links, and no passkey made in vain.
	t.Run("addition that signs in first", func(t *testing.T) {
		stateDir, first, a := newAccount(t)
		second := b.chrome.newDevice(t)
		text, got := b.login(t, stateDir, []step{{first, signInButton}, {second, createButton}}, "--register")
		if want := "Added a passkey to @" + a.UserID; !strings.Contains(text, want) || got.UserID != a.UserID {
			t.Errorf("stored user %q, want %q and %q in:\n%s", got.UserID, a.UserID, want, text)
		}
		if got := b.signIn(t, second); got.UserID != a.UserID {
			t.Errorf("the added passkey signed in %q, want %q", got.UserID, a.UserID)
		}
	})

	// N59: a sign-in with a token doesn't tell that the account has a
	// passkey. The server refuses the addition with data.reauthenticate, and
	// login signs in with a passkey and adds once more: three links.
	t.Run("addition refused until a passkey sign-in", func(t *testing.T) {
		_, first, a := newAccount(t)
		stateDir, second := t.TempDir(), b.chrome.newDevice(t)
		if got := b.tokenLogin(t, stateDir, a.Token); got.UserID != a.UserID || got.Passkey {
			t.Fatalf("the token signed in %q (passkey %t), want %q without the note", got.UserID, got.Passkey, a.UserID)
		}
		text, got := b.login(t, stateDir, []step{{second, createButton}, {first, signInButton}, {second, createButton}}, "--register")
		for _, want := range []string{"unused passkey", "Added a passkey to @" + a.UserID} {
			if !strings.Contains(text, want) {
				t.Errorf("no %q in:\n%s", want, text)
			}
		}
		if got.UserID != a.UserID || !got.Passkey {
			t.Errorf("stored user %q, passkey %t; want %q with the note", got.UserID, got.Passkey, a.UserID)
		}
		if got := b.signIn(t, second); got.UserID != a.UserID {
			t.Errorf("the added passkey signed in %q, want %q", got.UserID, a.UserID)
		}
	})
}
