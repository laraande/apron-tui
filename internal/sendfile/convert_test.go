package sendfile

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// A HEIC photo made a JPEG (slice M4.2b4, docs/briefs/M4.2b4.md).

// ftyp is the start of a file that names the brands, the first the major one.
func ftyp(brands ...string) string {
	b := "\x00\x00\x00" + string(rune(8+4*(len(brands)+1))) + "ftyp" + brands[0] + "\x00\x00\x00\x00"
	return b + strings.Join(brands[1:], "")
}

// fake is a Converter whose tool is the stand-in in dir ctl.
type fake struct {
	*Converter
	ctl, tmp string
	env      map[string]string
}

// standInAt makes the stand-in the tool name in folder dir.
func standInAt(t *testing.T, dir, name string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(self, filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
}

func newFake(t *testing.T, goos string) *fake {
	t.Helper()
	f := &fake{ctl: t.TempDir(), tmp: t.TempDir()}
	f.env = map[string]string{"PATH": f.ctl, "HOME": "/home/ada"}
	f.Converter = NewConverter(ConvertEnv{GOOS: goos, Getenv: func(k string) string { return f.env[k] }})
	f.tempDir = f.tmp
	f.sips = filepath.Join(f.ctl, "sips")
	name := "heif-dec"
	if goos == "darwin" {
		name = "sips"
	}
	standInAt(t, f.ctl, name)
	f.put(t, "out.jpg", jpegBytes(t, 8, 6))
	t.Cleanup(f.Close)
	return f
}

func (f *fake) put(t *testing.T, name string, b []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.ctl, name), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (f *fake) mode(t *testing.T, mode string) { f.put(t, "mode", []byte(mode)) }

func (f *fake) read(name string) string {
	b, _ := os.ReadFile(filepath.Join(f.ctl, name))
	return string(b)
}

// gone reports that no folder of a conversion is left.
func (f *fake) gone(t *testing.T) {
	t.Helper()
	until(t, "the folder to go", func() bool {
		e, err := os.ReadDir(f.tmp)
		return err == nil && len(e) == 0
	})
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); !ok(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("no end of the wait for %s", what)
		}
	}
}

