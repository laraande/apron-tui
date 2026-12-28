package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestTokenize(t *testing.T) {
	for _, c := range []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"   # only a comment", nil},
		{"see  \"new messages\" above \"a b\"", []string{"see", "new messages", "above", "a b"}},
		{`type "say \"hi\" \\ there"`, []string{"type", `say "hi" \ there`}},
		{`post bob ops "a # not a comment" # a comment`, []string{"post", "bob", "ops", "a # not a comment"}},
		{`see ""`, []string{"see", ""}},
		{"key\tctrl+c\r", []string{"key", "ctrl+c"}},
		{"type C# # comment", []string{"type", "C#"}},
		{"see foo#1", []string{"see", "foo#1"}},
		{`type "a\nb\r\n\tc\q"`, []string{"type", "a\nb\r\n\tc" + "q"}},
	} {
		got, err := tokenize(c.in)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("tokenize(%q) = %q, %v; want %q", c.in, got, err, c.want)
		}
	}
	if _, err := tokenize(`see "open`); err == nil {
		t.Error("an unclosed quote is accepted")
	}
}

// A step with line breaks in its text prints as a line that tokenizes back
// to it.
func TestStepStringEscapes(t *testing.T) {
	s := step{cmd: "type", args: []string{"a\nb\r\n\tc \"d\" \\"}, pane: "1"}
	got, err := tokenize(s.String())
	if err != nil || !reflect.DeepEqual(got, []string{"type", s.args[0]}) {
		t.Errorf("%s tokenizes to %q, %v", s, got, err)
	}
}

// mustMkdirAll and mustWriteFile fail the test when a setup step fails.
func mustMkdirAll(t *testing.T, p string, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(p, perm); err != nil {
		t.Fatal(err)
	}
}

func mustWriteFile(t *testing.T, p string, data []byte, perm os.FileMode) {
	t.Helper()
	if err := os.WriteFile(p, data, perm); err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestParseFileIncludesAndPanes(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "worlds/two.hc", "user bob guest Bob\nroom ops by bob with me say \"hi\"\n")
	p := write(t, dir, "s.hc", "me email me@x.test\ninclude worlds/two.hc\ncheck \"one\"\n  start on 2\n  see \"hi\" on 2\n  key ctrl+k\n")
	steps, err := parseFile(p, "")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range steps {
		got = append(got, s.pane+":"+s.String())
	}
	want := []string{
		"1:me email me@x.test", "1:user bob guest Bob", `1:room ops by bob with me say hi`,
		"1:check one", "2:start on 2", "2:see hi on 2", "1:key ctrl+k",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("steps:\n%q\nwant\n%q", got, want)
	}
	if !strings.HasSuffix(steps[1].pos, "two.hc:1") {
		t.Errorf("an included step's position is %s", steps[1].pos)
	}
}

