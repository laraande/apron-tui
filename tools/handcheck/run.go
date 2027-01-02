package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// runner plays a scenario against a fresh server and fresh client files.
type runner struct {
	c          *conf
	rex        *rexDriver
	out        io.Writer
	in         *bufio.Reader
	stepMode   bool
	ref        string // -ref: build the client at this branch of the checkout
	clientDesc string // for the report
	commit     string // the client's commit, when built at -ref or -pr
	timeout    time.Duration
	cols       int
	rows       int

	dir, config, state string
	client             string
	listen, address    string
	logPath            string
	serverBlock        string
	serverWait         time.Duration // how long `server restart` waits (0: serverRestartWait)

	base   string        // the cache directory: run/, server/, reports/
	checks []checkReport // what the report shows, one per check (and setup)

	judged string // the HTML of the screen the last check was judged on
	// records are the terminal's program status records the last status
	// check saw, as rex gave them.
	records string

	rec       *recorder           // the run's frames
	seq       int                 // the number of the step playing
	stepFrame int                 // the frame ID of the step's judged or failed screen
	inputWait time.Duration       // how long a step that sends input waits for the screen to change
	sleep     func(time.Duration) // how a sign-in waits out a server's retry_after (nil: time.Sleep)

	panes map[string]string // pane → block
	// startedAt is, by pane, the last frame ID before its latest start, or
	// before its latest `size` step while its client ran.
	startedAt map[string]int
	sizes     map[string]paneSize // pane → the size its last `size` step set
	actors    map[string]*actor
	rooms     map[string]string          // title → room id
	members   map[string]map[string]bool // room id → actor names in it
	meKind    string
	meID      string

	secrets    []string // every sign-in code and token (the write token of a shared file or a terminal embed too) the run handled: never published
	serverRepo string
}

// result is one check's outcome.
type result struct {
	label string
	err   error
	ran   bool
}

func (r *runner) ph(extra map[string]string) map[string]string {
	m := map[string]string{
		"bin": r.client, "config": r.config, "state": r.state,
		"address": r.address, "listen": r.listen,
	}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

// prepare makes the run's directory, builds both programs, and starts the
// server in its pane.
func (r *runner) prepare(checkout string, steps []step) error {
	base, err := handcheckBase()
	if err != nil {
		return err
	}
	r.base = base
	// Panes of the window's last run still use its files: close them
	// first.
	if err := r.rex.clear(); err != nil {
		return err
	}
	// The window's own run directory: another session's run, in its own
	// window, keeps its files.
	if r.dir, err = freshRunDir(base, r.rex.window); err != nil {
		return err
	}
	r.config, r.state = filepath.Join(r.dir, "config"), filepath.Join(r.dir, "state")
	// Before anything runs the client (login too): it must not reach the
	// user's own files.
	if err := r.checkEnv(r.clientEnv()); err != nil {
		return err
	}
	if r.ref != "" {
		var commit string
		fmt.Fprintln(r.out, "building the client at", r.ref, "from", checkout)
		if r.client, commit, err = buildClientAt(checkout, r.ref, r.c.vals["client-build"][0], filepath.Join(base, "client")); err != nil {
			return err
		}
		r.clientDesc = r.ref + " (" + commit[:12] + ") in " + checkout
		r.commit = commit
	} else {
		fmt.Fprintln(r.out, "building the client in", checkout)
		if r.client, err = buildClient(checkout, r.c.vals["client-build"][0], r.dir); err != nil {
			return err
		}
		r.clientDesc = checkout + " as it is"
	}
	repo := r.c.vals["server-repo"][0]
	if !filepath.IsAbs(repo) {
		repo = filepath.Join(r.c.root, repo)
	}
	r.serverRepo = repo
	fmt.Fprintln(r.out, "building the server at", r.c.vals["server-commit"][0], "from", repo)
	srv, err := buildServer(repo, r.c.vals["server-commit"][0], r.c.vals["server-build"][0], filepath.Join(base, "server"))
	if err != nil {
		return err
	}
	if r.listen, err = freePort(); err != nil {
		return err
	}
	r.address = "ws://" + r.listen + r.c.vals["server-path"][0]
	r.logPath = filepath.Join(r.dir, "server.log")
	args := append(expand(r.c.vals["server-args"], r.ph(nil)), serverFlags(steps)...)
	if r.serverBlock, err = r.rex.startServer(serverArgv(r.logPath, srv, args)); err != nil {
		return err
	}
	return waitTCP(r.listen, 15*time.Second)
}

// isRestart reports whether s is `server restart`, a step that plays,
// and not flags for the server's command line.
func isRestart(s step) bool {
	return s.cmd == "server" && len(s.args) == 1 && s.args[0] == "restart"
}

// serverFlags are the flags the scenario's `server` steps add to the
// server's command line (every `server` step but `server restart`).
func serverFlags(steps []step) []string {
	var args []string
	for _, s := range steps {
		if s.cmd == "server" && !isRestart(s) {
			args = append(args, s.args...)
		}
	}
	return args
}

// restartLine is the line the server's pane writes, to the pane and the
// log, when it starts the server again after a Ctrl-C.
const restartLine = "handcheck: the server stopped on Ctrl-C; starting it again, with an empty store"

// serverArgv is the server pane's command: the server srv with args, its
// output shown in the pane and appended to logPath, from which the
// runner reads email sign-in codes and the report the log. The server
// runs in a loop that starts it again, on the same address and with
// nothing in it (--store memory, which a scenario can't change), after
// an interrupt (Ctrl-C, which `server restart` presses): the trap only
// notes it, so the shell lives on while the server ends. tee -i ignores
// the interrupt, so the server's shutdown lines reach the log too. A server that ends by itself, such as
// on a bad flag, is not started again. Closing the pane stops it all.
func serverArgv(logPath, srv string, args []string) []string {
	const loop = `trap 'again=1' INT
while :; do
	again=
	"$@" 2>&1 | tee -i -a "$HC_LOG"
	[ -n "$again" ] || break
	echo "$HC_RESTART" | tee -a "$HC_LOG"
done`
	return append([]string{"/usr/bin/env", "HC_LOG=" + logPath, "HC_RESTART=" + restartLine, "/bin/sh", "-c", loop, "sh", srv}, args...)
}

// serverRestartWait is how long `server restart` waits for the server to
// start again: aprond's graceful shutdown alone may take 10 s.
const serverRestartWait = 20 * time.Second

// restartServer plays `server restart`: it presses Ctrl-C in the
// server's pane, whose loop (serverArgv) starts the server again on the
// same address with an empty store, and waits for the restart line,
// written after the step began, and for the new server to listen. A
// client keeps its stored token, which the new server refuses: the step
// signs the account out. The runner first forgets the old server's
// users, rooms and account (closing their connections, which the old
// server's shutdown would otherwise wait for), so later `me`, `user`
// and `room` steps set them up again.
func (r *runner) restartServer() error {
	wait := r.serverWait
	if wait == 0 {
		wait = serverRestartWait
	}
	var off int64
	if fi, err := os.Stat(r.logPath); err == nil {
		off = fi.Size()
	}
	r.closeActors()
	r.actors = map[string]*actor{}
	r.rooms = map[string]string{}
	r.members = map[string]map[string]bool{}
	r.meKind, r.meID = "", ""
	if err := r.rex.keys(r.serverBlock, []string{"ctrl+c"}); err != nil {
		return err
	}
	end := time.Now().Add(wait)
	for !logHas(r.logPath, off, restartLine) {
		if time.Now().After(end) {
			return fmt.Errorf("the server did not start again within %s of ctrl+c (see its pane)", wait)
		}
		time.Sleep(100 * time.Millisecond)
	}
	return waitTCP(r.listen, wait)
}

// logHas reports whether the log, from off, holds a whole line text.
func logHas(path string, off int64, text string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return false
	}
	data, err := io.ReadAll(io.LimitReader(f, 16<<20))
	if err != nil {
		return false
	}
	return strings.Contains("\n"+string(data), "\n"+text+"\n")
}

