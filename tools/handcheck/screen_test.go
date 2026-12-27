package main

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var sidebar = strings.Split(`Hand check              │
1 #design  ●            │ Bob  10:25
2 #General              │ ▏ #design is mentioned here
3 #ops                  │ ──── new messages`, "\n")

func TestLineOfAndRowSegment(t *testing.T) {
	if i := lineOf(sidebar, "new messages"); i != 3 {
		t.Errorf("lineOf = %d", i)
	}
	if i := lastLineOf(append(sidebar, "new messages again"), "new messages"); i != 4 {
		t.Errorf("lastLineOf = %d", i)
	}
	if i := lineOf(sidebar, "absent"); i != -1 || lastLineOf(sidebar, "absent") != -1 {
		t.Errorf("lineOf(absent) = %d", i)
	}
	seg, ok := rowSegment(sidebar, "#design")
	if !ok || seg != "#design  ●            " {
		t.Errorf("rowSegment(#design) = %q, %v", seg, ok)
	}
	// The pane's text beside a row is not part of it.
	seg, _ = rowSegment(sidebar, "#General")
	if strings.Contains(seg, "mentioned") {
		t.Errorf("rowSegment(#General) = %q", seg)
	}
	seg, _ = rowSegment([]string{"1 #ops o | x"}, "#ops")
	if seg != "#ops o " {
		t.Errorf("ASCII rule: %q", seg)
	}
	if _, ok := rowSegment(sidebar, "#lounge"); ok {
		t.Error("a missing row is found")
	}
}

// rexHTML is the shape of `rex capture --format=html`.
const rexHTML = `<div style="font-family: monospace; white-space: pre;">a <div style="display: inline;color: var(--vt-palette-1);">──── new messages</div>
<div style="display: inline;color: rgb(220, 50, 47);">true red</div> <div style="display: inline;filter: invert(100%);">#ops &amp; more</div> <div style="display: inline;background-color: var(--vt-palette-1);">red background</div>
<div style="display: inline;color: var(--vt-palette-1);">outer <div style="display: inline;color: var(--vt-palette-4);">inner</div></div><br><div style="display: inline;font-weight: bold;">bold</div></div>`

func TestTextInColor(t *testing.T) {
	runs := parseRuns(rexHTML)
	for _, c := range []struct {
		text, color   string
		found, colors bool
	}{
		{"new messages", "red", true, true},
		{"──── new messages", "red", true, true},
		{"true red", "red", true, true},
		{"new messages", "blue", true, false},
		{"#ops & more", "reverse", true, true},
		{"red background", "red", true, false}, // background-color is not the text's color
		{"inner", "blue", true, true},          // the innermost color wins
		{"inner", "red", true, false},
		{"outer", "red", true, true},
		{"bold", "bold", true, true},
		{"a ", "red", true, false},
		{"absent", "red", false, false},
	} {
		found, colored := textInColor(runs, c.text, c.color)
		if found != c.found || colored != c.colors {
			t.Errorf("%q in %s: found %v colored %v; want %v %v", c.text, c.color, found, colored, c.found, c.colors)
		}
	}
	var all strings.Builder
	for _, r := range runs {
		all.WriteString(r.text)
	}
	if !strings.Contains(all.String(), "inner\nbold") {
		t.Errorf("<br> is not a line break: %q", all.String())
	}
}

func TestNearest(t *testing.T) {
	for _, c := range []struct {
		r, g, b int
		want    string
	}{
		{204, 0, 0, "red"}, {78, 154, 6, "green"}, {196, 160, 0, "yellow"},
		{52, 101, 164, "blue"}, {117, 80, 123, "magenta"}, {6, 152, 154, "cyan"}, {220, 50, 47, "red"},
		{128, 128, 128, ""}, {20, 0, 0, ""}, {255, 255, 255, ""},
	} {
		if got := nearest(c.r, c.g, c.b); got != c.want {
			t.Errorf("nearest(%d,%d,%d) = %q, want %q", c.r, c.g, c.b, got, c.want)
		}
	}
	if hasColor("color: var(--vt-palette-9)", "red") != true || hasColor("", "red") {
		t.Error("bright red or an empty style")
	}
	if !strings.Contains(colorNames(), "magenta") {
		t.Error(colorNames())
	}
}

