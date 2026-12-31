package ui

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/safeget"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/sendfile"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// uploadLooking is a shell whose /upload looks at a file that never opens.
func uploadLooking(t *testing.T) *Shell {
	t.Helper()
	m, _, _ := joinShell(Options{Files: &Files{Open: func(string) (*sendfile.File, error) { select {} }}}, 100, 30)
	feed(m, uploadServer(nil))
	joinLineRun(m, "/upload a.png")
	if m.look == nil {
		t.Fatalf("no look: bar %q", noteText(m))
	}
	return m
}

// uploadCaps are the capabilities of a server that takes files.
var uploadCaps = []string{"rooms", "history", "command", "embed:upload"}

// uploadServer is server 0's frame with embed:upload and, when limits is
// not nil, ext:media with limits for upload.
func uploadServer(limits map[string]int64) serverMsg {
	s := proto.Server{Apron: 11, Title: "Example Chat", Capabilities: uploadCaps}
	if limits != nil {
		var parts []string
		for k, n := range limits {
			parts = append(parts, `"`+k+`":{"max_bytes":`+strconv.FormatInt(n, 10)+`}`)
		}
		s.Capabilities = append(slices.Clone(uploadCaps), "ext:media")
		s.Ext = jsontext.Value(`{"media":{"upload":{` + strings.Join(parts, ",") + `}}}`)
	}
	return serverMsg{0, client.ServerChanged{Server: s}}
}

// disk is the files a test's /upload opens: the real opener over a
// temporary directory, with what it opened kept.
type disk struct {
	dir string
	env sendfile.Env

	mu     sync.Mutex
	asked  []string
	opened []*os.File
}

func newDisk(t *testing.T) *disk {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"config", "state"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return &disk{dir: dir, env: sendfile.Env{Start: dir, Home: dir, Host: "build-box",
		Own: []string{filepath.Join(dir, "config"), filepath.Join(dir, "state")}}}
}

// write makes the file name of n bytes.
func (d *disk) write(t *testing.T, name string, n int) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(d.dir, name), []byte(strings.Repeat("x", n)), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (d *disk) files() *Files {
	return &Files{Open: func(path string) (*sendfile.File, error) {
		f, err := sendfile.Open(path, d.env)
		d.mu.Lock()
		defer d.mu.Unlock()
		d.asked = append(d.asked, path)
		if f != nil {
			d.opened = append(d.opened, f.File)
		}
		return f, err
	}}
}

// closed reports that the i'th file opened is closed, waiting for a close
// that runs apart from the UI.
func (d *disk) closed(t *testing.T, i int) {
	t.Helper()
	d.mu.Lock()
	f := d.opened[i]
	d.mu.Unlock()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		if _, err := f.Stat(); errors.Is(err, os.ErrClosed) {
			return
		}
		if time.Now().After(end) {
			t.Errorf("file %d is open", i)
			return
		}
	}
}

func (d *disk) open(t *testing.T, i int) {
	t.Helper()
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, err := d.opened[i].Stat(); err != nil {
		t.Errorf("file %d: %v", i, err)
	}
}

// uploadShell is a shell on a server that takes files, with a.png (2.1 MB),
// notes.txt (820 B) and empty on its disk.
func uploadShell(t *testing.T, o Options, w, h int) (*Shell, *outbox, *disk) {
	t.Helper()
	d := newDisk(t)
	d.write(t, "a.png", 2_100_000)
	d.write(t, "notes.txt", 820)
	o.Files = d.files()
	m, s := outShell(o, w, h)
	m.joinRoom = func(int, string) (uint64, error) { return 401, nil }
	feed(m, uploadServer(nil))
	withMembers(m, "ada", "bob")
	return m, s, d
}

// lookDone runs cmd, and gives the shell the end of the look it starts.
func lookDone(t *testing.T, m *Shell, cmd tea.Cmd) {
	t.Helper()
	got := make(chan uploadLookedMsg, 4)
	var run func(tea.Cmd)
	run = func(c tea.Cmd) {
		if c == nil {
			return
		}
		go func() {
			switch msg := c().(type) {
			case tea.BatchMsg:
				for _, c := range msg {
					run(c)
				}
			case uploadLookedMsg:
				got <- msg
			}
		}()
	}
	run(cmd)
	select {
	case msg := <-got:
		m.Update(msg)
	case <-time.After(10 * time.Second):
		t.Fatalf("no look ended: bar %q", noteText(m))
	}
}

// uploadEnter puts line in the input and presses Enter, and ends the look.
func uploadEnter(t *testing.T, m *Shell, line string) {
	t.Helper()
	m.draft, m.back = []rune(line), 0
	m.setPos(len(m.draft))
	m.comp.closed = true
	lookDone(t, m, keys(m, "enter"))
}

// answerY presses y once the half second is over.
func answerY(m *Shell) {
	step(m, settleTime)
	keys(m, "y")
}

// asked is the question in the status bar, "" for none.
func askedText(m *Shell) string {
	if m.confirm == nil {
		return ""
	}
	return m.confirm.question
}

// C1 (B1, N116): /upload runs here in every state of the session and on a
// server with and without commands, and nothing it is given is sent as a
// command or a post.
func TestN116_UploadIsLocal(t *testing.T) {
	caps := [][]string{uploadCaps, {"rooms", "command"}, {"rooms"}, {}}
	for _, c := range caps {
		for _, st := range []client.State{client.Live, client.Connecting, client.Backoff, client.SignedOut, client.Closed, client.Listing} {
			for _, line := range []string{"/upload a.png", "/upload", "/upload\n/etc/passwd", "/upload 'a", "/upload a.png secret"} {
				m, s, _ := uploadShell(t, Options{}, 100, 30)
				srvFrame(m, 0, "Example Chat", c...)
				feed(m, serverMsg{0, client.StateChanged{State: st}})
				if m.cur.srv != 0 {
					m.goTo(roomRef{0, "general"})
				}
				m.draft = []rune(line)
				m.setPos(len(m.draft))
				m.comp.closed = true
				keys(m, "enter")
				if len(s.cmds) != 0 || len(s.posts) != 0 {
					t.Errorf("%v %v %q: sent %q %q", c, st, line, s.cmdTexts(), s.texts())
				}
			}
		}
	}
}

