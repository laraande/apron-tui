package proto

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"maps"
	"reflect"
	"testing"
)

var frameSeeds = []string{
	`{"method":"server","params":{"apron":11,"capabilities":["rooms"],"auth":["guest","token"]}}`,
	`{"id":"c1","result":{"you":{"user_id":"guest_1234","name":"Ada"}}}`,
	`{"id":"c43","error":{"code":-32002,"message":"Too Many Requests","data":{"retry_after":30}}}`,
	`{"error":{"code":-32002,"message":"Server at capacity","data":{"retry_after":30}}}`,
	`{"jsonrpc":"2.0","method":"message","params":{"message_id":"1","log_id":"1","room_id":"r","from":{"user_id":"a"},"body":{"text":"x"}}}`,
	`{"method":"pong"}`,
	`{"id":null,"error":{"code":-32700,"message":""}}`,
	`[{"method":"pong"}]`,
	`{"id":"a","id":"b"}`,
}

// FuzzDecodeFrame: DecodeFrame never panics, and a decoded frame is one of
// the §1.1 shapes, with exactly the fields of its kind.
func FuzzDecodeFrame(f *testing.F) {
	for _, s := range frameSeeds {
		f.Add([]byte(s))
	}
	// Every frame-shaped value of the spec's examples is a seed too.
	for _, b := range readSpecBlocks(f) {
		vals, _, _ := specValues(b)
		for _, v := range vals {
			f.Add([]byte(v))
		}
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		fr, err := DecodeFrame(b)
		if err != nil {
			var inv *InvalidFrameError
			if !errors.As(err, &inv) {
				t.Fatalf("error %T is not an InvalidFrameError", err)
			}
			if !inv.HasID && inv.ID != "" {
				t.Fatal("ID without HasID")
			}
			return
		}
		switch fr.Kind {
		case KindNotification:
			if fr.Method == "" || fr.Result != nil || fr.Error != nil {
				t.Fatalf("bad notification %+v", fr)
			}
			if fr.Params != nil && fr.Params.Kind() != '{' {
				t.Fatalf("params %s", fr.Params)
			}
		case KindResponse:
			if !fr.HasID || fr.Method != "" || (fr.Result == nil) == (fr.Error == nil) {
				t.Fatalf("bad response %+v", fr)
			}
			if fr.Result != nil && fr.Result.Kind() != '{' {
				t.Fatalf("result %s", fr.Result)
			}
		case KindConnError:
			if fr.HasID || fr.Error == nil || fr.Method != "" {
				t.Fatalf("bad conn error %+v", fr)
			}
		default:
			t.Fatalf("kind %v", fr.Kind)
		}
		if fr.Error != nil {
			_ = fr.Error.Error()
			_, _ = fr.Error.RetryAfter()
		}
		// Typed decoding of any params never panics either.
		_ = typedParams(fr)
		_, _ = DecodeParams[Message](fr)
		_, _ = DecodeParams[UserNotice](fr)
	})
}

