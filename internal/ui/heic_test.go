package ui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/sendfile"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// A HEIC photo goes as a JPEG (slice M4.2b4, docs/briefs/M4.2b4.md). The
// conversion itself is tested in internal/sendfile: here a stand-in takes
// its place.

// heicBytes is what the photo of these tests holds.
const heicBytes = "\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heicthe photo"

// converting is the stand-in for Converter.Convert.
type converting struct {
	dir string

	mu    sync.Mutex
	why   string // not "": the photo is not converted
	size  int    // of the JPEG, 0 for 2.4 MB
	calls int
	// hold, when set, keeps the conversion running until ctx ends; ended
	// gets ctx's error, and the JPEG made all the same is in late.
	hold  chan struct{}
	ended chan error
	late  *os.File
}

func (c *converting) convert(ctx context.Context, f *sendfile.File) *sendfile.File {
	c.mu.Lock()
	c.calls++
	why, size, hold := c.why, c.size, c.hold
	c.mu.Unlock()
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			c.ended <- ctx.Err()
		}
	}
	if why != "" {
		g := *f
		g.Why = why
		return &g
	}
	if size == 0 {
		size = 2_400_000
	}
	path := filepath.Join(c.dir, "made.jpg")
	if err := os.WriteFile(path, []byte("\xff\xd8\xff"+strings.Repeat("x", size-3)), 0o600); err != nil {
		panic(err)
	}
	made, err := os.Open(path)
	if err != nil {
		panic(err)
	}
	_ = f.File.Close()
	c.mu.Lock()
	c.late = made
	c.mu.Unlock()
	stem := strings.TrimSuffix(f.Name, filepath.Ext(f.Name))
	return &sendfile.File{File: made, Size: int64(size), Name: stem + ".jpg", RealPath: f.RealPath, Link: f.Link,
		Picture: true, FromHEIC: true}
}

func (c *converting) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

// heicOn gives m a conversion, and its disk the photo IMG_1.HEIC.
func heicOn(t *testing.T, m *Shell, d *disk) *converting {
	t.Helper()
	d.put(t, "IMG_1.HEIC", heicBytes)
	c := &converting{dir: t.TempDir(), ended: make(chan error, 8)}
	m.opts.Files.Convert = c.convert
	return c
}

func heicShell(t *testing.T, o Options, w, h int) (*Shell, *outbox, *disk, *converting) {
	t.Helper()
	m, s, d := attachShell(t, o, w, h)
	return m, s, d, heicOn(t, m, d)
}

// heicBarRow is the status bar's row, without colors.
func heicBarRow(m *Shell) string {
	rows := strings.Split(strings.TrimRight(ansi.Strip(screen(m)), "\n"), "\n")
	if n := len(rows); strings.HasPrefix(rows[n-1], "-- ") { // the cursor's note
		rows = rows[:n-1]
	}
	return rows[len(rows)-1]
}

// C14 (B9): a pasted HEIC attaches at once and shows from what it was made;
// a symlink asks first; the row loses its hint first, then `from HEIC, `.
func TestAttachHEICGolden(t *testing.T) {
	for _, tc := range []struct {
		name string
		w    int
		link bool
	}{{"wide", 100, false}, {"narrow", 40, false}, {"link_wide", 100, true}, {"link_narrow", 40, true}} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, d, _ := heicShell(t, Options{}, tc.w, 30)
			keys(m, typed("look at this")...)
			path := d.dir + "/IMG_1.HEIC"
			if tc.link {
				path = d.dir + "/to.heic"
				if err := os.Symlink("IMG_1.HEIC", path); err != nil {
					t.Fatal(err)
				}
				// The target is named as the disk has it, which differs
				// from run to run.
				open := m.opts.Files.Open
				m.opts.Files.Open = func(p string) (*sendfile.File, error) {
					f, err := open(p)
					if f != nil {
						f.RealPath = "/home/ada/a.heic"
					}
					return f, err
				}
			}
			pasteIn(t, m, path)
			if tc.link {
				if want := "attach to.jpg (from HEIC, → /home/ada/a.heic, 2.4 MB)? y/N"; askedText(m) != want {
					t.Fatalf("asked %q", askedText(m))
				}
			} else if attachedName(m) != "IMG_1.jpg" {
				t.Fatalf("attached %q, bar %q", attachedName(m), noteText(m))
			}
			checkGrid(t, m, tc.w, 30)
			golden.RequireEqual(t, []byte(screen(m)))
		})
	}
	m, _, d, _ := heicShell(t, Options{}, 100, 30)
	pasteIn(t, m, d.dir+"/IMG_1.HEIC")
	for w, want := range map[int]string{
		100: "▤ IMG_1.jpg (from HEIC, 2.4 MB)  ⌫ takes it off",
		40:  "▤ IMG_1.jpg (from HEIC, 2.4 MB)",
		28:  "▤ IMG_1.jpg (2.4 MB)",
		18:  "▤ IMG_1.… (2.4 MB)",
	} {
		if got := strings.TrimRight(ansi.Strip(m.attachRows(w)[0].styled(true, false)), " "); got != want {
			t.Errorf("%d: %q, want %q", w, got, want)
		}
	}
}