// C3 (B2): the path is read as a shell reads it, and the caption is the
// rest; a line that can't be read says why and is kept.
func TestParseUpload(t *testing.T) {
	for _, tc := range []struct{ line, path, caption, why string }{
		{"/upload a.png", "a.png", "", ""},
		{"/upload a.png   the shot  ", "a.png", "the shot", ""},
		{"/upload  'my shot.png' a 'b'", "my shot.png", "a 'b'", ""},
		{`/upload "my \"shot\" \\ \n.png"`, `my "shot" \ \n.png`, "", ""},
		{`/upload my\ shot.png it\ is`, "my shot.png", `it\ is`, ""},
		{`/upload a\'b`, "a'b", "", ""},
		{`/upload ~/"My Pictures"/'a b'.png hi`, "~/My Pictures/a b.png", "hi", ""},
		{`/upload 'a\b'`, `a\b`, "", ""},
		{`/upload a\ `, "a ", "", ""},
		{"/upload a\u202fb.png", "a\u202fb.png", "", ""}, // a Mac's screenshot name
		{"/upload a.png\tc", "a.png", "c", ""},
		{"/upload", "", "", uploadNeedsFile},
		{"/upload   ", "", "", uploadNeedsFile},
		{"/upload ''", "", "", uploadNeedsFile},
		{`/upload "" x`, "", "", uploadNeedsFile},
		{"/upload 'a.png", "", "", uploadOpenQuote},
		{`/upload "a\"`, "", "", uploadOpenQuote},
		{`/upload a\`, "", "", uploadOpenEsc},
	} {
		path, caption, _, why := parseUpload([]rune(tc.line))
		if path != tc.path || caption != tc.caption || why != tc.why {
			t.Errorf("%q: %q %q %q, want %q %q %q", tc.line, path, caption, why, tc.path, tc.caption, tc.why)
		}
	}
}

func TestUploadLineRefused(t *testing.T) {
	for line, why := range map[string]string{
		"/upload": uploadNeedsFile, "/upload ''": uploadNeedsFile, "/upload 'a": uploadOpenQuote,
		`/upload a\`: uploadOpenEsc, "/upload a\nb": "/upload takes one line",
	} {
		m, s, d := uploadShell(t, Options{}, 100, 30)
		m.draft = []rune(line)
		m.setPos(len(m.draft))
		m.comp.closed = true
		keys(m, "enter")
		if noteText(m) != why || string(m.draft) != line || len(m.historyHere()) != 0 || len(d.asked) != 0 || len(s.posts) != 0 {
			t.Errorf("%q: bar %q, draft %q, history %q, asked %q", line, noteText(m), string(m.draft), m.historyHere(), d.asked)
		}
	}
}

// C4 (B2): any name, quoted, reads back as it is.
func FuzzUploadPath(f *testing.F) {
	for _, s := range []string{"a.png", "my shot.png", `a'b"c\d`, " lead", "trail ", `\`, "'", `"`, "a\u00a0b", "\u202e"} {
		f.Add(s, "caption")
	}
	f.Fuzz(func(t *testing.T, name, caption string) {
		parseUpload([]rune("/upload " + name)) // never panics
		parseUpload([]rune(name))
		savedLine("/upload " + name)
		if name == "" || strings.ContainsAny(name, pathBreaks) || !utf8Valid(name) || !utf8Valid(caption) {
			return
		}
		for _, q := range []string{
			"'" + strings.ReplaceAll(name, "'", `'\''`) + "'",
			`"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(name) + `"`,
			escaped(name),
		} {
			path, got, at, why := parseUpload([]rune("/upload " + q + " " + caption))
			if why != "" || path != name || got != strings.TrimSpace(" "+caption) {
				t.Errorf("%q: path %q, caption %q, %q", q, path, got, why)
			}
			if want := len([]rune("/upload "+q)) + 1; at != want {
				t.Errorf("%q: caption at %d, want %d", q, at, want)
			}
		}
	})
}

func utf8Valid(s string) bool { return strings.ToValidUTF8(s, "\x00") == s }

func escaped(s string) string {
	var b strings.Builder
	for _, r := range s {
		b.WriteByte('\\')
		b.WriteRune(r)
	}
	return b.String()
}

// C5 (B3): the caption is a message's text, with its mentions and the reply
// that waits, which ends when the outbox takes it; on the command line no
// reply goes, and the draft set aside comes back.
func TestUploadCaptionAndReply(t *testing.T) {
	m, s, _ := uploadShell(t, Options{}, 100, 30)
	m.reply = &replyDraft{id: proto.LogID(adaRec.id)}
	uploadEnter(t, m, "/upload a.png see **this** @ada")
	answerY(m)
	if len(s.posts) != 1 {
		t.Fatalf("posts %v, bar %q, asked %q", s.posts, noteText(m), askedText(m))
	}
	p := s.posts[0]
	if p.Text != "see **this** @ada" || p.Format != "markdown" || !slices.Equal(p.Mentions, []string{"ada"}) || p.ReplyTo != proto.LogID(adaRec.id).String() || p.Join {
		t.Errorf("post %+v", p)
	}
	if m.reply != nil {
		t.Errorf("reply %+v", m.reply)
	}

	m, s, _ = uploadShell(t, Options{}, 100, 30)
	m.draft = []rune("kept words")
	m.setPos(len(m.draft))
	m.reply = &replyDraft{id: proto.LogID(adaRec.id)}
	m.openSlash()
	m.comp.closed = true
	keys(m, typed("upload a.png")...)
	m.comp.closed = true
	lookDone(t, m, keys(m, "enter"))
	answerY(m)
	if len(s.posts) != 1 || s.posts[0].ReplyTo != "" {
		t.Fatalf("posts %+v, bar %q", s.posts, noteText(m))
	}
	if string(m.draft) != "kept words" || m.reply == nil || m.slash != nil {
		t.Errorf("draft %q, reply %v, slash %v", string(m.draft), m.reply, m.slash)
	}
}

// C6 (B3): the `@` list opens in the caption, never in the path.
func TestUploadAtList(t *testing.T) {
	for _, tc := range []struct {
		line string
		open bool
	}{
		{"/upload @a", false},
		{"/upload a.png @a", true},
		{"/upload 'x @a", false},
		{`/upload x\ @a`, false},
		{"/upload 'x y' hi @a", true},
	} {
		m, _, _ := uploadShell(t, Options{}, 100, 30)
		keys(m, typed(tc.line)...)
		names, _ := compNames(m)
		if got := m.compShown() && slices.Contains(names, "@ada"); got != tc.open {
			t.Errorf("%q: list %v %q", tc.line, m.compShown(), names)
		}
	}
}

// C6 (B3): nor do the `#` rooms and the `:` emoji open in the path; both open
// in the caption. An edit or a thread's title that reads like the line has no
// path: its lists open, the `@` one of an edit too.
func TestUploadRoomAndEmojiLists(t *testing.T) {
	text := func(m *Shell) {}
	for _, tc := range []struct {
		name, line, row string
		open            bool
		in              func(m *Shell)
	}{
		{"path", "/upload ~/notes/#gen", "#general", false, text},
		{"whole path", "/upload #gen", "#general", false, text},
		{"quoted path", "/upload 'my #gen", "#general", false, text},
		{"caption", "/upload a.png #gen", "#general", true, text},
		{"caption after quotes", "/upload 'x y' see #gen", "#general", true, text},
		{"path", "/upload ~/a/:smil", "😄 :smile:", false, text},
		{"quoted path", "/upload 'my :smil", "😄 :smile:", false, text},
		{"caption", "/upload a.png :smil", "😄 :smile:", true, text},
		{"another command", "/topic ~/a/:smil", "😄 :smile:", true, text},
		{"edit", "/upload ~/notes/#gen", "#general", true, func(m *Shell) { m.edit = &editDraft{} }},
		{"edit", "/upload @a", "@ada", true, func(m *Shell) { m.edit = &editDraft{} }},
		{"title", "/upload ~/a/:smil", "😄 :smile:", true, func(m *Shell) { m.edit = &editDraft{thread: true} }},
	} {
		m, _, _ := uploadShell(t, Options{}, 100, 30)
		tc.in(m)
		keys(m, typed(tc.line)...)
		names, _ := compNames(m)
		if got := m.compShown() && slices.Contains(names, tc.row); got != tc.open || m.compShown() != tc.open {
			t.Errorf("%s: %q: list %v %q, want open %v", tc.name, tc.line, m.compShown(), names, tc.open)
		}
	}
	// Enter on such a path runs the line, with the path as typed.
	m, _, d := uploadShell(t, Options{}, 100, 30)
	keys(m, typed("/upload ./#gen")...)
	lookDone(t, m, keys(m, "enter"))
	if got := string(m.draft); got != "/upload ./#gen" || !slices.Equal(d.asked, []string{"./#gen"}) {
		t.Errorf("draft %q, asked %q", got, d.asked)
	}
}

// C7, C8 (B4, B5): refused before the file is looked at, with the line kept.
func TestUploadRefusedBeforeOpen(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  func(m *Shell)
		want string
	}{
		{"signed out", func(m *Shell) { m.servers[0].signedOut = true }, "! Example Chat is not signed in: nothing sent"},
		{"closed", func(m *Shell) { m.servers[0].state = client.Closed }, "! Example Chat is not signed in: nothing sent"},
		{"no session", func(m *Shell) { m.servers[0].session, m.send = nil, nil }, "! Example Chat is not signed in: nothing sent"},
		{"connecting", func(m *Shell) { m.servers[0].state = client.Connecting }, "! not connected, nothing sent"},
		{"backoff", func(m *Shell) { m.servers[0].state = client.Backoff }, "! not connected, nothing sent"},
		{"listing", func(m *Shell) { m.servers[0].state = client.Listing }, "! not connected, nothing sent"},
		{"no capability", func(m *Shell) { srvFrame(m, 0, "Example Chat", "rooms", "command") }, "this server doesn't take files"},
		{"not secure", func(m *Shell) { m.servers[0].addr = "ws://chat.example/" },
			"can't send a file: the connection to Example Chat is not secure"},
	} {
		m, s, d := uploadShell(t, Options{}, 100, 30)
		tc.set(m)
		m.draft = []rune("/upload a.png")
		m.setPos(len(m.draft))
		m.comp.closed = true
		keys(m, "enter")
		if noteText(m) != tc.want || string(m.draft) != "/upload a.png" || m.look != nil || len(d.asked) != 0 || len(s.posts) != 0 || len(m.historyHere()) != 0 {
			t.Errorf("%s: bar %q, draft %q, asked %q", tc.name, noteText(m), string(m.draft), d.asked)
		}
	}
	m, _, _ := uploadShell(t, Options{}, 100, 30)
	m.servers[0].addr = "ws://127.0.0.1:8080/"
	uploadEnter(t, m, "/upload a.png")
	if m.confirm == nil {
		t.Errorf("loopback: bar %q", noteText(m))
	}
}

// C9 (B6): an open that never returns stops nothing, and Enter on the line
// again opens nothing more.
func TestUploadLookNeverReturns(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	var mu sync.Mutex
	n := 0
	m, _ := outShell(Options{Files: &Files{Open: func(string) (*sendfile.File, error) {
		mu.Lock()
		n++
		mu.Unlock()
		<-block
		return nil, sendfile.ErrNotFound
	}}}, 100, 30)
	feed(m, uploadServer(nil))
	m.draft = []rune("/upload a.png")
	m.setPos(len(m.draft))
	m.comp.closed = true
	done := make(chan struct{})
	var cmd tea.Cmd
	var first string
	go func() {
		cmd = keys(m, "enter")
		first = noteText(m)
		keys(m, "enter", "left")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the UI waits for the open")
	}
	if cmd == nil || first != "looking at a.png…" || m.look == nil {
		t.Fatalf("bar %q", first)
	}
	seq := m.lookSeq
	keys(m, "enter")
	if noteText(m) != "looking at a.png…" || m.lookSeq != seq {
		t.Errorf("again: bar %q, look %d", noteText(m), m.lookSeq)
	}
	if cmd := m.quit(); cmd == nil || cmd() != (tea.QuitMsg{}) {
		t.Error("quit waits")
	}
}

// C10 (B6): a change of the line, undone too, or of the room ends the look:
// the file is closed once, nothing is asked. A cursor move and a new reply
// end nothing.
func TestUploadLookEnds(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(m *Shell)
		ends bool
	}{
		{"typed", func(m *Shell) { keys(m, "x") }, true},
		{"typed and undone", func(m *Shell) { keys(m, "x", "backspace") }, true},
		{"deleted", func(m *Shell) { keys(m, "backspace") }, true},
		{"another room", func(m *Shell) { m.goTo(roomRef{0, "ops"}); m.Update(nil) }, true},
		{"room and back", func(m *Shell) {
			m.goTo(roomRef{0, "ops"})
			m.Update(nil)
			m.goTo(roomRef{0, "general"})
			m.Update(nil)
		}, true},
		{"cursor", func(m *Shell) { keys(m, "left", "left", "right") }, false},
		{"a reply", func(m *Shell) { m.reply = &replyDraft{id: proto.LogID(bobRec.id)}; m.Update(nil) }, false},
	} {
		m, s, d := uploadShell(t, Options{}, 100, 30)
		m.draft = []rune("/upload a.png")
		m.setPos(len(m.draft))
		m.comp.closed = true
		cmd := keys(m, "enter")
		tc.do(m)
		lookDone(t, m, cmd)
		if asked := m.confirm != nil; asked == tc.ends || len(s.posts) != 0 {
			t.Errorf("%s: asked %v, bar %q", tc.name, asked, noteText(m))
		}
		if tc.ends {
			d.closed(t, 0)
			if m.look != nil {
				t.Errorf("%s: look %+v", tc.name, m.look)
			}
			if got := noteText(m); got != "" {
				t.Errorf("%s: bar %q, want nothing said", tc.name, got)
			}
		} else {
			d.open(t, 0)
		}
	}
	// The command line whose room goes says that it ended.
	m, _, d := uploadShell(t, Options{}, 100, 30)
	m.openSlash()
	keys(m, typed("upload a.png")...)
	m.comp.closed = true
	cmd := keys(m, "enter")
	m.goTo(roomRef{0, "ops"})
	m.Update(nil)
	if got := noteText(m); got != "your command in #general ended, not run" {
		t.Errorf("command line: bar %q", got)
	}
	lookDone(t, m, cmd)
	d.closed(t, 0)
	if m.confirm != nil {
		t.Errorf("asked %q", askedText(m))
	}
}

// C11, C12 (B7): the open's own words, sanitized; apron-tui's own files are
// refused; a long `not found` is short in a narrow bar.
func TestUploadOpenErrors(t *testing.T) {
	m, _, d := uploadShell(t, Options{}, 100, 30)
	if err := os.WriteFile(filepath.Join(d.dir, "state", "tokens.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	uploadEnter(t, m, "/upload state/tokens.json")
	if got := noteText(m); !strings.Contains(got, "apron-tui") || m.confirm != nil || m.look != nil {
		t.Errorf("own file: bar %q", got)
	}
	uploadEnter(t, m, "/upload nope\x1b[31m\u202e.png")
	got := noteText(m)
	if !strings.HasPrefix(got, "not found on build-box: ") || strings.ContainsAny(got, "\x1b\u202e") {
		t.Errorf("bar %q", got)
	}
	m.Update(tea.WindowSizeMsg{Width: 44, Height: 20})
	if bar := statusBar(m); !strings.Contains(bar, "not found: nope.png") {
		t.Errorf("narrow %q", bar)
	}
	if string(m.draft) != "/upload nope\x1b[31m\u202e.png" || len(m.historyHere()) != 0 {
		t.Errorf("draft %q", string(m.draft))
	}
}

// C13 (B8): a type or size the server doesn't take is refused before the
// question; the line stays and the file is closed.
func TestN105_UploadRefusedByLimits(t *testing.T) {
	for _, tc := range []struct {
		line   string
		limits map[string]int64
		want   string
	}{
		{"/upload a.png", map[string]int64{"text/*": 100}, "a.png: the server doesn't take this type of file (image/png)"},
		{"/upload a.png", map[string]int64{}, "a.png: the server doesn't take this type of file (image/png)"},
		{"/upload blob", map[string]int64{}, "blob: the server doesn't take this type of file"},
		{"/upload blob", map[string]int64{"*/*": 9}, "blob is too large for the server: at most 9 B"},
		{"/upload blob", map[string]int64{"image/*": 9}, ""},
		{"/upload a.png", map[string]int64{"image/*": 2_099_999}, "a.png is too large for the server: at most 2.0 MB"},
		{"/upload a.png", map[string]int64{"*/*": 14_999}, "a.png is too large for the server: at most 14 KB"},
		{"/upload a.png", map[string]int64{"image/png": 3_000_000}, ""},
		{"/upload blob", map[string]int64{"*/*": 100}, ""},
	} {
		m, _, d := uploadShell(t, Options{}, 100, 30)
		d.write(t, "blob", 10)
		feed(m, uploadServer(tc.limits))
		uploadEnter(t, m, tc.line)
		if tc.want == "" {
			if m.confirm == nil {
				t.Errorf("%s %v: bar %q", tc.line, tc.limits, noteText(m))
			}
			continue
		}
		if noteText(m) != tc.want || m.confirm != nil || string(m.draft) != tc.line || len(m.historyHere()) != 0 {
			t.Errorf("%s %v: bar %q, want %q", tc.line, tc.limits, noteText(m), tc.want)
		}
		d.closed(t, 0)
	}
}

// C14 (B9, B10): the question in a room, a thread, a server without rooms,
// with a symlink, in a room open to read, and with a join on its way.
func TestUploadQuestion(t *testing.T) {
	ask := func(t *testing.T, m *Shell, d *disk, line, want string) {
		t.Helper()
		uploadEnter(t, m, line)
		if got := askedText(m); got != strings.ReplaceAll(want, "DIR", d.dir) {
			t.Errorf("%q, want %q; bar %q", got, want, noteText(m))
		}
	}
	m, _, d := uploadShell(t, Options{}, 100, 30)
	ask(t, m, d, "/upload a.png", "send a.png (2.1 MB) to #general? y/N")
	golden.RequireEqual(t, []byte(screen(m)))

	m, _, d = uploadShell(t, Options{}, 100, 30)
	if err := os.Symlink(filepath.Join(d.dir, "a.png"), filepath.Join(d.dir, "shot.png")); err != nil {
		t.Fatal(err)
	}
	ask(t, m, d, "/upload shot.png", "send shot.png (→ DIR/a.png, 2.1 MB) to #general? y/N")

	m, _, d = uploadShell(t, Options{ASCII: true}, 100, 30)
	if err := os.Symlink(filepath.Join(d.dir, "a.png"), filepath.Join(d.dir, "shot.png")); err != nil {
		t.Fatal(err)
	}
	ask(t, m, d, "/upload shot.png", "send shot.png (-> DIR/a.png, 2.1 MB) to #general? y/N")

	// A thread is named with its room.
	m, _, d = uploadShell(t, Options{}, 100, 30)
	goThread(m, roomRef{0, "o1"})
	ask(t, m, d, "/upload a.png", "send a.png (2.1 MB) to #ops › deploy friday? y/N")

	// A server without rooms is named.
	m, _, d = uploadShell(t, Options{}, 100, 30)
	m.servers[0].hasRooms = false
	m.servers[0].hasStatusKnown = true
	ask(t, m, d, "/upload a.png", "send a.png (2.1 MB) to Example Chat? y/N")

	// A room open to read, and one whose join is on its way.
	m, _, d, _ = uploadReading(t)
	ask(t, m, d, "/upload a.png", "join #Lab and send a.png (2.1 MB)? y/N")
	m, _, d, _ = uploadReading(t)
	feed(m, outboxOf(pendingJoin(client.Queued)))
	ask(t, m, d, "/upload a.png", "send a.png (2.1 MB) to #Lab? y/N")
}

// pendingJoin is a post to lab that joins it first.
func pendingJoin(st client.EntryState) client.OutboxEntry {
	e := post(1, "hi", st)
	e.Post.RoomID, e.Joins = "lab", true
	return e
}

// C32 (B10, B21): a join on its way that is refused before the question, or
// with the question open, leads to the question that joins; nothing joins
// without its y. A room joined meanwhile is sent to without a join.
func TestUploadJoinChanges(t *testing.T) {
	// Refused before the question.
	m, s, _, _ := uploadReading(t)
	feed(m, outboxOf(pendingJoin(client.Queued)))
	m.draft = []rune("/upload a.png")
	m.setPos(len(m.draft))
	m.comp.closed = true
	cmd := keys(m, "enter")
	feed(m, outboxOf(denied(pendingJoin(client.Queued))))
	lookDone(t, m, cmd)
	if got := askedText(m); got != "join #Lab and send a.png (2.1 MB)? y/N" {
		t.Errorf("before: %q, bar %q", got, noteText(m))
	}
	answerY(m)
	if len(s.posts) != 1 || !s.posts[0].Join {
		t.Errorf("posts %+v", s.posts)
	}

	// Refused with the plain question open: the y asks the join's.
	m, s, d, _ := uploadReading(t)
	feed(m, outboxOf(pendingJoin(client.Queued)))
	uploadEnter(t, m, "/upload a.png")
	feed(m, outboxOf(denied(pendingJoin(client.Queued))))
	answerY(m)
	if got := askedText(m); got != "join #Lab and send a.png (2.1 MB)? y/N" || len(s.posts) != 0 {
		t.Fatalf("at y: %q, posts %v", got, s.posts)
	}
	d.open(t, 0)
	answerY(m)
	if len(s.posts) != 1 || !s.posts[0].Join {
		t.Errorf("posts %+v, bar %q", s.posts, noteText(m))
	}

	// Joined with the join question open: no join.
	m, s, _, _ = uploadReading(t)
	m.reply = &replyDraft{id: proto.LogID(adaRec.id)}
	uploadEnter(t, m, "/upload a.png")
	feed(m, roomsPut(0, labRoom))
	m.reply = &replyDraft{id: proto.LogID(bobRec.id)}
	answerY(m)
	if len(s.posts) != 1 || s.posts[0].Join || s.posts[0].ReplyTo != proto.LogID(bobRec.id).String() {
		t.Errorf("joined: posts %+v, bar %q, asked %q", s.posts, noteText(m), askedText(m))
	}
}

// uploadReading is uploadShell with the room lab open to read.
func uploadReading(t *testing.T) (*Shell, *outbox, *disk, *joinRec) {
	t.Helper()
	d := newDisk(t)
	d.write(t, "a.png", 2_100_000)
	m, s, rec := readingShell(t, Options{Files: d.files()}, 100, 30)
	feed(m, uploadServer(nil))
	return m, s, d, rec
}

// C15 (B11): sizes by thousands, one decimal from MB up.
func TestUploadSizes(t *testing.T) {
	for _, tc := range []struct {
		n        int64
		near, at string
	}{
		{0, "0 B", "0 B"}, {820, "820 B", "820 B"}, {999, "999 B", "999 B"},
		{1000, "1 KB", "1 KB"}, {1499, "1 KB", "1 KB"}, {1500, "2 KB", "1 KB"},
		{14_000, "14 KB", "14 KB"}, {999_499, "999 KB", "999 KB"}, {999_500, "1.0 MB", "999 KB"},
		{1_000_000, "1.0 MB", "1.0 MB"}, {2_100_000, "2.1 MB", "2.1 MB"}, {2_150_000, "2.2 MB", "2.1 MB"},
		{999_949_999, "999.9 MB", "999.9 MB"}, {999_950_000, "1.0 GB", "999.9 MB"},
		{1_200_000_000, "1.2 GB", "1.2 GB"}, {999_999_999_999, "1.0 TB", "999.9 GB"},
		{1_200_000_000_000, "1.2 TB", "1.2 TB"}, {5_000_000_000_000_000, "5000.0 TB", "5000.0 TB"},
	} {
		if near, at := fileSize(tc.n, false), fileSize(tc.n, true); near != tc.near || at != tc.at {
			t.Errorf("%d: %q %q, want %q %q", tc.n, near, at, tc.near, tc.at)
		}
	}
}

// C16 (B12): at every width the short forms keep the size and y/N.
func TestUploadQuestionNarrow(t *testing.T) {
	long, room := sanitize.Line(strings.Repeat("shot-", 12)+".png"), sanitize.Line("#"+strings.Repeat("general-", 6))
	for _, q := range []uploadAsk{
		{name: long, room: room, size: "999.9 MB"},
		{name: long, room: room, size: "999.9 MB", join: true},
		{name: long, base: long, real: long, arrow: "→ ", room: room, size: "999.9 MB"},
		{name: long, base: long, real: long, arrow: "→ ", room: room, size: "999.9 MB", join: true},
		{name: sanitize.Line("写真写真写真写真.png"), room: sanitize.Line("#a"), size: "2.1 MB"},
	} {
		fixed := sanitize.StringWidth(q.form("", ""))
		need := fixed + 4
		if !q.join {
			need += 4
		}
		for w := 1; w <= 120; w++ {
			got := q.narrow(w)
			if w < need {
				continue
			}
			if sanitize.StringWidth(got) > w || !strings.HasSuffix(got, "? y/N") || !strings.Contains(got, "("+q.size+")") {
				t.Errorf("%q at %d: %q", q.short(), w, got)
			}
		}
	}
	for _, w := range []int{40, 100} {
		for _, join := range []bool{false, true} {
			var m *Shell
			var d *disk
			if join {
				m, _, d, _ = uploadReading(t)
			} else {
				m, _, d = uploadShell(t, Options{}, 100, 30)
			}
			name := strings.Repeat("shot-", 12) + ".png"
			d.write(t, name, 2_100_000)
			m.Update(tea.WindowSizeMsg{Width: w, Height: 20})
			uploadEnter(t, m, "/upload "+name)
			bar := statusBar(m)
			if !strings.Contains(bar, "(2.1 MB)") || !strings.Contains(bar, "y/N") {
				t.Errorf("%d, join %v: %q", w, join, bar)
			}
			checkGrid(t, m, w, 20)
		}
	}
}

// C17 (B13): keys in the first half second do nothing but Ctrl+C, a no;
// y sends; any other key says nothing sent, keeps the line and closes once.
func TestUploadAnswers(t *testing.T) {
	for _, k := range []string{"enter", "esc", "ctrl+c", "x", "n"} {
		m, s, d := uploadShell(t, Options{}, 100, 30)
		uploadEnter(t, m, "/upload a.png")
		if strings.Contains(noteText(m), "looking") {
			t.Errorf("the notice stays: %q", noteText(m))
		}
		if k != "ctrl+c" {
			keys(m, k, "y")
			if m.confirm == nil {
				t.Fatalf("%s: answered early", k)
			}
			step(m, settleTime)
		}
		keys(m, k)
		if m.confirm != nil || noteText(m) != "nothing sent" || string(m.draft) != "/upload a.png" || len(s.posts) != 0 || len(m.historyHere()) != 0 || m.look != nil {
			t.Errorf("%s: asked %q, bar %q, draft %q", k, askedText(m), noteText(m), string(m.draft))
		}
		d.closed(t, 0)
	}
	for _, k := range []string{"y", "Y"} {
		m, s, _ := uploadShell(t, Options{}, 100, 30)
		uploadEnter(t, m, "/upload a.png")
		step(m, settleTime)
		keys(m, k)
		if len(s.posts) != 1 {
			t.Errorf("%s: posts %v, bar %q", k, s.posts, noteText(m))
		}
	}
}

// C18 (B14): the file waits under what is over the input, and is asked
// about back at the line; a refusal of the limits is said at once.
func TestUploadHeld(t *testing.T) {
	over := map[string]struct{ open, shut func(m *Shell) }{
		"help": {func(m *Shell) { m.openHelp() }, func(m *Shell) { keys(m, "esc") }},
		"menu": {
			func(m *Shell) { m.menu = &muteMenu{title: line{glyph("Menu", stBold)}} },
			func(m *Shell) { keys(m, "esc") },
		},
		"messages": {func(m *Shell) { m.enterSelect() }, func(m *Shell) { keys(m, "esc") }},
		"sidebar":  {func(m *Shell) { m.stack = append(m.stack, modeRooms) }, func(m *Shell) { m.stack = m.stack[:len(m.stack)-1] }},
		"question": {
			func(m *Shell) {
				m.ask(&confirmState{question: "other? y/N", short: "other? y/N", anyNo: true,
					yes: func() tea.Cmd { return nil }, no: func() tea.Cmd { return nil }})
			},
			func(m *Shell) { keys(m, "n") },
		},
	}
	for name, o := range over {
		for _, ends := range []bool{false, true} {
			m, _, d := uploadShell(t, Options{}, 100, 30)
			m.draft = []rune("/upload a.png")
			m.setPos(len(m.draft))
			m.comp.closed = true
			cmd := keys(m, "enter")
			o.open(m)
			lookDone(t, m, cmd)
			if strings.HasPrefix(askedText(m), "send ") || m.look == nil {
				t.Fatalf("%s: asked %q under it, look %v", name, askedText(m), m.look)
			}
			d.open(t, 0)
			if ends {
				m.goTo(roomRef{0, "ops"})
				m.Update(nil)
				d.closed(t, 0)
				continue
			}
			o.shut(m)
			m.Update(nil)
			if got := askedText(m); got != "send a.png (2.1 MB) to #general? y/N" {
				t.Errorf("%s: back: %q, mode %v", name, got, m.top())
			}
		}
	}
	// Under a completion list, which Esc closes with the line as it was; and
	// a line changed while its file is held closes the file.
	for _, ends := range []bool{false, true} {
		m, _, d := uploadShell(t, Options{}, 100, 30)
		m.draft = []rune("/upload a.png @a")
		m.setPos(len(m.draft))
		m.comp.closed = true
		cmd := keys(m, "enter")
		m.comp.closed = false
		if !m.compShown() {
			t.Fatal("no list")
		}
		lookDone(t, m, cmd)
		if m.confirm != nil || m.look == nil {
			t.Fatalf("list: asked %q under it, look %v", askedText(m), m.look)
		}
		d.open(t, 0)
		if ends {
			keys(m, "d")
			d.closed(t, 0)
			if m.confirm != nil || m.look != nil {
				t.Errorf("list: asked %q after a change, look %v", askedText(m), m.look)
			}
			continue
		}
		keys(m, "esc")
		if got := askedText(m); got != "send a.png (2.1 MB) to #general? y/N" {
			t.Errorf("list: back: %q, mode %v", got, m.top())
		}
	}
	m, _, d := uploadShell(t, Options{}, 100, 30)
	feed(m, uploadServer(map[string]int64{"*/*": 10}))
	m.draft = []rune("/upload a.png")
	m.setPos(len(m.draft))
	m.comp.closed = true
	cmd := keys(m, "enter")
	m.openHelp()
	lookDone(t, m, cmd)
	if got := noteText(m); !strings.Contains(got, "too large") {
		t.Errorf("under help: bar %q", got)
	}
	d.closed(t, 0)
}

// C18 (B14): Enter on a caption that ends in a mention or a room typed in
// full runs the line and closes the list, so that the question opens; a list
// opened again meanwhile holds the file.
func TestUploadTypedInFullAsks(t *testing.T) {
	const want = "send a.png (2.1 MB) to #general? y/N"
	for _, word := range []string{"@alice", "#general"} {
		for _, slash := range []bool{false, true} {
			for _, again := range []bool{false, true} {
				m, _, d := uploadShell(t, Options{}, 100, 30)
				withMembers(m, "ada", "alice", "bob")
				line := "/upload a.png " + word
				if slash {
					m.draft = []rune("kept words")
					m.setPos(len(m.draft))
					m.openSlash()
					keys(m, typed(line[1:])...)
				} else {
					keys(m, typed(line)...)
				}
				if names, chosen := compNames(m); !m.compShown() || chosen != word {
					t.Fatalf("%q: list %v %q, on %q", line, m.compShown(), names, chosen)
				}
				if (m.slash != nil) != slash || string(m.draft) != line {
					t.Fatalf("%q: draft %q, command line %v", line, string(m.draft), m.slash != nil)
				}
				cmd := keys(m, "enter")
				if again {
					keys(m, "tab")
					if !m.compShown() {
						t.Fatalf("%q: Tab opened no list", line)
					}
				}
				lookDone(t, m, cmd)
				if again {
					if m.confirm != nil || m.look == nil {
						t.Fatalf("%q: asked %q under the list, look %v", line, askedText(m), m.look)
					}
					d.open(t, 0)
					keys(m, "esc")
				}
				if got := askedText(m); got != want {
					t.Errorf("%q, command line %v, list again %v: asked %q, list %v", line, slash, again, got, m.compShown())
				}
			}
		}
	}
	// Enter once more on the line while the file is looked at closes it too.
	m, _, _ := uploadShell(t, Options{}, 100, 30)
	keys(m, typed("/upload a.png #general")...)
	cmd := keys(m, "enter")
	keys(m, "tab", "enter")
	lookDone(t, m, cmd)
	if got := askedText(m); got != want {
		t.Errorf("Enter again: asked %q, list %v", got, m.compShown())
	}
	// And once the file is open and held under the list: the same file is
	// asked about, with no second look (B6), or refused as at any question
	// (B14).
	for _, refused := range []bool{false, true} {
		m, _, d := uploadShell(t, Options{}, 100, 30)
		keys(m, typed("/upload a.png #general")...)
		cmd := keys(m, "enter")
		keys(m, "tab")
		lookDone(t, m, cmd)
		if m.confirm != nil || m.look == nil || m.look.file == nil {
			t.Fatalf("not held: asked %q, look %v", askedText(m), m.look)
		}
		if refused {
			feed(m, uploadServer(map[string]int64{"*/*": 10}))
		}
		keys(m, "enter")
		if len(d.asked) != 1 || m.lookSeq != 1 { // the count of looks started
			t.Errorf("held, refused %v: %d looks, opened %q", refused, m.lookSeq, d.asked)
		}
		if refused {
			if got := noteText(m); m.confirm != nil || m.look != nil || !strings.Contains(got, "too large") {
				t.Errorf("held: asked %q, look %v, bar %q", askedText(m), m.look, got)
			}
			d.closed(t, 0)
			continue
		}
		if got := askedText(m); got != want {
			t.Errorf("held: asked %q, list %v", got, m.compShown())
		}
		d.open(t, 0)
	}
}

// C19 (B14): at the y, everything is looked at again; nothing is sent, why
// is said, and the file is closed.
func TestUploadStoppedAtYes(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(m *Shell)
		want string
	}{
		{"drop", func(m *Shell) { feed(m, state(client.Backoff, "")) }, "! not connected, nothing sent"},
		{"signed out", func(m *Shell) { feed(m, state(client.SignedOut, "")) }, ""},
		{"another account", func(m *Shell) {
			feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "eve"}, Previous: "lars"}})
		}, "nothing sent: you are signed in as another account now"},
		{"another user_id", func(m *Shell) {
			feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "lars2"}, Previous: "lars", SameAccount: true}})
		}, "nothing sent: you are signed in as another account now"},
		{"no capability", func(m *Shell) { srvFrame(m, 0, "Example Chat", "rooms", "history") }, "this server doesn't take files"},
		{"lower limits", func(m *Shell) { feed(m, uploadServer(map[string]int64{"*/*": 10})) }, "a.png is too large for the server: at most 10 B"},
		{"room gone", func(m *Shell) { feed(m, roomsLeave(0, "general")) }, "nothing sent: #general is no longer open"},
	} {
		m, s, d := uploadShell(t, Options{}, 100, 30)
		uploadEnter(t, m, "/upload a.png")
		tc.do(m)
		if m.confirm == nil {
			t.Errorf("%s: the question went", tc.name)
			continue
		}
		answerY(m)
		if len(s.posts) != 0 || m.look != nil || tc.want != "" && noteText(m) != tc.want || tc.want == "" && !strings.Contains(noteText(m), "nothing sent") {
			t.Errorf("%s: posts %v, bar %q, want %q", tc.name, s.posts, noteText(m), tc.want)
		}
		d.closed(t, 0)
	}
}

