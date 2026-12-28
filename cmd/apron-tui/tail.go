package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/persist"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/signin"
)

const tailUsage = `usage: apron-tui tail [flags] [<address>] ['#room']

Print the live messages of a server, one line each:

  14:02 #general <ada> text of the message

<address> is a server address such as wss://chat.example/ws, or a host name
(wss://host/). Without it, the one server in servers.toml is used.

'#room' (quoted: an unquoted # starts a comment in the shell) or --room
prints only that room, named by its id or by its title. A title that more
than one joined room has is refused; use the room id. A title no joined room
has prints once you join it, on a server with a room list. On a server
without one, or one that refuses to send it, name the room by its id.

tail signs in with the account stored for the server (apron-tui login stores
one). For one run, sign in instead with a token (--token-stdin, or $APRON_TOKEN), or as a new guest
(--guest); nothing is stored then, unless --save. --token works too, but other
processes can read the command line: prefer --token-stdin, as in

  apron-tui tail --token-stdin --save chat.example < token.txt

With --resume, each room starts where the last --resume run on this server
stopped: what was sent meanwhile prints first, then the live messages, and
the position is saved as tail goes. --resume=name keeps a separate set of
positions (with =, not a space). Without --resume, tail prints from now and
saves nothing.

flags:
`

// tailEnv is what runTail needs from outside, so tests can replace it.
type tailEnv struct {
	getenv     func(string) string // nil: no environment
	stdin      io.Reader           // nil: empty
	term       signin.Terminal     // asked on for an insecure connection (N79); nil: none
	errTTY     bool                // stderr is a terminal, where the question shows
	configDir  func() (string, error)
	stateDir   func() (string, error)
	newSession func(client.Config) (*client.Session, error)
	now        func() time.Time
	loc        *time.Location
}

var defaultTailEnv = tailEnv{
	getenv:     os.Getenv,
	stdin:      os.Stdin,
	term:       signin.StdTerminal{F: os.Stdin},
	configDir:  config.Dir,
	stateDir:   config.StateDir,
	newSession: client.New,
	now:        time.Now,
	loc:        time.Local,
}

func runTail(ctx context.Context, args []string, o, e *out.Printer, stderr io.Writer) int {
	env := defaultTailEnv
	// N79: the insecure question shows on stderr, so it must be a terminal.
	if f, ok := stderr.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		env.errTTY = true
	}
	return tailWith(ctx, env, args, o, e)
}

