package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/term"

	"github.com/laraande/apron-tui/internal/addr"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/signin"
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
	term      signin.Terminal // asked on for an insecure connection (N79); nil: none
	errTTY    bool            // stderr is a terminal, where the question shows
	configDir func() (string, error)
	dialBare  func(context.Context, client.Config) (*client.Bare, error)
}

func runCheck(ctx context.Context, args []string, o, e *out.Printer, stderr io.Writer) int {
	env := checkEnv{term: signin.StdTerminal{F: os.Stdin}, configDir: config.Dir, dialBare: client.DialBare}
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
		a, err := addr.Normalize(p)
		if err != nil {
			e.Printf("check: %s: %s", sanitize.Line(addr.Label(p)), sanitize.Line(err.Error()))
			return 2
		}
		add(a)
	}
	code := 0
	if len(addrs) == 0 {
		_, cfg, err := loadConfig(env.configDir)
		if err != nil {
			e.Printf("check: %s", sanitize.Line(err.Error()))
			return 1
		}
		for _, s := range cfg.Servers {
			a, err := addr.Normalize(s.Address)
			if err != nil {
				// One bad entry does not stop the others (N79).
				e.Printf("check: servers.toml: %s: %s", sanitize.Line(entryShown(s.Address)), sanitize.Line(err.Error()))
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

// checkOne connects to address, prints its server frame, and closes the
// connection. It sends no auth: a bare connection holds no account
// (docs/DESIGN.md §7.3).
func checkOne(ctx context.Context, env checkEnv, address string, insecureFlag, apart bool, o, e *out.Printer) int {
	shown := addr.Label(address)
	// N79: a ws:// address of another machine is asked about as in tail:
	// nothing secret is sent here, but the answers could be forged.
	// The question names the address without its query too; whether it is
	// insecure depends only on the scheme and the host.
	insecure, code := confirmInsecure(ctx, "check", shown, insecureFlag, env.term, env.errTTY, e)
	if code != 0 {
		return code
	}
	b, err := env.dialBare(ctx, client.Config{Address: address, Insecure: insecure, Agent: "apron-tui/" + version})
	if err != nil {
		reason := err.Error()
		var de *client.DialError
		if errors.As(err, &de) {
			reason = de.Reason
			if de.RetryAfter > 0 {
				// N43: a server at capacity says when to try again.
				reason += " (the server asks to wait " + roundDelay(de.RetryAfter) + ")"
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
	// wrapped prints lines (from wrapList) under label, each through
	// sanitize.Line, the label on the first only.
	wrapped := func(label string, lines []string) {
		for i, l := range lines {
			if i > 0 {
				label = ""
			}
			row(label, sanitize.Line(l))
		}
	}
	// Auth keeps the order sent: a preference order (§3.1).
	wrapped("sign-in", wrapList(srv.Auth, wrapWidth))
	// Compared as shown, so a sign-up row is never a copy of sign-in; but
	// when sign-in shows nothing (so has no row), a sign-up list the server
	// sent that shows nothing too still says (none).
	up := srv.SignupSchemes()
	shownIn := shownItems(srv.Auth)
	if _, sent := srv.Signup.Get(); !slices.Equal(shownItems(up), shownIn) || (len(shownIn) == 0 && sent) {
		su := wrapList(up, wrapWidth)
		if len(su) == 0 {
			su = []string{noneShown}
		}
		wrapped("sign-up", su)
	}
	// Sorted, so two servers compare line by line: their order means
	// nothing (§4), unlike auth's.
	caps := wrapList(sortedItems(srv.Capabilities), wrapWidth)
	if len(caps) == 0 {
		caps = []string{noneShown}
	}
	wrapped("capabilities", caps)
}

// wrapWidth is the most cells of a wrapped row's value on one line (the
// sign-in, sign-up and capabilities rows), so that a long list is not cut
// off by sanitize.Line's bound. An item that is wider once its comma is
// counted goes past it, on a line of its own: a sanitize.Ident of
// sanitize.MaxIdentWidth cells (64, as wide as this) followed by its comma
// is 65, and a quoted one (see item) at most 2*64+2+1.
const wrapWidth = 64

// item is s as sanitize.Ident shows it, quoted when it holds a comma, a
// `"` or a `\`, or reads as the empty-list placeholder, so that one item
// cannot pass for several, two cannot pass for one, and a list of one is
// not taken for none. Only the ASCII `,` `"` `\` and the exact text
// (none) count: look-alikes (“ ”, ， or a Cyrillic о) are not caught.
// Quoting escapes only `"` and `\`, so every `\` shown is an escaped one:
// sanitize.Ident has made the rest safe, and escaping more (as
// strconv.Quote does) would grow an item past sanitize.Line's bound.
func item(s string) string {
	v := sanitize.Ident(s).String()
	if strings.ContainsAny(v, `,"\`) || v == noneShown {
		v = `"` + quoteEscaper.Replace(v) + `"`
	}
	return v
}

// noneShown is what the sign-up and capabilities rows show for an empty
// list.
const noneShown = "(none)"

var quoteEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`)

// shownItems is items as item shows them, the empty ones left out.
func shownItems(items []string) []string {
	var vs []string
	for _, s := range items {
		if v := item(s); v != "" {
			vs = append(vs, v)
		}
	}
	return vs
}

// sortedItems is items sorted as item shows them.
func sortedItems(items []string) []string {
	s := slices.Clone(items)
	slices.SortStableFunc(s, func(a, b string) int { return strings.Compare(item(a), item(b)) })
	return s
}

// wrapList joins items with ", " (see item) into lines of at most width
// cells, width 1 or more, the comma that ends every line but the last
// counted; an item wider than width once its own comma is counted is on a
// line of its own, and that line is wider than width.
func wrapList(items []string, width int) []string {
	vs := shownItems(items)
	var lines []string
	cur := ""
	for i, v := range vs {
		more := 0
		if i < len(vs)-1 {
			more = 1 // the comma after v, if v ends its line
		}
		switch {
		case cur == "":
			cur = v
		case sanitize.StringWidth(cur)+2+sanitize.StringWidth(v)+more > width:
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
