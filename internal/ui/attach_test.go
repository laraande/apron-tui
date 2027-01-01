package ui

import (
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sendfile"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

const pngHead = "\x89PNG\r\n\x1a\n"

// put writes a file of the disk with the given content.
func (d *disk) put(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(d.dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// attachShell is uploadShell with shot.png, a picture, on its disk.
func attachShell(t *testing.T, o Options, w, h int) (*Shell, *outbox, *disk) {
	t.Helper()
	m, s, d := uploadShell(t, o, w, h)
	d.put(t, "shot.png", pngHead+strings.Repeat("x", 2_100_000-len(pngHead)))
	return m, s, d
}

// attachMsg runs cmd and gives the end of the look it starts.
func attachMsg(t *testing.T, cmd tea.Cmd) attachLookedMsg {
	t.Helper()
	got := make(chan attachLookedMsg, 4)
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
			case attachLookedMsg:
				got <- msg
			}
		}()
	}
	run(cmd)
	select {
	case msg := <-got:
		return msg
	case <-time.After(10 * time.Second):
		t.Fatal("no look ended")
	}
	return attachLookedMsg{}
}

// pasteIn pastes s and ends the look it starts, if it starts one.
func pasteIn(t *testing.T, m *Shell, s string) {
	t.Helper()
	seq := m.attachSeq
	cmd := feed(m, tea.PasteMsg{Content: s})
	if m.attachSeq != seq {
		m.Update(attachMsg(t, cmd))
	}
}

// attachedName is the names of the files of the room in view, "" for none.
func attachedName(m *Shell) string {
	var names []string
	for _, a := range m.attached[m.draftAt] {
		names = append(names, a.file.Name)
	}
	return strings.Join(names, " ")
}

// C1 (B1): rex's recorded forms, quoted forms and an unquoted path with
// spaces each open the right file, with at most two opens.
func TestAttachPathForms(t *testing.T) {
	for _, tc := range []struct{ name, paste string }{
		{"plain.png", "DIR/plain.png"},
		{"my shot.png", `DIR/my\ shot.png`},
		{"it's.png", `DIR/it\'s.png`},
		{"a (1).png", `DIR/a\ \(1\).png`},
		{"$x.png", `DIR/\$x.png`},
		{"a&b [2].png", `DIR/a\&b\ \[2\].png`},
		{"é.png", "DIR/é.png"},
		{"q q.png", "'DIR/q q.png'"},
		{"d q.png", `"DIR/d q.png"`},
		{"Screen Shot 1.png", "DIR/Screen Shot 1.png"},
		{"it's here.png", "DIR/it's here.png"},
		{"home.png", "~/home.png"},
		{"end.png", "  DIR/end.png\n"},
		{"back\\slash.png", `DIR/back\slash.png`},
	} {
		m, _, d := attachShell(t, Options{}, 100, 30)
		d.put(t, tc.name, pngHead)
		pasteIn(t, m, strings.ReplaceAll(tc.paste, "DIR", d.dir))
		if got := attachedName(m); got != tc.name || len(d.asked) > 2 || string(m.draft) != "" {
			t.Errorf("%q: attached %q, asked %q, draft %q, bar %q", tc.paste, got, d.asked, string(m.draft), noteText(m))
		}
	}
}

// C2 (B1, B2): what is no path of a file opens nothing, or goes in as text,
// unchanged.
func TestAttachNotAPath(t *testing.T) {
	for _, s := range []string{
		"/read", "/read all", "/thread x", "hello", "shot.png", "./shot.png", "~shot.png",
		"DIR/shot.png\nDIR/shot.png", "DIR/none.png", "DIR/" + strings.Repeat("a", maxPastedPath),
		strings.Repeat("\n", 30) + "DIR/shot.png",
	} {
		m, _, d := attachShell(t, Options{}, 100, 30)
		s = strings.ReplaceAll(s, "DIR", d.dir)
		pasteIn(t, m, s)
		if m.confirm != nil {
			step(m, settleTime)
			keys(m, "n")
		}
		if attachedName(m) != "" || string(m.draft) != cleanTyped(s) || len(d.opened) != 0 || len(d.asked) > 2 {
			t.Errorf("%.60q: attached %q, asked %q, draft %.60q, bar %q", s, attachedName(m), d.asked, string(m.draft), noteText(m))
		}
	}
}