func TestLogFieldAndFindCode(t *testing.T) {
	line := `time=2026-12-05T10:00:00Z level=INFO msg="email sign-in code (not sent; development sender)" to=me@hc.test server="Hand check" code=ABC-123 link=""`
	for k, want := range map[string]string{"to": "me@hc.test", "code": "ABC-123", "server": "Hand check", "link": "", "msg": "email sign-in code (not sent; development sender)", "absent": ""} {
		if got := logField(line, k); got != want {
			t.Errorf("logField(%s) = %q, want %q", k, got, want)
		}
	}
	// "to" must be a whole key, not the end of another.
	if got := logField(`goto=x to=y`, "to"); got != "y" {
		t.Errorf("logField(to) = %q", got)
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "log")
	old := strings.Replace(line, "ABC-123", "OLD-1", 1)
	other := strings.Replace(line, "me@hc.test", "bob@hc.test", 1)
	mustWriteFile(t, p, []byte(old+"\n"), 0o600)
	off := int64(len(old) + 1)
	mustWriteFile(t, p, []byte(old+"\n"+other+"\nlevel=INFO msg=unrelated to=me@hc.test code=NO\n"+line+"\n"), 0o600)
	half := filepath.Join(dir, "half")
	mustWriteFile(t, half, []byte(strings.Replace(line, "ABC-123 link=\"\"", "AB", 1)), 0o600)
	if c, ok := findCode(half, 0, "email sign-in code", "code=", "me@hc.test"); ok {
		t.Errorf("a half-written line gave %q", c)
	}
	if c, ok := findCode(p, off, "email sign-in code", "code=", "me@hc.test"); !ok || c != "ABC-123" {
		t.Errorf("findCode = %q, %v", c, ok)
	}
	if _, ok := findCode(p, off, "email sign-in code", "code=", "carol@hc.test"); ok {
		t.Error("a code for another address")
	}
	if _, ok := findCode(filepath.Join(dir, "none"), 0, "x", "code=", "a"); ok {
		t.Error("a missing log")
	}
}

func mustTarHeader(t *testing.T, w *tar.Writer, h *tar.Header) {
	t.Helper()
	if err := w.WriteHeader(h); err != nil {
		t.Fatal(err)
	}
}

func TestUntar(t *testing.T) {
	mk := func(entries ...[2]string) *bytes.Buffer {
		var b bytes.Buffer
		w := tar.NewWriter(&b)
		for _, e := range entries {
			if strings.HasSuffix(e[0], "/") {
				mustTarHeader(t, w, &tar.Header{Name: e[0], Typeflag: tar.TypeDir, Mode: 0o755})
				continue
			}
			mustTarHeader(t, w, &tar.Header{Name: e[0], Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(e[1]))})
			if _, err := w.Write([]byte(e[1])); err != nil {
				t.Fatal(err)
			}
		}
		mustTarHeader(t, w, &tar.Header{Name: "link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"})
		w.Close()
		return &b
	}
	dir := t.TempDir()
	if err := untar(mk([2]string{"cmd/", ""}, [2]string{"cmd/x/main.go", "package main"}), dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "cmd/x/main.go")); string(b) != "package main" {
		t.Errorf("file: %q", b)
	}
	if _, err := os.Lstat(filepath.Join(dir, "link")); err == nil {
		t.Error("a symlink was written")
	}
	for _, bad := range []string{"../escape", "/abs", "a/../../escape", "a/../b", ""} {
		if err := untar(mk([2]string{bad, "x"}), t.TempDir()); err == nil {
			t.Errorf("%s is accepted", bad)
		}
	}
}