// C20 (B15): a yes gives one post with the open file; the line goes into
// the history; an outbox that takes nothing leaves the line, and the file is
// closed.
func TestUploadSends(t *testing.T) {
	m, s, d := uploadShell(t, Options{}, 100, 30)
	uploadEnter(t, m, "/upload 'a.png' hi")
	answerY(m)
	if len(s.posts) != 1 {
		t.Fatalf("posts %v, bar %q", s.posts, noteText(m))
	}
	f := postFile(s.posts[0])
	if f == nil || f.Name != "a.png" || f.Size != 2_100_000 || f.Type != "image/png" || f.File != client.File(d.opened[0]) || s.posts[0].RoomID != "general" {
		t.Errorf("file %+v, room %q", f, s.posts[0].RoomID)
	}
	d.open(t, 0)
	if len(m.draft) != 0 || !slices.Equal(m.historyHere(), []string{"/upload 'a.png' hi"}) || m.look != nil {
		t.Errorf("draft %q, history %q", string(m.draft), m.historyHere())
	}
	for _, tc := range []struct {
		err  error
		want string
	}{
		{client.ErrOutboxGone, "! not sent: the session ended"},
		{&proto.TooLargeError{Size: proto.MaxFrameSize + 1}, "! too long to send: 257 KiB, at most 256 KiB"},
	} {
		m, s, d := uploadShell(t, Options{}, 100, 30)
		uploadEnter(t, m, "/upload a.png")
		s.err = tc.err
		answerY(m)
		if noteText(m) != tc.want || string(m.draft) != "/upload a.png" || len(m.historyHere()) != 0 || len(m.uploadNotes) != 0 {
			t.Errorf("%v: bar %q, draft %q", tc.err, noteText(m), string(m.draft))
		}
		d.closed(t, 0)
	}
}

