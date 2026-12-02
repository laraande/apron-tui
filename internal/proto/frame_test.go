package proto

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"
)

func TestDecodeFrame(t *testing.T) {
	tests := []struct {
		name   string
		in     string
		kind   Kind
		method string
		id     string
		params string
		result string
		code   int64
	}{
		{name: "notification", in: `{"method":"pong"}`, kind: KindNotification, method: "pong"},
		{name: "notification with params", in: `{"method":"user","params":{"new":{"user_id":"a"}}}`,
			kind: KindNotification, method: "user", params: `{"new":{"user_id":"a"}}`},
		{name: "null params read as absent", in: `{"method":"pong","params":null}`, kind: KindNotification, method: "pong"},
		{name: "result", in: `{"id":"c1","result":{}}`, kind: KindResponse, id: "c1", result: `{}`},
		{name: "error reply", in: `{"id":"c42","error":{"code":-32601,"message":"Unsupported method"}}`,
			kind: KindResponse, id: "c42", code: CodeUnsupported},
		{name: "error reply with null result", in: `{"id":"c4","result":null,"error":{"code":-32001,"message":""}}`,
			kind: KindResponse, id: "c4", code: CodeDenied},
		{name: "result with null error", in: `{"id":"c4","result":{"a":1},"error":null}`,
			kind: KindResponse, id: "c4", result: `{"a":1}`},
		{name: "id-less error", in: `{"error":{"code":-32002,"message":"Server at capacity","data":{"retry_after":30}}}`,
			kind: KindConnError, code: CodeRetryAfter},
		{name: "jsonrpc ignored", in: `{"jsonrpc":"2.0","method":"pong"}`, kind: KindNotification, method: "pong"},
		{name: "jsonrpc of another version ignored", in: `{"jsonrpc":"1.0","id":"c1","result":{}}`, kind: KindResponse, id: "c1", result: `{}`},
		{name: "unknown keys ignored", in: `{"method":"message","params":{"x":1},"zzz":[1,{"__proto__":2}],"Method":"no"}`,
			kind: KindNotification, method: "message", params: `{"x":1}`},
		{name: "unknown method kept for dispatch to ignore", in: `{"method":"future_thing","params":{}}`,
			kind: KindNotification, method: "future_thing", params: `{}`},
		{name: "unknown error code", in: `{"id":"c9","error":{"code":4711,"message":"app"}}`, kind: KindResponse, id: "c9", code: 4711},
		{name: "error without message", in: `{"id":"c9","error":{"code":-32603}}`, kind: KindResponse, id: "c9", code: CodeInternalError},
		{name: "error with a non-string message keeps its code (§1.1)", in: `{"error":{"code":-32001,"message":123}}`, kind: KindConnError, code: CodeDenied},
		{name: "error wins over result (N27)", in: `{"id":"c1","result":{},"error":{"code":-32001,"message":""}}`, kind: KindResponse, id: "c1", code: CodeDenied},
		{name: "null method reads as absent (N27)", in: `{"method":null,"id":"c1","result":{}}`, kind: KindResponse, id: "c1", result: `{}`},
		{name: "empty method reads as absent (N27)", in: `{"method":"","id":"c1","result":{}}`, kind: KindResponse, id: "c1", result: `{}`},
		{name: "leading whitespace", in: " \n{\"method\":\"pong\"}\n", kind: KindNotification, method: "pong"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, err := DecodeFrame([]byte(tc.in))
			if err != nil {
				t.Fatalf("DecodeFrame: %v", err)
			}
			if f.Kind != tc.kind || f.Method != tc.method || f.ID != tc.id || f.HasID != (tc.id != "") {
				t.Errorf("got kind=%v method=%q id=%q hasID=%v", f.Kind, f.Method, f.ID, f.HasID)
			}
			if string(f.Params) != tc.params {
				t.Errorf("params = %s, want %s", f.Params, tc.params)
			}
			if string(f.Result) != tc.result {
				t.Errorf("result = %s, want %s", f.Result, tc.result)
			}
			if tc.code != 0 {
				if f.Error == nil || f.Error.Code != tc.code {
					t.Errorf("error = %+v, want code %d", f.Error, tc.code)
				}
			} else if f.Error != nil {
				t.Errorf("unexpected error %+v", f.Error)
			}
		})
	}
}