// C3 (B1, B6): the reading of a paste takes any bytes, and what it does not
// attach goes in as without files.
func FuzzAttachPaste(f *testing.F) {
	for _, s := range []string{"/a/b /c/d", strings.Repeat("~/a ", 11), "/a/b", "~/a b", `"/a/b c"`, "/a/b\\", "'/a/", "/a//", "/read", "x\n/a/b", "/a/\x00b", "/a/\u202eb", " /a/b \n"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		paths := attachPaths(s)
		if len(paths) > 2 {
			t.Fatalf("%q: %d paths", s, len(paths))
		}
		// M4.2b5, C2: never more than a message takes.
		if r := readPaste(s); len(r.paths) > client.MaxFiles || r.n > 1 && len(r.paths) != r.n && r.n <= client.MaxFiles {
			t.Fatalf("%q: %d paths of %d", s, len(r.paths), r.n)
		}
		for _, p := range paths {
			if !pathStarts(p) || strings.ContainsAny(p, "\r\n") && !strings.Contains(s, `\`) {
				t.Fatalf("%q: path %q", s, p)
			}
		}
		none := &Files{Open: func(string) (*sendfile.File, error) { return nil, sendfile.ErrNotFound }}
		with, _ := outShell(Options{Files: none}, 100, 30)
		without, _ := outShell(Options{}, 100, 30)
		for _, m := range []*Shell{with, without} {
			feed(m, uploadServer(nil))
		}
		pasteIn(t, with, s)
		pasteIn(t, without, s)
		if string(with.draft) != string(without.draft) {
			t.Fatalf("%q: %q, without files %q", s, string(with.draft), string(without.draft))
		}
	})
}

// C4 (B2): in each of these places the path goes in as text at once.
func TestAttachGoesInAsText(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  func(t *testing.T, m *Shell)
	}{
		{"edit", func(_ *testing.T, m *Shell) { m.edit = &editDraft{} }},
		{"title", func(_ *testing.T, m *Shell) { m.edit = &editDraft{thread: true} }},
		{"command line", func(_ *testing.T, m *Shell) { keys(m, "up", "/") }},
		{"upload draft", func(_ *testing.T, m *Shell) { keys(m, typed("/upload ")...); m.comp.closed = true }},
		{"takes no files", func(_ *testing.T, m *Shell) { srvFrame(m, 0, "Example Chat", "rooms", "command") }},
		{"insecure", func(_ *testing.T, m *Shell) { m.servers[0].addr = "ws://chat.example/" }},
		{"no server frame", func(_ *testing.T, m *Shell) { m.servers[0].takesFiles = false }},
		{"no files", func(_ *testing.T, m *Shell) { m.opts.Files = nil }},
	} {
		m, _, d := attachShell(t, Options{}, 100, 30)
		tc.set(t, m)
		before := string(m.draft)
		p := filepath.Join(d.dir, "shot.png")
		feed(m, tea.PasteMsg{Content: p})
		if got := string(m.draft); !strings.Contains(got, p) || !strings.Contains(got, before) || m.attach != nil || len(d.asked) != 0 {
			t.Errorf("%s: draft %q, look %v, asked %q", tc.name, got, m.attach, d.asked)
		}
	}
	m, _, d := attachShell(t, Options{}, 100, 30)
	m.cur, m.draftAt = roomRef{0, "nowhere"}, roomRef{0, "nowhere"}
	m.pasteInput(d.dir + "/shot.png")
	if m.attach != nil || string(m.draft) != d.dir+"/shot.png" {
		t.Errorf("no room: draft %q", string(m.draft))
	}
	// `/upload ` then a pasted path still runs.
	m, _, d = attachShell(t, Options{}, 100, 30)
	keys(m, typed("/upload ")...)
	feed(m, tea.PasteMsg{Content: d.dir + "/shot.png"})
	lookDone(t, m, keys(m, "enter"))
	if m.confirm == nil {
		t.Errorf("/upload: bar %q, draft %q", noteText(m), string(m.draft))
	}
}

// C5 (B21): in MESSAGES and ROOMS a path says where to go; elsewhere a paste
// is as before.
func TestAttachPasteAway(t *testing.T) {
	for _, md := range [][]string{{"up"}, {"up", "left"}} {
		m, _, d := attachShell(t, Options{}, 100, 30)
		keys(m, md...)
		if m.top() != modeSelection && len(md) == 1 || m.top() != modeRooms && len(md) == 2 {
			t.Fatalf("%s: mode %v", md, m.top())
		}
		feed(m, tea.PasteMsg{Content: d.dir + "/shot.png"})
		if noteText(m) != attachAway || m.notice.short.String() != attachAwayShort || m.attach != nil || len(d.asked) != 0 {
			t.Errorf("%s: bar %q, asked %q", md, noteText(m), d.asked)
		}
		feed(m, noticeTick{m.notice.at})
		feed(m, tea.PasteMsg{Content: "words"})
		if noteText(m) != "" || string(m.draft) != "" {
			t.Errorf("%s: words: bar %q", md, noteText(m))
		}
	}
	for _, md := range attachOverlays {
		m, _, d := attachShell(t, Options{}, 100, 30)
		without, _, _ := attachShell(t, Options{}, 100, 30)
		without.opts.Files = nil
		for _, m := range []*Shell{m, without} {
			md.open(m)
			feed(m, tea.PasteMsg{Content: d.dir + "/shot.png"})
		}
		state := func(m *Shell) string {
			return strings.Join([]string{badges(m), noteText(m), string(m.draft), string(m.query), string(m.histQuery), string(m.filter), askedText(m), plainScreen(m)}, "\n")
		}
		if a, b := state(m), state(without); a != b || m.attach != nil || len(d.asked) != 0 {
			t.Errorf("%s: asked %q\n%s\nwithout files\n%s", md.name, d.asked, a, b)
		}
	}
}

// attachOverlays are the modes over the input but MESSAGES and ROOMS, each
// with what opens it and the keys that close it.
var attachOverlays = []struct {
	name string
	open func(m *Shell)
	back []string
}{
	{"help", func(m *Shell) { keys(m, "f1") }, []string{"esc"}},
	{"help filter", func(m *Shell) { keys(m, "f1", "/") }, []string{"esc", "esc"}},
	{"switcher", func(m *Shell) { keys(m, "ctrl+o") }, []string{"esc"}},
	{"preferences", func(m *Shell) { keys(m, "f2") }, []string{"esc"}},
	{"history", func(m *Shell) { keys(m, "ctrl+r") }, []string{"esc"}},
	{"server panel", func(m *Shell) { keys(m, "f3") }, []string{"esc"}},
	{"view", func(m *Shell) { keys(m, "up", "v") }, []string{"esc", "esc"}},
	{"reaction picker", func(m *Shell) {
		srvFrame(m, 0, "Example Chat", append(slices.Clone(uploadCaps), "reactions")...)
		keys(m, "up", "+")
	}, []string{"esc", "esc"}},
	{"message menu", func(m *Shell) { keys(m, "up", "enter") }, []string{"esc", "esc"}},
	{"question", func(m *Shell) {
		none := func() tea.Cmd { return nil }
		m.ask(&confirmState{question: "really? y/N", short: "y/N", yes: none, no: none})
	}, []string{"n"}},
}

// Each of attachOverlays is over the input.
func TestAttachOverlaysOpen(t *testing.T) {
	for _, md := range attachOverlays {
		m, _, _ := attachShell(t, Options{}, 100, 30)
		md.open(m)
		if m.top() == modeInput || m.top() == modeSelection && !m.menuOpen() {
			t.Errorf("%s: stack %s", md.name, badges(m))
		}
		keys(m, md.back...)
		if m.top() != modeInput || m.menuOpen() {
			t.Errorf("%s: after %s: stack %s", md.name, md.back, badges(m))
		}
	}
}

// C6 (B5): a pasted path counts as typing: a follow ends and the view stays.
func TestAttachStopsFollow(t *testing.T) {
	m, _, d := attachShell(t, Options{}, 100, 30)
	m.moved, m.following, m.jf = false, true, &joinFollow{}
	feed(m, tea.PasteMsg{Content: d.dir + "/shot.png"})
	if !m.moved || m.following || m.jf != nil {
		t.Errorf("moved %v, following %v, join %v", m.moved, m.following, m.jf)
	}
	// What arrives later leaves the view, which it moves without the paste.
	for _, tc := range []struct {
		name          string
		before, after func(t *testing.T, m *Shell)
		to            string
	}{
		{"room list", func(_ *testing.T, m *Shell) { m.moved, m.restore = false, roomRef{0, "lab"} },
			func(_ *testing.T, m *Shell) { feed(m, roomsPut(0, labRoom)) }, "lab"},
		{"/join", func(_ *testing.T, m *Shell) {
			joinLineRun(m, "/join lab")
			feed(m, outboxOf(joinEntry(401, "lab", client.Queued)))
		}, func(_ *testing.T, m *Shell) { feed(m, roomsPut(0, labRoom), joinEnd(401, "lab", nil), outboxOf()) }, "lab"},
		{"/add-server", func(t *testing.T, m *Shell) {
			m.servers[1].session = ended(t, "wss://home.example/")
			m.follow, m.following = 1, true
		}, func(_ *testing.T, m *Shell) { m.followDue = true; feed(m, noticeTick{}) }, ""},
	} {
		for _, paste := range []bool{false, true} {
			m, _, d := attachShell(t, Options{}, 100, 30)
			first := m.cur
			tc.before(t, m)
			if paste {
				pasteIn(t, m, d.dir+"/shot.png")
			}
			tc.after(t, m)
			if (m.cur == first) != paste || !paste && tc.to != "" && m.cur.id != tc.to || paste && attachedName(m) == "" {
				t.Errorf("%s, paste %v: view %v, was %v; bar %q", tc.name, paste, m.cur, first, noteText(m))
			}
		}
	}
}

// C7 (B3, B17): not connected a file attaches; Enter is refused and all
// stays.
func TestAttachNotConnected(t *testing.T) {
	m, s, d := attachShell(t, Options{}, 100, 30)
	m.servers[0].state = client.Backoff
	m.reply = &replyDraft{id: proto.LogID(at(4, 14, 21))}
	keys(m, typed("look")...)
	pasteIn(t, m, d.dir+"/shot.png")
	keys(m, "enter")
	if attachedName(m) != "shot.png" || len(s.posts) != 0 || string(m.draft) != "look" || m.reply == nil || noteText(m) != "! not connected, nothing sent" {
		t.Errorf("bar %q, draft %q, file %q", noteText(m), string(m.draft), attachedName(m))
	}
}

// M4.2b5, B1, B5: a second path is added, also while the first is looked at.
func TestAttachOneFile(t *testing.T) {
	m, _, d := attachShell(t, Options{}, 100, 30)
	d.put(t, "two.png", pngHead)
	pasteIn(t, m, d.dir+"/shot.png")
	pasteIn(t, m, d.dir+"/two.png")
	if string(m.draft) != "" || attachedName(m) != "shot.png two.png" || len(d.asked) != 2 {
		t.Errorf("draft %q, bar %q, asked %q", string(m.draft), noteText(m), d.asked)
	}
	// And one being looked at.
	m, _, d = attachShell(t, Options{}, 100, 30)
	d.put(t, "two.png", pngHead)
	msg := attachMsg(t, feed(m, tea.PasteMsg{Content: d.dir + "/shot.png"}))
	feed(m, tea.PasteMsg{Content: d.dir + "/two.png"})
	if m.attachSeq != 1 || len(m.queued) != 1 {
		t.Errorf("looking: looks %d, waiting %d", m.attachSeq, len(m.queued))
	}
	_, cmd := m.Update(msg)
	m.Update(attachMsg(t, cmd))
	if attachedName(m) != "shot.png two.png" {
		t.Errorf("attached %q, bar %q", attachedName(m), noteText(m))
	}
}

// C9 (B5): the open runs apart from the loop, once, and the same file
// reaches the session.
func TestAttachOpensOnce(t *testing.T) {
	m, s, d := attachShell(t, Options{}, 100, 30)
	cmd := feed(m, tea.PasteMsg{Content: d.dir + "/shot.png"})
	if len(d.asked) != 0 || noteText(m) != "looking at shot.png…" {
		t.Fatalf("opened in the loop %q, bar %q", d.asked, noteText(m))
	}
	keys(m, "h", "i")
	m.Update(attachMsg(t, cmd))
	keys(m, "enter")
	if len(d.asked) != 1 || len(s.posts) != 1 || postFile(s.posts[0]).File != d.opened[0] || s.posts[0].Text != "hi" {
		t.Errorf("asked %q, posts %+v, bar %q", d.asked, s.posts, noteText(m))
	}
	d.open(t, 0)
}

// C10 (B6): what is no file to send goes in as text.
func TestAttachRefused(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		set        func(t *testing.T, m *Shell, d *disk) string
	}{
		{"not found", "", func(_ *testing.T, _ *Shell, d *disk) string { return d.dir + "/no.png" }},
		{"folder", "", func(t *testing.T, _ *Shell, d *disk) string {
			d.put(t, "f/x", "x")
			return d.dir + "/f"
		}},
		{"own", "is one of apron-tui's own files", func(t *testing.T, _ *Shell, d *disk) string { return d.put(t, "config/c", "x") }},
		{"permission", "permission denied", func(t *testing.T, m *Shell, d *disk) string {
			m.opts.Files = &Files{Open: func(string) (*sendfile.File, error) {
				return nil, &fs.PathError{Op: "open", Path: "x", Err: fs.ErrPermission}
			}}
			return d.dir + "/shot.png"
		}},
		{"too large", "shot.png is too large for the server: at most 1 KB", func(_ *testing.T, m *Shell, d *disk) string {
			feed(m, uploadServer(map[string]int64{"*": 1000, "image": 1000, "image/png": 1000}))
			return d.dir + "/shot.png"
		}},
	} {
		m, _, d := attachShell(t, Options{}, 160, 30)
		p := tc.set(t, m, d)
		pasteIn(t, m, p)
		if string(m.draft) != p || m.attach != nil || attachedName(m) != "" || !strings.Contains(noteText(m), tc.want) || tc.want == "" && noteText(m) != "" {
			t.Errorf("%s: draft %q, bar %q", tc.name, string(m.draft), noteText(m))
		}
		for i := range d.opened {
			d.closed(t, i)
		}
	}
}

// C11 (B7, B8): which files attach at once.
func TestAttachPictures(t *testing.T) {
	gif, jpg, webp := "GIF89a....", "\xff\xd8\xff\xe0....", "RIFF\x00\x00\x00\x00WEBPVP8 "
	for _, tc := range []struct {
		name, content string
		atOnce        bool
	}{
		{"a.png", pngHead, true}, {"a.jpg", jpg, true}, {"a.JPEG", jpg, true}, {"a.gif", gif, true},
		{"a.webp", webp, true}, {"b.png", jpg, true},
		{"t.png", "text", false}, {"p.txt", pngHead, false}, {"h.heic", "\x00\x00\x00\x18ftypheic", false},
	} {
		m, _, d := attachShell(t, Options{}, 100, 30)
		pasteIn(t, m, d.put(t, tc.name, tc.content))
		if got := attachedName(m) != ""; got != tc.atOnce || (m.confirm != nil) == tc.atOnce {
			t.Errorf("%s: attached %v, asked %q", tc.name, got, askedText(m))
		}
	}
	m, _, d := attachShell(t, Options{}, 160, 30)
	link := filepath.Join(d.dir, "l.png")
	if err := os.Symlink(filepath.Join(d.dir, "shot.png"), link); err != nil {
		t.Fatal(err)
	}
	pasteIn(t, m, link)
	if want := "attach l.png (→ " + d.dir + "/shot.png, 2.1 MB)? y/N"; askedText(m) != want {
		t.Errorf("symlink: asked %q, want %q", askedText(m), want)
	}
	m, _, d = attachShell(t, Options{}, 100, 30)
	if err := os.Symlink(d.dir, filepath.Join(d.dir, "via")); err != nil {
		t.Fatal(err)
	}
	pasteIn(t, m, d.dir+"/via/shot.png")
	if attachedName(m) != "shot.png" {
		t.Errorf("symlinked folder: asked %q", askedText(m))
	}
}

// C12 (B8): the question's answers, and its forms.
func TestAttachQuestion(t *testing.T) {
	m, _, d := attachShell(t, Options{}, 100, 30)
	p := d.dir + "/notes.txt"
	pasteIn(t, m, p)
	q := m.confirm
	if q == nil || q.question != "attach notes.txt (820 B)? y/N" {
		t.Fatalf("asked %q", askedText(m))
	}
	if got := q.narrow(24); got != "attach not… (820 B)? y/N" {
		t.Errorf("narrow %q", got)
	}
	if got := q.narrow(10); got != q.question {
		t.Errorf("too narrow %q", got)
	}
	m40, _, d40 := attachShell(t, Options{}, 40, 30)
	d40.put(t, "a-rather-long-name-of-a-report.pdf", "x")
	pasteIn(t, m40, d40.dir+"/a-rather-long-name-of-a-report.pdf")
	if got := plainScreen(m40); !strings.Contains(got, "(1 B)? y/N") || !strings.Contains(got, "attach a-ra") {
		t.Errorf("40 columns:\n%s", got)
	}
	for w, want := range map[int]string{100: "attach → a-r", 40: "attach → a-r"} {
		m, _, d := attachShell(t, Options{}, w, 30)
		target := d.put(t, "a-rather-long-name-of-a-report-"+strings.Repeat("and-more-", 9)+".pdf", "x")
		link := filepath.Join(d.dir, "l.pdf")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		pasteIn(t, m, link)
		if got := lastRow(m); !strings.Contains(got, want) || !strings.Contains(got, "… (1 B)? y/N") || strings.Contains(got, "l.pdf") {
			t.Errorf("symlink, %d columns: %q", w, got)
		}
		if got := m.confirm.narrow(24); got != "attach → a-r… (1 B)? y/N" {
			t.Errorf("symlink, 24 cells: %q", got)
		}
	}
	keys(m, "y", "n", "x") // too early
	if m.confirm == nil || string(m.draft) != "" {
		t.Fatalf("answered early: %q", string(m.draft))
	}
	answerY(m)
	if attachedName(m) != "notes.txt" || string(m.draft) != "" {
		t.Errorf("y: %q, draft %q", attachedName(m), string(m.draft))
	}
	for _, k := range []string{"n", "enter", "esc", "backspace", "ctrl+z", "ctrl+c"} {
		m, _, d := attachShell(t, Options{}, 100, 30)
		pasteIn(t, m, d.dir+"/notes.txt")
		if k != "ctrl+c" {
			step(m, settleTime)
		}
		keys(m, k)
		if m.confirm != nil || attachedName(m) != "" || string(m.draft) != d.dir+"/notes.txt" || noteText(m) != "" {
			t.Errorf("%s: draft %q, bar %q", k, string(m.draft), noteText(m))
		}
		d.closed(t, 0)
	}
}

// C13, C25 (B5, B9): the result is held while something is over the input,
// and settles back in the draft.
func TestAttachHeld(t *testing.T) {
	type c struct {
		name     string
		over     []string
		back     []string
		pic, txt bool // held for a picture, for another file
	}
	for _, tc := range []c{
		{"help", []string{"f1"}, []string{"esc"}, true, true},
		{"messages", []string{"up"}, []string{"esc"}, true, true},
		{"switcher", []string{"ctrl+o"}, []string{"esc"}, true, true},
		{"command line", []string{"up", "/"}, []string{"esc", "esc"}, true, true},
		{"list", []string{":", "s", "m", "tab"}, []string{"esc"}, true, true},
		{"command draft", []string{"/", "x"}, []string{"backspace", "backspace"}, false, true},
	} {
		for _, file := range []string{"shot.png", "notes.txt"} {
			m, _, d := attachShell(t, Options{}, 100, 30)
			cmd := feed(m, tea.PasteMsg{Content: d.dir + "/" + file})
			msg := attachMsg(t, cmd)
			keys(m, tc.over...)
			m.Update(msg)
			held := tc.pic
			if file == "notes.txt" {
				held = tc.txt
			}
			if got := m.attach != nil && m.confirm == nil && attachedName(m) == ""; got != held {
				t.Errorf("%s, %s: held %v, want %v: mode %v, bar %q", tc.name, file, got, held, m.top(), noteText(m))
				continue
			}
			keys(m, tc.back...)
			if attachedName(m) == "" && m.confirm == nil {
				t.Errorf("%s, %s: not settled: mode %v, draft %q", tc.name, file, m.top(), string(m.draft))
			}
		}
	}
	for _, md := range attachOverlays {
		for _, file := range []string{"shot.png", "notes.txt", "no.png"} {
			m, _, d := attachShell(t, Options{}, 100, 30)
			msg := attachMsg(t, feed(m, tea.PasteMsg{Content: d.dir + "/" + file}))
			md.open(m)
			over, asked := badges(m), askedText(m)
			m.Update(msg)
			if m.attach == nil || attachedName(m) != "" || badges(m) != over || askedText(m) != asked || string(m.draft) != "" {
				t.Errorf("%s, %s: not held: stack %s, draft %q", md.name, file, badges(m), string(m.draft))
				continue
			}
			keys(m, md.back...)
			ok := attachedName(m) == file
			switch file {
			case "notes.txt":
				ok = strings.HasPrefix(askedText(m), "attach notes.txt")
			case "no.png":
				ok = m.attach == nil && string(m.draft) == d.dir+"/no.png"
			}
			if !ok {
				t.Errorf("%s, %s: not settled: stack %s, draft %q, bar %q", md.name, file, badges(m), string(m.draft), noteText(m))
			}
		}
	}
	// An edit or a title over the draft holds it too.
	for _, e := range []*editDraft{{}, {thread: true}} {
		m, _, d := attachShell(t, Options{}, 100, 30)
		msg := attachMsg(t, feed(m, tea.PasteMsg{Content: d.dir + "/shot.png"}))
		m.edit = e
		m.Update(msg)
		if attachedName(m) != "" {
			t.Errorf("title %v: attached under it", e.thread)
		}
		m.edit = nil
		feed(m, noticeTick{})
		if attachedName(m) != "shot.png" {
			t.Errorf("title %v: not settled", e.thread)
		}
	}
	// A refused path never lands in a command.
	m, _, d := attachShell(t, Options{}, 100, 30)
	msg := attachMsg(t, feed(m, tea.PasteMsg{Content: d.dir + "/no.png"}))
	keys(m, "/", "x")
	m.comp.closed = true
	m.Update(msg)
	if string(m.draft) != "/x" || m.attach == nil {
		t.Errorf("refused: draft %q", string(m.draft))
	}
	// The editor's text comes back first.
	m, _, d = attachShell(t, Options{}, 100, 30)
	msg = attachMsg(t, feed(m, tea.PasteMsg{Content: d.dir + "/shot.png"}))
	m.draftJob = &draftJob{}
	m.Update(msg)
	if attachedName(m) != "" {
		t.Error("attached while the editor is open")
	}
	m.draftJob = nil
	feed(m, noticeTick{})
	if attachedName(m) != "shot.png" {
		t.Error("not attached after the editor")
	}
	// Its own look is apart from /upload's.
	m, _, d = attachShell(t, Options{}, 100, 30)
	msg = attachMsg(t, feed(m, tea.PasteMsg{Content: d.dir + "/notes.txt"}))
	m.draft = []rune("/upload a.png")
	m.setPos(len(m.draft))
	m.comp.closed = true
	up := keys(m, "enter")
	m.Update(msg)
	if m.look == nil || m.attach == nil {
		t.Fatalf("looks %v %v", m.look, m.attach)
	}
	lookDone(t, m, up)
	if !strings.HasPrefix(askedText(m), "send a.png") {
		t.Errorf("asked %q", askedText(m))
	}
	answerY(m)
	if !strings.HasPrefix(askedText(m), "attach notes.txt") {
		t.Errorf("after: asked %q", askedText(m))
	}
}

// C13, C25 (B9, B12, B22): leaving the room or another user ends a look, and
// an open question closes; its keys do nothing for a while.
func TestAttachEnds(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(m *Shell)
	}{
		{"left", func(m *Shell) { m.goTo(roomRef{0, "ops"}); feed(m, noticeTick{}) }},
		{"another user", func(m *Shell) {
			feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "eve"}}})
		}},
	} {
		for _, state := range []string{"running", "held", "asked"} {
			m, _, d := attachShell(t, Options{}, 100, 30)
			msg := attachMsg(t, feed(m, tea.PasteMsg{Content: d.dir + "/notes.txt"}))
			switch state {
			case "held":
				keys(m, "f1")
				m.Update(msg)
			case "asked":
				m.Update(msg)
			}
			tc.do(m)
			if state == "running" {
				m.Update(msg)
			}
			d.closed(t, 0)
			if m.attach != nil || m.confirm != nil || noteText(m) != "notes.txt was not attached" || string(m.draft) != "" {
				t.Errorf("%s, %s: bar %q, asked %q", tc.name, state, noteText(m), askedText(m))
			}
			if state == "asked" {
				keys(m, "y", "n", "enter", "ctrl+c")
				if string(m.draft) != "" || m.confirm != nil {
					t.Errorf("%s: keys after: draft %q", tc.name, string(m.draft))
				}
				step(m, settleTime)
				keys(m, "y")
				if string(m.draft) != "y" {
					t.Errorf("%s: later: draft %q", tc.name, string(m.draft))
				}
			}
		}
	}
}

// C14 (B10): the row.
func TestAttachRowGolden(t *testing.T) {
	for _, tc := range []struct {
		name  string
		o     Options
		w, h  int
		reply bool
	}{
		{"wide", Options{}, 100, 30, false},
		{"narrow", Options{}, 40, 30, false},
		{"reply", Options{}, 100, 30, true},
		{"ascii", Options{ASCII: true, NoColor: true}, 100, 30, false},
		{"four_rows_reply", Options{}, 40, 4, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, d := attachShell(t, tc.o, tc.w, tc.h)
			if tc.reply {
				m.reply = &replyDraft{id: proto.LogID(at(4, 14, 21))}
			}
			keys(m, typed("look at this")...)
			pasteIn(t, m, d.dir+"/shot.png")
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, []byte(screen(m)))
		})
	}
}

// C14, C15 (B10): the name is cut, the size never; the cursor, a tap and the
// pane's height count the row.
func TestAttachRowPlace(t *testing.T) {
	m, _, d := attachShell(t, Options{}, 40, 30)
	d.put(t, "a-very-long-name-of-a-picture-from-a-phone.png", pngHead)
	before := m.bodyHeight()
	pasteIn(t, m, d.dir+"/a-very-long-name-of-a-picture-from-a-phone.png")
	rows := strings.Split(plainScreen(m), "\n")
	n := len(rows)
	if !strings.HasPrefix(rows[n-3], "▤ a-very-long") || !strings.Contains(rows[n-3], "(8 B)") || strings.Contains(rows[n-3], "takes it off") {
		t.Errorf("row %q", rows[n-3])
	}
	if m.bodyHeight() != before-1 {
		t.Errorf("body %d, was %d", m.bodyHeight(), before)
	}
	keys(m, "h", "i")
	if c := m.View().Cursor; c == nil || c.Y != n-2 {
		t.Errorf("cursor %+v", c)
	}
	body := m.bodyHeight() + m.ruleRows()
	if got := m.tapTarget(1, body); got.region != "" {
		t.Errorf("tap on the row: %+v", got)
	}
	if got := m.tapTarget(3, body+1); got.region != "input" || got.at != 1 {
		t.Errorf("tap in the input: %+v", got)
	}
	if got := m.compRule(); got != body-1 {
		t.Errorf("popup on row %d, the rule is %d", got, body-1)
	}
}

// C16, C25 (B11): the file stays with its room's draft.
func TestAttachStays(t *testing.T) {
	m, _, d := attachShell(t, Options{}, 100, 30)
	pasteIn(t, m, d.dir+"/shot.png")
	check := func(what string) {
		t.Helper()
		if attachedName(m) != "shot.png" || !m.attachShown() {
			t.Errorf("%s: file %q, shown %v", what, attachedName(m), m.attachShown())
		}
		d.open(t, 0)
	}
	first := m.cur
	m.goTo(roomRef{0, "ops"})
	feed(m, noticeTick{})
	if m.attachShown() {
		t.Error("shown in another room")
	}
	m.goTo(first)
	feed(m, noticeTick{})
	check("room change")
	m.edit = &editDraft{thread: true}
	if m.attachShown() {
		t.Error("shown under a title")
	}
	m.edit = nil
	// The edit of a message, and the editor on the draft.
	srvFrame(m, 0, "Example Chat", append(slices.Clone(uploadCaps), "edit")...)
	feed(m, replyView(m, rec{id: at(4, 14, 30), from: "ada", name: "Ada", text: "mine"}))
	keys(m, typed("cap")...)
	keys(m, "esc", "G", "e")
	if !m.editing() || string(m.draft) != "mine" || m.attachShown() {
		t.Errorf("edit: draft %q, shown %v, bar %q", string(m.draft), m.attachShown(), noteText(m))
	}
	keys(m, "esc")
	if m.editing() || string(m.draft) != "cap" {
		t.Errorf("after the edit: draft %q", string(m.draft))
	}
	check("edit")
	e := edShell(t, m)
	keys(m, "ctrl+g")
	if len(e.paths) != 1 {
		t.Fatalf("no editor: bar %q", noteText(m))
	}
	e.ret("from the editor\n")
	if string(m.draft) != "from the editor" {
		t.Errorf("after the editor: draft %q", string(m.draft))
	}
	check("editor")
	m.clearText()
	keys(m, "up", "/")
	if m.attachShown() {
		t.Error("shown under the command line")
	}
	keys(m, "esc", "esc")
	check("command line")
	keys(m, typed("/mouse")...)
	m.comp.closed = true
	keys(m, "enter")
	check("command")
	m.replaceText([]rune("recalled"))
	feed(m, noticeTick{})
	check("replaced text")
	m.clearText()
	feed(m, noticeTick{})
	check("emptied text")
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "lars", Name: proto.Some("Lars")}}})
	check("same user")
}

// C16 (B11): text from no room takes its file along, never to another
// server.
func TestAttachFromNoRoom(t *testing.T) {
	for _, tc := range []struct {
		name string
		to   roomRef
		has  bool
		want string
	}{
		{"moves", roomRef{0, "general"}, false, "shot.png"},
		{"taken", roomRef{0, "general"}, true, "other.png"},
		{"another server", roomRef{1, "lobby"}, false, ""},
	} {
		m, _, d := attachShell(t, Options{}, 100, 30)
		to := tc.to
		if to.srv == 1 {
			to = m.order[len(m.order)-1].ref
		}
		f, err := sendfile.Open(d.dir+"/shot.png", d.env)
		if err != nil {
			t.Fatal(err)
		}
		m.attached = map[roomRef][]*attachment{{0, ""}: {{file: f}}}
		if tc.has {
			g, err := sendfile.Open(d.put(t, "other.png", pngHead), d.env)
			if err != nil {
				t.Fatal(err)
			}
			m.attached[to] = []*attachment{{file: g}}
		}
		m.cur, m.draftAt = to, roomRef{0, ""}
		m.moveFile()
		m.draftAt = to
		if attachedName(m) != tc.want || (m.attached[roomRef{0, ""}] != nil) != (to.srv == 1) {
			t.Errorf("%s: %q, bar %q", tc.name, attachedName(m), noteText(m))
		}
		if tc.has && noteText(m) != "shot.png was not attached" {
			t.Errorf("%s: bar %q", tc.name, noteText(m))
		}
	}
}

// C17 (B12): another user takes the file from every draft of that server.
func TestAttachOtherUser(t *testing.T) {
	m, _, d := attachShell(t, Options{}, 100, 30)
	pasteIn(t, m, d.dir+"/shot.png")
	first := m.cur
	m.goTo(roomRef{0, "ops"})
	feed(m, noticeTick{})
	pasteIn(t, m, d.dir+"/shot.png")
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "eve"}}})
	if len(m.attached) != 0 || noteText(m) != "2 files taken off: you are signed in as another account now" {
		t.Errorf("files %v, bar %q", m.attached, noteText(m))
	}
	d.closed(t, 0)
	d.closed(t, 1)
	if first.srv != 0 {
		t.Errorf("room %v", first)
	}
	// A draft set aside too; and by a sign-in that drops the old user's rows.
	aside := map[string]func(m *Shell){
		"in the input": func(*Shell) {},
		"edit":         func(m *Shell) { m.edit = &editDraft{} },
		"title":        func(m *Shell) { m.edit = &editDraft{thread: true} },
		"command line": func(m *Shell) { keys(m, "up", "/") },
	}
	for name, set := range aside {
		for _, dropped := range []bool{false, true} {
			m, _, d := attachShell(t, Options{}, 100, 30)
			pasteIn(t, m, d.dir+"/shot.png")
			set(m)
			if m.draftAway() != (name != "in the input") {
				t.Fatalf("%s: away %v", name, m.draftAway())
			}
			if dropped {
				m.servers[0].session = ended(t, m.servers[0].addr)
				m.dropOtherUsers(0, Server{Address: m.servers[0].addr, Session: &client.Session{}}, SignInOutcome{User: &proto.User{UserID: "eve"}})
			} else {
				feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "eve"}}})
			}
			if len(m.attached) != 0 {
				t.Errorf("%s, dropped %v: files %v", name, dropped, m.attached)
			}
			d.closed(t, 0)
		}
	}
}

// C18, C25 (B13): Backspace and Ctrl+H at the start take the file off, a
// held one stops before it.
func TestAttachBackspace(t *testing.T) {
	for _, k := range []string{"backspace", "ctrl+h"} {
		m, _, d := attachShell(t, Options{}, 100, 30)
		pasteIn(t, m, d.dir+"/shot.png")
		keys(m, "a", "b")
		// Held: a press every 90 ms.
		for range 12 {
			keys(m, k)
			step(m, 90*time.Millisecond)
		}
		if string(m.draft) != "" || attachedName(m) == "" {
			t.Fatalf("%s: held: draft %q, file %q", k, string(m.draft), attachedName(m))
		}
		// 299 ms after the last one.
		step(m, 209*time.Millisecond)
		keys(m, k)
		if attachedName(m) == "" {
			t.Fatalf("%s: the held key did not start the time again", k)
		}
		step(m, 300*time.Millisecond)
		keys(m, k)
		if attachedName(m) != "" || noteText(m) != "shot.png taken off" {
			t.Errorf("%s: %q, bar %q", k, attachedName(m), noteText(m))
		}
		d.closed(t, 0)
		keys(m, "ctrl+z")
		if attachedName(m) != "" {
			t.Error("Ctrl+Z brought it back")
		}
	}
	// At the start of a text.
	m, _, d := attachShell(t, Options{}, 100, 30)
	keys(m, "a")
	pasteIn(t, m, d.dir+"/shot.png")
	keys(m, "ctrl+a", "backspace")
	if attachedName(m) != "" || string(m.draft) != "a" {
		t.Errorf("start: %q, draft %q", attachedName(m), string(m.draft))
	}
	// A look ends, running or held.
	m, _, d = attachShell(t, Options{}, 100, 30)
	msg := attachMsg(t, feed(m, tea.PasteMsg{Content: d.dir + "/shot.png"}))
	keys(m, "backspace")
	m.Update(msg)
	if m.attach != nil || attachedName(m) != "" || noteText(m) != "shot.png was not attached" {
		t.Errorf("look: bar %q", noteText(m))
	}
	d.closed(t, 0)
}

// C18 (B13): tapped every 400 ms from deleting text or spaces, Backspace
// takes the file off, with no press lost (the user's try of M4.2b1).
func TestAttachBackspaceTapped(t *testing.T) {
	for _, k := range []string{"backspace", "ctrl+h"} {
		for _, text := range []string{"ab", "  "} {
			m, _, d := attachShell(t, Options{}, 100, 30)
			pasteIn(t, m, d.dir+"/shot.png")
			keys(m, typed(text)...)
			for range len(text) {
				keys(m, k)
				step(m, 400*time.Millisecond)
			}
			if string(m.draft) != "" || attachedName(m) == "" {
				t.Fatalf("%s, %q: draft %q, file %q", k, text, string(m.draft), attachedName(m))
			}
			keys(m, k)
			if attachedName(m) != "" || noteText(m) != "shot.png taken off" {
				t.Errorf("%s, %q: file %q, bar %q", k, text, attachedName(m), noteText(m))
			}
			d.closed(t, 0)
		}
	}
}

// C18 (B13): a press that a held key loses says so in the bar, in a narrow
// one too, and other words during a look.
func TestAttachBackspaceSays(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		o                             Options
		file, look, fileShort, lookSh string
	}{
		{"unicode", Options{}, "press ⌫ again to take the file off", "press ⌫ again to stop attaching", "⌫ again takes it off", "⌫ again stops it"},
		{"ascii", Options{ASCII: true, NoColor: true}, "press Backspace again to take the file off", "press Backspace again to stop attaching", "Backspace again takes it off", "Backspace again stops it"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			says := func(m *Shell, full, short string) {
				t.Helper()
				if noteText(m) != full {
					t.Errorf("bar %q, want %q", noteText(m), full)
				}
				if got := barText(m, 100); !strings.Contains(got, full) {
					t.Errorf("100 cells: %q", got)
				}
				if got := barText(m, 36); !strings.Contains(got, short) || strings.Contains(got, full) {
					t.Errorf("36 cells: %q, want %q", got, short)
				}
			}
			m, _, d := attachShell(t, tc.o, 100, 30)
			pasteIn(t, m, d.dir+"/shot.png")
			keys(m, "a", "backspace")
			step(m, 90*time.Millisecond)
			keys(m, "backspace")
			if attachedName(m) == "" {
				t.Fatal("the held key took the file off")
			}
			says(m, tc.file, tc.fileShort)

			m, _, d = attachShell(t, tc.o, 100, 30)
			msg := attachMsg(t, feed(m, tea.PasteMsg{Content: d.dir + "/shot.png"}))
			keys(m, "a", "backspace")
			step(m, 90*time.Millisecond)
			keys(m, "backspace")
			if m.attach == nil {
				t.Fatal("the held key ended the look")
			}
			says(m, tc.look, tc.lookSh)
			// The words go with the look.
			m.Update(msg)
			if attachedName(m) == "" || noteText(m) != "" {
				t.Errorf("attached: file %q, bar %q", attachedName(m), noteText(m))
			}
		})
	}
}

// C19, C25 (B14): Ctrl+Z right after the paste puts the path in its place.
func TestAttachUndo(t *testing.T) {
	m, _, d := attachShell(t, Options{}, 100, 30)
	p := d.dir + "/shot.png"
	keys(m, typed("see ")...)
	pasteIn(t, m, p)
	keys(m, "left", "right", "ctrl+z")
	if string(m.draft) != "see "+p || attachedName(m) != "" {
		t.Fatalf("draft %q, file %q", string(m.draft), attachedName(m))
	}
	d.closed(t, 0)
	keys(m, "ctrl+z")
	if string(m.draft) != "see " {
		t.Errorf("next: draft %q", string(m.draft))
	}
	for _, change := range [][]string{{"x"}, {"x", "ctrl+z"}, {"backspace"}} {
		m, _, d := attachShell(t, Options{}, 100, 30)
		keys(m, "a")
		pasteIn(t, m, d.dir+"/shot.png")
		keys(m, change...)
		keys(m, "ctrl+z")
		if attachedName(m) != "shot.png" {
			t.Errorf("%v: the file went", change)
		}
	}
	// In another visit of the room.
	m, _, d = attachShell(t, Options{}, 100, 30)
	pasteIn(t, m, d.dir+"/shot.png")
	first := m.cur
	m.goTo(roomRef{0, "ops"})
	feed(m, noticeTick{})
	m.goTo(first)
	feed(m, noticeTick{})
	keys(m, "ctrl+z")
	if attachedName(m) != "shot.png" {
		t.Error("another visit: the file went")
	}
	// During a look.
	m, _, d = attachShell(t, Options{}, 100, 30)
	msg := attachMsg(t, feed(m, tea.PasteMsg{Content: d.dir + "/shot.png"}))
	keys(m, "ctrl+z")
	m.Update(msg)
	if m.attach != nil || string(m.draft) != d.dir+"/shot.png" {
		t.Errorf("look: draft %q", string(m.draft))
	}
	d.closed(t, 0)
}

// C20 (B15): Enter sends the caption, mentions, reply and file in one
// message.
func TestAttachSends(t *testing.T) {
	for _, tc := range []struct{ draft, text string }{
		{"", ""}, {"  ", ""}, {"hi @ada", "hi @ada"}, {"a\nb\n", "a\nb"}, {"//x", "/x"},
	} {
		m, s, d := attachShell(t, Options{}, 100, 30)
		m.reply = &replyDraft{id: proto.LogID(at(4, 14, 21))}
		pasteIn(t, m, d.dir+"/shot.png")
		m.replaceText([]rune(tc.draft))
		m.comp.closed = true
		keys(m, "enter")
		if len(s.posts) != 1 {
			t.Errorf("%q: posts %d, bar %q", tc.draft, len(s.posts), noteText(m))
			continue
		}
		p := s.posts[0]
		if p.Text != tc.text || postFile(p) == nil || postFile(p).Name != "shot.png" || postFile(p).Type != "image/png" || p.ReplyTo == "" ||
			string(m.draft) != "" || m.reply != nil || len(m.attached) != 0 || m.confirm != nil {
			t.Errorf("%q: post %+v, draft %q", tc.draft, p, string(m.draft))
		}
		if tc.draft == "hi @ada" && !slices.Equal(p.Mentions, []string{"ada"}) {
			t.Errorf("mentions %v", p.Mentions)
		}
	}
	m, s, d := attachShell(t, Options{}, 100, 30)
	pasteIn(t, m, d.dir+"/shot.png")
	keys(m, typed("/mouse")...)
	m.comp.closed = true
	keys(m, "enter")
	if len(s.posts) != 0 || attachedName(m) != "shot.png" || string(m.draft) != "" {
		t.Errorf("command: posts %d, file %q", len(s.posts), attachedName(m))
	}
	// A caption too long keeps all.
	s.err = &proto.TooLargeError{Size: 300_000}
	keys(m, "x", "enter")
	if len(s.posts) != 0 || attachedName(m) != "shot.png" || string(m.draft) != "x" || noteText(m) == "" {
		t.Errorf("too long: file %q, draft %q", attachedName(m), string(m.draft))
	}
	d.open(t, 0)
}

// C21 (B16): Enter during a look sends nothing and says so.
func TestAttachEnterWhileLooking(t *testing.T) {
	for _, held := range []bool{false, true} {
		for _, draft := range []string{"", "hi", ":smile:", "@ada"} {
			m, s, d := attachShell(t, Options{}, 100, 30)
			msg := attachMsg(t, feed(m, tea.PasteMsg{Content: d.dir + "/shot.png"}))
			keys(m, typed(draft)...)
			if held {
				m.draftJob = &draftJob{}
				m.Update(msg)
			}
			if m.compShown() != (draft == "@ada") {
				t.Errorf("%q: list shown %v", draft, m.compShown())
			}
			keys(m, "enter")
			if m.compShown() || string(m.draft) != draft {
				t.Errorf("%q: list shown %v after, draft %q", draft, m.compShown(), string(m.draft))
			}
			if len(s.posts) != 0 || noteText(m) != "looking at shot.png…" || m.attach == nil {
				t.Errorf("held %v %q: posts %d, bar %q, draft %q", held, draft, len(s.posts), noteText(m), string(m.draft))
			}
		}
	}
}

// C21 (B16): with no room on any server Enter on no text signs in, with a
// look or a file, and both stay.
func TestAttachEnterSignsIn(t *testing.T) {
	for _, file := range []bool{false, true} {
		m, s, d := attachShell(t, Options{}, 100, 30)
		fa := withAccounts(m, SignInOutcome{User: ada()})
		msg := attachMsg(t, feed(m, tea.PasteMsg{Content: d.dir + "/shot.png"}))
		if file {
			m.Update(msg)
		}
		m.order, m.servers[0].signedOut = nil, true
		m.sendDraft()
		if len(fa.runs) != 1 && !m.signing || len(s.posts) != 0 || (m.attach == nil) != file || (attachedName(m) != "") != file {
			t.Errorf("file %v: signing %v, bar %q, look %v, file %q", file, m.signing, noteText(m), m.attach, attachedName(m))
		}
	}
}

// C22 (B18): a file whose size changed is not sent; a Stat that blocks holds
// the loop no longer than its limit.
func TestAttachSizeChanged(t *testing.T) {
	m, s, d := attachShell(t, Options{}, 100, 30)
	pasteIn(t, m, d.dir+"/shot.png")
	f, err := os.OpenFile(d.dir+"/shot.png", os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("more")
	_ = f.Close()
	keys(m, "enter")
	if len(s.posts) != 0 || noteText(m) != "shot.png changed since it was attached: nothing sent" || attachedName(m) != "shot.png" {
		t.Errorf("posts %d, bar %q", len(s.posts), noteText(m))
	}
	if got := m.notice.narrow(40).String(); got != "shot.png changed: nothing sent" {
		t.Errorf("narrow %q", got)
	}
	block := make(chan struct{})
	defer close(block)
	m.statFile = func(*os.File) (os.FileInfo, error) { <-block; return nil, errors.New("late") }
	start := time.Now()
	keys(m, "enter")
	if len(s.posts) != 1 || time.Since(start) > 5*time.Second {
		t.Errorf("blocked: posts %d, bar %q", len(s.posts), noteText(m))
	}
}

// C23 (B19): the join's question, its y after each change, and its no.
func TestAttachJoin(t *testing.T) {
	setup := func(t *testing.T) (*Shell, *outbox, *disk) {
		d := newDisk(t)
		d.put(t, "shot.png", pngHead+"12")
		m, s, _ := readingShell(t, Options{Files: d.files()}, 100, 30)
		feed(m, uploadServer(nil))
		pasteIn(t, m, d.dir+"/shot.png")
		keys(m, "h", "i", "enter")
		if want := "join #Lab and send shot.png (10 B)? y/N"; askedText(m) != want {
			t.Fatalf("asked %q, want %q, bar %q", askedText(m), want, noteText(m))
		}
		return m, s, d
	}
	m, s, _ := setup(t)
	answerY(m)
	if len(s.posts) != 1 || !s.posts[0].Join || s.posts[0].Text != "hi" || len(m.attached) != 0 {
		t.Errorf("y: %+v, bar %q", s.posts, noteText(m))
	}
	for _, tc := range []struct {
		name, want string
		do         func(m *Shell, d *disk)
	}{
		{"no", "nothing sent", nil},
		{"another user", "nothing sent: you are signed in as another account now", func(m *Shell, _ *disk) {
			feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "eve"}}})
		}},
		{"left", "nothing sent: #Lab is no longer open", func(m *Shell, _ *disk) { m.goTo(roomRef{0, "general"}); feed(m, noticeTick{}) }},
		{"offline", "! not connected, nothing sent", func(m *Shell, _ *disk) { m.servers[0].state = client.Backoff }},
		{"grew", "shot.png changed since it was attached: nothing sent", func(_ *Shell, d *disk) {
			_ = os.WriteFile(d.dir+"/shot.png", []byte(pngHead+"123"), 0o600)
		}},
	} {
		m, s, d := setup(t)
		if tc.do != nil {
			tc.do(m, d)
			answerY(m)
		} else {
			step(m, settleTime)
			keys(m, "n")
			if string(m.draft) != "hi" || attachedName(m) != "shot.png" {
				t.Errorf("no: draft %q", string(m.draft))
			}
		}
		if len(s.posts) != 0 || noteText(m) != tc.want {
			t.Errorf("%s: posts %d, bar %q, want %q", tc.name, len(s.posts), noteText(m), tc.want)
		}
	}
}

// attachUnsent sends the draft with shot.png and shows its row in state st.
func attachUnsent(t *testing.T, caption string, st client.EntryState) (*Shell, *outbox, *disk) {
	t.Helper()
	m, s, d := attachShell(t, Options{}, 100, 30)
	pasteIn(t, m, d.dir+"/shot.png")
	m.replaceText([]rune(caption))
	keys(m, "enter")
	p := s.posts[0]
	e := client.OutboxEntry{Key: 1, Post: p, State: st}
	feed(m, outboxOf(e))
	return m, s, d
}

// C24 (B20): `e` brings the text and the file back.
func TestAttachEditUnsent(t *testing.T) {
	for _, tc := range []struct{ caption, draft, want string }{
		{"one\ntwo", "", "one\ntwo"}, {"cap", "old", "cap\nold"}, {"", "old", "old"}, {"", "", ""},
	} {
		m, _, d := attachUnsent(t, tc.caption, client.Queued)
		m.replaceText([]rune(tc.draft))
		keys(m, "esc")
		if tc.draft == "" {
			keys(m, "esc")
			keys(m, "up")
		}
		cmd := keys(m, "e")
		if m.attach == nil {
			t.Fatalf("%q: no look: bar %q", tc.caption, noteText(m))
		}
		m.Update(attachMsg(t, cmd))
		if string(m.draft) != tc.want || attachedName(m) != "shot.png" || len(d.asked) != 2 {
			t.Errorf("%q: draft %q, file %q, asked %q", tc.caption, string(m.draft), attachedName(m), d.asked)
		}
		keys(m, "ctrl+z")
		if attachedName(m) != "" || !strings.Contains(string(m.draft), d.dir+"/shot.png") {
			t.Errorf("%q: Ctrl+Z: draft %q", tc.caption, string(m.draft))
		}
	}
	// Refused beside another file.
	m, s, d := attachUnsent(t, "cap", client.Queued)
	pasteIn(t, m, d.dir+"/shot.png")
	keys(m, "up", "e")
	if noteText(m) != attachHasFile || len(s.discards) != 0 {
		t.Errorf("beside: bar %q, discards %v", noteText(m), s.discards)
	}
	// Written with no answer: those words stand in place of `looking at`.
	for _, may := range []client.EntryState{client.Sending, client.Unconfirmed} {
		m, s, d := attachUnsent(t, "cap", client.Queued)
		s.states = map[uint64]client.EntryState{1: may} // written since the row was drawn
		keys(m, "up")
		cmd := keys(m, "e")
		if got := noteText(m); got != "back in the input; it may still be posted: check the room before sending it again" || m.attach == nil {
			t.Errorf("%v: bar %q, look %v", may, got, m.attach)
		}
		m.Update(attachMsg(t, cmd))
		if attachedName(m) != "shot.png" || !strings.Contains(noteText(m), "it may still be posted") {
			t.Errorf("%v: file %q, bar %q", may, attachedName(m), noteText(m))
		}
		d.open(t, 1)
	}
	// A missing file is said.
	m, _, d = attachUnsent(t, "cap", client.Queued)
	if err := os.Remove(d.dir + "/shot.png"); err != nil {
		t.Fatal(err)
	}
	keys(m, "up")
	cmd := keys(m, "e")
	m.Update(attachMsg(t, cmd))
	if string(m.draft) != "cap "+d.dir+"/shot.png" || !strings.HasPrefix(noteText(m), "not found") {
		t.Errorf("missing: draft %q, bar %q", string(m.draft), noteText(m))
	}
	// A server that takes none opens nothing.
	m, _, d = attachUnsent(t, "", client.Queued)
	srvFrame(m, 0, "Example Chat", "rooms", "command")
	keys(m, "up", "e")
	if string(m.draft) != d.dir+"/shot.png" || noteText(m) != "this server doesn't take files" || len(d.asked) != 1 {
		t.Errorf("takes none: draft %q, bar %q", string(m.draft), noteText(m))
	}
}

// B20: the row of a room that is gone shows in another room, where its file
// is not attached: the path goes in as text.
func TestAttachEditRoomGone(t *testing.T) {
	m, _, d := attachUnsent(t, "cap", client.Queued)
	m.servers[0].outbox[0].Post.RoomID = "gone"
	m.goTo(m.postRoom(0, "gone"))
	feed(m, noticeTick{})
	keys(m, "up", "e")
	if m.attach != nil || len(m.attached) != 0 || len(d.asked) != 1 ||
		string(m.draft) != "cap "+d.dir+"/shot.png" || noteText(m) != "shot.png was not attached" {
		t.Errorf("draft %q, bar %q, asked %q", string(m.draft), noteText(m), d.asked)
	}
}

// C13, C25 (B13, B15): a held result ends at Backspace, and a command runs
// during a look.
func TestAttachHeldEnds(t *testing.T) {
	m0, _, d0 := attachShell(t, Options{}, 100, 30)
	msg := attachMsg(t, feed(m0, tea.PasteMsg{Content: d0.dir + "/notes.txt"}))
	keys(m0, "/", "x")
	m0.comp.closed = true
	m0.Update(msg)
	keys(m0, "ctrl+a", "backspace")
	if m0.attach != nil || noteText(m0) != "notes.txt was not attached" || string(m0.draft) != "/x" {
		t.Errorf("held: draft %q, bar %q", string(m0.draft), noteText(m0))
	}
	d0.closed(t, 0)
	m, s, d := attachShell(t, Options{}, 100, 30)
	feed(m, tea.PasteMsg{Content: d.dir + "/shot.png"})
	keys(m, typed("/mouse")...)
	m.comp.closed = true
	keys(m, "enter")
	if len(s.posts) != 0 || string(m.draft) != "" || m.attach == nil {
		t.Errorf("command during a look: draft %q, bar %q", string(m.draft), noteText(m))
	}
}

// C25 (B11, B15): with the draft set aside, Enter, Backspace and Ctrl+Z are
// the edit's, the title's or the command line's, and the file stays.
func TestAttachAsideKeys(t *testing.T) {
	for name, set := range map[string]func(m *Shell){
		"edit":         func(m *Shell) { m.edit = &editDraft{} },
		"title":        func(m *Shell) { m.edit = &editDraft{thread: true} },
		"command line": func(m *Shell) { keys(m, "up", "/") },
	} {
		for _, k := range []string{"backspace", "ctrl+h", "ctrl+z", "enter"} {
			m, s, d := attachShell(t, Options{}, 100, 30)
			pasteIn(t, m, d.dir+"/shot.png")
			a := m.attached[m.cur]
			set(m)
			step(m, time.Minute)
			keys(m, k)
			if !slices.Equal(m.attached[m.cur], a) || len(s.posts) != 0 || strings.Contains(string(m.draft), d.dir) {
				t.Errorf("%s, %s: file %v, posts %d, draft %q", name, k, m.attached[m.cur], len(s.posts), string(m.draft))
			}
			d.open(t, 0)
		}
	}
}

// C25: the other cells: keys and pastes at the two questions, and at a held
// result.
func TestAttachOtherCells(t *testing.T) {
	// The join's question: Backspace and Ctrl+Z are a no.
	for _, k := range []string{"backspace", "ctrl+z", "enter"} {
		d := newDisk(t)
		d.put(t, "shot.png", pngHead)
		m, s, _ := readingShell(t, Options{Files: d.files()}, 100, 30)
		feed(m, uploadServer(nil))
		pasteIn(t, m, d.dir+"/shot.png")
		keys(m, "enter")
		keys(m, k)
		if m.confirm == nil {
			t.Fatalf("%s: answered early", k)
		}
		step(m, settleTime)
		keys(m, k)
		if m.confirm != nil || noteText(m) != nothingSent || attachedName(m) != "shot.png" || len(s.posts) != 0 {
			t.Errorf("join, %s: bar %q, file %q", k, noteText(m), attachedName(m))
		}
	}
	// The look's question: a second path is left out.
	m, _, d := attachShell(t, Options{}, 100, 30)
	pasteIn(t, m, d.dir+"/notes.txt")
	q := askedText(m)
	feed(m, tea.PasteMsg{Content: d.dir + "/shot.png"})
	if askedText(m) != q || string(m.draft) != "" || len(d.asked) != 1 || noteText(m) != "! a paste while asking was left out" {
		t.Errorf("question: asked %q, draft %q, bar %q", askedText(m), string(m.draft), noteText(m))
	}
	// A held result: Ctrl+Z ends it, a second path goes in as text.
	held := func() (*Shell, *disk) {
		m, _, d := attachShell(t, Options{}, 100, 30)
		keys(m, typed("a :smi")...)
		msg := attachMsg(t, feed(m, tea.PasteMsg{Content: d.dir + "/shot.png"}))
		keys(m, "tab")
		m.Update(msg)
		if !m.compShown() || m.attach == nil || !m.attach.done {
			t.Fatalf("not held under a list: list %v, look %+v", m.compShown(), m.attach)
		}
		return m, d
	}
	m, d = held()
	keys(m, "ctrl+z")
	if m.attach != nil || m.compShown() || string(m.draft) != "a :smi"+d.dir+"/shot.png" {
		t.Errorf("held, Ctrl+Z: draft %q, list %v", string(m.draft), m.compShown())
	}
	d.closed(t, 0)
	// The paste closes the list, so that the first file then attaches, and
	// the second waits its turn behind it.
	m, d = held()
	d.put(t, "a.png", pngHead)
	_, cmd := m.Update(tea.PasteMsg{Content: d.dir + "/a.png"})
	m.Update(attachMsg(t, cmd))
	if string(m.draft) != "a :smi" || len(d.asked) != 2 || attachedName(m) != "shot.png a.png" {
		t.Errorf("held, second path: draft %q, bar %q, file %q", string(m.draft), noteText(m), attachedName(m))
	}
	// Under a list the room is left, or another user signs in.
	for name, do := range map[string]func(m *Shell){
		"left": func(m *Shell) { m.goTo(roomRef{0, "ops"}); feed(m, noticeTick{}) },
		"user": func(m *Shell) { feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "eve"}}}) },
	} {
		m, d := held()
		do(m)
		if m.attach != nil || len(m.attached) != 0 || noteText(m) != "shot.png was not attached" {
			t.Errorf("held, %s: look %v, bar %q", name, m.attach, noteText(m))
		}
		d.closed(t, 0)
	}
	// Under a list Backspace at the start ends the look and closes the list.
	m, _, d = attachShell(t, Options{}, 100, 30)
	msg := attachMsg(t, feed(m, tea.PasteMsg{Content: d.dir + "/shot.png"}))
	keys(m, "/")
	if !m.compShown() {
		t.Fatal("no list")
	}
	m.Update(msg)
	step(m, time.Minute)
	m.setPos(0)
	keys(m, "backspace")
	if m.attach != nil || attachedName(m) != "" || m.compShown() || string(m.draft) != "/" {
		t.Errorf("list, Backspace: look %v, file %q, list %v", m.attach, attachedName(m), m.compShown())
	}
	d.closed(t, 0)
	// While the editor is open, another user signs in.
	m, _, d = attachShell(t, Options{}, 100, 30)
	msg = attachMsg(t, feed(m, tea.PasteMsg{Content: d.dir + "/shot.png"}))
	m.draftJob = &draftJob{}
	m.Update(msg)
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "eve"}}})
	if m.attach != nil || len(m.attached) != 0 {
		t.Error("the editor open: the look goes on for another user")
	}
	d.closed(t, 0)
	// A command in the text: Backspace at the start takes the file off.
	m, _, d = attachShell(t, Options{}, 100, 30)
	pasteIn(t, m, d.dir+"/shot.png")
	keys(m, typed("/mouse")...)
	step(m, time.Minute)
	keys(m, "ctrl+a", "backspace")
	if attachedName(m) != "" || string(m.draft) != "/mouse" || noteText(m) != "shot.png taken off" {
		t.Errorf("command: file %q, draft %q, bar %q", attachedName(m), string(m.draft), noteText(m))
	}
	d.closed(t, 0)
}

// C24 (B20): the words that a message may have been posted stand in place of
// `looking at`.
func TestAttachEditMayBePosted(t *testing.T) {
	m, _, _ := attachUnsent(t, "cap", client.Queued)
	m.servers[0].outbox[0].State = client.Failed
	m.servers[0].outbox[0].MayBePosted = true
	m.servers[0].outbox[0].Failure = &client.Failure{Cause: client.Expired}
	feed(m, noticeTick{})
	keys(m, "up", "e")
	if got := noteText(m); !strings.Contains(got, "check the room") || m.attach == nil {
		t.Errorf("bar %q, look %v", got, m.attach)
	}
}

// C24 (B20): `Try again` on the red row of an attached message opens the
// same path.
func TestAttachTryAgain(t *testing.T) {
	m, _, d := attachShell(t, Options{}, 100, 30)
	d.put(t, "my shot's.png", pngHead)
	pasteIn(t, m, d.dir+`/my\ shot\'s.png`)
	keys(m, "enter")
	feed(m, uploadEnds(nil, client.UploadEnd{Upload: client.Upload{Key: 1, Name: "my shot's.png", RoomID: "general"}, Err: errors.New("boom")}))
	f := m.failed[0]
	cmd := m.tryAgain(f)
	if m.look == nil {
		t.Fatalf("no try: line %q, bar %q", f.line, noteText(m))
	}
	lookDone(t, m, cmd)
	if len(d.opened) != 2 {
		t.Errorf("line %q: asked %q, bar %q", f.line, d.asked, noteText(m))
	}
}

// C27 (B4, B8, B10; S-M11): a hostile name and target are drawn safely.
func TestAttachHostile(t *testing.T) {
	screens := func(bad string) []string {
		m, _, d := attachShell(t, Options{}, 200, 30)
		name := bad + "MARK.pdf"
		link := false
		m.opts.Files = &Files{Open: func(string) (*sendfile.File, error) {
			f, err := os.Open(filepath.Join(d.dir, "a.png"))
			if err != nil {
				return nil, err
			}
			return &sendfile.File{File: f, Size: 3, Name: name, RealPath: "/real/" + bad + "PATH", Link: link}, nil
		}}
		var out []string
		draw := func(want string) {
			got := screen(m)
			if !strings.Contains(ansi.Strip(got), want) {
				t.Errorf("%q not on screen:\n%s", want, ansi.Strip(got))
			}
			out = append(out, got)
		}
		link = true
		pasteIn(t, m, "/x/y")
		draw("PATH, 3 B)? y/N")
		answerY(m)
		draw("MARK.pdf (3 B)")
		feed(m, tea.PasteMsg{Content: "/x/y" + strings.Repeat(" /x/y", 10)})
		draw("at most 10 files in a message")
		m.clearText()
		keys(m, "ctrl+a")
		step(m, 2*time.Second)
		keys(m, "backspace")
		draw("MARK.pdf taken off")
		// Each of the bar's other words, on a shell of its own.
		fresh := func(cond func(m *Shell)) *Shell {
			m, _, _ = attachShell(t, Options{}, 200, 30)
			m.opts.Files = &Files{Open: func(string) (*sendfile.File, error) {
				f, err := os.Open(filepath.Join(d.dir, "a.png"))
				if err != nil {
					return nil, err
				}
				return &sendfile.File{File: f, Size: 3, Name: name, Picture: true}, nil
			}}
			if cond != nil {
				cond(m)
			}
			return m
		}
		// The name of a look is the path's; a paste holds no control bytes.
		path := "/x/" + cleanTyped(strings.ReplaceAll(strings.ReplaceAll(bad, "\n", ""), "/", "")) + "LOOK.pdf"
		fresh(nil)
		m.startAttach([]string{path}, path, false, "")
		draw("LOOK.pdf…")
		m.startAttach([]string{"/x/" + strings.ReplaceAll(bad, "/", "") + "LOOK.pdf"}, path, false, "")
		draw("looking at ")
		step(m, time.Minute)
		keys(m, "backspace")
		draw("LOOK.pdf was not attached")
		fresh(nil)
		pasteIn(t, m, "/x/y")
		keys(m, "enter") // its size is not 3
		draw("MARK.pdf changed since it was attached: nothing sent")
		feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "eve"}}})
		draw("MARK.pdf taken off: you are signed in as another account now")
		fresh(func(m *Shell) {
			feed(m, uploadServer(map[string]int64{"*": 1, "application": 1, "application/pdf": 1}))
		})
		pasteIn(t, m, "/x/y")
		draw("MARK.pdf is too large for the server")
		fresh(func(m *Shell) {
			m.opts.Files.Open = func(string) (*sendfile.File, error) {
				return nil, &fs.PathError{Op: "open " + bad + "WHY", Path: "x", Err: fs.ErrPermission}
			}
		})
		pasteIn(t, m, "/x/y")
		draw("WHY")
		files := m.opts.Files
		files.Open = func(p string) (*sendfile.File, error) {
			return nil, fmt.Errorf("%w: %sGONE", sendfile.ErrNotFound, bad)
		}
		m.clearText()
		m.Update(attachMsg(t, m.startAttach([]string{"/x/y"}, "/x/y", true, "")))
		draw("GONE")
		// The join's question.
		m, _, _ = readingShell(t, Options{Files: files}, 200, 30)
		feed(m, uploadServer(nil))
		f, err := os.Open(filepath.Join(d.dir, "a.png"))
		if err != nil {
			t.Fatal(err)
		}
		m.attached = map[roomRef][]*attachment{m.cur: {{file: &sendfile.File{File: f, Size: 2_100_000, Name: name, RealPath: "/real/" + bad + "PATH", Link: true}}}}
		keys(m, "enter")
		draw("PATH, 2.1 MB)? y/N")
		return out
	}
	plain, hard := screens(""), screens(hostile.All)
	for i := range hard {
		hostile.Check(t, "screen", hard[i], hostile.Styles(plain[i]))
	}
}