func jpegBytes(t testing.TB, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(30 * x), uint8(40 * y), 90, 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// heicFile is the HEIC name, with content after its first bytes, as Open
// gives it.
func heicFile(t *testing.T, name, content string) *File {
	t.Helper()
	d := t.TempDir()
	path := filepath.Join(d, name)
	if err := os.WriteFile(path, []byte(ftyp("heic")+content), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := Open(path, Env{Own: []string{filepath.Join(d, "config")}})
	if err != nil {
		t.Fatal(err)
	}
	if !f.HEIC {
		t.Fatalf("%s is no HEIC", name)
	}
	t.Cleanup(func() { _ = f.File.Close() })
	return f
}

// C1 (B1): the names and first bytes that count.
func TestHEICHead(t *testing.T) {
	for _, tc := range []struct {
		name, content string
		want          bool
	}{
		{"a.heic", ftyp("heic"), true},
		{"a.HEIC", ftyp("heix", "mif1"), true},
		{"a.HeIf", ftyp("mif1", "heic"), true},
		{"a.heif", ftyp("heim"), true},
		{"a.heic", ftyp("msf1", "mif1", "heis"), true},
		{"a.heic", ftyp("avif", "mif1", "miaf"), false},
		{"a.heic", ftyp("mif1"), false},
		{"a.heic", "\xff\xd8\xff\xe0 a JPEG named as a HEIC", false},
		{"a.heic", "\x00\x00\x00\x18ftyp", false},
		{"a.heic", "", false},
		{"a.jpg", ftyp("heic"), false},
		{"heic", ftyp("heic"), false},
		// Past the box, or past the first 64 bytes, is no brand of it.
		{"a.heic", ftyp("mif1") + "heic", false},
		{"a.heic", "\x00\x00\x00\x80ftypmif1\x00\x00\x00\x00" + strings.Repeat("mif1", 12) + "heic", false},
		{"a.heic", "\x00\x00\x00\x80ftypmif1\x00\x00\x00\x00" + strings.Repeat("mif1", 11) + "heic", true},
		// The minor version is no brand.
		{"a.heic", "\x00\x00\x00\x10ftypmif1heic", false},
		{"a.heic", "\x00\x00\x00\x00ftypmif1\x00\x00\x00\x00heic", true},
		{"a.heic", "\x00\x00\x00\x01ftypheic", false},
	} {
		if got := isHEIC(strings.NewReader(tc.content), tc.name); got != tc.want {
			t.Errorf("%s %q: %v", tc.name, tc.content, got)
		}
	}
	if got := ContentType("a.HEIF"); got != "image/heif" {
		t.Errorf("heif is %q", got)
	}
}

// C2: any bytes are judged without a panic.
func FuzzHEICHead(f *testing.F) {
	f.Add([]byte(ftyp("mif1", "heic")))
	f.Add([]byte("\x00\x00\x00\x02ftypheic"))
	f.Add([]byte("\xff\xff\xff\xffftyp"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if heicHead(b) && (len(b) < 12 || string(b[4:8]) != "ftyp") {
			t.Errorf("%q", b)
		}
	})
}

// C3 (B2): macOS runs sips at its path whatever PATH says; Linux prefers
// heif-dec, takes heif-convert, and passes over a relative or empty entry.
func TestConvertTool(t *testing.T) {
	if c := NewConverter(ConvertEnv{GOOS: "darwin", Getenv: os.Getenv}); c.sips != "/usr/bin/sips" {
		t.Errorf("sips is %q", c.sips)
	}
	f := newFake(t, "darwin")
	f.env["PATH"] = t.TempDir()
	standInAt(t, f.env["PATH"], "sips")
	if name, path, _ := f.tool(); name != "sips" || path != f.sips {
		t.Errorf("%q %q", name, path)
	}
	f.sips = filepath.Join(f.ctl, "no-sips")
	if _, _, why := f.tool(); why != "sips is missing" {
		t.Errorf("why %q", why)
	}

	l := newFake(t, "linux")
	_ = os.Remove(filepath.Join(l.ctl, "heif-dec"))
	first, second := t.TempDir(), t.TempDir()
	l.env["PATH"] = first + ":" + second
	if _, _, why := l.tool(); why != "heif-convert is not installed" {
		t.Errorf("why %q", why)
	}
	// Installed later, it is found.
	standInAt(t, first, "heif-convert")
	if name, _, _ := l.tool(); name != "heif-convert" {
		t.Errorf("%q", name)
	}
	standInAt(t, second, "heif-dec")
	if name, path, _ := l.tool(); name != "heif-dec" || path != filepath.Join(second, "heif-dec") {
		t.Errorf("%q %q", name, path)
	}
	t.Chdir(first)
	for _, path := range []string{"", ".", ":" + "." + ":", "relative"} {
		l.env["PATH"] = path
		if _, p, why := l.tool(); why == "" {
			t.Errorf("PATH %q: ran %q", path, p)
		}
	}
	// What may not be run is passed over.
	if err := os.WriteFile(filepath.Join(second, "x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if runnable(filepath.Join(second, "x")) || runnable(second) {
		t.Error("runnable")
	}
}

// C5 (B3): fixed names, a 0700 folder as the working folder, the four
// variables alone, no input, and the file that was opened.
func TestConvertToolRuns(t *testing.T) {
	t.Setenv("APRON_TOKEN", "secret-token")
	for _, goos := range []string{"linux", "darwin"} {
		f := newFake(t, goos)
		photo := heicFile(t, "it's $(a) photo.heic", "1")
		path, err := fdPath(photo.File)
		if err != nil {
			t.Fatal(err)
		}
		// Another file at the path is not what is converted.
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(ftyp("heic")+"2"), 0o600); err != nil {
			t.Fatal(err)
		}
		g := f.Convert(context.Background(), photo)
		if g.Why != "" || !g.FromHEIC {
			t.Fatalf("%s: %+v", goos, g)
		}
		t.Cleanup(func() { _ = g.File.Close() })
		rec := f.read("record")
		args := "heif-dec\nargs photo.heic photo.jpg\n"
		if goos == "darwin" {
			args = "sips\nargs -s format jpeg photo.heic --out photo.jpg\n"
		}
		tmp, err := filepath.EvalSymlinks(f.tmp)
		if err != nil {
			t.Fatal(err)
		}
		_, env, _ := strings.Cut(rec, "\nenv ")
		vars := strings.Split(strings.TrimSuffix(env, "\n"), "\x00")
		_, dir, _ := strings.Cut(vars[len(vars)-1], "TMPDIR=")
		want := []string{"HOME=/home/ada", "LC_ALL=C", "PATH=" + f.ctl, "TMPDIR=" + dir}
		if !strings.HasPrefix(rec, "tool "+args) || !strings.Contains(rec, "\nmode 700\nstdin 0 <nil>\n") ||
			!slices.Equal(vars, want) || filepath.Dir(dir) != f.tmp ||
			!strings.Contains(rec, "\ncwd "+filepath.Join(tmp, filepath.Base(dir))+"\n") {
			t.Errorf("%s: record %q", goos, rec)
		}
		if got := f.read("starts"); got != "1" {
			t.Errorf("%s: converted %q", goos, got)
		}
		f.gone(t)
	}
}

// C6 (B3, S-M11): what the tool prints is kept to 64 KiB and never said,
// and one that prints without end ends at the time.
func TestConvertToolPrints(t *testing.T) {
	f := newFake(t, "linux")
	f.mode(t, "chatty")
	if g := f.Convert(context.Background(), heicFile(t, "a.heic", "1")); g.Why != "" {
		t.Errorf("why %q", g.Why)
	} else {
		_ = g.File.Close()
	}
	var says capped
	for range 100 {
		if n, err := says.Write(make([]byte, 1000)); n != 1000 || err != nil {
			t.Fatal(n, err)
		}
	}
	if len(says.b) != maxToolSays {
		t.Errorf("kept %d", len(says.b))
	}
	f.mode(t, "endless")
	f.timeout = 500 * time.Millisecond
	g := f.Convert(context.Background(), heicFile(t, "a.heic", "1"))
	if g.Why != "it took too long" {
		t.Errorf("why %q", g.Why)
	}
	f.gone(t)
}

// hung is a photo whose read never ends, until free is closed.
type hung struct{ free chan struct{} }

func (h hung) ReadAt([]byte, int64) (int, error) {
	<-h.free
	return 0, io.EOF
}

// C7 (B4): the time, the sizes, and a read that hangs.
func TestConvertLimits(t *testing.T) {
	t.Run("a tool past the time is killed with its child", func(t *testing.T) {
		f := newFake(t, "linux")
		f.mode(t, "sleep")
		over := make(chan time.Time)
		var given time.Duration
		f.after = func(d time.Duration) <-chan time.Time {
			given = d
			return over
		}
		got := make(chan *File)
		go func() { got <- f.Convert(context.Background(), heicFile(t, "a.heic", "1")) }()
		until(t, "the child", func() bool { return f.read("child") != "" })
		over <- time.Now()
		if g := <-got; g.Why != "it took too long" || g.File == nil || g.FromHEIC {
			t.Errorf("%+v", g)
		}
		if given != 30*time.Second {
			t.Errorf("given %v", given)
		}
		pid, err := strconv.Atoi(f.read("child"))
		if err != nil {
			t.Fatal(err)
		}
		until(t, "the child's end", func() bool { return syscall.Kill(pid, 0) != nil || zombie(pid) })
		f.gone(t)
	})
	t.Run("a photo over the limit starts none", func(t *testing.T) {
		f := newFake(t, "linux")
		f.maxPhoto = 20
		if g := f.Convert(context.Background(), heicFile(t, "a.heic", "123456789")); g.Why != "it is too large" || f.read("record") != "" {
			t.Errorf("why %q, ran %q", g.Why, f.read("record"))
		}
		// One that grew since it was opened.
		photo := heicFile(t, "b.heic", "123456789")
		photo.Size = 10
		if g := f.Convert(context.Background(), photo); g.Why != "it is too large" || f.read("record") != "" {
			t.Errorf("grown: why %q", g.Why)
		}
		f.gone(t)
	})
	t.Run("a JPEG over its limit fails", func(t *testing.T) {
		f := newFake(t, "linux")
		f.maxJPEG = 20
		if g := f.Convert(context.Background(), heicFile(t, "a.heic", "1")); g.Why != "it is too large" {
			t.Errorf("why %q", g.Why)
		}
		if maxPhoto != 100<<20 || maxJPEG != 256<<20 {
			t.Error("the limits")
		}
		f.gone(t)
	})
	t.Run("a read that hangs fails and holds up no other", func(t *testing.T) {
		f := newFake(t, "linux")
		h := hung{make(chan struct{})}
		defer close(h.free)
		// The first photo's read hangs, and its time is over then.
		var reads atomic.Int32
		over := make(chan time.Time, 1)
		f.after = func(time.Duration) <-chan time.Time { return over }
		f.source = func(p *os.File) io.ReaderAt {
			if reads.Add(1) > 1 {
				return p
			}
			over <- time.Now()
			return h
		}
		if g := f.Convert(context.Background(), heicFile(t, "a.heic", "1")); g.Why != "it took too long" {
			t.Errorf("why %q", g.Why)
		}
		f.gone(t)
		g := f.Convert(context.Background(), heicFile(t, "b.heic", "1"))
		if g.Why != "" {
			t.Fatalf("the next: %q", g.Why)
		}
		_ = g.File.Close()
	})
}

// C7, C22 (B4, B16): a look for the tool that hangs, as in a folder of PATH
// on a dead disk, ends at the time or with the look, and holds up no other.
func TestConvertToolLookHangs(t *testing.T) {
	for _, stop := range []bool{false, true} {
		t.Run(strconv.FormatBool(stop), func(t *testing.T) {
			f := newFake(t, "linux")
			free, looking := make(chan struct{}), make(chan struct{})
			defer close(free)
			getenv := f.Converter.env.Getenv
			var looks atomic.Int32
			f.Converter.env.Getenv = func(k string) string {
				if looks.Add(1) == 1 {
					close(looking)
					<-free
				}
				return getenv(k)
			}
			over := make(chan time.Time, 1)
			f.after = func(time.Duration) <-chan time.Time { return over }
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			got := make(chan *File, 1)
			photo := heicFile(t, "a.heic", "1")
			go func() { got <- f.Convert(ctx, photo) }()
			<-looking
			want := "it took too long"
			if stop {
				want = ""
				cancel()
			} else {
				over <- time.Now()
			}
			select {
			case g := <-got:
				if g.Why != want || g.FromHEIC {
					t.Errorf("%+v", g)
				}
			case <-time.After(20 * time.Second):
				t.Fatal("no end")
			}
			g := f.Convert(context.Background(), heicFile(t, "b.heic", "1"))
			if g.Why != "" || !g.FromHEIC {
				t.Fatalf("the next: %+v", g)
			}
			_ = g.File.Close()
			f.gone(t)
		})
	}
}

// zombie reports a process that has ended and waits for its parent's parent
// to collect it.
func zombie(pid int) bool {
	out, _ := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
	return strings.HasPrefix(strings.TrimSpace(string(out)), "Z")
}

func (f *fake) queued() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.queue)
}

