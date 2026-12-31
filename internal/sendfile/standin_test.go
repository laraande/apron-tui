package sendfile

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestMain also is the stand-in for the tools: run under a tool's name, the
// test binary acts as the file "mode" beside it says.
func TestMain(m *testing.M) {
	switch filepath.Base(os.Args[0]) {
	case "heif-dec", "heif-convert", "sips":
		os.Exit(standIn(filepath.Dir(os.Args[0])))
	}
	os.Exit(m.Run())
}

// standIn is the tool: it logs how it was run in ctl, and writes ctl's
// out.jpg as the mode says. The output is its last argument.
func standIn(ctl string) int {
	read := func(name string) []byte {
		b, _ := os.ReadFile(filepath.Join(ctl, name))
		return b
	}
	note := func(name, text string) {
		f, err := os.OpenFile(filepath.Join(ctl, name), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
		if err != nil {
			panic(err)
		}
		defer f.Close()
		_, _ = f.WriteString(text)
	}
	in, _ := os.ReadFile(inName)
	stdin, err := io.ReadAll(os.Stdin)
	cwd, _ := os.Getwd()
	mode := os.FileMode(0)
	if fi, err := os.Stat("."); err == nil {
		mode = fi.Mode().Perm()
	}
	env := os.Environ()
	slices.Sort(env)
	note("record", fmt.Sprintf("tool %s\nargs %s\ncwd %s\nmode %o\nstdin %d %v\nenv %s\n",
		filepath.Base(os.Args[0]), strings.Join(os.Args[1:], " "), cwd, mode, len(stdin), err, strings.Join(env, "\x00")))
	note("starts", string(in[max(0, len(in)-1):]))
	out := os.Args[len(os.Args)-1]
	write := func(path string, b []byte) {
		if err := os.WriteFile(path, b, 0o600); err != nil {
			panic(err)
		}
	}
	child := func() {
		c := exec.Command("/bin/sleep", "60")
		c.Stdout = os.Stdout
		if err := c.Start(); err != nil {
			panic(err)
		}
		write(filepath.Join(ctl, "child"), []byte(strconv.Itoa(c.Process.Pid)))
	}
	switch string(read("mode")) {
	case "fail":
		return 13
	case "unsupported":
		fmt.Fprintln(os.Stderr, "Could not decode image: Unsupported codec")
		return 1
	case "no plugin": // libheif 1.18.2 and later
		fmt.Fprintln(os.Stderr, "Could not decode image: Unsupported feature: No decoding plugin installed for this compression format")
		return 1
	case "not built in": // libheif 1.19.8 and later
		fmt.Fprintln(os.Stderr, "Could not decode image: Unsupported feature: Support for this compression format has not been built in")
		return 1
	case "sleep":
		write(out, read("out.jpg"))
		child()
		time.Sleep(time.Minute)
		return 0
	case "linger":
		child()
	case "chatty":
		for range 4000 {
			fmt.Print("\x1b[2J\x1b]52;c;aGk=\x07\u202e noise noise noise noise noise\n")
		}
	case "endless":
		for {
			fmt.Print("\x1b[2J noise noise noise noise noise noise noise noise noise\n")
		}
	case "many":
		ext := filepath.Ext(out)
		stem := strings.TrimSuffix(out, ext)
		write(stem+"-1"+ext, read("out.jpg"))
		write(stem+"-2"+ext, []byte("the second"))
		return 0
	case "none":
		return 0
	case "link":
		if err := os.Symlink(filepath.Join(ctl, "out.jpg"), out); err != nil {
			panic(err)
		}
		return 0
	case "wait":
		n := len(read("starts"))
		for {
			if _, err := os.Stat(filepath.Join(ctl, "go"+strconv.Itoa(n))); err == nil {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	write(out, read("out.jpg"))
	return 0
}
