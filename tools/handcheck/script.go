package main

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// step is one line of a scenario.
type step struct {
	pos  string // file:line, for messages
	cmd  string
	args []string
	pane string // the client pane ("1" unless `on N`)
}

func (s step) String() string {
	var b strings.Builder
	b.WriteString(s.cmd)
	for _, a := range s.args {
		b.WriteByte(' ')
		if a == "" || strings.ContainsAny(a, " \t\r\n\"#\\") {
			b.WriteString(strconv.Quote(a))
		} else {
			b.WriteString(a)
		}
	}
	if s.pane != "1" && s.pane != "" {
		b.WriteString(" on " + s.pane)
	}
	return b.String()
}

// clientCmds take `on N` and act on a client pane.
var clientCmds = map[string]bool{
	"start": true, "quit": true, "key": true, "type": true,
	"see": true, "see-not": true, "seen": true, "row": true, "status": true, "size": true,
}

// parseFile reads a scenario, with its includes, into steps.
//
// scenarios is the scenarios folder on disk ("": the scenario's own
// folder). A scenario inside it, in a subfolder too, and each include are
// read through an os.Root on that folder, so neither an absolute path,
// `../` past the folder, nor a symlink can lead out (docs/HANDCHECK.md,
// "Untrusted input"). An include names a file relative to the file that
// includes it. One that would leave is refused before it is read, so an
// error never quotes a word of a file outside. A scenario named outside
// the scenarios folder (on the command line) is the user's own: its own
// folder is the root. An email address two sign-in lines use is refused
// (emailsOnce), and so is a user_id two `user` lines ask for (idsOnce).
func parseFile(path, scenarios string) ([]step, error) {
	steps, _, err := parseScenario(path, scenarios)
	return steps, err
}

// parseScenario is parseFile that also returns the scenario's bytes as
// read through the root, so the report shows the file that was checked.
func parseScenario(path, scenarios string) ([]step, []byte, error) {
	rootDir, name := filepath.Dir(path), filepath.Base(path)
	if scenarios != "" {
		sa, err := filepath.Abs(scenarios)
		if err != nil {
			return nil, nil, err
		}
		pa, err := filepath.Abs(path)
		if err != nil {
			return nil, nil, err
		}
		if rel, err := filepath.Rel(sa, pa); err == nil && filepath.IsLocal(rel) {
			rootDir, name = scenarios, rel
		}
	}
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = root.Close() }()
	data, err := root.ReadFile(name)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	steps, err := parseFileDepth(root, path, name, data, 0)
	if err == nil {
		err = emailsOnce(steps)
	}
	if err == nil {
		err = idsOnce(steps)
	}
	return steps, data, err
}

// userForm splits a `user` step's arguments into its form (NAME guest
// [DISPLAY], or NAME email ADDRESS) and the user_id a trailing `id ID`
// asks the server for (spec 3.2: user_id is a request with any scheme).
// hasID reports an `id` pair; `user x guest id` names the display "id".
func userForm(a []string) (form []string, id string, hasID bool) {
	if n := len(a); n >= 4 && a[n-2] == "id" {
		return a[:n-2], a[n-1], true
	}
	return a, "", false
}

// emailsOnce refuses a second `me email` or `user NAME email` line with an
// address an earlier one used (case apart, includes too): aprond refuses a
// second sign-in email to one address within 30 s, so the scenario would
// wait or fail there (R108). Posting as me from another client is `post me`.
func emailsOnce(steps []step) error {
	first := map[string]string{}
	for _, s := range steps {
		var addr string
		switch {
		case s.cmd == "server" && len(s.args) == 1 && s.args[0] == "restart":
			first = map[string]string{} // a new server, with its own limit
			continue
		case s.cmd == "me" && s.args[0] == "email":
			addr = s.args[1]
		case s.cmd == "user" && s.args[1] == "email":
			addr = s.args[2]
		default:
			continue
		}
		key := strings.ToLower(addr)
		if at, ok := first[key]; ok {
			return fmt.Errorf("%s: %s: email %s already signs in at %s; aprond refuses a second sign-in "+
				"email to one address within 30 s: give each user its own address, and use `post me` to post as me "+
				"from another client", s.pos, s.cmd, addr, at)
		}
		first[key] = s.pos
	}
	return nil
}

