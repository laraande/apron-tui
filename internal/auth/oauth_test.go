package auth

import (
	"bytes"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/addr"
)

// RFC 7636 appendix B.
func TestPKCEVector(t *testing.T) {
	const verifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	if got, want := Challenge(verifier), "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"; got != want {
		t.Errorf("Challenge = %q, want %q", got, want)
	}
	// The verifier of appendix B is the base64url of these 32 octets: the
	// form secret produces.
	octets := []byte{116, 24, 223, 180, 151, 153, 224, 37, 79, 250, 96, 125, 216, 173,
		187, 186, 22, 212, 37, 77, 105, 214, 191, 240, 91, 88, 5, 88, 83,
		132, 141, 121}
	got, err := secret(bytes.NewReader(octets))
	if err != nil || got != verifier {
		t.Errorf("secret = %q, %v; want %q", got, err, verifier)
	}
}

func TestSecretShape(t *testing.T) {
	re := regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	a, err := NewAttempt(External{URL: "https://chat.example/passkey"}, "wss://chat.example/ws", "http://127.0.0.1:1/callback")
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewAttempt(External{URL: "https://chat.example/passkey"}, "wss://chat.example/ws", "http://127.0.0.1:1/callback")
	if err != nil {
		t.Fatal(err)
	}
	if !re.MatchString(a.state) || !re.MatchString(a.verifier) {
		t.Errorf("state %q or verifier %q is not 43 base64url characters", a.state, a.verifier)
	}
	if a.state == b.state || a.verifier == b.verifier || a.state == a.verifier {
		t.Error("secrets repeat")
	}
	if _, err := secret(bytes.NewReader(make([]byte, 31))); err == nil {
		t.Error("a short read made a secret")
	}
}

// N8: the origin comes from the normalized address, so a default port that
// was written in the address is not in it. A ws:// address on another host
// has an https origin (§4.12.1).
func TestN8_OriginDropsDefaultPort(t *testing.T) {
	tests := []struct{ addr, want string }{
		{"wss://chat.example:443/ws", "https://chat.example"},
		{"wss://Chat.Example/", "https://chat.example"},
		{"wss://chat.example:8443/ws", "https://chat.example:8443"},
		{"ws://127.0.0.1:8080/ws", "http://127.0.0.1:8080"},
		{"ws://localhost/", "http://localhost"},
		{"ws://localhost:80/", "http://localhost"},
		{"ws://[::1]:9000/", "http://[::1]:9000"},
		{"ws://chat.example:8080/", "https://chat.example:8080"},
		// ws:// on port 443 becomes https:// with its default port: dropped.
		{"ws://chat.example:443/ws", "https://chat.example"},
		{"ws://127.0.0.1:443/", "http://127.0.0.1:443"},
		{"wss://127.0.0.1:9443/", "https://127.0.0.1:9443"},
		{"wss://b\u00fccher.example/", "https://xn--bcher-kva.example"},
	}
	for _, tt := range tests {
		addr, err := addr.Normalize(tt.addr)
		if err != nil {
			t.Fatalf("Normalize(%q): %v", tt.addr, err)
		}
		got, err := Origin(addr)
		if err != nil || got != tt.want {
			t.Errorf("Origin(%q) = %q, %v; want %q", addr, got, err, tt.want)
		}
	}
	for _, bad := range []string{"https://chat.example/", "wss:///x", "::"} {
		if _, err := Origin(bad); err == nil {
			t.Errorf("Origin(%q) succeeded", bad)
		}
	}
}

func TestCheckPageURLHost(t *testing.T) {
	u, err := CheckPageURL("https://Chat.Example:8443/passkey")
	if err != nil || u.Host != "chat.example:8443" {
		t.Errorf("host %v, %v", u, err)
	}
	u, err = CheckPageURL("https://b\u00fccher.example/passkey")
	if err != nil || u.Host != "xn--bcher-kva.example" {
		t.Errorf("international host %v, %v", u, err)
	}
}