func tailWith(ctx context.Context, env tailEnv, args []string, o, e *out.Printer) int {
	fs := flag.NewFlagSet("tail", flag.ContinueOnError)
	fs.SetOutput(e.Writer())
	guest := fs.Bool("guest", false, "sign in as a new guest: a new identity on every run")
	tokenFlag := fs.String("token", "", "sign in with this token (visible to other processes; prefer --token-stdin)")
	tokenStdin := fs.Bool("token-stdin", false, "read the token to sign in with from the first line of stdin")
	save := fs.Bool("save", false, "store the account of --token, --token-stdin, $APRON_TOKEN, or --guest for later runs, and add the server to servers.toml")
	replace := fs.Bool("replace", false, "with --save: replace a stored account of another user, or an account file that cannot be read")
	name := fs.String("name", "", "the display name to ask for when signing in")
	asJSON := fs.Bool("json", false, "print one JSON object per change, all strings ASCII-escaped")
	debug := fs.Bool("debug", false, "log every frame (redacted) to the server's debug.log under logs/ in the state directory; prints the path")
	roomFlag := fs.String("room", "", "print only this room, by id or title")
	insecure := fs.Bool("insecure", false, "for development: connect ws:// to another machine (no encryption) without asking; certificates are still checked")
	var resume resumeFlag
	fs.Var(&resume, "resume", "start each room where the last --resume run stopped, and save where this one stops; --resume=name keeps separate positions under name (default: default)")
	fs.Usage = func() {
		_, _ = io.WriteString(fs.Output(), tailUsage) // usage text: nothing to do if it fails
		fs.PrintDefaults()
	}
	pos, err := parseInterleaved(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	var addrArg string
	roomSet := false
	fs.Visit(func(f *flag.Flag) { roomSet = roomSet || f.Name == "room" })
	room := strings.TrimPrefix(*roomFlag, "#")
	roomGiven := roomSet // a room name was given, possibly empty
	emptyHow := "--room"
	for _, p := range pos {
		switch {
		case strings.HasPrefix(p, "#") && !roomGiven:
			room = strings.TrimPrefix(p, "#")
			roomGiven = true
			emptyHow = "'#'"
		case addrArg == "" && !strings.HasPrefix(p, "#"):
			addrArg = p
		default:
			// An argument that starts with # is a room's name, not a link.
			shown := p
			if !strings.HasPrefix(p, "#") {
				shown = argShown(p)
			}
			e.Printf("tail: unexpected argument %s", sanitize.Line(shown))
			return 2
		}
	}
	if roomGiven && room == "" {
		// An empty name would read as "no filter" and print every room.
		e.Printf("tail: the room name is empty; leave out %s to print every room", sanitize.Line(emptyHow))
		return 2
	}
	var code int
	if *name, code = checkName("tail", *name, e); code != 0 {
		return code
	}
	// An empty --token, such as --token "$T" with T unset, is a mistake;
	// read as "no token", it would sign in as someone else.
	tokenSet := false
	fs.Visit(func(f *flag.Flag) { tokenSet = tokenSet || f.Name == "token" })
	if tokenSet && *tokenFlag == "" {
		e.Printf("tail: --token is empty")
		return 2
	}
	given, code := givenAccount(ctx, "tail", env.getenv, env.stdin, env.term, *guest, *tokenFlag, *tokenStdin, e)
	if code != 0 {
		return code
	}
	if *save && given == nil {
		e.Printf("tail: --save needs --token-stdin, --token, $APRON_TOKEN, or --guest")
		return 2
	}
	if *replace && !*save {
		e.Printf("tail: --replace needs --save")
		return 2
	}
	if resume.on && !persist.ValidTailName(resume.name) {
		e.Printf("tail: --resume=name takes 1 to 32 letters, digits, _ or -")
		return 2
	}
	if resume.on && *guest && !*save {
		// N68: a guest without --save is a new identity on every run: no saved
		// position can be its own.
		e.Printf("tail: --resume needs the same account on every run; a --guest without --save is a new one each time")
		return 2
	}

	// The state directory is needed only to read or write an account, or
	// for --debug or --resume: a run with a token or as a guest works
	// without one.
	srv, code, err := resolveServer(env.configDir, env.stateDir, addrArg, given == nil || *save || *debug || resume.on)
	if err != nil {
		e.Printf("tail: %s", sanitize.Line(err.Error()))
		return code
	}
	dir, addr, sd := srv.configDir, srv.addr, srv.stateDir
	var creds *auth.Credentials
	storedToken := false // the account comes from the store, by token
	switch {
	case given != nil && *save:
		store := srv.store
		// docs/DESIGN.md §7.7: a newer account file is refused before
		// connecting; the session checks again under the lock.
		// A file that does not read is refused too, unless --replace
		// writes over it; a directory that is unsafe never is.
		if _, _, fileErr, err := loadAccount(store, sd, addr); err != nil {
			e.Printf("tail: %s", sanitize.Line(err.Error()))
			return 1
		} else if fileErr != nil && (errors.Is(fileErr, auth.ErrNewerFile) || !*replace) {
			e.Printf("tail: %s", sanitize.Line(fileErr.Error()))
			if !errors.Is(fileErr, auth.ErrNewerFile) {
				e.Printf("tail: --save --replace writes over it")
			}
			return 1
		}
		creds = auth.Saving(store, addr, *given, *replace)
	case given != nil:
		// docs/DESIGN.md §7.6: an ephemeral session writes nothing.
		creds = auth.Ephemeral(addr, *given)
	default:
		store := srv.store
		a, ok, err := readAccount(store, sd, addr)
		if err != nil {
			e.Printf("tail: %s", sanitize.Line(err.Error()))
			return 1
		} else if !ok {
			e.Printf("tail: no account is stored for %s. Sign in for this run with --token-stdin or --guest; add --save to store it.", addrLabel(addr))
			return 2
		}
		creds = auth.Stored(store, addr)
		storedToken = a.Scheme == "token"
	}

	insecureOK, code := confirmInsecure(ctx, "tail", addr, *insecure, env.term, env.errTTY, e)
	if code != 0 {
		return code
	}
	// N63: without a saved position, tail starts from now; after a room was
	// cleared it prints what the server kept (docs/DESIGN.md §6.8, N20).
	// tail prints every joined room, threads included, so each joined
	// thread counts as opened and recovers after a reconnect.
	ccfg := client.Config{Address: addr, Insecure: insecureOK, Credentials: creds, Name: *name, Agent: "apron-tui/" + version,
		Start: client.StartAtHead, Rebuild: client.StartFromFloor, OpenThreads: true,
		// tail shows no pane: its watch of a room past the limit builds no
		// RoomView (watchRoom).
		NoView: true}
	var res *resumer
	if resume.on {
		// N68: a run with a token that is not stored resumes too: the file
		// holds positions, never credentials (docs/DESIGN.md §8.12).
		if res, code = openResume(sd, addr, resume.name, e); code != 0 {
			return code
		}
		defer res.release()
		ccfg.Positions, ccfg.Checkpoints = onlyRoom(res.c0, room), res.saving
	}
	if *debug {
		l, err := openDebug(sd, addr, "tail", "every frame, message text included,", &ccfg, e)
		if err != nil {
			e.Printf("tail: %s", sanitize.Line(err.Error()))
			return 1
		}
		defer l.Close()
	}
	s, err := env.newSession(ccfg)
	if err != nil {
		e.Printf("tail: %s: %s", addrLabel(addr), sanitize.Line(err.Error()))
		return 2
	}

	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	t := &tailer{o: o, e: e, addr: addr, cfgDir: dir, creds: creds, save: *save, storedToken: storedToken, oneRun: given != nil && !*save, want: room, json: *asJSON, now: env.now, loc: env.loc, stop: stop, watch: s.Watch, titles: map[string]string{}, res: res}
	done := make(chan error, 1)
	go func() { done <- s.Run(runCtx) }()
	// The relay holds what waits while the output is paused, so the session
	// goes on reading meanwhile. It does not end with the run's context,
	// only once the session has ended and all is read: a CheckpointMoved or
	// the reason of a sign-out is not lost to an interrupt, and no position
	// is saved past a line that was not printed. Once tail has ended the run
	// itself (t.code), event drops what is still held.
	relayed := make(chan client.Event)
	go func() {
		defer close(relayed)
		client.Relay(context.WithoutCancel(ctx), s.Events(), func(ev client.Event) { relayed <- ev })
	}()
	tick := time.NewTicker(saveEvery)
	defer tick.Stop()
	for events := relayed; events != nil; {
		select {
		case ev, ok := <-events:
			if !ok {
				events = nil
				break
			}
			t.event(ev)
		case <-tick.C:
			t.flush()
		}
	}
	t.flush() // on exit (docs/DESIGN.md §6.2)
	err = <-done
	if t.code != 0 {
		return t.code
	}
	if ctx.Err() != nil {
		return 0 // interrupted: a normal end
	}
	if err != nil {
		return 1
	}
	return 0
}

// parseInterleaved parses flags that may come after positional arguments.
// After "--" every word is positional.
func parseInterleaved(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		rest := fs.Args()
		if len(rest) == 0 {
			return pos, nil
		}
		if i := len(args) - len(rest); i > 0 && args[i-1] == "--" {
			return append(pos, rest...), nil
		}
		pos = append(pos, rest[0])
		args = rest[1:]
	}
}