func TestParseFileErrors(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "loop.hc", "include loop.hc\n")
	for _, c := range []struct{ body, want string }{
		{"frobnicate\n", "unknown command"},
		{"see \"a\" in purple\n", "known colors are"},
		{"see \"a\" beside \"b\"\n", "see TEXT"},
		{"row \"#ops\" holds \"●\"\n", "row TEXT has|lacks MARK"},
		{"me passkey\n", "me guest"},
		{"user me guest\n", "me is the client's account"},
		{"user bob email\n", "user NAME guest"},
		{"room ops by\n", "room TITLE by USER"},
		{"room ops by bob with\n", "with needs at least one name"},
		{"room ops by bob say\n", "room TITLE by USER"},
		{"post bob ops\n", "post USER ROOM TEXT"},
		{"post bob ops x link\n", "post USER ROOM TEXT [link ROOM TEXT]"},
		{"post bob ops x link design\n", "post USER ROOM TEXT [link ROOM TEXT]"},
		{"post bob ops x link design y z\n", "post USER ROOM TEXT [link ROOM TEXT]"},
		{"post bob ops x link design y mention\n", "post USER ROOM TEXT [link ROOM TEXT]"},
		{"post bob ops x link design y link design z\n", "post USER ROOM TEXT [link ROOM TEXT]"},
		{"read me\n", "read USER ROOM"},
		{"read me ops from\n", "read USER ROOM"},
		{"read me ops upto x\n", "read USER ROOM"},
		{"cursor me ops\n", "cursor USER ROOM"},
		{"cursor me ops at\n", "cursor USER ROOM"},
		{"cursor me ops none x\n", "cursor USER ROOM"},
		{"typing bob\n", "typing USER ROOM [SECONDS]"},
		{"typing bob ops 8 9\n", "typing USER ROOM [SECONDS]"},
		{"typing bob ops soon\n", "not a whole number of seconds"},
		{"typing bob ops -1\n", "not a whole number of seconds"},
		{"typing bob ops 1.5\n", "not a whole number of seconds"},
		{"typing bob ops \"\"\n", "not a whole number of seconds"},
		{"typing bob ops 2147483648\n", "too many seconds (at most 2147483647)"},
		{"start now\n", "start [half-blocks]"},
		{"size\n", "size COLUMNSxROWS"},
		{"size 44\n", "size COLUMNSxROWS"},
		{"size 44 4\n", "size COLUMNSxROWS"},
		{"size 44x4x1\n", "size COLUMNSxROWS"},
		{"size 0x4\n", "size COLUMNSxROWS"},
		{"size 44x0\n", "size COLUMNSxROWS"},
		{"size -44x4\n", "size COLUMNSxROWS"},
		{"size 1000x30\n", "size COLUMNSxROWS"},
		{"size 44x4 on 5\n", "a pane is 1 to 4"},
		{"see \"a\" on 9\n", "a pane is 1 to 4"},
		{"key\n", "key KEY"},
		{"type a b\n", "type TEXT"},
		{"check\n", "check LABEL"},
		{"see-not\n", "see-not TEXT"},
		{"seen\n", "seen TEXT"},
		{"seen a in red\n", "seen TEXT"},
		{"server\n", "the server's own flags"},
		{"server title x\n", "the server's own flags"},
		{"include\n", "include takes one path"},
		{"include missing.hc\n", "no such file"},
		{"include loop.hc\n", "nest too deep"},
		{"see \"open\n", "unclosed quote"},
		{"servers-entry\n", "servers-entry ADDRESS"},
		{"servers-entry a b\n", "servers-entry ADDRESS"},
		{"servers-entry \"a\\tb\"\n", "a control character"},
		{"servers-entry \"a\\nb\"\n", "a control character"},
		{"servers-entry \"a\x7fb\"\n", "a control character"},
		{"servers-entry \"a\xffb\"\n", "not UTF-8"},
	} {
		p := write(t, dir, "s.hc", c.body)
		_, err := parseFile(p, "")
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: error %v, want it to say %q", c.body, err, c.want)
		}
	}
}

// A second `me` or `user` line with an email address already used (case
// apart, through an include too) is refused at parse time: aprond limits a
// sign-in email to one address within 30 s, and `post me` posts as me
// (R108, wf_431dcc16-56c).
func TestParseFileRefusesAnEmailTwice(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "who.hc", "me email Ann@X.test\n")
	for _, c := range []struct{ body, line, first string }{
		{"me email ann@x.test\nuser bob email ann@x.test\n", "s.hc:2", "s.hc:1"},
		{"user bob email bob@x.test\nuser carol email BOB@x.test\n", "s.hc:2", "s.hc:1"},
		{"me email me@x.test\nme email me@x.test\n", "s.hc:2", "s.hc:1"},
		{"include who.hc\nuser bob email ann@x.TEST\n", "s.hc:2", "who.hc:1"},
	} {
		p := write(t, dir, "s.hc", c.body)
		_, err := parseFile(p, "")
		if err == nil {
			t.Errorf("%q: no error", c.body)
			continue
		}
		for _, w := range []string{c.line + ": ", "already signs in at", c.first, "30 s", "post me"} {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%q: error %q, want it to say %q", c.body, err, w)
			}
		}
	}
}

func TestParseFileAccepts(t *testing.T) {
	dir := t.TempDir()
	p := write(t, dir, "s.hc", `server --title "Demo" --disable-guests
me guest
me guest Ann
me email me@x.test
user bob email bob@x.test
room ops by bob
room ops by bob with me carol
room ops by bob say "x"
post bob ops "x" link design "y"
post bob ops "" link link "mention" mention me link
post bob ops "x" mention link design y
see "a" above "b" in red
see "a" in reverse on 3
row "#ops" has "●"
servers-entry "https://x.example/ws?key=s"
servers-entry ""
typing bob ops
typing bob ops 0
typing me ops 30
size 44x4
size 999x999 on 4
pause
`)
	if _, err := parseFile(p, ""); err != nil {
		t.Fatal(err)
	}
}