// idsOnce refuses a second `user ... id ID` line asking for an ID an
// earlier one asked for (case apart: aprond compares user_ids without
// case): the server gives the second user another id, so the step would
// fail only once everything is built and started. A `server restart`
// starts a server with nothing in it, so the ids are free again.
func idsOnce(steps []step) error {
	first := map[string]string{}
	for _, s := range steps {
		if s.cmd == "server" && len(s.args) == 1 && s.args[0] == "restart" {
			first = map[string]string{}
			continue
		}
		if s.cmd != "user" {
			continue
		}
		_, id, hasID := userForm(s.args)
		if !hasID {
			continue
		}
		key := strings.ToLower(id)
		if at, ok := first[key]; ok {
			return fmt.Errorf("%s: user: id %s is already asked for at %s; aprond gives a user_id once: "+
				"give each user its own id", s.pos, id, at)
		}
		first[key] = s.pos
	}
	return nil
}

// parseFileDepth parses data, the file name (a path inside root), shown
// as path in positions, reading its includes through root.
func parseFileDepth(root *os.Root, path, name string, data []byte, depth int) ([]step, error) {
	if depth > 8 {
		return nil, fmt.Errorf("%s: includes nest too deep", path)
	}
	var out []step
	for i, line := range strings.Split(string(data), "\n") {
		pos := fmt.Sprintf("%s:%d", path, i+1)
		words, err := tokenize(line)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", pos, err)
		}
		if len(words) == 0 {
			continue
		}
		s := step{pos: pos, cmd: words[0], args: words[1:], pane: "1"}
		if s.cmd == "include" {
			if len(s.args) != 1 {
				return nil, fmt.Errorf("%s: include takes one path", pos)
			}
			p := s.args[0]
			inc := filepath.Join(filepath.Dir(name), p)
			if filepath.IsAbs(p) || !filepath.IsLocal(inc) {
				return nil, fmt.Errorf("%s: include %q: the path leaves the scenarios folder", pos, p)
			}
			b, err := root.ReadFile(inc)
			if err != nil {
				return nil, fmt.Errorf("%s: include %q: %w", pos, p, err)
			}
			steps, err := parseFileDepth(root, filepath.Join(filepath.Dir(path), p), inc, b, depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, steps...)
			continue
		}
		if clientCmds[s.cmd] {
			if n := len(s.args); n >= 2 && s.args[n-2] == "on" {
				s.pane = s.args[n-1]
				if p, err := strconv.Atoi(s.pane); err != nil || p < 1 || p > 4 {
					return nil, fmt.Errorf("%s: on %q: a pane is 1 to 4", pos, s.pane)
				}
				s.args = s.args[:n-2]
			}
		}
		if err := validate(s); err != nil {
			return nil, fmt.Errorf("%s: %s: %w", pos, s.cmd, err)
		}
		out = append(out, s)
	}
	return out, nil
}

// tokenize splits a line into words: whitespace separates, "double
// quotes" group (with \" and \\ inside, and \n, \r, \t for a line feed,
// a carriage return and a tab, so that `type` can send them in one write),
// and # at the start of a word starts a comment (C# is a word).
func tokenize(line string) ([]string, error) {
	var words []string
	var cur strings.Builder
	in, quoted := false, false
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case quoted && c == '\\' && i+1 < len(line):
			i++
			switch e := line[i]; e {
			case 'n':
				cur.WriteByte('\n')
			case 'r':
				cur.WriteByte('\r')
			case 't':
				cur.WriteByte('\t')
			default:
				cur.WriteByte(e)
			}
		case quoted && c == '"':
			quoted = false
		case quoted:
			cur.WriteByte(c)
		case c == '"':
			quoted, in = true, true
		case c == '#' && !in:
			i = len(line)
		case c == ' ' || c == '\t' || c == '\r':
			if in {
				words = append(words, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteByte(c)
			in = true
		}
	}
	if quoted {
		return nil, fmt.Errorf("unclosed quote")
	}
	if in {
		words = append(words, cur.String())
	}
	return words, nil
}