// C7, C22 (B4, B16): one at a time, the first come first, each with its own
// time from its start; one that is stopped while it waits never starts.
func TestConvertOneAtATime(t *testing.T) {
	f := newFake(t, "linux")
	f.mode(t, "wait")
	started := make(chan struct{}, 8)
	f.after = func(time.Duration) <-chan time.Time {
		started <- struct{}{}
		return nil
	}
	got := map[string]chan *File{}
	stop := map[string]context.CancelFunc{}
	start := func(id string) {
		ctx, cancel := context.WithCancel(context.Background())
		got[id], stop[id] = make(chan *File, 1), cancel
		photo := heicFile(t, id+".heic", id)
		go func() { got[id] <- f.Convert(ctx, photo) }()
	}
	start("1")
	until(t, "the first", func() bool { return f.read("starts") == "1" })
	for i, id := range []string{"2", "3", "4"} {
		start(id)
		until(t, "the wait", func() bool { return f.queued() == i+1 })
	}
	stop["3"]()
	if g := <-got["3"]; g.Why != "" || g.FromHEIC {
		t.Errorf("stopped: %+v", g)
	}
	if len(started) != 1 || f.read("starts") != "1" {
		t.Errorf("%d started, %q", len(started), f.read("starts"))
	}
	f.put(t, "go1", nil)
	until(t, "the second", func() bool { return f.read("starts") == "12" })
	f.put(t, "go2", nil)
	until(t, "the fourth", func() bool { return f.read("starts") == "124" })
	f.put(t, "go3", nil)
	for _, id := range []string{"1", "2", "4"} {
		g := <-got[id]
		if !g.FromHEIC {
			t.Errorf("%s: %q", id, g.Why)
			continue
		}
		_ = g.File.Close()
	}
	if len(started) != 3 {
		t.Errorf("%d times given", len(started))
	}
	f.gone(t)
}