// fileEntry is the outbox's entry of a message with a.png.
func fileEntry(key uint64, caption string, st client.EntryState) client.OutboxEntry {
	e := post(key, caption, st)
	e.Post.Files = []client.PostFile{{Name: "a.png", Size: 2_100_000, Type: "image/png"}}
	return e
}

// C21 (B16): an unsent and a sent row draw the caption and the file's line,
// without a caption the line alone; e puts the typed line and the reply back.
func TestUploadRows(t *testing.T) {
	m, s, _ := uploadShell(t, Options{}, 100, 30)
	m.reply = &replyDraft{id: proto.LogID(adaRec.id)}
	uploadEnter(t, m, "/upload 'a.png' the shot")
	answerY(m)
	e := fileEntry(1, "the shot", client.Queued)
	e.Post.ReplyTo = s.posts[0].ReplyTo
	bare := fileEntry(2, "", client.Queued)
	feed(m, outboxOf(e, bare))
	got := plainScreen(m)
	if strings.Count(got, "▤ a.png (2.1 MB)") != 2 || !strings.Contains(got, "the shot") {
		t.Fatalf("rows:\n%s", got)
	}
	golden.RequireEqual(t, []byte(screen(m)))
	sel := func(n int) {
		keys(m, "up")
		keys(m, "G")
		for range n {
			keys(m, "up")
		}
	}
	sel(1)
	if c := m.copyText(m.selItem()); c != "the shot\n▤ a.png (2.1 MB)" {
		t.Errorf("copy %q", c)
	}
	keys(m, "e")
	if string(m.draft) != "/upload 'a.png' the shot" || m.replyID() != s.posts[0].ReplyTo || !slices.Equal(s.discards, []uint64{1}) {
		t.Errorf("e: draft %q, reply %q, discards %v", string(m.draft), m.replyID(), s.discards)
	}
	// d discards.
	m.draft, m.reply = nil, nil
	m.setPos(0)
	feed(m, outboxOf(bare))
	sel(0)
	if c := m.copyText(m.selItem()); c != "▤ a.png (2.1 MB)" {
		t.Errorf("copy %q", c)
	}
	step(m, discardWait)
	keys(m, "d")
	if !slices.Equal(s.discards, []uint64{1, 2}) {
		t.Errorf("d: discards %v, bar %q", s.discards, noteText(m))
	}

	// Sent, and not yet in the room.
	m, _, _ = uploadShell(t, Options{}, 100, 30)
	uploadEnter(t, m, "/upload a.png done")
	answerY(m)
	e = fileEntry(1, "done", client.Sending)
	feed(m, serverMsg{0, client.OutboxChanged{Confirmed: []client.Confirmed{{Key: 1, Post: e.Post, MessageID: proto.LogID(at(4, 15, 0)).String()}}, Last: 1}})
	if got := plainScreen(m); !strings.Contains(got, "▤ a.png (2.1 MB)") || !strings.Contains(got, "done") {
		t.Errorf("sent:\n%s", got)
	}
}