// tailer prints the events of one session (docs/DESIGN.md §8.12).
type tailer struct {
	o, e   *out.Printer
	addr   string
	cfgDir string
	creds  *auth.Credentials
	save   bool // --save: add the server to servers.toml once saved
	// storedToken: the account came from the store and signs in by token;
	// a denied then says how to store a new one.
	storedToken bool
	// oneRun: the account was given for this run alone (no --save): only
	// then does --save store a new token (N49).
	oneRun bool
	listed bool // the server is in servers.toml, or adding it failed
	json   bool
	now    func() time.Time
	loc    *time.Location
	stop   func()            // ends the session, for an ambiguous #room
	watch  func(room string) // Session.Watch; nil in a test
	code   int               // exit code set by the tailer itself; 0 if none

	want   string            // #room as given; "" prints every room
	roomID string            // the room_id want resolved to, once listed
	titles map[string]string // room_id -> title of joined rooms
	shown  string            // title and version last printed
	page   bool              // the server offers a passkey or sign-in page

	history  bool // the latest server frame offers history
	roomsCap bool // the latest server frame offers rooms
	user     string
	res      *resumer // --resume; nil without
	backoff  bool     // a connection ended: the next live is a reconnect
	live     bool     // Live was printed for this connection
	seen     bool     // a room list came
	saidNone bool     // the no-match line was printed
	// fullList: the latest listing on this connection was full;
	// saidRefused: the refused-listing line was printed since the last
	// promise to print the name at a join (N44).
	fullList, saidRefused bool
	byTitle               bool // roomID was matched by its title (N44: matched again once lost)
	// noRowWatched: a listing named the room as joined with no row, and
	// it was watched for that; no RoomList has shown it a row since.
	// Only a listing's NoRow watches it, never a title tail did not
	// resolve or a room it left.
	noRowWatched bool
	// noRow: the joined rooms the last listing named with no row (past the
	// room limit): until the next listing, a full room list without them
	// has not lost them (N44).
	noRow []string
}