func TestConf(t *testing.T) {
	dir := t.TempDir()
	good := `client-build ./cmd/c
client-env HOME_CFG={config}/x STATE={state}
client-run {bin}
login-token {bin} login --token-stdin {address}
login-guest {bin} login --guest --name {name} {address}
quit-keys ctrl+c
server-repo ../srv
server-commit abcdef1
server-build ./cmd/s
server-args --addr {listen}
server-path /ws
code-match "sign-in code" code=
servers-file {config}/c/servers.toml
`
	p := write(t, dir, "sub/handcheck.conf", good)
	write(t, dir, "sub/deeper/s.hc", "")
	found, err := findConf(filepath.Join(dir, "sub/deeper/s.hc"))
	if err != nil || found != p {
		t.Fatalf("findConf = %s, %v", found, err)
	}
	c, err := readConf(p)
	if err != nil {
		t.Fatal(err)
	}
	got := expand(c.vals["login-token"], map[string]string{"bin": "/b", "address": "ws://h/ws"})
	if strings.Join(got, " ") != "/b login --token-stdin ws://h/ws" {
		t.Errorf("expand: %q", got)
	}
	for _, c := range []struct{ edit, want string }{
		{"client-env HOME=/Users/me\n", "never reads your own files"},
		{"client-env XDG_CONFIG_HOME={config}\n", "both the client's config"},
		{"client-env NOEQUALS\n", "NAME=VALUE"},
		{"code-match one\n", "two words"},
		{"colour red\n", "unknown key"},
		{"servers-file /Users/me/.config/c/servers.toml\n", "servers-file"},
		{"servers-file {config}/a {config}/b\n", "servers-file"},
		{"client-run \"open\n", "unclosed quote"},
	} {
		q := write(t, dir, "bad/handcheck.conf", good+c.edit)
		if _, err := readConf(q); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v, want %q", c.edit, err, c.want)
		}
	}
	q := write(t, dir, "short/handcheck.conf", "client-run {bin}\n")
	if _, err := readConf(q); err == nil || !strings.Contains(err.Error(), "is missing") {
		t.Errorf("missing keys: %v", err)
	}
	if _, err := findConf(filepath.Join(string(filepath.Separator), "nowhere-xyz", "s.hc")); err == nil {
		t.Error("findConf with no file")
	}
}

func TestCleanGitEnv(t *testing.T) {
	got := cleanGitEnv([]string{"PATH=/bin", "GIT_DIR=/r/.git", "GIT_WORK_TREE=/r", "GIT_CONFIG_KEY_0=x", "GIT_SSH_COMMAND=ssh", "HOME=/h"})
	if strings.Join(got, " ") != "PATH=/bin GIT_SSH_COMMAND=ssh HOME=/h" {
		t.Errorf("cleanGitEnv = %q", got)
	}
}

// rex splits a long capture into several pre blocks, with no newline
// between them: each block ends a line.
func TestParseRunsBlocksEndLines(t *testing.T) {
	pre := `<div style="font-family: monospace; white-space: pre;">`
	h := pre + "one\ntwo</div>" + pre + `three <div style="display: inline;color: var(--vt-palette-1);">red</div> four` + "\nfive\n</div>"
	var b strings.Builder
	for _, r := range parseRuns(h) {
		b.WriteString(r.text)
	}
	if got, want := b.String(), "one\ntwo\nthree red four\nfive\n"; got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
	// A block that starts with a newline: the line break, then a blank line.
	b.Reset()
	for _, r := range parseRuns(pre + "a</div>" + pre + "\nb</div>\n") {
		b.WriteString(r.text)
	}
	if got, want := b.String(), "a\n\nb\n"; got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
}

// rex closes a terminal link's <a> late, inside the next styled element: a
// link's tags take no style from the text around them.
func TestParseRunsLinks(t *testing.T) {
	const reverse = `<div style="display: inline;filter: invert(100%);">`
	const pre = `<div style="font-family: monospace; white-space: pre;">`
	h := pre +
		`<a href="https://example.org/one">https://example.org/one` + "\n" +
		reverse + `</a>example.com</div>` + "\n" +
		`<a href="https://example.com/two">https://example.com/two</a> end</div>` +
		pre + "next block\n</div>"
	var text strings.Builder
	var inverted []string
	for _, r := range parseRuns(h) {
		text.WriteString(r.text)
		if hasColor(r.style, "reverse") {
			inverted = append(inverted, r.text)
		}
	}
	if got, want := text.String(), "https://example.org/one\nexample.com\nhttps://example.com/two end\nnext block\n"; got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
	if len(inverted) != 1 || inverted[0] != "example.com" {
		t.Errorf("in reverse: %q, want only example.com", inverted)
	}
}