// C26 (B5, B9, B11, B12): over random orders, each opened file is held once
// or closed, and none is sent to another room than it was pasted in.
func TestAttachOrders(t *testing.T) {
	for seed := range uint64(150) {
		r := rand.New(rand.NewPCG(seed, 1))
		m, s, d := attachShell(t, Options{}, 100, 30)
		rooms := []roomRef{m.cur, {0, "ops"}}
		pastedIn := map[string]string{} // file name → room
		var pending []attachLookedMsg
		n := 0
		var log []string
		do := func(op int) {
			switch op {
			case 0:
				n++
				name := "f" + string(rune('a'+n%26)) + string(rune('a'+n/26)) + ".png"
				if r.IntN(2) == 0 {
					name = strings.TrimSuffix(name, ".png") + ".txt"
				}
				p := d.put(t, name, pngHead)
				seq := m.attachSeq
				cmd := feed(m, tea.PasteMsg{Content: p})
				if m.attachSeq != seq {
					pastedIn[name] = m.cur.id
					pending = append(pending, attachMsg(t, cmd))
				}
			case 1:
				if len(pending) > 0 {
					m.Update(pending[0])
					pending = pending[1:]
				}
			case 2:
				m.goTo(rooms[r.IntN(2)])
				feed(m, noticeTick{})
			case 3:
				keys(m, []string{"x", "enter", "backspace", "ctrl+z", "esc", "ctrl+a"}[r.IntN(6)])
			case 4:
				step(m, time.Duration(r.IntN(3))*time.Second)
				keys(m, []string{"y", "n", "backspace", "enter"}[r.IntN(4)])
			case 5:
				feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: []string{"lars", "lars", "lars", "eve"}[r.IntN(4)]}}})
			case 6: // an edit stays open until this comes again
				if m.edit == nil {
					m.edit = &editDraft{aside: draftState{text: draftText{draft: m.draft}, reply: m.reply}}
				} else {
					m.endEdit()
				}
				feed(m, noticeTick{})
			}
		}
		for range 60 {
			op := r.IntN(7)
			log = append(log, string(rune('0'+op)))
			do(op)
		}
		for _, msg := range pending {
			m.Update(msg)
		}
		held := map[*os.File]int{}
		for _, files := range m.attached {
			for _, a := range files {
				held[a.file.File]++
			}
		}
		for _, l := range m.looks() {
			for _, g := range l.got {
				if g.file != nil {
					held[g.file.File]++
				}
			}
		}
		for _, p := range s.posts {
			for _, f := range p.Files {
				held[f.File.(*os.File)]++
				if pastedIn[f.Name] != p.RoomID {
					t.Fatalf("seed %d %v: %s pasted in %q, sent to %q", seed, log, f.Name, pastedIn[f.Name], p.RoomID)
				}
			}
		}
		for i, f := range d.opened {
			switch held[f] {
			case 0:
				d.closed(t, i)
			case 1:
				d.open(t, i)
			default:
				t.Fatalf("seed %d %v: file %d held %d times", seed, log, i, held[f])
			}
		}
		if t.Failed() {
			t.Fatalf("seed %d %v", seed, log)
		}
	}
}

