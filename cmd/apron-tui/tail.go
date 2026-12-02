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

const tailUsage = `usage: apron-tui tail --guest [flags] [<address>] [#room]

Print the live messages of a server, one line each:

  14:02 #general <ada> text of the message

<address> is a server address such as wss://chat.example/ws, or a host name
(wss://host/). Without it, the one server in servers.toml is used. #room
prints only that room, by room id or title.

For now tail signs in only as a guest, with a new identity each time; signing
in with a stored account arrives with "apron-tui login".

flags:
`

// tailEnv is what runTail needs from outside, so tests can replace it.
type tailEnv struct {
	configDir   func() (string, error)
	stateDir    func() (string, error)
	newSession  func(client.Config) (*client.Session, error)
	now         func() time.Time
	loc         *time.Location
	dialContext func(client.Config) client.Config // tests: point the dialer at a fake server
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
	var addrArg, room string
	for _, p := range pos {
		switch {
		case strings.HasPrefix(p, "#") && room == "":
			room = strings.TrimPrefix(p, "#")
		case addrArg == "" && !strings.HasPrefix(p, "#"):
			addrArg = p
		default:
			e.Printf("tail: unexpected argument %s", sanitize.Line(p))
			return 2
		}
	}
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
	if env.dialContext != nil {
		ccfg = env.dialContext(ccfg)
	}
	s, err := env.newSession(ccfg)
	if err != nil {
		e.Printf("tail: %s: %s", sanitize.Line(addr), sanitize.Line(err.Error()))
		return 2
	}

	t := &tailer{o: o, e: e, addr: addr, room: room, json: *asJSON, now: env.now, loc: env.loc}
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	for ev := range s.Events() {
		t.event(ev)
	}
	err = <-done
	if ctx.Err() != nil {
		return 0 // interrupted: a normal end
	}
	if err != nil {
		return 1
	}
	return 0
}

// parseInterleaved parses flags that may come after positional arguments.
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
	room string // filter: room_id or title; "" for all
	json bool
	now  func() time.Time
	loc  *time.Location
}

func (t *tailer) event(ev client.Event) {
	switch ev := ev.(type) {
	case client.StateChanged:
		t.state(ev)
	case client.ServerChanged:
		srv := ev.Server
		// §3.1: the address is shown with the title; without a title,
		// the address is the name.
		if srv.Title == "" {
			t.e.Printf("tail: %s", sanitize.Line(t.addr))
		} else {
			t.e.Printf("tail: %s (%s)", sanitize.Ident(srv.Title), sanitize.Line(t.addr))
		}
		if ev.OtherVersion {
			t.e.Printf("tail: server speaks Apron v%s; some features may not work", sanitize.Line(strconv.Itoa(srv.Apron)))
		}
	case client.SignedIn:
		t.e.Printf("tail: signed in as %s (@%s), a new guest identity", sanitize.Name(nameOf(ev.You), ev.You.UserID), sanitize.Ident(ev.You.UserID))
	case client.RoomsListed:
		if t.room != "" && !matchesAny(ev.Joined, t.room) {
			t.e.Printf("tail: no joined room is #%s; printing its messages if any arrive", sanitize.Ident(t.room))
		}
	case client.Notice:
		t.e.Printf("tail: server: %s", sanitize.Line(ev.Text))
	case client.MessageApplied:
		t.message(ev)
	}
}

func (t *tailer) state(ev client.StateChanged) {
	switch ev.State {
	case client.Connecting:
		if ev.Reason == "" {
			return
		}
	case client.Live:
		if t.room != "" {
			t.e.Printf("tail: live; printing #%s", sanitize.Ident(t.room))
		} else {
			t.e.Printf("tail: live")
		}
		return
	case client.SignedOut, client.Closed:
		if ev.RetryAfter > 0 {
			t.e.Printf("tail: %s: %s (the server asks to wait %s)", sanitize.Line(ev.State.String()), sanitize.Line(ev.Reason), sanitize.Line(ev.RetryAfter.String()))
			return
		}
		t.e.Printf("tail: %s: %s", sanitize.Line(ev.State.String()), sanitize.Line(ev.Reason))
		return
	default:
		return
	}
}

func matchesAny(rooms []client.Room, want string) bool {
	for _, r := range rooms {
		if r.ID == want || r.Title == want {
			return true
		}
	}
	return false
}

func nameOf(u proto.User) string {
	n, _ := u.Name.Get()
	return n
}

func (t *tailer) message(ev client.MessageApplied) {
	m := ev.Message
	if t.room != "" && m.RoomID != t.room && (ev.RoomTitle == "" || ev.RoomTitle != t.room) {
		return
	}
	if t.json {
		t.printJSON(ev)
		return
	}
	at := t.now()
	if id, err := proto.ParseLogID(m.LogID); err == nil {
		at = time.UnixMilli(int64(id))
	}
	parts := []sanitize.Safe{sanitize.Line(at.In(t.loc).Format("15:04"))}
	if m.RoomID != "" {
		label := ev.RoomTitle
		if label == "" {
			label = m.RoomID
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
	case client.ChangeMoved:
		parts = append(parts, sanitize.Line(text(m)), sanitize.Line("(moved)"))
	default:
		parts = append(parts, sanitize.Line(text(m)))
	}
	t.o.Println(parts...)
}

// text is a message's text on one line, or its embeds when it has none.
func text(m proto.Message) string {
	if m.Body == nil {
		return ""
	}
	if s, _ := m.Body.Text.Get(); strings.TrimSpace(s) != "" {
		// One line: each run of white space, line breaks included, is
		// one space.
		return strings.Join(strings.Fields(s), " ")
	}
	embeds, _ := m.Body.Embeds.Get()
	var b []string
	for _, raw := range embeds {
		var em struct {
			Kind  string `json:"kind"`
			Title string `json:"title"`
		}
		proto.Unmarshal(raw, &em)
		s := "[" + sanitize.Ident(em.Kind).String()
		if em.Title != "" {
			s += ": " + sanitize.Ident(em.Title).String()
		}
		b = append(b, s+"]")
	}
	return strings.Join(b, " ")
}

// printJSON prints {"change": ..., "record": <as received>}, ASCII-escaped.
func (t *tailer) printJSON(ev client.MessageApplied) {
	line := `{"change":"` + ev.Change.String() + `","record":` + string(ev.Raw) + `}`
	s, err := sanitize.JSON([]byte(line))
	if err != nil {
		return
	}
	t.o.JSON(s)
}