func (t *tailer) event(ev client.Event) {
	if t.code != 0 {
		// The tailer ended the run and said why: the events still queued
		// (a RoomsListed after its RoomList, Live) would say it again.
		return
	}
	switch ev := ev.(type) {
	case client.StateChanged:
		t.state(ev)
	case client.ServerChanged:
		t.server(ev)
	case client.SignedIn:
		t.user = ev.You.UserID
		t.setLive() // N139: before the save below
		if ev.AnotherAccount() {
			t.flush() // docs/DESIGN.md §6.2: on a change of identity
		}
		if ev.Previous != "" && ev.Previous == ev.You.UserID {
			break // signed in again after a reconnect: the same user
		}
		line := "tail: signed in as %s (@%s)"
		if ev.NewIdentity {
			line += ", a new guest identity"
		}
		t.e.Printf(line, sanitize.Name(nameOf(ev.You), ev.You.UserID), sanitize.Ident(ev.You.UserID))
		if ev.Previous != "" {
			// docs/DESIGN.md §5.7: a new identity after a reconnect.
			t.e.Printf("tail: no longer signed in as @%s", sanitize.Ident(ev.Previous))
		}
		t.saved()
		t.resumeGuest(ev)
	case client.IdentityChanged:
		t.identity(ev)
	case client.RoomsListed:
		t.rooms(ev.Joined, ev.Partial)
		if !ev.Partial {
			t.fullList = true
		}
		t.watchNoRow(ev.NoRow)
		if !ev.Partial {
			// N6: a probe's rooms are not recovered; a listing that follows
			// says where they start.
			t.resumeListed(ev.Joined, ev.NoRow)
			t.resumeWaiting(ev.Waiting)
		}
	case client.RoomList:
		t.roomList(ev)
		t.noteRow(ev)
	case client.CheckpointMoved:
		t.checkpoint(ev)
	case client.Notice:
		t.e.Printf("tail: server: %s", sanitize.Line(ev.Text))
	case client.Warning:
		t.e.Printf("tail: warning: %s", sanitize.Line(ev.Text))
		// Any refused or failed save leaves the session ephemeral too (a
		// newer account file, another user's, a lost lock: auth's
		// Grant.Signed). --save is no way out there: only an account given
		// without it gets the hint.
		if ev.Unsaved && t.oneRun {
			t.e.Printf("tail: --save stores it for later runs")
		}
		if ev.OtherUser != "" {
			t.e.Printf("tail: --save --replace replaces the stored account of %s", sanitize.Ident(ev.OtherUser))
		}
	case client.MessageApplied:
		t.message(ev)
	case client.RoomRecovery:
		t.recovery(ev)
	case client.RoomRestarted:
		if t.wants(ev.RoomID) {
			// N3: tail starts a new room at its head (N63).
			t.e.Printf("tail: %s: the server's history for this room restarted; printing from now", sanitize.Ident("#"+t.label(ev.RoomID)))
		}
	}
}

// identity reports a user notification that changed who this connection
// is (docs/DESIGN.md §5.7). The previous user's positions are saved first
// (§6.2); with the same account, the client copies them to the new user_id
// next, unless that has positions of its own (N70). That save has the new
// user as the live one already: past the file's limit it must not drop what
// the new user saved in an earlier run (N139).
func (t *tailer) identity(ev client.IdentityChanged) {
	t.user = ev.You.UserID
	t.setLive()
	t.flush()
	if t.res != nil {
		// Where the rooms start was said for this run: they go on from
		// where they are.
		t.res.told[t.user] = true
	}
	t.e.Printf("tail: now signed in as %s (@%s)", sanitize.Name(nameOf(ev.You), ev.You.UserID), sanitize.Ident(ev.You.UserID))
	if ev.SameAccount {
		t.e.Printf("tail: the server changed this account's user id from @%s", sanitize.Ident(ev.Previous))
		return
	}
	t.e.Printf("tail: no longer signed in as @%s", sanitize.Ident(ev.Previous))
}

// recovery says when a room's missed messages could not be loaded, and
// when they were after all (docs/DESIGN.md §6.5). A room filtered out is
// not mentioned.
func (t *tailer) wants(room string) bool {
	return t.want == "" || room == t.tailed()
}

func (t *tailer) recovery(ev client.RoomRecovery) {
	if !t.wants(ev.RoomID) {
		return
	}
	room := sanitize.Ident("#" + t.label(ev.RoomID))
	if ev.Phase == client.PhaseFailed && ev.RetryIn > 0 {
		// N65: live messages print meanwhile; the missed ones follow.
		t.e.Printf("tail: %s: the server delayed the messages sent while disconnected; catching up in %s", room, sanitize.Line(ev.RetryIn.Round(time.Second).String()))
		return
	}
	if ev.Phase == client.PhaseFailed && ev.NoRetry {
		// N13: tail has no retry key; a later run starts over.
		t.e.Printf("tail: %s: messages sent while disconnected may be missing (%s); not retried in this run", room, sanitize.Line(ev.Reason))
		return
	}
	if ev.Phase == client.PhaseFailed {
		t.e.Printf("tail: %s: messages sent while disconnected may be missing (%s); retrying at the next reconnect", room, sanitize.Line(ev.Reason))
		return
	}
	t.e.Printf("tail: %s: caught up", room)
}

// saved runs after a sign-in with --save. Once the account is stored, the
// server is added to servers.toml (docs/DESIGN.md §7.1), as login does.
func (t *tailer) saved() {
	if !t.save || t.listed || t.creds.Ephemeral() {
		return
	}
	t.listed = true
	t.e.Printf("tail: stored the account for %s", addrLabel(t.addr))
	if err := addServer(t.cfgDir, t.addr); err != nil {
		t.e.Printf("tail: warning: could not add the server to servers.toml: %s", sanitize.Line(err.Error()))
	}
}

