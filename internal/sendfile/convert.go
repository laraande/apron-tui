package sendfile

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/laraande/apron-tui/internal/safeopen"
)

// A HEIC photo made a JPEG (docs/DESIGN.md §8.7, "Sending a file" and
// "Attaching a file"; slice M4.2b4, docs/briefs/M4.2b4.md). The tool is the
// machine's own, runs on a copy of the open file in a folder of its own, and
// only the cleaned JPEG is kept, open, with nothing left on the disk.

// The limits of a conversion (B4).
const (
	// convertTime is what a conversion has, from the look for the tool to
	// the cleaned JPEG.
	convertTime = 30 * time.Second
	// maxPhoto is the largest photo converted.
	maxPhoto = 100 << 20
	// maxJPEG is the largest JPEG taken from the tool.
	maxJPEG = 256 << 20
	// maxToolSays is the most kept of what a tool prints (B3): never shown.
	maxToolSays = 64 << 10
	// stopGrace is what a stopped conversion has to remove its folder
	// before that is done for it.
	stopGrace = 500 * time.Millisecond
	// closeWait is the most the program's end waits (B16).
	closeWait = time.Second
)

// The reasons a photo is not converted (B11); the tool's name stands before
// some of them.
const (
	whyNotInstalled = " is not installed"
	whyNoHEIC       = " has no HEIC support"
	whyMissing      = " is missing"
	whyNotRead      = " could not read it"
	whyTooLong      = "it took too long"
	whyTooLarge     = "it is too large"
	whyNoCopy       = "no private copy could be made"
)

// noDecoder is what libheif's tools print where there is no HEVC decoder
// (B11), as libheif/error.cc has it: the first up to 1.17, the others since
// 1.18 and 1.19.
var noDecoder = []string{
	"Unsupported codec",
	"No decoding plugin installed for this compression format",
	"Support for this compression format has not been built in",
}

// The names in the folder, fixed (B3). libheif numbers its output where the
// file holds several pictures (B7).
const (
	inName    = "photo.heic"
	outName   = "photo.jpg"
	firstName = "photo-1.jpg"
	cleanName = "clean.jpg"
)

// ConvertEnv is what a Converter is told of the machine.
type ConvertEnv struct {
	GOOS   string // as runtime.GOOS: "darwin" runs sips, another libheif
	Getenv func(string) string
}

// Converter makes JPEGs of HEIC photos, one at a time, the first come first
// (B4). The other fields are what a test changes.
type Converter struct {
	env      ConvertEnv
	sips     string // the one path of macOS's tool (B2)
	tempDir  string // "": the system's
	timeout  time.Duration
	after    func(time.Duration) <-chan time.Time
	maxPhoto int64
	maxJPEG  int64
	source   func(*os.File) io.ReaderAt // the photo as it is copied
	// beforeClean runs before the tool's JPEG is cleaned; nil: nothing.
	beforeClean func()

	root  context.Context // ends with the program
	stop  context.CancelFunc
	mu    sync.Mutex
	ended bool
	busy  bool
	queue []chan struct{}
	calls sync.WaitGroup
	wait  sync.Once // Close's
}

// NewConverter is a Converter for the machine env tells of.
func NewConverter(env ConvertEnv) *Converter {
	c := &Converter{env: env, sips: "/usr/bin/sips", timeout: convertTime, after: time.After,
		maxPhoto: maxPhoto, maxJPEG: maxJPEG, source: func(f *os.File) io.ReaderAt { return f }}
	c.root, c.stop = context.WithCancel(context.Background())
	return c
}

// Close stops every conversion, and waits for their folders to go, 1 s at
// most, however often it is called (B16).
func (c *Converter) Close() {
	c.mu.Lock()
	c.ended = true
	c.mu.Unlock()
	c.stop()
	c.wait.Do(func() {
		done := make(chan struct{})
		go func() {
			c.calls.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-c.after(closeWait):
		}
	})
}

// converted is how a conversion ended: the open JPEG, or why there is none.
type converted struct {
	file *os.File
	size int64
	why  string
}

