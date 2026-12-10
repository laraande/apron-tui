package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/term"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

const checkUsage = `usage: apron-tui check [flags] [<address> ...]

Connect to each server without signing in and print what it says about
itself in its first frame: its title, the protocol version it speaks, its
software, how it signs in, and its capabilities. Nothing is sent but the
connection, and nothing is stored.

<address> is a server address such as wss://chat.example/ws, or a host name
(wss://host/). Without one, every server in servers.toml is checked.

flags:
`

// checkEnv is what runCheck needs from outside, so tests can replace it.
type checkEnv struct {
	term      terminal // asked on for an insecure connection (N79); nil: none
	errTTY    bool     // stderr is a terminal, where the question shows
	configDir func() (string, error)
	dialBare  func(context.Context, client.Config) (*client.Bare, error)
}

func runCheck(ctx context.Context, args []string, o, e *out.Printer, stderr io.Writer) int {
	env := checkEnv{term: stdTerminal{os.Stdin}, configDir: config.Dir, dialBare: client.DialBare}
	// N79: the insecure question shows on stderr, so it must be a terminal.
	if f, ok := stderr.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		env.errTTY = true
	}
	return checkWith(ctx, env, args, o, e)
}

func checkWith(ctx context.Context, env checkEnv, args []string, o, e *out.Printer) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(e.Writer())
	insecure := fs.Bool("insecure", false, "for development: connect ws:// to another machine (no encryption) without asking; certificates are still checked")
	fs.Usage = func() {
		_, _ = io.WriteString(fs.Output(), checkUsage) // usage text: nothing to do if it fails
		fs.PrintDefaults()
	}
	pos, err := parseInterleaved(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	var addrs []string
	add := func(a string) {
		// Two spellings of one server are checked once, as the UI
		// connects them once.
		if !slices.Contains(addrs, a) {
			addrs = append(addrs, a)
		}
	}
	for _, p := range pos {
		a, err := auth.Normalize(p)
		if err != nil {
			e.Printf("check: %s: %s", sanitize.Line(withoutQuery(p)), sanitize.Line(err.Error()))
			return 2
		}
		add(a)
	}
	code := 0
	if len(addrs) == 0 {
		// V-S-7: the config directory is checked before it is read.
		dir, err := env.configDir()
		if err != nil {
			e.Printf("check: %s", sanitize.Line(err.Error()))
			return 1
		}
		cfg, err := config.Load(dir)
		if err != nil {
			e.Printf("check: %s", sanitize.Line(err.Error()))
			return 1
		}
		for _, s := range cfg.Servers {
			a, err := auth.Normalize(s.Address)
			if err != nil {
				// One bad entry does not stop the others (N79).
				e.Printf("check: servers.toml: %s: %s", sanitize.Line(withoutQuery(s.Address)), sanitize.Line(err.Error()))
				code = 1
				continue
			}
			add(a)
		}
		if len(addrs) == 0 && code == 0 {
			e.Printf("check: no server address given, and servers.toml lists none")
			return 2
		}
	}
	printed := false // a server's block is on stdout: the next one is set apart
	for _, a := range addrs {
		if ctx.Err() != nil {
			return max(code, 1)
		}
		if c := checkOne(ctx, env, a, *insecure, printed, o, e); c > code {
			code = c
		} else if c == 0 {
			printed = true
		}
	}
	return code
}