// server prints the server's name when it first arrives or changes. §3.1:
// the address is shown with the title; without a visible title, the
// address is the name.
func (t *tailer) server(ev client.ServerChanged) {
	srv := ev.Server
	t.history = srv.HasCapability("history")
	t.roomsCap = srv.HasCapability("rooms")
	t.page = signin.SignsBackIn(srv)
	title := sanitize.Ident(srv.Title)
	key := title.String() + "\x00" + strconv.Itoa(srv.Apron)
	if key == t.shown {
		return // a later server frame with the same name
	}
	t.shown = key
	if strings.TrimSpace(title.String()) == "" {
		t.e.Printf("tail: %s", addrLabel(t.addr))
	} else {
		t.e.Printf("tail: %s (%s)", title, addrLabel(t.addr))
	}
	if ev.OtherVersion {
		t.e.Printf("tail: server speaks Apron v%s; some features may not work", sanitize.Line(strconv.Itoa(srv.Apron)))
	}
}

// rooms resolves #room against the joined rooms (N44): a room_id wins; a
// title counts only when exactly one joined room has it.
//
// partial: the rooms of a history page without room_id (N6), which may
// leave out a joined room.
func (t *tailer) rooms(joined []client.Room, partial bool) {
	for _, r := range joined {
		t.titles[r.ID] = r.Title
	}
	again := t.seen
	t.seen = true
	if t.want == "" {
		return
	}
	if t.roomID != "" {
		// Resolved on an earlier connection. A new identity (a guest, D1)
		// may have lost the room: say so, once per listing. A partial
		// listing may leave out a joined room (N6).
		for _, r := range joined {
			if r.ID == t.roomID {
				return
			}
		}
		switch {
		case !again || partial:
		case t.byTitle:
			t.lose(joined)
		default:
			t.e.Printf("tail: #%s is not among your joined rooms now; printing its messages if any arrive", sanitize.Ident(t.label(t.roomID)))
		}
		return
	}
	// A partial listing may leave out a joined room: it does not say that
	// none has the name, unless the server has no rooms and so sends no
	// other listing (N6).
	switch {
	case !partial:
		t.resolve(joined, noneJoined)
	case !t.roomsCap:
		t.resolve(joined, noneRoomless)
	default:
		t.resolve(joined, "")
	}
}

// resolve matches the name against rooms while it is unresolved: a room_id
// wins; a title counts when exactly one room has it (N44). With none, it
// says so once per run (none: the line, "" for none) and stays unresolved, so a later listing
// or a join (RoomList) can resolve it.
func (t *tailer) resolve(rooms []client.Room, none string) {
	var byTitle []string
	for _, r := range rooms {
		if r.ID == t.want {
			t.roomID = r.ID
			t.byTitle = false
			t.titles[r.ID] = r.Title
			t.e.Printf("tail: printing #%s", sanitize.Ident(t.label(r.ID)))
			return
		}
		if r.Title == t.want {
			byTitle = append(byTitle, r.ID)
		}
	}
	switch len(byTitle) {
	case 1:
		t.roomID = byTitle[0]
		t.byTitle = true
		t.titles[t.roomID] = t.want
		t.e.Printf("tail: printing #%s (room id %s)", sanitize.Ident(t.want), sanitize.Ident(t.roomID))
	case 0:
		if none != "" && !t.saidNone {
			t.saidNone = true
			t.e.Printf(none, sanitize.Ident(t.want))
			if none == noneJoined {
				// N44: a later refused listing corrects the promise.
				t.saidRefused = false
			}
		}
	default:
		ids := make([]string, len(byTitle))
		for i, id := range byTitle {
			ids[i] = sanitize.Ident(id).String()
		}
		t.e.Printf("tail: #%s is the title of %s rooms; name one by its room id: %s",
			sanitize.Ident(t.want), sanitize.Line(strconv.Itoa(len(ids))), sanitize.Line(strings.Join(ids, ", ")))
		t.code = 2
		t.stop()
	}
}

// roomList matches a join that came while the name is unresolved (N44),
// and matches a title again when the room it matched was left. A list
// that is not a full listing may be an earlier connection's rooms.
func (t *tailer) roomList(ev client.RoomList) {
	if t.want == "" || !ev.Listed {
		return
	}
	rooms := make([]client.Room, len(ev.Rooms))
	for i, r := range ev.Rooms {
		rooms[i] = r.Room
	}
	if t.roomID != "" {
		if !t.byTitle {
			return
		}
		for _, r := range rooms {
			if r.ID == t.roomID {
				return
			}
		}
		if slices.Contains(t.noRow, t.roomID) {
			return // joined with no row (docs/DESIGN.md §4.6), not left
		}
		t.lose(rooms)
		return
	}
	// Only the room that resolves keeps its title (resolve): rooms joined
	// and left meanwhile would grow t.titles on one connection.
	t.resolve(rooms, "")
}