// B12: the same account under a new user_id keeps its file and its look, in
// every room; another account keeps neither.
func TestAttachSameAccountRenamed(t *testing.T) {
	for _, same := range []bool{true, false} {
		m, _, d := attachShell(t, Options{}, 100, 30)
		pasteIn(t, m, d.dir+"/shot.png")
		first := m.cur
		m.goTo(roomRef{0, "ops"})
		feed(m, noticeTick{})
		msg := attachMsg(t, feed(m, tea.PasteMsg{Content: d.dir + "/a.png"}))
		feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "lars2"}, Previous: "lars", SameAccount: same}})
		if (m.attached[first] != nil) != same || (m.attach != nil) != same {
			t.Errorf("same %v: files %v, look %v, bar %q", same, m.attached, m.attach, noteText(m))
		}
		feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "eve"}, Previous: "lars2"}})
		m.Update(msg)
		if len(m.attached) != 0 || m.attach != nil {
			t.Errorf("same %v: another account keeps %v", same, m.attached)
		}
	}
}

// B20: the words that a message may have been posted stay beside the
// refusal of its file, also where the bar has room for one of them.
func TestAttachEditKeepsWarning(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		set        func(t *testing.T, m *Shell, d *disk)
	}{
		{"gone", "not found", func(t *testing.T, _ *Shell, d *disk) {
			if err := os.Remove(d.dir + "/shot.png"); err != nil {
				t.Fatal(err)
			}
		}},
		{"limit", "too large for the server", func(_ *testing.T, m *Shell, _ *disk) {
			feed(m, uploadServer(map[string]int64{"*": 1000, "image": 1000, "image/png": 1000}))
		}},
		{"takes none", "this server doesn't take files", func(_ *testing.T, m *Shell, _ *disk) {
			srvFrame(m, 0, "Example Chat", "rooms", "command")
		}},
	} {
		m, _, d := attachUnsent(t, "cap", client.Queued)
		e := &m.servers[0].outbox[0]
		e.State, e.MayBePosted, e.Failure = client.Failed, true, &client.Failure{Cause: client.Expired}
		tc.set(t, m, d)
		feed(m, noticeTick{})
		keys(m, "up")
		if cmd := keys(m, "e"); m.attach != nil {
			m.Update(attachMsg(t, cmd))
		}
		if got := noteText(m); !strings.Contains(got, tc.want) || !strings.Contains(got, "check the room") {
			t.Errorf("%s: bar %q", tc.name, got)
		}
		if got := m.notice.short.String(); !strings.Contains(got, "check the room") || m.notice.narrow != nil {
			t.Errorf("%s: narrow bar %q", tc.name, got)
		}
	}
}

