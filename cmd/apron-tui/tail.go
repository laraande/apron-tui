package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/debuglog"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

const tailUsage = `usage: apron-tui tail --guest [flags] [<address>] ['#room']

Print the live messages of a server, one line each:

  14:02 #general <ada> text of the message

<address> is a server address such as wss://chat.example/ws, or a host name
(wss://host/). Without it, the one server in servers.toml is used.

'#room' (quoted: an unquoted # starts a comment in the shell) or --room
prints only that room, named by its id or by its title. A title that more
than one joined room has is refused; use the room id.

For now tail signs in only as a guest, with a new identity each time; signing
in with a stored account arrives with "apron-tui login".

flags:
`

// tailEnv is what runTail needs from outside, so tests can replace it.
type tailEnv struct {
	configDir  func() (string, error)
	stateDir   func() (string, error)
	newSession func(client.Config) (*client.Session, error)
	now        func() time.Time
	loc        *time.Location
}

var defaultTailEnv = tailEnv{
	configDir:  config.Dir,
	stateDir:   config.StateDir,
	newSession: client.New,
	now:        time.Now,
	loc:        time.Local,
}

func runTail(ctx context.Context, args []string, o, e *out.Printer) int {
	return tailWith(ctx, defaultTailEnv, args, o, e)
}