// The lines for a name no room has matched (N44): noneJoined and
// noneRoomless are resolve's no-match lines, noneRefused is
// refusedListing's. Without rooms only a history probe's partial listing
// comes, never a join or a full listing, and messages carry the room's
// id, not its title.
const (
	noneJoined   = "tail: no joined room is #%s; printing it once you join it"
	noneRoomless = "tail: no room is #%s yet; this server has no room list, so name the room by its id"
	// noneRefused: a connection went live on a server with rooms and no
	// full listing (room_list refused, N62): a title cannot resolve, while
	// a room id still prints (tailed falls back to the name as given), and
	// nothing tells the two apart, so the line holds for both.
	noneRefused = "tail: this server refused the room list, so #%s prints only if it is a room id, not a title"
)

// refusedListing says that an unresolved name cannot resolve: the
// connection went live on a server with rooms and brought no full listing
// (N44, N62). Once per run, and once more after each promise to print the
// name once you join it.
func (t *tailer) refusedListing() {
	if t.want != "" && t.roomsCap && !t.fullList && t.roomID == "" && !t.saidRefused {
		t.saidRefused = true
		t.e.Printf(noneRefused, sanitize.Ident(t.want))
	}
}

// lose forgets a room matched by its title that a full room list no
// longer has (a new identity, a leave) and matches the title again in
// that list (N44). With no match it says so once; a later list or join
// resolves it, with no no-match line after this one.
func (t *tailer) lose(rooms []client.Room) {
	t.roomID = ""
	t.byTitle = false
	t.saidNone = true
	t.resolve(rooms, "")
	if t.roomID == "" && t.code == 0 {
		t.e.Printf("tail: #%s is not among your joined rooms now; printing it once you join it", sanitize.Ident(t.want))
		t.saidRefused = false // N44: as after the no-match line
	}
}

// watchNoRow watches the room tail printed when the listing gave it no row
// (past the room limit, docs/DESIGN.md §4.6): the session then gives it a
// row, a recovery and its saved position. It watches once until
// a RoomList shows the room with a row.
func (t *tailer) watchNoRow(noRow []string) {
	t.noRow = slices.Clone(noRow)
	if t.watch == nil || t.roomID == "" || !slices.Contains(noRow, t.roomID) {
		return
	}
	t.watchRoom()
}

// noteRow ends the watch for a missing row when a RoomList shows the room
// with one: a later listing that names it with no row watches it again.
// A RoomList alone never watches: a room that left, or a title no
// joined room has, is not watched.
func (t *tailer) noteRow(ev client.RoomList) {
	if t.roomID != "" && slices.ContainsFunc(ev.Rooms, func(r client.RoomRow) bool { return r.ID == t.roomID }) {
		t.noRowWatched = false
	}
}

// watchRoom watches the room tail printed, unless it did for the same
// absence of a row.
func (t *tailer) watchRoom() {
	if t.noRowWatched {
		return
	}
	t.noRowWatched = true
	t.watch(t.roomID)
}

// roundDelay shows a backoff delay to the second.
func roundDelay(d time.Duration) string {
	if d < time.Second {
		return "under a second"
	}
	return d.Round(time.Second).String()
}

// clock is the local time of a status line, to the second, so that a drop
// can be matched with the debug log and the server's.
func (t *tailer) clock() sanitize.Safe {
	return sanitize.Line(t.now().In(t.loc).Format("15:04:05"))
}

