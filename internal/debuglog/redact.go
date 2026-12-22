// Package debuglog writes the --debug log: every frame in both directions,
// redacted, plus the client's diagnostics (docs/DESIGN.md §9.6, S-M7).
package debuglog

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"io"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const redacted = "[redacted]"

// secretNames are the names of a secret (docs/DESIGN.md §9.6): credentials
// of every sign-in scheme (§3.2, §4.10, §4.11, §4.12) and the write
// capability of an embed (§4.8.3). Both rules, by member name and by name
// inside a string, are built from it. A name of two words is also found with
// a hyphen or with nothing between them (camel case).
const secretNames = `token|code[_-]?verifier|code|state|credential|write[_-]?url`

// secretMember matches a member name that is one of secretNames or ends in
// one, in any case.
var secretMember = regexp.MustCompile(`(?i)(?:` + secretNames + `)$`)

// ownNames are the members of the client's own log line, at its top level,
// that end in a secret's name and are not one.
var ownNames = map[string]bool{"conn_state": true, "close_code": true}

// secretParam matches a secret's name inside a string and what stands
// between it and the value: token=... in an invite link (A.4), code= and
// state= in a sign-in redirect (§4.12.2), token= and state= in an email link
// (§4.11.2), and the same names in an error message that quotes a request. A
// name may end a longer one (access_token), or be in camel case or with a
// hyphen (secretNames). The separator is = (the first group; also ==, ===,
// !=, := and =>, and percent-encoded any number of times), after the name or
// its closing quote, or, as in JSON, the closing quote and a colon. The
// second group is the quote that opens the value, with the backslashes
// before it.
var secretParam = regexp.MustCompile(`(?i)(?:` + secretNames + `)` +
	`(?:(?:\\*["'])?\s*([!:]?=+>?|%(?:25)*3D)|\\*["']\s*:)\s*(\\*["'])?`)

const (
	whiteSpace = " \t\n\f\r"
	// The bytes that end a value not in quotes, after = and after a colon.
	paramEnds  = "&#\"" + whiteSpace
	memberEnds = ",}]" + whiteSpace
	// The bytes that can follow a value's closing quote.
	quoteEnds = "&#,}]" + whiteSpace
	// The bytes that can follow the double quote that ends both a value not
	// in quotes and the text around it ("/?token=...").
	textEnds = ",}]):;.&#" + whiteSpace
	// The bytes that a plain value not in quotes is made of.
	bareBytes = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789" +
		"-._~%+/=:@!$*;,?)]}"
	// The bytes that open a quoted or structured value.
	openers = "\"'`\\{[(<"
)

// redactString returns s with the value after each secretParam replaced by
// "[redacted]", in one pass: the search for the next name, which each value
// needs too, starts where the last one ended.
func redactString(s string) string {
	var out strings.Builder
	value := 0 // the length of the secret that s starts with
	m := secretParam.FindStringSubmatchIndex(s)
	for m != nil {
		quote, param := "", m[2] >= 0
		if m[4] >= 0 {
			quote = s[m[4]:m[5]]
		}
		out.WriteString(s[value:m[1]])
		out.WriteString(redacted)
		s = s[m[1]:]
		value = valueLen(s, quote, param)
		m = secretParam.FindStringSubmatchIndex(s)
		if m != nil && m[0] < value {
			return out.String() // a name inside the value: not plain
		}
	}
	out.WriteString(s[value:])
	return out.String()
}

// valueLen returns the length of the secret value that s starts with; quote
// is what opened it, or "", and param says that it follows an = and not a
// colon. A value that is not plainly quoted or plainly bare is all of s:
//
//   - plainly quoted: one quote, without backslashes, opened it, and the same
//     quote closes it (a backslash escapes the next byte) in front of
//     quoteEnds or the end of s;
//   - plainly bare: only bareBytes up to a byte of paramEnds or memberEnds,
//     and nothing after it goes on with the secret (plainAfter).
func valueLen(s, quote string, param bool) int {
	switch {
	case quote == "":
		ends := memberEnds
		if param {
			ends = paramEnds
		}
		n := strings.IndexAny(s, ends)
		if n < 0 {
			n = len(s)
		}
		if strings.TrimLeft(s[:n], bareBytes) == "" && plainAfter(s[n:]) {
			return n
		}
	case len(quote) == 1:
		ends := quoteEnds
		if quote == "'" && param {
			ends = paramEnds // , } and ] may be part of a query's value
		}
		for i := 0; i < len(s); i++ {
			switch s[i] {
			case '\\':
				i++
			case quote[0]:
				if i+1 == len(s) || strings.IndexByte(ends, s[i+1]) >= 0 {
					return i
				}
				return len(s)
			}
		}
	}
	return len(s)
}