// An include outside the scenarios folder (the top scenario's folder) is
// refused before it is read: by an absolute path, by `../`, or through a
// symlink, of a file or a folder. The refusal names the path from the
// scenario, never a word of the outside file.
func TestParseFileIncludeStaysInside(t *testing.T) {
	base := t.TempDir()
	outside := write(t, base, "outside/secret.hc", "topsecretword here\n")
	dir := filepath.Join(base, "scenarios")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link.hc")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(dir, "linkdir")); err != nil {
		t.Fatal(err)
	}
	for _, inc := range []string{
		outside,
		"../outside/secret.hc",
		"worlds/../../outside/secret.hc",
		"link.hc",
		"linkdir/secret.hc",
	} {
		p := write(t, dir, "s.hc", "include \""+inc+"\"\n")
		// The same with the root on the scenario's own folder ("") and
		// on the scenarios folder given.
		for _, scenarios := range []string{"", dir} {
			_, err := parseFile(p, scenarios)
			if err == nil {
				t.Errorf("include %s (scenarios %q): accepted", inc, scenarios)
				continue
			}
			if strings.Contains(err.Error(), "topsecretword") {
				t.Errorf("include %s (scenarios %q): the error quotes the outside file: %v", inc, scenarios, err)
			}
			if !strings.Contains(err.Error(), "s.hc:1: include") {
				t.Errorf("include %s (scenarios %q): error %v, want it at s.hc:1", inc, scenarios, err)
			}
		}
	}
}

// parseScenario returns the scenario's bytes as read through the root,
// which the report hashes and shows, so it never reads the file again.
func TestParseScenarioReturnsTheBytesItChecked(t *testing.T) {
	dir := t.TempDir()
	body := "me guest\nstart\n"
	p := write(t, dir, "worlds/s.hc", body)
	steps, data, err := parseScenario(p, dir)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != body || len(steps) != 2 {
		t.Errorf("data %q, %d steps; want %q, 2 steps", data, len(steps), body)
	}
}

// A nested include is relative to the file that includes it, and may go
// up to a shared file as long as it stays inside the scenarios folder.
func TestParseFileNestedIncludeUpInside(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "common.hc", "me guest\n")
	write(t, dir, "worlds/two.hc", "include ../common.hc\nuser bob guest Bob\n")
	p := write(t, dir, "s.hc", "include worlds/two.hc\nstart\n")
	steps, err := parseFile(p, "")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range steps {
		got = append(got, s.String())
	}
	if want := []string{"me guest", "user bob guest Bob", "start"}; !reflect.DeepEqual(got, want) {
		t.Errorf("steps %q, want %q", got, want)
	}
	if want := filepath.Join(dir, "common.hc") + ":1"; steps[0].pos != want {
		t.Errorf("position %s, want %s", steps[0].pos, want)
	}
}

// A scenario in a subfolder of the scenarios folder is run as a scenario
// too (scenarioFiles keeps every .hc under it), and its include may go up
// to a shared file in the scenarios folder.
func TestParseFileSubfolderScenarioIncludesUp(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "common.hc", "me guest\n")
	p := write(t, dir, "worlds/two.hc", "include ../common.hc\nstart\n")
	steps, err := parseFile(p, dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range steps {
		got = append(got, s.String())
	}
	if want := []string{"me guest", "start"}; !reflect.DeepEqual(got, want) {
		t.Errorf("steps %q, want %q", got, want)
	}
	// Past the scenarios folder is still refused, from a subfolder too.
	write(t, filepath.Dir(dir), "secret.hc", "topsecretword\n")
	p = write(t, dir, "worlds/out.hc", "include ../../secret.hc\n")
	if _, err := parseFile(p, dir); err == nil || strings.Contains(err.Error(), "topsecretword") {
		t.Errorf("include past the scenarios folder from a subfolder: %v", err)
	}
}

// The scenario itself, in the scenarios folder, is read through the same
// root: a scenario that is a symlink out is refused without quoting the
// outside file.
func TestParseFileScenarioSymlinkOut(t *testing.T) {
	base := t.TempDir()
	outside := write(t, base, "outside/secret.hc", "topsecretword here\n")
	dir := filepath.Join(base, "scenarios")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "evil.hc")
	if err := os.Symlink(outside, p); err != nil {
		t.Fatal(err)
	}
	_, err := parseFile(p, dir)
	if err == nil || strings.Contains(err.Error(), "topsecretword") {
		t.Errorf("scenario symlinked out: %v", err)
	}
}

// A relative symlink to a file inside the scenarios folder still works as
// an include.
func TestParseFileIncludeSymlinkInside(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "shared/base.hc", "me guest\n")
	if err := os.Symlink(filepath.Join("shared", "base.hc"), filepath.Join(dir, "base.hc")); err != nil {
		t.Fatal(err)
	}
	p := write(t, dir, "s.hc", "include base.hc\nstart\n")
	steps, err := parseFile(p, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 2 || steps[0].String() != "me guest" {
		t.Errorf("steps %v, want me guest, start", steps)
	}
}