func (t *tailer) state(ev client.StateChanged) {
	switch ev.State {
	case client.Connecting:
		if ev.Reason != "" {
			t.e.Printf("tail: connecting at %s: %s", t.clock(), sanitize.Line(ev.Reason))
		}
	case client.Listing:
		// A listing starts, also again on a live connection
		// (docs/DESIGN.md §5.7): the last one says nothing about it. It
		// may be refused (N62).
		t.fullList = false
	case client.Live:
		if t.live {
			// A listing again on the same connection (docs/DESIGN.md §5.6,
			// §5.7): nothing dropped. §3.1: rooms offered on a live
			// connection may be refused there too.
			t.refusedListing()
			return
		}
		t.live = true
		t.e.Printf("tail: live at %s", t.clock())
		t.resumeLive()
		t.refusedListing()
		if t.backoff {
			// With history, each room recovers what was sent meanwhile, and
			// it prints next (docs/DESIGN.md §6).
			switch {
			case !t.history:
				// docs/DESIGN.md §6.7: nothing to recover.
				t.e.Printf("tail: this server keeps no history; messages sent while disconnected are lost")
			case !t.roomsCap:
				// N6: without a room list, no room recovers.
				t.e.Printf("tail: this server has no room list; messages sent while disconnected are not loaded")
			case !t.fullList:
				// N62: room_list was refused: no room recovers.
				t.e.Printf("tail: this server refused the room list; messages sent while disconnected are not loaded")
			}
		}
		t.backoff = false
	case client.Backoff:
		t.backoff, t.live, t.fullList = true, false, false
		t.flush() // docs/DESIGN.md §6.2: on a disconnect
		if ev.RetryAfter > 0 {
			t.e.Printf("tail: reconnecting in %s at %s: %s (the server asks to wait %s)", sanitize.Line(roundDelay(ev.Delay)), t.clock(), sanitize.Line(ev.Reason), sanitize.Line(roundDelay(ev.RetryAfter)))
			return
		}
		t.e.Printf("tail: reconnecting in %s at %s: %s", sanitize.Line(roundDelay(ev.Delay)), t.clock(), sanitize.Line(ev.Reason))
	case client.SignedOut, client.Closed:
		t.flush()
		if ev.RetryAfter > 0 {
			t.e.Printf("tail: %s at %s: %s (the server asks to wait %s)", sanitize.Line(ev.State.String()), t.clock(), sanitize.Line(ev.Reason), sanitize.Line(roundDelay(ev.RetryAfter)))
			return
		}
		t.e.Printf("tail: %s at %s: %s", sanitize.Line(ev.State.String()), t.clock(), sanitize.Line(ev.Reason))
		if errors.Is(ev.Err, client.ErrAccountRemoved) {
			t.accountRemoved()
			if t.storedToken {
				// N71: the stored token belongs to the removed account.
				t.e.Printf("tail: to remove the stored account and this server's local state: apron-tui logout %s", cmdAddr(t.addr))
				noteQuery(t.e, t.addr)
			}
			return
		}
		// docs/DESIGN.md §7.7: for a newer account file, only an update helps.
		if ev.State == client.SignedOut && t.storedToken && !errors.Is(ev.Err, auth.ErrNewerFile) {
			if t.page {
				t.e.Printf("tail: to sign in again: apron-tui login %s", cmdAddr(t.addr))
				noteQuery(t.e, t.addr)
			} else {
				// login has nothing to offer on a server without a page.
				t.e.Printf("tail: to store a new token: apron-tui tail --token-stdin --save %s", cmdAddr(t.addr))
				noteQuery(t.e, t.addr)
			}
		}
	}
}

// maxToken bounds a token read from stdin.
const maxToken = 16 << 10

// givenAccount returns the account given for this run: a token from
// --token, --token-stdin, or $APRON_TOKEN, or a guest (docs/DESIGN.md
// §7.2, rows 1 and 2). nil: use the stored account. A non-zero code ends
// the command.
func givenAccount(ctx context.Context, prog string, getenv func(string) string, stdin io.Reader, tm signin.Terminal, guest bool, token string, fromStdin bool, e *out.Printer) (*auth.Account, int) {
	n := 0
	for _, b := range []bool{guest, token != "", fromStdin} {
		if b {
			n++
		}
	}
	if n > 1 {
		e.Printf("%s: use only one of --guest, --token, and --token-stdin", sanitize.Line(prog))
		return nil, 2
	}
	switch {
	case guest:
		return &auth.Account{Scheme: "guest"}, 0
	case fromStdin:
		var err error
		if tm != nil && tm.IsTerminal() {
			// docs/DESIGN.md §7.2: a token typed or pasted is not echoed,
			// so it stays out of the pane's scrollback; Ctrl+C cancels.
			token, err = promptTerminalToken(ctx, tm, e)
			if errors.Is(err, signin.ErrCancelled) || (err != nil && ctx.Err() != nil) {
				if ctx.Err() != nil {
					e.Printf("") // the signal left the prompt's line open
				}
				e.Printf("%s: cancelled", sanitize.Line(prog))
				return nil, 1
			}
		} else {
			token, err = readToken(stdin)
		}
		if err != nil {
			e.Printf("%s: --token-stdin: %s", sanitize.Line(prog), sanitize.Line(err.Error()))
			return nil, 2
		}
	case token == "" && getenv != nil:
		token = getenv("APRON_TOKEN")
		if token == "" {
			return nil, 0
		}
		// An exported variable outlives the run it was meant for: say
		// that it is used, and that the stored account is not.
		if prog == "tail" {
			e.Printf("tail: signing in with $APRON_TOKEN for this run; a stored account is not used")
		} else {
			e.Printf("%s: signing in with $APRON_TOKEN", sanitize.Line(prog))
		}
	}
	if token == "" {
		return nil, 0
	}
	token = strings.TrimSpace(token)
	if !signin.ValidToken(token) {
		e.Printf("%s: the token is empty, or holds control characters or invalid UTF-8", sanitize.Line(prog))
		return nil, 2
	}
	return &auth.Account{Scheme: "token", Token: token}, 0
}

// promptTerminalToken is login's token prompt on tm: raw mode, no echo, a
// wrapped paste joined. Raw mode is off and the key reader stopped when it
// returns, so what is asked next reads the terminal as usual.
func promptTerminalToken(ctx context.Context, tm signin.Terminal, e *out.Printer) (string, error) {
	restore, err := tm.MakeRaw()
	if err != nil {
		return "", err
	}
	e.SetRaw(true)
	e.BracketedPaste(true)
	undo := func() {
		e.BracketedPaste(false)
		restore()
		e.SetRaw(false)
	}
	k, err := signin.StartKeys(tm)
	if err != nil {
		undo()
		return "", err
	}
	defer func() { k.Stop(); undo() }()
	return signin.PromptToken(ctx, k.Keys, e, func() { e.Printf("") })
}

