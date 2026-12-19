package auth

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

// donePage is what the browser shows after the redirect: fixed text, with
// no server data (docs/DESIGN.md §7.3, S-L1).
// The redirect may carry a decline or an error, so it does not say
// "signed in": the terminal tells the outcome.
const donePage = "The sign-in answer reached apron-tui. Go back to the terminal to see the result; you can close this tab.\n"

// Listener is the loopback listener that receives the redirect
// (docs/DESIGN.md §7.3 step 4 and "The loopback listener", S-L1):
//
//   - GET /callback with the current attempt's state delivers the query,
//     whether it carries code or error;
//   - a wrong or missing state gets 400, and the listener keeps listening;
//   - any other path gets 404.
type Listener struct {
	ln  net.Listener
	srv *http.Server
	got chan url.Values

	mu      sync.Mutex
	attempt *Attempt
	conns   map[net.Conn]http.ConnState // each open connection's last state
	active  int                         // connections in StateActive
	idle    chan struct{}               // closed when active drops to 0 while closing
}

// Listen binds 127.0.0.1:port; port 0 picks a free port. A port that is
// taken is an error: the sign-in aborts and never continues on a port that
// someone else holds (S-L1).
func Listen(port int) (*Listener, error) {
	if port < 0 || port > 65535 {
		return nil, fmt.Errorf("callback port %d is not a port number", port)
	}
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return nil, fmt.Errorf("cannot listen on 127.0.0.1:%d for the sign-in redirect: %w", port, err)
	}
	l := &Listener{ln: ln, got: make(chan url.Values, 1), conns: map[net.Conn]http.ConnState{}}
	l.srv = &http.Server{
		Handler:           http.HandlerFunc(l.serve),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    16 << 10,
		// Nothing goes to stderr from here: the terminal is written only by
		// internal/out and internal/notify (V-S-5).
		ErrorLog:  log.New(io.Discard, "", 0),
		ConnState: l.connState,
	}
	go func() { _ = l.srv.Serve(ln) }()
	return l, nil
}

// RedirectURI is http://127.0.0.1:<port>/callback.
func (l *Listener) RedirectURI() string {
	return "http://" + l.ln.Addr().String() + "/callback"
}

// Port is the port that the listener holds.
func (l *Listener) Port() int { return l.ln.Addr().(*net.TCPAddr).Port }

// Expect sets the attempt whose state completes the wait. A redirect of an
// earlier attempt gets 400 from then on.
func (l *Listener) Expect(a *Attempt) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.attempt = a
	// A redirect of the earlier attempt that was not taken is dropped. serve
	// sends under the same lock, so none can arrive after this.
	select {
	case <-l.got:
	default:
	}
}

// Redirects delivers the query of each redirect with the current state.
// Check it with Attempt.Check.
func (l *Listener) Redirects() <-chan url.Values { return l.got }

// closeWait bounds how long Close waits for a page that is being sent.
const closeWait = 2 * time.Second

// connState keeps each connection's state and counts the connections in
// StateActive, each once, whatever states the others pass through: a
// connection that goes idle and is then closed by Close, or one that closes
// unused, must not count down a second time. A connection leaves StateActive
// when its request ends: to idle once its response is written, or to closed
// or hijacked, with or without a response (a reset mid-request, a read
// timeout). An entry is removed on StateClosed and StateHijacked.
func (l *Listener) connState(c net.Conn, st http.ConnState) {
	l.mu.Lock()
	defer l.mu.Unlock()
	prev, known := l.conns[c]
	if known && prev == http.StateActive {
		l.active--
	}
	switch st {
	case http.StateClosed, http.StateHijacked:
		delete(l.conns, c)
	case http.StateActive:
		l.conns[c] = st
		l.active++
	default:
		l.conns[c] = st
	}
	if l.active == 0 && l.idle != nil {
		close(l.idle)
		l.idle = nil
	}
}

// Close stops the listener. It is called when the wait ends. The page of a
// redirect that is still being sent is finished first (for at most
// closeWait), so the browser that delivered the redirect does not get a
// broken connection. Only connections that serve a request are waited for,
// each once by its own state (connState): not a spare one that a browser
// opened and never used, which http.Server.Shutdown would wait out.
func (l *Listener) Close() error {
	l.srv.SetKeepAlivesEnabled(false)
	l.mu.Lock()
	var wait chan struct{}
	if l.active > 0 && l.idle == nil {
		l.idle = make(chan struct{})
	}
	wait = l.idle
	l.mu.Unlock()
	if wait != nil {
		t := time.NewTimer(closeWait)
		select {
		case <-wait:
		case <-t.C:
		}
		t.Stop()
	}
	err := l.srv.Close()
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}

func (l *Listener) serve(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'")
	if r.URL.Path != "/callback" {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if r.Method != http.MethodGet {
		h.Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	q := lenientQuery(r.URL.RawQuery)
	if !l.deliver(q) {
		http.Error(w, "this is not the redirect of the sign-in that is waiting", http.StatusBadRequest)
		return
	}
	_, _ = w.Write([]byte(donePage))
}

// deliver passes q on if it has the current attempt's state. It checks and
// sends under the lock, so a redirect of an attempt that Expect replaced is
// never delivered.
func (l *Listener) deliver(q url.Values) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	a := l.attempt
	if a == nil || len(q["state"]) != 1 || !a.HasState(q.Get("state")) {
		return false
	}
	select {
	case l.got <- q:
	default: // one is waiting already, such as from a reload
	}
	return true
}
