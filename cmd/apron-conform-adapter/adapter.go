package main

import (
	"bufio"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/laraande/apron-tui/internal/addr"
	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// What the driver's commands become (conform_client.py, "Adapter mode"):
//
//   - reset: stop apron-tui, and empty its config and state directories.
//   - connect: tail the server with the stored account, as a user does
//     after login. With no account stored, tail cannot start, so the
//     adapter opens a bare connection and holds it. It sends no auth (only
//     pings, when the server frame asks for them): it stands for the UI's
//     welcome screen (docs/DESIGN.md §7.1), which shows the server's title
//     before anyone signs in. A login still running gets a moment to store
//     its account first, as a user waits for login to end. After a drop,
//     tail reconnects by itself (docs/DESIGN.md §5.5), and so does the
//     held connection, as the UI's welcome screen would: with tail when
//     an account is stored by then, bare otherwise (watchHeld).
//   - sign_in: run login with --guest for guest, and with no scheme flag for
//     external and webauthn: login then takes the server's first page
//     sign-in (docs/DESIGN.md §7.2), the passkey page when both are offered.
//   - the link that login prints on a line of its own is open_url.
//   - redirect: load the URL in login's loopback listener, as the browser
//     does on the same machine, or with --paste write it to login's stdin.
//     That is login's paste path without a terminal: the same paste
//     parser, without raw mode or bracketed paste. A redirect with a URL
//     when no login is running (none started, or it has ended) gets the
//     error "no sign-in is waiting for a redirect", and nothing is handed
//     over.
//   - done for redirect goes out before the handover (N58). A handover
//     that fails because login ended after redirect's check, or ends
//     within loginGrace of the failure, is only logged: the redirect had
//     its one reply. A handover that fails while login still runs after
//     that is an error, and the next command waits for it.
//   - login ending with an error is stopped: the sign-in ended, and waits
//     for the user.
//
// The adapter declares the schemes guest, external, and webauthn. It has no
// email sign-in (docs/DESIGN.md §1, not in scope).

// config configures an adapter.
type config struct {
	bin   string    // the apron-tui binary
	root  string    // a private directory for apron-tui's home, config, and state
	paste bool      // hand redirects over on login's stdin
	rpID  string    // the ready event's rp_id; "" for none
	out   io.Writer // the driver's JSON lines
	log   io.Writer // logs, and apron-tui's stderr
	env   []string  // more environment for apron-tui (tests)
}

// adapter carries out the driver's commands, one at a time, in the order
// they arrive. Processes report from their own goroutines.
type adapter struct {
	cfg config

	ev *out.Printer // the driver's JSON lines (V-S-5: cmd writes only through out)
	lg *out.Printer // logs

	mu    sync.Mutex
	tail  *proc
	login *proc
	held  *client.Bare // the bare connection of a connect without an account
	gen   int          // bumped by stopAll: a reconnect of an older one is stale
	addr  string       // the normalized address of the last connect

	http *http.Client
}

// proc is one run of apron-tui.
type proc struct {
	name   string
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	cancel context.CancelFunc
	done   chan struct{}

	mu      sync.Mutex
	stopped bool   // the adapter stopped it: its end is not reported
	ended   bool   // it has exited: set before its end is reported
	last    string // its last non-empty line on stderr
}

func newAdapter(cfg config) (*adapter, error) {
	a := &adapter{
		cfg: cfg,
		ev:  out.New(cfg.out),
		lg:  out.New(cfg.log),
		http: &http.Client{
			Timeout: 10 * time.Second,
			// The listener answers; a redirect from it is not followed.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
	if err := a.wipe(); err != nil {
		return nil, err
	}
	return a, nil
}

func (a *adapter) home() string       { return filepath.Join(a.cfg.root, "home") }
func (a *adapter) configHome() string { return filepath.Join(a.cfg.root, "config") }
func (a *adapter) stateHome() string  { return filepath.Join(a.cfg.root, "state") }

// stateDir is apron-tui's state directory under stateHome (config.StateDir).
func (a *adapter) stateDir() string { return filepath.Join(a.stateHome(), "apron-tui") }

// wipe empties apron-tui's home, config, and state: every saved session.
func (a *adapter) wipe() error {
	for _, d := range []string{a.home(), a.configHome(), a.stateHome()} {
		if err := os.RemoveAll(d); err != nil {
			return err
		}
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	return nil
}

// command is one line from the driver. Unknown keys are ignored.
type command struct {
	Cmd    string         `json:"cmd"`
	ID     jsontext.Value `json:"id"`
	URL    *string        `json:"url"` // redirect: null when the page did not answer
	Scheme string         `json:"scheme"`
}

// event is one line to the driver.
type event map[string]any

func (a *adapter) emit(e event) {
	b, err := json.Marshal(e)
	var line sanitize.Safe
	if err == nil {
		// ASCII-only, on one line: the events carry login's text and the
		// driver's URLs.
		line, err = sanitize.JSON(b)
	}
	if err != nil {
		a.logf("cannot write an event: " + err.Error())
		return
	}
	a.ev.JSON(line)
}

func (a *adapter) logf(msg string) {
	a.lg.Printf("apron-conform-adapter: %s", sanitize.Line(msg))
}

// serve writes ready, then carries out commands until quit or the end of
// in. It returns the exit status.
func (a *adapter) serve(ctx context.Context, in io.Reader) int {
	ready := event{"event": "ready", "name": "apron-tui", "schemes": []string{"guest", "external", "webauthn"}, "token_endpoint": false}
	if a.cfg.rpID != "" {
		// docs/DESIGN.md §1: apron-tui never runs a WebAuthn ceremony, for
		// any RP ID; it always uses the passkey page. Any RP ID shows
		// that, so the check runs.
		ready["rp_id"] = a.cfg.rpID
	}
	a.emit(ready)
	defer a.stopAll()

	lines := make(chan []byte)
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(in)
		sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
		for sc.Scan() {
			lines <- append([]byte(nil), sc.Bytes()...)
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return 1
		case line, ok := <-lines:
			if !ok {
				return 0
			}
			if quit := a.handle(ctx, line); quit {
				return 0
			}
		}
	}
}

// handle carries out one command line and reports whether it was quit.
func (a *adapter) handle(ctx context.Context, line []byte) (quit bool) {
	if len(strings.TrimSpace(string(line))) == 0 {
		return false
	}
	var c command
	if err := json.Unmarshal(line, &c); err != nil {
		a.emit(event{"event": "error", "message": "not a command: " + err.Error()})
		return false
	}
	var err error
	var then func() // runs after the reply
	switch c.Cmd {
	case "quit":
		return true
	case "reset":
		err = a.reset()
	case "connect":
		err = a.connect(ctx, c.URL)
	case "sign_in":
		err = a.signIn(c.Scheme)
	case "redirect":
		then, err = a.redirect(ctx, c.URL)
	case "type_code", "open_link":
		err = errors.New("apron-tui has no email sign-in")
	default:
		err = errors.New("unknown command " + fmt.Sprintf("%q", c.Cmd))
	}
	reply := event{"event": "done"}
	if err != nil {
		reply = event{"event": "error", "message": err.Error()}
	}
	if len(c.ID) > 0 {
		reply["id"] = c.ID
	}
	a.emit(reply)
	if then != nil {
		then()
	}
	return false
}

func (a *adapter) reset() error {
	a.stopAll()
	a.mu.Lock()
	a.addr = ""
	a.mu.Unlock()
	return a.wipe()
}

// connect tails the server with its stored account, or holds a bare
// connection when none is stored.
func (a *adapter) connect(ctx context.Context, raw *string) error {
	if raw == nil {
		return errors.New("connect needs a url")
	}
	addr, err := addr.Normalize(*raw)
	if err != nil {
		return err
	}
	a.settle()
	a.stopAll()
	a.mu.Lock()
	a.addr = addr
	a.mu.Unlock()
	// Load, not Has: a sign-in that ended early leaves the server's
	// directory and lock file without an account.
	_, stored, err := auth.NewStore(a.stateDir()).Load(addr)
	if err != nil {
		return err
	}
	if stored {
		p, err := a.start("tail", "tail", addr)
		if err != nil {
			return err
		}
		a.mu.Lock()
		a.tail = p
		a.mu.Unlock()
		return nil
	}
	dctx, cancel := context.WithTimeout(ctx, client.DialTimeout+client.ServerTimeout)
	defer cancel()
	b, err := client.DialBare(dctx, client.Config{Address: addr})
	if err != nil {
		return err
	}
	a.mu.Lock()
	a.held = b
	a.mu.Unlock()
	go a.watchHeld(b, addr)
	return nil
}

// watchHeld stands for the UI's welcome screen across a drop
// (docs/DESIGN.md §5.5): when the server ends the held connection, the
// adapter connects again on its own, as the UI would. With an account
// stored meanwhile (a login that just ended), that is tail, which signs in
// with it; otherwise a bare connection again. A login that runs is left
// alone: it reconnects by itself.
func (a *adapter) watchHeld(b *client.Bare, addr string) {
	<-b.Done()
	a.mu.Lock()
	mine := a.held == b
	if mine {
		a.held = nil
	}
	gen := a.gen
	a.mu.Unlock()
	if !mine {
		return // closed by the adapter, not by the server
	}
	a.settle()
	// A few tries within the driver's 10 s, as the UI's first backoff
	// steps: a restarting server may refuse the first one.
	for _, d := range []time.Duration{client.BackoffBase / 2, client.BackoffBase, 2 * client.BackoffBase, 4 * client.BackoffBase} {
		time.Sleep(d)
		if !a.current(gen, addr) {
			return // the driver connected or reset meanwhile
		}
		err := a.reconnect(gen, addr)
		if err == nil {
			return
		}
		a.logf("reconnect: " + err.Error())
	}
}

// current reports that nothing has happened since watchHeld began: the
// same generation and address, and no tail or held connection.
func (a *adapter) current(gen int, addr string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.gen == gen && a.addr == addr && a.held == nil && a.tail == nil
}

// reconnect connects once for watchHeld: tail with a stored account, a
// bare connection without. What it starts is installed only if the
// adapter is still current; otherwise it is stopped.
func (a *adapter) reconnect(gen int, addr string) error {
	_, stored, err := auth.NewStore(a.stateDir()).Load(addr)
	if err != nil {
		return err
	}
	if stored {
		p, err := a.start("tail", "tail", addr)
		if err != nil {
			return err
		}
		a.mu.Lock()
		if a.gen == gen && a.addr == addr && a.tail == nil && a.held == nil {
			a.tail, p = p, nil
		}
		a.mu.Unlock()
		if p != nil {
			a.stop(&p) // the driver connected meanwhile
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), client.DialTimeout+client.ServerTimeout)
	defer cancel()
	nb, err := client.DialBare(ctx, client.Config{Address: addr})
	if err != nil {
		return err
	}
	a.mu.Lock()
	ok := a.gen == gen && a.addr == addr && a.held == nil && a.tail == nil
	if ok {
		a.held = nb
	}
	a.mu.Unlock()
	if !ok {
		nb.Close() // the driver connected meanwhile
		return nil
	}
	go a.watchHeld(nb, addr)
	return nil
}

// signIn runs login on the connected server.
func (a *adapter) signIn(scheme string) error {
	a.mu.Lock()
	addr := a.addr
	a.mu.Unlock()
	if addr == "" {
		return errors.New("sign_in before connect")
	}
	args := []string{"login", "--no-browser", "--replace"}
	switch scheme {
	case "guest":
		args = append(args, "--guest")
	case "external", "webauthn":
		// login takes the server's first page sign-in (docs/DESIGN.md
		// §7.2): no flag picks one.
	default:
		return errors.New("apron-tui cannot sign in with " + fmt.Sprintf("%q", scheme))
	}
	a.stop(&a.login)
	p, err := a.start("login", append(args, addr)...)
	if err != nil {
		return err
	}
	a.mu.Lock()
	a.login = p
	a.mu.Unlock()
	return nil
}

// redirect checks the browser's last URL, and returns how to hand it to
// login. The handover runs after done: done marks the moment the client
// gets the URL, and the driver counts only what the client sends after it
// (conform_client.py, "redirect").
func (a *adapter) redirect(ctx context.Context, raw *string) (func(), error) {
	if raw == nil {
		// The page did not answer: there is nothing to hand over. login
		// goes on waiting, as with a browser tab that was closed.
		return nil, nil
	}
	a.mu.Lock()
	p := a.login
	a.mu.Unlock()
	if p != nil {
		p.mu.Lock()
		ended := p.ended
		p.mu.Unlock()
		if ended {
			// The login has ended: nothing waits for the URL. ended is
			// set before the stopped event, so a redirect sent on that
			// event meets it (done closes only after the event).
			p = nil
		}
	}
	if p == nil {
		return nil, errors.New("no sign-in is waiting for a redirect")
	}
	if a.cfg.paste {
		if strings.ContainsAny(*raw, "\r\n") {
			return nil, errors.New("a redirect URL with a line break")
		}
		return func() {
			if _, err := io.WriteString(p.stdin, *raw+"\n"); err != nil {
				a.handoverFailed(p, "pasting the redirect: "+err.Error())
			}
		}, nil
	}
	u, err := url.Parse(*raw)
	if err != nil {
		return nil, err
	}
	// Only login's listener is loaded: http on a loopback host
	// (docs/DESIGN.md §9.5). The driver's URL is never fetched elsewhere.
	if u.Scheme != "http" || !addr.IsLoopback(u.Hostname()) {
		return nil, errors.New("the redirect is not to a loopback http address")
	}
	return func() { a.load(ctx, p, u) }, nil
}

// handoverGrace is how long a failed handover waits for login to end:
// as long as connect gives a login that is finishing, since login closes
// its listener before it redeems the code and stores the account.
const handoverGrace = loginGrace

// handoverFailed reports a handover that failed, after done went out. If
// login has ended meanwhile (it exited after redirect's check), the
// failure is only logged: the redirect already had its one reply, and a
// login that ended takes no URL. The wait covers the moment between the
// exit and watch seeing it, and a login still finishing after its
// listener closed.
func (a *adapter) handoverFailed(p *proc, msg string) {
	select {
	case <-p.done:
		a.logf("redirect: login had ended: " + msg)
	case <-time.After(handoverGrace):
		a.emit(event{"event": "error", "message": msg})
	}
}

// load loads u in login's listener, as the browser does.
func (a *adapter) load(ctx context.Context, p *proc, u *url.URL) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err == nil {
		var resp *http.Response
		if resp, err = a.http.Do(req); err == nil {
			defer resp.Body.Close()
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
			// A 400 is login's refusal, such as of another state (S-L1):
			// login was handed the URL, and goes on waiting.
			a.logf("redirect: login's listener answered " + resp.Status + ": " + strings.TrimSpace(string(body)))
			return
		}
	}
	a.handoverFailed(p, "loading the redirect: "+err.Error())
}

// start runs apron-tui with args, with its own home, config, and state.
func (a *adapter) start(name string, args ...string) (*proc, error) {
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, a.cfg.bin, args...)
	// Interrupt first, as Ctrl+C would; killed if it lingers.
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 3 * time.Second
	cmd.Dir = a.home()
	cmd.Env = append([]string{
		"HOME=" + a.home(),
		"XDG_CONFIG_HOME=" + a.configHome(),
		"XDG_STATE_HOME=" + a.stateHome(),
		"PATH=" + os.Getenv("PATH"),
		"TMPDIR=" + os.TempDir(),
	}, a.cfg.env...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	cmd.Stdout = a.lg.Writer() // tail prints nothing here: no rooms
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	p := &proc{name: name, cmd: cmd, stdin: stdin, cancel: cancel, done: make(chan struct{})}
	go a.watch(p, stderr)
	return p, nil
}

// watch reads p's stderr until it ends, reports each link as open_url,
// and reports a login that fails as stopped.
func (a *adapter) watch(p *proc, stderr io.Reader) {
	defer close(p.done)
	sc := bufio.NewScanner(stderr)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		a.lg.Printf("%s: %s", sanitize.Line(p.name), sanitize.Line(line))
		if strings.TrimSpace(line) != "" {
			p.mu.Lock()
			p.last = strings.TrimSpace(line)
			p.mu.Unlock()
		}
		if p.name == "login" {
			if link, ok := linkIn(line); ok {
				a.emit(event{"event": "open_url", "url": link})
			}
		}
	}
	err := p.cmd.Wait()
	p.mu.Lock()
	p.ended = true
	stopped, last := p.stopped, p.last
	p.mu.Unlock()
	if stopped {
		return
	}
	if err == nil {
		return
	}
	reason := last
	if reason == "" {
		reason = err.Error()
	}
	if p.name == "login" {
		a.emit(event{"event": "stopped", "reason": reason})
		return
	}
	// A tail that fails, such as on a refused token, is said at once: the
	// driver would otherwise wait for a connection that never comes.
	a.emit(event{"event": "error", "message": p.name + " ended: " + reason})
}

// loginGrace is how long connect lets a running login end by itself.
const loginGrace = 3 * time.Second

// settle waits a moment for a running login to end, such as one that has
// its sign-in result and is storing it.
func (a *adapter) settle() {
	a.mu.Lock()
	p := a.login
	a.mu.Unlock()
	if p == nil {
		return
	}
	select {
	case <-p.done:
	case <-time.After(loginGrace):
	}
}

// linkIn returns the sign-in link of a line of login's text: login prints
// it alone on its line, from column 0 (docs/DESIGN.md §7.3 "The text").
// Any URL scheme counts, so that a link that login should have refused,
// such as javascript:, still reaches the driver and fails its check.
func linkIn(line string) (string, bool) {
	if !uriScheme.MatchString(line) {
		return "", false
	}
	if strings.ContainsFunc(line, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return "", false
	}
	return line, true
}

// uriScheme is a scheme and its colon at the start (RFC 3986 §3.1).
var uriScheme = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:.`)

// stop ends the process in *slot, if any, and waits for it.
func (a *adapter) stop(slot **proc) {
	a.mu.Lock()
	p := *slot
	*slot = nil
	a.mu.Unlock()
	if p == nil {
		return
	}
	p.mu.Lock()
	p.stopped = true
	p.mu.Unlock()
	p.stdin.Close()
	p.cancel()
	<-p.done
}

// stopAll ends tail, login, and the held connection.
func (a *adapter) stopAll() {
	a.mu.Lock()
	a.gen++
	a.mu.Unlock()
	a.stop(&a.login)
	a.stop(&a.tail)
	a.mu.Lock()
	b := a.held
	a.held = nil
	a.mu.Unlock()
	b.Close()
}