// C15 (B9): /upload's question, and the names after the yes.
func TestUploadHEIC(t *testing.T) {
	for _, w := range []int{100, 40} {
		m, s, d, _ := heicShell(t, Options{}, w, 30)
		uploadEnter(t, m, "/upload IMG_1.HEIC the caption")
		want := "send IMG_1.jpg (from HEIC, 2.4 MB) to #general? y/N"
		if askedText(m) != want {
			t.Fatalf("asked %q, bar %q", askedText(m), noteText(m))
		}
		// The short form, of a narrow bar, leaves out what it was made
		// from.
		if got := heicBarRow(m); !strings.Contains(got, "send IMG") || !strings.Contains(got, "y/N") || (w == 40) == strings.Contains(got, "from HEIC") {
			t.Errorf("%d: bar %q", w, got)
		}
		answerY(m)
		p := s.posts[0]
		if postFile(p).Name != "IMG_1.jpg" || postFile(p).Type != "image/jpeg" || postFile(p).Size != 2_400_000 {
			t.Errorf("%+v", postFile(p))
		}
		// The progress and the red row.
		m.uploadSent = func(int, uint64, int) (int64, bool) { return 1_000_000, true }
		feed(m, uploadEnds([]client.Upload{{Key: 1, RoomID: p.RoomID, Name: postFile(p).Name, Size: postFile(p).Size}}))
		pass(m, uploadRowAfter)
		if got := uploadsShown(m); len(got) != 1 || !strings.Contains(got[0], "IMG_1.jpg") {
			t.Errorf("%d: progress %q, want IMG_1.jpg's", w, got)
		}
		feed(m, uploadEnds(nil, client.UploadEnd{Upload: client.Upload{Key: 1, RoomID: p.RoomID, Name: postFile(p).Name}, Err: errors.New("boom")}))
		if len(m.failed) != 1 || m.failed[0].name.String() != "IMG_1.jpg" {
			t.Errorf("failed %+v, asked %q", m.failed, d.asked)
		}
		// A symlink, and a folder that is one.
		m, _, d, _ = heicShell(t, Options{}, w, 30)
		if err := os.Symlink(d.dir+"/IMG_1.HEIC", d.dir+"/to.heic"); err != nil {
			t.Fatal(err)
		}
		uploadEnter(t, m, "/upload to.heic")
		if want := "send to.jpg (from HEIC, → " + d.dir + "/IMG_1.HEIC, 2.4 MB) to #general? y/N"; askedText(m) != want {
			t.Errorf("link: %q", askedText(m))
		}
		if got := heicBarRow(m); strings.Contains(got, "from HEIC") || !strings.Contains(got, "y/N") {
			t.Errorf("link %d: bar %q", w, got)
		}
	}
}

// C16 (B10): `converting` for a paste, /upload, a try and Enter during each,
// back after a key, 10 s and another notice; another file as before.
func TestHEICConvertingSays(t *testing.T) {
	const words = "converting IMG_1.HEIC…"
	for _, kind := range []string{"paste", "upload", "try"} {
		t.Run(kind, func(t *testing.T) {
			m, s, d, c := heicShell(t, Options{}, 100, 30)
			c.hold = make(chan struct{})
			var cmd tea.Cmd
			switch kind {
			case "paste":
				cmd = feed(m, tea.PasteMsg{Content: d.dir + "/IMG_1.HEIC"})
			case "upload":
				m.draft = []rune("/upload IMG_1.HEIC")
				m.setPos(len(m.draft))
				m.comp.closed = true
				cmd = keys(m, "enter")
			case "try":
				c.hold = nil
				uploadEnter(t, m, "/upload IMG_1.HEIC")
				answerY(m)
				feed(m, endedWrite(1, s.posts[0].RoomID, "lars", errFull, true))
				c.hold = make(chan struct{})
				openMenu(t, m)
				cmd = chooseTry(m)
			}
			defer m.endAttach()
			defer m.endLook()
			is := func(when string) {
				t.Helper()
				if noteText(m) != words {
					t.Errorf("%s: bar %q", when, noteText(m))
				}
			}
			is("at the start")
			if kind != "try" {
				keys(m, "enter")
				is("Enter")
				if kind == "paste" {
					keys(m, "a")
					is("a letter")
				}
			} else {
				keys(m, "up")
				is("a key")
				openMenu(t, m)
				keys(m, "enter") // Try again, once more
				is("Enter")
				if c.count() > 2 {
					t.Errorf("%d conversions", c.count())
				}
			}
			feed(m, noticeTick{m.notice.at})
			is("10 s")
			m.say("something else", stPlain)
			feed(m, noticeTick{})
			if noteText(m) != "something else" {
				t.Errorf("another notice: %q", noteText(m))
			}
			feed(m, noticeTick{m.notice.at})
			is("after it")
			if len(s.posts) != map[bool]int{true: 1}[kind == "try"] {
				t.Errorf("posts %q", s.texts())
			}
			_ = cmd
		})
	}
	// Another file, and a HEIC where nothing converts.
	m, _, _ := uploadShell(t, Options{}, 100, 30)
	m.opts.Files.Convert = (&converting{}).convert
	m.draft = []rune("/upload a.png")
	m.setPos(len(m.draft))
	m.comp.closed = true
	keys(m, "enter")
	if noteText(m) != "looking at a.png…" {
		t.Errorf("another file: %q", noteText(m))
	}
	keys(m, "esc")
	m.opts.Files.Convert = nil
	if got := m.lookVerb("a.heic"); got != "looking at " {
		t.Errorf("no conversion: %q", got)
	}
}

// B10: the words that come back give way to what the bar says in a notice's
// place, a server's own notice and an ask about a room, and go once the look
// has its result, also where that is held.
func TestHEICConvertingGivesWay(t *testing.T) {
	const words = "converting IMG_1.HEIC…"
	for _, kind := range []string{"paste", "upload"} {
		m, _, d, c := heicShell(t, Options{}, 100, 30)
		c.hold = make(chan struct{})
		var cmd tea.Cmd
		if kind == "paste" {
			cmd = feed(m, tea.PasteMsg{Content: d.dir + "/IMG_1.HEIC"})
		} else {
			m.draft = []rune("/upload IMG_1.HEIC")
			m.setPos(len(m.draft))
			m.comp.closed = true
			cmd = keys(m, "enter")
		}
		note := func() { m.servers[0].latest = &barNote{text: sanitize.Line("restart soon"), at: m.clock()} }
		says := func(when, want string) {
			t.Helper()
			got := heicBarRow(m)
			if !strings.Contains(got, want) || want != words && strings.Contains(got, "converting") {
				t.Errorf("%s, %s: bar %q, want %q", kind, when, got, want)
			}
		}
		// The words of the look's start stand their 10 s, as any notice.
		note()
		feed(m, noticeTick{})
		says("at the start", words)
		feed(m, noticeTick{m.notice.at})
		says("after 10 s", "restart soon")
		step(m, noteFor)
		feed(m, noticeTick{})
		says("after the notice's minute", words)
		// One that comes while they are back is not hidden.
		note()
		feed(m, noticeTick{})
		says("a new notice", "restart soon")
		m.servers[0].latest = nil
		// Without the links view an ask ends at the next update.
		m.roomAsk = &roomAsk{ref: roomRef{0, "ops"}}
		m.keepConverting()
		says("an ask", "asking about")
		m.roomAsk = nil
		feed(m, noticeTick{})
		says("after the ask", words)
		// The result comes while something is over the input.
		m.push(modeHelp)
		feed(m, noticeTick{})
		if noteText(m) != words {
			t.Errorf("%s, under the help: %q", kind, noteText(m))
		}
		close(c.hold)
		if kind == "paste" {
			m.Update(attachMsg(t, cmd))
		} else {
			lookDone(t, m, cmd)
		}
		if m.notice != nil {
			t.Errorf("%s: held, but the bar says %q", kind, noteText(m))
		}
		m.endAttach()
		m.endLook()
	}
}