// C22 (B17): the words of a write that the server's newest frame refused.
func TestUploadFailWords(t *testing.T) {
	m, _, _ := uploadShell(t, Options{}, 100, 30)
	for _, tc := range []struct {
		f    client.Failure
		want string
	}{
		{client.Failure{Cause: client.NoUploads}, "failed: this server doesn't take files now"},
		{client.Failure{Cause: client.FileRefused, Limit: proto.ErrUploadType}, "failed: the server doesn't take this type of file now"},
		{client.Failure{Cause: client.FileRefused, Limit: &proto.UploadTooLargeError{Max: 1_999_999}}, "failed: too large for the server now, at most 1.9 MB"},
	} {
		for _, may := range []bool{false, true} {
			e := fileEntry(1, "", client.Failed)
			e.Failure, e.MayBePosted = &tc.f, may
			want := tc.want
			if may {
				want += "; it may have been posted already"
			}
			if got := m.failWords(e); got != want {
				t.Errorf("%q, want %q", got, want)
			}
			feed(m, outboxOf(e))
			if got := plainScreen(m); !strings.Contains(got, "retry") {
				t.Errorf("no retry:\n%s", got)
			}
		}
	}
}

// uploadEnds is an OutboxChanged where the writes running are run and those
// ended are ended.
func uploadEnds(run []client.Upload, ended ...client.UploadEnd) serverMsg {
	return serverMsg{0, client.OutboxChanged{Uploads: run, Uploaded: ended}}
}

