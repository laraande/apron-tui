package sanitize

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"
	"testing"
)

func TestJSON(t *testing.T) {
	// In want, ~ stands for a backslash, so that no tool between this text
	// and the compiler can turn an escape into the character it names.
	tests := []struct{ in, want string }{
		{`{"a": 1, "b": [true, null]}`, `{"a":1,"b":[true,null]}`},
		{"\"\u00e9\"", `"~u00e9"`},
		{`"~u001b[31m"`, `"~u001b[31m"`},
		// C1 CSI, a bidi override, an emoji, DEL.
		{"\"\u009b2J\"", `"~u009b2J"`},
		{"\"a\u202eb\"", `"a~u202eb"`},
		{"\"\U0001f600\"", `"~ud83d~ude00"`},
		{"\"\x7f\"", `"~u007f"`},
		// N29: invalid UTF-8 becomes U+FFFD; duplicates and order stay.
		{"\"\xff\"", `"~ufffd"`},
		{`{"b":1,"a":2,"b":3}`, `{"b":1,"a":2,"b":3}`},
		{`{"n": 1.50e3}`, `{"n":1.50e3}`},
		// N29: a lone surrogate escape becomes U+FFFD too.
		{`"~ud800"`, `"~ufffd"`},
		{`{"t":"a~udc00b~ud83d~ude00"}`, `{"t":"a~ufffdb~ud83d~ude00"}`},
		{"{\"k\u00e9y\": \"v\"}", `{"k~u00e9y":"v"}`},
	}
	for _, tt := range tests {
		in := strings.ReplaceAll(tt.in, "~", `\`)
		want := strings.ReplaceAll(tt.want, "~", `\`)
		got, err := JSON([]byte(in))
		if err != nil || got.String() != want {
			t.Errorf("JSON(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestJSONRejects(t *testing.T) {
	for _, in := range []string{``, `{`, `{} {}`, `{}x`, `1 2`, `{"a":1}]`, `nul`, "{\"a\":\"\x1b\"}", "\"\x1b]0;x\x07\""} {
		if got, err := JSON([]byte(in)); err == nil {
			t.Errorf("JSON(%q) = %q; want an error", in, got)
		}
	}
}

func FuzzJSON(f *testing.F) {
	for _, s := range []string{"{\"a\":\"\\u001b\"}", "\"\u202e\"", `[1,2,{"x":null}]`, "\"\xc2\x9b\"", `{"a":1,"a":2}`, `"\ud800"`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		got, err := JSON([]byte(in))
		if err != nil {
			return
		}
		s := got.String()
		for i := 0; i < len(s); i++ {
			if s[i] < 0x20 || s[i] >= 0x7f {
				t.Fatalf("JSON(%q) = %q: byte %#x at %d", in, s, s[i], i)
			}
		}
		if strings.Contains(s, "\n") {
			t.Fatalf("JSON(%q) = %q: more than one line", in, s)
		}
		// Still JSON, and the same value as the input read leniently.
		// Strictly valid: no invalid UTF-8, no lone surrogate escape.
		if !jsontext.Value(s).IsValid(jsontext.AllowDuplicateNames(true)) {
			t.Fatalf("JSON(%q) = %q: not valid JSON", in, s)
		}
		var a, b any
		opts := json.JoinOptions(jsontext.AllowInvalidUTF8(true), jsontext.AllowDuplicateNames(true))
		if err := json.Unmarshal([]byte(in), &a, opts); err != nil {
			return // such as a number out of float64 range
		}
		if err := json.Unmarshal([]byte(s), &b, opts); err != nil {
			t.Fatalf("JSON(%q) = %q: does not decode: %v", in, s, err)
		}
		ja, _ := json.Marshal(a, json.Deterministic(true))
		jb, _ := json.Marshal(b, json.Deterministic(true))
		if string(ja) != string(jb) {
			t.Fatalf("JSON(%q) = %q changes the value: %s vs %s", in, s, ja, jb)
		}
	})
}

// N29: invalid UTF-8 and lone surrogates in server strings become U+FFFD in
// sanitize.JSON, so tail --json and debug.log lines are strict JSON.
func TestN29_JSONInvalidStringsBecomeReplacementChar(t *testing.T) {
	for _, in := range []string{"\"\xff\"", `"\ud800"`, `"\udfff"`} {
		got, err := JSON([]byte(in))
		if err != nil || got.String() != `"\ufffd"` {
			t.Errorf("JSON(%q) = %q, %v", in, got, err)
		}
		if !jsontext.Value(got.String()).IsValid() {
			t.Errorf("JSON(%q) is not strict JSON", in)
		}
	}
}
