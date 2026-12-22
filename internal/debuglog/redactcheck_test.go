package debuglog

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"strings"
	"testing"
)

// redactCases are frames with what Redact writes for each (good) and what
// a broken one would (bad); FuzzRedact takes each in as a seed. The secrets
// are made up.
var redactCases = []struct{ name, in, good, bad string }{
	{"token", `{"token":"MADE-UP"}`, `{"token":"[redacted]"}`, `{"token":"MADE-UP"}`},
	{"code", `{"code":"MADE-UP"}`, `{"code":"[redacted]"}`, `{"code":"MADE-UP"}`},
	{"code_verifier", `{"code_verifier":"MADE-UP"}`, `{"code_verifier":"[redacted]"}`, `{"code_verifier":"MADE-UP"}`},
	{"credential", `{"credential":{"id":"MADE-UP"}}`, `{"credential":"[redacted]"}`, `{"credential":{"id":"MADE-UP"}}`},
	{"write_url", `{"write_url":"https://up.example/w/MADE-UP"}`, `{"write_url":"[redacted]"}`, `{"write_url":"https://up.example"}`},
	{"state", `{"state":"MADE-UP"}`, `{"state":"[redacted]"}`, `{"state":"MADE-UP"}`},
	{"not a string", `{"token":31337}`, `{"token":"[redacted]"}`, `{"token":31337}`},
	{"null", `{"token":null}`, `{"token":"[redacted]"}`, `{"token":null}`},
	{"part of the value", `{"token":"MADE-UP"}`, `{"token":"[redacted]"}`, `{"token":"[redacted]-UP"}`},
	{"nested arrays", `[[1,[{"a":[{"token":"MADE-UP"}]}]]]`, `[[1,[{"a":[{"token":"[redacted]"}]}]]]`, `[[1,[{"a":[{"token":"MADE-UP"}]}]]]`},
	{"an array as the value", `{"token":["MADE-UP",["MADE-UP"]]}`, `{"token":"[redacted]"}`, `{"token":["[redacted]",["MADE-UP"]]}`},
	{"the second of two names", `{"token":"A","token":"MADE-UP"}`, `{"token":"[redacted]","token":"[redacted]"}`, `{"token":"[redacted]","token":"MADE-UP"}`},
	{"escaped name", `{"\u0074oken":"MADE-UP"}`, `{"token":"[redacted]"}`, `{"token":"MADE-UP"}`},
	{"escaped name kept", `{"\u0074oken":"MADE-UP"}`, `{"token":"[redacted]"}`, `{"\u0074oken":"MADE-UP"}`},
	{"escaped value", `{"token":"\u004dADE-UP"}`, `{"token":"[redacted]"}`, `{"token":"\u004dADE-UP"}`},
	{"a code inside an error's data", `{"error":{"data":{"code":31337}}}`, `{"error":{"data":{"code":"[redacted]"}}}`, `{"error":{"data":{"code":31337}}}`},
	{"a code in an array of errors", `{"error":[{"code":31337}]}`, `{"error":[{"code":"[redacted]"}]}`, `{"error":[{"code":31337}]}`},
	{"a string code in an error", `{"error":{"code":"MADE-UP"}}`, `{"error":{"code":"[redacted]"}}`, `{"error":{"code":"MADE-UP"}}`},
	{"in a string", `{"x":"a?token=MADE-UP&b=1"}`, `{"x":"a?token=[redacted]&b=1"}`, `{"x":"a?token=MADE-UP&b=1"}`},
	{"escaped in a string", `["\u0074oken\u003dMADE-UP"]`, `["token=[redacted]"]`, `["\u0074oken\u003dMADE-UP"]`},
	{"the second in a string", `["?code=A&STATE=MADE-UP"]`, `["?code=[redacted]&STATE=[redacted]"]`, `["?code=[redacted]&STATE=MADE-UP"]`},
	{"a verifier in a string", `["?code_verifier=MADE-UP"]`, `["?code_verifier=[redacted]"]`, `["?code_verifier=MADE-UP"]`},
	{"part of the value in a string", `{"x":"a?token=MADE/UP+A&b=1"}`, `{"x":"a?token=[redacted]&b=1"}`, `{"x":"a?token=[redacted]/UP+A&b=1"}`},
	{"an error's own code", `{"error":{"code":-32001}}`, `{"error":{"code":-32001}}`, `{"error":{"code":"[redacted]"}}`},
	{"a member left out", `{"a":1,"b":2}`, `{"a":1,"b":2}`, `{"a":1}`},
	{"a member renamed", `{"a":1}`, `{"a":1}`, `{"b":1}`},
	{"a member too many", `{"a":1}`, `{"a":1}`, `{"a":1,"b":2}`},
	{"an element too many", `[1]`, `[1]`, `[1,2]`},
}

// leakNames are the members whose values are secrets (docs/DESIGN.md
// §9.6). It and leakParams are the check's own lists, not Redact's
// secretKeys and secretParam, so that a name dropped there is still checked
// here.
var leakNames = map[string]bool{
	"token": true, "code": true, "code_verifier": true,
	"credential": true, "write_url": true, "state": true,
}

// leakParams start a credential inside a string.
var leakParams = []string{"token=", "code=", "state=", "code_verifier="}