// The words that come back give way to /notify test's countdown and result too
// (slice M4.5b, B4, B6), whichever began first, and are back once the result
// is gone.
func TestHEICConvertingGivesWayToTest(t *testing.T) {
	const words = "converting IMG_1.HEIC…"
	for _, kind := range []string{"paste", "upload"} {
		for _, testFirst := range []bool{false, true} {
			if kind == "upload" && !testFirst {
				continue // another line in the input ends the look of /upload
			}
			o := rex()
			o.Bell = true
			m, _, d, c := heicShell(t, o, 100, 30)
			c.hold = make(chan struct{})
			test := func() {
				m.draft = []rune("/notify test")
				m.setPos(len(m.draft))
				m.comp.closed = true
				keys(m, "enter")
			}
			says := func(when, want string) {
				t.Helper()
				got := heicBarRow(m)
				if !strings.Contains(got, want) || want != words && strings.Contains(got, "converting") {
					t.Errorf("%s, the test first %v, %s: bar %q, want %q", kind, testFirst, when, got, want)
				}
			}
			if testFirst {
				test()
			}
			var cmd tea.Cmd
			if kind == "paste" {
				cmd = feed(m, tea.PasteMsg{Content: d.dir + "/IMG_1.HEIC"})
			} else {
				m.draft = []rune("/upload IMG_1.HEIC")
				m.setPos(len(m.draft))
				m.comp.closed = true
				cmd = keys(m, "enter")
			}
			says("at the start", words) // a notice as any other
			feed(m, noticeTick{m.notice.at})
			if !testFirst {
				says("before the test", words)
				test()
			}
			says("counting", "test in 5 s")
			step(m, testWait)
			feed(m, notifyTickMsg{m.test.n})
			says("the result", "test sent: banner")
			keys(m, "down")
			says("after the result", words)
			close(c.hold)
			if kind == "paste" {
				m.Update(attachMsg(t, cmd))
			} else {
				lookDone(t, m, cmd)
			}
			m.endAttach()
			m.endLook()
		}
	}
}

// C16 (B10): while the server shown is not live the words that came back give
// way to its state, and are back once it is live, over the unread hint; the
// words of the look's start and of Enter stand, as any notice.
func TestHEICConvertingNotLive(t *testing.T) {
	const words = "converting IMG_1.HEIC…"
	for _, kind := range []string{"paste", "upload", "try"} {
		t.Run(kind, func(t *testing.T) {
			m, s, d, c := heicShell(t, Options{}, 100, 30)
			c.hold = make(chan struct{})
			switch kind {
			case "paste":
				feed(m, tea.PasteMsg{Content: d.dir + "/IMG_1.HEIC"})
			case "upload":
				m.draft = []rune("/upload IMG_1.HEIC")
				m.setPos(len(m.draft))
				m.comp.closed = true
				keys(m, "enter")
			case "try":
				c.hold = nil
				uploadEnter(t, m, "/upload IMG_1.HEIC")
				answerY(m)
				feed(m, endedWrite(1, s.posts[0].RoomID, "lars", errFull, true))
				c.hold = make(chan struct{})
				openMenu(t, m)
				chooseTry(m)
			}
			defer m.endAttach()
			defer m.endLook()
			says := func(when, want string) {
				t.Helper()
				got := heicBarRow(m)
				if !strings.Contains(got, want) || want != words && strings.Contains(got, "converting") {
					t.Errorf("%s: bar %q, want %q", when, got, want)
				}
			}
			state := func(st client.State) { feed(m, serverMsg{0, client.StateChanged{State: st}}) }
			tick := func() { feed(m, noticeTick{m.notice.at}) }

			// The start's words stand their 10 s.
			state(client.Connecting)
			says("lost at the start", words)
			tick()
			says("10 s later", "connecting")
			state(client.Listing)
			says("before it is live", "syncing")
			state(client.Live)
			says("live again", words)
			// Words that had come back go at once.
			state(client.Backoff)
			says("lost again", "reconnecting")
			// A key doesn't bring them back.
			keys(m, "left")
			says("a key", "reconnecting")
			if kind != "try" {
				keys(m, "enter")
				says("Enter", words)
				tick()
				says("10 s after Enter", "reconnecting")
			}
			// A server's own notice and an ask about a room are as before.
			m.servers[0].latest = &barNote{text: sanitize.Line("restart soon"), at: m.clock()}
			feed(m, noticeTick{})
			says("a server's notice", "restart soon")
			m.servers[0].latest = nil
			m.roomAsk = &roomAsk{ref: roomRef{0, "ops"}}
			m.keepConverting()
			says("an ask", "asking about")
			m.roomAsk = nil
			feed(m, noticeTick{})
			says("after them", "reconnecting")
			state(client.Live)
			says("live at last", words)
		})
	}
}

// B10: the state is that of the server shown: the panel's while it is open.
func TestHEICConvertingPanel(t *testing.T) {
	const words = "converting IMG_1.HEIC…"
	m, _, d, c := heicShell(t, Options{}, 100, 30)
	c.hold = make(chan struct{})
	feed(m, tea.PasteMsg{Content: d.dir + "/IMG_1.HEIC"})
	defer m.endAttach()
	feed(m, serverMsg{1, client.StateChanged{State: client.Connecting}})
	m.panelSrv = 1
	m.push(modeServer)
	feed(m, noticeTick{m.notice.at})
	if m.notice != nil {
		t.Errorf("a panel of a server that connects: %q", noteText(m))
	}
	m.panelSrv = 0
	feed(m, noticeTick{})
	if noteText(m) != words {
		t.Errorf("the panel of the live one: %q", noteText(m))
	}
}

