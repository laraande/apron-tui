package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"io"
	"net/url"
	"strings"

	"github.com/laraande/apron-tui/internal/addr"
)

// ClientID is this client's OAuth client_id (§4.12.2 "their own
// client_id, such as their app ID"; docs/DESIGN.md decision 11). It is
// stable once released: a server may remember what a user allowed for it.
const ClientID = "io.github.laraande.apron-tui"

// External is the `external` object of a begin result (§4.12.1).
type External struct {
	URL    string `json:"url"`
	Issuer string `json:"issuer,omitzero"` // absent: the server's origin
}

// Page URL errors. They hold no part of the URL.
var (
	ErrPageScheme   = errors.New("the sign-in page is not an https address")
	ErrPageUserinfo = errors.New("the sign-in page address holds a user name or password")
	ErrPageInvalid  = errors.New("the sign-in page address is not a valid URL")
)

// Origin is the server's origin for an address (§4.12.1), which it
// normalizes first:
// "https://" plus the host and any port of the address, or "http://" for a
// ws:// address on a loopback host. It is worked out from the address that
// the client dialed, never from anything the server sent (§4.12.2).
//
// N8: addr.Normalize has removed a default port, so wss://chat.example:443/ws
// has the origin https://chat.example. A ws:// address on another host has
// the origin https://host[:port], as §4.12.1 says for every address.
func Origin(serverAddr string) (string, error) {
	norm, err := addr.Normalize(serverAddr)
	if err != nil {
		return "", err
	}
	u, err := url.Parse(norm)
	if err != nil || (u.Scheme != "ws" && u.Scheme != "wss") || u.Host == "" {
		return "", addr.ErrInvalid
	}
	scheme := "https"
	if u.Scheme == "ws" && addr.IsLoopback(u.Hostname()) {
		scheme = "http"
	}
	// originOf drops the new scheme's default port: ws://host:443 (with
	// --insecure) has the origin https://host, as iss would carry it.
	o := originOf(scheme + "://" + u.Host)
	if o == "" {
		return "", addr.ErrInvalid
	}
	return o, nil
}

// CheckPageURL parses external.url and refuses it unless it is an absolute
// https URL, or http on a loopback host, with a host and no userinfo
// (§4.12.1; docs/DESIGN.md §7.3 step 2, S-M4).
func CheckPageURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.Host == "" || u.Hostname() == "" {
		return nil, ErrPageInvalid
	}
	switch {
	case u.Scheme == "https":
	case u.Scheme == "http" && addr.IsLoopback(u.Hostname()):
	default:
		return nil, ErrPageScheme
	}
	if u.User != nil {
		return nil, ErrPageUserinfo
	}
	// A host that is not a valid host name (such as chat.$(id).example) is
	// refused; a valid one is shown and opened in its ASCII, lower-case form.
	host, err := addr.Host(u.Hostname())
	if err != nil {
		return nil, ErrPageInvalid
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if p := u.Port(); p != "" {
		host += ":" + p
	}
	u.Host = host
	return u, nil
}