// C22 (B16): at the end of apron-tui a photo that waits for another one never
// starts, and neither does one whose look ended before its conversion.
func TestConvertNeverStarts(t *testing.T) {
	f := newFake(t, "linux")
	f.mode(t, "wait")
	first, second := heicFile(t, "1.heic", "1"), heicFile(t, "2.heic", "2")
	got := make(chan *File, 2)
	go func() { got <- f.Convert(context.Background(), first) }()
	until(t, "the first", func() bool { return f.read("starts") == "1" })
	go func() { got <- f.Convert(context.Background(), second) }()
	until(t, "the wait", func() bool { return f.queued() == 1 })
	f.Close()
	for range 2 {
		if g := <-got; g != first && g != second || g.Why != "" {
			t.Errorf("%+v", g)
		}
	}
	if f.read("starts") != "1" {
		t.Errorf("started %q", f.read("starts"))
	}
	f.gone(t)

	f = newFake(t, "linux")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	photo := heicFile(t, "a.heic", "1")
	if g := f.Convert(ctx, photo); g != photo || g.Why != "" || f.read("record") != "" {
		t.Errorf("%+v, ran %q", g, f.read("record"))
	}
}

// C22 (B16): the end of apron-tui waits 1 s for a conversion that does not
// end, once, however often Close is called (cmd calls it twice).
func TestConvertCloseWaitsOnce(t *testing.T) {
	f := newFake(t, "linux")
	f.calls.Add(1) // a conversion that hangs
	defer f.calls.Done()
	var waits []time.Duration
	f.after = func(d time.Duration) <-chan time.Time {
		waits = append(waits, d)
		over := make(chan time.Time, 1)
		over <- time.Now()
		return over
	}
	f.Close()
	f.Close()
	if !slices.Equal(waits, []time.Duration{time.Second}) {
		t.Errorf("waits %v", waits)
	}
}