// FuzzMessageRoundTrip: a message decoded as frames are (N29) encodes again
// and decodes to the same JSON: present stays present, null stays null, and
// unknown body members keep their values (needed for saves, §4.4). It fails
// to encode only when a value kept as raw bytes is not strict JSON (Body).
func FuzzMessageRoundTrip(f *testing.F) {
	for _, s := range []string{
		`{"message_id":"1","log_id":"1","room_id":"r","from":{"user_id":"a","name":null},"body":{"text":"x","format":"markdown","mentions":[],"color":1}}`,
		`{"message_id":"1","log_id":"2","room_id":"r","from":{"user_id":"a"},"deleted":true,"reply_to":{"message_id":"0"}}`,
		`{"body":{"embeds":[{"kind":"terminal","output":"\u001b[31m"}],"text":null},"ext":{"__proto__":null}}`,
		`{"body":{"text":"\ud800","text":"b","zz":{"n": 1.0, "s":"\u0041"}}}`,
		`{"body":{"text":"a","zz":"\udc00"}}`,
		`{"body":{"text":"a","zz":{"a":1,"a":2}}}`,
		`{"body":{"text":"a","zz":1,"zz":2}}`,
		`{"reply_to":{"body":{"embeds":[{"title":"\ud800"}]}}}`,
		"{\"body\":{\"text\":\"\xff\",\"zz\":\"\xff\"}}",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		var m Message
		if Unmarshal(b, &m) != nil {
			return
		}
		out, err := json.Marshal(m)
		if valid := rawValid(&m); (err == nil) != valid {
			t.Fatalf("marshal: %v, raw values strict JSON: %v", err, valid)
		}
		if err != nil {
			return
		}
		var m2 Message
		if err := json.Unmarshal(out, &m2); err != nil {
			t.Fatalf("re-decode %s: %v", out, err)
		}
		out2, err := json.Marshal(m2)
		if err != nil {
			t.Fatal(err)
		}
		if string(out) != string(out2) {
			t.Fatalf("not stable:\n%s\n%s", out, out2)
		}
		if m.Body != nil && m.Body.Unknown != nil {
			if orig, again := members(t, m.Body.Unknown), members(t, m2.Body.Unknown); !maps.Equal(orig, again) {
				t.Fatalf("unknown body members changed: %s vs %s", m.Body.Unknown, m2.Body.Unknown)
			}
		}
	})
}

// rawValid reports whether every value m keeps as raw bytes is strict JSON.
func rawValid(m *Message) bool {
	raw := []jsontext.Value{m.Ext}
	if m.From != nil {
		raw = append(raw, m.From.Ext)
	}
	if m.Body != nil {
		raw = append(raw, m.Body.Unknown)
		embeds, _ := m.Body.Embeds.Get()
		raw = append(raw, embeds...)
	}
	for _, v := range raw {
		if v != nil && !v.IsValid() {
			return false
		}
	}
	return m.ReplyTo == nil || rawValid(m.ReplyTo)
}

// members is each member of the object v, its value as this package writes
// it, so that spacing and escapes compare equal.
func members(t *testing.T, v jsontext.Value) map[string]string {
	t.Helper()
	var raw map[string]jsontext.Value
	if err := json.Unmarshal(v, &raw); err != nil {
		t.Fatalf("members of %s: %v", v, err)
	}
	out := make(map[string]string, len(raw))
	for name, val := range raw {
		b, err := json.Marshal(val)
		if err != nil {
			t.Fatalf("member %s: %v", val, err)
		}
		out[name] = string(b)
	}
	return out
}

// Body's promise for a member it does not know, on bytes decoded as frames
// are (N29): written back with its value, or, when no request may hold it,
// an error rather than a body without it.
func TestN29_BodyUnknownWrittenBackOrRefused(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"kept", `{"text":"a","zz":{"n": 1.0,"list":[null]}}`, `{"text":"a","zz":{"n":1.0,"list":[null]}}`},
		{"surrogate in text only", `{"text":"\ud800","zz":1}`, `{"text":"\ufffd","zz":1}`},
		{"surrogate", `{"text":"a","zz":"\ud800"}`, ""},
		{"surrogate in an embed", `{"text":"a","embeds":[{"title":"\ud800"}]}`, ""},
		{"invalid UTF-8", "{\"text\":\"a\",\"zz\":\"\xff\"}", ""},
		{"repeated name", `{"text":"a","zz":1,"zz":2}`, ""},
		{"repeated name in a value", `{"text":"a","zz":{"a":1,"a":2}}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var b Body
			if err := Unmarshal([]byte(tc.body), &b); err != nil {
				t.Fatalf("decode: %v", err)
			}
			out, err := json.Marshal(b)
			if tc.want == "" {
				if err == nil {
					t.Errorf("encodes as %s, want an error", out)
				}
				return
			}
			var want, got any
			if err != nil || json.Unmarshal([]byte(tc.want), &want) != nil || json.Unmarshal(out, &got) != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("encodes as %s, %v, want %s", out, err, tc.want)
			}
		})
	}
}