func TestCheckPageURL(t *testing.T) {
	tests := []struct {
		in   string
		want error
	}{
		{"https://chat.example/passkey?action=login", nil},
		{"https://chat.example:8443/oauth/authorize", nil},
		{"http://127.0.0.1:8080/passkey", nil},
		{"http://localhost/passkey", nil},
		{"http://[::1]/passkey", nil},
		{"http://chat.example/passkey", ErrPageScheme},
		{"http://127.0.0.1.nip.io/passkey", ErrPageScheme}, // S-L12
		{"javascript:alert(1)", ErrPageInvalid},
		{"data:text/html,x", ErrPageInvalid},
		{"ftp://chat.example/", ErrPageScheme},
		{"//chat.example/passkey", ErrPageScheme},
		{"/passkey", ErrPageInvalid},
		{"https://", ErrPageInvalid},
		{"https://:443/", ErrPageInvalid},
		// S-M4: userinfo makes the host hard to read.
		{"https://chat.example@evil.example/passkey", ErrPageUserinfo},
		{"https://user:pw@chat.example/", ErrPageUserinfo},
		{"https://chat.example/%zz", ErrPageInvalid},
		// A host that is not a host name.
		{"https://chat.$(id).example/p", ErrPageInvalid},
		{"https://chat.example'x/p", ErrPageInvalid},
		{"https://chat_example.com/p", ErrPageInvalid},
	}
	for _, tt := range tests {
		_, err := CheckPageURL(tt.in)
		if !errors.Is(err, tt.want) {
			t.Errorf("CheckPageURL(%q) = %v, want %v", tt.in, err, tt.want)
		}
	}
}

// fixedRand gives the RFC 7636 octets for the state and 32 bytes of 0x01
// for the verifier.
func fixedRand() *bytes.Reader {
	b := make([]byte, 64)
	for i := range b {
		b[i] = byte(i)
	}
	return bytes.NewReader(b)
}

func TestAttemptURL(t *testing.T) {
	a, err := newAttempt(External{URL: "https://chat.example/passkey?action=login&scope=x+y"},
		"wss://chat.example/ws", "http://127.0.0.1:41234/callback", fixedRand())
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(a.URL())
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "https" || u.Host != "chat.example" || u.Path != "/passkey" {
		t.Errorf("URL = %q: the page changed", a.URL())
	}
	q := u.Query()
	want := map[string]string{
		"action":                "login",
		"scope":                 "x y",
		"response_type":         "code",
		"client_id":             "io.github.laraande.apron-tui", // decision 11
		"redirect_uri":          "http://127.0.0.1:41234/callback",
		"code_challenge":        Challenge(a.Verifier()),
		"code_challenge_method": "S256",
		"state":                 a.state,
		"resource":              "https://chat.example",
	}
	for k, v := range want {
		if q[k] == nil || len(q[k]) != 1 || q[k][0] != v {
			t.Errorf("%s = %q, want [%q]", k, q[k], v)
		}
	}
	if len(q) != len(want) {
		t.Errorf("query %v has extra parameters", q)
	}
	if a.RedirectURI() != "http://127.0.0.1:41234/callback" {
		t.Errorf("RedirectURI = %q", a.RedirectURI())
	}
	if strings.Contains(a.URL(), a.Verifier()) {
		t.Error("the verifier is in the page URL")
	}
}

// S-L4: whatever the server's query holds, it is encoded again, so no
// character that a shell acts on survives in what is printed. Parameters
// that this client sets are replaced, never repeated.
func TestAttemptURLReencodesServerQuery(t *testing.T) {
	ext := External{URL: "https://chat.example/passkey?x=$(touch%20/tmp/p)&y=`id`&state=evil&client_id=evil&redirect_uri=https://evil.example/&resource=https://evil.example&code_challenge_method=plain&z=a;b&w=%zz#frag"}
	a, err := newAttempt(ext, "wss://chat.example/ws", "http://127.0.0.1:41234/callback", fixedRand())
	if err != nil {
		t.Fatal(err)
	}
	raw := a.URL()
	// & separates the parameters; every other shell-active character is
	// percent-encoded.
	_, query, _ := strings.Cut(raw, "?")
	if strings.ContainsAny(query, "$`;()# '\"\\|<>{}*?!~") {
		t.Errorf("URL holds a shell-active character: %q", raw)
	}
	u, _ := url.Parse(raw)
	q := u.Query()
	if q.Get("x") != "$(touch /tmp/p)" || q.Get("y") != "`id`" {
		t.Errorf("server parameters lost: %v", q)
	}
	for k, v := range map[string]string{
		"state": a.state, "client_id": ClientID, "redirect_uri": "http://127.0.0.1:41234/callback",
		"resource": "https://chat.example", "code_challenge_method": "S256",
	} {
		if len(q[k]) != 1 || q[k][0] != v {
			t.Errorf("%s = %q, want only %q", k, q[k], v)
		}
	}
	// A pair that url.ParseQuery refuses is kept too (§4.12.1), and
	// encoded again.
	if q.Get("z") != "a;b" || q.Get("w") != "%zz" {
		t.Errorf("broken pairs: z=%q w=%q", q.Get("z"), q.Get("w"))
	}
	if u.Fragment != "" {
		t.Errorf("fragment kept: %q", u.Fragment)
	}
}