func uploadEnd(room string, err error) client.UploadEnd {
	return client.UploadEnd{Upload: client.Upload{Key: 9, RoomID: room, Name: "a.png"}, Err: err}
}

// C23 (B18): each write's error in its words, with the room when another is
// in view; success is silent. In the room itself the red row says it, and the
// status bar does not (M4.2a7, B12), but for the session's end (B13).
func TestN106_UploadWriteFails(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{nil, ""},
		{&safeget.RefusedError{Code: 413, Reason: "too \x1b[31mbig\nfor me"}, "a.png was not sent: the server says 413: too big for me"},
		{&safeget.RefusedError{Code: 500}, "a.png was not sent: the server says 500"},
		{context.Canceled, "a.png was not sent: the session ended"},
		{safeget.ErrNoAnswer, "a.png may not have been sent: no answer from the server"},
		{safeget.ErrNoWriteURL, "a.png was not sent: " + safeget.ErrNoWriteURL.Error()},
		{safeget.ErrFileChanged, "a.png was not sent: " + safeget.ErrFileChanged.Error()},
		{io.ErrUnexpectedEOF, "a.png was not sent: unexpected EOF"},
	} {
		m, _, _ := uploadShell(t, Options{}, 100, 30)
		feed(m, uploadEnds(nil, uploadEnd("general", tc.err)))
		bar := ""
		if errors.Is(tc.err, context.Canceled) {
			bar = tc.want
		}
		if noteText(m) != bar {
			t.Errorf("%v: %q, want %q", tc.err, noteText(m), bar)
		}
		if tc.want != "" && !strings.Contains(flatScreen(m), tc.want) {
			t.Errorf("%v: no row %q:\n%s", tc.err, tc.want, plainScreen(m))
		}
		if tc.want == "" {
			continue
		}
		m, _, _ = uploadShell(t, Options{}, 100, 30)
		m.goTo(roomRef{0, "ops"})
		feed(m, uploadEnds(nil, uploadEnd("general", tc.err)))
		want := strings.Replace(tc.want, "sent:", "sent to #general:", 1)
		if noteText(m) != want {
			t.Errorf("%v elsewhere: %q, want %q", tc.err, noteText(m), want)
		}
	}
	long := &safeget.RefusedError{Code: 413, Reason: strings.Repeat("long ", 100)}
	m, _, _ := uploadShell(t, Options{}, 100, 30)
	m.goTo(roomRef{0, "ops"})
	feed(m, uploadEnds(nil, uploadEnd("", long)))
	if got := noteText(m); sanitize.StringWidth(got) > len("a.png was not sent: ")+maxReasonCells {
		t.Errorf("%d cells", sanitize.StringWidth(got))
	}
	// The room is named as at the yes, also once it is gone.
	m, _, _ = uploadShell(t, Options{}, 100, 30)
	uploadEnter(t, m, "/upload a.png")
	answerY(m)
	feed(m, roomsLeave(0, "general"))
	feed(m, serverMsg{0, client.OutboxChanged{Uploaded: []client.UploadEnd{{Upload: client.Upload{Key: 1, RoomID: "general", Name: "a.png"}, Err: context.Canceled}}, Last: 1}})
	if got := noteText(m); got != "a.png was not sent to #general: the session ended" {
		t.Errorf("gone: %q", got)
	}
}

