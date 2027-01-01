package ui

// Several files in one message (slice M4.2b5, docs/briefs/M4.2b5.md); C<n>
// and B<n> are the brief's.

import (
	"errors"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/sendfile"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// drive runs do and ends every look it starts, those that waited too.
func drive(t *testing.T, m *Shell, do func() tea.Cmd) {
	t.Helper()
	seq := m.attachSeq
	cmd := do()
	for m.attachSeq != seq {
		seq = m.attachSeq
		_, cmd = m.Update(attachMsg(t, cmd))
	}
}

// pasteAll pastes s and ends the looks it starts.
func pasteAll(t *testing.T, m *Shell, s string) {
	t.Helper()
	drive(t, m, func() tea.Cmd { return feed(m, tea.PasteMsg{Content: s}) })
}

// answer answers the open question with k and ends the looks that follow.
func answerIn(t *testing.T, m *Shell, k string) {
	t.Helper()
	drive(t, m, func() tea.Cmd { step(m, settleTime); return keys(m, k) })
}

// severalShell is attachShell with the named files, a picture where the name
// ends in .png.
func severalShell(t *testing.T, o Options, w, h int, names ...string) (*Shell, *outbox, *disk) {
	t.Helper()
	m, s, d := attachShell(t, o, w, h)
	for _, n := range names {
		c := "note"
		if strings.HasSuffix(n, ".png") {
			c = pngHead
		}
		d.put(t, n, c)
	}
	return m, s, d
}

// paths is the names in d's folder as one paste.
func (d *disk) paths(names ...string) string {
	var out []string
	for _, n := range names {
		out = append(out, escapePath(d.dir+"/"+n))
	}
	return strings.Join(out, " ")
}

// allClosed fails unless every file opened is closed.
func (d *disk) allClosed(t *testing.T) {
	t.Helper()
	d.mu.Lock()
	n := len(d.opened)
	d.mu.Unlock()
	for i := range n {
		d.closed(t, i)
	}
}

func pngs(n int) []string {
	var out []string
	for i := range n {
		out = append(out, "p"+strconv.Itoa(i)+".png")
	}
	return out
}

// C1 (B1): several paths attach in order, at most 11 opens.
func TestSeveralPathForms(t *testing.T) {
	for _, tc := range []struct {
		name, paste, want string
		opens             int
	}{
		{"escaped", `DIR/my\ shot.png DIR/b.png`, "my shot.png b.png", 2},
		{"quoted", `'DIR/q q.png' "DIR/d q.png"`, "q q.png d q.png", 2},
		{"home", "~/h.png DIR/b.png", "h.png b.png", 2},
		{"twice", "DIR/b.png DIR/b.png", "b.png b.png", 2},
		{"plain spaces", "DIR/Screen Shot 1.png", "Screen Shot 1.png", 1},
		{"line is the file", "DIR/q /r/s.png", "s.png", 3},
		{"ten", strings.TrimSpace(strings.Repeat("DIR/b.png ", 10)), strings.TrimSpace(strings.Repeat("b.png ", 10)), 10},
	} {
		m, _, d := severalShell(t, Options{}, 100, 30, "my shot.png", "b.png", "q q.png", "d q.png", "h.png", "Screen Shot 1.png", "q /r/s.png")
		p := strings.ReplaceAll(tc.paste, "DIR", d.dir)
		pasteAll(t, m, p)
		if got := attachedName(m); got != tc.want || len(d.asked) != tc.opens || string(m.draft) != "" {
			t.Errorf("%s: attached %q, asked %d, draft %q, bar %q", tc.name, got, len(d.asked), string(m.draft), noteText(m))
		}
	}
	// Ten not found and the line: 11 opens, and the paste stays text.
	m, _, d := severalShell(t, Options{}, 100, 30)
	p := strings.TrimSpace(strings.Repeat(d.dir+"/no.png ", 10))
	pasteAll(t, m, p)
	if len(d.asked) != 11 || string(m.draft) != p || noteText(m) != "" {
		t.Errorf("asked %d, draft %q, bar %q", len(d.asked), string(m.draft), noteText(m))
	}
	for _, s := range []string{"DIR/shot.png\nDIR/shot.png", "DIR/shot.png\n./shot.png", "DIR/shot.png b.png", "DIR/shot.png hello"} {
		m, _, d := severalShell(t, Options{}, 100, 30)
		s = strings.ReplaceAll(s, "DIR", d.dir)
		pasteAll(t, m, s)
		if attachedName(m) != "" || string(m.draft) != s || len(d.opened) != 0 {
			t.Errorf("%q: attached %q, draft %q", s, attachedName(m), string(m.draft))
		}
	}
}

// C3 (B2): a paste that would pass 10 is text and opens nothing.
func TestSeveralTooMany(t *testing.T) {
	for w, want := range map[int]string{100: attachMany, 40: attachManyShort} {
		for _, how := range []string{"attached", "one paste", "looked at and waiting"} {
			m, _, d := severalShell(t, Options{}, w, 30, pngs(11)...)
			p := d.paths("p10.png")
			asked := 0
			switch how {
			case "attached":
				pasteAll(t, m, d.paths(pngs(10)...))
				asked = 10
			case "one paste":
				p = d.paths(pngs(11)...)
			default:
				feed(m, tea.PasteMsg{Content: d.paths(pngs(6)...)})
				feed(m, tea.PasteMsg{Content: d.paths(pngs(4)...)})
			}
			before := m.attachSeq
			waiting := len(m.queued)
			feed(m, tea.PasteMsg{Content: p})
			if m.attachSeq != before || len(m.queued) != waiting || how != "looked at and waiting" && len(d.asked) != asked ||
				string(m.draft) != p || !strings.Contains(plainScreen(m), want) {
				t.Errorf("%d, %s: draft %.60q, asked %d, bar %q", w, how, string(m.draft), len(d.asked), noteText(m))
			}
		}
	}
}

// C4 (B3): where one file can't be sent none attaches, and the paste is in
// the text once.
func TestSeveralRefused(t *testing.T) {
	for _, tc := range []struct{ name, bad, want string }{
		{"not found", "no.png", "no.png: not found, nothing attached"},
		{"folder", "dir", "dir: not a file, nothing attached"},
		{"limit", "big.png", "big.png is too large for the server: at most 100 B"},
		{"own", "config/c.png", "config"},
	} {
		m, _, d := severalShell(t, Options{}, 100, 30, "a.png", "b.png", "dir/x.png", "config/c.png")
		d.put(t, "big.png", pngHead+strings.Repeat("x", 200))
		feed(m, uploadServer(map[string]int64{"*/*": 100}))
		p := d.paths("a.png", tc.bad, "b.png")
		pasteAll(t, m, p)
		if attachedName(m) != "" || string(m.draft) != p || !strings.Contains(noteText(m), tc.want) {
			t.Errorf("%s: attached %q, draft %q, bar %q", tc.name, attachedName(m), string(m.draft), noteText(m))
		}
		d.allClosed(t)
	}
	m, _, d := severalShell(t, Options{}, 100, 30, "dir/x.png")
	p := d.paths("no.png", "dir")
	pasteAll(t, m, p)
	if string(m.draft) != p || noteText(m) != "" {
		t.Errorf("none: draft %q, bar %q", string(m.draft), noteText(m))
	}
}

// C5 (B4): the words of a look, and one ended after its first file opens no
// second.
func TestSeveralLookWords(t *testing.T) {
	m, _, d := severalShell(t, Options{}, 100, 30, pngs(3)...)
	feed(m, tea.PasteMsg{Content: d.paths(pngs(3)...)})
	if got := noteText(m); got != "looking at 3 files…" {
		t.Errorf("bar %q", got)
	}
	m, _, d, _ = heicShell(t, Options{}, 100, 30)
	d.put(t, "a.png", pngHead)
	feed(m, tea.PasteMsg{Content: d.paths("a.png", "IMG_1.HEIC")})
	if got := noteText(m); got != "converting 2 files…" {
		t.Errorf("bar %q", got)
	}
	m, _, d = severalShell(t, Options{}, 100, 30, pngs(3)...)
	opening, free := make(chan struct{}), make(chan struct{})
	open := m.opts.Files.Open
	first := true
	m.opts.Files.Open = func(p string) (*sendfile.File, error) {
		if first {
			first = false
			close(opening)
			<-free
		}
		return open(p)
	}
	cmd := feed(m, tea.PasteMsg{Content: d.paths(pngs(3)...)})
	go func() {
		<-opening
		keys(m, "backspace")
		close(free)
	}()
	m.Update(attachMsg(t, cmd))
	if len(d.asked) != 1 || attachedName(m) != "" || noteText(m) != "3 files were not attached" {
		t.Errorf("asked %d, bar %q", len(d.asked), noteText(m))
	}
	d.allClosed(t)
}

// C6 (B5): pastes behind a look are opened at their turn, in order.
func TestSeveralWait(t *testing.T) {
	m, _, d := severalShell(t, Options{}, 100, 30, pngs(3)...)
	msg := attachMsg(t, feed(m, tea.PasteMsg{Content: d.paths("p0.png")}))
	feed(m, tea.PasteMsg{Content: d.paths("p1.png")})
	feed(m, tea.PasteMsg{Content: d.paths("p2.png")})
	if len(d.asked) != 1 || len(m.queued) != 2 {
		t.Fatalf("asked %d, waiting %d", len(d.asked), len(m.queued))
	}
	drive(t, m, func() tea.Cmd { _, cmd := m.Update(msg); return cmd })
	if attachedName(m) != "p0.png p1.png p2.png" || len(m.queued) != 0 {
		t.Errorf("attached %q", attachedName(m))
	}
}

// C7 (B6): a path line in the input is ordinary text for attaching.
func TestSeveralOverPathLine(t *testing.T) {
	for _, during := range []bool{true, false} {
		m, _, d := severalShell(t, Options{}, 100, 30, "a.txt", "b.txt")
		msg := attachMsg(t, feed(m, tea.PasteMsg{Content: d.paths("a.txt")}))
		if during {
			feed(m, tea.PasteMsg{Content: d.paths("b.txt")})
		}
		_, cmd := m.Update(msg)
		_ = cmd
		drive(t, m, func() tea.Cmd { step(m, settleTime); return keys(m, "n") })
		if !during {
			pasteAll(t, m, d.paths("b.txt"))
		}
		if m.confirm == nil {
			t.Fatalf("during %v: b not asked, draft %q", during, string(m.draft))
		}
		answerIn(t, m, "n")
		if want := d.paths("a.txt") + " " + d.paths("b.txt"); string(m.draft) != want {
			t.Errorf("during %v: draft %q, want %q", during, string(m.draft), want)
		}
	}
	m, _, d := severalShell(t, Options{}, 100, 30, "a.png")
	m.replaceText([]rune("/tmp/x.png"))
	m.comp.closed = true
	pasteAll(t, m, d.paths("a.png"))
	if attachedName(m) != "a.png" || string(m.draft) != "/tmp/x.png" {
		t.Fatalf("attached %q, draft %q", attachedName(m), string(m.draft))
	}
	keys(m, "ctrl+z")
	if want := "/tmp/x.png " + d.paths("a.png"); string(m.draft) != want || attachedName(m) != "" {
		t.Errorf("Ctrl+Z: draft %q", string(m.draft))
	}
	m, _, d = attachUnsent(t, "", client.Queued)
	m.replaceText([]rune("/tmp/x.png"))
	m.comp.closed = true
	drive(t, m, func() tea.Cmd { return keys(m, "esc", "e") })
	if attachedName(m) != "shot.png" {
		t.Errorf("e: attached %q, bar %q", attachedName(m), noteText(m))
	}
	_ = d
	for _, line := range []string{"/who ", "/upload "} {
		m, _, d := severalShell(t, Options{}, 100, 30, pngs(2)...)
		m.replaceText([]rune(line))
		m.comp.closed = true
		p := d.paths(pngs(2)...)
		pasteAll(t, m, p)
		if attachedName(m) != "" || len(d.asked) != 0 || string(m.draft) != line+p {
			t.Errorf("%q: draft %q", line, string(m.draft))
		}
	}
}

// B6: a paste goes into the text apart where the text of another went in during
// its look, by each way both can, so that the two never run together.
func TestSeveralApartFromAnother(t *testing.T) {
	first := map[string]func(t *testing.T, m *Shell, msg attachLookedMsg){
		"no": func(t *testing.T, m *Shell, msg attachLookedMsg) {
			m.Update(msg)
			answerIn(t, m, "n")
		},
		"refused": func(_ *testing.T, m *Shell, msg attachLookedMsg) {
			feed(m, uploadServer(map[string]int64{"*/*": 2}))
			m.Update(msg)
		},
		"ctrl+z once attached": func(t *testing.T, m *Shell, msg attachLookedMsg) {
			m.Update(msg)
			answerIn(t, m, "y")
			keys(m, "ctrl+z")
		},
	}
	// other puts another paste's text in while the first is looked at, and
	// gives that text.
	other := map[string]func(m *Shell, d *disk) string{
		"ctrl+z while it waits": func(m *Shell, d *disk) string {
			feed(m, tea.PasteMsg{Content: d.paths("b.png")})
			keys(m, "ctrl+z")
			return d.paths("b.png")
		},
		"over 10": func(m *Shell, d *disk) string {
			feed(m, tea.PasteMsg{Content: d.paths(pngs(10)...)})
			return d.paths(pngs(10)...)
		},
		"no files taken": func(m *Shell, d *disk) string {
			srvFrame(m, 0, "Example Chat", "rooms", "command")
			feed(m, tea.PasteMsg{Content: d.paths("b.png")})
			feed(m, uploadServer(nil))
			return d.paths("b.png")
		},
	}
	for how, do := range first {
		for way, put := range other {
			m, _, d := severalShell(t, Options{}, 100, 30, append(pngs(10), "a.txt", "b.png")...)
			keys(m, typed("see ")...)
			msg := attachMsg(t, feed(m, tea.PasteMsg{Content: d.paths("a.txt")}))
			b := put(m, d)
			do(t, m, msg)
			if want := "see " + b + " " + d.paths("a.txt"); string(m.draft) != want || len(m.attached) != 0 {
				t.Errorf("%s, %s: draft %q, want %q, bar %q", way, how, string(m.draft), want, noteText(m))
			}
		}
		// With no other paste: raw, at the cursor, as ever; typing, and other
		// text pasted, is no path beside it.
		for _, more := range []string{"", "x"} {
			m, _, d := severalShell(t, Options{}, 100, 30, "a.txt")
			keys(m, typed("see")...)
			msg := attachMsg(t, feed(m, tea.PasteMsg{Content: d.paths("a.txt")}))
			keys(m, typed(more)...)
			if more != "" {
				feed(m, tea.PasteMsg{Content: more})
			}
			do(t, m, msg)
			if want := "see" + more + more + d.paths("a.txt"); string(m.draft) != want {
				t.Errorf("alone, %s: draft %q, want %q", how, string(m.draft), want)
			}
		}
	}
	// Over 10: each such paste after another, while one is looked at, and with
	// 10 attached. One of 11 files with nothing attached goes in raw.
	for _, attached := range []bool{false, true} {
		m, _, d := severalShell(t, Options{}, 100, 30, pngs(11)...)
		keys(m, typed("see ")...)
		if attached {
			pasteAll(t, m, d.paths(pngs(10)...))
		} else {
			feed(m, tea.PasteMsg{Content: d.paths("p10.png")})
		}
		feed(m, tea.PasteMsg{Content: d.paths(pngs(10)...)})
		feed(m, tea.PasteMsg{Content: d.paths(pngs(10)...)})
		if want := "see " + d.paths(pngs(10)...) + " " + d.paths(pngs(10)...); string(m.draft) != want {
			t.Errorf("over 10, attached %v: draft %q", attached, string(m.draft))
		}
	}
	m, _, d := severalShell(t, Options{}, 100, 30)
	keys(m, typed("see")...)
	feed(m, tea.PasteMsg{Content: d.paths(pngs(11)...)})
	if want := "see" + d.paths(pngs(11)...); string(m.draft) != want {
		t.Errorf("11 alone: draft %q", string(m.draft))
	}
}

// B3: the bar names the file that could not be opened, not a HEIC that was left
// unconverted because of it, which alone would attach as a JPEG.
func TestSeveralRefusedBesideHEIC(t *testing.T) {
	jpegs := uploadServer(map[string]int64{"image/jpeg": 5_000_000, "image/png": 5_000_000})
	const noTool = "heif-convert is not installed"
	for _, tc := range []struct {
		names     []string
		why, want string
	}{
		{[]string{"IMG_1.HEIC"}, "", ""},
		{[]string{"IMG_1.HEIC", "missing.png"}, "", "missing.png: not found, nothing attached"},
		{[]string{"IMG_1.HEIC", "missing.png"}, noTool, "missing.png: not found, nothing attached"},
		// Nothing failed to open: the photos are converted, and a file the
		// server does not take is named, in order.
		{[]string{"IMG_1.HEIC", "a.txt"}, "", "a.txt: the server doesn't take this type of file (text/plain)"},
		{[]string{"IMG_1.HEIC", "a.txt"}, noTool, "can't convert IMG_1.HEIC: " + noTool + "; the server doesn't take it as it is"},
		// Before the one not found, a file over the limits is still the first.
		{[]string{"a.txt", "IMG_1.HEIC", "missing.png"}, "", "a.txt: the server doesn't take this type of file (text/plain)"},
	} {
		m, _, d, c := heicShell(t, Options{}, 100, 30)
		c.why = tc.why
		d.put(t, "a.txt", "x")
		feed(m, jpegs)
		pasteAll(t, m, d.paths(tc.names...))
		attached, draft := "", d.paths(tc.names...)
		if tc.want == "" {
			attached, draft = "IMG_1.jpg", ""
		}
		if noteText(m) != tc.want || attachedName(m) != attached || string(m.draft) != draft {
			t.Errorf("%v, %q: bar %q, want %q, attached %q", tc.names, tc.why, noteText(m), tc.want, attachedName(m))
		}
	}
	// With no conversion the photo itself is what the server does not take.
	m, _, d, _ := heicShell(t, Options{}, 100, 30)
	m.opts.Files.Convert = nil
	feed(m, jpegs)
	pasteAll(t, m, d.paths("IMG_1.HEIC", "missing.png"))
	if got := noteText(m); !strings.HasPrefix(got, "IMG_1.HEIC: the server doesn't take") {
		t.Errorf("no conversion: bar %q", got)
	}
}

// B7: attached files that go in one update with a paste looked at, and with one
// that waits, are said together, all counted, with the reason of the attached
// ones' words: another user's, and a room that has files already.
func TestSeveralGoTogether(t *testing.T) {
	const eve = " files taken off: you are signed in as another account now"
	for _, tc := range []struct {
		attached, pastes int
		user, room       string
	}{
		{0, 1, "p2.png was not attached", ""},
		{0, 2, "3 files were not attached", ""},
		{1, 0, "p0.png taken off: you are signed in as another account now", "p0.png was not attached"},
		{2, 0, "2" + eve, "2 files were not attached"},
		{1, 1, "2" + eve, "2 files were not attached"},
		{2, 1, "3" + eve, "3 files were not attached"},
		{2, 2, "5" + eve, "5 files were not attached"},
	} {
		for how, want := range map[string]string{"user": tc.user, "room": tc.room} {
			if want == "" {
				continue
			}
			m, _, d := severalShell(t, Options{}, 100, 30, pngs(6)...)
			if tc.attached > 0 {
				pasteAll(t, m, d.paths(pngs(tc.attached)...))
			}
			var msg attachLookedMsg
			if tc.pastes > 0 {
				msg = attachMsg(t, feed(m, tea.PasteMsg{Content: d.paths("p2.png")}))
			}
			if tc.pastes > 1 {
				feed(m, tea.PasteMsg{Content: d.paths("p3.png", "p4.png")})
			}
			to := m.cur
			if how == "user" {
				feed(m, signedInAs("eve"))
			} else {
				// The files were typed where there was no room.
				none := roomRef{0, ""}
				f, err := m.opts.Files.Open(d.dir + "/p5.png")
				if err != nil {
					t.Fatal(err)
				}
				m.attached = map[roomRef][]*attachment{none: m.attached[to], to: {{file: f, user: m.servers[0].youID}}}
				for _, l := range m.looks() {
					l.ref, l.had = none, false
				}
				m.draftAt = none
				feed(m, noticeTick{})
			}
			if tc.pastes > 0 {
				m.Update(msg)
			}
			if noteText(m) != want || m.attach != nil || len(m.queued) != 0 || (attachedName(m) == "p5.png") != (how == "room") {
				t.Errorf("%s, %d attached, %d pastes: bar %q, want %q, attached %q", how, tc.attached, tc.pastes, noteText(m), want, attachedName(m))
			}
			if how == "user" {
				d.allClosed(t)
			}
		}
	}
}

// C8 (B7): leaving the room and another user end the look and those waiting.
func TestSeveralEnds(t *testing.T) {
	for name, do := range map[string]func(m *Shell){
		"left": func(m *Shell) { m.goTo(roomRef{0, "ops"}); feed(m, noticeTick{}) },
		"user": func(m *Shell) { feed(m, signedInAs("eve")) },
	} {
		m, _, d := severalShell(t, Options{}, 100, 30, pngs(3)...)
		msg := attachMsg(t, feed(m, tea.PasteMsg{Content: d.paths("p0.png", "p1.png")}))
		feed(m, tea.PasteMsg{Content: d.paths("p2.png")})
		do(m)
		if m.attach != nil || len(m.queued) != 0 || noteText(m) != "3 files were not attached" {
			t.Errorf("%s: bar %q", name, noteText(m))
		}
		m.Update(msg)
		d.allClosed(t)
	}
}

// C9 (B8): one question for the files that are no pictures.
func TestSeveralQuestion(t *testing.T) {
	for _, k := range []string{"y", "n"} {
		m, _, d := severalShell(t, Options{}, 100, 30, "a.png", "report.pdf", "notes.txt")
		p := d.paths("a.png", "report.pdf", "notes.txt")
		pasteAll(t, m, p)
		if got := askedText(m); got != "attach report.pdf, notes.txt (8 B)? y/N" {
			t.Fatalf("asked %q", got)
		}
		answerIn(t, m, k)
		if k == "y" && (attachedName(m) != "a.png report.pdf notes.txt" || string(m.draft) != "") ||
			k == "n" && (attachedName(m) != "" || string(m.draft) != p) {
			t.Errorf("%s: attached %q, draft %q", k, attachedName(m), string(m.draft))
		}
	}
	m, _, d := severalShell(t, Options{}, 100, 30, "a.txt")
	if err := os.Symlink(d.dir+"/a.txt", d.dir+"/l.png"); err != nil {
		t.Fatal(err)
	}
	pasteAll(t, m, d.paths("l.png", "a.txt"))
	if want := "l.png (→ " + d.dir + "/a.txt), a.txt"; !strings.Contains(askedText(m), want) {
		t.Errorf("asked %q", askedText(m))
	}
	if got := m.confirm.short; !strings.Contains(got, "→ a.txt, a.txt") {
		t.Errorf("short %q", got)
	}
	var names []string
	for i := range 10 {
		names = append(names, "notes-"+strconv.Itoa(i)+".txt")
	}
	m, _, d = severalShell(t, Options{}, 100, 30, names...)
	pasteAll(t, m, d.paths(names...))
	for w := 30; w <= 200; w++ {
		cells := w - 1
		got := m.confirm.short
		if sanitize.StringWidth(got) > cells {
			got = m.confirm.narrow(cells)
		}
		if sanitize.StringWidth(got) > cells || !strings.HasSuffix(got, "(40 B)? y/N") {
			t.Fatalf("%d: %q", w, got)
		}
		shown := 0
		for _, n := range names {
			if strings.Contains(got, n) {
				shown++
			}
		}
		// Under 34 cells `and 9 more` leaves the name under 4 cells, and
		// the count is `+9`.
		more := " and " + strconv.Itoa(10-shown) + " more"
		if cells < 34 {
			more = " +9"
		}
		if shown < 10 && shown > 0 && !strings.Contains(got, more) {
			t.Fatalf("%d: count in %q", w, got)
		}
		if shown == 0 && !strings.Contains(got, "no") {
			t.Fatalf("%d: no name in %q", w, got)
		}
	}
}

// C10 (B9): the photos that can't be converted have one question, after the
// other.
func TestSeveralPhotos(t *testing.T) {
	for _, answers := range [][]string{{"y", "y"}, {"y", "n"}, {"n"}} {
		m, _, d, c := heicShell(t, Options{}, 100, 30)
		c.why = "heif-convert is not installed"
		d.put(t, "IMG_2.HEIC", heicBytes)
		d.put(t, "a.txt", "x")
		p := d.paths("IMG_1.HEIC", "a.txt", "IMG_2.HEIC")
		pasteAll(t, m, p)
		for i, k := range answers {
			if i == 1 && askedText(m) != "can't convert IMG_1.HEIC, IMG_2.HEIC: heif-convert is not installed; attach them as they are? y/N" {
				t.Fatalf("%v: asked %q", answers, askedText(m))
			}
			if i == 0 {
				if !strings.HasPrefix(askedText(m), "attach a.txt (") {
					t.Fatalf("asked %q", askedText(m))
				}
			}
			answerIn(t, m, k)
		}
		all := answers[len(answers)-1] == "y"
		if all != (attachedName(m) == "IMG_1.HEIC a.txt IMG_2.HEIC") || all != (string(m.draft) == "") || !all && string(m.draft) != p {
			t.Errorf("%v: attached %q, draft %q", answers, attachedName(m), string(m.draft))
		}
	}
	m, _, d, c := heicShell(t, Options{}, 100, 30)
	c.why = "heif-convert is not installed"
	d.put(t, "IMG_2.HEIC", heicBytes)
	pasteAll(t, m, d.paths("IMG_1.HEIC", "IMG_2.HEIC"))
	for w := 30; w <= 200; w++ {
		got := m.confirm.short
		if sanitize.StringWidth(got) > w-1 {
			got = m.confirm.narrow(w - 1)
		}
		if sanitize.StringWidth(got) > w-1 || !strings.Contains(got, "as they are") || !strings.HasSuffix(got, "y/N") {
			t.Fatalf("%d: %q", w, got)
		}
	}
}

// C11 (B11): the last three files, the line and one hint.
func TestSeveralRowsGolden(t *testing.T) {
	for _, n := range []int{2, 3, 4, 10} {
		for _, w := range []int{100, 40} {
			for _, ascii := range []bool{false, true} {
				name := strconv.Itoa(n) + "files_" + strconv.Itoa(w)
				if ascii {
					name += "_ascii"
				}
				t.Run(name, func(t *testing.T) {
					m, _, d := severalShell(t, Options{ASCII: ascii}, w, 30, pngs(n)...)
					pasteAll(t, m, d.paths(pngs(n)...))
					var rows []string
					for _, l := range m.attachRows(w) {
						rows = append(rows, strings.TrimRight(ansi.Strip(l.styled(true, false)), " "))
					}
					golden.RequireEqual(t, []byte(strings.Join(rows, "\n")+"\n"))
				})
			}
		}
	}
}

// C12 (B11, B12): at every height the rows add up, the pane keeps a row and
// each file has a row or is counted.
func TestSeveralRowHeights(t *testing.T) {
	for _, reply := range []bool{false, true} {
		for n := 1; n <= 10; n++ {
			for _, w := range []int{100, 40, 30} {
				m, _, d := severalShell(t, Options{}, w, 30, pngs(n)...)
				pasteAll(t, m, d.paths(pngs(n)...))
				if reply {
					m.reply = &replyDraft{id: proto.LogID(at(4, 14, 21))}
				}
				for h := 4; h <= 40; h++ {
					feed(m, tea.WindowSizeMsg{Width: w, Height: h})
					checkGrid(t, m, w, h)
					rows := m.attachRows(w)
					name := "n " + strconv.Itoa(n) + ", " + strconv.Itoa(w) + "x" + strconv.Itoa(h) + ", reply " + strconv.FormatBool(reply)
					if _, ph := m.paneSize(); ph < 1 || len(rows) != m.attachHeight() || len(rows) > 4 {
						t.Fatalf("%s: pane %d, rows %d", name, ph, len(rows))
					}
					shown, hidden := 0, 0
					for _, l := range rows {
						s := ansi.Strip(l.styled(true, false))
						switch {
						case strings.Contains(s, " more file"):
							f := strings.Fields(s)
							hidden, _ = strconv.Atoi(f[1])
						case strings.Contains(s, " and "):
							f := strings.Fields(s[strings.Index(s, " and "):])
							hidden, _ = strconv.Atoi(f[1])
							shown++
						default:
							shown++
						}
					}
					if shown+hidden != n {
						t.Fatalf("%s: %d shown, %d counted", name, shown, hidden)
					}
					limit := 1
					switch {
					case h >= 16:
						limit = 4
					case h >= 12:
						limit = 3
					case h >= 8:
						limit = 2
					}
					if len(rows) > limit {
						t.Fatalf("%s: %d rows", name, len(rows))
					}
				}
			}
		}
	}
}

// C13: the cursor, and a tap on a file's row, with four rows.
func TestSeveralRowsPlace(t *testing.T) {
	m, _, d := severalShell(t, Options{}, 100, 30, pngs(5)...)
	pasteAll(t, m, d.paths(pngs(5)...))
	keys(m, "h", "i")
	v := m.View()
	rows := strings.Split(ansi.Strip(v.Content), "\n")
	if v.Cursor == nil || !strings.Contains(rows[v.Cursor.Y], "hi") {
		t.Fatalf("cursor %v", v.Cursor)
	}
	for y, r := range rows {
		if strings.Contains(r, "p4.png (") || strings.Contains(r, "more files") {
			if got := m.tapTarget(5, y); got != (tapTarget{}) {
				t.Errorf("row %d: %+v", y, got)
			}
		}
		if strings.Contains(r, "› hi") {
			if got := m.tapTarget(5, y); got.region != "input" {
				t.Errorf("input: %+v", got)
			}
		}
	}
	keys(m, " ", ":", "s", "m", "i", "tab")
	if !m.compShown() || m.compRule() >= len(rows)-6 {
		t.Errorf("list %v, rule %d", m.compShown(), m.compRule())
	}
	checkGrid(t, m, 100, 30)
}

// C14 (B13): Backspace takes the last file, one a press.
func TestSeveralBackspace(t *testing.T) {
	m, _, d := severalShell(t, Options{}, 100, 30, pngs(3)...)
	pasteAll(t, m, d.paths(pngs(3)...))
	keys(m, "backspace")
	if attachedName(m) != "p0.png p1.png" || noteText(m) != "p2.png taken off" {
		t.Fatalf("attached %q, bar %q", attachedName(m), noteText(m))
	}
	step(m, 100*time.Millisecond)
	keys(m, "backspace") // held
	if attachedName(m) != "p0.png p1.png" {
		t.Errorf("held: %q", attachedName(m))
	}
	for range 2 {
		step(m, 400*time.Millisecond)
		keys(m, "backspace")
	}
	if attachedName(m) != "" {
		t.Errorf("tapped: %q", attachedName(m))
	}
	m, _, d = severalShell(t, Options{}, 100, 30, pngs(3)...)
	msg := attachMsg(t, feed(m, tea.PasteMsg{Content: d.paths("p0.png")}))
	feed(m, tea.PasteMsg{Content: d.paths("p1.png", "p2.png")})
	keys(m, "backspace")
	if len(m.queued) != 0 || m.attach == nil || noteText(m) != "2 files were not attached" {
		t.Errorf("waiting: bar %q", noteText(m))
	}
	m.Update(msg)
	if attachedName(m) != "p0.png" {
		t.Errorf("attached %q", attachedName(m))
	}
}

// C15 (B14): Ctrl+Z takes the last paste's files; none after a Backspace.
func TestSeveralUndo(t *testing.T) {
	m, _, d := severalShell(t, Options{}, 100, 30, pngs(4)...)
	pasteAll(t, m, d.paths("p0.png"))
	pasteAll(t, m, d.paths("p1.png", "p2.png"))
	keys(m, "ctrl+z")
	if attachedName(m) != "p0.png" || string(m.draft) != d.paths("p1.png", "p2.png") {
		t.Errorf("attached %q, draft %q", attachedName(m), string(m.draft))
	}
	m, _, d = severalShell(t, Options{}, 100, 30, pngs(3)...)
	pasteAll(t, m, d.paths(pngs(3)...))
	keys(m, "backspace", "ctrl+z")
	if attachedName(m) != "p0.png p1.png" || string(m.draft) != "" {
		t.Errorf("after Backspace: %q, draft %q", attachedName(m), string(m.draft))
	}
	// Orders: A, B, Ctrl+Z twice.
	m, _, d = severalShell(t, Options{}, 100, 30, pngs(3)...)
	msg := attachMsg(t, feed(m, tea.PasteMsg{Content: d.paths("p0.png")}))
	feed(m, tea.PasteMsg{Content: d.paths("p1.png")})
	keys(m, "ctrl+z")
	if len(m.queued) != 0 || string(m.draft) != d.paths("p1.png") {
		t.Errorf("newest: draft %q", string(m.draft))
	}
	keys(m, "ctrl+z")
	if string(m.draft) != "" || m.attach == nil {
		t.Errorf("plain: draft %q", string(m.draft))
	}
	m.Update(msg)
	if attachedName(m) != "p0.png" {
		t.Errorf("attached %q", attachedName(m))
	}
	// A, B, A's paths go into the text: a plain undo while B is looked at.
	m, _, d = severalShell(t, Options{}, 100, 30, "a.txt", "p1.png")
	msg = attachMsg(t, feed(m, tea.PasteMsg{Content: d.paths("a.txt")}))
	feed(m, tea.PasteMsg{Content: d.paths("p1.png")})
	m.Update(msg)
	step(m, settleTime)
	_, cmd := m.Update(key("n"))
	later := attachMsg(t, cmd)
	keys(m, "ctrl+z")
	if string(m.draft) != "" || m.attach == nil {
		t.Errorf("plain undo: draft %q", string(m.draft))
	}
	m.Update(later)
	keys(m, "ctrl+z")
	if string(m.draft) != d.paths("p1.png") || attachedName(m) != "" {
		t.Errorf("then B: draft %q, attached %q", string(m.draft), attachedName(m))
	}
}

// C16 (B15): Enter posts one message with the files in order; it asks where a
// file has no row.
func TestSeveralSends(t *testing.T) {
	m, s, d := severalShell(t, Options{}, 100, 30, pngs(3)...)
	target := proto.LogID(at(4, 14, 21))
	m.reply = &replyDraft{id: target}
	pasteAll(t, m, d.paths(pngs(3)...))
	m.replaceText([]rune("hi @ada"))
	m.comp.closed = true
	keys(m, "enter")
	if len(s.posts) != 1 || s.posts[0].Text != "hi @ada" || m.confirm != nil || len(m.attached) != 0 {
		t.Fatalf("posts %+v, bar %q", s.posts, noteText(m))
	}
	if p := s.posts[0]; !slices.Equal(p.Mentions, []string{"ada"}) || p.ReplyTo != target.String() || m.reply != nil {
		t.Errorf("mentions %v, reply to %q", p.Mentions, p.ReplyTo)
	}
	var names []string
	for _, f := range s.posts[0].Files {
		names = append(names, f.Name)
	}
	if !slices.Equal(names, pngs(3)) {
		t.Errorf("files %q", names)
	}
	for _, tc := range []struct{ n, h int }{{4, 30}, {2, 10}} {
		m, s, d := severalShell(t, Options{}, 100, 30, pngs(tc.n)...)
		pasteAll(t, m, d.paths(pngs(tc.n)...))
		if tc.h == 10 {
			feed(m, tea.WindowSizeMsg{Width: 100, Height: 7})
		}
		keys(m, "enter")
		if !strings.HasPrefix(askedText(m), "send "+strconv.Itoa(tc.n)+" files (") || !strings.HasSuffix(askedText(m), " to #general? y/N") || len(s.posts) != 0 {
			t.Fatalf("%v: asked %q", tc, askedText(m))
		}
		answerIn(t, m, "n")
		if noteText(m) != nothingSent || len(m.attached[m.cur]) != tc.n || len(s.posts) != 0 {
			t.Errorf("%v no: bar %q", tc, noteText(m))
		}
		keys(m, "enter")
		answerIn(t, m, "y")
		if len(s.posts) != 1 || len(s.posts[0].Files) != tc.n {
			t.Errorf("%v yes: posts %d, bar %q", tc, len(s.posts), noteText(m))
		}
	}
}

// C17 (B15, B16): the join question is the only one, and its y looks again.
func TestSeveralJoin(t *testing.T) {
	for _, how := range []string{"ok", "user", "room", "changed"} {
		for _, w := range []int{100, 40} {
			d := newDisk(t)
			d.put(t, "a.png", pngHead)
			d.put(t, "b.png", pngHead)
			m, s, _ := readingShell(t, Options{Files: d.files()}, w, 30)
			feed(m, uploadServer(nil))
			pasteAll(t, m, d.paths("a.png", "b.png"))
			keys(m, "enter")
			if !strings.HasPrefix(askedText(m), "join ") || !strings.Contains(askedText(m), "send 2 files (16 B)? y/N") {
				t.Fatalf("asked %q", askedText(m))
			}
			if !strings.Contains(plainScreen(m), "2 files (16 B)? y/N") {
				t.Errorf("%d: screen\n%s", w, plainScreen(m))
			}
			switch how {
			case "user":
				feed(m, signedInAs("eve"))
			case "room":
				m.goTo(roomRef{0, "ops"})
				feed(m, noticeTick{})
			case "changed":
				d.put(t, "b.png", pngHead+"longer")
			}
			if m.confirm == nil {
				continue
			}
			answerIn(t, m, "y")
			if (len(s.posts) == 1) != (how == "ok") || how == "ok" && !s.posts[0].Join {
				t.Errorf("%s, %d: posts %d, bar %q", how, w, len(s.posts), noteText(m))
			}
		}
	}
}

// C17 (B15): a join on its way that fails with the plain question open: the y
// asks the join's question, and nothing joins without a y to that one. One
// file has no such question: where a join is on its way it goes at once, and
// where none is, its question is the join's.
func TestSeveralJoinFailsWhileAsked(t *testing.T) {
	open := func(names ...string) (*Shell, *outbox) {
		d := newDisk(t)
		for _, n := range names {
			d.put(t, n, pngHead)
		}
		m, s, _ := readingShell(t, Options{Files: d.files()}, 100, 30)
		feed(m, uploadServer(nil))
		pasteAll(t, m, d.paths(names...))
		feed(m, outboxOf(pendingJoin(client.Queued)))
		keys(m, "enter")
		return m, s
	}
	const plain, join = "send 4 files (32 B) to #Lab? y/N", "join #Lab and send 4 files (32 B)? y/N"
	for _, second := range []string{"y", "n"} {
		m, s := open(pngs(4)...)
		if askedText(m) != plain {
			t.Fatalf("asked %q", askedText(m))
		}
		feed(m, outboxOf(denied(pendingJoin(client.Queued))))
		answerY(m)
		if askedText(m) != join || len(s.posts) != 0 || len(m.attached[m.cur]) != 4 {
			t.Fatalf("at y: asked %q, posts %d, bar %q", askedText(m), len(s.posts), noteText(m))
		}
		step(m, settleTime)
		keys(m, second)
		if (len(s.posts) == 1) != (second == "y") || len(s.posts) == 1 && !s.posts[0].Join {
			t.Errorf("%s: posts %+v, bar %q", second, s.posts, noteText(m))
		}
	}
	// The join still on its way, and the room joined meanwhile: no second
	// question.
	for name, ev := range map[string]tea.Msg{"on its way": outboxOf(pendingJoin(client.Queued)), "joined": roomsPut(0, labRoom)} {
		m, s := open(pngs(4)...)
		feed(m, ev)
		answerY(m)
		if len(s.posts) != 1 || m.confirm != nil || s.posts[0].Join != (name == "on its way") {
			t.Errorf("%s: posts %+v, asked %q, bar %q", name, s.posts, askedText(m), noteText(m))
		}
	}
	m, s := open("a.png")
	if len(s.posts) != 1 || m.confirm != nil {
		t.Errorf("one, a join on its way: posts %+v, asked %q", s.posts, askedText(m))
	}
}

// C18 (B16): the first file over the limits or changed is named; ten blocked
// Stats hold the loop for one wait.
func TestSeveralStops(t *testing.T) {
	m, s, d := severalShell(t, Options{}, 100, 30, "a.png", "b.png", "c.png")
	pasteAll(t, m, d.paths("a.png", "b.png", "c.png"))
	d.put(t, "b.png", pngHead+"longer")
	keys(m, "enter")
	if noteText(m) != "b.png changed since it was attached: nothing sent" || len(s.posts) != 0 || len(m.attached[m.cur]) != 3 {
		t.Errorf("bar %q", noteText(m))
	}
	feed(m, uploadServer(map[string]int64{"*/*": 4}))
	keys(m, "enter")
	if !strings.HasPrefix(noteText(m), "a.png is too large") {
		t.Errorf("bar %q", noteText(m))
	}
	m, s, d = severalShell(t, Options{}, 100, 30, pngs(10)...)
	pasteAll(t, m, d.paths(pngs(10)...))
	block := make(chan struct{})
	defer close(block)
	var asked atomic.Int32
	m.statFile = func(f *os.File) (os.FileInfo, error) {
		asked.Add(1)
		<-block
		return nil, errors.New("late")
	}
	// One wait for all: a second one would hold the loop for 2*statWait at the
	// least in every try, while a slow machine only makes some tries longer.
	held, tries := time.Hour, 0
	for ; held >= 2*statWait && tries < 15; tries++ {
		if m.confirm != nil {
			step(m, settleTime)
			keys(m, "n")
		}
		start := time.Now()
		keys(m, "enter")
		held = min(held, time.Since(start))
	}
	if held >= 2*statWait {
		t.Errorf("held %v at the least, for a wait of %v", held, statWait)
	}
	// All are asked though none has answered: side by side.
	want := int32(10 * tries)
	for end := time.Now().Add(5 * time.Second); asked.Load() < want && time.Now().Before(end); {
		time.Sleep(time.Millisecond)
	}
	if asked.Load() != want {
		t.Errorf("asked %d in %d tries", asked.Load(), tries)
	}
	if m.confirm == nil || len(s.posts) != 0 {
		t.Errorf("bar %q", noteText(m))
	}
}

// C19 (B16): after a message whose files failed, attaching them again says
// nothing of it.
func TestSeveralAttachAgainAfterFailure(t *testing.T) {
	m, _, d := severalShell(t, Options{}, 100, 30, pngs(2)...)
	pasteAll(t, m, d.paths(pngs(2)...))
	keys(m, "enter")
	for i := range 2 {
		feed(m, uploadEnds(nil, client.UploadEnd{Upload: client.Upload{Key: 1, Place: i, Name: "p.png", RoomID: "general"}, Err: errors.New("413")}))
	}
	m.notice = nil
	pasteAll(t, m, d.paths(pngs(2)...))
	if noteText(m) != "" || m.confirm != nil || attachedName(m) != "p0.png p1.png" {
		t.Errorf("bar %q, attached %q", noteText(m), attachedName(m))
	}
}

// severalUnsent is a queued message of the files, made by a paste.
func severalUnsent(t *testing.T, caption string, names ...string) (*Shell, *outbox, *disk) {
	t.Helper()
	m, s, d := severalShell(t, Options{}, 100, 30, names...)
	pasteAll(t, m, d.paths(names...))
	if m.confirm != nil {
		answerIn(t, m, "y")
	}
	m.replaceText([]rune(caption))
	keys(m, "enter")
	if m.confirm != nil {
		answerIn(t, m, "y")
	}
	feed(m, outboxOf(client.OutboxEntry{Key: 1, Post: s.posts[0], State: client.Queued}))
	keys(m, "esc")
	return m, s, d
}

func editIt(t *testing.T, m *Shell) {
	t.Helper()
	drive(t, m, func() tea.Cmd { return keys(m, "e") })
}

// C20 (B17): `e` brings all back; the path of a missing or refused one goes
// after the caption.
func TestSeveralEdit(t *testing.T) {
	all := []string{"a.png", "b.png", "c.png"}
	m, _, d := severalUnsent(t, "cap", all...)
	editIt(t, m)
	if attachedName(m) != "a.png b.png c.png" || string(m.draft) != "cap" || len(d.asked) != 6 {
		t.Fatalf("attached %q, draft %q, bar %q", attachedName(m), string(m.draft), noteText(m))
	}
	for _, how := range []string{"missing", "limit"} {
		m, _, d = severalUnsent(t, "cap", all...)
		want := "b.png: not found, its path is in the text"
		if how == "missing" {
			if err := os.Remove(d.dir + "/b.png"); err != nil {
				t.Fatal(err)
			}
		} else {
			d.put(t, "b.png", pngHead+strings.Repeat("x", 200))
			feed(m, uploadServer(map[string]int64{"*/*": 100}))
			want = "b.png: too large for the server: at most 100 B, its path is in the text"
		}
		editIt(t, m)
		if attachedName(m) != "a.png c.png" || string(m.draft) != "cap "+d.paths("b.png") || noteText(m) != want {
			t.Errorf("%s: attached %q, draft %q, bar %q", how, attachedName(m), string(m.draft), noteText(m))
		}
	}
	m, _, d = severalUnsent(t, "", all...)
	for _, n := range all {
		if err := os.Remove(d.dir + "/" + n); err != nil {
			t.Fatal(err)
		}
	}
	editIt(t, m)
	if want := "a.png and 2 more: not found, its path is in the text"; noteText(m) != want || string(m.draft) != d.paths(all...) {
		t.Errorf("all gone: bar %q, draft %q", noteText(m), string(m.draft))
	}
}

// C21 (B18): the questions of `e`: a no puts only the named files' paths in
// the text.
func TestSeveralEditNo(t *testing.T) {
	m, _, d := severalUnsent(t, "cap", "a.png", "b.txt", "c.txt")
	editIt(t, m)
	answerIn(t, m, "n")
	if attachedName(m) != "a.png" || string(m.draft) != "cap "+d.paths("b.txt", "c.txt") {
		t.Errorf("attached %q, draft %q, bar %q", attachedName(m), string(m.draft), noteText(m))
	}
	// And Ctrl+Z after takes the attached ones off.
	keys(m, "ctrl+z")
	if attachedName(m) != "" || !strings.Contains(string(m.draft), d.paths("a.png")) {
		t.Errorf("Ctrl+Z: draft %q", string(m.draft))
	}
}

// C22 (B17, B18, B19): refused beside a file; where nothing can be opened
// every path is in the text; Ctrl+Z after.
func TestSeveralEditRefused(t *testing.T) {
	all := []string{"a.png", "b.png"}
	m, s, d := severalUnsent(t, "cap", all...)
	keys(m, "esc")
	pasteAll(t, m, d.paths("a.png"))
	keys(m, "esc", "e")
	if noteText(m) != attachHasFile || len(s.discards) != 0 {
		t.Errorf("beside a file: %q", noteText(m))
	}
	m, _, d = severalUnsent(t, "cap", all...)
	srvFrame(m, 0, "Example Chat", "rooms", "command")
	editIt(t, m)
	if string(m.draft) != "cap "+d.paths(all...) || !strings.Contains(noteText(m), "doesn't take files") {
		t.Errorf("takes none: draft %q, bar %q", string(m.draft), noteText(m))
	}
	m, _, d = severalUnsent(t, "cap", all...)
	if err := os.Remove(d.dir + "/b.png"); err != nil {
		t.Fatal(err)
	}
	editIt(t, m)
	keys(m, "ctrl+z")
	if want := "cap " + d.paths("b.png") + " " + d.paths("a.png"); string(m.draft) != want || attachedName(m) != "" {
		t.Errorf("Ctrl+Z: draft %q, want %q", string(m.draft), want)
	}
	m, s, _ = severalUnsent(t, "cap", all...)
	m.replaceText([]rune(strings.Repeat("x", maxDraft-20)))
	keys(m, "e")
	if !strings.Contains(noteText(m), "no room in the input") || len(s.discards) != 0 {
		t.Errorf("no room: %q", noteText(m))
	}
}

// C23: each red row's line is its own file's.
func TestSeveralTryAgainLines(t *testing.T) {
	m, _, d := severalShell(t, Options{}, 100, 30, "a b.png", "c.png")
	pasteAll(t, m, d.paths("a b.png", "c.png"))
	keys(m, "enter")
	for i, n := range []string{"a b.png", "c.png"} {
		feed(m, uploadEnds(nil, client.UploadEnd{Upload: client.Upload{Key: 1, Place: i, Name: n, RoomID: "general"}, Err: errors.New("boom")}))
		if got, want := m.failed[i].line, "/upload "+d.paths(n); got != want {
			t.Errorf("%d: line %q, want %q", i, got, want)
		}
	}
}

// C24: a refusal's words stand as the next look starts, and a server that
// takes no files any more opens none; the sign-in and room cells of the
// attached files.
func TestSeveralNextTurn(t *testing.T) {
	m, _, d := severalShell(t, Options{}, 100, 30, "a.png")
	msg := attachMsg(t, feed(m, tea.PasteMsg{Content: d.paths("no.png", "a.png")}))
	feed(m, tea.PasteMsg{Content: d.paths("a.png")})
	_, cmd := m.Update(msg)
	if got := noteText(m); got != "no.png: not found, nothing attached" {
		t.Errorf("bar %q", got)
	}
	m.Update(attachMsg(t, cmd))
	if attachedName(m) != "a.png" || string(m.draft) != d.paths("no.png", "a.png") {
		t.Errorf("attached %q, draft %q", attachedName(m), string(m.draft))
	}
	m, _, d = severalShell(t, Options{}, 100, 30, "a.png", "b.png")
	msg = attachMsg(t, feed(m, tea.PasteMsg{Content: d.paths("a.png")}))
	feed(m, tea.PasteMsg{Content: d.paths("b.png")})
	srvFrame(m, 0, "Example Chat", "rooms", "command")
	m.Update(msg)
	if len(d.asked) != 1 || string(m.draft) != d.paths("b.png") || noteText(m) != attachNoTake {
		t.Errorf("no files: asked %d, draft %q, bar %q", len(d.asked), string(m.draft), noteText(m))
	}
	for _, how := range []string{"user", "away and back"} {
		m, s, d := severalShell(t, Options{}, 100, 30, pngs(4)...)
		pasteAll(t, m, d.paths(pngs(4)...))
		keys(m, "enter")
		if m.confirm == nil {
			t.Fatal("no question")
		}
		if how == "user" {
			feed(m, signedInAs("eve"))
			answerIn(t, m, "y")
			if len(s.posts) != 0 || noteText(m) != "nothing sent: you are signed in as another account now" || len(m.attached) != 0 {
				t.Errorf("user: bar %q", noteText(m))
			}
			continue
		}
		answerIn(t, m, "backspace")
		m.goTo(roomRef{0, "ops"})
		feed(m, noticeTick{})
		m.goTo(roomRef{0, "general"})
		feed(m, noticeTick{})
		if len(m.attached[m.cur]) != 4 {
			t.Errorf("stays: %d", len(m.attached[m.cur]))
		}
		keys(m, "ctrl+z")
		if len(m.attached[m.cur]) != 4 {
			t.Errorf("Ctrl+Z after a visit: %d", len(m.attached[m.cur]))
		}
	}
	// The other cells of a look: Enter and a title.
	m, s, d := severalShell(t, Options{}, 100, 30, pngs(2)...)
	feed(m, tea.PasteMsg{Content: d.paths("p0.png")})
	feed(m, tea.PasteMsg{Content: d.paths("p1.png")})
	keys(m, "h", "enter")
	if len(s.posts) != 0 || noteText(m) != "looking at p0.png…" {
		t.Errorf("Enter: bar %q", noteText(m))
	}
	m.edit = &editDraft{}
	p := d.paths("p0.png")
	feed(m, tea.PasteMsg{Content: p})
	if !strings.Contains(string(m.draft), p) || len(m.queued) != 1 {
		t.Errorf("edit: draft %q", string(m.draft))
	}
}

// C26 (S-M11): hostile names in the rows, the line and the questions.
func TestSeveralHostile(t *testing.T) {
	screens := func(bad string) []string {
		m, _, d := severalShell(t, Options{}, 200, 30)
		n := 0
		picture := true
		m.opts.Files.Open = func(string) (*sendfile.File, error) {
			n++
			f, err := os.Open(d.dir + "/shot.png")
			if err != nil {
				return nil, err
			}
			return &sendfile.File{File: f, Size: 2_100_000, Name: bad + "MARK" + strconv.Itoa(n), RealPath: "/real/" + bad + "PATH" + strconv.Itoa(n), Link: !picture, Picture: picture}, nil
		}
		var out []string
		draw := func(want string) {
			got := screen(m)
			if !strings.Contains(ansi.Strip(got), want) {
				t.Errorf("%q not on screen:\n%s", want, ansi.Strip(got))
			}
			out = append(out, got)
		}
		pasteAll(t, m, "/x/a /x/b /x/c /x/d /x/e")
		draw("MARK5 (2.1 MB)")
		draw("2 more files")
		keys(m, "enter")
		draw("send 5 files (")
		answerIn(t, m, "n")
		m.attached, picture = nil, false
		pasteAll(t, m, "/x/a /x/b")
		draw("PATH7) (")
		answerIn(t, m, "n")

		// The rest, each on a shell of its own, h rows high.
		fresh := func(open func(p string) (*sendfile.File, error), h int) {
			m, _, d = severalShell(t, Options{}, 200, h)
			m.opts.Files.Open = open
		}
		file := func(name string, why string) *sendfile.File {
			f, err := os.Open(d.dir + "/shot.png")
			if err != nil {
				t.Fatal(err)
			}
			return &sendfile.File{File: f, Size: 2_100_000, Name: name, RealPath: "/real/" + name, Picture: why == "", Why: why}
		}
		// A path, unlike a file's name, has no "/"; a paste holds no control
		// bytes, so these looks are started as `e` and a paste start theirs.
		dirty := strings.ReplaceAll(bad, "/", "")
		look := func(again bool, warn string, names ...string) {
			l := m.newLook("/x/a /x/b", again, warn)
			for _, n := range names {
				l.files = append(l.files, "/x/"+n)
			}
			drive(t, m, func() tea.Cmd { return m.begin(l) })
		}
		// The photos' question (B9).
		photo := func(p string) (*sendfile.File, error) { return file(filepath.Base(p), "no tool"), nil }
		fresh(photo, 30)
		look(false, "", dirty+"PHOTO1", dirty+"PHOTO2")
		draw("PHOTO2: no tool; attach them as they are? y/N")
		// One row for several (B12).
		fresh(func(p string) (*sendfile.File, error) { return file(filepath.Base(p), ""), nil }, 7)
		look(false, "", "a", dirty+"ROW")
		draw("ROW (2.1 MB) and 1 more")
		// A paste with a missing file (B3), and `e` (B17).
		none := func(string) (*sendfile.File, error) { return nil, sendfile.ErrNotFound }
		mixed := func(p string) (*sendfile.File, error) {
			if strings.HasSuffix(p, "GONE") {
				return none(p)
			}
			return file(filepath.Base(p), ""), nil
		}
		fresh(mixed, 30)
		look(false, "", "a", dirty+"GONE")
		draw("GONE: not found, nothing attached")
		for _, warn := range []string{"", "it may still be posted"} {
			fresh(none, 30)
			look(true, warn, dirty+"GONE", "b", "c")
			draw("GONE and 2 more: not found, its path is in the text")
			fresh(func(p string) (*sendfile.File, error) { return nil, errors.New("can't open " + p + ": " + bad + "WHY") }, 30)
			look(true, warn, dirty+"SHUT", "b")
			draw("WHY, its path is in the text")
		}
		return out
	}
	plain, hard := screens(""), screens(hostile.All)
	for i := range hard {
		hostile.Check(t, "screen", hard[i], hostile.Styles(plain[i]))
	}
}

// C25 (B2, B4, B5, B7): over random orders each opened file is held once or
// closed, none goes to another room, and no draft has more than 10.
func TestSeveralOrders(t *testing.T) {
	sent, sentSeveral, again := 0, 0, 0 // messages with files, and looks of `e`
	for seed := range uint64(150) {
		r := rand.New(rand.NewPCG(seed, 2))
		m, s, d := severalShell(t, Options{}, 100, 30)
		rooms := []roomRef{m.cur, {0, "ops"}}
		var pending []tea.Cmd
		pastedIn := map[string]string{} // file name, one for each paste → room
		var log []int
		seq := m.attachSeq
		note := func(cmd tea.Cmd) {
			if m.attachSeq != seq {
				seq = m.attachSeq
				pending = append(pending, cmd)
			}
		}
		do := func(op int) tea.Cmd {
			var cmd tea.Cmd
			switch op {
			case 0:
				var ns []string
				for range 1 + r.IntN(4) {
					n := "f" + strconv.Itoa(len(pastedIn)) + []string{".png", ".txt"}[r.IntN(2)]
					d.put(t, n, pngHead)
					ns = append(ns, n)
					pastedIn[n] = m.cur.id
				}
				cmd = feed(m, tea.PasteMsg{Content: d.paths(ns...)})
			case 1:
				if len(pending) > 0 {
					msg := attachMsg(t, pending[0])
					pending = pending[1:]
					_, cmd = m.Update(msg)
				}
			case 2:
				m.goTo(rooms[r.IntN(2)])
				cmd = feed(m, noticeTick{})
			case 3:
				cmd = keys(m, []string{"x", "enter", "backspace", "ctrl+z", "esc", "ctrl+a", "up", "e", "d"}[r.IntN(9)])
			case 4:
				step(m, time.Duration(r.IntN(3))*time.Second)
				cmd = keys(m, []string{"y", "n", "backspace", "enter"}[r.IntN(4)])
			case 5:
				cmd = feed(m, signedInAs([]string{"lars", "lars", "lars", "eve"}[r.IntN(4)]))
			case 6:
				if len(s.posts) > 0 {
					k := len(s.posts)
					cmd = feed(m, outboxOf(client.OutboxEntry{Key: uint64(k), Post: s.posts[k-1], State: client.Queued}))
				}
			case 7: // an edit stays open until this comes again
				if m.edit == nil {
					m.edit = &editDraft{aside: draftState{text: draftText{draft: m.draft}, reply: m.reply}}
				} else {
					m.endEdit()
				}
				cmd = feed(m, noticeTick{})
			case 8: // back to an empty input, where Enter sends the files
				if m.edit != nil {
					m.endEdit()
				}
				step(m, settleTime)
				for n := 0; m.top() != modeInput && n < 4; n++ {
					note(keys(m, "esc"))
				}
				m.clearText()
				cmd = feed(m, noticeTick{})
			case 9: // `e` on the newest message, as a row that waits
				if k := len(s.posts); k > 0 && m.edit == nil && m.top() == modeInput {
					note(feed(m, outboxOf(client.OutboxEntry{Key: uint64(k), Post: s.posts[k-1], State: client.Queued})))
					note(keys(m, "esc"))
					cmd = keys(m, "e")
					if m.attach != nil && m.attach.again {
						again++
					}
				}
			case 10: // the looks end, each question has a y, and Enter sends
				for len(pending) > 0 {
					msg := attachMsg(t, pending[0])
					pending = pending[1:]
					_, next := m.Update(msg)
					note(next)
				}
				for _, k := range []string{"y", "y", "enter", "y"} {
					if step(m, settleTime); (k == "y") == (m.confirm != nil) {
						note(keys(m, k))
					}
				}
			}
			return cmd
		}
		for range 80 {
			op := r.IntN(11)
			log = append(log, op)
			note(do(op))
			for _, files := range m.attached {
				if len(files) > client.MaxFiles {
					t.Fatalf("seed %d %v: %d files", seed, log, len(files))
				}
			}
		}
		for len(pending) > 0 {
			_, cmd := m.Update(attachMsg(t, pending[0]))
			pending = pending[1:]
			note(cmd)
		}
		held := map[io.ReaderAt]int{}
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
			sent += b2i(len(p.Files) > 0)
			sentSeveral += b2i(len(p.Files) > 1)
			for _, f := range p.Files {
				held[f.File.(*os.File)]++
				if in, ok := pastedIn[f.Name]; !ok || in != p.RoomID {
					t.Fatalf("seed %d %v: %s pasted in %q, sent to %q", seed, log, f.Name, in, p.RoomID)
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
	t.Logf("sent with files %d, with several %d; looks of e %d", sent, sentSeveral, again)
	if sent < 50 || sentSeveral < 25 || again < 10 {
		t.Errorf("the orders hardly send: with files %d, with several %d; looks of e %d", sent, sentSeveral, again)
	}
}

func signedInAs(user string) serverMsg {
	return serverMsg{0, client.SignedIn{You: proto.User{UserID: user}}}
}

// C24: more cells of the tables and the orders.
func TestSeveralCells(t *testing.T) {
	// The limits change while B waits: B is checked at its turn (B3).
	m, _, d := severalShell(t, Options{}, 100, 30, "a.png", "b.png")
	d.put(t, "b.png", pngHead+strings.Repeat("x", 200))
	msg := attachMsg(t, feed(m, tea.PasteMsg{Content: d.paths("a.png")}))
	feed(m, tea.PasteMsg{Content: d.paths("b.png")})
	feed(m, uploadServer(map[string]int64{"*/*": 100}))
	drive(t, m, func() tea.Cmd { _, cmd := m.Update(msg); return cmd })
	if attachedName(m) != "a.png" || string(m.draft) != d.paths("b.png") || !strings.Contains(noteText(m), "too large") {
		t.Errorf("limits: attached %q, draft %q, bar %q", attachedName(m), string(m.draft), noteText(m))
	}
	// A held result under a list: Backspace ends the newest paste, and
	// Ctrl+Z puts it in the text.
	for _, k := range []string{"backspace", "ctrl+z"} {
		m, _, d = severalShell(t, Options{}, 100, 30, "a.png", "b.png")
		msg = attachMsg(t, feed(m, tea.PasteMsg{Content: d.paths("a.png")}))
		m.push(modeHelp)
		m.Update(msg)
		m.pop()
		m.attach.done = true
		l := m.newLook(d.paths("b.png"), false, "")
		l.tries, l.waited = []string{d.dir + "/b.png"}, true
		m.queued = append(m.queued, l)
		if k == "backspace" {
			m.takeOff()
		} else {
			m.undoAttach()
		}
		if len(m.queued) != 0 || m.attach == nil || (string(m.draft) == d.paths("b.png")) != (k == "ctrl+z") {
			t.Errorf("%s: waiting %d, draft %q", k, len(m.queued), string(m.draft))
		}
	}
	// A command that is no path: pictures attach, all else is held.
	for name, pictures := range map[string]bool{"a.png": true, "a.txt": false} {
		m, _, d = severalShell(t, Options{}, 100, 30, name, "b.png")
		msg = attachMsg(t, feed(m, tea.PasteMsg{Content: d.paths(name, "b.png")}))
		keys(m, typed("/who")...)
		m.comp.closed = true
		m.Update(msg)
		if (attachedName(m) != "") != pictures || (m.attach == nil) != pictures || m.confirm != nil {
			t.Errorf("command, %s: attached %q", name, attachedName(m))
		}
	}
	// 10 attached: Enter asks, and a screen that changes keeps the y.
	m, s, d := severalShell(t, Options{}, 100, 30, pngs(10)...)
	pasteAll(t, m, d.paths(pngs(10)...))
	keys(m, "enter")
	feed(m, tea.WindowSizeMsg{Width: 40, Height: 6})
	answerIn(t, m, "y")
	if len(s.posts) != 1 || len(s.posts[0].Files) != 10 {
		t.Errorf("ten: posts %d, bar %q", len(s.posts), noteText(m))
	}
	// `e` on three: the first question a no, the room left before the
	// second: none attaches, no path is in the text.
	m, s, d, c := heicShell(t, Options{}, 100, 30)
	d.put(t, "a.txt", "x")
	d.put(t, "b.txt", "x")
	severalUnsentOf(t, m, s, d, "a.txt", "IMG_1.HEIC", "b.txt")
	c.why = "no tool"
	editIt(t, m)
	answerIn(t, m, "n")
	if !strings.HasPrefix(askedText(m), "can't convert IMG_1.HEIC") {
		t.Fatalf("asked %q, bar %q", askedText(m), noteText(m))
	}
	m.goTo(roomRef{0, "ops"})
	feed(m, noticeTick{})
	if m.attach != nil || len(m.attached) != 0 || noteText(m) != "3 files were not attached" {
		t.Errorf("left: bar %q, attached %v", noteText(m), m.attached)
	}
	for i := 3; i < 6; i++ { // those of `e`; the first three are the session's
		d.closed(t, i)
	}
}

// severalUnsentOf is a queued message of the files, made in m.
func severalUnsentOf(t *testing.T, m *Shell, s *outbox, d *disk, names ...string) {
	t.Helper()
	pasteAll(t, m, d.paths(names...))
	answerIn(t, m, "y")
	m.replaceText([]rune("cap"))
	keys(m, "enter")
	if len(s.posts) != 1 {
		t.Fatalf("not sent: %q", noteText(m))
	}
	feed(m, outboxOf(client.OutboxEntry{Key: 1, Post: s.posts[0], State: client.Queued}))
	keys(m, "esc")
}

// B14: Backspace on the only file of the last paste is a change for the
// pastes before it too.
func TestSeveralUndoAfterLastPasteGone(t *testing.T) {
	m, _, d := severalShell(t, Options{}, 100, 30, pngs(3)...)
	pasteAll(t, m, d.paths("p0.png", "p1.png"))
	pasteAll(t, m, d.paths("p2.png"))
	keys(m, "backspace", "ctrl+z")
	if attachedName(m) != "p0.png p1.png" || string(m.draft) != "" {
		t.Errorf("attached %q, draft %q", attachedName(m), string(m.draft))
	}
}

// B10: the words for a file `e` could not attach stand as the look of a paste
// that waits starts, with and without those that it may have been posted.
func TestSeveralLeftOutWordsStand(t *testing.T) {
	for _, warned := range []bool{false, true} {
		m, s, d := severalUnsent(t, "cap", "a.png", "b.png", "c.png")
		d.put(t, "d.png", pngHead)
		if warned {
			s.states = map[uint64]client.EntryState{1: client.Unconfirmed}
		}
		if err := os.Remove(d.dir + "/b.png"); err != nil {
			t.Fatal(err)
		}
		msg := attachMsg(t, keys(m, "e"))
		feed(m, tea.PasteMsg{Content: d.paths("d.png")})
		_, cmd := m.Update(msg)
		got := noteText(m)
		if !strings.HasPrefix(got, "b.png: not found, its path is in the text") || strings.Contains(got, "check the room") != warned || m.attach == nil {
			t.Errorf("warned %v: bar %q, look %v", warned, got, m.attach)
		}
		m.Update(attachMsg(t, cmd))
		if attachedName(m) != "a.png c.png d.png" {
			t.Errorf("warned %v: attached %q", warned, attachedName(m))
		}
	}
}

// B10: the words that a part of a path was left out of a full input stand as
// the look of a paste that waits starts, by each way a path goes in with no
// words of its own.
func TestSeveralCutWordsStand(t *testing.T) {
	const cut = "! the input holds at most 256 KiB: the rest was left out"
	full := func(m *Shell) { m.replaceText([]rune(strings.Repeat("x", maxDraft-5))) }
	for how, do := range map[string]func(t *testing.T) (*Shell, *disk, tea.Cmd){
		"not found": func(t *testing.T) (*Shell, *disk, tea.Cmd) {
			m, _, d := severalShell(t, Options{}, 100, 30, "p.png")
			full(m)
			msg := attachMsg(t, feed(m, tea.PasteMsg{Content: d.paths("no.png")}))
			feed(m, tea.PasteMsg{Content: d.paths("p.png")})
			_, cmd := m.Update(msg)
			return m, d, cmd
		},
		"no": func(t *testing.T) (*Shell, *disk, tea.Cmd) {
			m, _, d := severalShell(t, Options{}, 100, 30, "a.txt", "p.png")
			full(m)
			msg := attachMsg(t, feed(m, tea.PasteMsg{Content: d.paths("a.txt")}))
			feed(m, tea.PasteMsg{Content: d.paths("p.png")})
			m.Update(msg)
			step(m, settleTime)
			return m, d, keys(m, "n")
		},
		"e's no": func(t *testing.T) (*Shell, *disk, tea.Cmd) {
			m, _, d := severalUnsent(t, "", "a.txt", "b.txt")
			d.put(t, "p.png", pngHead)
			msg := attachMsg(t, keys(m, "e"))
			full(m)
			feed(m, tea.PasteMsg{Content: d.paths("p.png")})
			m.Update(msg)
			step(m, settleTime)
			return m, d, keys(m, "n")
		},
	} {
		m, _, cmd := do(t)
		if m.attach == nil || len(m.draft) != maxDraft || noteText(m) != cut {
			t.Errorf("%s: look %v, %d runes, bar %q", how, m.attach != nil, len(m.draft), noteText(m))
		}
		m.Update(attachMsg(t, cmd))
		if attachedName(m) != "p.png" || noteText(m) != cut {
			t.Errorf("%s: attached %q, bar %q", how, attachedName(m), noteText(m))
		}
	}
}

// B3: limits that change while a paste's question is open: none attaches at
// its y. One file alone attaches, as in M4.2b1, and Enter names it.
func TestSeveralLimitsWhileAsked(t *testing.T) {
	m, _, d := severalShell(t, Options{}, 100, 30, "a.png")
	d.put(t, "big.pdf", strings.Repeat("x", 200))
	p := d.paths("a.png", "big.pdf")
	pasteAll(t, m, p)
	feed(m, uploadServer(map[string]int64{"*/*": 100}))
	answerIn(t, m, "y")
	if attachedName(m) != "" || string(m.draft) != p || noteText(m) != "big.pdf is too large for the server: at most 100 B" {
		t.Errorf("attached %q, draft %q, bar %q", attachedName(m), string(m.draft), noteText(m))
	}
	d.allClosed(t)
	m, s, d := severalShell(t, Options{}, 100, 30)
	d.put(t, "big.pdf", strings.Repeat("x", 200))
	pasteAll(t, m, d.paths("big.pdf"))
	feed(m, uploadServer(map[string]int64{"*/*": 100}))
	answerIn(t, m, "y")
	if attachedName(m) != "big.pdf" || string(m.draft) != "" {
		t.Errorf("one: attached %q, draft %q, bar %q", attachedName(m), string(m.draft), noteText(m))
	}
	keys(m, "enter")
	if len(s.posts) != 0 || noteText(m) != "big.pdf is too large for the server: at most 100 B" {
		t.Errorf("one: posts %d, bar %q", len(s.posts), noteText(m))
	}
}

// B5: a paste that waited counts as typing when it was pasted, not at its
// turn: a /join run meanwhile still opens its room.
func TestSeveralWaitedKeepsFollow(t *testing.T) {
	m, _, d := severalShell(t, Options{}, 100, 30, pngs(2)...)
	first := m.cur
	msg := attachMsg(t, feed(m, tea.PasteMsg{Content: d.paths("p0.png")}))
	feed(m, tea.PasteMsg{Content: d.paths("p1.png")})
	joinLineRun(m, "/join lab")
	feed(m, outboxOf(joinEntry(401, "lab", client.Queued)))
	drive(t, m, func() tea.Cmd { _, cmd := m.Update(msg); return cmd })
	if attachedName(m) != "p0.png p1.png" {
		t.Fatalf("attached %q, bar %q", attachedName(m), noteText(m))
	}
	feed(m, roomsPut(0, labRoom), joinEnd(401, "lab", nil), outboxOf())
	if m.cur.id != "lab" || len(m.attached[first]) != 2 {
		t.Errorf("in %v, files %v", m.cur, m.attached)
	}
}

// B17: each reason for a file that `e` can't attach, and the words when the
// input has no room for its path.
func TestSeveralEditReasons(t *testing.T) {
	own := &sendfile.OwnFolderError{Folder: "/home/ada/state"}
	for _, tc := range []struct {
		name string
		set  func(m *Shell, d *disk) error // the error of b.png, nil: none
		want string
	}{
		{"own", func(_ *Shell, d *disk) error {
			return errors.New(d.dir + "/b.png is one of apron-tui's own files")
		}, "b.png: it is one of apron-tui's own files"},
		{"denied", func(_ *Shell, d *disk) error {
			return errors.New("can't open " + d.dir + "/b.png: permission denied")
		}, "b.png: can't open it: permission denied"},
		{"own folder", func(*Shell, *disk) error { return own }, "b.png: " + own.Error()},
		{"type", func(m *Shell, _ *disk) error {
			feed(m, uploadServer(map[string]int64{"text/plain": 100}))
			return nil
		}, "a.png and 2 more: the server doesn't take this type of file (image/png)"},
	} {
		m, _, d := severalUnsent(t, "", "a.png", "b.png", "c.png")
		err := tc.set(m, d)
		open := m.opts.Files.Open
		m.opts.Files.Open = func(p string) (*sendfile.File, error) {
			if err != nil && strings.HasSuffix(p, "/b.png") {
				return nil, err
			}
			return open(p)
		}
		editIt(t, m)
		if got := noteText(m); got != tc.want+", its path is in the text" {
			t.Errorf("%s: bar %q", tc.name, got)
		}
	}
	m, s, d, c := heicShell(t, Options{}, 100, 30)
	d.put(t, "a.png", pngHead)
	pasteAll(t, m, d.paths("a.png", "IMG_1.HEIC"))
	keys(m, "enter")
	feed(m, outboxOf(client.OutboxEntry{Key: 1, Post: s.posts[0], State: client.Queued}), uploadServer(map[string]int64{"image/png": 100}))
	keys(m, "esc")
	c.why = "heif-convert is not installed"
	editIt(t, m)
	if got := noteText(m); got != "IMG_1.HEIC: can't convert it: heif-convert is not installed; the server doesn't take it as it is, its path is in the text" {
		t.Errorf("HEIC: bar %q", got)
	}
	for _, warned := range []bool{false, true} {
		m, s, d := severalUnsent(t, "cap", "a.png", "b.png", "c.png")
		if warned {
			s.states = map[uint64]client.EntryState{1: client.Unconfirmed}
		}
		if err := os.Remove(d.dir + "/b.png"); err != nil {
			t.Fatal(err)
		}
		msg := attachMsg(t, keys(m, "e"))
		feed(m, tea.PasteMsg{Content: strings.Repeat("x", maxDraft)})
		m.Update(msg)
		got := noteText(m)
		if !strings.HasPrefix(got, "b.png: not found, no room in the input for its whole path") || strings.Contains(got, "check the room") != warned {
			t.Errorf("full input, warned %v: bar %q", warned, got)
		}
	}
}

// C22 (B19): a message whose room is gone: its files are counted and their
// paths are in the text.
func TestSeveralEditRoomGone(t *testing.T) {
	m, _, d := severalUnsent(t, "cap", "a.png", "b.png")
	m.servers[0].outbox[0].Post.RoomID = "gone"
	m.goTo(m.postRoom(0, "gone"))
	feed(m, noticeTick{})
	asked := len(d.asked)
	keys(m, "up", "e")
	if m.attach != nil || len(m.attached) != 0 || len(d.asked) != asked ||
		string(m.draft) != "cap "+d.paths("a.png", "b.png") || noteText(m) != "2 files were not attached" {
		t.Errorf("draft %q, bar %q", string(m.draft), noteText(m))
	}
}

// C24 (B18): `e` with both questions answered: each no puts its own files'
// paths in the text, and the others attach.
func TestSeveralEditTwoQuestions(t *testing.T) {
	for _, tc := range []struct{ first, second, attached, left string }{
		{"y", "y", "a.txt IMG_1.HEIC p.png", ""},
		{"n", "y", "IMG_1.HEIC p.png", "a.txt"},
		{"y", "n", "a.txt p.png", "IMG_1.HEIC"},
		{"n", "n", "p.png", "a.txt IMG_1.HEIC"},
	} {
		m, s, d, c := heicShell(t, Options{}, 100, 30)
		d.put(t, "a.txt", "x")
		d.put(t, "p.png", pngHead)
		severalUnsentOf(t, m, s, d, "a.txt", "IMG_1.HEIC", "p.png")
		c.why = "no tool"
		editIt(t, m)
		answerIn(t, m, tc.first)
		if !strings.HasPrefix(askedText(m), "can't convert IMG_1.HEIC") || len(m.attached) != 0 || string(m.draft) != "cap" {
			t.Fatalf("%v: asked %q, draft %q", tc, askedText(m), string(m.draft))
		}
		answerIn(t, m, tc.second)
		want := "cap"
		if tc.left != "" {
			want += " " + d.paths(strings.Fields(tc.left)...)
		}
		if attachedName(m) != tc.attached || string(m.draft) != want {
			t.Errorf("%v: attached %q, draft %q", tc, attachedName(m), string(m.draft))
		}
	}
}

// C24: several files typed where there was no room go along to the room that
// comes; beside that draft's own they end, with their count.
func TestSeveralFromNoRoom(t *testing.T) {
	for _, has := range []bool{false, true} {
		m, _, d := severalShell(t, Options{}, 100, 30, pngs(3)...)
		pasteAll(t, m, d.paths("p0.png", "p1.png"))
		to, none := m.cur, roomRef{0, ""}
		files := m.attached[to]
		m.attached = map[roomRef][]*attachment{none: files}
		want := "p0.png p1.png"
		if has {
			f, err := m.opts.Files.Open(d.dir + "/p2.png")
			if err != nil {
				t.Fatal(err)
			}
			m.attached[to], want = []*attachment{{file: f}}, "p2.png"
		}
		m.draftAt = none
		m.moveFile()
		m.draftAt = to
		if attachedName(m) != want || m.attached[none] != nil || has != (noteText(m) == "2 files were not attached") {
			t.Errorf("has %v: attached %q, bar %q", has, attachedName(m), noteText(m))
		}
		if has {
			d.closed(t, 0)
			d.closed(t, 1)
		}
	}
}

// C12 (B12): one row for several files: the hint, then the total go, then the
// name is cut, never the sizes or the count.
func TestSeveralOneRow(t *testing.T) {
	m, _, _ := severalShell(t, Options{}, 100, 30)
	files := func(name string) []*attachment {
		return []*attachment{{file: &sendfile.File{Name: "x", Size: 4_200_000}}, {file: &sendfile.File{Name: "y"}},
			{file: &sendfile.File{Name: name, Size: 2_100_000}}}
	}
	for _, name := range []string{"c.png", strings.Repeat("long", 20) + ".png", strings.Repeat("長", 30) + ".png"} {
		for w := 30; w <= 200; w++ {
			l := m.attachOneRow(files(name), w)
			got := strings.TrimRight(ansi.Strip(l.styled(true, false)), " ")
			if sanitize.StringWidth(got) > w || !strings.Contains(got, " (2.1 MB) and 2 more") {
				t.Fatalf("%d: %q", w, got)
			}
			whole, total, hint := strings.Contains(got, name), strings.Contains(got, ", 6.3 MB in all"), strings.Contains(got, "takes it off")
			if hint && !total || total && !whole {
				t.Fatalf("%d: cut out of order: %q", w, got)
			}
		}
	}
	row := func(w int) string {
		l := m.attachOneRow(files("c.png"), w)
		return strings.TrimRight(ansi.Strip(l.styled(true, false)), " ")
	}
	if got := row(60); !strings.HasPrefix(got, m.fileMark()+"c.png (2.1 MB) and 2 more, 6.3 MB in all  ") {
		t.Errorf("60: %q", got)
	}
	if got, want := row(30), m.fileMark()+"c.png (2.1 MB) and 2 more"; got != want {
		t.Errorf("30: %q, want %q", got, want)
	}
}

// C17 (B15): the questions before a send, in a room with a long name: the
// name is cut, then goes, never the count, the size or y/N.
func TestSeveralSendQuestionForms(t *testing.T) {
	for _, join := range []bool{false, true} {
		q := sendAsk{join: join, count: 10, size: "12.3 MB", room: sanitize.Line("#a-room-with-a-rather-long-name")}
		cutRoom, noRoom := false, false
		for cells := 29; cells <= 120; cells++ {
			got := q.question()
			if sanitize.StringWidth(got) > cells {
				got = q.narrow(cells)
			}
			if sanitize.StringWidth(got) > cells || !strings.HasSuffix(got, "? y/N") || !strings.Contains(got, "(12.3 MB)") || !strings.Contains(got, " 10 ") ||
				!strings.Contains(got, "send") || strings.Contains(got, "join") != join {
				t.Fatalf("join %v, %d: %q", join, cells, got)
			}
			if !strings.Contains(got, "#") {
				noRoom = true
			} else if !strings.Contains(got, q.room.String()) {
				cutRoom = true
			}
		}
		if !cutRoom || !noRoom {
			t.Errorf("join %v: room cut %v, left out %v", join, cutRoom, noRoom)
		}
	}
	// On screen, at 40 columns.
	d := newDisk(t)
	d.put(t, "a.png", pngHead)
	d.put(t, "b.png", pngHead)
	m, _, _ := readingShell(t, Options{Files: d.files()}, 40, 30)
	feed(m, uploadServer(nil))
	feed(m, listing(0, client.NotJoinedRoom{ID: "lab", Title: "Laboratory of long names", Members: 2}))
	pasteAll(t, m, d.paths("a.png", "b.png"))
	keys(m, "enter")
	if got := plainScreen(m); !strings.Contains(got, "send 2 files (16 B)? y/N") || sanitize.StringWidth(m.confirm.question) < 40 {
		t.Errorf("asked %q, screen\n%s", askedText(m), got)
	}
}

// N106 (spec 4.8.3): with several files the newest frame's limits are looked
// at at Enter, where only the second is over them, and at the y of the
// question before the send.
func TestN106_SeveralLimitsAtEnter(t *testing.T) {
	const want = "b.png is too large for the server: at most 100 B"
	small := uploadServer(map[string]int64{"*/*": 100})
	m, s, d := severalShell(t, Options{}, 100, 30, "a.png", "c.png", "d.png")
	d.put(t, "b.png", pngHead+strings.Repeat("x", 200))
	pasteAll(t, m, d.paths("a.png", "b.png", "c.png"))
	feed(m, small)
	keys(m, "enter")
	if len(s.posts) != 0 || noteText(m) != want || len(m.attached[m.cur]) != 3 {
		t.Errorf("Enter: posts %d, bar %q", len(s.posts), noteText(m))
	}
	feed(m, uploadServer(nil))
	pasteAll(t, m, d.paths("d.png"))
	keys(m, "enter")
	if !strings.HasPrefix(askedText(m), "send 4 files (") {
		t.Fatalf("asked %q", askedText(m))
	}
	feed(m, small)
	answerIn(t, m, "y")
	if len(s.posts) != 0 || noteText(m) != want || len(m.attached[m.cur]) != 4 {
		t.Errorf("y: posts %d, bar %q", len(s.posts), noteText(m))
	}
}
