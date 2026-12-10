package auth

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func newListener(t *testing.T) (*Listener, *Attempt) {
	t.Helper()
	l, err := Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	a, err := NewAttempt(External{URL: "https://chat.example/passkey"}, "wss://chat.example/ws", l.RedirectURI())
	if err != nil {
		t.Fatal(err)
	}
	l.Expect(a)
	return l, a
}

func get(t *testing.T, raw string) (*http.Response, string) {
	t.Helper()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Get(raw)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func received(l *Listener) (url.Values, bool) {
	select {
	case q := <-l.Redirects():
		return q, true
	case <-time.After(50 * time.Millisecond):
		return nil, false
	}
}

func TestListenerRedirectURI(t *testing.T) {
	l, _ := newListener(t)
	want := "http://127.0.0.1:" + strconv.Itoa(l.Port()) + "/callback"
	if l.RedirectURI() != want || l.Port() == 0 {
		t.Errorf("RedirectURI = %q, want %q", l.RedirectURI(), want)
	}
}

// S-L1: 404 for another path, 400 for a wrong or missing state, and the
// listener still completes afterwards.
func TestListenerAnswers(t *testing.T) {
	l, a := newListener(t)
	base := "http://127.0.0.1:" + strconv.Itoa(l.Port())
	for path, want := range map[string]int{
		"/":                            404,
		"/favicon.ico":                 404,
		"/callback/x?state=" + a.state: 404,
		"/callback":                    400,
		"/callback?code=C":             400,
		"/callback?code=C&state=wrong": 400,
		"/callback?state=" + a.state + "&state=" + a.state: 400,
		"/callback?state=%zz":                              400,
	} {
		resp, body := get(t, base+path)
		if resp.StatusCode != want {
			t.Errorf("%s: %d, want %d", path, resp.StatusCode, want)
		}
		if strings.Contains(body, a.state) {
			t.Errorf("%s: the body holds the state", path)
		}
		if _, ok := received(l); ok {
			t.Errorf("%s: delivered", path)
		}
	}
	resp, err := http.Post(base+"/callback?code=C&state="+a.state, "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST: %d", resp.StatusCode)
	}

	resp, body := get(t, base+"/callback?code=C1&state="+a.state+"&iss=https%3A%2F%2Fchat.example")
	if resp.StatusCode != http.StatusOK || body != donePage {
		t.Errorf("good redirect: %d %q", resp.StatusCode, body)
	}
	for k, v := range map[string]string{
		"Cache-Control":   "no-store",
		"Referrer-Policy": "no-referrer",
		"Content-Type":    "text/plain; charset=utf-8",
	} {
		if got := resp.Header.Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	q, ok := received(l)
	if !ok {
		t.Fatal("nothing delivered")
	}
	if code, err := a.Check(q); code != "C1" || err != nil {
		t.Errorf("Check = %q, %v", code, err)
	}
}

// A parameter that url.ParseQuery refuses does not hide the redirect.
func TestListenerLenientQuery(t *testing.T) {
	l, a := newListener(t)
	resp, _ := get(t, l.RedirectURI()+"?error=server_error&error_description=a;b&state="+a.state)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	q, ok := received(l)
	if !ok {
		t.Fatal("nothing delivered")
	}
	var fe *FailedError
	if _, err := a.Check(q); !errors.As(err, &fe) {
		t.Errorf("Check: %v", err)
	}
}

// An error redirect with our state completes the wait too, and the page
// does not say "signed in".
func TestListenerDeliversError(t *testing.T) {
	l, a := newListener(t)
	resp, _ := get(t, l.RedirectURI()+"?error=access_denied&state="+a.state)
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status %d", resp.StatusCode)
	}
	if strings.Contains(strings.ToLower(donePage), "signed in") {
		t.Errorf("page claims a sign-in: %q", donePage)
	}
	q, ok := received(l)
	if !ok {
		t.Fatal("nothing delivered")
	}
	if _, err := a.Check(q); !errors.Is(err, ErrDeclined) {
		t.Errorf("Check: %v", err)
	}
}

// A new attempt: the old state gets 400, and an undelivered redirect of
// the old attempt is dropped.
func TestListenerNewAttempt(t *testing.T) {
	l, a := newListener(t)
	get(t, l.RedirectURI()+"?code=C&state="+a.state)
	// A second good redirect (a reload) still gets the page, but only one
	// is delivered.
	if resp, _ := get(t, l.RedirectURI()+"?code=C&state="+a.state); resp.StatusCode != http.StatusOK {
		t.Errorf("reload: %d", resp.StatusCode)
	}
	b, err := NewAttempt(External{URL: "https://chat.example/passkey"}, "wss://chat.example/ws", l.RedirectURI())
	if err != nil {
		t.Fatal(err)
	}
	l.Expect(b)
	if _, ok := received(l); ok {
		t.Error("the old attempt's redirect was kept")
	}
	if resp, _ := get(t, l.RedirectURI()+"?code=C&state="+a.state); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("old state: %d", resp.StatusCode)
	}
	get(t, l.RedirectURI()+"?code=C2&state="+b.state)
	if q, ok := received(l); !ok || q.Get("code") != "C2" {
		t.Errorf("new attempt: %v %v", q, ok)
	}
}

func TestListenerNoAttempt(t *testing.T) {
	l, err := Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if resp, _ := get(t, l.RedirectURI()+"?code=C&state=x"); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("no attempt: %d", resp.StatusCode)
	}
}

// S-L1: a taken --callback-port aborts.
func TestListenTakenPort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	if l, err := Listen(port); err == nil {
		l.Close()
		t.Fatal("listened on a taken port")
	} else if !strings.Contains(err.Error(), strconv.Itoa(port)) {
		t.Errorf("error does not name the port: %v", err)
	}
	for _, bad := range []int{-1, 65536} {
		if _, err := Listen(bad); err == nil {
			t.Errorf("Listen(%d) succeeded", bad)
		}
	}
}

func TestListenerClose(t *testing.T) {
	l, _ := newListener(t)
	uri := l.RedirectURI()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Errorf("second Close: %v", err)
	}
	if _, err := http.Get(uri); err == nil {
		t.Error("still listening after Close")
	}
}

// The page of the redirect that ends the wait reaches the browser, even
// when the listener is closed as soon as the redirect is delivered.
// A spare connection that a browser opened and never used does not hold up
// Close.
func TestListenerCloseIgnoresSpareConnection(t *testing.T) {
	l, _ := newListener(t)
	spare, err := net.Dial("tcp", l.ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer spare.Close()
	time.Sleep(50 * time.Millisecond) // the server has accepted it
	start := time.Now()
	l.Close()
	if d := time.Since(start); d > closeWait/2 {
		t.Errorf("Close took %v", d)
	}
}

func TestListenerCloseFinishesPage(t *testing.T) {
	for range 300 {
		l, a := newListener(t)
		go func() {
			<-l.Redirects()
			l.Close()
		}()
		resp, body := get(t, l.RedirectURI()+"?code=C&state="+a.state)
		if resp.StatusCode != http.StatusOK || body != donePage {
			t.Fatalf("status %d, body %q", resp.StatusCode, body)
		}
	}
}
