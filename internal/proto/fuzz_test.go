package proto

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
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

// FuzzMessageRoundTrip: a message that decodes encodes again, and decodes to
// the same JSON: present stays present, null stays null, and unknown body
// members survive (needed for saves, §4.4).
func FuzzMessageRoundTrip(f *testing.F) {
	for _, s := range []string{
		`{"message_id":"1","log_id":"1","room_id":"r","from":{"user_id":"a","name":null},"body":{"text":"x","format":"markdown","mentions":[],"color":1}}`,
		`{"message_id":"1","log_id":"2","room_id":"r","from":{"user_id":"a"},"deleted":true,"reply_to":{"message_id":"0"}}`,
		`{"body":{"embeds":[{"kind":"terminal","output":"\u001b[31m"}],"text":null},"ext":{"__proto__":null}}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		var m Message
		if json.Unmarshal(b, &m) != nil {
			return
		}
		out, err := json.Marshal(m)
		if err != nil {
			t.Fatalf("marshal: %v", err)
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
			var orig, again map[string]jsontext.Value
			_ = json.Unmarshal(m.Body.Unknown, &orig)
			_ = json.Unmarshal(m2.Body.Unknown, &again)
			if len(orig) != len(again) {
				t.Fatalf("unknown body members lost: %s vs %s", m.Body.Unknown, m2.Body.Unknown)
			}
		}
	})
}