// C10 (B6): the turn mark of sips' JPEG is kept, alone, and those of both of
// libheif's tools are dropped.
func TestConvertTurnMark(t *testing.T) {
	for _, tool := range []string{"sips", "heif-dec", "heif-convert"} {
		goos := "linux"
		if tool == "sips" {
			goos = "darwin"
		}
		f := newFake(t, goos)
		if tool == "heif-convert" {
			_ = os.Remove(filepath.Join(f.ctl, "heif-dec"))
			standInAt(t, f.ctl, tool)
		}
		f.put(t, "out.jpg", dirty(jpegBytes(t, 8, 6), 6))
		g := f.Convert(context.Background(), heicFile(t, "a.heic", "1"))
		if !g.FromHEIC {
			t.Fatalf("%s: %q", tool, g.Why)
		}
		b, err := io.ReadAll(g.File)
		_ = g.File.Close()
		if err != nil {
			t.Fatal(err)
		}
		if tool == "sips" {
			if bytes.Count(b, []byte("Exif")) != 1 || !bytes.Contains(b, turnMark(6)) {
				t.Errorf("sips: no mark alone")
			}
		} else if bytes.Contains(b, []byte("Exif")) {
			t.Errorf("%s: a mark", tool)
		}
	}
}

// C13, C22 (B8, B16): after success, each failure and each end the folder is
// gone, and the open JPEG still reads whole.
func TestConvertEnds(t *testing.T) {
	for _, tc := range []struct{ mode, tool, why string }{
		{"", "heif-dec", ""},
		{"fail", "heif-dec", "heif-dec could not read it"},
		{"fail", "sips", "sips could not read it"},
		{"unsupported", "heif-convert", "heif-convert has no HEIC support"},
		{"unsupported", "heif-dec", "heif-dec has no HEIC support"},
		{"no plugin", "heif-dec", "heif-dec has no HEIC support"},
		{"not built in", "heif-dec", "heif-dec has no HEIC support"},
		{"none", "heif-convert", "heif-convert could not read it"},
		{"link", "heif-dec", "heif-dec could not read it"},
		{"many", "heif-convert", ""}, // C12 (B7)
		{"linger", "heif-dec", ""},
	} {
		t.Run(tc.mode+" "+tc.tool, func(t *testing.T) {
			goos := "linux"
			if tc.tool == "sips" {
				goos = "darwin"
			}
			f := newFake(t, goos)
			if tc.tool == "heif-convert" {
				_ = os.Remove(filepath.Join(f.ctl, "heif-dec"))
				standInAt(t, f.ctl, tc.tool)
			}
			f.mode(t, tc.mode)
			photo := heicFile(t, "IMG_1.HEIC", "1")
			g := f.Convert(context.Background(), photo)
			if g.Why != tc.why || g.FromHEIC != (tc.why == "") {
				t.Fatalf("why %q, %+v", g.Why, g)
			}
			f.gone(t)
			b, err := io.ReadAll(io.NewSectionReader(g.File, 0, 1<<20))
			if err != nil {
				t.Fatal(err)
			}
			if tc.why != "" {
				if g.Name != "IMG_1.HEIC" || !strings.HasSuffix(string(b), "1") {
					t.Errorf("the photo: %q %q", g.Name, b)
				}
				return
			}
			defer g.File.Close()
			if _, err := photo.File.Stat(); err == nil {
				t.Error("the photo is open")
			}
			if g.Name != "IMG_1.jpg" || !g.Picture || int64(len(b)) != g.Size {
				t.Errorf("%+v, %d bytes", g, len(b))
			}
			if _, err := jpeg.Decode(bytes.NewReader(b)); err != nil {
				t.Error(err)
			}
		})
	}
	t.Run("no folder", func(t *testing.T) {
		f := newFake(t, "linux")
		f.tempDir = filepath.Join(f.tmp, "none")
		if g := f.Convert(context.Background(), heicFile(t, "a.heic", "1")); g.Why != "no private copy could be made" {
			t.Errorf("why %q", g.Why)
		}
	})
	t.Run("no copy", func(t *testing.T) {
		f := newFake(t, "linux")
		photo := heicFile(t, "a.heic", "1")
		_ = photo.File.Close()
		if g := f.Convert(context.Background(), photo); g.Why != "no private copy could be made" {
			t.Errorf("why %q", g.Why)
		}
		f.gone(t)
	})
	t.Run("no HEIC", func(t *testing.T) {
		f := newFake(t, "linux")
		in := &File{Name: "a.png"}
		if g := f.Convert(context.Background(), in); g != in {
			t.Errorf("%+v", g)
		}
	})
}