// B11: the file of a pane with no room, on a server without rooms, waits
// there while another server's room is in view.
func TestAttachRoomlessServerKeeps(t *testing.T) {
	m, _, d := attachShell(t, Options{}, 100, 30)
	pasteIn(t, m, d.dir+"/shot.png")
	a := m.attached[m.cur]
	none := roomRef{0, ""}
	m.attached = map[roomRef][]*attachment{none: a}
	m.cur, m.draftAt = m.order[len(m.order)-1].ref, none
	if m.cur.srv != 1 || m.viewRoom(m.cur) == nil {
		t.Fatalf("in %v", m.cur)
	}
	m.moveFile()
	if !slices.Equal(m.attached[none], a) || len(m.attached) != 1 || noteText(m) != "" {
		t.Errorf("files %v, bar %q", m.attached, noteText(m))
	}
	d.open(t, 0)
}

// B9: no path lands in a command: Ctrl+Z there is as on any text.
func TestAttachUndoOverCommand(t *testing.T) {
	m, _, d := attachShell(t, Options{}, 100, 30)
	msg := attachMsg(t, feed(m, tea.PasteMsg{Content: d.dir + "/shot.png"}))
	keys(m, typed("/deploy x")...)
	m.comp.closed = true
	m.Update(msg)
	if attachedName(m) != "shot.png" {
		t.Fatalf("not attached: bar %q", noteText(m))
	}
	keys(m, "ctrl+z")
	if strings.Contains(string(m.draft), d.dir) || attachedName(m) != "shot.png" {
		t.Errorf("draft %q, file %q", string(m.draft), attachedName(m))
	}
}