// plainAfter says whether s, which follows a value not in quotes, does not
// go on with the secret, as in b"...", &{...} or r#"..."#. A ( after white
// space opens a remark: token=... (request a1).
func plainAfter(s string) bool {
	if after, ok := strings.CutPrefix(s, `"`); ok {
		return after == "" || strings.IndexByte(textEnds, after[0]) >= 0
	}
	next := strings.TrimLeft(s, "&#"+whiteSpace)
	if next == "" || strings.IndexByte(openers, next[0]) < 0 {
		return true
	}
	run := s[:len(s)-len(next)]
	return next[0] == '(' && strings.TrimRight(run, whiteSpace) != run
}

// Redact returns frame as one line of JSON with every secret of
// docs/DESIGN.md §9.6 removed:
//
//   - the value of a member named token, code, state, code_verifier,
//     credential, or write_url (in any case or camel case, or with a hyphen:
//     code-verifier, write-url; also ending a longer name, such as
//     access_token), at any depth and of any kind, becomes "[redacted]",
//     also where it is not a secret, such as a setting's value or exit_code:
//     the rule is by name. One exception: a number under exactly code,
//     directly inside an object under exactly error (the code of an error,
//     §1.1, is not a secret);
//   - every url and avatar keeps only its origin (hosted embed, og, and
//     avatar URLs are capabilities, §4.8.2, §4.8.7);
//   - in any string value, what follows the name token, code, state,
//     code_verifier, credential, or write_url (in any case or camel case, or
//     with a hyphen, also ending a longer name) and an = (also ==, !=, :=
//     or =>, or percent-encoded: %3D, %253D), or its closing quote and a
//     colon, as in quoted JSON, is redacted: up to its end when the value is
//     plainly quoted or plainly bare (valueLen), else the rest of the string. A
//     secret in another form is not found, such as in percent-encoded or
//     HTML-escaped text, with a quote or = written as \u0022 or \u003d,
//     after a colon when the name has no quotes (token: "..."), after
//     Bearer, alone, in a bare value after a byte that ends it (&sig=... in
//     a write_url=), or in a member's name;
//   - the value of every ext object becomes its key names and sizes.
//
// The result is not yet ASCII-escaped. A frame that is not one JSON value
// returns an error; the caller logs its length only.
func Redact(frame []byte) ([]byte, error) { return redact(frame, false) }

// redact is Redact. With ownLine, frame is a line of the client's own, not a
// frame, and the ownNames among its top-level members keep their values.
func redact(frame []byte, ownLine bool) ([]byte, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(frame), jsontext.AllowInvalidUTF8(true), jsontext.AllowDuplicateNames(true))
	var out bytes.Buffer
	enc := jsontext.NewEncoder(&out, jsontext.AllowInvalidUTF8(true), jsontext.AllowDuplicateNames(true))
	if err := copyValue(dec, enc, "", ownLine); err != nil {
		return nil, err
	}
	if _, err := dec.ReadToken(); !errors.Is(err, io.EOF) {
		return nil, errors.New("debuglog: more than one value, or trailing bytes")
	}
	return bytes.TrimRight(out.Bytes(), "\n"), nil
}