func TestNewAttemptRefuses(t *testing.T) {
	if _, err := NewAttempt(External{URL: "https://a@chat.example/"}, "wss://chat.example/", "http://127.0.0.1:1/callback"); !errors.Is(err, ErrPageUserinfo) {
		t.Errorf("userinfo: %v", err)
	}
	if _, err := NewAttempt(External{URL: "https://chat.example/"}, "https://chat.example/", "http://127.0.0.1:1/callback"); err == nil {
		t.Error("an address that is not ws or wss was taken")
	}
	if _, err := newAttempt(External{URL: "https://chat.example/"}, "wss://chat.example/", "http://127.0.0.1:1/callback", bytes.NewReader(nil)); err == nil {
		t.Error("no randomness, but an attempt")
	}
	if _, err := newAttempt(External{URL: "https://chat.example/"}, "wss://chat.example/", "http://127.0.0.1:1/callback", bytes.NewReader(make([]byte, 40))); err == nil {
		t.Error("too little randomness for the verifier, but an attempt")
	}
}

func TestCheck(t *testing.T) {
	a, err := newAttempt(External{URL: "https://chat.example/passkey"}, "wss://chat.example/ws",
		"http://127.0.0.1:41234/callback", fixedRand())
	if err != nil {
		t.Fatal(err)
	}
	other, _ := newAttempt(External{URL: "https://chat.example/passkey"}, "wss://chat.example/ws",
		"http://127.0.0.1:41234/callback", bytes.NewReader(bytes.Repeat([]byte{9}, 64)))
	st := a.state
	tests := []struct {
		name string
		q    string
		code string
		err  error
	}{
		{"code", "code=C1&state=" + st, "C1", nil},
		{"iss of the server", "code=C1&state=" + st + "&iss=https://chat.example", "C1", nil},
		{"iss with default port", "code=C1&state=" + st + "&iss=https://Chat.Example:443/", "C1", nil},
		{"no state", "code=C1", "", ErrNoState},
		{"empty state", "code=C1&state=", "", ErrStaleState},
		{"stale state", "code=C1&state=" + other.state, "", ErrStaleState},
		// The state comes first: an error of a stranger's redirect is not read.
		{"error with stale state", "error=access_denied&state=" + other.state, "", ErrStaleState},
		{"declined", "error=access_denied&state=" + st, "", ErrDeclined},
		{"declined beats code", "error=access_denied&code=C1&state=" + st, "", ErrDeclined},
		// S-L2: a foreign iss redeems nothing.
		{"foreign iss", "code=C1&state=" + st + "&iss=https://evil.example", "", ErrIssuer},
		{"iss other port", "code=C1&state=" + st + "&iss=https://chat.example:8443", "", ErrIssuer},
		{"iss http", "code=C1&state=" + st + "&iss=http://chat.example", "", ErrIssuer},
		{"iss not a URL", "code=C1&state=" + st + "&iss=chat.example", "", ErrIssuer},
		{"iss empty", "code=C1&state=" + st + "&iss=", "", ErrIssuer},
		{"no code", "state=" + st, "", ErrNoCode},
		{"repeated state", "code=C1&state=" + st + "&state=" + st, "", ErrRepeated},
		{"repeated code", "code=C1&code=C2&state=" + st, "", ErrRepeated},
		{"repeated iss", "code=C1&state=" + st + "&iss=https://chat.example&iss=https://evil.example", "", ErrRepeated},
	}
	for _, tt := range tests {
		q, err := url.ParseQuery(tt.q)
		if err != nil {
			t.Fatal(err)
		}
		code, err := a.Check(q)
		if code != tt.code || !errors.Is(err, tt.err) {
			t.Errorf("%s: Check = %q, %v; want %q, %v", tt.name, code, err, tt.code, tt.err)
		}
	}
	q, _ := url.ParseQuery("error=server_error&state=" + st)
	var fe *FailedError
	if _, err := a.Check(q); !errors.As(err, &fe) || fe.Code != "server_error" {
		t.Errorf("other error: %v", err)
	}
}