// B20: a path that `e` puts back is a word of its own, and never makes a
// message that waits a command.
func TestAttachEditPathApart(t *testing.T) {
	for _, tc := range []struct{ caption, draft, want string }{
		{"look at this", "", "look at this PATH"},
		{"cap", "old", "cap PATH\nold"},
		{"", "see you at 5", "see you at 5 PATH"},
		{"", "", "PATH"},
	} {
		for _, how := range []string{"missing", "ctrl+z"} {
			m, _, d := attachUnsent(t, tc.caption, client.Queued)
			m.replaceText([]rune(tc.draft))
			keys(m, "esc")
			if how == "missing" {
				if err := os.Remove(d.dir + "/shot.png"); err != nil {
					t.Fatal(err)
				}
			}
			m.Update(attachMsg(t, keys(m, "e")))
			if how == "ctrl+z" {
				keys(m, "ctrl+z")
			}
			if want := strings.ReplaceAll(tc.want, "PATH", d.dir+"/shot.png"); string(m.draft) != want {
				t.Errorf("%s, %q over %q: %q, want %q", how, tc.caption, tc.draft, string(m.draft), want)
			}
		}
	}
}

// B6: a line of text that only starts as a path is no file: nothing is said.
func TestAttachLongLineIsText(t *testing.T) {
	m, _, d := attachShell(t, Options{}, 100, 30)
	for _, s := range []string{"/r/golang " + strings.Repeat("words ", 60), d.dir + "/notes.txt/x", d.dir + "/notes.txt/x y"} {
		m.clearText()
		pasteIn(t, m, s)
		if string(m.draft) != s || noteText(m) != "" {
			t.Errorf("%.30q: draft %.30q, bar %q", s, string(m.draft), noteText(m))
		}
	}
	// The second path is tried after such an error too (B1).
	var asked []string
	m.clearText()
	m.opts.Files = &Files{Open: func(p string) (*sendfile.File, error) {
		asked = append(asked, p)
		return nil, &os.PathError{Op: "open", Path: p, Err: syscall.ENAMETOOLONG}
	}}
	pasteIn(t, m, `/a/b\ c`)
	if len(asked) != 2 || noteText(m) != "" {
		t.Errorf("asked %q, bar %q", asked, noteText(m))
	}
}