// B10: the words go before the hint about unread messages.
func TestHEICConvertingOverHeldHint(t *testing.T) {
	m := heldShell(100, 30, olderView(), store.LogID(at(0, 7, 0)), 3)
	d := newDisk(t)
	m.opts.Files = d.files()
	c := heicOn(t, m, d)
	c.hold = make(chan struct{})
	feed(m, uploadServer(nil))
	feed(m, noticeTick{})
	if got := heicBarRow(m); !strings.Contains(got, "unread messages above") {
		t.Fatalf("no hint: %q", got)
	}
	feed(m, tea.PasteMsg{Content: d.dir + "/IMG_1.HEIC"})
	defer m.endAttach()
	feed(m, noticeTick{m.notice.at})
	if got := heicBarRow(m); !strings.Contains(got, "converting IMG_1.HEIC…") {
		t.Errorf("bar %q", got)
	}
}

// B10: beside an open question the words are not said; they are back once it
// is answered.
func TestHEICConvertingBesideQuestion(t *testing.T) {
	const words = "converting IMG_1.HEIC…"
	m, _, d, c := heicShell(t, Options{}, 100, 30)
	c.hold = make(chan struct{})
	feed(m, tea.PasteMsg{Content: d.dir + "/IMG_1.HEIC"})
	defer m.endAttach()
	uploadEnter(t, m, "/upload a.png")
	if askedText(m) == "" {
		t.Fatalf("nothing asked, bar %q", noteText(m))
	}
	for _, when := range []string{"as it opens", "later"} {
		if got := heicBarRow(m); m.notice != nil || strings.Contains(got, "converting") || !strings.Contains(got, "n no") {
			t.Errorf("%s: bar %q", when, got)
		}
		feed(m, noticeTick{})
	}
	step(m, settleTime)
	keys(m, "n")
	feed(m, noticeTick{m.notice.at}) // `nothing sent`
	if noteText(m) != words {
		t.Errorf("answered: %q", noteText(m))
	}
}

// C17 (B11): each reason in a paste's question.
func TestAttachHEICReasons(t *testing.T) {
	for _, why := range []string{
		"heif-convert is not installed", "heif-convert has no HEIC support", "heif-dec has no HEIC support",
		"sips is missing", "it took too long", "it is too large", "heif-convert could not read it",
		"heif-dec could not read it", "sips could not read it", "no private copy could be made",
	} {
		for _, link := range []bool{false, true} {
			m, _, d, c := heicShell(t, Options{}, 200, 30)
			c.why = why
			path, name := d.dir+"/IMG_1.HEIC", "IMG_1.HEIC"
			if link {
				path, name = d.dir+"/to.heic", "to.heic (→ "+d.dir+"/IMG_1.HEIC)"
				if err := os.Symlink(d.dir+"/IMG_1.HEIC", path); err != nil {
					t.Fatal(err)
				}
			}
			pasteIn(t, m, path)
			if want := "can't convert " + name + ": " + why + "; attach it as it is? y/N"; askedText(m) != want {
				t.Errorf("asked %q, want %q", askedText(m), want)
			}
			if !strings.Contains(heicBarRow(m), "y/N") {
				t.Errorf("bar %q", heicBarRow(m))
			}
		}
	}
}

// C18 (B12): /upload's and a try's question with a reason.
func TestUploadHEICReasons(t *testing.T) {
	const why = "sips could not read it"
	const head = "can't convert IMG_1.HEIC: " + why + "; "
	ask := func(t *testing.T, m *Shell, want string) {
		t.Helper()
		if askedText(m) != want {
			t.Errorf("asked %q, want %q, bar %q", askedText(m), want, noteText(m))
		}
	}
	m, _, _, c := heicShell(t, Options{}, 100, 30)
	c.why = why
	uploadEnter(t, m, "/upload IMG_1.HEIC")
	ask(t, m, head+"send it as it is to #general? y/N")
	for _, tc := range []struct {
		err  error
		want string
	}{
		{errFull, head + "send it as it is to #general? y/N"},
		{context.Canceled, head + "it may already be sent; send it again as it is? y/N"},
	} {
		m, s, _, c := heicShell(t, Options{}, 100, 30)
		c.why = why
		uploadEnter(t, m, "/upload IMG_1.HEIC")
		answerY(m)
		feed(m, endedWrite(1, s.posts[0].RoomID, "lars", tc.err, true))
		tryAsk(t, m)
		ask(t, m, tc.want)
	}
	// A room open to read.
	d := newDisk(t)
	rm, _, _ := readingShell(t, Options{Files: d.files()}, 100, 30)
	feed(rm, uploadServer(nil))
	c = heicOn(t, rm, d)
	c.why = why
	uploadEnter(t, rm, "/upload IMG_1.HEIC")
	ask(t, rm, head+"join #Lab and send it as it is? y/N")
	q := uploadAsk{again: true, join: true, name: sanitize.Line("IMG_1.HEIC"), room: sanitize.Line("#Lab"), why: why}
	if want := head + "it may already be sent; join #Lab and send it again as it is? y/N"; q.question() != want {
		t.Errorf("asked %q", q.question())
	}
	// A symlink, and a file in a folder that is one, for /upload and a try.
	for typed, name := range map[string]string{"to.heic": "to.heic", "dir/IMG_1.HEIC": "IMG_1.HEIC"} {
		m, s, d, c := heicShell(t, Options{}, 200, 30)
		c.why = why
		for link, to := range map[string]string{"to.heic": "/IMG_1.HEIC", "dir": ""} {
			if err := os.Symlink(d.dir+to, d.dir+"/"+link); err != nil {
				t.Fatal(err)
			}
		}
		want := "can't convert " + name + " (→ " + d.dir + "/IMG_1.HEIC): " + why + "; send it as it is to #general? y/N"
		uploadEnter(t, m, "/upload "+typed)
		ask(t, m, want)
		answerY(m)
		feed(m, endedWrite(1, s.posts[0].RoomID, "lars", errFull, true))
		tryAsk(t, m)
		ask(t, m, want)
	}
}