func TestDecodeFrameInvalid(t *testing.T) {
	tests := []struct {
		name  string
		in    string
		hasID bool // the error still names the id
	}{
		{name: "not JSON", in: `{"method":`},
		{name: "array (batch)", in: `[{"method":"pong"}]`},
		{name: "string", in: `"pong"`},
		{name: "null", in: `null`},
		{name: "empty", in: ``},
		{name: "two values", in: `{"method":"pong"} {"method":"pong"}`},
		{name: "numeric id", in: `{"id":1,"result":{}}`},
		{name: "numeric method", in: `{"method":1}`},
		{name: "empty method", in: `{"method":""}`},
		{name: "null method", in: `{"method":null}`},
		{name: "params array", in: `{"method":"x","params":[1]}`},
		{name: "params string", in: `{"method":"x","params":"a"}`},
		{name: "empty object", in: `{}`},
		{name: "only jsonrpc", in: `{"jsonrpc":"2.0"}`},
		{name: "id without result or error", in: `{"id":"c1"}`, hasID: true},
		{name: "result not object", in: `{"id":"c1","result":5}`, hasID: true},
		{name: "result null", in: `{"id":"c1","result":null}`, hasID: true},
		{name: "error without code", in: `{"id":"c1","error":{"message":"x"}}`, hasID: true},
		{name: "error with fractional code", in: `{"id":"c1","error":{"code":1.5,"message":"x"}}`, hasID: true},
		{name: "error with string code", in: `{"id":"c1","error":{"code":"-32001"}}`, hasID: true},
		{name: "error not object", in: `{"id":"c1","error":"denied"}`, hasID: true},
		{name: "result without id", in: `{"result":{}}`},
		// encoding/json/v2: duplicate names and invalid UTF-8 are errors, so
		// no two readers can disagree on what a frame says.
		{name: "duplicate id", in: `{"id":"a","id":"b","result":{}}`},
		{name: "duplicate method", in: `{"method":"pong","method":"user"}`},
		{name: "duplicate params", in: `{"method":"pong","params":{},"params":{}}`},
		{name: "duplicate result names no id", in: `{"id":"c1","result":{},"result":{}}`},
		{name: "syntax error deep in a result names its id", in: `{"id":"c1","result":{"x":[1,}}`, hasID: true},
		{name: "method with bad params names no id (N27)", in: `{"id":"c1","method":"m","params":[]}`},
		{name: "syntax error beside a method names no id", in: `{"id":"c1","method":"m","params":{"x":}}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := DecodeFrame([]byte(tc.in))
			var inv *InvalidFrameError
			if !errors.As(err, &inv) {
				t.Fatalf("err = %v, want *InvalidFrameError", err)
			}
			if inv.HasID != tc.hasID || (tc.hasID && inv.ID != "c1") {
				t.Errorf("HasID = %v, ID = %q; want %v", inv.HasID, inv.ID, tc.hasID)
			}
		})
	}
}

// N27: a frame with a method and an id is handled as a notification, its id
// ignored (the client receives no requests, §1.1), and "id": null reads as
// no id.
func TestN27_MethodWithIDIsNotification(t *testing.T) {
	f, err := DecodeFrame([]byte(`{"method":"message","id":"s1","params":{"message_id":"1","log_id":"1","room_id":"r","from":{"user_id":"a"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if f.Kind != KindNotification || f.Method != "message" || !f.HasID || f.ID != "s1" {
		t.Errorf("got %+v", f)
	}
	// Method wins over result and error members.
	f, err = DecodeFrame([]byte(`{"method":"pong","id":"s2","result":{}}`))
	if err != nil || f.Kind != KindNotification || f.Result != nil {
		t.Errorf("got %+v, %v", f, err)
	}
}

func TestN27_NullIDIsAbsent(t *testing.T) {
	f, err := DecodeFrame([]byte(`{"id":null,"error":{"code":-32700,"message":"Parse error"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if f.Kind != KindConnError || f.HasID || f.Error.Code != CodeParseError {
		t.Errorf("got %+v", f)
	}
	f, err = DecodeFrame([]byte(`{"method":"pong","id":null}`))
	if err != nil || f.Kind != KindNotification || f.HasID {
		t.Errorf("got %+v, %v", f, err)
	}
}

// N29: a lone surrogate escape or invalid UTF-8 in a value becomes U+FFFD
// when decoded; the record is kept. Raw values keep the original bytes.
func TestN29_InvalidStringsBecomeReplacementChar(t *testing.T) {
	for _, in := range []string{
		`{"method":"message","params":{"message_id":"1","log_id":"1","room_id":"r","from":{"user_id":"a"},"body":{"text":"a\ud800b"}}}`,
		"{\"method\":\"message\",\"params\":{\"message_id\":\"1\",\"log_id\":\"1\",\"room_id\":\"r\",\"from\":{\"user_id\":\"a\"},\"body\":{\"text\":\"a\xffb\"}}}",
	} {
		f, err := DecodeFrame([]byte(in))
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		m, err := DecodeParams[Message](f)
		if err != nil {
			t.Fatal(err)
		}
		if v, _ := m.Body.Text.Get(); v != "a\uFFFDb" {
			t.Errorf("text = %q", v)
		}
	}
	// A reply with a bad string deep in its result is a reply.
	f, err := DecodeFrame([]byte(`{"id":"c1","result":{"messages":[{"body":{"text":"\ud800"}}]}}`))
	if err != nil || f.Kind != KindResponse {
		t.Errorf("got %+v, %v", f, err)
	}
}

// N29: a member name repeated below the envelope takes its last value; one
// repeated in the envelope makes the frame invalid.
func TestN29_DuplicateNames(t *testing.T) {
	f, err := DecodeFrame([]byte(`{"method":"message","params":{"message_id":"1","log_id":"1","room_id":"a","room_id":"b","from":{"user_id":"u"},"ext":{"k":1,"k":2}},"x":1,"x":2}`))
	if err != nil {
		t.Fatal(err)
	}
	m, err := DecodeParams[Message](f)
	if err != nil || m.RoomID != "b" {
		t.Errorf("room = %q, %v", m.RoomID, err)
	}
	for _, in := range []string{`{"id":"a","id":"b","result":{}}`, `{"method":"pong","method":"user"}`, `{"error":{"code":1},"error":{"code":2}}`} {
		if _, err := DecodeFrame([]byte(in)); err == nil {
			t.Errorf("%s accepted", in)
		}
	}
}

func TestEncode(t *testing.T) {
	tests := []struct {
		name string
		got  func() ([]byte, error)
		want string
	}{
		{"ping is exact (§1)", func() ([]byte, error) { return EncodeNotification(MethodPing, nil) }, `{"method":"ping"}`},
		{"request", func() ([]byte, error) {
			return EncodeRequest("c1", MethodAuth, Auth{Scheme: "guest", Name: "Ada"})
		}, `{"method":"auth","id":"c1","params":{"scheme":"guest","name":"Ada"}}`},
		{"request without params", func() ([]byte, error) { return EncodeRequest("c2", "room_list", nil) }, `{"method":"room_list","id":"c2"}`},
		{"typed nil params are absent", func() ([]byte, error) { return EncodeNotification(MethodPing, (*Me)(nil)) }, `{"method":"ping"}`},
		{"nil map params are absent", func() ([]byte, error) { return EncodeRequest("c4", "x", map[string]int(nil)) }, `{"method":"x","id":"c4"}`},
		{"me clears avatar with empty string", func() ([]byte, error) {
			return EncodeRequest("c2", MethodMe, Me{Name: Some("Alice ⚙"), Avatar: Some("")})
		}, `{"method":"me","id":"c2","params":{"name":"Alice ⚙","avatar":""}}`},
		{"message: bare reply_to, absent fields absent", func() ([]byte, error) {
			return EncodeRequest("c3", MethodMessage, Message{
				RoomID:  "general",
				Body:    &Body{Text: Some("hi"), Format: Some("plain")},
				ReplyTo: &Message{MessageID: "100"},
			})
		}, `{"method":"message","id":"c3","params":{"room_id":"general","body":{"text":"hi","format":"plain"},"reply_to":{"message_id":"100"}}}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b, err := tc.got()
			if err != nil {
				t.Fatal(err)
			}
			if string(b) != tc.want {
				t.Errorf("got  %s\nwant %s", b, tc.want)
			}
			if strings.Contains(string(b), "jsonrpc") {
				t.Error("client frames never carry jsonrpc (§1)")
			}
		})
	}
}

func TestEncodeErrors(t *testing.T) {
	if _, err := EncodeRequest("", "auth", nil); err == nil {
		t.Error("empty id accepted")
	}
	if _, err := EncodeNotification("", nil); err == nil {
		t.Error("empty method accepted")
	}
	if _, err := EncodeNotification("x", map[string]string{"bad": "\xff"}); err == nil {
		t.Error("invalid UTF-8 accepted")
	}
	// The largest frame that fits, and one byte more (§1, docs/DESIGN.md §5.3).
	overhead := len(`{"method":"message","id":"c1","params":{"body":{"text":""}}}`)
	fit := Message{Body: &Body{Text: Some(strings.Repeat("a", MaxFrameSize-overhead))}}
	if b, err := EncodeRequest("c1", MethodMessage, fit); err != nil || len(b) != MaxFrameSize {
		t.Fatalf("len %d, err %v; want %d", len(b), err, MaxFrameSize)
	}
	fit.Body.Text = Some(fit.Body.Text.V + "a")
	_, err := EncodeRequest("c1", MethodMessage, fit)
	var tl *TooLargeError
	if !errors.As(err, &tl) || tl.Size != MaxFrameSize+1 {
		t.Errorf("err = %v, want TooLargeError of %d", err, MaxFrameSize+1)
	}
}

func TestErrorCodes(t *testing.T) {
	names := map[int64]string{
		-32700: "parse_error", -32600: "invalid_request", -32601: "unsupported", -32602: "invalid_params",
		-32603: "internal_error", -32001: "denied", -32002: "retry_after", -32003: "too_large", 7: "",
	}
	for code, name := range names {
		if got := (&Error{Code: code}).Name(); got != name {
			t.Errorf("Name(%d) = %q, want %q", code, got, name)
		}
	}
}

// Error() never carries the server's message: it is untrusted text that
// must be sanitized before it reaches a terminal (§1.1, §5.4).
func TestErrorStringOmitsServerText(t *testing.T) {
	for _, e := range []*Error{
		{Code: CodeDenied, Message: "\x1b]52;c;evil\x07"},
		{Code: 12, Message: "\x1b[2J", Data: []byte(`{"x":"\u001b"}`)},
	} {
		s := e.Error()
		if strings.ContainsAny(s, "\x1b\x07") || strings.Contains(s, "evil") {
			t.Errorf("Error() = %q leaks the message", s)
		}
	}
	if got := (&Error{Code: CodeDenied}).Error(); got != "apron: error/denied (-32001)" {
		t.Errorf("Error() = %q", got)
	}
}

func TestRetryAfter(t *testing.T) {
	tests := []struct {
		data string
		want time.Duration
		ok   bool
	}{
		{`{"retry_after":30}`, 30 * time.Second, true},
		{`{"retry_after":0.5}`, 500 * time.Millisecond, true},
		{`{"retry_after":0}`, 0, true},
		{`{"retry_after":1e300}`, math.MaxInt64, true},
		{`{"retry_after":-1}`, 0, false},
		{`{"retry_after":"30"}`, 0, false},
		{`{"retry_after":null}`, 0, false},
		{`{}`, 0, false},
		{`[30]`, 0, false},
		{`30`, 0, false},
		{``, 0, false},
	}
	for _, tc := range tests {
		got, ok := (&Error{Code: CodeRetryAfter, Data: []byte(tc.data)}).RetryAfter()
		if got != tc.want || ok != tc.ok {
			t.Errorf("RetryAfter(%s) = %v, %v; want %v, %v", tc.data, got, ok, tc.want, tc.ok)
		}
	}
}

func TestKindString(t *testing.T) {
	for k, s := range map[Kind]string{KindNotification: "notification", KindResponse: "response", KindConnError: "conn-error", 0: "invalid"} {
		if k.String() != s {
			t.Errorf("%d.String() = %q", k, k.String())
		}
	}
}

func TestErrorDataInto(t *testing.T) {
	var d struct {
		Reauthenticate bool `json:"reauthenticate"`
	}
	for data, want := range map[string]bool{
		`{"reauthenticate":true}`:  true,
		`{"reauthenticate":"yes"}`: false,
		`[true]`:                   false,
		``:                         false,
		`{"reauthenticate":false}`: false,
		`null`:                     false,
		`{"reauthenticate":true,"reauthenticate":false}`: false,
	} {
		d.Reauthenticate = false
		ok := (&Error{Data: []byte(data)}).DataInto(&d)
		if ok && d.Reauthenticate != want || !ok && want {
			t.Errorf("%q: ok %v, reauthenticate %v", data, ok, d.Reauthenticate)
		}
	}
}

// Error data is server bytes: DataInto never panics, and reports a
// decode only for an object.
func FuzzErrorDataInto(f *testing.F) {
	for _, seed := range []string{`{"reauthenticate":true}`, `{"retry_after":3}`, `[]`, `null`, `{`, ``} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var d struct {
			Reauthenticate bool `json:"reauthenticate"`
		}
		e := &Error{Code: CodeDenied, Data: data}
		if e.DataInto(&d) && (len(data) == 0 || e.Data.Kind() != '{') {
			t.Errorf("decoded %q", data)
		}
	})
}