// keyed is end e of the write with key.
func keyed(e client.UploadEnd, key uint64) client.UploadEnd {
	e.Key = key
	return e
}

// flatScreen is the screen's pane with its wrapped rows joined by spaces.
func flatScreen(m *Shell) string {
	return strings.Join(strings.Fields(strings.Join(shownRows(m), " ")), " ")
}

// In a narrow bar a notice that names a file cuts the names, so that what
// happened shows (B8, B18), beside the count of the red rows (M4.2a7, B14).
func TestUploadNoticesNarrow(t *testing.T) {
	long := "Screenshot 2026-12-29 at 10.12.33 PM.png"
	end := func(err error) client.UploadEnd {
		return client.UploadEnd{Upload: client.Upload{Key: 9, RoomID: "general", Name: long}, Err: err}
	}
	refused := &safeget.RefusedError{Code: 413, Reason: strings.Repeat("too big ", 20)}
	for _, tc := range []struct {
		name   string
		room   string
		ended  []client.UploadEnd
		limits map[string]int64
		want   []string // by width: 44, 72
	}{
		{"refused", "general", []client.UploadEnd{end(refused)}, nil, []string{"Scr… was not sent: the se…", "… was not sent: the server says 413"}},
		{"elsewhere", "ops", []client.UploadEnd{end(refused)}, nil, []string{"Scr… was not sent to #ge…", "… was not sent to #gene…: the server says 413"}},
		{"no answer", "general", []client.UploadEnd{end(safeget.ErrNoAnswer)}, nil, []string{"Scr… may not have been se…", "… may not have been sent: no answer from the ser…"}},
		{"two", "general", []client.UploadEnd{end(refused), keyed(end(refused), 10)}, nil, []string{"2 uploads failed; the las…", "2 uploads failed; the last: Scree… was not sent: the"}},
		{"too large", "general", nil, map[string]int64{"*/*": 10}, []string{"Scr… is too large for the server", "… is too large for the server: at most 10 B"}},
		{"type", "general", nil, map[string]int64{"text/*": 10}, []string{"Scr…: the server doesn't take", "…: the server doesn't take this type of file"}},
	} {
		for k, w := range []int{44, 72} {
			m, _, d := uploadShell(t, Options{}, w, 24)
			if tc.limits != nil {
				d.write(t, long, 20)
				feed(m, uploadServer(tc.limits))
				uploadEnter(t, m, "/upload '"+long+"'")
			} else {
				m.goTo(roomRef{0, tc.room})
				if tc.room == "general" {
					m.push(modeHelp) // over the messages: the row is not on screen
				}
				feed(m, uploadEnds(nil, tc.ended...))
			}
			if bar := statusBar(m); !strings.Contains(bar, tc.want[k]) {
				t.Errorf("%s at %d: %q, want %q", tc.name, w, bar, tc.want[k])
			}
			checkGrid(t, m, w, 24)
		}
	}
	// Where it fits, the names are whole.
	m, _, _ := uploadShell(t, Options{}, 100, 30)
	feed(m, uploadEnds(nil, end(context.Canceled)))
	if bar := statusBar(m); !strings.Contains(bar, long+" was not sent: the session ended") {
		t.Errorf("wide: %q", bar)
	}
}

// C32, C33 (B22): two failures at once are one; a failure while a question
// is open is said once it is gone, in place of what a no says.
func TestUploadFailuresTogether(t *testing.T) {
	m, _, _ := uploadShell(t, Options{}, 100, 30)
	m.goTo(roomRef{0, "ops"})
	feed(m, uploadEnds(nil, uploadEnd("general", context.Canceled), keyed(uploadEnd("general", safeget.ErrNoAnswer), 10)))
	if got := noteText(m); got != "2 uploads failed; the last: a.png may not have been sent to #general: no answer from the server" {
		t.Errorf("%q", got)
	}
	m, _, _ = uploadShell(t, Options{}, 100, 30)
	uploadEnter(t, m, "/upload a.png")
	feed(m, uploadEnds(nil, uploadEnd("general", context.Canceled)))
	if m.confirm == nil || strings.Contains(noteText(m), "not sent") {
		t.Fatalf("asked %q, bar %q", askedText(m), noteText(m))
	}
	step(m, settleTime)
	keys(m, "n")
	if got := noteText(m); got != "a.png was not sent: the session ended" {
		t.Errorf("after the no: %q", got)
	}
}