func freePort() (string, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	defer l.Close()
	return l.Addr().String(), nil
}

func waitTCP(addr string, d time.Duration) error {
	end := time.Now().Add(d)
	for {
		c, err := net.DialTimeout("tcp", addr, time.Second)
		if err == nil {
			c.Close()
			return nil
		}
		if time.Now().After(end) {
			return fmt.Errorf("the server did not listen on %s within %s (see its pane)", addr, d)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// play runs the steps and reports each check. Setup steps before the
// first check report as "setup". The first failure stops the run: later
// checks build on the earlier ones.
func (r *runner) play(steps []step) []result {
	results := []result{{label: "setup", ran: true}}
	cur := &results[0]
	r.rec = newRecorder()
	r.checks = []checkReport{{Label: "setup", Status: "pass"}}
	failed := false
	for _, s := range steps {
		if s.cmd == "check" {
			if failed {
				results = append(results, result{label: s.args[0]})
				r.checks = append(r.checks, checkReport{Label: s.args[0], Status: "notrun"})
				continue
			}
			r.report(*cur)
			results = append(results, result{label: s.args[0], ran: true})
			r.checks = append(r.checks, checkReport{Label: s.args[0], Status: "pass"})
			cur = &results[len(results)-1]
			fmt.Fprintf(r.out, "\n▶ %s\n", s.args[0])
			continue
		}
		if failed || (s.cmd == "server" && !isRestart(s)) {
			continue
		}
		if r.stepMode {
			fmt.Fprintf(r.out, "  next: %s  (%s) — Enter runs it ", s, s.pos)
			_, _ = r.in.ReadString('\n') // Enter, or end of input
		} else {
			fmt.Fprintf(r.out, "  %s\n", s)
		}
		r.seq++
		r.stepFrame = 0
		err := r.do(s)
		r.snapAfter(s, err)
		r.record(s, err)
		r.judged = "" // a later step that fails before it looks shows no screen
		if err != nil {
			cur.err = fmt.Errorf("%s: %s: %w", s.pos, s, err)
			failed = true
		}
	}
	r.report(*cur)
	return results
}

// record adds a step to the report: with the screen a check was judged
// on, and the pane's screen for a client step that failed.
func (r *runner) record(s step, err error) {
	c := &r.checks[len(r.checks)-1]
	sh := shot{Pos: s.pos, Step: s.String(), Pane: s.pane, FrameID: r.stepFrame}
	defer func() { sh.Screen = redraw(sh.raw); c.Steps = append(c.Steps, sh) }()
	if err != nil {
		c.Status = "fail"
		sh.Err = errText(err)
	}
	judged := judgedCmds[s.cmd]
	switch b, ok := r.panes[s.pane]; {
	case judged && r.judged != "":
		sh.raw = r.judged // the very screen it was judged on
	case ok && clientCmds[s.cmd] && err != nil:
		if h, cerr := r.rex.capture(b, true); cerr == nil {
			sh.raw = h
		}
	}
}

// errText is a step's error without the screen it quotes (the report
// shows the screen itself).
func errText(err error) string {
	t, _, _ := strings.Cut(err.Error(), "; the screen was")
	return t
}

// snapAfter adds the step's frames to the recording: after a step that
// sends input, the panes as they are; for a failed step, the screen it
// failed on (a check's own frames are kept while it waits, in expect).
func (r *runner) snapAfter(s step, err error) {
	judged := judgedCmds[s.cmd]
	var f *frame
	switch {
	case judged && err != nil && r.judged != "":
		f = r.pin(s, r.judged)
	case judged:
		return
	case clientCmds[s.cmd]:
		// The client redraws a moment after the input: wait for the change,
		// a short while, so the frame is this step's.
		end := time.Now().Add(r.inputWait)
		for f = r.snap(s, "", err != nil); f == nil && time.Now().Before(end); f = r.snap(s, "", false) {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if f != nil && err != nil {
		f.Failed, f.Err = true, errText(err)
		r.stepFrame = f.ID
	}
}

func (r *runner) report(res result) {
	if res.err != nil {
		fmt.Fprintf(r.out, "✗ FAIL %s\n%v\n", res.label, res.err)
	} else if res.label != "setup" {
		fmt.Fprintf(r.out, "✓ PASS %s\n", res.label)
	}
}

func (r *runner) do(s step) error {
	switch s.cmd {
	case "server":
		if !isRestart(s) {
			return nil // flags, on the server's command line already
		}
		return r.restartServer()
	case "me":
		return r.doMe(s.args)
	case "user":
		return r.doUser(s.args)
	case "room":
		return r.doRoom(s.args)
	case "post":
		return r.doPost(s.args)
	case "share":
		return r.doShare(s.args)
	case "embed":
		return r.doEmbed(s.args)
	case "read":
		return r.doRead(s.args)
	case "cursor":
		return r.doCursor(s.args)
	case "typing":
		return r.doTyping(s.args)
	case "pause":
		fmt.Fprint(r.out, "  paused — look at the panes, then press Enter ")
		_, _ = r.in.ReadString('\n') // Enter, or end of input
		return nil
	case "servers-entry":
		return r.doServersEntry(s.args[0])
	case "start":
		return r.doStart(s.pane, len(s.args) == 1)
	case "size":
		z, _ := parseSize(s.args[0]) // validate checked its form
		return r.doSize(s.pane, z)
	case "quit":
		return r.doQuit(s.pane)
	}
	block, ok := r.panes[s.pane]
	if !ok {
		return fmt.Errorf("pane %s has not been started", s.pane)
	}
	switch s.cmd {
	case "key":
		return r.rex.keys(block, s.args)
	case "type":
		return r.rex.send(block, s.args[0])
	case "see", "see-not", "seen", "row", "status":
		return r.expect(block, s)
	}
	return fmt.Errorf("unknown command")
}

// newActor connects for a user or the client's account.
func (r *runner) newActor(name string) (*actor, error) {
	a, err := connect(name, r.address)
	if a != nil {
		a.secret = r.addSecret
		a.pause = func(d time.Duration, why string) {
			fmt.Fprintf(r.out, "    %s: %s; waiting %s and asking again\n", name, why, d)
			if r.sleep != nil {
				r.sleep(d)
			} else {
				time.Sleep(d)
			}
		}
	}
	return a, err
}

// addSecret notes a sign-in code or token, for the publish step to
// replace wherever it shows.
func (r *runner) addSecret(s string) {
	if s != "" && !slices.Contains(r.secrets, s) {
		r.secrets = append(r.secrets, s)
	}
}

func (r *runner) doUser(a []string) error {
	if r.actors[a[0]] != nil {
		return fmt.Errorf("user %s is already set up", a[0])
	}
	act, err := r.newActor(a[0])
	if err != nil {
		return err
	}
	form, id, _ := userForm(a)
	if form[1] == "guest" {
		display := form[0]
		if len(form) > 2 {
			display = form[2]
		}
		err = act.guest(display, id)
	} else {
		_, err = act.email(form[2], id, r.codeFor())
	}
	if err == nil && id != "" && act.userID != id {
		err = fmt.Errorf("user %s: asked for user_id %q, the server gave %q (taken, or not one it accepts)", a[0], id, act.userID)
	}
	if err != nil {
		act.close()
		return err
	}
	r.actors[a[0]] = act
	return nil
}

// doMe sets up the client's account. An email account is signed in
// here, and its connection stays open as the actor "me", so `post me`
// and `room … by me` act as the same user on another client (one
// sign-in: aprond emails one address at most once in 30 s). A guest
// account is signed in by the client, so it has no actor.
func (r *runner) doMe(a []string) error {
	if r.meKind != "" {
		return fmt.Errorf("the client's account is already set up")
	}
	env := r.clientEnv()
	if err := r.checkEnv(env); err != nil {
		return err
	}
	var cmd *exec.Cmd
	var me *actor
	if a[0] == "guest" {
		name := "Me"
		if len(a) > 1 {
			name = a[1]
		}
		argv := expand(r.c.vals["login-guest"], r.ph(map[string]string{"name": name}))
		cmd = exec.Command(argv[0], argv[1:]...)
	} else {
		act, err := r.newActor("me")
		if err != nil {
			return err
		}
		tok, err := act.email(a[1], "", r.codeFor())
		if err != nil {
			act.close()
			return err
		}
		argv := expand(r.c.vals["login-token"], r.ph(nil))
		cmd = exec.Command(argv[0], argv[1:]...)
		cmd.Stdin = strings.NewReader(tok + "\n")
		me = act
	}
	cmd.Env = append(os.Environ(), env...)
	if out, err := cmd.CombinedOutput(); err != nil {
		if me != nil {
			me.close()
		}
		return fmt.Errorf("storing the account: %w\n%s", err, out)
	}
	if me != nil {
		r.meID = me.userID
		r.actors["me"] = me
	}
	r.meKind = a[0]
	return nil
}

// needMeEmail is the error of a step that names me without `me email`.
func (r *runner) needMeEmail() error {
	if r.meKind == "guest" {
		return fmt.Errorf("me needs `me email …` before it: a guest account is signed in by the client, with a new user id on every start")
	}
	return fmt.Errorf("me needs `me email …` before it")
}

// clientEnv is the client's environment, checked to point into the
// run's directory.
func (r *runner) clientEnv() []string {
	return expand(r.c.vals["client-env"], r.ph(nil))
}

func (r *runner) checkEnv(env []string) error {
	for _, kv := range env {
		_, v, _ := strings.Cut(kv, "=")
		if strings.ContainsRune(v, filepath.ListSeparator) {
			return fmt.Errorf("client-env %s is a list of paths; give one path in the run's directory", kv)
		}
		rel, err := filepath.Rel(r.dir, filepath.Clean(v))
		if err != nil || !filepath.IsAbs(v) || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("client-env %s is outside the run's directory %s; refusing to start the client", kv, r.dir)
		}
	}
	return nil
}

// codeFor returns a function that waits for the server's log to carry an
// email sign-in code for an address, on a line written after now.
func (r *runner) codeFor() func(addr string) (string, error) {
	off := int64(0)
	if fi, err := os.Stat(r.logPath); err == nil {
		off = fi.Size()
	}
	match, field := r.c.vals["code-match"][0], r.c.vals["code-match"][1]
	return func(addr string) (string, error) {
		end := time.Now().Add(10 * time.Second)
		for time.Now().Before(end) {
			if code, ok := findCode(r.logPath, off, match, field, addr); ok {
				r.addSecret(code)
				return code, nil
			}
			time.Sleep(100 * time.Millisecond)
		}
		return "", fmt.Errorf("no sign-in code for %s in the server's log", addr)
	}
}

// findCode reads the log from off for a line with match, to=addr and
// field=CODE.
func findCode(path string, off int64, match, field, addr string) (string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return "", false
	}
	data, err := io.ReadAll(io.LimitReader(f, 16<<20))
	if err != nil {
		return "", false
	}
	// Only whole lines: the log is written through a pipe, so its last
	// line may be half there.
	if j := strings.LastIndexByte(string(data), '\n'); j >= 0 {
		data = data[:j]
	} else {
		return "", false
	}
	for _, l := range strings.Split(string(data), "\n") {
		if !strings.Contains(l, match) || logField(l, "to") != addr {
			continue
		}
		if c := logField(l, strings.TrimSuffix(field, "=")); c != "" {
			return c, true
		}
	}
	return "", false
}

// logField reads key=value from a log line (slog's text format), with a
// quoted value unquoted.
func logField(line, key string) string {
	i := strings.Index(" "+line, " "+key+"=")
	if i < 0 {
		return ""
	}
	v := line[i+len(key)+1:]
	if strings.HasPrefix(v, `"`) {
		if u, err := strconv.QuotedPrefix(v); err == nil {
			s, _ := strconv.Unquote(u)
			return s
		}
	}
	if j := strings.IndexByte(v, ' '); j >= 0 {
		v = v[:j]
	}
	return v
}

func (r *runner) doRoom(a []string) error {
	title, by := a[0], a[2]
	act, err := r.actor(by)
	if err != nil {
		return err
	}
	if _, ok := r.rooms[title]; ok {
		return fmt.Errorf("room %s is already made", title)
	}
	id, err := act.makeRoom(title)
	if err != nil {
		return err
	}
	r.rooms[title] = id
	r.members[id] = map[string]bool{by: true}
	fmt.Fprintf(r.out, "    room %s is %s\n", title, id)
	rest := a[3:]
	if len(rest) > 0 && rest[0] == "with" {
		rest = rest[1:]
		for len(rest) > 0 && rest[0] != "say" {
			name := rest[0]
			rest = rest[1:]
			var uid string
			switch {
			case name == "me" && r.meID != "":
				uid = r.meID
				r.members[id][name] = true
			case name == "me":
				return r.needMeEmail()
			case r.actors[name] != nil:
				uid = r.actors[name].userID
				r.members[id][name] = true
			default:
				return fmt.Errorf("no user %s", name)
			}
			if err := act.join(id, uid); err != nil {
				return err
			}
		}
	}
	if len(rest) == 2 {
		return act.post(id, rest[1])
	}
	return nil
}

// actor is the connection a step acts as: a user, or "me" (the
// client's email account, signed in by doMe).
func (r *runner) actor(name string) (*actor, error) {
	if act := r.actors[name]; act != nil {
		return act, nil
	}
	if name == "me" {
		return nil, r.needMeEmail()
	}
	return nil, fmt.Errorf("no user %s (add a user line first)", name)
}

// poster is the connection a step posts as (a user, or me) and the
// room's id, the room joined first when the poster isn't in it yet.
func (r *runner) poster(name, room string) (act *actor, id string, err error) {
	if act, err = r.actor(name); err != nil {
		return nil, "", err
	}
	id, ok := r.rooms[room]
	if !ok {
		return nil, "", fmt.Errorf("no room %s (add a room line first)", room)
	}
	if !r.members[id][name] {
		if err := act.join(id, ""); err != nil {
			return nil, "", err
		}
		r.members[id][name] = true
	}
	return act, id, nil
}

// doShare shares a file as a user or as me: finished, a line of text with
// the media type the step names, or a real picture; or still pending.
func (r *runner) doShare(a []string) error {
	act, id, err := r.poster(a[0], a[1])
	if err != nil {
		return err
	}
	mediaType, content := "", []byte("a file of a hand check\n")
	switch {
	case len(a) == 5: // type TYPE
		mediaType = a[4]
	case len(a) == 4 && a[3] == "picture":
		mediaType = "image/png"
		if content, err = pictureFile(); err != nil {
			return err
		}
	case len(a) == 4: // pending
		content = nil
	}
	return act.share(id, a[2], mediaType, content)
}

// doEmbed posts an embed of any kind but a file's or an append's, as a user
// or as me. Nothing writes to it: a terminal stays waiting for its output.
func (r *runner) doEmbed(a []string) error {
	act, id, err := r.poster(a[0], a[1])
	if err != nil {
		return err
	}
	embed := map[string]any{"kind": a[2]}
	if a[3] != "" {
		embed["title"] = a[3]
	}
	if len(a) == 6 { // url ADDRESS
		embed["url"] = a[5]
	}
	u, err := act.embed(id, embed)
	if err == nil && u == nil && a[2] == "terminal" {
		return fmt.Errorf("%s: the server gave no write_url for the terminal", a[0])
	}
	return err
}

// doPost posts as a user or as me, the text ending in a link to another
// message when the step names one.
func (r *runner) doPost(a []string) error {
	act, id, err := r.poster(a[0], a[1])
	if err != nil {
		return err
	}
	link, names, _ := postOptions(a[3:]) // validate checked the form
	var mentions []string
	for _, name := range names {
		uid, err := r.userID(name)
		if err != nil {
			return err
		}
		mentions = append(mentions, uid)
	}
	text := a[2]
	if link != nil {
		u, err := r.messageLink(act, link[0], link[1])
		if err != nil {
			return err
		}
		if text != "" {
			text += " "
		}
		text += u
	}
	return act.post(id, text, mentions...)
}

// messageLink is an Apron link (spec A.4) to the newest message in a room
// that says text, as act finds it, joining nothing. It has no server key:
// in a message, such a link is to the message's own server.
func (r *runner) messageLink(act *actor, room, text string) (string, error) {
	id, ok := r.rooms[room]
	if !ok {
		return "", fmt.Errorf("no room %s to link to (add a room line first)", room)
	}
	msg, err := act.messageID(id, &text)
	if err != nil {
		return "", fmt.Errorf("the message to link to in %s: %w", room, err)
	}
	return "https://" + apronLinkHost + "/#room=" + linkValue(id) + "&message=" + linkValue(msg), nil
}

// linkValue is v as a value in an Apron link: form-encoded, but for : and /
// (spec A.4).
func linkValue(v string) string {
	return strings.NewReplacer("%3A", ":", "%2F", "/").Replace(url.QueryEscape(v))
}

// doRead has a user read a room, up to its newest message or the newest
// one that says a[3]: `read me` is the client's account reading in
// another client.
func (r *runner) doRead(a []string) error {
	act, err := r.actor(a[0])
	if err != nil {
		return err
	}
	id, ok := r.rooms[a[1]]
	if !ok {
		return fmt.Errorf("no room %s (add a room line first)", a[1])
	}
	if len(a) == 4 {
		return act.readRoom(id, &a[3])
	}
	return act.readRoom(id, nil)
}

// doTyping has a user type in a room for a[2] seconds (typingSeconds),
// joining nothing.
func (r *runner) doTyping(a []string) error {
	act, err := r.actor(a[0])
	if err != nil {
		return err
	}
	id, ok := r.rooms[a[1]]
	if !ok {
		return fmt.Errorf("no room %s (add a room line first)", a[1])
	}
	seconds, err := typingSeconds(a)
	if err != nil {
		return err
	}
	return act.typing(id, seconds)
}

// doCursor checks the user's own read position in a room as the runner's
// connection last received it: at the message that says a[3], or none.
// Either must still hold after settle, so a position sent late fails it,
// and the connection must then answer a call: one that is gone receives no
// position, which would pass as none. The answer also comes after every
// position the server sent before it.
func (r *runner) doCursor(a []string) error {
	act, err := r.actor(a[0])
	if err != nil {
		return err
	}
	room, ok := r.rooms[a[1]]
	if !ok {
		return fmt.Errorf("no room %s (add a room line first)", a[1])
	}
	want := ""
	if a[2] == "at" {
		if want, err = act.messageID(room, &a[3]); err != nil {
			return err
		}
	}
	end := time.Now().Add(r.timeout + settle)
	var since time.Time // when it last began to hold
	for {
		got, now := act.cursor(room), time.Now()
		switch {
		case got != want:
			since = time.Time{}
		case since.IsZero():
			since = now
		case now.Sub(since) >= settle:
			// A refusal is an answer too: USER may not be in the room.
			var refused *apronError
			if _, err := act.call("history", map[string]any{"room_id": room, "limit": 1}); err != nil && !errors.As(err, &refused) {
				return fmt.Errorf("%s's connection can't tell the read position in %s: %w", a[0], a[1], err)
			}
			if act.cursor(room) == want {
				return nil
			}
			since = time.Time{}
		}
		if now.After(end) && since.IsZero() {
			return fmt.Errorf("%s's read position in %s is %q, want %q (message ids; \"\" is none)", a[0], a[1], got, want)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// userID is the user id of me (an email account) or of a user.
func (r *runner) userID(name string) (string, error) {
	switch {
	case name == "me" && r.meID != "":
		return r.meID, nil
	case name == "me":
		return "", r.needMeEmail()
	case r.actors[name] != nil:
		return r.actors[name].userID, nil
	}
	return "", fmt.Errorf("no user %s", name)
}

// doServersEntry appends a [[server]] table naming addr, as written, to
// the client's server list (handcheck.conf's servers-file), creating it
// at mode 0600 in a folder of 0700 when it is missing. Steps run in
// order, so an entry before `me` comes before the account's address
// (login keeps the entries it finds and adds its own after them); a
// client already started reads it at its next `start`. The file must be
// inside the run's config folder, symlinks included, so a scenario never
// writes the user's own.
func (r *runner) doServersEntry(addr string) error {
	f := r.c.vals["servers-file"]
	if len(f) != 1 {
		return fmt.Errorf("handcheck.conf names no servers-file")
	}
	path := expand(f, r.ph(nil))[0]
	rel, err := filepath.Rel(r.config, path)
	if !filepath.IsAbs(path) || err != nil || rel == "." || !filepath.IsLocal(rel) {
		return fmt.Errorf("servers-file %s is outside the run's config folder %s", path, r.config)
	}
	// Through an os.Root, so a symlink in the folder that leads out of
	// it (one the client under test could plant) is not followed.
	if err := os.MkdirAll(r.config, 0o700); err != nil {
		return err
	}
	root, err := os.OpenRoot(r.config)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll(filepath.Dir(rel), 0o700); err != nil {
		return err
	}
	fh, err := root.OpenFile(rel, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(fh, "\n[[server]]\naddress = %s\n", tomlString(addr))
	if cerr := fh.Close(); err == nil {
		err = cerr
	}
	return err
}

// tomlString is s as a TOML basic string: `"` and `\` escaped. validate
// refuses control characters and bytes other than UTF-8 in it.
func tomlString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// doStart starts the client in a pane. halfBlocks empties TERM_PROGRAM
// and LC_TERMINAL, which name a terminal that draws pictures itself (such as
// rex), and sets STY, so that the client will draw them (M3.12c2) with
// half-block characters, which a capture shows: Bubble Tea takes STY for GNU
// screen, where it always draws half-blocks and doesn't ask the terminal its
// name or for kitty graphics, which rex would answer. TMUX is emptied since
// Bubble Tea looks at it before STY.
//
// The pane gets the size its last `size` step set, and the start fails if
// it can't; without one, the run's (-size), as far as rex allows.
func (r *runner) doStart(pane string, halfBlocks bool) error {
	if b, ok := r.panes[pane]; ok {
		done, _, err := r.rex.exited(b)
		if err != nil {
			return err
		}
		if !done {
			return fmt.Errorf("pane %s still runs the client: quit it first", pane)
		}
		if err := r.rex.close(b); err != nil {
			return err
		}
		delete(r.panes, pane)
	}
	env := r.clientEnv()
	if err := r.checkEnv(env); err != nil {
		return err
	}
	if halfBlocks {
		env = append(env, "TERM_PROGRAM=", "LC_TERMINAL=", "TMUX=", "STY=half-blocks") // after checkEnv, which takes only paths
	}
	argv := append(append([]string{"/usr/bin/env"}, env...), expand(r.c.vals["client-run"], r.ph(nil))...)
	anchor, dir, ratio := r.serverBlock, "right", 70
	if pane != "1" {
		n, _ := strconv.Atoi(pane)
		for p := n - 1; p >= 1; p-- {
			if b, ok := r.panes[strconv.Itoa(p)]; ok {
				anchor, dir, ratio = b, "below", 50
				break
			}
		}
	}
	b, err := r.rex.startClient(anchor, dir, ratio, pane, argv)
	if err != nil {
		return err
	}
	r.panes[pane] = b
	r.newScreen(pane)
	if z, ok := r.sizes[pane]; ok {
		return r.setSize(pane, z)
	}
	// The size applies when no rex app owns the pane; otherwise the app's
	// size stands, and the checks do not depend on it.
	_ = r.rex.resize(b, r.cols, r.rows) // best effort, see above
	return nil
}

// newScreen makes `seen` ignore the pane's frames so far.
func (r *runner) newScreen(pane string) {
	if r.rec == nil {
		return
	}
	if r.startedAt == nil {
		r.startedAt = map[string]int{}
	}
	r.startedAt[pane] = r.rec.nextID
}

// doSize sets a pane's size: at once when its client runs, and for each
// later start of the pane.
func (r *runner) doSize(pane string, z paneSize) error {
	if r.sizes == nil {
		r.sizes = map[string]paneSize{}
	}
	r.sizes[pane] = z
	b, ok := r.panes[pane]
	if !ok {
		return nil
	}
	if done, _, err := r.rex.exited(b); err != nil || done {
		return err
	}
	r.newScreen(pane)
	return r.setSize(pane, z)
}

// setSize resizes a started pane and checks that rex did: a rex app that
// shows the pane owns its size, and the checks after a `size` step depend
// on it.
func (r *runner) setSize(pane string, z paneSize) error {
	b := r.panes[pane]
	if err := r.rex.resize(b, z.cols, z.rows); err != nil {
		return err
	}
	got, owned, err := r.rex.size(b)
	if err != nil {
		return err
	}
	if got != z && !owned {
		return fmt.Errorf("pane %s is %s, not %s, though no rex app owns its size", pane, got, z)
	}
	if got != z {
		return fmt.Errorf("pane %s is %s, not %s: a rex app that shows the run's window owns its size; "+
			"leave the window closed while a run goes on", pane, got, z)
	}
	return nil
}

func (r *runner) doQuit(pane string) error {
	b, ok := r.panes[pane]
	if !ok {
		return fmt.Errorf("pane %s has not been started", pane)
	}
	if done, how, err := r.rex.exited(b); err != nil {
		return err
	} else if done {
		return fmt.Errorf("the client had already exited (%s)", orOK(how))
	}
	if err := r.rex.keys(b, r.c.vals["quit-keys"]); err != nil {
		return err
	}
	end := time.Now().Add(2 * r.timeout)
	for {
		done, how, err := r.rex.exited(b)
		if err != nil {
			return err
		}
		if done && how != "" {
			return fmt.Errorf("the client quit with %s (see its pane)", how)
		}
		if done {
			return nil
		}
		if time.Now().After(end) {
			return fmt.Errorf("the client did not exit within %s of %s", 2*r.timeout, strings.Join(r.c.vals["quit-keys"], " "))
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func orOK(how string) string {
	if how == "" {
		return "exit code 0"
	}
	return how
}

// settle is how long a "not on screen" check waits to be sure.
const settle = time.Second

// expect polls the pane's screen until the check holds or time runs out.
func (r *runner) expect(block string, s step) error {
	r.judged = ""
	if s.cmd == "seen" {
		if f := r.shown(s.pane, s.args[0]); f != nil {
			f = r.rec.again(r, s, *f)
			r.judged, r.stepFrame = f.raw[s.pane], f.ID
			return nil
		}
		// Not yet: wait for it, as see does.
	}
	// A negative check also needs settle after it first holds.
	end := time.Now().Add(r.timeout + settle)
	var since time.Time // when a negative check first held
	var last string
	for {
		ok, negative, screen, err := r.holds(block, s)
		if err != nil {
			return err
		}
		last = screen
		r.snap(s, r.judged, false)
		switch {
		case ok && !negative:
			r.judgedOn(s)
			return nil
		case ok && since.IsZero():
			since = time.Now()
		case ok && time.Since(since) >= settle:
			r.judgedOn(s)
			return nil
		case !ok:
			since = time.Time{}
		}
		if time.Now().After(end) {
			if s.cmd == "status" {
				return fmt.Errorf("not so within %s; the terminal's records were: %s", r.timeout+settle, r.records)
			}
			if s.cmd == "seen" {
				return fmt.Errorf("on no screen captured since the check began, nor within %s; the screen was:\n%s", r.timeout+settle, indent(last))
			}
			return fmt.Errorf("not so within %s; the screen was:\n%s", r.timeout+settle, indent(last))
		}
		time.Sleep(150 * time.Millisecond)
	}
}

// judgedCmds are the checks judged on the pane: its screen, or the
// terminal's record for it (status).
var judgedCmds = map[string]bool{"see": true, "see-not": true, "seen": true, "row": true, "status": true}

// statusID is the id of apron-tui's record in the terminal (OSC 7501;
// internal/ui's StatusID, not imported: tools stay apart).
const statusID = "unread"

// statusHolds checks apron-tui's program status record in the pane, as
// rex keeps it: `status none`, that there is none; `status TEXT`, that
// it is done, from apron-tui, and says TEXT.
func (r *runner) statusHolds(block, want string) (ok, negative bool, err error) {
	out, err := r.rex.r.run("block", "call", "-s", r.rex.session, "-b", block, "program_status")
	if err != nil {
		return false, false, err
	}
	var p struct {
		Records []struct {
			ID, State, App, Msg string
		} `json:"records"`
	}
	if err := json.Unmarshal(out, &p); err != nil {
		return false, false, fmt.Errorf("rex program_status: %w", err)
	}
	r.records = strings.TrimSpace(string(out))
	for _, rec := range p.Records {
		if rec.ID == statusID {
			return want != "none" && rec.State == "done" && rec.App == "apron-tui" && rec.Msg == want, false, nil
		}
	}
	return want == "none", want == "none", nil
}

// runsText is a capture's text.
func runsText(runs []styled) string {
	var b strings.Builder
	for _, run := range runs {
		b.WriteString(run.text)
	}
	return strings.TrimRight(b.String(), "\n")
}

// holds evaluates a check once. negative is true for checks that must
// stay true (see-not, row … lacks).
func (r *runner) holds(block string, s step) (ok, negative bool, screen string, err error) {
	// One capture, with its styles: the text is read from it, colors are
	// checked on it, and the report shows it.
	h, err := r.rex.capture(block, true)
	if err != nil {
		return
	}
	r.judged = h
	if s.cmd == "status" {
		ok, negative, err = r.statusHolds(block, s.args[0])
		return ok, negative, "", err
	}
	runs := parseRuns(h)
	screen = runsText(runs)
	lines := strings.Split(screen, "\n")
	a := s.args
	switch s.cmd {
	case "see-not":
		// An empty screen proves nothing: wait for the client to draw.
		return strings.TrimSpace(screen) != "" && !strings.Contains(screen, a[0]), true, screen, nil
	case "row":
		seg, found := rowSegment(lines, a[0])
		if !found {
			// The row must be there for has or lacks to mean anything.
			return false, a[1] == "lacks", screen, nil
		}
		has := strings.Contains(seg, a[2])
		if a[1] == "has" {
			return has, false, screen, nil
		}
		return !has, true, screen, nil
	}
	// see TEXT [above TEXT] [in COLOR], seen TEXT
	i := lineOf(lines, a[0])
	if i < 0 {
		return false, false, screen, nil
	}
	rest := a[1:]
	if len(rest) >= 2 && rest[0] == "above" {
		j := lastLineOf(lines, rest[1])
		if j < 0 || i >= j {
			return false, false, screen, nil
		}
		rest = rest[2:]
	}
	if len(rest) == 2 {
		_, colored := textInColor(runs, a[0], rest[1])
		return colored, false, screen, nil
	}
	return true, false, screen, nil
}

// judgedOn marks the frame of the capture a check held on.
func (r *runner) judgedOn(s step) {
	if f := r.pin(s, r.judged); f != nil {
		f.Judged = true
		r.stepFrame = f.ID
	}
}

func indent(s string) string {
	s = strings.TrimRight(s, "\n")
	return "    │ " + strings.ReplaceAll(s, "\n", "\n    │ ")
}

func (r *runner) closeActors() {
	for _, a := range r.actors {
		a.close()
	}
}
