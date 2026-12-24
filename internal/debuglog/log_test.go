package debuglog

import (
	"bytes"
	"encoding/json/jsontext"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/persist"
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

// openDir opens FileName in dir, without OpenServer's first line.
func openDir(dir string) (*Log, error) { return openIn(dir, FileName, MaxSize) }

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
	l, err := openDir(filepath.Join(t.TempDir(), "state"))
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

// A server that answers a bad auth with an error quoting the request puts
// the token inside a string, in a frame and in the diagnostics that carry
// the error's message.
func TestLogHidesQuotedSecrets(t *testing.T) {
	for _, msg := range []string{
		`bad params {"scheme":"token","token":"SECRET-1"} (request a1)`,
		`bad query access_token=SECRET-2 (request a1)`,
		`bad query token%3DSECRET-3 (request a1)`,
		`bad header code="SECRET 4" (request a1)`,
	} {
		l, err := openDir(filepath.Join(t.TempDir(), "state"))
		if err != nil {
			t.Fatal(err)
		}
		quoted, err := jsontext.AppendQuote(nil, msg)
		if err != nil {
			t.Fatal(err)
		}
		l.Frame("recv", []byte(`{"id":"a1","error":{"code":-32602,"message":`+string(quoted)+`}}`))
		l.Logger().Debug("auth failed", "error", msg)
		log := readLog(t, l.Path())
		l.Close()
		checkClean(t, log)
		for _, want := range []string{"[redacted]", "(request a1)"} {
			if got := strings.Count(log, want); got != 2 {
				t.Errorf("%d of the 2 lines hold %q:\n%s", got, want, log)
			}
		}
	}
}

// A server that answers with a secret under a name of its own: the name ends
// in one of the known names, in any case. The client's own conn_state and
// close_code, and an error's code, stay readable.
func TestLogHidesLongerMemberNames(t *testing.T) {
	l, err := openDir(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	for _, name := range []string{"access_token", "accessToken", "Token", "codeVerifier", "conn_state", "close_code"} {
		l.Frame("recv", []byte(`{"id":"a1","error":{"code":-32602,"data":{"`+name+`":"SECRET-DATA"}}}`))
		l.Frame("recv", []byte(`{"`+name+`":"SECRET-TOP"}`))
		l.Logger().Debug("odd reply", "data", map[string]string{name: "SECRET-NESTED"})
	}
	l.Logger().Debug("odd reply", "access_token", "SECRET-ATTR")
	l.Logger().Info("connection ended", "conn_state", "disconnected", "close_code", 1012)

	log := readLog(t, l.Path())
	checkClean(t, log)
	if got := strings.Count(log, `"code":-32602`); got != 6 {
		t.Errorf("%d of the 6 errors keep their code", got)
	}
	if want := `"conn_state":"disconnected","close_code":1012`; !strings.Contains(log, want) {
		t.Errorf("log lacks %s", want)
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
	l, err := openDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if l.max != MaxSize {
		t.Errorf("max %d, want MaxSize %d", l.max, MaxSize)
	}
	rotatesOnePast(t, l, MaxSize)
	if err := os.Remove(l.Path() + ".1"); err != nil {
		t.Fatal(err)
	}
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

// rotatesOnePast checks that l, at its real limit max, keeps a file of
// exactly max bytes and rotates at the line that would take it one past:
// the file is grown (sparse) to one line below max, and l told its size
// as a write does every checkEvery lines.
func rotatesOnePast(t *testing.T, l *Log, max int64) {
	t.Helper()
	l.now = func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }
	size := func(p string) int64 {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		return fi.Size()
	}
	before := size(l.Path())
	l.Frame("send", []byte(`{"method":"ping"}`))
	n := size(l.Path()) - before
	if err := os.Truncate(l.Path(), max-n); err != nil {
		t.Fatal(err)
	}
	l.mu.Lock()
	l.follow()
	l.mu.Unlock()
	l.Frame("send", []byte(`{"method":"ping"}`))
	if got := size(l.Path()); got != max {
		t.Fatalf("at the limit: %d bytes, want %d", got, max)
	}
	if _, err := os.Stat(l.Path() + ".1"); err == nil {
		t.Fatal("rotated at the limit")
	}
	l.Frame("send", []byte(`{"method":"ping"}`))
	if got := size(l.Path() + ".1"); got != max {
		t.Errorf("the old file holds %d bytes, want %d", got, max)
	}
	if got := size(l.Path()); got > n+1024 {
		t.Errorf("the new file holds %d bytes after one line", got)
	}
}

func TestRotateFailureKeepsLogging(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	l, err := openDir(dir)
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
	for _, tc := range redactCases {
		f.Add(tc.in)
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
		if leak := redactLeak([]byte(in), out); leak != "" {
			t.Fatalf("Redact(%q) = %q: a secret shows: %s", in, out, leak)
		}
	})
}

// Frame lines carry local time with its offset, as the other lines do, so
// that the whole log reads in one zone.
func TestFrameTimeLocal(t *testing.T) {
	l, err := openDir(filepath.Join(t.TempDir(), "state"))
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

// docs/DESIGN.md §9.6: a diagnostic line goes through the redaction by
// key: conn_state stays readable, a key named state is redacted as an
// OAuth state would be.
func TestLoggerRedactsStateKey(t *testing.T) {
	l, err := openDir(filepath.Join(t.TempDir(), "state"))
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

// Every line carries the run id: frames, notes, and diagnostics.
func TestRunOnEveryLine(t *testing.T) {
	l, err := openDir(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	l.run = "4242-abcdef"
	l.Frame("send", []byte(`{"method":"ping"}`))
	l.Frame("recv", []byte(`not json`))
	l.Note("tail started")
	l.Logger().Info("connection ended", "conn_state", "disconnected")
	lines := strings.Split(strings.TrimSpace(readLog(t, l.Path())), "\n")
	if len(lines) != 4 {
		t.Fatalf("%d lines", len(lines))
	}
	for _, line := range lines {
		if !strings.Contains(line, `"run":"4242-abcdef"`) {
			t.Errorf("no run: %s", line)
		}
	}
}

// OpenServer writes into the server's directory, mode 0700, and names the
// server on its first line.
func TestOpenServer(t *testing.T) {
	sd := filepath.Join(t.TempDir(), "state")
	l, err := OpenServer(sd, "wss://chat.example/ws")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if want := filepath.Join(persist.LogDir(sd, "wss://chat.example/ws"), FileName); l.Path() != want {
		t.Errorf("path %s, want %s", l.Path(), want)
	}
	fi, err := os.Stat(filepath.Dir(l.Path()))
	if err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("directory %v %v", fi, err)
	}
	if got := readLog(t, l.Path()); !strings.Contains(got, `"msg":"opened"`) || !strings.Contains(got, `"server":"wss://chat.example/ws"`) {
		t.Errorf("log: %s", got)
	}
}

// Two processes share one server's log. When the other one rotates it,
// this one goes on in the new file, not in the old one.
func TestFollowsRotationByAnother(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	a, err := openDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := openDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	a.run, b.run = "1-a", "2-b"
	b.max = 1
	a.Frame("send", []byte(`{"method":"ping"}`))
	b.Frame("send", []byte(`{"method":"ping"}`))
	b.Frame("send", []byte(`{"method":"ping"}`)) // b rotates
	if _, err := os.Stat(a.Path() + ".1"); err != nil {
		t.Fatal("b did not rotate")
	}
	a.writes = checkEvery // the next line checks the path
	a.Frame("send", []byte(`{"method":"pong"}`))
	cur := readLog(t, a.Path())
	if !strings.Contains(cur, `"run":"1-a"`) || !strings.Contains(cur, "pong") {
		t.Errorf("a's line after b rotated is not in the current file:\ncurrent %s\nold %s", cur, readLog(t, a.Path()+".1"))
	}
}

// Two processes both past max: the second finds the file rotated by the
// first and writes into the new one, rather than rename it over the old
// one (which would lose the whole rotated log).
func TestNoDoubleRotation(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	a, _ := openDir(dir)
	defer a.Close()
	b, _ := openDir(dir)
	defer b.Close()
	a.max, b.max = 250, 250 // a line is about 110 bytes
	for range 3 {
		a.Frame("send", []byte(`{"method":"ping","x":"a"}`))
	}
	b.size = 240 // b also thinks it is about to pass max
	b.Frame("send", []byte(`{"method":"ping","x":"b"}`))
	// a rotated at its third line: the first two are the rotated log.
	old := readLog(t, a.Path()+".1")
	if n := strings.Count(old, `"x":"a"`); n != 2 {
		t.Errorf("the rotated log holds %d of a's lines, want 2:\n%s", n, old)
	}
	if !strings.Contains(readLog(t, a.Path()), `"x":"b"`) {
		t.Error("b's line is not in the current file")
	}
}

// The size counts other writers' lines, so a shared log rotates near max,
// not at a multiple of it.
func TestSizeCountsOtherWriters(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	a, _ := openDir(dir)
	defer a.Close()
	b, _ := openDir(dir)
	defer b.Close()
	for range 10 {
		b.Frame("send", []byte(`{"method":"ping"}`))
	}
	a.writes = checkEvery
	a.Frame("send", []byte(`{"method":"ping"}`))
	fi, _ := os.Stat(a.Path())
	if a.size != fi.Size() {
		t.Errorf("a counts %d bytes, the file has %d", a.size, fi.Size())
	}
}

// A log removed while the command runs is re-created, rather than written
// into a deleted file.
func TestRecreatedAfterRemoval(t *testing.T) {
	sd := filepath.Join(t.TempDir(), "state")
	l, err := OpenServer(sd, "wss://chat.example/ws")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err := os.RemoveAll(filepath.Dir(l.Path())); err != nil {
		t.Fatal(err)
	}
	l.writes = checkEvery
	l.Frame("send", []byte(`{"method":"after-logout"}`))
	if got := readLog(t, l.Path()); !strings.Contains(got, "after-logout") {
		t.Errorf("log: %s", got)
	}
	fi, err := os.Stat(filepath.Dir(l.Path()))
	if err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("directory %v %v", fi, err)
	}
}

// Every file names its server: also the one a rotation starts. The query
// of the address is left out: it may carry a secret.
func TestHeaderInEveryFile(t *testing.T) {
	sd := filepath.Join(t.TempDir(), "state")
	l, err := OpenServer(sd, "wss://chat.example/ws?key=SECRET-KEY")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	l.max = 400
	for range 6 {
		l.Frame("send", []byte(`{"method":"ping"}`))
	}
	for _, p := range []string{l.Path(), l.Path() + ".1"} {
		got := readLog(t, p)
		first, _, _ := strings.Cut(got, "\n")
		if !strings.Contains(first, `"msg":"opened"`) || !strings.Contains(first, `"server":"wss://chat.example/ws"`) || !strings.Contains(first, `"run":"`+l.run+`"`) {
			t.Errorf("%s: first line %s", p, first)
		}
		checkClean(t, got)
	}
}

// The read-state log: reads.log next to debug.log in the server's log
// directory, mode 0600, its first line naming the server, rotated at its
// own size to one old file. Its writes go to it, never to debug.log.
func TestOpenServerFileReadsLog(t *testing.T) {
	sd := filepath.Join(t.TempDir(), "state")
	addr := "wss://chat.example/ws"
	l, err := OpenServerFile(sd, addr, ReadsFileName, ReadsMaxSize)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	want := filepath.Join(persist.LogDir(sd, addr), ReadsFileName)
	if l.Path() != want {
		t.Fatalf("path %s, want %s", l.Path(), want)
	}
	l.Logger().Info("r-set", "room", "general", "r", 42, "why", "first-recovery")
	got := readLog(t, l.Path())
	lines := strings.Split(strings.TrimSpace(got), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `"server":"wss://chat.example/ws"`) ||
		!strings.Contains(lines[1], `"msg":"r-set"`) || !strings.Contains(lines[1], `"why":"first-recovery"`) {
		t.Errorf("lines:\n%s", got)
	}
	if fi, err := os.Stat(l.Path()); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("mode: %v %v", fi, err)
	}
	if _, err := os.Stat(filepath.Join(persist.LogDir(sd, addr), FileName)); err == nil {
		t.Error("debug.log made by the read-state log")
	}
	if l.max != ReadsMaxSize {
		t.Errorf("max %d, want %d", l.max, ReadsMaxSize)
	}
	rotatesOnePast(t, l, ReadsMaxSize)
	if err := os.Remove(l.Path() + ".1"); err != nil {
		t.Fatal(err)
	}
	l.max = 400
	for range 20 {
		l.Logger().Info("r-read", "room", "general", "from", 1, "to", 2)
	}
	if _, err := os.Stat(l.Path() + ".1"); err != nil {
		t.Errorf("not rotated: %v", err)
	}
	if !strings.Contains(readLog(t, l.Path()), `"server":"wss://chat.example/ws"`) {
		t.Error("the rotated file does not name the server")
	}
}

// A nil Log gives a nil logger: the UI runs without a read-state log
// that could not be opened.
func TestNilLogLogger(t *testing.T) {
	var l *Log
	if l.Logger() != nil {
		t.Error("a logger from a nil Log")
	}
}

// A room title from the server reaches the read-state log escaped: no
// control or bidi override byte is written, so `cat reads.log` is safe
// (CLAUDE.md, Security rules).
func TestReadsLogEscapesTitle(t *testing.T) {
	sd := filepath.Join(t.TempDir(), "state")
	l, err := OpenServerFile(sd, "wss://chat.example/ws", ReadsFileName, ReadsMaxSize)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	l.Logger().Info("listed", "room", "r1", "title", "a\x1b]0;x\x07\u202eb\x85c")
	got := readLog(t, l.Path())
	for _, bad := range []string{"\x1b", "\x07", "\u202e", "\u0085"} {
		if strings.Contains(got, bad) {
			t.Errorf("raw %q in the log:\n%q", bad, got)
		}
	}
	if !strings.Contains(got, `"msg":"listed"`) {
		t.Errorf("line missing:\n%s", got)
	}
}