// B17: the end of the session is said in /upload's words.
func TestAttachSessionEnded(t *testing.T) {
	m, s, d := attachShell(t, Options{}, 100, 30)
	pasteIn(t, m, d.dir+"/shot.png")
	s.err = client.ErrOutboxGone
	keys(m, "enter")
	if noteText(m) != "! not sent: the session ended" || attachedName(m) != "shot.png" {
		t.Errorf("bar %q, file %q", noteText(m), attachedName(m))
	}
	d.open(t, 0)
}

// B11: a new thread's link never goes under a file you attached there, or
// one being looked at, in view or parked.
func TestAttachTakesNoLink(t *testing.T) {
	link := &replyDraft{id: proto.LogID(at(4, 14, 21)), link: true}
	m, _, d := attachShell(t, Options{}, 100, 30)
	here := m.cur
	msg := attachMsg(t, feed(m, tea.PasteMsg{Content: d.dir + "/shot.png"}))
	m.parkLink(here, link)
	if m.reply != nil {
		t.Error("under a look")
	}
	m.Update(msg)
	m.parkLink(here, link)
	if m.reply != nil {
		t.Error("under a file in view")
	}
	m.goTo(roomRef{0, "ops"})
	feed(m, noticeTick{})
	m.parkLink(here, link)
	if m.drafts[here].reply != nil {
		t.Error("under a parked file")
	}
	m.parkLink(m.cur, link)
	if m.reply != link {
		t.Error("none where there is no file")
	}
}

// C34 (B23; N116, spec 4.1): a line whose first word has a second / is never
// run or sent as a command, from the draft or the command line, in a joined
// room or one open to read: the line and the file stay.
func TestN116_PathIsNotACommand(t *testing.T) {
	const wide = "that looks like a path: nothing sent; another / in front sends it as a message"
	const narrow = "a path: nothing sent"
	type maker func(t *testing.T, w int) (*Shell, *outbox, *disk)
	places := map[string]maker{
		"joined": func(t *testing.T, w int) (*Shell, *outbox, *disk) { return attachShell(t, Options{}, w, 30) },
		"open to read": func(t *testing.T, w int) (*Shell, *outbox, *disk) {
			_, _, d := attachShell(t, Options{}, w, 30)
			m, s, _ := readingShell(t, Options{Files: d.files()}, w, 30)
			feed(m, uploadServer(nil))
			return m, s, d
		},
		"no commands": func(t *testing.T, w int) (*Shell, *outbox, *disk) {
			m, s, d := attachShell(t, Options{}, w, 30)
			srvFrame(m, 0, "Example Chat", "rooms", "embed:upload")
			return m, s, d
		},
	}
	for place, open := range places {
		for _, line := range []string{"DIR/shot.png", "DIR/shot.png look at this", "DIR/shot.png\nsecond line", "/tmp/a.png look", `/My\ Files/shot.png`, `/My\ Own\ Files/shot.png look`, "/My\u00a0Files/a.png", "/My\u202fFiles/a.png look", "/upload/x", "/notify/x", "/keys/"} {
			for _, w := range []int{100, 40} {
				for _, onLine := range []bool{false, true} { // the command line
					m, s, d := open(t, w)
					if onLine {
						keys(m, "up", "/")
					} else {
						pasteIn(t, m, d.dir+"/shot.png")
					}
					if (m.slash != nil) != onLine || (attachedName(m) != "") == onLine {
						t.Fatalf("%s: command line %v, file %q", place, m.slash != nil, attachedName(m))
					}
					line := strings.ReplaceAll(line, "DIR", d.dir)
					m.replaceText([]rune(line))
					m.comp.closed = true
					keys(m, "enter")
					want := wide
					if onLine || w == 40 {
						want = narrow
					}
					name := fmt.Sprintf("%s, %q, command line %v, %d columns", place, line, onLine, w)
					if len(s.cmds) != 0 || len(s.posts) != 0 || m.confirm != nil || m.top() != modeInput || string(m.draft) != line || len(m.historyHere()) != 0 {
						t.Errorf("%s: commands %q, posts %d, draft %q, history %q", name, s.cmdTexts(), len(s.posts), string(m.draft), m.historyHere())
					}
					if scr := plainScreen(m); !strings.Contains(scr, want) || want != wide && strings.Contains(scr, "looks like") {
						t.Errorf("%s: no %q in\n%s", name, want, scr)
					}
					if !onLine && attachedName(m) != "shot.png" {
						t.Errorf("%s: the file went", name)
					}
				}
			}
		}
	}
}

// N116 (M4.2b5, B6): a path that goes into a line that looks like a path leaves
// it one, by every way it can go in, wherever the cursor is in the first word:
// Enter runs and sends nothing. Nor does it make a command of a message that
// starts with //: at 1 in one the path goes to the end, a lone paste's too, also
// one that starts with a space.
func TestN116_PathLineStaysOneWithCursorInside(t *testing.T) {
	// Each does set, which puts the line there and the cursor in it, and gives
	// the path that went in.
	for _, lead := range []string{"", " "} {
		for how, do := range map[string]func(t *testing.T, m *Shell, s *outbox, d *disk, set func()) string{
			"no": func(t *testing.T, m *Shell, _ *outbox, d *disk, set func()) string {
				set()
				pasteIn(t, m, lead+d.dir+"/notes.txt")
				step(m, settleTime)
				keys(m, "n")
				return d.dir + "/notes.txt"
			},
			"not found": func(t *testing.T, m *Shell, _ *outbox, d *disk, set func()) string {
				set()
				pasteIn(t, m, lead+d.dir+"/gone.txt")
				return d.dir + "/gone.txt"
			},
			"refused": func(t *testing.T, m *Shell, _ *outbox, d *disk, set func()) string {
				set()
				d.put(t, "state/tokens", "x") // one of apron-tui's own
				pasteIn(t, m, lead+d.dir+"/state/tokens")
				return d.dir + "/state/tokens"
			},
			"ctrl+z": func(t *testing.T, m *Shell, _ *outbox, d *disk, set func()) string {
				set()
				pasteIn(t, m, lead+d.dir+"/shot.png")
				keys(m, "ctrl+z")
				return d.dir + "/shot.png"
			},
			"ctrl+z in the look": func(_ *testing.T, m *Shell, _ *outbox, d *disk, set func()) string {
				set()
				feed(m, tea.PasteMsg{Content: lead + d.dir + "/shot.png"})
				keys(m, "ctrl+z")
				return d.dir + "/shot.png"
			},
			"over 10": func(_ *testing.T, m *Shell, _ *outbox, d *disk, set func()) string {
				set()
				p := strings.TrimSpace(strings.Repeat(d.dir+"/shot.png ", 11))
				feed(m, tea.PasteMsg{Content: lead + p})
				return p
			},
			"no files taken": func(_ *testing.T, m *Shell, _ *outbox, d *disk, set func()) string {
				set()
				srvFrame(m, 0, "Example Chat", "rooms", "command")
				feed(m, tea.PasteMsg{Content: lead + d.dir + "/shot.png"})
				return d.dir + "/shot.png"
			},
			"no files at its turn": func(t *testing.T, m *Shell, _ *outbox, d *disk, set func()) string {
				set()
				msg := attachMsg(t, feed(m, tea.PasteMsg{Content: lead + d.dir + "/shot.png"}))
				feed(m, tea.PasteMsg{Content: lead + d.dir + "/notes.txt"})
				srvFrame(m, 0, "Example Chat", "rooms", "command")
				m.Update(msg)
				return d.dir + "/notes.txt"
			},
			"e": func(t *testing.T, m *Shell, s *outbox, d *disk, set func()) string {
				pasteIn(t, m, lead+d.dir+"/shot.png")
				keys(m, "enter")
				feed(m, outboxOf(client.OutboxEntry{Key: 1, Post: s.posts[0], State: client.Queued}))
				set()
				if err := os.Remove(d.dir + "/shot.png"); err != nil {
					t.Fatal(err)
				}
				msg := attachMsg(t, keys(m, "esc", "e"))
				set() // the cursor goes there while the file is looked at
				m.Update(msg)
				return d.dir + "/shot.png"
			},
		} {
			for _, line := range []string{"/tmp/x.png", `/My\ Files/x.png look`, "/tmp/x.png\nsecond line", "//tmp/x.png", "//hello"} {
				for at := range strings.IndexAny(line+"\n", "\n") + 1 {
					m, s, d := attachShell(t, Options{}, 100, 30)
					p := do(t, m, s, d, func() {
						m.replaceText([]rune(line))
						m.comp.closed = true
						m.setPos(at)
					})
					got := string(m.draft)
					if strings.Count(got, p) != 1 || looksLikePath(line) && !looksLikePath(got) || isCommand(got) && !looksLikePath(got) {
						t.Errorf("%s, lead %q, %q at %d: draft %q, bar %q", how, lead, line, at, got, noteText(m))
						continue
					}
					if want := line + " " + lead + p; at == 1 && strings.HasPrefix(line, "//") && got != want {
						t.Errorf("%s, lead %q, %q at 1: draft %q, want %q", how, lead, line, got, want)
					}
					posts := len(s.posts)
					m.comp.closed = true
					keys(m, "enter")
					if len(s.cmds) != 0 || looksLikePath(line) && (len(s.posts) != posts || string(m.draft) != got) {
						t.Errorf("%s, lead %q, %q at %d: Enter on %q: commands %q, posts %d", how, lead, line, at, got, s.cmdTexts(), len(s.posts))
					}
				}
			}
		}
	}
}