// redactLeak reads the frame in and the redacted line out side by side and
// returns what secret of in still shows in out, or "" for none. It skips the
// values of url, avatar and ext, which have rules of their own:
// TestFrameRedaction covers them.
func redactLeak(in, out []byte) string {
	decoder := func(b []byte) *jsontext.Decoder {
		return jsontext.NewDecoder(bytes.NewReader(b), jsontext.AllowInvalidUTF8(true), jsontext.AllowDuplicateNames(true))
	}
	return leakValue(decoder(in), decoder(out), "")
}

// leakValue compares the next value of in and of out; parent is the member
// name they are the value of.
func leakValue(in, out *jsontext.Decoder, parent string) string {
	kind := in.PeekKind()
	if got := out.PeekKind(); got != kind {
		return fmt.Sprintf("a value of kind %v came out as kind %v", kind, got)
	}
	tok, err := in.ReadToken()
	if err != nil {
		return "in: " + err.Error()
	}
	var inString string
	if kind == '"' {
		inString = tok.String() // the next read voids tok
	}
	tok, err = out.ReadToken()
	if err != nil {
		return "out: " + err.Error()
	}
	switch kind {
	case '"':
		if p := leakParam(tok.String()); p != "" {
			return fmt.Sprintf("%s in the string %q", p, inString)
		}
	case '[':
		for in.PeekKind() != ']' {
			if leak := leakValue(in, out, ""); leak != "" {
				return leak
			}
		}
		return leakEnd(in, out)
	case '{':
		for in.PeekKind() != '}' {
			if leak := leakMember(in, out, parent); leak != "" {
				return leak
			}
		}
		return leakEnd(in, out)
	}
	return ""
}

// leakEnd reads the end of an array or object of in from both.
func leakEnd(in, out *jsontext.Decoder) string {
	a, errIn := in.ReadToken()
	if errIn != nil {
		return "in: " + errIn.Error()
	}
	end := a.Kind()
	b, errOut := out.ReadToken()
	if errOut != nil {
		return "out: " + errOut.Error()
	}
	if b.Kind() != end {
		return "out holds more than in"
	}
	return ""
}

// leakMember compares one member of an object that is the value of parent.
func leakMember(in, out *jsontext.Decoder, parent string) string {
	tok, err := in.ReadToken()
	if err != nil {
		return "in: " + err.Error()
	}
	name := tok.String() // decoded, so an escaped name counts
	tok, err = out.ReadToken()
	if err != nil {
		return "out: " + err.Error()
	}
	if tok.Kind() != '"' || tok.String() != name {
		return fmt.Sprintf("the member %q is not in out", name)
	}
	// Skipped: see redactLeak.
	own := name == "url" || name == "avatar" || name == "ext"
	if !own && !leakNames[name] {
		return leakValue(in, out, name)
	}
	// The code of an error (§1.1) is not a secret.
	errorCode := name == "code" && parent == "error" && in.PeekKind() == '0'
	a, err := in.ReadValue()
	if err != nil {
		return "in: " + err.Error()
	}
	b, err := out.ReadValue()
	if err != nil {
		return "out: " + err.Error()
	}
	switch {
	case own:
	case errorCode:
		if !bytes.Equal(a, b) {
			return fmt.Sprintf("the error's code %s came out as %s", a, b)
		}
	default:
		var s []byte
		if b.Kind() == '"' {
			s, err = jsontext.AppendUnquote(nil, b)
		}
		if err != nil || string(s) != "[redacted]" {
			return fmt.Sprintf("the value of %q: %s", name, b)
		}
	}
	return ""
}

// leakParam returns the parameter of s, in any case and at a word boundary,
// whose value is not redacted whole, or "". The value ends where s does, or
// at a &, a #, a quote or white space.
func leakParam(s string) string {
	word := func(c byte) bool {
		return c == '_' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
	}
	for i := range len(s) {
		if i > 0 && word(s[i-1]) {
			continue
		}
		for _, p := range leakParams {
			if len(s)-i < len(p) || !strings.EqualFold(s[i:i+len(p)], p) {
				continue
			}
			rest, ok := strings.CutPrefix(s[i+len(p):], "[redacted]")
			if !ok || rest != "" && !strings.ContainsRune("&#\" \t\n\f\r", rune(rest[0])) {
				return p
			}
		}
	}
	return ""
}

// FuzzRedact's check, redactLeak(in, out), tells what secret of in the
// line out still shows ("" for none). It must not pass a leak: each bad
// line below is what a broken Redact would write for its frame, and each
// good line is what Redact writes.
func TestRedactLeakFindsLeaks(t *testing.T) {
	for _, tc := range redactCases {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := Redact([]byte(tc.in)); err != nil || string(got) != tc.good {
				t.Errorf("Redact(%s) = %s, %v; want %s", tc.in, got, err, tc.good)
			}
			if leak := redactLeak([]byte(tc.in), []byte(tc.good)); leak != "" {
				t.Errorf("redactLeak reports %q in the redacted line %s", leak, tc.good)
			}
			if leak := redactLeak([]byte(tc.in), []byte(tc.bad)); leak == "" {
				t.Errorf("redactLeak passes %s", tc.bad)
			}
		})
	}
}