// N50: an external.issuer without a path is an origin, and iss is
// compared by origin; one with a path is an issuer identifier, compared
// as a string (RFC 9207 §2.4), apart from a trailing "/".
func TestN50_IssuerComparison(t *testing.T) {
	tests := []struct {
		issuer string
		iss    map[string]bool
	}{
		{"https://id.example", map[string]bool{
			"https://id.example":     true,
			"https://id.example/":    true,
			"https://ID.example:443": true,
			"https://chat.example":   false,
		}},
		{"https://id.example/realm", map[string]bool{
			"https://id.example/realm":   true,
			"https://id.example/realm/":  true,
			"https://id.example":         false,
			"https://id.example/other":   false,
			"https://chat.example/realm": false,
		}},
	}
	for _, tt := range tests {
		a, err := NewAttempt(External{URL: "https://id.example/authorize", Issuer: tt.issuer},
			"wss://chat.example/ws", "http://127.0.0.1:41234/callback")
		if err != nil {
			t.Fatal(err)
		}
		for iss, ok := range tt.iss {
			_, err := a.Check(url.Values{"code": {"C"}, "state": {a.state}, "iss": {iss}})
			if (err == nil) != ok {
				t.Errorf("issuer %q, iss %q: %v", tt.issuer, iss, err)
			}
		}
	}
	// An issuer that is not a URL has no origin: any iss is refused.
	b, _ := NewAttempt(External{URL: "https://id.example/authorize", Issuer: "not a url"},
		"wss://chat.example/ws", "http://127.0.0.1:41234/callback")
	if _, err := b.Check(url.Values{"code": {"C"}, "state": {b.state}, "iss": {"https://id.example"}}); !errors.Is(err, ErrIssuer) {
		t.Errorf("issuer not a URL: %v", err)
	}
}

// N50: a redirect without iss is taken; resource binds the code to the
// server.
func TestN50_MissingIssAccepted(t *testing.T) {
	a, err := NewAttempt(External{URL: "https://chat.example/passkey"}, "wss://chat.example/ws", "http://127.0.0.1:41234/callback")
	if err != nil {
		t.Fatal(err)
	}
	if code, err := a.Check(url.Values{"code": {"C"}, "state": {a.state}}); code != "C" || err != nil {
		t.Errorf("Check = %q, %v", code, err)
	}
}

// The state is checked before any other parameter: a stale redirect with a
// doubled code is stale.
func TestCheckStateFirst(t *testing.T) {
	a, _ := NewAttempt(External{URL: "https://chat.example/passkey"}, "wss://chat.example/ws", "http://127.0.0.1:41234/callback")
	if _, err := a.Check(url.Values{"code": {"C", "D"}, "state": {"old"}}); !errors.Is(err, ErrStaleState) {
		t.Errorf("Check: %v", err)
	}
	if (&Attempt{}).HasState("") {
		t.Error("an empty state matched an attempt without one")
	}
}

func TestOriginOf(t *testing.T) {
	for in, want := range map[string]string{
		"https://A.example:443/x": "https://a.example",
		"http://a.example:80":     "http://a.example",
		"http://a.example:8080":   "http://a.example:8080",
		"https://[::1]:443":       "https://[::1]",
		"https://u@a.example":     "",
		"ftp://a.example":         "",
		"https:///x":              "",
		"mailto:a@b":              "",
		"%":                       "",
	} {
		if got := originOf(in); got != want {
			t.Errorf("originOf(%q) = %q, want %q", in, got, want)
		}
	}
}