// copyValue copies one value; parent is the member name it is the value of,
// and ownLine says that it is a whole line of the client's own.
func copyValue(dec *jsontext.Decoder, enc *jsontext.Encoder, parent string, ownLine bool) error {
	switch dec.PeekKind() {
	case '{':
		if _, err := dec.ReadToken(); err != nil {
			return err
		}
		if err := enc.WriteToken(jsontext.BeginObject); err != nil {
			return err
		}
		for dec.PeekKind() != '}' {
			name, err := dec.ReadToken()
			if err != nil {
				return err
			}
			if err := enc.WriteToken(name); err != nil {
				return err
			}
			if err := copyMember(name.String(), parent, ownLine, dec, enc); err != nil {
				return err
			}
		}
		if _, err := dec.ReadToken(); err != nil {
			return err
		}
		return enc.WriteToken(jsontext.EndObject)
	case '[':
		if _, err := dec.ReadToken(); err != nil {
			return err
		}
		if err := enc.WriteToken(jsontext.BeginArray); err != nil {
			return err
		}
		for dec.PeekKind() != ']' {
			if err := copyValue(dec, enc, "", false); err != nil {
				return err
			}
		}
		if _, err := dec.ReadToken(); err != nil {
			return err
		}
		return enc.WriteToken(jsontext.EndArray)
	case '"':
		tok, err := dec.ReadToken()
		if err != nil {
			return err
		}
		return enc.WriteToken(jsontext.String(redactString(tok.String())))
	case 0:
		_, err := dec.ReadToken() // reports the syntax error
		if err == nil {
			err = errors.New("debuglog: no value")
		}
		return err
	default:
		tok, err := dec.ReadToken()
		if err != nil {
			return err
		}
		return enc.WriteToken(tok)
	}
}

func copyMember(name, parent string, ownLine bool, dec *jsontext.Decoder, enc *jsontext.Encoder) error {
	errorCode := name == "code" && parent == "error" && dec.PeekKind() == '0'
	switch {
	case secretMember.MatchString(name) && !errorCode && !(ownLine && ownNames[name]):
		if err := dec.SkipValue(); err != nil {
			return err
		}
		return enc.WriteToken(jsontext.String(redacted))
	case name == "url", name == "avatar":
		v, err := dec.ReadValue()
		if err != nil {
			return err
		}
		return enc.WriteToken(jsontext.String(origin(v)))
	case name == "ext":
		v, err := dec.ReadValue()
		if err != nil {
			return err
		}
		return enc.WriteValue(summarize(v))
	default:
		return copyValue(dec, enc, name, false)
	}
}

// origin returns the origin of a URL string, or "[redacted]".
func origin(v jsontext.Value) string {
	if v.Kind() != '"' {
		return redacted
	}
	var s string
	if err := jsonUnquote(v, &s); err != nil {
		return redacted
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return redacted
	}
	return u.Scheme + "://" + u.Host
}

// summarize replaces an ext value by its key names and sizes (an object), or
// by its size.
func summarize(v jsontext.Value) jsontext.Value {
	size := func(n int) jsontext.Value {
		return jsontext.Value(strconv.Quote("[" + strconv.Itoa(n) + " bytes]"))
	}
	if v.Kind() != '{' {
		return size(len(v))
	}
	dec := jsontext.NewDecoder(bytes.NewReader(v), jsontext.AllowInvalidUTF8(true), jsontext.AllowDuplicateNames(true))
	var out bytes.Buffer
	enc := jsontext.NewEncoder(&out, jsontext.AllowInvalidUTF8(true), jsontext.AllowDuplicateNames(true))
	if _, err := dec.ReadToken(); err != nil {
		return size(len(v))
	}
	// Writes into an in-memory encoder cannot fail on a value the decoder read.
	_ = enc.WriteToken(jsontext.BeginObject)
	for dec.PeekKind() != '}' {
		tok, err := dec.ReadToken()
		if err != nil {
			return size(len(v))
		}
		name := tok.String() // the next read voids tok
		val, err := dec.ReadValue()
		if err != nil {
			return size(len(v))
		}
		_ = enc.WriteToken(jsontext.String(name))
		_ = enc.WriteValue(size(len(val)))
	}
	_ = enc.WriteToken(jsontext.EndObject)
	return jsontext.Value(bytes.TrimRight(out.Bytes(), "\n"))
}

func jsonUnquote(v jsontext.Value, s *string) error {
	dec := jsontext.NewDecoder(bytes.NewReader(v), jsontext.AllowInvalidUTF8(true))
	tok, err := dec.ReadToken()
	if err != nil {
		return err
	}
	*s = tok.String()
	return nil
}