// Convert gives, for a HEIC f, the JPEG made of it, open, with nothing left
// on the disk, and closes f (B8); or f with Why set, still open. Any other f
// comes back as it is, and so does one whose conversion ctx or Close ended:
// the caller has no use for that and closes it. It blocks, for the 30 s of
// its own and those of the conversions before it.
func (c *Converter) Convert(ctx context.Context, f *File) *File {
	if !f.HEIC {
		return f
	}
	c.mu.Lock()
	if c.ended {
		c.mu.Unlock()
		return f
	}
	c.calls.Add(1)
	c.mu.Unlock()
	defer c.calls.Done()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(c.root, cancel)()
	if ctx.Err() != nil {
		return f
	}
	failed := func(why string) *File {
		g := *f
		g.Why = why
		return &g
	}
	if f.Size > c.maxPhoto {
		return failed(whyTooLarge)
	}
	if !c.take(ctx) {
		return f
	}
	// B4: the next one starts once this folder is gone, or at this one's
	// 30 s.
	release := sync.OnceFunc(c.give)
	res := c.run(ctx, cancel, release, f.File)
	release()
	switch {
	case res.why == whyTooLong:
		return failed(res.why)
	case ctx.Err() != nil: // B16: a tool that ends as it is killed counts as killed
		if res.file != nil {
			_ = res.file.Close()
		}
		return f
	case res.why != "":
		return failed(res.why)
	}
	_ = f.File.Close()
	return &File{File: res.file, Size: res.size, Name: jpegName(f.Name), RealPath: f.RealPath, Link: f.Link,
		Picture: true, FromHEIC: true}
}

// jpegName is the name of the JPEG made of the photo name (B8).
func jpegName(name string) string {
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	if stem == "" {
		stem = "image"
	}
	return stem + ".jpg"
}

// take waits for the turn to convert, in the order of the calls; false: ctx
// ended first.
func (c *Converter) take(ctx context.Context) bool {
	c.mu.Lock()
	if !c.busy {
		c.busy = true
		c.mu.Unlock()
		return true
	}
	turn := make(chan struct{})
	c.queue = append(c.queue, turn)
	c.mu.Unlock()
	select {
	case <-turn:
	case <-ctx.Done():
		c.mu.Lock()
		for i, q := range c.queue {
			if q == turn {
				c.queue = append(c.queue[:i], c.queue[i+1:]...)
				c.mu.Unlock()
				return false
			}
		}
		c.mu.Unlock() // the turn came too
	}
	if ctx.Err() != nil {
		c.give()
		return false
	}
	return true
}

// give passes the turn to the next one.
func (c *Converter) give() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.queue) == 0 {
		c.busy = false
		return
	}
	close(c.queue[0])
	c.queue = c.queue[1:]
}

// tool is the machine's converter, looked for at each conversion (B2); why
// says that there is none.
func (c *Converter) tool() (name, path, why string) {
	if c.env.GOOS == "darwin" {
		if !runnable(c.sips) {
			return "", "", "sips" + whyMissing
		}
		return "sips", c.sips, ""
	}
	for _, name := range []string{"heif-dec", "heif-convert"} {
		for _, dir := range filepath.SplitList(c.env.Getenv("PATH")) {
			if p := filepath.Join(dir, name); filepath.IsAbs(dir) && runnable(p) {
				return name, p, ""
			}
		}
	}
	return "", "", "heif-convert" + whyNotInstalled
}

// runnable reports a regular file that may be run.
func runnable(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0
}

// run converts photo in a new folder, within the time of a conversion. The
// work is apart, the look for the tool too, so that a read or a folder of PATH
// that hangs holds nothing up past it (B4).
func (c *Converter) run(ctx context.Context, cancel context.CancelFunc, release func(), photo *os.File) converted {
	deadline := c.after(c.timeout)
	made := make(chan string, 1) // the folder, once there is one
	done := make(chan converted, 1)
	go func() {
		name, path, why := c.tool()
		if why != "" || ctx.Err() != nil {
			done <- converted{why: why}
			return
		}
		// 0700, as MkdirTemp makes it (B3).
		dir, err := os.MkdirTemp(c.tempDir, "apron-tui-heic-")
		if err != nil {
			done <- converted{why: whyNoCopy}
			return
		}
		if abs, err := filepath.Abs(dir); err == nil {
			dir = abs
		}
		made <- dir
		res := c.job(ctx, dir, name, path, photo)
		_ = os.RemoveAll(dir)
		done <- res
	}()
	// end stops the work and sees that the folder is gone.
	end := func() {
		cancel()
		select {
		case res := <-done:
			if res.file != nil {
				_ = res.file.Close()
			}
		case <-time.After(stopGrace):
			select {
			case dir := <-made:
				_ = os.RemoveAll(dir)
			default: // the work removes one it makes from here on
			}
			go func() {
				if res := <-done; res.file != nil {
					_ = res.file.Close()
				}
			}()
		}
	}
	select {
	case res := <-done:
		return res
	case <-deadline:
		release()
		end()
		return converted{why: whyTooLong}
	case <-ctx.Done():
		end()
		return converted{}
	}
}