// C19 (B13): both questions, narrower and narrower.
func TestHEICQuestionNarrow(t *testing.T) {
	const why = "it took too long"
	name := sanitize.Line("a-long-name-of-a-photo.heic")
	room := sanitize.Line("#a-long-room-name")
	attach := attachAsk{name: name, why: why, size: "1 B"}
	send := uploadAsk{name: name, room: room, why: why}
	join := uploadAsk{join: true, name: name, room: room, why: why}
	maybe := uploadAsk{again: true, name: name, room: room, why: why}
	maybeJoin := uploadAsk{again: true, join: true, name: name, room: room, why: why}
	for _, tc := range []struct {
		name   string
		narrow func(int) string
		cells  int
		want   string
	}{
		{"attach", attach.narrow, 99, "can't convert a-long-name-of-a-photo.heic: it took too long; attach it as it is? y/N"},
		{"attach", attach.narrow, 70, "can't convert a-long-name-…: it took too long; attach it as it is? y/N"},
		{"attach", attach.narrow, 59, "it took too long; attach as it is? y/N"},
		{"attach", attach.narrow, 39, "it took too long; attach as it is? y/N"},
		{"attach", attach.narrow, 23, "attach HEIC as it is? y/N"},
		{"send", send.narrow, 75, "can't convert a-long-…: it took too long; send it as it is to #a-long…? y/N"},
		{"send", send.narrow, 59, "it took too long; send as it is? y/N"},
		{"send", send.narrow, 23, "send HEIC as it is? y/N"},
		{"join", join.narrow, 59, "it took too long; join and send as it is? y/N"},
		{"maybe", maybe.narrow, 99, "can't convert a-long-name…: it took too long; it may already be sent; send it again as it is? y/N"},
		{"maybe", maybe.narrow, 39, "may be sent; send HEIC as it is? y/N"},
		{"maybe", maybe.narrow, 23, "may be sent; send as is? y/N"},
		{"maybe join", maybeJoin.narrow, 59, "may be sent; join, send HEIC as it is? y/N"},
	} {
		got := tc.narrow(tc.cells)
		if tc.name == "maybe" && tc.cells == 99 {
			if !strings.Contains(got, "may already be sent") || sanitize.Line(got).Width() > 99 {
				t.Errorf("%s %d: %q", tc.name, tc.cells, got)
			}
			continue
		}
		if got != tc.want {
			t.Errorf("%s %d: %q, want %q", tc.name, tc.cells, got, tc.want)
		}
	}
	// Each form where it just fits, and the next one a cell under. The first
	// has 4 cells of each name.
	for _, tc := range []struct {
		name   string
		narrow func(int) string
		forms  []string
		says   []string // of y, in every form
	}{
		{"attach", attach.narrow, []string{
			"can't convert a-l…: it took too long; attach it as it is? y/N",
			"it took too long; attach as it is? y/N",
			"attach HEIC as it is? y/N",
		}, nil},
		{"send", send.narrow, []string{
			"can't convert a-l…: it took too long; send it as it is to #a-…? y/N",
			"it took too long; send as it is? y/N",
			"send HEIC as it is? y/N",
		}, nil},
		{"join", join.narrow, []string{
			"can't convert a-l…: it took too long; join #a-… and send it as it is? y/N",
			"it took too long; join and send as it is? y/N",
			"join and send HEIC as it is? y/N",
			"join, send HEIC as is? y/N",
		}, []string{"join"}},
		{"maybe", maybe.narrow, []string{
			"can't convert a-l…: it took too long; it may already be sent; send it again as it is? y/N",
			"it took too long; may be sent; send again as it is? y/N",
			"may be sent; send HEIC as it is? y/N",
			"may be sent; send as is? y/N",
		}, []string{"may "}},
		{"maybe join", maybeJoin.narrow, []string{
			"can't convert a-l…: it took too long; it may already be sent; join #a-… and send it again as it is? y/N",
			"it took too long; may be sent; join, send again as it is? y/N",
			"may be sent; join, send HEIC as it is? y/N",
			"may be sent; join, send as is? y/N",
		}, []string{"may ", "join"}},
	} {
		for i, form := range tc.forms {
			cells := sanitize.StringWidth(form)
			if got := tc.narrow(cells); got != form {
				t.Errorf("%s at %d: %q, want %q", tc.name, cells, got, form)
			}
			next := tc.forms[min(i+1, len(tc.forms)-1)] // the last is left to be cut
			if got := tc.narrow(cells - 1); got != next {
				t.Errorf("%s at %d: %q, want %q", tc.name, cells-1, got, next)
			}
			for _, word := range append([]string{"y/N"}, tc.says...) {
				if !strings.Contains(form, word) {
					t.Errorf("%s: %q does not say %q", tc.name, form, word)
				}
			}
			if !strings.Contains(form, "as it is") && !strings.Contains(form, "as is") {
				t.Errorf("%s: %q does not say that it goes as it is", tc.name, form)
			}
		}
	}
	// On screen, at each width.
	// Under 30 columns the screen says that it is too small, so 24 is
	// above only.
	for _, w := range []int{100, 60, 40, 35, 30} {
		for _, kind := range []string{"paste", "upload", "maybe", "join", "maybe join"} {
			// Its last form needs 35 columns.
			if kind == "maybe join" && w < 35 {
				continue
			}
			m, s, d, c := heicShell(t, Options{}, w, 30)
			if strings.HasSuffix(kind, "join") {
				d = newDisk(t)
				m, s, _ = readingShell(t, Options{Files: d.files()}, w, 30)
				feed(m, uploadServer(nil))
				c = heicOn(t, m, d)
			}
			c.why = why
			switch kind {
			case "paste":
				pasteIn(t, m, d.dir+"/IMG_1.HEIC")
			case "upload", "join":
				uploadEnter(t, m, "/upload IMG_1.HEIC")
			case "maybe", "maybe join":
				uploadEnter(t, m, "/upload IMG_1.HEIC")
				answerY(m)
				feed(m, endedWrite(1, s.posts[0].RoomID, "lars", context.Canceled, true))
				if kind == "maybe join" {
					m.servers[0].agreed = nil // the join is no longer on its way
				}
				tryAsk(t, m)
			}
			got := heicBarRow(m)
			if !strings.Contains(got, "y/N") {
				t.Errorf("%s %d: %q", kind, w, got)
			}
			// With a join too, the reason takes 61 cells.
			if w >= 60 && (kind != "maybe join" || w > 60) && !strings.Contains(got, why) {
				t.Errorf("%s %d: no reason: %q", kind, w, got)
			}
			if strings.HasPrefix(kind, "maybe") && !strings.Contains(got, "may ") {
				t.Errorf("%s %d: %q", kind, w, got)
			}
			if strings.HasSuffix(kind, "join") && !strings.Contains(got, "join") {
				t.Errorf("%s %d: %q", kind, w, got)
			}
			if !strings.Contains(got, "as it is") && !strings.Contains(got, "as is") {
				t.Errorf("%s %d: %q", kind, w, got)
			}
		}
	}
}

