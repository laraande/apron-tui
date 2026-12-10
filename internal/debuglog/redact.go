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
)

const redacted = "[redacted]"

// secretKeys are redacted wherever they appear (docs/DESIGN.md §9.6):
// credentials of every sign-in scheme (§3.2, §4.10, §4.11, §4.12) and the
// write capability of an embed (§4.8.3).
var secretKeys = map[string]bool{
	"token":         true,
	"code_verifier": true,
	"credential":    true,
	"write_url":     true,
	"state":         true,
}

// secretParam matches a credential in a query or fragment inside a string:
// token=... in an invite link (A.4), code= and state= in a sign-in redirect
// (§4.12.2), token= and state= in an email link (§4.11.2).
var secretParam = regexp.MustCompile(`(?i)\b((?:token|code|state|code_verifier)=)[^&#\s"]*`)

// Redact returns frame as one line of JSON with every secret of
// docs/DESIGN.md §9.6 removed:
//
//   - token, code_verifier, credential, write_url, and state, at any depth,
//     become "[redacted]" (state also where it is not a secret, such as a
//     setting's value: the rule is by key); so does code, except a number
//     directly inside an error object (the code of an error, §1.1, is not
//     a secret);
//   - every url and avatar keeps only its origin (hosted embed, og, and
//     avatar URLs are capabilities, §4.8.2, §4.8.7);
//   - token=, code=, state=, and code_verifier= in any string are
//     redacted;
//   - the value of every ext object becomes its key names and sizes.
//
// The result is not yet ASCII-escaped. A frame that is not one JSON value
// returns an error; the caller logs its length only.
func Redact(frame []byte) ([]byte, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(frame), jsontext.AllowInvalidUTF8(true), jsontext.AllowDuplicateNames(true))
	var out bytes.Buffer
	enc := jsontext.NewEncoder(&out, jsontext.AllowInvalidUTF8(true), jsontext.AllowDuplicateNames(true))
	if err := copyValue(dec, enc, ""); err != nil {
		return nil, err
	}
	if _, err := dec.ReadToken(); !errors.Is(err, io.EOF) {
		return nil, errors.New("debuglog: more than one value, or trailing bytes")
	}
	return bytes.TrimRight(out.Bytes(), "\n"), nil
}

// copyValue copies one value; parent is the member name it is the value of.
func copyValue(dec *jsontext.Decoder, enc *jsontext.Encoder, parent string) error {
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
			if err := copyMember(name.String(), parent, dec, enc); err != nil {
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
			if err := copyValue(dec, enc, ""); err != nil {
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
		return enc.WriteToken(jsontext.String(secretParam.ReplaceAllString(tok.String(), "${1}"+redacted)))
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

func copyMember(name, parent string, dec *jsontext.Decoder, enc *jsontext.Encoder) error {
	switch {
	case secretKeys[name], name == "code" && (dec.PeekKind() != '0' || parent != "error"):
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
		return copyValue(dec, enc, name)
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