// ctxReader ends a read once ctx does, between two reads.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// job copies the photo into dir, runs the tool on the copy and cleans its
// JPEG.
func (c *Converter) job(ctx context.Context, dir, name, path string, photo *os.File) converted {
	// The photo is read at its offsets, so that the file's own offset stays
	// for a send of the photo as it is.
	in := io.NewSectionReader(c.source(photo), 0, c.maxPhoto+1)
	n, err := writeNew(filepath.Join(dir, inName), ctxReader{ctx, in})
	switch {
	case err != nil:
		return converted{why: whyNoCopy}
	case n > c.maxPhoto:
		return converted{why: whyTooLarge}
	}
	says, err := c.command(ctx, dir, name, path)
	out := filepath.Join(dir, outName)
	if _, err := os.Lstat(out); errors.Is(err, fs.ErrNotExist) {
		out = filepath.Join(dir, firstName) // B7
	}
	failed := func() converted {
		for _, s := range noDecoder {
			if bytes.Contains(says, []byte(s)) {
				return converted{why: name + whyNoHEIC}
			}
		}
		return converted{why: name + whyNotRead}
	}
	if err != nil {
		return failed()
	}
	jpg, fi, err := safeopen.Open(out, false)
	if err != nil {
		return failed()
	}
	defer jpg.Close()
	if fi.Size() > c.maxJPEG {
		return converted{why: whyTooLarge}
	}
	clean := filepath.Join(dir, cleanName)
	if c.beforeClean != nil {
		c.beforeClean()
	}
	// B6: only sips leaves the pixels as they lie, for its turn mark.
	if err := cleanFile(ctx, clean, io.LimitReader(jpg, c.maxJPEG), name == "sips"); err != nil {
		if errors.Is(err, errJPEG) {
			return failed()
		}
		return converted{why: whyNoCopy}
	}
	f, fi, err := safeopen.Open(clean, false) // B8: open before the folder goes
	if err != nil {
		return converted{why: whyNoCopy}
	}
	return converted{file: f, size: fi.Size()}
}

// writeNew makes the file path, of mode 0600, with what r gives.
func writeNew(path string, r io.Reader) (int64, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(f, r)
	return n, errors.Join(err, f.Close())
}

// cleanFile writes to path the cleaned JPEG of r.
func cleanFile(ctx context.Context, path string, r io.Reader, turn bool) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	err = cleanJPEG(f, ctxReader{ctx, r}, turn)
	return errors.Join(err, f.Close())
}

// capped keeps the first maxToolSays bytes written to it and drops the rest,
// so that a tool that prints without end is read and holds nothing.
type capped struct{ b []byte }

func (c *capped) Write(p []byte) (int, error) {
	c.b = append(c.b, p[:min(len(p), maxToolSays-len(c.b))]...)
	return len(p), nil
}

// command runs the tool in dir, without a shell and with no input, and gives
// what it printed (B3).
func (c *Converter) command(ctx context.Context, dir, name, path string) ([]byte, error) {
	args := []string{inName, outName}
	if name == "sips" {
		args = []string{"-s", "format", "jpeg", inName, "--out", outName}
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + c.env.Getenv("PATH"), "HOME=" + c.env.Getenv("HOME"), "TMPDIR=" + dir, "LC_ALL=C"}
	says := &capped{}
	cmd.Stdout, cmd.Stderr = says, says
	// A group of its own, so that what it started is killed with it (B4).
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = stopGrace / 2
	err := cmd.Run()
	if errors.Is(err, exec.ErrWaitDelay) && cmd.ProcessState.Success() {
		err = nil // something it started still holds its output
	}
	return says.b, err
}