func tailWith(ctx context.Context, env tailEnv, args []string, o, e *out.Printer) int {
	fs := flag.NewFlagSet("tail", flag.ContinueOnError)
	fs.SetOutput(e.Writer())
	guest := fs.Bool("guest", false, "sign in as a guest: a new identity on every run")
	name := fs.String("name", "", "the display name a guest asks for")
	asJSON := fs.Bool("json", false, "print one JSON object per change, all strings ASCII-escaped")
	debug := fs.Bool("debug", false, "log every frame (redacted) to debug.log in the state directory")
	roomFlag := fs.String("room", "", "print only this room, by id or title")
	insecure := fs.Bool("insecure", false, "allow ws:// to a server that is not local (no encryption); certificates are still checked")
	fs.Usage = func() {
		io.WriteString(fs.Output(), tailUsage)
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
	room := strings.TrimPrefix(*roomFlag, "#")
	for _, p := range pos {
		switch {
		case strings.HasPrefix(p, "#") && *roomFlag == "" && room == "":
			room = strings.TrimPrefix(p, "#")
		case addrArg == "" && !strings.HasPrefix(p, "#"):
			addrArg = p
		default:
			e.Printf("tail: unexpected argument %s", sanitize.Line(p))
			return 2
		}
	}
	// N1: what the user sends loses bidi controls; a control character in
	// a name is a mistake, not something to send.
	if strings.ContainsFunc(*name, func(r rune) bool { return r < 0x20 || (r >= 0x7f && r <= 0x9f) }) {
		e.Printf("tail: --name must not contain control characters")
		return 2
	}
	*name = sanitize.Outgoing(*name)
	if !*guest {
		e.Printf("tail: use --guest; signing in with a stored account is not available yet (it arrives with \"apron-tui login\")")
		return 2
	}

	// V-S-7: the config directory is checked on every run, also when the
	// address is on the command line.
	dir, err := env.configDir()
	if err != nil {
		e.Printf("tail: %s", sanitize.Line(err.Error()))
		return 1
	}
	cfg, err := config.Load(dir)
	if err != nil {
		e.Printf("tail: %s", sanitize.Line(err.Error()))
		return 1
	}
	addr, err := pickAddress(addrArg, cfg)
	if err != nil {
		e.Printf("tail: %s", sanitize.Line(err.Error()))
		return 2
	}

	ccfg := client.Config{Address: addr, Insecure: *insecure, Name: *name, Agent: "apron-tui/" + version}
	if *debug {
		sd, err := env.stateDir()
		if err == nil {
			var l *debuglog.Log
			if l, err = debuglog.Open(sd); err == nil {
				defer l.Close()
				ccfg.Frames = l.Frame
				ccfg.Log = l.Logger()
				l.Note("tail started")
				e.Printf("tail: --debug writes every frame, message text included, to %s", sanitize.Line(l.Path()))
			}
		}
		if err != nil {
			e.Printf("tail: cannot open the debug log: %s", sanitize.Line(err.Error()))
			return 1
		}
	}
	s, err := env.newSession(ccfg)
	if err != nil {
		e.Printf("tail: %s: %s", sanitize.Line(addr), sanitize.Line(err.Error()))
		return 2
	}

	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	t := &tailer{o: o, e: e, addr: addr, want: room, json: *asJSON, now: env.now, loc: env.loc, stop: stop, titles: map[string]string{}}
	done := make(chan error, 1)
	go func() { done <- s.Run(runCtx) }()
	for ev := range s.Events() {
		t.event(ev)
	}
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

// pickAddress returns the normalized address from the argument, or the one
// server of servers.toml.
func pickAddress(arg string, cfg config.Config) (string, error) {
	if arg == "" {
		switch len(cfg.Servers) {
		case 0:
			return "", errors.New("no server address given, and servers.toml lists none")
		case 1:
			arg = cfg.Servers[0].Address
		default:
			return "", errors.New("servers.toml lists several servers; name one")
		}
	}
	a, err := auth.Normalize(arg)
	if err != nil {
		return "", err
	}
	return a, nil
}

// tailer prints the events of one session (docs/DESIGN.md §8.12).
type tailer struct {
	o, e *out.Printer
	addr string
	json bool
	now  func() time.Time
	loc  *time.Location
	stop func() // ends the session, for an ambiguous #room
	code int    // exit code set by the tailer itself; 0 if none

	want   string            // #room as given; "" prints every room
	roomID string            // the room_id want resolved to, once listed
	titles map[string]string // room_id -> title of joined rooms
	shown  string            // title and version last printed
}

func (t *tailer) event(ev client.Event) {
	switch ev := ev.(type) {
	case client.StateChanged:
		t.state(ev)
	case client.ServerChanged:
		t.server(ev)
	case client.SignedIn:
		line := "tail: signed in as %s (@%s)"
		if ev.NewIdentity {
			line += ", a new guest identity"
		}
		t.e.Printf(line, sanitize.Name(nameOf(ev.You), ev.You.UserID), sanitize.Ident(ev.You.UserID))
	case client.RoomsListed:
		t.rooms(ev.Joined)
	case client.Notice:
		t.e.Printf("tail: server: %s", sanitize.Line(ev.Text))
	case client.MessageApplied:
		t.message(ev)
	}
}

// server prints the server's name when it first arrives or changes. §3.1:
// the address is shown with the title; without a visible title, the
// address is the name.
func (t *tailer) server(ev client.ServerChanged) {
	srv := ev.Server
	title := sanitize.Ident(srv.Title)
	key := title.String() + "\x00" + strconv.Itoa(srv.Apron)
	if key == t.shown {
		return // a later server frame with the same name
	}
	t.shown = key
	if strings.TrimSpace(title.String()) == "" {
		t.e.Printf("tail: %s", sanitize.Line(t.addr))
	} else {
		t.e.Printf("tail: %s (%s)", title, sanitize.Line(t.addr))
	}
	if ev.OtherVersion {
		t.e.Printf("tail: server speaks Apron v%s; some features may not work", sanitize.Line(strconv.Itoa(srv.Apron)))
	}
}

// rooms resolves #room against the joined rooms (N44): a room_id wins; a
// title counts only when exactly one joined room has it.
func (t *tailer) rooms(joined []client.Room) {
	for _, r := range joined {
		t.titles[r.ID] = r.Title
	}
	if t.want == "" {
		return
	}
	var byTitle []string
	for _, r := range joined {
		if r.ID == t.want {
			t.roomID = r.ID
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
		t.e.Printf("tail: printing #%s (room id %s)", sanitize.Ident(t.want), sanitize.Ident(t.roomID))
	case 0:
		t.roomID = t.want
		t.e.Printf("tail: no joined room is #%s; printing its messages if any arrive", sanitize.Ident(t.want))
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

func (t *tailer) state(ev client.StateChanged) {
	switch ev.State {
	case client.Connecting:
		if ev.Reason != "" {
			t.e.Printf("tail: connecting: %s", sanitize.Line(ev.Reason))
		}
	case client.Live:
		t.e.Printf("tail: live")
	case client.SignedOut, client.Closed:
		if t.code != 0 {
			return // the tailer ended the session and said why
		}
		if ev.RetryAfter > 0 {
			t.e.Printf("tail: %s: %s (the server asks to wait %s)", sanitize.Line(ev.State.String()), sanitize.Line(ev.Reason), sanitize.Line(ev.RetryAfter.String()))
			return
		}
		t.e.Printf("tail: %s: %s", sanitize.Line(ev.State.String()), sanitize.Line(ev.Reason))
	}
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
	id := t.roomID
	if id == "" {
		id = t.want // not listed yet
	}
	return m.RoomID == id || m.PrevRoomID == id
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
		parts = append(parts, sanitize.Line(text(m)), sanitize.Line("(moved from"), sanitize.Ident("#"+t.label(m.PrevRoomID)+")"))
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
		var em struct {
			Kind  string `json:"kind"`
			Title string `json:"title"`
		}
		proto.Unmarshal(raw, &em)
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