// C20 (B14): y takes the photo itself; no is today's; Enter in a room open
// to read asks today's question.
func TestHEICAsItIs(t *testing.T) {
	m, s, d, c := heicShell(t, Options{}, 100, 30)
	c.why = "it took too long"
	pasteIn(t, m, d.dir+"/IMG_1.HEIC")
	answerY(m)
	keys(m, "enter")
	p := postFile(s.posts[0])
	b := make([]byte, 100)
	n, _ := p.File.ReadAt(b, 0)
	if p.Name != "IMG_1.HEIC" || p.Type != "image/heic" || string(b[:n]) != heicBytes {
		t.Errorf("%+v %q", p, b[:n])
	}
	m, _, d, c = heicShell(t, Options{}, 100, 30)
	c.why = "it took too long"
	pasteIn(t, m, d.dir+"/IMG_1.HEIC")
	step(m, settleTime)
	keys(m, "n")
	if string(m.draft) != d.dir+"/IMG_1.HEIC" || attachedName(m) != "" {
		t.Errorf("no: %q", string(m.draft))
	}
	m, s, _, c = heicShell(t, Options{}, 100, 30)
	c.why = "it took too long"
	uploadEnter(t, m, "/upload IMG_1.HEIC")
	step(m, settleTime)
	keys(m, "n")
	if string(m.draft) != "/upload IMG_1.HEIC" || noteText(m) != nothingSent || len(s.posts) != 0 {
		t.Errorf("no: %q %q", string(m.draft), noteText(m))
	}
	uploadEnter(t, m, "/upload IMG_1.HEIC")
	answerY(m)
	if len(s.posts) != 1 || postFile(s.posts[0]).Name != "IMG_1.HEIC" || postFile(s.posts[0]).Type != "image/heic" {
		t.Errorf("y: %+v", s.posts)
	}
	// N105: a .heif goes with its own type.
	m, s, d, c = heicShell(t, Options{}, 100, 30)
	c.why = "it took too long"
	d.put(t, "b.heif", heicBytes)
	uploadEnter(t, m, "/upload b.heif")
	answerY(m)
	if len(s.posts) != 1 || postFile(s.posts[0]).Name != "b.heif" || postFile(s.posts[0]).Type != "image/heif" {
		t.Errorf("heif: %+v, bar %q", s.posts, noteText(m))
	}
	dk := newDisk(t)
	rm, _, _ := readingShell(t, Options{Files: dk.files()}, 100, 30)
	feed(rm, uploadServer(nil))
	c = heicOn(t, rm, dk)
	c.why = "it took too long"
	pasteIn(t, rm, dk.dir+"/IMG_1.HEIC")
	answerY(rm)
	keys(rm, "enter")
	if want := "join #Lab and send IMG_1.HEIC (33 B)? y/N"; askedText(rm) != want {
		t.Errorf("asked %q", askedText(rm))
	}
	// A converted one says so there too.
	rm, _, _ = readingShell(t, Options{Files: dk.files()}, 100, 30)
	feed(rm, uploadServer(nil))
	heicOn(t, rm, dk)
	pasteIn(t, rm, dk.dir+"/IMG_1.HEIC")
	keys(rm, "enter")
	if want := "join #Lab and send IMG_1.jpg (from HEIC, 2.4 MB)? y/N"; askedText(rm) != want {
		t.Errorf("asked %q", askedText(rm))
	}
}

// C21 (B15): limits that don't take the photo as it is are not asked about;
// a JPEG over them, and limits that change later, are refused as before.
func TestHEICLimits(t *testing.T) {
	const why = "it took too long"
	const want = "can't convert IMG_1.HEIC: " + why + "; the server doesn't take it as it is"
	for name, limits := range map[string]map[string]int64{
		"type": {"image": 10_000_000, "image/jpeg": 10_000_000},
		"size": {"*": 20, "image": 20, "image/heic": 20},
	} {
		m, s, d, c := heicShell(t, Options{}, 200, 30)
		c.why = why
		feed(m, uploadServer(limits))
		pasteIn(t, m, d.dir+"/IMG_1.HEIC")
		if m.confirm != nil || noteText(m) != want || string(m.draft) != d.dir+"/IMG_1.HEIC" || attachedName(m) != "" {
			t.Errorf("%s paste: asked %q, bar %q, draft %q", name, askedText(m), noteText(m), string(m.draft))
		}
		m.clearText()
		uploadEnter(t, m, "/upload IMG_1.HEIC")
		if m.confirm != nil || m.look != nil || noteText(m) != want || len(s.posts) != 0 {
			t.Errorf("%s upload: asked %q, bar %q", name, askedText(m), noteText(m))
		}
	}
	// The JPEG over the limit.
	m, _, d, _ := heicShell(t, Options{}, 200, 30)
	feed(m, uploadServer(map[string]int64{"*": 1000, "image": 1000, "image/jpeg": 1000}))
	uploadEnter(t, m, "/upload IMG_1.HEIC")
	if got := noteText(m); !strings.HasPrefix(got, "IMG_1.jpg is too large for the server") {
		t.Errorf("JPEG: %q", got)
	}
	pasteIn(t, m, d.dir+"/IMG_1.HEIC")
	if got := noteText(m); !strings.HasPrefix(got, "IMG_1.jpg is too large for the server") {
		t.Errorf("JPEG pasted: %q", got)
	}
	// Limits that change with the question open, or the file attached.
	small := map[string]int64{"*": 1, "image": 1, "image/heic": 1, "image/jpeg": 1}
	m, s, _, c := heicShell(t, Options{}, 200, 30)
	c.why = why
	uploadEnter(t, m, "/upload IMG_1.HEIC")
	feed(m, uploadServer(small))
	answerY(m)
	if got := noteText(m); !strings.HasPrefix(got, "IMG_1.HEIC is too large for the server") || len(s.posts) != 0 {
		t.Errorf("at y: %q", got)
	}
	m, s, d, _ = heicShell(t, Options{}, 200, 30)
	pasteIn(t, m, d.dir+"/IMG_1.HEIC")
	feed(m, uploadServer(small))
	keys(m, "enter")
	if got := noteText(m); !strings.HasPrefix(got, "IMG_1.jpg is too large for the server") || len(s.posts) != 0 {
		t.Errorf("at Enter: %q", got)
	}
}