// validate checks a step's arguments, so a typo fails before anything is
// built or started.
func validate(s step) error {
	a := s.args
	switch s.cmd {
	case "server":
		// `server restart` restarts it with an empty store (a step that
		// plays); otherwise more arguments for the server, such as
		// --title "Demo": its own flags, added after server-args of the
		// project file.
		if len(a) > 0 && a[0] == "restart" {
			if len(a) != 1 {
				return fmt.Errorf("server restart takes nothing after it")
			}
			break
		}
		if len(a) == 0 || !strings.HasPrefix(a[0], "-") {
			return fmt.Errorf("server ARGS...: the server's own flags, such as --disable-guests; or server restart")
		}
		// The project file's --store memory stays: `server restart`
		// starts a server with nothing in it, and a later flag would win.
		// So does --upload.dir: at start the server deletes the files in
		// it that its empty store doesn't know.
		for _, f := range a {
			name, _, _ := strings.Cut(strings.TrimLeft(f, "-"), "=")
			switch {
			case !strings.HasPrefix(f, "-"):
			case name == "store":
				return fmt.Errorf("server: --store is the project file's (memory), so `server restart` starts with nothing in it")
			case name == "upload.dir":
				return fmt.Errorf("server: --upload.dir is the project file's (the run's own folder): at start the server deletes the files in it that it doesn't know")
			}
		}
	case "me":
		switch {
		case len(a) >= 1 && len(a) <= 2 && a[0] == "guest":
		case len(a) == 2 && a[0] == "email":
		default:
			return fmt.Errorf("me guest [NAME] | me email ADDRESS")
		}
	case "user":
		form, id, hasID := userForm(a)
		switch {
		case len(form) >= 2 && len(form) <= 3 && form[1] == "guest":
		case len(form) == 3 && form[1] == "email":
		default:
			return fmt.Errorf("user NAME guest [DISPLAY] [id ID] | user NAME email ADDRESS [id ID]")
		}
		if hasID && id == "" {
			return fmt.Errorf("id needs a user_id")
		}
		if strings.HasPrefix(id, "@") {
			return fmt.Errorf("id %s: give the user_id without the @", id)
		}
		if a[0] == "me" {
			return fmt.Errorf("me is the client's account; name the user otherwise")
		}
	case "room":
		if len(a) < 3 || a[1] != "by" {
			return fmt.Errorf("room TITLE by USER [with NAME...] [say TEXT]")
		}
		rest := a[3:]
		if len(rest) > 0 && rest[0] == "with" {
			rest = rest[1:]
			n := 0
			for len(rest) > 0 && rest[0] != "say" {
				rest, n = rest[1:], n+1
			}
			if n == 0 {
				return fmt.Errorf("with needs at least one name")
			}
		}
		if len(rest) > 0 {
			if rest[0] != "say" || len(rest) != 2 {
				return fmt.Errorf("room TITLE by USER [with NAME...] [say TEXT]")
			}
		}
	case "post":
		if len(a) < 3 {
			return errPostForm
		}
		if _, _, ok := postOptions(a[3:]); !ok {
			return errPostForm
		}
	case "share":
		switch {
		case len(a) == 3 && (a[2] == "pending" || a[2] == "picture"):
			return fmt.Errorf("share USER ROOM TITLE %s: no TITLE (\"\" for a file without one)", a[2])
		case len(a) == 3, len(a) == 4 && (a[3] == "pending" || a[3] == "picture"):
		case len(a) == 5 && a[3] == "type":
			if !mediaTypeRE.MatchString(a[4]) {
				return fmt.Errorf("type %q is not a media type, such as video/mp4", a[4])
			}
		default:
			return fmt.Errorf("share USER ROOM TITLE [type TYPE | picture | pending]")
		}
	case "embed":
		hasURL := len(a) == 6 && a[4] == "url"
		switch {
		case len(a) != 4 && !hasURL:
			return fmt.Errorf("embed USER ROOM KIND TITLE [url ADDRESS] (\"\" for no TITLE)")
		case a[2] == "":
			return fmt.Errorf("no KIND, such as iframe or poll")
		case a[2] == "upload":
			return fmt.Errorf("a file is posted with share USER ROOM TITLE")
		case a[2] == "append":
			return fmt.Errorf("append is not supported: nothing here writes its text")
		case hasURL && a[5] == "":
			return fmt.Errorf("no ADDRESS after url (leave url out for an embed without one)")
		case hasURL && a[2] == "terminal":
			// The server owns it (spec 4.8.2): aprond drops a sender's.
			return fmt.Errorf("a terminal takes no url: the server gives it one when its output starts")
		}
	case "read":
		if len(a) != 2 && (len(a) != 4 || a[2] != "to") {
			return fmt.Errorf("read USER ROOM [to TEXT]")
		}
	case "cursor":
		if (len(a) != 3 || a[2] != "none") && (len(a) != 4 || a[2] != "at") {
			return fmt.Errorf("cursor USER ROOM at TEXT, or cursor USER ROOM none")
		}
	case "typing":
		if len(a) != 2 && len(a) != 3 {
			return fmt.Errorf("typing USER ROOM [SECONDS]")
		}
		if _, err := typingSeconds(a); err != nil {
			return err
		}
	case "start":
		if len(a) > 1 || len(a) == 1 && a[0] != "half-blocks" {
			return fmt.Errorf("start [half-blocks]")
		}
	case "size":
		if len(a) == 1 {
			if _, ok := parseSize(a[0]); ok {
				return nil
			}
		}
		return fmt.Errorf("size COLUMNSxROWS, each 1 to 999, such as 44x4")
	case "quit", "pause":
		if len(a) != 0 {
			return fmt.Errorf("takes no arguments")
		}
	case "key":
		if len(a) == 0 {
			return fmt.Errorf("key KEY... (rex key names, such as ctrl+n or enter)")
		}
	case "type":
		if len(a) != 1 {
			return fmt.Errorf("type TEXT")
		}
	case "check":
		if len(a) != 1 {
			return fmt.Errorf("check LABEL")
		}
	case "see":
		if len(a) == 0 {
			return fmt.Errorf("see TEXT [above TEXT] [in COLOR]")
		}
		rest := a[1:]
		if len(rest) >= 2 && rest[0] == "above" {
			rest = rest[2:]
		}
		if len(rest) >= 2 && rest[0] == "in" {
			if _, ok := colors[rest[1]]; !ok {
				return fmt.Errorf("in %q: known colors are %s", rest[1], colorNames())
			}
			rest = rest[2:]
		}
		if len(rest) != 0 {
			return fmt.Errorf("see TEXT [above TEXT] [in COLOR]")
		}
	case "see-not":
		if len(a) != 1 {
			return fmt.Errorf("see-not TEXT")
		}
	case "seen":
		if len(a) != 1 {
			return fmt.Errorf("seen TEXT")
		}
	case "row":
		if len(a) != 3 || (a[1] != "has" && a[1] != "lacks") {
			return fmt.Errorf("row TEXT has|lacks MARK")
		}
	case "status":
		if len(a) != 1 {
			return fmt.Errorf("status TEXT|none")
		}
	case "servers-entry":
		if len(a) != 1 {
			return fmt.Errorf("servers-entry ADDRESS")
		}
		// It goes into a TOML basic string (tomlString), which holds
		// neither a raw control character nor bytes other than UTF-8.
		if !utf8.ValidString(a[0]) {
			return fmt.Errorf("the address is not UTF-8")
		}
		if strings.ContainsFunc(a[0], func(r rune) bool { return r < 0x20 || r == 0x7f }) {
			return fmt.Errorf("the address holds a control character")
		}
	default:
		return errUnknownCommand
	}
	return nil
}