// C25 (B19): quitting with writes running asks, with the counts of now, and
// the question closes when there is nothing left.
func TestUploadQuit(t *testing.T) {
	up := []client.Upload{{Key: 8, RoomID: "general", Name: "a.png"}, {Key: 9, RoomID: "general", Name: "b.png"}}
	for _, tc := range []struct {
		entries     []client.OutboxEntry
		ups         []client.Upload
		want, short string
	}{
		{nil, up[:1], "quit and stop 1 upload? y/N", "quit and stop 1 upload? y/N"},
		{nil, up, "quit and stop 2 uploads? y/N", "quit and stop 2 uploads? y/N"},
		{[]client.OutboxEntry{post(1, "x", client.Queued), post(2, "y", client.Queued)}, up[:1],
			"quit, drop 2 unsent and stop 1 upload? y/N", "quit, drop 2, stop 1 upload? y/N"},
		{[]client.OutboxEntry{post(1, "x", client.Queued), written(post(2, "y", client.Sending), time.Unix(1, 0))}, up[:1],
			"quit, drop 2 unsent (1 may still post) and stop 1 upload? y/N", "quit, drop 2, stop 1 upload? y/N"},
		{[]client.OutboxEntry{post(1, "x", client.Queued)}, nil, "quit and drop 1 unsent? y/N", "quit and drop 1 unsent? y/N"},
	} {
		m, _, _ := uploadShell(t, Options{}, 100, 30)
		feed(m, serverMsg{0, client.OutboxChanged{Entries: tc.entries, Uploads: tc.ups, Last: newestKey(tc.entries)}})
		m.quit()
		if m.confirm == nil || m.confirm.question != tc.want || m.confirm.short != tc.short {
			t.Fatalf("asked %+v, want %q", m.confirm, tc.want)
		}
		for _, w := range []int{100, 40} {
			m.Update(tea.WindowSizeMsg{Width: w, Height: 20})
			if bar := statusBar(m); !strings.Contains(bar, "y/N") {
				t.Errorf("%d: %q", w, bar)
			}
			checkGrid(t, m, w, 20)
		}
		if tc.want == "quit, drop 2 unsent and stop 1 upload? y/N" {
			m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
			golden.RequireEqual(t, []byte(screen(m)))
		}
		feed(m, uploadEnds(nil))
		if m.confirm != nil {
			t.Errorf("%q: still asked %q", tc.want, askedText(m))
		}
	}
	// The count changes while open; a failure is said once it closes itself.
	m, _, _ := uploadShell(t, Options{}, 100, 30)
	feed(m, uploadEnds(up))
	m.quit()
	feed(m, uploadEnds(up[:1], uploadEnd("general", context.Canceled)))
	if got := askedText(m); got != "quit and stop 1 upload? y/N" || strings.Contains(noteText(m), "not sent") {
		t.Errorf("asked %q, bar %q", got, noteText(m))
	}
	feed(m, uploadEnds(nil))
	if got := noteText(m); m.confirm != nil || got != "a.png was not sent: the session ended" {
		t.Errorf("closed: asked %q, bar %q", askedText(m), got)
	}
}

// C24 (S-M11): a hostile name, real path and reason are drawn safely in the
// question, the rows and the notices, what follows them on screen.
func TestUploadHostile(t *testing.T) {
	screens := func(bad string) []string {
		name := bad + "MARK.png"
		m, _, d := uploadShell(t, Options{}, 200, 30)
		m.opts.Files = &Files{Open: func(string) (*sendfile.File, error) {
			f, err := os.Open(filepath.Join(d.dir, "a.png"))
			if err != nil {
				return nil, err
			}
			return &sendfile.File{File: f, Size: 3, Name: name, RealPath: "/real/" + bad + "PATH"}, nil
		}}
		var out []string
		draw := func(want string) {
			got := screen(m)
			if !strings.Contains(ansi.Strip(got), want) {
				t.Errorf("%q not on screen:\n%s", want, ansi.Strip(got))
			}
			out = append(out, got)
		}
		uploadEnter(t, m, "/upload x")
		draw("PATH, 3 B) to #general? y/N")
		keys(m, "ctrl+c")
		e := fileEntry(1, "", client.Queued)
		e.Post.Files[0].Name = name
		feed(m, outboxOf(e))
		draw("MARK.png (2.1 MB)")
		feed(m, uploadEnds(nil, client.UploadEnd{Upload: client.Upload{Key: 2, Name: name, RoomID: "general"},
			Err: &safeget.RefusedError{Code: 4, Reason: bad + "WHY"}}))
		draw("WHY")
		return out
	}
	plain, hard := screens(""), screens(hostile.All)
	for i := range hard {
		hostile.Check(t, "screen "+strconv.Itoa(i), hard[i], hostile.Styles(plain[i]))
	}
}

// C2 (B1): picking /upload in the `/` list puts it in the input.
func TestUploadFromList(t *testing.T) {
	m, s, d := uploadShell(t, Options{}, 100, 30)
	keys(m, typed("/upl")...)
	if names, chosen := compNames(m); !slices.Equal(names, []string{"/upload"}) || chosen != "/upload" {
		t.Fatalf("rows %q", names)
	}
	keys(m, "enter")
	if string(m.draft) != "/upload " || len(d.asked) != 0 || len(s.cmds) != 0 {
		t.Errorf("draft %q, asked %q", string(m.draft), d.asked)
	}
}

// C11 (B7): a reload of the settings keeps what opens a file.
func TestUploadKeptOverReload(t *testing.T) {
	m, _, _ := uploadShell(t, Options{}, 100, 30)
	files := m.opts.Files
	m.applyOptions(Options{ASCII: true})
	if m.opts.Files != files || files == nil {
		t.Errorf("files %v, want %v", m.opts.Files, files)
	}
}

// C26 (B20): an outbox that no new session takes over has its files closed,
// and quitting counts nothing of it: at a sign-in as another user, and where
// the new session can't adopt it.
func TestUploadOutboxDropped(t *testing.T) {
	for name, drop := range map[string]func(m *Shell, next *client.Session){
		"another user": func(m *Shell, next *client.Session) {
			m.dropOtherUsers(0, Server{Address: m.servers[0].addr, Session: next},
				SignInOutcome{User: &proto.User{UserID: "eve"}})
		},
		"failed adopt": func(m *Shell, next *client.Session) {
			// The old session has not ended, so it is not adopted.
			m.connect(0, Server{Address: m.servers[0].addr, Session: next})
		},
	} {
		m, _, d := uploadShell(t, Options{}, 100, 30)
		var made [2]*client.Session
		for i := range made {
			sn, err := client.New(client.Config{Address: "wss://chat.example/"})
			if err != nil {
				t.Fatal(err)
			}
			made[i] = sn
		}
		m.servers[0].session, m.send = made[0], nil
		uploadEnter(t, m, "/upload a.png")
		answerY(m)
		if len(m.uploadNotes) != 1 {
			t.Fatalf("%s: not sent: %q", name, noteText(m))
		}
		m.servers[0].uploads = []upWrite{{Upload: client.Upload{Key: 1}}}
		drop(m, made[1])
		d.closed(t, 0)
		if n := m.uploading(); n != 0 || len(m.uploadNotes) != 0 {
			t.Errorf("%s: %d writes, notes %v", name, n, m.uploadNotes)
		}
	}
}

// C21 (B16): `e` puts the typed line back also after a new session took the
// outbox over.
func TestUploadEditAfterAdopt(t *testing.T) {
	m, _, d := uploadShell(t, Options{}, 100, 30)
	var made [2]*client.Session
	for i := range made {
		sn, err := client.New(client.Config{Address: "wss://chat.example/"})
		if err != nil {
			t.Fatal(err)
		}
		made[i] = sn
	}
	m.servers[0].session, m.send = made[0], nil
	uploadEnter(t, m, "/upload 'a.png' hi")
	answerY(m)
	// The old session runs and ends, so that it can be adopted.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	go func() {
		for range made[0].Events() {
		}
	}()
	_ = made[0].Run(ctx)
	m.connect(0, Server{Address: m.servers[0].addr, Session: made[1]})
	if len(m.uploadNotes) != 1 {
		t.Fatalf("notes %v, bar %q", m.uploadNotes, noteText(m))
	}
	d.open(t, 0)
	feed(m, outboxOf(fileEntry(1, "hi", client.Queued)))
	keys(m, "up", "e")
	if got := string(m.draft); got != "/upload 'a.png' hi" {
		t.Errorf("draft %q, bar %q", got, noteText(m))
	}
}