// C22 (B4, B8, B16): every end of a look stops its conversion, and a result
// after it is closed.
func TestHEICLookEnds(t *testing.T) {
	ops := roomRef{0, "ops"}
	paste := []struct {
		name string
		end  func(m *Shell, d *disk)
	}{
		{"Backspace", func(m *Shell, _ *disk) { keys(m, "backspace") }},
		{"Ctrl+H", func(m *Shell, _ *disk) { keys(m, "ctrl+h") }},
		{"Ctrl+Z", func(m *Shell, _ *disk) { keys(m, "ctrl+z") }},
		{"another room", func(m *Shell, _ *disk) { m.goTo(ops); feed(m, noticeTick{}) }},
		{"another user", func(m *Shell, _ *disk) {
			feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "eve"}}})
		}},
	}
	upload := []struct {
		name string
		end  func(m *Shell, d *disk)
	}{
		{"the line", func(m *Shell, _ *disk) { keys(m, "x") }},
		{"the room", func(m *Shell, _ *disk) { m.goTo(ops); feed(m, noticeTick{}) }},
		{"a new look", func(m *Shell, d *disk) {
			m.draft = []rune("/upload a.png")
			m.setPos(len(m.draft))
			m.comp.closed = true
			m.look.text = "" // the line is another one
			m.startLook(&uploadLook{ref: m.cur, text: string(m.draft), typed: "a.png"})
		}},
	}
	try := []struct {
		name string
		end  func(m *Shell, d *disk)
	}{
		{"the room left", func(m *Shell, _ *disk) { m.goTo(ops); feed(m, noticeTick{}) }},
		{"the input", func(m *Shell, _ *disk) { m.toInput(); feed(m, noticeTick{}) }},
		{"the row gone", func(m *Shell, _ *disk) { m.dropRow(m.failed[0]); feed(m, noticeTick{}) }},
		{"a new look", func(m *Shell, _ *disk) {
			m.startLook(&uploadLook{ref: m.cur, typed: "a.png", try: m.failed[0], view: m.cur})
		}},
	}
	run := func(kind, name string, end func(*Shell, *disk)) {
		t.Run(kind+" "+name, func(t *testing.T) {
			m, s, d, c := heicShell(t, Options{}, 100, 30)
			if kind == "try" {
				uploadEnter(t, m, "/upload IMG_1.HEIC")
				answerY(m)
				feed(m, endedWrite(1, s.posts[0].RoomID, "lars", errFull, true))
			}
			c.hold = make(chan struct{})
			results := make(chan tea.Msg, 4)
			var launch func(tea.Cmd)
			launch = func(cmd tea.Cmd) {
				if cmd == nil {
					return
				}
				go func() {
					switch msg := cmd().(type) {
					case tea.BatchMsg:
						for _, c := range msg {
							launch(c)
						}
					case attachLookedMsg, uploadLookedMsg:
						results <- msg
					}
				}()
			}
			switch kind {
			case "paste":
				launch(feed(m, tea.PasteMsg{Content: d.dir + "/IMG_1.HEIC"}))
			case "upload":
				m.draft = []rune("/upload IMG_1.HEIC")
				m.setPos(len(m.draft))
				m.comp.closed = true
				launch(keys(m, "enter"))
			case "try":
				openMenu(t, m)
				launch(chooseTry(m))
			}
			before := c.count()
			for n := 0; c.count() == before && kind != "try" && n < 5000 || kind == "try" && c.count() < 2 && n < 5000; n++ {
				time.Sleep(time.Millisecond)
			}
			step(m, 2*time.Second)
			end(m, d)
			select {
			case err := <-c.ended:
				if !errors.Is(err, context.Canceled) {
					t.Error(err)
				}
			case <-time.After(10 * time.Second):
				t.Fatalf("not stopped: bar %q", noteText(m))
			}
			select {
			case msg := <-results:
				m.Update(msg)
			case <-time.After(10 * time.Second):
				t.Fatal("no result")
			}
			for n := 0; n < 5000; n++ {
				if _, err := c.late.Stat(); errors.Is(err, os.ErrClosed) {
					break
				}
				time.Sleep(time.Millisecond)
			}
			if _, err := c.late.Stat(); !errors.Is(err, os.ErrClosed) {
				t.Error("the JPEG is open")
			}
			if attachedName(m) != "" || m.confirm != nil {
				t.Errorf("attached %q, asked %q", attachedName(m), askedText(m))
			}
		})
	}
	for _, e := range paste {
		run("paste", e.name, e.end)
	}
	for _, e := range upload {
		run("upload", e.name, e.end)
	}
	for _, e := range try {
		run("try", e.name, e.end)
	}
}

// B14, B15: what stopped a held upload is said, also where the server's new
// limits don't take the photo as it is either; the limits' own words come
// only where they stopped it.
func TestHEICHeldStops(t *testing.T) {
	for _, other := range []bool{false, true} {
		m, s, _, c := heicShell(t, Options{}, 200, 30)
		c.why = "it took too long"
		m.draft = []rune("/upload IMG_1.HEIC")
		m.setPos(len(m.draft))
		m.comp.closed = true
		cmd := keys(m, "enter")
		m.push(modeHelp)
		lookDone(t, m, cmd)
		if m.look == nil || m.look.file == nil {
			t.Fatal("not held")
		}
		want := "can't convert IMG_1.HEIC: it took too long; the server doesn't take it as it is"
		if other {
			want = "nothing sent: you are signed in as another account now"
			m.look.writer = writer{server: "eve", view: "eve"}
		}
		feed(m, uploadServer(map[string]int64{"image/jpeg": 10_000_000}))
		m.pop()
		feed(m, noticeTick{})
		if noteText(m) != want || m.look != nil || m.confirm != nil || len(s.posts) != 0 {
			t.Errorf("%v: bar %q, asked %q", other, noteText(m), askedText(m))
		}
	}
}