var errPostForm = errors.New("post USER ROOM TEXT [link ROOM TEXT] [mention NAME...]")

// postOptions splits what follows the text of a `post` step: the room and
// the text of the message it links to (nil: no link), and the names it
// mentions. ok is false for anything else.
func postOptions(rest []string) (link, mentions []string, ok bool) {
	if len(rest) >= 3 && rest[0] == "link" {
		link, rest = rest[1:3], rest[3:]
	}
	if len(rest) >= 2 && rest[0] == "mention" {
		mentions, rest = rest[1:], nil
	}
	return link, mentions, len(rest) == 0
}

// mediaTypeRE is what `share ... type TYPE` takes: a type and a subtype,
// without parameters.
var mediaTypeRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.+_-]*/[A-Za-z0-9][A-Za-z0-9.+_-]*$`)

// sizeRE is what the `size` step and the -size flag take.
var sizeRE = regexp.MustCompile(`^([1-9][0-9]{0,2})x([1-9][0-9]{0,2})$`)

// paneSize is a pane's size in columns and rows.
type paneSize struct{ cols, rows int }

func (z paneSize) String() string { return fmt.Sprintf("%dx%d", z.cols, z.rows) }

// parseSize reads COLUMNSxROWS, each 1 to 999.
func parseSize(a string) (paneSize, bool) {
	m := sizeRE.FindStringSubmatch(a)
	if m == nil {
		return paneSize{}, false
	}
	cols, _ := strconv.Atoi(m[1]) // at most three digits
	rows, _ := strconv.Atoi(m[2])
	return paneSize{cols, rows}, true
}

// typingSeconds is how long a `typing USER ROOM [SECONDS]` step says the
// user types: 8 (the spec's example, 4.6) when it gives no number, 0 to
// stop. A server drops an activity it can't read without a word, so
// anything but a whole number from 0 up is refused here.
func typingSeconds(a []string) (int, error) {
	if len(a) < 3 {
		return 8, nil
	}
	n, err := strconv.ParseUint(a[2], 10, 31)
	if errors.Is(err, strconv.ErrRange) {
		return 0, fmt.Errorf("%s is too many seconds (at most %d)", a[2], math.MaxInt32)
	}
	if err != nil {
		return 0, fmt.Errorf("%q is not a whole number of seconds from 0 (0 stops it)", a[2])
	}
	return int(n), nil
}

// errUnknownCommand: a scenario line this runner doesn't know. A pull
// request that adds a command uses it in its scenario too (see
// runnerHint).
var errUnknownCommand = errors.New("unknown command")
