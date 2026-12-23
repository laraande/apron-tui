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

// waitCheckpoint waits, while the named tail runs, until user's room has
// checkpoint want in its positions file, and fails with the file's
// contents (or the read error) after 10 s. A stop right after a line
// prints can come before the line's checkpoint reaches the tailer, and
// the save on exit does not write what was dropped; a position after the
// first save waits for the save tick, up to saveEvery (BACKLOG, "tail
// --resume tests can stop before the last checkpoint is reported"). It
// waits for the value, not the file: some tests write the file first.
func waitCheckpoint(t *testing.T, stateDir, url, name, user, room, want string) {
	t.Helper()
	path := persist.TailFile(persist.ServerDir(stateDir, url), name)
	var lastErr error
	deadline := time.Now().Add(10 * time.Second)
	for {
		p, _, err := persist.LoadPositions(path, url)
		lastErr = err
		if err == nil {
			if p.Rooms(user)[room].Checkpoint == want {
				return
			}
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	b, rerr := os.ReadFile(path)
	t.Fatalf("%s's %s never reached checkpoint %q in %s (load: %v; read: %v):\n%s", user, room, want, path, lastErr, rerr, b)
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
	waitCheckpoint(t, state, srv.URL, "default", "ada", "general", "1724803200042")
	r.cancel()
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(r.stderr.String(), "tail: no saved position for #General; printing from now") {
		t.Errorf("stderr:\n%s", r.stderr)
	}
	// fix-tail-resume-busy F5: a tail that is not busy prints no busy
	// line, with no file (run 1) and with one that loads (run 2).
	if strings.Contains(r.stderr.String(), "another tail --resume") {
		t.Errorf("run 1: a busy line from a tail that is not busy:\n%s", r.stderr)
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
	waitCheckpoint(t, state, srv.URL, "default", "ada", "general", "1724803500000")
	r.cancel()
	r.wait(t)
	want := "00:01 #General <bob> two\n00:01 #General <bob> three\n00:05 #General <bob> four\n"
	if got := r.stdout.String(); got != want {
		t.Errorf("run 2 stdout:\n%s\nwant:\n%s", got, want)
	}
	if !strings.Contains(r.stderr.String(), "tail: resuming 1 room from the positions saved by --resume=default") {
		t.Errorf("stderr:\n%s", r.stderr)
	}
	if strings.Contains(r.stderr.String(), "another tail --resume") {
		t.Errorf("run 2: a busy line from a tail that is not busy:\n%s", r.stderr)
	}
	if f := tailFile(t, state, srv.URL, "default"); !strings.Contains(f, `"checkpoint": "1724803500000"`) {
		t.Errorf("file after run 2:\n%s", f)
	}
}

// A test that stops tail as soon as a line prints can stop it before the
// line's checkpoint reaches the tailer, and then reads an older position
// (BACKLOG, "tail --resume tests can stop before the last checkpoint is
// reported"). waitCheckpoint waits, while tail runs, until the file holds
// the position: a later one is written by the save tick, up to saveEvery
// later.
func TestWaitCheckpointSeesTheTickSave(t *testing.T) {
	srv := fakeserver.Start(t)
	state := filepath.Join(t.TempDir(), "state")
	r := startTailWith(t, tailOpts{stateDir: state, env: map[string]string{"APRON_TOKEN": "tok"}}, "--resume", srv.URL)
	c := srv.Accept()
	resumeSignIn(c, generalAt("100"))
	waitFor(t, r.stderr, "tail: live")
	c.Notify("message", msg("200", "200", "general", `{"user_id":"bob"}`, `,"body":{"text":"one"}`))
	c.Notify("message", msg("300", "300", "general", `{"user_id":"bob"}`, `,"body":{"text":"two"}`))
	waitFor(t, r.stdout, "two")
	waitCheckpoint(t, state, srv.URL, "default", "ada", "general", "300")
	// Saved while tail still runs: not the save on exit.
	if f := tailFile(t, state, srv.URL, "default"); !strings.Contains(f, `"checkpoint": "300"`) {
		t.Errorf("file before the stop:\n%s", f)
	}
	r.cancel()
	if code := r.wait(t); code != 0 {
		t.Errorf("exit %d", code)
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
	waitCheckpoint(t, state, srv.URL, "phone", "ada", "general", "300")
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
			// fix-tail-resume-busy F5: a tail that is not busy prints no busy line.
			if strings.Contains(r.stderr.String(), "another tail --resume") {
				t.Errorf("a busy line from a tail that is not busy:\n%s", r.stderr)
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
	waitCheckpoint(t, state, srv.URL, "default", "guest_3", "general", "100")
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

// A positions file over 4 MiB (an earlier build saved it: room ids have no
// length bound) does not stop tail --resume: it is discarded, said once,
// and replaced by the next save (docs/DESIGN.md §7.7).
func TestTailResumeOversizedFileReplaced(t *testing.T) {
	srv := fakeserver.Start(t)
	state := filepath.Join(t.TempDir(), "state")
	dir, err := persist.EnsureServerDir(state, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	path := persist.TailFile(dir, "default")
	big := `{"version":1,"address":"` + srv.URL + `","users":{"ada":{"rooms":{"` +
		strings.Repeat("r", 4<<20) + `":{"checkpoint":"1"}}}}}`
	if err := persist.WritePrivate(path, []byte(big)); err != nil {
		t.Fatal(err)
	}
	r := startTailWith(t, tailOpts{stateDir: state, env: map[string]string{"APRON_TOKEN": "tok"}}, "--resume", srv.URL)
	// Said before connecting; today tail exits 1 here instead.
	waitFor(t, r.stderr, path+" is larger than 4 MiB; it will be replaced")
	c := srv.Accept()
	resumeSignIn(c, generalAt("100"))
	waitFor(t, r.stderr, "tail: live")
	c.Notify("message", msg("200", "200", "general", `{"user_id":"bob"}`, `,"body":{"text":"x"}`))
	waitFor(t, r.stdout, "x")
	waitCheckpoint(t, state, srv.URL, "default", "ada", "general", "200")
	r.cancel()
	if code := r.wait(t); code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
	// fix-tail-resume-busy F5: a tail that is not busy prints no busy line.
	if strings.Contains(r.stderr.String(), "another tail --resume") {
		t.Errorf("a busy line from a tail that is not busy:\n%s", r.stderr)
	}
	if b, err := os.ReadFile(path); err != nil || len(b) >= len(big) {
		t.Errorf("file not replaced: %d bytes, %v", len(b), err)
	}
}

// F4: with another tail holding the lock, an oversized file is ignored,
// and left alone.
func TestTailResumeOversizedFileBusy(t *testing.T) {
	srv := fakeserver.Start(t)
	state := filepath.Join(t.TempDir(), "state")
	dir, err := persist.EnsureServerDir(state, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	path := persist.TailFile(dir, "default")
	big := `{"version":1,"address":"` + srv.URL + `","users":{"ada":{"rooms":{"` +
		strings.Repeat("r", 4<<20) + `":{"checkpoint":"1"}}}}}`
	if err := persist.WritePrivate(path, []byte(big)); err != nil {
		t.Fatal(err)
	}
	l, ok, err := persist.TryLock(persist.TailLock(dir, "default"))
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	defer l.Unlock()
	r := startTailWith(t, tailOpts{stateDir: state, env: map[string]string{"APRON_TOKEN": "tok"}}, "--resume", srv.URL)
	waitFor(t, r.stderr, "tail: another tail --resume=default runs for this server; this one saves no positions\n"+
		"tail: "+path+" is larger than 4 MiB; it is ignored")
	c := srv.Accept()
	resumeSignIn(c, generalAt("100"))
	waitFor(t, r.stderr, "tail: live")
	r.cancel()
	if code := r.wait(t); code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
	if n := strings.Count(r.stderr.String(), "another tail --resume=default runs for this server"); n != 1 {
		t.Errorf("busy line %d times, want once:\n%s", n, r.stderr)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != big {
		t.Errorf("file changed: %v", err)
	}
}

// F5: a save that leaves rooms out is warned of once, with the count
// (TestTailResumeNothingLeftOutNoWarning: a run that leaves none out says
// nothing).
func TestTailResumeLeftOutWarning(t *testing.T) {
	srv := fakeserver.Start(t)
	state := filepath.Join(t.TempDir(), "state")
	dir, err := persist.EnsureServerDir(state, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	path := persist.TailFile(dir, "default")
	// Just under the limit as stored compactly; the save writes it
	// indented, with the room that moves, and it no longer fits. The long
	// room is the signed-in user's, as only those are counted (N139); it
	// holds a read cursor only, which tail never forgets.
	long := strings.Repeat("r", 4<<20-200)
	body := `{"version":1,"address":"` + srv.URL + `","users":{"ada":{"rooms":{"` + long + `":{"read":"1"}}}}}`
	if len(body) >= 4<<20 {
		t.Fatalf("stored file %d bytes", len(body))
	}
	if err := persist.WritePrivate(path, []byte(body)); err != nil {
		t.Fatal(err)
	}
	r := startTailWith(t, tailOpts{stateDir: state, env: map[string]string{"APRON_TOKEN": "tok"}}, "--resume", srv.URL)
	c := srv.Accept()
	resumeSignIn(c, generalAt("100"))
	waitFor(t, r.stderr, "tail: live")
	c.Notify("message", msg("200", "200", "general", `{"user_id":"bob"}`, `,"body":{"text":"x"}`))
	waitFor(t, r.stdout, "x")
	c.Notify("message", msg("201", "201", "general", `{"user_id":"bob"}`, `,"body":{"text":"y"}`))
	waitFor(t, r.stdout, "y")
	r.cancel()
	if code := r.wait(t); code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
	want := "tail: warning: the positions of 1 rooms with long ids were not saved: the file would pass 4 MiB"
	if n := strings.Count(r.stderr.String(), want); n != 1 {
		t.Errorf("warning said %d times, want 1; stderr:\n%.2000s", n, r.stderr)
	}
}

// F5: a save that leaves rooms out and then fails to write still says
// they were left out: the rooms are gone from memory, so no later save
// leaves them out again to say it.
func TestTailResumeLeftOutWarningOnFailedSave(t *testing.T) {
	srv := fakeserver.Start(t)
	state := filepath.Join(t.TempDir(), "state")
	dir, err := persist.EnsureServerDir(state, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	path := persist.TailFile(dir, "default")
	long := strings.Repeat("r", 4<<20-200)
	body := `{"version":1,"address":"` + srv.URL + `","users":{"ada":{"rooms":{"` + long + `":{"read":"1"}}}}}`
	if err := persist.WritePrivate(path, []byte(body)); err != nil {
		t.Fatal(err)
	}
	r := startTailWith(t, tailOpts{stateDir: state, env: map[string]string{"APRON_TOKEN": "tok"}}, "--resume", srv.URL)
	c := srv.Accept()
	// tail has read the file. A folder in its place, not empty, makes
	// every save's last step (the rename) fail: each one leaves the long
	// room out, then fails.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(path, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	resumeSignIn(c, generalAt("100"))
	waitFor(t, r.stderr, "tail: live")
	c.Notify("message", msg("200", "200", "general", `{"user_id":"bob"}`, `,"body":{"text":"x"}`))
	waitFor(t, r.stdout, "x")
	waitFor(t, r.stderr, "could not save the positions")
	r.cancel()
	if code := r.wait(t); code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
	want := "tail: warning: the positions of 1 rooms with long ids were not saved: the file would pass 4 MiB"
	if n := strings.Count(r.stderr.String(), want); n != 1 {
		t.Errorf("warning said %d times, want 1; stderr:\n%.2000s", n, r.stderr)
	}
}

// F5: a save that leaves nothing out says nothing of it.
func TestTailResumeNothingLeftOutNoWarning(t *testing.T) {
	srv := fakeserver.Start(t)
	state := filepath.Join(t.TempDir(), "state")
	dir, err := persist.EnsureServerDir(state, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	path := persist.TailFile(dir, "default")
	r := startTailWith(t, tailOpts{stateDir: state, env: map[string]string{"APRON_TOKEN": "tok"}}, "--resume", srv.URL)
	c := srv.Accept()
	resumeSignIn(c, generalAt("100"))
	waitFor(t, r.stderr, "tail: live")
	c.Notify("message", msg("200", "200", "general", `{"user_id":"bob"}`, `,"body":{"text":"x"}`))
	waitFor(t, r.stdout, "x")
	r.cancel()
	if code := r.wait(t); code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
	if b, err := os.ReadFile(path); err != nil || len(b) == 0 {
		t.Fatalf("nothing saved: %v", err)
	}
	if strings.Contains(r.stderr.String(), "were not saved") {
		t.Errorf("warned with nothing left out; stderr:\n%.2000s", r.stderr)
	}
}

// F5: a user entry of a user id near 4 MiB that holds nothing is removed
// by the save: the save succeeds and says nothing was left out.
func TestTailResumeEmptyHugeUserSavesNoWarning(t *testing.T) {
	srv := fakeserver.Start(t)
	state := filepath.Join(t.TempDir(), "state")
	dir, err := persist.EnsureServerDir(state, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	path := persist.TailFile(dir, "default")
	// Within the limit as written; with the signed-in user's entry and
	// the indentation of a save, over it.
	head := `{"version":1,"address":"` + srv.URL + `","users":{"`
	tail := `":{"rooms":{}}}}`
	long := strings.Repeat("u", 4<<20-len(head)-len(tail))
	if err := persist.WritePrivate(path, []byte(head+long+tail)); err != nil {
		t.Fatal(err)
	}
	r := startTailWith(t, tailOpts{stateDir: state, env: map[string]string{"APRON_TOKEN": "tok"}}, "--resume", srv.URL)
	c := srv.Accept()
	resumeSignIn(c, generalAt("100"))
	waitFor(t, r.stderr, "tail: live")
	c.Notify("message", msg("200", "200", "general", `{"user_id":"bob"}`, `,"body":{"text":"x"}`))
	waitFor(t, r.stdout, "x")
	waitCheckpoint(t, state, srv.URL, "default", "ada", "general", "200")
	r.cancel()
	if code := r.wait(t); code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
	if s := r.stderr.String(); strings.Contains(s, "were not saved") || strings.Contains(s, "could not save") {
		t.Errorf("warned about a save that fits; stderr:\n%.2000s", s)
	}
	if b, err := os.ReadFile(path); err != nil || len(b) > 4<<20 || strings.Contains(string(b), long) {
		t.Errorf("the huge empty user stayed (%d bytes, %v)", len(b), err)
	}
	// The signed-in user's room was saved, not dropped with the empty one.
	p, how, err := persist.LoadPositions(path, srv.URL)
	if err != nil || how != persist.Loaded {
		t.Fatalf("load: %v, %v", how, err)
	}
	saved := false
	for _, u := range p.Users() {
		saved = saved || p.Rooms(u)["general"].Checkpoint != ""
	}
	if !saved {
		t.Errorf("general has no saved position; users %v", p.Users())
	}
}

// A busy tail --resume says it starts from the saved positions only when
// the file has read and is used: a newer file is not used, a file that
// is not a positions file is ignored, and a file that cannot be read
// ends tail (docs/briefs/fix-tail-resume-busy.md, F2-F4). The lock is
// held by the test, so openResume meets o.Busy with each file.
func TestTailResumeBusyFileNotUsed(t *testing.T) {
	const (
		busy    = "another tail --resume=default runs for this server"
		promise = "this one starts from the saved positions"
		ignored = "tail: another tail --resume=default runs for this server; this one saves no positions\n"
	)
	for _, tc := range []struct {
		name string
		says string
		code int
	}{
		{"newer", "was written by a newer apron-tui; printing from now, and saving no positions", 0},
		{"invalid", "is not a positions file of this server; it is ignored", 0},
		{"unreadable", "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			state := filepath.Join(t.TempDir(), "state")
			dir, err := persist.EnsureServerDir(state, srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			path := persist.TailFile(dir, "default")
			switch tc.name {
			case "newer":
				err = persist.WritePrivate(path, []byte(`{"version":2,"users":{}}`))
			case "invalid":
				err = persist.WritePrivate(path, []byte(`{"version":1`))
			default:
				// A directory in the file's place: its read fails.
				err = os.Mkdir(path, 0o700)
			}
			if err != nil {
				t.Fatal(err)
			}
			says := tc.says
			if tc.name == "invalid" {
				// C3: the busy line comes first, next to the "is ignored" line.
				says = ignored + "tail: " + path + " " + tc.says
			}
			if tc.name == "unreadable" {
				// F4: today's read error, as openResume prints it.
				_, _, rerr := persist.LoadPositions(path, srv.URL)
				if rerr == nil {
					t.Fatal("the directory reads")
				}
				says = "tail: " + rerr.Error() + "\n"
			}
			l, ok, err := persist.TryLock(persist.TailLock(dir, "default"))
			if err != nil || !ok {
				t.Fatal(ok, err)
			}
			defer l.Unlock()
			r := startTailWith(t, tailOpts{stateDir: state, env: map[string]string{"APRON_TOKEN": "tok"}}, "--resume", srv.URL)
			waitFor(t, r.stderr, says)
			if tc.code == 0 {
				c := srv.Accept()
				resumeSignIn(c, generalAt("100"))
				waitFor(t, r.stderr, "tail: live")
				r.cancel()
			}
			if code := r.wait(t); code != tc.code {
				t.Errorf("exit %d, want %d", code, tc.code)
			}
			got := r.stderr.String()
			if strings.Contains(got, promise) {
				t.Errorf("the busy line promises saved positions that are not used:\n%s", got)
			}
			if tc.name == "invalid" {
				if strings.Count(got, busy) != 1 || !strings.Contains(got, ignored) {
					t.Errorf("want the busy line once, as %q:\n%s", ignored, got)
				}
			} else if strings.Contains(got, busy) {
				t.Errorf("a busy line for a file that is not used:\n%s", got)
			}
		})
	}
}

// F1: a busy tail whose file loads says it starts from the saved
// positions, starts from them, and saves none
// (docs/briefs/fix-tail-resume-busy.md).
func TestTailResumeBusyFileLoaded(t *testing.T) {
	srv := fakeserver.Start(t)
	state := filepath.Join(t.TempDir(), "state")
	dir, err := persist.EnsureServerDir(state, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	path := persist.TailFile(dir, "default")
	pre := `{"version":1,"address":"` + srv.URL + `","users":{"ada":{"rooms":{"general":{"checkpoint":"100"}}}}}`
	if err := persist.WritePrivate(path, []byte(pre)); err != nil {
		t.Fatal(err)
	}
	l, ok, err := persist.TryLock(persist.TailLock(dir, "default"))
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	defer l.Unlock()
	r := startTailWith(t, tailOpts{stateDir: state, env: map[string]string{"APRON_TOKEN": "tok"}}, "--resume", srv.URL)
	waitFor(t, r.stderr, "tail: another tail --resume=default runs for this server; this one starts from the saved positions but saves none\n")
	c := srv.Accept()
	resumeSignIn(c, generalAt("300"))
	hr := c.Expect("history")
	if !strings.Contains(string(hr.Params), `"after":"101","before":"300"`) {
		t.Errorf("history %s, want it from the saved checkpoint", hr.Params)
	}
	c.Reply(hr.ID, `{"messages":[`+msg("200", "200", "general", `{"user_id":"bob"}`, `,"body":{"text":"missed"}`)+
		`],"first_log_id":"101","last_log_id":"300","more":false,"latest_log_id":"300","history_log_id":"1"}`)
	waitFor(t, r.stdout, "missed")
	r.cancel()
	if code := r.wait(t); code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
	if n := strings.Count(r.stderr.String(), "another tail --resume=default runs for this server"); n != 1 {
		t.Errorf("busy line %d times, want once:\n%s", n, r.stderr)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != pre {
		t.Errorf("file changed (%v):\n%s", err, b)
	}
}

// N139: tail names the signed-in user as live: a save that drops only
// another user's rooms keeps its own, longer as they are, and warns of
// nothing.
func TestTailResumeKeepsLiveUserRooms(t *testing.T) {
	srv := fakeserver.Start(t)
	state := filepath.Join(t.TempDir(), "state")
	dir, err := persist.EnsureServerDir(state, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	path := persist.TailFile(dir, "default")
	mine, dead := strings.Repeat("m", 5<<19), strings.Repeat("d", 3<<19-300)
	body := `{"version":1,"address":"` + srv.URL + `","users":{"ada":{"rooms":{"` + mine + `":{"read":"1"}}},"bob":{"rooms":{"` + dead + `":{"checkpoint":"1"}}}}}`
	if len(body) >= 4<<20 {
		t.Fatalf("stored file %d bytes", len(body))
	}
	if err := persist.WritePrivate(path, []byte(body)); err != nil {
		t.Fatal(err)
	}
	r := startTailWith(t, tailOpts{stateDir: state, env: map[string]string{"APRON_TOKEN": "tok"}}, "--resume", srv.URL)
	c := srv.Accept()
	resumeSignIn(c, generalAt("100"))
	waitFor(t, r.stderr, "tail: live")
	c.Notify("message", msg("200", "200", "general", `{"user_id":"bob"}`, `,"body":{"text":"x"}`))
	waitFor(t, r.stdout, "x")
	r.cancel()
	if code := r.wait(t); code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
	p, how, err := persist.LoadPositions(path, srv.URL)
	if err != nil || how != persist.Loaded {
		t.Fatalf("%v, %v", how, err)
	}
	if ada := p.Rooms("ada"); ada[mine].Read != "1" || ada["general"].Checkpoint != "200" || len(p.Rooms("bob")) != 0 {
		t.Errorf("ada kept %d rooms, bob %d: want ada 2, bob 0", len(ada), len(p.Rooms("bob")))
	}
	if strings.Contains(r.stderr.String(), "were not saved") {
		t.Errorf("warned of another user's rooms; stderr:\n%.2000s", r.stderr)
	}
}

// N139, N70: after a user_id change mid-run the new id is the live one:
// the old id's rooms go first, though the new id's are longer.
func TestN70_TailNewUserIDIsLive(t *testing.T) {
	sd := filepath.Join(t.TempDir(), "state")
	const addr = "wss://chat.example/ws"
	dir, err := persist.EnsureServerDir(sd, addr)
	if err != nil {
		t.Fatal(err)
	}
	path := persist.TailFile(dir, "default")
	mine, old := strings.Repeat("m", 5<<19), strings.Repeat("o", 3<<19-200)
	body := `{"version":1,"address":"` + addr + `","users":{"ada2":{"rooms":{"` + mine + `":{"read":"1"}}},"ada":{"rooms":{"` + old + `":{"read":"1"}}}}}`
	if len(body) >= 4<<20 {
		t.Fatalf("stored file %d bytes", len(body))
	}
	if err := persist.WritePrivate(path, []byte(body)); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr syncBuf
	o, e := out.New(&stdout), out.New(&stderr)
	res, code := openResume(sd, addr, "default", e)
	if code != 0 {
		t.Fatalf("open: %d %s", code, &stderr)
	}
	defer res.release()
	tl := &tailer{o: o, e: e, res: res, now: time.Now, loc: time.UTC}
	tl.event(client.SignedIn{You: proto.User{UserID: "ada"}})
	tl.event(client.IdentityChanged{You: proto.User{UserID: "ada2"}, Previous: "ada", SameAccount: true})
	tl.event(client.CheckpointMoved{UserID: "ada2", RoomID: "general", C: 200})
	tl.flush()
	p, how, err := persist.LoadPositions(path, addr)
	if err != nil || how != persist.Loaded {
		t.Fatalf("%v, %v", how, err)
	}
	if got := p.Rooms("ada2"); got[mine].Read != "1" || got["general"].Checkpoint != "200" || len(p.Rooms("ada")) != 0 {
		t.Errorf("ada2 kept %d rooms, ada %d: want ada2 2, ada 0", len(got), len(p.Rooms("ada")))
	}
}

// N139: at each form of a change of identity, the save of the previous
// user's unsaved positions already has the new user_id as the live one:
// passing the limit, it drops the previous user's rooms, though the new
// user's are longer, and warns of nothing.
func TestN139_TailChangeOfIdentitySaveKeepsNewUser(t *testing.T) {
	const addr = "wss://chat.example/ws"
	for _, c := range []struct {
		name   string
		change client.Event
	}{
		{"another account at a sign-in", client.SignedIn{You: proto.User{UserID: "ada2"}, Previous: "ada"}},
		{"another account in a connection", client.IdentityChanged{You: proto.User{UserID: "ada2"}, Previous: "ada"}},
		{"same account (N70)", client.IdentityChanged{You: proto.User{UserID: "ada2"}, Previous: "ada", SameAccount: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			sd := filepath.Join(t.TempDir(), "state")
			dir, err := persist.EnsureServerDir(sd, addr)
			if err != nil {
				t.Fatal(err)
			}
			path := persist.TailFile(dir, "default")
			mine, old := strings.Repeat("m", 5<<19), strings.Repeat("o", 3<<19-200)
			body := `{"version":1,"address":"` + addr + `","users":{"ada2":{"rooms":{"` + mine + `":{"read":"1"}}},"ada":{"rooms":{"` + old + `":{"read":"1"}}}}}`
			if len(body) >= 4<<20 {
				t.Fatalf("stored file %d bytes", len(body))
			}
			if err := persist.WritePrivate(path, []byte(body)); err != nil {
				t.Fatal(err)
			}
			var stdout, stderr syncBuf
			o, e := out.New(&stdout), out.New(&stderr)
			res, code := openResume(sd, addr, "default", e)
			if code != 0 {
				t.Fatalf("open: %d %s", code, &stderr)
			}
			defer res.release()
			now := time.Now()
			res.last = now // the next save waits saveEvery
			tl := &tailer{o: o, e: e, res: res, now: func() time.Time { return now }, loc: time.UTC}
			tl.event(client.SignedIn{You: proto.User{UserID: "ada"}})
			tl.event(client.CheckpointMoved{UserID: "ada", RoomID: "general", C: 200})
			if !res.dirty {
				t.Fatal("nothing unsaved at the change")
			}
			tl.event(c.change)
			if res.dirty {
				t.Error("the change saved nothing")
			}
			p, how, err := persist.LoadPositions(path, addr)
			if err != nil || how != persist.Loaded {
				t.Fatalf("%v, %v", how, err)
			}
			if got := p.Rooms("ada2"); got[mine].Read != "1" {
				t.Errorf("the new user lost its room (ada kept %d)", len(p.Rooms("ada")))
			}
			if got := p.Rooms("ada"); len(got) != 1 || got["general"].Checkpoint != "200" {
				t.Errorf("ada kept %d rooms: want only the unsaved one", len(got))
			}
			if strings.Contains(stderr.String(), "were not saved") {
				t.Errorf("warned of the previous user's rooms:\n%.2000s", &stderr)
			}
		})
	}
}