// C22 (B16): a look that ends while its file is opened converts nothing: the
// conversion is told so from its start, and the file is closed.
func TestHEICEndsInOpen(t *testing.T) {
	m, _, d, _ := heicShell(t, Options{}, 100, 30)
	opening, free := make(chan struct{}), make(chan struct{})
	open := m.opts.Files.Open
	m.opts.Files.Open = func(p string) (*sendfile.File, error) {
		close(opening)
		<-free
		return open(p)
	}
	var over error
	m.opts.Files.Convert = func(ctx context.Context, f *sendfile.File) *sendfile.File {
		over = ctx.Err()
		return f // as Converter.Convert does then (TestConvertNeverStarts)
	}
	cmd := feed(m, tea.PasteMsg{Content: d.dir + "/IMG_1.HEIC"})
	go func() {
		<-opening
		keys(m, "backspace") // the test's own goroutine waits in attachMsg
		close(free)
	}()
	m.Update(attachMsg(t, cmd))
	if !errors.Is(over, context.Canceled) || m.attach != nil || attachedName(m) != "" || m.confirm != nil {
		t.Errorf("ctx %v, attached %q", over, attachedName(m))
	}
	d.closed(t, 0)
}

// C22 (the table): while a photo is converted, typing goes on beside a
// paste, another paste waits (M4.2b5, B5), and a held result opens /upload's question
// at Enter but not a paste's.
func TestHEICCells(t *testing.T) {
	m, s, d, c := heicShell(t, Options{}, 100, 30)
	c.hold = make(chan struct{})
	feed(m, tea.PasteMsg{Content: d.dir + "/IMG_1.HEIC"})
	keys(m, "h", "i")
	feed(m, tea.PasteMsg{Content: d.dir + "/shot.png"})
	if string(m.draft) != "hi" || m.attach == nil || len(m.queued) != 1 || len(s.posts) != 0 {
		t.Errorf("draft %q, waiting %d", string(m.draft), len(m.queued))
	}
	m.queued = nil
	m.endAttach()
	// Held under an open list, Enter still says converting.
	m, s, d, _ = heicShell(t, Options{}, 100, 30)
	cmd := feed(m, tea.PasteMsg{Content: d.dir + "/IMG_1.HEIC"})
	msg := attachMsg(t, cmd)
	m.push(modeHelp)
	m.Update(msg)
	if !m.attach.done {
		t.Fatal("not held")
	}
	m.pop()
	m.draft, m.comp.closed = []rune("hi"), true
	m.setPos(2)
	m.sendDraft()
	if noteText(m) != "converting IMG_1.HEIC…" || len(s.posts) != 0 {
		t.Errorf("held: %q", noteText(m))
	}
}

// C23 (B17): `Try again` and `e` convert again from the photo's path, and
// Ctrl+Z puts that path in the text.
func TestHEICAgain(t *testing.T) {
	m, _, d, c := heicShell(t, Options{}, 100, 30)
	pasteIn(t, m, d.dir+"/IMG_1.HEIC")
	keys(m, "ctrl+z")
	if string(m.draft) != d.dir+"/IMG_1.HEIC" || attachedName(m) != "" {
		t.Errorf("Ctrl+Z: %q", string(m.draft))
	}
	m.clearText()
	pasteIn(t, m, d.dir+"/IMG_1.HEIC")
	keys(m, "enter")
	feed(m, uploadEnds(nil, client.UploadEnd{Upload: client.Upload{Key: 1, Name: "IMG_1.jpg", RoomID: "general"}, Err: errors.New("boom")}))
	before := c.count()
	tryAsk(t, m)
	if c.count() != before+1 || !slices.Contains(d.asked, d.dir+"/IMG_1.HEIC") || !strings.Contains(askedText(m), "from HEIC") {
		t.Errorf("try: %d, asked %q, %q", c.count(), d.asked, askedText(m))
	}
	// `e` on an unsent message.
	var s *outbox
	m, s, d = attachUnsent(t, "cap", client.Queued)
	c = heicOn(t, m, d)
	m.uploadNotes[replyCopyKey{0, 1}].pasted = d.dir + "/IMG_1.HEIC"
	keys(m, "esc", "esc", "up")
	cmd := keys(m, "e")
	if m.attach == nil {
		t.Fatalf("no look: %q, %d", noteText(m), len(s.discards))
	}
	m.Update(attachMsg(t, cmd))
	if c.count() != 1 || attachedName(m) != "IMG_1.jpg" {
		t.Errorf("e: %d %q %q", c.count(), attachedName(m), noteText(m))
	}
}

// C24 (B9 to B12, S-M11): a hostile name and target are drawn safely.
func TestHEICHostile(t *testing.T) {
	screens := func(bad string) []string {
		var out []string
		for _, why := range []string{"", "it took too long"} {
			for _, kind := range []string{"paste", "link", "upload", "words"} {
				m, _, d, c := heicShell(t, Options{}, 200, 30)
				c.why = why
				name := bad + "MARK.heic"
				m.opts.Files.Open = func(string) (*sendfile.File, error) {
					f, err := os.Open(filepath.Join(d.dir, "IMG_1.HEIC"))
					if err != nil {
						return nil, err
					}
					return &sendfile.File{File: f, Size: 3, Name: name, RealPath: "/real/" + bad + "PATH", Link: kind == "link", HEIC: true}, nil
				}
				draw := func(want string) {
					t.Helper()
					got := screen(m)
					if !strings.Contains(ansi.Strip(got), want) {
						t.Errorf("%s %q: %q not on screen:\n%s", kind, why, want, ansi.Strip(got))
					}
					out = append(out, got)
				}
				mark := "MARK.jpg"
				if why != "" {
					mark = "MARK.heic"
				}
				switch kind {
				case "upload":
					uploadEnter(t, m, "/upload x.heic")
					draw("PATH")
				case "words":
					path := "/x/" + strings.ReplaceAll(bad, "/", "") + "LOOK.heic"
					m.startAttach([]string{path}, path, false, "")
					draw("LOOK.heic…")
					m.endAttach()
				case "link":
					pasteIn(t, m, "/x/y")
					draw("PATH")
				default:
					pasteIn(t, m, "/x/y")
					draw(mark)
				}
			}
		}
		return out
	}
	plain, hard := screens(""), screens(hostile.All)
	for i := range hard {
		hostile.Check(t, "screen", hard[i], hostile.Styles(plain[i]))
	}
}