// C34 (B23): however the line got there: left by a paste, recalled, put back by
// `e` on a command's row, chosen in the server's list or typed in full under
// it.
func TestN116_PathIsNotACommandByAnyRoute(t *testing.T) {
	for name, set := range map[string]func(t *testing.T, m *Shell){
		// A second paste attaches now (M4.2b5); one that can't goes in as
		// text.
		"a second paste": func(t *testing.T, m *Shell) {
			m.servers[0].takesFiles = false
			pasteIn(t, m, m.attached[m.cur][0].paste.text)
			m.comp.closed = true
		},
		"recalled": func(_ *testing.T, m *Shell) {
			m.remember("/tmp/a.png")
			keys(m, "ctrl+r", "enter")
		},
		"e": func(_ *testing.T, m *Shell) {
			feed(m, outboxOf(client.OutboxEntry{Key: 1, Method: proto.MethodCommand, State: client.Queued,
				Command: client.Command{RoomID: "general", Text: "/tmp/a.png"}}))
			keys(m, "up", "e")
		},
		"chosen": func(_ *testing.T, m *Shell) {
			m.servers[0].cl.rows, m.servers[0].cl.have = []compRow{{name: "/tmp/run"}}, true
			keys(m, typed("/tm")...)
			keys(m, "enter")
		},
		"under the list": func(_ *testing.T, m *Shell) {
			m.servers[0].cl.rows, m.servers[0].cl.have = []compRow{{name: "/tmp/run"}}, true
			keys(m, typed("/tmp/run")...)
		},
		"Ctrl+J": func(_ *testing.T, m *Shell) { m.replaceText([]rune("/tmp/a.png")); m.comp.closed = true },
	} {
		m, s, d := attachShell(t, Options{}, 100, 30)
		pasteIn(t, m, d.dir+"/shot.png")
		set(t, m)
		line := string(m.draft)
		if strings.Count(line, "/") < 2 || len(s.cmds) != 0 {
			t.Fatalf("%s: draft %q, bar %q", name, line, noteText(m))
		}
		k := "enter"
		if name == "Ctrl+J" {
			k = "ctrl+j"
		}
		keys(m, k)
		if len(s.cmds) != 0 || len(s.posts) != 0 || string(m.draft) != line || attachedName(m) != "shot.png" || !strings.HasPrefix(noteText(m), "that looks like a path") {
			t.Errorf("%s: commands %q, posts %d, draft %q, bar %q", name, s.cmdTexts(), len(s.posts), string(m.draft), noteText(m))
		}
	}
}

// C34 (B23): // before a path sends a message with the file, and a / after the
// first word, or none, an escaped space in it or not, leaves a line the command it was.
func TestAttachSlashLinesStillGo(t *testing.T) {
	m, s, d := attachShell(t, Options{}, 100, 30)
	p := d.dir + "/shot.png"
	pasteIn(t, m, p)
	m.replaceText([]rune(p))
	keys(m, "ctrl+a", "/")
	m.comp.closed = true
	keys(m, "enter")
	if len(s.cmds) != 0 || len(s.posts) != 1 || s.posts[0].Text != p || postFile(s.posts[0]) == nil {
		t.Errorf("//: commands %q, posts %+v", s.cmdTexts(), s.posts)
	}
	for _, line := range []string{"/photo.png", "/deploy a/b", "/deploy /tmp/a.png", "/deploy\n/tmp/a.png", `/deploy a\ b/c`, `/say\ x`, `/say\ x a/b`, "/My Files/a.png", "/deploy\ta/b", "/deploy\u2028a/b"} {
		for _, onLine := range []bool{false, true} {
			m, s, _ := attachShell(t, Options{}, 100, 30)
			if onLine {
				keys(m, "up", "/")
			}
			m.replaceText([]rune(line))
			m.comp.closed = true
			keys(m, "enter")
			if !slices.Equal(s.cmdTexts(), []string{line}) {
				t.Errorf("%q, command line %v: commands %q, bar %q", line, onLine, s.cmdTexts(), noteText(m))
			}
		}
	}
}

// C35 (B20): `e` where nothing can be opened, over a command: without a caption
// it is refused and the message stays; with one the path goes after the
// caption.
func TestAttachEditOverCommand(t *testing.T) {
	for name, set := range map[string]func(m *Shell){
		"takes none": func(m *Shell) { srvFrame(m, 0, "Example Chat", "rooms", "command") },
		"insecure":   func(m *Shell) { m.servers[0].addr = "ws://chat.example/" },
		"no files":   func(m *Shell) { m.opts.Files = nil },
		"room gone": func(m *Shell) {
			m.servers[0].outbox[0].Post.RoomID = "gone"
			m.goTo(m.postRoom(0, "gone"))
		},
	} {
		for _, caption := range []string{"", "cap"} {
			m, s, d := attachUnsent(t, caption, client.Queued)
			set(m)
			feed(m, noticeTick{})
			m.replaceText([]rune("/deploy x"))
			m.comp.closed = true
			keys(m, "esc", "e")
			want, discards := "/deploy x", 0
			if caption != "" {
				want, discards = "cap "+d.dir+"/shot.png\n/deploy x", 1
			}
			if string(m.draft) != want || len(s.discards) != discards || m.attach != nil || len(d.asked) != 1 {
				t.Errorf("%s, %q: draft %q, discards %v, bar %q", name, caption, string(m.draft), s.discards, noteText(m))
			}
			if refused := noteText(m) == "the input has a command: send it or clear it first"; refused != (caption == "") {
				t.Errorf("%s, %q: bar %q", name, caption, noteText(m))
			}
			if caption == "" && len(m.servers[0].outbox) != 1 {
				t.Errorf("%s: the message went", name)
			}
		}
	}
	// Over a message the path goes in, as before.
	m, _, d := attachUnsent(t, "", client.Queued)
	srvFrame(m, 0, "Example Chat", "rooms", "command")
	m.replaceText([]rune("//x"))
	keys(m, "esc", "e")
	if string(m.draft) != "//x "+d.dir+"/shot.png" {
		t.Errorf("//x: draft %q, bar %q", string(m.draft), noteText(m))
	}
}

// B8, B20: the no to the question that `e` opens puts the path apart too.
func TestAttachEditNoPathApart(t *testing.T) {
	m, s, d := attachShell(t, Options{}, 100, 30)
	pasteIn(t, m, d.dir+"/notes.txt")
	answerY(m)
	m.replaceText([]rune("cap"))
	keys(m, "enter")
	if len(s.posts) != 1 || postFile(s.posts[0]) == nil {
		t.Fatalf("posts %+v, bar %q", s.posts, noteText(m))
	}
	feed(m, outboxOf(client.OutboxEntry{Key: 1, Post: s.posts[0], State: client.Queued}))
	keys(m, "up")
	m.Update(attachMsg(t, keys(m, "e")))
	if m.confirm == nil {
		t.Fatalf("no question: bar %q", noteText(m))
	}
	step(m, settleTime)
	keys(m, "n")
	if want := "cap " + d.dir + "/notes.txt"; string(m.draft) != want {
		t.Errorf("draft %q, want %q", string(m.draft), want)
	}
}

// B14, B20: Ctrl+Z while the look that `e` started runs puts the path apart,
// and so it is on both its sides where the cursor went into a text.
func TestAttachEditUndoWhileLooking(t *testing.T) {
	for _, tc := range []struct {
		caption, draft string
		move           []string
		want           string
	}{
		{"cap", "", nil, "cap PATH"},
		{"", "abcd", []string{"ctrl+a", "right", "right"}, "ab PATH cd"},
		{"", "ab cd", []string{"ctrl+a", "right", "right"}, "ab PATH cd"},
	} {
		m, _, d := attachUnsent(t, tc.caption, client.Queued)
		m.replaceText([]rune(tc.draft))
		if tc.draft != "" {
			keys(m, "esc")
		} else {
			keys(m, "up")
		}
		msg := attachMsg(t, keys(m, "e"))
		keys(m, tc.move...)
		if m.attach == nil {
			t.Fatalf("%q: no look: bar %q", tc.caption, noteText(m))
		}
		keys(m, "ctrl+z")
		m.Update(msg)
		if want := strings.ReplaceAll(tc.want, "PATH", d.dir+"/shot.png"); string(m.draft) != want || m.attach != nil {
			t.Errorf("draft %q, want %q", string(m.draft), want)
		}
	}
}

// B10, B12: the pane is settled again in the update in which another account's
// sign-in takes the file's row away, wherever it was scrolled: what it has
// shown, and whether it is at its newest rows, are of the taller pane.
func TestAttachTakenSettles(t *testing.T) {
	for up := 1; up <= 12; up++ {
		m, _, d := attachShell(t, Options{}, 100, 12)
		feed(m, replyView(m, runOf(at(4, 9, 0), 40, "hello")...))
		pasteIn(t, m, d.dir+"/shot.png")
		keys(m, slices.Repeat([]string{"up"}, up)...)
		feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "eve"}}})
		if attachedName(m) != "" {
			t.Fatal("the file stayed")
		}
		shown, bottom, screen := fmt.Sprint(m.pv.seen), m.pv.bottom, plainScreen(m)
		feed(m, noticeTick{})
		if fmt.Sprint(m.pv.seen) != shown || m.pv.bottom != bottom || plainScreen(m) != screen {
			t.Errorf("%d up: settled only at the next update: newest shown %s then %v, at the bottom %v then %v\n%s\nthen\n%s",
				up, shown, m.pv.seen, bottom, m.pv.bottom, screen, plainScreen(m))
		}
	}
}

// B12: files of several rooms that go at once are counted.
func TestAttachTakenCounted(t *testing.T) {
	const words = " taken off: you are signed in as another account now"
	for n, want := range []string{"", "shot.png" + words, "2 files" + words, "3 files" + words} {
		if n == 0 {
			continue
		}
		m, _, d := attachShell(t, Options{}, 100, 30)
		m.attached = map[roomRef][]*attachment{}
		for _, room := range []string{"general", "ops", "x"}[:n] {
			f, err := m.opts.Files.Open(d.dir + "/shot.png")
			if err != nil {
				t.Fatal(err)
			}
			m.attached[roomRef{0, room}] = []*attachment{{file: f, user: m.servers[0].youID}}
		}
		feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "eve"}}})
		for i := range n {
			d.closed(t, i)
		}
		if len(m.attached) != 0 || noteText(m) != want {
			t.Errorf("%d: files %v, bar %q", n, m.attached, noteText(m))
		}
		feed(m, noticeTick{m.notice.at})
		if noteText(m) != "" {
			t.Errorf("%d: said again: %q", n, noteText(m))
		}
	}
}

// N169 (spec 3.5.4): a reply with an attached file whose target was deleted
// meanwhile is sent as is.
func TestN169_AttachedReplyToDeletedStillSends(t *testing.T) {
	m, s, d := attachShell(t, Options{}, 100, 30)
	feed(m, replyView(m, adaRec, bobRec))
	keys(m, "up", "r")
	pasteIn(t, m, d.dir+"/shot.png")
	gone := bobRec
	gone.log, gone.extra = at(4, 14, 41), map[string]any{"deleted": true}
	feed(m, replyView(m, adaRec, gone))
	keys(m, "enter")
	if len(s.posts) != 1 || s.posts[0].ReplyTo != proto.LogID(bobRec.id).String() || postFile(s.posts[0]) == nil {
		t.Errorf("posts %+v, bar %q", s.posts, noteText(m))
	}
}

// N106 (spec 4.8.3): the newest frame's limits are looked at at Enter too, and
// at the y of the join's question.
func TestN106_AttachedLimitsAtEnter(t *testing.T) {
	small := uploadServer(map[string]int64{"*": 1, "image": 1, "image/png": 1})
	const want = "shot.png is too large for the server: at most "
	m, s, d := attachShell(t, Options{}, 100, 30)
	pasteIn(t, m, d.dir+"/shot.png")
	feed(m, small)
	keys(m, "enter")
	if len(s.posts) != 0 || !strings.HasPrefix(noteText(m), want) || attachedName(m) != "shot.png" {
		t.Errorf("Enter: posts %d, bar %q", len(s.posts), noteText(m))
	}
	m, s, _ = readingShell(t, Options{Files: d.files()}, 100, 30)
	feed(m, uploadServer(nil))
	pasteIn(t, m, d.dir+"/shot.png")
	keys(m, "enter")
	feed(m, small)
	answerY(m)
	if len(s.posts) != 0 || !strings.HasPrefix(noteText(m), want) || attachedName(m) != "shot.png" {
		t.Errorf("join: posts %d, bar %q", len(s.posts), noteText(m))
	}
}
