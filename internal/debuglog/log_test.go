package debuglog

import (
	"bytes"
	"encoding/json/jsontext"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// One frame of each kind that carries a secret (docs/DESIGN.md §12 M1,
// S-M7). Every secret holds "SECRET".
var secretFrames = []string{
	// token auth and a rotated token in the result (§3.2.1)
	`{"method":"auth","id":"a1","params":{"scheme":"token","token":"SECRET-TOKEN-1","agent":"apron-tui/dev"}}`,
	`{"id":"a1","result":{"you":{"user_id":"ada"},"token":"SECRET-TOKEN-2"}}`,
	// a token that is not a string
	`{"method":"auth","id":"a0","params":{"scheme":"token","token":{"x":"SECRET-TOKEN-OBJ"}}}`,
	// external and passkey-page finish (§4.12.4, §4.10.1)
	`{"method":"auth","id":"a2","params":{"scheme":"external","code":"SECRET-CODE","code_verifier":"SECRET-VERIFIER","redirect_uri":"http://127.0.0.1:1/cb","state":"SECRET-STATE"}}`,
	// webauthn finish with a credential (§4.10)
	`{"method":"auth","id":"a3","params":{"scheme":"webauthn","step":"finish","credential":{"id":"SECRET-CRED","response":{"x":"SECRET-RESP"}}}}`,
	// a terminal embed's write capability (§4.8.3)
	`{"id":"m1","result":{"message_id":"1","embeds":[{"kind":"terminal","write_url":"https://up.example/w/SECRET-WRITE"}]}}`,
	// hosted embed and og URLs, an invite link in text, ext (§4.8.2, A.4, §4.13)
	`{"method":"message","params":{"message_id":"5","log_id":"5","room_id":"r","from":{"user_id":"ada"},` +
		`"body":{"text":"join https://chat.example/#/invite?token=SECRET-INVITE&x=1 or apron://x?TOKEN=SECRET-INVITE2",` +
		`"embeds":[{"kind":"upload","url":"https://cdn.example/SECRET-PATH?sig=SECRET-SIG","og":{"image":{"url":"https://img.example/SECRET-OG"}}}]},` +
		`"ext":{"bridge":{"v":"SECRET-EXT"}}}}`,
	// a url that is not a URL, and ext that is not an object
	`{"method":"message","params":{"body":{"embeds":[{"url":"SECRET-NOT-A-URL"},{"url":42}]},"ext":"SECRET-EXT-STRING"}}`,
	// a redirect quoted in a string (§4.12.2), an email link (§4.11.2)
	`{"x":"http://127.0.0.1:9/cb?code=SECRET-RCODE&state=SECRET-RSTATE&iss=x","y":"https://c.example/#token=SECRET-ETOKEN&state=SECRET-ESTATE"}`,
	// avatars are hosted uploads (§4.8.7); a numeric code outside an error
	`{"method":"user","params":{"new":{"user_id":"ada","avatar":"https://cdn.example/SECRET-AVATAR"}},"code":31337}`,
	// the server's own ext (§4.13)
	`{"method":"server","params":{"apron":11,"auth":["guest"],"ext":{"settings":{"k":"SECRET-SETTINGS"}}}}`,
}

func readLog(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func checkClean(t *testing.T, log string) {
	t.Helper()
	if strings.Contains(log, "SECRET") {
		for _, line := range strings.Split(log, "\n") {
			if strings.Contains(line, "SECRET") {
				t.Errorf("secret in log: %s", line)
			}
		}
	}
	for i := 0; i < len(log); i++ {
		if c := log[i]; c != '\n' && (c < 0x20 || c >= 0x7f) {
			t.Fatalf("byte %#x at %d in log", c, i)
		}
	}
}

func TestFrameRedaction(t *testing.T) {
	l, err := Open(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	for _, f := range secretFrames {
		l.Frame("recv", []byte(f))
	}
	// A frame that does not parse is logged as its length only.
	l.Frame("recv", []byte(`{"token":"SECRET-BAD"`))
	// Non-ASCII and controls in text (cat debug.log must be harmless).
	l.Frame("recv", []byte("{\"method\":\"message\",\"params\":{\"body\":{\"text\":\"h\u00e9llo \u202e \\u001b[2J \u009b\"}}}"))
	// An error reply keeps its numeric code.
	l.Frame("recv", []byte(`{"id":"x","error":{"code":-32001,"message":"Session expired"}}`))
	// Diagnostics go through the same filter.
	l.Logger().Debug("dropped", "token", "SECRET-SLOG", "code", 424242, "reason", "bad \u202e value")

	log := readLog(t, l.Path())
	checkClean(t, log)
	if strings.Contains(log, "31337") || strings.Contains(log, "424242") {
		t.Error("a numeric code outside an error object was logged")
	}
	for _, want := range []string{
		`"token":"[redacted]"`, `"code":"[redacted]"`, `"code_verifier":"[redacted]"`,
		`"state":"[redacted]"`, `"credential":"[redacted]"`, `"write_url":"[redacted]"`,
		`"url":"https://cdn.example"`, `"url":"https://img.example"`, `"url":"[redacted]"`,
		`token=[redacted]&x=1`, `TOKEN=[redacted]`,
		`"ext":{"bridge":"[`, `"ext":"[19 bytes]"`, `"ext":{"settings":"[`,
		`"invalid_frame_bytes":21`, `"code":-32001`, `"avatar":"https://cdn.example"`,
		`code=[redacted]&state=[redacted]&iss=x`, `#token=[redacted]&state=[redacted]`, `"redirect_uri":"http://127.0.0.1:1/cb"`,
		strings.ReplaceAll(`h~u00e9llo ~u202e ~u001b[2J ~u009b`, "~", `\`), `"dir":"recv"`,
	} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %s", want)
		}
	}
	// Every line is JSON.
	for _, line := range strings.Split(strings.TrimSpace(log), "\n") {
		if !jsontext.Value(line).IsValid() {
			t.Errorf("not JSON: %s", line)
		}
	}
}

func TestRedactKeepsShape(t *testing.T) {
	in := `{"b":1,"a":[1,2.50,{"k":null,"t":true}],"s":"x"}`
	got, err := Redact([]byte(in))
	if err != nil || string(got) != in {
		t.Errorf("Redact = %s, %v", got, err)
	}
	for _, bad := range []string{``, `{`, `{} {}`, `[1,]`, `{}x`, `{"a":1}]`} {
		if got, err := Redact([]byte(bad)); err == nil {
			t.Errorf("Redact(%q) = %s; want an error", bad, got)
		}
	}
}

func TestRotate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	l, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	l.max = 300
	l.now = func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }
	for range 10 {
		l.Frame("send", []byte(`{"method":"ping"}`))
	}
	cur := readLog(t, l.Path())
	old := readLog(t, l.Path()+".1")
	if len(cur) > 300 || len(old) > 300 || len(old) == 0 {
		t.Errorf("sizes after rotation: %d, %d", len(cur), len(old))
	}
	if got := strings.Count(cur+old, "\n"); got < 3 {
		t.Errorf("%d lines kept", got)
	}
	// Only one old file.
	if _, err := os.Stat(filepath.Join(dir, FileName+".2")); err == nil {
		t.Error("a second old file")
	}
	fi, _ := os.Stat(l.Path())
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("rotated file mode %v", fi.Mode())
	}
}

func TestRotateFailureKeepsLogging(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	l, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err := os.Mkdir(l.Path()+".1", 0o700); err != nil { // rename onto a directory fails
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(l.Path()+".1", "x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	l.max = 100
	for range 5 {
		l.Frame("send", []byte(`{"method":"ping"}`))
	}
	if got := strings.Count(readLog(t, l.Path()), "\n"); got != 5 {
		t.Errorf("%d lines after a failed rotation, want 5", got)
	}
}

func FuzzRedact(f *testing.F) {
	for _, s := range secretFrames {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		out, err := Redact([]byte(in))
		if err != nil {
			return
		}
		if !jsontext.Value(out).IsValid(jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true)) {
			t.Fatalf("Redact(%q) = %q: not JSON", in, out)
		}
		if bytes.Contains(out, []byte("\n")) {
			t.Fatalf("Redact(%q) = %q: several lines", in, out)
		}
	})
}

// Frame lines carry local time with its offset, as the other lines do, so
// that the whole log reads in one zone.
func TestFrameTimeLocal(t *testing.T) {
	l, err := Open(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	l.now = func() time.Time { return time.Date(2026, 12, 1, 14, 31, 35, 0, time.FixedZone("PST", -8*3600)) }
	l.Frame("send", []byte(`{"method":"ping"}`))
	if got := readLog(t, l.Path()); !strings.Contains(got, `"time":"2026-12-01T14:31:35-08:00"`) {
		t.Errorf("log: %s", got)
	}
}

// docs/DESIGN.md §9.6: the client's "connection ended" line goes through
// the log's redaction: its conn_state stays readable, while a key named
// state is redacted as an OAuth state would be.
func TestNoteKeepsConnState(t *testing.T) {
	l, err := Open(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	l.Logger().Info("connection ended", "conn_state", "disconnected", "state", "SECRET-STATE")
	got := readLog(t, l.Path())
	if !strings.Contains(got, `"conn_state":"disconnected"`) || strings.Contains(got, "SECRET-STATE") {
		t.Errorf("log: %s", got)
	}
}