// readToken reads the first line of r.
func readToken(r io.Reader) (string, error) {
	if r == nil {
		return "", errors.New("stdin is empty")
	}
	// Up to the first newline only: from a terminal, Return ends the
	// token without Ctrl-D.
	// The limit leaves room for a CRLF after a token of maxToken bytes.
	line, err := bufio.NewReader(io.LimitReader(r, maxToken+2)).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	if len(line) > maxToken {
		return "", errors.New("the token is too long")
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return "", errors.New("stdin is empty")
	}
	return line, nil
}

func nameOf(u proto.User) string {
	n, _ := u.Name.Get()
	return n
}

// label is the name a room is printed by: its title, else its id.
func (t *tailer) label(id string) string {
	if title := t.titles[id]; title != "" {
		return title
	}
	return id
}

// wanted says whether a message belongs to the room being tailed. A move
// out of the room is shown too (§4.4: the reader's line moved), and so is a
// notice that names no room.
func (t *tailer) wanted(m proto.Message) bool {
	if t.want == "" || m.RoomID == "" {
		return true
	}
	id := t.tailed()
	return m.RoomID == id || m.PrevRoomID == id
}

// tailed is the room id the filter passes, for messages (wanted) and
// status lines (wants) alike: the resolved room, or the name as given
// while unresolved (not listed yet).
func (t *tailer) tailed() string {
	if t.roomID != "" {
		return t.roomID
	}
	return t.want
}

func (t *tailer) message(ev client.MessageApplied) {
	m := ev.Message
	if !t.wanted(m) {
		return
	}
	if t.json {
		t.printJSON(ev)
		return
	}
	// §2.1: a log_id is Unix epoch milliseconds, and clients may show it
	// as a time. A notice has none (N17): it is shown at arrival.
	at := t.now()
	if id, err := proto.ParseLogID(m.LogID); err == nil {
		at = time.UnixMilli(int64(id))
	}
	parts := []sanitize.Safe{sanitize.Line(at.In(t.loc).Format("15:04"))}
	if m.RoomID != "" {
		label := ev.RoomTitle
		if label == "" {
			label = t.label(m.RoomID)
		}
		parts = append(parts, sanitize.Ident("#"+label))
	}
	if ev.Change == client.ChangeNotice {
		parts = append(parts, sanitize.Line("*"), sanitize.Line(text(m)))
		t.o.Println(parts...)
		return
	}
	var from proto.User
	if m.From != nil {
		from = *m.From
	}
	parts = append(parts, sanitize.Line("<"+sanitize.Name(nameOf(from), from.UserID).String()+">"))
	switch ev.Change {
	case client.ChangeDeleted:
		parts = append(parts, sanitize.Line("(deleted)"))
	case client.ChangeEdited:
		parts = append(parts, sanitize.Line(text(m)), sanitize.Line("(edited)"))
	case client.ChangeUpdated:
		// N7: a live embed changed; not an edit.
		parts = append(parts, sanitize.Line(text(m)), sanitize.Line("(updated)"))
	case client.ChangeMoved:
		parts = append(parts, sanitize.Line(text(m)), sanitize.Line("(moved from"), sanitize.Line(sanitize.Ident("#"+t.label(m.PrevRoomID)).String()+")"))
	default:
		parts = append(parts, sanitize.Line(text(m)))
	}
	t.o.Println(parts...)
}

// text is a message's text on one line, followed by a label for each embed
// (§3.5.2: an embed a client does not render gets a labelled fallback).
func text(m proto.Message) string {
	if m.Body == nil {
		return ""
	}
	var b []string
	if s, _ := m.Body.Text.Get(); strings.TrimSpace(s) != "" {
		// One line: each run of white space, line breaks included, is
		// one space.
		b = append(b, strings.Join(strings.Fields(s), " "))
	}
	embeds, _ := m.Body.Embeds.Get()
	for _, raw := range embeds {
		em := proto.ReadEmbed(raw) // a bad embed leaves the kind empty
		kind := sanitize.Ident(em.Kind).String()
		if kind == "" {
			kind = "embed"
		}
		s := "[" + kind
		if title := sanitize.Ident(em.Title).String(); title != "" {
			s += ": " + title
		}
		b = append(b, s+"]")
	}
	return strings.Join(b, " ")
}

// printJSON prints {"change": ..., "record": <as received>}, ASCII-escaped.
// Duplicate member names pass through as received (N29).
func (t *tailer) printJSON(ev client.MessageApplied) {
	line := `{"change":"` + ev.Change.String() + `","record":` + string(ev.Raw) + `}`
	s, err := sanitize.JSON([]byte(line))
	if err != nil {
		t.e.Printf("tail: a record could not be printed as JSON")
		return
	}
	t.o.JSON(s)
}