// checkOne connects to addr, prints its server frame, and closes the
// connection. It sends no auth: a bare connection holds no account
// (docs/DESIGN.md §7.3).
func checkOne(ctx context.Context, env checkEnv, addr string, insecureFlag, apart bool, o, e *out.Printer) int {
	shown := withoutQuery(addr)
	// N79: a ws:// address of another machine is asked about as in tail:
	// nothing secret is sent here, but the answers could be forged.
	// The question names the address without its query too; whether it is
	// insecure depends only on the scheme and the host.
	insecure, code := confirmInsecure(ctx, "check", shown, insecureFlag, env.term, env.errTTY, e)
	if code != 0 {
		return code
	}
	b, err := env.dialBare(ctx, client.Config{Address: addr, Insecure: insecure, Agent: "apron-tui/" + version})
	if err != nil {
		reason := err.Error()
		var de *client.DialError
		if errors.As(err, &de) {
			reason = de.Reason
			if de.RetryAfter > 0 {
				// N43: a server at capacity says when to try again.
				reason += " (the server asks to wait " + de.RetryAfter.String() + ")"
			}
		}
		e.Printf("check: %s: %s", sanitize.Line(shown), sanitize.Line(reason))
		return 1
	}
	srv := b.Server()
	b.Close()
	if apart {
		o.Printf("")
	}
	printServer(o, shown, srv)
	return 0
}

// printServer prints the server frame (§3.1) of the server at shown, every
// string of it through sanitize (§5.4).
func printServer(o *out.Printer, shown string, srv proto.Server) {
	row := func(label string, v sanitize.Safe) {
		if v.String() != "" {
			o.Printf("  %-13s %s", sanitize.Line(label), v)
		}
	}
	o.Printf("%s", sanitize.Line(shown))
	row("title", sanitize.Ident(srv.Title))
	row("description", sanitize.Line(srv.Description))
	ver := "Apron v" + strconv.Itoa(srv.Apron)
	if srv.Apron != 10 && srv.Apron != 11 {
		// §3.1, docs/DESIGN.md §1: another version is a warning, not an error.
		ver += " (apron-tui speaks v10 and v11; some features may not work)"
	}
	row("protocol", sanitize.Line(ver))
	row("software", sanitize.Line(srv.Agent))
	row("sign-in", sanitize.Line(list(srv.Auth)))
	if up := srv.SignupSchemes(); !slices.Equal(up, srv.Auth) {
		su := list(up)
		if su == "" {
			su = "(none)"
		}
		row("sign-up", sanitize.Line(su))
	}
	// Sorted, so two servers compare line by line: their order means
	// nothing (§4), unlike auth's, a preference order (§3.1), kept as sent.
	caps := wrapList(sortedItems(srv.Capabilities), capsWidth)
	if len(caps) == 0 {
		caps = []string{"(none)"}
	}
	for i, l := range caps {
		if i == 0 {
			row("capabilities", sanitize.Line(l))
		} else {
			row("", sanitize.Line(l))
		}
	}
}

// capsWidth is the most runes of capabilities on one line, so that none is
// cut off by sanitize.Line's bound.
const capsWidth = 64

// item is s as sanitize.Ident shows it, quoted when it holds a comma, so
// that one item cannot pass for several.
func item(s string) string {
	v := sanitize.Ident(s).String()
	if strings.Contains(v, ",") {
		v = strconv.Quote(v)
	}
	return v
}

// sortedItems is items sorted as item shows them.
func sortedItems(items []string) []string {
	s := slices.Clone(items)
	slices.SortStableFunc(s, func(a, b string) int { return strings.Compare(item(a), item(b)) })
	return s
}

// list joins items with ", " (see item).
func list(items []string) string {
	return strings.Join(wrapList(items, 0), "")
}

// wrapList joins items with ", " (see item) into lines of at most width
// runes, an item longer than that on a line of its own; width 0 is one
// line.
func wrapList(items []string, width int) []string {
	var lines []string
	cur := ""
	for _, s := range items {
		v := item(s)
		if v == "" {
			continue
		}
		switch {
		case cur == "":
			cur = v
		case width > 0 && utf8.RuneCountInString(cur)+2+utf8.RuneCountInString(v) > width:
			lines = append(lines, cur+",")
			cur = v
		default:
			cur += ", " + v
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

// withoutQuery is addr without its query, which may carry a secret
// (docs/DESIGN.md §8.13, as debug.log names the server).
func withoutQuery(addr string) string {
	u, err := url.Parse(addr)
	if err != nil {
		before, _, _ := strings.Cut(addr, "?")
		return before
	}
	u.RawQuery, u.ForceQuery = "", false
	return u.String()
}
