package main

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/persist"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// tail --resume (docs/DESIGN.md §6.2, §8.12).

// resumeSignIn plays a token sign-in as ada and a listing.
func resumeSignIn(c *fakeserver.Conn, joined string) {
	c.SendServer(tailServer)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
	rl := c.Expect("room_list")
	c.Reply(rl.ID, `{"joined":[`+joined+`]}`)
}

func generalAt(latest string) string {
	return `{"room_id":"general","title":"General","log_id":"1","latest_log_id":"` + latest + `","history_log_id":"1"}`
}

// tailFile reads the positions saved for srv by the named tail.
func tailFile(t *testing.T, stateDir, url, name string) string {
	t.Helper()
	b, err := os.ReadFile(persist.TailFile(persist.ServerDir(stateDir, url), name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// DESIGN §12 M2: tail --resume across a restart prints each message once.
// N68: a token that is not stored resumes too: the file holds positions
// only.
func TestN68_TokenResumesAcrossRestart(t *testing.T) {
	srv := fakeserver.Start(t)
	state := filepath.Join(t.TempDir(), "state")
	opts := tailOpts{stateDir: state, env: map[string]string{"APRON_TOKEN": "tok"}}
	bob := `{"user_id":"bob"}`

	r := startTailWith(t, opts, "--resume", srv.URL)
	c := srv.Accept()
	resumeSignIn(c, generalAt("1724803200000"))
	waitFor(t, r.stderr, "tail: live")
	c.Notify("message", msg("1724803200042", "1724803200042", "general", bob, `,"body":{"text":"one"}`))
	waitFor(t, r.stdout, "one")
	r.cancel()
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(r.stderr.String(), "tail: no saved position for #General; printing from now") {
		t.Errorf("stderr:\n%s", r.stderr)
	}
	if f := tailFile(t, state, srv.URL, "default"); !strings.Contains(f, `"general": {`) || !strings.Contains(f, `"checkpoint": "1724803200042"`) {
		t.Errorf("file after run 1:\n%s", f)
	}

	r = startTailWith(t, opts, srv.URL, "--resume")
	c = srv.Accept()
	resumeSignIn(c, generalAt("1724803400000"))
	hr := c.Expect("history")
	if !strings.Contains(string(hr.Params), `"after":"1724803200043","before":"1724803400000"`) {
		t.Errorf("history %s", hr.Params)
	}
	c.Notify("message", msg("1724803500000", "1724803500000", "general", bob, `,"body":{"text":"four"}`)) // live, buffered
	c.Reply(hr.ID, `{"messages":[`+
		msg("1724803260000", "1724803260000", "general", bob, `,"body":{"text":"two"}`)+","+
		msg("1724803300000", "1724803300000", "general", bob, `,"body":{"text":"three"}`)+
		`],"first_log_id":"1724803200043","last_log_id":"1724803400000","more":false,"latest_log_id":"1724803500000","history_log_id":"1"}`)
	waitFor(t, r.stdout, "four")
	r.cancel()
	r.wait(t)
	want := "00:01 #General <bob> two\n00:01 #General <bob> three\n00:05 #General <bob> four\n"
	if got := r.stdout.String(); got != want {
		t.Errorf("run 2 stdout:\n%s\nwant:\n%s", got, want)
	}
	if !strings.Contains(r.stderr.String(), "tail: resuming 1 room from the positions saved by --resume=default") {
		t.Errorf("stderr:\n%s", r.stderr)
	}
	if f := tailFile(t, state, srv.URL, "default"); !strings.Contains(f, `"checkpoint": "1724803500000"`) {
		t.Errorf("file after run 2:\n%s", f)
	}
}

// N68: with --room only that room's position moves; the others keep theirs for
// a run that prints them. A name keeps its own file.
func TestN68_RoomSavesOnlyThatRoom(t *testing.T) {
	srv := fakeserver.Start(t)
	state := filepath.Join(t.TempDir(), "state")
	dir, err := persist.EnsureServerDir(state, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	pre := `{"version":1,"address":"` + srv.URL + `","users":{"ada":{"rooms":{"general":{"checkpoint":"100"},"ops":{"checkpoint":"100","read":"90"}}}}}`
	if err := persist.WritePrivate(persist.TailFile(dir, "phone"), []byte(pre)); err != nil {
		t.Fatal(err)
	}
	r := startTailWith(t, tailOpts{stateDir: state, env: map[string]string{"APRON_TOKEN": "tok"}}, "--resume=phone", "#General", srv.URL)
	c := srv.Accept()
	resumeSignIn(c, generalAt("100")+`,{"room_id":"ops","title":"Ops","log_id":"1","latest_log_id":"100","history_log_id":"1"}`)
	waitFor(t, r.stderr, "tail: live")
	c.Notify("message", msg("200", "200", "ops", `{"user_id":"bob"}`, `,"body":{"text":"elsewhere"}`))
	c.Notify("message", msg("300", "300", "general", `{"user_id":"bob"}`, `,"body":{"text":"here"}`))
	waitFor(t, r.stdout, "here")
	r.cancel()
	r.wait(t)
	f := tailFile(t, state, srv.URL, "phone")
	if !strings.Contains(f, `"general": {
          "checkpoint": "300"`) || !strings.Contains(f, `"ops": {
          "checkpoint": "100",
          "read": "90"`) {
		t.Errorf("file:\n%s", f)
	}
	if strings.Contains(r.stdout.String(), "elsewhere") {
		t.Errorf("stdout:\n%s", r.stdout)
	}
	if _, err := os.Stat(persist.TailFile(dir, "default")); !os.IsNotExist(err) {
		t.Errorf("default file: %v", err)
	}
}

// docs/DESIGN.md §6.2: a second tail with the same name runs with saving
// off and says so.
func TestTailResumeLockBusy(t *testing.T) {
	srv := fakeserver.Start(t)
	state := filepath.Join(t.TempDir(), "state")
	dir, err := persist.EnsureServerDir(state, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	l, ok, err := persist.TryLock(persist.TailLock(dir, "default"))
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	defer l.Unlock()
	r := startTailWith(t, tailOpts{stateDir: state, env: map[string]string{"APRON_TOKEN": "tok"}}, "--resume", srv.URL)
	c := srv.Accept()
	resumeSignIn(c, generalAt("100"))
	waitFor(t, r.stderr, "tail: live")
	c.Notify("message", msg("200", "200", "general", `{"user_id":"bob"}`, `,"body":{"text":"x"}`))
	waitFor(t, r.stdout, "x")
	r.cancel()
	r.wait(t)
	if !strings.Contains(r.stderr.String(), "another tail --resume=default runs for this server; this one starts from the saved positions but saves none") {
		t.Errorf("stderr:\n%s", r.stderr)
	}
	if _, err := os.Stat(persist.TailFile(dir, "default")); !os.IsNotExist(err) {
		t.Errorf("file written: %v", err)
	}
}

// docs/DESIGN.md §7.7: a newer file is neither used nor written; an
// invalid one is replaced.
func TestTailResumeFileVersions(t *testing.T) {
	for _, tc := range []struct{ name, body, says string }{
		{"newer", `{"version":2,"users":{}}`, "was written by a newer apron-tui; printing from now, and saving no positions (update apron-tui to use it)"},
		{"invalid", `{"version":1`, "is not a positions file of this server; it will be replaced"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			state := filepath.Join(t.TempDir(), "state")
			dir, err := persist.EnsureServerDir(state, srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			path := persist.TailFile(dir, "default")
			if err := persist.WritePrivate(path, []byte(tc.body)); err != nil {
				t.Fatal(err)
			}
			r := startTailWith(t, tailOpts{stateDir: state, env: map[string]string{"APRON_TOKEN": "tok"}}, "--resume", srv.URL)
			c := srv.Accept()
			resumeSignIn(c, generalAt("100"))
			waitFor(t, r.stderr, "tail: live")
			c.Notify("message", msg("200", "200", "general", `{"user_id":"bob"}`, `,"body":{"text":"x"}`))
			waitFor(t, r.stdout, "x")
			r.cancel()
			r.wait(t)
			if !strings.Contains(r.stderr.String(), tc.says) {
				t.Errorf("stderr:\n%s", r.stderr)
			}
			b, _ := os.ReadFile(path)
			if kept := string(b) == tc.body; kept != (tc.name == "newer") {
				t.Errorf("file now:\n%s", b)
			}
		})
	}
}

// N68 and usage errors: a guest without --save is a new identity on every run;
// a name must be safe in a file name.
func TestN68_GuestAndNameUsage(t *testing.T) {
	for _, tc := range []struct {
		args []string
		says string
	}{
		{[]string{"--guest", "--resume", "wss://x/"}, "--resume needs the same account on every run"},
		{[]string{"--resume=../x", "wss://x/"}, "--resume=name takes 1 to 32 letters, digits, _ or -"},
	} {
		r := startTailWith(t, tailOpts{}, tc.args...)
		if code := r.wait(t); code != 2 {
			t.Errorf("%v: exit %d", tc.args, code)
		}
		if !strings.Contains(r.stderr.String(), tc.says) {
			t.Errorf("%v: stderr:\n%s", tc.args, r.stderr)
		}
	}
}

// --resume alone names "default"; --resume=name names name; the flag
// takes no separate word.
func TestResumeFlag(t *testing.T) {
	for _, tc := range []struct {
		args []string
		on   bool
		name string
		rest []string
	}{
		{nil, false, "", nil},
		{[]string{"--resume"}, true, "default", nil},
		{[]string{"--resume=phone"}, true, "phone", nil},
		{[]string{"--resume", "phone"}, true, "default", []string{"phone"}},
		{[]string{"--resume=phone", "--resume=false"}, false, "", nil},
	} {
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		var f resumeFlag
		fs.Var(&f, "resume", "")
		if err := fs.Parse(tc.args); err != nil {
			t.Fatal(err)
		}
		if f.on != tc.on || f.name != tc.name || strings.Join(fs.Args(), " ") != strings.Join(tc.rest, " ") {
			t.Errorf("%v: %+v, rest %v", tc.args, f, fs.Args())
		}
	}
}

// N68: a guest that the server gives no token is a new identity on every
// run, even when stored with --save (D1). --resume says so and saves
// nothing, so the file does not collect one entry per run (found in the
// rex hand check on a local apron-go/11).
func TestN68_TokenlessGuestSavesNothing(t *testing.T) {
	srv := fakeserver.Start(t)
	state := filepath.Join(t.TempDir(), "state")
	r := startTailWith(t, tailOpts{stateDir: state, cfgDir: t.TempDir()}, "--guest", "--save", "--resume", srv.URL)
	c := srv.Accept()
	c.SendServer(tailServer)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"guest_3"}}`) // no token
	rl := c.Expect("room_list")
	c.Reply(rl.ID, `{"joined":[`+generalAt("100")+`]}`)
	waitFor(t, r.stderr, "tail: live")
	c.Notify("message", msg("200", "200", "general", `{"user_id":"bob"}`, `,"body":{"text":"x"}`))
	waitFor(t, r.stdout, "x")
	r.cancel()
	r.wait(t)
	if !strings.Contains(r.stderr.String(), "tail: this server gives guests no token, so each run is a new guest: --resume cannot resume it, and saves nothing") {
		t.Errorf("stderr:\n%s", r.stderr)
	}
	if strings.Contains(r.stderr.String(), "no saved position") {
		t.Errorf("stderr:\n%s", r.stderr)
	}
	if _, err := os.Stat(persist.TailFile(persist.ServerDir(state, srv.URL), "default")); !os.IsNotExist(err) {
		t.Errorf("file written: %v", err)
	}
}

// N68: a guest that the server gives a token is the same identity on the
// next run: its first --guest --save run saves its positions.
func TestN68_GuestWithTokenSaves(t *testing.T) {
	srv := fakeserver.Start(t)
	state := filepath.Join(t.TempDir(), "state")
	r := startTailWith(t, tailOpts{stateDir: state, cfgDir: t.TempDir()}, "--guest", "--save", "--resume", srv.URL)
	c := srv.Accept()
	c.SendServer(tailServer)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"guest_3"},"token":"t1"}`)
	rl := c.Expect("room_list")
	c.Reply(rl.ID, `{"joined":[`+generalAt("100")+`]}`)
	waitFor(t, r.stderr, "tail: live")
	r.cancel()
	r.wait(t)
	if strings.Contains(r.stderr.String(), "no token") {
		t.Errorf("stderr:\n%s", r.stderr)
	}
	if f := tailFile(t, state, srv.URL, "default"); !strings.Contains(f, `"guest_3"`) || !strings.Contains(f, `"checkpoint": "100"`) {
		t.Errorf("file:\n%s", f)
	}
}

// N68: --room by id seeds only that room; by a title, or an id with no
// saved position, every room.
func TestN68_OnlyRoomSeedsTheRoomByID(t *testing.T) {
	c0 := map[string]map[string]proto.LogID{"ada": {"general": 1, "ops": 2}, "bob": {"ops": 3}}
	if got := onlyRoom(c0, "general"); len(got) != 1 || len(got["ada"]) != 1 || got["ada"]["general"] != 1 {
		t.Errorf("by id: %v", got)
	}
	if got := onlyRoom(c0, "General"); len(got) != 2 {
		t.Errorf("by title: %v", got)
	}
	if got := onlyRoom(c0, ""); len(got) != 2 {
		t.Errorf("no room: %v", got)
	}
}

// N68: a token-less guest's line is said once, not again on each
// reconnect (each reconnect is another guest).
func TestN68_TokenlessGuestSaidOnce(t *testing.T) {
	var eb syncBuf
	tl := &tailer{e: out.New(&eb), titles: map[string]string{}, res: &resumer{c0: map[string]map[string]proto.LogID{}, told: map[string]bool{}}}
	for _, u := range []string{"guest_1", "guest_2", "guest_3"} {
		tl.event(client.SignedIn{You: proto.User{UserID: u}, NewIdentity: true})
		tl.event(client.RoomsListed{Joined: []client.Room{{ID: "general"}}})
	}
	if n := strings.Count(eb.String(), "gives guests no token"); n != 1 {
		t.Errorf("said %d times:\n%s", n, eb.String())
	}
	if strings.Contains(eb.String(), "no saved position") {
		t.Errorf("stderr:\n%s", eb.String())
	}
}

// A logout removes the lock file while tail runs: saving stops, and says
// so, instead of a second writer appearing (code review).
func TestTailResumeStopsSavingAfterLogout(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	var eb syncBuf
	r := &resumer{name: "default", path: persist.TailFile(dir, "default"), lockPath: persist.TailLock(dir, "default"), told: map[string]bool{}}
	l, ok, err := persist.TryLock(r.lockPath)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	r.lock, r.saving = l, true
	r.pos, _, _ = persist.LoadPositions(r.path, "wss://x/")
	tl := &tailer{o: out.New(&syncBuf{}), e: out.New(&eb), now: time.Now, res: r}
	tl.event(client.CheckpointMoved{UserID: "ada", RoomID: "general", C: 5})
	if _, err := os.Stat(r.path); err != nil {
		t.Fatalf("first save: %v", err)
	}
	os.RemoveAll(dir) // logout
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	tl.res.last = time.Time{}
	tl.event(client.CheckpointMoved{UserID: "ada", RoomID: "general", C: 6})
	if !strings.Contains(eb.String(), "were removed (by a logout?); saving stopped") {
		t.Errorf("stderr:\n%s", eb.String())
	}
	if _, err := os.Stat(r.path); !os.IsNotExist(err) {
		t.Errorf("saved after the logout: %v", err)
	}
}

// errWriter fails every write, as a full disk does.
type errWriter struct{}

func (errWriter) Write([]byte) (int, error) { return 0, os.ErrClosed }

// I3: once a line could not be written, no position is saved past it
// (spec review).
func TestTailResumeStopsSavingAfterOutputFails(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	var eb syncBuf
	r := &resumer{name: "default", path: persist.TailFile(dir, "default"), lockPath: persist.TailLock(dir, "default"), told: map[string]bool{}}
	l, ok, err := persist.TryLock(r.lockPath)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	r.lock, r.saving = l, true
	r.pos, _, _ = persist.LoadPositions(r.path, "wss://x/")
	tl := &tailer{o: out.New(errWriter{}), e: out.New(&eb), now: time.Now, loc: time.UTC, titles: map[string]string{}, res: r}
	tl.event(client.MessageApplied{Message: proto.Message{MessageID: "5", LogID: "5", RoomID: "general"}})
	tl.event(client.CheckpointMoved{UserID: "ada", RoomID: "general", C: 5})
	if !strings.Contains(eb.String(), "output failed") {
		t.Errorf("stderr:\n%s", eb.String())
	}
	if _, err := os.Stat(r.path); !os.IsNotExist(err) {
		t.Errorf("saved past a lost line: %v", err)
	}
}