// secret is 32 random bytes in unpadded base64url: 43 characters
// (docs/DESIGN.md §7.3 step 3; RFC 7636 §4.1).
func secret(r io.Reader) (string, error) {
	var b [32]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// Challenge is the PKCE S256 code_challenge of a verifier (RFC 7636 §4.2).
func Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// ourParams are the parameters that §4.12.2 sets. A server's query never
// holds them (§4.12.1); any that it does hold are removed.
var ourParams = []string{
	"response_type", "client_id", "redirect_uri", "code_challenge",
	"code_challenge_method", "state", "resource",
}

// Attempt is one try at a sign-in through a page (§4.10.1, §4.12.2): its
// state, its PKCE verifier, and the page URL to open. A new try (after a
// time-out or a stale paste) is a new Attempt, with new secrets.
type Attempt struct {
	state       string
	verifier    string
	redirectURI string
	issuer      string // what iss must be: an origin, or exactly the issuer
	issuerExact bool
	url         string
}

// NewAttempt builds an attempt for the begin result ext, for the server at
// the normalized address addr, with redirect_uri redirectURI (the loopback
// listener's). Randomness comes from crypto/rand.
func NewAttempt(ext External, addr, redirectURI string) (*Attempt, error) {
	return newAttempt(ext, addr, redirectURI, rand.Reader)
}

func newAttempt(ext External, addr, redirectURI string, r io.Reader) (*Attempt, error) {
	page, err := CheckPageURL(ext.URL)
	if err != nil {
		return nil, err
	}
	origin, err := Origin(addr)
	if err != nil {
		return nil, err
	}
	state, err := secret(r)
	if err != nil {
		return nil, err
	}
	verifier, err := secret(r)
	if err != nil {
		return nil, err
	}
	// §4.12.1, §4.12.3; RFC 9207: iss is the issuer, which is the server's
	// origin when external.issuer is absent (N16). N50: an issuer with a
	// path is an issuer identifier, compared as a string (RFC 9207 §2.4);
	// one without is compared as an origin. An issuer that is not an http
	// or https URL has no origin, so no iss can match it.
	issuer, exact := origin, false
	if ext.Issuer != "" {
		issuer = originOf(ext.Issuer)
		if p := issuerPath(ext.Issuer); issuer != "" && p != "" {
			issuer, exact = issuer+p, true
		}
	}
	// docs/DESIGN.md §7.3 step 5 (S-L4): keep the server's query, remove
	// what we set, and encode the whole query again, so that no character
	// that a shell would act on survives. A fragment has no place in an
	// authorization endpoint (RFC 6749 §3.1) and is dropped.
	q := lenientQuery(page.RawQuery)
	for _, k := range ourParams {
		q.Del(k)
	}
	q.Set("response_type", "code")
	q.Set("client_id", ClientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("code_challenge", Challenge(verifier))
	q.Set("code_challenge_method", "S256")
	q.Set("state", state)
	q.Set("resource", origin)
	u := *page
	u.RawQuery = q.Encode()
	u.ForceQuery = false
	u.Fragment, u.RawFragment = "", ""
	return &Attempt{
		state:       state,
		verifier:    verifier,
		redirectURI: redirectURI,
		issuer:      issuer,
		issuerExact: exact,
		url:         u.String(),
	}, nil
}

// lenientQuery reads a query and keeps a pair that url.ParseQuery refuses
// (a ";", a broken escape): each key and value is unescaped where it can be
// and taken as it is where it cannot. Clients keep the query of
// external.url (§4.12.1), and Encode escapes it again; and a redirect is not
// refused over a parameter that the check does not read.
func lenientQuery(raw string) url.Values {
	q := url.Values{}
	for _, pair := range strings.Split(raw, "&") {
		if pair == "" {
			continue
		}
		k, v, _ := strings.Cut(pair, "=")
		q.Add(unescapeOrKeep(k), unescapeOrKeep(v))
	}
	return q
}

func unescapeOrKeep(s string) string {
	if u, err := url.QueryUnescape(s); err == nil {
		return u
	}
	return s
}

// URL is the page URL to open, with this client's parameters. Show it only
// through sanitize.URL (docs/DESIGN.md §7.3 step 6).
func (a *Attempt) URL() string { return a.url }

// RedirectURI is the redirect_uri of the attempt, for the finish (§4.12.2).
func (a *Attempt) RedirectURI() string { return a.redirectURI }

// Verifier is the PKCE code_verifier, for the finish only. Never log it.
func (a *Attempt) Verifier() string { return a.verifier }

// HasState reports, in constant time, whether state is this attempt's.
func (a *Attempt) HasState(state string) bool {
	if a.state == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(state), []byte(a.state)) == 1
}

// Redirect errors (§4.12.2; docs/DESIGN.md §7.3 step 8).
var (
	// ErrStaleState: the state is not this attempt's. The redirect belongs
	// to an older attempt, or to no attempt of ours at all.
	ErrStaleState = errors.New("this address is from an older sign-in attempt · Enter starts a new one")
	// ErrDeclined: error=access_denied, the user declined.
	ErrDeclined = errors.New("the sign-in was declined")
	// ErrIssuer: iss is not the issuer's origin (S-L2; RFC 9207).
	ErrIssuer = errors.New("the sign-in came back from another server (iss does not match); nothing was redeemed")
	// ErrNoCode: neither code nor error.
	ErrNoCode = errors.New("the address holds no code")
	// ErrRepeated: a parameter that the check reads appears twice.
	ErrRepeated = errors.New("the address holds a sign-in parameter twice")
)

// FailedError is a redirect with an error other than access_denied: a
// failed sign-in (§4.12.2). Code is server data: sanitize it before display.
type FailedError struct{ Code string }

func (e *FailedError) Error() string { return "the sign-in failed: " + e.Code }

// Check checks the query of a redirect and returns the code to redeem
// (§4.12.2; docs/DESIGN.md §7.3 step 8). state is checked first, before
// anything else in the redirect is used, error included. Then error, then
// iss: present, it must have the issuer's origin (N16, S-L2).
func (a *Attempt) Check(q url.Values) (code string, err error) {
	switch {
	case len(q["state"]) > 1:
		return "", ErrRepeated
	case !q.Has("state"):
		return "", ErrNoState
	case !a.HasState(q.Get("state")):
		return "", ErrStaleState
	}
	for _, k := range []string{"code", "error", "iss"} {
		if len(q[k]) > 1 {
			return "", ErrRepeated
		}
	}
	// DESIGN §7.3 step 8 reads error before iss: nothing is redeemed after
	// an error either way.
	if q.Has("error") {
		if q.Get("error") == "access_denied" {
			return "", ErrDeclined
		}
		return "", &FailedError{Code: q.Get("error")}
	}
	// N50: a redirect without iss is taken; resource binds the code to
	// this server (§4.12.2, §4.12.4), and a paste may lose the last
	// parameter.
	if q.Has("iss") {
		iss := originOf(q.Get("iss"))
		if a.issuerExact {
			iss += issuerPath(q.Get("iss"))
		}
		if iss == "" || a.issuer == "" || subtle.ConstantTimeCompare([]byte(iss), []byte(a.issuer)) != 1 {
			return "", ErrIssuer
		}
	}
	code = q.Get("code")
	if code == "" {
		return "", ErrNoCode
	}
	return code, nil
}

// issuerPath is the path of an issuer identifier without a trailing "/":
// "" for an origin such as https://chat.example/.
func issuerPath(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(u.EscapedPath(), "/")
}

// originOf is the origin of an http or https URL, as a browser serializes
// it: lower-case scheme and host, the default port removed. It is "" for
// anything else.
func originOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.User != nil {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	if (scheme != "https" && scheme != "http") || host == "" {
		return ""
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	port := u.Port()
	if (scheme == "https" && port == "443") || (scheme == "http" && port == "80") {
		port = ""
	}
	if port != "" {
		host += ":" + port
	}
	return scheme + "://" + host
}