// C13 (B8): the names.
func TestConvertNames(t *testing.T) {
	for in, want := range map[string]string{
		"IMG_1.HEIC": "IMG_1.jpg", "a.b.heif": "a.b.jpg", ".heic": "image.jpg",
	} {
		if got := jpegName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// C22 (B16): a stop in the copy, the tool and the cleaning gives no JPEG and
// leaves no folder, also where the end of the program stops it, within 1 s.
func TestConvertStopped(t *testing.T) {
	for _, stage := range []string{"copy", "tool", "clean"} {
		for _, quit := range []bool{false, true} {
			t.Run(stage+" "+strconv.FormatBool(quit), func(t *testing.T) {
				f := newFake(t, "linux")
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				h := hung{make(chan struct{})}
				defer close(h.free)
				reached := make(chan struct{})
				switch stage {
				case "copy":
					f.source = func(*os.File) io.ReaderAt {
						close(reached)
						return h
					}
				case "tool":
					f.mode(t, "sleep")
					go func() {
						for f.read("child") == "" {
							time.Sleep(time.Millisecond)
						}
						close(reached)
					}()
				case "clean":
					f.beforeClean = func() {
						close(reached)
						<-h.free
					}
				}
				got := make(chan *File, 1)
				photo := heicFile(t, "a.heic", "1")
				go func() { got <- f.Convert(ctx, photo) }()
				<-reached
				start := time.Now()
				if quit {
					f.Close()
					if d := time.Since(start); d > 5*time.Second {
						t.Errorf("held %v", d)
					}
					// Past the end nothing is converted.
					if g := f.Convert(context.Background(), photo); g != photo {
						t.Errorf("after the end: %+v", g)
					}
				} else {
					cancel()
				}
				g := <-got
				if g != photo || g.Why != "" {
					t.Errorf("%+v", g)
				}
				f.gone(t)
			})
		}
	}
}

// C11 (B5, B6): the real sips, with a HEIC it makes itself from a JPEG that
// says where it was taken.
func TestConvertSips(t *testing.T) {
	if !runnable("/usr/bin/sips") {
		t.Skip("no sips")
	}
	dir := t.TempDir()
	var p bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 64, 48))
	for i := range img.Pix {
		img.Pix[i] = uint8(i)
	}
	if err := png.Encode(&p, img); err != nil {
		t.Fatal(err)
	}
	var j bytes.Buffer
	if err := jpeg.Encode(&j, img, nil); err != nil {
		t.Fatal(err)
	}
	src := slices.Concat(j.Bytes()[:2], segment(0xe1, located(6)), j.Bytes()[2:])
	if err := os.WriteFile(filepath.Join(dir, "in.jpg"), src, 0o600); err != nil {
		t.Fatal(err)
	}
	heic := filepath.Join(dir, "IMG_1.heic")
	if out, err := exec.Command("/usr/bin/sips", "-s", "format", "heic", filepath.Join(dir, "in.jpg"), "--out", heic).CombinedOutput(); err != nil {
		t.Skipf("sips makes no HEIC here: %v: %s", err, out)
	}
	made, err := os.ReadFile(heic)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(made, []byte("HCcamera")) {
		t.Fatal("the HEIC lost the details: the test shows nothing")
	}
	f, err := Open(heic, Env{Own: []string{filepath.Join(dir, "config")}})
	if err != nil {
		t.Fatal(err)
	}
	c := NewConverter(ConvertEnv{GOOS: "darwin", Getenv: os.Getenv})
	defer c.Close()
	g := c.Convert(context.Background(), f)
	if g.Why != "" || !g.FromHEIC {
		t.Fatalf("why %q", g.Why)
	}
	defer g.File.Close()
	b, err := io.ReadAll(io.NewSectionReader(g.File, 0, g.Size))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"HCcamera", "2001:02:03", "HCplace"} {
		if bytes.Contains(b, []byte(s)) {
			t.Errorf("%q is in the JPEG", s)
		}
	}
	if _, err := jpeg.Decode(bytes.NewReader(b)); err != nil {
		t.Error(err)
	}
	if !bytes.Contains(b, turnMark(6)) {
		t.Errorf("no turn mark: %d bytes", len(b))
	}
}
