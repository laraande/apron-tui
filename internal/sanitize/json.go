package sanitize

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// JSON re-encodes one JSON value as ASCII only: every character outside
// printable ASCII, inside strings, becomes a \u escape, and the value is
// written on one line (docs/DESIGN.md §8.12 `tail --json`, §9.6 debug log).
// So the output can hold no control character, ESC, C1, or bidirectional
// control, whatever the strings held. Invalid UTF-8 and lone surrogates
// become U+FFFD (N29); member order, duplicate names, and numbers are kept
// as they are.
func JSON(v []byte) (Safe, error) {
	// Re-encode token by token: each string is decoded (an invalid byte or
	// a lone surrogate escape becomes U+FFFD) and written again, so the
	// output is valid JSON for any strict reader. Member order, duplicate
	// names, and number text stay as they are.
	opts := []jsontext.Options{jsontext.AllowInvalidUTF8(true), jsontext.AllowDuplicateNames(true)}
	dec := jsontext.NewDecoder(bytes.NewReader(v), opts...)
	var buf bytes.Buffer
	enc := jsontext.NewEncoder(&buf, opts...)
	bad := fmt.Errorf("sanitize: not one JSON value")
	done := false // one whole value has been read
	for {
		tok, err := dec.ReadToken()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil || done {
			return Safe{}, bad
		}
		if tok.Kind() == '"' {
			tok = jsontext.String(strings.ToValidUTF8(tok.String(), "\uFFFD"))
		}
		if err := enc.WriteToken(tok); err != nil {
			return Safe{}, bad
		}
		done = dec.StackDepth() == 0
	}
	if buf.Len() == 0 || dec.StackDepth() != 0 {
		return Safe{}, bad
	}
	return Safe{asciiEscape(bytes.TrimRight(buf.Bytes(), "\n"))}, nil
}

// asciiEscape escapes every byte that is not printable ASCII. In compact
// JSON such bytes occur only inside strings, where a \u escape means the same
// character; the encoder has already escaped C0 controls, quotes, and
// backslashes.
func asciiEscape(b []byte) string {
	var out bytes.Buffer
	out.Grow(len(b))
	for i := 0; i < len(b); {
		c := b[i]
		if c >= 0x20 && c < 0x7f {
			out.WriteByte(c)
			i++
			continue
		}
		r, n := utf8.DecodeRune(b[i:])
		i += n
		if r >= 0x10000 {
			r -= 0x10000
			fmt.Fprintf(&out, `\u%04x\u%04x`, 0xd800+(r>>10), 0xdc00+(r&0x3ff))
			continue
		}
		fmt.Fprintf(&out, `\u%04x`, r)
	}
	return out.String()
}
